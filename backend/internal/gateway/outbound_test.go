package gateway

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
)

func TestSendMessageToTenant(t *testing.T) {
	tenant := uuid.New()
	down := errors.New("database down")

	tests := []struct {
		name        string
		to          uuid.UUID
		tenantsErr  error
		rejectSends bool
		wantErr     error  // checked with errors.Is when set
		wantErrText string // checked when set
		wantSent    []sentMessage
	}{
		{name: "known tenant", to: tenant, wantSent: []sentMessage{{1001, "I'll send someone"}}},
		{name: "unknown tenant", to: uuid.New(), wantErr: errs.ErrTenantNotFound},
		{name: "lookup fails", to: tenant, tenantsErr: down, wantErr: down},
		{name: "rejected by Telegram", to: tenant, rejectSends: true, wantErrText: "bot was blocked by the user"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			telegram := &fakeTelegram{rejectSends: tt.rejectSends}
			tenants := &fakeTenants{ids: map[string]uuid.UUID{"1001": tenant, "1002": uuid.New()}, err: tt.tenantsErr}
			s := newPollingService(t, telegram, tenants, &fakeOrchestrator{})

			err := s.SendMessageToTenant(t.Context(), tt.to, "I'll send someone")

			switch {
			case tt.wantErr != nil:
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("err = %v, want %v", err, tt.wantErr)
				}
			case tt.wantErrText != "":
				if err == nil || !strings.Contains(err.Error(), tt.wantErrText) {
					t.Errorf("err = %v, want it to contain %q", err, tt.wantErrText)
				}
			case err != nil:
				t.Errorf("SendMessageToTenant: %v", err)
			}
			if tenants.gotChannel != "telegram" {
				t.Errorf("looked up channel %q, want telegram", tenants.gotChannel)
			}
			if !slices.Equal(telegram.sent, tt.wantSent) {
				t.Errorf("sent %v, want %v", telegram.sent, tt.wantSent)
			}
		})
	}
}

func TestSendMessageToTenantWithoutToken(t *testing.T) {
	telegram := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("called Telegram: %s", r.URL.Path)
	})
	tenant := uuid.New()
	s := newPollingService(t, telegram, &fakeTenants{ids: map[string]uuid.UUID{"1001": tenant}}, &fakeOrchestrator{})
	s.cfg.TelegramBotToken = ""

	if err := s.SendMessageToTenant(t.Context(), tenant, "I'll send someone"); err != nil {
		t.Errorf("SendMessageToTenant: %v", err)
	}
}
