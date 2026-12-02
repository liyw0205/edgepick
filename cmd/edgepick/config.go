package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/service"
)

func configCommand(dir string, args []string) error {
	if len(args) > 0 && args[0] == "example" {
		return json.NewEncoder(os.Stdout).Encode(config.Default())
	}
	client, err := service.Connect(dir)
	var idle *app.App
	if err != nil {
		idle, err = app.OpenIdle(dir, version, target)
		if err != nil {
			return err
		}
		defer idle.Close()
	}
	request := func(method string, patch map[string]any) ([]byte, error) {
		if client != nil {
			return client.Request(method, "/api/config", patch)
		}
		if method == "GET" {
			return json.Marshal(idle.PublicConfig())
		}
		_, restart, err := idle.PatchConfig(patch)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{"config": idle.PublicConfig(), "restartRequired": restart})
	}
	data, err := request("GET", nil)
	if err != nil {
		return err
	}
	if len(args) == 0 || args[0] == "show" {
		pretty(data)
		return nil
	}
	if len(args) != 3 || args[0] != "set" {
		return errors.New("usage: config show | config set <key> <value|->")
	}
	value := args[2]
	if value == "-" {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if err != nil {
			return err
		}
		value = strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	}
	var v any
	if json.Unmarshal([]byte(value), &v) != nil {
		v = value
	}
	var cfg map[string]any
	_ = json.Unmarshal(data, &cfg)
	patch := map[string]any{"revision": cfg["revision"]}
	child := patch
	keys := strings.Split(args[1], ".")
	for _, key := range keys[:len(keys)-1] {
		next := map[string]any{}
		child[key] = next
		child = next
	}
	child[keys[len(keys)-1]] = v
	data, err = request("PATCH", patch)
	if err == nil {
		pretty(data)
	}
	return err
}
