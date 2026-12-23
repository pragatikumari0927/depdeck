package parser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExactWorkspaceKeys(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceManifest(t, root, ".", `{"name":"root","workspaces":["member"],"Workspaces":["other"]}`)
	writeWorkspaceManifest(t, root, "member", `{
		"name":"local","Name":"wrong","dependencies":{"lib":"*"},"Dependencies":null
	}`)
	writeWorkspaceManifest(t, root, "other", `{"name":"unselected"}`)
	project, err := ParseWorkspace(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(project.Rosters) != 2 || project.Rosters[1].Path != "member" {
		t.Fatalf("wrong workspace selection: %+v", project.Rosters)
	}
	member := project.Rosters[1]
	if member.Name != "local" || len(member.Dependencies) != 1 || member.Dependencies[0].Name != "lib" {
		t.Fatalf("wrong member: %+v", member)
	}
}

func TestWorkspaceOfflineFixture(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "workspace")
	project, err := ParseWorkspace(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(project.Rosters) != 3 || project.Rosters[0].Path != "." ||
		project.Rosters[1].Path != "packages/pkg-a" || project.Rosters[2].Path != "packages/pkg-empty" {
		t.Fatalf("workspace fixture contains unexpected sections: %+v", project.Rosters)
	}
	if len(project.Rosters[1].Dependencies) != 1 || project.Rosters[1].Dependencies[0].Name != "nested-only" {
		t.Fatalf("workspace fixture members: %+v", project.Rosters[1].Dependencies)
	}
}

func TestWorkspaceRejectsInvalidDiscovery(t *testing.T) {
	for _, tc := range []struct {
		name    string
		decl    string
		members map[string]string
	}{
		{"null", "null", nil},
		{"object", `{"packages":["packages/*"]}`, nil},
		{"null member", `[null]`, nil},
		{"escape", `["../outside"]`, nil},
		{"absolute", `["/outside"]`, nil},
		{"drive", `["C:outside"]`, nil},
		{"backslash", `["packages\\member"]`, nil},
		{"globstar", `["packages/**"]`, nil},
		{"negation", `["!packages/*"]`, nil},
		{"braces", `["packages/{a,b}"]`, nil},
		{"extglob", `["packages/@(a|b)"]`, nil},
		{"too many wildcards", `["*/*"]`, nil},
		{"excluded literal", `["packages/NODE_MODULES/cache"]`, nil},
		{"empty segment", `["packages//member"]`, nil},
		{"wrong case", `["Packages/member"]`, map[string]string{"packages/member": "{}"}},
		{"literal missing manifest", `["packages/missing"]`, map[string]string{"packages/missing/child": "{}"}},
		{"invalid selected manifest", `["packages/*"]`, map[string]string{"packages/a": "{"}},
		{"non-string name", `["packages/*"]`, map[string]string{"packages/a": `{"name":null}`}},
		{"duplicate name", `["packages/*"]`, map[string]string{"packages/a": `{"name":"duplicate"}`, "packages/b": `{"name":"duplicate"}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeWorkspaceManifest(t, root, ".", fmt.Sprintf(`{"workspaces":%s}`, tc.decl))
			for path, content := range tc.members {
				writeWorkspaceManifest(t, root, path, content)
			}
			if _, err := ParseWorkspace(t.Context(), root); err == nil {
				t.Fatal("accepted invalid workspace")
			}
			if _, err := ParseFile(filepath.Join(root, "package.json")); err != nil {
				t.Fatalf("workspace validation changed ParseFile behavior: %v", err)
			}
		})
	}
}

func TestWorkspaceEmptyAndCancelled(t *testing.T) {
	for _, body := range []string{`{}`, `{"workspaces":[]}`, `{"workspaces":["missing/*/child"]}`} {
		root := t.TempDir()
		writeWorkspaceManifest(t, root, ".", body)
		project, err := ParseWorkspace(t.Context(), root)
		if err != nil || len(project.Rosters) != 1 || project.Rosters[0].Path != "." {
			t.Fatalf("got %+v, %v for %s", project, err, body)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err = ParseWorkspace(ctx, root)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled discovery returned %v", err)
		}
	}
}

func TestWorkspaceDiscoveryLimits(t *testing.T) {
	t.Run("patterns", func(t *testing.T) {
		patterns := make([]string, maxWorkspacePatterns+1)
		for i := range patterns {
			patterns[i] = "packages/*"
		}
		for _, count := range []int{maxWorkspacePatterns, maxWorkspacePatterns + 1} {
			raw, err := json.Marshal(patterns[:count])
			if err != nil {
				t.Fatal(err)
			}
			_, err = workspacePatterns(raw)
			if (err == nil) != (count == maxWorkspacePatterns) {
				t.Fatalf("%d patterns: %v", count, err)
			}
		}
	})
	t.Run("depth and path length", func(t *testing.T) {
		for _, pattern := range []string{
			strings.Repeat("a/", maxWorkspaceDepth-1) + "a",
			strings.Repeat("a", maxWorkspacePathBytes),
		} {
			if _, err := workspacePattern(pattern); err != nil {
				t.Fatalf("pattern at cap: %v", err)
			}
		}
		for _, pattern := range []string{
			strings.Repeat("a/", maxWorkspaceDepth) + "a",
			strings.Repeat("a", maxWorkspacePathBytes+1),
		} {
			if _, err := workspacePattern(pattern); err == nil {
				t.Fatal("accepted pattern over cap")
			}
		}
	})
	t.Run("members", func(t *testing.T) {
		root := t.TempDir()
		writeWorkspaceManifest(t, root, ".", `{"workspaces":["packages/*"]}`)
		for i := range maxWorkspaceMembers {
			writeWorkspaceManifest(t, root, fmt.Sprintf("packages/member-%02d", i), "{}")
		}
		project, err := ParseWorkspace(t.Context(), root)
		if err != nil || len(project.Rosters) != maxWorkspaceMembers+1 {
			t.Fatalf("members at cap: %d, %v", len(project.Rosters), err)
		}
		writeWorkspaceManifest(t, root, "packages/one-too-many", "{}")
		if _, err := ParseWorkspace(t.Context(), root); err == nil {
			t.Fatal("accepted excess workspace member")
		}
	})
	t.Run("directory entries", func(t *testing.T) {
		dir := t.TempDir()
		writeWorkspaceManifest(t, dir, ".", "{}")
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = root.Close() }()
		d := workspaceDiscovery{entries: maxWorkspaceEntries - 1}
		if err := d.walk(t.Context(), root, ".", []string{"*"}, true); err != nil || d.entries != maxWorkspaceEntries {
			t.Fatalf("entry at cap: %d, %v", d.entries, err)
		}
		if err := d.walk(t.Context(), root, ".", []string{"*"}, true); err == nil {
			t.Fatal("accepted excess directory entry on repeat read")
		}
	})
	t.Run("Cards", func(t *testing.T) {
		root := t.TempDir()
		writeWorkspaceManifest(t, root, ".", `{"workspaces":["member"],"devDependencies":{"root-item":"*"}}`)
		deps := make(map[string]string, maxWorkspaceCards)
		for i := range maxWorkspaceCards - 1 {
			deps[fmt.Sprintf("package-%d", i)] = "*"
		}
		write := func() {
			t.Helper()
			raw, err := json.Marshal(map[string]any{"dependencies": deps, "devDependencies": map[string]string{"package-0": "^2"}})
			if err != nil {
				t.Fatal(err)
			}
			writeWorkspaceManifest(t, root, "member", string(raw))
		}
		write()
		if _, err := ParseWorkspace(t.Context(), root); err != nil {
			t.Fatalf("Cards at cap after Tag deduplication: %v", err)
		}
		deps["excess"] = "*"
		write()
		if _, err := ParseWorkspace(t.Context(), root); err == nil {
			t.Fatal("accepted excess total Cards")
		}
	})
	t.Run("manifest bytes", func(t *testing.T) {
		root := t.TempDir()
		pad := func(manifest string, size int) string {
			return manifest + strings.Repeat(" ", size-len(manifest))
		}
		writeWorkspaceManifest(t, root, ".", pad(`{"workspaces":["packages/*"]}`, maxManifestSize))
		writeWorkspaceManifest(t, root, "packages/a", pad("{}", maxWorkspaceManifestBytes-maxManifestSize))
		if _, err := ParseWorkspace(t.Context(), root); err != nil {
			t.Fatalf("manifest bytes at cap: %v", err)
		}
		writeWorkspaceManifest(t, root, "packages/b", "{}")
		if _, err := ParseWorkspace(t.Context(), root); err == nil || !strings.Contains(err.Error(), "combined bytes") {
			t.Fatalf("excess combined bytes: %v", err)
		}
		writeWorkspaceManifest(t, root, ".", pad("{}", maxManifestSize+1))
		if _, err := ParseWorkspace(t.Context(), root); err == nil || !strings.Contains(err.Error(), "manifest exceeds") {
			t.Fatalf("excess manifest bytes: %v", err)
		}
	})
}

func TestWorkspaceRejectsLinkedInputs(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeWorkspaceManifest(t, root, ".", `{"workspaces":["packages/*"],"dependencies":{"shared":"*"}}`)
	writeWorkspaceManifest(t, root, "packages/real", "{}")
	writeWorkspaceManifest(t, outside, ".", "{}")
	linked := filepath.Join(root, "packages", "linked")
	if err := os.Symlink(outside, linked); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := ParseWorkspace(t.Context(), root); err == nil {
		t.Fatal("accepted linked directory")
	}
	if err := os.Remove(linked); err != nil {
		t.Fatal(err)
	}
	member := filepath.Join(root, "packages", "real", "package.json")
	if err := os.Remove(member); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "package.json"), member); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseWorkspace(t.Context(), root); err == nil {
		t.Fatal("accepted linked manifest")
	}
	writeWorkspaceManifest(t, root, ".", `{"dependencies":{"shared":"*"}}`)
	lock := filepath.Join(outside, "lock.json")
	if err := os.WriteFile(lock, []byte(`{"lockfileVersion":3,"packages":{"node_modules/shared":{"version":"1.2.0"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(lock, filepath.Join(root, "package-lock.json")); err != nil {
		t.Fatal(err)
	}
	project, err := ParseWorkspace(t.Context(), root)
	if err != nil || len(project.Rosters) != 1 || project.Rosters[0].Dependencies[0].ResolvedVersion != "" {
		t.Fatalf("linked optional lockfile enriched the root: %+v, %v", project, err)
	}
}

func writeWorkspaceManifest(t *testing.T, root, dir, content string) {
	t.Helper()
	dir = filepath.Join(root, filepath.FromSlash(dir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
