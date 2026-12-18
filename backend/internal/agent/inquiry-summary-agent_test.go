package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

// fakeLLM records what it gets and answers with reply, turn or err.
type fakeLLM struct {
	reply    string
	turn     llm.Turn
	err      error
	requests []llm.Request
	tools    []llm.Tool       // of the last Converse
	results  []llm.ToolResult // of the last Continue
}

func (f *fakeLLM) Generate(_ context.Context, req llm.Request) (string, error) {
	f.requests = append(f.requests, req)
	return f.reply, f.err
}

func (f *fakeLLM) Converse(_ context.Context, req llm.Request, tools []llm.Tool) (llm.Turn, error) {
	f.requests = append(f.requests, req)
	f.tools = tools
	return f.turn, f.err
}

func (f *fakeLLM) Continue(_ context.Context, _ llm.Turn, results []llm.ToolResult) (llm.Turn, error) {
	f.results = results
	return f.turn, f.err
}

var testSettings = llm.Settings{Model: "test-model", MaxTokens: 1000, Effort: "low"}

func leakingTap() inquiry.Inquiry {
	created := time.Now().Add(-3 * 24 * time.Hour)
	return inquiry.Inquiry{
		ID:        uuid.New(),
		Reference: "R-24-0193",
		TenantID:  uuid.New(),
		Category:  inquiry.CategoryRepair,
		Status:    inquiry.StatusWaitingOnTenant,
		CreatedAt: created,
		Messages: []inquiry.Message{
			{ID: uuid.New(), Author: inquiry.AuthorTenant, Body: "kitchen tap is leaking", CreatedAt: created},
			{ID: uuid.New(), Author: inquiry.AuthorBot, Body: "Since when is it leaking?", CreatedAt: created.Add(time.Minute)},
			{ID: uuid.New(), Author: inquiry.AuthorTenant, Body: "since yesterday, under the sink", CreatedAt: created.Add(2 * time.Hour)},
		},
	}
}

func TestSummarizeInquiry(t *testing.T) {
	model := &fakeLLM{reply: "Leaking kitchen tap.\nNext actions: none"}
	inq := leakingTap()

	got, err := NewInquirySummaryAgent(model, testSettings).SummarizeInquiry(t.Context(), inq)
	if err != nil {
		t.Fatalf("SummarizeInquiry: %v", err)
	}

	if len(model.requests) != 1 {
		t.Fatalf("LLM called %d times, want 1", len(model.requests))
	}
	req := model.requests[0]
	if req.Settings != testSettings {
		t.Errorf("Settings = %+v, want %+v", req.Settings, testSettings)
	}
	if req.Instructions != inquirySummaryInstructions {
		t.Errorf("Instructions = %q, want the summary instructions", req.Instructions)
	}

	for _, want := range []string{"reference: R-24-0193", "category: repair", "status: waiting_on_tenant"} {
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
	if strings.Contains(req.Input, inq.TenantID.String()) {
		t.Errorf("input contains the tenant id:\n%s", req.Input)
	}

	want := inquirySummary{
		InquiryID:                       inq.ID,
		InquiryReference:                "R-24-0193",
		InquiryStatus:                   "waiting_on_tenant",
		InquiryLastMessageText:          "since yesterday, under the sink",
		InquiryLastMessageCreatedAtDiff: "2 days ago",
		InquiryLastMessageSender:        "tenant",
		InquiryCategory:                 "repair",
		Summary:                         "Leaking kitchen tap.\nNext actions: none",
	}
	if got != want {
		t.Errorf("summary = %+v\nwant %+v", got, want)
	}
}

func TestSummarizeInquiryWithoutCategory(t *testing.T) {
	model := &fakeLLM{reply: "summary"}
	inq := leakingTap()
	inq.Category = ""

	got, err := NewInquirySummaryAgent(model, testSettings).SummarizeInquiry(t.Context(), inq)
	if err != nil {
		t.Fatalf("SummarizeInquiry: %v", err)
	}
	if got.InquiryCategory != "uncategorized" {
		t.Errorf("InquiryCategory = %q, want uncategorized", got.InquiryCategory)
	}
	if !strings.Contains(model.requests[0].Input, "category: uncategorized") {
		t.Errorf("input lacks the uncategorized category:\n%s", model.requests[0].Input)
	}
}

func TestSummarizeInquiryLLMFailure(t *testing.T) {
	llmDown := errors.New("llm down")
	model := &fakeLLM{err: llmDown}

	_, err := NewInquirySummaryAgent(model, testSettings).SummarizeInquiry(t.Context(), leakingTap())
	if !errors.Is(err, llmDown) {
		t.Errorf("err = %v, want it to wrap %v", err, llmDown)
	}
}

func TestSummarizeInquiryWithoutMessages(t *testing.T) {
	model := &fakeLLM{reply: "summary"}
	inq := leakingTap()
	inq.Messages = nil

	if _, err := NewInquirySummaryAgent(model, testSettings).SummarizeInquiry(t.Context(), inq); err == nil {
		t.Error("SummarizeInquiry succeeded, want an error")
	}
	if len(model.requests) != 0 {
		t.Errorf("LLM called %d times, want 0", len(model.requests))
	}
}

func TestTimeAgo(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{-time.Minute, "just now"},
		{30 * time.Second, "just now"},
		{time.Minute, "1 minute ago"},
		{5*time.Minute + 30*time.Second, "5 minutes ago"},
		{time.Hour, "1 hour ago"},
		{23 * time.Hour, "23 hours ago"},
		{24 * time.Hour, "1 day ago"},
		{3*24*time.Hour + 5*time.Hour, "3 days ago"},
	}
	for _, tt := range tests {
		if got := timeAgo(tt.d); got != tt.want {
			t.Errorf("timeAgo(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}
