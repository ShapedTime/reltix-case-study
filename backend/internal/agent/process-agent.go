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

// processInstructions has the instructions for each category, so that the model
// only gets those of the inquiry it handles. An inquiry without a category has
// its own.
var processInstructions = map[inquiry.Category]string{
	inquiry.CategoryRepair:      renderPrompt("process-repair.md"),
	inquiry.CategoryGeneralInfo: renderPrompt("process-general-info.md"),
	"":                          renderPrompt("process-uncategorized.md"),
}

// processAgent answers the tenant and can call tools to do so.
type processAgent struct {
	model    LLM
	settings llm.Settings
}

func NewProcessAgent(model LLM, settings llm.Settings) *processAgent {
	return &processAgent{model: model, settings: settings}
}

type processPrompt struct {
	Now     string        `yaml:"now"`
	Inquiry inquiryPrompt `yaml:"inquiry"`
}

// ProcessInquiry asks the model to answer the inquiry's last message, which must
// be the tenant's. The returned turn can call the tools.
func (a *processAgent) ProcessInquiry(ctx context.Context, inq inquiry.Inquiry, tools []llm.Tool) (llm.Turn, error) {
	if len(inq.Messages) == 0 || inq.Messages[len(inq.Messages)-1].Author != inquiry.AuthorTenant {
		return llm.Turn{}, errors.New("the last message is not the tenant's")
	}
	instructions, ok := processInstructions[inq.Category]
	if !ok {
		return llm.Turn{}, fmt.Errorf("no instructions for category %q", inq.Category)
	}

	input, err := yaml.Marshal(processPrompt{
		Now:     time.Now().Format(time.RFC3339),
		Inquiry: newInquiryPrompt(inq),
	})
	if err != nil {
		return llm.Turn{}, fmt.Errorf("encode prompt: %w", err)
	}

	return a.model.Converse(ctx, llm.Request{
		Settings:     a.settings,
		Instructions: instructions,
		Input:        string(input),
	}, tools)
}

// ContinueInquiry hands the model the results of all the turn's tool calls and
// returns its next turn.
func (a *processAgent) ContinueInquiry(ctx context.Context, turn llm.Turn, results []llm.ToolResult) (llm.Turn, error) {
	return a.model.Continue(ctx, turn, results)
}
