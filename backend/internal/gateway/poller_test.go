package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"uuid"
)

const testToken = "123:secret"

// fakeTelegram serves updates from the requested offset on, like the Bot API. It
// records the messages the bot sends, and rejects them if rejectSends is set.
type fakeTelegram struct {
	updates     []string // the update with id n is at index n-1
	rejectSends bool
	sent        []sentMessage
}

type sentMessage struct {
	ChatID int64  `json:"chat_id"`
	Text   string `json:"text"`
}

func (f *fakeTelegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/bot" + testToken + "/getUpdates":
		var params struct {
			Offset int64 `json:"offset"`
		}
		json.NewDecoder(r.Body).Decode(&params)
		first := min(max(int(params.Offset)-1, 0), len(f.updates))
		fmt.Fprintf(w, `{"ok": true, "result": [%s]}`, strings.Join(f.updates[first:], ","))
	case "/bot" + testToken + "/sendMessage":
		if f.rejectSends {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"ok": false, "error_code": 403, "description": "Forbidden: bot was blocked by the user"}`)
			return
		}
		var msg sentMessage
		json.NewDecoder(r.Body).Decode(&msg)
		f.sent = append(f.sent, msg)
		fmt.Fprint(w, `{"ok": true, "result": {}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"ok": false, "error_code": 404, "description": "Not Found"}`)
	}
}

func newPollingService(t *testing.T, telegram http.Handler, tenants TenantRecordsProvider, orchestrator Orchestrator) *Service {
	t.Helper()
	srv := httptest.NewServer(telegram)
	t.Cleanup(srv.Close)

	s := New(Config{TelegramBotToken: testToken}, tenants, orchestrator)
	s.telegram.baseURL = srv.URL
	return s
}

func TestPollOnce(t *testing.T) {
	tenant := uuid.New()

	tests := []struct {
		name        string
		update      string
		rejectSends bool
		wantCalls   []ingested
		wantSent    []sentMessage
	}{
		{
			name:      "known sender",
			update:    `{"update_id": 1, "message": {"from": {"id": 1001}, "chat": {"id": 1001, "type": "private"}, "text": "kitchen tap is leaking"}}`,
			wantCalls: []ingested{{tenant.String(), "kitchen tap is leaking"}},
		},
		{
			name:     "unknown sender",
			update:   `{"update_id": 1, "message": {"from": {"id": 2002}, "chat": {"id": 2002, "type": "private"}, "text": "hi"}}`,
			wantSent: []sentMessage{{2002, unknownSenderReply}},
		},
		{
			name:     "start command",
			update:   `{"update_id": 1, "message": {"from": {"id": 1001}, "chat": {"id": 1001, "type": "private"}, "text": "/start"}}`,
			wantSent: []sentMessage{{1001, greetingReply}},
		},
		{
			name:     "start command from an unknown sender",
			update:   `{"update_id": 1, "message": {"from": {"id": 2002}, "chat": {"id": 2002, "type": "private"}, "text": "/start"}}`,
			wantSent: []sentMessage{{2002, unknownSenderReply}},
		},
		{
			name:     "photo",
			update:   `{"update_id": 1, "message": {"from": {"id": 1001}, "chat": {"id": 1001, "type": "private"}, "photo": [{"file_id": "a"}]}}`,
			wantSent: []sentMessage{{1001, textOnlyReply}},
		},
		{
			name:   "group chat is ignored",
			update: `{"update_id": 1, "message": {"from": {"id": 1001}, "chat": {"id": -5, "type": "group"}, "text": "hi"}}`,
		},
		{
			name:        "failed reply doesn't hold up later messages",
			update:      `{"update_id": 1, "message": {"from": {"id": 2002}, "chat": {"id": 2002, "type": "private"}, "text": "hi"}}`,
			rejectSends: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			telegram := &fakeTelegram{updates: []string{tt.update}, rejectSends: tt.rejectSends}
			tenants := &fakeTenants{ids: map[string]uuid.UUID{"1001": tenant}}
			orchestrator := &fakeOrchestrator{}
			s := newPollingService(t, telegram, tenants, orchestrator)

			offset, err := s.pollOnce(t.Context(), 0)

			if err != nil {
				t.Fatalf("pollOnce: %v", err)
			}
			if offset != 2 {
				t.Errorf("offset = %d, want 2", offset)
			}
			if !slices.Equal(orchestrator.calls, tt.wantCalls) {
				t.Errorf("orchestrator got %q, want %q", orchestrator.calls, tt.wantCalls)
			}
			if !slices.Equal(telegram.sent, tt.wantSent) {
				t.Errorf("sent %v, want %v", telegram.sent, tt.wantSent)
			}
		})
	}
}

func TestPollOnceRetriesAfterFailedLookup(t *testing.T) {
	tenant := uuid.New()
	telegram := &fakeTelegram{updates: []string{
		`{"update_id": 1, "message": {"from": {"id": 1001}, "chat": {"id": 1001, "type": "private"}, "text": "first"}}`,
		`{"update_id": 2, "message": {"from": {"id": 1001}, "chat": {"id": 1001, "type": "private"}, "text": "second"}}`,
	}}
	tenants := &fakeTenants{ids: map[string]uuid.UUID{"1001": tenant}, err: errors.New("database down")}
	orchestrator := &fakeOrchestrator{}
	s := newPollingService(t, telegram, tenants, orchestrator)

	offset, err := s.pollOnce(t.Context(), 0)
	if err == nil {
		t.Fatal("pollOnce succeeded while the lookup fails, want an error")
	}
	tenants.err = nil
	if _, err := s.pollOnce(t.Context(), offset); err != nil {
		t.Fatalf("pollOnce: %v", err)
	}

	want := []ingested{{tenant.String(), "first"}, {tenant.String(), "second"}}
	if !slices.Equal(orchestrator.calls, want) {
		t.Errorf("orchestrator got %q, want %q", orchestrator.calls, want)
	}
}

func TestTelegramErrorsDoNotContainToken(t *testing.T) {
	rejecting := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"ok": false, "error_code": 401, "description": "Unauthorized"}`)
	})
	tests := []struct {
		name    string
		token   string
		baseURL string // empty keeps the fake server
		want    string
	}{
		{name: "rejected by Telegram", token: testToken, want: "Unauthorized"},
		{name: "unreachable", token: testToken, baseURL: "http://127.0.0.1:0", want: "dial"},
		{name: "malformed token", token: testToken + "\n", want: "invalid"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newPollingService(t, rejecting, &fakeTenants{}, &fakeOrchestrator{})
			s.telegram.token = tt.token
			if tt.baseURL != "" {
				s.telegram.baseURL = tt.baseURL
			}

			_, err := s.pollOnce(t.Context(), 0)

			if err == nil {
				t.Fatal("pollOnce succeeded, want an error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want it to contain %q", err, tt.want)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Errorf("error contains the token: %q", err)
			}
		})
	}
}
