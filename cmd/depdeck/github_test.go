package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pragatikumari0927/depdeck/pkg/cache"
)

func testGitHubOptIn(t *testing.T, cmd func(context.Context, ...string) *exec.Cmd, store *cache.Store) {
	project := manifest(t, "repo project", `{"dependencies":{"one":"1"},"devDependencies":{"no-repo":"*"},"peerDependencies":{"other-host":"^2"},"bundleDependencies":true}`)
	put := func(source, name, body string) {
		if err := store.Put(source, name, cache.ClassOK, cache.Entry{Status: 200, FetchedAt: time.Now(), Body: []byte(body)}); err != nil {
			t.Fatal(err)
		}
	}
	put("npm", "one", `{"name":"one","repositories_checked":true,"repository":"github:default/repo","versions":{"1.0.0":{"license":"MIT","repository":"github:owner/repo"}},"time":{"1.0.0":"2025-01-01T00:00:00Z"}}`)
	put("npm", "no-repo", `{"name":"no-repo","versions":{"1.0.0":{"license":"MIT"}}}`)
	for _, n := range []string{"one", "no-repo"} {
		put("npm-downloads", n, `{"downloads":0}`)
	}
	put("github", "owner/repo", `{"repository":"owner/repo","stars":0}`)
	check := func(raw []byte, tool string, enabled bool) map[string]any {
		t.Helper()
		var e struct {
			Schema string `json:"schema_version"`
			Tool   string
			Data   map[string]any
		}
		version := "1.1"
		if enabled {
			version = "1.3"
		}
		if json.Unmarshal(raw, &e) != nil || e.Schema != version || e.Tool != tool {
			t.Fatalf("envelope: %s", raw)
		}
		return e.Data
	}
	args := []string{"scan", "--github", "--json", project}
	raw, stderr := cliResult(t, cmd, 0, args...)
	if stderr != "" {
		t.Fatal(stderr)
	}
	got := check([]byte(raw), "scan", true)
	deps := got["dependencies"].([]any)
	card := deps[1].(map[string]any)
	want := map[string]any{"repository": "owner/repo", "stars": float64(0)}
	if len(deps) != 2 || deps[0].(map[string]any)["github"] != nil || card["rarity"] != "Common" || card["license"] != "MIT" || !reflect.DeepEqual(card["github"], want) {
		t.Fatalf("cards: %s", raw)
	}
	plain, _ := cliResult(t, cmd, 0, "scan", "--json", project)
	old := check([]byte(plain), "scan", false)
	delete(card, "github")
	if !reflect.DeepEqual(got, old) {
		t.Fatal("opt-in changed npm facts")
	}
	card["github"] = want
	cliResult(t, cmd, 2, "check", "--github", project)
	html, _ := cliResult(t, cmd, 0, "scan", "--github", "--out", "-", project)
	if !strings.Contains(html, "owner/repo") || !strings.Contains(html, "0 stars") {
		t.Fatal("missing repository or verified zero")
	}
	ctx, session := connectMCP(t, cmd)
	input := map[string]any{"path": project, "github": true}
	list := check(callData(ctx, t, session, "list_deck", input), "list_deck", true)
	if !reflect.DeepEqual(list, got) {
		t.Fatal("list and scan differ")
	}
	standalone := check(callData(ctx, t, session, "get_card", map[string]any{"name": "one", "github": true}), "get_card", true)
	if standalone["tag"] != nil || standalone["version"] != nil || !reflect.DeepEqual(standalone["github"], want) {
		t.Fatalf("standalone: %v", standalone)
	}
	meta := check(callData(ctx, t, session, "render_deck", input), "render_deck", false)
	b, err := os.ReadFile(filepath.Join(project, "deck.html"))
	if err != nil || string(b) != html || meta["bytes"] != float64(len(html)) {
		t.Fatalf("render: %v %v", meta, err)
	}
	t.Run("appendix_with_github", func(t *testing.T) {
		raw, _ := cliResult(t, cmd, 0, "scan", "--github", "--include=peer,bundled", "--json", project)
		with := check([]byte(raw), "scan", true)
		query := map[string]any{"path": project, "github": true, "include": []string{"bundled", "peer"}}
		remote := check(callData(ctx, t, session, "list_deck", query), "list_deck", true)
		if !reflect.DeepEqual(with, remote) || !reflect.DeepEqual(with["dependencies"], deps) {
			t.Fatalf("appendix changed enriched roster: %s", raw)
		}
		rows := with["additional"].(map[string]any)["entries"].([]any)
		if len(rows) != 2 || rows[0].(map[string]any)["name"] != "other-host" || rows[1].(map[string]any)["name"] != "one" {
			t.Fatalf("unexpected declarations: %v", rows)
		}
		page, _ := cliResult(t, cmd, 0, "scan", "--github", "--include=peer,bundled", "--project-label", "Root & host", "--out", "-", project)
		query["project_label"] = "Root & host"
		query["out"] = "appendix.html"
		meta := check(callData(ctx, t, session, "render_deck", query), "render_deck", false)
		saved, err := os.ReadFile(filepath.Join(project, "appendix.html"))
		if err != nil || string(saved) != page || meta["cards"] != float64(2) || meta["bytes"] != float64(len(page)) ||
			!strings.Contains(page, "Root &amp; host") || !strings.Contains(page, "other-host") || !strings.Contains(page, "0 stars") {
			t.Fatalf("combined render: %v %v", meta, err)
		}
	})
	input["tag"] = "devDependencies"
	filtered := check(callData(ctx, t, session, "list_deck", input), "list_deck", true)
	if !reflect.DeepEqual(filtered["dependencies"], deps[:1]) {
		t.Fatal(filtered)
	}
	for _, v := range []any{nil, "true", 1} {
		input["github"] = v
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_deck", Arguments: input})
		if err == nil && !result.IsError {
			t.Errorf("accepted github=%v", v)
		}
	}
	input = map[string]any{"path": project, "github": false}
	if !reflect.DeepEqual(check(callData(ctx, t, session, "list_deck", input), "list_deck", false), old) {
		t.Fatal("false opt-in changed results")
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "check_deck", Arguments: input})
	if err == nil && !result.IsError {
		t.Error("check_deck accepted github")
	}
}
