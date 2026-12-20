package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/pragatikumari0927/depdeck/internal/jsonfields"
	"github.com/pragatikumari0927/depdeck/pkg/cache"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

const (
	source      = "github"
	maxAttempts = 20
	deadline    = 8 * time.Second
	maxResponse = 256 << 10
)

// The unauthenticated quota is shared across clients and MCP sessions.
var slot = make(chan struct{}, 1)

// Enrich updates only the GitHub result, after npm assessment and filtering.
func Enrich(ctx context.Context, deps []types.Dependency, store *cache.Store, transport http.RoundTripper) error {
	c := client{
		store: store, timeout: deadline,
		http: &http.Client{
			Transport:     transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	return c.enrich(ctx, deps)
}

type client struct {
	store   *cache.Store
	http    *http.Client
	timeout time.Duration
}

func (c client) enrich(ctx context.Context, deps []types.Dependency) error {
	byID := make(map[string]*types.GitHub)
	var ids []string
	for i := range deps {
		d := &deps[i]
		if d.Repository == "" || len(d.Errors) != 0 {
			continue
		}
		id := Identity(d.Repository)
		if id == "" {
			continue
		}
		if byID[id] == nil {
			byID[id] = &types.GitHub{Repository: id}
			ids = append(ids, id)
		}
		d.GitHub = byID[id]
	}
	sort.Strings(ids)
	var misses []*types.GitHub
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !c.cached(byID[id]) {
			misses = append(misses, byID[id])
		}
	}
	if len(misses) == 0 {
		return ctx.Err()
	}
	budget, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	attempts := 0
	limited := false
	for _, result := range misses {
		if err := ctx.Err(); err != nil {
			return err
		}
		switch {
		case limited:
			result.Skipped = "rate_limit"
		case attempts >= maxAttempts || budget.Err() != nil:
			result.Skipped = "budget"
		default:
			if c.lookup(budget, result) {
				attempts++
			}
			limited = result.Error != nil && result.Error.Kind == types.FetchRateLimit
		}
	}
	return ctx.Err()
}

func failure(kind types.FetchKind) *types.FetchError {
	return &types.FetchError{Source: source, Kind: kind, Detail: "public repository stars unavailable"}
}

func (c client) cached(result *types.GitHub) bool {
	now := time.Now()
	if e, ok, _ := c.store.Get(source, result.Repository, cache.ClassOK, now); ok {
		if count := cachedStars(e, result.Repository); count != nil {
			result.Stars = count
			return true
		}
	}
	if e, ok, _ := c.store.Get(source, result.Repository, cache.ClassNotFound, now); ok && len(e.Body) == 0 && e.ETag == "" && !e.FetchedAt.After(now) {
		result.Error = failure(types.FetchNotFound)
		return true
	}
	return false
}

func cachedStars(e cache.Entry, id string) *int64 {
	var body types.GitHub
	if e.FetchedAt.After(time.Now()) {
		return nil
	}
	err := jsonfields.Object(bytes.NewReader(e.Body), map[string]any{
		"repository": &body.Repository, "stars": &body.Stars,
		"error": &body.Error, "skipped": &body.Skipped,
	})
	if err != nil || body.Repository != id || body.Stars == nil || *body.Stars < 0 || body.Error != nil || body.Skipped != "" {
		return nil
	}
	return body.Stars
}

func safeETag(s string) string {
	tag := strings.TrimPrefix(s, "W/")
	if len(s) > 512 || len(tag) < 2 || tag[0] != '"' || tag[len(tag)-1] != '"' {
		return ""
	}
	for _, c := range tag[1 : len(tag)-1] {
		if c < 33 || c > 126 || c == '"' {
			return ""
		}
	}
	return s
}

// A waiting assessment may find that another call just populated the cache.
// Only an attempted network lookup consumes the assessment's attempt budget.
func (c client) lookup(ctx context.Context, r *types.GitHub) bool {
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
	case <-ctx.Done():
		r.Skipped = "budget"
		return false
	}
	if c.cached(r) {
		return false
	}
	id := r.Repository
	stale, found, _ := c.store.Load(source, id, cache.ClassOK)
	var old *int64
	if found {
		old = cachedStars(stale, id)
	}
	tag := ""
	if old != nil {
		tag = safeETag(stale.ETag)
	}
	if ctx.Err() != nil {
		r.Skipped = "budget"
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+id, nil)
	if err != nil {
		r.Error = failure(types.FetchNetwork)
		return false
	}
	if tag != "" {
		req.Header.Set("If-None-Match", tag)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		r.Error = requestError(ctx, err)
		return true
	}
	defer func() { _ = resp.Body.Close() }()
	entry := cache.Entry{Status: 200, FetchedAt: time.Now(), ETag: safeETag(resp.Header.Get("ETag"))}
	switch resp.StatusCode {
	case http.StatusOK:
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
		if err != nil {
			r.Error = requestError(ctx, err)
			return true
		}
		if len(body) > maxResponse {
			r.Error = failure(types.FetchParse)
			return true
		}
		r.Stars = parseStars(body, id)
		if r.Stars == nil {
			r.Error = failure(types.FetchParse)
			return true
		}
	case http.StatusNotModified:
		if tag == "" {
			r.Error = failure(types.FetchNetwork)
			return true
		}
		r.Stars = old
		if entry.ETag == "" {
			entry.ETag = tag
		}
	case http.StatusNotFound:
		r.Error = failure(types.FetchNotFound)
		_ = c.store.Put(source, id, cache.ClassNotFound, cache.Entry{Status: 404, FetchedAt: entry.FetchedAt})
		_ = c.store.Delete(source, id, cache.ClassOK)
		return true
	case http.StatusTooManyRequests:
		r.Error = failure(types.FetchRateLimit)
		return true
	case http.StatusForbidden:
		limited, err := rateLimited(resp)
		switch {
		case err != nil:
			r.Error = requestError(ctx, err)
		case limited:
			r.Error = failure(types.FetchRateLimit)
		default:
			r.Error = failure(types.FetchNetwork)
		}
		return true
	default:
		r.Error = failure(types.FetchNetwork)
		return true
	}
	entry.Body, _ = json.Marshal(r)
	_ = c.store.Put(source, id, cache.ClassOK, entry)
	_ = c.store.Delete(source, id, cache.ClassNotFound)
	return true
}

func requestError(ctx context.Context, err error) *types.FetchError {
	var netErr net.Error
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return failure(types.FetchTimeout)
	}
	return failure(types.FetchNetwork)
}

func rateLimited(resp *http.Response) (bool, error) {
	if resp.Header.Get("X-RateLimit-Remaining") == "0" || len(resp.Header.Values("Retry-After")) != 0 {
		return true, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return false, err
	}
	if len(data) > maxResponse {
		return false, nil
	}
	var message string
	err = jsonfields.Object(bytes.NewReader(data), map[string]any{"message": &message})
	return err == nil && strings.Contains(strings.ToLower(message), "rate limit"), nil
}

func parseStars(data []byte, id string) *int64 {
	var name string
	var private *bool
	var stars *int64
	var visibility json.RawMessage
	err := jsonfields.Object(bytes.NewReader(data), map[string]any{
		"full_name": &name, "private": &private, "visibility": &visibility, "stargazers_count": &stars,
	})
	if err != nil || Identity(name) != id || private == nil || *private || stars == nil || *stars < 0 {
		return nil
	}
	if visibility != nil {
		var value string
		if json.Unmarshal(visibility, &value) != nil || value != "public" {
			return nil
		}
	}
	return stars
}
