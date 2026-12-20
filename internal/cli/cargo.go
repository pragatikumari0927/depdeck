package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/pragatikumari0927/depdeck/internal/pipeline"
	"github.com/pragatikumari0927/depdeck/pkg/parser"
	"github.com/pragatikumari0927/depdeck/pkg/render"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

func scanCargo(ctx context.Context, path, target string, jsonMode, weights bool, display render.Options, stdout, stderr io.Writer) error {
	project, err := pipeline.ReadCargo(ctx, path, weights)
	if err != nil {
		return err
	}
	defer func() { _ = project.Root.Close() }()
	if jsonMode {
		return json.NewEncoder(stdout).Encode(types.Wrap("scan", project.Data, time.Now()))
	}
	dir := project.Root.Name()
	if target == "" {
		target = filepath.Join(dir, "cargo-deck.html")
	}
	var file string
	var validate func() error
	if target != "-" {
		if strings.HasPrefix(filepath.ToSlash(target), "//") || !strings.EqualFold(filepath.Ext(target), ".html") {
			return errors.New("use a local .html output path or - for standard output")
		}
		inputs := []parser.WorkspaceInput{project.Manifest}
		for _, name := range []string{"Cargo.lock", "package.json", "package-lock.json"} {
			inputs = append(inputs, parser.WorkspaceInput{Path: filepath.Join(dir, name)})
		}
		file, validate, err = prepareOutput(ctx, target, inputs, false)
		if err != nil {
			return err
		}
	}
	html, err := display.Cargo(project.Data)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if target == "-" {
		_, err = io.Copy(stdout, bytes.NewReader(html))
		return err
	}
	if err := replaceHTML(file, func(w io.Writer) error { _, err := w.Write(html); return err }, validate); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stderr, "Wrote %s (%d cards)\n", target, len(project.Data.Declarations))
	return nil
}
