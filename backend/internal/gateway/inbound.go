package gateway

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
)

// unknownSenderReply is the generic reply to a sender who isn't a known tenant.
const unknownSenderReply = "We couldn't match this account to a tenant. Please ask your property manager to update your contact details."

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

	tenantID, err := s.tenantRecordsProvider.GetTenantIDByExternalID(r.Context(), strconv.FormatInt(msg.TelegramUserID, 10), "telegram")
	if errors.Is(err, errs.ErrTenantNotFound) {
		slog.Info("unknown sender", "telegram_user_id", msg.TelegramUserID)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, unknownSenderReply)
		return
	}
	if err != nil {
		slog.Error("resolve tenant", "err", err)
		http.Error(w, "failed to resolve tenant", http.StatusInternalServerError)
		return
	}

	if err := s.IngestInboundMessage(tenantID.String(), msg.Text); err != nil {
		slog.Error("ingest inbound message", "err", err)
		http.Error(w, "failed to ingest inbound message", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}
