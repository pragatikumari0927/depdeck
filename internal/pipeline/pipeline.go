// Package pipeline assesses dependencies for both CLI and MCP.
package pipeline

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pragatikumari0927/depdeck/internal/github"
	"github.com/pragatikumari0927/depdeck/pkg/cache"
	"github.com/pragatikumari0927/depdeck/pkg/flavor"
	"github.com/pragatikumari0927/depdeck/pkg/parser"
	"github.com/pragatikumari0927/depdeck/pkg/registry"
	"github.com/pragatikumari0927/depdeck/pkg/stats"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

// Fetcher supplies npm facts for one declared dependency.
type Fetcher interface {
	Fetch(context.Context, string, string) (*types.Dependency, error)
}

// Options supplies the assessment dependencies and Flavor setting.
type Options struct {
	GitHub          bool
	GitHubTransport http.RoundTripper
	Tag             types.Tag
	Flavor          flavor.Mode
	Cache           *cache.Store
	Registry        Fetcher
	Now             func() time.Time
}

func (o Options) ready() (Options, error) {
	if err := o.Flavor.Validate(); err != nil {
		return o, err
	}
	if o.Flavor == "" {
		o.Flavor = flavor.Rule
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o.WithRegistry()
}

// WithRegistry initializes the npm client once per MCP server or CLI request.
func (o Options) WithRegistry() (Options, error) {
	if o.Registry == nil || o.GitHub {
		if o.Cache == nil {
			var err error
			o.Cache, err = cache.New("")
			if err != nil {
				return o, err
			}
		}
		if o.Registry == nil {
			o.Registry = registry.New(o.Cache, nil)
		}
		if client, ok := o.Registry.(*registry.Client); ok && o.GitHub {
			o.Registry = client.WithRepositories(o.Cache)
		}
	}
	return o, nil
}

// ManifestError identifies the input path when locating or parsing a manifest fails.
type ManifestError struct {
	Path string
	error
}

func (e *ManifestError) Unwrap() error { return e.error }

// ManifestPath resolves a project directory or manifest file.
func ManifestPath(path string) (string, error) {
	if path == "" {
		path = "."
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", &ManifestError{Path: path, error: fmt.Errorf("stat project path %s: %w", path, err)}
	}
	dir, name := filepath.Split(path)
	if info.IsDir() {
		dir, name = path, "package.json"
	}
	// Joining first would collapse link/.. to the wrong project on Unix.
	if runtime.GOOS != "windows" && strings.Contains("/"+dir+"/", "/../") {
		dir, err = filepath.EvalSymlinks(dir)
		if err != nil {
			return "", &ManifestError{Path: path, error: err}
		}
		return filepath.Join(dir, name), nil
	}
	if info.IsDir() {
		return filepath.Join(path, name), nil
	}
	return path, nil
}

// ReadRoot resolves one input for assessment and output protection.
func ReadRoot(path string, include []string) (parser.RootProject, error) {
	manifest, err := ManifestPath(path)
	if err != nil {
		return parser.RootProject{}, err
	}
	project, err := parser.ParseRootWithAppendix(manifest, include)
	if err != nil {
		return parser.RootProject{}, &ManifestError{Path: manifest, error: err}
	}
	return project, nil
}

// Run assesses one root Roster.
func Run(ctx context.Context, path string, opt Options) ([]types.Dependency, error) {
	if err := opt.Flavor.Validate(); err != nil {
		return nil, err
	}
	project, err := ReadRoot(path, nil)
	if err != nil {
		return nil, err
	}
	data, err := AssessRoot(ctx, project, opt)
	return data.Dependencies, err
}

// AssessRoot assesses the already parsed roster after any output checks.
func AssessRoot(ctx context.Context, project parser.RootProject, opt Options) (types.DeckData, error) {
	opt, err := opt.ready()
	if err != nil {
		return types.DeckData{}, err
	}
	deps := project.Dependencies
	sortDependencies(deps)
	if err := assessAll(ctx, deps, opt); err != nil {
		return types.DeckData{}, err
	}
	if opt.Tag != "" {
		selected := deps[:0]
		for _, dep := range deps {
			if dep.Tag == opt.Tag {
				selected = append(selected, dep)
			}
		}
		deps = selected
	}
	if err := opt.enrich(ctx, deps); err != nil {
		return types.DeckData{}, err
	}
	return types.DeckData{Dependencies: deps, Additional: project.Additional}, nil
}

func (o Options) enrich(ctx context.Context, deps []types.Dependency) error {
	if !o.GitHub {
		return nil
	}
	return github.Enrich(ctx, deps, o.Cache, o.GitHubTransport)
}

func sortDependencies(deps []types.Dependency) {
	sort.SliceStable(deps, func(i, j int) bool {
		if deps[i].Name != deps[j].Name {
			return deps[i].Name < deps[j].Name
		}
		return deps[i].Tag < deps[j].Tag
	})
}

// assessAll fills the ordered dependency slots with a single clock and worker pool.
func assessAll(ctx context.Context, deps []types.Dependency, opt Options) error {
	now := opt.Now()
	jobs := make(chan int)
	var wg sync.WaitGroup
	var once sync.Once
	var firstErr error
	workers := len(deps)
	if workers > 8 {
		workers = 8
	}
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				result, err := assess(ctx, deps[i], now, opt)
				if err != nil {
					once.Do(func() { firstErr = err })
					continue
				}
				deps[i] = result
			}
		}()
	}
	for i := range deps {
		select {
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return ctx.Err()
		case jobs <- i:
		}
	}
	close(jobs)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	return firstErr
}

func assess(ctx context.Context, original types.Dependency, now time.Time, opt Options) (result types.Dependency, err error) {
	return assessWithDeclared(ctx, original, original.Version, now, opt)
}

func assessWithDeclared(ctx context.Context, original types.Dependency, declared string, now time.Time, opt Options) (result types.Dependency, err error) {
	// Run calls assess in worker goroutines, outside the Face's recovery boundary.
	defer func() {
		if recover() != nil {
			result = types.Dependency{}
			err = errors.New("dependency assessment failed")
		}
	}()
	facts, err := opt.Registry.Fetch(ctx, original.Name, declared)
	if err != nil {
		return original, fmt.Errorf("fetch %s: %w", original.Name, err)
	}
	if facts == nil {
		return original, fmt.Errorf("fetch %s: nil facts", original.Name)
	}
	var published time.Time
	if facts.LastPublish != "" {
		published, _ = time.Parse(time.RFC3339, facts.LastPublish)
	}
	out := stats.Apply(original, facts.WeeklyDownloads, published, now, facts.License, facts.Errors)
	if len(facts.Errors) == 0 {
		out.UnpackedSizeBytes = facts.UnpackedSizeBytes
		if opt.GitHub {
			out.Repository = facts.Repository
		}
	}
	if err := flavor.ApplyMode(&out, opt.Flavor); err != nil {
		return original, err
	}
	return out, nil
}

// Check assesses one Roster and applies the default v1 policy.
func Check(ctx context.Context, path string, opt Options) (types.CheckData, error) {
	opt.GitHub = false
	opt.Tag = ""
	deps, err := Run(ctx, path, opt)
	if err != nil {
		return types.CheckData{}, err
	}
	policy := stats.DefaultPolicy()
	pass, flagged, _ := stats.Flagged(deps, policy)
	if flagged == nil {
		flagged = []types.Dependency{}
	}
	reason := "pass"
	failed := 0
	for _, dep := range deps {
		if len(dep.Errors) > 0 {
			failed++
		}
	}
	switch {
	case len(deps) > 0 && failed == len(deps):
		reason, pass = "all_fetches_failed", false
		flagged = []types.Dependency{}
	case len(flagged) > 0:
		reason, pass = "policy_failed", false
	case failed > 0:
		reason = "partial_fetch_errors"
	case len(deps) == 0:
		reason = "empty_roster"
	}
	return types.CheckData{Pass: pass, Flagged: flagged, Reason: reason, Policy: policy, Dependencies: deps}, nil
}

// GetCard assesses one package without project membership.
func GetCard(ctx context.Context, name string, opt Options) (types.Dependency, error) {
	opt, err := opt.ready()
	if err != nil {
		return types.Dependency{}, err
	}
	dep, err := assessWithDeclared(ctx, types.Dependency{Name: name}, "*", opt.Now(), opt)
	if err != nil || !opt.GitHub {
		return dep, err
	}
	deps := []types.Dependency{dep}
	if err := opt.enrich(ctx, deps); err != nil {
		return types.Dependency{}, err
	}
	return deps[0], nil
}
