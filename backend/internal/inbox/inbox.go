// Package inbox is the HTTP API behind the managers' web inbox.
package inbox

import (
	"context"
	"time"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/router"
)

type Config struct {
	// FrontendOrigin is the origin browsers may call the inbox from.
	FrontendOrigin string `koanf:"frontend_origin"`
}

type Service struct {
	cfg       Config
	platform  PlatformRecords
	inquiries Inquiries
}

// PlatformRecords reads managers, tenants and maintenance cases from the existing
// platform.
type PlatformRecords interface {
	ListManagers(ctx context.Context) ([]inquiry.Manager, error)
	ListTenantsByManager(ctx context.Context, managerID uuid.UUID) ([]inquiry.Tenant, error)
	ListMaintenanceCasesByManager(ctx context.Context, managerID uuid.UUID) ([]inquiry.MaintenanceCase, error)
}

type Inquiries interface {
	ListByManager(ctx context.Context, managerID uuid.UUID) ([]inquiry.Inquiry, error)
	Get(ctx context.Context, scope inquiry.Scope, inquiryID uuid.UUID) (inquiry.Inquiry, error)
	SendMessageToTenant(ctx context.Context, scope inquiry.Scope, inquiryID uuid.UUID, author inquiry.Author, body string) (inquiry.Message, error)
	// Resolve returns errs.ErrInquiryChanged if there is a message later than
	// lastMessageAt.
	Resolve(ctx context.Context, managerID, inquiryID uuid.UUID, lastMessageAt time.Time) error
	GetMaintenanceCase(ctx context.Context, tenantID, inquiryID uuid.UUID) (inquiry.MaintenanceCase, error)
	// UpdateMaintenanceCase also tells the tenant. If only that fails, the change
	// stays and notificationFailed is true.
	UpdateMaintenanceCase(ctx context.Context, managerID, caseID uuid.UUID, status inquiry.CaseStatus, scheduledFor *time.Time) (mc inquiry.MaintenanceCase, notificationFailed bool, err error)
}

func New(cfg Config, platform PlatformRecords, inquiries Inquiries) *Service {
	return &Service{cfg: cfg, platform: platform, inquiries: inquiries}
}

func (s *Service) RegisterRoutes(r *router.Group) {
	r.HandleFunc("GET /managers", s.allowFrontend(s.handleListManagers))
	r.HandleFunc("GET /inquiries", s.allowFrontend(s.handleListInquiries))
	r.HandleFunc("GET /inquiries/{id}", s.allowFrontend(s.handleGetInquiry))
	r.HandleFunc("PATCH /inquiries/{id}", s.allowFrontend(s.handleUpdateInquiry))
	r.HandleFunc("POST /inquiries/{id}/reply", s.allowFrontend(s.handleSendMessageToTenant))
	r.HandleFunc("GET /maintenance-cases", s.allowFrontend(s.handleListMaintenanceCases))
	r.HandleFunc("PATCH /maintenance-cases/{id}", s.allowFrontend(s.handleUpdateMaintenanceCase))
	r.HandleFunc("OPTIONS /", s.allowFrontend(handlePreflight))
}
