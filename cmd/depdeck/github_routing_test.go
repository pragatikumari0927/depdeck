package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// Only the test subprocess maps the fixed production destination to loopback.
type fixtureGitHub string

func (dst fixtureGitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != "api.github.com" || r.URL.User != nil || r.URL.RawQuery != "" || r.Method != "GET" || len(r.Header) != 0 || r.Body != nil {
		return nil, fmt.Errorf("unexpected GitHub request")
	}
	endpoint, err := url.Parse(string(dst))
	if err != nil {
		return nil, err
	}
	local := r.Clone(r.Context())
	local.URL.Scheme, local.URL.Host, local.Host = endpoint.Scheme, endpoint.Host, endpoint.Host
	return http.DefaultTransport.RoundTrip(local)
}

func TestGitHubRouting(t *testing.T) {
	var mu sync.Mutex
	var npmCalls atomic.Int32
	var lookups []string
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if !strings.HasPrefix(path, "/repos/") {
			npmCalls.Add(1)
		}
		switch {
		case strings.HasPrefix(path, "/repos/"):
			mu.Lock()
			lookups = append(lookups, path)
			mu.Unlock()
			if path == "/repos/org/other" {
				http.Error(w, "never show this", 500)
				return
			}
			_, _ = fmt.Fprint(w, `{"full_name":"ORG/Shared","private":false,"stargazers_count":17}`)
		case strings.HasPrefix(path, "/downloads/"):
			if path == "/downloads/broken" {
				w.WriteHeader(404)
				return
			}
			_, _ = fmt.Fprint(w, `{"downloads":10000}`)
		case path == "/child":
			t.Error("local workspace reference queried")
			w.WriteHeader(404)
		default:
			id := "shared"
			if path == "/dev" {
				id = "other"
			}
			if path == "/broken" {
				id = "excluded"
			}
			_, _ = fmt.Fprintf(w, `{"name":%q,"versions":{"1.0.0":{"repository":"github:Org/%s","license":"MIT"}}}`, path[1:], id)
		}
	}))
	defer fixture.Close()
	expect := func(want string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if strings.Join(lookups, ",") != want {
			t.Errorf("lookups %v, want %q", lookups, want)
		}
		lookups = nil
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	project := manifest(t, "private-project", `{"dependencies":{"a":"*","b":"*","broken":"*"},"devDependencies":{"dev":"*"}}`)
	cacheDir := t.TempDir()
	cmd := func(ctx context.Context, args ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, binary, append([]string{"-test.run=^TestFixtureProcess$", "--"}, args...)...)
		c.Dir = project
		c.Env = append(c.Environ(), "DEPDECK_TEST_FIXTURE_URL="+fixture.URL, "DEPDECK_TEST_CACHE="+cacheDir)
		return c
	}
	t.Run("bypass both caches", func(t *testing.T) {
		isolated := t.TempDir()
		cached := func(ctx context.Context, args ...string) *exec.Cmd {
			c := cmd(ctx, args...)
			c.Env = append(c.Env, "DEPDECK_TEST_CACHE_ON=1", "DEPDECK_TEST_CACHE="+isolated)
			return c
		}
		cliResult(t, cached, 0, "scan", "--github", "--json")
		expect("/repos/org/other,/repos/org/shared")
		if n := npmCalls.Load(); n != 8 {
			t.Fatalf("cold npm calls = %d, want four metadata and four download requests", n)
		}
		cliResult(t, cached, 0, "scan", "--github", "--json")
		expect("/repos/org/other")
		// Only the failed npm downloads response is uncached.
		if n := npmCalls.Load(); n != 9 {
			t.Fatalf("warm npm calls = %d, want one retry", n-8)
		}
		cliResult(t, cached, 0, "scan", "--github", "--json", "--no-cache")
		expect("/repos/org/other,/repos/org/shared")
		if n := npmCalls.Load(); n != 17 {
			t.Fatalf("bypass npm calls = %d, want eight", n-9)
		}
	})
	cliResult(t, cmd, 0, "scan", "--json")
	cliResult(t, cmd, 0, "scan", "--github=false", "--json")
	expect("")
	raw, _ := cliResult(t, cmd, 0, "scan", "--github", "--json", "--no-cache")
	expect("/repos/org/other,/repos/org/shared")
	if strings.Count(raw, `"stars":17`) != 2 || !strings.Contains(raw, `"source":"github","kind":"network"`) || strings.Count(raw, `"rarity":"Legendary"`) != 3 || strings.Contains(raw, "never show") {
		t.Fatal(raw)
	}
	ctx, s := connectMCP(t, cmd)
	callData(ctx, t, s, "check_deck", map[string]any{"path": project})
	callData(ctx, t, s, "get_card", map[string]any{"name": "a"})
	expect("")
	filtered := callData(ctx, t, s, "list_deck", map[string]any{"path": project, "tag": "dependencies", "github": true})
	if strings.Count(string(filtered), `"stars":17`) != 2 || strings.Contains(string(filtered), "org/other") {
		t.Fatal(string(filtered))
	}
	expect("/repos/org/shared")
	failed := callData(ctx, t, s, "get_card", map[string]any{"name": "dev", "github": true})
	if !strings.Contains(string(failed), `"source":"github"`) || !strings.Contains(string(failed), `"license":"MIT"`) {
		t.Fatal(string(failed))
	}
	expect("/repos/org/other")
	if err := os.WriteFile(filepath.Join(project, "package.json"), []byte(`{"workspaces":["packages/*"],"dependencies":{"child":"*","a":"*"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(project, "packages", "child")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(child, "package.json"), []byte(`{"name":"child","dependencies":{"b":"*"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	grouped, _ := cliResult(t, cmd, 0, "scan", "--github", "--workspaces", "--json")
	expect("/repos/org/shared")
	var e wireEnvelope
	if json.Unmarshal([]byte(grouped), &e) != nil || e.SchemaVersion != "1.3" || e.Tool != "list_workspace_decks" || strings.Count(grouped, `"stars":17`) != 2 || !strings.Contains(grouped, `"workspace_path":"packages/child"`) {
		t.Fatal(grouped)
	}
	html, _ := cliResult(t, cmd, 0, "scan", "--github", "--workspaces", "--out", "-")
	expect("/repos/org/shared")
	if strings.Count(html, "17 stars") != 2 || !strings.Contains(html, "Local workspace reference") {
		t.Error("workspace GitHub rows")
	}
}
