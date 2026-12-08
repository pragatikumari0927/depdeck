package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pragatikumari0927/depdeck/internal/pipeline"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

func TestWorkspaceScanCLI(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFixture(t, root, "package.json", `{
		"name":"archive","workspaces":["packages/*","./packages/ui/"],
		"dependencies":{"shared":"^1.0.0","@demo/ui":"npm:other@^9"},
		"devDependencies":{"shared":"*"}
	}`)
	writeWorkspaceFixture(t, root, "package-lock.json", `{"lockfileVersion":3,"packages":{"node_modules/shared":{"version":"1.2.0"}}}`)
	writeWorkspaceFixture(t, root, "packages/ui/package.json", `{"name":"@demo/ui","devDependencies":{"shared":"^2.0.0"},"optionalDependencies":{"@demo/ui":"file:."},"workspaces":false}`)
	writeWorkspaceFixture(t, root, "packages/ui/package-lock.json", `{"lockfileVersion":3,"packages":{"node_modules/shared":{"version":"2.8.0"}}}`)
	writeWorkspaceFixture(t, root, "packages/base/package.json", `{}`)
	writeWorkspaceFixture(t, root, "packages/no-manifest/readme.txt", `Ignored`)
	writeWorkspaceFixture(t, root, "packages/.hidden/package.json", `invalid`)
	writeWorkspaceFixture(t, root, "packages/node_modules/package.json", `invalid`)
	registry := &workspaceFixtureRegistry{}
	opt := pipeline.Options{Registry: registry, Now: func() time.Time {
		return time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	}}

	out, stderr, code := workspaceCLI(opt, "scan", "--workspaces", "--json", root)
	if code != 0 || stderr != "" {
		t.Fatalf("workspace scan exit %d: %s", code, stderr)
	}
	var result struct {
		SchemaVersion string `json:"schema_version"`
		Tool          string `json:"tool"`
		Data          struct {
			Workspaces []struct {
				Path            string
				Name            string
				Dependencies    []types.Dependency
				LocalReferences []struct {
					Name, Version, Tag string
					WorkspacePath      string `json:"workspace_path"`
				} `json:"local_references"`
			}
		}
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	sections := result.Data.Workspaces
	if result.SchemaVersion != "1.2" || result.Tool != "list_workspace_decks" || len(sections) != 3 {
		t.Fatalf("unexpected workspace result: %s", out)
	}
	if sections[0].Path != "." || sections[0].Name != "archive" || sections[1].Path != "packages/base" || sections[2].Path != "packages/ui" {
		t.Fatalf("unexpected section ordering or labels: %s", out)
	}
	for _, section := range sections {
		if section.Dependencies == nil || section.LocalReferences == nil {
			t.Fatalf("missing array in section %s: %s", section.Path, out)
		}
	}
	for i, section := range []int{0, 2} {
		roster := sections[section]
		if len(roster.Dependencies) != 1 || len(roster.LocalReferences) != 1 {
			t.Fatalf("unexpected Cards in section %s: %s", roster.Path, out)
		}
		dep, local := roster.Dependencies[0], roster.LocalReferences[0]
		wantRange := []string{"^1.0.0", "^2.0.0"}[i]
		wantTag := []types.Tag{types.TagDependencies, types.TagDevDependencies}[i]
		wantPin := []string{"1.2.0", ""}[i]
		if dep.Name != "shared" || dep.Version != wantRange || dep.Tag != wantTag || dep.ResolvedVersion != wantPin || dep.Rarity != types.RarityLegendary {
			t.Errorf("unexpected assessed dependency: %+v", dep)
		}
		if local.Name != "@demo/ui" || local.WorkspacePath != "packages/ui" || local.Version != []string{"npm:other@^9", "file:."}[i] ||
			local.Tag != []string{"dependencies", "optionalDependencies"}[i] {
			t.Errorf("unexpected local reference: %+v", local)
		}
	}
	if !registry.called["shared@^1.0.0"] || !registry.called["shared@^2.0.0"] || len(registry.called) != 2 {
		t.Fatalf("workspace lookup keys: %v", registry.called)
	}

	for _, args := range [][]string{{"scan", "--json", root}, {"scan", "--workspaces=false", "--json", root}, {"check", "--json", root}} {
		stdout, diagnostic, exitCode := workspaceCLI(opt, args...)
		if exitCode != 0 || !strings.Contains(stdout, `"schema_version":"1.1"`) || strings.Contains(stdout, `"workspaces"`) ||
			strings.Contains(stdout, "packages/ui") || strings.Contains(stdout, "^2.0.0") {
			t.Fatalf("root command %v exited %d: %s %s", args, exitCode, stdout, diagnostic)
		}
	}

	html, stderr, code := workspaceCLI(opt, "scan", "--workspaces", "--out", "-", root)
	if code != 0 || stderr != "" {
		t.Fatalf("HTML stdout exit %d: %s", code, stderr)
	}
	for _, want := range []string{"Rarity Atlas", "Local workspace reference", "Workspace sections", "packages/ui", "^2.0.0", "2 Cards"} {
		if !strings.Contains(html, want) {
			t.Errorf("workspace HTML missing %q", want)
		}
	}
	if second, _, code := workspaceCLI(opt, "scan", "--workspaces", "--out", "-", root); code != 0 || html != second {
		t.Fatal("workspace HTML is not deterministic")
	}
	stdout, stderr, code := workspaceCLI(opt, "scan", "--workspaces", filepath.Join(root, "package.json"))
	file, err := os.ReadFile(filepath.Join(root, "workspace-deck.html"))
	if code != 0 || stdout != "" || !strings.Contains(stderr, "(4 cards)") || err != nil || string(file) != html {
		t.Fatalf("workspace file exit %d, stdout %q, stderr %q, read %v", code, stdout, stderr, err)
	}
}

func TestWorkspaceCLIRejectsOutputsBeforeLookup(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFixture(t, root, "package.json", `{"workspaces":["member"],"dependencies":{"shared":"*"}}`)
	writeWorkspaceFixture(t, root, "member/package.json", `{}`)
	registry := &workspaceFixtureRegistry{}
	opt := pipeline.Options{Registry: registry}
	for _, name := range []string{"package.json", "member/package.json", "package-lock.json"} {
		out, stderr, code := workspaceCLI(opt, "scan", "--workspaces", "--out", filepath.Join(root, filepath.FromSlash(name)), root)
		if code != 2 || out != "" || !strings.Contains(stderr, "overwrite") {
			t.Errorf("output %s: exit %d, stdout %q, stderr %q", name, code, out, stderr)
		}
	}
	alias := filepath.Join(root, "other.html")
	if err := os.Link(filepath.Join(root, "member", "package.json"), alias); err == nil {
		out, stderr, code := workspaceCLI(opt, "scan", "--workspaces", "--out", alias, root)
		if code != 2 || out != "" || !strings.Contains(stderr, "overwrite") {
			t.Errorf("hard link: exit %d, stdout %q, stderr %q", code, out, stderr)
		}
	} else {
		t.Logf("hard links unavailable: %v", err)
	}
	if len(registry.called) != 0 {
		t.Fatalf("unsafe outputs triggered npm assessment: %v", registry.called)
	}
}

type workspaceFixtureRegistry struct {
	mu     sync.Mutex
	called map[string]bool
}

func (r *workspaceFixtureRegistry) Fetch(_ context.Context, name, version string) (*types.Dependency, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.called == nil {
		r.called = make(map[string]bool)
	}
	r.called[name+"@"+version] = true
	n := 10000
	return &types.Dependency{WeeklyDownloads: &n, LastPublish: "2026-01-01T00:00:00Z", License: "MIT"}, nil
}

func writeWorkspaceFixture(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func workspaceCLI(opt pipeline.Options, args ...string) (string, string, int) {
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), args, opt, &stdout, &stderr)
	return stdout.String(), stderr.String(), code
}

func TestWorkspaceOutputProtectsManifestThroughDirectoryAlias(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	body := `{"dependencies":{"shared":"*"}}`
	writeWorkspaceFixture(t, root, "package.json", body)
	dir := filepath.Join(root, "real-child")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(other, "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Skipf("directory links unavailable: %v", err)
	}
	// Build this spelling without filepath.Join, which cleans away the
	// parent segment before the OS can resolve the aliased directory.
	target := alias + string(filepath.Separator) + ".." + string(filepath.Separator) + "package.json"
	registry := &workspaceFixtureRegistry{}
	opt := pipeline.Options{Registry: registry}
	out, stderr, code := workspaceCLI(opt, "scan", "--workspaces", "--out", target, root)
	if code != 2 || out != "" || !strings.Contains(stderr, "overwrite workspace input") || len(registry.called) != 0 {
		t.Fatalf("aliased output: exit %d, stdout %q, stderr %q, lookups %v", code, out, stderr, registry.called)
	}
	content, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil || string(content) != body {
		t.Fatalf("manifest changed: %q, %v", content, err)
	}
}

func TestWorkspaceRechecksAliasAfterAssessment(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFixture(t, root, "package.json", `{"dependencies":{"shared":"*"}}`)
	manifest := filepath.Join(root, "package.json")
	target := filepath.Join(root, "generated.html")
	probe := filepath.Join(root, "hard-link-check")
	if err := os.Link(manifest, probe); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	opt := pipeline.Options{Registry: workspaceFetchFunc(func(ctx context.Context, name, version string) (*types.Dependency, error) {
		if err := os.Link(manifest, target); err != nil {
			return nil, err
		}
		return missingRegistry{}.Fetch(ctx, name, version)
	})}
	out, stderr, code := workspaceCLI(opt, "scan", "--workspaces", "--out", target, root)
	if code != 2 || out != "" || !strings.Contains(stderr, "overwrite workspace input") {
		t.Fatalf("late alias: exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	first, firstErr := os.Stat(manifest)
	second, secondErr := os.Stat(target)
	if firstErr != nil || secondErr != nil || !os.SameFile(first, second) {
		t.Fatal("workspace output replaced the hard link")
	}
}

type workspaceFetchFunc func(context.Context, string, string) (*types.Dependency, error)

func (f workspaceFetchFunc) Fetch(ctx context.Context, name, version string) (*types.Dependency, error) {
	return f(ctx, name, version)
}

func TestWorkspaceHTMLBudgetBoundary(t *testing.T) {
	var html workspaceHTML
	if n, err := html.Write(make([]byte, maxWorkspaceHTML)); err != nil || n != maxWorkspaceHTML {
		t.Fatalf("output at cap: %d bytes, %v", n, err)
	}
	if n, err := html.Write([]byte("x")); err == nil || n != 0 || html.buffer.Len() != maxWorkspaceHTML {
		t.Fatalf("output above cap: %d bytes, %v", n, err)
	}
}

func TestWorkspaceCLIOutputBudget(t *testing.T) {
	root := t.TempDir()
	body := fmt.Sprintf(`{"dependencies":{"huge":%q}}`, strings.Repeat("<", 600000))
	writeWorkspaceFixture(t, root, "package.json", body)
	writeWorkspaceFixture(t, root, "workspace-deck.html", "original")
	opt := pipeline.Options{Registry: missingRegistry{}}
	for _, args := range [][]string{{"scan", "--workspaces", root}, {"scan", "--workspaces", "--out", "-", root}} {
		stdout, stderr, code := workspaceCLI(opt, args...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, "HTML exceeds") {
			t.Fatalf("oversized output: exit %d, stdout bytes %d, stderr %q", code, len(stdout), stderr)
		}
	}
	content, err := os.ReadFile(filepath.Join(root, "workspace-deck.html"))
	if err != nil || string(content) != "original" {
		t.Fatalf("oversized render changed the output: %q, %v", content, err)
	}
}
