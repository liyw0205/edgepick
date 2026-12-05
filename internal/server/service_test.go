package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/autostart"
)

type startupFixture struct {
	state    autostart.State
	calls    int
	dir, exe string
	err      error
}

func (f *startupFixture) Status(dir, exe string) autostart.State {
	f.dir, f.exe = dir, exe
	return f.state
}
func (f *startupFixture) SetEnabled(value bool, dir, exe string) (autostart.State, error) {
	f.calls++
	f.dir, f.exe = dir, exe
	if f.err != nil {
		return autostart.State{}, f.err
	}
	f.state.Enabled = value
	return f.state, nil
}

func TestAutostartRequiresSessionCSRFAndExplicitBoolean(t *testing.T) {
	a, err := app.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s := New(a, nil)
	f := &startupFixture{state: autostart.State{Supported: true, Installed: true, Active: true, Scope: "system"}}
	s.autostart = f
	key, session, err := a.Auth.Setup("fixture8", "fixture8", "peer")
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, body string, loggedIn, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://panel.example/api/service/autostart", bytes.NewBufferString(body))
		r.RemoteAddr = "192.0.2.1:1000"
		r.Header.Set("Content-Type", "application/json")
		if loggedIn {
			r.Header.Set("Cookie", "edgepick_session="+key)
		}
		if csrf {
			r.Header.Set("X-CSRF-Token", session.CSRF)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "", false, false); w.Code != 401 {
		t.Fatalf("anonymous read: %d", w.Code)
	}
	if w := request("PUT", `{"enabled":true}`, false, false); w.Code != 401 {
		t.Fatal("anonymous mutation")
	}
	if w := request("PUT", `{"enabled":true}`, true, false); w.Code != 403 {
		t.Fatal("CSRF accepted")
	}
	for _, body := range []string{`{}`, `{"enabled":null}`, `{"enabled":"true"}`, `{"enabled":true,"scope":"other"}`} {
		if w := request("PUT", body, true, true); w.Code != 400 {
			t.Fatalf("invalid body accepted: %s %d", body, w.Code)
		}
	}
	if f.calls != 0 {
		t.Fatal("invalid requests reached manager")
	}
	for _, enabled := range []bool{true, false} {
		body, _ := json.Marshal(map[string]bool{"enabled": enabled})
		w := request("PUT", string(body), true, true)
		if w.Code != 200 || f.state.Enabled != enabled || !f.state.Active {
			t.Fatalf("toggle: %d %s", w.Code, w.Body)
		}
	}
	exe, _ := os.Executable()
	if f.dir != a.Store.Dir || f.exe != exe {
		t.Fatal("request controlled service paths")
	}
	f.err = errors.New("systemd fixture unavailable")
	if w := request("PUT", `{"enabled":true}`, true, true); w.Code != 409 {
		t.Fatal("failure masked")
	}
}
