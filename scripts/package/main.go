package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/liyw0205/edgepick/internal/updater"
)

func main() {
	target := flag.String("target", "", "release target")
	output := flag.String("output", "dist", "output directory")
	check := flag.String("check", "", "check an existing archive")
	flag.Parse()
	if err := run(*target, *output, *check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(target, output, check string) error {
	if !updater.SupportedTarget(target) {
		return errors.New("unsupported release target")
	}
	versionData, err := os.ReadFile("VERSION")
	if err != nil {
		return err
	}
	version := strings.TrimSpace(string(versionData))
	if check != "" {
		return checkPackage(check, target, version)
	}
	if os.Getenv("GITHUB_REF_TYPE") == "tag" {
		if os.Getenv("GITHUB_REF_NAME") != version {
			return errors.New("tag must match VERSION")
		}
		if info, err := os.Stat("changes/" + version + ".md"); err != nil || info.Size() == 0 {
			return errors.New("release notes missing")
		}
	}
	if err = os.MkdirAll(output, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp("build", "package-"+target+"-")
	if err != nil {
		if os.IsNotExist(err) {
			if err = os.MkdirAll("build", 0755); err == nil {
				stage, err = os.MkdirTemp("build", "package-"+target+"-")
			}
		}
		if err != nil {
			return err
		}
	}
	defer os.RemoveAll(stage)
	binary := "edgepick"
	if strings.HasPrefix(target, "windows-") {
		binary += ".exe"
	}
	if err = os.MkdirAll(filepath.Join(stage, "bin"), 0755); err != nil {
		return err
	}
	parts := strings.Split(target, "-")
	goos, goarch := parts[0], parts[1]
	if goarch == "armv7" {
		goarch = "arm"
	}
	commit := os.Getenv("GITHUB_SHA")
	if commit == "" {
		b, _ := exec.Command("git", "rev-parse", "HEAD").Output()
		commit = strings.TrimSpace(string(b))
	}
	args := []string{"build", "-trimpath", "-ldflags", fmt.Sprintf("-s -w -X main.version=%s -X main.target=%s -X main.commit=%s -X main.buildTime=%s", version, target, commit, time.Now().UTC().Format(time.RFC3339)), "-o", filepath.Join(stage, "bin", binary)}
	if goos == "android" {
		args = append(args, "-buildmode=pie")
	}
	args = append(args, "./cmd/edgepick")
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch, "GOARM=7")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err = cmd.Run(); err != nil {
		return err
	}
	files := map[string]string{"VERSION": "VERSION", "README.md": "README.md", "LICENSE": "LICENSE", "THIRD_PARTY_NOTICES.md": "docs/THIRD_PARTY_NOTICES.md", "config.example.json": "config.example.json"}
	ext := "sh"
	if goos == "windows" {
		ext = "ps1"
	}
	for _, name := range []string{"start", "stop", "restart", "install", "update", "uninstall"} {
		p := "scripts/" + name + "." + ext
		files[p] = p
	}
	licenses, err := licenseFiles()
	if err != nil {
		return err
	}
	for name, src := range licenses {
		files[name] = src
	}
	for name, src := range files {
		data, e := os.ReadFile(src)
		if e != nil {
			return e
		}
		dest := filepath.Join(stage, filepath.FromSlash(name))
		if e = os.MkdirAll(filepath.Dir(dest), 0755); e != nil {
			return e
		}
		if e = os.WriteFile(dest, data, 0644); e != nil {
			return e
		}
	}
	metadata, err := json.MarshalIndent(struct {
		Version string `json:"version"`
		Target  string `json:"target"`
		Commit  string `json:"commit"`
	}{Version: version, Target: target, Commit: commit}, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(stage, "BUILD-METADATA.json"), append(metadata, '\n'), 0644); err != nil {
		return err
	}
	archive := filepath.Join(output, "edgepick-"+target+".zip")
	f, err := os.Create(archive)
	if err != nil {
		return err
	}
	z := zip.NewWriter(f)
	var names []string
	err = filepath.WalkDir(stage, func(name string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() {
			names = append(names, name)
		}
		return nil
	})
	if err != nil {
		f.Close()
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		rel, _ := filepath.Rel(stage, name)
		entry := filepath.ToSlash(rel)
		header := &zip.FileHeader{Name: entry, Method: zip.Deflate}
		header.SetModTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		header.SetMode(0644)
		if entry == "bin/"+binary || strings.HasSuffix(entry, ".sh") {
			header.SetMode(0755)
		}
		w, e := z.CreateHeader(header)
		if e != nil {
			return e
		}
		data, e := os.ReadFile(name)
		if e != nil {
			return e
		}
		if _, e = w.Write(data); e != nil {
			return e
		}
	}
	if err = z.Close(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = checkPackage(archive, target, version); err != nil {
		return err
	}
	data, err := os.ReadFile(archive)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	return os.WriteFile(archive+".sha256", []byte(fmt.Sprintf("%x  %s\n", sum, filepath.Base(archive))), 0644)
}

func licenseFiles() (map[string]string, error) {
	out := map[string]string{"licenses/Go-LICENSE": "licenses/Go-LICENSE", "licenses/CFPanel-MIT.txt": "licenses/CFPanel-MIT.txt"}
	data, err := exec.Command("go", "list", "-m", "-json", "all").Output()
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	for {
		var m struct {
			Path, Dir string
			Main      bool
		}
		err = d.Decode(&m)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if m.Main || m.Dir == "" {
			continue
		}
		if err = collectLicenses(out, m.Dir, "go-"+strings.ReplaceAll(m.Path, "/", "_")); err != nil {
			return nil, err
		}
	}
	var lock struct {
		Packages map[string]struct {
			Dev bool `json:"dev"`
		} `json:"packages"`
	}
	data, err = os.ReadFile("web/package-lock.json")
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &lock); err != nil {
		return nil, err
	}
	for name, p := range lock.Packages {
		if name == "" || p.Dev {
			continue
		}
		if err = collectLicenses(out, filepath.Join("web", filepath.FromSlash(name)), "npm-"+strings.ReplaceAll(name, "/", "_")); err != nil {
			return nil, err
		}
	}
	return out, nil
}
func collectLicenses(out map[string]string, dir, prefix string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	found := false
	for _, entry := range entries {
		upper := strings.ToUpper(entry.Name())
		if !entry.IsDir() && (strings.HasPrefix(upper, "LICENSE") || strings.HasPrefix(upper, "LICENCE") || strings.HasPrefix(upper, "COPYING") || upper == "NOTICE") {
			out["licenses/"+prefix+"-"+entry.Name()] = filepath.Join(dir, entry.Name())
			found = true
		}
	}
	if !found {
		return fmt.Errorf("dependency license missing: %s", dir)
	}
	return nil
}
func checkPackage(name, target, version string) error {
	z, err := zip.OpenReader(name)
	if err != nil {
		return err
	}
	defer z.Close()
	binary := "bin/edgepick"
	ext := "sh"
	if strings.HasPrefix(target, "windows-") {
		binary += ".exe"
		ext = "ps1"
	}
	allowed := map[string]bool{binary: true, "VERSION": true, "BUILD-METADATA.json": true, "README.md": true, "LICENSE": true, "THIRD_PARTY_NOTICES.md": true, "config.example.json": true}
	for _, name := range []string{"start", "stop", "restart", "install", "update", "uninstall"} {
		allowed["scripts/"+name+"."+ext] = true
	}
	seen := map[string]bool{}
	var metadataFound bool
	for _, f := range z.File {
		if !allowed[f.Name] && !strings.HasPrefix(f.Name, "licenses/") {
			return fmt.Errorf("unexpected package entry %s", f.Name)
		}
		seen[f.Name] = true
		if f.Name == "BUILD-METADATA.json" {
			reader, openErr := f.Open()
			if openErr != nil {
				return openErr
			}
			var metadata struct {
				Version string `json:"version"`
				Target  string `json:"target"`
				Commit  string `json:"commit"`
			}
			decodeErr := json.NewDecoder(reader).Decode(&metadata)
			_ = reader.Close()
			if decodeErr != nil || metadata.Version != version || metadata.Target != target || metadata.Commit == "" {
				return errors.New("package build metadata does not match target or version")
			}
			metadataFound = true
		}
	}
	if !metadataFound {
		return errors.New("package build metadata missing")
	}
	for name := range allowed {
		if !seen[name] {
			return fmt.Errorf("missing package entry %s", name)
		}
	}
	tmp, err := os.MkdirTemp("", "edgepick-package-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	_, err = updater.Extract(name, tmp, target, version)
	return err
}
