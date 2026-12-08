package parser

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceRejectsWindowsJunction(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	writeWorkspaceManifest(t, root, ".", `{"workspaces":["packages/*"]}`)
	writeWorkspaceManifest(t, root, "packages/real", "{}")
	writeWorkspaceManifest(t, outside, ".", "{}")
	junction := filepath.Join(root, "packages", "junction")
	cmd := exec.CommandContext(t.Context(), "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"New-Item -ItemType Junction -Path $env:DEPDECK_TEST_JUNCTION -Target $env:DEPDECK_TEST_JUNCTION_TARGET -ErrorAction Stop | Out-Null")
	cmd.Env = append(cmd.Environ(), "DEPDECK_TEST_JUNCTION="+junction, "DEPDECK_TEST_JUNCTION_TARGET="+outside)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("junctions unavailable: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = os.Remove(junction) })
	if _, err := ParseWorkspace(t.Context(), root); err == nil || !strings.Contains(err.Error(), "link or junction") {
		t.Fatalf("workspace junction was not rejected: %v", err)
	}
}
