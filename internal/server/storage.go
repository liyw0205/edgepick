package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/liyw0205/edgepick/internal/retention"
)

func (s *Server) storageAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == "/api/storage/retention" && r.Method == "GET" {
		preview, err := s.history.Preview(s.App.Config())
		if err != nil {
			fail(w, 409, "retention", err.Error())
			return true
		}
		last, err := s.history.LastRun()
		if err != nil {
			fail(w, 500, "retention", err.Error())
			return true
		}
		respond(w, 200, map[string]any{"preview": preview, "lastRun": last})
		return true
	}
	if r.URL.Path == "/api/storage/retention" && r.Method == "POST" {
		var body struct {
			ConfigRevision int64  `json:"configRevision"`
			Token          string `json:"token"`
		}
		if !decode(w, r, &body) {
			return true
		}
		c := s.App.Config()
		if c.Revision != body.ConfigRevision || body.Token == "" {
			fail(w, 409, "retention", "refresh the retention preview before applying")
			return true
		}
		run, err := s.history.Apply(c, body.Token)
		if err != nil {
			fail(w, 409, "retention", err.Error())
			return true
		}
		respond(w, 200, run)
		return true
	}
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
