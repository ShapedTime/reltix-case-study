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
	caseID     = uuid.MustParse("e0000000-0000-4000-8000-000000000001")
	createdAt  = time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	tapInquiry = inquiry.Inquiry{
		ID:               inquiryID,
		Reference:        "R-26-1000",
		TenantID:         tenantID,
		Category:         inquiry.CategoryRepair,
		Status:           inquiry.StatusNeedsManager,
		HandledBy:        inquiry.HandledByManager,
		EscalationReason: inquiry.ReasonTenantAsked,
		CreatedAt:        createdAt,
		LastMessageAt:    createdAt.Add(time.Minute),
		Messages: []inquiry.Message{
			{ID: messageID, Author: inquiry.AuthorTenant, Body: "kitchen tap is leaking", CreatedAt: createdAt},
		},
	}
)

// tapCase is the case of tapInquiry.
func tapCase(status inquiry.CaseStatus, scheduledFor *time.Time) inquiry.MaintenanceCase {
	return inquiry.MaintenanceCase{ID: caseID, TenantID: tenantID, Description: "Kitchen tap leaks", Status: status, ScheduledFor: scheduledFor}
}

// fakePlatform knows one manager with one tenant, who has tapCase, or returns the
// errors that are set.
type fakePlatform struct {
	empty                             bool
	managersErr, tenantsErr, casesErr error
}

func (f fakePlatform) ListMaintenanceCasesByManager(_ context.Context, id uuid.UUID) ([]inquiry.MaintenanceCase, error) {
	if f.casesErr != nil || id != managerID {
		return nil, f.casesErr
	}
	return []inquiry.MaintenanceCase{tapCase(inquiry.CaseOpen, nil)}, nil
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
// returns err if it is set. Its case is open unless noCase or caseErr is set.
type fakeInquiries struct {
	err                error
	noCase             bool
	caseErr            error
	notificationFailed bool
}

func (f fakeInquiries) GetMaintenanceCase(_ context.Context, tenant, id uuid.UUID) (inquiry.MaintenanceCase, error) {
	if f.caseErr != nil {
		return inquiry.MaintenanceCase{}, f.caseErr
	}
	if f.noCase || tenant != tenantID || id != inquiryID {
		return inquiry.MaintenanceCase{}, fmt.Errorf("get maintenance case: %w", errs.ErrMaintenanceCaseNotFound)
	}
	return tapCase(inquiry.CaseOpen, nil), nil
}

// UpdateMaintenanceCase returns the case as updated. Like the real one, it fails
// if the context is cancelled.
func (f fakeInquiries) UpdateMaintenanceCase(ctx context.Context, manager, id uuid.UUID, status inquiry.CaseStatus, scheduledFor *time.Time) (inquiry.MaintenanceCase, bool, error) {
	if f.caseErr != nil || ctx.Err() != nil {
		return inquiry.MaintenanceCase{}, false, errors.Join(f.caseErr, ctx.Err())
	}
	if manager != managerID || id != caseID {
		return inquiry.MaintenanceCase{}, false, fmt.Errorf("update maintenance case: %w", errs.ErrMaintenanceCaseNotFound)
	}
	return tapCase(status, scheduledFor), f.notificationFailed, nil
}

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

// Resolve only accepts the time of tapInquiry's latest message.
func (f fakeInquiries) Resolve(_ context.Context, manager, id uuid.UUID, lastMessageAt time.Time) error {
	if f.err != nil {
		return f.err
	}
	if manager != managerID || id != inquiryID {
		return fmt.Errorf("resolve inquiry: %w", errs.ErrInquiryNotFound)
	}
	if !lastMessageAt.Equal(tapInquiry.LastMessageAt) {
		return fmt.Errorf("resolve inquiry: %w", errs.ErrInquiryChanged)
	}
	return nil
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
		cases     = "/inbox/maintenance-cases"
		oneCase   = "/inbox/maintenance-cases/e0000000-0000-4000-8000-000000000001"

		fields = `"id":"c0000000-0000-4000-8000-000000000001","reference":"R-26-1000",` +
			`"tenant_id":"b0000000-0000-4000-8000-000000000001","tenant_name":"Anna Schmidt",` +
			`"category":"repair","status":"needs_manager","handled_by":"manager","escalation_reason":"tenant_asked",` +
			`"created_at":"2026-12-18T09:00:00Z","last_message_at":"2026-12-18T09:01:00Z"`
		messages = `[{"id":"d0000000-0000-4000-8000-000000000001","author":"tenant",` +
			`"body":"kitchen tap is leaking","created_at":"2026-12-18T09:00:00Z"}]`

		resolve = `{"status":"resolved","last_message_at":"2026-12-18T09:01:00Z"}`

		replyBody = `{"text":"I'll send someone"}`
		replied   = `{"id":"d0000000-0000-4000-8000-000000000001","author":"manager",` +
			`"body":"I'll send someone","created_at":"2026-12-18T09:00:00Z"}`

		caseFields = `"id":"e0000000-0000-4000-8000-000000000001","tenant_name":"Anna Schmidt","description":"Kitchen tap leaks",`
		openCase   = `{` + caseFields + `"status":"open","scheduled_for":null}`
		schedule   = `{"status":"scheduled","scheduled_for":"2026-12-20"}`
		done       = `{"status":"done"}`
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

		{name: "get", target: detail, manager: mia, want: http.StatusOK, wantBody: `{` + fields + `,"messages":` + messages + `,"maintenance_case":` + openCase + `}`},
		{name: "get without a case", target: detail, manager: mia, inquiries: fakeInquiries{noCase: true}, want: http.StatusOK, wantBody: `{` + fields + `,"messages":` + messages + `,"maintenance_case":null}`},
		{name: "get case fails", target: detail, manager: mia, inquiries: fakeInquiries{caseErr: down}, want: http.StatusInternalServerError, wantBody: "failed to get inquiry"},
		{name: "get as another manager", target: detail, manager: other, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "get unknown id", target: inquiries + "/" + other, manager: mia, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "get malformed id", target: inquiries + "/1", manager: mia, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "get without manager", target: detail, want: http.StatusUnauthorized},
		{name: "get fails", target: detail, manager: mia, inquiries: fakeInquiries{err: down}, want: http.StatusInternalServerError, wantBody: "failed to get inquiry"},
		{name: "get tenant names fail", target: detail, manager: mia, platform: fakePlatform{tenantsErr: down}, want: http.StatusInternalServerError, wantBody: "failed to get inquiry"},
		{name: "get is read-only", method: http.MethodDelete, target: detail, manager: mia, want: http.StatusMethodNotAllowed},

		{name: "resolve", method: http.MethodPatch, target: detail, manager: mia, body: resolve, want: http.StatusNoContent},
		{name: "resolve with a new message", method: http.MethodPatch, target: detail, manager: mia, body: `{"status":"resolved","last_message_at":"2026-12-18T09:00:00Z"}`, want: http.StatusConflict, wantBody: "the inquiry has a new message"},
		{name: "resolve without the latest message", method: http.MethodPatch, target: detail, manager: mia, body: `{"status":"resolved"}`, want: http.StatusBadRequest, wantBody: "last_message_at is required"},
		{name: "set another status", method: http.MethodPatch, target: detail, manager: mia, body: `{"status":"bot_handling","last_message_at":"2026-12-18T09:01:00Z"}`, want: http.StatusBadRequest, wantBody: "status must be resolved"},
		{name: "resolve with malformed JSON", method: http.MethodPatch, target: detail, manager: mia, body: `{"status":`, want: http.StatusBadRequest, wantBody: "invalid JSON body"},
		{name: "resolve as another manager", method: http.MethodPatch, target: detail, manager: other, body: resolve, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "resolve malformed id", method: http.MethodPatch, target: inquiries + "/1", manager: mia, body: resolve, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "resolve without manager", method: http.MethodPatch, target: detail, body: resolve, want: http.StatusUnauthorized},
		{name: "resolve fails", method: http.MethodPatch, target: detail, manager: mia, body: resolve, inquiries: fakeInquiries{err: down}, want: http.StatusInternalServerError, wantBody: "failed to resolve the inquiry"},

		{name: "reply", method: http.MethodPost, target: reply, manager: mia, body: replyBody, want: http.StatusOK, wantBody: replied},
		{name: "reply as another manager", method: http.MethodPost, target: reply, manager: other, body: replyBody, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "reply to unknown id", method: http.MethodPost, target: inquiries + "/" + other + "/reply", manager: mia, body: replyBody, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "reply to malformed id", method: http.MethodPost, target: inquiries + "/1/reply", manager: mia, body: replyBody, want: http.StatusNotFound, wantBody: "inquiry not found"},
		{name: "reply without manager", method: http.MethodPost, target: reply, body: replyBody, want: http.StatusUnauthorized},
		{name: "reply with malformed JSON", method: http.MethodPost, target: reply, manager: mia, body: `{"text":`, want: http.StatusBadRequest, wantBody: "invalid JSON body"},
		{name: "reply with blank text", method: http.MethodPost, target: reply, manager: mia, body: `{"text":"  "}`, want: http.StatusBadRequest, wantBody: "text is required"},
		{name: "reply fails", method: http.MethodPost, target: reply, manager: mia, body: replyBody, inquiries: fakeInquiries{err: down}, want: http.StatusInternalServerError, wantBody: "failed to send the message"},

		{name: "cases", target: cases, manager: mia, want: http.StatusOK, wantBody: `[` + openCase + `]`},
		{name: "cases of another manager", target: cases, manager: other, want: http.StatusOK, wantBody: `[]`},
		{name: "cases without manager", target: cases, want: http.StatusUnauthorized},
		{name: "cases fail", target: cases, manager: mia, platform: fakePlatform{casesErr: down}, want: http.StatusInternalServerError, wantBody: "failed to list maintenance cases"},
		{name: "cases tenant names fail", target: cases, manager: mia, platform: fakePlatform{tenantsErr: down}, want: http.StatusInternalServerError, wantBody: "failed to list maintenance cases"},

		{name: "schedule", method: http.MethodPatch, target: oneCase, manager: mia, body: schedule, want: http.StatusOK, wantBody: `{` + caseFields + `"status":"scheduled","scheduled_for":"2026-12-20","notification_failed":false}`},
		{name: "schedule in the past", method: http.MethodPatch, target: oneCase, manager: mia, body: `{"status":"scheduled","scheduled_for":"2020-01-31"}`, want: http.StatusOK},
		{name: "schedule, tenant not told", method: http.MethodPatch, target: oneCase, manager: mia, body: schedule, inquiries: fakeInquiries{notificationFailed: true}, want: http.StatusOK, wantBody: `{` + caseFields + `"status":"scheduled","scheduled_for":"2026-12-20","notification_failed":true}`},
		{name: "cancel", method: http.MethodPatch, target: oneCase, manager: mia, body: `{"status":"cancelled","scheduled_for":null}`, want: http.StatusOK, wantBody: `{` + caseFields + `"status":"cancelled","scheduled_for":null,"notification_failed":false}`},
		{name: "done", method: http.MethodPatch, target: oneCase, manager: mia, body: done, want: http.StatusOK, wantBody: `{` + caseFields + `"status":"done","scheduled_for":null,"notification_failed":false}`},
		{name: "reopen", method: http.MethodPatch, target: oneCase, manager: mia, body: `{"status":"open"}`, want: http.StatusBadRequest, wantBody: "status must be scheduled, cancelled or done"},
		{name: "unknown case status", method: http.MethodPatch, target: oneCase, manager: mia, body: `{"status":"paused"}`, want: http.StatusBadRequest, wantBody: "status must be scheduled, cancelled or done"},
		{name: "schedule without date", method: http.MethodPatch, target: oneCase, manager: mia, body: `{"status":"scheduled"}`, want: http.StatusBadRequest, wantBody: "scheduled_for must be a date like 2026-12-20"},
		{name: "schedule on an impossible date", method: http.MethodPatch, target: oneCase, manager: mia, body: `{"status":"scheduled","scheduled_for":"2026-02-30"}`, want: http.StatusBadRequest, wantBody: "scheduled_for must be a date like 2026-12-20"},
		{name: "done with a date", method: http.MethodPatch, target: oneCase, manager: mia, body: `{"status":"done","scheduled_for":"2026-12-20"}`, want: http.StatusBadRequest, wantBody: "scheduled_for is only for the status scheduled"},
		{name: "update case with malformed JSON", method: http.MethodPatch, target: oneCase, manager: mia, body: `{"status":`, want: http.StatusBadRequest, wantBody: "invalid JSON body"},
		{name: "update case as another manager", method: http.MethodPatch, target: oneCase, manager: other, body: done, want: http.StatusNotFound, wantBody: "maintenance case not found"},
		{name: "update unknown case", method: http.MethodPatch, target: cases + "/" + other, manager: mia, body: done, want: http.StatusNotFound, wantBody: "maintenance case not found"},
		{name: "update malformed case id", method: http.MethodPatch, target: cases + "/1", manager: mia, body: done, want: http.StatusNotFound, wantBody: "maintenance case not found"},
		{name: "update case without manager", method: http.MethodPatch, target: oneCase, body: done, want: http.StatusUnauthorized},
		{name: "update case fails", method: http.MethodPatch, target: oneCase, manager: mia, body: done, inquiries: fakeInquiries{caseErr: down}, want: http.StatusInternalServerError, wantBody: "failed to update the maintenance case"},
		{name: "update case tenant names fail", method: http.MethodPatch, target: oneCase, manager: mia, body: done, platform: fakePlatform{tenantsErr: down}, want: http.StatusInternalServerError, wantBody: "failed to update the maintenance case"},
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

func TestWritesContinueAfterClientDisconnects(t *testing.T) {
	for name, tt := range map[string]struct{ method, target, body string }{
		"reply":       {http.MethodPost, "/inbox/inquiries/" + inquiryID.String() + "/reply", `{"text":"hi"}`},
		"update case": {http.MethodPatch, "/inbox/maintenance-cases/" + caseID.String(), `{"status":"done"}`},
	} {
		t.Run(name, func(t *testing.T) {
			mux := http.NewServeMux()
			New(Config{}, fakePlatform{}, fakeInquiries{}).RegisterRoutes(router.NewGroup(mux, "/inbox"))
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			req := httptest.NewRequestWithContext(ctx, tt.method, tt.target, strings.NewReader(tt.body))
			req.Header.Set("X-Manager-ID", managerID.String())
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
			}
		})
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
		{"preflight for a case", http.MethodOptions, "/inbox/maintenance-cases/" + caseID.String(), "", http.StatusNoContent},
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
			if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "GET, POST, PATCH" {
				t.Errorf("Access-Control-Allow-Methods = %q, want GET, POST, PATCH", got)
			}
		})
	}
}
