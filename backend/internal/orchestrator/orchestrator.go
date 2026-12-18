// Package orchestrator runs the flow for each tenant message. It is the only
// caller of the agents.
package orchestrator

import (
	"context"
	"fmt"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

// maxTurns caps the process agent's LLM calls per message, in case it keeps
// calling tools instead of replying.
const maxTurns = 5

type Service struct {
	agent Agent
	tools *ToolEngine
}

type Agent interface {
	// ProcessInquiry answers the inquiry's last message, which must be the
	// tenant's. The turn can call the tools.
	ProcessInquiry(ctx context.Context, inq inquiry.Inquiry, tools []llm.Tool) (llm.Turn, error)
	// ContinueInquiry hands the agent the results of all the turn's tool calls
	// and returns its next turn.
	ContinueInquiry(ctx context.Context, turn llm.Turn, results []llm.ToolResult) (llm.Turn, error)
}

type Inquiries interface {
	Escalate(ctx context.Context, tenantID, inquiryID uuid.UUID, reason inquiry.EscalationReason) error
	UpdateCategory(ctx context.Context, tenantID, inquiryID uuid.UUID, category inquiry.Category) error
	CreateMaintenanceCase(ctx context.Context, tenantID, inquiryID uuid.UUID, description string) (inquiry.MaintenanceCase, error)
	GetMaintenanceCase(ctx context.Context, tenantID, inquiryID uuid.UUID) (inquiry.MaintenanceCase, error)
}

func New(agent Agent, inquiries Inquiries) *Service {
	return &Service{agent: agent, tools: NewToolEngine(inquiries)}
}

// TODO: run the flow: history, historic agent, categorizer, save the tenant's
// message, respond, save the reply, send.
//   - If the matched inquiry is Escalated, only save the message, without a
//     reply: the manager answers, whatever the status is now.
//   - If respond fails, escalate with inquiry.ReasonLLMUnavailable and send a
//     holding reply.
func (s *Service) IngestInboundMessage(tenantID string, text string) {

}

// respond returns the process agent's reply to the inquiry's last message, which
// must be the tenant's, after running the tools it called. An error means that
// there is no reply to send, but tools that ran before it have taken effect.
func (s *Service) respond(ctx context.Context, inq inquiry.Inquiry) (string, error) {
	turn, err := s.agent.ProcessInquiry(ctx, inq, toolsFor(inq.Category))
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
			result, needsReply, err := s.tools.Run(ctx, &inq, call)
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
			turn, err = s.agent.ProcessInquiry(ctx, inq, toolsFor(inq.Category))
		} else {
			turn, err = s.agent.ContinueInquiry(ctx, turn, results)
		}
		if err != nil {
			return "", fmt.Errorf("get the next turn: %w", err)
		}
	}
}
