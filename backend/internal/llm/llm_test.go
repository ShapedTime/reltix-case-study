package llm

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// fakeAPI stands in for the Messages API: it records the last request body and
// answers with reply.
func fakeAPI(t *testing.T, reply string) (*Client, *map[string]any) {
	t.Helper()
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path = %q, want /v1/messages", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("authorization = %q, want Bearer test-key", got)
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("request body is not JSON: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)

	client, err := newClient(Config{APIKey: "test-key"}, option.WithBaseURL(srv.URL), option.WithMaxRetries(0))
	if err != nil {
		t.Fatalf("newClient: %v", err)
	}
	return client, &body
}

func reply(stopReason string, content ...string) string {
	return `{"id": "msg_1", "type": "message", "role": "assistant", "model": "test-model",
		"stop_reason": "` + stopReason + `", "stop_details": null,
		"usage": {"input_tokens": 10, "output_tokens": 5},
		"content": [` + strings.Join(content, ",") + `]}`
}

const (
	thinkingBlock = `{"type": "thinking", "thinking": "", "signature": "sig"}`
	textBlock     = `{"type": "text", "text": "Leaking tap."}`
	openCaseCall  = `{"type": "tool_use", "id": "call_1", "name": "open_case", "input": {"description": "Tap leaks"}}`
	checkCaseCall = `{"type": "tool_use", "id": "call_2", "name": "check_case", "input": {}}`
)

func TestGenerate(t *testing.T) {
	client, body := fakeAPI(t, reply("end_turn", thinkingBlock, textBlock))

	got, err := client.Generate(t.Context(), Request{
		Settings:     Settings{Model: "test-model", MaxTokens: 1000, Effort: "low"},
		Instructions: "summarize",
		Input:        "the inquiry",
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if got != "Leaking tap." {
		t.Errorf("reply = %q, want %q", got, "Leaking tap.")
	}

	b := *body
	if b["model"] != "test-model" || b["max_tokens"] != float64(1000) {
		t.Errorf("model, max_tokens = %v, %v, want test-model, 1000", b["model"], b["max_tokens"])
	}
	if got := jsonPath(t, b, "system", 0, "text"); got != "summarize" {
		t.Errorf("system = %v, want summarize", got)
	}
	if got := jsonPath(t, b, "messages", 0, "content", 0, "text"); got != "the inquiry" {
		t.Errorf("user text = %v, want the inquiry", got)
	}
	if got := jsonPath(t, b, "output_config", "effort"); got != "low" {
		t.Errorf("effort = %v, want low", got)
	}
}

func TestGenerateWithoutEffortLeavesItOut(t *testing.T) {
	client, body := fakeAPI(t, reply("end_turn", textBlock))

	if _, err := client.Generate(t.Context(), Request{Settings: Settings{Model: "test-model", MaxTokens: 1000}}); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if cfg, ok := (*body)["output_config"]; ok {
		t.Errorf("output_config = %v, want it left out", cfg)
	}
}

func TestGenerateRejectsUnusableReplies(t *testing.T) {
	tests := []struct {
		name    string
		resp    string
		wantErr string
	}{
		{
			name: "refusal",
			resp: `{"id": "msg_1", "type": "message", "role": "assistant", "model": "test-model",
				"stop_reason": "refusal", "stop_details": {"type": "refusal", "category": "cyber", "explanation": null},
				"usage": {"input_tokens": 10, "output_tokens": 0}, "content": []}`,
			wantErr: `refused (category "cyber")`,
		},
		{name: "cut off at max tokens", resp: reply("max_tokens", textBlock), wantErr: "cut off at max_tokens"},
		{name: "no text", resp: reply("end_turn", thinkingBlock), wantErr: "returned no text"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := fakeAPI(t, tt.resp)
			_, err := client.Generate(t.Context(), Request{Settings: Settings{Model: "test-model", MaxTokens: 1000}})
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}

var testTools = []Tool{
	{Name: "open_case", Description: "Opens a case.", Parameters: []Parameter{
		{Name: "description", Description: "What is broken."},
		{Name: "urgency", Description: "How urgent it is.", Enum: []string{"low", "high"}},
	}},
	{Name: "check_case", Description: "Checks a case."},
}

func TestConverse(t *testing.T) {
	client, body := fakeAPI(t, reply("tool_use", thinkingBlock, textBlock, openCaseCall, checkCaseCall))

	turn, err := client.Converse(t.Context(), Request{
		Settings:     Settings{Model: "test-model", MaxTokens: 1000},
		Instructions: "help the tenant",
		Input:        "the message",
	}, testTools)
	if err != nil {
		t.Fatalf("Converse: %v", err)
	}
	if turn.Text != "Leaking tap." {
		t.Errorf("text = %q, want %q", turn.Text, "Leaking tap.")
	}
	wantCalls := []ToolCall{
		{ID: "call_1", Name: "open_case", Arguments: json.RawMessage(`{"description": "Tap leaks"}`)},
		{ID: "call_2", Name: "check_case", Arguments: json.RawMessage(`{}`)},
	}
	if !reflect.DeepEqual(turn.ToolCalls, wantCalls) {
		t.Errorf("tool calls = %s, want %s", turn.ToolCalls, wantCalls)
	}

	wantTools := []any{
		map[string]any{
			"name": "open_case", "description": "Opens a case.", "strict": true,
			"input_schema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"description": map[string]any{"type": "string", "description": "What is broken."},
					"urgency":     map[string]any{"type": "string", "description": "How urgent it is.", "enum": []any{"low", "high"}},
				},
				"required":             []any{"description", "urgency"},
				"additionalProperties": false,
			},
		},
		map[string]any{
			"name": "check_case", "description": "Checks a case.", "strict": true,
			"input_schema": map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"required":             []any{},
				"additionalProperties": false,
			},
		},
	}
	if got := (*body)["tools"]; !reflect.DeepEqual(got, wantTools) {
		t.Errorf("tools = %v, want %v", got, wantTools)
	}
}

// A reply without text is fine as long as it calls a tool.
func TestConverseWithoutText(t *testing.T) {
	client, _ := fakeAPI(t, reply("tool_use", thinkingBlock, checkCaseCall))

	turn, err := client.Converse(t.Context(), Request{Settings: Settings{Model: "test-model", MaxTokens: 1000}}, testTools)
	if err != nil {
		t.Fatalf("Converse: %v", err)
	}
	if turn.Text != "" || len(turn.ToolCalls) != 1 {
		t.Errorf("text, tool calls = %q, %s, want no text and one call", turn.Text, turn.ToolCalls)
	}
}

func TestContinue(t *testing.T) {
	client, body := fakeAPI(t, reply("tool_use", thinkingBlock, openCaseCall, checkCaseCall))

	first, err := client.Converse(t.Context(), Request{
		Settings:     Settings{Model: "test-model", MaxTokens: 1000},
		Instructions: "help the tenant",
		Input:        "the message",
	}, testTools)
	if err != nil {
		t.Fatalf("Converse: %v", err)
	}
	firstBody := *body

	*body = nil
	results := []ToolResult{
		{CallID: "call_1", Content: "opened"},
		{CallID: "call_2", Content: "no such case", IsError: true},
	}
	if _, err := client.Continue(t.Context(), first, results); err != nil {
		t.Fatalf("Continue: %v", err)
	}

	// Anything before the model's thinking must stay as it was sent.
	for _, key := range []string{"model", "system", "tools"} {
		if got := (*body)[key]; !reflect.DeepEqual(got, firstBody[key]) {
			t.Errorf("%s = %v, want it unchanged: %v", key, got, firstBody[key])
		}
	}
	messages, _ := (*body)["messages"].([]any)
	if len(messages) != 3 {
		t.Fatalf("sent %d messages, want the input, the model's turn and the results", len(messages))
	}
	if want := jsonPath(t, firstBody, "messages", 0); !reflect.DeepEqual(messages[0], want) {
		t.Errorf("first message = %v, want it unchanged: %v", messages[0], want)
	}
	if got := jsonPath(t, messages[1], "content", 0, "signature"); got != "sig" {
		t.Errorf("thinking signature = %v, want sig", got)
	}
	if got := jsonPath(t, messages[1], "content", 1, "id"); got != "call_1" {
		t.Errorf("first tool call id = %v, want call_1", got)
	}
	for i, want := range results {
		block := jsonPath(t, messages[2], "content", i)
		if got := jsonPath(t, block, "tool_use_id"); got != want.CallID {
			t.Errorf("result %d answers %v, want %v", i, got, want.CallID)
		}
		if got := jsonPath(t, block, "content", 0, "text"); got != want.Content {
			t.Errorf("result %d = %v, want %v", i, got, want.Content)
		}
		if got, _ := jsonPath(t, block, "is_error").(bool); got != want.IsError {
			t.Errorf("result %d is_error = %v, want %v", i, got, want.IsError)
		}
	}
}

func TestConverseRejectsUnusableReplies(t *testing.T) {
	tests := []struct {
		name    string
		resp    string
		wantErr string
	}{
		{"refusal", reply("refusal", checkCaseCall), "refused"},
		{"cut off at max tokens", reply("max_tokens", checkCaseCall), "cut off at max_tokens"},
		{"nothing usable", reply("end_turn", thinkingBlock), "neither text nor tool calls"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := fakeAPI(t, tt.resp)
			_, err := client.Converse(t.Context(), Request{Settings: Settings{Model: "test-model", MaxTokens: 1000}}, testTools)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestNewRequiresAPIKey(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Error("New succeeded without an API key, want an error")
	}
}

func TestSettingsValidate(t *testing.T) {
	tests := []struct {
		name     string
		settings Settings
		wantErr  bool
	}{
		{"valid", Settings{Model: "m", MaxTokens: 1}, false},
		{"missing model", Settings{MaxTokens: 1}, true},
		{"zero max tokens", Settings{Model: "m"}, true},
		{"negative max tokens", Settings{Model: "m", MaxTokens: -1}, true},
	}
	for _, tt := range tests {
		if err := tt.settings.Validate(); (err != nil) != tt.wantErr {
			t.Errorf("%s: Validate() = %v, want error %v", tt.name, err, tt.wantErr)
		}
	}
}

// jsonPath walks decoded JSON by object keys and array indexes.
func jsonPath(t *testing.T, v any, path ...any) any {
	t.Helper()
	for _, step := range path {
		switch key := step.(type) {
		case string:
			obj, ok := v.(map[string]any)
			if !ok {
				t.Fatalf("at %q: not an object: %v", key, v)
			}
			v = obj[key]
		case int:
			arr, ok := v.([]any)
			if !ok || key >= len(arr) {
				t.Fatalf("at [%d]: not an array that long: %v", key, v)
			}
			v = arr[key]
		}
	}
	return v
}
