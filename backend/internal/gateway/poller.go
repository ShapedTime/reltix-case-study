package gateway

import (
	"context"
	"log/slog"
	"time"
)

// retryDelay is the pause after a failed poll.
const retryDelay = 5 * time.Second

// Poll receives messages from Telegram until ctx is done. It returns at once if
// no bot token is set.
func (s *Service) Poll(ctx context.Context) {
	if s.cfg.TelegramBotToken == "" {
		slog.Info("telegram polling is off: gateway.telegram_bot_token is not set")
		return
	}
	slog.Info("polling telegram")

	var offset int64
	for ctx.Err() == nil {
		var err error
		offset, err = s.pollOnce(ctx, offset)
		if err != nil {
			slog.Error("poll telegram", "err", err)
			select {
			case <-ctx.Done():
			case <-time.After(retryDelay):
			}
		}
	}
}

// pollOnce handles the updates from offset on, in order, and returns the offset
// to continue from. It stops at the first update that fails, so that the next
// call gets that update again.
func (s *Service) pollOnce(ctx context.Context, offset int64) (int64, error) {
	updates, err := s.telegram.getUpdates(ctx, offset)
	if err != nil {
		return offset, err
	}
	for _, update := range updates {
		if err := s.handleTelegramMessage(ctx, update.Message); err != nil {
			return offset, err
		}
		offset = update.UpdateID + 1
	}
	return offset, nil
}

func (s *Service) handleTelegramMessage(ctx context.Context, msg telegramMessage) error {
	// In a group, everyone would see the tenant's replies.
	if msg.Chat.Type != "private" {
		return nil
	}

	reply, err := s.receive(ctx, msg.From.ID, msg.Text)
	if err != nil {
		return err
	}
	if reply == "" {
		return nil
	}
	// Not retried: the sender may have blocked the bot, which would hold up everyone else.
	if err := s.telegram.sendMessage(ctx, msg.Chat.ID, reply); err != nil {
		slog.Error("send telegram reply", "telegram_user_id", msg.From.ID, "err", err)
	}
	return nil
}
