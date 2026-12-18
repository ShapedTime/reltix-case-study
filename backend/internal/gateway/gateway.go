package gateway

import (
	"context"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/router"
)

type Config struct {
	EnableInbound bool `koanf:"-"`
}

type Service struct {
	cfg                   Config
	tenantRecordsProvider TenantRecordsProvider
	orchestrator          Orchestrator
}

type TenantRecordsProvider interface {
	GetTenantIDByExternalID(ctx context.Context, externalID string, channel string) (uuid.UUID, error)
}

type Orchestrator interface {
	// IngestInboundMessage is called when a new message arrives from the gateway.
	IngestInboundMessage(tenantID string, text string)
}

func New(cfg Config, tenantRecordsProvider TenantRecordsProvider, orchestrator Orchestrator) *Service {
	return &Service{
		cfg:                   cfg,
		tenantRecordsProvider: tenantRecordsProvider,
		orchestrator:          orchestrator,
	}
}

func (s *Service) RegisterRoutes(r *router.Group) {
	if s.cfg.EnableInbound {
		r.HandleFunc("POST /inbound", s.handleInbound)
	}
}

func (s *Service) IngestInboundMessage(tenantID string, text string) error {
	// we don't wait for the orchestrator to finish processing the message, we just fire and forget
	// this would be replaced with queue in a real system, but for this case study we just call the orchestrator directly
	s.orchestrator.IngestInboundMessage(tenantID, text)

	return nil
}
