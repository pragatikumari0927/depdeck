// Package registry fetches npm metadata and downloads for direct dependencies.
package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/pragatikumari0927/depdeck/internal/jsonfields"
	"github.com/pragatikumari0927/depdeck/pkg/cache"
	"github.com/pragatikumari0927/depdeck/pkg/types"

	semver "github.com/Masterminds/semver/v3"
)

const (
	npmBase          = "https://registry.npmjs.org"
	npmDownloadsBase = "https://api.npmjs.org/downloads/point/last-week"
	sourceNPM        = "npm"
	sourceNPMDL      = "npm-downloads"
	fetchTimeout     = 10 * time.Second
	maxConcurrent    = 8
	// maxMetadataBody caps the slimmed packument retained in memory and in the cache.
	maxMetadataBody = int64(32 << 20)
	// maxMetadataRead caps bytes read from a successful metadata response. The
	// full npm packument is streamed and unused fields are discarded, so this
	// can be larger than maxMetadataBody. vite's packument is about 39 MiB and
	// still growing; 128 MiB leaves headroom without an unbounded read.
	maxMetadataRead  = int64(128 << 20)
	maxDownloadsBody = int64(256 << 10)
	// node-semver core components and JSON byte counts must be exact in JavaScript.
	maxSafeInteger = 1<<53 - 1
)

// Client calls npm and uses the shared response cache.
type Client struct {
	repositories bool
	store        *cache.Store
	http         *http.Client
	base         string
	downloads    string
	sem          chan struct{}
	timeout      time.Duration
	now          func() time.Time
}

// Option configures the registry client.
type Option func(*Client)

// WithBaseURL sets the npm metadata endpoint. Use it for fixture servers.
func WithBaseURL(u string) Option {
	return func(c *Client) { c.base = trimSlash(u) }
}

// WithDownloadsURL sets the npm downloads endpoint. Use it for fixture servers.
func WithDownloadsURL(u string) Option {
	return func(c *Client) { c.downloads = trimSlash(u) }
}

// New creates a registry client with bounded requests and a cache store.
func New(store *cache.Store, httpClient *http.Client, opts ...Option) *Client {
	if store == nil {
		panic("registry: nil cache store")
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	clientCopy := *httpClient
	previousRedirect := clientCopy.CheckRedirect
	clientCopy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 same-origin redirects")
		}
		if len(via) > 0 {
			previousURL := via[len(via)-1].URL
			if req.URL.Scheme != previousURL.Scheme || !strings.EqualFold(req.URL.Host, previousURL.Host) {
				return http.ErrUseLastResponse
			}
		}
		if previousRedirect != nil {
			return previousRedirect(req, via)
		}
		return nil
	}
	c := &Client{
		store:     store,
		http:      &clientCopy,
		base:      npmBase,
		downloads: npmDownloadsBase,
		sem:       make(chan struct{}, maxConcurrent),
		timeout:   fetchTimeout,
		now:       time.Now,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Fetch enriches a package using a version that matches declared.
func (c *Client) Fetch(ctx context.Context, name, declared string) (*types.Dependency, error) {
	if !ValidPackageName(name) {
		return degradedWithVersion(name, declared, types.FetchParse, "invalid npm package name"), nil
	}
	constraintText, err := npmRange(declared)
	if err != nil {
		dep := degradedWithVersion(name, declared, types.FetchParse, err.Error())
		return dep, nil
	}
	now := c.now()
	dep, hit, err := c.fromCache(ctx, name, declared, constraintText, now)
	if err != nil {
		return nil, fmt.Errorf("cache get %s: %w", name, err)
	}
	if hit {
		return dep, nil
	}
	stale, hasStale, err := c.store.Load(sourceNPM, name, cache.ClassOK)
	if err != nil {
		return nil, fmt.Errorf("cache load %s: %w", name, err)
	}
	if hasStale {
		var cached packument
		if cached.decode(bytes.NewReader(stale.Body)) != nil || cached.Name != name || cached.Versions == nil {
			if err := c.store.Delete(sourceNPM, name, cache.ClassOK); err != nil {
				return nil, fmt.Errorf("remove corrupt cache %s: %w", name, err)
			}
			hasStale = false
		} else if (c.repositories && !bool(cached.RepositoriesChecked)) || cached.needsLicenseRefresh() {
			// A 304 cannot recover facts omitted by an older cache format.
			hasStale = false
		}
	}

	return c.fetchHTTP(ctx, name, declared, constraintText, now, stale, hasStale)
}

func (c *Client) fromCache(ctx context.Context, name, declared, constraintText string, now time.Time) (*types.Dependency, bool, error) {
	e, hit, err := c.store.Get(sourceNPM, name, cache.ClassOK, now)
	if err != nil {
		return nil, false, err
	}
	if hit {
		dep, err := parsePackument(name, declared, constraintText, e.Body)
		if err != nil {
			if errors.Is(err, errNoCompatibleVersion) {
				return degradedWithVersion(name, declared, types.FetchNotFound, err.Error()), true, nil
			}
			if delErr := c.store.Delete(sourceNPM, name, cache.ClassOK); delErr != nil {
				return nil, false, delErr
			}
			return nil, false, nil
		}
		dep, opErr := c.completeWithDownloads(ctx, name, declared, now, dep)
		if opErr != nil {
			return nil, false, opErr
		}
		return dep, true, nil
	}
	_, hit, err = c.store.Get(sourceNPM, name, cache.ClassNotFound, now)
	if err != nil {
		return nil, false, err
	}
	if hit {
		return degradedWithVersion(name, declared, types.FetchNotFound, "not found (cached)"), true, nil
	}
	return nil, false, nil
}

func (c *Client) fetchHTTP(ctx context.Context, name, declared, constraintText string, now time.Time, stale cache.Entry, hasStale bool) (*types.Dependency, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/"+encodeName(name), nil)
	if err != nil {
		return degradedWithVersion(name, declared, types.FetchNetwork, "could not construct npm request"), nil
	}
	if hasStale && stale.ETag != "" {
		req.Header.Set("If-None-Match", stale.ETag)
	}
	status, headers, body, err := c.requestMetadata(ctx, req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		kind, detail := requestFailure(err)

		return degradedWithVersion(name, declared, kind, detail), nil
	}
	switch status {
	case http.StatusNotModified:
		if !hasStale {
			return degradedWithVersion(name, declared, types.FetchNetwork, "304 without cached body"), nil
		}
		if err := c.store.Put(sourceNPM, name, cache.ClassOK, cache.Entry{
			ETag:      stale.ETag,
			Status:    http.StatusOK,
			FetchedAt: now,
			Body:      stale.Body,
		}); err != nil {
			return nil, fmt.Errorf("cache refresh %s: %w", name, err)
		}
		dep, err := parsePackument(name, declared, constraintText, stale.Body)
		if err != nil {
			return degradedWithVersion(name, declared, fetchKindFor(err), err.Error()), nil
		}
		dep, err = c.completeWithDownloads(ctx, name, declared, now, dep)
		if err != nil {
			return nil, fmt.Errorf("cache downloads for %s: %w", name, err)
		}
		return dep, nil
	case http.StatusOK:
		dep, err := parsePackument(name, declared, constraintText, body)
		if err != nil {
			if errors.Is(err, errNoCompatibleVersion) {
				if cacheErr := c.store.Put(sourceNPM, name, cache.ClassOK, cache.Entry{ETag: headers.Get("ETag"), Status: 200, FetchedAt: now, Body: body}); cacheErr != nil {
					return nil, fmt.Errorf("cache metadata %s: %w", name, cacheErr)
				}
			}
			return degradedWithVersion(name, declared, fetchKindFor(err), err.Error()), nil
		}
		if err := c.store.Put(sourceNPM, name, cache.ClassOK, cache.Entry{
			ETag:      headers.Get("ETag"),
			Status:    http.StatusOK,
			FetchedAt: now,
			Body:      body,
		}); err != nil {
			return nil, fmt.Errorf("cache metadata %s: %w", name, err)
		}
		dep, err = c.completeWithDownloads(ctx, name, declared, now, dep)
		if err != nil {
			return nil, fmt.Errorf("cache downloads for %s: %w", name, err)
		}
		return dep, nil
	case http.StatusNotFound:
		if err := c.store.Put(sourceNPM, name, cache.ClassNotFound, cache.Entry{
			Status:    http.StatusNotFound,
			FetchedAt: now,
			Body:      body,
		}); err != nil {
			return nil, fmt.Errorf("cache missing package %s: %w", name, err)
		}
		return degradedWithVersion(name, declared, types.FetchNotFound, "npm returned 404"), nil
	case http.StatusTooManyRequests:
		return degradedWithVersion(name, declared, types.FetchRateLimit, "npm returned 429"), nil
	default:
		return degradedWithVersion(name, declared, types.FetchNetwork, fmt.Sprintf("npm returned %d", status)), nil
	}
}

// completeWithDownloads adds weekly download facts, or degrades the Card when
// the downloads request fails as a Fetch error.
func (c *Client) completeWithDownloads(ctx context.Context, name, declared string, now time.Time, dep *types.Dependency) (*types.Dependency, error) {
	fetchErr, err := c.attachDownloads(ctx, dep, name, now)
	if err != nil {
		return nil, err
	}
	if fetchErr != nil {
		return degradedWithVersion(name, declared, types.FetchKind(fetchErr.Kind), fetchErr.Detail), nil
	}
	return dep, nil
}

func (c *Client) attachDownloads(ctx context.Context, dep *types.Dependency, name string, now time.Time) (*types.FetchError, error) {
	if e, hit, err := c.store.Get(sourceNPMDL, name, cache.ClassOK, now); err == nil && hit {
		if n, ok := parseDownloads(e.Body); ok {
			dep.WeeklyDownloads = &n
			return nil, nil
		}
		if err := c.store.Delete(sourceNPMDL, name, cache.ClassOK); err != nil {
			return nil, fmt.Errorf("remove corrupt downloads cache: %w", err)
		}
	} else if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.downloads+"/"+encodeName(name), nil)
	if err != nil {
		return fetchError(types.FetchNetwork, "could not construct npm request"), nil
	}
	status, _, body, err := c.request(ctx, req, maxDownloadsBody)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		kind, detail := requestFailure(err)

		return fetchError(kind, detail), nil
	}
	if status != http.StatusOK {
		kind := types.FetchNetwork
		if status == http.StatusTooManyRequests {
			kind = types.FetchRateLimit
		}
		if status == http.StatusNotFound {
			kind = types.FetchNotFound
		}
		return fetchError(kind, fmt.Sprintf("npm downloads returned %d", status)), nil
	}
	n, ok := parseDownloads(body)
	if !ok {
		return fetchError(types.FetchParse, "invalid downloads response"), nil
	}
	dep.WeeklyDownloads = &n
	if err := c.store.Put(sourceNPMDL, name, cache.ClassOK, cache.Entry{
		Status:    http.StatusOK,
		FetchedAt: now,
		Body:      body,
	}); err != nil {
		return nil, fmt.Errorf("write downloads cache: %w", err)
	}
	return nil, nil
}

type packument struct {
	Repository          repository              `json:"repository,omitempty"`
	RepositoriesChecked checked                 `json:"repositories_checked,omitempty"`
	LicensesChecked     checked                 `json:"licenses_checked,omitempty"`
	Name                string                  `json:"name"`
	DistTags            distTags                `json:"dist-tags"`
	Versions            map[string]*versionMeta `json:"versions"`
	Time                map[string]string       `json:"time"`
}

type distTags struct {
	Latest string `json:"latest"`
}

func (d *distTags) UnmarshalJSON(raw []byte) error {
	if bytes.Equal(raw, []byte("null")) {
		return nil
	}
	return jsonfields.Object(bytes.NewReader(raw), map[string]any{"latest": &d.Latest})
}

type versionMeta struct {
	Repository repository      `json:"repository,omitempty"`
	License    json.RawMessage `json:"license"`
	Dist       versionDist     `json:"dist,omitzero"`
}

// Share exact repository selection across fresh, cached and revalidated metadata.
func (p *packument) decode(r io.Reader) error {
	return jsonfields.Object(r, map[string]any{
		"name": &p.Name, "dist-tags": &p.DistTags, "versions": &p.Versions, "time": &p.Time,
		"repository": &p.Repository, "repositories_checked": &p.RepositoriesChecked,
		"licenses_checked": &p.LicensesChecked,
	})
}

func (v *versionMeta) UnmarshalJSON(raw []byte) error {
	var legacy json.RawMessage
	if err := jsonfields.Object(bytes.NewReader(raw), map[string]any{
		"repository": &v.Repository, "license": &v.License, "dist": &v.Dist,
		"licenses": &legacy,
	}); err != nil {
		return err
	}
	if len(legacy) != 0 && licenseString(v.License) == "" {
		if fallback := legacyLicense(legacy); fallback != "" {
			var err error
			v.License, err = json.Marshal(fallback)
			return err
		}
	}
	return nil
}

type versionDist struct {
	UnpackedSize *int64 `json:"unpackedSize"`
}

// A malformed optional dist must not discard the version's other facts.
func (d *versionDist) UnmarshalJSON(raw []byte) error {
	d.UnpackedSize = metric(raw, "unpackedSize", maxSafeInteger)
	return nil
}

// Match the exact wire key and keep absent or invalid values distinct from zero.
func metric(raw []byte, key string, limit int64) *int64 {
	var n *int64
	if jsonfields.Object(bytes.NewReader(raw), map[string]any{key: &n}) != nil || n == nil || *n < 0 || *n > limit {
		return nil
	}
	return n
}

var errNoCompatibleVersion = errors.New("no published version matches the declared range")
var errInvalidMetadata = errors.New("invalid npm metadata JSON")
var errResponseTooLarge = errors.New("registry response exceeds size limit")

func parsePackument(name, declared, rangeText string, body []byte) (*types.Dependency, error) {
	var p packument
	if err := p.decode(bytes.NewReader(body)); err != nil {
		return nil, err
	}
	if p.Name != name {
		return nil, errors.New("registry metadata name does not match requested package")
	}
	if p.Versions == nil {
		return nil, errInvalidMetadata
	}
	constraint, err := semver.NewConstraint(rangeText)
	if err != nil {
		return nil, err
	}
	selected := ""
	latest := p.DistTags.Latest
	if latest != "" && p.Versions[latest] != nil && matches(constraint, latest) {
		selected = latest
	}
	var best *semver.Version
	if selected == "" {
		for candidate, metadata := range p.Versions {
			v := publishedVersion(candidate)
			if metadata == nil || v == nil || v.Prerelease() != "" || !constraint.Check(v) {
				continue
			}
			// Build metadata has no semver precedence. Break ties by key so
			// iteration order cannot change the selected facts.
			if best == nil || v.GreaterThan(best) || (v.Equal(best) && candidate < selected) {
				best = v
				selected = candidate
			}
		}
	}
	meta, ok := p.Versions[selected]
	if selected == "" || !ok {
		return nil, errNoCompatibleVersion
	}
	dep := &types.Dependency{
		Name: name, Version: declared, License: licenseString(meta.License),
		UnpackedSizeBytes: meta.Dist.UnpackedSize,
	}
	if p.RepositoriesChecked {
		id := meta.Repository
		if id == "" {
			id = p.Repository
		}
		if id != unsupported {
			dep.Repository = string(id)
		}
	}
	if ts, ok := p.Time[selected]; ok {
		if published, err := time.Parse(time.RFC3339Nano, ts); err == nil {
			dep.LastPublish = published.UTC().Format(time.RFC3339)
		} else if published, err := time.Parse(time.RFC3339, ts); err == nil {
			dep.LastPublish = published.UTC().Format(time.RFC3339)
		}
	}
	return dep, nil
}

func publishedVersion(candidate string) *semver.Version {
	v, err := semver.StrictNewVersion(strings.TrimPrefix(candidate, "v"))
	if err != nil || max(v.Major(), v.Minor(), v.Patch()) > maxSafeInteger {
		return nil
	}
	return v
}

func matches(c *semver.Constraints, candidate string) bool {
	v := publishedVersion(candidate)
	if v == nil || !c.Check(v) {
		return false
	}
	if v.Prerelease() == "" {
		return true
	}
	// Masterminds enables all prereleases for a comparator set containing
	// one. npm requires a prerelease on this exact tuple in a matching set.
	// String expands hyphen ranges and separates individual comparators.
	for group := range strings.SplitSeq(c.String(), " || ") {
		set, err := semver.NewConstraint(group)
		if err != nil || !set.Check(v) {
			continue
		}
		for _, term := range strings.Fields(group) {
			bound, err := semver.NewVersion(strings.TrimLeft(term, "<>=!~^"))
			if err == nil && bound.Prerelease() != "" && bound.Major() == v.Major() &&
				bound.Minor() == v.Minor() && bound.Patch() == v.Patch() {
				return true
			}
		}
	}
	return false
}

func npmRange(declared string) (string, error) {
	rangeText := strings.TrimSpace(declared)
	if rangeText == "" {
		return "", errors.New("unsupported npm declaration")
	}
	lower := strings.ToLower(rangeText)
	for _, prefix := range []string{"npm:", "workspace:", "file:", "link:", "git:", "git+", "http:", "https:", "github:"} {
		if strings.HasPrefix(lower, prefix) {
			return "", errors.New("unsupported npm declaration")
		}
	}
	if strings.Contains(rangeText, "/") {
		return "", errors.New("unsupported npm declaration")
	}
	// The constraint library also understands non-npm operators.
	if strings.ContainsAny(rangeText, "!,") || strings.Contains(rangeText, "=>") || strings.Contains(rangeText, "=<") {
		return "", errors.New("unsupported npm version range")
	}
	constraint, err := semver.NewConstraint(rangeText)
	if err != nil {
		return "", errors.New("unsupported npm version range")
	}
	// Work on validated comparators so spaces, hyphens and OR groups keep
	// their meaning. Both latest and the stable fallback use these bounds.
	groups := strings.Split(constraint.String(), " || ")
	for i, group := range groups {
		terms := strings.Fields(group)
		bounds := terms[:0]
		for _, term := range terms {
			if !validNPMCore(term) {
				return "", errors.New("unsupported npm version range")
			}
			if bound := npmBound(term); bound != "" {
				bounds = append(bounds, bound)
			}
		}
		if len(bounds) == 0 {
			groups[i] = "*"
		} else {
			groups[i] = strings.Join(bounds, " ")
		}
	}
	// npm collapses the whole OR to * when one alternative is unrestricted.
	// Validate every group first so a wildcard cannot hide malformed input.
	if slices.Contains(groups, "*") {
		return "*", nil
	}
	normalized := strings.Join(groups, " || ")
	if len(normalized) > semver.MaxConstraintLen {
		return "", errors.New("unsupported npm version range")
	}
	return normalized, nil
}

// Masterminds permits a wider numeric range than node-semver. Only the
// major, minor and patch are bounded, not prerelease or build identifiers.
func validNPMCore(term string) bool {
	raw := strings.TrimLeft(term, "<>=~^")
	op := term[:len(term)-len(raw)]
	version := strings.TrimPrefix(raw, "v")
	core, _, _ := strings.Cut(version, "-")
	core, _, _ = strings.Cut(core, "+")
	var parts [3]uint64
	n := 0
	wildcard := false
	for part := range strings.SplitSeq(core, ".") {
		switch part {
		case "*", "x", "X":
			wildcard = true
		default:
			if wildcard || n == len(parts) || (len(part) > 1 && part[0] == '0') {
				return false
			}
			value, err := strconv.ParseUint(part, 10, 64)
			if err != nil || value > maxSafeInteger {
				return false
			}
			parts[n] = value
			n++
		}
	}
	// npm expands some ranges by incrementing a component. The resulting
	// comparator must also fit (for example, >1.2 becomes >=1.3.0).
	if n == 0 {
		return true
	}
	switch op {
	case "^":
		for _, value := range parts[:n] {
			if value != 0 {
				return value < maxSafeInteger
			}
		}
	case "~", "~>":
		return parts[min(n, 2)-1] < maxSafeInteger
	case "", "=", ">", "<=":
		return n == 3 || parts[n-1] < maxSafeInteger
	}
	return true
}

// npm drops the redundant >=0.0.0 floor, so another term can opt in to a
// prerelease of 0.0.0. Masterminds also omits the upper bound for ~0.0.0.
func npmBound(term string) string {
	raw := strings.TrimLeft(term, "<>=!~^")
	op := term[:len(term)-len(raw)]
	version, _, _ := strings.Cut(strings.TrimPrefix(raw, "v"), "+")
	if strings.Contains(version, "-") {
		if (op == "~" || op == "~>") && strings.HasPrefix(version, "0.0.0-") {
			return ">=" + version + " <0.1.0-0"
		}
		return term
	}
	prefix := strings.TrimRight(version, ".xX*")
	switch prefix {
	case "":
		if op == "<" || op == ">" {
			return "<0.0.0-0"
		}
		return ""
	case "0", "0.0", "0.0.0":
		switch op {
		case ">=":
			return ""
		case "^", "~", "~>", "", "=":
			if prefix == "0" {
				return "<1.0.0-0"
			}
			if prefix == "0.0" || op == "~" || op == "~>" {
				return "<0.1.0-0"
			}
			if op == "^" {
				return "<0.0.1-0"
			}
		}
	}
	// Strict partial bounds exclude prereleases at the boundary.
	// <1.2 means <1.2.0-0 and >1.2 means >=1.3.0.
	if (op != "<" && op != ">") || strings.Count(prefix, ".") > 1 {
		return term
	}
	v, err := semver.NewVersion(prefix)
	if err != nil {
		return term
	}
	if op == "<" {
		return "<" + v.String() + "-0"
	}
	if strings.Contains(prefix, ".") {
		return ">=" + v.IncMinor().String()
	}
	return ">=" + v.IncMajor().String()
}

// ValidPackageName reports whether name is a supported npm package identity.
func ValidPackageName(name string) bool {
	return types.ValidPackageName(name)
}

func licenseString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		s = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				return -1
			}
			return r
		}, s)
		if strings.TrimSpace(s) == "" {
			return ""
		}
		return s
	}
	return ""
}

func parseDownloads(body []byte) (int, bool) {
	n := metric(body, "downloads", int64(int(^uint(0)>>1)))
	if n == nil {
		return 0, false
	}
	return int(*n), true
}

func (c *Client) request(ctx context.Context, req *http.Request, limit int64) (int, http.Header, []byte, error) {
	return c.doRequest(ctx, req, func(r io.Reader) ([]byte, error) {
		return readBounded(r, limit)
	})
}

func (c *Client) requestMetadata(ctx context.Context, req *http.Request) (int, http.Header, []byte, error) {
	return c.doRequest(ctx, req, func(r io.Reader) ([]byte, error) {
		return slimMetadata(r, maxMetadataRead, maxMetadataBody)
	})
}

func (c *Client) doRequest(ctx context.Context, req *http.Request, readBody func(io.Reader) ([]byte, error)) (int, http.Header, []byte, error) {
	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-ctx.Done():
		return 0, nil, nil, ctx.Err()
	}
	requestCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	resp, err := c.http.Do(req.Clone(requestCtx))
	if err != nil {
		return 0, nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, resp.Header, nil, nil
	}
	body, err := readBody(resp.Body)
	if err != nil {
		return 0, nil, nil, err
	}
	return resp.StatusCode, resp.Header, body, nil
}

func readBounded(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, errResponseTooLarge
	}
	return body, nil
}

// slimMetadata streams a full npm packument and keeps only the fields depdeck
// uses: name, dist-tags, per-version license and size, normalized repository hints, and the time map. Abbreviated
// packuments (Accept: application/vnd.npm.install-v1+json) omit both license
// and the per-version time map, so they cannot replace the full document.
func slimMetadata(r io.Reader, readLimit, retainLimit int64) ([]byte, error) {
	var p packument
	reader := &capReader{r: r, limit: readLimit}
	err := p.decode(reader)
	if reader.n > readLimit {
		return nil, errResponseTooLarge
	}
	if reader.readErr != nil {
		return nil, reader.readErr
	}
	if err != nil {
		return nil, errInvalidMetadata
	}
	p.RepositoriesChecked = true
	p.LicensesChecked = true
	if p.projectionTooLarge() {
		p.clearRepositories()
	}
	slim, err := json.Marshal(p)
	if err != nil || int64(len(slim)) <= retainLimit {
		return slim, err
	}
	// A cache migration marker must never displace existing metadata.
	p.LicensesChecked = false
	slim, err = json.Marshal(p)
	if err != nil || int64(len(slim)) <= retainLimit {
		return slim, err
	}
	// Drop optional identities before npm facts, retaining the marker if possible.
	p.clearRepositories()
	slim, err = json.Marshal(p)
	if err != nil || int64(len(slim)) <= retainLimit {
		return slim, err
	}
	p.RepositoriesChecked = false
	slim, err = json.Marshal(p)
	if err != nil || int64(len(slim)) <= retainLimit {
		return slim, err
	}
	// Preserve previously usable packuments at the retention limit.
	hasSizes := false
	for _, v := range p.Versions {
		if v != nil && v.Dist.UnpackedSize != nil {
			v.Dist = versionDist{}
			hasSizes = true
		}
	}
	if hasSizes {
		p.RepositoriesChecked = true
		slim, err = json.Marshal(p)
		if err != nil || int64(len(slim)) <= retainLimit {
			return slim, err
		}
		p.RepositoriesChecked = false
		slim, err = json.Marshal(p)
		if err != nil {
			return nil, err
		}
		if int64(len(slim)) <= retainLimit {
			return slim, nil
		}
	}
	return nil, errResponseTooLarge
}

// capReader counts bytes and fails when the read exceeds limit. One extra byte
// is allowed so a document that ends exactly on the limit is still accepted.
type capReader struct {
	r       io.Reader
	n       int64
	limit   int64
	readErr error
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.n > c.limit {
		return 0, errResponseTooLarge
	}
	remain := c.limit - c.n + 1
	if remain <= 0 {
		return 0, errResponseTooLarge
	}
	if int64(len(p)) > remain {
		p = p[:remain]
	}
	n, err := c.r.Read(p)
	if err != nil && err != io.EOF {
		c.readErr = err
	}
	c.n += int64(n)
	if c.n > c.limit {
		return n, errResponseTooLarge
	}
	return n, err
}

func degradedWithVersion(name, declared string, kind types.FetchKind, detail string) *types.Dependency {
	dep := degraded(name, kind, detail)
	dep.Version = declared
	return dep
}

func fetchError(kind types.FetchKind, detail string) *types.FetchError {
	return &types.FetchError{Source: sourceNPM, Kind: kind, Detail: detail}
}

func fetchKindFor(err error) types.FetchKind {
	if errors.Is(err, errNoCompatibleVersion) {
		return types.FetchNotFound
	}
	return types.FetchParse
}

func degraded(name string, kind types.FetchKind, detail string) *types.Dependency {
	return &types.Dependency{
		Name: name,
		Errors: []types.FetchError{{
			Source: sourceNPM,
			Kind:   kind,
			Detail: detail,
		}},
	}
}

func requestFailure(err error) (types.FetchKind, string) {
	var transport net.Error
	switch {
	case errors.Is(err, errResponseTooLarge):
		return types.FetchParse, "npm response exceeds size limit"
	case errors.Is(err, errInvalidMetadata):
		return types.FetchParse, errInvalidMetadata.Error()
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &transport) && transport.Timeout():
		return types.FetchTimeout, "npm request timed out"
	default:
		return types.FetchNetwork, "npm request failed"
	}
}

func encodeName(name string) string {
	return url.PathEscape(name)
}

func trimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}
