package main

import (
	"os"
	"testing"
)

func TestBackupInvalidArgumentsDoNotInitializeData(t *testing.T) {
	for _, args := range [][]string{nil, {"unknown"}, {"restore"}, {"restore", "abc"}, {"delete", "abc"}, {"upload", "fixture.zip", "--restore"}, {"download", "abc"}, {"list", "extra"}, {"create", "--restore"}, {"list", "--output", "out.zip"}, {"list", "--yes", "extra"}} {
		dir := t.TempDir() + "/not-created"
		if err := backupCommand(dir, args); err == nil {
			t.Fatal("invalid args accepted", args)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal("invalid command initialized data", args)
		}
	}
}
