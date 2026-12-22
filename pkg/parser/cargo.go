package parser

import (
	"context"
	"errors"
	"io"
	"os"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

const maxCargoDeclarations = 256

var errCargo = errors.New("invalid Cargo.toml: check the package and dependency declarations")

// ReadCargo reads only Cargo.toml through the same confined, regular-file
// checks as workspace manifests. Keep its identity for CLI output validation.
func ReadCargo(ctx context.Context, root *os.Root) (types.CargoInventory, os.FileInfo, error) {
	var empty types.CargoInventory
	if err := ctx.Err(); err != nil {
		return empty, nil, err
	}
	f, info, err := openWorkspaceFile(root, "Cargo.toml")
	if err != nil {
		return empty, nil, errors.New("use a readable, regular Cargo.toml file")
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxManifestSize+1))
	if err != nil {
		return empty, nil, errors.New("could not read Cargo.toml")
	}
	if len(raw) > maxManifestSize {
		return empty, nil, errors.New("input Cargo.toml exceeds 4 MiB")
	}
	if err := ctx.Err(); err != nil {
		return empty, nil, err
	}
	data, err := parseCargo(raw)
	if err != nil {
		return empty, nil, err
	}
	return data, info, ctx.Err()
}

// Use exact TOML keys. Decoding into structs would match keys ignoring case.
func parseCargo(raw []byte) (types.CargoInventory, error) {
	var doc map[string]any
	var empty types.CargoInventory
	if !utf8.Valid(raw) || toml.Unmarshal(raw, &doc) != nil {
		return empty, errCargo
	}
	pkg, ok := doc["package"].(map[string]any)
	if !ok {
		return empty, errors.New("select a Cargo.toml with a [package] table instead of a virtual workspace")
	}
	name, ok := cargoNameOrVersion(pkg["name"])
	if !ok {
		return empty, errCargo
	}
	data := types.CargoInventory{Ecosystem: "cargo", Package: types.CargoPackage{Name: name}, LockStatus: "not_read", Declarations: []types.CargoDeclaration{}}
	if v, exists := pkg["version"]; exists {
		inherited, _ := v.(map[string]any)
		if inherited["workspace"] != true || len(inherited) != 1 {
			data.Package.Version, ok = cargoNameOrVersion(v)
			if !ok {
				return empty, errCargo
			}
		}
	}
	// Omitted edition means 2015. Never guess an inherited edition.
	edition := pkg["edition"]
	legacy := edition == nil || edition == "2015" || edition == "2018" || edition == "2021"
	if err := addCargoTables(&data, doc, "", legacy); err != nil {
		return empty, err
	}
	if table, exists := doc["target"]; exists {
		targets, ok := table.(map[string]any)
		if !ok {
			return empty, errCargo
		}
		for selector, value := range targets {
			sections, ok := value.(map[string]any)
			if _, valid := cargoText(selector); !valid || !ok {
				return empty, errCargo
			}
			if err := addCargoTables(&data, sections, selector, legacy); err != nil {
				return empty, err
			}
		}
	}
	roles := map[string]int{"normal": 0, "dev": 1, "build": 2}
	sort.Slice(data.Declarations, func(i, j int) bool {
		a, b := data.Declarations[i], data.Declarations[j]
		if a.Role != b.Role {
			return roles[a.Role] < roles[b.Role]
		}
		if a.Target != b.Target {
			return a.Target < b.Target
		}
		return a.Name < b.Name
	})
	return data, nil
}

// Bound projected text as selectors may be repeated on every Card.
func cargoText(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && len(s) <= 1024 && strings.TrimSpace(s) != "" && strings.IndexFunc(s, unicode.IsControl) < 0
}

// Names and versions are copied verbatim into reports. Reject path, URL
// and userinfo separators after TOML decoding, including in quoted keys.
func cargoNameOrVersion(v any) (string, bool) {
	s, ok := cargoText(v)
	return s, ok && !strings.ContainsAny(s, ":/\\@")
}

func addCargoTables(data *types.CargoInventory, sections map[string]any, target string, legacy bool) error {
	for _, section := range []struct{ key, oldKey, role string }{
		{"dependencies", "", "normal"},
		{"dev-dependencies", "dev_dependencies", "dev"},
		{"build-dependencies", "build_dependencies", "build"},
	} {
		value, exists := sections[section.key]
		if old, found := sections[section.oldKey]; section.oldKey != "" && found {
			if !legacy {
				return errors.New("use dev-dependencies and build-dependencies for newer or inherited Cargo editions")
			}
			// Before 2024 Cargo prefers the hyphenated table in this scope.
			if !exists {
				value, exists = old, true
			}
		}
		if !exists {
			continue
		}
		entries, ok := value.(map[string]any)
		if !ok {
			return errCargo
		}
		if len(entries) > maxCargoDeclarations-len(data.Declarations) {
			return errors.New("input Cargo.toml exceeds 256 direct declarations")
		}
		for name, v := range entries {
			d, err := cargoDeclaration(name, v)
			if err != nil {
				return err
			}
			d.Role, d.Target = section.role, target
			data.Declarations = append(data.Declarations, d)
		}
	}
	return nil
}

func cargoDeclaration(name string, value any) (types.CargoDeclaration, error) {
	d := types.CargoDeclaration{Name: name, Package: name, SourceKind: "registry", PinStatus: "not_assessed", SizeStatus: "not_requested"}
	if _, ok := cargoNameOrVersion(name); !ok {
		return d, errCargo
	}
	if s, ok := value.(string); ok {
		value = map[string]any{"version": s}
	}
	table, ok := value.(map[string]any)
	if !ok {
		return d, errCargo
	}
	if raw, exists := table["features"]; exists {
		features, ok := raw.([]any)
		if !ok {
			return d, errCargo
		}
		for _, v := range features {
			if _, ok := v.(string); !ok {
				return d, errCargo
			}
		}
	}
	if v, exists := table["default-features"]; exists {
		if _, ok := v.(bool); !ok {
			return d, errCargo
		}
	}
	// Discard source locations immediately. Never dereference or report them.
	for _, key := range []string{"workspace", "path", "git", "registry", "registry-index"} {
		v, exists := table[key]
		if !exists {
			continue
		}
		if d.SourceKind != "registry" {
			return d, errCargo
		}
		if key == "workspace" {
			if v != true || table["version"] != nil || table["package"] != nil {
				return d, errCargo
			}
		} else if _, valid := cargoText(v); !valid {
			return d, errCargo
		}
		d.SourceKind = key
		// Packaged manifests may specify the index instead of a registry name.
		if key == "registry" || key == "registry-index" {
			d.SourceKind = "alternate_registry"
		}
	}
	// One optional Git selector. Never copy it into the inventory.
	hasSelector := false
	for _, key := range []string{"branch", "tag", "rev"} {
		if v, exists := table[key]; exists {
			if _, ok := v.(string); !ok || d.SourceKind != "git" || hasSelector {
				return d, errCargo
			}
			hasSelector = true
		}
	}
	if v, exists := table["package"]; exists {
		d.Package, ok = cargoNameOrVersion(v)
		if !ok {
			return d, errCargo
		}
	}
	if v, exists := table["version"]; exists {
		d.Requirement, ok = cargoNameOrVersion(v)
		if !ok {
			return d, errCargo
		}
	} else if d.SourceKind == "registry" || d.SourceKind == "alternate_registry" {
		return d, errCargo
	}
	if v, exists := table["optional"]; exists {
		optional, ok := v.(bool)
		if !ok {
			return d, errCargo
		}
		d.Optional = &optional
	} else if d.SourceKind != "workspace" {
		d.Optional = new(bool)
	}
	return d, nil
}
