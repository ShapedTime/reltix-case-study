package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
	"github.com/ShapedTime/reltix-case-study/backend/internal/router"
)

// startCommand is what Telegram sends when someone opens the bot for the first time.
const startCommand = "/start"

// The gateway's own replies. All others come from the orchestrator.
const (
	// unknownSenderReply is the generic reply to a sender who isn't a known tenant.
	unknownSenderReply = "We couldn't match this account to a tenant. Please ask your property manager to update your contact details."
	greetingReply      = "Hi! Send me a message to report a repair or to ask about one you already reported."
	textOnlyReply      = "I can only read text messages for now."
)

type Config struct {
	EnableInbound bool `koanf:"-"`
	// TelegramBotToken is optional: without it, the gateway doesn't poll Telegram.
	TelegramBotToken string `koanf:"telegram_bot_token"`
}

type Service struct {
	cfg                   Config
	tenantRecordsProvider TenantRecordsProvider
	orchestrator          Orchestrator
	telegram              *telegramClient
}

type TenantRecordsProvider interface {
	GetTenantIDByExternalID(ctx context.Context, externalID string, channel string) (uuid.UUID, error)
	GetExternalIDByTenantID(ctx context.Context, tenantID uuid.UUID, channel string) (string, error)
}

type Orchestrator interface {
	// IngestInboundMessage is called when a new message arrives from the gateway.
	// It must not wait until the message is handled: that would hold up polling.
	IngestInboundMessage(tenantID uuid.UUID, text string)
}

func New(cfg Config, tenantRecordsProvider TenantRecordsProvider, orchestrator Orchestrator) *Service {
	return &Service{
		cfg:                   cfg,
		tenantRecordsProvider: tenantRecordsProvider,
		orchestrator:          orchestrator,
		telegram:              newTelegramClient(cfg.TelegramBotToken),
	}
}

func (s *Service) RegisterRoutes(r *router.Group) {
	if s.cfg.EnableInbound {
		r.HandleFunc("POST /inbound", s.handleInbound)
	}
}

// receive resolves the sender to a tenant and passes the text to the orchestrator.
// It returns the gateway's own reply to the sender, or "" if it has none.
func (s *Service) receive(ctx context.Context, telegramUserID int64, text string) (string, error) {
	tenantID, err := s.tenantRecordsProvider.GetTenantIDByExternalID(ctx, strconv.FormatInt(telegramUserID, 10), "telegram")
	if errors.Is(err, errs.ErrTenantNotFound) {
		slog.Info("unknown sender", "telegram_user_id", telegramUserID)
		return unknownSenderReply, nil
	}
	if err != nil {
		return "", fmt.Errorf("resolve tenant: %w", err)
	}

	if strings.TrimSpace(text) == "" {
		return textOnlyReply, nil
	}
	if text == startCommand {
		return greetingReply, nil
	}

	if err := s.IngestInboundMessage(tenantID, text); err != nil {
		return "", fmt.Errorf("ingest inbound message: %w", err)
	}
	slog.Info("message accepted", "tenant_id", tenantID)
	return "", nil
}

func (s *Service) IngestInboundMessage(tenantID uuid.UUID, text string) error {
	// we don't wait for the orchestrator to finish processing the message, we just fire and forget
	// this would be replaced with queue in a real system, but for this case study we just call the orchestrator directly
	s.orchestrator.IngestInboundMessage(tenantID, text)

	return nil
}
