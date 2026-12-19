package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

const (
	toolInvolveManager        = "involve_manager"
	toolUpdateCategory        = "update_category"
	toolCreateMaintenanceCase = "create_maintenance_case"
	toolCheckMaintenanceCase  = "check_maintenance_case"
	toolResolveInquiry        = "resolve_inquiry"
)

// replyWithAction asks for the tenant's reply next to an action, which saves
// asking the model for it afterwards.
const replyWithAction = " Write your reply to the tenant as text in the same response."

// The tools of the process agent. None takes an id: calls always apply to the
// current tenant's inquiry.
var (
	involveManagerTool = llm.Tool{
		Name: toolInvolveManager,
		Description: "Hands the inquiry to the tenant's property manager, who then replies in this conversation. " +
			"Use it in an emergency, when the tenant asks for a person, or when you can't help with the information you have." +
			replyWithAction,
		Parameters: []llm.Parameter{{
			Name: "reason",
			Description: "emergency: people or the building are in danger. " +
				"tenant_asked: the tenant asks in so many words for a person or the property manager. " +
				"bot_asked: everything else, also when the tenant needs something that only the manager can do.",
			Enum: []string{
				string(inquiry.ReasonEmergency),
				string(inquiry.ReasonTenantAsked),
				string(inquiry.ReasonBotAsked),
			},
		}},
	}

	updateCategoryTool = llm.Tool{
		Name: toolUpdateCategory,
		Description: "Sets the category of this inquiry, which has none yet. " +
			"You then get the inquiry again, with the instructions and tools for that category. " +
			"Use it as soon as the tenant's messages fit a category, without a reply to the tenant.",
		Parameters: []llm.Parameter{{
			Name:        "category",
			Description: "The category that fits the tenant's messages.",
			Enum: []string{
				string(inquiry.CategoryRepair),
				string(inquiry.CategoryGeneralInfo),
			},
		}},
	}

	createMaintenanceCaseTool = llm.Tool{
		Name: toolCreateMaintenanceCase,
		Description: "Opens a maintenance case for the repair in this inquiry, so that the property manager can schedule a visit. " +
			"Use it once you know what is broken, where it is and since when. An inquiry can have only one case." +
			replyWithAction,
		Parameters: []llm.Parameter{{
			Name:        "description",
			Description: "What is broken, where and since when, in one or two sentences for the person who does the repair.",
		}},
	}

	checkMaintenanceCaseTool = llm.Tool{
		Name: toolCheckMaintenanceCase,
		Description: "Returns the maintenance case of this inquiry: its description, its status and the date of the visit. " +
			"The status is open until a visit is scheduled, and cancelled or done once the case is closed. " +
			"A closed case can still have the date of its last visit. " +
			"Use it before you say anything about the progress or date of a repair, because both can change at any time.",
	}

	resolveInquiryTool = llm.Tool{
		Name: toolResolveInquiry,
		Description: "Closes this inquiry. " +
			"Use it only when the tenant has said that nothing is left to do: their question is answered, the problem is gone or they no longer need help." +
			replyWithAction,
	}
)

// toolsFor returns the tools the process agent can call for an inquiry of the
// category.
func toolsFor(category inquiry.Category) []llm.Tool {
	switch category {
	case inquiry.CategoryRepair:
		return []llm.Tool{involveManagerTool, resolveInquiryTool, createMaintenanceCaseTool, checkMaintenanceCaseTool}
	case inquiry.CategoryGeneralInfo:
		return []llm.Tool{involveManagerTool, resolveInquiryTool}
	default: // no category yet
		return []llm.Tool{involveManagerTool, resolveInquiryTool, updateCategoryTool}
	}
}

// ToolEngine runs the process agent's tool calls.
type ToolEngine struct {
	inquiries Inquiries
}

func NewToolEngine(inquiries Inquiries) *ToolEngine {
	return &ToolEngine{inquiries: inquiries}
}

// Run runs the call for the inquiry, and updates inq if the call escalates it,
// resolves it or changes its category. The tenant and the inquiry come only from inq, never from
// the call. needsReply is true if the model must be asked again before the tenant
// gets an answer: after lookups, a new category, and calls it got wrong. An error
// means that the tool failed on our side.
func (e *ToolEngine) Run(ctx context.Context, inq *inquiry.Inquiry, call llm.ToolCall) (result llm.ToolResult, needsReply bool, err error) {
	allowed := slices.ContainsFunc(toolsFor(inq.Category), func(tool llm.Tool) bool { return tool.Name == call.Name })
	if !allowed {
		return rejected(call, "There is no such tool.")
	}

	switch call.Name {
	case toolInvolveManager:
		return e.involveManager(ctx, inq, call)
	case toolUpdateCategory:
		return e.updateCategory(ctx, inq, call)
	case toolCreateMaintenanceCase:
		return e.createMaintenanceCase(ctx, inq, call)
	case toolCheckMaintenanceCase:
		return e.checkMaintenanceCase(ctx, inq, call)
	case toolResolveInquiry:
		return e.resolveInquiry(ctx, inq, call)
	}
	return llm.ToolResult{}, false, fmt.Errorf("tool %s is not implemented", call.Name)
}

func (e *ToolEngine) involveManager(ctx context.Context, inq *inquiry.Inquiry, call llm.ToolCall) (llm.ToolResult, bool, error) {
	var args struct {
		Reason inquiry.EscalationReason `json:"reason"`
	}
	if err := json.Unmarshal(call.Arguments, &args); err != nil {
		return rejected(call, "The arguments are not valid.")
	}
	switch args.Reason {
	case inquiry.ReasonEmergency, inquiry.ReasonTenantAsked, inquiry.ReasonBotAsked:
	default:
		return rejected(call, "reason must be emergency, tenant_asked or bot_asked.")
	}

	if err := e.inquiries.Escalate(ctx, inq.TenantID, inq.ID, args.Reason); err != nil {
		return llm.ToolResult{}, false, fmt.Errorf("%s: %w", call.Name, err)
	}
	inq.Status = inquiry.StatusNeedsManager
	inq.HandledBy = inquiry.HandledByManager
	inq.EscalationReason = args.Reason
	return llm.ToolResult{CallID: call.ID, Content: "The property manager has been asked to take over."}, false, nil
}

func (e *ToolEngine) updateCategory(ctx context.Context, inq *inquiry.Inquiry, call llm.ToolCall) (llm.ToolResult, bool, error) {
	var args struct {
		Category inquiry.Category `json:"category"`
	}
	if err := json.Unmarshal(call.Arguments, &args); err != nil {
		return rejected(call, "The arguments are not valid.")
	}
	switch args.Category {
	case inquiry.CategoryRepair, inquiry.CategoryGeneralInfo:
	default:
		return rejected(call, "category must be repair or general_info.")
	}

	if err := e.inquiries.UpdateCategory(ctx, inq.TenantID, inq.ID, args.Category); err != nil {
		return llm.ToolResult{}, false, fmt.Errorf("%s: %w", call.Name, err)
	}
	inq.Category = args.Category
	return llm.ToolResult{CallID: call.ID, Content: "The category is set."}, true, nil
}

func (e *ToolEngine) createMaintenanceCase(ctx context.Context, inq *inquiry.Inquiry, call llm.ToolCall) (llm.ToolResult, bool, error) {
	var args struct {
		Description string `json:"description"`
	}
	if err := json.Unmarshal(call.Arguments, &args); err != nil {
		return rejected(call, "The arguments are not valid.")
	}
	description := strings.TrimSpace(args.Description)
	if description == "" {
		return rejected(call, "description must not be empty.")
	}

	_, err := e.inquiries.CreateMaintenanceCase(ctx, inq.TenantID, inq.ID, description)
	if errors.Is(err, errs.ErrMaintenanceCaseExists) {
		return rejected(call, "This inquiry already has a maintenance case. No new one was opened.")
	}
	if err != nil {
		return llm.ToolResult{}, false, fmt.Errorf("%s: %w", call.Name, err)
	}
	return llm.ToolResult{CallID: call.ID, Content: "The maintenance case is open. No visit is scheduled yet."}, false, nil
}

// caseResult is a maintenance case as the model sees it, without its id.
type caseResult struct {
	Description  string `yaml:"description"`
	Status       string `yaml:"status"`
	ScheduledFor string `yaml:"scheduled_for,omitempty"`
}

func (e *ToolEngine) checkMaintenanceCase(ctx context.Context, inq *inquiry.Inquiry, call llm.ToolCall) (llm.ToolResult, bool, error) {
	mc, err := e.inquiries.GetMaintenanceCase(ctx, inq.TenantID, inq.ID)
	if errors.Is(err, errs.ErrMaintenanceCaseNotFound) {
		return llm.ToolResult{CallID: call.ID, Content: "This inquiry has no maintenance case."}, true, nil
	}
	if err != nil {
		return llm.ToolResult{}, false, fmt.Errorf("%s: %w", call.Name, err)
	}

	found := caseResult{Description: mc.Description, Status: string(mc.Status)}
	if mc.ScheduledFor != nil {
		found.ScheduledFor = mc.ScheduledFor.Format(time.DateOnly)
	}
	content, err := yaml.Marshal(found)
	if err != nil {
		return llm.ToolResult{}, false, fmt.Errorf("%s: encode result: %w", call.Name, err)
	}
	return llm.ToolResult{CallID: call.ID, Content: string(content)}, true, nil
}

// resolveInquiry rejects the call while there is still work to do, for whoever
// visits the tenant or for the manager.
func (e *ToolEngine) resolveInquiry(ctx context.Context, inq *inquiry.Inquiry, call llm.ToolCall) (llm.ToolResult, bool, error) {
	if inq.Status == inquiry.StatusResolved {
		return llm.ToolResult{CallID: call.ID, Content: "The inquiry is already resolved."}, false, nil
	}

	mc, err := e.inquiries.GetMaintenanceCase(ctx, inq.TenantID, inq.ID)
	if err != nil && !errors.Is(err, errs.ErrMaintenanceCaseNotFound) {
		return llm.ToolResult{}, false, fmt.Errorf("%s: %w", call.Name, err)
	}
	if err == nil && (mc.Status == inquiry.CaseOpen || mc.Status == inquiry.CaseScheduled) {
		return rejected(call, "The maintenance case is still "+string(mc.Status)+", so the inquiry stays open. "+
			"If the tenant no longer needs the repair, involve the property manager, who can cancel it.")
	}

	err = e.inquiries.ResolveByBot(ctx, inq.TenantID, inq.ID)
	if errors.Is(err, errs.ErrInquiryNeedsManager) {
		return rejected(call, "The property manager still has to look at this inquiry, so only they can close it. Just answer the tenant.")
	}
	if err != nil {
		return llm.ToolResult{}, false, fmt.Errorf("%s: %w", call.Name, err)
	}
	inq.Status = inquiry.StatusResolved
	return llm.ToolResult{CallID: call.ID, Content: "The inquiry is resolved."}, false, nil
}

// rejected tells the model what is wrong with its call, so it can correct it.
func rejected(call llm.ToolCall, problem string) (llm.ToolResult, bool, error) {
	return llm.ToolResult{CallID: call.ID, Content: problem, IsError: true}, true, nil
}
