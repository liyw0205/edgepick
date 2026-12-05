package server

import (
	"net/http"
	"os"

	"github.com/liyw0205/edgepick/internal/autostart"
)

type startupManager interface {
	Status(string, string) autostart.State
	SetEnabled(bool, string, string) (autostart.State, error)
}

func (s *Server) serviceAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/service/autostart" || (r.Method != "GET" && r.Method != "PUT") {
		return false
	}
	executable, err := os.Executable()
	if err != nil {
		fail(w, 500, "service", "cannot determine the executable path")
		return true
	}
	if r.Method == "GET" {
		respond(w, 200, s.autostart.Status(s.App.Store.Dir, executable))
		return true
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !decode(w, r, &body) {
		return true
	}
	if body.Enabled == nil {
		fail(w, 400, "service", "enabled is required")
		return true
	}
	state, err := s.autostart.SetEnabled(*body.Enabled, s.App.Store.Dir, executable)
	if err != nil {
		fail(w, 409, "service", err.Error())
	} else {
		respond(w, 200, state)
	}
	return true
}
