package inquiry

import (
	"context"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// Scope limits an operation to one tenant's inquiries or one manager's
// portfolio. Create it with AsTenant or AsManager; the zero Scope is rejected.
type Scope struct {
	setting string // read by the row-level security policies
	filter  string // the same condition for queries on inquiries i, with id as $1
	id      uuid.UUID
}

func AsTenant(tenantID uuid.UUID) Scope {
	return Scope{
		setting: "app.tenant_id",
		filter:  `i.tenant_id = $1`,
		id:      tenantID,
	}
}

func AsManager(managerID uuid.UUID) Scope {
	return Scope{
		setting: "app.manager_id",
		filter:  `i.tenant_id IN (SELECT mt.tenant_id FROM platform.manager_tenants mt WHERE mt.manager_id = $1)`,
		id:      managerID,
	}
}

// withScope runs fn in a transaction that row-level security limits to the scope.
func (s *Service) withScope(ctx context.Context, scope Scope, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// true makes the setting local to the transaction, so it can't leak through the pool.
		if _, err := tx.Exec(ctx, `SELECT set_config($1, $2, true)`, scope.setting, scope.id.String()); err != nil {
			return err
		}
		return fn(tx)
	})
}
