package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pragatikumari0927/depdeck/internal/pipeline"
)

func TestScanOutputThroughJunction(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFixture(t, root, "package.json", "{}")
	alias := filepath.Join(t.TempDir(), "alias")
	cmd := exec.CommandContext(t.Context(), "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"New-Item -ItemType Junction -Path $env:DEPDECK_TEST_JUNCTION -Target $env:DEPDECK_TEST_JUNCTION_TARGET -ErrorAction Stop | Out-Null")
	cmd.Env = append(cmd.Environ(), "DEPDECK_TEST_JUNCTION="+alias, "DEPDECK_TEST_JUNCTION_TARGET="+root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("junctions unavailable: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = os.Remove(alias) })
	for _, args := range [][]string{{"scan"}, {"scan", "--workspaces"}} {
		scan := func(name string) (string, string, int) {
			return workspaceCLI(pipeline.Options{Registry: missingRegistry{}}, append(args, "--out", filepath.Join(alias, name), root)...)
		}
		for _, name := range []string{"package.json", "package-lock.json"} {
			if out, stderr, code := scan(name); code != 2 || out != "" || !strings.Contains(stderr, "overwrite") {
				t.Errorf("%v %s: exit %d, stderr %q", args, name, code, stderr)
			}
		}
		if out, stderr, code := scan("cards.html"); code != 0 || out != "" {
			t.Errorf("%v: exit %d, stderr %q", args, code, stderr)
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, "package.json")); err != nil || string(b) != "{}" {
		t.Fatal("manifest changed")
	}
	if _, err := os.Lstat(filepath.Join(root, "package-lock.json")); !os.IsNotExist(err) {
		t.Fatal("lockfile created")
	}
	if b, err := os.ReadFile(filepath.Join(root, "cards.html")); err != nil || !strings.Contains(string(b), "Rarity Atlas") {
		t.Fatal("missing Deck")
	}
}

func TestScanRefusesWindowsLockfileAliases(t *testing.T) {
	for _, mode := range [][]string{{"scan"}, {"scan", "--workspaces"}} {
		for _, name := range []string{"package-lock.json.", "package-lock.json ", "PACKAGE-LOCK.JSON. "} {
			root := t.TempDir()
			writeWorkspaceFixture(t, root, "package.json", `{"dependencies":{"sample":"*"}}`)
			reg := &workspaceFixtureRegistry{}
			out, diag, code := workspaceCLI(pipeline.Options{Registry: reg}, append(mode, "--out", filepath.Join(root, name), root)...)
			files, err := os.ReadDir(root)
			if code != 2 || out != "" || len(reg.called) != 0 || err != nil || len(files) != 1 {
				t.Errorf("%v %q: exit %d, requests %v, files %v, %v, %s", mode, name, code, reg.called, files, err, diag)
			}
		}
	}
}
