package agent

import (
	"context"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"go.yaml.in/yaml/v3"

	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

// noMatch is the model's reply when the message belongs to no past inquiry.
const noMatch = "none"

var historicInstructions = renderPrompt("historic.md")

// historicAgent matches a tenant's message to one of their past inquiries.
type historicAgent struct {
	model    LLM
	settings llm.Settings
}

func NewHistoricAgent(model LLM, settings llm.Settings) *historicAgent {
	return &historicAgent{model: model, settings: settings}
}

type historicPrompt struct {
	Message   string           `yaml:"message"`
	SentAt    string           `yaml:"sent_at"`
	Inquiries []inquirySummary `yaml:"inquiries"`
}

// MatchMessageToPastInquiries asks the model which of the inquiries the message
// belongs to. It returns uuid.Nil() if the message starts a new inquiry, which
// includes any reply that isn't the reference of a given inquiry.
func (a *historicAgent) MatchMessageToPastInquiries(ctx context.Context, text string, inquiries []inquirySummary) (uuid.UUID, error) {
	input, err := yaml.Marshal(historicPrompt{
		Message:   text,
		SentAt:    time.Now().Format(time.RFC3339),
		Inquiries: inquiries,
	})
	if err != nil {
		return uuid.Nil(), fmt.Errorf("match message: encode prompt: %w", err)
	}

	reply, err := a.model.Generate(ctx, llm.Request{
		Settings:     a.settings,
		Instructions: historicInstructions,
		Input:        string(input),
	})
	if err != nil {
		return uuid.Nil(), fmt.Errorf("match message: %w", err)
	}

	if reply == noMatch {
		return uuid.Nil(), nil
	}
	for _, inq := range inquiries {
		if inq.InquiryReference == reply {
			return inq.InquiryID, nil
		}
	}
	// The reply can quote the tenant, so it stays out of the log.
	slog.Warn("historic agent replied with neither a given reference nor none, treating the message as a new inquiry")
	return uuid.Nil(), nil
}
