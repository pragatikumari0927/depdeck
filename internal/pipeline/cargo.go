package pipeline

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/pragatikumari0927/depdeck/pkg/parser"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

// CargoProject retains the selected directory for confined output. The
// caller closes Root after consuming the inventory.
type CargoProject struct {
	Root     *os.Root
	Manifest parser.WorkspaceInput
	Data     types.CargoInventory
}

// ReadCargo bypasses npm initialization and never searches parent directories.
func ReadCargo(ctx context.Context, path string, weights bool) (CargoProject, error) {
	var empty CargoProject
	invalid := errors.New("select a local package directory or its Cargo.toml file without links")
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if strings.TrimSpace(path) == "" || strings.HasPrefix(filepath.ToSlash(path), "//") {
		return empty, invalid
	}
	// A trailing separator can cause Lstat to follow the final link. Check
	// the directory without it, and require it to identify the same directory
	// as the caller's original path even in the presence of link/.. segments.
	dir := path
	if parent, name := filepath.Split(path); name == "Cargo.toml" {
		dir = parent
		if dir == "" {
			dir = "."
		}
	}
	original, err := os.Lstat(filepath.Clean(dir))
	if err != nil || !original.IsDir() || original.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return empty, invalid
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return empty, invalid
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return empty, invalid
	}
	current, err := root.Stat(".")
	if err != nil || !os.SameFile(original, current) {
		_ = root.Close()
		return empty, invalid
	}
	data, manifest, err := parser.ReadCargo(ctx, root)
	if err == nil && weights {
		err = parser.MeasureCargo(ctx, root, &data)
	}
	if err != nil {
		_ = root.Close()
		return empty, err
	}
	return CargoProject{Root: root, Manifest: parser.WorkspaceInput{Path: filepath.Join(dir, "Cargo.toml"), Info: manifest}, Data: data}, nil
}
