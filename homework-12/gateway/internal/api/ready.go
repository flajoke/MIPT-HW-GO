package api

import (
	"context"
	"net/http"
)

func (h *Handler) ready(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeError(w, 405, "method not allowed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.readyTimeout)
	defer cancel()
	if checker, ok := h.service.(interface{ Ready(context.Context) error }); ok {
		if err := checker.Ready(ctx); err != nil {
			writeError(w, http.StatusServiceUnavailable, "not ready")
			return
		}
	}
	writeJSON(w, 200, struct {
		Status string `json:"status"`
	}{Status: "ready"})
}
