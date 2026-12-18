package gateway

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"
	"uuid"
)

// sendTimeout limits sending one message. The Telegram client's own timeout is
// longer, because it has to allow for polling.
const sendTimeout = 10 * time.Second

// SendMessageToTenant sends the text to the tenant's chat with the bot. If no bot
// token is set, it only logs the text, so that the inbox works without Telegram.
func (s *Service) SendMessageToTenant(ctx context.Context, tenantID uuid.UUID, text string) error {
	if s.cfg.TelegramBotToken == "" {
		slog.Info("message not sent: gateway.telegram_bot_token is not set", "tenant_id", tenantID, "text", text)
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()

	externalID, err := s.tenantRecordsProvider.GetExternalIDByTenantID(ctx, tenantID, "telegram")
	if err != nil {
		return fmt.Errorf("look up telegram id: %w", err)
	}
	// A private chat has the same id as the user.
	chatID, err := strconv.ParseInt(externalID, 10, 64)
	if err != nil {
		return fmt.Errorf("parse telegram id: %w", err)
	}
	return s.telegram.sendMessage(ctx, chatID, text)
}
