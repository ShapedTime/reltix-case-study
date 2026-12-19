package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"
	"uuid"

	"github.com/ShapedTime/reltix-case-study/backend/internal/errs"
	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
)

type maintenanceCaseResponse struct {
	ID           uuid.UUID          `json:"id"`
	TenantName   string             `json:"tenant_name"`
	Description  string             `json:"description"`
	Status       inquiry.CaseStatus `json:"status"`
	ScheduledFor *string            `json:"scheduled_for"` // YYYY-MM-DD, null until a visit is scheduled
}

type updateMaintenanceCaseRequest struct {
	Status       inquiry.CaseStatus `json:"status"`
	ScheduledFor string             `json:"scheduled_for"` // YYYY-MM-DD, only when scheduled
}

type updateMaintenanceCaseResponse struct {
	maintenanceCaseResponse
	NotificationFailed bool `json:"notification_failed"` // saved, but the tenant wasn't told
}

func (s *Service) handleListMaintenanceCases(w http.ResponseWriter, r *http.Request) {
	managerID, ok := identifyManager(r)
	if !ok {
		http.Error(w, managerIDHeader+" must be a manager id", http.StatusUnauthorized)
		return
	}

	cases, err := s.platform.ListMaintenanceCasesByManager(r.Context(), managerID)
	if err != nil {
		slog.Error("list maintenance cases", "err", err)
		http.Error(w, "failed to list maintenance cases", http.StatusInternalServerError)
		return
	}
	names, err := s.tenantNames(r.Context(), managerID)
	if err != nil {
		slog.Error("load tenant names", "err", err)
		http.Error(w, "failed to list maintenance cases", http.StatusInternalServerError)
		return
	}

	resp := make([]maintenanceCaseResponse, 0, len(cases))
	for _, mc := range cases {
		resp = append(resp, newMaintenanceCaseResponse(mc, names[mc.TenantID]))
	}
	writeJSON(w, resp)
}

// handleUpdateMaintenanceCase sets the status of a case and tells the tenant. A
// case starts out open and can't be set back to it.
func (s *Service) handleUpdateMaintenanceCase(w http.ResponseWriter, r *http.Request) {
	managerID, ok := identifyManager(r)
	if !ok {
		http.Error(w, managerIDHeader+" must be a manager id", http.StatusUnauthorized)
		return
	}
	caseID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, errs.ErrMaintenanceCaseNotFound.Error(), http.StatusNotFound)
		return
	}
	var req updateMaintenanceCaseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	var scheduledFor *time.Time
	switch req.Status {
	case inquiry.CaseScheduled:
		date, err := time.Parse(time.DateOnly, req.ScheduledFor)
		if err != nil {
			http.Error(w, "scheduled_for must be a date like 2026-12-20", http.StatusBadRequest)
			return
		}
		scheduledFor = &date
	case inquiry.CaseCancelled, inquiry.CaseDone:
		if req.ScheduledFor != "" {
			http.Error(w, "scheduled_for is only for the status scheduled", http.StatusBadRequest)
			return
		}
	default:
		http.Error(w, "status must be scheduled, cancelled or done", http.StatusBadRequest)
		return
	}

	// Before the update, so that it can't fail after the tenant was told.
	names, err := s.tenantNames(r.Context(), managerID)
	if err != nil {
		slog.Error("load tenant names", "err", err)
		http.Error(w, "failed to update the maintenance case", http.StatusInternalServerError)
		return
	}

	// Closing the browser must not stop this halfway: the tenant would not be told
	// about the change, and nobody would notice.
	ctx := context.WithoutCancel(r.Context())
	mc, notificationFailed, err := s.inquiries.UpdateMaintenanceCase(ctx, managerID, caseID, req.Status, scheduledFor)
	if errors.Is(err, errs.ErrMaintenanceCaseNotFound) {
		http.Error(w, errs.ErrMaintenanceCaseNotFound.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("update maintenance case", "case_id", caseID, "err", err)
		http.Error(w, "failed to update the maintenance case", http.StatusInternalServerError)
		return
	}
	writeJSON(w, updateMaintenanceCaseResponse{
		maintenanceCaseResponse: newMaintenanceCaseResponse(mc, names[mc.TenantID]),
		NotificationFailed:      notificationFailed,
	})
}

func newMaintenanceCaseResponse(mc inquiry.MaintenanceCase, tenantName string) maintenanceCaseResponse {
	resp := maintenanceCaseResponse{
		ID:          mc.ID,
		TenantName:  tenantName,
		Description: mc.Description,
		Status:      mc.Status,
	}
	if mc.ScheduledFor != nil {
		date := mc.ScheduledFor.Format(time.DateOnly)
		resp.ScheduledFor = &date
	}
	return resp
}
