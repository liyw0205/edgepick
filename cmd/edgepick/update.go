package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"time"

	"github.com/liyw0205/edgepick/internal/service"
	"github.com/liyw0205/edgepick/internal/updater"
)

func updateCommand(dir string, args []string) error {
	if len(args) == 0 || args[0] == "--help" {
		fmt.Println("Usage: edgepick update check|install|status [--version TAG]")
		return nil
	}
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	tag := flags.String("version", "", "explicit release tag")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if args[0] != "check" && args[0] != "install" && args[0] != "status" {
		return errors.New("usage: update check|install|status [--version TAG]")
	}
	c, err := service.Start(dir)
	if err != nil {
		return err
	}
	if args[0] == "check" || args[0] == "status" {
		path := "/api/update/state"
		if args[0] == "check" {
			path = "/api/update?version=" + url.QueryEscape(*tag)
		}
		data, err := c.Request("GET", path, nil)
		if err == nil {
			pretty(data)
		}
		return err
	}
	configData, err := c.Request("GET", "/api/config", nil)
	if err != nil {
		return err
	}
	var cfg struct {
		Revision int64 `json:"revision"`
	}
	if err = json.Unmarshal(configData, &cfg); err != nil {
		return err
	}
	data, err := c.Request("POST", "/api/update/install", map[string]any{"version": *tag, "configRevision": cfg.Revision})
	if err != nil {
		return err
	}
	var initial updater.State
	if err = json.Unmarshal(data, &initial); err != nil {
		return err
	}
	fmt.Println("更新任务已启动:", initial.ID)
	deadline := time.NewTimer(5 * time.Minute)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-deadline.C:
			return errors.New("update is still pending; check update status and server logs")
		case <-ticker.C:
			if reconnected, err := service.Connect(dir); err == nil {
				c = reconnected
			}
			data, err = c.Request("GET", "/api/update/state", nil)
			if err != nil {
				continue
			}
			var state updater.State
			if json.Unmarshal(data, &state) != nil || state.ID != initial.ID {
				continue
			}
			switch state.Phase {
			case "succeeded":
				pretty(data)
				return nil
			case "failed", "rolled_back", "interrupted":
				pretty(data)
				return errors.New("update did not complete: " + state.Error)
			}
		}
	}
}
