package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"syscall"
	"time"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
	"github.com/liyw0205/edgepick/internal/store"
)

type Cache struct {
	URL         string    `json:"url"`
	ETag        string    `json:"etag"`
	FetchedAt   time.Time `json:"fetchedAt"`
	ValidatedAt time.Time `json:"validatedAt,omitempty"`
	Content     []byte    `json:"content"`
}

type FetchReport = model.SourceReport

type Fetcher struct {
	Store  *store.Store
	Client *http.Client
}

func (f Fetcher) Load(ctx context.Context, s config.Source, p config.Profile, limit int, seed int64) (Parsed, string, error) {
	return f.LoadWithPolicy(ctx, s, p, limit, seed, 0)
}

func (f Fetcher) LoadWithPolicy(ctx context.Context, s config.Source, p config.Profile, limit int, seed int64, maxCacheAge time.Duration) (Parsed, string, error) {
	return f.loadWithParser(ctx, s, p, maxCacheAge, func(data []byte) (Parsed, error) { return Parse(data, s, p, limit, seed) })
}

// LoadForJob caps this source independently of the final per-family limit.
func (f Fetcher) LoadForJob(ctx context.Context, s config.Source, p config.Profile, sourceLimit, prefixLimit int, seed int64, maxCacheAge time.Duration) (Parsed, string, error) {
	return f.loadWithParser(ctx, s, p, maxCacheAge, func(data []byte) (Parsed, error) {
		return parse(data, s, p, prefixLimit, sourceLimit, seed)
	})
}

func (f Fetcher) loadWithParser(ctx context.Context, s config.Source, p config.Profile, maxCacheAge time.Duration, parse func([]byte) (Parsed, error)) (Parsed, string, error) {
	parsed, warning, err := f.load(ctx, s, maxCacheAge, parse)
	if parsed.Report != nil {
		parsed.Report.Family = p.Family
		if saveErr := f.Store.WriteJSON(reportPath(s), parsed.Report); saveErr != nil {
			if err == nil {
				parsed.Report.Status, parsed.Report.FailureCategory = "report_write_failed", "storage"
				parsed.Report.Message = "无法保存来源检查报告，请检查设备存储空间"
				err = errors.New(parsed.Report.Message)
			}
		}
	}
	return parsed, warning, err
}

func reportPath(s config.Source) string {
	sum := sha256.Sum256([]byte(s.ID + "\x00" + s.URL + "\x00" + s.Kind + "\x00" + s.Content))
	return "sources/reports/" + hex.EncodeToString(sum[:]) + ".json"
}

// Paths identifies the current source identity without exposing its URL or content.
func Paths(s config.Source) []string {
	sum := sha256.Sum256([]byte(s.ID + "\x00" + s.URL))
	return []string{"sources/" + hex.EncodeToString(sum[:]) + ".json", reportPath(s)}
}

func (f Fetcher) Report(s config.Source) (*FetchReport, error) {
	var report FetchReport
	if err := f.Store.ReadJSON(reportPath(s), &report); err != nil {
		return nil, err
	}
	return &report, nil
}

func (f Fetcher) load(ctx context.Context, s config.Source, maxCacheAge time.Duration, parse func([]byte) (Parsed, error)) (Parsed, string, error) {
	now := time.Now().UTC()
	report := FetchReport{SourceID: s.ID, SourceName: s.Name, CheckedAt: now}
	if ctx.Err() != nil {
		report.Status, report.FailureCategory, report.Message = "cancelled", "cancelled", "来源检查已取消"
		return finishReport(Parsed{}, report, ctx.Err())
	}
	if s.Content != "" && s.URL == "" {
		parsed, err := parse([]byte(s.Content))
		report.Status = "local_content"
		if errors.Is(err, ErrNoMatchingCandidates) {
			report.Status, report.FailureCategory, report.Message = "no_matching_candidates", "no_match", ErrNoMatchingCandidates.Error()
		}
		if err != nil && !errors.Is(err, ErrNoMatchingCandidates) {
			report.Status, report.FailureCategory, report.Message = "invalid_response", "source_response", "来源内容无法解析，请检查格式后重试"
		}
		return finishReport(parsed, report, err)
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
	cacheOK := cacheErr == nil && cached.URL == s.URL && len(cached.Content) > 0
	if cacheOK {
		report.FetchedAt = timePointer(cached.FetchedAt)
		validatedAt := cached.ValidatedAt
		if validatedAt.IsZero() {
			validatedAt = cached.FetchedAt
		}
		report.ValidatedAt = timePointer(validatedAt)
		report.CacheAgeSeconds = secondsSince(now, cached.FetchedAt)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		report.Status, report.FailureCategory, report.Message = "failed", "request", "无法创建来源请求，请检查来源地址"
		return finishReport(Parsed{}, report, err)
	}
	if cacheOK && cached.ETag != "" {
		req.Header.Set("If-None-Match", cached.ETag)
	}
	req.Header.Set("User-Agent", "EdgePick/1")
	resp, requestErr := client.Do(req)
	var content []byte
	newContent, notModified := false, false
	responseETag := ""
	if requestErr == nil {
		defer resp.Body.Close()
		responseETag = resp.Header.Get("ETag")
		switch resp.StatusCode {
		case http.StatusNotModified:
			if !cacheOK {
				requestErr = &sourceResponseError{message: "服务器返回 HTTP 304，但本机没有可用缓存"}
			} else {
				content, notModified = cached.Content, true
			}
		case http.StatusOK:
			content, requestErr = io.ReadAll(io.LimitReader(resp.Body, (16<<20)+1))
			if requestErr == nil && len(content) > 16<<20 {
				requestErr = &sourceResponseError{message: "来源内容超过 16 MiB"}
			}
			newContent = requestErr == nil
		default:
			requestErr = &httpStatusError{code: resp.StatusCode}
		}
	}
	checkedAt := time.Now().UTC()
	report.CheckedAt = checkedAt
	if cacheOK {
		report.CacheAgeSeconds = secondsSince(checkedAt, cached.FetchedAt)
	}
	if requestErr != nil {
		if ctx.Err() != nil {
			report.Status, report.FailureCategory, report.Message = "cancelled", "cancelled", "来源检查已取消"
			return finishReport(Parsed{}, report, ctx.Err())
		}
		category, message := sourceFailure(requestErr)
		return cachedFallback(parse, maxCacheAge, cached, cacheOK, checkedAt, report, category, message)
	}

	parsed, parseErr := parse(content)
	if ctx.Err() != nil {
		report.Status, report.FailureCategory, report.Message = "cancelled", "cancelled", "来源检查已取消"
		return finishReport(Parsed{}, report, ctx.Err())
	}
	if parseErr != nil && !errors.Is(parseErr, ErrNoMatchingCandidates) {
		if newContent && cacheOK && cacheWithinAge(checkedAt, cached.FetchedAt, maxCacheAge) {
			fallback, fallbackErr := parse(cached.Content)
			if fallbackErr == nil {
				report.Status, report.CacheUsed = "cache_invalid_response", true
				report.CheckedAt = checkedAt
				report.FailureCategory = "source_response"
				report.Message = "来源返回内容无效，已改用此前验证过的缓存"
				return finishReport(fallback, report, nil, "来源返回内容无效，已使用此前验证过的缓存")
			}
		}
		report.Status, report.FailureCategory, report.Message = "invalid_response", "source_response", "来源返回内容无法解析，请检查来源格式后重试"
		report.CheckedAt = checkedAt
		return finishReport(parsed, report, parseErr)
	}

	if newContent {
		cached = Cache{URL: s.URL, ETag: responseETag, FetchedAt: checkedAt, ValidatedAt: checkedAt, Content: content}
	} else if notModified {
		cached.URL = s.URL
		if responseETag != "" {
			cached.ETag = responseETag
		}
		cached.ValidatedAt = checkedAt
	}
	if err = f.Store.WriteJSON(path, cached); err != nil {
		report.Status, report.FailureCategory, report.Message = "cache_write_failed", "storage", "已验证的来源缓存无法保存，请检查设备存储空间"
		return finishReport(Parsed{}, report, err)
	}
	report.CheckedAt, report.ValidatedAt = checkedAt, timePointer(cached.ValidatedAt)
	report.FetchedAt, report.CacheAgeSeconds = timePointer(cached.FetchedAt), secondsSince(checkedAt, cached.FetchedAt)
	report.CacheUsed = notModified
	if errors.Is(parseErr, ErrNoMatchingCandidates) {
		report.Status, report.FailureCategory, report.Message = "no_matching_candidates", "no_match", ErrNoMatchingCandidates.Error()
		return finishReport(parsed, report, parseErr)
	} else if notModified {
		report.Status = "not_modified"
	} else {
		report.Status = "fetched"
	}
	return finishReport(parsed, report, nil)
}

func cachedFallback(parse func([]byte) (Parsed, error), maxAge time.Duration, cached Cache, cacheOK bool, checkedAt time.Time, report FetchReport, category, message string) (Parsed, string, error) {
	if !cacheOK || !cacheWithinAge(checkedAt, cached.FetchedAt, maxAge) {
		report.Status, report.FailureCategory, report.Message = "failed", category, message
		if cacheOK && maxAge > 0 && !cacheWithinAge(checkedAt, cached.FetchedAt, maxAge) {
			report.FailureCategory, report.Message = "cache_expired", "来源缓存已超过设定时限，请检查网络并重新拉取来源"
		}
		return finishReport(Parsed{}, report, errors.New(report.Message))
	}
	parsed, err := parse(cached.Content)
	if errors.Is(err, ErrNoMatchingCandidates) {
		report.Status, report.FailureCategory, report.Message = "no_matching_candidates", "no_match", "缓存中没有符合所选地址族和端口的候选，请调整连接目标或更换来源"
		return finishReport(parsed, report, err)
	}
	if err != nil {
		report.Status, report.FailureCategory, report.Message = "invalid_cache", "cache_invalid", "此前保存的来源缓存无效，请重新拉取来源"
		return finishReport(Parsed{}, report, err)
	}
	report.Status, report.CacheUsed = "cache_fallback", true
	report.CheckedAt, report.FailureCategory, report.Message = checkedAt, category, message+"；已改用此前验证过的缓存"
	return finishReport(parsed, report, nil, "来源暂不可用，已使用此前验证过的缓存")
}

func finishReport(parsed Parsed, report FetchReport, err error, warnings ...string) (Parsed, string, error) {
	if parsed.Candidates == nil {
		parsed.Candidates = []model.Candidate{}
	}
	report.CandidateCount = parsed.Matched
	report.InvalidEntryCount = len(parsed.Diagnostics)
	if parsed.GeneratedAt != "" {
		if declared, parseErr := time.Parse(time.RFC3339, parsed.GeneratedAt); parseErr == nil {
			report.DeclaredAt = timePointer(declared.UTC())
		}
	}
	parsed.Report = &report
	// Raw transport/parser errors can contain credential-bearing URLs or source data.
	if err != nil && report.Message != "" && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		err = errors.New(report.Message)
	}
	warning := ""
	if len(warnings) > 0 {
		warning = warnings[0]
	}
	return parsed, warning, err
}

func sourceFailure(err error) (string, string) {
	var status *httpStatusError
	if errors.As(err, &status) {
		return "http_status", "来源服务器返回 HTTP " + strconv.Itoa(status.code) + "，请稍后重试或检查来源地址"
	}
	var response *sourceResponseError
	if errors.As(err, &response) {
		return "source_response", "来源返回内容无法使用（" + response.message + "），请检查来源格式后重试"
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return "network", "来源域名解析失败，请检查网络或来源地址后重试"
	}
	var network net.Error
	if errors.As(err, &network) && network.Timeout() {
		return "network", "来源拉取超时，请检查网络后重试"
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "network", "无法连接来源服务器，请检查网络或稍后重试"
	}
	if errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH) {
		return "network", "当前网络无法访问来源，请检查网络后重试"
	}
	return "network", "来源拉取失败，请检查网络或来源地址后重试"
}

type httpStatusError struct{ code int }

func (e *httpStatusError) Error() string { return "HTTP " + strconv.Itoa(e.code) }

type sourceResponseError struct{ message string }

func (e *sourceResponseError) Error() string { return e.message }

func cacheWithinAge(now, fetchedAt time.Time, maxAge time.Duration) bool {
	if maxAge <= 0 {
		return true
	}
	return !fetchedAt.IsZero() && now.Sub(fetchedAt) <= maxAge
}

func secondsSince(now, then time.Time) *int64 {
	if then.IsZero() {
		return nil
	}
	seconds := int64(now.Sub(then).Seconds())
	if seconds < 0 {
		seconds = 0
	}
	return &seconds
}

func timePointer(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	value = value.UTC()
	return &value
}
