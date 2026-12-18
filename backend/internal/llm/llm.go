// Package llm sends requests to a language model. Its types don't depend on a
// provider, and it is the only package that imports the Anthropic SDK.
package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

type Config struct {
	APIKey string `koanf:"api_key"`
}

// Settings are the model settings each agent gets from config.
type Settings struct {
	Model     string `koanf:"model"`
	MaxTokens int64  `koanf:"max_tokens"`
	// Effort is low, medium, high, xhigh or max. Empty keeps the model's default.
	Effort string `koanf:"effort"`
}

func (s Settings) Validate() error {
	if s.Model == "" {
		return errors.New("model is required")
	}
	if s.MaxTokens <= 0 {
		return fmt.Errorf("max_tokens must be positive, got %d", s.MaxTokens)
	}
	return nil
}

// Request is one turn: the agent's instructions and its input.
type Request struct {
	Settings     Settings
	Instructions string
	Input        string
}

type Client struct {
	api anthropic.Client
}

func New(cfg Config) (*Client, error) {
	return newClient(cfg)
}

// newClient lets tests point the client at a fake server.
func newClient(cfg Config, opts ...option.RequestOption) (*Client, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("llm.api_key is required")
	}
	opts = append([]option.RequestOption{option.WithAPIKey(cfg.APIKey)}, opts...)
	return &Client{api: anthropic.NewClient(opts...)}, nil
}

// Generate returns the model's text reply. A refused, cut-off or empty reply is
// an error.
func (c *Client) Generate(ctx context.Context, req Request) (string, error) {
	resp, err := c.api.Messages.New(ctx, anthropic.MessageNewParams{
		Model:        req.Settings.Model,
		MaxTokens:    req.Settings.MaxTokens,
		OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffort(req.Settings.Effort)},
		System:       []anthropic.TextBlockParam{{Text: req.Instructions}},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(req.Input)),
		},
	})
	if err != nil {
		return "", fmt.Errorf("call %s: %w", req.Settings.Model, err)
	}

	switch resp.StopReason {
	case anthropic.StopReasonRefusal:
		return "", fmt.Errorf("%s refused (category %q)", req.Settings.Model, resp.StopDetails.Category)
	case anthropic.StopReasonMaxTokens:
		return "", fmt.Errorf("%s reply cut off at max_tokens (%d)", req.Settings.Model, req.Settings.MaxTokens)
	}

	var text strings.Builder
	for _, block := range resp.Content {
		if b, ok := block.AsAny().(anthropic.TextBlock); ok {
			text.WriteString(b.Text)
		}
	}
	reply := strings.TrimSpace(text.String())
	if reply == "" {
		return "", fmt.Errorf("%s returned no text", req.Settings.Model)
	}
	return reply, nil
}
