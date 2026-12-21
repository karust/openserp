package contextdev

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"

	"github.com/karust/openserp/core"
)

func localEngine(t *testing.T, key string, h http.HandlerFunc) *Engine {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	e := New(key)
	if e.endpoint != "https://api.context.dev/v1/search" || e.Name() != "contextdev" || !e.IsInitialized() || e.GetRateLimiter() == nil {
		t.Fatal("invalid defaults")
	}
	e.endpoint = srv.URL + "/v1/search"
	e.client.Transport = srv.Client().Transport
	return e
}

func TestSearch(t *testing.T) {
	for _, tc := range []struct {
		key         string
		limit, want int
		auth        string
	}{
		{"", 0, 10, ""}, {"", 20, 10, ""}, {" sample ", 101, 100, "Bearer sample"}, {"sample", 1, 1, "Bearer sample"},
	} {
		e := localEngine(t, tc.key, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" || r.URL.String() != "/v1/search" || r.Header.Get("Authorization") != tc.auth || r.Header.Get("Content-Type") != "application/json" {
				t.Error("unexpected request")
			}
			var req struct {
				Query string
				Limit int
				Index struct{ ID string }
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Query != "Go docs" || req.Limit != tc.want || req.Index.ID != "web" {
				t.Error("wrong payload")
			}
			fmt.Fprint(w, `{"results":[{"url":"javascript:void(0)"},{"url":"https://u:p@go.dev/"},{"url":"https://go.dev/","title":" Go ","description":" docs "},{"url":"https://go.dev/doc/","title":null}]}`)
		})
		rows, err := e.Search(t.Context(), core.Query{Text: " Go docs ", Limit: tc.limit})
		if err != nil || len(rows) != min(2, tc.want) || rows[0].Title != "Go" || rows[0].Description != "docs" || rows[0].Rank != 1 {
			t.Fatalf("rows=%v err=%v", rows, err)
		}
		if len(rows) > 1 && (rows[1].Rank != 2 || rows[1].Title != rows[1].URL) {
			t.Fatal(rows)
		}
	}
}

func TestUnsupportedOptionsNeverSend(t *testing.T) {
	e := localEngine(t, "", func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	for _, q := range []core.Query{{}, {Text: strings.Repeat("a", 501)}, {Text: "q", Limit: -1}, {Text: "q", Start: 1}, {Text: "q", ProxyURL: "https://proxy.example"}, {Text: "q", ProxyOverride: "tag"}, {Text: "q", GuardPrivateNetworks: true}, {Text: "q", Site: "go.dev"}} {
		if _, err := e.Search(t.Context(), q); err == nil {
			t.Error("expected rejection")
		}
	}
	if _, err := e.SearchImage(t.Context(), core.Query{Text: "q"}); err == nil {
		t.Error("image request accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := e.Search(ctx, core.Query{Text: "q"}); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

func TestHTTPErrors(t *testing.T) {
	for _, status := range []int{307, 401, 403, 429, 500} {
		e := localEngine(t, "secret", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/search" {
				t.Error("redirect followed")
			}
			w.Header().Set("Location", "/other")
			w.WriteHeader(status)
			fmt.Fprint(w, "secret")
		})
		_, err := e.Search(t.Context(), core.Query{Text: "q"})
		if err == nil || strings.Contains(err.Error(), "secret") || (status == 429 && !errors.Is(err, core.ErrRateLimited)) {
			t.Error(status, err)
		}
	}
}

func TestResults(t *testing.T) {
	for _, body := range []string{"{", "{}", `{"results":null}`, `{"results":[{"url":"file:///tmp"}]}`, `{"results":[]}` + strings.Repeat(" ", maxResponse)} {
		if _, err := parseResults(strings.NewReader(body), 10); err == nil {
			t.Error("invalid response accepted")
		}
	}
	if rows, err := parseResults(strings.NewReader(`{"results":[]}`), 10); err != nil || len(rows) != 0 {
		t.Error(rows, err)
	}
}

func TestCredentialHandling(t *testing.T) {
	e := localEngine(t, "private-key\ninvalid", func(http.ResponseWriter, *http.Request) { t.Error("invalid key sent") })
	_, err := e.Search(t.Context(), core.Query{Text: "hidden-query"})
	if err == nil {
		t.Fatal("expected invalid key error")
	}
	for _, s := range []string{fmt.Sprintf("%+v", e), fmt.Sprintf("%#v", *e), err.Error()} {
		if strings.Contains(s, "private-key") || strings.Contains(s, "hidden-query") {
			t.Error("sensitive diagnostic")
		}
	}
}

func TestResultURL(t *testing.T) {
	for _, s := range []string{"http://localhost./a", "http://test.localhost", "http://intranet", "http://127.0.0.1", "https://10.0.1.2/", "http://[::1]/", "https://[::ffff:192.168.1.1]/", "https://169.254.1.1", "https://name:pass@example.org/", "https://example.org/a b", "ftp://example.org/", "https://example.org/\\path"} {
		if validResultURL(s) {
			t.Errorf("accepted %q", s)
		}
	}
	for _, s := range []string{"https://go.dev/doc/", "http://example.org/a%20b"} {
		if !validResultURL(s) {
			t.Errorf("rejected %q", s)
		}
	}
}

func TestCancelWhileReadingBody(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	e := localEngine(t, "", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		cancel()
		<-r.Context().Done()
	})
	if _, err := e.Search(ctx, core.Query{Text: "q"}); !errors.Is(err, context.Canceled) {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestAnonymousRefusalDoesNotRetry(t *testing.T) {
	t.Setenv("CONTEXTDEV_API_KEY", "unused")
	var calls atomic.Int32
	e := localEngine(t, "", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if _, present := r.Header["Authorization"]; present {
			t.Error("unexpected Authorization header")
		}
		w.WriteHeader(http.StatusUnauthorized)
	})
	_, err := e.Search(t.Context(), core.Query{Text: "q"})
	if err == nil || !strings.Contains(err.Error(), "anonymous") || calls.Load() != 1 {
		t.Fatalf("unexpected result: %v, requests: %d", err, calls.Load())
	}
}

type failingTransport struct{ err error }

func (tr failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, tr.err
}

func TestTransportTimeout(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		timeout bool
	}{
		{"deadline", context.DeadlineExceeded, true},
		{"network timeout", &net.DNSError{IsTimeout: true}, true},
		{"other network failure", &net.DNSError{IsNotFound: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := New("")
			e.client.Transport = failingTransport{tc.err}
			_, err := e.Search(t.Context(), core.Query{Text: "q"})
			if err == nil || errors.Is(err, core.ErrTimeout) != tc.timeout {
				t.Fatalf("got %v, want timeout=%t", err, tc.timeout)
			}
		})
	}
}

func TestResponseBodyTimeout(t *testing.T) {
	r := iotest.ErrReader(&net.DNSError{IsTimeout: true})
	if _, err := parseResults(r, 10); !errors.Is(err, core.ErrTimeout) {
		t.Fatalf("got %v, want timeout", err)
	}
}
