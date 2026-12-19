// Package orchestrator runs the flow for each tenant message. It is the only
// caller of the agents.
package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

const (
	// maxTurns caps the process agent's LLM calls per message, in case it keeps
	// calling tools instead of replying.
	maxTurns = 5

	// recentInquiries is how many of the tenant's latest inquiries the historic
	// agent can choose from. Each costs an LLM call for its summary.
	recentInquiries = 5

	// agentTimeout limits all agent work on one message. After it, the tenant gets
	// the holding reply.
	agentTimeout = 2 * time.Minute
)

// holdingReply is what the tenant gets if the bot can't answer.
const holdingReply = "Thanks for your message. Your property manager will get back to you shortly."

type Service struct {
	agent     Agent
	inquiries Inquiries
	tools     *ToolEngine

	mu sync.Mutex
	// queues holds each tenant's messages that wait to be handled. A tenant has an
	// entry, even if empty, as long as a worker runs for them.
	queues map[uuid.UUID][]string
}

type Agent interface {
	// MatchMessageToPastInquiries returns the id of the inquiry the message belongs
	// to, or uuid.Nil() if it starts a new one.
	MatchMessageToPastInquiries(ctx context.Context, text string, inquiries []inquiry.Inquiry) (uuid.UUID, error)
	// CategorizeMessage returns the category of a message that starts a new
	// inquiry, or an empty category if none fits.
	CategorizeMessage(ctx context.Context, text string) (inquiry.Category, error)
	// ProcessInquiry answers the inquiry's last message, which must be the
	// tenant's. The turn can call the tools.
	ProcessInquiry(ctx context.Context, inq inquiry.Inquiry, tools []llm.Tool) (llm.Turn, error)
	// ContinueInquiry hands the agent the results of all the turn's tool calls
	// and returns its next turn.
	ContinueInquiry(ctx context.Context, turn llm.Turn, results []llm.ToolResult) (llm.Turn, error)
}

type Inquiries interface {
	ListByTenant(ctx context.Context, tenantID uuid.UUID, limit int) ([]inquiry.Inquiry, error)
	// Create also escalates the inquiry if it is an emergency.
	Create(ctx context.Context, tenantID uuid.UUID, category inquiry.Category, text string) (inquiry.Inquiry, error)
	Get(ctx context.Context, scope inquiry.Scope, inquiryID uuid.UUID) (inquiry.Inquiry, error)
	// AppendMessage returns the inquiry as it is now, with its messages.
	AppendMessage(ctx context.Context, scope inquiry.Scope, inquiryID uuid.UUID, author inquiry.Author, body string) (inquiry.Inquiry, error)
	// SendMessageToTenant saves the message and sends it. If sending fails, nothing
	// is saved.
	SendMessageToTenant(ctx context.Context, scope inquiry.Scope, inquiryID uuid.UUID, author inquiry.Author, body string) (inquiry.Message, error)
	Escalate(ctx context.Context, tenantID, inquiryID uuid.UUID, reason inquiry.EscalationReason) error
	// ResolveByBot returns errs.ErrInquiryNeedsManager unless the bot alone is
	// handling the inquiry.
	ResolveByBot(ctx context.Context, tenantID, inquiryID uuid.UUID) error
	UpdateCategory(ctx context.Context, tenantID, inquiryID uuid.UUID, category inquiry.Category) error
	CreateMaintenanceCase(ctx context.Context, tenantID, inquiryID uuid.UUID, description string) (inquiry.MaintenanceCase, error)
	GetMaintenanceCase(ctx context.Context, tenantID, inquiryID uuid.UUID) (inquiry.MaintenanceCase, error)
}

func New(agent Agent, inquiries Inquiries) *Service {
	return &Service{
		agent:     agent,
		inquiries: inquiries,
		tools:     NewToolEngine(inquiries),
		queues:    make(map[uuid.UUID][]string),
	}
}

// IngestInboundMessage queues the tenant's message and returns. Each tenant's
// messages are handled in order: at the same time, two messages about one problem
// could open two inquiries. The queue is in memory, so messages that are still in
// it when the server stops are lost.
//
// A message with an emergency keyword skips the queue and the agents, because the
// messages before it can take minutes.
func (s *Service) IngestInboundMessage(tenantID uuid.UUID, text string) {
	if isEmergency(text) {
		go func() {
			if err := s.handleEmergency(context.Background(), tenantID, text); err != nil {
				slog.Error("handle emergency", "tenant_id", tenantID, "err", err)
			}
		}()
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	queue, working := s.queues[tenantID]
	s.queues[tenantID] = append(queue, text)
	if !working {
		go s.work(tenantID)
	}
}

// work handles the tenant's queued messages until there are none left.
func (s *Service) work(tenantID uuid.UUID) {
	for {
		text, ok := s.nextMessage(tenantID)
		if !ok {
			return
		}
		if err := s.handleMessage(context.Background(), tenantID, text); err != nil {
			slog.Error("handle tenant message", "tenant_id", tenantID, "err", err)
		}
	}
}

// nextMessage takes the tenant's oldest message off the queue. If there is none,
// it removes the queue, so that the next message starts a new worker.
func (s *Service) nextMessage(tenantID uuid.UUID) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	queue := s.queues[tenantID]
	if len(queue) == 0 {
		delete(s.queues, tenantID)
		return "", false
	}
	s.queues[tenantID] = queue[1:]
	return queue[0], true
}

// handleMessage saves the tenant's message to the inquiry it belongs to and
// answers it, unless the manager handles the inquiry. An error means that the
// tenant didn't get the bot's answer. If the message was saved, the manager then
// has the inquiry, unless the error says that handing it over failed too.
func (s *Service) handleMessage(ctx context.Context, tenantID uuid.UUID, text string) error {
	// Only for the agents: what they leave undone still has to be saved and handed
	// over after the timeout.
	agentCtx, cancel := context.WithTimeout(ctx, agentTimeout)
	defer cancel()

	recent, err := s.inquiries.ListByTenant(ctx, tenantID, recentInquiries)
	if err != nil {
		return err
	}

	match, category, sortErr := s.sortMessage(agentCtx, text, recent)
	if category == inquiry.CategoryEmergency {
		return s.handleEmergency(ctx, tenantID, text)
	}

	var inq inquiry.Inquiry
	if match != nil {
		// The inquiry as it is now: the manager may have taken over since it was listed.
		inq, err = s.inquiries.AppendMessage(ctx, inquiry.AsTenant(tenantID), match.ID, inquiry.AuthorTenant, text)
		if err != nil {
			return err
		}
	} else {
		inq, err = s.inquiries.Create(ctx, tenantID, category, text)
		if err != nil {
			return err
		}
	}

	if sortErr != nil {
		return s.handOver(ctx, inq, inquiry.ReasonLLMUnavailable, sortErr)
	}
	if inq.HandledBy == inquiry.HandledByManager {
		return nil
	}

	reply, err := s.respond(agentCtx, &inq)
	if err != nil {
		return s.handOver(ctx, inq, inquiry.ReasonLLMUnavailable, err)
	}

	current, err := s.inquiries.Get(ctx, inquiry.AsTenant(tenantID), inq.ID)
	if err != nil {
		return s.handOver(ctx, inq, inquiry.ReasonReplyUnavailable, err)
	}
	if current.HandledBy == inquiry.HandledByManager && inq.HandledBy == inquiry.HandledByBot {
		// The manager replied while the agent was working, so they answer from now on.
		slog.Info("dropped the bot's reply, the manager took over", "inquiry_id", inq.ID)
		return nil
	}
	if _, err := s.inquiries.SendMessageToTenant(ctx, inquiry.AsTenant(tenantID), inq.ID, inquiry.AuthorBot, reply); err != nil {
		return s.handOver(ctx, inq, inquiry.ReasonReplyUnavailable, err)
	}
	return nil
}

// sortMessage returns the recent inquiry the message belongs to, or nil and a
// category if it starts a new one. The category is empty if none fits. On an
// error, the message counts as new and has no category.
func (s *Service) sortMessage(ctx context.Context, text string, recent []inquiry.Inquiry) (*inquiry.Inquiry, inquiry.Category, error) {
	id, err := s.agent.MatchMessageToPastInquiries(ctx, text, recent)
	if err != nil {
		return nil, "", err
	}
	// Looking the id up in the list also makes sure that it is the tenant's own.
	for i := range recent {
		if recent[i].ID == id {
			return &recent[i], "", nil
		}
	}

	category, err := s.agent.CategorizeMessage(ctx, text)
	if err != nil {
		return nil, "", err
	}
	return nil, category, nil
}

// handOver escalates the inquiry because the bot couldn't answer, and tells the
// tenant that the manager will. The bot still answers the tenant's next message. If
// the agent had already involved the manager, they handle the inquiry, and the
// agent's reason is kept. It returns the cause, with any error from handing over.
func (s *Service) handOver(ctx context.Context, inq inquiry.Inquiry, reason inquiry.EscalationReason, cause error) error {
	cause = fmt.Errorf("inquiry %s: %w", inq.Reference, cause)
	// Not the escalation reason: it can be left from before the inquiry was resolved.
	if inq.HandledBy != inquiry.HandledByManager {
		if err := s.inquiries.Escalate(ctx, inq.TenantID, inq.ID, reason); err != nil {
			// No holding reply: it would promise an answer from a manager who doesn't know.
			return errors.Join(cause, err)
		}
	}
	if _, err := s.inquiries.SendMessageToTenant(ctx, inquiry.AsTenant(inq.TenantID), inq.ID, inquiry.AuthorSystem, holdingReply); err != nil {
		return errors.Join(cause, fmt.Errorf("send holding reply: %w", err))
	}
	return cause
}

// respond returns the process agent's reply to the inquiry's last message, which
// must be the tenant's, after running the tools it called. An error means that
// there is no reply to send, but tools that ran before it have taken effect. inq
// is updated if they escalated it, resolved it or changed its category.
func (s *Service) respond(ctx context.Context, inq *inquiry.Inquiry) (string, error) {
	turn, err := s.agent.ProcessInquiry(ctx, *inq, toolsFor(inq.Category))
	if err != nil {
		return "", fmt.Errorf("process inquiry: %w", err)
	}

	for turns := 1; ; turns++ {
		// Tools run before the reply is returned, so the tenant never hears of an
		// action that failed.
		category := inq.Category
		results := make([]llm.ToolResult, len(turn.ToolCalls))
		final := turn.Text != ""
		for i, call := range turn.ToolCalls {
			result, needsReply, err := s.tools.Run(ctx, inq, call)
			if err != nil {
				return "", fmt.Errorf("run tool: %w", err)
			}
			results[i] = result
			if needsReply {
				final = false
			}
		}
		if final {
			return turn.Text, nil
		}

		if turns == maxTurns {
			return "", fmt.Errorf("the process agent gave no final reply in %d turns", maxTurns)
		}
		if inq.Category != category {
			// The new category has its own instructions and tools. A conversation
			// can't change those midway, so start over with the same message.
			turn, err = s.agent.ProcessInquiry(ctx, *inq, toolsFor(inq.Category))
		} else {
			turn, err = s.agent.ContinueInquiry(ctx, turn, results)
		}
		if err != nil {
			return "", fmt.Errorf("get the next turn: %w", err)
		}
	}
}
