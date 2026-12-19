package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pragatikumari0927/depdeck/internal/pipeline"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

type missingRegistry struct{}

func (missingRegistry) Fetch(_ context.Context, name, version string) (*types.Dependency, error) {
	return &types.Dependency{Name: name, Version: version, Errors: []types.FetchError{{Source: "npm", Kind: types.FetchNotFound, Detail: "missing"}}}, nil
}

func TestScanProtectsRootLockfile(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFixture(t, root, "package.json", `{"dependencies":{"sample":"*"}}`)
	lock := filepath.Join(root, "package-lock.json")
	registry := &workspaceFixtureRegistry{}
	opt := pipeline.Options{Registry: registry}
	reject := func(target string) {
		t.Helper()
		stdout, stderr, code := workspaceCLI(opt, "scan", "--out", target, root)
		if code != 2 || stdout != "" || !strings.Contains(stderr, "overwrite") || len(registry.called) != 0 {
			t.Fatalf("target %q: exit %d, stdout %q, stderr %q, calls %v", target, code, stdout, stderr, registry.called)
		}
	}
	const original = `{"lockfileVersion":3,"packages":{}}`
	writeWorkspaceFixture(t, root, "package-lock.json", original)
	alias := filepath.Join(root, "alias.html")
	if err := os.Link(lock, alias); err != nil {
		t.Fatal(err)
	}
	reject(lock)
	reject(alias)
	for _, path := range []string{lock, alias} {
		if got, err := os.ReadFile(path); err != nil || string(got) != original {
			t.Fatalf("changed %q: %v", path, err)
		}
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	reject(lock)
}

func TestScanRechecksLockfileBeforeReplacement(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFixture(t, root, "package.json", `{"dependencies":{"sample":"*"}}`)
	lock, target := filepath.Join(root, "package-lock.json"), filepath.Join(root, "deck.html")
	writeWorkspaceFixture(t, root, "package-lock.json", "{}")
	registry := workspaceFetchFunc(func(context.Context, string, string) (*types.Dependency, error) {
		return &types.Dependency{}, os.Link(lock, target)
	})
	_, stderr, code := workspaceCLI(pipeline.Options{Registry: registry}, "scan", "--out", target, root)
	if code != 2 || !strings.Contains(stderr, "overwrite") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "{}" {
		t.Fatalf("alias replaced: %v", err)
	}
}

func TestJSONAndCheckExitWithInjectedRegistry(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"dependencies":{"missing":"^1.0.0"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	opt := pipeline.Options{Registry: missingRegistry{}}
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"scan", "--json", root}, opt, &out, &diagnostics); code != 0 {
		t.Fatalf("scan exit = %d; %s", code, diagnostics.String())
	}
	var envelope types.Envelope
	if err := json.Unmarshal(out.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.SchemaVersion != "1.1" || envelope.Tool != "scan" {
		t.Fatalf("envelope = %+v", envelope)
	}
	if _, err := os.Stat(filepath.Join(root, "deck.html")); !os.IsNotExist(err) {
		t.Fatalf("JSON scan wrote HTML: %v", err)
	}
	out.Reset()
	diagnostics.Reset()
	if code := Run(context.Background(), []string{"check", "--json", root}, opt, &out, &diagnostics); code != 3 {
		t.Fatalf("check exit = %d; %s", code, diagnostics.String())
	}
	if err := json.Unmarshal(out.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Tool != "check" {
		t.Fatalf("check envelope = %+v", envelope)
	}
}

func TestCLIRejectsAIAndConflictingOutputs(t *testing.T) {
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"scan", "--flavor=ai", "missing"}, pipeline.Options{Registry: missingRegistry{}}, &out, &diagnostics); code != 2 {
		t.Fatalf("ai exit = %d", code)
	}
	if !bytes.Contains(diagnostics.Bytes(), []byte("v1.1")) {
		t.Fatalf("ai diagnostic = %s", diagnostics.String())
	}
	out.Reset()
	diagnostics.Reset()
	if code := Run(context.Background(), []string{"scan", "--json", "--out", "deck.html"}, pipeline.Options{Registry: missingRegistry{}}, &out, &diagnostics); code != 2 {
		t.Fatalf("conflicting output exit = %d", code)
	}
}

func TestDoctorIsReadOnlyLocalAndAdvisory(t *testing.T) {
	cacheBase := t.TempDir()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("LOCALAPPDATA", cacheBase)
	case "darwin", "ios":
		t.Setenv("HOME", cacheBase)
		cacheBase = filepath.Join(cacheBase, "Library", "Caches")
	case "plan9":
		t.Setenv("home", cacheBase)
		cacheBase = filepath.Join(cacheBase, "lib", "cache")
	default:
		t.Setenv("XDG_CACHE_HOME", cacheBase)
	}
	cachePath := filepath.Join(cacheBase, "depdeck")
	t.Setenv("PATH", "")

	var stdout, stderr bytes.Buffer
	if code := Run(t.Context(), []string{"doctor"}, pipeline.Options{Registry: missingRegistry{}}, &stdout, &stderr); code != 0 {
		t.Fatalf("doctor exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
	output := stdout.String()
	for _, want := range []string{
		"depdeck local diagnostics",
		"Go runtime (embedded):",
		"Executable:",
		"PATH lookup: not found",
		"Cache directory: " + cachePath + " (not created",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("doctor output missing %q: %s", want, output)
		}
	}
	if stderr.Len() != 0 {
		t.Fatalf("doctor wrote diagnostics to stderr: %q", stderr.String())
	}
	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Fatalf("doctor created cache directory %q: %v", cachePath, err)
	}
}

func TestDoctorHelpAndArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(t.Context(), []string{"doctor", "--help"}, pipeline.Options{}, &stdout, &stderr); code != 0 {
		t.Fatalf("doctor help exit = %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "read-only") || !strings.Contains(stdout.String(), "contact npm") {
		t.Fatalf("doctor help does not explain its limits: %s", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run(t.Context(), []string{"doctor", "--repair"}, pipeline.Options{}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "takes no arguments") {
		t.Fatalf("invalid doctor args: exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
}

func TestDoctorLooksUpDepdeckRegardlessOfRunningFilename(t *testing.T) {
	pathDir := t.TempDir()
	commandName := "depdeck"
	if runtime.GOOS == "windows" {
		commandName += ".exe"
		t.Setenv("PATHEXT", ".EXE")
		t.Setenv("LOCALAPPDATA", t.TempDir())
	}
	// The running file is the Go test binary, whose name differs from depdeck.
	pathCopy := filepath.Join(pathDir, commandName)
	if err := os.WriteFile(pathCopy, []byte("not an executable; lookup only checks the path"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", pathDir)
	var stdout, stderr bytes.Buffer
	if code := Run(t.Context(), []string{"doctor"}, pipeline.Options{}, &stdout, &stderr); code != 0 {
		t.Fatalf("doctor exit = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "PATH lookup: command resolves to a different executable at "+pathCopy) {
		t.Fatalf("doctor did not identify the different PATH executable: %s", stdout.String())
	}
}

func TestDoctorReportsExistingCacheWithoutClaimingWindowsACLs(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows ACL reporting is platform-specific")
	}
	cacheBase := t.TempDir()
	t.Setenv("LOCALAPPDATA", cacheBase)
	cachePath := filepath.Join(cacheBase, "depdeck")
	if err := os.Mkdir(cachePath, 0o700); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run(t.Context(), []string{"doctor"}, pipeline.Options{}, &stdout, &stderr); code != 0 {
		t.Fatalf("doctor exit = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Windows ACL permissions are not inspected") {
		t.Fatalf("doctor made an unsupported Windows permission claim: %s", stdout.String())
	}
}

func TestDoctorCachePermissionNotes(t *testing.T) {
	for _, test := range []struct {
		name string
		mode os.FileMode
		goos string
		want string
	}{
		{"linux_private", 0o700, "linux", "Unix mode 0700 is owner-only"},
		{"macos_shared", 0o755, "darwin", "Unix mode 0755 grants group/other access"},
		{"freebsd_private", 0o700, "freebsd", "Unix mode 0700 is owner-only"},
		{"windows_acl", 0o700, "windows", "Windows ACL permissions are not inspected"},
		{"other_platform", 0o700, "plan9", "portable permissions not evaluated"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := cachePermissionNote(test.mode, test.goos); !strings.Contains(got, test.want) {
				t.Fatalf("permission note = %q, want it to contain %q", got, test.want)
			}
		})
	}
}

func TestHelpAndUsageStreams(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		code   int
		useErr bool
		want   []string
		omit   string
	}{
		{"help", []string{"--help"}, 0, false, []string{"depdeck scan [flags] [path]", "depdeck doctor", "package.json in the current directory", "Try depdeck scan to build your first Deck."}, ""},
		{"no_args", nil, 2, true, []string{"depdeck scan [flags] [path]", "depdeck mcp"}, ""},
		{"scan_help", []string{"scan", "--help"}, 0, true, []string{"Usage: depdeck scan [flags] [path]", "Put flags before the path.", "This mode skips the HTML Deck.", "deck.html beside package.json", "Special Moves", "Skip reading and writing the local npm cache."}, ""},
		{"check_help", []string{"check", "-h"}, 0, true, []string{"Usage: depdeck check [flags] [path]", "Write assessment JSON to standard output."}, "-out"},
		{"conflicting_outputs", []string{"scan", "--json", "--out", "-"}, 2, true, []string{"--json and --out cannot be used together.", "Use --json for assessment data or --out for HTML."}, ""},
		{"bad_flag", []string{"scan", "--unknown"}, 2, true, []string{"flag provided but not defined", "Usage: depdeck scan [flags] [path]"}, ""},
		{"flag_after_path", []string{"scan", ".", "--json"}, 2, true, []string{"Put flags before the path."}, ""},
		{"bad_command", []string{"scan\nother"}, 2, true, []string{`Unknown command "scan\nother". Run depdeck --help`}, ""},
		{"bad_flavor", []string{"scan", "--flavor=other"}, 2, true, []string{`invalid Flavor mode "other", use rule or none`}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(t.Context(), tc.args, pipeline.Options{Registry: missingRegistry{}}, &stdout, &stderr)
			output, other := stdout.String(), stderr.String()
			if tc.useErr {
				output, other = other, output
			}
			if code != tc.code || other != "" {
				t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, &stdout, &stderr)
			}
			for _, snippet := range tc.want {
				if !strings.Contains(output, snippet) {
					t.Errorf("output missing %q: %q", snippet, output)
				}
			}
			if tc.omit != "" && strings.Contains(output, tc.omit) {
				t.Errorf("output contains %q: %q", tc.omit, output)
			}
		})
	}
}

func TestWarningsQuoteControlCharacters(t *testing.T) {
	var stderr bytes.Buffer
	warnings([]types.Dependency{{
		Name:   "pkg\x1b[2J\nforged",
		Errors: []types.FetchError{{Source: "npm", Kind: types.FetchParse}},
	}}, &stderr)
	if got := stderr.String(); got != "Warning: npm data unavailable for \"pkg\\x1b[2J\\nforged\".\n" {
		t.Fatalf("warning = %q", got)
	}
}
