package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOwnershipAtomicWriteAndPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Open(dir); !errors.Is(err, ErrLocked) {
		t.Fatalf("expected exclusive owner, got %v", err)
	}
	for _, value := range []string{"first", "second"} {
		if err = s.Write("nested/file", []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(s.Path("nested/file"))
	if err != nil || string(b) != "second" {
		t.Fatalf("replacement failed: %s %v", b, err)
	}
	for _, name := range []string{"../escape", "/absolute", ".."} {
		if err = s.Write(name, []byte("bad")); err == nil {
			t.Fatalf("accepted unsafe name %q", name)
		}
	}
	info, _ := os.Stat(s.Path("nested/file"))
	if info.Mode().Perm() != 0600 {
		t.Errorf("permissions %v", info.Mode())
	}
	if err = os.Symlink(t.TempDir(), s.Path("redirect")); err == nil {
		if err = s.Write("redirect/escape", []byte("bad")); err == nil {
			t.Fatal("write followed a storage symlink")
		}
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = second.Close()
}

func TestRemoveTreeRejectsSymlinksAndRemovesHistoryDirectories(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Write("results/old/snapshot.json", []byte("snapshot")); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveTree("results/old"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Path("results/old")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("history directory still exists: %v", err)
	}
	external := filepath.Join(t.TempDir(), "keep.txt")
	if err := os.WriteFile(external, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s.Path("results/linked"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, s.Path("results/linked/keep.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := s.RemoveTree("results/linked"); err == nil {
		t.Fatal("removed a history directory containing a symlink")
	}
	if data, err := os.ReadFile(external); err != nil || string(data) != "keep" {
		t.Fatalf("external file changed: %q %v", data, err)
	}
}
