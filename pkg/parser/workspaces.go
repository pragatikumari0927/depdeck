package parser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pragatikumari0927/depdeck/internal/jsonfields"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

const (
	maxWorkspacePatterns      = 32
	maxWorkspacePathBytes     = 512
	maxWorkspaceDepth         = 8
	maxWorkspaceEntries       = 4096
	maxWorkspaceMembers       = 32
	maxWorkspaceManifestBytes = 8 << 20
	maxWorkspaceCards         = 256
)

// WorkspaceRoster contains the direct dependencies of one selected manifest.
type WorkspaceRoster struct {
	Path         string
	Name         string
	Dependencies []types.Dependency
}

// WorkspaceInput identifies an input to protect from CLI output replacement.
type WorkspaceInput struct {
	Path string
	Info os.FileInfo
}

// WorkspaceProject is the validated input for a single workspace scan.
type WorkspaceProject struct {
	Root    string
	Rosters []WorkspaceRoster
	Inputs  []WorkspaceInput
}

type workspaceManifest struct {
	manifest
	Name       json.RawMessage
	Workspaces json.RawMessage
}

func (m *workspaceManifest) UnmarshalJSON(raw []byte) error {
	fields := m.fields()
	fields["name"] = &m.Name
	fields["workspaces"] = &m.Workspaces
	return jsonfields.Unique(bytes.NewReader(raw), fields)
}

type workspaceDiscovery struct {
	project       WorkspaceProject
	members       map[string]WorkspaceRoster
	memberNames   map[string]string
	directories   []os.FileInfo
	entries       int
	manifestBytes int
	cards         int
}

// ParseWorkspace reads a root and its explicitly selected members with bounded,
// root-confined reads. It never reads member lockfiles or recurses into a
// member's own workspace declaration.
func ParseWorkspace(ctx context.Context, rootDir string) (WorkspaceProject, error) {
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return WorkspaceProject{}, err
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(".")
	if err != nil {
		return WorkspaceProject{}, err
	}
	discovery := workspaceDiscovery{
		project:     WorkspaceProject{Root: rootDir},
		members:     make(map[string]WorkspaceRoster),
		memberNames: make(map[string]string),
		directories: []os.FileInfo{info},
	}
	rootRoster, declared, err := discovery.readRoster(ctx, root, ".")
	if err != nil {
		return WorkspaceProject{}, fmt.Errorf("read workspace root manifest: %w", err)
	}
	patterns, err := workspacePatterns(declared)
	if err != nil {
		return WorkspaceProject{}, err
	}
	for _, pattern := range patterns {
		if err := discovery.walk(ctx, root, ".", pattern, slices.Contains(pattern, "*")); err != nil {
			return WorkspaceProject{}, fmt.Errorf("workspace pattern %q: %w", strings.Join(pattern, "/"), err)
		}
	}
	lockPath := filepath.Join(rootDir, "package-lock.json")
	lockInput := WorkspaceInput{Path: lockPath}
	// Protect the original file even if only members have dependencies.
	if lock, info, err := openWorkspaceFile(root, "package-lock.json"); err == nil {
		lockInput.Info = info
		if len(rootRoster.Dependencies) != 0 {
			applyVersions(rootRoster.Dependencies, lockVersions(lock, rootRoster.Dependencies))
		}
		_ = lock.Close()
	}
	discovery.project.Inputs = append(discovery.project.Inputs, lockInput)
	ordered := make([]string, 0, len(discovery.members))
	for member := range discovery.members {
		ordered = append(ordered, member)
	}
	sort.Strings(ordered)
	discovery.project.Rosters = append(discovery.project.Rosters, rootRoster)
	for _, member := range ordered {
		discovery.project.Rosters = append(discovery.project.Rosters, discovery.members[member])
	}
	return discovery.project, ctx.Err()
}

func workspacePatterns(raw json.RawMessage) ([][]string, error) {
	if raw == nil {
		return nil, nil
	}
	var list []*string
	if err := json.Unmarshal(raw, &list); err != nil || list == nil {
		return nil, errors.New("workspaces must be an array of strings")
	}
	if len(list) > maxWorkspacePatterns {
		return nil, fmt.Errorf("too many workspace patterns (maximum %d)", maxWorkspacePatterns)
	}
	patterns := make([][]string, 0, len(list))
	for _, pattern := range list {
		if pattern == nil {
			return nil, errors.New("workspaces must contain only strings")
		}
		segments, err := workspacePattern(*pattern)
		if err != nil {
			return nil, err
		}
		patterns = append(patterns, segments)
	}
	return patterns, nil
}

func workspacePattern(raw string) ([]string, error) {
	if len(raw) > maxWorkspacePathBytes {
		return nil, fmt.Errorf("workspace pattern exceeds %d bytes", maxWorkspacePathBytes)
	}
	pattern := strings.TrimSuffix(strings.TrimPrefix(raw, "./"), "/")
	segments := strings.Split(pattern, "/")
	if len(segments) > maxWorkspaceDepth || strings.HasPrefix(pattern, "!") {
		return nil, fmt.Errorf("invalid workspace pattern %q", raw)
	}
	wildcards := 0
	for _, segment := range segments {
		if segment == "*" {
			wildcards++
			continue
		}
		if !validWorkspaceSegment(segment) || excludedWorkspaceSegment(segment) {
			return nil, fmt.Errorf("invalid workspace pattern %q", raw)
		}
	}
	if wildcards > 1 {
		return nil, fmt.Errorf("workspace pattern %q has more than one wildcard", raw)
	}
	return segments, nil
}

func validWorkspaceSegment(segment string) bool {
	if !filepath.IsLocal(segment) || segment == "." || segment == ".." ||
		strings.ContainsAny(segment, "/\\*?[]{}") || strings.IndexFunc(segment, unicode.IsControl) >= 0 {
		return false
	}
	// Reject drive-qualified names consistently and Win32's filename aliases.
	if len(segment) >= 2 && segment[1] == ':' {
		return false
	}
	if runtime.GOOS == "windows" && (strings.ContainsAny(segment, `<>:"|`) ||
		strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " ")) {
		return false
	}
	return !strings.Contains(segment, "@(") && !strings.Contains(segment, "+(") && !strings.Contains(segment, "!(")
}

func excludedWorkspaceSegment(segment string) bool {
	switch strings.ToLower(segment) {
	case "node_modules", ".git", ".hg", ".svn":
		return true
	default:
		return false
	}
}

func (d *workspaceDiscovery) walk(ctx context.Context, dir *os.Root, prefix string, segments []string, glob bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(segments) == 0 {
		return d.addMember(ctx, dir, prefix, glob)
	}
	f, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	wild := segments[0] == "*"
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := f.ReadDir(min(64, maxWorkspaceEntries-d.entries+1))
		d.entries += len(entries)
		if d.entries > maxWorkspaceEntries {
			return fmt.Errorf("workspace discovery exceeds %d directory entries", maxWorkspaceEntries)
		}
		for _, entry := range entries {
			name := entry.Name()
			if wild {
				if strings.HasPrefix(name, ".") || excludedWorkspaceSegment(name) {
					continue
				}
				if entry.Type().IsRegular() {
					continue
				}
			} else if name != segments[0] {
				continue
			}
			member := path.Join(prefix, name)
			if len(member) > maxWorkspacePathBytes {
				return fmt.Errorf("workspace member path exceeds %d bytes", maxWorkspacePathBytes)
			}
			if err := d.descend(ctx, dir, name, member, segments[1:], glob); err != nil {
				return err
			}
			if !wild {
				return nil
			}
		}
		if errors.Is(err, io.EOF) {
			if !glob {
				return fmt.Errorf("workspace directory %q does not exist with that spelling", path.Join(prefix, segments[0]))
			}
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (d *workspaceDiscovery) descend(ctx context.Context, dir *os.Root, name, member string, segments []string, glob bool) error {
	before, err := dir.Lstat(name)
	if err != nil {
		return err
	}
	if before.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return fmt.Errorf("workspace path %q is a link or junction", member)
	}
	if !before.IsDir() && glob {
		return nil
	}
	if !before.IsDir() {
		return fmt.Errorf("workspace path %q must be a directory", member)
	}
	// The on-disk name did not come from the pattern when a wildcard matched.
	if !filepath.IsLocal(name) || !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return fmt.Errorf("invalid workspace directory name %q", name)
	}
	child, err := dir.OpenRoot(name)
	if err != nil {
		return err
	}
	defer func() { _ = child.Close() }()
	opened, err := child.Stat(".")
	if err != nil {
		return err
	}
	if err := verifyWorkspaceEntry(dir, name, before, opened); err != nil {
		return err
	}
	return d.walk(ctx, child, member, segments, glob)
}

func (d *workspaceDiscovery) addMember(ctx context.Context, dir *os.Root, member string, glob bool) error {
	if _, ok := d.members[member]; ok {
		return nil
	}
	info, err := dir.Stat(".")
	if err != nil {
		return err
	}
	for _, other := range d.directories {
		if os.SameFile(info, other) {
			return fmt.Errorf("workspace directory %q is an alias of another section", member)
		}
	}
	roster, _, err := d.readRoster(ctx, dir, member)
	if err != nil {
		if glob && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read workspace member %q: %w", member, err)
	}
	if len(d.members) >= maxWorkspaceMembers {
		return fmt.Errorf("too many workspace members (maximum %d)", maxWorkspaceMembers)
	}
	if roster.Name != "" {
		if old, ok := d.memberNames[roster.Name]; ok {
			return fmt.Errorf("workspace member name %q is shared by %q and %q", roster.Name, old, member)
		}
		d.memberNames[roster.Name] = member
	}
	d.directories = append(d.directories, info)
	d.members[member] = roster
	return nil
}

func (d *workspaceDiscovery) readRoster(ctx context.Context, dir *os.Root, rel string) (WorkspaceRoster, json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return WorkspaceRoster{}, nil, err
	}
	f, info, err := openWorkspaceFile(dir, "package.json")
	if err != nil {
		return WorkspaceRoster{}, nil, err
	}
	defer func() { _ = f.Close() }()
	limit := min(maxManifestSize, maxWorkspaceManifestBytes-d.manifestBytes)
	raw, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return WorkspaceRoster{}, nil, err
	}
	if len(raw) > maxManifestSize {
		return WorkspaceRoster{}, nil, fmt.Errorf("manifest exceeds %d bytes", maxManifestSize)
	}
	d.manifestBytes += len(raw)
	if d.manifestBytes > maxWorkspaceManifestBytes {
		return WorkspaceRoster{}, nil, fmt.Errorf("workspace manifests exceed %d combined bytes", maxWorkspaceManifestBytes)
	}
	var parsed *workspaceManifest
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return WorkspaceRoster{}, nil, err
	}
	if parsed == nil {
		return WorkspaceRoster{}, nil, errors.New("manifest must be a JSON object")
	}
	roster := WorkspaceRoster{Path: rel, Dependencies: directDependencies(parsed.manifest)}
	if parsed.Name != nil {
		var name *string
		if err := json.Unmarshal(parsed.Name, &name); err != nil || name == nil {
			return WorkspaceRoster{}, nil, errors.New("manifest name must be a string")
		}
		roster.Name = *name
	}
	d.cards += len(roster.Dependencies)
	if d.cards > maxWorkspaceCards {
		return WorkspaceRoster{}, nil, fmt.Errorf("workspace Deck exceeds %d Cards", maxWorkspaceCards)
	}
	d.project.Inputs = append(d.project.Inputs, WorkspaceInput{
		Path: filepath.Join(d.project.Root, filepath.FromSlash(rel), "package.json"),
		Info: info,
	})
	return roster, parsed.Workspaces, nil
}

func openWorkspaceFile(root *os.Root, name string) (*os.File, os.FileInfo, error) {
	before, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%q must be a regular file without links", name)
	}
	f, err := root.OpenFile(name, os.O_RDONLY|workspaceReadFlag, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("workspace file %q changed or could not be opened: %v", name, err)
	}
	opened, err := f.Stat()
	if err == nil {
		err = verifyWorkspaceEntry(root, name, before, opened)
	}
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, opened, nil
}

// Root confines the open. Check the entry's identity and type before using
// the resulting handle, since Root permits symlinks that stay within it.
func verifyWorkspaceEntry(root *os.Root, name string, before, opened os.FileInfo) error {
	current, err := root.Lstat(name)
	if err != nil || before.Mode().Type() != opened.Mode().Type() ||
		before.Mode().Type() != current.Mode().Type() ||
		!os.SameFile(before, opened) || !os.SameFile(opened, current) {
		return fmt.Errorf("workspace entry %q changed during discovery", name)
	}
	return nil
}
