package gateway

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
)

type inboundMessage struct {
	TelegramUserID int64  `json:"telegram_user_id"`
	Text           string `json:"text"`
}

// handleInbound stands in for Telegram during development. It trusts the sender
// id in the body, so it must not be exposed publicly.
func (s *Service) handleInbound(w http.ResponseWriter, r *http.Request) {
	var msg inboundMessage
	if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	if msg.TelegramUserID == 0 {
		http.Error(w, "telegram_user_id is required", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(msg.Text) == "" {
		http.Error(w, "text is required", http.StatusBadRequest)
		return
	}

	slog.Info("inbound message", "telegram_user_id", msg.TelegramUserID, "text", msg.Text)

	reply, err := s.receive(r.Context(), msg.TelegramUserID, msg.Text)
	if err != nil {
		slog.Error("handle inbound message", "err", err)
		http.Error(w, "failed to handle the message", http.StatusInternalServerError)
		return
	}
	if reply != "" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, reply)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}
