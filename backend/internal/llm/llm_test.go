package llm

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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
