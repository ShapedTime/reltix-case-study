package inquiry

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
)

func TestCreateAppendGet(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()
	tenant := db.addTenant(manager)

	created, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Reference == "" || created.TenantID != tenant || created.Category != CategoryRepair || created.Status != StatusBotHandling {
		t.Errorf("unexpected inquiry: %+v", created)
	}

	if _, err := svc.AppendMessage(t.Context(), AsTenant(tenant), created.ID, AuthorBot, "since when?"); err != nil {
		t.Fatalf("AppendMessage as tenant: %v", err)
	}
	if _, err := svc.AppendMessage(t.Context(), AsManager(manager), created.ID, AuthorManager, "I'll send someone"); err != nil {
		t.Fatalf("AppendMessage as manager: %v", err)
	}

	for name, scope := range map[string]Scope{"tenant": AsTenant(tenant), "manager": AsManager(manager)} {
		got, err := svc.Get(t.Context(), scope, created.ID)
		if err != nil {
			t.Fatalf("Get as %s: %v", name, err)
		}
		if got.ID != created.ID || got.Reference != created.Reference {
			t.Errorf("Get as %s returned %s (%s), want %s (%s)", name, got.ID, got.Reference, created.ID, created.Reference)
		}
		if !got.LastMessageAt.After(created.LastMessageAt) {
			t.Errorf("LastMessageAt = %v, want later than %v", got.LastMessageAt, created.LastMessageAt)
		}

		want := []string{"tenant: kitchen tap is leaking", "bot: since when?", "manager: I'll send someone"}
		if msgs := thread(got); !slices.Equal(msgs, want) {
			t.Errorf("messages as %s = %q, want %q", name, msgs, want)
		}
	}
}

func TestCreateWithoutCategory(t *testing.T) {
	svc, db := setup(t)
	tenant := db.addTenant(db.addManager())

	created, err := svc.Create(t.Context(), tenant, "", "hello")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Category != "" {
		t.Errorf("Category = %q, want it empty", created.Category)
	}
}

// An emergency is with the manager as soon as it is saved.
func TestCreateEmergency(t *testing.T) {
	svc, db := setup(t)
	tenant := db.addTenant(db.addManager())

	created, err := svc.Create(t.Context(), tenant, CategoryEmergency, "I smell gas")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	saved, err := svc.Get(t.Context(), AsTenant(tenant), created.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	for name, inq := range map[string]Inquiry{"created": created, "saved": saved} {
		if inq.Category != CategoryEmergency || inq.Status != StatusNeedsManager || inq.HandledBy != HandledByManager || inq.EscalationReason != ReasonEmergency {
			t.Errorf("%s: category, status, handler, escalation reason = %q, %q, %q, %q, want emergency, needs_manager, manager, emergency", name, inq.Category, inq.Status, inq.HandledBy, inq.EscalationReason)
		}
		if msgs, want := thread(inq), []string{"tenant: I smell gas"}; !slices.Equal(msgs, want) {
			t.Errorf("%s: messages = %q, want %q", name, msgs, want)
		}
	}
}

func TestOutOfScopeIsNotFound(t *testing.T) {
	svc, db := setup(t)
	m1, m2 := db.addManager(), db.addManager()
	tenantA, tenantB := db.addTenant(m1), db.addTenant(m2)

	inq, err := svc.Create(t.Context(), tenantA, CategoryRepair, "kitchen tap is leaking")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	for name, scope := range map[string]Scope{"tenant B": AsTenant(tenantB), "manager M2": AsManager(m2)} {
		if _, err := svc.Get(t.Context(), scope, inq.ID); !errors.Is(err, errs.ErrInquiryNotFound) {
			t.Errorf("Get as %s: err = %v, want errs.ErrInquiryNotFound", name, err)
		}
		if _, err := svc.AppendMessage(t.Context(), scope, inq.ID, AuthorBot, "hi"); !errors.Is(err, errs.ErrInquiryNotFound) {
			t.Errorf("AppendMessage as %s: err = %v, want errs.ErrInquiryNotFound", name, err)
		}
	}

	got, err := svc.Get(t.Context(), AsTenant(tenantA), inq.ID)
	if err != nil {
		t.Fatalf("Get as tenant A: %v", err)
	}
	if len(got.Messages) != 1 {
		t.Errorf("tenant A's inquiry has %d messages, want 1", len(got.Messages))
	}
}

func TestListByManager(t *testing.T) {
	svc, db := setup(t)
	m1, m2 := db.addManager(), db.addManager()
	tenantA, tenantB, tenantC := db.addTenant(m1), db.addTenant(m1), db.addTenant(m2)

	create := func(tenant uuid.UUID) uuid.UUID {
		t.Helper()
		inq, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		return inq.ID
	}
	escalate := func(tenant uuid.UUID, reason EscalationReason) uuid.UUID {
		t.Helper()
		id := create(tenant)
		if err := svc.Escalate(t.Context(), tenant, id, reason); err != nil {
			t.Fatalf("Escalate: %v", err)
		}
		return id
	}
	// Oldest first, so by the latest message alone the list would be reversed.
	oldEmergency := escalate(tenantA, ReasonEmergency)
	newEmergency := escalate(tenantB, ReasonEmergency)
	escalated := escalate(tenantA, ReasonBotAsked)
	answeredEmergency := escalate(tenantA, ReasonEmergency)
	if _, err := svc.AppendMessage(t.Context(), AsManager(m1), answeredEmergency, AuthorManager, "Someone is on the way"); err != nil {
		t.Fatalf("AppendMessage: %v", err)
	}
	older, newer, other := create(tenantA), create(tenantB), create(tenantC)
	resolved := create(tenantA)
	if err := svc.ResolveByBot(t.Context(), tenantA, resolved); err != nil {
		t.Fatalf("ResolveByBot: %v", err)
	}

	for name, tt := range map[string]struct {
		manager uuid.UUID
		want    []uuid.UUID
	}{
		"M1": {m1, []uuid.UUID{newEmergency, oldEmergency, escalated, newer, older, answeredEmergency, resolved}},
		"M2": {m2, []uuid.UUID{other}},
	} {
		inqs, err := svc.ListByManager(t.Context(), tt.manager)
		if err != nil {
			t.Fatalf("ListByManager(%s): %v", name, err)
		}
		var got []uuid.UUID
		for _, inq := range inqs {
			got = append(got, inq.ID)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("ListByManager(%s) = %v, want %v", name, got, tt.want)
		}
	}
}

func TestListByTenant(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()
	tenantA, tenantB, newTenant := db.addTenant(manager), db.addTenant(manager), db.addTenant(manager)

	create := func(tenant uuid.UUID, text string) uuid.UUID {
		t.Helper()
		inq, err := svc.Create(t.Context(), tenant, CategoryRepair, text)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		return inq.ID
	}
	tap := create(tenantA, "kitchen tap is leaking")
	create(tenantA, "heating is off")
	create(tenantA, "door is stuck")
	create(tenantB, "window is broken")
	// A new message makes the oldest inquiry the newest.
	if _, err := svc.AppendMessage(t.Context(), AsTenant(tenantA), tap, AuthorBot, "since when?"); err != nil {
		t.Fatalf("AppendMessage: %v", err)
	}

	all := [][]string{
		{"tenant: kitchen tap is leaking", "bot: since when?"},
		{"tenant: door is stuck"},
		{"tenant: heating is off"},
	}
	for name, tt := range map[string]struct {
		tenant uuid.UUID
		limit  int
		want   [][]string
	}{
		"no limit":          {tenantA, 0, all},
		"limit":             {tenantA, 2, all[:2]},
		"limit above count": {tenantA, 10, all},
		"no inquiries":      {newTenant, 0, nil},
	} {
		inqs, err := svc.ListByTenant(t.Context(), tt.tenant, tt.limit)
		if err != nil {
			t.Fatalf("%s: ListByTenant: %v", name, err)
		}
		var got [][]string
		for _, inq := range inqs {
			got = append(got, thread(inq))
		}
		if !slices.EqualFunc(got, tt.want, slices.Equal) {
			t.Errorf("%s: ListByTenant = %q, want %q", name, got, tt.want)
		}
	}
}

// Row-level security must hold even if a query forgets its filter.
func TestRowSecurityAppliesToConnection(t *testing.T) {
	svc, db := setup(t)
	tenantA, tenantB := db.addTenant(db.addManager()), db.addTenant(db.addManager())
	inq, err := svc.Create(t.Context(), tenantA, CategoryRepair, "kitchen tap is leaking")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	const unfiltered = `SELECT (SELECT count(*) FROM inquiry.inquiries) + (SELECT count(*) FROM inquiry.inquiry_messages)`
	var visible int
	if err := svc.pool.QueryRow(t.Context(), unfiltered).Scan(&visible); err != nil {
		t.Fatal(err)
	}
	if visible != 0 {
		t.Errorf("%d rows visible without a scope, want 0", visible)
	}

	err = svc.withScope(t.Context(), AsTenant(tenantB), func(db store) error {
		return db.tx.QueryRow(t.Context(), unfiltered).Scan(&visible)
	})
	if err != nil {
		t.Fatal(err)
	}
	if visible != 0 {
		t.Errorf("%d rows visible to a tenant without inquiries, want 0", visible)
	}

	if _, err := svc.Get(t.Context(), Scope{}, inq.ID); err == nil {
		t.Error("Get with the zero Scope succeeded, want an error")
	}
}

func TestExternalPlatformStub(t *testing.T) {
	svc, db := setup(t)
	telegramID := rand.Int64()
	tenant := db.addTenantWithTelegramID(db.addManager(), telegramID)
	stub := svc.ExternalPlatformStub

	got, err := stub.GetTenantIDByExternalID(t.Context(), strconv.FormatInt(telegramID, 10), "telegram")
	if err != nil {
		t.Fatalf("known id: %v", err)
	}
	if got != tenant {
		t.Errorf("known id = %s, want %s", got, tenant)
	}

	if _, err := stub.GetTenantIDByExternalID(t.Context(), strconv.FormatInt(rand.Int64(), 10), "telegram"); !errors.Is(err, errs.ErrTenantNotFound) {
		t.Errorf("unknown id: err = %v, want errs.ErrTenantNotFound", err)
	}

	_, err = stub.GetTenantIDByExternalID(t.Context(), strconv.FormatInt(telegramID, 10), "whatsapp")
	if err == nil || errors.Is(err, errs.ErrTenantNotFound) {
		t.Errorf("unsupported channel: err = %v, want an error other than errs.ErrTenantNotFound", err)
	}

	externalID, err := stub.GetExternalIDByTenantID(t.Context(), tenant, "telegram")
	if err != nil {
		t.Fatalf("known tenant: %v", err)
	}
	if want := strconv.FormatInt(telegramID, 10); externalID != want {
		t.Errorf("known tenant = %q, want %q", externalID, want)
	}

	if _, err := stub.GetExternalIDByTenantID(t.Context(), uuid.New(), "telegram"); !errors.Is(err, errs.ErrTenantNotFound) {
		t.Errorf("unknown tenant: err = %v, want errs.ErrTenantNotFound", err)
	}

	_, err = stub.GetExternalIDByTenantID(t.Context(), tenant, "whatsapp")
	if err == nil || errors.Is(err, errs.ErrTenantNotFound) {
		t.Errorf("unsupported channel of a tenant: err = %v, want an error other than errs.ErrTenantNotFound", err)
	}
}

func TestMaintenanceCase(t *testing.T) {
	svc, db := setup(t)
	tenant := db.addTenant(db.addManager())
	inq, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if _, err := svc.GetMaintenanceCase(t.Context(), tenant, inq.ID); !errors.Is(err, errs.ErrMaintenanceCaseNotFound) {
		t.Errorf("without a case: err = %v, want errs.ErrMaintenanceCaseNotFound", err)
	}

	created, err := svc.CreateMaintenanceCase(t.Context(), tenant, inq.ID, "Kitchen tap leaks")
	if err != nil {
		t.Fatalf("CreateMaintenanceCase: %v", err)
	}
	if created.Description != "Kitchen tap leaks" || created.Status != CaseOpen || created.ScheduledFor != nil {
		t.Errorf("unexpected case: %+v", created)
	}

	if _, err := svc.CreateMaintenanceCase(t.Context(), tenant, inq.ID, "Again"); !errors.Is(err, errs.ErrMaintenanceCaseExists) {
		t.Errorf("second case: err = %v, want errs.ErrMaintenanceCaseExists", err)
	}

	// The status is the platform's, so a change there shows without touching the inquiry.
	db.exec(`UPDATE platform.maintenance_cases SET status = 'scheduled', scheduled_for = '2030-05-17' WHERE id = $1`, created.ID)
	got, err := svc.GetMaintenanceCase(t.Context(), tenant, inq.ID)
	if err != nil {
		t.Fatalf("GetMaintenanceCase: %v", err)
	}
	if got.ID != created.ID || got.Description != "Kitchen tap leaks" || got.Status != CaseScheduled {
		t.Errorf("unexpected case: %+v", got)
	}
	if got.ScheduledFor == nil || got.ScheduledFor.Format(time.DateOnly) != "2030-05-17" {
		t.Errorf("ScheduledFor = %v, want 2030-05-17", got.ScheduledFor)
	}
}

// Messages handled at once must not open two cases. There are as many as the pool
// has connections, so they would deadlock if the platform stub used the same pool.
func TestCreateMaintenanceCaseConcurrently(t *testing.T) {
	svc, db := setup(t)
	tenant := db.addTenant(db.addManager())
	inq, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	results := make([]error, svc.pool.Config().MaxConns)
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() { _, results[i] = svc.CreateMaintenanceCase(ctx, tenant, inq.ID, "Kitchen tap leaks") })
	}
	wg.Wait()

	var opened int
	for _, err := range results {
		switch {
		case err == nil:
			opened++
		case !errors.Is(err, errs.ErrMaintenanceCaseExists):
			t.Errorf("err = %v, want errs.ErrMaintenanceCaseExists", err)
		}
	}
	if opened != 1 {
		t.Errorf("opened %d cases, want 1", opened)
	}
}

func TestUpdateMaintenanceCase(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()
	today := time.Now().UTC().Truncate(24 * time.Hour)
	nextWeek, lastWeek := today.AddDate(0, 0, 7), today.AddDate(0, 0, -7)
	blocked := errors.New("bot was blocked by the user")

	for name, tt := range map[string]struct {
		status       CaseStatus
		scheduledFor *time.Time
		sendErr      error
		want         string // the message to the tenant, with %s for the reference; empty if none
		wantFailed   bool
	}{
		"scheduled":             {status: CaseScheduled, scheduledFor: &nextWeek, want: "Your repair visit (%s) is scheduled for " + nextWeek.Format("2 January 2006") + "."},
		"scheduled today":       {status: CaseScheduled, scheduledFor: &today, want: "Your repair visit (%s) is scheduled for " + today.Format("2 January 2006") + "."},
		"scheduled in the past": {status: CaseScheduled, scheduledFor: &lastWeek},
		"cancelled":             {status: CaseCancelled, want: "Your repair (%s) has been cancelled. If you still need help, reply here."},
		"done":                  {status: CaseDone, want: "Your repair (%s) is marked as done. If something still isn't right, reply here."},
		"sending fails":         {status: CaseDone, sendErr: blocked, want: "Your repair (%s) is marked as done. If something still isn't right, reply here.", wantFailed: true},
	} {
		t.Run(name, func(t *testing.T) {
			tenant := db.addTenant(manager)
			inq, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			created, err := svc.CreateMaintenanceCase(t.Context(), tenant, inq.ID, "Kitchen tap leaks")
			if err != nil {
				t.Fatalf("CreateMaintenanceCase: %v", err)
			}
			// The manager must still see that the tenant waits for an answer.
			if err := svc.Escalate(t.Context(), tenant, inq.ID, ReasonTenantAsked); err != nil {
				t.Fatalf("Escalate: %v", err)
			}
			var sent, wantSent []string
			svc.SetGateway(gatewayFunc(func(_ context.Context, to uuid.UUID, text string) error {
				if to != tenant {
					t.Errorf("sent to tenant %s, want %s", to, tenant)
				}
				sent = append(sent, text)
				return tt.sendErr
			}))
			if tt.want != "" {
				wantSent = []string{fmt.Sprintf(tt.want, inq.Reference)}
			}

			updated, failed, err := svc.UpdateMaintenanceCase(t.Context(), manager, created.ID, tt.status, tt.scheduledFor)
			if err != nil {
				t.Fatalf("UpdateMaintenanceCase: %v", err)
			}

			if failed != tt.wantFailed {
				t.Errorf("notificationFailed = %v, want %v", failed, tt.wantFailed)
			}
			if !slices.Equal(sent, wantSent) {
				t.Errorf("sent %q, want %q", sent, wantSent)
			}
			saved, err := svc.GetMaintenanceCase(t.Context(), tenant, inq.ID)
			if err != nil {
				t.Fatalf("GetMaintenanceCase: %v", err)
			}
			for _, mc := range []MaintenanceCase{updated, saved} {
				if mc.ID != created.ID || mc.TenantID != tenant || mc.Status != tt.status {
					t.Errorf("case = %+v, want %s of tenant %s with status %s", mc, created.ID, tenant, tt.status)
				}
				if (mc.ScheduledFor == nil) != (tt.scheduledFor == nil) || (mc.ScheduledFor != nil && !mc.ScheduledFor.Equal(*tt.scheduledFor)) {
					t.Errorf("ScheduledFor = %v, want %v", mc.ScheduledFor, tt.scheduledFor)
				}
			}

			wantThread := []string{"tenant: kitchen tap is leaking"}
			if tt.want != "" && tt.sendErr == nil {
				wantThread = append(wantThread, "system: "+wantSent[0])
			}
			got, err := svc.Get(t.Context(), AsManager(manager), inq.ID)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if !slices.Equal(thread(got), wantThread) {
				t.Errorf("messages = %q, want %q", thread(got), wantThread)
			}
			if got.Status != StatusNeedsManager {
				t.Errorf("inquiry status = %q, want %q", got.Status, StatusNeedsManager)
			}
		})
	}
}

// Closing a case keeps the date of its visit, and a closed case can be scheduled
// again.
func TestUpdateMaintenanceCaseDate(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()
	tenant := db.addTenant(manager)
	// Without an inquiry there is nowhere to tell the tenant.
	mc, err := svc.ExternalPlatformStub.CreateMaintenanceCase(t.Context(), tenant, "Kitchen tap leaks")
	if err != nil {
		t.Fatalf("CreateMaintenanceCase: %v", err)
	}
	first, second := time.Date(2090, 5, 17, 0, 0, 0, 0, time.UTC), time.Date(2090, 6, 1, 0, 0, 0, 0, time.UTC)

	for _, step := range []struct {
		status       CaseStatus
		scheduledFor *time.Time
		want         time.Time
	}{
		{CaseScheduled, &first, first},
		{CaseCancelled, nil, first},
		{CaseScheduled, &second, second},
		{CaseDone, nil, second},
	} {
		got, failed, err := svc.UpdateMaintenanceCase(t.Context(), manager, mc.ID, step.status, step.scheduledFor)
		if err != nil {
			t.Fatalf("UpdateMaintenanceCase to %s: %v", step.status, err)
		}
		if got.Status != step.status || got.ScheduledFor == nil || !got.ScheduledFor.Equal(step.want) {
			t.Errorf("case = %+v, want %s with %v", got, step.status, step.want)
		}
		if !failed {
			t.Errorf("%s: notificationFailed = false for a case without an inquiry", step.status)
		}
	}
}

func TestMaintenanceCasesOfAnotherManager(t *testing.T) {
	svc, db := setup(t)
	m1, m2 := db.addManager(), db.addManager()
	tenant := db.addTenant(m1)
	db.addTenant(m2)
	inq, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	mc, err := svc.CreateMaintenanceCase(t.Context(), tenant, inq.ID, "Kitchen tap leaks")
	if err != nil {
		t.Fatalf("CreateMaintenanceCase: %v", err)
	}
	svc.SetGateway(gatewayFunc(func(context.Context, uuid.UUID, string) error {
		t.Error("the tenant was told")
		return nil
	}))

	if cases, err := svc.ExternalPlatformStub.ListMaintenanceCasesByManager(t.Context(), m2); err != nil || len(cases) != 0 {
		t.Errorf("cases of M2 = %+v, %v, want none", cases, err)
	}
	if _, _, err := svc.UpdateMaintenanceCase(t.Context(), m2, mc.ID, CaseDone, nil); !errors.Is(err, errs.ErrMaintenanceCaseNotFound) {
		t.Errorf("UpdateMaintenanceCase as M2: err = %v, want errs.ErrMaintenanceCaseNotFound", err)
	}
	cases, err := svc.ExternalPlatformStub.ListMaintenanceCasesByManager(t.Context(), m1)
	if err != nil {
		t.Fatalf("ListMaintenanceCasesByManager: %v", err)
	}
	if want := []MaintenanceCase{mc}; !slices.Equal(cases, want) {
		t.Errorf("cases of M1 = %+v, want the unchanged %+v", cases, want)
	}
}

func TestListMaintenanceCasesOrder(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()
	tenant := db.addTenant(manager)
	for _, sql := range []string{
		`INSERT INTO platform.maintenance_cases (tenant_id, description, status) VALUES ($1, 'cancelled', 'cancelled')`,
		`INSERT INTO platform.maintenance_cases (tenant_id, description, status, scheduled_for) VALUES ($1, 'later', 'scheduled', '2030-06-01')`,
		`INSERT INTO platform.maintenance_cases (tenant_id, description, status, scheduled_for) VALUES ($1, 'sooner', 'scheduled', '2030-05-17')`,
		`INSERT INTO platform.maintenance_cases (tenant_id, description) VALUES ($1, 'open')`,
	} {
		db.exec(sql, tenant)
	}

	cases, err := svc.ExternalPlatformStub.ListMaintenanceCasesByManager(t.Context(), manager)
	if err != nil {
		t.Fatalf("ListMaintenanceCasesByManager: %v", err)
	}
	var got []string
	for _, mc := range cases {
		got = append(got, mc.Description)
	}
	if want := []string{"open", "sooner", "later", "cancelled"}; !slices.Equal(got, want) {
		t.Errorf("order = %q, want %q", got, want)
	}
}

func TestEscalate(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()
	tenant := db.addTenant(manager)
	var ids []uuid.UUID
	for range 2 {
		inq, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		ids = append(ids, inq.ID)
	}

	// The older one, which would otherwise be last.
	if err := svc.Escalate(t.Context(), tenant, ids[0], ReasonTenantAsked); err != nil {
		t.Fatalf("Escalate: %v", err)
	}

	inqs, err := svc.ListByManager(t.Context(), manager)
	if err != nil {
		t.Fatalf("ListByManager: %v", err)
	}
	if len(inqs) != 2 || inqs[0].ID != ids[0] || inqs[0].Status != StatusNeedsManager {
		t.Fatalf("inbox = %+v, want the escalated inquiry %s first", inqs, ids[0])
	}
	if inqs[0].EscalationReason != ReasonTenantAsked || inqs[1].EscalationReason != "" {
		t.Errorf("escalation reasons = %q, %q, want only the first escalated, as tenant_asked", inqs[0].EscalationReason, inqs[1].EscalationReason)
	}
	if inqs[0].HandledBy != HandledByManager || inqs[1].HandledBy != HandledByBot {
		t.Errorf("handlers = %q, %q, want manager, bot", inqs[0].HandledBy, inqs[1].HandledBy)
	}
}

// Once an inquiry is an emergency, it stays one.
func TestEscalateKeepsEmergency(t *testing.T) {
	svc, db := setup(t)
	tenant := db.addTenant(db.addManager())
	inq, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	for _, step := range []struct{ reason, want EscalationReason }{
		{ReasonBotAsked, ReasonBotAsked},
		{ReasonEmergency, ReasonEmergency},
		{ReasonTenantAsked, ReasonEmergency},
	} {
		if err := svc.Escalate(t.Context(), tenant, inq.ID, step.reason); err != nil {
			t.Fatalf("Escalate with %s: %v", step.reason, err)
		}
		got, err := svc.Get(t.Context(), AsTenant(tenant), inq.ID)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if got.EscalationReason != step.want {
			t.Errorf("after escalating with %s: reason = %q, want %q", step.reason, got.EscalationReason, step.want)
		}
	}
}

// The database allows every reason the code has.
func TestEscalateReasons(t *testing.T) {
	svc, db := setup(t)
	tenant := db.addTenant(db.addManager())
	for _, reason := range []EscalationReason{ReasonBotAsked, ReasonTenantAsked, ReasonEmergency, ReasonLLMUnavailable, ReasonReplyUnavailable} {
		// A new one each time, because an emergency would keep its reason.
		inq, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if err := svc.Escalate(t.Context(), tenant, inq.ID, reason); err != nil {
			t.Errorf("Escalate with %s: %v", reason, err)
		}
	}
}

// The manager handles an inquiry once they reply or are called to it, but not if the
// bot only failed to answer. Only then does each message change its status.
func TestAppendMessageStatus(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()

	type step struct {
		author      Author
		wantHandler Handler
		wantStatus  Status
	}
	afterTakeover := []step{
		{AuthorManager, HandledByManager, StatusWaitingOnTenant},
		{AuthorSystem, HandledByManager, StatusWaitingOnTenant},
		{AuthorTenant, HandledByManager, StatusNeedsManager},
		{AuthorSystem, HandledByManager, StatusNeedsManager},
		{AuthorManager, HandledByManager, StatusWaitingOnTenant},
	}

	for name, tt := range map[string]struct {
		reason EscalationReason // not escalated when empty
		steps  []step           // before the manager's first reply
	}{
		"never escalated": {"", []step{
			{AuthorBot, HandledByBot, StatusBotHandling},
			{AuthorSystem, HandledByBot, StatusBotHandling},
			{AuthorTenant, HandledByBot, StatusBotHandling},
		}},
		"escalated": {ReasonTenantAsked, []step{
			{AuthorBot, HandledByManager, StatusNeedsManager},
			{AuthorTenant, HandledByManager, StatusNeedsManager},
		}},
		"the LLM failed": {ReasonLLMUnavailable, []step{
			{AuthorSystem, HandledByBot, StatusNeedsManager},
			{AuthorTenant, HandledByBot, StatusNeedsManager},
			{AuthorBot, HandledByBot, StatusNeedsManager},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			tenant := db.addTenant(manager)
			inq, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			if inq.HandledBy != HandledByBot {
				t.Errorf("a new inquiry is handled by the %s, want the bot", inq.HandledBy)
			}
			if tt.reason != "" {
				if err := svc.Escalate(t.Context(), tenant, inq.ID, tt.reason); err != nil {
					t.Fatalf("Escalate: %v", err)
				}
			}

			for i, s := range slices.Concat(tt.steps, afterTakeover) {
				scope := AsTenant(tenant)
				if s.author == AuthorManager {
					scope = AsManager(manager)
				}
				appended, err := svc.AppendMessage(t.Context(), scope, inq.ID, s.author, "hello")
				if err != nil {
					t.Fatalf("AppendMessage by the %s: %v", s.author, err)
				}
				if got := len(appended.Messages); got != i+2 {
					t.Errorf("AppendMessage returned %d messages, want %d", got, i+2)
				}

				byTenant, err := svc.ListByTenant(t.Context(), tenant, 0)
				if err != nil {
					t.Fatalf("ListByTenant: %v", err)
				}
				byManager, err := svc.ListByManager(t.Context(), manager)
				if err != nil {
					t.Fatalf("ListByManager: %v", err)
				}
				byManager = slices.DeleteFunc(byManager, func(other Inquiry) bool { return other.ID != inq.ID })
				asTenant, err := svc.Get(t.Context(), AsTenant(tenant), inq.ID)
				if err != nil {
					t.Fatalf("Get as tenant: %v", err)
				}
				asManager, err := svc.Get(t.Context(), AsManager(manager), inq.ID)
				if err != nil {
					t.Fatalf("Get as manager: %v", err)
				}
				for _, got := range slices.Concat(byTenant, byManager, []Inquiry{appended, asTenant, asManager}) {
					if got.Status != s.wantStatus || got.HandledBy != s.wantHandler || got.EscalationReason != tt.reason {
						t.Errorf("after message %d by the %s: status, handler, reason = %q, %q, %q, want %q, %q, %q", i+1, s.author,
							got.Status, got.HandledBy, got.EscalationReason, s.wantStatus, s.wantHandler, tt.reason)
					}
				}
			}
		})
	}
}

// A manager can resolve an inquiry in any status. The bot then handles it again,
// unless it was an emergency.
func TestResolve(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()

	for name, tt := range map[string]struct {
		category    Category
		reason      EscalationReason // not escalated when empty
		replied     bool             // by the manager
		wantHandler Handler
		wantAfter   Status // once the tenant writes again
	}{
		"handled by the bot":        {CategoryRepair, "", false, HandledByBot, StatusResolved},
		"taken over":                {CategoryRepair, "", true, HandledByBot, StatusResolved},
		"escalated":                 {CategoryRepair, ReasonTenantAsked, false, HandledByBot, StatusResolved},
		"escalated and answered":    {CategoryRepair, ReasonBotAsked, true, HandledByBot, StatusResolved},
		"the LLM failed":            {"", ReasonLLMUnavailable, false, HandledByBot, StatusResolved},
		"emergency":                 {CategoryEmergency, "", true, HandledByManager, StatusNeedsManager},
		"emergency during a repair": {CategoryRepair, ReasonEmergency, true, HandledByManager, StatusNeedsManager},
	} {
		t.Run(name, func(t *testing.T) {
			tenant := db.addTenant(manager)
			inq, err := svc.Create(t.Context(), tenant, tt.category, "kitchen tap is leaking")
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			if tt.reason != "" {
				if err := svc.Escalate(t.Context(), tenant, inq.ID, tt.reason); err != nil {
					t.Fatalf("Escalate: %v", err)
				}
			}
			if tt.replied {
				if inq, err = svc.AppendMessage(t.Context(), AsManager(manager), inq.ID, AuthorManager, "It is fixed"); err != nil {
					t.Fatalf("AppendMessage by the manager: %v", err)
				}
			}

			if err := svc.Resolve(t.Context(), manager, inq.ID, inq.LastMessageAt); err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			got, err := svc.Get(t.Context(), AsManager(manager), inq.ID)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if got.Status != StatusResolved || got.HandledBy != tt.wantHandler {
				t.Errorf("status, handler = %q, %q, want resolved, %q", got.Status, got.HandledBy, tt.wantHandler)
			}
			if db.resolvedAt(inq.ID) == nil {
				t.Error("resolved_at is not set")
			}

			got, err = svc.AppendMessage(t.Context(), AsTenant(tenant), inq.ID, AuthorTenant, "thanks")
			if err != nil {
				t.Fatalf("AppendMessage by the tenant: %v", err)
			}
			if got.Status != tt.wantAfter || got.HandledBy != tt.wantHandler {
				t.Errorf("after the tenant's thanks: status, handler = %q, %q, want %q, %q", got.Status, got.HandledBy, tt.wantAfter, tt.wantHandler)
			}
		})
	}
}

// A resolved inquiry is open again once the manager is called to it or writes in it.
// The time it was resolved is kept.
func TestReopen(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()

	for name, tt := range map[string]struct {
		reopen      func(tenant, inquiryID uuid.UUID) error
		wantHandler Handler
		wantStatus  Status
	}{
		"the bot calls the manager": {
			func(tenant, id uuid.UUID) error { return svc.Escalate(t.Context(), tenant, id, ReasonBotAsked) },
			HandledByManager, StatusNeedsManager,
		},
		"the LLM fails": {
			func(tenant, id uuid.UUID) error {
				return svc.Escalate(t.Context(), tenant, id, ReasonLLMUnavailable)
			},
			HandledByBot, StatusNeedsManager,
		},
		"the manager writes": {
			func(_, id uuid.UUID) error {
				_, err := svc.AppendMessage(t.Context(), AsManager(manager), id, AuthorManager, "One more thing")
				return err
			},
			HandledByManager, StatusWaitingOnTenant,
		},
	} {
		t.Run(name, func(t *testing.T) {
			tenant := db.addTenant(manager)
			inq, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			if err := svc.Resolve(t.Context(), manager, inq.ID, inq.LastMessageAt); err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			resolvedAt := db.resolvedAt(inq.ID)

			if err := tt.reopen(tenant, inq.ID); err != nil {
				t.Fatalf("reopen: %v", err)
			}

			got, err := svc.Get(t.Context(), AsTenant(tenant), inq.ID)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if got.Status != tt.wantStatus || got.HandledBy != tt.wantHandler {
				t.Errorf("status, handler = %q, %q, want %q, %q", got.Status, got.HandledBy, tt.wantStatus, tt.wantHandler)
			}
			if after := db.resolvedAt(inq.ID); resolvedAt == nil || after == nil || !after.Equal(*resolvedAt) {
				t.Errorf("resolved_at = %v, want it kept as %v", after, resolvedAt)
			}
		})
	}
}

// Resolving must not hide a message that the manager hasn't seen.
func TestResolveRefused(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()
	tenant := db.addTenant(manager)
	seen, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := svc.Escalate(t.Context(), tenant, seen.ID, ReasonTenantAsked); err != nil {
		t.Fatalf("Escalate: %v", err)
	}
	latest, err := svc.AppendMessage(t.Context(), AsTenant(tenant), seen.ID, AuthorTenant, "now the floor is wet")
	if err != nil {
		t.Fatalf("AppendMessage: %v", err)
	}

	for name, tt := range map[string]struct {
		manager, inquiryID uuid.UUID
		lastMessageAt      time.Time
		want               error
	}{
		"new message":     {manager, seen.ID, seen.LastMessageAt, errs.ErrInquiryChanged},
		"another manager": {db.addManager(), seen.ID, latest.LastMessageAt, errs.ErrInquiryNotFound},
		"unknown inquiry": {manager, uuid.New(), latest.LastMessageAt, errs.ErrInquiryNotFound},
	} {
		if err := svc.Resolve(t.Context(), tt.manager, tt.inquiryID, tt.lastMessageAt); !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tt.want)
		}
	}

	got, err := svc.Get(t.Context(), AsTenant(tenant), seen.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != StatusNeedsManager || got.HandledBy != HandledByManager {
		t.Errorf("status, handler = %q, %q, want them unchanged", got.Status, got.HandledBy)
	}
}

// The bot can't resolve what the manager still has to look at, or already resolved.
func TestResolveByBot(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()

	for name, tt := range map[string]struct {
		prepare func(tenant uuid.UUID, inq Inquiry) error
		wantErr error
		want    Status
	}{
		"handled by the bot": {
			func(uuid.UUID, Inquiry) error { return nil },
			nil, StatusResolved,
		},
		"the manager took over": {
			func(_ uuid.UUID, inq Inquiry) error {
				_, err := svc.AppendMessage(t.Context(), AsManager(manager), inq.ID, AuthorManager, "Does Tuesday suit you?")
				return err
			},
			errs.ErrInquiryNeedsManager, StatusWaitingOnTenant,
		},
		"the LLM failed before": {
			func(tenant uuid.UUID, inq Inquiry) error {
				return svc.Escalate(t.Context(), tenant, inq.ID, ReasonLLMUnavailable)
			},
			errs.ErrInquiryNeedsManager, StatusNeedsManager,
		},
	} {
		t.Run(name, func(t *testing.T) {
			tenant := db.addTenant(manager)
			inq, err := svc.Create(t.Context(), tenant, CategoryGeneralInfo, "what are the quiet hours?")
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			if err := tt.prepare(tenant, inq); err != nil {
				t.Fatalf("prepare: %v", err)
			}

			if err := svc.ResolveByBot(t.Context(), tenant, inq.ID); !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}

			got, err := svc.Get(t.Context(), AsTenant(tenant), inq.ID)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if got.Status != tt.want {
				t.Errorf("status = %q, want %q", got.Status, tt.want)
			}
			if resolved := db.resolvedAt(inq.ID) != nil; resolved != (tt.want == StatusResolved) {
				t.Errorf("resolved_at is set: %v, want it only for a resolved inquiry", resolved)
			}
		})
	}
}

// Closing a case resolves its inquiry, unless the tenant waits for the manager or
// doesn't know about it yet.
func TestClosedCaseResolvesInquiry(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()
	nextWeek := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 7)

	for name, tt := range map[string]struct {
		status       CaseStatus
		scheduledFor *time.Time
		replied      bool             // the manager has written to the tenant
		reason       EscalationReason // not escalated when empty
		sendErr      error
		want         Status
		wantHandler  Handler
	}{
		"done":                    {status: CaseDone, want: StatusResolved, wantHandler: HandledByBot},
		"cancelled":               {status: CaseCancelled, want: StatusResolved, wantHandler: HandledByBot},
		"done after a takeover":   {status: CaseDone, replied: true, want: StatusResolved, wantHandler: HandledByBot},
		"done after an emergency": {status: CaseDone, reason: ReasonEmergency, replied: true, want: StatusResolved, wantHandler: HandledByManager},
		"the tenant waits":        {status: CaseDone, reason: ReasonTenantAsked, want: StatusNeedsManager, wantHandler: HandledByManager},
		"the tenant isn't told":   {status: CaseDone, sendErr: errors.New("bot was blocked by the user"), want: StatusBotHandling, wantHandler: HandledByBot},
		"scheduled":               {status: CaseScheduled, scheduledFor: &nextWeek, want: StatusBotHandling, wantHandler: HandledByBot},
	} {
		t.Run(name, func(t *testing.T) {
			tenant := db.addTenant(manager)
			inq, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			mc, err := svc.CreateMaintenanceCase(t.Context(), tenant, inq.ID, "Kitchen tap leaks")
			if err != nil {
				t.Fatalf("CreateMaintenanceCase: %v", err)
			}
			if tt.reason != "" {
				if err := svc.Escalate(t.Context(), tenant, inq.ID, tt.reason); err != nil {
					t.Fatalf("Escalate: %v", err)
				}
			}
			if tt.replied {
				if _, err := svc.AppendMessage(t.Context(), AsManager(manager), inq.ID, AuthorManager, "I'll send someone"); err != nil {
					t.Fatalf("AppendMessage: %v", err)
				}
			}
			svc.SetGateway(gatewayFunc(func(context.Context, uuid.UUID, string) error { return tt.sendErr }))

			if _, _, err := svc.UpdateMaintenanceCase(t.Context(), manager, mc.ID, tt.status, tt.scheduledFor); err != nil {
				t.Fatalf("UpdateMaintenanceCase: %v", err)
			}

			got, err := svc.Get(t.Context(), AsTenant(tenant), inq.ID)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if got.Status != tt.want || got.HandledBy != tt.wantHandler {
				t.Errorf("status, handler = %q, %q, want %q, %q", got.Status, got.HandledBy, tt.want, tt.wantHandler)
			}
		})
	}
}

// gatewayFunc is a Gateway that calls the function for each message.
type gatewayFunc func(ctx context.Context, tenantID uuid.UUID, text string) error

func (f gatewayFunc) SendMessageToTenant(ctx context.Context, tenantID uuid.UUID, text string) error {
	return f(ctx, tenantID, text)
}

func TestSendMessageToTenant(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()
	asManager := func(uuid.UUID) Scope { return AsManager(manager) }
	blocked := errors.New("bot was blocked by the user")

	for name, tt := range map[string]struct {
		scope      func(tenant uuid.UUID) Scope
		author     Author
		escalated  bool
		sendErr    error
		wantStatus Status
	}{
		"manager":                           {scope: asManager, author: AuthorManager, escalated: true, wantStatus: StatusWaitingOnTenant},
		"manager, never escalated":          {scope: asManager, author: AuthorManager, wantStatus: StatusWaitingOnTenant},
		"bot":                               {scope: AsTenant, author: AuthorBot, escalated: true, wantStatus: StatusNeedsManager},
		"sending the manager's reply fails": {scope: asManager, author: AuthorManager, escalated: true, sendErr: blocked, wantStatus: StatusNeedsManager},
	} {
		t.Run(name, func(t *testing.T) {
			tenant := db.addTenant(manager)
			before, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			if tt.escalated {
				if err := svc.Escalate(t.Context(), tenant, before.ID, ReasonTenantAsked); err != nil {
					t.Fatalf("Escalate: %v", err)
				}
			}
			var sent []string
			svc.SetGateway(gatewayFunc(func(_ context.Context, to uuid.UUID, text string) error {
				if to != tenant {
					t.Errorf("sent to tenant %s, want %s", to, tenant)
				}
				sent = append(sent, text)
				return tt.sendErr
			}))

			msg, err := svc.SendMessageToTenant(t.Context(), tt.scope(tenant), before.ID, tt.author, "I'll send someone")

			if !errors.Is(err, tt.sendErr) {
				t.Fatalf("err = %v, want %v", err, tt.sendErr)
			}
			if !slices.Equal(sent, []string{"I'll send someone"}) {
				t.Errorf("sent %q, want the message once", sent)
			}
			after, err := svc.Get(t.Context(), AsTenant(tenant), before.ID)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if after.Status != tt.wantStatus {
				t.Errorf("status = %q, want %q", after.Status, tt.wantStatus)
			}
			if tt.sendErr != nil {
				if len(after.Messages) != 1 || !after.LastMessageAt.Equal(before.LastMessageAt) {
					t.Errorf("messages = %q, LastMessageAt = %v, want them unchanged", thread(after), after.LastMessageAt)
				}
				return
			}
			want := []string{"tenant: kitchen tap is leaking", string(tt.author) + ": I'll send someone"}
			if got := thread(after); !slices.Equal(got, want) {
				t.Fatalf("messages = %q, want %q", got, want)
			}
			if after.Messages[1] != msg {
				t.Errorf("returned %+v, want the saved message %+v", msg, after.Messages[1])
			}
			if !after.LastMessageAt.After(before.LastMessageAt) {
				t.Errorf("LastMessageAt = %v, want later than %v", after.LastMessageAt, before.LastMessageAt)
			}
		})
	}
}

func TestSendMessageToTenantOutOfScope(t *testing.T) {
	svc, db := setup(t)
	m1, m2 := db.addManager(), db.addManager()
	tenantA, tenantB := db.addTenant(m1), db.addTenant(m2)
	inq, err := svc.Create(t.Context(), tenantA, CategoryRepair, "kitchen tap is leaking")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	svc.SetGateway(gatewayFunc(func(context.Context, uuid.UUID, string) error {
		t.Error("the message was sent")
		return nil
	}))

	for name, scope := range map[string]Scope{"tenant B": AsTenant(tenantB), "manager M2": AsManager(m2)} {
		if _, err := svc.SendMessageToTenant(t.Context(), scope, inq.ID, AuthorManager, "hi"); !errors.Is(err, errs.ErrInquiryNotFound) {
			t.Errorf("as %s: err = %v, want errs.ErrInquiryNotFound", name, err)
		}
	}

	got, err := svc.Get(t.Context(), AsTenant(tenantA), inq.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(got.Messages) != 1 {
		t.Errorf("messages = %q, want only the tenant's", thread(got))
	}
}

// A tenant's message must not wait for a send, and the manager must not miss it.
func TestTenantMessageDuringSend(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()

	for name, tt := range map[string]struct {
		author     Author
		escalated  bool
		wantStatus Status
	}{
		"manager":                  {AuthorManager, true, StatusNeedsManager},
		"manager, never escalated": {AuthorManager, false, StatusNeedsManager},
		"bot":                      {AuthorBot, true, StatusNeedsManager},
		"bot, never escalated":     {AuthorBot, false, StatusBotHandling},
	} {
		t.Run(name, func(t *testing.T) {
			tenant := db.addTenant(manager)
			inq, err := svc.Create(t.Context(), tenant, CategoryRepair, "kitchen tap is leaking")
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			if tt.escalated {
				if err := svc.Escalate(t.Context(), tenant, inq.ID, ReasonTenantAsked); err != nil {
					t.Fatalf("Escalate: %v", err)
				}
			}
			scope := AsTenant(tenant)
			if tt.author == AuthorManager {
				scope = AsManager(manager)
			}
			var during Inquiry
			svc.SetGateway(gatewayFunc(func(ctx context.Context, _ uuid.UUID, _ string) error {
				ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				var err error
				during, err = svc.AppendMessage(ctx, AsTenant(tenant), inq.ID, AuthorTenant, "now the floor is wet")
				return err
			}))

			if _, err := svc.SendMessageToTenant(t.Context(), scope, inq.ID, tt.author, "I'll send someone"); err != nil {
				t.Fatalf("SendMessageToTenant: %v", err)
			}

			got, err := svc.Get(t.Context(), AsTenant(tenant), inq.ID)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if len(got.Messages) != 3 {
				t.Errorf("messages = %q, want all 3", thread(got))
			}
			if got.Status != tt.wantStatus {
				t.Errorf("status = %q, want %q", got.Status, tt.wantStatus)
			}
			if !got.LastMessageAt.Equal(during.LastMessageAt) {
				t.Errorf("LastMessageAt = %v, want the tenant's %v", got.LastMessageAt, during.LastMessageAt)
			}
		})
	}
}

func TestUpdateCategory(t *testing.T) {
	svc, db := setup(t)
	tenant := db.addTenant(db.addManager())
	inq, err := svc.Create(t.Context(), tenant, "", "hello, I have a problem")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := svc.UpdateCategory(t.Context(), tenant, inq.ID, CategoryRepair); err != nil {
		t.Fatalf("UpdateCategory: %v", err)
	}

	got, err := svc.Get(t.Context(), AsTenant(tenant), inq.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Category != CategoryRepair {
		t.Errorf("category = %q, want %q", got.Category, CategoryRepair)
	}
}

func TestToolWritesOfAnotherTenantAreNotFound(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()
	tenantA, tenantB := db.addTenant(manager), db.addTenant(manager)
	inq, err := svc.Create(t.Context(), tenantA, CategoryRepair, "kitchen tap is leaking")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if _, err := svc.CreateMaintenanceCase(t.Context(), tenantB, inq.ID, "Not B's"); !errors.Is(err, errs.ErrInquiryNotFound) {
		t.Errorf("CreateMaintenanceCase: err = %v, want errs.ErrInquiryNotFound", err)
	}
	if err := svc.Escalate(t.Context(), tenantB, inq.ID, ReasonBotAsked); !errors.Is(err, errs.ErrInquiryNotFound) {
		t.Errorf("Escalate: err = %v, want errs.ErrInquiryNotFound", err)
	}

	if err := svc.UpdateCategory(t.Context(), tenantB, inq.ID, CategoryGeneralInfo); !errors.Is(err, errs.ErrInquiryNotFound) {
		t.Errorf("UpdateCategory: err = %v, want errs.ErrInquiryNotFound", err)
	}
	if err := svc.ResolveByBot(t.Context(), tenantB, inq.ID); !errors.Is(err, errs.ErrInquiryNotFound) {
		t.Errorf("ResolveByBot: err = %v, want errs.ErrInquiryNotFound", err)
	}

	mc, err := svc.CreateMaintenanceCase(t.Context(), tenantA, inq.ID, "Kitchen tap leaks")
	if err != nil {
		t.Fatalf("CreateMaintenanceCase as tenant A: %v", err)
	}
	if _, err := svc.GetMaintenanceCase(t.Context(), tenantB, inq.ID); !errors.Is(err, errs.ErrMaintenanceCaseNotFound) {
		t.Errorf("GetMaintenanceCase: err = %v, want errs.ErrMaintenanceCaseNotFound", err)
	}
	if _, err := svc.ExternalPlatformStub.GetMaintenanceCase(t.Context(), tenantB, mc.ID); !errors.Is(err, errs.ErrMaintenanceCaseNotFound) {
		t.Errorf("GetMaintenanceCase from the platform: err = %v, want errs.ErrMaintenanceCaseNotFound", err)
	}
	got, err := svc.Get(t.Context(), AsTenant(tenantA), inq.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != StatusBotHandling || got.Category != CategoryRepair {
		t.Errorf("status, category = %q, %q, want them unchanged by tenant B", got.Status, got.Category)
	}
}

func TestListManagers(t *testing.T) {
	svc, db := setup(t)
	manager := db.addManager()

	// The database also holds the seeded managers.
	got, err := svc.ExternalPlatformStub.ListManagers(t.Context())
	if err != nil {
		t.Fatalf("ListManagers: %v", err)
	}
	if want := (Manager{ID: manager, Name: "test manager"}); !slices.Contains(got, want) {
		t.Errorf("ListManagers = %v, want it to contain %v", got, want)
	}
}

func TestListTenantsByManager(t *testing.T) {
	svc, db := setup(t)
	m1, m2, withoutTenants := db.addManager(), db.addManager(), db.addManager()
	tenantA, tenantB := db.addTenant(m1), db.addTenant(m2)

	for name, tt := range map[string]struct {
		manager uuid.UUID
		want    []Tenant
	}{
		"M1":              {m1, []Tenant{{ID: tenantA, Name: "test tenant"}}},
		"M2":              {m2, []Tenant{{ID: tenantB, Name: "test tenant"}}},
		"without tenants": {withoutTenants, nil},
	} {
		got, err := svc.ExternalPlatformStub.ListTenantsByManager(t.Context(), tt.manager)
		if err != nil {
			t.Fatalf("%s: ListTenantsByManager: %v", name, err)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: ListTenantsByManager = %v, want %v", name, got, tt.want)
		}
	}
}

func TestNewRejectsEmptyURL(t *testing.T) {
	if _, err := New(t.Context(), Config{}); err == nil {
		t.Error("New succeeded, want an error")
	}
}

func TestNewRejectsUserThatBypassesRowSecurity(t *testing.T) {
	_, adminURL := databaseURLs(t)
	if _, err := New(t.Context(), Config{DatabaseURL: adminURL}); err == nil {
		t.Error("New succeeded, want an error")
	}
}

// thread returns the inquiry's messages as "author: body".
func thread(inq Inquiry) []string {
	var msgs []string
	for _, m := range inq.Messages {
		msgs = append(msgs, string(m.Author)+": "+m.Body)
	}
	return msgs
}

// databaseURLs returns the server's URL and the same one for the admin user. It
// skips the test when the variables from .env are not set.
func databaseURLs(t *testing.T) (app, admin string) {
	t.Helper()
	app = os.Getenv("RELTIX_INQUIRY__DATABASE_URL")
	user, password := os.Getenv("POSTGRES_USER"), os.Getenv("POSTGRES_PASSWORD")
	if app == "" || user == "" || password == "" {
		t.Skip("needs Postgres and the variables from .env")
	}
	u, err := url.Parse(app)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(user, password)
	return app, u.String()
}

func setup(t *testing.T) (*Service, *testDB) {
	t.Helper()
	appURL, adminURL := databaseURLs(t)

	svc, err := New(t.Context(), Config{DatabaseURL: appURL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(svc.pool.Close)
	t.Cleanup(svc.ExternalPlatformStub.pool.Close)

	admin, err := pgx.Connect(t.Context(), adminURL)
	if err != nil {
		t.Fatalf("connect as admin: %v", err)
	}
	t.Cleanup(func() { admin.Close(context.Background()) })
	return svc, &testDB{t: t, admin: admin}
}

// testDB manages platform fixtures as the admin user, because the server's user
// can't write them. Everything it adds is deleted when the test ends.
type testDB struct {
	t     *testing.T
	admin *pgx.Conn
}

func (db *testDB) exec(sql string, args ...any) {
	db.t.Helper()
	// Not t.Context(): it is already cancelled during cleanup.
	if _, err := db.admin.Exec(context.Background(), sql, args...); err != nil {
		db.t.Fatalf("%s: %v", sql, err)
	}
}

// resolvedAt returns when the inquiry was last resolved. Only reports need it, so
// the service doesn't read it.
func (db *testDB) resolvedAt(inquiryID uuid.UUID) *time.Time {
	db.t.Helper()
	var at *time.Time
	if err := db.admin.QueryRow(db.t.Context(), `SELECT resolved_at FROM inquiry.inquiries WHERE id = $1`, inquiryID).Scan(&at); err != nil {
		db.t.Fatalf("read resolved_at: %v", err)
	}
	return at
}

func (db *testDB) addManager() uuid.UUID {
	db.t.Helper()
	id := uuid.New()
	db.exec(`INSERT INTO platform.managers (id, name) VALUES ($1, 'test manager')`, id)
	db.t.Cleanup(func() { db.exec(`DELETE FROM platform.managers WHERE id = $1`, id) })
	return id
}

func (db *testDB) addTenant(manager uuid.UUID) uuid.UUID {
	db.t.Helper()
	return db.addTenantWithTelegramID(manager, rand.Int64())
}

func (db *testDB) addTenantWithTelegramID(manager uuid.UUID, telegramID int64) uuid.UUID {
	db.t.Helper()
	id := uuid.New()
	db.exec(`INSERT INTO platform.tenants (id, name, telegram_user_id) VALUES ($1, 'test tenant', $2)`, id, telegramID)
	db.exec(`INSERT INTO platform.manager_tenants (manager_id, tenant_id) VALUES ($1, $2)`, manager, id)
	db.t.Cleanup(func() {
		db.exec(`DELETE FROM inquiry.inquiry_messages WHERE tenant_id = $1`, id)
		db.exec(`DELETE FROM inquiry.inquiries WHERE tenant_id = $1`, id)
		db.exec(`DELETE FROM platform.maintenance_cases WHERE tenant_id = $1`, id)
		db.exec(`DELETE FROM platform.manager_tenants WHERE tenant_id = $1`, id)
		db.exec(`DELETE FROM platform.tenants WHERE id = $1`, id)
	})
	return id
}
