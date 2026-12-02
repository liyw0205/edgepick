package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/store"
)

func TestConfigOfflineWithOccupiedPort(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	dir := t.TempDir()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	c.Server.Bind = "127.0.0.1"
	c.Server.Port = listener.Addr().(*net.TCPAddr).Port
	c.Edgetunnel.UUID = "12345678-1234-4234-8234-123456789abc"
	if err := s.WriteJSON("config.json", c); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err := configCommand(dir, []string{"set", "server.port", "19200"}); err != nil {
		t.Fatalf("offline configuration must work while the configured port is occupied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "instance.json")); !os.IsNotExist(err) {
		t.Fatalf("configuration started a service: %v", err)
	}
	if err := configCommand(dir, []string{"set", "server.port", "0"}); err == nil {
		t.Fatal("invalid port accepted")
	}
	s, err = store.Open(dir)
	if err != nil {
		t.Fatalf("offline command did not release its data lock: %v", err)
	}
	defer s.Close()
	saved, err := config.Load(s)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Server.Port != 19200 || saved.Revision != c.Revision+1 || saved.Edgetunnel.UUID != c.Edgetunnel.UUID {
		t.Fatalf("configuration was not preserved: port=%d revision=%d", saved.Server.Port, saved.Revision)
	}
}
