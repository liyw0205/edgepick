package config

import (
	"errors"
	"math"
	"net/url"
	"strconv"
	"strings"
)

const MaxDownloadCandidates = 2000

type DownloadOptions struct {
	Enabled             bool    `json:"enabled"`
	URL                 string  `json:"url"`
	BuiltinSizeMB       int     `json:"builtinSizeMB"`
	MaxCandidates       int     `json:"maxCandidates"`
	Workers             int     `json:"workers"`
	TimeoutMs           int     `json:"timeoutMs"`
	MaxMiB              int     `json:"maxMiB"`
	TotalMiB            int     `json:"totalMiB"`
	TotalTimeoutSeconds int     `json:"totalTimeoutSeconds"`
	MinMiBps            float64 `json:"minMiBps"`
}

// Zero limits in old configuration files receive bounded defaults.
func (o DownloadOptions) Effective() DownloadOptions {
	if o.BuiltinSizeMB == 0 {
		o.BuiltinSizeMB = 10
	}
	o.URL = strings.Trim(o.URL, " \t")
	if o.URL == "" {
		o.URL = BuiltinDownloadURL(o.BuiltinSizeMB)
	}
	if o.MaxCandidates == 0 {
		o.MaxCandidates = 20
	}
	if o.Workers == 0 {
		o.Workers = 1
	}
	if o.TimeoutMs == 0 {
		o.TimeoutMs = 3000
	}
	if o.MaxMiB == 0 {
		o.MaxMiB = 16
	}
	if o.TotalMiB == 0 {
		o.TotalMiB = 256
	}
	if o.TotalTimeoutSeconds == 0 {
		o.TotalTimeoutSeconds = 60
	}
	return o
}

func BuiltinDownloadURL(sizeMB int) string {
	return "https://speed.cloudflare.com/__down?bytes=" + strconv.FormatInt(int64(sizeMB)*1000000, 10)
}

func (o DownloadOptions) UsesBuiltin() bool { return strings.Trim(o.URL, " \t") == "" }

func (o DownloadOptions) Validate() error {
	o = o.Effective()
	switch o.BuiltinSizeMB {
	case 1, 5, 10, 20, 50, 100:
	default:
		return errors.New("built-in download size must be 1, 5, 10, 20, 50 or 100 MB")
	}
	u, err := url.Parse(o.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(o.URL) > 4096 || strings.ContainsAny(o.URL, "\r\n") {
		return errors.New("download URL must be HTTP(S) without user credentials or fragments")
	}
	if o.MaxCandidates < 1 || o.MaxCandidates > MaxDownloadCandidates || o.Workers < 1 || o.Workers > 32 || o.TimeoutMs < 100 || o.TimeoutMs > 10000 || o.MaxMiB < 1 || o.MaxMiB > 64 || o.TotalMiB < 1 || o.TotalMiB > 1024 || o.TotalTimeoutSeconds < 1 || o.TotalTimeoutSeconds > 300 {
		return errors.New("download resource limits out of range")
	}
	if math.IsNaN(o.MinMiBps) || math.IsInf(o.MinMiBps, 0) || o.MinMiBps < 0 || o.MinMiBps > 10000 {
		return errors.New("download minimum speed must be between 0 and 10000 MiB/s")
	}
	return nil
}

func (o DownloadOptions) Redacted() DownloadOptions {
	if u, err := url.Parse(o.URL); err == nil {
		u.RawQuery = ""
		u.ForceQuery = false
		u.Fragment = ""
		u.User = nil
		o.URL = u.String()
	} else {
		o.URL = ""
	}
	return o
}
