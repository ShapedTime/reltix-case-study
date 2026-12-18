package agent

import (
	"context"
	"fmt"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

// Config holds each agent's model settings.
type Config struct {
	InquirySummary llm.Settings `koanf:"inquiry_summary"`
}

// LLM is the language model the agents run on. Tests replace it to script a
// failing or misbehaving model.
type LLM interface {
	Generate(ctx context.Context, req llm.Request) (string, error)
}

type Service struct {
	inquirySummary *inquirySummaryAgent
}

func New(cfg Config, model LLM) (*Service, error) {
	if err := cfg.InquirySummary.Validate(); err != nil {
		return nil, fmt.Errorf("agent.inquiry_summary: %w", err)
	}
	return &Service{
		inquirySummary: NewInquirySummaryAgent(model, cfg.InquirySummary),
	}, nil
}

type inquirySummary struct {
	InquiryID                       uuid.UUID `yaml:"inquiry_id"`
	InquiryLastMessageText          string    `yaml:"inquiry_last_message_text"`
	InquiryLastMessageCreatedAtDiff string    `yaml:"inquiry_last_message_created_at"` // human-readable time difference, e.g., "3 days ago"
	InquiryLastMessageSender        string    `yaml:"inquiry_last_message_sender"`
	InquiryCategory                 string    `yaml:"inquiry_category"`
	Summary                         string    `yaml:"summary"`
}

func (s *Service) MatchMessageToPastInquiries(text string, inquries []inquiry.Inquiry) (uuid.UUID, error) {
	// TODO: Implement a matching algorithm to find the most relevant past inquiry or return uuid.Nil() if no match is found.
	// First send each inquiry to the summarization service to get a summary of the inquiry and its messages.
	// Then send []inquirySummary to the matching LLM agent to match the recent text with the summaries.
	// LLM either returns inquiryID or nil if no match is found. If nil, return uuid.Nil() and nil error.

	return uuid.Nil(), nil
}

func (s *Service) ProcessInquiry(inquiry inquiry.Inquiry, text string) (response, toolCall string, err error) {
	return "", "", nil // TODO: main agent
}

func (s *Service) summarizeInquiry(ctx context.Context, inq inquiry.Inquiry) (inquirySummary, error) {
	return s.inquirySummary.SummarizeInquiry(ctx, inq)
}
