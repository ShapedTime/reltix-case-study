package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ShapedTime/reltix-case-study/backend/internal/router"
)

func newHandler(cfg Config) http.Handler {
	mux := http.NewServeMux()
	New(cfg).RegisterRoutes(router.NewGroup(mux, "/gateway"))
	return mux
}

func TestInbound(t *testing.T) {
	tests := []struct {
		name   string
		method string
		body   string
		want   int
	}{
		{"valid", http.MethodPost, `{"telegram_user_id": 1001, "text": "kitchen tap is leaking"}`, http.StatusAccepted},
		{"malformed JSON", http.MethodPost, `{"telegram_user_id":`, http.StatusBadRequest},
		{"missing sender", http.MethodPost, `{"text": "hi"}`, http.StatusBadRequest},
		{"blank text", http.MethodPost, `{"telegram_user_id": 1001, "text": "  "}`, http.StatusBadRequest},
		{"wrong method", http.MethodGet, "", http.StatusMethodNotAllowed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/gateway/inbound", strings.NewReader(tt.body))
			rec := httptest.NewRecorder()

			newHandler(Config{EnableInbound: true}).ServeHTTP(rec, req)

			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}

func TestInboundDisabled(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/gateway/inbound", strings.NewReader(`{"telegram_user_id": 1001, "text": "hi"}`))
	rec := httptest.NewRecorder()

	newHandler(Config{EnableInbound: false}).ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}
