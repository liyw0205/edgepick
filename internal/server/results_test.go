package server

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/jobs"
	"github.com/liyw0205/edgepick/internal/model"
)

func TestResultsExportsUseListFilters(t *testing.T) {
	a, err := app.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	results := []model.Result{
		{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.1"), Port: 443, Scheme: "https"}},
		{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.2"), Port: 8443, Scheme: "https"}},
		{Candidate: model.Candidate{IP: netip.MustParseAddr("192.0.2.3"), Port: 80, Scheme: "http"}},
		{Candidate: model.Candidate{IP: netip.MustParseAddr("2001:db8::1"), Port: 443, Scheme: "https"}},
		{Candidate: model.Candidate{IP: netip.MustParseAddr("2001:db8::2"), Port: 8443, Scheme: "https"}},
		{Candidate: model.Candidate{IP: netip.MustParseAddr("2001:db8::3"), Port: 8080, Scheme: "http"}},
	}
	for i := range results {
		results[i].Colo = "HKG"
		results[i].TCPMeanMs = float64(i + 1)
		results[i].TraceVerified = true
	}
	for _, profile := range []string{"official", "relay"} {
		for _, run := range []string{"current", "history"} {
			snapshot := model.Snapshot{RunID: run, ProfileID: profile, ConfigRevision: 7, Seed: 42, Total: 120, StartedAt: time.Date(2026, 12, 6, 1, 0, 0, 0, time.UTC), FinishedAt: time.Date(2026, 12, 6, 1, 1, 0, 0, time.UTC), Warnings: []string{"fixture warning"}, Results: results}
			if err := a.Store.WriteJSON("results/"+profile+"/"+run+"/snapshot.json", snapshot); err != nil {
				t.Fatal(err)
			}
		}
		if err := a.Store.WriteJSON("state/"+profile+"-current.json", map[string]string{"runId": "current"}); err != nil {
			t.Fatal(err)
		}
	}
	s := New(a, fstest.MapFS{"index.html": {Data: []byte("EdgePick")}})
	request := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-EdgePick-Control", a.ControlKey)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status=%d body=%s", path, w.Code, w.Body)
		}
		return w
	}
	for _, tc := range []struct {
		query string
		count int
	}{
		{"", 6}, {"family=ipv4", 3}, {"family=ipv6", 3},
		{"scheme=http", 2}, {"scheme=https", 4}, {"port=8443", 2},
		{"family=ipv6&scheme=https&port=8443", 1}, {"family=ipv4&scheme=http&port=80", 1},
		{"family=ipv6&port=80", 0}, {"port=12345", 0},
		{"region=HKG&maxLatencyMs=3", 3}, {"region=NRT", 0},
		{"family=ipv6&maxLatencyMs=4&metric=tcpMeanMs", 1},
	} {
		for _, base := range []string{"", "profile=official&run=history&", "profile=relay&run=history&"} {
			t.Run(base+tc.query, func(t *testing.T) {
				query := base + tc.query
				var listed struct {
					Items []model.Result `json:"items"`
					Total int            `json:"total"`
				}
				if err := json.Unmarshal(request("/api/results?"+query).Body.Bytes(), &listed); err != nil {
					t.Fatal(err)
				}
				if listed.Total != tc.count || len(listed.Items) != tc.count {
					t.Fatalf("list count=%d/%d, want %d", listed.Total, len(listed.Items), tc.count)
				}
				for _, format := range []string{"json", "csv", "txt"} {
					w := request("/api/results/export?" + query + "&format=" + format)
					if !strings.Contains(w.Header().Get("Content-Disposition"), "attachment;") {
						t.Fatal("export is not an attachment")
					}
					switch format {
					case "json":
						var got model.Snapshot
						if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
							t.Fatal(err)
						}
						if got.Results == nil || !reflect.DeepEqual(got.Results, listed.Items) {
							t.Fatalf("JSON export differs from filtered list: got %d, want %d", len(got.Results), len(listed.Items))
						}
						profile, run := "official", ""
						if strings.Contains(base, "relay") {
							profile = "relay"
						}
						if strings.Contains(base, "history") {
							run = "history"
						}
						original, err := a.Jobs.Results(profile, run)
						if err != nil {
							t.Fatal(err)
						}
						original.Results = listed.Items
						if !reflect.DeepEqual(got, original) {
							t.Fatal("export changed snapshot metadata")
						}
					case "csv":
						rows, err := csv.NewReader(strings.NewReader(w.Body.String())).ReadAll()
						if err != nil || len(rows) != tc.count+1 {
							t.Fatalf("CSV export count=%d, want %d: %v", len(rows)-1, tc.count, err)
						}
						for i, result := range listed.Items {
							if rows[i+1][0] != result.IP.String() || rows[i+1][1] != fmt.Sprint(result.Port) || rows[i+1][2] != result.Scheme {
								t.Fatal("CSV export order or endpoints differ from list")
							}
						}
					case "txt":
						if w.Body.String() != string(jobs.Export(listed.Items)) {
							t.Fatal("TXT export differs from filtered list")
						}
					}
					if snapshot, err := a.Jobs.Results("official", ""); err != nil || len(snapshot.Results) != 6 {
						t.Fatal("export changed the saved snapshot")
					}
				}
			})
		}
	}
}

func TestResultsExportsDoNotInheritPagination(t *testing.T) {
	a, err := app.Open(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var results []model.Result
	for i := 1; i <= 60; i++ {
		results = append(results, model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr(fmt.Sprintf("192.0.2.%d", i)), Port: 443, Scheme: "https"}})
	}
	results = append(results, model.Result{Candidate: model.Candidate{IP: netip.MustParseAddr("2001:db8::1"), Port: 443, Scheme: "https"}})
	if err := a.Store.WriteJSON("results/official/page/snapshot.json", model.Snapshot{RunID: "page", ProfileID: "official", Results: results}); err != nil {
		t.Fatal(err)
	}
	s := New(a, fstest.MapFS{"index.html": {Data: []byte("EdgePick")}})
	request := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-EdgePick-Control", a.ControlKey)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status=%d body=%s", path, w.Code, w.Body)
		}
		return w
	}
	query := "profile=official&run=page&family=ipv4&offset=50&limit=5"
	var listed struct {
		Items []model.Result `json:"items"`
		Total int            `json:"total"`
	}
	if err := json.Unmarshal(request("/api/results?"+query).Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if listed.Total != 60 || len(listed.Items) != 5 {
		t.Fatal("list pagination did not apply after filtering")
	}
	for _, format := range []string{"json", "csv", "txt"} {
		w := request("/api/results/export?" + query + "&format=" + format)
		switch format {
		case "json":
			var got model.Snapshot
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Results) != 60 {
				t.Fatalf("JSON exported %d results, want 60: %v", len(got.Results), err)
			}
		case "csv":
			rows, err := csv.NewReader(strings.NewReader(w.Body.String())).ReadAll()
			if err != nil || len(rows) != 61 {
				t.Fatalf("CSV exported %d results, want 60: %v", len(rows)-1, err)
			}
		case "txt":
			if got := strings.Count(w.Body.String(), "\n"); got != 60 {
				t.Fatalf("TXT exported %d results, want 60", got)
			}
		}
	}
}
