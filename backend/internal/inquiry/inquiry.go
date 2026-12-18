// Package inquiry owns inquiries and their messages in Postgres.
package inquiry

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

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
	err := s.withScope(ctx, AsTenant(tenantID), func(db store) error {
		var err error
		inq, err = db.insertInquiry(ctx, tenantID, category)
		if err != nil {
			return err
		}
		msg, err := db.insertMessage(ctx, inq.ID, tenantID, direction(AuthorTenant), AuthorTenant, text)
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
	err := s.withScope(ctx, scope, func(db store) error {
		tenantID, err := db.touchInquiry(ctx, scope, inquiryID)
		if err != nil {
			return err
		}
		msg, err = db.insertMessage(ctx, inquiryID, tenantID, direction(author), author, body)
		return err
	})
	if err != nil {
		return Message{}, fmt.Errorf("append message: %w", err)
	}
	return msg, nil
}

// Get returns an inquiry within the scope, with its messages.
func (s *Service) Get(ctx context.Context, scope Scope, inquiryID uuid.UUID) (Inquiry, error) {
	var inq Inquiry
	err := s.withScope(ctx, scope, func(db store) error {
		var err error
		inq, err = db.selectInquiry(ctx, scope, inquiryID)
		return err
	})
	if err != nil {
		return Inquiry{}, fmt.Errorf("get inquiry: %w", err)
	}
	return inq, nil
}

// ListByManager returns the inquiries of the manager's tenants: those that need
// the manager first, then by latest message. Messages are not loaded.
func (s *Service) ListByManager(ctx context.Context, managerID uuid.UUID) ([]Inquiry, error) {
	var inqs []Inquiry
	err := s.withScope(ctx, AsManager(managerID), func(db store) error {
		var err error
		inqs, err = db.selectInquiriesByManager(ctx, managerID)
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
	err := s.withScope(ctx, AsTenant(tenantID), func(db store) error {
		var err error
		inqs, err = db.selectInquiriesByTenant(ctx, tenantID, limit)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list inquiries: %w", err)
	}
	return inqs, nil
}

// direction returns "in" for the tenant's messages and "out" for everyone else's.
func direction(author Author) string {
	if author == AuthorTenant {
		return "in"
	}
	return "out"
}
