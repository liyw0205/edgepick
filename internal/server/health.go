package server

import "net/http"

func (s *Server) healthAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/health" {
		return false
	}
	switch r.Method {
	case "GET":
		respond(w, 200, map[string]any{"items": s.App.Health.States()})
	case "DELETE":
		s.App.Health.Cancel()
		respond(w, 200, map[string]bool{"ok": true})
	case "POST":
		var body struct {
			ProfileID      string `json:"profileId"`
			ConfigRevision int64  `json:"configRevision"`
		}
		if !decode(w, r, &body) {
			return true
		}
		c := s.App.Config()
		if c.Revision != body.ConfigRevision {
			fail(w, 409, "health", "configuration changed; reload before checking")
			return true
		}
		state, err := s.App.Health.Start(c, body.ProfileID)
		if err != nil {
			fail(w, 409, "health", err.Error())
		} else {
			respond(w, 202, state)
		}
	default:
		fail(w, 405, "method", "method not allowed")
	}
	return true
}
