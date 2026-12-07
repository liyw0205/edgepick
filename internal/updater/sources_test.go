package updater

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/liyw0205/edgepick/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(r *http.Request, body string, status int) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}
}

func TestSourceSelectionValidation(t *testing.T) {
	for _, settings := range []Settings{{Source: "missing"}, {Channel: "other"}, {Source: "custom"}} {
		if _, err := settings.Resolve(); err == nil {
			t.Errorf("accepted %+v", settings)
		}
	}
	for _, option := range AvailableSources() {
		source, err := (Settings{Source: option.ID}).Resolve()
		if err != nil {
			t.Fatal(err)
		}
		if got := source.rewrite("https://github.com/a"); got != option.Prefix+"https://github.com/a" {
			t.Error(got)
		}
	}
}

func TestAutomaticPrereleaseChannelAndSemverOrdering(t *testing.T) {
	s, _ := store.Open(t.TempDir())
	defer s.Close()
	m, _ := Open(s, "v0.1.0-rc.5", "linux-amd64")
	list := []Release{{Tag: "v0.1.0-rc.9", Prerelease: true}, {Tag: "v0.1.0-rc.10", Prerelease: true}, {Tag: "v0.1.0-rc.11", Draft: true}, {Tag: "v0.0.9"}, {Tag: "invalid"}}
	list[1].Assets = []Asset{{Name: "edgepick-linux-amd64.zip"}, {Name: "SHA256SUMS"}}
	m.Source.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/latest") {
			return response(r, "not found", 404), nil
		}
		body, _ := json.Marshal(list)
		return response(r, string(body), 200), nil
	})}
	info, err := m.Check(context.Background(), "")
	if err != nil || info.Latest != "v0.1.0-rc.10" || !info.Installable || info.Channel != "prerelease" {
		t.Fatalf("auto channel: %+v %v", info, err)
	}
	if _, err = m.Check(context.Background(), "", Settings{Channel: "stable"}); err == nil || !strings.Contains(err.Error(), "no stable release") {
		t.Fatalf("stable error: %v", err)
	}
	releases, err := m.Releases(context.Background(), Settings{Channel: "stable"})
	if err != nil || len(releases) != 1 || releases[0].Tag != "v0.0.9" {
		t.Fatalf("stable list: %+v %v", releases, err)
	}
}

func TestMetadataAlwaysUsesDirect(t *testing.T) {
	for _, settings := range []Settings{{Source: "gh-proxy"}, {Source: "removed-legacy-source"}} {
		var calls []string
		source := Source{Settings: settings}
		source.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls = append(calls, r.URL.Host)
			if r.URL.Host != "api.github.com" {
				t.Fatalf("metadata used download mirror: %s", r.URL)
			}
			release := `{"tag_name":"v0.2.0","body":"release notes"}`
			if strings.HasSuffix(r.URL.Path, "/releases") {
				release = "[" + release + "]"
			}
			return response(r, release, 200), nil
		})}
		for _, tag := range []string{"", "v0.2.0"} {
			r, err := source.Fetch(context.Background(), tag)
			if err != nil || r.Tag != "v0.2.0" || r.Notes != "release notes" {
				t.Fatalf("direct metadata: %+v %v", r, err)
			}
		}
		source.Settings.Channel = "prerelease"
		if _, err := source.Fetch(context.Background(), ""); err != nil {
			t.Fatal(err)
		}
		if _, err := source.List(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(calls) != 4 {
			t.Fatalf("extra metadata probes: %v", calls)
		}
	}
}

func TestSourceProbeOnlyMeasuresHeaderLatency(t *testing.T) {
	calls := 0
	source := Source{ProbeURL: "https://github.com/" + Repository + "/releases/download/v0.2.0/edgepick-linux-amd64.zip", Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodHead || r.URL.Host != "gh-proxy.com" || strings.Contains(r.URL.Path, "api.github.com") {
			t.Fatalf("unexpected latency probe: %s %s", r.Method, r.URL)
		}
		return response(r, "not a checksum", 200), nil
	})}}
	result := source.Test(context.Background(), Settings{Source: "gh-proxy"})
	if !result.OK || calls != 1 || result.LatencyMs > 10000 {
		t.Fatalf("latency probe: %+v, calls=%d", result, calls)
	}
	source.Client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { return nil, fmt.Errorf("offline") })
	if result := source.Test(context.Background(), Settings{}); result.OK || result.Error == "" {
		t.Fatal("offline probe reported available")
	}
}

func TestSourceProbeHardTimeout(t *testing.T) {
	source := Source{ProbeURL: "https://github.com/" + Repository + "/releases/download/v0.2.0/edgepick-linux-amd64.zip", Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		deadline, ok := r.Context().Deadline()
		if !ok || time.Until(deadline) > 10*time.Second {
			t.Fatal("latency probe has no 10000ms deadline")
		}
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}}
	start := time.Now()
	result := source.Test(context.Background(), Settings{})
	if result.OK || !result.TimedOut || result.LatencyMs != 10000 || time.Since(start) > 11*time.Second {
		t.Fatalf("probe exceeded hard timeout: %+v elapsed=%s", result, time.Since(start))
	}
}

func TestProbeUsesSelectedVersionAndPlatform(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, _ := Open(s, "v0.1.0", "linux-arm64")
	var requests []string
	m.Source.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests = append(requests, r.Method+" "+r.URL.String())
		if r.URL.Host == "api.github.com" {
			if r.URL.Path != "/repos/"+Repository+"/releases/tags/v0.3.0" {
				t.Fatal("wrong metadata", r.URL)
			}
			return response(r, `{"tag_name":"v0.3.0","assets":[{"name":"edgepick-linux-arm64.zip","browser_download_url":"https://github.com/liyw0205/edgepick/releases/download/v0.3.0/edgepick-linux-arm64.zip"}]}`, 200), nil
		}
		if r.Method != "HEAD" || r.URL.String() != "https://ghfast.top/https://github.com/"+Repository+"/releases/download/v0.3.0/edgepick-linux-arm64.zip" {
			t.Fatal("wrong probe", r.Method, r.URL)
		}
		return response(r, "", 200), nil
	})}
	result := m.TestSource(t.Context(), "v0.3.0", Settings{Source: "ghfast"})
	if !result.OK || result.Version != "v0.3.0" || result.Target != "linux-arm64" || len(requests) != 2 {
		t.Fatalf("wrong probe result: %+v %v", result, requests)
	}
}

func TestMirroredStageVerifiesArchive(t *testing.T) {
	archive := archiveFixture(t, []string{"bin/edgepick", "VERSION", "LICENSE"})
	hash := sha256.Sum256(archive)
	base := "https://github.com/" + Repository + "/releases/download/v0.2.0/"
	release := Release{Tag: "v0.2.0", Assets: []Asset{{Name: "edgepick-linux-amd64.zip", URL: base + "edgepick-linux-amd64.zip"}, {Name: "SHA256SUMS", URL: base + "SHA256SUMS"}}}
	for _, bad := range []bool{false, true} {
		t.Run(fmt.Sprint(bad), func(t *testing.T) {
			var calls []string
			source := Source{Settings: Settings{Source: "gh-proxy"}}
			source.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls = append(calls, r.URL.String())
				if r.URL.Host != "gh-proxy.com" {
					return nil, fmt.Errorf("download bypassed configured mirror")
				}
				if strings.HasSuffix(r.URL.Path, "/SHA256SUMS") {
					return response(r, fmt.Sprintf("%x  edgepick-linux-amd64.zip\n", hash), 200), nil
				}
				body := string(archive)
				if bad {
					body += "tampered"
				}
				return response(r, body, 200), nil
			})}
			file, _, err := source.Stage(context.Background(), release, "linux-amd64", t.TempDir())
			if len(calls) != 2 || calls[0] != "https://gh-proxy.com/"+base+"SHA256SUMS" || calls[1] != "https://gh-proxy.com/"+base+"edgepick-linux-amd64.zip" {
				t.Fatalf("wrong download URLs: %v", calls)
			}
			if bad {
				if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
					t.Fatalf("tampered mirror archive accepted: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if body, err := os.ReadFile(file); err != nil || string(body) != "fixture" {
				t.Fatal("wrong staged mirror binary")
			}
		})
	}
}

func TestMirrorRedirectPolicy(t *testing.T) {
	for _, tc := range []struct {
		url     string
		allowed bool
	}{
		{"https://gh-proxy.com/next", true},
		{"https://release-assets.githubusercontent.com/next", true},
		{"https://untrusted.example/next", false},
		{"http://gh-proxy.com/next", false},
		{"https://user@gh-proxy.com/next", false},
		{"https://gh-proxy.com:8443/next", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			calls := 0
			source := Source{Settings: Settings{Source: "gh-proxy"}}
			source.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					redirect := response(r, "", http.StatusFound)
					redirect.Header.Set("Location", tc.url)
					return redirect, nil
				}
				return response(r, "fixture", http.StatusOK), nil
			})}
			resp, err := source.request(context.Background(), "https://github.com/"+Repository+"/test")
			if resp != nil {
				resp.Body.Close()
			}
			if tc.allowed {
				if err != nil || calls != 2 {
					t.Fatalf("valid redirect rejected: %v, calls=%d", err, calls)
				}
			} else if err == nil || calls != 1 {
				t.Fatalf("untrusted redirect followed: %v, calls=%d", err, calls)
			}
		})
	}
}
