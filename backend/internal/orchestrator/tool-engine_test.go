package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

// fakeInquiries records the writes it gets and answers with mc and err.
type fakeInquiries struct {
	mc     inquiry.MaintenanceCase
	err    error
	writes []write
}

type write struct {
	tool                string
	tenantID, inquiryID uuid.UUID
	value               string // the reason or the description
}

func (f *fakeInquiries) Escalate(_ context.Context, tenantID, inquiryID uuid.UUID, reason inquiry.EscalationReason) error {
	f.writes = append(f.writes, write{toolInvolveManager, tenantID, inquiryID, string(reason)})
	return f.err
}

func (f *fakeInquiries) CreateMaintenanceCase(_ context.Context, tenantID, inquiryID uuid.UUID, description string) (inquiry.MaintenanceCase, error) {
	f.writes = append(f.writes, write{toolCreateMaintenanceCase, tenantID, inquiryID, description})
	return f.mc, f.err
}

func (f *fakeInquiries) GetMaintenanceCase(_ context.Context, tenantID, inquiryID uuid.UUID) (inquiry.MaintenanceCase, error) {
	if tenantID != testInquiry.TenantID || inquiryID != testInquiry.ID {
		return inquiry.MaintenanceCase{}, errors.New("asked for another inquiry's case")
	}
	return f.mc, f.err
}

var testInquiry = inquiry.Inquiry{ID: uuid.New(), TenantID: uuid.New(), Reference: "R-24-0193"}

func call(tool, arguments string) llm.ToolCall {
	return llm.ToolCall{ID: "call_" + tool, Name: tool, Arguments: json.RawMessage(arguments)}
}

func TestToolEngineActions(t *testing.T) {
	otherTenant := uuid.New().String()
	tests := []struct {
		name string
		call llm.ToolCall
		want string
	}{
		{"involve manager", call(toolInvolveManager, `{"reason": "tenant_asked"}`), "tenant_asked"},
		{"create case", call(toolCreateMaintenanceCase, `{"description": " Kitchen tap leaks. "}`), "Kitchen tap leaks."},
		{
			"another tenant's id is ignored",
			call(toolCreateMaintenanceCase, `{"description": "Kitchen tap leaks.", "tenant_id": "`+otherTenant+`", "inquiry_id": "`+otherTenant+`"}`),
			"Kitchen tap leaks.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inquiries := &fakeInquiries{}
			result, needsReply, err := NewToolEngine(inquiries).Run(t.Context(), testInquiry, tt.call)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if needsReply || result.IsError || result.CallID != tt.call.ID {
				t.Errorf("result = %+v, needs reply %v, want a success that needs no reply", result, needsReply)
			}
			want := []write{{tt.call.Name, testInquiry.TenantID, testInquiry.ID, tt.want}}
			if !reflect.DeepEqual(inquiries.writes, want) {
				t.Errorf("writes = %v, want %v", inquiries.writes, want)
			}
		})
	}
}

func TestToolEngineCheckMaintenanceCase(t *testing.T) {
	visit := time.Date(2030, 5, 17, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		inquiries fakeInquiries
		want      string
	}{
		{
			"scheduled",
			fakeInquiries{mc: inquiry.MaintenanceCase{Description: "Tap leaks", Status: inquiry.CaseScheduled, ScheduledFor: &visit}},
			"description: Tap leaks\nstatus: scheduled\nscheduled_for: \"2030-05-17\"\n",
		},
		{
			"open",
			fakeInquiries{mc: inquiry.MaintenanceCase{Description: "Tap leaks", Status: inquiry.CaseOpen}},
			"description: Tap leaks\nstatus: open\n",
		},
		{"no case", fakeInquiries{err: errs.ErrMaintenanceCaseNotFound}, "This inquiry has no maintenance case."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, needsReply, err := NewToolEngine(&tt.inquiries).Run(t.Context(), testInquiry, call(toolCheckMaintenanceCase, `{}`))
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !needsReply {
				t.Error("the model doesn't get to see the case")
			}
			if result.Content != tt.want || result.IsError {
				t.Errorf("result = %+v, want %q", result, tt.want)
			}
		})
	}
}

// Calls the model got wrong go back to it instead of failing.
func TestToolEngineRejectsWrongCalls(t *testing.T) {
	tests := []struct {
		name      string
		call      llm.ToolCall
		inquiries fakeInquiries
		want      string
	}{
		{"unknown tool", call("delete_inquiry", `{}`), fakeInquiries{}, "no such tool"},
		{"unknown reason", call(toolInvolveManager, `{"reason": "llm_unavailable"}`), fakeInquiries{}, "reason must be"},
		{"missing reason", call(toolInvolveManager, `{}`), fakeInquiries{}, "reason must be"},
		{"blank description", call(toolCreateMaintenanceCase, `{"description": "  "}`), fakeInquiries{}, "must not be empty"},
		{"wrong type", call(toolCreateMaintenanceCase, `{"description": 1}`), fakeInquiries{}, "not valid"},
		{
			"second case",
			call(toolCreateMaintenanceCase, `{"description": "Tap leaks"}`),
			fakeInquiries{err: errs.ErrMaintenanceCaseExists},
			"already has a maintenance case",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, needsReply, err := NewToolEngine(&tt.inquiries).Run(t.Context(), testInquiry, tt.call)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !needsReply || !result.IsError || result.CallID != tt.call.ID || !strings.Contains(result.Content, tt.want) {
				t.Errorf("result = %+v, needs reply %v, want an error for the model containing %q", result, needsReply, tt.want)
			}
		})
	}
}

func TestToolEngineFailure(t *testing.T) {
	dbDown := errors.New("database down")
	for _, c := range []llm.ToolCall{
		call(toolInvolveManager, `{"reason": "emergency"}`),
		call(toolCreateMaintenanceCase, `{"description": "Tap leaks"}`),
		call(toolCheckMaintenanceCase, `{}`),
	} {
		if _, _, err := NewToolEngine(&fakeInquiries{err: dbDown}).Run(t.Context(), testInquiry, c); !errors.Is(err, dbDown) {
			t.Errorf("%s: err = %v, want it to wrap %v", c.Name, err, dbDown)
		}
	}
}
