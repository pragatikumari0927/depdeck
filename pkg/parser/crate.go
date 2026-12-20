package parser

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/pragatikumari0927/depdeck/pkg/types"
)

const (
	maxCrateBytes   = 16 << 20
	maxTarBytes     = 128 << 20
	maxCrateEntries = 16384
)

type archiveBudget struct{ compressed, expanded int64 }

type cargoReader struct {
	ctx context.Context
	r   io.Reader
}

func (r cargoReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// Only known public crates.io cache directories. Never follow source URLs,
// accept cache paths from a manifest, or search private registries.
func (b *archiveBudget) measure(ctx context.Context, cache *os.Root, pin lockedCrate) *types.CargoSize {
	stem := pin.name + "-" + pin.version
	for _, dir := range []string{"index.crates.io-1949cf8c6b5b557f", "index.crates.io-6f17d22bba15001f", "github.com-1ecc6299db9ec823"} {
		reg := crateDirectory(cache, dir)
		if reg == nil {
			continue
		}
		f, info, err := openWorkspaceFile(reg, stem+".crate")
		_ = reg.Close()
		if err != nil {
			continue
		}
		defer func() { _ = f.Close() }()
		limit := min(b.compressed, int64(maxCrateBytes))
		if info.Size() <= 0 || info.Size() > limit {
			return nil
		}
		// Hash and parse the same bounded bytes, even if the file is replaced.
		raw, err := io.ReadAll(io.LimitReader(cargoReader{ctx, f}, info.Size()+1))
		b.compressed -= int64(len(raw))
		if err != nil || int64(len(raw)) != info.Size() || sha256.Sum256(raw) != pin.checksum {
			return nil
		}
		return b.contents(ctx, raw, stem)
	}
	return nil
}

func (b *archiveBudget) contents(ctx context.Context, raw []byte, stem string) *types.CargoSize {
	if b.expanded <= 0 {
		return nil
	}
	src := bytes.NewReader(raw)
	gz, err := gzip.NewReader(src)
	if err != nil {
		return nil
	}
	defer func() { _ = gz.Close() }()
	gz.Multistream(false)
	limit := min(b.expanded, int64(maxTarBytes))
	stream := &io.LimitedReader{R: cargoReader{ctx, gz}, N: limit + 1}
	defer func() { b.expanded -= limit + 1 - stream.N }()
	tr := tar.NewReader(stream)
	var size int64
	files := 0
	seen := make(map[string]bool)
	for {
		before := stream.N
		h, err := tr.Next()
		if err == io.EOF {
			// Require the tar end markers and verify the gzip trailer. Permit
			// zero padding, but no second stream or hidden trailing payload.
			if before-stream.N < 1024 || files == 0 {
				return nil
			}
			var padding [4096]byte
			for {
				n, e := stream.Read(padding[:])
				if stream.N == 0 || len(bytes.Trim(padding[:n], "\x00")) != 0 {
					return nil
				}
				if e == io.EOF {
					break
				}
				if e != nil {
					return nil
				}
			}
			if src.Len() != 0 {
				return nil
			}
			return &types.CargoSize{ArchiveBytes: int64(len(raw)), ContentBytes: size}
		}
		if err != nil || len(seen) >= maxCrateEntries || h.Size > stream.N || len(h.Name) > 4096 {
			return nil
		}
		name := strings.TrimSuffix(h.Name, "/")
		if !fs.ValidPath(name) || strings.ContainsAny(name, ":\\") || seen[name] ||
			(!strings.HasPrefix(name, stem+"/") && (name != stem || h.Typeflag != tar.TypeDir)) {
			return nil
		}
		seen[name] = true
		switch h.Typeflag {
		case tar.TypeDir:
			if h.Size != 0 {
				return nil
			}
		case tar.TypeReg:
			if name != h.Name {
				return nil
			}
			for k := range h.PAXRecords {
				if strings.HasPrefix(k, "GNU.sparse") {
					return nil
				}
			}
			n, err := io.Copy(io.Discard, tr)
			if err != nil || n != h.Size {
				return nil
			}
			size += n
			files++
		default:
			return nil
		}
	}
}
