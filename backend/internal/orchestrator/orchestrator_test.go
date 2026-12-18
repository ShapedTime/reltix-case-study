package orchestrator

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

// scriptedAgent plays its turns in order, repeats the last one, and records the
// inquiries and tool results it gets. With an err, it fails once the turns are
// used up.
type scriptedAgent struct {
	turns     []llm.Turn
	err       error
	calls     int
	inquiries []inquiry.Inquiry
	tools     [][]llm.Tool // offered with each inquiry
	results   [][]llm.ToolResult
}

func (a *scriptedAgent) ProcessInquiry(_ context.Context, inq inquiry.Inquiry, tools []llm.Tool) (llm.Turn, error) {
	a.inquiries = append(a.inquiries, inq)
	a.tools = append(a.tools, tools)
	return a.next()
}

func (a *scriptedAgent) ContinueInquiry(_ context.Context, _ llm.Turn, results []llm.ToolResult) (llm.Turn, error) {
	a.results = append(a.results, results)
	return a.next()
}

func (a *scriptedAgent) next() (llm.Turn, error) {
	a.calls++
	if a.calls > len(a.turns) {
		if a.err != nil {
			return llm.Turn{}, a.err
		}
		return a.turns[len(a.turns)-1], nil
	}
	return a.turns[a.calls-1], nil
}

func TestRespond(t *testing.T) {
	involve := call(toolInvolveManager, `{"reason": "bot_asked"}`)
	create := call(toolCreateMaintenanceCase, `{"description": "Tap leaks"}`)
	check := call(toolCheckMaintenanceCase, `{}`)

	tests := []struct {
		name        string
		turns       []llm.Turn
		want        string
		wantResults []int // how many tool results each further turn gets
		wantWrites  int
	}{
		{
			name:  "text only",
			turns: []llm.Turn{{Text: "Since when?"}},
			want:  "Since when?",
		},
		{
			name:       "action with text needs no second turn",
			turns:      []llm.Turn{{Text: "I've asked your manager.", ToolCalls: []llm.ToolCall{involve}}},
			want:       "I've asked your manager.",
			wantWrites: 1,
		},
		{
			name:        "action without text",
			turns:       []llm.Turn{{ToolCalls: []llm.ToolCall{create}}, {Text: "A case is open."}},
			want:        "A case is open.",
			wantResults: []int{1},
			wantWrites:  1,
		},
		{
			name:        "text next to a lookup is not the reply",
			turns:       []llm.Turn{{Text: "Let me check.", ToolCalls: []llm.ToolCall{check}}, {Text: "Tomorrow."}},
			want:        "Tomorrow.",
			wantResults: []int{1},
		},
		{
			name:        "lookup next to an action returns both results",
			turns:       []llm.Turn{{Text: "One moment.", ToolCalls: []llm.ToolCall{check, involve}}, {Text: "Your manager will reply."}},
			want:        "Your manager will reply.",
			wantResults: []int{2},
			wantWrites:  1,
		},
		{
			name: "wrong call is corrected",
			turns: []llm.Turn{
				{Text: "A case is open.", ToolCalls: []llm.ToolCall{call(toolCreateMaintenanceCase, `{"description": ""}`)}},
				{Text: "Now it is open.", ToolCalls: []llm.ToolCall{create}},
			},
			want:        "Now it is open.",
			wantResults: []int{1},
			wantWrites:  1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agent := &scriptedAgent{turns: tt.turns}
			inquiries := &fakeInquiries{}

			got, err := New(agent, inquiries).respond(t.Context(), testInquiry)
			if err != nil {
				t.Fatalf("respond: %v", err)
			}
			if got != tt.want {
				t.Errorf("reply = %q, want %q", got, tt.want)
			}
			if agent.calls != len(tt.turns) {
				t.Errorf("agent called %d times, want %d", agent.calls, len(tt.turns))
			}
			if len(agent.results) != len(tt.wantResults) {
				t.Fatalf("agent got results %d times, want %d", len(agent.results), len(tt.wantResults))
			}
			for i, want := range tt.wantResults {
				if len(agent.results[i]) != want {
					t.Errorf("turn %d got %d results, want %d", i+2, len(agent.results[i]), want)
				}
			}
			if len(inquiries.writes) != tt.wantWrites {
				t.Errorf("writes = %v, want %d", inquiries.writes, tt.wantWrites)
			}
		})
	}
}

// Once the category is set, the message is processed again from the start, with
// the instructions and tools of that category.
func TestRespondStartsOverWithNewCategory(t *testing.T) {
	uncategorized := testInquiry
	uncategorized.Category = ""
	agent := &scriptedAgent{turns: []llm.Turn{
		{Text: "Not for the tenant.", ToolCalls: []llm.ToolCall{call(toolUpdateCategory, `{"category": "repair"}`)}},
		{Text: "Since when is it leaking?"},
	}}
	inquiries := &fakeInquiries{}

	got, err := New(agent, inquiries).respond(t.Context(), uncategorized)
	if err != nil {
		t.Fatalf("respond: %v", err)
	}
	if want := "Since when is it leaking?"; got != want {
		t.Errorf("reply = %q, want %q", got, want)
	}
	wantWrites := []write{{toolUpdateCategory, testInquiry.TenantID, testInquiry.ID, "repair"}}
	if !reflect.DeepEqual(inquiries.writes, wantWrites) {
		t.Errorf("writes = %v, want %v", inquiries.writes, wantWrites)
	}

	if len(agent.results) != 0 {
		t.Errorf("the old conversation went on with %v", agent.results)
	}
	if len(agent.inquiries) != 2 {
		t.Fatalf("inquiry processed %d times, want 2", len(agent.inquiries))
	}
	if got := agent.inquiries[1].Category; got != inquiry.CategoryRepair {
		t.Errorf("category the second time = %q, want repair", got)
	}
	for i, want := range [][]llm.Tool{toolsFor(""), toolsFor(inquiry.CategoryRepair)} {
		if !reflect.DeepEqual(agent.tools[i], want) {
			t.Errorf("tools of call %d = %v, want %v", i+1, agent.tools[i], want)
		}
	}
}

func TestRespondToolFailure(t *testing.T) {
	dbDown := errors.New("database down")
	agent := &scriptedAgent{turns: []llm.Turn{{
		Text:      "I've opened a case.",
		ToolCalls: []llm.ToolCall{call(toolCreateMaintenanceCase, `{"description": "Tap leaks"}`)},
	}}}

	got, err := New(agent, &fakeInquiries{err: dbDown}).respond(t.Context(), testInquiry)
	if !errors.Is(err, dbDown) {
		t.Errorf("err = %v, want it to wrap %v", err, dbDown)
	}
	if got != "" {
		t.Errorf("reply = %q, want none: the case was not opened", got)
	}
	if agent.calls != 1 {
		t.Errorf("agent called %d times, want 1", agent.calls)
	}
}

func TestRespondAgentFailure(t *testing.T) {
	llmDown := errors.New("llm down")
	for name, turns := range map[string][]llm.Turn{
		"first turn":   nil,
		"after a tool": {{ToolCalls: []llm.ToolCall{call(toolCheckMaintenanceCase, `{}`)}}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := New(&scriptedAgent{turns: turns, err: llmDown}, &fakeInquiries{}).respond(t.Context(), testInquiry)
			if !errors.Is(err, llmDown) {
				t.Errorf("err = %v, want it to wrap %v", err, llmDown)
			}
		})
	}
}

func TestRespondStopsAgentThatNeverReplies(t *testing.T) {
	agent := &scriptedAgent{turns: []llm.Turn{{ToolCalls: []llm.ToolCall{call(toolCheckMaintenanceCase, `{}`)}}}}

	if _, err := New(agent, &fakeInquiries{}).respond(t.Context(), testInquiry); err == nil {
		t.Error("respond succeeded, want an error")
	}
	if agent.calls != maxTurns {
		t.Errorf("agent called %d times, want %d", agent.calls, maxTurns)
	}
}
