package router

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGroupHandleFunc(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		method  string
		target  string
		want    int
	}{
		{"method and path match", "POST /items", http.MethodPost, "/api/items", http.StatusNoContent},
		{"other method is rejected", "POST /items", http.MethodGet, "/api/items", http.StatusMethodNotAllowed},
		{"no method matches GET", "/items", http.MethodGet, "/api/items", http.StatusNoContent},
		{"no method matches POST", "/items", http.MethodPost, "/api/items", http.StatusNoContent},
		{"path without the prefix is not found", "POST /items", http.MethodPost, "/items", http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			NewGroup(mux, "/api").HandleFunc(tt.pattern, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			})
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.target, nil))

			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}

func TestGroupsShareMux(t *testing.T) {
	mux := http.NewServeMux()
	for _, prefix := range []string{"/a", "/b"} {
		NewGroup(mux, prefix).HandleFunc("GET /items/{id}", func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(prefix + ":" + r.PathValue("id")))
		})
	}

	for target, want := range map[string]string{"/a/items/1": "/a:1", "/b/items/2": "/b:2"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if got := rec.Body.String(); got != want {
			t.Errorf("GET %s = %q, want %q", target, got, want)
		}
	}
}

func TestGroupHandleFuncPanicsWithoutLeadingSlash(t *testing.T) {
	for _, pattern := range []string{"items", "POST items", "POST ", ""} {
		t.Run(pattern, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("HandleFunc(%q) did not panic", pattern)
				}
			}()
			NewGroup(http.NewServeMux(), "/api").HandleFunc(pattern, func(http.ResponseWriter, *http.Request) {})
		})
	}
}
