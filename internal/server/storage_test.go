package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/retention"
)

func TestHistoryAPIRequiresListedItemAndDeletesIt(t *testing.T) {
	a, err := app.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	id := "0123456789abcdef01234567"
	if err := a.Store.Write("updates/"+id+"/artifact.zip", []byte("old update")); err != nil {
		t.Fatal(err)
	}
	s := New(a, fstest.MapFS{"index.html": {Data: []byte("EdgePick")}})
	request := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-EdgePick-Control", a.ControlKey)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	w := request(http.MethodGet, "/api/storage/history")
	if w.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", w.Code, w.Body)
	}
	var listed struct {
		Items []retention.Item `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil || len(listed.Items) != 1 || listed.Items[0].ID != "update:"+id {
		t.Fatalf("unexpected history response: %+v err=%v", listed, err)
	}
	w = request(http.MethodDelete, "/api/storage/history/update%3A"+id)
	if w.Code != http.StatusOK {
		t.Fatalf("delete status=%d body=%s", w.Code, w.Body)
	}
	if _, err := a.Store.Read(filepath.Join("updates", id, "artifact.zip"), 64); err == nil {
		t.Fatal("history item still exists after deletion")
	}
	w = request(http.MethodDelete, "/api/storage/history/update%3A"+id)
	if w.Code != http.StatusConflict {
		t.Fatalf("stale delete status=%d body=%s", w.Code, w.Body)
	}
}
