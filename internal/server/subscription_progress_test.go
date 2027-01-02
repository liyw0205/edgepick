package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/liyw0205/edgepick/internal/app"
)

func TestSubscriptionProgressRoutesWhenIdle(t *testing.T) {
	a, err := app.OpenIdle(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	h := New(a, nil)
	request := func(method, path string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-EdgePick-Control", a.ControlKey)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := request(http.MethodGet, "/api/subscriptions/official/progress")
	if w.Code != http.StatusOK {
		t.Fatalf("progress status %d: %s", w.Code, w.Body)
	}
	var progress struct {
		Active bool `json:"active"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &progress); err != nil || progress.Active {
		t.Fatalf("unexpected idle progress: %+v %v", progress, err)
	}
	if w = request(http.MethodPost, "/api/subscriptions/official/cancel"); w.Code != http.StatusConflict {
		t.Fatalf("idle cancellation status %d: %s", w.Code, w.Body)
	}
}
