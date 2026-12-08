package main

import (
	"encoding/json"
	"errors"
	"flag"
	"strings"

	"github.com/liyw0205/edgepick/internal/service"
)

func riskCommand(dir string, args []string) error {
	const usage = "usage: exit-risk start|resume|status|cancel --profile official|relay --run RUN_ID [--endpoints scheme://IP:port,...] [--task TASK_ID]"
	if len(args) == 0 {
		return errors.New(usage)
	}
	f := flag.NewFlagSet("exit-risk", flag.ContinueOnError)
	profile := f.String("profile", "official", "saved profile")
	run := f.String("run", "", "saved run ID")
	endpoints := f.String("endpoints", "", "comma-separated selected endpoint keys")
	task := f.String("task", "", "risk task ID to resume")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New(usage)
	}
	if args[0] != "start" && args[0] != "resume" && args[0] != "status" && args[0] != "cancel" {
		return errors.New(usage)
	}
	c, err := service.Start(dir)
	if err != nil {
		return err
	}
	var data []byte
	switch args[0] {
	case "status":
		data, err = c.Request("GET", "/api/exit-risk", nil)
	case "cancel":
		data, err = c.Request("DELETE", "/api/exit-risk", nil)
	default:
		if *run == "" || args[0] == "resume" && *task == "" || args[0] == "start" && *endpoints == "" {
			return errors.New(usage)
		}
		var cfg struct {
			Revision int64 `json:"revision"`
		}
		data, err = c.Request("GET", "/api/config", nil)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data, &cfg); err != nil {
			return err
		}
		request := map[string]any{"profileId": *profile, "runId": *run, "configRevision": cfg.Revision}
		if args[0] == "resume" {
			request["resumeId"] = *task
		} else {
			request["endpoints"] = strings.Split(*endpoints, ",")
		}
		data, err = c.Request("POST", "/api/exit-risk", request)
	}
	if err == nil {
		pretty(data)
	}
	return err
}
