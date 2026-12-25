package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pragatikumari0927/depdeck/internal/pipeline"
	"github.com/pragatikumari0927/depdeck/pkg/cache"
	"github.com/pragatikumari0927/depdeck/pkg/registry"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

const mixedRoster = `{"dependencies":{"fresh":"^1.0.0"},"devDependencies":{"missing":"^1.0.0"}}`

func TestInstalledVersionFromBuildInfo(t *testing.T) {
	modulePath := "github.com/pragatikumari0927/depdeck"
	tests := []struct {
		name string
		info *debug.BuildInfo
		want string
	}{
		{
			name: "tagged module version is canonicalized",
			info: &debug.BuildInfo{Main: debug.Module{Path: modulePath, Version: "v1.1.0"}},
			want: "1.1.0",
		},
		{
			name: "pseudo-version stays identifiable but is not a release tag",
			info: &debug.BuildInfo{Main: debug.Module{Path: modulePath, Version: "v1.1.1-0.20261125000000-abcdef123456"}},
			want: "1.1.1-0.20261125000000-abcdef123456",
		},
		{
			name: "local development build stays dev",
			info: &debug.BuildInfo{Main: debug.Module{Path: modulePath, Version: "(devel)"}},
			want: "dev",
		},
		{
			name: "local VCS build stays dev",
			info: &debug.BuildInfo{
				Main:     debug.Module{Path: modulePath, Version: "v1.1.0"},
				Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abcdef123456"}},
			},
			want: "dev",
		},
		{name: "missing build metadata stays dev", info: nil, want: "dev"},
		{
			name: "another module cannot claim depdeck identity",
			info: &debug.BuildInfo{Main: debug.Module{Path: "example.com/other", Version: "v1.1.0"}},
			want: "dev",
		},
		{
			name: "invalid module version stays dev",
			info: &debug.BuildInfo{Main: debug.Module{Path: modulePath, Version: "release-candidate"}},
			want: "dev",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := installedVersionFromBuildInfo(test.info); got != test.want {
				t.Fatalf("installed version = %q, want %q", got, test.want)
			}
		})
	}
}

func TestLinkerVersionTakesPrecedenceOverModuleVersion(t *testing.T) {
	info := &debug.BuildInfo{Main: debug.Module{
		Path:    "github.com/pragatikumari0927/depdeck",
		Version: "v1.0.0",
	}}
	if got := resolveBuildVersion("1.1.0", info); got != "1.1.0" {
		t.Fatalf("linker-provided version = %q, want 1.1.0", got)
	}
}

type wireEnvelope struct {
	SchemaVersion string          `json:"schema_version"`
	GeneratedAt   string          `json:"generated_at"`
	GeneratedBy   string          `json:"generated_by"`
	Tool          string          `json:"tool"`
	Data          json.RawMessage `json:"data"`
}

func assertFixtureSizes(t *testing.T, deps []types.Dependency) {
	t.Helper()
	for _, d := range deps {
		if d.Name == "fresh" {
			if d.UnpackedSizeBytes == nil || *d.UnpackedSizeBytes != 245760 {
				t.Errorf("expected 245760 unpacked bytes for fresh, got %+v", d)
			}
		} else if d.UnpackedSizeBytes != nil {
			t.Errorf("unexpected size for %s: %d", d.Name, *d.UnpackedSizeBytes)
		}
	}
}

func TestReleaseBinaryOffline(t *testing.T) {
	root := t.TempDir()
	binary := filepath.Join(root, "depdeck.exe")
	build := exec.Command("go", "build", "-ldflags", "-X github.com/pragatikumari0927/depdeck/pkg/types.BuildVersion=1.0.0-test", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build depdeck: %v\n%s", err, output)
	}

	var outbound atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		outbound.Add(1)
		http.Error(w, "unexpected external request", http.StatusBadGateway)
	}))
	defer proxy.Close()
	home := t.TempDir()
	cacheBase := filepath.Join(home, "Library", "Caches")
	env := []string{
		"HOME=" + home, "USERPROFILE=" + home,
		"LOCALAPPDATA=" + cacheBase, "XDG_CACHE_HOME=" + cacheBase,
		"HTTP_PROXY=" + proxy.URL, "HTTPS_PROXY=" + proxy.URL, "NO_PROXY=",
	}
	t.Cleanup(func() {
		if count := outbound.Load(); count != 0 {
			t.Errorf("seeded-cache processes attempted %d outbound requests", count)
		}
	})
	store, err := cache.New(filepath.Join(cacheBase, "depdeck"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	put := func(source, name string, class cache.Class, status int, body string) {
		t.Helper()
		if err := store.Put(source, name, class, cache.Entry{Status: status, FetchedAt: now, Body: []byte(body)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"fresh", "unlicensed", "also-unlicensed"} {
		license := "MIT"
		if name != "fresh" {
			license = ""
		}
		put("npm", name, cache.ClassOK, 200, packument(name, license, now))
		put("npm-downloads", name, cache.ClassOK, 200, `{"downloads":0}`)
	}
	put("npm", "missing", cache.ClassNotFound, 404, "")

	project := manifest(t, "project with spaces", mixedRoster)
	emptyProject := manifest(t, "empty", "{}")
	command := func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Dir = project
		cmd.Env = append(cmd.Environ(), env...)
		return cmd
	}
	t.Run("cargo", func(t *testing.T) { testCargoProcess(t, command) })
	t.Run("github", func(t *testing.T) { testGitHubOptIn(t, command, store) })
	t.Run("appendix_rejects_cargo", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte("[package]\nname='demo'\nversion='1.0.0'\n"), 0600); err != nil {
			t.Fatal(err)
		}
		stdout, stderr := cliResult(t, command, 2, "scan", "--ecosystem", "cargo", "--include=peer", dir)
		if stdout != "" || !strings.Contains(stderr, "--include") {
			t.Fatalf("unexpected rejection: %q %q", stdout, stderr)
		}
		ctx, session := connectMCP(t, command)
		for _, tool := range []string{"list_deck", "render_deck"} {
			r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: map[string]any{"path": dir, "ecosystem": "cargo", "include": []string{"peer"}}})
			if err != nil || !r.IsError || len(r.Content) != 1 || !strings.Contains(r.Content[0].(*mcp.TextContent).Text, "include") {
				t.Fatalf("%s: %+v %v", tool, r, err)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "cargo-deck.html")); !os.IsNotExist(err) {
			t.Fatal("created Cargo output")
		}
	})
	t.Run("appendix_overflow", func(t *testing.T) {
		dir := manifest(t, "over budget", `{"peerDependencies":{"huge":"`+strings.Repeat("x", 512<<10)+`"}}`)
		out := filepath.Join(dir, "deck.html")
		if err := os.WriteFile(out, []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{out, "-"} {
			stdout, stderr := cliResult(t, command, 2, "scan", "--include=peer", "--out", path, dir)
			if stdout != "" || !strings.Contains(stderr, "512 KiB") {
				t.Fatalf("overflow: %d stdout bytes, stderr %q", len(stdout), stderr)
			}
		}
		if b, err := os.ReadFile(out); err != nil || string(b) != "original" {
			t.Fatal("replaced existing output")
		}
		ctx, session := connectMCP(t, command)
		r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "render_deck", Arguments: map[string]any{"path": dir, "out": "new.html", "include": []string{"peer"}}})
		if err != nil || !r.IsError || len(r.Content) != 1 || !strings.Contains(r.Content[0].(*mcp.TextContent).Text, "512 KiB") {
			t.Fatalf("MCP overflow: %+v, %v", r, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "new.html")); !os.IsNotExist(err) {
			t.Fatal("MCP created output")
		}
	})
	t.Run("appendix", func(t *testing.T) {
		dir := manifest(t, "appendix", `{
    "dependencies":{"fresh":"^1.0.0"},
    "peerDependencies":{"fresh":">=1","@demo/host":"^2"},
    "peerDependenciesMeta":{"@demo/host":{"optional":true}},
    "bundledDependencies":["fresh","fresh"],
    "PeerDependencies":{"phantom":"1"}, "PeerDependenciesMeta":null, "BundledDependencies":false
  }`)
		var want any
		if err := json.Unmarshal([]byte(`{
    "entries":[
      {"kind":"peer","name":"@demo/host","declared_version":"^2","optional":true,"source":"package.json"},
      {"kind":"peer","name":"fresh","declared_version":">=1","optional":false,"source":"package.json"},
      {"kind":"bundled","name":"fresh","declared_version":"^1.0.0","source":"package.json"}
    ],"coverage":{"peer":"complete","bundled":"complete"},"warnings":[]
  }`), &want); err != nil {
			t.Fatal(err)
		}
		ctx, session := connectMCP(t, command)
		include := []string{"peer", "bundled"}
		t.Run("list", func(t *testing.T) {
			raw := callData(ctx, t, session, "list_deck", map[string]any{"path": dir, "include": include, "tag": "devDependencies"})
			got := decodeData[map[string]any](t, raw, "list_deck", "1.0.0-test")
			if !reflect.DeepEqual(got["additional"], want) || !reflect.DeepEqual(got["dependencies"], []any{}) {
				t.Fatalf("filtered list: %s", raw)
			}
		})
		raw, _ := cliResult(t, command, 0, "scan", "--json", "--include", "bundled,peer", dir)
		scan := decodeData[map[string]any](t, []byte(raw), "scan", "1.0.0-test")
		reply := callData(ctx, t, session, "list_deck", map[string]any{"path": dir, "include": include})
		list := decodeData[map[string]any](t, reply, "list_deck", "1.0.0-test")
		if !reflect.DeepEqual(scan, list) || !reflect.DeepEqual(scan["additional"], want) {
			t.Fatalf("CLI %s, MCP %s", raw, reply)
		}
		delete(scan, "additional")
		plain, _ := cliResult(t, command, 0, "scan", "--json", dir)
		if !reflect.DeepEqual(scan, decodeData[map[string]any](t, []byte(plain), "scan", "1.0.0-test")) {
			t.Fatal("direct scan changed")
		}
		html, _ := cliResult(t, command, 0, "scan", "--include=peer,bundled", "--out", "-", dir)
		result := callData(ctx, t, session, "render_deck", map[string]any{"path": dir, "include": include})
		meta := decodeData[map[string]any](t, result, "render_deck", "1.0.0-test")
		saved, err := os.ReadFile(filepath.Join(dir, "deck.html"))
		if err != nil || string(saved) != html || meta["cards"] != float64(1) || meta["bytes"] != float64(len(html)) ||
			!strings.Contains(html, "@demo/host") || !strings.Contains(html, "Bundled declarations") {
			t.Fatalf("render parity: %v, %s", err, result)
		}
		for _, args := range [][]string{{"scan", "--include="}, {"scan", "--include=peer,peer"}, {"scan", "--include=transitive"}, {"scan", "--include=peer", "--include=bundled"}, {"scan", "--workspaces", "--include=bundled"}, {"check", "--include=peer"}} {
			cliResult(t, command, 2, append(args, dir)...)
		}
	})
	t.Run("cli", func(t *testing.T) {
		testManifestOutputGuard(t, command, project)
		cases := []struct {
			name string
			args []string
			code int
			want string
		}{
			{"help", []string{"--help"}, 0, "depdeck mcp"},
			{"version", []string{"--version"}, 0, "depdeck 1.0.0-test"},
			{"usage", nil, 2, ""},
			{"mcp_usage", []string{"mcp", "extra"}, 2, ""},
			{"mcp_help", []string{"mcp", "--help"}, 0, "Start the MCP server over standard input and output."},
			{"write_failure", []string{"scan", "--out", project}, 2, ""},
			{"invalid_manifest", []string{"scan", manifest(t, "invalid", "{")}, 2, ""},
			{"missing_manifest", []string{"scan", t.TempDir()}, 2, ""},
			{"null_manifest", []string{"check", manifest(t, "null", "null")}, 2, ""},
			{"ai", []string{"scan", "--flavor=ai"}, 2, ""},
			{"stdout_html", []string{"scan", "--out", "-"}, 0, "<!DOCTYPE html>"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				stdout, stderr := cliResult(t, command, tc.code, tc.args...)
				if tc.want != "" && !strings.Contains(stdout, tc.want) {
					t.Fatalf("stdout = %q, want %q", stdout, tc.want)
				}
				if tc.code == 0 && tc.name == "mcp_help" && stderr != "" {
					t.Fatalf("MCP help wrote to stderr: %q", stderr)
				}
				if tc.code == 2 && (stdout != "" || stderr == "") {
					t.Fatalf("stdout = %q, stderr = %q", stdout, stderr)
				}
			})
		}
		t.Run("manifest_guidance", func(t *testing.T) {
			missingFile := filepath.Join(t.TempDir(), "missing.json")
			missingManifest := t.TempDir()
			malformed := manifest(t, "malformed project", "{")
			wrongType := manifest(t, "wrong declaration", `{"dependencies":{"fresh":1}}`)
			for _, tc := range []struct {
				name string
				args []string
				want string
				hint string
			}{
				{"missing_path", []string{"check", "--json", missingFile}, fmt.Sprintf("Could not find %q.", missingFile), "Run from a project directory or pass the path to package.json."},
				{"missing_manifest", []string{"scan", missingManifest}, fmt.Sprintf("Could not find %q.", filepath.Join(missingManifest, "package.json")), "Run from a project directory or pass the path to package.json."},
				{"malformed_json", []string{"scan", "--out", "-", malformed}, fmt.Sprintf("Invalid JSON in %q.", filepath.Join(malformed, "package.json")), "Fix the JSON and try again."},
				{"dependency_value", []string{"check", wrongType}, fmt.Sprintf("Invalid manifest %q.", filepath.Join(wrongType, "package.json")), "Check that dependency groups map package names to version strings."},
			} {
				t.Run(tc.name, func(t *testing.T) {
					stdout, stderr := cliResult(t, command, 2, tc.args...)
					if stdout != "" || !strings.Contains(stderr, tc.want) || !strings.Contains(stderr, tc.hint) {
						t.Fatalf("stdout = %q, stderr = %q, want %q and %q", stdout, stderr, tc.want, tc.hint)
					}
				})
			}
		})
		t.Run("check_verdicts", func(t *testing.T) {
			for _, tc := range []struct {
				reason string
				roster string
				code   int
				want   string
				warn   bool
			}{
				{"pass", `{"dependencies":{"fresh":"*"}}`, 0, "Check passed. No dependencies were flagged.", false},
				{"empty_roster", `{}`, 0, "Check passed. No direct dependencies are listed in package.json.", false},
				{"partial_fetch_errors", mixedRoster, 0, "Check passed for assessed dependencies. See the npm warnings for missing data.", true},
				{"policy_failed", `{"dependencies":{"unlicensed":"*","missing":"*"}}`, 1, "Check failed. The policy flagged 1 dependency. Run the same Check with --json for details.", true},
				{"policy_failed", `{"dependencies":{"unlicensed":"*","also-unlicensed":"*"}}`, 1, "Check failed. The policy flagged 2 dependencies. Run the same Check with --json for details.", false},
				{"all_fetches_failed", `{"dependencies":{"missing":"*"}}`, 3, "Check failed. npm data was unavailable for every dependency. Run the same Check with --json for Fetch errors.", true},
			} {
				t.Run(tc.reason, func(t *testing.T) {
					path := manifest(t, tc.reason, tc.roster)
					stdout, stderr := cliResult(t, command, tc.code, "check", path)
					if stdout != tc.want+"\n" {
						t.Errorf("plain Check stdout = %q, want %q", stdout, tc.want)
					}
					wantWarning := ""
					if tc.warn {
						wantWarning = "Warning: npm data unavailable for \"missing\".\n"
					}
					jsonText, jsonStderr := cliResult(t, command, tc.code, "check", "--json", path)
					if stderr != wantWarning || jsonStderr != wantWarning {
						t.Errorf("plain stderr = %q, JSON stderr = %q, want %q", stderr, jsonStderr, wantWarning)
					}
					check := decodeData[types.CheckData](t, []byte(jsonText), "check", "1.0.0-test")
					if check.Reason != tc.reason || check.Pass != (tc.code == 0) || check.Dependencies == nil ||
						(tc.reason == "empty_roster") != (len(check.Dependencies) == 0) {
						t.Errorf("unexpected JSON Check: %s", jsonText)
					}
				})
			}
		})
		scan, stderr := cliResult(t, command, 0, "scan", "--json")
		if !strings.Contains(stderr, "missing") {
			t.Fatalf("missing npm warning: %q", stderr)
		}
		deck := decodeData[types.DeckData](t, []byte(scan), "scan", "1.0.0-test")
		if len(deck.Dependencies) != 2 || deck.Dependencies[0].WeeklyDownloads == nil ||
			*deck.Dependencies[0].WeeklyDownloads != 0 || len(deck.Dependencies[1].Errors) != 1 {
			t.Fatalf("scan data = %+v", deck)
		}
		assertFixtureSizes(t, deck.Dependencies)
		check, _ := cliResult(t, command, 0, "check", "--json", filepath.Join(project, "package.json"))
		assessment := decodeData[types.CheckData](t, []byte(check), "check", "1.0.0-test")
		if !assessment.Pass || assessment.Reason != "partial_fetch_errors" || len(assessment.Dependencies) != 2 {
			t.Fatalf("check data = %+v", assessment)
		}
		assertFixtureSizes(t, assessment.Dependencies)
		target := filepath.Join(project, "deck.html")
		if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("JSON scan created HTML: %v", err)
		}
		scanOutput, stderr := cliResult(t, command, 0, "scan")
		html, err := os.ReadFile(target)
		wantScanStderr := "Warning: npm data unavailable for \"missing\".\nWrote deck.html (2 cards)\n"
		if err != nil || !strings.Contains(string(html), "<dt>Package size (unpacked)</dt><dd>240 KiB</dd>") ||
			!strings.Contains(string(html), "fresh") || scanOutput != "" || stderr != wantScanStderr {
			t.Fatalf("default Deck: %v, stdout = %q, stderr = %q", err, scanOutput, stderr)
		}
	})

	t.Run("mcp", func(t *testing.T) {
		ctx, session := connectMCP(t, command)
		if got := session.InitializeResult().ServerInfo.Version; got != "1.0.0-test" {
			t.Fatalf("MCP server version = %q", got)
		}
		list, err := session.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		expected := map[string]string{"check_deck": "path", "get_card": "name", "list_deck": "path", "render_deck": "path"}
		for _, tool := range list.Tools {
			raw, err := json.Marshal(tool.InputSchema)
			if err != nil {
				t.Fatal(err)
			}
			var schema struct {
				Type                 string   `json:"type"`
				Required             []string `json:"required"`
				AdditionalProperties *bool    `json:"additionalProperties"`
			}
			key := expected[tool.Name]
			if err := json.Unmarshal(raw, &schema); err != nil || key == "" || schema.Type != "object" ||
				len(schema.Required) != 1 || schema.Required[0] != key || schema.AdditionalProperties == nil ||
				*schema.AdditionalProperties {
				t.Fatalf("unexpected tool %s schema %s: %v", tool.Name, raw, err)
			}
			delete(expected, tool.Name)
		}
		if len(expected) != 0 {
			t.Fatalf("missing tools: %v", expected)
		}

		data := callData(ctx, t, session, "list_deck", map[string]any{"path": ".", "tag": "dependencies", "flavor": "none"})
		deck := decodeData[types.DeckData](t, data, "list_deck", "1.0.0-test")
		if len(deck.Dependencies) != 1 || deck.Dependencies[0].Name != "fresh" ||
			deck.Dependencies[0].FlavorText != "" || deck.Dependencies[0].SpecialMove != "" {
			t.Fatalf("filtered Deck = %+v", deck)
		}
		assertFixtureSizes(t, deck.Dependencies)
		data = callData(ctx, t, session, "get_card", map[string]any{"name": "fresh"})
		card := decodeData[map[string]json.RawMessage](t, data, "get_card", "1.0.0-test")
		for _, field := range []string{"version", "resolved_version", "tag"} {
			if _, present := card[field]; present {
				t.Fatalf("standalone Card includes %s: %s", field, data)
			}
		}
		if string(card["name"]) != `"fresh"` || string(card["flavor_source"]) != `"rule_full"` ||
			string(card["unpacked_size_bytes"]) != "245760" || string(card["weekly_downloads"]) != "0" || string(card["license"]) != `"MIT"` {
			t.Fatalf("standalone Card = %s", data)
		}
		data = callData(ctx, t, session, "get_card", map[string]any{"name": "missing"})
		missing := decodeData[types.Card](t, data, "get_card", "1.0.0-test")
		if len(missing.Errors) != 1 || missing.Errors[0].Kind != "not_found" || missing.Errors[0].Source != "npm" {
			t.Fatalf("missing Card = %+v", missing)
		}
		data = callData(ctx, t, session, "check_deck", map[string]any{"path": "."})
		check := decodeData[types.CheckData](t, data, "check_deck", "1.0.0-test")
		if !check.Pass || check.Reason != "partial_fetch_errors" || len(check.Dependencies) != 2 {
			t.Fatalf("MCP Check = %+v", check)
		}
		assertFixtureSizes(t, check.Dependencies)
		rendered := callData(ctx, t, session, "render_deck", map[string]any{"path": project, "out": "mcp-deck.html", "flavor": "none"})
		renderInfo := decodeData[struct {
			Output string `json:"output"`
			Cards  int    `json:"cards"`
			Bytes  int    `json:"bytes"`
		}](t, rendered, "render_deck", "1.0.0-test")
		if renderInfo.Output != "mcp-deck.html" || renderInfo.Cards != 2 || renderInfo.Bytes == 0 {
			t.Fatalf("MCP render info = %+v", renderInfo)
		}
		html, err := os.ReadFile(filepath.Join(project, renderInfo.Output))
		if err != nil || len(html) != renderInfo.Bytes || !strings.Contains(string(html), "Rarity Atlas") ||
			!strings.Contains(string(html), "1 of 2 known · 1 unavailable") ||
			!strings.Contains(string(html), "<dt>Package size (unpacked)</dt><dd>240 KiB</dd>") ||
			!strings.Contains(string(html), "fresh") || !strings.Contains(string(html), "Archive Notice") {
			t.Fatalf("MCP rendered Deck: error=%v size=%d info=%+v", err, len(html), renderInfo)
		}
		cliHTML, _ := cliResult(t, command, 0, "scan", "--flavor", "none", "--out", "-")
		if string(html) != cliHTML {
			t.Error("CLI and MCP rendered different Decks")
		}
		t.Run("empty_check", func(t *testing.T) {
			data := callData(ctx, t, session, "check_deck", map[string]any{"path": emptyProject})
			check := decodeData[types.CheckData](t, data, "check_deck", "1.0.0-test")
			if !check.Pass || check.Reason != "empty_roster" || check.Dependencies == nil || len(check.Dependencies) != 0 {
				t.Fatalf("empty MCP Check must include dependencies: []; got %s", data)
			}
		})
	})
}

func packument(name, license string, published time.Time) string {
	return fmt.Sprintf(`{"name":%q,"dist-tags":{"latest":"1.0.0"},"versions":{"1.0.0":{"license":%q,"dist":{"unpackedSize":245760}}},"time":{"1.0.0":%q}}`,
		name, license, published.UTC().Format(time.RFC3339))
}

func manifest(t *testing.T, name, content string) string {
	t.Helper()
	project := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "package.json"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return project
}

func cliResult(t *testing.T, command func(context.Context, ...string) *exec.Cmd, want int, args ...string) (string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var diagnostics bytes.Buffer
	cmd := command(ctx, args...)
	cmd.Stderr = &diagnostics
	output, err := cmd.Output()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("run %v: %v", args, err)
		}
		code = exit.ExitCode()
	}
	if code != want {
		t.Fatalf("%v exit = %d, want %d; stdout=%s stderr=%s", args, code, want, output, &diagnostics)
	}
	return string(output), diagnostics.String()
}

func connectMCP(t *testing.T, command func(context.Context, ...string) *exec.Cmd) (context.Context, *mcp.ClientSession) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := command(ctx, "mcp")
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	client := mcp.NewClient(&mcp.Implementation{Name: "depdeck-test", Version: "dev"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("initialize MCP: %v\nstderr: %s", err, &diagnostics)
	}
	t.Cleanup(func() {
		if err := session.Close(); err != nil {
			t.Errorf("MCP shutdown: %v", err)
		}
		if cmd.ProcessState == nil || !cmd.ProcessState.Success() || diagnostics.Len() != 0 {
			t.Errorf("MCP EOF shutdown: %v; stderr: %s", cmd.ProcessState, &diagnostics)
		}
	})
	return ctx, session
}

func callData(ctx context.Context, t *testing.T, session *mcp.ClientSession, name string, args map[string]any) []byte {
	t.Helper()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil || result.IsError || len(result.Content) != 1 {
		t.Fatalf("%s = %+v, error = %v", name, result, err)
	}
	structured, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	var textData, structuredData any
	if !ok || json.Unmarshal([]byte(text.Text), &textData) != nil ||
		json.Unmarshal(structured, &structuredData) != nil || !reflect.DeepEqual(textData, structuredData) {
		t.Fatalf("%s text and structured content differ: %+v / %s", name, result.Content, structured)
	}
	return structured
}

func decodeData[T any](t *testing.T, raw []byte, tool, version string) T {
	t.Helper()
	var env wireEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	if env.SchemaVersion != types.SchemaVersion || env.Tool != tool || env.GeneratedBy != "depdeck "+version {
		t.Fatalf("unexpected envelope: %s", raw)
	}
	if _, err := time.Parse(time.RFC3339, env.GeneratedAt); err != nil || !strings.HasSuffix(env.GeneratedAt, "Z") {
		t.Fatalf("invalid generation time: %s", raw)
	}
	var data T
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("decode data in %s: %v", raw, err)
	}
	return data
}

// TestFixtureProcess runs the production dispatcher in a child with local endpoints.
func TestFixtureProcess(t *testing.T) {
	endpoint := os.Getenv("DEPDECK_TEST_FIXTURE_URL")
	if endpoint == "" {
		return
	}
	store, err := cache.New(os.Getenv("DEPDECK_TEST_CACHE"))
	if err != nil {
		t.Fatal(err)
	}
	store.Disabled = os.Getenv("DEPDECK_TEST_CACHE_ON") != "1"
	client := registry.New(store, &http.Client{Transport: &http.Transport{}},
		registry.WithBaseURL(endpoint), registry.WithDownloadsURL(endpoint+"/downloads"))
	for i, arg := range os.Args {
		if arg == "--" {
			os.Exit(dispatch(t.Context(), os.Args[i+1:], pipeline.Options{Registry: client, Cache: store, GitHubTransport: fixtureGitHub(endpoint)}))
		}
	}
	t.Fatal("missing child command")
}

func TestFixtureHTTPProcesses(t *testing.T) {
	publishedAt := time.Now().UTC().Format(time.RFC3339)
	var requests atomic.Int32
	started, cancelled := make(chan struct{}, 1), make(chan struct{}, 1)
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/boundary":
			_, _ = fmt.Fprintf(w, `{"name":"boundary","dist-tags":{"latest":"9007199254740992.0.0"},
				"versions":{"9007199254740992.0.0":{"dist":{"unpackedSize":8}},"1.0.0":{"license":"MIT","dist":{"unpackedSize":0}}},
				"time":{"1.0.0":%q}}`, publishedAt)
		case "/downloads/boundary":
			_, _ = fmt.Fprint(w, `{"downloads":0}`)
		case "/choice":
			_, _ = fmt.Fprintf(w, `{"name":"choice","dist-tags":{"latest":"1.2.3-rc.2"},
				"versions":{"1.2.2":{"license":"MIT","dist":{"unpackedSize":0}},"1.2.3-rc.2":{"dist":{"unpackedSize":8}}},
				"time":{"1.2.2":%q}}`, publishedAt)
		case "/downloads/choice":
			_, _ = fmt.Fprint(w, `{"downloads":1000}`)
		case "/fresh":
			_, _ = fmt.Fprint(w, packument("fresh", "MIT", time.Now()))
		case "/downloads/fresh":
			_, _ = fmt.Fprint(w, `{"downloads":10000}`)
		case "/unlicensed":
			_, _ = fmt.Fprint(w, `{"name":"unlicensed","versions":{"1.0.0":{}}}`)
		case "/downloads/unlicensed":
			_, _ = fmt.Fprint(w, `{"downloads":0}`)
		case "/missing-downloads", "/failed-downloads", "/future-publish":
			name := strings.TrimPrefix(r.URL.Path, "/")
			published := time.Date(2099, time.March, 13, 0, 0, 0, 0, time.UTC)
			_, _ = fmt.Fprint(w, packument(name, "MIT", published))
		case "/downloads/missing-downloads":
			http.NotFound(w, r)
		case "/downloads/failed-downloads":
			http.Error(w, "internal fixture detail", http.StatusInternalServerError)
		case "/downloads/future-publish":
			_, _ = fmt.Fprint(w, `{"downloads":10000}`)
		case "/rate":
			http.Error(w, "rate limited", http.StatusTooManyRequests)
		case "/broken":
			_, _ = fmt.Fprint(w, "{")
		case "/slow":
			started <- struct{}{}
			<-r.Context().Done()
			cancelled <- struct{}{}
		default:
			http.NotFound(w, r)
		}
	}))
	defer fixture.Close()

	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	project := manifest(t, "fixture project", mixedRoster)
	cacheDir := t.TempDir()
	command := func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, binary, append([]string{"-test.run=^TestFixtureProcess$", "--"}, args...)...)
		cmd.Dir = project
		cmd.Env = append(cmd.Environ(), "DEPDECK_TEST_FIXTURE_URL="+fixture.URL, "DEPDECK_TEST_CACHE="+cacheDir)
		return cmd
	}

	t.Run("appendix_limit_before_fetch", func(t *testing.T) {
		names := make([]string, 2001)
		for i := range names {
			names[i] = fmt.Sprintf("p%d", i)
		}
		raw, err := json.Marshal(map[string]any{"dependencies": map[string]string{"fresh": "1"}, "bundleDependencies": names})
		if err != nil {
			t.Fatal(err)
		}
		dir := manifest(t, "too many", string(raw))
		before := requests.Load()
		stdout, stderr := cliResult(t, command, 2, "scan", "--no-cache", "--include=bundled", "--out", "-", dir)
		if stdout != "" || !strings.Contains(stderr, "2000") {
			t.Fatal("expected row limit before output", stderr)
		}
		ctx, session := connectMCP(t, command)
		for _, tool := range []string{"list_deck", "render_deck"} {
			r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: map[string]any{"path": dir, "include": []string{"bundled"}}})
			if err != nil || !r.IsError || len(r.Content) != 1 || !strings.Contains(r.Content[0].(*mcp.TextContent).Text, "2000") {
				t.Fatalf("%s: %+v %v", tool, r, err)
			}
		}
		if requests.Load() != before {
			t.Fatal("started assessment before checking row bound")
		}
		if _, err := os.Stat(filepath.Join(dir, "deck.html")); !os.IsNotExist(err) {
			t.Fatal("created Deck")
		}
	})
	t.Run("appendix_request_count", func(t *testing.T) {
		dir := manifest(t, "appendix requests", `{"dependencies":{"fresh":"*"},"peerDependencies":{"host":"*"},"bundleDependencies":["extra"]}`)
		before := requests.Load()
		cliResult(t, command, 0, "scan", "--json", "--no-cache", "--include=peer,bundled", dir)
		if n := requests.Load() - before; n != 2 {
			t.Fatalf("got %d requests, want only metadata and downloads for fresh", n)
		}
	})
	raw, _ := cliResult(t, command, 0, "scan", "--json", "--no-cache")
	deck := decodeData[types.DeckData](t, []byte(raw), "scan", "dev")
	if len(deck.Dependencies) != 2 || deck.Dependencies[0].Rarity != types.RarityLegendary ||
		len(deck.Dependencies[1].Errors) != 1 || deck.Dependencies[1].Errors[0].Kind != "not_found" {
		t.Fatalf("unexpected fixture scan: %s", raw)
	}
	t.Run("pixel_archive_notices_and_publish_date", func(t *testing.T) {
		path := manifest(t, "pixel archive", `{"dependencies":{"missing-downloads":"*","failed-downloads":"*","future-publish":"*"}}`)
		raw, _ := cliResult(t, command, 0, "scan", "--json", "--no-cache", path)
		result := decodeData[types.DeckData](t, []byte(raw), "scan", "dev")
		if len(result.Dependencies) != 3 {
			t.Fatalf("unexpected assessment: %s", raw)
		}
		failed, future, missing := result.Dependencies[0], result.Dependencies[1], result.Dependencies[2]
		if failed.UnpackedSizeBytes != nil || missing.UnpackedSizeBytes != nil ||
			future.UnpackedSizeBytes == nil || *future.UnpackedSizeBytes != 245760 ||
			len(failed.Errors) != 1 || failed.Errors[0].Kind != types.FetchNetwork ||
			len(missing.Errors) != 1 || missing.Errors[0].Kind != types.FetchNotFound ||
			future.LastPublish != "2099-03-13T00:00:00Z" || future.Chaos == nil || *future.Chaos != 0 {
			t.Fatalf("unexpected registry facts: %s", raw)
		}
		html, _ := cliResult(t, command, 0, "scan", "--out", "-", "--no-cache", path)
		for _, text := range []string{
			"Registry data not found", "or its download count may be missing",
			"The npm request failed", "Depdeck could not complete the request to npm.",
			"The assessed version has a recorded publish date of 13 Mar 2099.",
			"This date falls in the most recent publish-age band.",
		} {
			if !strings.Contains(html, text) {
				t.Errorf("HTML missing %q", text)
			}
		}
		for _, text := range []string{
			"npm found no matching package or version", "could not connect", "before assessment",
			"npm downloads returned 404", "npm downloads returned 500", "internal fixture detail",
		} {
			if strings.Contains(html, text) {
				t.Errorf("HTML exposes or misstates %q", text)
			}
		}
	})

	ctx, session := connectMCP(t, command)
	t.Run("duplicate_group_is_an_input_error", func(t *testing.T) {
		path := manifest(t, "ambiguous", `{"dependencies":{"unlicensed":"1.0.0"},"dependencie\u0073":null}`)
		before := requests.Load()
		for _, op := range []string{"scan", "check"} {
			stdout, _ := cliResult(t, command, 2, op, "--json", path)
			if stdout != "" {
				t.Fatal("unexpected stdout", stdout)
			}
		}
		for _, tool := range []string{"list_deck", "check_deck", "render_deck"} {
			r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: map[string]any{"path": path}})
			if err != nil || !r.IsError {
				t.Fatalf("%s: %+v %v", tool, r, err)
			}
		}
		if requests.Load() != before {
			t.Fatal("fetched before rejecting ambiguous input")
		}
		if _, err := os.Stat(filepath.Join(path, "deck.html")); !os.IsNotExist(err) {
			t.Fatal("unexpected Deck")
		}
	})
	t.Run("exact_keys_preserve_check_verdict", func(t *testing.T) {
		path := manifest(t, "exact keys", `{"dependencies":{"unlicensed":"1.0.0"},"Dependencies":null}`)
		data := callData(ctx, t, session, "check_deck", map[string]any{"path": path})
		check := decodeData[types.CheckData](t, data, "check_deck", "dev")
		if check.Pass || len(check.Flagged) != 1 || check.Flagged[0].Name != "unlicensed" || len(check.Dependencies) != 1 {
			t.Errorf("expected one missing-license flag: %s", data)
		}
		raw, _ := cliResult(t, command, 1, "check", "--json", path)
		if cli := decodeData[types.CheckData](t, []byte(raw), "check", "dev"); !reflect.DeepEqual(cli, check) {
			t.Errorf("different CLI and MCP Checks: %s / %s", raw, data)
		}
	})
	// Only the stable fallback has the expected license, date and known zero size.
	for _, tc := range []struct{ name, manifestJSON string }{
		{"oversized_latest_falls_back_to_valid_release", `{"dependencies":{"boundary":"*"}}`},
		{"wildcard_alternative_excludes_latest_prerelease", `{"dependencies":{"choice":">=1.2.3-rc.1 || *"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := manifest(t, tc.name, tc.manifestJSON)
			data := callData(ctx, t, session, "check_deck", map[string]any{"path": path})
			check := decodeData[types.CheckData](t, data, "check_deck", "dev")
			if !check.Pass || check.Reason != "pass" || len(check.Dependencies) != 1 {
				t.Errorf("MCP Check did not select the stable release: %s", data)
			} else if d := check.Dependencies[0]; d.License != "MIT" || d.LastPublish != publishedAt || d.UnpackedSizeBytes == nil || *d.UnpackedSizeBytes != 0 {
				t.Errorf("wrong selected facts: %+v", d)
			}
			raw, _ := cliResult(t, command, 0, "check", "--json", path)
			cli := decodeData[types.CheckData](t, []byte(raw), "check", "dev")
			if !reflect.DeepEqual(cli, check) {
				t.Errorf("different CLI and MCP Checks: %s / %s", raw, data)
			}
		})
	}
	t.Run("workspace_CLI_opt_in_and_MCP_root_only", func(t *testing.T) {
		project := manifest(t, "npm workspace", `{"workspaces":["member"],"dependencies":{"fresh":"*"}}`)
		member := filepath.Join(project, "member")
		if err := os.Mkdir(member, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(member, "package.json"),
			[]byte(`{"name":"local-member","devDependencies":{"missing-downloads":"*"}}`), 0o600); err != nil {
			t.Fatal(err)
		}

		stdout, _ := cliResult(t, command, 0, "scan", "--workspaces", "--json", project)
		grouped := struct {
			SchemaVersion string                  `json:"schema_version"`
			Tool          string                  `json:"tool"`
			Data          types.WorkspaceDeckData `json:"data"`
		}{}
		if err := json.Unmarshal([]byte(stdout), &grouped); err != nil {
			t.Fatal(err)
		}
		if grouped.SchemaVersion != "1.2" || grouped.Tool != "list_workspace_decks" || len(grouped.Data.Workspaces) != 2 {
			t.Fatalf("unexpected grouped response: %s", stdout)
		}
		memberDeck := grouped.Data.Workspaces[1]
		if memberDeck.Path != "member" || len(memberDeck.Dependencies) != 1 ||
			len(memberDeck.Dependencies[0].Errors) != 1 || memberDeck.Dependencies[0].Errors[0].Kind != types.FetchNotFound {
			t.Fatalf("missing npm facts did not stay on the member Card: %+v", memberDeck)
		}
		_, _ = cliResult(t, command, 2, "check", "--workspaces", project)
		ordinary := callData(ctx, t, session, "list_deck", map[string]any{"path": project})
		root := decodeData[types.DeckData](t, ordinary, "list_deck", "dev")
		if len(root.Dependencies) != 1 || root.Dependencies[0].Name != "fresh" {
			t.Fatalf("MCP listed a member dependency: %s", ordinary)
		}
		checked := callData(ctx, t, session, "check_deck", map[string]any{"path": project})
		check := decodeData[types.CheckData](t, checked, "check_deck", "dev")
		if len(check.Dependencies) != 1 || check.Dependencies[0].Name != "fresh" {
			t.Fatalf("MCP checked a member dependency: %s", checked)
		}
		_ = callData(ctx, t, session, "render_deck", map[string]any{"path": project})
		html, readErr := os.ReadFile(filepath.Join(project, "deck.html"))
		if readErr != nil || bytes.Contains(html, []byte("missing-downloads")) || bytes.Contains(html, []byte("Workspace sections")) {
			t.Fatalf("MCP root-only render gave an unexpected Deck: %v", readErr)
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_deck",
			Arguments: map[string]any{"path": project, "workspaces": true}})
		if err != nil || !result.IsError {
			t.Fatalf("MCP accepted CLI-only argument: %+v, %v", result, err)
		}
	})
	failed := manifest(t, "all unavailable", `{"dependencies":{"missing":"*","rate":"*","broken":"*"}}`)
	rawDeck := callData(ctx, t, session, "list_deck", map[string]any{"path": failed})
	deck = decodeData[types.DeckData](t, rawDeck, "list_deck", "dev")
	rawCheck := callData(ctx, t, session, "check_deck", map[string]any{"path": failed})
	check := decodeData[types.CheckData](t, rawCheck, "check_deck", "dev")
	if check.Pass || check.Reason != "all_fetches_failed" || len(check.Flagged) != 0 || len(check.Dependencies) != 3 || len(deck.Dependencies) != 3 {
		t.Fatalf("all-fetch-failed results: %s and %s", rawDeck, rawCheck)
	}
	for i, kind := range []types.FetchKind{types.FetchParse, types.FetchNotFound, types.FetchRateLimit} {
		for _, dep := range []types.Dependency{deck.Dependencies[i], check.Dependencies[i]} {
			if len(dep.Errors) != 1 || dep.Errors[0].Source != "npm" || dep.Errors[0].Kind != kind {
				t.Fatalf("expected %s fetch error, got %+v", kind, dep)
			}
		}
	}

	before := requests.Load()
	for _, test := range []struct {
		name string
		args any
	}{
		{"get_card", map[string]any{"name": "fresh", "flavor": "ai"}},
		{"get_card", map[string]any{"name": "fresh", "path": "."}},
		{"get_card", map[string]any{"name": "../bad"}},
		{"list_deck", map[string]any{"path": ".", "tag": "peers"}},
		{"list_deck", map[string]any{"path": ".", "flavor": nil}},
		{"list_deck", map[string]any{"path": 3}},
		{"check_deck", map[string]any{}},
		{"check_deck", map[string]any{"path": " "}},
	} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: test.name, Arguments: test.args})
		if err != nil || !result.IsError {
			t.Fatalf("invalid arguments %s %v: %+v, %v", test.name, test.args, result, err)
		}
	}
	if result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "unknown"}); err == nil || result != nil {
		t.Fatalf("unknown tool: %+v, %v", result, err)
	}
	if requests.Load() != before {
		t.Fatal("invalid calls accessed fixture endpoints")
	}

	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := session.CallTool(callCtx, &mcp.CallToolParams{Name: "get_card", Arguments: map[string]any{"name": "slow"}})
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("slow fixture was never called")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled tool call: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("MCP call did not cancel")
	}
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("MCP cancellation did not reach the fixture request")
	}
	callData(ctx, t, session, "get_card", map[string]any{"name": "fresh"})
}

func TestMCPRejectsBadFrames(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, frame, diagnostic string
	}{
		{"oversized", `{"jsonrpc":"2.0","method":"` + strings.Repeat("x", 16<<20) + "\"}\n", "maximum line length"},
		{"malformed", "{invalid}\n", "malformed JSON-RPC input"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, "-test.run=^TestFixtureProcess$", "--", "mcp")
			cmd.Env = append(cmd.Environ(), "DEPDECK_TEST_FIXTURE_URL=http://127.0.0.1:1", "DEPDECK_TEST_CACHE="+t.TempDir())
			cmd.Stdin = strings.NewReader(tc.frame)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdout, err := cmd.Output()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 2 || !strings.Contains(stderr.String(), tc.diagnostic) {
				t.Fatalf("invalid frame: %v, stdout length %d, stderr %q", err, len(stdout), &stderr)
			}
			if tc.name == "oversized" {
				if len(stdout) != 0 {
					t.Fatalf("oversized frame wrote %d stdout bytes", len(stdout))
				}
				return
			}
			var response struct {
				Version string             `json:"jsonrpc"`
				ID      json.RawMessage    `json:"id"`
				Error   struct{ Code int } `json:"error"`
			}
			if err := json.Unmarshal(stdout, &response); err != nil ||
				response.Version != "2.0" || string(response.ID) != "null" || response.Error.Code != -32700 {
				t.Fatalf("JSON-RPC parse error = %q (%v)", stdout, err)
			}
		})
	}
}

func testManifestOutputGuard(t *testing.T, command func(context.Context, ...string) *exec.Cmd, project string) {
	t.Helper()
	input := filepath.Join(project, "package.json")
	original, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(project, "manifest alias.json")
	if err := os.Link(input, alias); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"package.json", input, alias} {
		stdout, stderr := cliResult(t, command, 2, "scan", "--out", target)
		if stdout != "" || !strings.Contains(stderr, "would overwrite the input manifest") {
			t.Fatalf("output guard for %q: stdout=%q, stderr=%q", target, stdout, stderr)
		}
	}
	for _, name := range []string{input, alias} {
		got, err := os.ReadFile(name)
		if err != nil || !bytes.Equal(got, original) {
			t.Fatalf("input or alias changed: %s, %v", name, err)
		}
	}
}
