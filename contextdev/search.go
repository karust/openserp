// Package contextdev provides an explicitly constructed Context.dev web search engine.
package contextdev

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/karust/openserp/core"
	"golang.org/x/time/rate"
)

const maxResponse = 2 << 20

// Engine searches public web pages through Context.dev. Use New to initialize it.
type Engine struct {
	client   *http.Client
	endpoint string
	key      string
	limiter  *rate.Limiter
}

var _ core.SearchEngine = (*Engine)(nil)

// New accepts an optional API key. A blank key requests anonymous access only.
func New(key string) *Engine {
	return &Engine{
		endpoint: "https://api.context.dev/v1/search",
		key:      strings.TrimSpace(key),
		limiter:  rate.NewLimiter(1, 1),
		client: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Keep credentials out of formatted engine values, including debug output.
func (Engine) String() string   { return "contextdev.Engine" }
func (Engine) GoString() string { return "contextdev.Engine" }

func (*Engine) Name() string                    { return "contextdev" }
func (e *Engine) IsInitialized() bool           { return e != nil && e.client != nil }
func (e *Engine) GetRateLimiter() *rate.Limiter { return e.limiter }
func (*Engine) SearchImage(context.Context, core.Query) ([]core.SearchResult, error) {
	return nil, errors.New("contextdev: image search is unsupported")
}

// Search sends one query, without retrying, switching providers or fetching result URLs.
func (e *Engine) Search(ctx context.Context, q core.Query) ([]core.SearchResult, error) {
	if !e.IsInitialized() {
		return nil, errors.New("contextdev: use New to initialize the engine")
	}
	// Fail closed on unsupported options, including request-specific proxy policies.
	if q != (core.Query{Text: q.Text, Limit: q.Limit}) {
		return nil, errors.New("contextdev: only Text and Limit are supported")
	}
	if strings.IndexFunc(e.key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return nil, errors.New("contextdev: invalid API key")
	}
	text := strings.TrimSpace(q.Text)
	if text == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 500 || q.Limit < 0 {
		return nil, errors.New("contextdev: expected 1–500 characters and a nonnegative limit")
	}
	limit := q.Limit
	if limit == 0 {
		limit = 10
	}
	if e.key == "" {
		limit = min(limit, 10)
	} else {
		limit = min(limit, 100)
	}
	body, err := json.Marshal(map[string]any{"query": text, "limit": limit, "index": map[string]string{"id": "web"}})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if e.key != "" {
		req.Header.Set("Authorization", "Bearer "+e.key)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if isTimeout(err) {
			return nil, core.ErrTimeout
		}
		return nil, errors.New("contextdev: HTTP request failed")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		rows, err := parseResults(resp.Body, limit)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return rows, err
	case http.StatusTooManyRequests:
		return nil, core.ErrRateLimited
	case http.StatusUnauthorized, http.StatusForbidden:
		if e.key == "" {
			return nil, errors.New("contextdev: anonymous search unavailable for this request")
		}
		return nil, errors.New("contextdev: access denied, check your API key")
	default:
		return nil, fmt.Errorf("contextdev: unexpected HTTP status %d", resp.StatusCode)
	}
}

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout())
}

func parseResults(r io.Reader, limit int) ([]core.SearchResult, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxResponse+1))
	if isTimeout(err) {
		return nil, core.ErrTimeout
	}
	if err != nil {
		return nil, errors.New("contextdev: could not read results")
	}
	if len(data) > maxResponse {
		return nil, errors.New("contextdev: response too large")
	}
	var payload struct {
		Results []struct{ URL, Title, Description string }
	}
	if !utf8.Valid(data) || json.Unmarshal(data, &payload) != nil || payload.Results == nil {
		return nil, errors.New("contextdev: invalid search response")
	}
	results := make([]core.SearchResult, 0, min(limit, len(payload.Results)))
	for _, row := range payload.Results {
		if !validResultURL(row.URL) {
			continue
		}
		title := strings.TrimSpace(row.Title)
		if title == "" {
			title = row.URL
		}
		results = append(results, core.SearchResult{Rank: len(results) + 1, URL: row.URL, Title: title, Description: strings.TrimSpace(row.Description)})
		if len(results) == limit {
			break
		}
	}
	if len(payload.Results) > 0 && len(results) == 0 {
		return nil, errors.New("contextdev: no valid result URLs")
	}
	return results, nil
}

// Result URLs are metadata only. Reject obvious local destinations without
// performing DNS lookups or making additional network requests.
func validResultURL(raw string) bool {
	if strings.Contains(raw, "\\") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		return ip.IsGlobalUnicast() && !ip.IsPrivate()
	}
	return strings.Contains(host, ".") && !strings.Contains(host, ":")
}
