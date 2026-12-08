package scripts_test

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/liyw0205/edgepick/internal/service"
)

type testShell struct {
	name string
	path string
	args []string
}

var maintenanceShells = []testShell{
	{name: "sh", path: "sh"},
	{name: "bash", path: "bash"},
	{name: "dash", path: "dash"},
	{name: "busybox-ash", path: "busybox", args: []string{"ash"}},
}

func TestPOSIXUpdateWrapper(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixtures run on Unix")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range maintenanceShells {
		t.Run(shell.name, func(t *testing.T) {
			if _, err := exec.LookPath(shell.path); err != nil {
				t.Skip("shell not installed")
			}
			tmp := t.TempDir()
			prefix := filepath.Join(tmp, "install prefix")
			data := filepath.Join(tmp, "data dir")
			if err := os.MkdirAll(filepath.Join(prefix, "bin"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(data, 0700); err != nil {
				t.Fatal(err)
			}
			argsFile := filepath.Join(tmp, "args")
			binary := filepath.Join(prefix, "bin", "edgepick")
			if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$EDGEPICK_ARGS_FILE\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			args := append([]string(nil), shell.args...)
			args = append(args, filepath.Join(root, "scripts", "update.sh"), "--version", "v0.3.0", "--source", "mirror", "--data-dir", data, "--install-dir", prefix)
			cmd := exec.Command(shell.path, args...)
			cmd.Env = append(os.Environ(), "EDGEPICK_ARGS_FILE="+argsFile)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("update wrapper: %v\n%s", err, output)
			}
			got, err := os.ReadFile(argsFile)
			if err != nil {
				t.Fatal(err)
			}
			want := strings.Join([]string{"--data-dir", data, "update", "install", "--version", "v0.3.0", "--source", "mirror", ""}, "\n")
			if string(got) != want {
				t.Fatalf("forwarded args mismatch\nwant: %q\n got: %q", want, got)
			}
		})
	}
}

func TestPOSIXMaintenanceDataDefaultsAndSystemdCleanup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixtures run on Unix")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range maintenanceShells {
		if _, err := exec.LookPath(shell.path); err != nil {
			continue
		}
		for _, script := range []string{"update", "uninstall"} {
			for _, scenario := range []string{"default", "environment", "explicit", "older-binary", "legacy-refusal", "remove-failure"} {
				if script == "update" && scenario == "remove-failure" {
					continue
				}
				t.Run(shell.name+"/"+script+"/"+scenario, func(t *testing.T) {
					tmp := t.TempDir()
					prefix := filepath.Join(tmp, "install prefix")
					data := filepath.Join(tmp, "user data", "edgepick")
					binary, callsFile := filepath.Join(prefix, "bin", "edgepick"), filepath.Join(tmp, "calls")
					if err := os.MkdirAll(filepath.Dir(binary), 0700); err != nil {
						t.Fatal(err)
					}
					program := `#!/bin/sh
printf '%s\n' "$*" >> "$EDGEPICK_FIXTURE_CALLS"
if [ "$1" = data ]; then
 [ "$EDGEPICK_SCENARIO" != older-binary ] || exit 1
 case "$2" in
  path) printf '%s\n' "$EDGEPICK_DEFAULT_DATA"; exit 0;;
  check) [ "$EDGEPICK_SCENARIO" != legacy-refusal ] || { printf '%s\n' 'legacy data found' >&2; exit 1; }; exit 0;;
 esac
fi
case "$3" in
 update) exit 0;;
 status) exit 1;;
 service)
  [ "$EDGEPICK_SCENARIO" != older-binary ] || exit 1
  case "$4" in
   status) printf '%s\n' '{"scope":"system","installed":true}'; exit 0;;
   remove) [ "$EDGEPICK_SCENARIO" != remove-failure ]; exit $?;;
  esac;;
esac
exit 1
`
					if err := os.WriteFile(binary, []byte(program), 0700); err != nil {
						t.Fatal(err)
					}
					args := append([]string(nil), shell.args...)
					args = append(args, filepath.Join(root, "scripts", script+".sh"), "--install-dir", prefix)
					environmentData := ""
					if scenario == "explicit" {
						environmentData = filepath.Join(tmp, "ignored environment data")
						args = append(args, "--data-dir", data)
					} else if scenario == "environment" {
						environmentData = data
					} else if scenario == "older-binary" {
						data = filepath.Join(tmp, ".cfip")
					}
					cmd := exec.Command(shell.path, args...)
					cmd.Dir = tmp
					cmd.Env = append(os.Environ(), "EDGEPICK_DATA_DIR="+environmentData, "EDGEPICK_DEFAULT_DATA="+data, "EDGEPICK_SCENARIO="+scenario, "EDGEPICK_FIXTURE_CALLS="+callsFile)
					output, runErr := cmd.CombinedOutput()
					fails := scenario == "legacy-refusal" || scenario == "remove-failure"
					if (runErr != nil) != fails {
						t.Fatalf("maintenance result: %v\n%s", runErr, output)
					}
					calls, err := os.ReadFile(callsFile)
					if err != nil {
						t.Fatal(err)
					}
					wantCheck := scenario != "environment" && scenario != "explicit" && scenario != "older-binary"
					if strings.Contains(string(calls), "data check\n") != wantCheck {
						t.Fatalf("default migration guard not respected: %s", calls)
					}
					if scenario == "legacy-refusal" {
						if strings.Contains(string(calls), "--data-dir") {
							t.Fatalf("maintenance continued after legacy refusal: %s", calls)
						}
					} else if !strings.Contains(string(calls), "--data-dir "+data+" ") {
						t.Fatalf("wrong data directory forwarded: %s", calls)
					}
					if script == "uninstall" && scenario != "legacy-refusal" && scenario != "older-binary" && !strings.Contains(string(calls), " service remove\n") {
						t.Fatalf("uninstall left a systemd service behind: %s", calls)
					}
					_, binaryErr := os.Stat(binary)
					if (script == "uninstall" && !fails) != os.IsNotExist(binaryErr) {
						t.Fatalf("wrong binary preservation: %v", binaryErr)
					}
				})
			}
		}
	}
}

func TestPOSIXUninstallerPreservesAndPurgesDataExplicitly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixtures run on Unix")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range maintenanceShells {
		if _, err := exec.LookPath(shell.path); err != nil {
			continue
		}
		for _, name := range []string{"preserve-data", "purge-data", "purge-bundled-data"} {
			t.Run(shell.name+"/"+name, func(t *testing.T) {
				tmp := t.TempDir()
				prefix := filepath.Join(tmp, "install prefix")
				data := filepath.Join(tmp, "data dir")
				purge := name != "preserve-data"
				if name == "purge-bundled-data" {
					data = filepath.Join(prefix, ".cfip")
				}
				if err := os.MkdirAll(filepath.Join(prefix, "bin"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(data, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(data, "config.json"), []byte(`{"schemaVersion":2}`), 0600); err != nil {
					t.Fatal(err)
				}
				marker := filepath.Join(tmp, "stopped")
				binary := filepath.Join(prefix, "bin", "edgepick")
				program := "#!/bin/sh\ncase \"$3\" in status) exit 0;; stop) : > \"$EDGEPICK_STOP_MARKER\"; exit 0;; esac\nexit 1\n"
				if err := os.WriteFile(binary, []byte(program), 0700); err != nil {
					t.Fatal(err)
				}
				otherTool := filepath.Join(prefix, "bin", "other-tool")
				if err := os.WriteFile(otherTool, []byte("preserve-me"), 0700); err != nil {
					t.Fatal(err)
				}
				args := []string{filepath.Join(root, "scripts", "uninstall.sh"), "--install-dir", prefix, "--data-dir", data}
				if purge {
					args = append(args, "--purge-data", "--yes")
				}
				cmd := exec.Command(shell.path, append(append([]string(nil), shell.args...), args...)...)
				cmd.Env = append(os.Environ(), "EDGEPICK_STOP_MARKER="+marker)
				if output, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("uninstall: %v\n%s", err, output)
				}
				if _, err := os.Stat(binary); !os.IsNotExist(err) {
					t.Fatalf("binary still exists: %v", err)
				}
				if _, err := os.Stat(marker); err != nil {
					t.Fatalf("service was not stopped: %v", err)
				}
				_, dataErr := os.Stat(filepath.Join(data, "config.json"))
				if purge && !os.IsNotExist(dataErr) {
					t.Fatalf("data directory was not purged: %v", dataErr)
				}
				if !purge && dataErr != nil {
					t.Fatalf("data directory was not preserved: %v", dataErr)
				}
				if got, err := os.ReadFile(otherTool); err != nil || string(got) != "preserve-me" {
					t.Fatalf("unrelated program was changed: %v", err)
				}
			})
		}
	}
}

func TestPOSIXUninstallerRejectsUnsafeOrRunningPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixtures run on Unix")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range maintenanceShells {
		if _, err := exec.LookPath(shell.path); err != nil {
			continue
		}
		for _, name := range []string{"stop-failure", "unreachable", "missing-config", "confirmation", "home", "install-root", "bin-data", "symlink-binary", "symlink-config", "symlink-data"} {
			t.Run(shell.name+"/"+name, func(t *testing.T) {
				tmp := t.TempDir()
				prefix := filepath.Join(tmp, "prefix")
				binDir := filepath.Join(prefix, "bin")
				dataDir := filepath.Join(tmp, "data")
				if name == "install-root" {
					dataDir = prefix
				} else if name == "bin-data" {
					dataDir = filepath.Join(binDir, "data")
				}
				for _, dir := range []string{binDir, dataDir} {
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
				}
				configFile := filepath.Join(dataDir, "config.json")
				if name != "missing-config" {
					if err := os.WriteFile(configFile, []byte("preserve-me"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				statusExit := "1"
				if name == "stop-failure" {
					statusExit = "0"
				}
				program := "#!/bin/sh\ncase \"$3\" in status) exit " + statusExit + ";; stop) exit 1;; esac\nexit 1\n"
				binary := filepath.Join(binDir, "edgepick")
				if err := os.WriteFile(binary, []byte(program), 0700); err != nil {
					t.Fatal(err)
				}
				if name == "unreachable" {
					if err := os.WriteFile(filepath.Join(dataDir, "instance.json"), []byte(`{"pid":1}`), 0600); err != nil {
						t.Fatal(err)
					}
				}
				if name == "symlink-binary" || name == "symlink-config" {
					file := binary
					if name == "symlink-config" {
						file = configFile
					}
					if err := os.Rename(file, file+".original"); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(file+".original", file); err != nil {
						t.Fatal(err)
					}
				}
				if name == "symlink-data" {
					if err := os.Rename(dataDir, dataDir+".original"); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(dataDir+".original", dataDir); err != nil {
						t.Fatal(err)
					}
				}
				args := append([]string(nil), shell.args...)
				args = append(args, filepath.Join(root, "scripts", "uninstall.sh"), "--install-dir", prefix, "--data-dir", dataDir)
				if name != "stop-failure" && name != "unreachable" && name != "symlink-binary" {
					args = append(args, "--purge-data")
					if name != "confirmation" {
						args = append(args, "--yes")
					}
				}
				cmd := exec.Command(shell.path, args...)
				if name == "home" {
					cmd.Env = append(os.Environ(), "HOME="+dataDir)
				}
				if output, err := cmd.CombinedOutput(); err == nil {
					t.Fatalf("unsafe uninstall accepted:\n%s", output)
				}
				if got, err := os.ReadFile(binary); err != nil || string(got) != program {
					t.Fatalf("installation changed after failure: %v", err)
				}
				if name != "missing-config" {
					if got, err := os.ReadFile(configFile); err != nil || string(got) != "preserve-me" {
						t.Fatalf("data changed after failure: %v", err)
					}
				}
			})
		}
	}
}

func TestPOSIXMaintenanceDiscovery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixtures run on Unix")
	}
	for _, shell := range maintenanceShells {
		if _, err := exec.LookPath(shell.path); err != nil {
			continue
		}
		for _, script := range []string{"update", "uninstall"} {
			for _, method := range []string{"bundle", "adjacent-bin", "adjacent-flat", "adjacent-directory", "workdir-bin", "workdir-flat", "workdir-directory", "home-bin", "path", "termux-prefix", "user-prefix", "env"} {
				t.Run(shell.name+"/"+script+"/"+method, func(t *testing.T) {
					tmp := t.TempDir()
					binDir := filepath.Join(tmp, "app", "bin")
					if method == "user-prefix" {
						binDir = filepath.Join(tmp, "home", ".local", "bin")
					} else if method == "home-bin" {
						binDir = filepath.Join(tmp, "home", "bin")
					} else if method == "workdir-bin" {
						binDir = filepath.Join(tmp, "bin")
					} else if method == "workdir-flat" {
						binDir = tmp
					} else if method == "adjacent-flat" {
						binDir = filepath.Join(tmp, "app")
					}
					if err := os.MkdirAll(binDir, 0700); err != nil {
						t.Fatal(err)
					}
					marker := filepath.Join(tmp, "called")
					program := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$EDGEPICK_ARGS_FILE\"\ncase \"$3\" in status) exit 1;; esac\nexit 0\n"
					binary := filepath.Join(binDir, "edgepick")
					if err := os.WriteFile(binary, []byte(program), 0700); err != nil {
						t.Fatal(err)
					}
					content, err := os.ReadFile(script + ".sh")
					if err != nil {
						t.Fatal(err)
					}
					scriptDir := filepath.Join(tmp, "downloads", "scripts")
					if method == "bundle" {
						scriptDir = filepath.Join(tmp, "app", "scripts")
					} else if method == "adjacent-bin" || method == "adjacent-flat" {
						scriptDir = filepath.Join(tmp, "app")
					}
					if err := os.MkdirAll(scriptDir, 0700); err != nil {
						t.Fatal(err)
					}
					scriptFile := filepath.Join(scriptDir, "edgepick-"+script+".sh")
					if err := os.WriteFile(scriptFile, content, 0700); err != nil {
						t.Fatal(err)
					}
					if method == "adjacent-directory" || method == "workdir-directory" {
						dir := scriptDir
						if method == "workdir-directory" {
							dir = tmp
						}
						if err := os.Mkdir(filepath.Join(dir, "edgepick"), 0700); err != nil {
							t.Fatal(err)
						}
					}
					path := os.Getenv("PATH")
					if method == "path" || method == "adjacent-directory" || method == "workdir-directory" {
						path = binDir + string(os.PathListSeparator) + path
					} else {
						var dirs []string
						for _, dir := range filepath.SplitList(path) {
							if _, err := os.Stat(filepath.Join(dir, "edgepick")); os.IsNotExist(err) {
								dirs = append(dirs, dir)
							}
						}
						path = strings.Join(dirs, string(os.PathListSeparator))
					}
					cmd := exec.Command(shell.path, append(append([]string(nil), shell.args...), scriptFile)...)
					cmd.Dir = tmp
					cmd.Env = append(os.Environ(), "PATH="+path, "HOME="+filepath.Join(tmp, "home"), "PREFIX=", "EDGEPICK_BIN=", "EDGEPICK_ARGS_FILE="+marker, "EDGEPICK_DATA_DIR="+filepath.Join(tmp, ".cfip"))
					if method == "termux-prefix" {
						cmd.Env = append(cmd.Env, "PREFIX="+filepath.Dir(binDir))
					} else if method == "env" {
						cmd.Env = append(cmd.Env, "EDGEPICK_BIN="+binary)
					}
					if output, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("discovery failed: %v\n%s", err, output)
					}
					if got, err := os.ReadFile(marker); err != nil || !strings.Contains(string(got), filepath.Join(tmp, ".cfip")) {
						t.Fatalf("fixture was not called with the data directory: %v", err)
					}
				})
			}
		}
	}
}

func TestPOSIXMaintenanceExplicitDiscoveryWins(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixtures run on Unix")
	}
	for _, shell := range maintenanceShells {
		if _, err := exec.LookPath(shell.path); err != nil {
			continue
		}
		for _, script := range []string{"update", "uninstall"} {
			for _, method := range []string{"explicit", "env", "invalid-explicit", "invalid-env"} {
				t.Run(shell.name+"/"+script+"/"+method, func(t *testing.T) {
					tmp := t.TempDir()
					local := filepath.Join(tmp, "local", "bin", "edgepick")
					selected := filepath.Join(tmp, "selected", "bin", "edgepick")
					marker := filepath.Join(tmp, "called")
					program := "#!/bin/sh\nprintf '%s\\n' \"$0\" > \"$EDGEPICK_DISCOVERY_MARKER\"\ncase \"$3\" in status|service) exit 1;; esac\nexit 0\n"
					for _, binary := range []string{local, selected} {
						if err := os.MkdirAll(filepath.Dir(binary), 0700); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(binary, []byte(program), 0700); err != nil {
							t.Fatal(err)
						}
					}
					content, err := os.ReadFile(script + ".sh")
					if err != nil {
						t.Fatal(err)
					}
					scriptFile := filepath.Join(tmp, "local", "edgepick-"+script+".sh")
					if err := os.WriteFile(scriptFile, content, 0700); err != nil {
						t.Fatal(err)
					}
					args := append(append([]string{}, shell.args...), scriptFile)
					wanted := selected
					invalid := strings.HasPrefix(method, "invalid-")
					if invalid {
						wanted = filepath.Join(tmp, "missing", "bin", "edgepick")
					}
					envBinary := wanted
					if method == "explicit" || method == "invalid-explicit" {
						args = append(args, "--install-dir", filepath.Dir(filepath.Dir(wanted)))
						envBinary = local
					}
					cmd := exec.Command(shell.path, args...)
					cmd.Dir = tmp
					cmd.Env = append(os.Environ(), "EDGEPICK_BIN="+envBinary, "EDGEPICK_DATA_DIR="+filepath.Join(tmp, "data"), "EDGEPICK_DISCOVERY_MARKER="+marker)
					output, runErr := cmd.CombinedOutput()
					if (runErr != nil) != invalid {
						t.Fatalf("discovery result: %v\n%s", runErr, output)
					}
					called, readErr := os.ReadFile(marker)
					if invalid {
						if !os.IsNotExist(readErr) {
							t.Fatalf("invalid override silently used another installation: %s %v", called, readErr)
						}
					} else if readErr != nil || strings.TrimSpace(string(called)) != wanted {
						t.Fatalf("wrong installation selected: %s %v", called, readErr)
					}
					if _, err := os.Stat(local); err != nil {
						t.Fatalf("unrelated local installation changed: %v", err)
					}
				})
			}
		}
	}
}

func TestPOSIXUninstallerStopsRealService(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixtures run on Unix")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	prefix := filepath.Join(tmp, "install")
	binary := filepath.Join(prefix, "bin", "edgepick")
	if err := os.MkdirAll(filepath.Dir(binary), 0700); err != nil {
		t.Fatal(err)
	}
	args := []string{"build", "-o", binary}
	if runtime.GOOS == "android" {
		args = append(args, "-buildmode=pie")
	}
	build := exec.Command("go", append(args, "./cmd/edgepick")...)
	build.Dir = root
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, output)
	}
	dataDir := filepath.Join(tmp, ".cfip")
	t.Cleanup(func() { _ = service.Stop(dataDir) })
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := fmt.Sprint(listener.Addr().(*net.TCPAddr).Port)
	_ = listener.Close()
	for _, command := range [][]string{{"config", "set", "server.port", port}, {"config", "set", "server.bind", "127.0.0.1"}, {"start"}} {
		cmd := exec.Command(binary, append([]string{"--data-dir", dataDir}, command...)...)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("start fixture: %v\n%s", err, output)
		}
	}
	if _, err := service.Connect(dataDir); err != nil {
		t.Fatalf("fixture was not running: %v", err)
	}
	before, err := os.ReadFile(filepath.Join(dataDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", filepath.Join(root, "scripts", "uninstall.sh"), "--install-dir", prefix, "--data-dir", dataDir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("uninstall real service: %v\n%s", err, output)
	}
	if _, err := os.Stat(binary); !os.IsNotExist(err) {
		t.Fatalf("binary was not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "instance.json")); !os.IsNotExist(err) {
		t.Fatalf("service instance was not removed: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dataDir, "config.json")); err != nil || string(got) != string(before) {
		t.Fatalf("configuration was changed by uninstall: %v", err)
	}
}
