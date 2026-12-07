package app

import (
	"net"
	"testing"
)

func TestPendingListenerCanBeRevertedWithoutBindingRunningPort(t *testing.T) {
	a, err := OpenIdle(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	current, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer current.Close()
	a.ListeningServer.Bind = "127.0.0.1"
	a.ListeningServer.Port = current.Addr().(*net.TCPAddr).Port
	a.config.Server = a.ListeningServer
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := other.Addr().(*net.TCPAddr).Port
	other.Close()
	_, restart, err := a.PatchConfig(map[string]any{"revision": float64(1), "server": map[string]any{"port": port}})
	if err != nil || !restart {
		t.Fatal("pending", restart, err)
	}
	_, restart, err = a.PatchConfig(map[string]any{"revision": float64(2), "optimization": map[string]any{"topN": 10}})
	if err != nil || !restart {
		t.Fatal("pending change was lost", restart, err)
	}
	_, restart, err = a.PatchConfig(map[string]any{"revision": float64(3), "server": map[string]any{"port": a.ListeningServer.Port}})
	if err != nil || restart {
		t.Fatal("revert", restart, err)
	}
}
