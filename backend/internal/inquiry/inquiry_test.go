package inquiry

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/url"
	"os"
	"slices"
	"strconv"
	"testing"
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
	escalated, older, newer, other := create(tenantA), create(tenantA), create(tenantB), create(tenantC)
	db.exec(`UPDATE inquiry.inquiries SET status = 'needs_manager' WHERE id = $1`, escalated)

	for name, tt := range map[string]struct {
		manager uuid.UUID
		want    []uuid.UUID
	}{
		"M1": {m1, []uuid.UUID{escalated, newer, older}},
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
		db.exec(`DELETE FROM platform.manager_tenants WHERE tenant_id = $1`, id)
		db.exec(`DELETE FROM platform.tenants WHERE id = $1`, id)
	})
	return id
}
