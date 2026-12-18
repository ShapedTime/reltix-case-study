package inquiry

import (
	"context"
	"errors"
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
