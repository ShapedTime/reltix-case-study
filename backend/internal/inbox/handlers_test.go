package inbox

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/router"
)

var (
	managerID  = uuid.MustParse("a0000000-0000-4000-8000-000000000001")
	tenantID   = uuid.MustParse("b0000000-0000-4000-8000-000000000001")
	inquiryID  = uuid.MustParse("c0000000-0000-4000-8000-000000000001")
	messageID  = uuid.MustParse("d0000000-0000-4000-8000-000000000001")
	createdAt  = time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	tapInquiry = inquiry.Inquiry{
		ID:            inquiryID,
		Reference:     "R-26-1000",
		TenantID:      tenantID,
		Category:      inquiry.CategoryRepair,
		Status:        inquiry.StatusNeedsManager,
		CreatedAt:     createdAt,
		LastMessageAt: createdAt.Add(time.Minute),
		Messages: []inquiry.Message{
			{ID: messageID, Author: inquiry.AuthorTenant, Body: "kitchen tap is leaking", CreatedAt: createdAt},
		},
	}
)

// fakePlatform knows one manager with one tenant, or returns the errors that are
// set.
type fakePlatform struct {
	empty                   bool
	managersErr, tenantsErr error
}

func (f fakePlatform) ListManagers(context.Context) ([]inquiry.Manager, error) {
	if f.managersErr != nil || f.empty {
		return nil, f.managersErr
	}
	return []inquiry.Manager{{ID: managerID, Name: "Mia Keller"}}, nil
}

func (f fakePlatform) ListTenantsByManager(_ context.Context, id uuid.UUID) ([]inquiry.Tenant, error) {
	if f.tenantsErr != nil || id != managerID {
		return nil, f.tenantsErr
	}
	return []inquiry.Tenant{{ID: tenantID, Name: "Anna Schmidt"}}, nil
}

// fakeInquiries holds tapInquiry for managerID and nothing for anyone else, or
// returns err if it is set.
type fakeInquiries struct{ err error }

func (f fakeInquiries) ListByManager(_ context.Context, id uuid.UUID) ([]inquiry.Inquiry, error) {
	if f.err != nil || id != managerID {
		return nil, f.err
	}
	return []inquiry.Inquiry{tapInquiry}, nil
}

func (f fakeInquiries) Get(_ context.Context, scope inquiry.Scope, id uuid.UUID) (inquiry.Inquiry, error) {
	if f.err != nil {
		return inquiry.Inquiry{}, f.err
	}
	if scope != inquiry.AsManager(managerID) || id != inquiryID {
		return inquiry.Inquiry{}, fmt.Errorf("get inquiry: %w", errs.ErrInquiryNotFound)
	}
	return tapInquiry, nil
}

// SendMessageToTenant returns the message as saved. Like the real one, it fails if
// the context is cancelled.
func (f fakeInquiries) SendMessageToTenant(ctx context.Context, scope inquiry.Scope, id uuid.UUID, author inquiry.Author, body string) (inquiry.Message, error) {
	if f.err != nil || ctx.Err() != nil {
		return inquiry.Message{}, errors.Join(f.err, ctx.Err())
	}
	if scope != inquiry.AsManager(managerID) || id != inquiryID {
		return inquiry.Message{}, fmt.Errorf("send message to tenant: %w", errs.ErrInquiryNotFound)
	}
	return inquiry.Message{ID: messageID, Author: author, Body: body, CreatedAt: createdAt}, nil
}

func TestInbox(t *testing.T) {
	const (
		managers  = "/inbox/managers"
		inquiries = "/inbox/inquiries"
		detail    = "/inbox/inquiries/c0000000-0000-4000-8000-000000000001"
		reply     = detail + "/reply"

		fields = `"id":"c0000000-0000-4000-8000-000000000001","reference":"R-26-1000",` +
			`"tenant_id":"b0000000-0000-4000-8000-000000000001","tenant_name":"Anna Schmidt",` +
			`"category":"repair","status":"needs_manager",` +
			`"created_at":"2026-12-18T09:00:00Z","last_message_at":"2026-12-18T09:01:00Z"`
		messages = `[{"id":"d0000000-0000-4000-8000-000000000001","author":"tenant",` +
			`"body":"kitchen tap is leaking","created_at":"2026-12-18T09:00:00Z"}]`

		replyBody = `{"text":"I'll send someone"}`
		replied   = `{"id":"d0000000-0000-4000-8000-000000000001","author":"manager",` +
			`"body":"I'll send someone","created_at":"2026-12-18T09:00:00Z"}`
	)
	mia, other := managerID.String(), uuid.New().String()
	down := errors.New("database down")

	tests := []struct {
		name      string
		method    string // GET when empty
		target    string
		manager   string // X-Manager-ID, not sent when empty
		body      string
		platform  fakePlatform
		inquiries fakeInquiries
		want      int
		wantBody  string // checked only when set
	}{
		{name: "managers", target: managers, want: http.StatusOK, wantBody: `[{"id":"a0000000-0000-4000-8000-000000000001","name":"Mia Keller"}]`},
		{name: "no managers", target: managers, platform: fakePlatform{empty: true}, want: http.StatusOK, wantBody: `[]`},
		{name: "managers fail", target: managers, platform: fakePlatform{managersErr: down}, want: http.StatusInternalServerError, wantBody: "failed to list managers"},

		{name: "list", target: inquiries, manager: mia, want: http.StatusOK, wantBody: `[{` + fields + `}]`},
		{name: "list of another manager", target: inquiries, manager: other, want: http.StatusOK, wantBody: `[]`},
		{name: "list without manager", target: inquiries, want: http.StatusUnauthorized},
		{name: "list with malformed manager", target: inquiries, manager: "mia", want: http.StatusUnauthorized},
		{name: "list with nil manager", target: inquiries, manager: uuid.Nil().String(), want: http.StatusUnauthorized},
		{name: "list fails", target: inquiries, manager: mia, inquiries: fakeInquiries{err: down}, want: http.StatusInternalServerError, wantBody: "failed to list inquiries"},
		{name: "list tenant names fail", target: inquiries, manager: mia, platform: fakePlatform{tenantsErr: down}, want: http.StatusInternalServerError, wantBody: "failed to list inquiries"},
		{name: "list is read-only", method: http.MethodPost, target: inquiries, manager: mia, want: http.StatusMethodNotAllowed},

		{name: "get", target: detail, manager: mia, want: http.StatusOK, wantBody: `{` + fields + `,"messages":` + messages + `}`},
		{name: "get as another manager", target: detail, manager: other, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "get unknown id", target: inquiries + "/" + other, manager: mia, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "get malformed id", target: inquiries + "/1", manager: mia, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "get without manager", target: detail, want: http.StatusUnauthorized},
		{name: "get fails", target: detail, manager: mia, inquiries: fakeInquiries{err: down}, want: http.StatusInternalServerError, wantBody: "failed to get inquiry"},
		{name: "get tenant names fail", target: detail, manager: mia, platform: fakePlatform{tenantsErr: down}, want: http.StatusInternalServerError, wantBody: "failed to get inquiry"},
		{name: "get is read-only", method: http.MethodDelete, target: detail, manager: mia, want: http.StatusMethodNotAllowed},

		{name: "reply", method: http.MethodPost, target: reply, manager: mia, body: replyBody, want: http.StatusOK, wantBody: replied},
		{name: "reply as another manager", method: http.MethodPost, target: reply, manager: other, body: replyBody, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "reply to unknown id", method: http.MethodPost, target: inquiries + "/" + other + "/reply", manager: mia, body: replyBody, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "reply to malformed id", method: http.MethodPost, target: inquiries + "/1/reply", manager: mia, body: replyBody, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "reply without manager", method: http.MethodPost, target: reply, body: replyBody, want: http.StatusUnauthorized},
		{name: "reply with malformed JSON", method: http.MethodPost, target: reply, manager: mia, body: `{"text":`, want: http.StatusBadRequest, wantBody: "invalid JSON body"},
		{name: "reply with blank text", method: http.MethodPost, target: reply, manager: mia, body: `{"text":"  "}`, want: http.StatusBadRequest, wantBody: "text is required"},
		{name: "reply fails", method: http.MethodPost, target: reply, manager: mia, body: replyBody, inquiries: fakeInquiries{err: down}, want: http.StatusInternalServerError, wantBody: "failed to send the message"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			New(Config{}, tt.platform, tt.inquiries).RegisterRoutes(router.NewGroup(mux, "/inbox"))
			req := httptest.NewRequest(tt.method, tt.target, strings.NewReader(tt.body))
			if tt.manager != "" {
				req.Header.Set("X-Manager-ID", tt.manager)
			}
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
			if body := strings.TrimSpace(rec.Body.String()); tt.wantBody != "" && body != tt.wantBody {
				t.Errorf("body = %s\nwant   %s", body, tt.wantBody)
			}
			if got := rec.Header().Get("Content-Type"); rec.Code == http.StatusOK && got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
		})
	}
}

func TestReplyContinuesAfterClientDisconnects(t *testing.T) {
	mux := http.NewServeMux()
	New(Config{}, fakePlatform{}, fakeInquiries{}).RegisterRoutes(router.NewGroup(mux, "/inbox"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/inbox/inquiries/"+inquiryID.String()+"/reply", strings.NewReader(`{"text":"hi"}`))
	req.Header.Set("X-Manager-ID", managerID.String())
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestInboxAllowsFrontendOrigin(t *testing.T) {
	const origin = "http://localhost:5173"

	tests := []struct {
		name    string
		method  string
		target  string
		manager string // X-Manager-ID, not sent when empty
		want    int
	}{
		{"preflight for the list", http.MethodOptions, "/inbox/inquiries", "", http.StatusNoContent},
		{"preflight for an inquiry", http.MethodOptions, "/inbox/inquiries/" + inquiryID.String(), "", http.StatusNoContent},
		{"preflight for a reply", http.MethodOptions, "/inbox/inquiries/" + inquiryID.String() + "/reply", "", http.StatusNoContent},
		{"managers", http.MethodGet, "/inbox/managers", "", http.StatusOK},
		{"list", http.MethodGet, "/inbox/inquiries", managerID.String(), http.StatusOK},
		{"get", http.MethodGet, "/inbox/inquiries/" + inquiryID.String(), managerID.String(), http.StatusOK},
		{"error response", http.MethodGet, "/inbox/inquiries", "", http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			New(Config{FrontendOrigin: origin}, fakePlatform{}, fakeInquiries{}).RegisterRoutes(router.NewGroup(mux, "/inbox"))
			req := httptest.NewRequest(tt.method, tt.target, nil)
			if tt.manager != "" {
				req.Header.Set("X-Manager-ID", tt.manager)
			}
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != origin {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, origin)
			}
			if got := rec.Header().Get("Access-Control-Allow-Headers"); got != "X-Manager-ID, Content-Type" {
				t.Errorf("Access-Control-Allow-Headers = %q, want X-Manager-ID, Content-Type", got)
			}
		})
	}
}
