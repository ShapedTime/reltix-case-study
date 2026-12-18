package inquiry

import (
	"context"
	"errors"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// Scope limits an operation to one tenant's inquiries or one manager's
// portfolio. Create it with AsTenant or AsManager; the zero Scope is rejected.
type Scope struct {
	tenantID  uuid.UUID // set by AsTenant
	managerID uuid.UUID // set by AsManager
}

func AsTenant(tenantID uuid.UUID) Scope {
	return Scope{tenantID: tenantID}
}

func AsManager(managerID uuid.UUID) Scope {
	return Scope{managerID: managerID}
}

func (s Scope) isManager() bool {
	return s.managerID != uuid.Nil()
}

// withScope runs fn in a transaction that row-level security limits to the scope.
func (s *Service) withScope(ctx context.Context, scope Scope, fn func(store) error) error {
	// The settings are read by the row-level security policies.
	var setting string
	var id uuid.UUID
	switch {
	case scope.tenantID != uuid.Nil():
		setting, id = "app.tenant_id", scope.tenantID
	case scope.managerID != uuid.Nil():
		setting, id = "app.manager_id", scope.managerID
	default:
		return errors.New("empty scope")
	}

	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// true makes the setting local to the transaction, so it can't leak through the pool.
		if _, err := tx.Exec(ctx, `SELECT set_config($1, $2, true)`, setting, id.String()); err != nil {
			return err
		}
		return fn(store{tx})
	})
}
