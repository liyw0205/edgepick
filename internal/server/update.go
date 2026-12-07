package server

import (
	"net/http"

	"github.com/liyw0205/edgepick/internal/updater"
)

func (s *Server) updateAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == "/api/update/sources" && r.Method == "GET" {
		respond(w, 200, map[string]any{"items": updater.AvailableSources()})
		return true
	}
	if r.URL.Path == "/api/update/sources/test" && r.Method == "POST" {
		var body struct {
			Source  string `json:"source"`
			Version string `json:"version"`
		}
		if !decode(w, r, &body) {
			return true
		}
		respond(w, 200, s.App.Updater.TestSource(r.Context(), body.Version, updater.Settings{Source: body.Source, Channel: s.App.Config().Update.Channel}))
		return true
	}
	if r.URL.Path == "/api/update/releases" && r.Method == "GET" {
		items, err := s.App.Updater.Releases(r.Context(), updater.Settings{Channel: s.App.Config().Update.Channel})
		if err != nil {
			fail(w, 502, "release", err.Error())
		} else {
			respond(w, 200, map[string]any{"items": items})
		}
		return true
	}
	if r.URL.Path == "/api/update/state" && r.Method == "GET" {
		respond(w, 200, s.App.Updater.State())
		return true
	}
	if r.URL.Path == "/api/update/history" && r.Method == "GET" {
		items, err := s.App.Updater.History()
		if err != nil {
			fail(w, 500, "history", err.Error())
		} else {
			respond(w, 200, map[string]any{"items": items})
		}
		return true
	}
	if r.URL.Path == "/api/update" && r.Method == "GET" {
		info, err := s.App.Updater.Check(r.Context(), r.URL.Query().Get("version"), updater.Settings{Channel: s.App.Config().Update.Channel})
		if err != nil {
			fail(w, 502, "release", err.Error())
		} else {
			respond(w, 200, info)
		}
		return true
	}
	if r.URL.Path == "/api/update/install" && r.Method == "POST" {
		var body struct {
			Version        string `json:"version"`
			ConfigRevision int64  `json:"configRevision"`
			Source         string `json:"source"`
		}
		if !decode(w, r, &body) {
			return true
		}
		state, err := s.App.StartUpdate(body.Version, body.ConfigRevision, body.Source)
		if err != nil {
			fail(w, 409, "update", err.Error())
		} else {
			respond(w, 202, state)
		}
		return true
	}
	return false
}
