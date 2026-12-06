package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/liyw0205/edgepick/internal/retention"
)

func (s *Server) storageAPI(w http.ResponseWriter, r *http.Request) bool {
	const root = "/api/storage/history"
	if r.URL.Path == root && r.Method == http.MethodGet {
		items, err := s.history.List()
		if err != nil {
			fail(w, http.StatusInternalServerError, "storage", err.Error())
			return true
		}
		var total int64
		for _, item := range items {
			total += item.Bytes
		}
		respond(w, http.StatusOK, map[string]any{"items": items, "totalBytes": total})
		return true
	}
	if !strings.HasPrefix(r.URL.Path, root+"/") {
		return false
	}
	if r.Method != http.MethodDelete {
		fail(w, http.StatusMethodNotAllowed, "method", "method not allowed")
		return true
	}
	id := strings.TrimPrefix(r.URL.Path, root+"/")
	if id == "" || strings.Contains(id, "/") {
		fail(w, http.StatusBadRequest, "history", "invalid history item")
		return true
	}
	if err := s.history.Delete(id); err != nil {
		status := http.StatusConflict
		if errors.Is(err, retention.ErrChanged) {
			fail(w, status, "history_changed", err.Error())
		} else {
			fail(w, http.StatusInternalServerError, "storage", err.Error())
		}
		return true
	}
	respond(w, http.StatusOK, map[string]bool{"ok": true})
	return true
}
