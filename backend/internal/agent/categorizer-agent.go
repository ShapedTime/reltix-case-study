package agent

import (
	"context"
	"fmt"
	"log/slog"

	"go.yaml.in/yaml/v3"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

// noCategory is the model's reply when no category fits the message.
const noCategory = "none"

// An emergency wins over every other category, and a repair over general info. In
// a real product an analyzer agent would run first to process and transform the
// message. It would split "my heating is broken, and what are your office hours?"
// in two and start the flow for each part, giving two inquiries.
var categorizerInstructions = renderPrompt("categorizer.md")

// categorizerAgent picks the category of a new inquiry from its first message.
type categorizerAgent struct {
	model    LLM
	settings llm.Settings
}

func NewCategorizerAgent(model LLM, settings llm.Settings) *categorizerAgent {
	return &categorizerAgent{model: model, settings: settings}
}

type categorizerPrompt struct {
	Message string `yaml:"message"`
}

// CategorizeMessage asks the model for the message's category. It returns an
// empty category if none fits, which includes any reply that isn't a category.
func (a *categorizerAgent) CategorizeMessage(ctx context.Context, text string) (inquiry.Category, error) {
	input, err := yaml.Marshal(categorizerPrompt{Message: text})
	if err != nil {
		return "", fmt.Errorf("categorize message: encode prompt: %w", err)
	}

	reply, err := a.model.Generate(ctx, llm.Request{
		Settings:     a.settings,
		Instructions: categorizerInstructions,
		Input:        string(input),
	})
	if err != nil {
		return "", fmt.Errorf("categorize message: %w", err)
	}

	switch reply {
	case string(inquiry.CategoryRepair):
		return inquiry.CategoryRepair, nil
	case string(inquiry.CategoryGeneralInfo):
		return inquiry.CategoryGeneralInfo, nil
	case string(inquiry.CategoryEmergency):
		return inquiry.CategoryEmergency, nil
	case noCategory:
		return "", nil
	}
	// The reply can quote the tenant, so it stays out of the log.
	slog.Warn("categorizer agent replied with neither a category nor none, leaving the inquiry uncategorized")
	return "", nil
}
