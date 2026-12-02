package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"golang.org/x/mod/semver"
)

type ChannelSettings struct {
	Channel string `json:"channel"`
}

func (settings ChannelSettings) Validate() error {
	if settings.Channel != "" && settings.Channel != "auto" && settings.Channel != "stable" && settings.Channel != "prerelease" {
		return errors.New("invalid update channel")
	}
	return nil
}

type Settings struct {
	Channel string `json:"channel"`
	Source  string `json:"source"`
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
}

func AvailableSources() []SourceOption { return append([]SourceOption{}, sources...) }

func (settings Settings) Resolve() (SourceOption, error) {
	if err := (ChannelSettings{Channel: settings.Channel}).Validate(); err != nil {
		return SourceOption{}, err
	}
	if settings.Source == "" {
		settings.Source = "direct"
	}
	for _, option := range sources {
		if option.ID != settings.Source {
			continue
		}
		return option, nil
	}
	return SourceOption{}, errors.New("unknown update source")
}

func (s Source) configured(settings Settings, current string) (Source, error) {
	if err := (ChannelSettings{Channel: settings.Channel}).Validate(); err != nil {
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
	return o.Prefix + raw
}

const MaxSourceLatency = 10 * time.Second

type SourceTest struct {
	ID        string `json:"id"`
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	TimedOut  bool   `json:"timedOut,omitempty"`
	Error     string `json:"error,omitempty"`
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
	ctx, cancel := context.WithTimeout(ctx, MaxSourceLatency)
	defer cancel()
	probeURL := s.ProbeURL
	if probeURL == "" {
		probeURL = "https://github.com/" + Repository + "/releases/download/v0.1.0-rc.5/SHA256SUMS"
	}
	start := time.Now()
	resp, err := s.requestMethod(ctx, http.MethodHead, probeURL)
	if resp != nil {
		resp.Body.Close()
	}
	result.LatencyMs = min(time.Since(start).Milliseconds(), MaxSourceLatency.Milliseconds())
	result.OK = err == nil
	result.TimedOut = errors.Is(err, context.DeadlineExceeded)
	if err != nil {
		result.Error = fmt.Sprintf("latency probe failed: %s", err)
	}
	return result
}

func metadataContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, 20*time.Second)
}

func (s Source) metadata(ctx context.Context, raw string, dest any) error {
	s.Settings.Source = "direct"
	resp, err := s.request(ctx, raw)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	if err != nil {
		return err
	}
	if len(body) > 2<<20 {
		return errors.New("release metadata exceeds limit")
	}
	if json.Unmarshal(body, dest) != nil {
		return errors.New("invalid release metadata")
	}
	return nil
}
