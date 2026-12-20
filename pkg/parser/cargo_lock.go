package parser

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

const cratesIO = "registry+https://github.com/rust-lang/crates.io-index"

var (
	exactCrate      = regexp.MustCompile(`^=(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	publicCrateName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	// Limit simultaneous decompression across overlapping MCP calls.
	weightSlots = make(chan struct{}, 2)
)

type lockedCrate struct {
	name, version, source string
	checksum              [sha256.Size]byte
}

// MeasureCargo uses only explicit, exact declarations and local evidence.
// Missing evidence never discards declarations or produces a measured zero.
func MeasureCargo(ctx context.Context, root *os.Root, data *types.CargoInventory) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case weightSlots <- struct{}{}:
		defer func() { <-weightSlots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	// Clear the previous pass before reading any evidence, including on
	// declarations we may not reach if measurement is cancelled.
	for i := range data.Declarations {
		d := &data.Declarations[i]
		d.PinStatus, d.LockedVersion = "unavailable", ""
		d.SizeStatus, d.Size = "unavailable", nil
	}
	data.WeightsRequested = true
	data.LockStatus = "unavailable"
	pins := cargoPins(root, data.Package)
	if pins != nil {
		data.LockStatus = "read"
	}
	var cache *os.Root
	defer func() {
		if cache != nil {
			_ = cache.Close()
		}
	}()
	budget := archiveBudget{compressed: 64 << 20, expanded: 256 << 20}
	measured := make(map[lockedCrate]*types.CargoSize)
	for i := range data.Declarations {
		if err := ctx.Err(); err != nil {
			return err
		}
		decl := &data.Declarations[i]
		pin, ok := pins[decl.Package+" "+strings.TrimPrefix(decl.Requirement, "=")]
		if !ok || decl.SourceKind != "registry" || !publicCrateName.MatchString(decl.Package) ||
			!exactCrate.MatchString(decl.Requirement) || decl.Requirement != "="+pin.version {
			continue
		}
		decl.PinStatus, decl.LockedVersion = "matched", pin.version
		size, seen := measured[pin]
		if !seen {
			if len(measured) == 0 {
				cache = openCrateCache()
			}
			if cache != nil {
				size = budget.measure(ctx, cache, pin)
			}
			measured[pin] = size
		}
		if size != nil {
			decl.SizeStatus, decl.Size = "verified", size
		}
	}
	return ctx.Err()
}

// A lock entry alone does not establish a direct edge. Cargo abbreviates
// dependency strings when the name or name + version is unique.
func cargoPins(root *os.Root, pkg types.CargoPackage) map[string]lockedCrate {
	if pkg.Version == "" {
		return nil
	}
	f, info, err := openWorkspaceFile(root, "Cargo.lock")
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	if info.Size() > maxManifestSize {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxManifestSize+1))
	var lock map[string]any
	if err != nil || len(raw) > maxManifestSize || toml.Unmarshal(raw, &lock) != nil || lock["version"] != int64(4) {
		return nil
	}
	entries, ok := lock["package"].([]any)
	if !ok || len(entries) > 16384 {
		return nil
	}
	var selected map[string]any
	byRef := make(map[string]lockedCrate)
	for _, item := range entries {
		m, _ := item.(map[string]any)
		name, _ := m["name"].(string)
		version, _ := m["version"].(string)
		source, hasSource := m["source"].(string)
		if name == "" || version == "" || strings.ContainsAny(name+version, " \t\r\n") || (m["source"] != nil && (!hasSource || source == "")) {
			return nil
		}
		if name == pkg.Name && version == pkg.Version && !hasSource {
			if selected != nil {
				return nil
			}
			selected = m
		}
		pin := lockedCrate{name: name, version: version, source: source}
		sum, _ := m["checksum"].(string)
		if source == cratesIO && len(sum) == sha256.Size*2 {
			if _, err := hex.Decode(pin.checksum[:], []byte(sum)); err != nil {
				pin.source = ""
			}
		} else {
			pin.source = ""
		}
		for _, key := range []string{name, name + " " + version, name + " " + version + " (" + source + ")"} {
			if _, exists := byRef[key]; exists {
				byRef[key] = lockedCrate{}
			} else {
				byRef[key] = pin
			}
		}
	}
	if selected == nil {
		return nil
	}
	edges, ok := selected["dependencies"].([]any)
	if !ok && selected["dependencies"] != nil {
		return nil
	}
	pins := make(map[string]lockedCrate)
	ambiguous := make(map[string]bool)
	for _, edge := range edges {
		ref, ok := edge.(string)
		if !ok || ref == "" {
			return nil
		}
		name, _, _ := strings.Cut(ref, " ")
		pin := byRef[ref]
		if pin.source != cratesIO || pin.name != name {
			ambiguous[name] = true
			continue
		}
		key := name + " " + pin.version
		if _, seen := pins[key]; seen {
			ambiguous[name] = true
		}
		pins[key] = pin
	}
	for key, pin := range pins {
		if ambiguous[pin.name] {
			delete(pins, key)
		}
	}
	return pins
}

func openCrateCache() *os.Root {
	home := os.Getenv("CARGO_HOME")
	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		home = filepath.Join(user, ".cargo")
	}
	if !filepath.IsAbs(home) || strings.HasPrefix(filepath.ToSlash(home), "//") {
		return nil
	}
	cache, err := os.OpenRoot(home)
	if err != nil {
		return nil
	}
	for _, dir := range []string{"registry", "cache"} {
		next := crateDirectory(cache, dir)
		_ = cache.Close()
		if next == nil {
			return nil
		}
		cache = next
	}
	return cache
}

func crateDirectory(root *os.Root, dir string) *os.Root {
	info, err := root.Lstat(dir)
	if err != nil || !info.IsDir() {
		return nil
	}
	sub, err := root.OpenRoot(dir)
	if err != nil {
		return nil
	}
	actual, err := sub.Stat(".")
	if err != nil || !os.SameFile(actual, info) {
		_ = sub.Close()
		return nil
	}
	return sub
}
