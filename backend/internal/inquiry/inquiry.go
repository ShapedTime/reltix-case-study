// Package inquiry owns inquiries and their messages in Postgres.
package inquiry

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound means the inquiry doesn't exist or is outside the caller's scope.
// Callers can't tell which, so it doesn't reveal other tenants' inquiries.
var ErrNotFound = errors.New("inquiry not found")

type Config struct {
	DatabaseURL string `koanf:"database_url"`
}

type Service struct {
	pool *pgxpool.Pool
}

// New connects to the database and fails if it is unreachable, not migrated, or
// if the configured user bypasses row-level security.
func New(ctx context.Context, cfg Config) (*Service, error) {
	// pgx accepts an empty URL and falls back to its own defaults.
	if cfg.DatabaseURL == "" {
		return nil, errors.New("inquiry.database_url is required")
	}
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := checkRowSecurity(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return &Service{pool: pool}, nil
}

func checkRowSecurity(ctx context.Context, pool *pgxpool.Pool) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var active bool
	if err := pool.QueryRow(ctx, `SELECT row_security_active('inquiry.inquiries')`).Scan(&active); err != nil {
		return fmt.Errorf("check row-level security: %w", err)
	}
	if !active {
		return errors.New("the database user bypasses row-level security, connect as reltix_app")
	}
	return nil
}

// Create opens an inquiry with the tenant's first message. An empty category
// means the message could not be categorized.
func (s *Service) Create(ctx context.Context, tenantID uuid.UUID, category Category, text string) (Inquiry, error) {
	var inq Inquiry
	err := s.withScope(ctx, AsTenant(tenantID), func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `
			INSERT INTO inquiry.inquiries (tenant_id, category)
			VALUES ($1, NULLIF($2, ''))
			RETURNING id, reference, tenant_id, COALESCE(category, '') AS category,
			          status, created_at, last_message_at`,
			tenantID, category)
		var err error
		inq, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Inquiry])
		if err != nil {
			return err
		}

		rows, _ = tx.Query(ctx, `
			INSERT INTO inquiry.inquiry_messages (inquiry_id, tenant_id, direction, author, body)
			VALUES ($1, $2, 'in', 'tenant', $3)
			RETURNING id, author, body, created_at`,
			inq.ID, tenantID, text)
		msg, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Message])
		inq.Messages = []Message{msg}
		return err
	})
	if err != nil {
		return Inquiry{}, fmt.Errorf("create inquiry: %w", err)
	}
	return inq, nil
}

// AppendMessage adds a message to an inquiry within the scope.
func (s *Service) AppendMessage(ctx context.Context, scope Scope, inquiryID uuid.UUID, author Author, body string) (Message, error) {
	var msg Message
	err := s.withScope(ctx, scope, func(tx pgx.Tx) error {
		var tenantID uuid.UUID
		var err error
		if scope.isManager() {
			err = tx.QueryRow(ctx, `
				UPDATE inquiry.inquiries
				SET last_message_at = now(), updated_at = now()
				WHERE id = $1
				  AND tenant_id IN (SELECT tenant_id FROM platform.manager_tenants WHERE manager_id = $2)
				RETURNING tenant_id`,
				inquiryID, scope.managerID).Scan(&tenantID)
		} else {
			err = tx.QueryRow(ctx, `
				UPDATE inquiry.inquiries
				SET last_message_at = now(), updated_at = now()
				WHERE id = $1
				  AND tenant_id = $2
				RETURNING tenant_id`,
				inquiryID, scope.tenantID).Scan(&tenantID)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}

		direction := "out"
		if author == AuthorTenant {
			direction = "in"
		}
		rows, _ := tx.Query(ctx, `
			INSERT INTO inquiry.inquiry_messages (inquiry_id, tenant_id, direction, author, body)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id, author, body, created_at`,
			inquiryID, tenantID, direction, author, body)
		msg, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Message])
		return err
	})
	if err != nil {
		return Message{}, fmt.Errorf("append message: %w", err)
	}
	return msg, nil
}

// Get returns an inquiry within the scope, with its messages.
func (s *Service) Get(ctx context.Context, scope Scope, inquiryID uuid.UUID) (Inquiry, error) {
	var inqs []Inquiry
	err := s.withScope(ctx, scope, func(tx pgx.Tx) error {
		var rows pgx.Rows
		if scope.isManager() {
			rows, _ = tx.Query(ctx, `
				SELECT i.id, i.reference, i.tenant_id, COALESCE(i.category, '') AS category,
				       i.status, i.created_at, i.last_message_at,
				       m.id         AS message_id,
				       m.author     AS message_author,
				       m.body       AS message_body,
				       m.created_at AS message_created_at
				FROM inquiry.inquiries i
				JOIN inquiry.inquiry_messages m ON m.tenant_id = i.tenant_id AND m.inquiry_id = i.id
				WHERE i.id = $1
				  AND i.tenant_id IN (SELECT tenant_id FROM platform.manager_tenants WHERE manager_id = $2)
				ORDER BY m.created_at`,
				inquiryID, scope.managerID)
		} else {
			rows, _ = tx.Query(ctx, `
				SELECT i.id, i.reference, i.tenant_id, COALESCE(i.category, '') AS category,
				       i.status, i.created_at, i.last_message_at,
				       m.id         AS message_id,
				       m.author     AS message_author,
				       m.body       AS message_body,
				       m.created_at AS message_created_at
				FROM inquiry.inquiries i
				JOIN inquiry.inquiry_messages m ON m.tenant_id = i.tenant_id AND m.inquiry_id = i.id
				WHERE i.id = $1
				  AND i.tenant_id = $2
				ORDER BY m.created_at`,
				inquiryID, scope.tenantID)
		}
		var err error
		inqs, err = collectWithMessages(rows)
		return err
	})
	if err == nil && len(inqs) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return Inquiry{}, fmt.Errorf("get inquiry: %w", err)
	}
	return inqs[0], nil
}

// ListByManager returns the inquiries of the manager's tenants: those that need
// the manager first, then by latest message. Messages are not loaded.
func (s *Service) ListByManager(ctx context.Context, managerID uuid.UUID) ([]Inquiry, error) {
	var inqs []Inquiry
	err := s.withScope(ctx, AsManager(managerID), func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `
			SELECT id, reference, tenant_id, COALESCE(category, '') AS category,
			       status, created_at, last_message_at
			FROM inquiry.inquiries
			WHERE tenant_id IN (SELECT tenant_id FROM platform.manager_tenants WHERE manager_id = $1)
			ORDER BY (status = 'needs_manager') DESC, last_message_at DESC`,
			managerID)
		var err error
		inqs, err = pgx.CollectRows(rows, pgx.RowToStructByName[Inquiry])
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list inquiries: %w", err)
	}
	return inqs, nil
}

// ListByTenant returns the tenant's inquiries with all their messages, by latest
// message, newest first. limit caps the number of inquiries; 0 returns all.
func (s *Service) ListByTenant(ctx context.Context, tenantID uuid.UUID, limit int) ([]Inquiry, error) {
	var inqs []Inquiry
	err := s.withScope(ctx, AsTenant(tenantID), func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `
			SELECT i.id, i.reference, i.tenant_id, COALESCE(i.category, '') AS category,
			       i.status, i.created_at, i.last_message_at,
			       m.id         AS message_id,
			       m.author     AS message_author,
			       m.body       AS message_body,
			       m.created_at AS message_created_at
			-- Limit the inquiries before joining, so the limit counts inquiries, not messages.
			FROM (
			  SELECT *
			  FROM inquiry.inquiries
			  WHERE tenant_id = $1
			  ORDER BY last_message_at DESC
			  LIMIT NULLIF($2, 0) -- LIMIT NULL means no limit
			) i
			JOIN inquiry.inquiry_messages m ON m.tenant_id = i.tenant_id AND m.inquiry_id = i.id
			ORDER BY i.last_message_at DESC, i.id, m.created_at`,
			tenantID, limit)
		var err error
		inqs, err = collectWithMessages(rows)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list inquiries: %w", err)
	}
	return inqs, nil
}

// collectWithMessages reads rows of inquiries joined with their messages, one
// row per message, into inquiries that each hold their messages. The query
// selects the inquiry columns and the message columns as message_id,
// message_author, message_body and message_created_at, and returns the rows of
// one inquiry next to each other.
func collectWithMessages(rows pgx.Rows) ([]Inquiry, error) {
	type row struct {
		Inquiry
		MessageID        uuid.UUID `db:"message_id"`
		MessageAuthor    Author    `db:"message_author"`
		MessageBody      string    `db:"message_body"`
		MessageCreatedAt time.Time `db:"message_created_at"`
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByName[row])
	if err != nil {
		return nil, err
	}

	var inqs []Inquiry
	for _, r := range found {
		if len(inqs) == 0 || inqs[len(inqs)-1].ID != r.ID {
			inqs = append(inqs, r.Inquiry)
		}
		last := &inqs[len(inqs)-1]
		last.Messages = append(last.Messages, Message{
			ID:        r.MessageID,
			Author:    r.MessageAuthor,
			Body:      r.MessageBody,
			CreatedAt: r.MessageCreatedAt,
		})
	}
	return inqs, nil
}
