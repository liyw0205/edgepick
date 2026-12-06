package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/gofrs/flock"
)

var ErrLocked = errors.New("data directory is owned by another EdgePick instance")

type Store struct {
	Dir  string
	lock *flock.Flock
}

func Open(dir string) (*Store, error) {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(absolute, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("data directory must be a real directory")
	}
	if err = os.Chmod(absolute, 0700); err != nil {
		return nil, err
	}
	l := flock.New(filepath.Join(absolute, "instance.lock"))
	ok, err := l.TryLock()
	if err != nil {
		return nil, fmt.Errorf("lock data directory: %w", err)
	}
	if !ok {
		return nil, ErrLocked
	}
	return &Store{Dir: absolute, lock: l}, nil
}

func (s *Store) Close() error { return s.lock.Close() }

func (s *Store) Path(name string) string { return filepath.Join(s.Dir, name) }

func safeName(name string) bool {
	return name != "" && !filepath.IsAbs(name) && name != "." &&
		name != ".." && !strings.HasPrefix(filepath.Clean(name), ".."+string(filepath.Separator))
}

func (s *Store) checkPath(name string, includeTarget bool) error {
	if !safeName(name) {
		return errors.New("invalid storage path")
	}
	parts := strings.Split(filepath.Clean(name), string(filepath.Separator))
	current, limit := s.Dir, len(parts)
	if !includeTarget {
		limit--
	}
	for i := 0; i < limit; i++ {
		current = filepath.Join(current, parts[i])
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("symbolic link in storage path")
		}
		if i < limit-1 && !info.IsDir() {
			return errors.New("non-directory storage parent")
		}
	}
	return nil
}

func (s *Store) ReadJSON(name string, dst any) error {
	if err := s.checkPath(name, true); err != nil {
		return err
	}
	f, err := os.Open(s.Path(name))
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 64<<20+1))
	if err != nil {
		return err
	}
	if len(data) > 64<<20 {
		return errors.New("stored document exceeds size limit")
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("decode %s: %w", name, err)
	}
	return nil
}

func (s *Store) Read(name string, limit int64) ([]byte, error) {
	if err := s.checkPath(name, true); err != nil {
		return nil, err
	}
	f, err := os.Open(s.Path(name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("storage entry must be a regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("stored file exceeds size limit")
	}
	return b, err
}

func (s *Store) Remove(name string) error {
	if err := s.checkPath(name, true); err != nil {
		return err
	}
	if err := os.Remove(s.Path(name)); err != nil {
		return err
	}
	return syncDir(filepath.Dir(s.Path(name)))
}

func (s *Store) RemoveTree(name string) error {
	if err := s.checkPath(name, true); err != nil {
		return err
	}
	root := s.Path(name)
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("storage entry must be a real directory")
	}
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New("symbolic link in storage tree")
		}
		if !entry.IsDir() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return errors.New("unsupported file in storage tree")
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := os.RemoveAll(root); err != nil {
		return err
	}
	return syncDir(filepath.Dir(root))
}

func (s *Store) WriteJSON(name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if len(data)+1 > 64<<20 {
		return errors.New("stored document exceeds size limit")
	}
	return s.Write(name, append(data, '\n'))
}

func (s *Store) Write(name string, data []byte) error {
	if err := s.checkPath(name, true); err != nil {
		return err
	}
	target := s.Path(name)
	if info, err := os.Lstat(target); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return errors.New("refusing to overwrite a symbolic link")
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(parent, ".write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = replace(f.Name(), target); err != nil {
		return err
	}
	return syncDir(parent)
}

func Secret() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
