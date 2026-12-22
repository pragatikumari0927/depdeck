package pipeline

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReadCargoSelection(t *testing.T) {
	project := t.TempDir()
	manifest := filepath.Join(project, "Cargo.toml")
	if err := os.WriteFile(manifest, []byte("[package]\nname='local'"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{project, manifest} {
		p, err := ReadCargo(t.Context(), input, false)
		if err != nil {
			t.Fatal(err)
		}
		if p.Data.Package.Name != "local" || p.Manifest.Info.Name() != "Cargo.toml" {
			t.Errorf("wrong manifest: %+v", p)
		}
		if err := p.Root.Close(); err != nil {
			t.Fatal(err)
		}
	}
	child := filepath.Join(project, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(child, "other.toml")
	if err := os.WriteFile(other, []byte("[package]\nname='nested'"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", child, other, "//invalid.example/share"} {
		if p, err := ReadCargo(t.Context(), path, false); err == nil {
			_ = p.Root.Close()
			t.Errorf("accepted %q", path)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ReadCargo(ctx, project, false); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestCargoLinkedRoot(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "Cargo.toml"), []byte("[package]\nname='local'"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(project, link); err != nil {
		t.Skip(err)
	}
	for _, input := range []string{link, link + string(filepath.Separator), filepath.Join(link, "Cargo.toml")} {
		if p, err := ReadCargo(t.Context(), input, false); err == nil {
			_ = p.Root.Close()
			t.Errorf("accepted linked directory %q", input)
		}
	}
}
