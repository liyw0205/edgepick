package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

type Settings struct {
	Channel      string `json:"channel"`
	Source       string `json:"source"`
	CustomPrefix string `json:"customPrefix"`
}

type SourceOption struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Prefix string `json:"prefix"`
}

var sources = []SourceOption{
	{ID: "direct", Name: "GitHub 直连"},
	{ID: "gh-proxy", Name: "gh-proxy.com", Prefix: "https://gh-proxy.com/"},
	{ID: "ghfast", Name: "ghfast.top", Prefix: "https://ghfast.top/"},
	{ID: "ghproxy-net", Name: "ghproxy.net", Prefix: "https://ghproxy.net/"},
	{ID: "ghproxy-icu", Name: "ghproxy.icu", Prefix: "https://ghproxy.icu/"},
	{ID: "ghproxy-imciel", Name: "ghproxy.imciel.com", Prefix: "https://ghproxy.imciel.com/"},
	{ID: "custom", Name: "自定义加速源"},
}

func AvailableSources() []SourceOption { return append([]SourceOption{}, sources...) }

func (settings Settings) Resolve() (SourceOption, error) {
	if settings.Channel != "" && settings.Channel != "auto" && settings.Channel != "stable" && settings.Channel != "prerelease" {
		return SourceOption{}, errors.New("invalid update channel")
	}
	if settings.Source == "" {
		settings.Source = "direct"
	}
	for _, option := range sources {
		if option.ID != settings.Source {
			continue
		}
		if option.ID == "custom" {
			prefix := strings.TrimSpace(settings.CustomPrefix)
			u, err := url.Parse(strings.ReplaceAll(prefix, "{url}", "https://github.com/"+Repository))
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(prefix) > 2048 || strings.Count(prefix, "{url}") > 1 {
				return SourceOption{}, errors.New("custom update source must be HTTPS and contain at most one {url}")
			}
			if !strings.Contains(prefix, "{url}") {
				prefix = strings.TrimRight(prefix, "/") + "/"
			}
			option.Prefix = prefix
		}
		return option, nil
	}
	return SourceOption{}, errors.New("unknown update source")
}

func (s Source) configured(settings Settings, current string) (Source, error) {
	if _, err := settings.Resolve(); err != nil {
		return s, err
	}
	if settings.Channel == "" || settings.Channel == "auto" {
		settings.Channel = "stable"
		if semver.Prerelease(current) != "" {
			settings.Channel = "prerelease"
		}
	}
	s.Settings = settings
	return s, nil
}

func (o SourceOption) rewrite(raw string) string {
	if o.Prefix == "" {
		return raw
	}
	if strings.Contains(o.Prefix, "{url}") {
		return strings.Replace(o.Prefix, "{url}", raw, 1)
	}
	return o.Prefix + raw
}

type SourceTest struct {
	ID         string `json:"id"`
	OK         bool   `json:"ok"`
	LatencyMs  int64  `json:"latencyMs"`
	MetadataOK bool   `json:"metadataOK"`
	Error      string `json:"error,omitempty"`
}

func (s Source) Test(ctx context.Context, settings Settings) SourceTest {
	result := SourceTest{ID: settings.Source}
	if result.ID == "" {
		result.ID = "direct"
	}
	if _, err := settings.Resolve(); err != nil {
		result.Error = err.Error()
		return result
	}
	s.Settings = settings
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	metadata := make(chan bool, 1)
	go func() {
		probeCtx, done := context.WithTimeout(ctx, 8*time.Second)
		defer done()
		base := s.APIBase
		if base == "" {
			base = "https://api.github.com/repos/" + Repository
		}
		resp, err := s.request(probeCtx, base+"/releases?per_page=1")
		if err != nil {
			metadata <- false
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
		var releases []Release
		metadata <- (err == nil && len(body) <= 2<<20 && decodeReleases(body, &releases) == nil && len(releases) > 0)
	}()
	probeURL := s.ProbeURL
	if probeURL == "" {
		probeURL = "https://github.com/" + Repository + "/releases/download/v0.1.0-rc.5/SHA256SUMS"
	}
	start := time.Now()
	resp, err := s.request(ctx, probeURL)
	if err == nil {
		var body []byte
		body, err = io.ReadAll(io.LimitReader(resp.Body, 64<<10+1))
		resp.Body.Close()
		if err == nil && len(body) > 64<<10 {
			err = errors.New("checksum response exceeds limit")
		}
		if err == nil {
			_, err = checksum(body, "edgepick-linux-amd64.zip")
		}
	}
	result.LatencyMs = time.Since(start).Milliseconds()
	result.OK = err == nil
	if err != nil {
		result.Error = fmt.Sprintf("download check failed: %s", err)
	}
	result.MetadataOK = <-metadata
	return result
}

func metadataContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, 20*time.Second)
}

func (s Source) metadata(ctx context.Context, raw string, dest any) error {
	for attempt := 0; attempt < 2; attempt++ {
		probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		resp, err := s.request(probeCtx, raw)
		if err == nil {
			var body []byte
			body, err = io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
			resp.Body.Close()
			if err == nil && len(body) > 2<<20 {
				err = errors.New("release metadata exceeds limit")
			}
			if err == nil {
				err = json.Unmarshal(body, dest)
				if err != nil {
					err = errors.New("invalid release metadata")
				}
			}
		}
		cancel()
		if err == nil {
			return nil
		}
		if attempt == 1 || s.Settings.Source == "" || s.Settings.Source == "direct" || ctx.Err() != nil {
			return err
		}
		s.Settings.Source = "direct"
	}
	return errors.New("cannot fetch release metadata")
}
