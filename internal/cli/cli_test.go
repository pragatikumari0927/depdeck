package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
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
	reject(lock)
	if got, err := os.ReadFile(lock); err != nil || string(got) != original {
		t.Fatalf("lockfile changed: %v", err)
	}
	alias := filepath.Join(root, "alias.html")
	if err := os.Link(lock, alias); err != nil {
		t.Fatal(err)
	}
	reject(alias)
	if got, err := os.ReadFile(alias); err != nil || string(got) != original {
		t.Fatalf("alias changed: %v", err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	reject(lock)
	if _, err := os.Lstat(lock); !os.IsNotExist(err) {
		t.Fatalf("missing lockfile path was used: %v", err)
	}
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

// Cancel on a degraded Card warning, after assessment and before file publication.
type cancelOnWarning struct{ cancel context.CancelFunc }

func (w cancelOnWarning) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("Warning:")) {
		w.cancel()
	}
	return len(p), nil
}

func TestCanceledScanKeepsPreviousDeck(t *testing.T) {
	for _, workspace := range []bool{false, true} {
		root := t.TempDir()
		writeWorkspaceFixture(t, root, "package.json", `{"dependencies":{"sample":"*"}}`)
		writeWorkspaceFixture(t, root, "deck.html", "old")
		ctx, cancel := context.WithCancel(context.Background())
		args := []string{"scan"}
		if workspace {
			args = append(args, "--workspaces")
		}
		args = append(args, "--out", filepath.Join(root, "deck.html"), root)
		code := Run(ctx, args, pipeline.Options{Registry: missingRegistry{}}, io.Discard, cancelOnWarning{cancel})
		canceled := ctx.Err()
		cancel()
		got, err := os.ReadFile(filepath.Join(root, "deck.html"))
		if canceled == nil || code != 2 || err != nil || string(got) != "old" {
			t.Errorf("workspace=%t: canceled=%v exit=%d bytes=%d err=%v", workspace, canceled, code, len(got), err)
		}
	}
}

func TestFailedHTMLWritePreservesPreviousDeck(t *testing.T) {
	dir := t.TempDir()
	writeWorkspaceFixture(t, dir, "deck.html", "previous")
	path := filepath.Join(dir, "deck.html")
	failed := errors.New("injected failure")
	err := replaceHTML(path, func(w io.Writer) error {
		if _, err := io.WriteString(w, "partial"); err != nil {
			return err
		}
		return failed
	}, func() error {
		t.Fatal("validated an incomplete write")
		return nil
	})
	if !errors.Is(err, failed) {
		t.Fatalf("write error: %v", err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("unexpected files %v, %v", files, err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "previous" {
		t.Fatal("previous Deck lost")
	}
}

func TestScanRechecksCurrentManifestIdentity(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFixture(t, root, "package.json", `{"dependencies":{"sample":"*"}}`)
	writeWorkspaceFixture(t, root, "next.html", "{}")
	manifest, target := filepath.Join(root, "package.json"), filepath.Join(root, "next.html")
	registry := workspaceFetchFunc(func(context.Context, string, string) (*types.Dependency, error) {
		if err := os.Rename(manifest, manifest+".old"); err != nil {
			return nil, err
		}
		return &types.Dependency{}, os.Link(target, manifest)
	})
	_, stderr, code := workspaceCLI(pipeline.Options{Registry: registry}, "scan", "--out", target, root)
	if code != 2 || !strings.Contains(stderr, "overwrite") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "{}" {
		t.Fatal("new manifest alias replaced")
	}
}

func TestScanKeepsMovedInput(t *testing.T) {
	root := t.TempDir()
	const original = `{"dependencies":{"sample":"*"}}`
	writeWorkspaceFixture(t, root, "package.json", original)
	manifest, target := filepath.Join(root, "package.json"), filepath.Join(root, "moved.html")
	registry := workspaceFetchFunc(func(context.Context, string, string) (*types.Dependency, error) {
		if err := os.Rename(manifest, target); err != nil {
			return nil, err
		}
		return &types.Dependency{}, os.WriteFile(manifest, []byte("{}"), 0600)
	})
	_, stderr, code := workspaceCLI(pipeline.Options{Registry: registry}, "scan", "--out", target, root)
	if code != 2 || !strings.Contains(stderr, "overwrite") {
		t.Errorf("exit %d: %s", code, stderr)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != original {
		t.Fatal("moved manifest replaced")
	}
}

func TestScanRefusesReplacedDirectoryAtSamePath(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFixture(t, root, "package.json", `{"dependencies":{"sample":"*"}}`)
	writeWorkspaceFixture(t, root, "out/deck.html", "previous")
	dir := filepath.Join(root, "out")
	target := filepath.Join(dir, "deck.html")
	registry := workspaceFetchFunc(func(context.Context, string, string) (*types.Dependency, error) {
		if err := os.Rename(dir, dir+".old"); err != nil {
			return nil, err
		}
		if err := os.Mkdir(dir, 0700); err != nil {
			return nil, err
		}
		return &types.Dependency{}, os.WriteFile(target, []byte("new occupant"), 0600)
	})
	_, stderr, code := workspaceCLI(pipeline.Options{Registry: registry}, "scan", "--out", target, root)
	if code != 2 || !strings.Contains(stderr, "output directory changed") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "new occupant" {
		t.Fatal("replaced unrelated file")
	}
}

func TestScanRefusesRedirectedOutputDirectory(t *testing.T) {
	root, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	writeWorkspaceFixture(t, root, "package.json", `{"dependencies":{"sample":"*"}}`)
	alias := filepath.Join(root, "out")
	if err := os.Symlink(first, alias); err != nil {
		t.Skipf("directory links unavailable: %v", err)
	}
	registry := workspaceFetchFunc(func(context.Context, string, string) (*types.Dependency, error) {
		if err := os.Remove(alias); err != nil {
			return nil, err
		}
		return &types.Dependency{}, os.Symlink(second, alias)
	})
	_, stderr, code := workspaceCLI(pipeline.Options{Registry: registry}, "scan", "--out", filepath.Join(alias, "deck.html"), root)
	if code != 2 || !strings.Contains(stderr, "output directory changed") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, dir := range []string{first, second} {
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Fatalf("unexpected files in %s: %v, %v", dir, files, err)
		}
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

func TestWorkspaceKeepsMovedRootLockWithoutRootDependencies(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFixture(t, root, "package.json", `{"workspaces":["member"]}`)
	writeWorkspaceFixture(t, root, "member/package.json", `{"dependencies":{"sample":"*"}}`)
	const original = `{"lockfileVersion":3,"packages":{"member":{}}}`
	writeWorkspaceFixture(t, root, "package-lock.json", original)
	lock, target := filepath.Join(root, "package-lock.json"), filepath.Join(root, "deck.html")
	registry := workspaceFetchFunc(func(context.Context, string, string) (*types.Dependency, error) {
		if err := os.Rename(lock, target); err != nil {
			return nil, err
		}
		return &types.Dependency{}, os.WriteFile(lock, []byte("{}"), 0600)
	})
	stdout, diag, code := workspaceCLI(pipeline.Options{Registry: registry}, "scan", "--workspaces", "--out", target, root)
	if code != 2 || stdout != "" || !strings.Contains(diag, "overwrite") {
		t.Errorf("exit %d: %s", code, diag)
	}
	for path, want := range map[string]string{lock: "{}", target: original} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("changed %s (%d bytes): %v", path, len(got), err)
		}
	}
}

func TestScanRejectsDirectoryInPlaceOfManifest(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFixture(t, root, "package.json/package.json", `{"dependencies":{"sample":"*"}}`)
	registry := &workspaceFixtureRegistry{}
	out, diag, code := workspaceCLI(pipeline.Options{Registry: registry}, "scan", root)
	if code != 2 || out != "" || !strings.Contains(diag, "manifest") || len(registry.called) != 0 {
		t.Errorf("exit %d: %s, requests %v", code, diag, registry.called)
	}
	if _, err := os.Lstat(filepath.Join(root, "deck.html")); !os.IsNotExist(err) {
		t.Fatal("unexpected Deck", err)
	}
}

func TestScanFollowsProjectParentAfterSymlink(t *testing.T) {
	// On Unix the parent of a directory link is the target's parent.
	if runtime.GOOS == "windows" {
		t.Skip("Windows resolves .. lexically")
	}
	dir := t.TempDir()
	writeWorkspaceFixture(t, dir, "package.json", `{"dependencies":{"wrong":"*"}}`)
	writeWorkspaceFixture(t, dir, "actual/package.json", `{}`)
	if err := os.Mkdir(filepath.Join(dir, "actual", "child"), 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(filepath.Join("actual", "child"), link); err != nil {
		t.Fatal(err)
	}
	registry := &workspaceFixtureRegistry{}
	for _, suffix := range []string{"/..", "/../package.json"} {
		out, diag, code := workspaceCLI(pipeline.Options{Registry: registry}, "scan", link+suffix)
		if code != 0 || out != "" || len(registry.called) != 0 {
			t.Errorf("exit %d: %s, requests %v", code, diag, registry.called)
		}
		if _, err := os.Stat(filepath.Join(dir, "deck.html")); !os.IsNotExist(err) {
			t.Error("wrote to lexical parent")
		}
		if _, err := os.Stat(filepath.Join(dir, "actual", "deck.html")); err != nil {
			t.Error(err)
		}
	}
}

func TestNPMScanProtectsCargoFiles(t *testing.T) {
	for _, mode := range []string{"root", "workspace-root", "workspace-member"} {
		for _, name := range []string{"Cargo.toml", "Cargo.lock"} {
			t.Run(mode+"/"+name, func(t *testing.T) {
				root := t.TempDir()
				writeWorkspaceFixture(t, root, "package.json", `{"workspaces":["member"],"dependencies":{"sample":"*"}}`)
				writeWorkspaceFixture(t, root, "member/package.json", `{"name":"member"}`)
				args := []string{"scan"}
				if mode != "root" {
					args = append(args, "--workspaces")
				}
				dir := root
				if mode == "workspace-member" {
					dir = filepath.Join(root, "member")
				}
				registry := &workspaceFixtureRegistry{}
				reject := func(target string) {
					t.Helper()
					out, diag, code := workspaceCLI(pipeline.Options{Registry: registry}, append(args, "--out", target, root)...)
					if code != 2 || out != "" || !strings.Contains(diag, "overwrite") || len(registry.called) != 0 {
						t.Fatalf("target %q: exit %d, stdout %q, stderr %q, calls %v", target, code, out, diag, registry.called)
					}
				}
				target := filepath.Join(dir, name)
				writeWorkspaceFixture(t, dir, name, "original")
				reject(target)
				if got, err := os.ReadFile(target); err != nil || string(got) != "original" {
					t.Fatalf("changed %s: %v", name, err)
				}
				alias := filepath.Join(root, "deck.html")
				if err := os.Link(target, alias); err != nil {
					t.Fatal(err)
				}
				reject(alias)
				if err := os.Remove(target); err != nil {
					t.Fatal(err)
				}
				reject(target)
				if _, err := os.Lstat(target); !os.IsNotExist(err) {
					t.Fatalf("reserved path used: %v", err)
				}
			})
		}
	}
}

func TestNPMScanProtectsMovedCargoFile(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFixture(t, root, "package.json", `{"dependencies":{"sample":"*"}}`)
	writeWorkspaceFixture(t, root, "Cargo.lock", "original")
	target := filepath.Join(root, "deck.html")
	registry := workspaceFetchFunc(func(context.Context, string, string) (*types.Dependency, error) {
		return &types.Dependency{}, os.Rename(filepath.Join(root, "Cargo.lock"), target)
	})
	_, diag, code := workspaceCLI(pipeline.Options{Registry: registry}, "scan", "--out", target, root)
	if code != 2 || !strings.Contains(diag, "overwrite") {
		t.Fatalf("exit %d: %s", code, diag)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "original" {
		t.Fatalf("moved Cargo.lock changed: %v", err)
	}
}
