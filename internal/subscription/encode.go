package subscription

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

type Node struct {
	Name          string   `json:"name"`
	Address       string   `json:"address"`
	Port          int      `json:"port"`
	UUID          string   `json:"uuid"`
	TLS           bool     `json:"tls"`
	ServerName    string   `json:"serverName"`
	Host          string   `json:"host"`
	Path          string   `json:"path"`
	Source        string   `json:"source,omitempty"`
	Region        string   `json:"region,omitempty"`
	Latency       float64  `json:"latencyMs"`
	SortMetric    string   `json:"sortMetric,omitempty"`
	SortValue     float64  `json:"sortValueMs,omitempty"`
	DownloadMiBps *float64 `json:"downloadMiBps,omitempty"`
}

func Format(value string) (string, error) {
	switch strings.ToLower(value) {
	case "v2ray", "v2":
		return "v2ray", nil
	case "clash", "mihomo", "clashmeta":
		return "clash", nil
	case "singbox", "sing-box":
		return "singbox", nil
	case "vless", "uri":
		return "vless", nil
	}
	return "", errors.New("unsupported subscription format")
}

func SelectFormat(path, explicit, ua string) (string, error) {
	ua = strings.ToLower(ua)
	if strings.Contains(ua, "clash/") && !strings.Contains(ua, "meta") && !strings.Contains(ua, "mihomo") {
		return "", errors.New("VLESS requires Clash Meta / Mihomo")
	}
	if path != "/sub" {
		fixed, err := Format(strings.TrimPrefix(path, "/"))
		if err != nil {
			return "", err
		}
		if explicit != "" {
			f, e := Format(explicit)
			if e != nil || f != fixed {
				return "", errors.New("format conflicts with subscription path")
			}
		}
		return fixed, nil
	}
	if explicit != "" {
		return Format(explicit)
	}
	for _, match := range []string{"mihomo", "clash.meta", "clash-meta", "clash meta", "clash-verge", "clash verge", "flclash"} {
		if strings.Contains(ua, match) {
			return "clash", nil
		}
	}
	if strings.Contains(ua, "sing-box") || strings.Contains(ua, "singbox") {
		return "singbox", nil
	}
	return "v2ray", nil
}

func URI(n Node) string {
	u := url.URL{Scheme: "vless", User: url.User(n.UUID), Host: net.JoinHostPort(n.Address, strconv.Itoa(n.Port)), Fragment: n.Name}
	q := url.Values{"encryption": {"none"}, "type": {"ws"}, "host": {n.Host}, "path": {n.Path}, "security": {"none"}}
	if n.TLS {
		q.Set("security", "tls")
		q.Set("sni", n.ServerName)
		q.Set("alpn", "http/1.1")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func Encode(nodes []Node, format string) ([]byte, string, error) {
	if len(nodes) == 0 {
		return nil, "", errors.New("no eligible nodes")
	}
	switch format {
	case "vless", "v2ray":
		var b strings.Builder
		for _, n := range nodes {
			b.WriteString(URI(n))
			b.WriteByte('\n')
		}
		data := []byte(b.String())
		if format == "v2ray" {
			data = []byte(base64.StdEncoding.EncodeToString(data))
		}
		return data, "text/plain; charset=utf-8", nil
	case "clash":
		proxies := []any{}
		names := []string{}
		for _, n := range nodes {
			proxy := map[string]any{"name": n.Name, "type": "vless", "server": n.Address, "port": n.Port, "uuid": n.UUID, "tls": n.TLS, "udp": true, "network": "ws", "ws-opts": map[string]any{"path": n.Path, "headers": map[string]string{"Host": n.Host}}}
			if n.TLS {
				proxy["servername"] = n.ServerName
				proxy["alpn"] = []string{"http/1.1"}
				proxy["skip-cert-verify"] = false
			}
			proxies = append(proxies, proxy)
			names = append(names, n.Name)
		}
		config := map[string]any{"mixed-port": 7890, "allow-lan": false, "mode": "rule", "log-level": "warning", "proxies": proxies, "proxy-groups": []any{
			map[string]any{"name": "EdgePick", "type": "select", "proxies": append([]string{"Auto"}, names...)},
			map[string]any{"name": "Auto", "type": "url-test", "proxies": names, "url": "https://www.gstatic.com/generate_204", "interval": 300},
		}, "rules": []string{"MATCH,EdgePick"}}
		data, err := yaml.Marshal(config)
		return data, "application/yaml; charset=utf-8", err
	case "singbox":
		outbounds := []any{}
		names := []string{}
		for _, n := range nodes {
			out := map[string]any{"type": "vless", "tag": n.Name, "server": n.Address, "server_port": n.Port, "uuid": n.UUID, "transport": map[string]any{"type": "ws", "path": n.Path, "headers": map[string]string{"Host": n.Host}}}
			if n.TLS {
				out["tls"] = map[string]any{"enabled": true, "server_name": n.ServerName, "insecure": false, "alpn": []string{"http/1.1"}}
			}
			outbounds = append(outbounds, out)
			names = append(names, n.Name)
		}
		outbounds = append([]any{map[string]any{"type": "selector", "tag": "EdgePick", "outbounds": append([]string{"Auto"}, names...), "default": "Auto"}, map[string]any{"type": "urltest", "tag": "Auto", "outbounds": names, "url": "https://www.gstatic.com/generate_204", "interval": "5m"}}, outbounds...)
		outbounds = append(outbounds, map[string]any{"type": "direct", "tag": "direct"})
		config := map[string]any{"log": map[string]any{"level": "warn"}, "inbounds": []any{map[string]any{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 2080}}, "outbounds": outbounds, "route": map[string]any{"final": "EdgePick", "auto_detect_interface": true}}
		data, err := json.MarshalIndent(config, "", "  ")
		return data, "application/json; charset=utf-8", err
	}
	return nil, "", fmt.Errorf("unsupported format: %s", format)
}
