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

func TestAndroidSubscriptionClients(t *testing.T) {
	expected := []Client{
		{ID: "v2rayng", Name: "v2rayNG", Format: "v2ray", Scheme: "v2rayng://install-sub?url={url}#{name}", SourceURL: "https://github.com/2dust/v2rayNG"},
		{ID: "flclash", Name: "FlClash", Format: "clash", Scheme: "flclash://install-config?url={url}", SourceURL: "https://github.com/chen08209/FlClash"},
		{ID: "clash-meta-android", Name: "Clash Meta for Android", Format: "clash", Scheme: "clashmeta://install-config?url={url}&name={name}", SourceURL: "https://github.com/MetaCubeX/ClashMetaForAndroid"},
		{ID: "nekobox-android", Name: "NekoBox for Android", Format: "v2ray", Scheme: "sn://subscription?url={url}&name={name}", SourceURL: "https://github.com/Matsuridayo/NekoBoxForAndroid"},
	}
	byID := make(map[string]Client)
	for _, client := range Clients {
		if _, exists := byID[client.ID]; exists || client.ID == "" {
			t.Fatalf("invalid or duplicate client ID: %q", client.ID)
		}
		if client.Format != "v2ray" && client.Format != "clash" && client.Format != "singbox" {
			t.Fatalf("unsupported subscription format: %+v", client)
		}
		byID[client.ID] = client
	}
	for _, want := range expected {
		t.Run(want.ID, func(t *testing.T) {
			client, exists := byID[want.ID]
			if !exists || client.Name != want.Name || client.Format != want.Format || client.Scheme != want.Scheme || client.SourceURL != want.SourceURL || client.ImportVerified {
				t.Fatalf("Android import contract: got %+v, want %+v", client, want)
			}
			if !strings.Contains("|"+strings.Join(client.Platforms, "|")+"|", "|Android|") {
				t.Fatalf("missing Android platform: %+v", client)
			}
			name := "EdgePick #1 & + / ? %"
			for _, origin := range []string{"http://panel.example:19199", "https://panel.example"} {
				link := origin + "/" + client.Format + "?token=" + strings.Repeat("a", 64) + "&format=" + client.Format + "&label=a%2Bb%26c%23d"
				value := strings.NewReplacer("{url}", url.QueryEscape(link), "{name}", url.QueryEscape(name)).Replace(client.Scheme)
				u, err := url.Parse(value)
				if err != nil || u.Query().Get("url") != link {
					t.Fatalf("import URI lost subscription URL: %s %v", value, err)
				}
				if want.ID == "clash-meta-android" || want.ID == "nekobox-android" {
					if u.Query().Get("name") != name {
						t.Fatalf("import URI lost subscription name: %s", value)
					}
				} else if _, exists := u.Query()["name"]; exists {
					t.Fatalf("unexpected name query parameter: %s", value)
				}
			}
		})
	}
}
