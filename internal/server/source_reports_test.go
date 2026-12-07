package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/source"
	"testing/fstest"
)

func TestSourceRefreshReturnsSanitizedReportAndUsesConfiguredCacheAge(t *testing.T) {
	var unavailable atomic.Bool
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if unavailable.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("ETag", `"fresh"`)
		_, _ = w.Write([]byte("192.0.2.25:443\n"))
	}))
	defer fixture.Close()
	a, err := app.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Jobs.Fetcher.Client = fixture.Client()
	c := a.Config()
	c.Optimization.SourceCacheMaxAgeHours = 1
	c.Sources = append(c.Sources, config.Source{ID: "fixture", Name: "fixture source", Kind: "text", URL: fixture.URL, Enabled: true})
	p := c.Profiles["relay"]
	p.SourceIDs = []string{"fixture"}
	c.Profiles["relay"] = p
	encoded, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var patch map[string]any
	if err = json.Unmarshal(encoded, &patch); err != nil {
		t.Fatal(err)
	}
	if _, _, err = a.PatchConfig(patch); err != nil {
		t.Fatal(err)
	}
	h := New(a, fstest.MapFS{"index.html": {Data: []byte("EdgePick")}})
	request := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/sources/fixture/refresh", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-EdgePick-Control", a.ControlKey)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	var first struct {
		OK             bool               `json:"ok"`
		CandidateCount int                `json:"candidateCount"`
		Report         model.SourceReport `json:"report"`
	}
	w := request()
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &first) != nil || !first.OK || first.CandidateCount != 1 || first.Report.Status != "fetched" || first.Report.FetchedAt == nil {
		t.Fatalf("source report response: status=%d body=%s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), fixture.URL) {
		t.Fatal("source URL leaked in report")
	}
	unavailable.Store(true)
	var fallback struct {
		OK     bool               `json:"ok"`
		Report model.SourceReport `json:"report"`
	}
	w = request()
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &fallback) != nil || !fallback.OK || fallback.Report.Status != "cache_fallback" || fallback.Report.FailureCategory != "http_status" || !fallback.Report.CacheUsed {
		t.Fatalf("cached report response: status=%d body=%s", w.Code, w.Body)
	}
	sum := sha256.Sum256([]byte("fixture\x00" + fixture.URL))
	path := "sources/" + hex.EncodeToString(sum[:]) + ".json"
	var cache source.Cache
	if err = a.Store.ReadJSON(path, &cache); err != nil {
		t.Fatal(err)
	}
	cache.FetchedAt = time.Now().Add(-2 * time.Hour)
	if err = a.Store.WriteJSON(path, cache); err != nil {
		t.Fatal(err)
	}
	w = request()
	var expired struct {
		OK     bool               `json:"ok"`
		Report model.SourceReport `json:"report"`
		Error  map[string]string  `json:"error"`
	}
	if w.Code != http.StatusUnprocessableEntity || json.Unmarshal(w.Body.Bytes(), &expired) != nil || expired.OK || expired.Report.CacheUsed || expired.Report.FailureCategory != "cache_expired" || expired.Error["message"] == "" {
		t.Fatalf("configured cache policy not applied: status=%d body=%s", w.Code, w.Body)
	}
}
