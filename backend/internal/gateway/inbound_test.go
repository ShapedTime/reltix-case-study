package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
	"github.com/ShapedTime/reltix-case-study/backend/internal/router"
)

// fakeTenants resolves the external ids in ids, or returns err if it is set. It
// records what it was asked for.
type fakeTenants struct {
	ids map[string]uuid.UUID
	err error

	gotExternalID, gotChannel string
}

func (f *fakeTenants) GetTenantIDByExternalID(_ context.Context, externalID string, channel string) (uuid.UUID, error) {
	f.gotExternalID, f.gotChannel = externalID, channel
	if f.err != nil {
		return uuid.Nil(), f.err
	}
	id, ok := f.ids[externalID]
	if !ok {
		return uuid.Nil(), errs.ErrTenantNotFound
	}
	return id, nil
}

func (f *fakeTenants) GetExternalIDByTenantID(_ context.Context, tenantID uuid.UUID, channel string) (string, error) {
	f.gotChannel = channel
	if f.err != nil {
		return "", f.err
	}
	for externalID, id := range f.ids {
		if id == tenantID {
			return externalID, nil
		}
	}
	return "", errs.ErrTenantNotFound
}

// fakeOrchestrator records the messages it receives and returns err.
type fakeOrchestrator struct {
	err   error
	calls []ingested
}

type ingested struct {
	tenantID uuid.UUID
	text     string
}

func (f *fakeOrchestrator) IngestInboundMessage(tenantID uuid.UUID, text string) {
	f.calls = append(f.calls, ingested{tenantID, text})
}

func newHandler(cfg Config, tenants TenantRecordsProvider, orchestrator Orchestrator) http.Handler {
	mux := http.NewServeMux()
	New(cfg, tenants, orchestrator).RegisterRoutes(router.NewGroup(mux, "/gateway"))
	return mux
}

func TestInbound(t *testing.T) {
	tenant := uuid.New()
	const valid = `{"telegram_user_id": 1001, "text": "kitchen tap is leaking"}`
	ingestedValid := []ingested{{tenant, "kitchen tap is leaking"}}

	tests := []struct {
		name       string
		method     string
		body       string
		tenantsErr error
		orchErr    error
		want       int
		wantBody   string // checked only when set
		wantCalls  []ingested
	}{
		{name: "valid", method: http.MethodPost, body: valid, want: http.StatusAccepted, wantCalls: ingestedValid},
		{name: "malformed JSON", method: http.MethodPost, body: `{"telegram_user_id":`, want: http.StatusBadRequest},
		{name: "missing sender", method: http.MethodPost, body: `{"text": "hi"}`, want: http.StatusBadRequest},
		{name: "blank text", method: http.MethodPost, body: `{"telegram_user_id": 1001, "text": "  "}`, want: http.StatusBadRequest},
		{name: "wrong method", method: http.MethodGet, want: http.StatusMethodNotAllowed},
		{name: "unknown sender", method: http.MethodPost, body: `{"telegram_user_id": 2002, "text": "hi"}`, want: http.StatusOK, wantBody: unknownSenderReply},
		{name: "start command", method: http.MethodPost, body: `{"telegram_user_id": 1001, "text": "/start"}`, want: http.StatusOK, wantBody: greetingReply},
		{name: "tenant lookup fails", method: http.MethodPost, body: valid, tenantsErr: errors.New("database down"), want: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tenants := &fakeTenants{ids: map[string]uuid.UUID{"1001": tenant}, err: tt.tenantsErr}
			orchestrator := &fakeOrchestrator{err: tt.orchErr}
			req := httptest.NewRequest(tt.method, "/gateway/inbound", strings.NewReader(tt.body))
			rec := httptest.NewRecorder()

			newHandler(Config{EnableInbound: true}, tenants, orchestrator).ServeHTTP(rec, req)

			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
			if tt.wantBody != "" && rec.Body.String() != tt.wantBody {
				t.Errorf("body = %q, want %q", rec.Body.String(), tt.wantBody)
			}
			if !slices.Equal(orchestrator.calls, tt.wantCalls) {
				t.Errorf("orchestrator got %v, want %v", orchestrator.calls, tt.wantCalls)
			}
		})
	}
}

func TestInboundLooksUpTelegramIdentity(t *testing.T) {
	tenants := &fakeTenants{}
	req := httptest.NewRequest(http.MethodPost, "/gateway/inbound", strings.NewReader(`{"telegram_user_id": 1001, "text": "hi"}`))
	rec := httptest.NewRecorder()

	newHandler(Config{EnableInbound: true}, tenants, &fakeOrchestrator{}).ServeHTTP(rec, req)

	if tenants.gotExternalID != "1001" || tenants.gotChannel != "telegram" {
		t.Errorf("looked up (%q, %q), want (%q, %q)", tenants.gotExternalID, tenants.gotChannel, "1001", "telegram")
	}
}

func TestInboundDisabled(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/gateway/inbound", strings.NewReader(`{"telegram_user_id": 1001, "text": "hi"}`))
	rec := httptest.NewRecorder()

	newHandler(Config{EnableInbound: false}, &fakeTenants{}, &fakeOrchestrator{}).ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}
