package gateway

import (
	"github.com/ShapedTime/reltix-case-study/backend/internal/router"
)

type Config struct {
	EnableInbound bool `koanf:"-"`
}

type Service struct {
	cfg Config
}

func New(cfg Config) *Service {
	return &Service{cfg: cfg}
}

func (s *Service) RegisterRoutes(r *router.Group) {
	if s.cfg.EnableInbound {
		r.HandleFunc("POST /inbound", handleInbound)
	}
}
