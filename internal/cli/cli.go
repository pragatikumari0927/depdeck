// Package cli presents the shared assessment as local commands.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/pragatikumari0927/depdeck/internal/pipeline"
	"github.com/pragatikumari0927/depdeck/pkg/atomicfile"
	"github.com/pragatikumari0927/depdeck/pkg/cache"
	"github.com/pragatikumari0927/depdeck/pkg/flavor"
	"github.com/pragatikumari0927/depdeck/pkg/parser"
	"github.com/pragatikumari0927/depdeck/pkg/render"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

const usage = `Usage:
  depdeck scan [flags] [path]   Build an HTML Deck or write JSON.
  depdeck check [flags] [path]  Check direct dependencies against the default policy.
  depdeck doctor                Show local, read-only setup diagnostics.
  depdeck mcp                   Start the MCP server over standard input and output.

If you omit path, depdeck reads package.json in the current directory.
Try depdeck scan to build your first Deck.
For offline Rust declarations, use depdeck scan --ecosystem cargo.
Run depdeck scan --help or depdeck check --help for flags.
`

// Main runs a human-facing command and returns its process exit code.
func Main(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	return Run(context.Background(), args, pipeline.Options{}, stdout, stderr)
}

// Run executes scan or check with the caller's context and assessment options.
func Run(ctx context.Context, args []string, opt pipeline.Options, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}
	if args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		_, _ = fmt.Fprint(stdout, usage)
		return 0
	}
	if args[0] == "--version" || args[0] == "version" {
		_, _ = fmt.Fprintln(stdout, "depdeck "+types.BuildVersion)
		return 0
	}
	if args[0] == "doctor" {
		if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
			_, _ = fmt.Fprintln(stdout, "Usage: depdeck doctor\nShow local setup details in read-only mode. It does not write files or contact npm. Results are advisory.")
			return 0
		}
		if len(args) != 1 {
			_, _ = fmt.Fprintln(stderr, "depdeck doctor takes no arguments. Run depdeck doctor --help for usage.")
			return 2
		}
		return runDoctor(stdout)
	}
	command := args[0]
	if command != "scan" && command != "check" {
		_, _ = fmt.Fprintf(stderr, "Unknown command %q. Run depdeck --help for available commands.\n", command)
		return 2
	}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(fs.Output(), "Usage: depdeck %s [flags] [path]\n", command)
		if command == "scan" {
			_, _ = fmt.Fprintln(fs.Output(), "Use a project directory, package.json or Cargo.toml with --ecosystem cargo. Put flags before the path.")
		} else {
			_, _ = fmt.Fprintln(fs.Output(), "Use a project directory or the path to package.json. Put flags before the path.")
		}
		fs.PrintDefaults()
	}
	jsonHelp := "Write assessment JSON to standard output."
	var output *string
	var workspaces *bool
	var ecosystem, label string
	var weights bool
	var include []string
	if command == "scan" {
		fs.BoolVar(&weights, "cargo-weights", false, "Measure exact Cargo pins using Cargo.lock and verified local public archives. Never download.")
		fs.StringVar(&label, "project-label", "", "Set a display title for HTML output only.")
		fs.StringVar(&ecosystem, "ecosystem", "npm", "Read npm (package.json) or offline cargo declarations (Cargo.toml, default output cargo-deck.html).")
		fs.BoolVar(&opt.GitHub, "github", false, "Look up public GitHub stars for repositories declared by npm.")
		jsonHelp += " This mode skips the HTML Deck."
		output = fs.String("out", "", "Write the Deck to this file. The default is deck.html beside package.json. Use - for standard output.")
		fs.Func("include", "Append root declarations: peer, bundled, or peer,bundled.", func(value string) error {
			if include != nil {
				return errors.New("use --include once with a comma-separated list")
			}
			include = strings.SplitN(value, ",", 3)
			return nil
		})
		workspaces = fs.Bool("workspaces", false, "Scan declared npm workspace members and write workspace-deck.html by default.")
	}
	jsonMode := fs.Bool("json", false, jsonHelp)
	mode := fs.String("flavor", "rule", "Use rule for fixed Card text and Special Moves, or none to omit both.")
	noCache := fs.Bool("no-cache", false, "Skip reading and writing the local npm cache.")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 1 {
		if ecosystem == "cargo" {
			_, _ = fmt.Fprintln(stderr, "Use one package directory or Cargo.toml path. Put flags before the path.")
			return 2
		}
		_, _ = fmt.Fprintln(stderr, "Use one project directory or package.json path. Put flags before the path.")
		return 2
	}
	if command == "scan" {
		var badLabel bool
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "project-label" && (*jsonMode || !render.ValidLabel(label)) {
				badLabel = true
			}
		})
		if badLabel {
			_, _ = fmt.Fprintln(stderr, "Use --project-label only for HTML, with 1 to 256 bytes of visible text.")
			return 2
		}
		if ecosystem == "cargo" && opt.GitHub {
			_, _ = fmt.Fprintln(stderr, "Omit --github for Cargo. GitHub enrichment requires npm repository metadata.")
			return 2
		}
		if weights && ecosystem != "cargo" {
			_, _ = fmt.Fprintln(stderr, "Use --cargo-weights with --ecosystem cargo.")
			return 2
		}
	}
	display := render.Options{ProjectLabel: label}
	if command == "scan" && *jsonMode {
		conflict := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "out" {
				conflict = true
			}
		})
		if conflict {
			_, _ = fmt.Fprintln(stderr, "--json and --out cannot be used together. Use --json for assessment data or --out for HTML.")
			return 2
		}
	}
	opt.Flavor = flavor.Mode(*mode)
	if err := opt.Flavor.Validate(); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	path := "."
	if fs.NArg() == 1 {
		path = fs.Arg(0)
	}
	if ecosystem == "cargo" && include != nil {
		_, _ = fmt.Fprintln(stderr, "Omit --include for Cargo. Peer and bundled declarations require npm.")
		return 2
	}
	if command == "scan" && ecosystem != "npm" {
		if ecosystem != "cargo" {
			_, _ = fmt.Fprintln(stderr, "Use --ecosystem npm or --ecosystem cargo.")
			return 2
		}
		invalid := false
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "flavor", "no-cache", "workspaces":
				invalid = true
			}
		})
		if invalid {
			_, _ = fmt.Fprintln(stderr, "Omit --flavor, --no-cache and --workspaces for Cargo declarations.")
			return 2
		}
		if err := scanCargo(ctx, path, *output, *jsonMode, weights, display, stdout, stderr); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 2
		}
		return 0
	}
	if include != nil && *workspaces {
		_, _ = fmt.Fprintln(stderr, "Use --include with a root scan only. Omit --workspaces.")
		return 2
	}
	if *noCache {
		if opt.Cache == nil {
			var err error
			opt.Cache, err = cache.New("")
			if err != nil {
				_, _ = fmt.Fprintln(stderr, err)
				return 2
			}
		}
		store := *opt.Cache
		store.Disabled = true
		opt.Cache = &store
	}
	if command == "check" {
		result, err := pipeline.Check(ctx, path, opt)
		if err != nil {
			reportAssessmentError(stderr, err)
			return 2
		}
		warnings(result.Dependencies, stderr)
		if *jsonMode {
			if err := json.NewEncoder(stdout).Encode(types.Wrap("check", result, time.Now())); err != nil {
				_, _ = fmt.Fprintln(stderr, err)
				return 2
			}
		} else {
			_, _ = fmt.Fprintln(stdout, checkSummary(result))
		}
		if result.Reason == "all_fetches_failed" {
			return 3
		}
		if !result.Pass {
			return 1
		}
		return 0
	}
	if *workspaces {
		return runWorkspaceScan(ctx, path, *output, *jsonMode, opt, display, stdout, stderr)
	}

	project, err := pipeline.ReadRoot(path, include)
	if err != nil {
		reportAssessmentError(stderr, err)
		return 2
	}
	target := *output
	var fileTarget string
	var validate func() error
	if !*jsonMode && target != "-" {
		if target == "" {
			target = filepath.Join(filepath.Dir(project.Manifest.Path), "deck.html")
		}
		inputs := []parser.WorkspaceInput{project.Manifest, project.Lockfile}
		fileTarget, validate, err = prepareOutput(ctx, target, npmOutputInputs(inputs), false)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 2
		}
	}
	data, err := pipeline.AssessRoot(ctx, project, opt)
	if err != nil {
		reportAssessmentError(stderr, err)
		return 2
	}
	warnings(data.Dependencies, stderr)
	if *jsonMode {
		if err := json.NewEncoder(stdout).Encode(types.WrapCards("scan", data, time.Now(), opt.GitHub)); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 2
		}
		return 0
	}
	if *output == "-" {
		if err := display.Deck(data, stdout); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 2
		}
		return 0
	}
	if err := replaceHTML(fileTarget, func(w io.Writer) error { return display.Deck(data, w) }, validate); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	_, _ = fmt.Fprintf(stderr, "Wrote %s (%d cards)\n", target, len(data.Dependencies))
	return 0
}

func runDoctor(stdout io.Writer) int {
	_, _ = fmt.Fprintln(stdout, "depdeck local diagnostics (advisory; read-only)")
	_, _ = fmt.Fprintf(stdout, "Go runtime (embedded): %s\n", runtime.Version())
	_, _ = fmt.Fprintf(stdout, "Build version: %s\n", types.BuildVersion)

	executable, err := os.Executable()
	if err != nil {
		_, _ = fmt.Fprintf(stdout, "Executable: unavailable (%s)\n", err)
		_, _ = fmt.Fprintln(stdout, "PATH lookup: not checked")
	} else {
		_, _ = fmt.Fprintf(stdout, "Executable: %s\n", executable)
		pathExecutable, lookupErr := exec.LookPath("depdeck")
		if lookupErr != nil {
			_, _ = fmt.Fprintln(stdout, "PATH lookup: not found; an MCP client may need the absolute executable path or an updated PATH.")
		} else if sameExecutable(executable, pathExecutable) {
			_, _ = fmt.Fprintf(stdout, "PATH lookup: this executable is available at %s\n", pathExecutable)
		} else {
			_, _ = fmt.Fprintf(stdout, "PATH lookup: command resolves to a different executable at %s\n", pathExecutable)
		}
	}

	store, err := cache.New("")
	if err != nil {
		_, _ = fmt.Fprintf(stdout, "Cache directory: unavailable (%s)\n", err)
		return 0
	}
	info, err := os.Stat(store.Root)
	switch {
	case errors.Is(err, os.ErrNotExist):
		_, _ = fmt.Fprintf(stdout, "Cache directory: %s (not created yet; doctor does not create it)\n", store.Root)
	case err != nil:
		_, _ = fmt.Fprintf(stdout, "Cache directory: %s (could not inspect: %s)\n", store.Root, err)
	case !info.IsDir():
		_, _ = fmt.Fprintf(stdout, "Cache directory: %s (path exists but is not a directory)\n", store.Root)
	default:
		_, _ = fmt.Fprintf(stdout, "Cache directory: %s (directory exists; %s)\n", store.Root, cachePermissionNote(info.Mode().Perm(), runtime.GOOS))
	}
	return 0
}

func cachePermissionNote(mode os.FileMode, goos string) string {
	if goos == "windows" {
		return "Windows ACL permissions are not inspected"
	}
	if goos == "linux" || goos == "darwin" || strings.Contains(goos, "bsd") {
		if mode&0o077 == 0 {
			return fmt.Sprintf("Unix mode %04o is owner-only", mode.Perm())
		}
		return fmt.Sprintf("Unix mode %04o grants group/other access; doctor does not change it", mode.Perm())
	}
	return "portable permissions not evaluated"
}

func sameExecutable(first, second string) bool {
	firstInfo, firstErr := os.Stat(first)
	secondInfo, secondErr := os.Stat(second)
	return firstErr == nil && secondErr == nil && os.SameFile(firstInfo, secondInfo)
}

func reportAssessmentError(stderr io.Writer, err error) {
	var manifestErr *pipeline.ManifestError
	if errors.As(err, &manifestErr) {
		reportManifestError(stderr, manifestErr.Path, manifestErr.Unwrap())
		return
	}
	_, _ = fmt.Fprintln(stderr, err)
}

func reportManifestError(stderr io.Writer, path string, err error) {
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.Is(err, os.ErrNotExist):
		_, _ = fmt.Fprintf(stderr, "Could not find %q. Run from a project directory or pass the path to package.json.\n", path)
	case errors.Is(err, os.ErrPermission):
		_, _ = fmt.Fprintf(stderr, "Could not read %q. Check the file permissions and try again.\n", path)
	case errors.As(err, &syntaxErr):
		_, _ = fmt.Fprintf(stderr, "Invalid JSON in %q. Fix the JSON and try again.\n", path)
	case errors.As(err, &typeErr):
		_, _ = fmt.Fprintf(stderr, "Invalid manifest %q. Use a JSON object. Check that dependency groups map package names to version strings.\n", path)
	default:
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			err = pathErr.Err
		}
		_, _ = fmt.Fprintf(stderr, "Could not use manifest %q. Check the file and try again. (%q)\n", path, err.Error())
	}
}

func checkSummary(result types.CheckData) string {
	switch result.Reason {
	case "pass":
		return "Check passed. No dependencies were flagged."
	case "empty_roster":
		return "Check passed. No direct dependencies are listed in package.json."
	case "partial_fetch_errors":
		return "Check passed for assessed dependencies. See the npm warnings for missing data."
	case "policy_failed":
		if len(result.Flagged) == 1 {
			return "Check failed. The policy flagged 1 dependency. Run the same Check with --json for details."
		}
		return fmt.Sprintf("Check failed. The policy flagged %d dependencies. Run the same Check with --json for details.", len(result.Flagged))
	case "all_fetches_failed":
		return "Check failed. npm data was unavailable for every dependency. Run the same Check with --json for Fetch errors."
	}
	verdict := "failed"
	if result.Pass {
		verdict = "passed"
	}
	return fmt.Sprintf("Check %s. Flagged dependencies: %d.", verdict, len(result.Flagged))
}

func warnings(deps []types.Dependency, stderr io.Writer) {
	for _, d := range deps {
		if len(d.Errors) > 0 {
			_, _ = fmt.Fprintf(stderr, "Warning: npm data unavailable for %q.\n", d.Name)
		}
	}
}

// Windows may defer the file ID lookup from os.Stat until os.SameFile.
// Capture it from a handle while the path still names the original file.
func snapshotFile(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" || (!info.IsDir() && !info.Mode().IsRegular()) {
		return info, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return f.Stat()
}

// npmOutputInputs reserves the Cargo files beside each selected npm manifest.
// Keep their original identities too, in case they move during assessment.
func npmOutputInputs(inputs []parser.WorkspaceInput) []parser.WorkspaceInput {
	protected := make([]parser.WorkspaceInput, len(inputs), 3*len(inputs))
	copy(protected, inputs)
	seen := make(map[string]bool)
	for _, input := range inputs {
		dir := filepath.Dir(input.Path)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		for _, name := range []string{"Cargo.toml", "Cargo.lock"} {
			path := filepath.Join(dir, name)
			info, _ := snapshotFile(path)
			protected = append(protected, parser.WorkspaceInput{Path: path, Info: info})
		}
	}
	return protected
}

// prepareOutput protects the selected inputs before assessment and immediately
// before replacement. Both checks and the write use the same resolved directory.
func prepareOutput(ctx context.Context, target string, inputs []parser.WorkspaceInput, workspace bool) (string, func() error, error) {
	var path string
	var parent os.FileInfo
	validate := func() error {
		current, err := outputPath(target)
		if err != nil {
			return err
		}
		dir, err := snapshotFile(filepath.Dir(current))
		if err != nil {
			return fmt.Errorf("inspect output directory %q: %w", filepath.Dir(current), err)
		}
		if path != "" && (current != path || !os.SameFile(parent, dir)) {
			return fmt.Errorf("output directory changed for %q", target)
		}
		path, parent = current, dir
		input, err := protectedInput(path, parent, inputs)
		if err != nil {
			return err
		}
		if input == "" {
			return ctx.Err()
		}
		if workspace {
			return fmt.Errorf("output %q would overwrite workspace input %q", path, input)
		}
		if filepath.Base(inputs[0].Path) != "Cargo.toml" {
			switch input {
			case inputs[0].Path:
				return fmt.Errorf("output %q would overwrite the input manifest", target)
			case inputs[1].Path:
				return fmt.Errorf("output %q would overwrite the input lockfile", target)
			}
		}
		return fmt.Errorf("output %q would overwrite project input %q", target, filepath.Base(input))
	}
	if err := validate(); err != nil {
		return "", nil, err
	}
	return path, validate, nil
}

func replaceHTML(target string, write func(io.Writer) error, validate func() error) error {
	f, err := os.CreateTemp(filepath.Dir(target), ".depdeck-*.html")
	if err != nil {
		return fmt.Errorf("create output %s: %w", target, err)
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if err := write(f); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := validate(); err != nil {
		return err
	}
	if err := atomicfile.Replace(f.Name(), target); err != nil {
		return fmt.Errorf("replace output %s: %w", target, err)
	}
	return nil
}
