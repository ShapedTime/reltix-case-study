package agent

import (
	"time"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
)

// inquiryPrompt is an inquiry with its messages as the model sees it, without
// any ids.
type inquiryPrompt struct {
	Reference string          `yaml:"reference"`
	Category  string          `yaml:"category"`
	Status    string          `yaml:"status"`
	CreatedAt string          `yaml:"created_at"`
	Messages  []messagePrompt `yaml:"messages"`
}

type messagePrompt struct {
	Author string `yaml:"author"`
	SentAt string `yaml:"sent_at"`
	Body   string `yaml:"body"`
}

func newInquiryPrompt(inq inquiry.Inquiry) inquiryPrompt {
	category := string(inq.Category)
	if category == "" {
		category = "uncategorized"
	}
	prompt := inquiryPrompt{
		Reference: inq.Reference,
		Category:  category,
		Status:    string(inq.Status),
		CreatedAt: inq.CreatedAt.Format(time.RFC3339),
	}
	for _, msg := range inq.Messages {
		prompt.Messages = append(prompt.Messages, messagePrompt{
			Author: string(msg.Author),
			SentAt: msg.CreatedAt.Format(time.RFC3339),
			Body:   msg.Body,
		})
	}
	return prompt
}
