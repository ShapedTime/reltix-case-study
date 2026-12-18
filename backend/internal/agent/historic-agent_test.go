package agent

import (
	"errors"
	"strings"
	"testing"
	"uuid"
)

func pastInquiries() []inquirySummary {
	return []inquirySummary{
		{
			InquiryID:                       uuid.New(),
			InquiryReference:                "R-24-0193",
			InquiryStatus:                   "waiting_on_tenant",
			InquiryLastMessageText:          "Since when is it leaking?",
			InquiryLastMessageCreatedAtDiff: "5 minutes ago",
			InquiryLastMessageSender:        "bot",
			InquiryCategory:                 "repair",
			Summary:                         "Leaking kitchen tap.",
		},
		{
			InquiryID:        uuid.New(),
			InquiryReference: "R-24-0201",
			InquiryStatus:    "resolved",
			InquiryCategory:  "general_info",
			Summary:          "Asked about quiet hours.",
		},
	}
}

func TestHistoricAgentMatch(t *testing.T) {
	inqs := pastInquiries()
	tests := []struct {
		name  string
		reply string
		want  uuid.UUID
	}{
		{"matching reference", "R-24-0201", inqs[1].InquiryID},
		{"no match", "none", uuid.Nil()},
		{"reference that was not given", "R-24-0999", uuid.Nil()},
		{"id instead of a reference", inqs[0].InquiryID.String(), uuid.Nil()},
		{"reference inside a sentence", "It is probably R-24-0193.", uuid.Nil()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := &fakeLLM{reply: tt.reply}
			got, err := NewHistoricAgent(model, testSettings).MatchMessageToPastInquiries(t.Context(), "since yesterday", inqs)
			if err != nil {
				t.Fatalf("MatchMessageToPastInquiries: %v", err)
			}
			if got != tt.want {
				t.Errorf("id = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestHistoricAgentRequest(t *testing.T) {
	inqs := pastInquiries()
	model := &fakeLLM{reply: "none"}

	if _, err := NewHistoricAgent(model, testSettings).MatchMessageToPastInquiries(t.Context(), "since yesterday", inqs); err != nil {
		t.Fatalf("MatchMessageToPastInquiries: %v", err)
	}

	if len(model.requests) != 1 {
		t.Fatalf("LLM called %d times, want 1", len(model.requests))
	}
	req := model.requests[0]
	if req.Settings != testSettings {
		t.Errorf("Settings = %+v, want %+v", req.Settings, testSettings)
	}
	if req.Instructions != historicInstructions {
		t.Errorf("Instructions = %q, want the historic instructions", req.Instructions)
	}
	for _, want := range []string{
		"message: since yesterday", "sent_at: ",
		"inquiry_reference: R-24-0193", "inquiry_status: waiting_on_tenant", "Since when is it leaking?", "Leaking kitchen tap.",
		"inquiry_reference: R-24-0201", "inquiry_status: resolved", "Asked about quiet hours.",
	} {
		if !strings.Contains(req.Input, want) {
			t.Errorf("input lacks %q:\n%s", want, req.Input)
		}
	}
	for _, inq := range inqs {
		if strings.Contains(req.Input, inq.InquiryID.String()) {
			t.Errorf("input contains the id of %s:\n%s", inq.InquiryReference, req.Input)
		}
	}
}

func TestHistoricAgentLLMFailure(t *testing.T) {
	llmDown := errors.New("llm down")

	got, err := NewHistoricAgent(&fakeLLM{err: llmDown}, testSettings).MatchMessageToPastInquiries(t.Context(), "since yesterday", pastInquiries())
	if !errors.Is(err, llmDown) {
		t.Errorf("err = %v, want it to wrap %v", err, llmDown)
	}
	if got != uuid.Nil() {
		t.Errorf("id = %v, want nil", got)
	}
}
