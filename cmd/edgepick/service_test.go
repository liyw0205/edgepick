package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/liyw0205/edgepick/internal/autostart"
)

func TestUnavailableSystemdDoesNotInitializeData(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"install", "enable"} {
		t.Run(action, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "data")
			if autostart.New().Status(dir, exe).Supported {
				t.Skip("requires an unavailable systemd manager")
			}
			if err := serviceCommand(dir, []string{action}); err == nil {
				t.Fatal("unsupported installation succeeded")
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("unsupported installation initialized data: %v", err)
			}
		})
	}
}
