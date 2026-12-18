package agent

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

// llmFunc answers each Generate with a function, which must be safe to call
// concurrently.
type llmFunc func(req llm.Request) (string, error)

func (f llmFunc) Generate(_ context.Context, req llm.Request) (string, error) {
	return f(req)
}

func (f llmFunc) Converse(context.Context, llm.Request, []llm.Tool) (llm.Turn, error) {
	return llm.Turn{}, errors.New("llmFunc only generates")
}

func (f llmFunc) Continue(context.Context, llm.Turn, []llm.ToolResult) (llm.Turn, error) {
	return llm.Turn{}, errors.New("llmFunc only generates")
}

var testConfig = Config{InquirySummary: testSettings, Historic: testSettings, Categorizer: testSettings, Process: testSettings}

func newTestService(t *testing.T, model LLM) *Service {
	t.Helper()
	svc, err := New(testConfig, model)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return svc
}

// tapAndRadiator returns two inquiries of one tenant.
func tapAndRadiator() (tap, radiator inquiry.Inquiry) {
	tap = leakingTap()
	radiator = leakingTap()
	radiator.TenantID = tap.TenantID
	radiator.Reference = "R-24-0201"
	radiator.Messages = []inquiry.Message{
		{ID: uuid.New(), Author: inquiry.AuthorTenant, Body: "bedroom radiator is cold", CreatedAt: radiator.CreatedAt},
	}
	return tap, radiator
}

func TestMatchMessageToPastInquiries(t *testing.T) {
	tap, radiator := tapAndRadiator()
	var summaries atomic.Int32
	svc := newTestService(t, llmFunc(func(req llm.Request) (string, error) {
		if req.Instructions == inquirySummaryInstructions {
			summaries.Add(1)
			if strings.Contains(req.Input, "radiator") {
				return "Cold radiator summary.", nil
			}
			return "Leaking tap summary.", nil
		}
		// Each summary must reach the historic agent next to its own reference.
		_, afterTap, _ := strings.Cut(req.Input, "inquiry_reference: R-24-0193")
		tapPart, radiatorPart, ok := strings.Cut(afterTap, "inquiry_reference: R-24-0201")
		if !ok || !strings.Contains(tapPart, "Leaking tap summary.") || !strings.Contains(radiatorPart, "Cold radiator summary.") {
			t.Errorf("historic agent input lacks a summary or mixes them up:\n%s", req.Input)
		}
		if strings.Contains(req.Input, tap.TenantID.String()) {
			t.Errorf("historic agent input contains the tenant id:\n%s", req.Input)
		}
		return "R-24-0201", nil
	}))

	got, err := svc.MatchMessageToPastInquiries(t.Context(), "is someone coming for the radiator?", []inquiry.Inquiry{tap, radiator})
	if err != nil {
		t.Fatalf("MatchMessageToPastInquiries: %v", err)
	}
	if got != radiator.ID {
		t.Errorf("id = %v, want the radiator inquiry %v", got, radiator.ID)
	}
	if n := summaries.Load(); n != 2 {
		t.Errorf("summarized %d inquiries, want 2", n)
	}
}

func TestMatchMessageToPastInquiriesSummaryFailure(t *testing.T) {
	tap, radiator := tapAndRadiator()
	llmDown := errors.New("llm down")
	svc := newTestService(t, llmFunc(func(req llm.Request) (string, error) {
		if req.Instructions == historicInstructions {
			t.Error("historic agent called without all summaries")
		}
		if strings.Contains(req.Input, "radiator") {
			return "", llmDown
		}
		return "summary", nil
	}))

	got, err := svc.MatchMessageToPastInquiries(t.Context(), "any news?", []inquiry.Inquiry{tap, radiator})
	if !errors.Is(err, llmDown) {
		t.Errorf("err = %v, want it to wrap %v", err, llmDown)
	}
	if got != uuid.Nil() {
		t.Errorf("id = %v, want nil", got)
	}
}

func TestMatchMessageToPastInquiriesWithoutInquiries(t *testing.T) {
	model := &fakeLLM{reply: "none"}

	got, err := newTestService(t, model).MatchMessageToPastInquiries(t.Context(), "kitchen tap is leaking", nil)
	if err != nil {
		t.Fatalf("MatchMessageToPastInquiries: %v", err)
	}
	if got != uuid.Nil() {
		t.Errorf("id = %v, want nil", got)
	}
	if len(model.requests) != 0 {
		t.Errorf("LLM called %d times, want 0", len(model.requests))
	}
}

func TestNewRejectsInvalidSettings(t *testing.T) {
	invalid := map[string]llm.Settings{
		"missing model":      {MaxTokens: 1000},
		"missing max tokens": {Model: "test-model"},
	}
	for name, settings := range invalid {
		for agent, setIn := range map[string]func(*Config){
			"inquiry summary": func(cfg *Config) { cfg.InquirySummary = settings },
			"historic":        func(cfg *Config) { cfg.Historic = settings },
			"categorizer":     func(cfg *Config) { cfg.Categorizer = settings },
			"process":         func(cfg *Config) { cfg.Process = settings },
		} {
			t.Run(agent+" "+name, func(t *testing.T) {
				cfg := testConfig
				setIn(&cfg)
				if _, err := New(cfg, &fakeLLM{}); err == nil {
					t.Error("New succeeded, want an error")
				}
			})
		}
	}
}
