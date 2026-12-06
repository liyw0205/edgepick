package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/liyw0205/edgepick/internal/backup"
	"github.com/liyw0205/edgepick/internal/service"
)

const backupUsage = "usage: backup list|create [--output PATH]|upload PATH [--restore --yes]|download ID --output PATH|restore ID --yes|delete ID --yes"

func backupCommand(dir string, args []string) error {
	if len(args) == 0 {
		return errors.New(backupUsage)
	}
	action, rest := args[0], args[1:]
	value := ""
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		value, rest = rest[0], rest[1:]
	}
	f := flag.NewFlagSet("backup "+action, flag.ContinueOnError)
	output := f.String("output", "", "download ZIP to a new file")
	restore := f.Bool("restore", false, "restore after upload")
	yes := f.Bool("yes", false, "confirm restore/delete")
	if err := f.Parse(rest); err != nil {
		return err
	}
	if f.NArg() != 0 || (action != "list" && action != "create" && action != "upload" && action != "download" && action != "restore" && action != "delete") || (action != "create" && action != "list" && value == "") || ((action == "create" || action == "list") && value != "") || (action == "download" && *output == "") || (*restore && action != "upload") || (*output != "" && action != "create" && action != "download") {
		return errors.New(backupUsage)
	}
	if (action == "restore" || action == "delete" || *restore) && !*yes {
		return errors.New("恢复将替换主配置、订阅密钥和定时计划；删除不可撤销。确认请加 --yes")
	}
	c, err := service.Start(dir)
	if err != nil {
		return err
	}
	path := "/api/backups/" + url.PathEscape(value)
	var data []byte
	switch action {
	case "list":
		data, err = c.Request("GET", "/api/backups", nil)
	case "create":
		data, err = c.Request("POST", "/api/backups", nil)
	case "delete":
		data, err = c.Request("DELETE", path, nil)
	case "restore":
		return restoreBackup(c, value)
	case "download":
		return downloadBackup(c, value, *output)
	case "upload":
		file, err := os.Open(value)
		if err != nil {
			return err
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > backup.MaxArchiveBytes {
			return errors.New("请选择不超过 8 MiB 的备份 ZIP 文件")
		}
		var b bytes.Buffer
		writer := multipart.NewWriter(&b)
		part, err := writer.CreateFormFile("file", filepath.Base(value))
		if err != nil {
			return err
		}
		if _, err := io.Copy(part, io.LimitReader(file, backup.MaxArchiveBytes+1)); err != nil {
			return err
		}
		if err := writer.Close(); err != nil {
			return err
		}
		data, err = c.RequestReader("POST", "/api/backups/upload", &b, writer.FormDataContentType())
	}
	if err != nil {
		return err
	}
	pretty(data)
	if action == "create" || action == "upload" {
		var item backup.Item
		if err := json.Unmarshal(data, &item); err != nil {
			return err
		}
		if *output != "" {
			return downloadBackup(c, item.ID, *output)
		}
		if *restore {
			return restoreBackup(c, item.ID)
		}
	}
	return nil
}

func restoreBackup(c *service.Client, id string) error {
	data, err := c.Request("GET", "/api/config", nil)
	if err != nil {
		return err
	}
	var cfg struct{ Revision int64 }
	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	data, err = c.Request("POST", "/api/backups/"+url.PathEscape(id)+"/restore", map[string]any{"configRevision": cfg.Revision})
	if err == nil {
		pretty(data)
		fmt.Println("配置已恢复，请重新生成订阅；监听地址变更需重启。")
	}
	return err
}

func downloadBackup(c *service.Client, id, output string) error {
	data, err := c.Request("GET", "/api/backups/"+url.PathEscape(id)+"/download", nil)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(output)
		return errors.Join(writeErr, closeErr)
	}
	fmt.Println("压缩包已保存:", output)
	return nil
}

func backupMenu(dir string, reader *bufio.Reader) error {
	fmt.Print("备份操作 (list/create/upload/download/restore/delete): ")
	action, _ := reader.ReadString('\n')
	action = strings.TrimSpace(action)
	args := []string{action}
	restoreAfterUpload := false
	if action != "create" && action != "list" {
		fmt.Print("备份 ID（upload 输入本地 ZIP 路径）: ")
		value, _ := reader.ReadString('\n')
		args = append(args, strings.TrimSpace(value))
	}
	if action == "create" || action == "download" {
		fmt.Print("压缩包保存路径（create 可留空仅在服务器保存）: ")
		output, _ := reader.ReadString('\n')
		if output = strings.TrimSpace(output); output != "" {
			args = append(args, "--output", output)
		}
	}
	if action == "upload" {
		fmt.Print("上传后恢复? [y/N]: ")
		value, _ := reader.ReadString('\n')
		if strings.EqualFold(strings.TrimSpace(value), "y") {
			args = append(args, "--restore")
			restoreAfterUpload = true
		}
	}
	if action == "restore" || action == "delete" || restoreAfterUpload {
		fmt.Print("确认操作? 恢复会替换配置与订阅密钥，删除不可撤销 [y/N]: ")
		value, _ := reader.ReadString('\n')
		if !strings.EqualFold(strings.TrimSpace(value), "y") {
			return nil
		}
		args = append(args, "--yes")
	}
	return backupCommand(dir, args)
}
