package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pragatikumari0927/depdeck/pkg/cache"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
func deps(ids ...string) []types.Dependency {
	var out []types.Dependency
	for _, id := range ids {
		out = append(out, types.Dependency{Name: "never-send-this-package", Version: "never-send-this-version", Repository: id, License: "MIT"})
	}
	return out
}
func run(t *testing.T, store *cache.Store, fn transport, ids ...string) []types.Dependency {
	t.Helper()
	ds := deps(ids...)
	if err := Enrich(t.Context(), ds, store, fn); err != nil {
		t.Fatal(err)
	}
	return ds
}
func TestDeclaration(t *testing.T) {
	for _, s := range []string{"git+https://github.com/Org/R.X_1.git/", "github:Org/R.X_1", "https://github.com/ORG/r.x_1/"} {
		if got := Declaration(s); got != "org/r.x_1" {
			t.Errorf("%q = %q", s, got)
		}
	}
	for _, s := range []string{"owner/repo", "http://github.com/a/b", "https://a@github.com/a/b", "https://github.com:443/a/b", "https://github.com.evil/a/b", "https://github.com/a/b/extra", "github:a/..", "github:a/..git", "github:a/b?token=x", "github:a/b#x", "github:a/b//", "github:a/b\n", "github:a/%20", "github:a/_ b", "github:a/é", "github:-a/b", "github:a-/b", "github:" + strings.Repeat("a", 40) + "/b", "github:a/" + strings.Repeat("b", 101), strings.Repeat("a", 513)} {
		if got := Declaration(s); got != "" {
			t.Errorf("accepted %q", s)
		}
	}
	if Declaration("github:"+strings.Repeat("a", 39)+"/"+strings.Repeat("b", 100)+".git") == "" {
		t.Fatal("boundary identity rejected")
	}
}

const success = `{"full_name":"A/B","private":false,"visibility":"public","stargazers_count":0,"description":"never-retain"}`

func TestResponseContract(t *testing.T) {
	for _, body := range []string{
		`{}`, `{"private":false,"full_name":"a/b"}`, `{"full_name":"a/b","stargazers_count":1}`,
		strings.Replace(success, "A/B", "A/C", 1), strings.Replace(success, "public", "internal", 1),
		strings.Replace(success, `"public"`, "null", 1), strings.Replace(success, "false", "true", 1),
		strings.Replace(success, "false", "null", 1), strings.Replace(success, ":0", ":null", 1),
		strings.Replace(success, ":0", `:"0"`, 1), strings.Replace(success, ":0", ":-1", 1),
		strings.Replace(success, ":0", ":1.1", 1), strings.Replace(success, ":0", ":9223372036854775808", 1),
		success + strings.Repeat(" ", maxResponse),
	} {
		got := run(t, &cache.Store{Disabled: true}, func(*http.Request) (*http.Response, error) { return response(200, body), nil }, "a/b")[0]
		if got.GitHub.Error == nil || got.GitHub.Error.Kind != types.FetchParse || got.GitHub.Stars != nil || got.License != "MIT" || len(got.Errors) != 0 {
			t.Fatalf("bad response admitted: %+v", got)
		}
	}
	if n := parseStars([]byte(strings.Replace(success, ":0", ":9223372036854775807", 1)), "a/b"); n == nil || *n != 9223372036854775807 {
		t.Fatal("lost int64 precision")
	}
}

func TestCacheAndWire(t *testing.T) {
	store := &cache.Store{Root: t.TempDir()}
	calls := 0
	fn := func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://api.github.com/repos/a/b" || r.Method != "GET" || r.Body != nil || r.Host != "api.github.com" {
			t.Fatalf("unexpected request %v", r)
		}
		if calls == 2 {
			if len(r.Header) != 1 || r.Header.Get("If-None-Match") != `"ok"` {
				t.Fatal(r.Header)
			}
			return response(304, ""), nil
		}
		if len(r.Header) != 0 {
			t.Fatalf("unexpected request headers %v", r.Header)
		}
		res := response(200, success)
		res.Header.Set("ETag", `"ok"`)
		return res, nil
	}
	check := func() {
		got := run(t, store, fn, "a/b", "A/B")
		for _, d := range got {
			if d.GitHub.Stars == nil || *d.GitHub.Stars != 0 || d.GitHub.Repository != "a/b" {
				t.Fatalf("%+v", d)
			}
		}
	}
	check()
	check()
	if calls != 1 {
		t.Fatal(calls)
	}
	e, ok, err := store.Load("github", "a/b", cache.ClassOK)
	if !ok || err != nil || string(e.Body) != `{"repository":"a/b","stars":0}` {
		t.Fatalf("cache: %+v %v", e, err)
	}
	e.FetchedAt = time.Now().Add(-25 * time.Hour)
	if err := store.Put("github", "a/b", cache.ClassOK, e); err != nil {
		t.Fatal(err)
	}
	check()
	check()
	if calls != 2 {
		t.Fatal(calls)
	}
	e.Body = []byte(`{"repository":"another/project","stars":2}`)
	if err := store.Put("github", "a/b", cache.ClassOK, e); err != nil {
		t.Fatal(err)
	}
	check()
	store.Disabled = true
	check()
	store.Disabled = false
	if calls != 4 {
		t.Fatal(calls)
	}
	store.Root = filepath.Join(store.Root, cache.Key("github", "a/b", cache.ClassOK))
	check()
	if calls != 5 {
		t.Fatal("read/write failures should retain a verified result")
	}
}

func TestStatuses(t *testing.T) {
	for _, tc := range []struct {
		status           int
		key, value, body string
		kind             types.FetchKind
	}{
		{403, "Retry-After", "12", "", types.FetchRateLimit},
		{403, "X-RateLimit-Remaining", "0", "", types.FetchRateLimit},
		{403, "", "", `{"message":"Secondary RATE LIMIT hit"}`, types.FetchRateLimit},
		{429, "", "", "", types.FetchRateLimit}, {403, "", "", "private", types.FetchNetwork},
		{500, "", "", "private", types.FetchNetwork}, {304, "", "", "", types.FetchNetwork},
		{302, "Location", "https://else.invalid/private", "", types.FetchNetwork},
		{404, "", "", "private", types.FetchNotFound},
	} {
		store := &cache.Store{Root: t.TempDir()}
		if err := store.Put("github", "z/hit", cache.ClassOK, cache.Entry{Status: 200, FetchedAt: time.Now(), Body: []byte(`{"repository":"z/hit","stars":5}`)}); err != nil {
			t.Fatal(err)
		}
		calls := 0
		fn := func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Host != "api.github.com" {
				t.Fatal("followed a redirect")
			}
			res := response(tc.status, tc.body)
			if tc.key != "" {
				res.Header.Set(tc.key, tc.value)
			}
			return res, nil
		}
		got := run(t, store, fn, "z/hit", "b/y", "a/x")
		g := got[2].GitHub
		raw, _ := json.Marshal(g)
		if g.Error == nil || g.Error.Source != "github" || g.Error.Kind != tc.kind || strings.Contains(string(raw), "private") || got[0].GitHub.Stars == nil {
			t.Fatalf("%+v %s", tc, raw)
		}
		if tc.kind == types.FetchRateLimit {
			if calls != 1 || got[1].GitHub.Skipped != "rate_limit" {
				t.Fatal("did not stop after rate limit")
			}
		} else if calls != 2 {
			t.Fatal(calls)
		}
		if tc.status == 404 {
			run(t, store, fn, "a/x")
			if calls != 2 {
				t.Fatal("404 not cached")
			}
			if err := store.Put("github", "a/x", cache.ClassNotFound, cache.Entry{Status: 404, FetchedAt: time.Now().Add(-time.Hour)}); err != nil {
				t.Fatal(err)
			}
			run(t, store, fn, "a/x")
			if calls != 3 {
				t.Fatal("expired negative entry reused")
			}
		}
	}
}

func TestAttempts(t *testing.T) {
	var ids []string
	for i := 21; i >= 0; i-- {
		ids = append(ids, fmt.Sprintf("a/r%02d", i))
	}
	n := 0
	got := run(t, &cache.Store{Disabled: true}, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != fmt.Sprintf("/repos/a/r%02d", n) {
			t.Fatal(r.URL)
		}
		n++
		return nil, errors.New("never-send upstream private detail")
	}, ids...)
	if n != 20 || got[0].GitHub.Skipped != "budget" || got[1].GitHub.Skipped != "budget" || got[2].GitHub.Error.Kind != types.FetchNetwork || strings.Contains(got[2].GitHub.Error.Detail, "private") {
		t.Fatal("budget or error mapping")
	}
}

func TestConcurrencyAndTimeout(t *testing.T) {
	store := &cache.Store{Disabled: true}
	ready := make(chan struct{}, 1)
	release := make(chan struct{})
	var requests atomic.Int32
	fn := transport(func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		select {
		case ready <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-release:
			return response(200, success), nil
		}
	})
	done := make(chan error, 1)
	go func() { done <- Enrich(t.Context(), deps("a/b"), store, fn) }()
	select {
	case <-ready:
	case <-time.After(2 * time.Second):
		t.Fatal("first request did not start")
	}
	short := client{store: store, http: &http.Client{Transport: fn}, timeout: 40 * time.Millisecond}
	waiting := deps("a/b")
	err := short.enrich(t.Context(), waiting)
	close(release)
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if err != nil || requests.Load() != 1 || waiting[0].GitHub.Skipped != "budget" {
		t.Fatal("wait exceeded process bound")
	}
	short.http.Transport = transport(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })
	ds := deps("a/b", "b/c")
	if err := short.enrich(t.Context(), ds); err != nil || ds[0].GitHub.Error.Kind != types.FetchTimeout || ds[1].GitHub.Skipped != "budget" {
		t.Fatalf("timeout: %+v %v", ds, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	short.http.Transport = transport(func(r *http.Request) (*http.Response, error) { cancel(); return nil, r.Context().Err() })
	if err := short.enrich(ctx, deps("a/b")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func FuzzDeclaration(f *testing.F) {
	f.Add("github:org/name.git/")
	f.Add("https://github.com/owner/repo?token=hidden")
	f.Fuzz(func(t *testing.T, raw string) {
		id := Declaration(raw)
		if id != "" && (len(id) > 140 || strings.Count(id, "/") != 1 || strings.ContainsAny(id, "?%#@: ") || strings.ToLower(id) != id || Declaration("github:"+id+".git") != id) {
			t.Fatalf("invalid identity %q", id)
		}
	})
}

func TestOversizeCache(t *testing.T) {
	store := &cache.Store{Root: t.TempDir()}
	file := filepath.Join(store.Root, cache.Key("github", "a/b", cache.ClassOK))
	for _, e := range []cache.Entry{
		{Body: []byte(`{"repository":"a/b","stars":9}` + strings.Repeat(" ", 1024)), FetchedAt: time.Now(), Status: 200},
		{Body: []byte(`{"repository":"a/b","stars":9}`), ETag: strings.Repeat("x", 4096), FetchedAt: time.Now(), Status: 200},
	} {
		data, _ := json.Marshal(e)
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, ok, _ := store.Load("github", "a/b", cache.ClassOK); ok {
			t.Error("oversized cache accepted")
		}
	}
}

func TestExactGitHubKeys(t *testing.T) {
	for _, raw := range []string{
		strings.Replace(success, "full_name", "Full_name", 1),
		strings.Replace(success, "private", "PRIVATE", 1),
		strings.Replace(success, "stargazers_count", "Stargazers_Count", 1),
		strings.Replace(success, `"private":false`, `"private":true,"PRIVATE":false`, 1),
		strings.Replace(success, `"visibility":"public"`, `"visibility":"internal","Visibility":"public"`, 1),
	} {
		if parseStars([]byte(raw), "a/b") != nil {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{`{"Repository":"a/b","stars":1}`, `{"repository":"a/b","Stars":1}`, `{"repository":"a/b","stars":null,"Stars":1}`} {
		if cachedStars(cache.Entry{Body: []byte(raw)}, "a/b") != nil {
			t.Errorf("accepted cached %s", raw)
		}
	}
	if limited, err := rateLimited(response(403, `{"MESSAGE":"rate limit"}`)); limited || err != nil {
		t.Errorf("unexpected rate limit %t, %v", limited, err)
	}
}
