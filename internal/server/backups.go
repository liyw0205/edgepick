package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/backup"
)

func backupFailure(w http.ResponseWriter, err error) {
	status := http.StatusUnprocessableEntity
	if errors.Is(err, backup.ErrFull) || errors.Is(err, app.ErrConflict) || errors.Is(err, app.ErrBackupBusy) {
		status = http.StatusConflict
	}
	if errors.Is(err, os.ErrNotExist) {
		status = http.StatusNotFound
	}
	if errors.Is(err, backup.ErrRollback) {
		status = http.StatusInternalServerError
	}
	fail(w, status, "backup", err.Error())
}

func (s *Server) backupAPI(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if path != "/api/backups" && !strings.HasPrefix(path, "/api/backups/") {
		return false
	}
	if path == "/api/backups" && r.Method == "GET" {
		items, err := s.App.Backups.List()
		if err != nil {
			backupFailure(w, err)
		} else {
			respond(w, 200, map[string]any{"items": items, "limit": backup.Limit, "maxUploadBytes": backup.MaxArchiveBytes})
		}
		return true
	}
	if path == "/api/backups" && r.Method == "POST" {
		item, err := s.App.CreateBackup()
		if err != nil {
			backupFailure(w, err)
		} else {
			respond(w, 201, item)
		}
		return true
	}
	if path == "/api/backups/upload" && r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, backup.MaxArchiveBytes+(64<<10))
		if err := r.ParseMultipartForm(backup.MaxArchiveBytes + (64 << 10)); err != nil {
			fail(w, 400, "upload", "请上传不超过 8 MiB 的 ZIP 压缩包")
			return true
		}
		defer r.MultipartForm.RemoveAll()
		if len(r.MultipartForm.File) != 1 || len(r.MultipartForm.File["file"]) != 1 || len(r.MultipartForm.Value) != 0 {
			fail(w, 400, "upload", "只允许上传一个 file 压缩包")
			return true
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			fail(w, 400, "upload", "请选择备份压缩包")
			return true
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, backup.MaxArchiveBytes+1))
		if err != nil || len(data) > backup.MaxArchiveBytes {
			fail(w, 413, "upload", "备份压缩包超过 8 MiB 上限")
			return true
		}
		item, err := s.App.Backups.Save(data)
		if err != nil {
			backupFailure(w, err)
		} else {
			respond(w, 201, item)
		}
		return true
	}
	parts := strings.Split(strings.TrimPrefix(path, "/api/backups/"), "/")
	if len(parts) == 1 && r.Method == "DELETE" {
		if err := s.App.Backups.Delete(parts[0]); err != nil {
			backupFailure(w, err)
		} else {
			respond(w, 200, map[string]bool{"ok": true})
		}
		return true
	}
	if len(parts) == 2 && parts[1] == "download" && r.Method == "GET" {
		data, _, err := s.App.Backups.Read(parts[0])
		if err != nil {
			backupFailure(w, err)
		} else {
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="edgepick-%s.zip"`, parts[0]))
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			_, _ = w.Write(data)
		}
		return true
	}
	if len(parts) == 2 && parts[1] == "restore" && r.Method == "POST" {
		var body struct {
			ConfigRevision int64 `json:"configRevision"`
		}
		if !decode(w, r, &body) {
			return true
		}
		restart, err := s.App.RestoreBackup(parts[0], body.ConfigRevision)
		if err != nil {
			backupFailure(w, err)
		} else {
			respond(w, 200, map[string]any{"ok": true, "config": s.App.PublicConfig(), "restartRequired": restart})
		}
		return true
	}
	fail(w, 404, "not_found", "backup endpoint not found")
	return true
}
