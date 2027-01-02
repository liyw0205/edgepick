package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func releaseFixture(t *testing.T) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	version, commit := "v0.1.1", strings.Repeat("a", 40)
	manifest := struct {
		Version   string            `json:"version"`
		Commit    string            `json:"commit"`
		Artifacts map[string]string `json:"artifacts"`
	}{Version: version, Commit: commit, Artifacts: map[string]string{}}
	var sums strings.Builder
	for _, name := range files {
		target := strings.TrimSuffix(strings.TrimPrefix(name, "edgepick-"), ".zip")
		if strings.HasSuffix(name, "-signed.apk") {
			target = "android-arm64"
		} else {
			target = strings.TrimSuffix(target, "-gui")
		}
		metadata, err := json.Marshal(map[string]string{"version": version, "target": target, "commit": commit})
		if err != nil {
			t.Fatal(err)
		}
		var archive bytes.Buffer
		writer := zip.NewWriter(&archive)
		entry, err := writer.Create("BUILD-METADATA.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = entry.Write(metadata); err != nil {
			t.Fatal(err)
		}
		if err = writer.Close(); err != nil {
			t.Fatal(err)
		}
		data := archive.Bytes()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(data)
		hash := hex.EncodeToString(digest[:])
		manifest.Artifacts[name] = hash
		fmt.Fprintf(&sums, "%s  %s\n", hash, name)
	}
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums.String()), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	return dir, version, commit
}

func TestCheckValidatesManifestAndArtifactBytes(t *testing.T) {
	dir, version, commit := releaseFixture(t)
	if err := check(dir, version, commit); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, files[0]), []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := check(dir, version, commit); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("tampered artifact accepted: %v", err)
	}
}

func TestCheckRejectsUnexpectedVersionAndCommit(t *testing.T) {
	dir, version, commit := releaseFixture(t)
	if err := check(dir, "v0.1.0-rc.34", commit); err == nil {
		t.Fatal("non-final version accepted")
	}
	if err := check(dir, version, "unknown"); err == nil {
		t.Fatal("short commit accepted")
	}
}
