package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pragatikumari0927/depdeck/internal/pipeline"
)

func TestCargoMixedProject(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFixture(t, root, "package.json", `{"dependencies":{}}`)
	writeWorkspaceFixture(t, root, "Cargo.toml", "[package]\nname='demo'\n[dependencies]\nprivate={git='https://secret.invalid/private'}")
	writeWorkspaceFixture(t, root, "Cargo.lock", "unreadable as TOML")
	writeWorkspaceFixture(t, root, "package-lock.json", "{}")
	registry := &workspaceFixtureRegistry{}
	opt := pipeline.Options{Registry: registry}
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"scan", "--json", root}, `"dependencies":[]`},
		{[]string{"scan", "--json", "--ecosystem=npm", root}, `"dependencies":[]`},
		{[]string{"scan", "--json", "--ecosystem=cargo", root}, `"source_kind":"git"`},
		{[]string{"scan", "--out=-", "--ecosystem=cargo", root}, "Direct declarations"},
	} {
		out, msg, code := workspaceCLI(opt, test.args...)
		if code != 0 || msg != "" || !strings.Contains(out, test.want) || strings.Contains(out, "secret.invalid") || len(registry.called) != 0 {
			t.Fatalf("%v code %d msg %s", test.args, code, msg)
		}
	}
	for _, input := range []string{"Cargo.toml", "Cargo.lock", "package.json", "package-lock.json"} {
		t.Run(input, func(t *testing.T) {
			alias := filepath.Join(root, input+".html")
			if err := os.Link(filepath.Join(root, input), alias); err != nil {
				t.Skip(err)
			}
			out, msg, code := workspaceCLI(opt, "scan", "--ecosystem", "cargo", "--out", alias, root)
			if code != 2 || out != "" || !strings.Contains(msg, "overwrite") {
				t.Fatalf("protected input: %d %s", code, msg)
			}
		})
	}
}

func TestCargoRejectsLinkedManifest(t *testing.T) {
	dir := t.TempDir()
	writeWorkspaceFixture(t, dir, "different.toml", "[package]\nname='other'")
	if err := os.Symlink(filepath.Join(dir, "different.toml"), filepath.Join(dir, "Cargo.toml")); err != nil {
		t.Skip(err)
	}
	out, _, code := workspaceCLI(pipeline.Options{}, "scan", "--ecosystem=cargo", "--json", dir)
	if code != 2 || out != "" {
		t.Fatal("accepted linked manifest")
	}
}
