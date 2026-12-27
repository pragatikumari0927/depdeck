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
	"strings"

	"github.com/pragatikumari0927/depdeck/internal/jsonfields"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

// A package may occur in multiple groups, but never twice in one group.
type dependencyGroup map[string]string

func (g *dependencyGroup) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		*g = nil
		return nil
	}
	group := make(dependencyGroup)
	err := jsonfields.Visit(bytes.NewReader(raw), func(name string, dec *json.Decoder) error {
		if _, ok := group[name]; ok {
			return jsonfields.ErrDuplicate
		}
		var v string
		if err := dec.Decode(&v); err != nil {
			return err
		}
		group[name] = v
		return nil
	})
	*g = group
	return err
}

type manifest struct {
	Dependencies         dependencyGroup
	DevDependencies      dependencyGroup
	OptionalDependencies dependencyGroup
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
	return jsonfields.Unique(bytes.NewReader(raw), m.fields())
}

const maxManifestSize = 4 << 20
const maxPackageLockSize = 64 << 20

// Only a non-linked, unambiguous entry can supply a direct pin.
func lockPin(raw json.RawMessage, format int) string {
	var version string
	fields := map[string]any{"version": &version}
	var link json.RawMessage
	if format != 1 {
		fields["link"] = &link
	}
	if jsonfields.Unique(bytes.NewReader(raw), fields) != nil || strings.TrimSpace(version) == "" {
		return ""
	}
	if link != nil && string(link) != "false" {
		return ""
	}
	return version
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
	// Bound the decoder even when the file grows after Stat.
	input := &io.LimitedReader{R: f, N: maxPackageLockSize + 1}
	var format int
	var legacy, packages json.RawMessage
	if err := jsonfields.Unique(input, map[string]any{
		"lockfileVersion": &format,
		"dependencies":    &legacy,
		"packages":        &packages,
	}); err != nil || input.N == 0 {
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
	// Keep state only for direct entries. Scan to the end to catch duplicates.
	wanted := make(map[string]string, len(deps))
	for _, dep := range deps {
		wanted[prefix+dep.Name] = dep.Name
	}
	var entry json.RawMessage
	err = jsonfields.Visit(bytes.NewReader(table), func(key string, dec *json.Decoder) error {
		name, ok := wanted[key]
		if !ok {
			return jsonfields.Skip(dec)
		}
		if _, seen := versions[name]; seen {
			versions[name] = ""
			return jsonfields.Skip(dec)
		}
		if err := dec.Decode(&entry); err != nil {
			return err
		}
		versions[name] = lockPin(entry, format)
		return nil
	})
	if err != nil {
		return nil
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
