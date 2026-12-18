// Package llm sends requests to a language model. Its types don't depend on a
// provider, and it is the only package that imports the Anthropic SDK.
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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

// Tool is a function the model can ask to have called.
type Tool struct {
	Name        string
	Description string
	Parameters  []Parameter
}

// Parameter is a required string argument of a tool.
type Parameter struct {
	Name        string
	Description string
	Enum        []string // the allowed values; empty allows any
}

// ToolCall is the model's request to call a tool.
type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage // a JSON object
}

// ToolResult answers the tool call with the same id.
type ToolResult struct {
	CallID  string
	Content string
	IsError bool
}

// Turn is the model's reply in a conversation with tools. It has text, tool
// calls or both. Text next to tool calls can be missing even if the model wrote
// some: newer models return all but short remarks as hidden thinking.
type Turn struct {
	Text      string
	ToolCalls []ToolCall

	// The conversation up to and including this turn. The API rejects or ignores
	// the model's thinking if anything before it changes, so it is kept as sent.
	conversation anthropic.MessageNewParams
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
	resp, err := c.send(ctx, newConversation(req))
	if err != nil {
		return "", err
	}
	reply := replyText(resp)
	if reply == "" {
		return "", fmt.Errorf("%s returned no text", req.Settings.Model)
	}
	return reply, nil
}

// Converse starts a conversation in which the model can call the tools. If it
// does, Continue hands it the results. A refused, cut-off or empty reply is an
// error.
func (c *Client) Converse(ctx context.Context, req Request, tools []Tool) (Turn, error) {
	conversation := newConversation(req)
	for _, tool := range tools {
		conversation.Tools = append(conversation.Tools, toolParam(tool))
	}
	return c.nextTurn(ctx, conversation)
}

// Continue returns the model's next turn. The results must answer all of the
// previous turn's tool calls.
func (c *Client) Continue(ctx context.Context, turn Turn, results []ToolResult) (Turn, error) {
	blocks := make([]anthropic.ContentBlockParamUnion, len(results))
	for i, r := range results {
		blocks[i] = anthropic.NewToolResultBlock(r.CallID, r.Content, r.IsError)
	}
	return c.nextTurn(ctx, withMessage(turn.conversation, anthropic.NewUserMessage(blocks...)))
}

func (c *Client) nextTurn(ctx context.Context, conversation anthropic.MessageNewParams) (Turn, error) {
	resp, err := c.send(ctx, conversation)
	if err != nil {
		return Turn{}, err
	}

	turn := Turn{Text: replyText(resp), conversation: withMessage(conversation, resp.ToParam())}
	for _, block := range resp.Content {
		if b, ok := block.AsAny().(anthropic.ToolUseBlock); ok {
			turn.ToolCalls = append(turn.ToolCalls, ToolCall{ID: b.ID, Name: b.Name, Arguments: b.Input})
		}
	}
	if turn.Text == "" && len(turn.ToolCalls) == 0 {
		return Turn{}, fmt.Errorf("%s returned neither text nor tool calls", conversation.Model)
	}
	return turn, nil
}

// send calls the model. A refused or cut-off reply is an error.
func (c *Client) send(ctx context.Context, params anthropic.MessageNewParams) (*anthropic.Message, error) {
	resp, err := c.api.Messages.New(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("call %s: %w", params.Model, err)
	}

	switch resp.StopReason {
	case anthropic.StopReasonRefusal:
		return nil, fmt.Errorf("%s refused (category %q)", params.Model, resp.StopDetails.Category)
	case anthropic.StopReasonMaxTokens:
		return nil, fmt.Errorf("%s reply cut off at max_tokens (%d)", params.Model, params.MaxTokens)
	}
	return resp, nil
}

func newConversation(req Request) anthropic.MessageNewParams {
	return anthropic.MessageNewParams{
		Model:        req.Settings.Model,
		MaxTokens:    req.Settings.MaxTokens,
		OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffort(req.Settings.Effort)},
		System:       []anthropic.TextBlockParam{{Text: req.Instructions}},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(req.Input)),
		},
	}
}

// withMessage returns the conversation with the message added, and leaves the
// original as it is.
func withMessage(conversation anthropic.MessageNewParams, msg anthropic.MessageParam) anthropic.MessageNewParams {
	conversation.Messages = append(slices.Clip(conversation.Messages), msg)
	return conversation
}

func toolParam(tool Tool) anthropic.ToolUnionParam {
	properties := make(map[string]any, len(tool.Parameters))
	required := make([]string, len(tool.Parameters))
	for i, p := range tool.Parameters {
		property := map[string]any{"type": "string", "description": p.Description}
		if len(p.Enum) > 0 {
			property["enum"] = p.Enum
		}
		properties[p.Name] = property
		required[i] = p.Name
	}
	return anthropic.ToolUnionParam{OfTool: &anthropic.ToolParam{
		Name:        tool.Name,
		Description: anthropic.String(tool.Description),
		InputSchema: anthropic.ToolInputSchemaParam{
			Properties:  properties,
			Required:    required,
			ExtraFields: map[string]any{"additionalProperties": false},
		},
		Strict: anthropic.Bool(true), // the arguments always match the schema
	}}
}

func replyText(resp *anthropic.Message) string {
	var text strings.Builder
	for _, block := range resp.Content {
		if b, ok := block.AsAny().(anthropic.TextBlock); ok {
			text.WriteString(b.Text)
		}
	}
	return strings.TrimSpace(text.String())
}
