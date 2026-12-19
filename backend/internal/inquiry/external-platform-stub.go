package inquiry

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
)

type ExternalPlatformStub struct {
	pool *pgxpool.Pool
}

func NewExternalPlatformStub(pool *pgxpool.Pool) *ExternalPlatformStub {
	return &ExternalPlatformStub{pool: pool}
}

// GetTenantIDByExternalID returns the tenant with the channel identity. It
// returns errs.ErrTenantNotFound if no tenant has it.
func (s *ExternalPlatformStub) GetTenantIDByExternalID(ctx context.Context, externalID string, channel string) (uuid.UUID, error) {
	if channel != "telegram" {
		return uuid.Nil(), errors.New("unsupported channel: " + channel)
	}

	var tenantID uuid.UUID
	err := s.pool.QueryRow(
		ctx,
		`SELECT id FROM platform.tenants WHERE telegram_user_id = $1`,
		externalID,
	).Scan(&tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil(), errs.ErrTenantNotFound
	}
	if err != nil {
		return uuid.Nil(), err
	}
	return tenantID, nil
}

// GetExternalIDByTenantID returns the tenant's identity on the channel. It
// returns errs.ErrTenantNotFound if the tenant doesn't exist.
func (s *ExternalPlatformStub) GetExternalIDByTenantID(ctx context.Context, tenantID uuid.UUID, channel string) (string, error) {
	if channel != "telegram" {
		return "", errors.New("unsupported channel: " + channel)
	}

	var externalID string
	err := s.pool.QueryRow(
		ctx,
		`SELECT telegram_user_id::text FROM platform.tenants WHERE id = $1`,
		tenantID,
	).Scan(&externalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errs.ErrTenantNotFound
	}
	if err != nil {
		return "", err
	}
	return externalID, nil
}

// ListManagers returns all managers, by name.
func (s *ExternalPlatformStub) ListManagers(ctx context.Context) ([]Manager, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT id, name
		FROM platform.managers
		ORDER BY name, id`)
	managers, err := pgx.CollectRows(rows, pgx.RowToStructByName[Manager])
	if err != nil {
		return nil, fmt.Errorf("list managers: %w", err)
	}
	return managers, nil
}

// ListTenantsByManager returns the tenants in the manager's portfolio, by name.
func (s *ExternalPlatformStub) ListTenantsByManager(ctx context.Context, managerID uuid.UUID) ([]Tenant, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT id, name
		FROM platform.tenants
		WHERE id IN (SELECT tenant_id FROM platform.manager_tenants WHERE manager_id = $1)
		ORDER BY name, id`,
		managerID)
	tenants, err := pgx.CollectRows(rows, pgx.RowToStructByName[Tenant])
	if err != nil {
		return nil, fmt.Errorf("list tenants: %w", err)
	}
	return tenants, nil
}

// CreateMaintenanceCase opens a maintenance case for the tenant.
func (s *ExternalPlatformStub) CreateMaintenanceCase(ctx context.Context, tenantID uuid.UUID, description string) (MaintenanceCase, error) {
	rows, _ := s.pool.Query(ctx, `
		INSERT INTO platform.maintenance_cases (tenant_id, description)
		VALUES ($1, $2)
		RETURNING id, tenant_id, description, status, scheduled_for`,
		tenantID, description)
	mc, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[MaintenanceCase])
	if err != nil {
		return MaintenanceCase{}, fmt.Errorf("insert platform case: %w", err)
	}
	return mc, nil
}

// GetMaintenanceCase returns the tenant's case. It returns
// errs.ErrMaintenanceCaseNotFound if it doesn't exist or is not the tenant's.
func (s *ExternalPlatformStub) GetMaintenanceCase(ctx context.Context, tenantID, caseID uuid.UUID) (MaintenanceCase, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT id, tenant_id, description, status, scheduled_for
		FROM platform.maintenance_cases
		WHERE id = $1
		  AND tenant_id = $2`,
		caseID, tenantID)
	mc, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[MaintenanceCase])
	if errors.Is(err, pgx.ErrNoRows) {
		return MaintenanceCase{}, errs.ErrMaintenanceCaseNotFound
	}
	if err != nil {
		return MaintenanceCase{}, fmt.Errorf("select platform case: %w", err)
	}
	return mc, nil
}

// ListMaintenanceCasesByManager returns the cases of the manager's tenants: open
// ones first, then scheduled ones by date, then the closed ones.
func (s *ExternalPlatformStub) ListMaintenanceCasesByManager(ctx context.Context, managerID uuid.UUID) ([]MaintenanceCase, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT id, tenant_id, description, status, scheduled_for
		FROM platform.maintenance_cases
		WHERE tenant_id IN (SELECT tenant_id FROM platform.manager_tenants WHERE manager_id = $1)
		ORDER BY CASE status WHEN 'open' THEN 1 WHEN 'scheduled' THEN 2 ELSE 3 END, scheduled_for, id`,
		managerID)
	cases, err := pgx.CollectRows(rows, pgx.RowToStructByName[MaintenanceCase])
	if err != nil {
		return nil, fmt.Errorf("list platform cases: %w", err)
	}
	return cases, nil
}

// UpdateMaintenanceCase sets the status of a case of the manager's tenants, and
// the date of the visit unless scheduledFor is nil. It returns
// errs.ErrMaintenanceCaseNotFound if the case doesn't exist or is not one of the
// manager's.
func (s *ExternalPlatformStub) UpdateMaintenanceCase(ctx context.Context, managerID, caseID uuid.UUID, status CaseStatus, scheduledFor *time.Time) (MaintenanceCase, error) {
	rows, _ := s.pool.Query(ctx, `
		UPDATE platform.maintenance_cases
		SET status = $3, scheduled_for = COALESCE($4, scheduled_for)
		WHERE id = $1
		  AND tenant_id IN (SELECT tenant_id FROM platform.manager_tenants WHERE manager_id = $2)
		RETURNING id, tenant_id, description, status, scheduled_for`,
		caseID, managerID, status, scheduledFor)
	mc, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[MaintenanceCase])
	if errors.Is(err, pgx.ErrNoRows) {
		return MaintenanceCase{}, errs.ErrMaintenanceCaseNotFound
	}
	if err != nil {
		return MaintenanceCase{}, fmt.Errorf("update platform case: %w", err)
	}
	return mc, nil
}
