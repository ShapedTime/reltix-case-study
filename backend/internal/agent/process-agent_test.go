package agent

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

// Each category loads the common instructions and its own, but no others.
func TestProcessInquiryInstructions(t *testing.T) {
	const (
		common        = "answer tenants in a chat"
		repair        = "This inquiry is about a repair."
		generalInfo   = "This inquiry is a general question."
		buildingInfo  = "Heating period: 1 October"
		uncategorized = "This inquiry has no category yet."
		categories    = `"kitchen tap is leaking"`
	)
	all := []string{common, repair, generalInfo, buildingInfo, uncategorized, categories}

	for category, want := range map[inquiry.Category][]string{
		inquiry.CategoryRepair:      {common, repair},
		inquiry.CategoryGeneralInfo: {common, generalInfo, buildingInfo},
		"":                          {common, uncategorized, categories},
	} {
		t.Run("category "+string(category), func(t *testing.T) {
			model := &fakeLLM{turn: llm.Turn{Text: "Hi!"}}
			inq := leakingTap()
			inq.Category = category

			if _, err := newTestService(t, model).ProcessInquiry(t.Context(), inq, nil); err != nil {
				t.Fatalf("ProcessInquiry: %v", err)
			}
			instructions := model.requests[0].Instructions
			var got []string
			for _, part := range all {
				if strings.Contains(instructions, part) {
					got = append(got, part)
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("instructions contain %q, want %q:\n%s", got, want, instructions)
			}
		})
	}
}

func TestProcessInquiryRequest(t *testing.T) {
	want := llm.Turn{Text: "A case is open.", ToolCalls: []llm.ToolCall{{ID: "call_1", Name: "open_case"}}}
	model := &fakeLLM{turn: want}
	inq := leakingTap()
	tools := []llm.Tool{{Name: "open_case"}}

	got, err := newTestService(t, model).ProcessInquiry(t.Context(), inq, tools)
	if err != nil {
		t.Fatalf("ProcessInquiry: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("turn = %+v, want %+v", got, want)
	}
	if !reflect.DeepEqual(model.tools, tools) {
		t.Errorf("tools = %v, want %v", model.tools, tools)
	}

	req := model.requests[0]
	if req.Settings != testSettings {
		t.Errorf("Settings = %+v, want %+v", req.Settings, testSettings)
	}
	for _, want := range []string{
		"now: ", time.Now().Format(time.DateOnly),
		"reference: R-24-0193", "category: repair", "status: waiting_on_tenant",
	} {
		if !strings.Contains(req.Input, want) {
			t.Errorf("input lacks %q:\n%s", want, req.Input)
		}
	}
	// Messages appear oldest first.
	pos := -1
	for _, msg := range inq.Messages {
		i := strings.Index(req.Input, msg.Body)
		if i <= pos {
			t.Errorf("message %q missing or out of order in input:\n%s", msg.Body, req.Input)
		}
		pos = i
	}
	for name, id := range map[string]uuid.UUID{"tenant": inq.TenantID, "inquiry": inq.ID} {
		if strings.Contains(req.Input, id.String()) {
			t.Errorf("input contains the %s id:\n%s", name, req.Input)
		}
	}
}

func TestProcessInquiryRejectsInquiry(t *testing.T) {
	noMessages := leakingTap()
	noMessages.Messages = nil
	answered := leakingTap()
	answered.Messages = answered.Messages[:2] // ends with the bot's question
	unknownCategory := leakingTap()
	unknownCategory.Category = "rent"

	for name, inq := range map[string]inquiry.Inquiry{
		"no messages":                      noMessages,
		"last message is not the tenant's": answered,
		"category without instructions":    unknownCategory,
	} {
		t.Run(name, func(t *testing.T) {
			model := &fakeLLM{turn: llm.Turn{Text: "Hi!"}}
			if _, err := newTestService(t, model).ProcessInquiry(t.Context(), inq, nil); err == nil {
				t.Error("ProcessInquiry succeeded, want an error")
			}
			if len(model.requests) != 0 {
				t.Errorf("LLM called %d times, want 0", len(model.requests))
			}
		})
	}
}

func TestContinueInquiry(t *testing.T) {
	want := llm.Turn{Text: "The visit is tomorrow."}
	model := &fakeLLM{turn: want}
	results := []llm.ToolResult{{CallID: "call_1", Content: "status: scheduled"}}

	got, err := newTestService(t, model).ContinueInquiry(t.Context(), llm.Turn{}, results)
	if err != nil {
		t.Fatalf("ContinueInquiry: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("turn = %+v, want %+v", got, want)
	}
	if !reflect.DeepEqual(model.results, results) {
		t.Errorf("results = %v, want %v", model.results, results)
	}
}

func TestProcessAgentLLMFailure(t *testing.T) {
	llmDown := errors.New("llm down")
	svc := newTestService(t, &fakeLLM{err: llmDown})

	if _, err := svc.ProcessInquiry(t.Context(), leakingTap(), nil); !errors.Is(err, llmDown) {
		t.Errorf("ProcessInquiry: err = %v, want it to wrap %v", err, llmDown)
	}
	if _, err := svc.ContinueInquiry(t.Context(), llm.Turn{}, nil); !errors.Is(err, llmDown) {
		t.Errorf("ContinueInquiry: err = %v, want it to wrap %v", err, llmDown)
	}
}
