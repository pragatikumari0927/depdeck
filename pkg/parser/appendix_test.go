package parser

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pragatikumari0927/depdeck/pkg/types"
)

func appendixFixture(t *testing.T, raw string, include ...string) *types.Appendix {
	t.Helper()
	path := filepath.Join(t.TempDir(), "package.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	deck, err := ParseRootWithAppendix(path, include)
	if err != nil {
		t.Fatal(err)
	}
	return deck.Additional
}

func TestBundleDeclarations(t *testing.T) {
	const roster = `{"dependencies":{"a":"^1","z":"*"},"devDependencies":{"a":"2","dev":"^3"},"optionalDependencies":{"opt":"4"},"peerDependencies":{"host":"*"},`
	for _, tc := range []struct {
		name, fields, want string
		partial            bool
	}{
		{"true", `"bundleDependencies":true`, "a=^1,z=*", false},
		{"alias true", `"bundledDependencies":true`, "a=^1,z=*", false},
		{"false", `"bundleDependencies":false`, "", false},
		{"alias false", `"bundledDependencies":false`, "", false},
		{"equivalent", `"bundleDependencies":["z","a","a"],"bundledDependencies":true`, "a=^1,z=*", false},
		{"conflict", `"bundleDependencies":true,"bundledDependencies":["dev"]`, "", true},
		{"bad field", `"bundledDependencies":{}`, "", true},
		{"invalid entries", `"bundleDependencies":[null,7,"../host","opt","dev","a"]`, "a=^1,dev=^3,opt=4", true},
		{"unmatched", `"bundledDependencies":["host"]`, "host=", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := appendixFixture(t, roster+tc.fields+"}", "bundled")
			var names []string
			for _, row := range got.Entries {
				if row.Kind != "bundled" || row.Optional != nil || row.Source != "package.json" {
					t.Fatalf("wrong role: %+v", row)
				}
				names = append(names, row.Name+"="+row.DeclaredVersion)
			}
			if strings.Join(names, ",") != tc.want || len(got.Coverage) != 1 || (got.Coverage["bundled"] == "partial") != tc.partial || (len(got.Warnings) > 0) != tc.partial {
				t.Fatalf("unexpected declarations: %+v", got)
			}
		})
	}
}

func TestPeerMetadata(t *testing.T) {
	const raw = `{"peerDependencies":{"bad":null,"flag":"2","ok":"*","@scope/pkg":"^3","broken":42},
 "peerDependenciesMeta":{"flag":{"optional":"false"},"ok":{"optional":false},"@scope/pkg":{"optional":true},"orphan":{"optional":true}},
 "bundleDependencies":42}`
	if got := appendixFixture(t, raw); got != nil {
		t.Fatalf("default leaked appendix: %+v", got)
	}
	got := appendixFixture(t, raw, "peer")
	want := []types.Declaration{
		{Kind: "peer", Name: "@scope/pkg", DeclaredVersion: "^3", Optional: new(true), Source: "package.json"},
		{Kind: "peer", Name: "flag", DeclaredVersion: "2", Source: "package.json"},
		{Kind: "peer", Name: "ok", DeclaredVersion: "*", Optional: new(false), Source: "package.json"},
	}
	if !reflect.DeepEqual(got.Entries, want) || got.Coverage["peer"] != "partial" || len(got.Coverage) != 1 || len(got.Warnings) != 2 {
		t.Fatalf("unexpected peers: %+v", got)
	}
	for _, bad := range []string{`{"peerDependencies":null}`, `{"peerDependencies":[] }`, `{"peerDependencies":{"a":"1"},"peerDependenciesMeta":false}`} {
		if a := appendixFixture(t, bad, "peer"); a.Coverage["peer"] != "partial" {
			t.Fatalf("accepted %s", bad)
		}
	}
	empty := appendixFixture(t, `{}`, "peer", "bundled")
	if empty.Entries == nil || empty.Warnings == nil || len(empty.Entries)+len(empty.Warnings) > 0 || empty.Coverage["peer"] != "complete" || empty.Coverage["bundled"] != "complete" {
		t.Fatalf("empty: %+v", empty)
	}
}

func TestAppendixLimit(t *testing.T) {
	names := make([]string, 2000)
	for i := range names {
		names[i] = fmt.Sprintf("pkg-%d", i)
	}
	raw, err := json.Marshal(map[string]any{"bundleDependencies": names, "peerDependencies": map[string]string{"pkg-0": "*"}})
	if err != nil {
		t.Fatal(err)
	}
	if a := appendixFixture(t, string(raw), "bundled"); len(a.Entries) != 2000 {
		t.Fatal("boundary rejected")
	}
	if _, err := parseAppendix(raw, nil, nil, []string{"peer", "bundled"}); err == nil {
		t.Fatal("accepted 2001 combined rows")
	}
}

func TestAppendixExactKeys(t *testing.T) {
	const valid = `"dependencies":{"host":"1"},"peerDependencie\u0073":{"host":"^1"},"peerDependenciesMeta":{"host":{"optional":true,"Optional":false}},"bundledDependencies":["host"]`
	for _, fields := range []string{
		valid + `,"PeerDependencies":{"extra":"2"}`,
		valid + `,"PeerDependenciesMeta":{"host":{"optional":false}}`,
		valid + `,"BundledDependencies":false`,
		`"BundleDependencies":false,` + valid,
	} {
		got := appendixFixture(t, "{"+fields+"}", "bundled", "peer")
		want := []types.Declaration{
			{Kind: "peer", Name: "host", DeclaredVersion: "^1", Optional: new(true), Source: "package.json"},
			{Kind: "bundled", Name: "host", DeclaredVersion: "1", Source: "package.json"},
		}
		if !reflect.DeepEqual(got.Entries, want) || len(got.Warnings) != 0 {
			t.Errorf("unexpected appendix for %s: %+v", fields, got)
		}
	}
}

func TestMalformedPeerMetadataOnly(t *testing.T) {
	for _, raw := range []string{`{"peerDependenciesMeta":[]}`, `{"peerDependencies":{},"peerDependenciesMeta":null}`} {
		got := appendixFixture(t, raw, "peer")
		if len(got.Entries) != 0 || got.Coverage["peer"] != "partial" || len(got.Warnings) != 1 {
			t.Errorf("missing warning for malformed metadata: %+v", got)
		}
	}
}
