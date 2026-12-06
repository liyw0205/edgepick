package server

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/backup"
)

func TestBackupAPIAuthenticationUploadDownloadRestoreAndCapacity(t *testing.T) {
	a, err := app.OpenIdle(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s := New(a, fstest.MapFS{"index.html": {Data: []byte("EdgePick")}})
	cookie, csrf := "", ""
	request := func(method, path, contentType string, body []byte, authenticated bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://panel.example"+path, bytes.NewReader(body))
		r.RemoteAddr = "192.0.2.1:1234"
		if contentType != "" {
			r.Header.Set("Content-Type", contentType)
		}
		if authenticated {
			r.Header.Set("Cookie", cookie)
			r.Header.Set("X-CSRF-Token", csrf)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/api/backups", "/api/backups/000000000000000000000000/download"} {
		if w := request("GET", path, "", nil, false); w.Code != 401 {
			t.Fatal("anonymous backup read", w.Code)
		}
	}
	w := request("POST", "/api/auth/setup", "application/json", []byte(`{"token":"fixture8","tokenConfirm":"fixture8"}`), false)
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	var login struct{ CSRF string }
	json.Unmarshal(w.Body.Bytes(), &login)
	csrf, cookie = login.CSRF, w.Result().Cookies()[0].String()
	correctCSRF := csrf
	csrf = ""
	if w := request("POST", "/api/backups", "", nil, true); w.Code != 403 {
		t.Fatal("backup missing CSRF", w.Code)
	}
	csrf = correctCSRF
	w = request("POST", "/api/backups", "", nil, true)
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body)
	}
	var item backup.Item
	json.Unmarshal(w.Body.Bytes(), &item)
	if strings.Contains(w.Body.String(), "key") || strings.Contains(w.Body.String(), "uuid") {
		t.Fatal("backup metadata leaked secrets")
	}
	w = request("GET", "/api/backups/"+item.ID+"/download", "", nil, true)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal("download headers", w.Code, w.Header())
	}
	data := append([]byte{}, w.Body.Bytes()...)
	if _, err := backup.Decode(data); err != nil {
		t.Fatal("download invalid", err)
	}
	upload := func(data []byte) *httptest.ResponseRecorder {
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		part, _ := m.CreateFormFile("file", "../../user-name.zip")
		part.Write(data)
		m.Close()
		return request("POST", "/api/backups/upload", m.FormDataContentType(), b.Bytes(), true)
	}
	if w := upload([]byte("invalid zip")); w.Code != 422 {
		t.Fatal("invalid upload accepted", w.Code)
	}
	w = upload(data)
	if w.Code != 201 {
		t.Fatal("valid upload", w.Code, w.Body)
	}
	var uploaded backup.Item
	json.Unmarshal(w.Body.Bytes(), &uploaded)
	if uploaded.ID == item.ID {
		t.Fatal("upload overwrote original backup")
	}
	if w := request("POST", "/api/backups/"+uploaded.ID+"/restore", "application/json", []byte(`{"configRevision":0}`), true); w.Code != 409 {
		t.Fatal("stale restore accepted", w.Code)
	}
	w = request("POST", "/api/backups/"+uploaded.ID+"/restore", "application/json", []byte(`{"configRevision":1}`), true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"revision":2`) {
		t.Fatal("restore failed", w.Code, w.Body)
	}
	for i := 0; i < 3; i++ {
		if w := request("POST", "/api/backups", "", nil, true); w.Code != 201 {
			t.Fatal(w.Code, w.Body)
		}
	}
	if w := request("POST", "/api/backups", "", nil, true); w.Code != 409 {
		t.Fatal("capacity exceeded", w.Code)
	}
	if w := upload(data); w.Code != 409 {
		t.Fatal("upload exceeded capacity", w.Code)
	}
	w = request("GET", "/api/backups", "", nil, true)
	var list struct {
		Items []backup.Item
		Limit int
	}
	json.Unmarshal(w.Body.Bytes(), &list)
	if len(list.Items) != 5 || list.Limit != 5 {
		t.Fatal("invalid list", w.Body)
	}
	if w := request("DELETE", "/api/backups/"+item.ID, "", nil, true); w.Code != 200 {
		t.Fatal("delete failed", w.Code)
	}
	if w := request("GET", "/api/backups/"+item.ID+"/download", "", nil, true); w.Code != 404 {
		t.Fatal("deleted backup readable", w.Code)
	}
	if w := request("GET", "/api/backups/not-an-id/download", "", nil, true); w.Code != 404 {
		t.Fatal("invalid ID accepted", w.Code)
	}
	if w := request("POST", "/api/backups/upload", "application/json", []byte(`{}`), true); w.Code != 400 {
		t.Fatal("wrong upload type accepted", w.Code)
	}
	r := httptest.NewRequest("POST", "http://panel.example/api/backups", io.NopCloser(strings.NewReader("")))
	r.Header.Set("Cookie", cookie)
	r.Header.Set("X-CSRF-Token", csrf)
	r.Header.Set("Origin", "https://evil.example")
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatal("cross-origin backup allowed")
	}
}
