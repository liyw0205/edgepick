package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/liyw0205/edgepick/internal/service"
)

func maintenanceCommand(dir string, args []string) error {
	const usage = "usage: maintenance preview|apply --yes|health [--profile official|relay]|cancel|status"
	if len(args) == 0 {
		return errors.New(usage)
	}
	f := flag.NewFlagSet("maintenance", flag.ContinueOnError)
	yes := f.Bool("yes", false, "confirm deletion of previewed historical data")
	profile := f.String("profile", "official", "saved result profile")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "preview", "apply", "health", "cancel", "status":
	default:
		return errors.New(usage)
	}
	if args[0] == "apply" && !*yes {
		return errors.New("删除历史数据不可撤销，确认请加 --yes")
	}
	c, err := service.Start(dir)
	if err != nil {
		return err
	}
	var data []byte
	switch args[0] {
	case "status":
		data, err = c.Request("GET", "/api/health", nil)
	case "cancel":
		data, err = c.Request("DELETE", "/api/health", nil)
	case "preview":
		data, err = c.Request("GET", "/api/storage/retention", nil)
	case "health":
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
		data, err = c.Request("POST", "/api/health", map[string]any{"configRevision": cfg.Revision, "profileId": *profile})
	case "apply":
		request, previewErr := previewRetention(c)
		if previewErr != nil {
			return previewErr
		}
		data, err = c.Request("POST", "/api/storage/retention", request)
	}
	if err == nil {
		pretty(data)
	}
	return err
}

func previewRetention(c *service.Client) (map[string]any, error) {
	data, err := c.Request("GET", "/api/config", nil)
	if err != nil {
		return nil, err
	}
	var cfg struct {
		Revision int64 `json:"revision"`
	}
	if err = json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	data, err = c.Request("GET", "/api/storage/retention", nil)
	if err != nil {
		return nil, err
	}
	var preview struct {
		Preview struct {
			Token string `json:"token"`
		} `json:"preview"`
	}
	if err = json.Unmarshal(data, &preview); err != nil {
		return nil, err
	}
	pretty(data)
	return map[string]any{"configRevision": cfg.Revision, "token": preview.Preview.Token}, nil
}

func maintenanceMenu(dir string, reader *bufio.Reader) error {
	fmt.Println("1 清理预览   2 执行保留策略   3 官方端点健康\n4 中转端点健康   5 健康摘要   6 取消健康检查")
	line, err := reader.ReadString('\n')
	if err != nil {
		return err
	}
	args := map[string][]string{"1": {"preview"}, "3": {"health"}, "4": {"health", "--profile", "relay"}, "5": {"status"}, "6": {"cancel"}}[strings.TrimSpace(line)]
	if strings.TrimSpace(line) == "2" {
		c, err := service.Start(dir)
		if err != nil {
			return err
		}
		request, err := previewRetention(c)
		if err != nil {
			return err
		}
		fmt.Print("删除不可撤销，输入 yes 确认: ")
		line, err = reader.ReadString('\n')
		if err != nil {
			return err
		}
		if strings.TrimSpace(line) != "yes" {
			return nil
		}
		data, err := c.Request("POST", "/api/storage/retention", request)
		if err == nil {
			pretty(data)
		}
		return err
	}
	if args == nil {
		return nil
	}
	return maintenanceCommand(dir, args)
}
