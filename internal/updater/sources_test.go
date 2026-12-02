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

	"github.com/liyw0205/edgepick/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(r *http.Request, body string, status int) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}
}

func TestSourceSelectionValidation(t *testing.T) {
	for _, settings := range []Settings{{Source: "missing"}, {Channel: "other"}, {Source: "custom"}, {Source: "custom", CustomPrefix: "http://mirror.example/"}, {Source: "custom", CustomPrefix: "https://user:pass@mirror.example/"}, {Source: "custom", CustomPrefix: "https://mirror.example/{url}/{url}"}, {Source: "custom", CustomPrefix: "https://mirror.example/#x"}} {
		if _, err := settings.Resolve(); err == nil {
			t.Errorf("accepted %+v", settings)
		}
	}
	for _, prefix := range []string{"https://mirror.example", "https://mirror.example/", "https://mirror.example/{url}"} {
		source, err := (Settings{Source: "custom", CustomPrefix: prefix}).Resolve()
		if err != nil {
			t.Fatal(err)
		}
		if got := source.rewrite("https://github.com/a"); got != "https://mirror.example/https://github.com/a" {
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

func TestMirrorMetadataFallbackAndChecksumProbe(t *testing.T) {
	var calls []string
	source := Source{Settings: Settings{Source: "custom", CustomPrefix: "https://mirror.example/{url}", Channel: "prerelease"}}
	source.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Host)
		if r.URL.Host == "mirror.example" {
			return response(r, "<html>Unsupported API</html>", 200), nil
		}
		return response(r, `[{"tag_name":"v0.2.0"}]`, 200), nil
	})}
	r, err := source.Fetch(context.Background(), "")
	if err != nil || r.Tag != "v0.2.0" || strings.Join(calls, ",") != "mirror.example,api.github.com" {
		t.Fatalf("metadata fallback: %+v %v %v", r, err, calls)
	}
	for _, bad := range []bool{false, true} {
		source.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "mirror.example" {
				return nil, fmt.Errorf("probe unexpectedly used direct")
			}
			if strings.Contains(r.URL.Path, "api.github.com") {
				return response(r, `[{"tag_name":"v0.2.0"}]`, 200), nil
			}
			body := strings.Repeat("a", 64) + "  edgepick-linux-amd64.zip\n"
			if bad {
				body = "<html>Mirror welcome page</html>"
			}
			return response(r, body, 200), nil
		})}
		result := source.Test(context.Background(), source.Settings)
		if result.OK == bad || !result.MetadataOK {
			t.Fatalf("probe: %+v", result)
		}
	}
	source.Settings = Settings{Source: "direct"}
	source.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) { return nil, fmt.Errorf("offline") })}
	result := source.Test(context.Background(), source.Settings)
	if result.OK || result.Error == "" {
		t.Fatal("offline probe reported available")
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
			source := Source{Settings: Settings{Source: "custom", CustomPrefix: "https://mirror.example/{url}"}}
			source.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls = append(calls, r.URL.String())
				if r.URL.Host != "mirror.example" {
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
			if len(calls) != 2 || calls[0] != "https://mirror.example/"+base+"SHA256SUMS" || calls[1] != "https://mirror.example/"+base+"edgepick-linux-amd64.zip" {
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
		{"https://mirror.example/next", true},
		{"https://release-assets.githubusercontent.com/next", true},
		{"https://untrusted.example/next", false},
		{"http://mirror.example/next", false},
		{"https://user@mirror.example/next", false},
		{"https://mirror.example:8443/next", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			calls := 0
			source := Source{Settings: Settings{Source: "custom", CustomPrefix: "https://mirror.example/"}}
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
