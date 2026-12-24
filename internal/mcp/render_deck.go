package mcpface

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/pragatikumari0927/depdeck/pkg/render"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

type renderDeckData struct {
	Output string `json:"output"`
	Cards  int    `json:"cards"`
	Bytes  int    `json:"bytes"`
}

// Check before assessment. Exclusive creation below remains authoritative
// if the destination changes while requests are in flight.
func checkDeckOutput(root *os.Root, output string) error {
	if dir, err := root.Stat(filepath.Dir(output)); err != nil || !dir.IsDir() {
		return errors.New("could not write the Deck; use an existing directory inside the project")
	}
	if _, err := root.Lstat(output); err == nil {
		return errors.New("the output file already exists; choose another out path")
	} else if !errors.Is(err, os.ErrNotExist) {
		return errors.New("could not write the Deck; use an existing directory inside the project")
	}
	return nil
}

func writeDeckFile(ctx context.Context, root *os.Root, output string, data types.DeckData, display render.Options) (renderDeckData, error) {
	var html bytes.Buffer
	if err := display.Deck(data, &html); err != nil {
		if errors.Is(err, render.ErrAppendixHTMLLimit) {
			return renderDeckData{}, render.ErrAppendixHTMLLimit
		}
		return renderDeckData{}, errors.New("could not render the Deck")
	}

	return writeHTML(ctx, root, output, html.Bytes(), len(data.Dependencies))
}

func writeHTML(ctx context.Context, root *os.Root, output string, html []byte, cards int) (renderDeckData, error) {
	if err := ctx.Err(); err != nil {
		return renderDeckData{}, err
	}
	file, err := root.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return renderDeckData{}, errors.New("the output file already exists; choose another out path")
	}
	if err != nil {
		return renderDeckData{}, errors.New("could not write the Deck; use an existing directory inside the project")
	}
	// Cleanup is safe only while the name still identifies our file.
	// Lstat must not follow a replacement link back to the original Deck.
	created, statErr := file.Stat()
	complete := false
	defer func() {
		if complete {
			return
		}
		_ = file.Close()
		if current, err := root.Lstat(output); statErr == nil && err == nil && os.SameFile(created, current) {
			_ = root.Remove(output)
		}
	}()

	written, err := file.Write(html)
	if err != nil || written != len(html) {
		return renderDeckData{}, errors.New("could not write the complete Deck")
	}
	if err := file.Sync(); err != nil {
		return renderDeckData{}, errors.New("could not save the Deck")
	}
	if err := ctx.Err(); err != nil {
		return renderDeckData{}, err
	}
	if err := file.Close(); err != nil {
		return renderDeckData{}, errors.New("could not close the Deck file")
	}
	complete = true

	return renderDeckData{
		Output: filepath.ToSlash(output),
		Cards:  cards,
		Bytes:  written,
	}, nil
}

func cleanDeckOutput(output string) (string, error) {
	if output == "" {
		output = "deck.html"
	}
	if strings.TrimSpace(output) != output || !filepath.IsLocal(output) {
		return "", errors.New("set out to a relative .html path inside the project")
	}
	output = filepath.Clean(output)
	// Cleaning can expose a leading space after a removed directory.
	if strings.TrimSpace(output) != output || !strings.EqualFold(filepath.Ext(output), ".html") {
		return "", errors.New("set out to a relative .html path inside the project")
	}
	return output, nil
}
