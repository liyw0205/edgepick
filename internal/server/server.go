package server

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"github.com/liyw0205/edgepick/internal/probe"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/auth"
	"github.com/liyw0205/edgepick/internal/autostart"
	"github.com/liyw0205/edgepick/internal/retention"
)

type Server struct {
	App       *app.App
	Assets    fs.FS
	handler   http.Handler
	writeMu   sync.Mutex
	autostart startupManager
	history   *retention.Manager
}

func New(a *app.App, assets fs.FS) *Server {
	s := &Server{App: a, Assets: assets, autostart: autostart.New(), history: a.Retention}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, map[string]any{"ok": true}) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, map[string]any{"ready": true}) })
	mux.HandleFunc("GET /api/auth/state", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]any{"setupRequired": a.Auth.NeedsSetup()})
	})
	mux.HandleFunc("POST /api/auth/setup", s.setup)
	mux.HandleFunc("POST /api/auth/login", s.login)
	for _, path := range []string{"/sub", "/v2ray", "/clash", "/singbox", "/vless"} {
		mux.HandleFunc("GET "+path, s.subscriptionHTTP)
	}
	mux.Handle("/api/", s.authorize(http.HandlerFunc(s.api)))
	mux.HandleFunc("/", s.static)
	s.handler = s.headers(mux)
	return s
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.App.ShellMode && s.App.ListeningServer.Bind == "127.0.0.1" && r.Host != s.App.ListeningServer.Address() && !(s.App.ListeningServer.Port == 80 && r.Host == "127.0.0.1") {
		fail(w, http.StatusForbidden, "host", "invalid local host")
		return
	}
	s.handler.ServeHTTP(w, r)
}
func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func fail(w http.ResponseWriter, status int, code, message string) {
	respond(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
func decodeLimit(w http.ResponseWriter, r *http.Request, value any, limit int64) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		fail(w, 415, "content_type", "application/json required")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		fail(w, 400, "invalid_json", "invalid or oversized JSON request")
		return false
	}
	if d.Decode(new(any)) != io.EOF {
		fail(w, 400, "invalid_json", "one JSON document required")
		return false
	}
	return true
}
func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	return decodeLimit(w, r, value, 1<<20)
}
func (s *Server) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
			if r.Method != "GET" && r.Method != "HEAD" && !s.sameOrigin(r) {
				fail(w, 403, "origin", "cross-origin request denied")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
func (s *Server) sameOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	// Browsers compute Fetch Metadata before a reverse proxy rewrites the host or terminates TLS.
	if r.Header.Get("Sec-Fetch-Site") == "same-origin" {
		return true
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if u.Scheme == scheme && u.Host == r.Host {
		return true
	}
	base := s.App.Config().Server.PublicBaseURL
	return base != "" && strings.TrimSuffix(base, "/") == strings.TrimSuffix(origin, "/")
}
func peer(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
func (s *Server) local(r *http.Request) bool {
	ip := net.ParseIP(peer(r))
	return ip != nil && ip.IsLoopback() && r.Header.Get("Origin") == "" && s.App.CheckControl(r.Header.Get("X-EdgePick-Control"))
}
func sessionKey(r *http.Request) string {
	c, err := r.Cookie("edgepick_session")
	if err != nil {
		return ""
	}
	return c.Value
}
func (s *Server) authorize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.local(r) {
			next.ServeHTTP(w, r)
			return
		}
		session, ok := s.App.Auth.Check(sessionKey(r))
		if !ok {
			fail(w, 401, "unauthorized", "login required")
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" && subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.Header.Get("X-CSRF-Token"))) != 1 {
			fail(w, 403, "csrf", "invalid CSRF token")
			return
		}
		next.ServeHTTP(w, r)
	})
}
func (s *Server) authResponse(w http.ResponseWriter, r *http.Request, key string, session auth.Session, err error) {
	if err != nil {
		status := 401
		if errors.Is(err, auth.ErrRateLimited) {
			status = 429
			w.Header().Set("Retry-After", "60")
		}
		if errors.Is(err, auth.ErrConfigured) {
			status = 409
		}
		if errors.Is(err, auth.ErrInvalidToken) {
			status = http.StatusBadRequest
		}
		fail(w, status, "authentication", err.Error())
		return
	}
	// The write middleware has already validated the browser's Origin.
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = s.App.Config().Server.PublicBaseURL
	}
	secure := r.TLS != nil || strings.HasPrefix(origin, "https://")
	http.SetCookie(w, &http.Cookie{Name: "edgepick_session", Value: key, Path: "/api/", Expires: session.Expires, MaxAge: 86400, HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
	respond(w, 200, map[string]any{"csrf": session.CSRF, "expires": session.Expires})
}
func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token        string `json:"token"`
		TokenConfirm string `json:"tokenConfirm"`
	}
	if !decode(w, r, &body) {
		return
	}
	key, session, err := s.App.Auth.Setup(body.Token, body.TokenConfirm, peer(r))
	s.authResponse(w, r, key, session, err)
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &body) {
		return
	}
	key, session, err := s.App.Auth.Login(body.Token, peer(r))
	s.authResponse(w, r, key, session, err)
}
func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	// A shell owns process lifecycle and OS service management. Keep the
	// management API's read-only update endpoints available to its console.
	if s.App.ShellMode && (r.URL.Path == "/api/service/autostart" ||
		r.URL.Path == "/api/service/restart" && r.Method != http.MethodGet ||
		r.URL.Path == "/api/update/install" || r.URL.Path == "/api/control/shutdown") {
		fail(w, http.StatusForbidden, "shell", "请通过应用管理服务和更新")
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
	}
	if r.Method != "GET" && r.Method != "HEAD" && r.URL.Path != "/api/control/shutdown" && s.App.Maintenance() {
		fail(w, 409, "maintenance", "software update or configuration restore is running; wait for the service to reconnect")
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" && r.URL.Path != "/api/control/shutdown" && r.URL.Path != "/api/service/restart" && r.URL.Path != "/api/update/install" && !(strings.HasPrefix(r.URL.Path, "/api/backups/") && strings.HasSuffix(r.URL.Path, "/restore")) && !strings.HasPrefix(r.URL.Path, "/api/storage/") {
		release, err := s.App.Coordinator.Work()
		if err != nil {
			fail(w, 409, "maintenance", err.Error())
			return
		}
		defer release()
	}
	if s.updateAPI(w, r) {
		return
	}
	if s.serviceAPI(w, r) {
		return
	}
	if s.scheduleAPI(w, r) {
		return
	}
	if s.subscriptionAPI(w, r) {
		return
	}
	if s.taskAPI(w, r) {
		return
	}
	if s.backupAPI(w, r) {
		return
	}
	if s.storageAPI(w, r) {
		return
	}
	if s.healthAPI(w, r) {
		return
	}
	if s.riskAPI(w, r) {
		return
	}
	switch {
	case r.URL.Path == "/api/auth/session" && r.Method == "GET":
		session, _ := s.App.Auth.Check(sessionKey(r))
		respond(w, 200, map[string]any{"csrf": session.CSRF})
	case r.URL.Path == "/api/auth/logout" && r.Method == "POST":
		if err := s.App.Auth.Logout(sessionKey(r)); err != nil {
			fail(w, 500, "storage", "cannot persist logout")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "edgepick_session", Path: "/api/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		respond(w, 200, map[string]bool{"ok": true})
	case r.URL.Path == "/api/auth/token" && r.Method == "PUT":
		var body struct {
			OldToken        string `json:"oldToken"`
			NewToken        string `json:"newToken"`
			NewTokenConfirm string `json:"newTokenConfirm"`
		}
		if !decode(w, r, &body) {
			return
		}
		if err := s.App.Auth.Change(body.OldToken, body.NewToken, body.NewTokenConfirm); err != nil {
			fail(w, 400, "token", err.Error())
			return
		}
		respond(w, 200, map[string]bool{"ok": true})
	case r.URL.Path == "/api/status" && r.Method == "GET":
		c := s.App.Config()
		ipv4, ipv6 := probe.NetworkFamilies()
		respond(w, 200, map[string]any{"shellMode": s.App.ShellMode, "version": s.App.Version, "instanceId": s.App.InstanceID, "startedAt": s.App.StartedAt, "configRevision": c.Revision, "bind": s.App.ListeningServer.Bind, "port": s.App.ListeningServer.Port, "configuredPort": c.Server.Port, "restartRequired": c.Server.Port != s.App.ListeningServer.Port || c.Server.Bind != s.App.ListeningServer.Bind, "activeProfile": c.Optimization.ActiveProfile, "setupRequired": s.App.Auth.NeedsSetup(), "dataDir": s.App.Store.Dir, "activeJob": s.App.Jobs.Active(), "ipv4RouteAvailable": ipv4, "ipv6RouteAvailable": ipv6})
	case r.URL.Path == "/api/config" && r.Method == "GET":
		respond(w, 200, s.App.PublicConfig())
	case r.URL.Path == "/api/config" && r.Method == "PATCH":
		var body map[string]any
		if !decodeLimit(w, r, &body, 64<<20) {
			return
		}
		_, restart, err := s.App.PatchConfig(body)
		if err != nil {
			status := 422
			if errors.Is(err, app.ErrConflict) {
				status = 409
			}
			fail(w, status, "config", err.Error())
			return
		}
		respond(w, 200, map[string]any{"config": s.App.PublicConfig(), "restartRequired": restart})
	case r.URL.Path == "/api/control/shutdown" && r.Method == "POST" && s.local(r):
		respond(w, 200, map[string]bool{"ok": true})
		s.App.RequestShutdown()
	case r.URL.Path == "/api/control/reset" && r.Method == "POST" && s.local(r):
		if err := s.App.Auth.Reset(); err != nil {
			fail(w, 500, "storage", "cannot persist reset")
			return
		}
		respond(w, 200, map[string]bool{"ok": true})
	default:
		fail(w, 404, "not_found", "API endpoint not found")
	}
}
func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		fail(w, 405, "method", "method not allowed")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" || path == "overview" || path == "setup" || path == "login" || path == "results" || path == "settings" || path == "optimize" || path == "sources" || path == "subscriptions" || path == "schedules" || path == "account" || path == "update" || path == "backups" || path == "storage" || path == "logs" {
		path = "index.html"
	}
	data, err := fs.ReadFile(s.Assets, path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if path == "index.html" {
		w.Header().Set("Cache-Control", "no-store")
	}
	http.ServeContent(w, r, path, time.Time{}, bytes.NewReader(data))
}
