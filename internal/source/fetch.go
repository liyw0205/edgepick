package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/store"
)

type Cache struct {
	URL       string    `json:"url"`
	ETag      string    `json:"etag"`
	FetchedAt time.Time `json:"fetchedAt"`
	Content   []byte    `json:"content"`
}
type Fetcher struct {
	Store  *store.Store
	Client *http.Client
}

func (f Fetcher) Load(ctx context.Context, s config.Source, p config.Profile, limit int, seed int64) (Parsed, string, error) {
	if s.Content != "" && s.URL == "" {
		parsed, err := Parse([]byte(s.Content), s, p, limit, seed)
		return parsed, "", err
	}
	client := f.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 5 || r.URL.Scheme != "https" || s.Kind == "official" && r.URL.Hostname() != "www.cloudflare.com" {
				return errors.New("source redirect rejected")
			}
			return nil
		}}
	}
	sum := sha256.Sum256([]byte(s.ID + "\x00" + s.URL))
	path := "sources/" + hex.EncodeToString(sum[:]) + ".json"
	var cached Cache
	cacheErr := f.Store.ReadJSON(path, &cached)
	req, err := http.NewRequestWithContext(ctx, "GET", s.URL, nil)
	if err != nil {
		return Parsed{}, "", err
	}
	if cacheErr == nil && cached.URL == s.URL && cached.ETag != "" {
		req.Header.Set("If-None-Match", cached.ETag)
	}
	req.Header.Set("User-Agent", "EdgePick/1")
	resp, downloadErr := client.Do(req)
	var content []byte
	etag := ""
	if downloadErr == nil {
		defer resp.Body.Close()
		if resp.StatusCode == 304 && cacheErr == nil && cached.URL == s.URL {
			content = cached.Content
			etag = cached.ETag
		} else if resp.StatusCode == 200 {
			content, downloadErr = io.ReadAll(io.LimitReader(resp.Body, 16<<20+1))
			if len(content) > 16<<20 {
				downloadErr = errors.New("source exceeds 16 MiB")
			}
			etag = resp.Header.Get("ETag")
		} else {
			downloadErr = fmt.Errorf("source returned HTTP %d", resp.StatusCode)
		}
	}
	warning := ""
	if downloadErr != nil {
		if ctx.Err() != nil {
			return Parsed{}, "", ctx.Err()
		}
		if cacheErr != nil || cached.URL != s.URL {
			return Parsed{}, "", downloadErr
		}
		content = cached.Content
		warning = "source unavailable; using validated cache from " + cached.FetchedAt.Format(time.RFC3339)
	}
	parsed, err := Parse(content, s, p, limit, seed)
	if err != nil {
		return parsed, warning, err
	}
	if warning == "" {
		if err = f.Store.WriteJSON(path, Cache{URL: s.URL, ETag: etag, FetchedAt: time.Now().UTC(), Content: content}); err != nil {
			return Parsed{}, "", err
		}
	}
	return parsed, warning, nil
}
