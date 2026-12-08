package subscription

import (
	"net/url"
	"strings"
	"testing"
)

func TestV2RayNGSubscriptionImport(t *testing.T) {
	var client Client
	for _, item := range Clients {
		if item.ID == "v2rayng" {
			client = item
			break
		}
	}
	if client.Format != "v2ray" || client.Scheme != "v2rayng://install-sub?url={url}#{name}" || client.ImportVerified {
		t.Fatalf("subscription import contract: %+v", client)
	}
	name := "EdgePick official #1"
	for _, origin := range []string{"http://panel.example:19199", "https://panel.example"} {
		link := origin + "/v2ray?token=" + strings.Repeat("a", 64) + "&format=v2ray"
		value := strings.NewReplacer("{url}", url.QueryEscape(link), "{name}", url.PathEscape(name)).Replace(client.Scheme)
		u, err := url.Parse(value)
		if err != nil || u.Scheme != "v2rayng" || u.Host != "install-sub" || u.Query().Get("url") != link || u.Fragment != name {
			t.Fatalf("import URI lost URL or name: %s %v", value, err)
		}
	}
}
