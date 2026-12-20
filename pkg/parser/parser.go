// Package parser reads direct dependencies from one package.json manifest.
package parser

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/pragatikumari0927/depdeck/pkg/types"
)

type manifest struct {
	Dependencies         map[string]string `json:"dependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
}

const maxManifestSize = 4 << 20
const maxPackageLockSize = 64 << 20

type packageLockHeader struct {
	LockfileVersion int             `json:"lockfileVersion"`
	Packages        json.RawMessage `json:"packages"`
	Dependencies    json.RawMessage `json:"dependencies"`
}

type packageLockEntry struct {
	Version string `json:"version"`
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
}

// ParseRoot reads a single manifest and its optional adjacent lockfile.
func ParseRoot(path string) (RootProject, error) {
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
	lock := WorkspaceInput{Path: filepath.Join(filepath.Dir(path), "package-lock.json")}
	readLockfile(&lock, out)
	return RootProject{Manifest: WorkspaceInput{Path: path, Info: info}, Lockfile: lock, Dependencies: out}, nil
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
	var header packageLockHeader
	if err := json.Unmarshal(raw, &header); err != nil {
		return versions
	}
	switch header.LockfileVersion {
	case 1:
		var entries map[string]packageLockEntry
		if len(header.Dependencies) == 0 || json.Unmarshal(header.Dependencies, &entries) != nil {
			return versions
		}
		for _, dep := range deps {
			if entry, ok := entries[dep.Name]; ok && entry.Version != "" {
				versions[dep.Name] = entry.Version
			}
		}
	case 2, 3:
		var entries map[string]packageLockEntry
		if len(header.Packages) == 0 || json.Unmarshal(header.Packages, &entries) != nil {
			return versions
		}
		for _, dep := range deps {
			key := "node_modules/" + dep.Name
			if entry, ok := entries[key]; ok && entry.Version != "" {
				versions[dep.Name] = entry.Version
			}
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
