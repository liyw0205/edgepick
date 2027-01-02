package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/liyw0205/edgepick/internal/region"
	"github.com/liyw0205/edgepick/internal/store"
	"github.com/liyw0205/edgepick/internal/updater"
)

type Server struct {
	Bind string `json:"bind"`
	Port int    `json:"port"`
	// Older deployments may use this origin to authenticate behind a reverse proxy.
	PublicBaseURL string `json:"publicBaseUrl,omitempty"`
}
type Edgetunnel struct {
	Host       string `json:"host"`
	UUID       string `json:"uuid,omitempty"`
	WSPath     string `json:"wsPath"`
	ServerName string `json:"serverName"`
}

// ConnectionTarget is an explicitly configured Edgetunnel endpoint. UUID is a secret.
type ConnectionTarget struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Edgetunnel
}

// NetworkProfile stores only a user-entered label and a non-sensitive fingerprint.
// It deliberately contains no SSID or platform-discovered network information.
type NetworkProfile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
}
type Optimization struct {
	ActiveProfile string `json:"activeProfile"`
	// NetworkID is a manually selected profile for isolating candidate history.
	// It does not detect or verify the device's current network.
	NetworkID               string          `json:"networkId,omitempty"`
	Workers                 int             `json:"workers"`
	Samples                 int             `json:"samples"`
	ConnectTimeoutMs        int             `json:"connectTimeoutMs"`
	ProbeTimeoutMs          int             `json:"probeTimeoutMs"`
	TopN                    int             `json:"topN"`
	PerRegionLimit          int             `json:"perRegionLimit"`
	MaxLossPercent          float64         `json:"maxLossPercent"`
	SortMetric              string          `json:"sortMetric"`
	VerifyWSBeforePublish   bool            `json:"verifyWsBeforePublish"`
	CandidateLimitPerFamily int             `json:"candidateLimitPerFamily"`
	SourceCandidateLimit    int             `json:"sourceCandidateLimit"`
	SourceCacheMaxAgeHours  int             `json:"sourceCacheMaxAgeHours"`
	Download                DownloadOptions `json:"download"`
}
type Profile struct {
	Family               string   `json:"family"`
	HTTPPorts            []int    `json:"httpPorts"`
	HTTPSPorts           []int    `json:"httpsPorts"`
	SourceIDs            []string `json:"sourceIds"`
	RespectDeclaredPorts bool     `json:"respectDeclaredPorts"`
	IncludeRegions       []string `json:"includeRegions,omitempty"`
	ExcludeRegions       []string `json:"excludeRegions,omitempty"`
	MaxLatencyMs         float64  `json:"maxLatencyMs,omitempty"`
}
type Source struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	URL     string `json:"url"`
	Content string `json:"content,omitempty"`
	Enabled bool   `json:"enabled"`
}
type Config struct {
	SchemaVersion int                     `json:"schemaVersion"`
	Revision      int64                   `json:"revision"`
	Server        Server                  `json:"server"`
	Edgetunnel    Edgetunnel              `json:"edgetunnel"`
	Optimization  Optimization            `json:"optimization"`
	Profiles      map[string]Profile      `json:"profiles"`
	Sources       []Source                `json:"sources"`
	Update        updater.ChannelSettings `json:"update"`
	Retention     RetentionOptions        `json:"retention"`
	Health        HealthOptions           `json:"health"`
	Targets       []ConnectionTarget      `json:"targets,omitempty"`
	Networks      []NetworkProfile        `json:"networks,omitempty"`
}

func Default() Config {
	return Config{
		SchemaVersion: 2, Revision: 1, Server: Server{Bind: "127.0.0.1", Port: 19199},
		Edgetunnel:   Edgetunnel{WSPath: "/"},
		Update:       updater.ChannelSettings{Channel: "auto"},
		Optimization: Optimization{ActiveProfile: "official", Workers: 64, Samples: 3, ConnectTimeoutMs: 2000, ProbeTimeoutMs: 5000, TopN: 100, PerRegionLimit: 10, SortMetric: "tcpMeanMs", VerifyWSBeforePublish: false, CandidateLimitPerFamily: 8192, SourceCandidateLimit: 5000, Download: DownloadOptions{Enabled: true}},
		Profiles: map[string]Profile{
			"official": {Family: "ipv4", HTTPPorts: []int{}, HTTPSPorts: []int{443, 8443}, SourceIDs: []string{"official-v4", "official-v6"}, RespectDeclaredPorts: true},
			"relay":    {Family: "ipv4", HTTPPorts: []int{}, HTTPSPorts: []int{443, 8443}, SourceIDs: []string{"builtin-relay"}, RespectDeclaredPorts: true},
		},
		Sources: []Source{
			{ID: "official-v4", Name: "Cloudflare IPv4", Kind: "official", URL: "https://www.cloudflare.com/ips-v4", Enabled: true},
			{ID: "official-v6", Name: "Cloudflare IPv6", Kind: "official", URL: "https://www.cloudflare.com/ips-v6", Enabled: true},
			{ID: "builtin-relay", Name: "内置中转源", Kind: "relay-json", URL: "https://zip.cm.edu.kg/all.json", Enabled: true},
		},
	}
}

func Load(s *store.Store) (Config, error) {
	c := Default()
	err := s.ReadJSON("config.json", &c)
	if errors.Is(err, os.ErrNotExist) {
		err = s.WriteJSON("config.json", c)
	}
	if err != nil {
		return c, err
	}
	c = NormalizeConfigTargets(c)
	if c.SchemaVersion == 1 {
		if c.Optimization.TopN == 50 {
			c.Optimization.TopN = 100
		}
		if c.Optimization.SortMetric == "tcpMeanMs" {
			// Preserve the migration shape recognized by pre-rc.11 update helpers.
			c.Optimization.SortMetric = "proxyMeanMs"
		}
		c.SchemaVersion = 2
		if err = c.Validate(); err != nil {
			return c, err
		}
		if err = s.WriteJSON("config.json", c); err != nil {
			return c, err
		}
	}
	// Normalize the retired metric in memory; older update helpers require unchanged persisted settings.
	if c.Optimization.SortMetric == "proxyMeanMs" {
		c.Optimization.SortMetric = "tcpMeanMs"
	}
	return c, c.Validate()
}

func (c Config) Clone() Config {
	data, _ := json.Marshal(c)
	var out Config
	_ = json.Unmarshal(data, &out)
	return out
}

func (s Server) Address() string { return net.JoinHostPort(s.Bind, strconv.Itoa(s.Port)) }

func (c Config) Validate() error {
	if err := ValidateConfigTargets(c); err != nil {
		return err
	}
	if err := c.Retention.Validate(); err != nil {
		return err
	}
	if err := c.Health.Validate(); err != nil {
		return err
	}
	if err := c.Update.Validate(); err != nil {
		return err
	}
	if c.SchemaVersion != 2 {
		return errors.New("unsupported configuration schema")
	}
	if c.Revision < 1 {
		return errors.New("invalid config revision")
	}
	if net.ParseIP(c.Server.Bind) == nil || c.Server.Port < 1 || c.Server.Port > 65535 {
		return errors.New("invalid bind IP or port")
	}
	if c.Server.PublicBaseURL != "" {
		u, err := url.Parse(c.Server.PublicBaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return errors.New("publicBaseUrl must be an HTTP(S) origin")
		}
	}
	o := c.Optimization
	if err := o.Download.Validate(); err != nil {
		return err
	}
	if o.SourceCandidateLimit < 1 || o.SourceCandidateLimit > 1000000 {
		return errors.New("来源候选上限必须为 1 至 1000000 的整数")
	}
	if o.Workers < 1 || o.Workers > 512 || o.Samples < 1 || o.Samples > 10 || o.TopN < 1 || o.TopN > 1000 || o.CandidateLimitPerFamily < 1 || o.CandidateLimitPerFamily > 65536 {
		return errors.New("workers/samples/topN/candidate limit out of range")
	}
	if o.PerRegionLimit < 0 || o.PerRegionLimit > 1000 {
		return errors.New("perRegionLimit must be between 0 and 1000")
	}
	if o.SourceCacheMaxAgeHours < 0 || o.SourceCacheMaxAgeHours > 87600 {
		return errors.New("sourceCacheMaxAgeHours must be between 0 and 87600")
	}
	if o.ConnectTimeoutMs < 100 || o.ConnectTimeoutMs > 60000 || o.ProbeTimeoutMs < o.ConnectTimeoutMs || o.ProbeTimeoutMs > 120000 || o.MaxLossPercent < 0 || o.MaxLossPercent > 99 {
		return errors.New("invalid timeout or loss threshold")
	}
	if o.SortMetric != "proxyMeanMs" && o.SortMetric != "tcpMeanMs" && o.SortMetric != "ttfbMeanMs" && o.SortMetric != "totalMeanMs" {
		return errors.New("invalid sort metric")
	}
	if _, ok := c.Profiles[o.ActiveProfile]; !ok {
		return errors.New("active profile does not exist")
	}
	if o.NetworkID != "" {
		found := false
		for _, n := range c.Networks {
			if n.ID == o.NetworkID {
				found = true
				break
			}
		}
		if !found {
			return errors.New("optimization network profile does not exist")
		}
	}
	for _, name := range []string{"official", "relay"} {
		if _, ok := c.Profiles[name]; !ok {
			return fmt.Errorf("missing profile: %s", name)
		}
	}
	ids := map[string]bool{}
	if len(c.Sources) > 32 {
		return errors.New("source limit reached")
	}
	contentSize := 0
	for _, s := range c.Sources {
		if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`).MatchString(s.ID) || ids[s.ID] {
			return errors.New("invalid or duplicate source id")
		}
		ids[s.ID] = true
		if s.Kind != "official" && s.Kind != "relay-json" && s.Kind != "text" && s.Kind != "csv" {
			return errors.New("invalid source adapter")
		}
		if len(s.Name) > 128 || len(s.Content) > 16<<20 {
			return errors.New("source input exceeds limit")
		}
		contentSize += len(s.Content)
		if contentSize > 16<<20 {
			return errors.New("combined inline sources exceed 16 MiB")
		}
		if s.URL != "" {
			u, err := url.Parse(s.URL)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
				return errors.New("source URL must be HTTPS without credentials")
			}
		} else if s.Kind == "official" || s.Content == "" {
			return errors.New("source URL or content required")
		}
		if s.Kind == "official" && s.URL != "https://www.cloudflare.com/ips-v4" && s.URL != "https://www.cloudflare.com/ips-v6" {
			return errors.New("official sources must use the Cloudflare authoritative IP lists")
		}
	}
	for name, p := range c.Profiles {
		if name != "official" && name != "relay" {
			return errors.New("unknown profile")
		}
		if p.Family != "ipv4" && p.Family != "ipv6" && p.Family != "dual" {
			return errors.New("invalid address family")
		}
		if math.IsNaN(p.MaxLatencyMs) || math.IsInf(p.MaxLatencyMs, 0) || p.MaxLatencyMs < 0 || p.MaxLatencyMs > 120000 {
			return errors.New("maxLatencyMs must be between 0 and 120000")
		}
		if len(p.IncludeRegions) > 256 || len(p.ExcludeRegions) > 256 {
			return errors.New("region selection exceeds 256 entries")
		}
		included := map[string]bool{}
		for _, value := range p.IncludeRegions {
			name, ok := region.Resolve(value)
			if !ok {
				return fmt.Errorf("unknown included region: %s", value)
			}
			included[name] = true
		}
		for _, value := range p.ExcludeRegions {
			name, ok := region.Resolve(value)
			if !ok || included[name] {
				return fmt.Errorf("unknown or conflicting excluded region: %s", value)
			}
		}
		ports := map[int]bool{}
		for _, n := range append(append([]int{}, p.HTTPPorts...), p.HTTPSPorts...) {
			if n < 1 || n > 65535 || ports[n] {
				return errors.New("invalid, duplicate or ambiguous port")
			}
			ports[n] = true
		}
		if len(ports) < 1 || len(ports) > 32 {
			return errors.New("select between 1 and 32 ports")
		}
		for _, id := range p.SourceIDs {
			if !ids[id] {
				return fmt.Errorf("unknown source: %s", id)
			}
		}
	}
	if c.Edgetunnel.Host != "" && !ValidHost(c.Edgetunnel.Host) {
		return errors.New("HOST must be a bare valid hostname")
	}
	if c.Edgetunnel.ServerName != "" && !ValidHost(c.Edgetunnel.ServerName) {
		return errors.New("invalid TLS server name")
	}
	if c.Edgetunnel.UUID != "" && !regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`).MatchString(c.Edgetunnel.UUID) {
		return errors.New("invalid UUID")
	}
	if !strings.HasPrefix(c.Edgetunnel.WSPath, "/") || strings.ContainsAny(c.Edgetunnel.WSPath, "\r\n\x00#") || strings.IndexFunc(c.Edgetunnel.WSPath, func(r rune) bool { return r < 32 || r == 127 }) >= 0 || len(c.Edgetunnel.WSPath) > 4096 {
		return errors.New("WS path must start with / and contain no controls or fragment")
	}
	return nil
}

func ValidHost(host string) bool {
	if len(host) > 253 || !strings.Contains(host, ".") {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) < 1 || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") || !regexp.MustCompile(`^[a-zA-Z0-9-]+$`).MatchString(label) {
			return false
		}
	}
	return true
}
