package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/store"
)

func archiveFixture(t *testing.T, names []string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range names {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		content := "fixture"
		if name == "VERSION" {
			content = "v0.2.0\n"
		}
		if _, err = w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReleaseDownloadAndChecksum(t *testing.T) {
	archive := archiveFixture(t, []string{"bin/edgepick", "VERSION", "LICENSE"})
	hash := sha256.Sum256(archive)
	for _, bad := range []bool{false, true} {
		t.Run(fmt.Sprint(bad), func(t *testing.T) {
			var fixture *httptest.Server
			fixture = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/releases/latest", "/releases/tags/v0.2.0":
					_ = json.NewEncoder(w).Encode(Release{Tag: "v0.2.0", Assets: []Asset{{Name: "edgepick-linux-amd64.zip", URL: fixture.URL + "/archive"}, {Name: "SHA256SUMS", URL: fixture.URL + "/sums"}}})
				case "/archive":
					_, _ = w.Write(archive)
				case "/sums":
					if bad {
						fmt.Fprintf(w, "%s  edgepick-linux-amd64.zip\n", strings.Repeat("0", 64))
					} else {
						fmt.Fprintf(w, "%x  edgepick-linux-amd64.zip\n", hash)
					}
				default:
					http.NotFound(w, r)
				}
			}))
			defer fixture.Close()
			s := Source{APIBase: fixture.URL, AllowURL: func(raw string) bool { return strings.HasPrefix(raw, fixture.URL+"/") }}
			r, err := s.Fetch(context.Background(), "")
			if err != nil {
				t.Fatal(err)
			}
			file, _, err := s.Stage(context.Background(), r, "linux-amd64", t.TempDir())
			if bad {
				if err == nil {
					t.Fatal("bad checksum accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if b, err := os.ReadFile(file); err != nil || string(b) != "fixture" {
				t.Fatal("wrong staged binary")
			}
		})
	}
}

func TestUnsafePackagesRejected(t *testing.T) {
	for _, entry := range []string{"../outside", "/absolute", "bin\\evil", "doc/plan.md", "docs/plan.md", ".cfip/config.json", ".env", "bin/edgepick", "a/../b"} {
		t.Run(entry, func(t *testing.T) {
			root := t.TempDir()
			archive := filepath.Join(root, "input.zip")
			if err := os.WriteFile(archive, archiveFixture(t, []string{"bin/edgepick", "VERSION", entry}), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Extract(archive, root, "linux-amd64", "v0.2.0"); err == nil {
				t.Fatal("unsafe package accepted")
			}
		})
	}
	root := t.TempDir()
	archive := filepath.Join(root, "symlink.zip")
	f, _ := os.Create(archive)
	z := zip.NewWriter(f)
	h := &zip.FileHeader{Name: "bin/edgepick"}
	h.SetMode(os.ModeSymlink | 0700)
	w, _ := z.CreateHeader(h)
	_, _ = w.Write([]byte("/tmp/elsewhere"))
	_ = z.Close()
	_ = f.Close()
	if _, err := Extract(archive, root, "linux-amd64", "v0.2.0"); err == nil {
		t.Fatal("symlink accepted")
	}
}

func TestURLsTagsAndChecksums(t *testing.T) {
	for _, raw := range []string{"http://github.com/x", "https://github.com.evil/x", "https://user@github.com/x", "https://github.com:443/x", "file:///tmp/a"} {
		if officialURL(raw) {
			t.Fatalf("allowed %s", raw)
		}
	}
	if !officialURL("https://github.com/liyw0205/edgepick/releases/download/v0.2.0/a.zip") {
		t.Fatal("official URL denied")
	}
	for _, tag := range []string{"latest", "v1.2.3/evil", "v01.2.3", "v1.2.3\n"} {
		if validTag(tag) {
			t.Fatalf("allowed tag %q", tag)
		}
	}
	line := strings.Repeat("a", 64) + "  asset.zip\n"
	if _, err := checksum([]byte(line+line), "asset.zip"); err == nil {
		t.Fatal("duplicate checksum accepted")
	}
}

func TestUpdateShutdownRaceAndInterruptedState(t *testing.T) {
	for range 20 {
		s, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		m, err := Open(s, "v0.1.0", "linux-amd64")
		if err != nil {
			t.Fatal(err)
		}
		m.Begin = func() error { return fmt.Errorf("job active") }
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); _, _ = m.Install("") }()
		go func() { defer wg.Done(); m.Close() }()
		wg.Wait()
		if _, err := m.Install(""); err == nil {
			t.Fatal("update after close accepted")
		}
		_ = s.Close()
	}
	s, _ := store.Open(t.TempDir())
	defer s.Close()
	m, _ := Open(s, "v0.1.0", "linux-amd64")
	m.state = State{ID: "stale", Phase: "restarting", ChangedAt: time.Now().Add(-3 * time.Minute)}
	_ = m.persist()
	if !m.Busy() || m.State().Phase != "interrupted" || !m.State().RecoveryPending {
		t.Fatal("stale helper lost its unresolved recovery state")
	}
	if _, err := m.Install("v0.2.0"); err == nil {
		t.Fatal("unresolved recovery allowed replacement")
	}
}
