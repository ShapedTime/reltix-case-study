package gateway

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
)

type inboundMessage struct {
	TelegramUserID int64  `json:"telegram_user_id"`
	Text           string `json:"text"`
}

// Routes returns the gateway's HTTP routes, relative to its prefix.
func Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /inbound", handleInbound)
	return mux
}

// handleInbound stands in for Telegram during development. It trusts the sender
// id in the body, so it must not be exposed publicly.
func handleInbound(w http.ResponseWriter, r *http.Request) {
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

	// TODO: resolve the tenant, pass the message to the orchestrator and return its reply.
	slog.Info("inbound message", "telegram_user_id", msg.TelegramUserID, "text", msg.Text)
	w.WriteHeader(http.StatusAccepted)
}
