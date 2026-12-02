package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/liyw0205/edgepick/internal/subscription"
)

func main() {
	mihomo := flag.String("mihomo", "", "Mihomo binary")
	singbox := flag.String("singbox", "", "sing-box binary")
	flag.Parse()
	if err := run(*mihomo, *singbox); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(mihomo, singbox string) error {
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
		config := filepath.Join(root, client.name)
		if err = os.WriteFile(config, data, 0600); err != nil {
			return err
		}
		cmd := exec.Command(binary, append(client.args, config)...)
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s schema failed: %w\n%s", client.format, err, output)
		}
		fmt.Printf("%s schema passed\n%s", client.format, output)
	}
	return nil
}
