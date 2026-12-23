// Package parser reads direct dependencies from one package.json manifest.
package parser

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/pragatikumari0927/depdeck/internal/jsonfields"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

type manifest struct {
	Dependencies         map[string]string
	DevDependencies      map[string]string
	OptionalDependencies map[string]string
}

// Struct tags alone allow case variants to add or erase whole dependency groups.
func (m *manifest) fields() map[string]any {
	return map[string]any{
		"dependencies":         &m.Dependencies,
		"devDependencies":      &m.DevDependencies,
		"optionalDependencies": &m.OptionalDependencies,
	}
}

func (m *manifest) UnmarshalJSON(raw []byte) error {
	return jsonfields.Object(bytes.NewReader(raw), m.fields())
}

const maxManifestSize = 4 << 20
const maxPackageLockSize = 64 << 20

type packageLockEntry struct {
	Version string
}

func (entry *packageLockEntry) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if version, ok := fields["version"]; ok {
		return json.Unmarshal(version, &entry.Version)
	}
	return nil
}

// ParseFile reads a manifest file and returns direct dependencies in stable order.
func ParseFile(path string) ([]types.Dependency, error) {
	project, err := ParseRoot(path)
	return project.Dependencies, err
}

// RootProject keeps the input identities from the same handles used to read the roster.
type RootProject struct {
	Manifest, Lockfile WorkspaceInput
	Dependencies       []types.Dependency
	Additional         *types.Appendix
}

// ParseRoot reads a single manifest and its optional adjacent lockfile.
func ParseRoot(path string) (RootProject, error) {
	return ParseRootWithAppendix(path, nil)
}

// ParseRootWithAppendix reads selected declaration groups from the same
// manifest snapshot as the direct dependencies.
func ParseRootWithAppendix(path string, include []string) (RootProject, error) {
	info, err := os.Stat(path)
	if err != nil {
		return RootProject{}, fmt.Errorf("stat %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return RootProject{}, fmt.Errorf("parse %q: manifest must be a regular file", path)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|workspaceReadFlag, 0)
	if err != nil {
		return RootProject{}, fmt.Errorf("parse %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	info, err = f.Stat()
	if err != nil {
		return RootProject{}, fmt.Errorf("stat %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return RootProject{}, fmt.Errorf("parse %q: manifest must be a regular file", path)
	}
	if info.Size() > maxManifestSize {
		return RootProject{}, fmt.Errorf("parse %s: manifest exceeds %d byte limit", path, maxManifestSize)
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxManifestSize+1))
	if err != nil {
		return RootProject{}, fmt.Errorf("read %s: %w", path, err)
	}
	if len(raw) > maxManifestSize {
		return RootProject{}, fmt.Errorf("parse %s: manifest exceeds %d byte limit", path, maxManifestSize)
	}
	var m *manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return RootProject{}, fmt.Errorf("decode %s: %w", path, err)
	}
	if m == nil {
		return RootProject{}, fmt.Errorf("parse %q: manifest must be a JSON object", path)
	}
	out := directDependencies(*m)
	var additional *types.Appendix
	if len(include) > 0 {
		additional, err = parseAppendix(raw, m.Dependencies, out, include)
		if err != nil {
			return RootProject{}, err
		}
	}
	lock := WorkspaceInput{Path: filepath.Join(filepath.Dir(path), "package-lock.json")}
	readLockfile(&lock, out)
	return RootProject{Manifest: WorkspaceInput{Path: path, Info: info}, Lockfile: lock, Dependencies: out, Additional: additional}, nil
}

func directDependencies(m manifest) []types.Dependency {
	seen := map[string]struct{}{}
	out := []types.Dependency{}
	out = appendBucket(out, seen, m.Dependencies, types.TagDependencies)
	out = appendBucket(out, seen, m.DevDependencies, types.TagDevDependencies)
	return appendBucket(out, seen, m.OptionalDependencies, types.TagOptionalDependencies)
}

func applyVersions(deps []types.Dependency, versions map[string]string) {
	for i := range deps {
		deps[i].ResolvedVersion = versions[deps[i].Name]
	}
}

// Missing, malformed or unsupported locks cannot prevent a scan. Preserve
// the path and any readable file identity even when no pins are needed.
func readLockfile(lock *WorkspaceInput, deps []types.Dependency) {
	info, err := os.Stat(lock.Path)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	lock.Info = info
	f, err := os.OpenFile(lock.Path, os.O_RDONLY|workspaceReadFlag, 0)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	lock.Info = info
	if len(deps) > 0 {
		applyVersions(deps, lockVersions(f, deps))
	}
}

func lockVersions(f *os.File, deps []types.Dependency) map[string]string {
	versions := make(map[string]string)
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxPackageLockSize {
		return versions
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxPackageLockSize+1))
	if err != nil || len(raw) > maxPackageLockSize {
		return versions
	}
	var format int
	var legacy, packages json.RawMessage
	if err := jsonfields.Object(bytes.NewReader(raw), map[string]any{
		"lockfileVersion": &format,
		"dependencies":    &legacy,
		"packages":        &packages,
	}); err != nil {
		return versions
	}
	var table json.RawMessage
	var prefix string
	switch format {
	case 1:
		table = legacy
	case 2, 3:
		table, prefix = packages, "node_modules/"
	default:
		return versions
	}
	var entries map[string]packageLockEntry
	if json.Unmarshal(table, &entries) != nil {
		return versions
	}
	for _, dep := range deps {
		if entry := entries[prefix+dep.Name]; entry.Version != "" {
			versions[dep.Name] = entry.Version
		}
	}
	return versions
}

func appendBucket(out []types.Dependency, seen map[string]struct{}, bucket map[string]string, tag types.Tag) []types.Dependency {
	names := make([]string, 0, len(bucket))
	for name := range bucket {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, types.Dependency{
			Name:    name,
			Version: bucket[name],
			Tag:     tag,
		})
	}
	return out
}
