package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/autostart"
	"github.com/liyw0205/edgepick/internal/paths"
	"github.com/liyw0205/edgepick/internal/service"
)

func dataCommand(dir string, args []string) error {
	if len(args) == 1 && args[0] == "check" {
		if runtime.GOOS == "linux" {
			return paths.CheckLegacy(dir)
		}
		return nil
	}
	if len(args) == 1 && args[0] == "path" {
		fmt.Println(dir)
		return nil
	}
	if len(args) == 0 || args[0] != "migrate" {
		return errors.New("usage: data path | data migrate --from PATH")
	}
	f := flag.NewFlagSet("data migrate", flag.ContinueOnError)
	source := f.String("from", "", "old data directory (service must be stopped)")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if *source == "" || f.NArg() != 0 {
		return errors.New("usage: data migrate --from PATH")
	}
	if err := paths.Migrate(*source, dir); err != nil {
		return err
	}
	fmt.Printf("数据已迁移到 %s。原目录保留为备份；不要同时启动新旧目录。\n", dir)
	return nil
}

func serviceCommand(dir string, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: service available|status|install|enable|disable|remove")
	}
	m := autostart.New()
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	switch args[0] {
	case "status":
		return json.NewEncoder(os.Stdout).Encode(m.Status(dir, executable))
	case "available":
		state := m.Status(dir, executable)
		if !state.Supported {
			return errors.New(state.Reason)
		}
		return nil
	case "install", "enable":
		if state := m.Status(dir, executable); !state.Supported {
			return errors.New(state.Reason)
		}
		if _, err := service.Connect(dir); err != nil {
			a, err := app.OpenIdle(dir, version, target)
			if err != nil {
				return err
			}
			if err := a.Close(); err != nil {
				return err
			}
		}
		state, err := m.SetEnabled(true, dir, executable)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(state)
	case "disable":
		state, err := m.SetEnabled(false, dir, executable)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(state)
	case "remove":
		if _, err := service.Connect(dir); err == nil {
			if err := service.Stop(dir); err != nil {
				return err
			}
		} else if m.Active(dir) {
			if _, err := m.Stop(dir); err != nil {
				return err
			}
		}
		return m.Remove(dir, executable)
	}
	return errors.New("unknown service action")
}
