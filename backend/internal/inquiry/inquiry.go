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

const (
	inquiryColumns = `i.id, i.reference, i.tenant_id, COALESCE(i.category, '') AS category, i.status, i.created_at, i.last_message_at`
	messageColumns = `m.id, m.author, m.body, m.created_at`
)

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
		rows, _ := tx.Query(ctx,
			`INSERT INTO inquiry.inquiries AS i (tenant_id, category)
			 VALUES ($1, NULLIF($2, ''))
			 RETURNING `+inquiryColumns,
			tenantID, category)
		var err error
		if inq, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Inquiry]); err != nil {
			return err
		}

		msg, err := insertMessage(ctx, tx, inq.ID, tenantID, AuthorTenant, text)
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
		err := tx.QueryRow(ctx,
			`UPDATE inquiry.inquiries i
			 SET last_message_at = now(), updated_at = now()
			 WHERE `+scope.filter+` AND i.id = $2
			 RETURNING i.tenant_id`,
			scope.id, inquiryID).Scan(&tenantID)
		if err != nil {
			return notFound(err)
		}

		msg, err = insertMessage(ctx, tx, inquiryID, tenantID, author, body)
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
		var err error
		inqs, err = selectWithMessages(ctx, tx, scope, `AND i.id = $2`, inquiryID)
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
	scope := AsManager(managerID)
	err := s.withScope(ctx, scope, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx,
			`SELECT `+inquiryColumns+`
			 FROM inquiry.inquiries i
			 WHERE `+scope.filter+`
			 ORDER BY (i.status = $2) DESC, i.last_message_at DESC`,
			scope.id, StatusNeedsManager)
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
	scope := AsTenant(tenantID)
	err := s.withScope(ctx, scope, func(tx pgx.Tx) error {
		var err error
		inqs, err = selectWithMessages(ctx, tx, scope,
			`ORDER BY i.last_message_at DESC LIMIT NULLIF($2, 0)`, limit)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list inquiries: %w", err)
	}
	return inqs, nil
}

// selectWithMessages returns the inquiries within the scope, each with its
// messages oldest first, by latest message, newest first. rest ends the query
// that selects the inquiries, with arg as $2; the messages are joined to its
// result, so a limit there counts inquiries.
func selectWithMessages(ctx context.Context, tx pgx.Tx, scope Scope, rest string, arg any) ([]Inquiry, error) {
	// One row per message. The message columns are renamed so they don't
	// clash with the inquiry's.
	type row struct {
		Inquiry
		MessageID        uuid.UUID `db:"message_id"`
		MessageAuthor    Author    `db:"message_author"`
		MessageBody      string    `db:"message_body"`
		MessageCreatedAt time.Time `db:"message_created_at"`
	}
	rows, _ := tx.Query(ctx,
		`SELECT `+inquiryColumns+`,
		        m.id AS message_id, m.author AS message_author,
		        m.body AS message_body, m.created_at AS message_created_at
		 FROM (SELECT * FROM inquiry.inquiries i WHERE `+scope.filter+` `+rest+`) i
		 JOIN inquiry.inquiry_messages m ON m.tenant_id = i.tenant_id AND m.inquiry_id = i.id
		 ORDER BY i.last_message_at DESC, i.id, m.created_at`,
		scope.id, arg)
	found, err := pgx.CollectRows(rows, pgx.RowToStructByName[row])
	if err != nil {
		return nil, err
	}

	// The rows of one inquiry are next to each other.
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

func insertMessage(ctx context.Context, tx pgx.Tx, inquiryID, tenantID uuid.UUID, author Author, body string) (Message, error) {
	direction := "out"
	if author == AuthorTenant {
		direction = "in"
	}
	rows, _ := tx.Query(ctx,
		`INSERT INTO inquiry.inquiry_messages AS m (inquiry_id, tenant_id, direction, author, body)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING `+messageColumns,
		inquiryID, tenantID, direction, author, body)
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Message])
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
