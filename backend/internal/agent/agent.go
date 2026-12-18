package agent

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

// Config holds each agent's model settings.
type Config struct {
	InquirySummary llm.Settings `koanf:"inquiry_summary"`
	Historic       llm.Settings `koanf:"historic"`
}

// LLM is the language model the agents run on. Tests replace it to script a
// failing or misbehaving model.
type LLM interface {
	Generate(ctx context.Context, req llm.Request) (string, error)
}

type Service struct {
	inquirySummary *inquirySummaryAgent
	historic       *historicAgent
}

func New(cfg Config, model LLM) (*Service, error) {
	if err := cfg.InquirySummary.Validate(); err != nil {
		return nil, fmt.Errorf("agent.inquiry_summary: %w", err)
	}
	if err := cfg.Historic.Validate(); err != nil {
		return nil, fmt.Errorf("agent.historic: %w", err)
	}
	return &Service{
		inquirySummary: NewInquirySummaryAgent(model, cfg.InquirySummary),
		historic:       NewHistoricAgent(model, cfg.Historic),
	}, nil
}

// inquirySummary is a past inquiry as the historic agent sees it. The model
// gets the reference, which is easier to repeat correctly than the id.
type inquirySummary struct {
	InquiryID                       uuid.UUID `yaml:"-"`
	InquiryReference                string    `yaml:"inquiry_reference"`
	InquiryStatus                   string    `yaml:"inquiry_status"`
	InquiryLastMessageText          string    `yaml:"inquiry_last_message_text"`
	InquiryLastMessageCreatedAtDiff string    `yaml:"inquiry_last_message_created_at"` // human-readable time difference, e.g., "3 days ago"
	InquiryLastMessageSender        string    `yaml:"inquiry_last_message_sender"`
	InquiryCategory                 string    `yaml:"inquiry_category"`
	Summary                         string    `yaml:"summary"`
}

// MatchMessageToPastInquiries returns the id of the past inquiry the message
// belongs to, or uuid.Nil() if it starts a new one. The inquiries must all be
// the sender's own, with their messages loaded.
func (s *Service) MatchMessageToPastInquiries(ctx context.Context, text string, inquiries []inquiry.Inquiry) (uuid.UUID, error) {
	if len(inquiries) == 0 {
		return uuid.Nil(), nil
	}

	summaries := make([]inquirySummary, len(inquiries))
	errs := make([]error, len(inquiries))
	var wg sync.WaitGroup
	for i, inq := range inquiries {
		wg.Go(func() {
			summaries[i], errs[i] = s.inquirySummary.SummarizeInquiry(ctx, inq)
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return uuid.Nil(), err
	}

	return s.historic.MatchMessageToPastInquiries(ctx, text, summaries)
}

func (s *Service) ProcessInquiry(inquiry inquiry.Inquiry, text string) (response, toolCall string, err error) {
	return "", "", nil // TODO: main agent
}
