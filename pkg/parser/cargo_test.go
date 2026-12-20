package parser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const cargoHeader = "[package]\nname='demo'\n"

func TestCargoDeclarations(t *testing.T) {
	raw := cargoHeader + `
[dependencies]
z='1.0.0'
gitlib={git="https://private.invalid/secret",version="0.2"}
alt={registry="internal",version="1"}
inherit.workspace=true
[dependencies.local]
path="../secret"
[target.'cfg(unix)'.dependencies]
z="=1.2.0"
[dev-dependencies]
z={version="2",package="renamed",optional=true}
[build-dependencies]
a="*"
`
	data, err := parseCargo([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range data.Declarations {
		got = append(got, strings.Join([]string{d.Role, d.Target, d.Name, d.Package, d.SourceKind, d.Requirement}, "/"))
	}
	want := []string{
		"normal//alt/alt/alternate_registry/1",
		"normal//gitlib/gitlib/git/0.2",
		"normal//inherit/inherit/workspace/",
		"normal//local/local/path/",
		"normal//z/z/registry/1.0.0",
		"normal/cfg(unix)/z/z/registry/=1.2.0",
		"dev//z/renamed/registry/2",
		"build//a/a/registry/*",
	}
	if !reflect.DeepEqual(got, want) || data.Declarations[2].Optional != nil || !*data.Declarations[6].Optional {
		t.Fatalf("%+v", data)
	}
}

func TestCargoInvalid(t *testing.T) {
	for _, raw := range []string{
		"[workspace]\nmembers=[]",
		cargoHeader + "name='other'",
		cargoHeader + "[dependencies",
		cargoHeader + "[dependencies]\na='1'\na='2'",
		cargoHeader + "[dependencies]\na=1",
		cargoHeader + "[dependencies]\na={}",
		cargoHeader + "[dependencies]\na={version='1',optional='yes'}",
		cargoHeader + "[dependencies]\na={git='x',path='y'}",
		cargoHeader + "[dependencies]\na={version='1',registry-index=1}",
		cargoHeader + "[dependencies]\na={version='1',registry-index=''}",
		cargoHeader + "[dependencies]\na={version='1',registry-index='x',registry='other'}",
		cargoHeader + "[dependencies]\na={version='1',registry-index='x',git='y'}",
		cargoHeader + "[target.x]\ndependencies=42",
		cargoHeader + "[dependencies]\na={version='1',features=[42]}",
		cargoHeader + "[dependencies]\na={version='1',default-features=123}",
		cargoHeader + "bad=" + strings.Repeat("[", 12000) + strings.Repeat("]", 12000),
	} {
		if _, err := parseCargo([]byte(raw)); err == nil {
			t.Errorf("accepted %.80s", raw)
		}
	}
}

func TestCargoBounds(t *testing.T) {
	var s strings.Builder
	s.WriteString(cargoHeader + "[dependencies]\n")
	for i := 0; i < 257; i++ {
		if i == 256 {
			if d, err := parseCargo([]byte(s.String())); err != nil || len(d.Declarations) != 256 {
				t.Fatalf("at limit: %v", err)
			}
		}
		s.WriteString("pkg" + strings.Repeat("x", i) + "='1'\n")
	}
	if _, err := parseCargo([]byte(s.String())); err == nil {
		t.Fatal("accepted 257")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "Cargo.toml")
	raw := cargoHeader + "#" + strings.Repeat("x", maxManifestSize-len(cargoHeader)-1)
	for _, extra := range []string{"", "x"} {
		if err := os.WriteFile(path, []byte(raw+extra), 0600); err != nil {
			t.Fatal(err)
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		d, _, err := ReadCargo(t.Context(), root)
		_ = root.Close()
		if extra == "" && (err != nil || d.Declarations == nil || len(d.Declarations) != 0) || extra != "" && err == nil {
			t.Fatalf("extra %q: %v", extra, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := ReadCargo(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

func FuzzCargoManifest(f *testing.F) {
	f.Add([]byte(cargoHeader + "[dependencies]\na='1'"))
	f.Add([]byte(cargoHeader + "[target.'cfg(unix)'.build-dependencies]\na={path='.'}"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 65536 {
			return
		}
		d, err := parseCargo(raw)
		if err == nil {
			again, e := parseCargo(raw)
			if e != nil || len(d.Declarations) > 256 || !reflect.DeepEqual(d, again) {
				t.Fatal("unstable inventory")
			}
		}
	})
}

func TestCargoDependencyTableSpellings(t *testing.T) {
	const legacy = "[dev_dependencies]\na='1'\n[target.'cfg(windows)'.build_dependencies]\nb='2'\n"
	for _, edition := range []string{"", "edition='2015'\n", "edition='2018'\n", "edition='2021'\n"} {
		data, err := parseCargo([]byte(cargoHeader + edition + legacy))
		if err != nil || len(data.Declarations) != 2 {
			t.Errorf("%q: %v, %v", edition, data, err)
			continue
		}
		dev, build := data.Declarations[0], data.Declarations[1]
		if dev.Name != "a" || dev.Role != "dev" || dev.Target != "" ||
			build.Name != "b" || build.Role != "build" || build.Target != "cfg(windows)" {
			t.Fatalf("%q: %+v", edition, data)
		}
	}
	// Cargo uses the hyphenated table when both spellings occur in one scope.
	data, err := parseCargo([]byte(cargoHeader + "edition='2021'\n" + legacy + "[dev-dependencies]\nc='3'\n"))
	if err != nil || len(data.Declarations) != 2 || data.Declarations[0].Name != "c" {
		t.Fatalf("mixed spellings: %+v, %v", data, err)
	}
	for _, body := range []string{
		"edition='2024'\n[dev_dependencies]\na='1'",
		"edition='2024'\n[target.'cfg(unix)'.build_dependencies]\na='1'",
		"edition.workspace=true\n[build_dependencies]\na='1'",
	} {
		if _, err := parseCargo([]byte(cargoHeader + body)); err == nil {
			t.Errorf("accepted unsupported legacy table in %q", body)
		}
	}
}

func TestCargoGitSelectors(t *testing.T) {
	const git = "git='https://example.invalid/repo',"
	for _, selector := range []string{"branch='feature/new'", "tag='v1'", "rev='abcd'"} {
		d, err := parseCargo([]byte(cargoHeader + "[dependencies]\na={" + git + selector + "}"))
		if err != nil || len(d.Declarations) != 1 || d.Declarations[0].SourceKind != "git" {
			t.Errorf("%s: %+v, %v", selector, d, err)
		}
	}
	for _, fields := range []string{
		git + "branch=17", git + "tag=false", git + "rev=[]",
		git + "tag='a',branch='b'", git + "rev='a',branch='b'", git + "rev='a',tag='b'",
		"version='1',tag='v1'", "path='.',rev='a'", "workspace=true,branch='b'",
	} {
		if _, err := parseCargo([]byte(cargoHeader + "[dependencies]\na={" + fields + "}")); err == nil {
			t.Errorf("accepted %s", fields)
		}
	}
}

func TestCargoVersionLocations(t *testing.T) {
	for _, body := range []string{
		"version='file:private'",
		"[dependencies]\na='https://private.invalid/pkg'",
		"[dependencies]\na={path='.',version='../private'}",
		"[dependencies]\na={version='C:\\private\\local'}",
		"[dependencies]\na={version='git@private.invalid:pkg'}",
	} {
		if _, err := parseCargo([]byte(cargoHeader + body)); err == nil || strings.Contains(err.Error(), "private") {
			t.Errorf("location accepted or disclosed: %v", err)
		}
	}
	for _, requirement := range []string{">= 1.0, < 2", "1.*", "=1.0.0-rc.1+build.2", "~1.2", "^0.8"} {
		d, err := parseCargo([]byte(cargoHeader + "[dependencies]\na='" + requirement + "'"))
		if err != nil || len(d.Declarations) != 1 || d.Declarations[0].Requirement != requirement {
			t.Errorf("changed %q: %+v, %v", requirement, d, err)
		}
	}
}

func TestCargoIdentityLocations(t *testing.T) {
	for _, manifest := range []string{
		"[package]\nname='file:private'",
		cargoHeader + "[dependencies]\n'private@host'='1'",
		cargoHeader + "[target.'cfg(unix)'.build-dependencies]\na={package='private\\pkg',version='1'}",
		cargoHeader + "[dev-dependencies]\na={package=\"private\\u002fpkg\",version='1'}",
	} {
		got, err := parseCargo([]byte(manifest))
		if !errors.Is(err, errCargo) || got.Package.Name != "" || len(got.Declarations) != 0 {
			t.Errorf("expected generic error and empty inventory, got %+v, %v", got, err)
		}
	}

	const valid = `[package]
name="café-tools"
[dependencies]
"local_工具"={package="real-crate_2",path="../private"}
`
	got, err := parseCargo([]byte(valid))
	if err != nil || got.Package.Name != "café-tools" || len(got.Declarations) != 1 ||
		got.Declarations[0].Name != "local_工具" || got.Declarations[0].Package != "real-crate_2" {
		t.Fatalf("valid identities changed: %+v, %v", got, err)
	}
}
