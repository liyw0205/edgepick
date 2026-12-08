package server

import "net/http"

func (s *Server) riskAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/exit-risk" {
		return false
	}
	switch r.Method {
	case "GET":
		respond(w, 200, map[string]any{"items": s.App.Risk.Tasks()})
	case "DELETE":
		s.App.Risk.Cancel()
		respond(w, 200, map[string]bool{"ok": true})
	case "POST":
		var body struct {
			ProfileID      string   `json:"profileId"`
			RunID          string   `json:"runId"`
			Endpoints      []string `json:"endpoints"`
			ResumeID       string   `json:"resumeId"`
			ConfigRevision int64    `json:"configRevision"`
		}
		if !decode(w, r, &body) {
			return true
		}
		c := s.App.Config()
		if c.Revision != body.ConfigRevision {
			fail(w, 409, "exit_risk", "configuration changed; reload before checking")
			return true
		}
		task, err := s.App.Risk.Start(c, body.ProfileID, body.RunID, body.Endpoints, body.ResumeID)
		if err != nil {
			fail(w, 422, "exit_risk", err.Error())
		} else {
			respond(w, 202, task)
		}
	default:
		fail(w, 405, "method", "method not allowed")
	}
	return true
}
