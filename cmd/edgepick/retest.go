package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/service"
)

func retestMenu(dir string, reader *bufio.Reader) error {
	read := func(prompt string) string {
		fmt.Print(prompt)
		value, _ := reader.ReadString('\n')
		return strings.TrimSpace(value)
	}
	profile := read("模式 (official/relay，默认 official): ")
	if profile == "" {
		profile = "official"
	}
	run := read("历史结果 ID (留空选择最近成功): ")
	client, err := service.Start(dir)
	if err != nil {
		return err
	}
	data, err := client.Request("GET", "/api/results/export?"+url.Values{"profile": {profile}, "run": {run}, "format": {"json"}}.Encode(), nil)
	if err != nil {
		return err
	}
	var snapshot model.Snapshot
	if err = json.Unmarshal(data, &snapshot); err != nil {
		return err
	}
	for i, row := range snapshot.Results {
		fmt.Printf("%d  %s  %s  TCP %.2f ms\n", i+1, row.Key(), row.Region, row.TCPMeanMs)
	}
	selection := read("复测序号 (用逗号分隔): ")
	var keys []string
	for _, value := range strings.Split(selection, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 1 || n > len(snapshot.Results) {
			return errors.New("invalid endpoint selection")
		}
		keys = append(keys, snapshot.Results[n-1].Key())
	}
	args := []string{"retest", "--profile", profile, "--run", snapshot.RunID, "--endpoints", strings.Join(keys, ",")}
	if strings.EqualFold(read("复测成功后发布订阅? [y/N]: "), "y") {
		args = append(args, "--publish")
	}
	return operation(dir, args)
}

func qualityMenu(dir string, reader *bufio.Reader) error {
	read := func(prompt string) string {
		fmt.Print(prompt)
		value, _ := reader.ReadString('\n')
		return strings.TrimSpace(value)
	}
	profile := read("模式 (official/relay): ")
	if profile != "official" && profile != "relay" {
		return errors.New("invalid profile")
	}
	field := read("字段 (includeRegions / excludeRegions / maxLatencyMs): ")
	if field != "includeRegions" && field != "excludeRegions" && field != "maxLatencyMs" {
		return errors.New("invalid quality setting")
	}
	value := read("新值 (地区名或colo逗号分隔，留空清除；延迟为ms，0不限): ")
	if field != "maxLatencyMs" {
		regions := []string{}
		if value != "" {
			for _, part := range strings.Split(value, ",") {
				regions = append(regions, strings.TrimSpace(part))
			}
		}
		encoded, _ := json.Marshal(regions)
		value = string(encoded)
	}
	return configCommand(dir, []string{"set", "profiles." + profile + "." + field, value})
}

func downloadMenu(dir string, reader *bufio.Reader) error {
	fmt.Println("下载测试默认关闭，限量测试后仍按延迟排序。")
	fmt.Print("字段 (enabled/url/maxCandidates/workers/timeoutMs/maxMiB/totalMiB/totalTimeoutSeconds/minMiBps): ")
	field, _ := reader.ReadString('\n')
	field = strings.TrimSpace(field)
	valid := map[string]bool{"enabled": true, "url": true, "maxCandidates": true, "workers": true, "timeoutMs": true, "maxMiB": true, "totalMiB": true, "totalTimeoutSeconds": true, "minMiBps": true}
	if !valid[field] {
		return errors.New("invalid download setting")
	}
	fmt.Print("新值 (enabled 使用 true/false，容量 MiB，吞吐量 MiB/s): ")
	value, _ := reader.ReadString('\n')
	return configCommand(dir, []string{"set", "optimization.download." + field, strings.TrimSpace(value)})
}
