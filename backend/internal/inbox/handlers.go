package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
)

const managerIDHeader = "X-Manager-ID"

type managerResponse struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type inquiryResponse struct {
	ID               uuid.UUID                `json:"id"`
	Reference        string                   `json:"reference"`
	TenantID         uuid.UUID                `json:"tenant_id"`
	TenantName       string                   `json:"tenant_name"`
	Category         inquiry.Category         `json:"category"` // empty when not categorized
	Status           inquiry.Status           `json:"status"`
	HandledBy        inquiry.Handler          `json:"handled_by"`
	EscalationReason inquiry.EscalationReason `json:"escalation_reason"` // empty if never escalated
	CreatedAt        time.Time                `json:"created_at"`
	LastMessageAt    time.Time                `json:"last_message_at"`
}

type inquiryDetailResponse struct {
	inquiryResponse
	Messages        []messageResponse        `json:"messages"`         // oldest first
	MaintenanceCase *maintenanceCaseResponse `json:"maintenance_case"` // null if there is none
}

type messageResponse struct {
	ID        uuid.UUID      `json:"id"`
	Author    inquiry.Author `json:"author"`
	Body      string         `json:"body"`
	CreatedAt time.Time      `json:"created_at"`
}

type updateInquiryRequest struct {
	Status        inquiry.Status `json:"status"`
	LastMessageAt time.Time      `json:"last_message_at"` // as the manager has seen it
}

type replyRequest struct {
	Text string `json:"text"`
}

// handleListManagers feeds the manager picker, which stands in for a login.
func (s *Service) handleListManagers(w http.ResponseWriter, r *http.Request) {
	managers, err := s.platform.ListManagers(r.Context())
	if err != nil {
		slog.Error("list managers", "err", err)
		http.Error(w, "failed to list managers", http.StatusInternalServerError)
		return
	}

	resp := make([]managerResponse, 0, len(managers))
	for _, m := range managers {
		resp = append(resp, managerResponse{ID: m.ID, Name: m.Name})
	}
	writeJSON(w, resp)
}

func (s *Service) handleListInquiries(w http.ResponseWriter, r *http.Request) {
	managerID, ok := identifyManager(r)
	if !ok {
		http.Error(w, managerIDHeader+" must be a manager id", http.StatusUnauthorized)
		return
	}

	inqs, err := s.inquiries.ListByManager(r.Context(), managerID)
	if err != nil {
		slog.Error("list inquiries", "err", err)
		http.Error(w, "failed to list inquiries", http.StatusInternalServerError)
		return
	}
	names, err := s.tenantNames(r.Context(), managerID)
	if err != nil {
		slog.Error("load tenant names", "err", err)
		http.Error(w, "failed to list inquiries", http.StatusInternalServerError)
		return
	}

	resp := make([]inquiryResponse, 0, len(inqs))
	for _, inq := range inqs {
		resp = append(resp, newInquiryResponse(inq, names[inq.TenantID]))
	}
	writeJSON(w, resp)
}

func (s *Service) handleGetInquiry(w http.ResponseWriter, r *http.Request) {
	managerID, ok := identifyManager(r)
	if !ok {
		http.Error(w, managerIDHeader+" must be a manager id", http.StatusUnauthorized)
		return
	}
	inquiryID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, errs.ErrInquiryNotFound.Error(), http.StatusNotFound)
		return
	}

	inq, err := s.inquiries.Get(r.Context(), inquiry.AsManager(managerID), inquiryID)
	if errors.Is(err, errs.ErrInquiryNotFound) {
		http.Error(w, errs.ErrInquiryNotFound.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("get inquiry", "err", err)
		http.Error(w, "failed to get inquiry", http.StatusInternalServerError)
		return
	}
	mc, err := s.inquiries.GetMaintenanceCase(r.Context(), inq.TenantID, inq.ID)
	hasCase := err == nil
	if err != nil && !errors.Is(err, errs.ErrMaintenanceCaseNotFound) {
		slog.Error("get maintenance case", "err", err)
		http.Error(w, "failed to get inquiry", http.StatusInternalServerError)
		return
	}
	names, err := s.tenantNames(r.Context(), managerID)
	if err != nil {
		slog.Error("load tenant names", "err", err)
		http.Error(w, "failed to get inquiry", http.StatusInternalServerError)
		return
	}

	resp := inquiryDetailResponse{
		inquiryResponse: newInquiryResponse(inq, names[inq.TenantID]),
		Messages:        make([]messageResponse, 0, len(inq.Messages)),
	}
	for _, m := range inq.Messages {
		resp.Messages = append(resp.Messages, newMessageResponse(m))
	}
	if hasCase {
		caseResp := newMaintenanceCaseResponse(mc, names[mc.TenantID])
		resp.MaintenanceCase = &caseResp
	}
	writeJSON(w, resp)
}

// handleUpdateInquiry resolves an inquiry, the only change a manager can make to
// it directly. It refuses if there is a message that the manager hasn't seen.
func (s *Service) handleUpdateInquiry(w http.ResponseWriter, r *http.Request) {
	managerID, ok := identifyManager(r)
	if !ok {
		http.Error(w, managerIDHeader+" must be a manager id", http.StatusUnauthorized)
		return
	}
	inquiryID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, errs.ErrInquiryNotFound.Error(), http.StatusNotFound)
		return
	}
	var req updateInquiryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	if req.Status != inquiry.StatusResolved {
		http.Error(w, "status must be resolved", http.StatusBadRequest)
		return
	}
	if req.LastMessageAt.IsZero() {
		http.Error(w, "last_message_at is required", http.StatusBadRequest)
		return
	}

	err = s.inquiries.Resolve(r.Context(), managerID, inquiryID, req.LastMessageAt)
	if errors.Is(err, errs.ErrInquiryNotFound) {
		http.Error(w, errs.ErrInquiryNotFound.Error(), http.StatusNotFound)
		return
	}
	if errors.Is(err, errs.ErrInquiryChanged) {
		http.Error(w, errs.ErrInquiryChanged.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		slog.Error("resolve inquiry", "inquiry_id", inquiryID, "err", err)
		http.Error(w, "failed to resolve the inquiry", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSendMessageToTenant sends the manager's reply to the tenant and returns
// the saved message. If it fails, nothing was saved, so the manager can try again.
func (s *Service) handleSendMessageToTenant(w http.ResponseWriter, r *http.Request) {
	managerID, ok := identifyManager(r)
	if !ok {
		http.Error(w, managerIDHeader+" must be a manager id", http.StatusUnauthorized)
		return
	}
	inquiryID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, errs.ErrInquiryNotFound.Error(), http.StatusNotFound)
		return
	}
	var req replyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		http.Error(w, "text is required", http.StatusBadRequest)
		return
	}

	// Closing the browser must not stop this halfway: the tenant could get a
	// message that isn't saved.
	ctx := context.WithoutCancel(r.Context())
	msg, err := s.inquiries.SendMessageToTenant(ctx, inquiry.AsManager(managerID), inquiryID, inquiry.AuthorManager, req.Text)
	if errors.Is(err, errs.ErrInquiryNotFound) {
		http.Error(w, errs.ErrInquiryNotFound.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("send message to tenant", "inquiry_id", inquiryID, "err", err)
		http.Error(w, "failed to send the message", http.StatusInternalServerError)
		return
	}
	writeJSON(w, newMessageResponse(msg))
}

// identifyManager returns the manager making the request, or false if the
// header is missing or not a manager id.
//
// TODO: replace the header with a real login and take the manager from a
// verified JWT. Until then a caller can claim to be any manager.
func identifyManager(r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.Header.Get(managerIDHeader))
	if err != nil || id == uuid.Nil() {
		return uuid.Nil(), false
	}
	return id, true
}

// tenantNames returns the names of the manager's tenants by tenant id.
func (s *Service) tenantNames(ctx context.Context, managerID uuid.UUID) (map[uuid.UUID]string, error) {
	tenants, err := s.platform.ListTenantsByManager(ctx, managerID)
	if err != nil {
		return nil, err
	}
	names := make(map[uuid.UUID]string, len(tenants))
	for _, t := range tenants {
		names[t.ID] = t.Name
	}
	return names, nil
}

func newInquiryResponse(inq inquiry.Inquiry, tenantName string) inquiryResponse {
	return inquiryResponse{
		ID:               inq.ID,
		Reference:        inq.Reference,
		TenantID:         inq.TenantID,
		TenantName:       tenantName,
		Category:         inq.Category,
		Status:           inq.Status,
		HandledBy:        inq.HandledBy,
		EscalationReason: inq.EscalationReason,
		CreatedAt:        inq.CreatedAt,
		LastMessageAt:    inq.LastMessageAt,
	}
}

func newMessageResponse(m inquiry.Message) messageResponse {
	return messageResponse{ID: m.ID, Author: m.Author, Body: m.Body, CreatedAt: m.CreatedAt}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write response", "err", err)
	}
}
