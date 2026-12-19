package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

// fakeInquiries records the writes it gets and answers with mc and err.
type fakeInquiries struct {
	Inquiries // nil: tools don't use the other methods

	mc         inquiry.MaintenanceCase
	err        error
	caseErr    error // only for reading the case
	resolveErr error
	writes     []write
}

type write struct {
	tool                string
	tenantID, inquiryID uuid.UUID
	value               string // the reason, the category or the description
}

func (f *fakeInquiries) Escalate(_ context.Context, tenantID, inquiryID uuid.UUID, reason inquiry.EscalationReason) error {
	f.writes = append(f.writes, write{toolInvolveManager, tenantID, inquiryID, string(reason)})
	return f.err
}

func (f *fakeInquiries) UpdateCategory(_ context.Context, tenantID, inquiryID uuid.UUID, category inquiry.Category) error {
	f.writes = append(f.writes, write{toolUpdateCategory, tenantID, inquiryID, string(category)})
	return f.err
}

func (f *fakeInquiries) CreateMaintenanceCase(_ context.Context, tenantID, inquiryID uuid.UUID, description string) (inquiry.MaintenanceCase, error) {
	f.writes = append(f.writes, write{toolCreateMaintenanceCase, tenantID, inquiryID, description})
	return f.mc, f.err
}

func (f *fakeInquiries) GetMaintenanceCase(_ context.Context, tenantID, inquiryID uuid.UUID) (inquiry.MaintenanceCase, error) {
	if tenantID != testInquiry.TenantID || inquiryID != testInquiry.ID {
		return inquiry.MaintenanceCase{}, errors.New("asked for another inquiry's case")
	}
	return f.mc, errors.Join(f.err, f.caseErr)
}

func (f *fakeInquiries) ResolveByBot(_ context.Context, tenantID, inquiryID uuid.UUID) error {
	f.writes = append(f.writes, write{toolResolveInquiry, tenantID, inquiryID, ""})
	return errors.Join(f.err, f.resolveErr)
}

var testInquiry = inquiry.Inquiry{
	ID:        uuid.New(),
	TenantID:  uuid.New(),
	Reference: "R-24-0193",
	Category:  inquiry.CategoryRepair,
	Status:    inquiry.StatusBotHandling,
	HandledBy: inquiry.HandledByBot,
}

func call(tool, arguments string) llm.ToolCall {
	return llm.ToolCall{ID: "call_" + tool, Name: tool, Arguments: json.RawMessage(arguments)}
}

func TestToolEngineActions(t *testing.T) {
	otherTenant := uuid.New().String()
	tests := []struct {
		name string
		call llm.ToolCall
		want string
	}{
		{"involve manager", call(toolInvolveManager, `{"reason": "tenant_asked"}`), "tenant_asked"},
		{"create case", call(toolCreateMaintenanceCase, `{"description": " Kitchen tap leaks. "}`), "Kitchen tap leaks."},
		{
			"another tenant's id is ignored",
			call(toolCreateMaintenanceCase, `{"description": "Kitchen tap leaks.", "tenant_id": "`+otherTenant+`", "inquiry_id": "`+otherTenant+`"}`),
			"Kitchen tap leaks.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inq := testInquiry
			inquiries := &fakeInquiries{}
			result, needsReply, err := NewToolEngine(inquiries).Run(t.Context(), &inq, tt.call)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if needsReply || result.IsError || result.CallID != tt.call.ID {
				t.Errorf("result = %+v, needs reply %v, want a success that needs no reply", result, needsReply)
			}
			want := []write{{tt.call.Name, testInquiry.TenantID, testInquiry.ID, tt.want}}
			if !reflect.DeepEqual(inquiries.writes, want) {
				t.Errorf("writes = %v, want %v", inquiries.writes, want)
			}
		})
	}
}

func TestToolEngineCheckMaintenanceCase(t *testing.T) {
	visit := time.Date(2030, 5, 17, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		inquiries fakeInquiries
		want      string
	}{
		{
			"scheduled",
			fakeInquiries{mc: inquiry.MaintenanceCase{Description: "Tap leaks", Status: inquiry.CaseScheduled, ScheduledFor: &visit}},
			"description: Tap leaks\nstatus: scheduled\nscheduled_for: \"2030-05-17\"\n",
		},
		{
			"open",
			fakeInquiries{mc: inquiry.MaintenanceCase{Description: "Tap leaks", Status: inquiry.CaseOpen}},
			"description: Tap leaks\nstatus: open\n",
		},
		{"no case", fakeInquiries{err: errs.ErrMaintenanceCaseNotFound}, "This inquiry has no maintenance case."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inq := testInquiry
			result, needsReply, err := NewToolEngine(&tt.inquiries).Run(t.Context(), &inq, call(toolCheckMaintenanceCase, `{}`))
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !needsReply {
				t.Error("the model doesn't get to see the case")
			}
			if result.Content != tt.want || result.IsError {
				t.Errorf("result = %+v, want %q", result, tt.want)
			}
		})
	}
}

func TestToolEngineUpdateCategory(t *testing.T) {
	inq := testInquiry
	inq.Category = ""
	inquiries := &fakeInquiries{}

	result, needsReply, err := NewToolEngine(inquiries).Run(t.Context(), &inq, call(toolUpdateCategory, `{"category": "general_info"}`))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !needsReply || result.IsError {
		t.Errorf("result = %+v, needs reply %v, want a success that needs a reply", result, needsReply)
	}
	if inq.Category != inquiry.CategoryGeneralInfo {
		t.Errorf("category = %q, want general_info", inq.Category)
	}
	want := []write{{toolUpdateCategory, testInquiry.TenantID, testInquiry.ID, "general_info"}}
	if !reflect.DeepEqual(inquiries.writes, want) {
		t.Errorf("writes = %v, want %v", inquiries.writes, want)
	}
}

func TestToolEngineInvolveManagerUpdatesInquiry(t *testing.T) {
	inq := testInquiry
	if _, _, err := NewToolEngine(&fakeInquiries{}).Run(t.Context(), &inq, call(toolInvolveManager, `{"reason": "emergency"}`)); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if inq.Status != inquiry.StatusNeedsManager || inq.HandledBy != inquiry.HandledByManager || inq.EscalationReason != inquiry.ReasonEmergency {
		t.Errorf("status, handler, escalation reason = %q, %q, %q, want needs_manager, manager, emergency", inq.Status, inq.HandledBy, inq.EscalationReason)
	}
}

func TestToolEngineResolveInquiry(t *testing.T) {
	resolved := []write{{toolResolveInquiry, testInquiry.TenantID, testInquiry.ID, ""}}
	tests := []struct {
		name         string
		status       inquiry.Status
		caseStatus   inquiry.CaseStatus // no case when empty
		resolveErr   error
		want         string // in the result
		wantWrites   []write
		wantRejected bool
		wantStatus   inquiry.Status
	}{
		{"no case", inquiry.StatusBotHandling, "", nil, "is resolved", resolved, false, inquiry.StatusResolved},
		{"case done", inquiry.StatusBotHandling, inquiry.CaseDone, nil, "is resolved", resolved, false, inquiry.StatusResolved},
		{"case cancelled", inquiry.StatusBotHandling, inquiry.CaseCancelled, nil, "is resolved", resolved, false, inquiry.StatusResolved},
		{"case open", inquiry.StatusBotHandling, inquiry.CaseOpen, nil, "still open", nil, true, inquiry.StatusBotHandling},
		{"case scheduled", inquiry.StatusBotHandling, inquiry.CaseScheduled, nil, "still scheduled", nil, true, inquiry.StatusBotHandling},
		{"already resolved", inquiry.StatusResolved, "", nil, "already resolved", nil, false, inquiry.StatusResolved},
		{"needs the manager", inquiry.StatusNeedsManager, "", errs.ErrInquiryNeedsManager, "only they can close it", resolved, true, inquiry.StatusNeedsManager},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inq := testInquiry
			inq.Status = tt.status
			inquiries := &fakeInquiries{mc: inquiry.MaintenanceCase{Status: tt.caseStatus}, resolveErr: tt.resolveErr}
			if tt.caseStatus == "" {
				inquiries.caseErr = errs.ErrMaintenanceCaseNotFound
			}

			result, needsReply, err := NewToolEngine(inquiries).Run(t.Context(), &inq, call(toolResolveInquiry, `{}`))
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if result.IsError != tt.wantRejected || needsReply != tt.wantRejected || !strings.Contains(result.Content, tt.want) {
				t.Errorf("result = %+v, needs reply %v, want %q, rejected %v", result, needsReply, tt.want, tt.wantRejected)
			}
			if !reflect.DeepEqual(inquiries.writes, tt.wantWrites) {
				t.Errorf("writes = %v, want %v", inquiries.writes, tt.wantWrites)
			}
			if inq.Status != tt.wantStatus {
				t.Errorf("status = %q, want %q", inq.Status, tt.wantStatus)
			}
		})
	}
}

// Every category can only use its own tools, also if the model asks for others.
func TestToolEngineToolsPerCategory(t *testing.T) {
	calls := []llm.ToolCall{
		call(toolInvolveManager, `{"reason": "bot_asked"}`),
		call(toolUpdateCategory, `{"category": "repair"}`),
		call(toolCreateMaintenanceCase, `{"description": "Tap leaks"}`),
		call(toolCheckMaintenanceCase, `{}`),
		call(toolResolveInquiry, `{}`),
	}
	for category, want := range map[inquiry.Category][]string{
		inquiry.CategoryRepair:      {toolInvolveManager, toolResolveInquiry, toolCreateMaintenanceCase, toolCheckMaintenanceCase},
		inquiry.CategoryGeneralInfo: {toolInvolveManager, toolResolveInquiry},
		"":                          {toolInvolveManager, toolResolveInquiry, toolUpdateCategory},
	} {
		t.Run("category "+string(category), func(t *testing.T) {
			var offered []string
			for _, tool := range toolsFor(category) {
				offered = append(offered, tool.Name)
			}
			if !slices.Equal(offered, want) {
				t.Errorf("offered tools = %v, want %v", offered, want)
			}

			for _, c := range calls {
				inq := testInquiry
				inq.Category = category
				inquiries := &fakeInquiries{}
				result, _, err := NewToolEngine(inquiries).Run(t.Context(), &inq, c)
				if err != nil {
					t.Fatalf("Run %s: %v", c.Name, err)
				}
				if allowed := slices.Contains(want, c.Name); result.IsError == allowed {
					t.Errorf("%s: result = %+v, want it allowed: %v", c.Name, result, allowed)
				}
				if result.IsError && len(inquiries.writes) != 0 {
					t.Errorf("%s was rejected but wrote %v", c.Name, inquiries.writes)
				}
			}
		})
	}
}

// Calls the model got wrong go back to it instead of failing.
func TestToolEngineRejectsWrongCalls(t *testing.T) {
	const repair = inquiry.CategoryRepair
	tests := []struct {
		name      string
		category  inquiry.Category
		call      llm.ToolCall
		inquiries fakeInquiries
		want      string
	}{
		{"unknown tool", repair, call("delete_inquiry", `{}`), fakeInquiries{}, "no such tool"},
		{"unknown reason", repair, call(toolInvolveManager, `{"reason": "llm_unavailable"}`), fakeInquiries{}, "reason must be"},
		{"missing reason", repair, call(toolInvolveManager, `{}`), fakeInquiries{}, "reason must be"},
		{"unknown category", "", call(toolUpdateCategory, `{"category": "rent"}`), fakeInquiries{}, "category must be"},
		{"missing category", "", call(toolUpdateCategory, `{}`), fakeInquiries{}, "category must be"},
		{"blank description", repair, call(toolCreateMaintenanceCase, `{"description": "  "}`), fakeInquiries{}, "must not be empty"},
		{"wrong type", repair, call(toolCreateMaintenanceCase, `{"description": 1}`), fakeInquiries{}, "not valid"},
		{
			"second case",
			repair,
			call(toolCreateMaintenanceCase, `{"description": "Tap leaks"}`),
			fakeInquiries{err: errs.ErrMaintenanceCaseExists},
			"already has a maintenance case",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inq := testInquiry
			inq.Category = tt.category
			result, needsReply, err := NewToolEngine(&tt.inquiries).Run(t.Context(), &inq, tt.call)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !needsReply || !result.IsError || result.CallID != tt.call.ID || !strings.Contains(result.Content, tt.want) {
				t.Errorf("result = %+v, needs reply %v, want an error for the model containing %q", result, needsReply, tt.want)
			}
			if inq.Category != tt.category || inq.Status != testInquiry.Status || inq.HandledBy != testInquiry.HandledBy {
				t.Errorf("category, status, handler = %q, %q, %q, want them unchanged", inq.Category, inq.Status, inq.HandledBy)
			}
		})
	}
}

func TestToolEngineFailure(t *testing.T) {
	dbDown := errors.New("database down")
	tests := []struct {
		category inquiry.Category
		call     llm.ToolCall
	}{
		{"", call(toolUpdateCategory, `{"category": "repair"}`)},
		{inquiry.CategoryRepair, call(toolInvolveManager, `{"reason": "emergency"}`)},
		{inquiry.CategoryRepair, call(toolCreateMaintenanceCase, `{"description": "Tap leaks"}`)},
		{inquiry.CategoryRepair, call(toolCheckMaintenanceCase, `{}`)},
		{inquiry.CategoryGeneralInfo, call(toolResolveInquiry, `{}`)},
	}
	for _, tt := range tests {
		inq := testInquiry
		inq.Category = tt.category
		if _, _, err := NewToolEngine(&fakeInquiries{err: dbDown}).Run(t.Context(), &inq, tt.call); !errors.Is(err, dbDown) {
			t.Errorf("%s: err = %v, want it to wrap %v", tt.call.Name, err, dbDown)
		}
		if inq.Category != tt.category || inq.Status != testInquiry.Status || inq.HandledBy != testInquiry.HandledBy {
			t.Errorf("%s: category, status, handler = %q, %q, %q, want them unchanged", tt.call.Name, inq.Category, inq.Status, inq.HandledBy)
		}
	}
}
