package backup

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/scheduler"
	"github.com/liyw0205/edgepick/internal/store"
	"github.com/liyw0205/edgepick/internal/subscription"
)

const Limit = 5
const MaxArchiveBytes = 8 << 20
const MaxSettingsBytes = 16 << 20

var ErrFull = errors.New("最多保存 5 个备份，请先删除旧备份")
var ErrInvalid = errors.New("无效的 EdgePick 配置备份压缩包")
var idPattern = regexp.MustCompile(`^[a-f0-9]{24}$`)

type Document struct {
	Format        string                      `json:"format"`
	FormatVersion int                         `json:"formatVersion"`
	CreatedAt     time.Time                   `json:"createdAt"`
	Version       string                      `json:"version"`
	Config        config.Config               `json:"config"`
	Subscriptions []subscription.Subscription `json:"subscriptions"`
	Schedules     []scheduler.Schedule        `json:"schedules"`
}

type Item struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	CreatedAt         time.Time `json:"createdAt"`
	Size              int       `json:"size"`
	Version           string    `json:"version"`
	SubscriptionCount int       `json:"subscriptionCount"`
	ScheduleCount     int       `json:"scheduleCount"`
}

type Manager struct {
	mu    sync.Mutex
	store *store.Store
}

func New(s *store.Store) *Manager { return &Manager{store: s} }

func (d Document) Validate() error {
	if d.Format != "edgepick-config" || d.FormatVersion != 1 || d.CreatedAt.IsZero() || len(d.Version) > 128 || strings.ContainsAny(d.Version, "\r\n\x00") {
		return ErrInvalid
	}
	if err := d.Config.Validate(); err != nil {
		return fmt.Errorf("备份主配置无效: %w", err)
	}
	if err := subscription.ValidateSettings(d.Subscriptions); err != nil {
		return fmt.Errorf("备份订阅配置无效: %w", err)
	}
	if err := scheduler.ValidateSettings(d.Schedules, time.Now()); err != nil {
		return fmt.Errorf("备份定时配置无效: %w", err)
	}
	return nil
}

func Encode(d Document) ([]byte, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil || len(data) > MaxSettingsBytes {
		return nil, errors.New("备份配置超过 16 MiB 上限")
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	h := &zip.FileHeader{Name: "settings.json", Method: zip.Deflate}
	h.SetMode(0600)
	h.SetModTime(d.CreatedAt)
	f, err := w.CreateHeader(h)
	if err == nil {
		_, err = f.Write(data)
	}
	if closeErr := w.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	if b.Len() > MaxArchiveBytes {
		return nil, errors.New("备份压缩包超过 8 MiB 上限")
	}
	return b.Bytes(), nil
}

func Decode(data []byte) (Document, error) {
	// Backups from older releases may omit fields that now have stable defaults.
	// Decode over Default so an omitted field keeps its current default instead
	// of being treated as an explicitly invalid zero value.
	d := Document{Config: config.Default()}
	if len(data) == 0 || len(data) > MaxArchiveBytes {
		return d, ErrInvalid
	}
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(r.File) != 1 {
		return d, ErrInvalid
	}
	f := r.File[0]
	if f.Name != "settings.json" || !f.Mode().IsRegular() || f.UncompressedSize64 > MaxSettingsBytes || f.Flags&1 != 0 {
		return d, ErrInvalid
	}
	reader, err := f.Open()
	if err != nil {
		return d, ErrInvalid
	}
	b, err := io.ReadAll(io.LimitReader(reader, MaxSettingsBytes+1))
	closeErr := reader.Close()
	if err != nil || closeErr != nil || len(b) > MaxSettingsBytes {
		return d, ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil || decoder.Decode(new(any)) != io.EOF {
		return d, ErrInvalid
	}
	if err := d.Validate(); err != nil {
		return d, err
	}
	return d, nil
}

func item(id string, d Document, size int) Item {
	return Item{ID: id, Name: "edgepick-" + d.CreatedAt.UTC().Format("20060102T150405") + "-" + id + ".zip", CreatedAt: d.CreatedAt, Size: size, Version: d.Version, SubscriptionCount: len(d.Subscriptions), ScheduleCount: len(d.Schedules)}
}

func (m *Manager) files() ([]os.DirEntry, error) {
	// Read a child through Store first to reject a symlinked backup directory.
	if _, err := m.store.Read("backups/.check", 1); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	files, err := os.ReadDir(m.store.Path("backups"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return files, err
}

func (m *Manager) List() ([]Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	files, err := m.files()
	if err != nil {
		return nil, err
	}
	items := []Item{}
	for _, f := range files {
		id := strings.TrimSuffix(f.Name(), ".zip")
		if !strings.HasSuffix(f.Name(), ".zip") || !idPattern.MatchString(id) {
			continue
		}
		b, err := m.read(id)
		if err != nil {
			return nil, err
		}
		d, err := Decode(b)
		if err != nil {
			return nil, fmt.Errorf("备份 %s 已损坏: %w", id, err)
		}
		items = append(items, item(id, d, len(b)))
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].ID < items[j].ID
		}
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})
	return items, nil
}

func (m *Manager) Save(data []byte) (Item, error) {
	d, err := Decode(data)
	if err != nil {
		return Item{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	files, err := m.files()
	if err != nil {
		return Item{}, err
	}
	count := 0
	for _, f := range files {
		if strings.HasSuffix(f.Name(), ".zip") && idPattern.MatchString(strings.TrimSuffix(f.Name(), ".zip")) {
			count++
		}
	}
	if count >= Limit {
		return Item{}, ErrFull
	}
	id := store.Secret()[:24]
	if err := m.store.Write("backups/"+id+".zip", data); err != nil {
		return Item{}, err
	}
	return item(id, d, len(data)), nil
}

func (m *Manager) read(id string) ([]byte, error) {
	if !idPattern.MatchString(id) {
		return nil, os.ErrNotExist
	}
	return m.store.Read("backups/"+id+".zip", MaxArchiveBytes)
}

func (m *Manager) Read(id string) ([]byte, Document, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.read(id)
	if err != nil {
		return nil, Document{}, err
	}
	d, err := Decode(b)
	return b, d, err
}

func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !idPattern.MatchString(id) {
		return os.ErrNotExist
	}
	return m.store.Remove("backups/" + id + ".zip")
}
