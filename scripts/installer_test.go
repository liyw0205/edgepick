package scripts_test

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPOSIXInstallers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixtures run on Unix")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	shells := [][]string{{"sh"}, {"bash"}, {"dash"}, {"busybox", "ash"}}
	for _, shell := range shells {
		t.Run(strings.Join(shell, "-"), func(t *testing.T) {
			if _, err := exec.LookPath(shell[0]); err != nil {
				t.Skip("shell not installed")
			}
			for _, scenario := range []string{"success", "checksum", "traversal", "duplicate", "version", "start-failure", "running", "default-user", "default-termux"} {
				t.Run(scenario, func(t *testing.T) {
					tmp := t.TempDir()
					fake := filepath.Join(tmp, "tools")
					if err = os.Mkdir(fake, 0700); err != nil {
						t.Fatal(err)
					}
					target, machine := "linux-amd64", "x86_64"
					if runtime.GOARCH == "arm64" {
						target, machine = "linux-arm64", "aarch64"
					}
					if scenario == "default-termux" {
						target, machine = "android-arm64-termux", "aarch64"
					}
					write := func(name, content string) {
						t.Helper()
						if err := os.WriteFile(name, []byte(content), 0700); err != nil {
							t.Fatal(err)
						}
					}
					write(filepath.Join(fake, "uname"), "#!/bin/sh\ncase \"$1\" in -m) echo "+machine+";; -s) echo Linux;; -o) echo Linux;; esac\n")
					write(filepath.Join(fake, "id"), "#!/bin/sh\necho ${EDGEPICK_FIXTURE_UID:-1000}\n")
					write(filepath.Join(fake, "curl"), `#!/bin/sh
set -eu
url= dest=
while [ "$#" -gt 0 ]; do
 case "$1" in https://*) url=$1;; -o) shift; dest=$1;; esac
 shift
done
case "$url" in */releases/latest|*/releases/tags/*) cp "$EDGEPICK_FIXTURE_DIR/release.json" "$dest";; *) cp "$EDGEPICK_FIXTURE_DIR/${url##*/}" "$dest";; esac
`)
					binaryVersion := "v0.2.0"
					if scenario == "version" {
						binaryVersion = "v0.1.0"
					}
					statusExit := "1"
					if scenario == "running" {
						statusExit = "0"
					}
					startExit := "0"
					if scenario == "start-failure" {
						startExit = "1"
					}
					program := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = version ]; then printf '%%s\\n' '{\"version\":\"%s\",\"target\":\"%s\"}';exit 0;fi\ncase \"$3\" in status) exit %s;;start) exit %s;;esac\nexit 1\n", binaryVersion, target, statusExit, startExit)
					archive := filepath.Join(tmp, "edgepick-"+target+".zip")
					f, e := os.Create(archive)
					if e != nil {
						t.Fatal(e)
					}
					z := zip.NewWriter(f)
					entries := []struct{ name, body string }{{"bin/edgepick", program}, {"VERSION", "v0.2.0\n"}}
					if scenario == "traversal" {
						entries = append(entries, struct{ name, body string }{"../outside", "bad"})
					}
					if scenario == "duplicate" {
						entries = append(entries, entries[0])
					}
					for _, entry := range entries {
						w, e := z.Create(entry.name)
						if e != nil {
							t.Fatal(e)
						}
						_, _ = w.Write([]byte(entry.body))
					}
					_ = z.Close()
					_ = f.Close()
					data, _ := os.ReadFile(archive)
					hash := fmt.Sprintf("%x", sha256.Sum256(data))
					if scenario == "checksum" {
						hash = strings.Repeat("0", 64)
					}
					write(filepath.Join(tmp, "SHA256SUMS"), hash+"  "+filepath.Base(archive)+"\n")
					metadata, _ := json.Marshal(map[string]string{"tag_name": "v0.2.0"})
					write(filepath.Join(tmp, "release.json"), string(metadata))
					install := filepath.Join(tmp, "install space")
					dataDir := filepath.Join(tmp, "data space")
					home := filepath.Join(tmp, "home")
					_ = os.MkdirAll(home, 0700)
					prefix := ""
					if scenario == "default-user" {
						install = filepath.Join(home, ".local")
					} else if scenario == "default-termux" {
						prefix = filepath.Join(tmp, "com.termux", "files", "usr")
						install = prefix
					}
					_ = os.MkdirAll(filepath.Join(install, "bin"), 0700)
					_ = os.Mkdir(dataDir, 0700)
					original := "#!/bin/sh\nexit 1\n"
					if scenario == "running" {
						original = program
					}
					write(filepath.Join(install, "bin", "edgepick"), original)
					write(filepath.Join(dataDir, "config.json"), "preserve-me")
					for attempt := 0; attempt < 2; attempt++ {
						args := append([]string{}, shell[1:]...)
						args = append(args, filepath.Join(root, "scripts", "install.sh"))
						if scenario != "default-user" && scenario != "default-termux" {
							args = append(args, "--install-dir", install)
						}
						args = append(args, "--data-dir", dataDir, "--version", "v0.2.0", "--start")
						cmd := exec.Command(shell[0], args...)
						cmd.Env = append(os.Environ(), "PATH="+fake+string(os.PathListSeparator)+os.Getenv("PATH"), "HOME="+home, "EDGEPICK_FIXTURE_DIR="+tmp, "EDGEPICK_FIXTURE_UID=1000", "PREFIX="+prefix)
						cmd.Dir = tmp
						output, err := cmd.CombinedOutput()
						succeeds := scenario == "success" || scenario == "default-user" || scenario == "default-termux"
						if succeeds {
							if err != nil {
								t.Fatalf("install %d: %v\n%s", attempt, err, output)
							}
						} else {
							if err == nil {
								t.Fatalf("%s package accepted", scenario)
							}
						}
						got, _ := os.ReadFile(filepath.Join(dataDir, "config.json"))
						if string(got) != "preserve-me" {
							t.Fatal("data overwritten")
						}
						if !succeeds {
							got, _ := os.ReadFile(filepath.Join(install, "bin", "edgepick"))
							if string(got) != original {
								t.Fatal("previous installation not preserved")
							}
						}
					}
				})
			}
		})
	}
}
