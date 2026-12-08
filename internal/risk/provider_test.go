package risk

import (
	"strings"
	"testing"
)

func TestProviderScoreAndIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, body   string
		bad, unknown bool
	}{
		{"zero", `{"ip":"203.0.113.7","fraudScore":0,"isResidential":false}`, false, false},
		{"missing", `{"ip":"203.0.113.7"}`, false, true},
		{"ipv6", `{"ip":"2001:db8::1","fraudScore":0}`, false, true},
		{"invalid score", `{"ip":"203.0.113.7","fraudScore":101}`, true, false},
		{"negative score", `{"ip":"203.0.113.7","fraudScore":-1}`, true, false},
		{"string score", `{"ip":"203.0.113.7","fraudScore":"0"}`, true, false},
		{"private IP", `{"ip":"127.0.0.1","fraudScore":0}`, true, false},
		{"missing IP", `{"fraudScore":0}`, true, false},
		{"html", `<html>blocked</html>`, true, false},
		{"oversize", strings.Repeat(" ", maxBody+1), true, false},
		{"trailing", `{"ip":"203.0.113.7"}{}`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info, err := parseInfo(strings.NewReader(tc.body))
			if (err != nil) != tc.bad {
				t.Fatalf("%+v %v", info, err)
			}
			if err == nil && (info.Score == nil) != tc.unknown {
				t.Fatalf("unknown score represented as zero: %+v", info)
			}
		})
	}
}
