package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
)

// scriptedAgent matches and categorizes messages as told. As the process agent,
// it plays its turns in order, repeats the last one, and records the inquiries and
// tool results it gets. With an err, it fails once the turns are used up.
type scriptedAgent struct {
	match         uuid.UUID
	matchErr      error
	category      inquiry.Category
	categorizeErr error
	past          []inquiry.Inquiry // what the message was matched against
	categorized   bool

	turns     []llm.Turn
	err       error
	calls     int
	inquiries []inquiry.Inquiry
	tools     [][]llm.Tool // offered with each inquiry
	results   [][]llm.ToolResult
}

func (a *scriptedAgent) MatchMessageToPastInquiries(_ context.Context, _ string, inquiries []inquiry.Inquiry) (uuid.UUID, error) {
	a.past = inquiries
	return a.match, a.matchErr
}

func (a *scriptedAgent) CategorizeMessage(context.Context, string) (inquiry.Category, error) {
	a.categorized = true
	return a.category, a.categorizeErr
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
			inq := testInquiry

			got, err := New(agent, inquiries).respond(t.Context(), &inq)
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

	got, err := New(agent, inquiries).respond(t.Context(), &uncategorized)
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

	inq := testInquiry
	got, err := New(agent, &fakeInquiries{err: dbDown}).respond(t.Context(), &inq)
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
			inq := testInquiry
			_, err := New(&scriptedAgent{turns: turns, err: llmDown}, &fakeInquiries{}).respond(t.Context(), &inq)
			if !errors.Is(err, llmDown) {
				t.Errorf("err = %v, want it to wrap %v", err, llmDown)
			}
		})
	}
}

func TestRespondStopsAgentThatNeverReplies(t *testing.T) {
	agent := &scriptedAgent{turns: []llm.Turn{{ToolCalls: []llm.ToolCall{call(toolCheckMaintenanceCase, `{}`)}}}}

	inq := testInquiry
	if _, err := New(agent, &fakeInquiries{}).respond(t.Context(), &inq); err == nil {
		t.Error("respond succeeded, want an error")
	}
	if agent.calls != maxTurns {
		t.Errorf("agent called %d times, want %d", agent.calls, maxTurns)
	}
}

// flowInquiries is an inquiry service for one tenant. It records what is done to
// the inquiries, in order, and like the real one does nothing once ctx is done.
type flowInquiries struct {
	Inquiries // nil: the flow tests don't use the other methods

	recent []inquiry.Inquiry
	// When the manager replies, if they do: while the message is being matched, or
	// while the process agent works.
	repliesWhileMatching, repliesWhileProcessing bool

	listErr     error
	getErr      error
	caseErr     error
	escalateErr error
	failedSends int // how many sends fail before one works

	mu     sync.Mutex
	events []string
}

func (f *flowInquiries) record(ctx context.Context, format string, args ...any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, fmt.Sprintf(format, args...))
	return nil
}

func (f *flowInquiries) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.events)
}

func (f *flowInquiries) ListByTenant(_ context.Context, tenantID uuid.UUID, limit int) ([]inquiry.Inquiry, error) {
	if limit != recentInquiries {
		return nil, fmt.Errorf("asked for %d inquiries, want %d", limit, recentInquiries)
	}
	return f.recent, f.listErr
}

func (f *flowInquiries) Create(ctx context.Context, tenantID uuid.UUID, category inquiry.Category, text string) (inquiry.Inquiry, error) {
	inq := inquiry.Inquiry{
		ID:        uuid.New(),
		TenantID:  tenantID,
		Reference: "R-26-new",
		Category:  category,
		Status:    inquiry.StatusBotHandling,
		HandledBy: inquiry.HandledByBot,
		Messages:  []inquiry.Message{{Author: inquiry.AuthorTenant, Body: text}},
	}
	return inq, f.record(ctx, "create %q: %s", category, text)
}

func (f *flowInquiries) AppendMessage(ctx context.Context, scope inquiry.Scope, inquiryID uuid.UUID, author inquiry.Author, body string) (inquiry.Inquiry, error) {
	if scope != inquiry.AsTenant(testInquiry.TenantID) || inquiryID != testInquiry.ID {
		return inquiry.Inquiry{}, errs.ErrInquiryNotFound
	}
	i := slices.IndexFunc(f.recent, func(inq inquiry.Inquiry) bool { return inq.ID == inquiryID })
	inq := f.recent[i]
	if f.repliesWhileMatching {
		inq.HandledBy = inquiry.HandledByManager
	}
	inq.Messages = append(slices.Clip(inq.Messages), inquiry.Message{Author: author, Body: body})
	return inq, f.record(ctx, "append by %s: %s", author, body)
}

func (f *flowInquiries) Get(context.Context, inquiry.Scope, uuid.UUID) (inquiry.Inquiry, error) {
	if f.repliesWhileProcessing {
		return inquiry.Inquiry{HandledBy: inquiry.HandledByManager}, f.getErr
	}
	return inquiry.Inquiry{HandledBy: inquiry.HandledByBot}, f.getErr
}

func (f *flowInquiries) SendMessageToTenant(ctx context.Context, _ inquiry.Scope, _ uuid.UUID, author inquiry.Author, body string) (inquiry.Message, error) {
	if f.failedSends > 0 {
		f.failedSends--
		return inquiry.Message{}, errors.New("bot was blocked by the user")
	}
	return inquiry.Message{Author: author, Body: body}, f.record(ctx, "send by %s: %s", author, body)
}

func (f *flowInquiries) Escalate(ctx context.Context, _, _ uuid.UUID, reason inquiry.EscalationReason) error {
	if f.escalateErr != nil {
		return f.escalateErr
	}
	return f.record(ctx, "escalate: %s", reason)
}

func (f *flowInquiries) GetMaintenanceCase(context.Context, uuid.UUID, uuid.UUID) (inquiry.MaintenanceCase, error) {
	return inquiry.MaintenanceCase{}, errs.ErrMaintenanceCaseNotFound
}

func (f *flowInquiries) ResolveByBot(ctx context.Context, _, _ uuid.UUID) error {
	return f.record(ctx, "resolve")
}

func (f *flowInquiries) CreateMaintenanceCase(ctx context.Context, _, _ uuid.UUID, description string) (inquiry.MaintenanceCase, error) {
	if f.caseErr != nil {
		return inquiry.MaintenanceCase{}, f.caseErr
	}
	return inquiry.MaintenanceCase{}, f.record(ctx, "open case: %s", description)
}

func TestHandleMessage(t *testing.T) {
	const (
		text    = "it drips since Monday"
		holding = "send by system: " + holdingReply
	)
	down := errors.New("down")
	past := testInquiry
	past.Messages = []inquiry.Message{
		{Author: inquiry.AuthorTenant, Body: "kitchen tap is leaking"},
		{Author: inquiry.AuthorBot, Body: "Since when?"},
	}
	withManager := past
	withManager.HandledBy = inquiry.HandledByManager
	withManager.Status = inquiry.StatusWaitingOnTenant // the manager has answered
	llmFailed := past
	llmFailed.EscalationReason = inquiry.ReasonLLMUnavailable
	llmFailed.Status = inquiry.StatusNeedsManager
	resolved := past
	resolved.EscalationReason = inquiry.ReasonTenantAsked // from before it was resolved
	resolved.Status = inquiry.StatusResolved
	openCase := llm.Turn{Text: "A case is open.", ToolCalls: []llm.ToolCall{call(toolCreateMaintenanceCase, `{"description": "Tap leaks"}`)}}
	emergency := call(toolInvolveManager, `{"reason": "emergency"}`)

	tests := []struct {
		name            string
		agent           scriptedAgent
		inquiries       flowInquiries
		want            []string
		wantErr         bool
		wantCategorized bool
	}{
		{
			name:            "first message",
			agent:           scriptedAgent{category: inquiry.CategoryRepair, turns: []llm.Turn{{Text: "Where is it?"}}},
			want:            []string{`create "repair": ` + text, "send by bot: Where is it?"},
			wantCategorized: true,
		},
		{
			name:            "no inquiry matches",
			agent:           scriptedAgent{category: inquiry.CategoryGeneralInfo, turns: []llm.Turn{{Text: "At 22:00."}}},
			inquiries:       flowInquiries{recent: []inquiry.Inquiry{past}},
			want:            []string{`create "general_info": ` + text, "send by bot: At 22:00."},
			wantCategorized: true,
		},
		{
			name:            "no category fits",
			agent:           scriptedAgent{turns: []llm.Turn{{Text: "What is it about?"}}},
			want:            []string{`create "": ` + text, "send by bot: What is it about?"},
			wantCategorized: true,
		},
		{
			name:            "the categorizer finds an emergency",
			agent:           scriptedAgent{category: inquiry.CategoryEmergency, err: errors.New("must not be asked")},
			want:            []string{`create "emergency": ` + text, "send by system: " + emergencyReply},
			wantCategorized: true,
		},
		{
			name:            "emergency reply can't be sent",
			agent:           scriptedAgent{category: inquiry.CategoryEmergency, err: errors.New("must not be asked")},
			inquiries:       flowInquiries{failedSends: 1},
			want:            []string{`create "emergency": ` + text},
			wantErr:         true,
			wantCategorized: true,
		},
		{
			name:      "an inquiry matches",
			agent:     scriptedAgent{match: past.ID, turns: []llm.Turn{openCase}},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}},
			want:      []string{"append by tenant: " + text, "open case: Tap leaks", "send by bot: A case is open."},
		},
		{
			name:            "another tenant's inquiry counts as no match",
			agent:           scriptedAgent{match: uuid.New(), category: inquiry.CategoryRepair, turns: []llm.Turn{{Text: "Where is it?"}}},
			inquiries:       flowInquiries{recent: []inquiry.Inquiry{past}},
			want:            []string{`create "repair": ` + text, "send by bot: Where is it?"},
			wantCategorized: true,
		},
		{
			name:      "the manager has the inquiry",
			agent:     scriptedAgent{match: past.ID, err: errors.New("must not be asked")},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{withManager}},
			want:      []string{"append by tenant: " + text},
		},
		{
			name:      "the manager replies while the message is matched",
			agent:     scriptedAgent{match: past.ID, err: errors.New("must not be asked")},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}, repliesWhileMatching: true},
			want:      []string{"append by tenant: " + text},
		},
		{
			name:      "the manager replies while the bot works",
			agent:     scriptedAgent{match: past.ID, turns: []llm.Turn{{Text: "Where is it?"}}},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}, repliesWhileProcessing: true},
			want:      []string{"append by tenant: " + text},
		},
		{
			name:      "the bot involves the manager",
			agent:     scriptedAgent{match: past.ID, turns: []llm.Turn{{Text: "Leave the flat.", ToolCalls: []llm.ToolCall{emergency}}}},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}, repliesWhileProcessing: true}, // it looks the same as a reply
			want:      []string{"append by tenant: " + text, "escalate: emergency", "send by bot: Leave the flat."},
		},
		{
			name:      "the bot answers again after an LLM failure",
			agent:     scriptedAgent{match: past.ID, turns: []llm.Turn{{Text: "Tomorrow."}}},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{llmFailed}},
			want:      []string{"append by tenant: " + text, "send by bot: Tomorrow."},
		},
		{
			name:      "the bot resolves the inquiry",
			agent:     scriptedAgent{match: past.ID, turns: []llm.Turn{{Text: "Glad to hear it!", ToolCalls: []llm.ToolCall{call(toolResolveInquiry, `{}`)}}}},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}},
			want:      []string{"append by tenant: " + text, "resolve", "send by bot: Glad to hear it!"},
		},
		{
			name:      "the bot answers in a resolved inquiry",
			agent:     scriptedAgent{match: past.ID, turns: []llm.Turn{{Text: "You're welcome!"}}},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{resolved}},
			want:      []string{"append by tenant: " + text, "send by bot: You're welcome!"},
		},
		{
			name:      "process agent fails in an inquiry that was escalated and resolved",
			agent:     scriptedAgent{match: past.ID, err: down},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{resolved}},
			want:      []string{"append by tenant: " + text, "escalate: llm_unavailable", holding},
			wantErr:   true,
		},
		{
			name:      "the inquiry can't be read before sending",
			agent:     scriptedAgent{match: past.ID, turns: []llm.Turn{{Text: "Where is it?"}}},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}, getErr: down},
			want:      []string{"append by tenant: " + text, "escalate: reply_unavailable", holding},
			wantErr:   true,
		},
		{
			name:      "historic agent fails",
			agent:     scriptedAgent{matchErr: down},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}},
			want:      []string{`create "": ` + text, "escalate: llm_unavailable", holding},
			wantErr:   true,
		},
		{
			name:            "categorizer fails",
			agent:           scriptedAgent{categorizeErr: down},
			want:            []string{`create "": ` + text, "escalate: llm_unavailable", holding},
			wantErr:         true,
			wantCategorized: true,
		},
		{
			name:      "process agent fails",
			agent:     scriptedAgent{match: past.ID, err: down},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}},
			want:      []string{"append by tenant: " + text, "escalate: llm_unavailable", holding},
			wantErr:   true,
		},
		{
			name:      "tool fails",
			agent:     scriptedAgent{match: past.ID, turns: []llm.Turn{openCase}},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}, caseErr: down},
			want:      []string{"append by tenant: " + text, "escalate: llm_unavailable", holding},
			wantErr:   true,
		},
		{
			name:      "process agent fails after involving the manager",
			agent:     scriptedAgent{match: past.ID, turns: []llm.Turn{{ToolCalls: []llm.ToolCall{emergency}}}, err: down},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}},
			want:      []string{"append by tenant: " + text, "escalate: emergency", holding},
			wantErr:   true,
		},
		{
			name:      "reply can't be sent",
			agent:     scriptedAgent{match: past.ID, turns: []llm.Turn{{Text: "Where is it?"}}},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}, failedSends: 1},
			want:      []string{"append by tenant: " + text, "escalate: reply_unavailable", holding},
			wantErr:   true,
		},
		{
			name:      "reply can't be sent after involving the manager",
			agent:     scriptedAgent{match: past.ID, turns: []llm.Turn{{Text: "Leave the flat.", ToolCalls: []llm.ToolCall{emergency}}}},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}, failedSends: 1},
			want:      []string{"append by tenant: " + text, "escalate: emergency", holding},
			wantErr:   true,
		},
		{
			name:      "holding reply can't be sent either",
			agent:     scriptedAgent{match: past.ID, turns: []llm.Turn{{Text: "Where is it?"}}},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}, failedSends: 2},
			want:      []string{"append by tenant: " + text, "escalate: reply_unavailable"},
			wantErr:   true,
		},
		{
			name:      "no holding reply if the manager isn't told",
			agent:     scriptedAgent{match: past.ID, err: down},
			inquiries: flowInquiries{recent: []inquiry.Inquiry{past}, escalateErr: down},
			want:      []string{"append by tenant: " + text},
			wantErr:   true,
		},
		{
			name:      "history can't be loaded",
			inquiries: flowInquiries{listErr: down},
			wantErr:   true,
		},
	}
	for i := range tests {
		tt := &tests[i]
		t.Run(tt.name, func(t *testing.T) {
			err := New(&tt.agent, &tt.inquiries).handleMessage(t.Context(), testInquiry.TenantID, text)

			if (err != nil) != tt.wantErr {
				t.Errorf("err = %v, want an error: %v", err, tt.wantErr)
			}
			if !slices.Equal(tt.inquiries.events, tt.want) {
				t.Errorf("events = %q, want %q", tt.inquiries.events, tt.want)
			}
			if tt.agent.categorized != tt.wantCategorized {
				t.Errorf("categorized = %v, want %v", tt.agent.categorized, tt.wantCategorized)
			}
			if !reflect.DeepEqual(tt.agent.past, tt.inquiries.recent) {
				t.Errorf("matched against %v, want %v", tt.agent.past, tt.inquiries.recent)
			}
			for _, inq := range tt.agent.inquiries {
				if last := inq.Messages[len(inq.Messages)-1]; last.Author != inquiry.AuthorTenant || last.Body != text {
					t.Errorf("last message given to the process agent = %+v, want the tenant's new one", last)
				}
			}
		})
	}
}

// hangingAgent never gets an answer from its model.
type hangingAgent struct{ Agent }

func (hangingAgent) MatchMessageToPastInquiries(ctx context.Context, _ string, _ []inquiry.Inquiry) (uuid.UUID, error) {
	<-ctx.Done()
	return uuid.Nil(), ctx.Err()
}

func TestHandleMessageTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		inquiries := &flowInquiries{}
		start := time.Now()

		err := New(hangingAgent{}, inquiries).handleMessage(t.Context(), testInquiry.TenantID, "kitchen tap is leaking")

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want it to wrap %v", err, context.DeadlineExceeded)
		}
		if got := time.Since(start); got != agentTimeout {
			t.Errorf("gave up after %v, want %v", got, agentTimeout)
		}
		want := []string{`create "": kitchen tap is leaking`, "escalate: llm_unavailable", "send by system: " + holdingReply}
		if !slices.Equal(inquiries.events, want) {
			t.Errorf("events = %q, want %q", inquiries.events, want)
		}
	})
}

// slowAgent treats each message as new and answers it after a minute.
type slowAgent struct{ Agent }

func (slowAgent) MatchMessageToPastInquiries(context.Context, string, []inquiry.Inquiry) (uuid.UUID, error) {
	return uuid.Nil(), nil
}

func (slowAgent) CategorizeMessage(context.Context, string) (inquiry.Category, error) {
	return inquiry.CategoryRepair, nil
}

func (slowAgent) ProcessInquiry(_ context.Context, inq inquiry.Inquiry, _ []llm.Tool) (llm.Turn, error) {
	time.Sleep(time.Minute)
	return llm.Turn{Text: "re " + inq.Messages[0].Body}, nil
}

// A tenant's messages wait for each other, but not for another tenant's.
func TestIngestInboundMessageOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		inquiries := &flowInquiries{}
		svc := New(slowAgent{}, inquiries)
		tenantA, tenantB := uuid.New(), uuid.New()
		sentAfter := func(d time.Duration) []string {
			time.Sleep(d)
			synctest.Wait()
			events := slices.DeleteFunc(inquiries.recorded(), func(e string) bool { return !strings.HasPrefix(e, "send") })
			slices.Sort(events)
			return events
		}

		start := time.Now()
		svc.IngestInboundMessage(tenantA, "a1")
		svc.IngestInboundMessage(tenantA, "a2")
		svc.IngestInboundMessage(tenantB, "b1")
		if waited := time.Since(start); waited != 0 {
			t.Errorf("IngestInboundMessage waited %v for the messages to be handled", waited)
		}

		if got, want := sentAfter(90*time.Second), []string{"send by bot: re a1", "send by bot: re b1"}; !slices.Equal(got, want) {
			t.Errorf("sent in the first minute: %q, want %q", got, want)
		}
		if got, want := sentAfter(time.Minute), []string{"send by bot: re a1", "send by bot: re a2", "send by bot: re b1"}; !slices.Equal(got, want) {
			t.Errorf("sent in two minutes: %q, want %q", got, want)
		}

		// The queue was empty in between.
		svc.IngestInboundMessage(tenantA, "a3")
		if got := sentAfter(90 * time.Second); !slices.Contains(got, "send by bot: re a3") {
			t.Errorf("sent = %q, want it to contain the reply to a3", got)
		}
		if len(svc.queues) != 0 {
			t.Errorf("queues = %v, want none left", svc.queues)
		}
	})
}
