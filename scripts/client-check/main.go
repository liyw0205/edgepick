package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/liyw0205/edgepick/internal/subscription"
)

func main() {
	mihomo := flag.String("mihomo", "", "Mihomo binary")
	singbox := flag.String("singbox", "", "sing-box binary")
	traffic := flag.Bool("traffic", false, "verify local HTTP/HTTPS traffic through mature VLESS+WS cores")
	flag.Parse()
	if err := run(*mihomo, *singbox); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *traffic {
		if err := runTraffic(*mihomo, *singbox); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
func run(mihomo, singbox string) error {
	if mihomo == "" && singbox == "" {
		return fmt.Errorf("provide at least one client binary")
	}
	root, err := os.MkdirTemp("", "edgepick-client-schema-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	nodes := []subscription.Node{
		{Name: "EdgePick#\u4e2d\u56fd\u9999\u6e2f#official#192.0.2.1#12.34ms", Address: "192.0.2.1", Port: 443, UUID: "12345678-1234-4234-8234-123456789abc", TLS: true, ServerName: "example.com", Host: "example.com", Path: "/ws?ed=2560&value=%22hello%22"},
		{Name: "EdgePick#\u65e5\u672c\u4e1c\u4eac#relay#2001:db8::1#20.00ms", Address: "2001:db8::1", Port: 8080, UUID: "12345678-1234-4234-8234-123456789abc", Host: "example.com", Path: "/path"},
	}
	for _, client := range []struct {
		format, binary, name string
		args                 []string
	}{{"clash", mihomo, "mihomo.yaml", []string{"-t", "-d", root, "-f"}}, {"singbox", singbox, "singbox.json", []string{"check", "-c"}}} {
		if client.binary == "" {
			continue
		}
		binary, err := filepath.Abs(client.binary)
		if err != nil {
			return err
		}
		data, _, err := subscription.Encode(nodes, client.format)
		if err != nil {
			return err
		}
		if client.format == "singbox" && runtime.GOOS == "android" {
			// Mixed-proxy fixtures do not need the interface monitor required by TUN.
			var value map[string]any
			if err = json.Unmarshal(data, &value); err != nil {
				return err
			}
			value["route"].(map[string]any)["auto_detect_interface"] = false
			data, err = json.Marshal(value)
			if err != nil {
				return err
			}
			fmt.Println("singbox schema fixture: auto_detect_interface=false for the Android process sandbox")
		}
		config := filepath.Join(root, client.name)
		if err = os.WriteFile(config, data, 0600); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		cmd := exec.CommandContext(ctx, binary, append(client.args, config)...)
		output, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			return fmt.Errorf("%s schema failed: %w\n%s", client.format, err, output)
		}
		fmt.Printf("%s schema passed\n%s", client.format, output)
	}
	return nil
}
