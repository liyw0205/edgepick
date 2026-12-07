package server

import (
	"github.com/liyw0205/edgepick/internal/config"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"github.com/liyw0205/edgepick/internal/autostart"
)

type startupManager interface {
	Status(string, string) autostart.State
	SetEnabled(bool, string, string) (autostart.State, error)
}

func (s *Server) serviceAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == "/api/service/restart" {
		if r.Method == "GET" {
			c := s.App.Config()
			respond(w, 200, map[string]any{"state": s.App.Restart.State(), "configRevision": c.Revision, "instanceId": s.App.InstanceID, "bind": s.App.ListeningServer.Bind, "port": s.App.ListeningServer.Port, "required": c.Server.Bind != s.App.ListeningServer.Bind || c.Server.Port != s.App.ListeningServer.Port, "reconnectUrl": reconnectURL(r, s.App.ListeningServer, c.Server)})
			return true
		}
		if r.Method != "POST" {
			fail(w, 405, "method", "method not allowed")
			return true
		}
		var body struct {
			ConfigRevision int64 `json:"configRevision"`
		}
		if !decode(w, r, &body) {
			return true
		}
		state, err := s.App.PrepareRestart(body.ConfigRevision)
		if err != nil {
			fail(w, 409, "restart", err.Error())
			return true
		}
		respond(w, 202, map[string]any{"state": state, "reconnectUrl": reconnectURL(r, s.App.ListeningServer, s.App.Config().Server)})
		if err = http.NewResponseController(w).Flush(); err != nil {
			_ = s.App.Restart.Abort(state.ID)
			return true
		}
		if err = s.App.Restart.Commit(state.ID); err != nil {
			_ = s.App.Restart.Abort(state.ID)
			return true
		}
		s.App.RequestShutdown()
		return true
	}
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

// A proxy origin is explicit; a direct link is offered only for an IP listener.
func reconnectURL(r *http.Request, listening, target config.Server) string {
	if target.PublicBaseURL != "" {
		return target.PublicBaseURL
	}
	if r.TLS != nil {
		return ""
	}
	host, port, err := net.SplitHostPort(r.Host)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || port != strconv.Itoa(listening.Port) {
		return ""
	}
	bind := net.ParseIP(listening.Bind)
	if bind == nil || !bind.IsUnspecified() && !bind.Equal(ip) {
		return ""
	}
	next := net.ParseIP(target.Bind)
	if next == nil {
		return ""
	}
	if !next.IsUnspecified() {
		if next.IsLoopback() && !ip.IsLoopback() {
			return ""
		}
		host = target.Bind
	}
	return (&url.URL{Scheme: "http", Host: net.JoinHostPort(host, strconv.Itoa(target.Port)), Path: "/settings"}).String()
}
