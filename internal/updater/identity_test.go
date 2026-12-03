package updater

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExpectedConfigMigration(t *testing.T) {
	dir := t.TempDir()
	beforePath := filepath.Join(dir, "before.json")
	afterPath := filepath.Join(dir, "after.json")
	before := `{"schemaVersion":1,"revision":1,"server":{"bind":"0.0.0.0","port":19199},"edgetunnel":{"host":"worker.example.net","wsPath":"/","serverName":""},"optimization":{"topN":50,"sortMetric":"tcpMeanMs"},"profiles":{},"sources":[],"update":{"channel":"auto"}}`
	after := `{"schemaVersion":2,"revision":1,"server":{"bind":"0.0.0.0","port":19199},"edgetunnel":{"host":"worker.example.net","wsPath":"/","serverName":""},"optimization":{"topN":100,"sortMetric":"proxyMeanMs","perRegionLimit":10},"profiles":{},"sources":[],"update":{"channel":"auto"}}`
	if err := os.WriteFile(beforePath, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(afterPath, []byte(after), 0600); err != nil {
		t.Fatal(err)
	}
	if !expectedConfigMigration(beforePath, afterPath) {
		t.Fatal("expected schema migration was rejected")
	}
	changed := `{"schemaVersion":2,"revision":1,"server":{"bind":"0.0.0.0","port":19199},"edgetunnel":{"host":"changed.example.net","wsPath":"/","serverName":""},"optimization":{"topN":100,"sortMetric":"proxyMeanMs","perRegionLimit":10},"profiles":{},"sources":[],"update":{"channel":"auto"}}`
	if err := os.WriteFile(afterPath, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if expectedConfigMigration(beforePath, afterPath) {
		t.Fatal("unrelated persistent configuration change was accepted")
	}
}
