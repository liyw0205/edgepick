package updater

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestReleaseTransportPreservesTLSAndProxyConfiguration(t *testing.T) {
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"h2", "http/1.1"}}
	transport := http1Transport(base)
	if !transport.Protocols.HTTP1() || transport.Protocols.HTTP2() || transport.Protocols.UnencryptedHTTP2() || transport.ForceAttemptHTTP2 || transport.TLSNextProto != nil {
		t.Fatal("release transport allows HTTP/2")
	}
	if transport.Proxy == nil || transport.TLSClientConfig.InsecureSkipVerify || transport.TLSClientConfig.MinVersion != tls.VersionTLS12 || strings.Join(transport.TLSClientConfig.NextProtos, ",") != "http/1.1" {
		t.Fatal("release transport lost proxy, TLS verification, or ALPN configuration")
	}
	if strings.Join(base.TLSClientConfig.NextProtos, ",") != "h2,http/1.1" || !base.ForceAttemptHTTP2 || http.DefaultTransport.(*http.Transport).Protocols != nil {
		t.Fatal("release transport modified its caller or global configuration")
	}
	if !releaseTransport.Protocols.HTTP1() || releaseTransport.Protocols.HTTP2() {
		t.Fatal("default release transport is not HTTP/1.1-only")
	}
}

func TestReleaseWorksWhenPeerResetsHTTP2(t *testing.T) {
	archive := archiveFixture(t, []string{"bin/edgepick", "VERSION"})
	hash := sha256.Sum256(archive)
	for _, broken := range []string{"metadata", "checksums", "archive", "headers"} {
		t.Run(broken, func(t *testing.T) {
			var fixture *httptest.Server
			fixture = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reset := r.ProtoMajor == 2 && (broken == "metadata" && strings.HasPrefix(r.URL.Path, "/releases") ||
					broken == "checksums" && r.URL.Path == "/sums" || broken == "archive" && r.URL.Path == "/archive" ||
					broken == "headers" && r.Method == http.MethodHead)
				if reset {
					if r.Method != http.MethodHead {
						_, _ = w.Write([]byte("partial"))
						w.(http.Flusher).Flush()
					}
					panic(http.ErrAbortHandler)
				}
				switch r.URL.Path {
				case "/releases/tags/v0.2.0":
					_ = json.NewEncoder(w).Encode(Release{Tag: "v0.2.0", Assets: []Asset{
						{Name: "edgepick-linux-amd64.zip", URL: fixture.URL + "/archive", Size: int64(len(archive))},
						{Name: "SHA256SUMS", URL: fixture.URL + "/sums"},
					}})
				case "/sums":
					fmt.Fprintf(w, "%x  edgepick-linux-amd64.zip\n", hash)
				case "/archive":
					_, _ = w.Write(archive)
				default:
					http.NotFound(w, r)
				}
			}))
			fixture.EnableHTTP2 = true
			fixture.StartTLS()
			defer fixture.Close()
			client := fixture.Client()
			defer client.CloseIdleConnections()
			path := "/archive"
			method := http.MethodGet
			if broken == "metadata" {
				path = "/releases/tags/v0.2.0"
			} else if broken == "checksums" {
				path = "/sums"
			} else if broken == "headers" {
				method = http.MethodHead
			}
			request, _ := http.NewRequestWithContext(t.Context(), method, fixture.URL+path, nil)
			response, err := client.Do(request)
			if response != nil {
				if response.ProtoMajor != 2 {
					t.Fatal("fixture did not negotiate HTTP/2")
				}
				_, err = io.ReadAll(response.Body)
				response.Body.Close()
			}
			if err == nil || !strings.Contains(err.Error(), "INTERNAL_ERROR") {
				t.Fatalf("fixture did not reproduce stream reset: %v", err)
			}
			source := Source{Client: client, APIBase: fixture.URL, ProbeURL: fixture.URL + "/archive",
				AllowURL: func(raw string) bool { return strings.HasPrefix(raw, fixture.URL+"/") }}
			if broken == "headers" {
				if result := source.Test(t.Context(), Settings{}); !result.OK {
					t.Fatalf("header probe failed with HTTP/1.1-capable peer: %+v", result)
				}
				return
			}
			release, err := source.Fetch(t.Context(), "v0.2.0")
			if err != nil {
				t.Fatalf("metadata failed with HTTP/1.1-capable peer: %v", err)
			}
			binary, _, err := source.Stage(context.Background(), release, "linux-amd64", t.TempDir())
			if err != nil {
				t.Fatalf("verified download failed with HTTP/1.1-capable peer: %v", err)
			}
			if body, err := os.ReadFile(binary); err != nil || string(body) != "fixture" {
				t.Fatalf("wrong staged binary: %v", err)
			}
			if !client.Transport.(*http.Transport).ForceAttemptHTTP2 {
				t.Fatal("updater modified its caller's transport")
			}
		})
	}
}
