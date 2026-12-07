package server

import (
	"bytes"
	"errors"
	"net"
	"net/http/httptest"
	"testing"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/config"
)

func TestRestartAuthorizationRevisionLaunchFailureAndFlush(t *testing.T) {
	a, err := app.OpenIdle(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	c := a.Config()
	_, _, err = a.PatchConfig(map[string]any{"revision": float64(c.Revision), "server": map[string]any{"bind": "127.0.0.1", "port": port}})
	if err != nil {
		t.Fatal(err)
	}
	key, session, err := a.Auth.Setup("fixture8", "fixture8", "peer")
	if err != nil {
		t.Fatal(err)
	}
	s := New(a, nil)
	launches := 0
	a.Restart.Launch = func(string, string, string) error { launches++; return errors.New("fixture launch failed") }
	request := func(body string, login, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://panel.example/api/service/restart", bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = "192.0.2.1:1234"
		if login {
			r.Header.Set("Cookie", "edgepick_session="+key)
		}
		if csrf {
			r.Header.Set("X-CSRF-Token", session.CSRF)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	if w := request(`{"configRevision":2}`, false, false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := request(`{"configRevision":2}`, true, false); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := request(`{"configRevision":1}`, true, true); w.Code != 409 {
		t.Fatal(w.Code)
	}
	if launches != 0 {
		t.Fatal("invalid request launched helper")
	}
	if w := request(`{"configRevision":2}`, true, true); w.Code != 409 || a.Maintenance() {
		t.Fatal("launch failure", w.Code, a.Restart.State())
	}
	select {
	case <-a.Shutdown:
		t.Fatal("launch failure stopped service")
	default:
	}
	a.Restart.Launch = func(string, string, string) error { return nil }
	w := request(`{"configRevision":2}`, true, true)
	if w.Code != 202 || !w.Flushed || a.Restart.State().Phase != "restarting" {
		t.Fatal("response/commit", w.Code, w.Flushed, a.Restart.State())
	}
	select {
	case <-a.Shutdown:
	default:
		t.Fatal("restart not requested")
	}
	if w := request(`{"configRevision":2}`, true, true); w.Code != 409 {
		t.Fatal("duplicate accepted", w.Code)
	}
}

func TestReconnectAddressDistinguishesProxyAndDirect(t *testing.T) {
	old := config.Server{Bind: "0.0.0.0", Port: 19199}
	next := config.Server{Bind: "0.0.0.0", Port: 19200}
	for _, tc := range []struct{ url, want string }{{"http://127.0.0.1:19199/", "http://127.0.0.1:19200/settings"}, {"https://panel.example/", ""}, {"http://panel.example:19199/", ""}, {"http://127.0.0.1:8080/", ""}} {
		if got := reconnectURL(httptest.NewRequest("GET", tc.url, nil), old, next); got != tc.want {
			t.Fatal(tc.url, got)
		}
	}
	next.PublicBaseURL = "https://panel.example"
	if got := reconnectURL(httptest.NewRequest("GET", "http://127.0.0.1:8080/", nil), old, next); got != next.PublicBaseURL {
		t.Fatal(got)
	}
}
