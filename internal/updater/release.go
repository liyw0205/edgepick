package updater

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const Repository = "liyw0205/edgepick"
const maxArchive = 128 << 20

var releaseTransport = http1Transport(http.DefaultTransport.(*http.Transport))

func http1Transport(base *http.Transport) *http.Transport {
	transport := base.Clone()
	// Sequential release requests do not need multiplexing; some peers reset HTTP/2 streams.
	transport.Protocols = new(http.Protocols)
	transport.Protocols.SetHTTP1(true)
	transport.ForceAttemptHTTP2 = false
	transport.TLSNextProto = nil
	if transport.TLSClientConfig != nil {
		transport.TLSClientConfig.NextProtos = []string{"http/1.1"}
	}
	return transport
}

type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}
type Release struct {
	Tag         string    `json:"tag_name"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	Notes       string    `json:"body"`
	URL         string    `json:"html_url"`
	Assets      []Asset   `json:"assets"`
	PublishedAt time.Time `json:"published_at"`
}
type Source struct {
	Client  *http.Client
	APIBase string
	// AllowURL is only overridden by local fixture tests, never by configuration.
	AllowURL func(string) bool
	Settings Settings
	ProbeURL string
}

func NativeTarget() string {
	if runtime.GOOS == "android" && runtime.GOARCH == "arm64" {
		return "android-arm64-termux"
	}
	if runtime.GOOS == "linux" && runtime.GOARCH == "arm" {
		return "linux-armv7"
	}
	return runtime.GOOS + "-" + runtime.GOARCH
}
func SupportedTarget(target string) bool {
	switch target {
	case "linux-amd64", "linux-arm64", "linux-armv7", "android-arm64-termux", "windows-amd64", "windows-arm64", "darwin-amd64", "darwin-arm64":
		return true
	}
	return false
}
func validTag(tag string) bool {
	return len(tag) <= 64 && semver.IsValid(tag) && semver.Canonical(tag) != "" && !strings.ContainsAny(tag, "/\\")
}
func officialURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	return u.Hostname() == "api.github.com" || u.Hostname() == "github.com" || u.Hostname() == "release-assets.githubusercontent.com" || u.Hostname() == "objects.githubusercontent.com"
}
func (s Source) allowed(raw string) bool {
	if s.AllowURL != nil {
		return s.AllowURL(raw)
	}
	return officialURL(raw)
}
func (s Source) request(ctx context.Context, raw string) (*http.Response, error) {
	return s.requestMethod(ctx, http.MethodGet, raw)
}

func (s Source) requestMethod(ctx context.Context, method, raw string) (*http.Response, error) {
	if !s.allowed(raw) {
		return nil, errors.New("release URL is not an allowed GitHub HTTPS endpoint")
	}
	option, err := s.Settings.Resolve()
	if err != nil {
		return nil, err
	}
	mirror, _ := url.Parse(option.rewrite("https://github.com/" + Repository))
	allowed := func(raw string) bool {
		if s.allowed(raw) {
			return true
		}
		u, err := url.Parse(raw)
		return option.Prefix != "" && err == nil && u.Scheme == "https" && u.User == nil && u.Host == mirror.Host
	}
	client := http.Client{Timeout: 3 * time.Minute, Transport: releaseTransport}
	if s.Client != nil {
		client = *s.Client
		if client.Transport == nil {
			client.Transport = releaseTransport
		} else if base, ok := client.Transport.(*http.Transport); ok {
			transport := http1Transport(base)
			client.Transport = transport
			defer transport.CloseIdleConnections()
		}
	}
	client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !allowed(r.URL.String()) {
			return errors.New("release redirect rejected")
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, method, option.rewrite(raw), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "EdgePick-updater")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("cannot reach release source %s", option.Name)
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("release endpoint returned HTTP %d", resp.StatusCode)
	}
	return resp, nil
}
func (s Source) Fetch(ctx context.Context, tag string) (Release, error) {
	ctx, cancel := metadataContext(ctx)
	defer cancel()
	if tag == "" && s.Settings.Channel == "prerelease" {
		releases, err := s.List(ctx)
		if err != nil {
			return Release{}, err
		}
		if len(releases) == 0 {
			return Release{}, errors.New("no published releases in the selected channel")
		}
		return releases[0], nil
	}
	base := s.APIBase
	if base == "" {
		base = "https://api.github.com/repos/" + Repository
	}
	endpoint := base + "/releases/latest"
	if tag != "" {
		if !validTag(tag) {
			return Release{}, errors.New("invalid SemVer release tag")
		}
		endpoint = base + "/releases/tags/" + url.PathEscape(tag)
	}
	var r Release
	err := s.metadata(ctx, endpoint, &r)
	if err != nil {
		if tag == "" && strings.Contains(err.Error(), "HTTP 404") {
			return Release{}, errors.New("no stable release published; select the prerelease channel")
		}
		return Release{}, err
	}
	if !validTag(r.Tag) || r.Draft || tag != "" && tag != r.Tag || tag == "" && r.Prerelease {
		return r, errors.New("release tag or channel mismatch")
	}
	return r, nil
}

func (s Source) List(ctx context.Context) ([]Release, error) {
	ctx, cancel := metadataContext(ctx)
	defer cancel()
	base := s.APIBase
	if base == "" {
		base = "https://api.github.com/repos/" + Repository
	}
	var releases []Release
	if err := s.metadata(ctx, base+"/releases?per_page=100", &releases); err != nil {
		return nil, err
	}
	out := []Release{}
	for _, r := range releases {
		if !r.Draft && validTag(r.Tag) && (s.Settings.Channel != "stable" || !r.Prerelease && semver.Prerelease(r.Tag) == "") {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return semver.Compare(out[i].Tag, out[j].Tag) > 0 })
	return out, nil
}

type downloadWriter struct {
	writer            io.Writer
	downloaded, total int64
	progress          func(int64, int64)
}

func (w *downloadWriter) Write(p []byte) (int, error) {
	n, err := w.writer.Write(p)
	w.downloaded += int64(n)
	w.progress(w.downloaded, w.total)
	return n, err
}

func (s Source) download(ctx context.Context, raw, dest string, limit, sizeHint int64, progress func(int64, int64)) error {
	resp, err := s.request(ctx, raw)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.ContentLength > limit {
		return errors.New("release download exceeds size limit")
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	var writer io.Writer = f
	if progress != nil {
		total := sizeHint
		if resp.ContentLength > 0 {
			total = resp.ContentLength
		}
		if total < 0 {
			total = 0
		}
		progress(0, total)
		writer = &downloadWriter{writer: f, total: total, progress: progress}
	}
	n, err := io.Copy(writer, io.LimitReader(resp.Body, limit+1))
	if err == nil && n > limit {
		err = errors.New("release download exceeds size limit")
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
func digestFile(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func checksum(data []byte, name string) (string, error) {
	value := ""
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != name {
			continue
		}
		b, err := hex.DecodeString(fields[0])
		if err != nil || len(b) != sha256.Size || value != "" {
			return "", errors.New("invalid or duplicate archive checksum")
		}
		value = strings.ToLower(fields[0])
	}
	if value == "" {
		return "", errors.New("archive checksum is missing")
	}
	return value, nil
}
func (s Source) Stage(ctx context.Context, r Release, target, dir string) (string, string, error) {
	return s.stage(ctx, r, target, dir, nil)
}

func (s Source) stage(ctx context.Context, r Release, target, dir string, progress func(int64, int64), verifying ...func() error) (string, string, error) {
	assetName := "edgepick-" + target + ".zip"
	var archive, sums *Asset
	for i := range r.Assets {
		a := &r.Assets[i]
		if a.Name == assetName {
			if archive != nil {
				return "", "", errors.New("duplicate platform asset")
			}
			archive = a
		}
		if a.Name == "SHA256SUMS" {
			if sums != nil {
				return "", "", errors.New("duplicate checksum asset")
			}
			sums = a
		}
	}
	if archive == nil || sums == nil || archive.Size > maxArchive {
		return "", "", errors.New("release is missing this platform package or checksums")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", "", err
	}
	sumPath := filepath.Join(dir, "SHA256SUMS")
	zipPath := filepath.Join(dir, assetName)
	if progress != nil {
		progress(0, max(0, archive.Size))
	}
	if err := s.download(ctx, sums.URL, sumPath, 64<<10, 0, nil); err != nil {
		return "", "", err
	}
	sumData, err := os.ReadFile(sumPath)
	if err != nil {
		return "", "", err
	}
	want, err := checksum(sumData, assetName)
	if err != nil {
		return "", "", err
	}
	if err = s.download(ctx, archive.URL, zipPath, maxArchive, archive.Size, progress); err != nil {
		return "", "", err
	}
	if len(verifying) > 0 {
		if err = verifying[0](); err != nil {
			return "", "", err
		}
	}
	got, err := digestFile(zipPath)
	if err != nil || got != want {
		return "", "", errors.New("release archive SHA-256 mismatch")
	}
	staged, err := Extract(zipPath, dir, target, r.Tag)
	if err != nil {
		return "", "", err
	}
	hash, err := digestFile(staged)
	return staged, hash, err
}

func Extract(archive, dir, target, tag string) (string, error) {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return "", errors.New("invalid release zip")
	}
	defer reader.Close()
	if len(reader.File) > 512 {
		return "", errors.New("release contains too many entries")
	}
	binary := "bin/edgepick"
	if strings.HasPrefix(target, "windows-") {
		binary += ".exe"
	}
	var executable, version *zip.File
	seen := map[string]bool{}
	var total uint64
	for _, file := range reader.File {
		name := strings.TrimSuffix(file.Name, "/")
		clean := path.Clean(name)
		if name == "" || clean != name || path.IsAbs(name) || strings.ContainsAny(name, "\\:\x00") || strings.HasPrefix(name, "../") || seen[name] || file.Mode()&os.ModeSymlink != 0 || file.Mode()&os.ModeType != 0 && !file.FileInfo().IsDir() {
			return "", errors.New("unsafe release entry")
		}
		seen[name] = true
		if strings.HasPrefix(name, "doc/") || name == "doc" || strings.HasPrefix(name, "docs/") || name == "docs" || strings.Contains(name, ".cfip") || strings.HasPrefix(name, ".env") {
			return "", errors.New("release contains private files")
		}
		total += file.UncompressedSize64
		if total > 256<<20 || file.UncompressedSize64 > maxArchive {
			return "", errors.New("uncompressed release exceeds limit")
		}
		if name == binary {
			executable = file
		}
		if name == "VERSION" {
			version = file
		}
	}
	if executable == nil || version == nil {
		return "", errors.New("release binary or VERSION is missing")
	}
	v, err := version.Open()
	if err != nil {
		return "", err
	}
	data, err := io.ReadAll(io.LimitReader(v, 256))
	v.Close()
	if err != nil || strings.TrimSpace(string(data)) != tag {
		return "", errors.New("release VERSION does not match tag")
	}
	destination := filepath.Join(dir, "new-edgepick")
	if strings.HasPrefix(target, "windows-") {
		destination += ".exe"
	}
	src, err := executable.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()
	dest, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(dest, src)
	if err == nil {
		err = dest.Sync()
	}
	closeErr := dest.Close()
	if err != nil {
		return "", err
	}
	return destination, closeErr
}
