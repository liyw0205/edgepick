package paths

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/liyw0205/edgepick/internal/store"
)

func DefaultDataDir() (string, error) {
	home, _ := os.UserHomeDir()
	return defaultDataDir(runtime.GOOS, os.Geteuid(), home, os.Getenv("XDG_DATA_HOME"))
}

func defaultDataDir(goos string, uid int, home, xdg string) (string, error) {
	if goos != "linux" {
		return filepath.Abs(".cfip")
	}
	if uid == 0 {
		return "/var/lib/edgepick", nil
	}
	if filepath.IsAbs(xdg) {
		return filepath.Join(xdg, "edgepick"), nil
	}
	if home == "" || !filepath.IsAbs(home) {
		return "", errors.New("cannot determine the home directory; specify --data-dir")
	}
	return filepath.Join(home, ".local", "share", "edgepick"), nil
}

// Refuse to silently create a second identity when an old installation is found.
func CheckLegacy(destination string) error {
	if _, err := os.Stat(filepath.Join(destination, "config.json")); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	candidates := []string{".cfip"}
	if executable, err := os.Executable(); err == nil {
		base := filepath.Dir(executable)
		candidates = append(candidates, filepath.Join(base, ".cfip"), filepath.Join(filepath.Dir(base), ".cfip"))
	}
	for _, candidate := range candidates {
		absolute, err := filepath.Abs(candidate)
		if err != nil || absolute == destination {
			continue
		}
		if info, err := os.Stat(filepath.Join(absolute, "config.json")); err == nil && info.Mode().IsRegular() {
			return fmt.Errorf("legacy data found at %s; stop the old service, then run edgepick data migrate --from %q (destination %s), or keep using --data-dir %q", absolute, absolute, destination, absolute)
		}
	}
	return nil
}

// Copy into a new location while preserving the old directory as a backup.
func Migrate(source, destination string) error {
	source, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		return err
	}
	if source == destination || within(source, destination) || within(destination, source) {
		return errors.New("source and destination must not overlap")
	}
	info, err := os.Lstat(filepath.Join(source, "config.json"))
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("source must contain a regular config.json")
	}
	s, err := store.Open(source)
	if err != nil {
		return err
	}
	defer s.Close()
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		return errors.New("destination already exists; migration will not overwrite it")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(destination), ".edgepick-migrate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	err = filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name, err := filepath.Rel(source, path)
		if err != nil || name == "." {
			return err
		}
		if name == "instance.json" || name == "instance.lock" {
			return nil
		}
		if entry.IsDir() {
			return os.MkdirAll(filepath.Join(stage, name), 0700)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to migrate a link or special file: %s", name)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(filepath.Join(stage, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		if err == nil {
			err = out.Sync()
		}
		closeErr := out.Close()
		if err != nil {
			return err
		}
		return closeErr
	})
	if err != nil {
		return err
	}
	return os.Rename(stage, destination)
}

func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !filepath.IsAbs(rel) && (len(rel) < 3 || rel[:3] != ".."+string(filepath.Separator))
}
