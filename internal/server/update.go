package server

import "net/http"

func (s *Server) updateAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == "/api/update/state" && r.Method == "GET" {
		respond(w, 200, s.App.Updater.State())
		return true
	}
	if r.URL.Path == "/api/update" && r.Method == "GET" {
		info, err := s.App.Updater.Check(r.Context(), r.URL.Query().Get("version"))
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
		}
		if !decode(w, r, &body) {
			return true
		}
		state, err := s.App.StartUpdate(body.Version, body.ConfigRevision)
		if err != nil {
			fail(w, 409, "update", err.Error())
		} else {
			respond(w, 202, state)
		}
		return true
	}
	return false
}
