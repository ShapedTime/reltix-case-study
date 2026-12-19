// Package inquiry owns inquiries and their messages in Postgres.
package inquiry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
)

type Config struct {
	DatabaseURL string `koanf:"database_url"`
}

type Service struct {
	pool                 *pgxpool.Pool
	ExternalPlatformStub *ExternalPlatformStub
	gateway              Gateway
}

type Gateway interface {
	SendMessageToTenant(ctx context.Context, tenantID uuid.UUID, text string) error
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

	// The stub gets its own connections. CreateMaintenanceCase and, through the
	// gateway, SendMessageToTenant call it while holding one of ours, so with a
	// shared pool concurrent calls could deadlock.
	platformPool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("open platform stub database: %w", err)
	}
	return &Service{pool: pool, ExternalPlatformStub: NewExternalPlatformStub(platformPool)}, nil
}

// SetGateway sets the gateway that SendMessageToTenant sends through. It is not
// an argument of New, because the gateway needs the orchestrator, which needs
// this service. Call it before the service is used.
func (s *Service) SetGateway(gateway Gateway) {
	s.gateway = gateway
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
// means the message could not be categorized. An emergency is escalated at once,
// so that there is never one the manager doesn't know about.
func (s *Service) Create(ctx context.Context, tenantID uuid.UUID, category Category, text string) (Inquiry, error) {
	var inq Inquiry
	err := s.withScope(ctx, AsTenant(tenantID), func(db store) error {
		var err error
		inq, err = db.insertInquiry(ctx, tenantID, category)
		if err != nil {
			return err
		}
		msg, err := db.insertMessage(ctx, inq.ID, tenantID, direction(AuthorTenant), AuthorTenant, text)
		if err != nil {
			return err
		}
		inq.Messages = []Message{msg}

		if category == CategoryEmergency {
			if err := db.escalateInquiry(ctx, tenantID, inq.ID, ReasonEmergency); err != nil {
				return err
			}
			inq.Status = StatusNeedsManager
			inq.HandledBy = HandledByManager
			inq.EscalationReason = ReasonEmergency
		}
		return nil
	})
	if err != nil {
		return Inquiry{}, fmt.Errorf("create inquiry: %w", err)
	}
	return inq, nil
}

// AppendMessage adds a message to an inquiry within the scope and returns the
// inquiry as it is now, with its messages. A manager's message makes the manager
// handle the inquiry instead of the bot. Its status then follows the conversation:
// a manager's message sets waiting_on_tenant, the tenant's sets needs_manager.
func (s *Service) AppendMessage(ctx context.Context, scope Scope, inquiryID uuid.UUID, author Author, body string) (Inquiry, error) {
	var inq Inquiry
	err := s.withScope(ctx, scope, func(db store) error {
		tenantID, err := db.touchInquiry(ctx, scope, inquiryID, author)
		if err != nil {
			return err
		}
		if _, err := db.insertMessage(ctx, inquiryID, tenantID, direction(author), author, body); err != nil {
			return err
		}
		inq, err = db.selectInquiry(ctx, scope, inquiryID)
		return err
	})
	if err != nil {
		return Inquiry{}, fmt.Errorf("append message: %w", err)
	}
	return inq, nil
}

// SendMessageToTenant adds a message to an inquiry within the scope and sends it
// to the tenant. If sending fails, nothing is saved. The inquiry's handler and
// status change as in AppendMessage.
func (s *Service) SendMessageToTenant(ctx context.Context, scope Scope, inquiryID uuid.UUID, author Author, body string) (Message, error) {
	var msg Message
	err := s.withScope(ctx, scope, func(db store) error {
		inq, err := db.selectInquiry(ctx, scope, inquiryID)
		if err != nil {
			return err
		}
		msg, err = db.insertMessage(ctx, inquiryID, inq.TenantID, direction(author), author, body)
		if err != nil {
			return err
		}
		if err := s.gateway.SendMessageToTenant(ctx, inq.TenantID, body); err != nil {
			return err
		}
		// Last, because it locks the inquiry: new messages from the tenant would
		// have to wait for the send.
		_, err = db.touchInquiry(ctx, scope, inquiryID, author)
		return err
	})
	if err != nil {
		return Message{}, fmt.Errorf("send message to tenant: %w", err)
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
// the manager first, emergencies before others, and resolved ones last. Within
// these, they are sorted by latest message. Messages are not loaded.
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

// Escalate calls the manager to the tenant's inquiry. They then handle it until it
// is resolved. Only with ReasonLLMUnavailable and ReasonReplyUnavailable, the
// handler stays the same, so that the bot answers the next message if it can. An
// emergency keeps that reason.
func (s *Service) Escalate(ctx context.Context, tenantID, inquiryID uuid.UUID, reason EscalationReason) error {
	err := s.withScope(ctx, AsTenant(tenantID), func(db store) error {
		return db.escalateInquiry(ctx, tenantID, inquiryID, reason)
	})
	if err != nil {
		return fmt.Errorf("escalate inquiry: %w", err)
	}
	return nil
}

// Resolve closes an inquiry of the manager's tenants. The bot then handles it
// again, except for an emergency, which stays with the manager. lastMessageAt is
// the LastMessageAt that the manager has seen: if there is a later message, Resolve
// returns errs.ErrInquiryChanged, so that they don't miss it.
func (s *Service) Resolve(ctx context.Context, managerID, inquiryID uuid.UUID, lastMessageAt time.Time) error {
	err := s.withScope(ctx, AsManager(managerID), func(db store) error {
		return db.resolveByManager(ctx, managerID, inquiryID, lastMessageAt)
	})
	if err != nil {
		return fmt.Errorf("resolve inquiry: %w", err)
	}
	return nil
}

// ResolveByBot closes the tenant's inquiry. It returns
// errs.ErrInquiryNeedsManager unless the bot alone is handling it.
func (s *Service) ResolveByBot(ctx context.Context, tenantID, inquiryID uuid.UUID) error {
	err := s.withScope(ctx, AsTenant(tenantID), func(db store) error {
		return db.resolveByBot(ctx, tenantID, inquiryID)
	})
	if err != nil {
		return fmt.Errorf("resolve inquiry: %w", err)
	}
	return nil
}

// UpdateCategory sets the category of the tenant's inquiry.
func (s *Service) UpdateCategory(ctx context.Context, tenantID, inquiryID uuid.UUID, category Category) error {
	err := s.withScope(ctx, AsTenant(tenantID), func(db store) error {
		return db.updateCategory(ctx, tenantID, inquiryID, category)
	})
	if err != nil {
		return fmt.Errorf("update category: %w", err)
	}
	return nil
}

// CreateMaintenanceCase opens a maintenance case in the platform for the tenant's
// inquiry. It returns errs.ErrMaintenanceCaseExists if the inquiry already has one.
func (s *Service) CreateMaintenanceCase(ctx context.Context, tenantID, inquiryID uuid.UUID, description string) (MaintenanceCase, error) {
	var mc MaintenanceCase
	// The inquiry stays locked during the platform call, so that two messages
	// handled at once can't open two cases. The platform is a separate system: if
	// linking fails, the case it opened stays there without an inquiry.
	err := s.withScope(ctx, AsTenant(tenantID), func(db store) error {
		hasCase, err := db.lockInquiry(ctx, tenantID, inquiryID)
		if err != nil {
			return err
		}
		if hasCase {
			return errs.ErrMaintenanceCaseExists
		}
		mc, err = s.ExternalPlatformStub.CreateMaintenanceCase(ctx, tenantID, description)
		if err != nil {
			return err
		}
		return db.linkMaintenanceCase(ctx, tenantID, inquiryID, mc.ID)
	})
	if err != nil {
		return MaintenanceCase{}, fmt.Errorf("create maintenance case: %w", err)
	}
	return mc, nil
}

// GetMaintenanceCase returns the case of the tenant's inquiry as it is now in
// the platform. It returns errs.ErrMaintenanceCaseNotFound if there is none.
func (s *Service) GetMaintenanceCase(ctx context.Context, tenantID, inquiryID uuid.UUID) (MaintenanceCase, error) {
	var caseID uuid.UUID
	err := s.withScope(ctx, AsTenant(tenantID), func(db store) error {
		var err error
		caseID, err = db.selectMaintenanceCaseID(ctx, tenantID, inquiryID)
		return err
	})
	if err != nil {
		return MaintenanceCase{}, fmt.Errorf("get maintenance case: %w", err)
	}

	mc, err := s.ExternalPlatformStub.GetMaintenanceCase(ctx, tenantID, caseID)
	if err != nil {
		return MaintenanceCase{}, fmt.Errorf("get maintenance case: %w", err)
	}
	return mc, nil
}

// UpdateMaintenanceCase sets the status of a case of the manager's tenants, with
// the date of the visit if it is scheduled, and tells the tenant. The change stays
// if the tenant can't be told; notificationFailed is then true. Once the tenant
// knows that the case is closed, its inquiry is resolved, unless it needs the
// manager. It returns errs.ErrMaintenanceCaseNotFound if the case is not one of the
// manager's.
func (s *Service) UpdateMaintenanceCase(ctx context.Context, managerID, caseID uuid.UUID, status CaseStatus, scheduledFor *time.Time) (mc MaintenanceCase, notificationFailed bool, err error) {
	mc, err = s.ExternalPlatformStub.UpdateMaintenanceCase(ctx, managerID, caseID, status, scheduledFor)
	if err != nil {
		return MaintenanceCase{}, false, fmt.Errorf("update maintenance case: %w", err)
	}
	if err := s.notifyCaseUpdate(ctx, mc); err != nil {
		slog.Error("notify tenant of case update", "case_id", mc.ID, "err", err)
		return mc, true, nil
	}

	if mc.Status == CaseCancelled || mc.Status == CaseDone {
		err := s.withScope(ctx, AsTenant(mc.TenantID), func(db store) error {
			return db.resolveByClosedCase(ctx, mc.TenantID, mc.ID)
		})
		if err != nil {
			// The case is saved and the tenant knows. The manager can still resolve it.
			slog.Error("resolve the closed case's inquiry", "case_id", mc.ID, "err", err)
		}
	}
	return mc, false, nil
}

// notifyCaseUpdate tells the tenant about the case's new status, in the inquiry
// it belongs to. A visit in the past is only for the records, so the tenant isn't
// told about it.
func (s *Service) notifyCaseUpdate(ctx context.Context, mc MaintenanceCase) error {
	// UTC, as in the frontend, which warns the manager about a past date.
	today := time.Now().UTC().Format(time.DateOnly)
	if mc.Status == CaseScheduled && mc.ScheduledFor.Format(time.DateOnly) < today {
		return nil
	}

	var inquiryID uuid.UUID
	var reference string
	err := s.withScope(ctx, AsTenant(mc.TenantID), func(db store) error {
		var err error
		inquiryID, reference, err = db.selectInquiryByCase(ctx, mc.TenantID, mc.ID)
		return err
	})
	if err != nil {
		return fmt.Errorf("find the case's inquiry: %w", err)
	}

	var text string
	switch mc.Status {
	case CaseScheduled:
		text = fmt.Sprintf("Your repair visit (%s) is scheduled for %s.", reference, mc.ScheduledFor.Format("2 January 2006"))
	case CaseCancelled:
		text = fmt.Sprintf("Your repair (%s) has been cancelled. If you still need help, reply here.", reference)
	case CaseDone:
		text = fmt.Sprintf("Your repair (%s) is marked as done. If something still isn't right, reply here.", reference)
	default:
		return fmt.Errorf("no message for status %q", mc.Status)
	}
	// Not as the manager: that would count as their answer, so they would take over
	// from the bot.
	_, err = s.SendMessageToTenant(ctx, AsTenant(mc.TenantID), inquiryID, AuthorSystem, text)
	return err
}

// direction returns "in" for the tenant's messages and "out" for everyone else's.
func direction(author Author) string {
	if author == AuthorTenant {
		return "in"
	}
	return "out"
}
