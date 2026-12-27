package parser

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/pragatikumari0927/depdeck/internal/jsonfields"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

const maxAppendixEntries = 2000

// ErrInvalidInclude reports an invalid Scan selection.
var ErrInvalidInclude = errors.New("use --include with peer, bundled, or peer,bundled")

// ErrAppendixLimit is safe to report without exposing manifest contents.
var ErrAppendixLimit = errors.New("dependency appendix exceeds 2000 entries")

// Decode only on opt-in. Invalid declarations must never break an ordinary Scan.
func parseAppendix(raw []byte, prod map[string]string, directs []types.Dependency, include []string) (*types.Appendix, error) {
	var peers, meta, bundle, bundled json.RawMessage
	if err := jsonfields.Object(bytes.NewReader(raw), map[string]any{
		"peerDependencies": &peers, "peerDependenciesMeta": &meta,
		"bundleDependencies": &bundle, "bundledDependencies": &bundled,
	}); err != nil {
		return nil, err
	}
	a := &types.Appendix{Entries: []types.Declaration{}, Coverage: map[string]string{}, Warnings: []string{}}
	for _, kind := range include {
		if (kind != "peer" && kind != "bundled") || a.Coverage[kind] != "" {
			return nil, ErrInvalidInclude
		}
		a.Coverage[kind] = "complete"
	}
	// The order is independent of flag order and JSON object key order.
	if a.Coverage["peer"] != "" {
		if err := appendPeers(a, peers, meta); err != nil {
			return nil, err
		}
	}
	if a.Coverage["bundled"] != "" {
		if err := appendBundles(a, prod, directs, bundle, bundled); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func warn(a *types.Appendix, kind, msg string) {
	a.Coverage[kind] = "partial"
	if !slices.Contains(a.Warnings, msg) {
		a.Warnings = append(a.Warnings, msg)
	}
}

func addDeclaration(a *types.Appendix, d types.Declaration) error {
	if len(a.Entries) >= maxAppendixEntries {
		return ErrAppendixLimit
	}
	d.Source = "package.json"
	a.Entries = append(a.Entries, d)
	return nil
}

func appendPeers(a *types.Appendix, raw, meta json.RawMessage) error {
	var peers, flags map[string]json.RawMessage
	badMeta := meta != nil && (json.Unmarshal(meta, &flags) != nil || flags == nil)
	if badMeta {
		warn(a, "peer", "Some peer requirements have invalid optional metadata.")
	}
	if raw == nil {
		return nil
	}
	if json.Unmarshal(raw, &peers) != nil || peers == nil {
		warn(a, "peer", "Expected peerDependencies to map package names to requirements.")
		return nil
	}

	for _, name := range slices.Sorted(maps.Keys(peers)) {
		var version *string
		if !types.ValidPackageName(name) || json.Unmarshal(peers[name], &version) != nil || version == nil || strings.IndexFunc(*version, unicode.IsControl) >= 0 {
			warn(a, "peer", "Skipped invalid peer declarations.")
			continue
		}
		opt := new(bool)
		if badMeta {
			opt = nil
		} else if entry, ok := flags[name]; ok {
			var details map[string]json.RawMessage
			if json.Unmarshal(entry, &details) != nil || details == nil {
				opt = nil
			} else if value, ok := details["optional"]; ok {
				if json.Unmarshal(value, &opt) != nil {
					opt = nil
				}
			}
		}
		if opt == nil {
			warn(a, "peer", "Some peer requirements have invalid optional metadata.")
		}
		if err := addDeclaration(a, types.Declaration{Kind: "peer", Name: name, DeclaredVersion: *version, Optional: opt}); err != nil {
			return err
		}
	}
	return nil
}

func bundleNames(a *types.Appendix, raw json.RawMessage, prod map[string]string) map[string]bool {
	names := map[string]bool{}
	switch string(raw) {
	case "true":
		for name := range prod {
			names[name] = true
		}
	case "false":
	default:
		// The manifest is valid JSON. Stream array elements so large runs of
		// duplicate or invalid names do not allocate a slice for every value.
		dec := json.NewDecoder(bytes.NewReader(raw))
		if token, err := dec.Token(); err != nil || token != json.Delim('[') {
			warn(a, "bundled", "Expected bundled declarations to be an array or a boolean.")
			return nil
		}
		for dec.More() {
			var name string
			if dec.Decode(&name) != nil || !types.ValidPackageName(name) {
				warn(a, "bundled", "Skipped invalid bundled package names.")
				continue
			}
			names[name] = true
			if len(names) > maxAppendixEntries {
				break
			}
		}
	}
	return names
}

func appendBundles(a *types.Appendix, prod map[string]string, directs []types.Dependency, raw, alias json.RawMessage) error {
	if raw == nil {
		raw, alias = alias, nil
	}
	if raw == nil {
		return nil
	}
	names := bundleNames(a, raw, prod)
	if len(names) > maxAppendixEntries {
		return ErrAppendixLimit
	}
	if alias != nil {
		other := bundleNames(a, alias, prod)
		if len(other) > maxAppendixEntries {
			return ErrAppendixLimit
		}
		if !maps.Equal(names, other) {
			warn(a, "bundled", "Conflicting bundleDependencies and bundledDependencies. No bundled names shown.")
			return nil
		}
	}
	versions := make(map[string]string)
	for _, dep := range directs {
		if names[dep.Name] {
			versions[dep.Name] = dep.Version
		}
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if !types.ValidPackageName(name) {
			warn(a, "bundled", "Skipped invalid bundled package names.")
			continue
		}
		version, ok := versions[name]
		if !ok || strings.IndexFunc(version, unicode.IsControl) >= 0 {
			warn(a, "bundled", "Some bundled names have no usable direct declaration.")
			version = ""
		}
		if err := addDeclaration(a, types.Declaration{Kind: "bundled", Name: name, DeclaredVersion: version}); err != nil {
			return err
		}
	}
	return nil
}
