// release-check validates a locally collected EdgePick release set.
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var files = []string{
	"edgepick-linux-amd64.zip", "edgepick-linux-arm64.zip", "edgepick-linux-armv7.zip",
	"edgepick-android-arm64-termux.zip", "edgepick-windows-amd64.zip", "edgepick-windows-arm64.zip",
	"edgepick-darwin-amd64.zip", "edgepick-darwin-arm64.zip",
	"edgepick-windows-amd64-gui.zip", "edgepick-windows-arm64-gui.zip",
	"edgepick-android-arm64-signed.apk",
}

func main() {
	dir := flag.String("dir", ".", "release artifact directory")
	version := flag.String("version", "", "expected release version")
	commit := flag.String("commit", "", "expected full Git commit")
	flag.Parse()
	if err := check(*dir, *version, *commit); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("validated %d artifacts, version %s, commit %s\n", len(files), *version, *commit)
}

func check(dir, version, commit string) error {
	if !regexp.MustCompile(`^v\d+\.\d+\.\d+$`).MatchString(version) { return fmt.Errorf("unexpected version %q (want a stable vMAJOR.MINOR.PATCH release)", version) }
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(commit) { return fmt.Errorf("invalid full commit %q", commit) }
	var manifest struct {
		Version string `json:"version"`
		Commit string `json:"commit"`
		Artifacts map[string]string `json:"artifacts"`
	}
	manifestData, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil { return fmt.Errorf("read manifest.json: %w", err) }
	if err = json.Unmarshal(manifestData, &manifest); err != nil { return fmt.Errorf("parse manifest.json: %w", err) }
	if manifest.Version != version || manifest.Commit != commit || len(manifest.Artifacts) != len(files) { return fmt.Errorf("manifest version, commit, or artifact set mismatch") }
	data, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil { return fmt.Errorf("read SHA256SUMS: %w", err) }
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != len(files) { return fmt.Errorf("SHA256SUMS has %d entries, want %d", len(lines), len(files)) }
	for i, name := range files {
		fields := strings.Fields(lines[i])
		if len(fields) != 2 || fields[1] != name || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(fields[0]) {
			return fmt.Errorf("invalid checksum line %d", i+1)
		}
		f, err := os.Open(filepath.Join(dir, name)); if err != nil { return fmt.Errorf("open %s: %w", name, err) }
		info, err := f.Stat(); if err != nil { f.Close(); return err }
		if !info.Mode().IsRegular() || info.Size() == 0 { f.Close(); return fmt.Errorf("%s is empty or not regular", name) }
		h := sha256.New()
		if _, err = io.Copy(h, f); err != nil { f.Close(); return err }; f.Close()
		if fmt.Sprintf("%x", h.Sum(nil)) != fields[0] { return fmt.Errorf("checksum mismatch: %s", name) }
		if manifest.Artifacts[name] != fields[0] { return fmt.Errorf("manifest checksum mismatch: %s", name) }
		if err := checkEmbeddedMetadata(filepath.Join(dir, name), name, version, commit); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func checkEmbeddedMetadata(path, name, version, commit string) error {
	z, err := zip.OpenReader(path)
	if err != nil { return fmt.Errorf("cannot open archive: %w", err) }
	defer z.Close()
	var metadata struct {
		Version string `json:"version"`
		Target string `json:"target"`
		Commit string `json:"commit"`
	}
	found := false
	for _, file := range z.File {
		if filepath.Base(file.Name) != "BUILD-METADATA.json" { continue }
		if found { return fmt.Errorf("duplicate build metadata") }
		found = true
		reader, err := file.Open()
		if err != nil { return err }
		data, readErr := io.ReadAll(io.LimitReader(reader, 4097))
		_ = reader.Close()
		if readErr != nil { return readErr }
		if len(data) > 4096 { return fmt.Errorf("build metadata too large") }
		if err := json.Unmarshal(data, &metadata); err != nil { return err }
	}
	if !found { return fmt.Errorf("embedded build metadata missing") }
	wantTarget := strings.TrimSuffix(strings.TrimPrefix(name, "edgepick-"), ".zip")
	if strings.HasSuffix(name, "-signed.apk") {
		wantTarget = "android-arm64"
	} else {
		wantTarget = strings.TrimSuffix(wantTarget, "-gui")
	}
	if metadata.Version != version || metadata.Commit != commit || metadata.Target != wantTarget {
		return fmt.Errorf("embedded version, target or source commit mismatch")
	}
	return nil
}
