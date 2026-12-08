package subscription

type Client struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Platforms      []string `json:"platforms"`
	Format         string   `json:"format"`
	Scheme         string   `json:"scheme"`
	SourceURL      string   `json:"sourceUrl"`
	ImportVerified bool     `json:"importVerified"`
}

// Deep links are documented import requests; installed-client success is not inferred.
var Clients = []Client{
	{ID: "v2rayng", Name: "v2rayNG", Platforms: []string{"Android"}, Format: "v2ray", Scheme: "v2rayng://install-sub?url={url}#{name}", SourceURL: "https://github.com/2dust/v2rayNG"},
	{ID: "flclash", Name: "FlClash", Platforms: []string{"Android", "Windows", "Linux", "macOS"}, Format: "clash", Scheme: "flclash://install-config?url={url}", SourceURL: "https://github.com/chen08209/FlClash"},
	{ID: "clash-meta-android", Name: "Clash Meta for Android", Platforms: []string{"Android"}, Format: "clash", Scheme: "clashmeta://install-config?url={url}&name={name}", SourceURL: "https://github.com/MetaCubeX/ClashMetaForAndroid"},
	{ID: "nekobox-android", Name: "NekoBox for Android", Platforms: []string{"Android"}, Format: "v2ray", Scheme: "sn://subscription?url={url}&name={name}", SourceURL: "https://github.com/Matsuridayo/NekoBoxForAndroid"},
	{ID: "singbox", Name: "sing-box", Platforms: []string{"Android", "iOS", "macOS"}, Format: "singbox", Scheme: "sing-box://import-remote-profile?url={url}#{name}", SourceURL: "https://sing-box.sagernet.org/clients/general/"},
	{ID: "mihomo", Name: "Clash Meta / Mihomo", Platforms: []string{"Android", "Windows", "Linux", "macOS"}, Format: "clash", SourceURL: "https://wiki.metacubex.one/"},
	{ID: "v2rayn", Name: "v2rayN", Platforms: []string{"Windows", "Linux", "macOS"}, Format: "v2ray", SourceURL: "https://github.com/2dust/v2rayN"},
	{ID: "shadowrocket", Name: "Shadowrocket", Platforms: []string{"iOS"}, Format: "v2ray", SourceURL: "https://apps.apple.com/app/shadowrocket/id932747118"},
	{ID: "hiddify", Name: "Hiddify", Platforms: []string{"Android", "iOS", "Windows", "Linux", "macOS"}, Format: "v2ray", SourceURL: "https://github.com/hiddify/hiddify-app"},
}
