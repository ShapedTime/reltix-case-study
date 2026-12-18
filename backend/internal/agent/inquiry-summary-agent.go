package agent

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

var inquirySummaryInstructions = renderPrompt("inquiry-summary.md")

type inquirySummaryAgent struct {
	model    LLM
	settings llm.Settings
}

func NewInquirySummaryAgent(model LLM, settings llm.Settings) *inquirySummaryAgent {
	return &inquirySummaryAgent{model: model, settings: settings}
}

// SummarizeInquiry asks the model for a summary of the inquiry and its
// messages, which must be loaded.
func (a *inquirySummaryAgent) SummarizeInquiry(ctx context.Context, inq inquiry.Inquiry) (inquirySummary, error) {
	if len(inq.Messages) == 0 {
		return inquirySummary{}, errors.New("summarize inquiry: no messages loaded")
	}

	prompt := newInquiryPrompt(inq)
	input, err := yaml.Marshal(prompt)
	if err != nil {
		return inquirySummary{}, fmt.Errorf("summarize inquiry: encode prompt: %w", err)
	}

	summary, err := a.model.Generate(ctx, llm.Request{
		Settings:     a.settings,
		Instructions: inquirySummaryInstructions,
		Input:        string(input),
	})
	if err != nil {
		return inquirySummary{}, fmt.Errorf("summarize inquiry: %w", err)
	}

	last := inq.Messages[len(inq.Messages)-1]
	return inquirySummary{
		InquiryID:                       inq.ID,
		InquiryReference:                inq.Reference,
		InquiryStatus:                   string(inq.Status),
		InquiryLastMessageText:          last.Body,
		InquiryLastMessageCreatedAtDiff: timeAgo(time.Since(last.CreatedAt)),
		InquiryLastMessageSender:        string(last.Author),
		InquiryCategory:                 prompt.Category,
		Summary:                         summary,
	}, nil
}

// timeAgo says how long ago something happened, e.g. "3 days ago".
func timeAgo(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return plural(int(d/time.Minute), "minute") + " ago"
	case d < 24*time.Hour:
		return plural(int(d/time.Hour), "hour") + " ago"
	default:
		return plural(int(d/(24*time.Hour)), "day") + " ago"
	}
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}
