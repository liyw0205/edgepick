package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
)

func TestManagementPageRoutes(t *testing.T) {
	a, err := app.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	index := "<html>EdgePick management</html>"
	s := New(a, fstest.MapFS{"index.html": {Data: []byte(index)}})
	for _, path := range []string{"/", "/overview", "/setup", "/login", "/results", "/settings", "/optimize", "/sources", "/subscriptions", "/schedules", "/account", "/update", "/backups", "/storage"} {
		t.Run(path, func(t *testing.T) {
			for _, method := range []string{http.MethodGet, http.MethodHead} {
				w := httptest.NewRecorder()
				s.ServeHTTP(w, httptest.NewRequest(method, path, nil))
				if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || method == http.MethodGet && w.Body.String() != index {
					t.Fatalf("%s %s: status=%d cache=%q body=%q", method, path, w.Code, w.Header().Get("Cache-Control"), w.Body.String())
				}
			}
		})
	}
	for _, path := range []string{"/unknown", "/backups/settings.json", "/.cfip/config.json"} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("unknown or private path %s: %d", path, w.Code)
		}
	}
}

func TestShellModeKeepsReadOnlyUpdateAndRestartState(t *testing.T) {
	a, err := app.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ShellMode = true
	s := New(a, fstest.MapFS{"index.html": {Data: []byte("EdgePick")}})
	for _, path := range []string{"/api/update/history", "/api/update/state", "/api/update/sources", "/api/service/restart"} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		s.api(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("shell read %s: status=%d body=%s", path, w.Code, w.Body)
		}
	}
	for _, request := range []struct{ method, path string }{
		{http.MethodPost, "/api/service/restart"},
		{http.MethodPut, "/api/service/autostart"},
		{http.MethodPost, "/api/update/install"},
		{http.MethodPost, "/api/control/shutdown"},
	} {
		w := httptest.NewRecorder()
		s.api(w, httptest.NewRequest(request.method, request.path, nil))
		if w.Code != http.StatusForbidden {
			t.Errorf("shell write %s %s: status=%d", request.method, request.path, w.Code)
		}
	}
}

func TestAuthenticationAndConfigurationFlow(t *testing.T) {
	a, err := app.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s := New(a, fstest.MapFS{"index.html": {Data: []byte("<html>EdgePick</html>")}})
	var cookie string
	var csrf string
	request := func(method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
		var data []byte
		if body != nil {
			data, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, "http://panel.example"+path, bytes.NewReader(data))
		r.RemoteAddr = "192.0.2.1:1234"
		r.Header.Set("Content-Type", "application/json")
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "/api/config", nil, nil); w.Code != 401 {
		t.Fatalf("anonymous config: %d", w.Code)
	}
	if w := request("GET", "/api/auth/state", nil, nil); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"setupRequired":true}` {
		t.Fatalf("unexpected setup state: %s", w.Body)
	}
	if w := request("POST", "/api/auth/setup", map[string]string{"token": "1234567", "tokenConfirm": "1234567"}, nil); w.Code != 400 {
		t.Fatalf("short token: %d", w.Code)
	}
	body := map[string]string{"token": "fixture8", "tokenConfirm": "fixture8"}
	if w := request("POST", "/api/auth/setup", body, map[string]string{"Origin": "https://evil.example"}); w.Code != 403 {
		t.Fatal("cross origin setup accepted")
	}
	w := request("POST", "/api/auth/setup", body, nil)
	if w.Code != 200 {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	if again := request("POST", "/api/auth/setup", body, nil); again.Code != 409 {
		t.Fatalf("repeat setup: %d", again.Code)
	}
	var login struct {
		CSRF string `json:"csrf"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &login)
	csrf = login.CSRF
	c := w.Result().Cookies()[0]
	cookie = c.String()
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe session cookie")
	}
	if w = request("GET", "/api/config", nil, nil); w.Code != 200 {
		t.Fatal("session unauthorized")
	}
	if w = request("POST", "/api/update/install", map[string]any{"version": "v0.2.0"}, nil); w.Code != 409 {
		t.Fatal("update accepted without configuration revision")
	}
	patch := map[string]any{"revision": 1, "edgetunnel": map[string]string{"host": "worker.example.net", "uuid": "12345678-1234-4234-8234-123456789abc"}}
	if w = request("PATCH", "/api/config", patch, map[string]string{"X-CSRF-Token": ""}); w.Code != 403 {
		t.Fatal("missing CSRF accepted")
	}
	w = request("PATCH", "/api/config", patch, nil)
	if w.Code != 200 {
		t.Fatalf("config: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "12345678") || !strings.Contains(w.Body.String(), `"uuidConfigured":true`) {
		t.Fatal("UUID leaked or missing state")
	}
	if w = request("PATCH", "/api/config", patch, nil); w.Code != 409 {
		t.Fatal("stale revision accepted")
	}
	w = request("PATCH", "/api/config", map[string]any{"revision": 2, "edgetunnel": map[string]string{"wsPath": "/ws?ed=2560"}}, nil)
	if w.Code != 200 || a.Config().Edgetunnel.UUID == "" {
		t.Fatal("omitted UUID was erased")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	w = request("PATCH", "/api/config", map[string]any{"revision": 3, "server": map[string]any{"bind": "127.0.0.1", "port": port}}, nil)
	if w.Code != 422 || a.Config().Server.Port != 19199 {
		t.Fatal("occupied port mutated config")
	}
	w = request("POST", "/api/control/shutdown", nil, map[string]string{"X-EdgePick-Control": a.ControlKey})
	if w.Code != 404 {
		t.Fatal("remote control allowed")
	}
	if w = request("GET", "/.cfip/config.json", nil, nil); w.Code != 404 {
		t.Fatal("runtime config exposed")
	}
	if w = request("POST", "/api/auth/logout", nil, nil); w.Code != 200 {
		t.Fatal("logout failed")
	}
	if w = request("GET", "/api/status", nil, nil); w.Code != 401 {
		t.Fatal("session survived logout")
	}
	if body, err := io.ReadAll(w.Result().Body); err != nil || len(body) == 0 {
		t.Fatal("missing error JSON")
	}
}

func TestSubscriptionGenerateCachedAndFresh(t *testing.T) {
	a, err := app.OpenIdle(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	_, _, err = a.PatchConfig(map[string]any{"revision": float64(1), "edgetunnel": map[string]any{
		"host": "example.test", "uuid": "12345678-1234-4234-8234-123456789abc",
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.Subscriptions.Results = func(string, string) (model.Snapshot, error) {
		return model.Snapshot{RunID: "saved", SortMetric: "tcpMeanMs", Results: []model.Result{{
			Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}, TraceVerified: true,
		}}}, nil
	}
	calls, offline := 0, false
	a.Subscriptions.Verify = func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error {
		calls++
		if offline {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	h := New(a, nil)
	generate := func(body string, status, wantCalls, hits int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/subscriptions/official/generate", strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-EdgePick-Control", a.ControlKey)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var result struct{ GenerationReport, Report *model.PublicationDiagnostics }
		if w.Code != status || calls != wantCalls || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("status=%d calls=%d, want %d/%d", w.Code, calls, status, wantCalls)
		}
		if status == 400 {
			return
		}
		d := result.GenerationReport
		if status == 422 {
			d = result.Report
		}
		if d == nil || d.WSCached != hits || (d.Diagnostics != nil && d.Diagnostics.Attempts != d.WSAttempted-hits) {
			t.Fatalf("unexpected check counts: %+v", d)
		}
	}
	const force = `{"forceVerify":true}`
	generate("", 200, 0, 0)
	generate(force, 200, 1, 0)
	generate("", 200, 1, 0)
	if _, _, err = a.PatchConfig(map[string]any{"revision": float64(2), "optimization": map[string]any{"verifyWsBeforePublish": true}}); err != nil {
		t.Fatal(err)
	}
	generate("", 200, 2, 0)
	generate(`{"forceVerify":false}`, 200, 2, 1)
	before := a.Subscriptions.List()[0].CurrentRevision
	offline = true
	generate(force, 422, 3, 0)
	generate("", 422, 3, 1)
	generate(`{"forceVerify":"invalid"}`, 400, 3, 0)
	if a.Subscriptions.List()[0].CurrentRevision != before {
		t.Fatal("failed checks changed the publication")
	}
	offline = false
	generate(force, 200, 4, 0)
	generate("", 200, 4, 1)
}

func TestSubscriptionProtocolRoutes(t *testing.T) {
	a, err := app.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	c := a.Config()
	c.Edgetunnel.Host = "worker.example.net"
	c.Edgetunnel.UUID = "12345678-1234-4234-8234-123456789abc"
	raw, _ := json.Marshal(c)
	var patch map[string]any
	_ = json.Unmarshal(raw, &patch)
	if _, _, err = a.PatchConfig(patch); err != nil {
		t.Fatal(err)
	}
	snapshot := model.Snapshot{RunID: "fixture", ProfileID: "official", Results: []model.Result{{Candidate: model.Candidate{IP: netip.MustParseAddr("2001:db8::1"), Port: 8443, Scheme: "https"}, Colo: "HKG", TraceVerified: true, TCPMeanMs: 10}}}
	snapshot.SortMetric = "tcpMeanMs"
	if err = a.Store.WriteJSON("results/official/fixture/snapshot.json", snapshot); err != nil {
		t.Fatal(err)
	}
	if err = a.Store.WriteJSON("state/official-current.json", map[string]string{"runId": "fixture"}); err != nil {
		t.Fatal(err)
	}
	a.Subscriptions.Verify = func(context.Context, model.Candidate, config.Optimization, config.Edgetunnel) error { return nil }
	if _, err = a.Subscriptions.Generate(context.Background(), a.Config(), "official"); err != nil {
		t.Fatal(err)
	}
	links, err := a.Subscriptions.Links("official", "http://panel.example")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(links["sub"])
	key := u.Query().Get("token")
	h := New(a, fstest.MapFS{"index.html": {Data: []byte("EdgePick")}})
	for _, path := range []string{"/api/results?profile=official", "/api/subscriptions/official/nodes", "/api/subscriptions/official/publication", "/api/update/sources"} {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-EdgePick-Control", a.ControlKey)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("management %s: %d %s", path, w.Code, w.Body)
		}
		if strings.Contains(w.Body.String(), c.Edgetunnel.UUID) {
			t.Fatal("management details leaked UUID")
		}
		if path == "/api/subscriptions/official/publication" {
			var info map[string]json.RawMessage
			if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil || len(info) != 7 || info["sources"] == nil || info["sortMetric"] == nil || info["minimumNodes"] == nil || info["maxResultAgeHours"] == nil || info["diagnostics"] == nil || strings.Contains(w.Body.String(), key) {
				t.Fatalf("unsafe or incomplete publication metadata: %s", w.Body)
			}
		} else if path != "/api/update/sources" && (!strings.Contains(w.Body.String(), "中国香港") || !strings.Contains(w.Body.String(), `"source":"official"`)) {
			t.Fatalf("missing localized metadata: %s", w.Body)
		}
	}
	request := func(method, target, ua, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, nil)
		r.RemoteAddr = "192.0.2.10:1234"
		r.Header.Set("User-Agent", ua)
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "/sub", "", ""); w.Code != 401 {
		t.Fatal("subscription must require its own key")
	}
	w := request("GET", "/sub?token="+url.QueryEscape(key), "mihomo/1.19", "")
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), "yaml") || !strings.Contains(w.Body.String(), "type: vless") {
		t.Fatalf("mihomo response: %d %s", w.Code, w.Body.String())
	}
	if w := request("HEAD", "/sub?token="+url.QueryEscape(key)+"&format=clash", "curl/8", ""); w.Code != 200 || w.Body.Len() != 0 || w.Header().Get("Content-Length") == "" {
		t.Fatal("HEAD response invalid")
	}
	if conditional := request("GET", "/sub?token="+url.QueryEscape(key)+"&format=clash", "", w.Header().Get("ETag")); conditional.Code != 304 {
		t.Fatal("ETag was not honored")
	}
	if w := request("GET", "/clash?token="+url.QueryEscape(key)+"&format=v2ray", "", ""); w.Code != 400 {
		t.Fatal("fixed path accepted conflicting format")
	}
	w = request("GET", "/sub?token="+url.QueryEscape(key)+"&format=v2ray", "", "")
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(w.Body.String()))
	if w.Code != 200 || err != nil || !strings.Contains(string(decoded), "[2001:db8::1]:8443") {
		t.Fatal("VLESS Base64 IPv6 export invalid")
	}
}

func TestSubscriptionLinksFollowCurrentBrowserOrigin(t *testing.T) {
	a, err := app.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	_, _, err = a.PatchConfig(map[string]any{"revision": float64(1), "server": map[string]any{"publicBaseUrl": "https://old.example"}})
	if err != nil {
		t.Fatal(err)
	}
	s := New(a, nil)
	key, session, err := a.Auth.Setup("fixture8", "fixture8", "peer")
	if err != nil {
		t.Fatal(err)
	}
	for _, origin := range []string{"http://192.0.2.1", "http://192.0.2.1:19199", "http://[2001:db8::1]:19200", "https://panel.example", "https://panel.example:8443"} {
		t.Run(origin, func(t *testing.T) {
			body, _ := json.Marshal(map[string]string{"baseUrl": origin})
			r := httptest.NewRequest("POST", origin+"/api/subscriptions/official/links", bytes.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", origin)
			if r.TLS != nil {
				// Simulate a TLS terminator that also rewrites Host.
				r.TLS = nil
				r.Host = "internal:19199"
				r.Header.Set("Sec-Fetch-Site", "same-origin")
			}
			r.AddCookie(&http.Cookie{Name: "edgepick_session", Value: key})
			r.Header.Set("X-CSRF-Token", session.CSRF)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			var result struct{ Links map[string]string }
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
				t.Fatalf("links response: %d", w.Code)
			}
			for _, format := range []string{"sub", "v2ray", "vless", "clash", "singbox"} {
				u, err := url.Parse(result.Links[format])
				if err != nil || u.Scheme+"://"+u.Host != origin || u.Path != "/"+format || u.Query().Get("token") == "" {
					t.Errorf("%s link did not use the current origin", format)
				}
			}
			w = httptest.NewRecorder()
			s.authResponse(w, r, key, session, nil)
			if w.Result().Cookies()[0].Secure != strings.HasPrefix(origin, "https://") {
				t.Fatal("cookie did not follow the current scheme")
			}
			r.Header.Set("Sec-Fetch-Site", "cross-site")
			if s.sameOrigin(r) {
				t.Fatal("cross-site write accepted")
			}
		})
	}
}
