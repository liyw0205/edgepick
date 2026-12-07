package autostart

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type fixture struct {
	enabled, active bool
	fail            string
	calls           [][]string
}

func (f *fixture) run(command string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string{command}, args...))
	if command == "systemd-run" {
		return nil, nil
	}
	if len(args) > 0 && args[0] == "--user" {
		args = args[1:]
	}
	if args[0] == f.fail {
		return nil, errors.New("fixture failure")
	}
	switch args[0] {
	case "is-enabled":
		if f.enabled {
			return []byte("enabled\n"), nil
		}
		return []byte("disabled\n"), errors.New("disabled")
	case "is-active":
		if f.active {
			return []byte("active\n"), nil
		}
		return []byte("inactive\n"), errors.New("inactive")
	case "enable":
		f.enabled = true
	case "disable":
		f.enabled = false
	case "start":
		f.active = true
	case "stop":
		f.active = false
	}
	return nil, nil
}

func TestInstallToggleStartStopAndRemove(t *testing.T) {
	for _, scope := range []string{"system", "user"} {
		t.Run(scope, func(t *testing.T) {
			tmp := t.TempDir()
			f := &fixture{}
			m := &Manager{path: filepath.Join(tmp, "systemd", unitName), scope: scope, configHome: filepath.Join(tmp, "config"), run: f.run}
			dir, exe := filepath.Join(tmp, "data with spaces"), filepath.Join(tmp, "edgepick")
			state, err := m.SetEnabled(true, dir, exe)
			if err != nil || !state.Enabled || !state.Installed || !state.Supported || state.Active {
				t.Fatalf("enable: %+v %v", state, err)
			}
			body, _ := os.ReadFile(m.path)
			target := "multi-user.target"
			if scope == "user" {
				target = "default.target"
			}
			if !strings.Contains(string(body), "WantedBy="+target) || !strings.Contains(string(body), "Restart=on-failure") || !strings.Contains(string(body), " --data-dir "+unitArg(dir)+" serve") {
				t.Fatalf("bad unit: %s", body)
			}
			if managed, err := m.Start(dir, exe); !managed || err != nil {
				t.Fatalf("start: %v %v", managed, err)
			}
			state, err = m.SetEnabled(false, dir, exe)
			if err != nil || state.Enabled || !state.Active {
				t.Fatalf("disabling stopped service: %+v %v", state, err)
			}
			if managed, err := m.Stop(dir); !managed || err != nil || f.active {
				t.Fatalf("stop: %v %v", managed, err)
			}
			if err := m.Remove(dir, exe); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(m.path); !os.IsNotExist(err) {
				t.Fatal("unit remains")
			}
			if scope == "user" {
				for _, call := range f.calls {
					if call[0] == "systemctl" && call[1] != "--user" {
						t.Fatalf("user command escaped scope: %v", call)
					}
				}
			}
		})
	}
}

func TestRejectOtherInstallationsExternalUnitsAndLinks(t *testing.T) {
	for _, scenario := range []string{"other-data", "other-binary", "external", "link", "unavailable", "enable-failure"} {
		t.Run(scenario, func(t *testing.T) {
			tmp := t.TempDir()
			f := &fixture{}
			m := &Manager{path: filepath.Join(tmp, unitName), scope: "system", run: f.run}
			dir, exe := filepath.Join(tmp, "data"), filepath.Join(tmp, "edgepick")
			body := renderUnit(exe, dir, "system", "")
			if scenario == "external" {
				body = "[Service]\nExecStart=/unrelated\n"
			}
			if err := os.WriteFile(m.path, []byte(body), 0644); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "other-data":
				dir += "-other"
			case "other-binary":
				exe += "-other"
			case "link":
				os.Rename(m.path, m.path+".original")
				if err := os.Symlink(m.path+".original", m.path); err != nil {
					t.Skip(err)
				}
			case "unavailable":
				f.fail = "show-environment"
			case "enable-failure":
				f.fail = "enable"
			}
			if _, err := m.SetEnabled(true, dir, exe); err == nil {
				t.Fatal("invalid enable succeeded")
			}
			if got, err := os.ReadFile(m.path); err != nil || string(got) != body {
				t.Fatal("existing unit modified")
			}
			if scenario != "enable-failure" && m.Status(dir, exe).Supported {
				t.Fatal("invalid service presented as manageable")
			}
		})
	}
}

func TestHelperEscapesServiceCgroup(t *testing.T) {
	for _, scope := range []string{"system", "user"} {
		t.Run(scope, func(t *testing.T) {
			tmp := t.TempDir()
			f := &fixture{active: true}
			m := &Manager{path: filepath.Join(tmp, unitName), scope: scope, configHome: filepath.Join(tmp, "config"), run: f.run}
			dir, exe, helper := filepath.Join(tmp, "data"), filepath.Join(tmp, "edgepick"), filepath.Join(tmp, "helper")
			if err := m.Install(dir, exe); err != nil {
				t.Fatal(err)
			}
			if managed, err := m.LaunchHelper(exe, helper, dir, "abc123"); !managed || err != nil {
				t.Fatalf("helper: %v %v", managed, err)
			}
			call := f.calls[len(f.calls)-1]
			if call[0] != "systemd-run" || !reflect.DeepEqual(call[len(call)-4:], []string{"--", helper, "__update-helper", "abc123"}) || !strings.Contains(strings.Join(call, " "), "EDGEPICK_UPDATE_DIR="+dir) {
				t.Fatalf("bad helper: %v", call)
			}
			if scope == "user" && call[1] != "--user" {
				t.Fatal("helper escaped user scope")
			}
			if managed, err := m.LaunchRestartHelper(exe, dir, "abc123"); !managed || err != nil {
				t.Fatalf("restart helper: %v %v", managed, err)
			}
			call = f.calls[len(f.calls)-1]
			if call[0] != "systemd-run" || !reflect.DeepEqual(call[len(call)-4:], []string{"--", exe, "__restart-helper", "abc123"}) || !strings.Contains(strings.Join(call, " "), "EDGEPICK_RESTART_DIR="+dir) || !strings.Contains(strings.Join(call, " "), "--unit=edgepick-restart-abc123") {
				t.Fatalf("bad restart helper: %v", call)
			}
			if scope == "user" && call[1] != "--user" {
				t.Fatal("restart helper escaped user scope")
			}
		})
	}
}

func TestUnitArgumentEscaping(t *testing.T) {
	got := unitArg(`/data/a b/%n/$var/"quote"/\file`)
	if got != `"/data/a b/%%n/$$var/\"quote\"/\\file"` {
		t.Fatalf("unsafe escaping: %s", got)
	}
	if got := unitQuote("XDG_CONFIG_HOME=/data/$user", false); strings.Contains(got, "$$") {
		t.Fatalf("environment must not expand dollars: %s", got)
	}
}
