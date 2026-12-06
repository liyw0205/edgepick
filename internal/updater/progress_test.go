package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/store"
)

func TestDownloadProgress(t *testing.T) {
	body := bytes.Repeat([]byte("x"), 96<<10)
	for _, tc := range []struct {
		name    string
		chunked bool
		hint    int64
		want    int64
	}{
		{"content-length", false, 1, int64(len(body))},
		{"asset-size-fallback", true, int64(len(body)), int64(len(body))},
		{"unknown-size", true, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.chunked {
					w.(http.Flusher).Flush()
				} else {
					w.Header().Set("Content-Length", fmt.Sprint(len(body)))
				}
				_, _ = w.Write(body)
			}))
			defer fixture.Close()
			source := Source{AllowURL: func(raw string) bool { return raw == fixture.URL }}
			var last, count int64
			err := source.download(context.Background(), fixture.URL, filepath.Join(t.TempDir(), "archive"), maxArchive, tc.hint, func(downloaded, total int64) {
				if downloaded < last || total != tc.want {
					t.Errorf("invalid progress: %d/%d after %d", downloaded, total, last)
				}
				last = downloaded
				count++
			})
			if err != nil || last != int64(len(body)) || count < 3 {
				t.Fatalf("download: bytes=%d callbacks=%d err=%v", last, count, err)
			}
		})
	}
}

func TestCancelledDownloadKeepsPartialProgress(t *testing.T) {
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "98304")
		_, _ = w.Write(bytes.Repeat([]byte("x"), 32<<10))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer fixture.Close()
	source := Source{AllowURL: func(raw string) bool { return raw == fixture.URL }}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var last int64
	err := source.download(ctx, fixture.URL, filepath.Join(t.TempDir(), "archive"), maxArchive, 0, func(downloaded, total int64) {
		last = downloaded
		if downloaded > 0 {
			cancel()
		}
	})
	if err == nil || last <= 0 || last >= 98304 {
		t.Fatalf("cancelled download falsely completed: bytes=%d err=%v", last, err)
	}
}

func TestManagerLiveProgressAndPhasePersistence(t *testing.T) {
	archive := archiveFixture(t, []string{"bin/edgepick", "VERSION"})
	hash := sha256.Sum256(archive)
	resume := make(chan struct{})
	var fixture *httptest.Server
	fixture = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/tags/v0.2.0":
			_ = json.NewEncoder(w).Encode(Release{Tag: "v0.2.0", Assets: []Asset{
				{Name: "edgepick-linux-amd64.zip", URL: fixture.URL + "/archive", Size: int64(len(archive))},
				{Name: "SHA256SUMS", URL: fixture.URL + "/sums"},
			}})
		case "/sums":
			fmt.Fprintf(w, "%x  edgepick-linux-amd64.zip\n", hash)
		case "/archive":
			w.Header().Set("Content-Length", fmt.Sprint(len(archive)))
			_, _ = w.Write(archive[:len(archive)/2])
			w.(http.Flusher).Flush()
			select {
			case <-resume:
				_, _ = w.Write(archive[len(archive)/2:])
			case <-r.Context().Done():
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer fixture.Close()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, err := Open(s, "v0.1.0", "linux-amd64")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Source = Source{APIBase: fixture.URL, AllowURL: func(raw string) bool { return strings.HasPrefix(raw, fixture.URL+"/") }}
	if _, err = m.Install("v0.2.0"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for m.State().DownloadedBytes == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	live := m.State()
	if live.Phase != "downloading" || live.DownloadedBytes <= 0 || live.DownloadedBytes >= live.TotalBytes || live.TotalBytes != int64(len(archive)) {
		t.Fatalf("missing live partial progress: %+v", live)
	}
	var persisted State
	if err = s.ReadJSON("updates/state.json", &persisted); err != nil || persisted.DownloadedBytes != 0 {
		t.Fatalf("progress should not write state on every chunk: %+v err=%v", persisted, err)
	}
	close(resume)
	deadline = time.Now().Add(3 * time.Second)
	for m.Busy() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	// The fixture is deliberately not executable; preparation stops safely at preflight.
	if err = s.ReadJSON("updates/state.json", &persisted); err != nil || persisted.Phase != "failed" || persisted.DownloadedBytes != int64(len(archive)) || persisted.TotalBytes != int64(len(archive)) {
		t.Fatalf("phase did not persist completed download: %+v err=%v", persisted, err)
	}
}
