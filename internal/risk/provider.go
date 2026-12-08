package risk

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/netip"
	"strings"
)

const providerURL = "https://my.ippure.com/v1/info"
const maxBody = 64 << 10

type Info struct {
	IP            netip.Addr `json:"ip"`
	Score         *float64   `json:"fraudScore,omitempty"`
	ASN           int        `json:"asn,omitempty"`
	Organization  string     `json:"asOrganization,omitempty"`
	Residential   *bool      `json:"isResidential,omitempty"`
	Broadcast     *bool      `json:"isBroadcast,omitempty"`
	Country       string     `json:"country,omitempty"`
	City          string     `json:"city,omitempty"`
	UnknownReason string     `json:"unknownReason,omitempty"`
}

func parseInfo(r io.Reader) (Info, error) {
	var out Info
	data, err := io.ReadAll(io.LimitReader(r, maxBody+1))
	if err != nil || len(data) > maxBody {
		return out, errors.New("provider_body_limit")
	}
	if err = json.Unmarshal(data, &out); err != nil || !out.IP.IsValid() || out.IP.Zone() != "" || !out.IP.IsGlobalUnicast() || out.IP.IsPrivate() {
		return Info{}, errors.New("provider_invalid_response")
	}
	out.IP = out.IP.Unmap()
	out.UnknownReason = ""
	for _, value := range []string{out.Organization, out.Country, out.City} {
		if len(value) > 256 || strings.ContainsAny(value, "\r\n\x00") {
			return Info{}, errors.New("provider_invalid_response")
		}
	}
	if out.Score != nil && (math.IsNaN(*out.Score) || math.IsInf(*out.Score, 0) || *out.Score < 0 || *out.Score > 100) {
		return Info{}, errors.New("provider_invalid_score")
	}
	if out.IP.Is6() {
		out.Score = nil
		out.UnknownReason = "ipv6_score_unavailable"
	} else if out.Score == nil {
		out.UnknownReason = "score_unavailable"
	}
	return out, nil
}
