package paths

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/liyw0205/edgepick/internal/store"
)

func TestLinuxDataDirectories(t *testing.T) {
	for _, tc := range []struct {
		name            string
		uid             int
		home, xdg, want string
	}{
		{"root", 0, "/root", "/tmp/custom", "/var/lib/edgepick"},
		{"user", 1000, "/home/user", "", "/home/user/.local/share/edgepick"},
		{"xdg", 1000, "/home/user", "/data/user", "/data/user/edgepick"},
		{"relative-xdg", 1000, "/home/user", "relative", "/home/user/.local/share/edgepick"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := defaultDataDir("linux", tc.uid, tc.home, tc.xdg)
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
	if _, err := defaultDataDir("linux", 1000, "", ""); err == nil {
		t.Fatal("missing home accepted")
	}
	got, err := defaultDataDir("android", 0, "/home/user", "")
	want, _ := filepath.Abs(".cfip")
	if err != nil || got != want {
		t.Fatalf("Android changed: %q %v", got, err)
	}
}

func TestLegacyDataRequiresExplicitMigration(t *testing.T) {
	for _, scenario := range []string{"legacy", "initialized", "same-directory", "no-legacy"} {
		t.Run(scenario, func(t *testing.T) {
			tmp := t.TempDir()
			t.Chdir(tmp)
			legacy, destination := filepath.Join(tmp, ".cfip"), filepath.Join(tmp, "new")
			if scenario != "no-legacy" {
				if err := os.Mkdir(legacy, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte("preserve-identity"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "initialized" {
				if err := os.Mkdir(destination, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(destination, "config.json"), []byte("new-identity"), 0600); err != nil {
					t.Fatal(err)
				}
			} else if scenario == "same-directory" {
				destination = legacy
			}
			err := CheckLegacy(destination)
			if (err != nil) != (scenario == "legacy") {
				t.Fatalf("legacy check: %v", err)
			}
			if scenario != "initialized" && scenario != "same-directory" {
				if _, err := os.Stat(destination); !os.IsNotExist(err) {
					t.Fatalf("legacy check created data: %v", err)
				}
			}
		})
	}
}

func TestMigrationPreservesIdentityAndRefusesUnsafeCopies(t *testing.T) {
	for _, scenario := range []string{"success", "locked", "existing", "overlap", "symlink", "root-symlink"} {
		t.Run(scenario, func(t *testing.T) {
			tmp := t.TempDir()
			source, destination := filepath.Join(tmp, "old"), filepath.Join(tmp, "new")
			s, err := store.Open(source)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"config.json", "auth.json", "state/subscriptions.json"} {
				if err := s.Write(name, []byte("preserve-identity")); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Write("instance.json", []byte("stale")); err != nil {
				t.Fatal(err)
			}
			if scenario != "locked" {
				s.Close()
			} else {
				defer s.Close()
			}
			switch scenario {
			case "existing":
				os.Mkdir(destination, 0700)
			case "overlap":
				destination = filepath.Join(source, "child")
			case "symlink":
				if err := os.Symlink(filepath.Join(source, "auth.json"), filepath.Join(source, "linked")); err != nil {
					t.Skip(err)
				}
			case "root-symlink":
				if err := os.Rename(source, source+".original"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(source+".original", source); err != nil {
					t.Skip(err)
				}
			}
			err = Migrate(source, destination)
			if scenario != "success" {
				if err == nil {
					t.Fatal("unsafe migration succeeded")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"config.json", "auth.json", "state/subscriptions.json"} {
				for _, dir := range []string{source, destination} {
					got, err := os.ReadFile(filepath.Join(dir, name))
					if err != nil || string(got) != "preserve-identity" {
						t.Fatalf("identity changed: %s %v", name, err)
					}
				}
			}
			if _, err := os.Stat(filepath.Join(destination, "instance.json")); !os.IsNotExist(err) {
				t.Fatal("stale instance copied")
			}
		})
	}
}
