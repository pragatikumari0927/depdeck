package parser

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testCrate(t *testing.T, name string, kind byte, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzipWriter := gzip.NewWriter(&buf)
	w := tar.NewWriter(gzipWriter)
	h := &tar.Header{Name: name, Typeflag: kind, Size: int64(len(content))}
	if kind == tar.TypeSymlink {
		h.Linkname = "../ignored"
	}
	if err := w.WriteHeader(h); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCargoArchiveBounds(t *testing.T) {
	const stem = "demo-1.2.3"
	raw := testCrate(t, stem+"/lib.rs", tar.TypeReg, "abc")
	// One tar header, one payload block, two end markers.
	for _, tc := range []struct {
		name   string
		src    []byte
		budget int64
		valid  bool
	}{
		{"exact", raw, 2048, true}, {"too large", raw, 2047, false},
		{"truncated trailer", raw[:len(raw)-1], 4096, false},
		{"second stream", bytes.Repeat(raw, 2), 4096, false},
		{"link", testCrate(t, stem+"/link", tar.TypeSymlink, ""), 4096, false},
		{"escape", testCrate(t, stem+"/../escape", tar.TypeReg, "abc"), 4096, false},
		{"wrong crate", testCrate(t, "other-1.2.3/lib.rs", tar.TypeReg, "abc"), 4096, false},
		{"empty archive", nil, 4096, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			budget := archiveBudget{expanded: tc.budget}
			got := budget.contents(t.Context(), tc.src, stem)
			if (got != nil) != tc.valid || got != nil && (got.ContentBytes != 3 || got.ArchiveBytes != int64(len(raw))) {
				t.Fatalf("size = %+v", got)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	budget := archiveBudget{expanded: maxTarBytes}
	if budget.contents(ctx, raw, stem) != nil {
		t.Fatal("measured cancelled stream")
	}
}

func TestCargoWeights(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	t.Setenv("CARGO_HOME", home)
	cache := filepath.Join(home, "registry", "cache", "index.crates.io-1949cf8c6b5b557f")
	if err := os.MkdirAll(cache, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	const manifest = cargoHeader + "version='0.1.0'\n[dependencies]\nlocal={package='dep',version='=1.2.3'}\n[target.'cfg(unix)'.dev-dependencies]\ndep='=1.2.3'"
	const key = "dep-1.2.3"
	archive := testCrate(t, key+"/empty", tar.TypeReg, "")
	lock := fmt.Sprintf(`version=4
[[package]]
name="demo"
version="0.1.0"
dependencies=["dep"]
[[package]]
name="dep"
version="1.2.3"
source="registry+https://github.com/rust-lang/crates.io-index"
checksum="%x"
`, sha256.Sum256(archive))
	write := func(path string, raw []byte) {
		t.Helper()
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	lockPath := filepath.Join(project, "Cargo.lock")
	path := filepath.Join(cache, key+".crate")
	check := func(t *testing.T, src string, matched, verified bool) {
		t.Helper()
		data, err := parseCargo([]byte(src))
		if err != nil || len(data.Declarations) != 2 {
			t.Fatalf("fixture: %v", err)
		}
		if err := MeasureCargo(t.Context(), root, &data); err != nil {
			t.Fatal(err)
		}
		for _, d := range data.Declarations {
			if (d.PinStatus == "matched") != matched || (d.LockedVersion == "1.2.3") != matched ||
				(d.Size != nil) != verified || (d.SizeStatus == "verified") != verified {
				t.Fatalf("unexpected result %+v", d)
			}
			if verified && (d.Size.ArchiveBytes != int64(len(archive)) || d.Size.ContentBytes != 0) {
				t.Fatalf("zero lost: %+v", d.Size)
			}
		}
		if verified && data.Declarations[0].Size != data.Declarations[1].Size {
			t.Fatal("duplicate measurement")
		}
	}
	check(t, manifest, false, false)
	write(lockPath, []byte(lock))
	check(t, manifest, true, false)
	write(path, []byte("tampered"))
	check(t, manifest, true, false)
	write(path, archive)
	check(t, manifest, true, true)
	t.Run("explicit index", func(t *testing.T) {
		src := strings.Replace(manifest, "package='dep'", "package='dep',registry-index='https://example.invalid/index'", 1)
		data, err := parseCargo([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		if err := MeasureCargo(t.Context(), root, &data); err != nil {
			t.Fatal(err)
		}
		d := data.Declarations[0]
		if d.SourceKind != "alternate_registry" || d.PinStatus != "unavailable" || d.LockedVersion != "" || d.SizeStatus != "unavailable" || d.Size != nil || data.Declarations[1].Size == nil {
			t.Fatalf("unexpected source or measurement: %+v", data.Declarations)
		}
	})
	t.Run("repeated measurement", func(t *testing.T) {
		data, err := parseCargo([]byte(manifest))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { write(path, archive); write(lockPath, []byte(lock)) })
		measure := func() {
			t.Helper()
			if err := MeasureCargo(t.Context(), root, &data); err != nil {
				t.Fatal(err)
			}
		}
		measure()
		if data.Declarations[0].Size == nil {
			t.Fatal("missing initial measurement")
		}
		write(path, []byte("changed"))
		measure()
		for _, d := range data.Declarations {
			if d.Size != nil || d.SizeStatus != "unavailable" || d.LockedVersion != "1.2.3" {
				t.Errorf("stale size or lost pin: %+v", d)
			}
		}
		write(lockPath, []byte("version=3"))
		measure()
		for _, d := range data.Declarations {
			if d.Size != nil || d.LockedVersion != "" || d.PinStatus != "unavailable" {
				t.Errorf("stale evidence: %+v", d)
			}
		}
	})
	for _, req := range []string{"1.2.3", "=1.2.4", "=1.2.3-beta", "=01.2.3"} {
		check(t, strings.ReplaceAll(manifest, "=1.2.3", req), false, false)
	}
	for _, bad := range []string{"[", strings.Replace(lock, "version=4", "version=3", 1), strings.Replace(lock, "0.1.0", "0.1.1", 1),
		strings.Replace(lock, "github.com", "private.invalid", 1), strings.Replace(lock, "checksum=", "ignored=", 1),
		strings.Replace(lock, `["dep"]`, `["other"]`, 1), lock + "[[package]]\nname='dep'\nversion='2.0.0'\n",
		strings.Replace(lock, `["dep"]`, `["dep","dep"]`, 1)} {
		write(lockPath, []byte(bad))
		check(t, manifest, false, false)
	}
	write(lockPath, []byte(strings.Replace(lock, `["dep"]`, `["dep 1.2.3"]`, 1)+"[[package]]\nname='dep'\nversion='2.0.0'\n"))
	check(t, manifest, true, true)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	data, _ := parseCargo([]byte(manifest))
	if err := MeasureCargo(ctx, root, &data); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path+".real", path); err != nil {
		t.Logf("symlink unavailable: %v", err)
	} else {
		check(t, manifest, true, false)
	}
}
