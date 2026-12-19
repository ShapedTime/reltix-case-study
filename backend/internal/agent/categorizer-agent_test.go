package agent

import (
	"errors"
	"testing"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
)

func TestCategorizeMessage(t *testing.T) {
	tests := []struct {
		name  string
		reply string
		want  inquiry.Category
	}{
		{"repair", "repair", inquiry.CategoryRepair},
		{"general info", "general_info", inquiry.CategoryGeneralInfo},
		{"emergency", "emergency", inquiry.CategoryEmergency},
		{"no category fits", "none", ""},
		{"category that does not exist", "status", ""},
		{"category inside a sentence", "This is a repair.", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newTestService(t, &fakeLLM{reply: tt.reply}).CategorizeMessage(t.Context(), "kitchen tap is leaking")
			if err != nil {
				t.Fatalf("CategorizeMessage: %v", err)
			}
			if got != tt.want {
				t.Errorf("category = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCategorizeMessageRequest(t *testing.T) {
	model := &fakeLLM{reply: "repair"}

	if _, err := newTestService(t, model).CategorizeMessage(t.Context(), "kitchen tap is leaking"); err != nil {
		t.Fatalf("CategorizeMessage: %v", err)
	}

	if len(model.requests) != 1 {
		t.Fatalf("LLM called %d times, want 1", len(model.requests))
	}
	req := model.requests[0]
	if req.Settings != testSettings {
		t.Errorf("Settings = %+v, want %+v", req.Settings, testSettings)
	}
	if req.Instructions != categorizerInstructions {
		t.Errorf("Instructions = %q, want the categorizer instructions", req.Instructions)
	}
	// The model sees the message and nothing else.
	if want := "message: kitchen tap is leaking\n"; req.Input != want {
		t.Errorf("Input = %q, want %q", req.Input, want)
	}
}

func TestCategorizeMessageLLMFailure(t *testing.T) {
	llmDown := errors.New("llm down")

	got, err := newTestService(t, &fakeLLM{err: llmDown}).CategorizeMessage(t.Context(), "kitchen tap is leaking")
	if !errors.Is(err, llmDown) {
		t.Errorf("err = %v, want it to wrap %v", err, llmDown)
	}
	if got != "" {
		t.Errorf("category = %q, want it empty", got)
	}
}
