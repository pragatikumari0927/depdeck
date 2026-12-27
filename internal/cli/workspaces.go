package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/pragatikumari0927/depdeck/internal/pipeline"
	"github.com/pragatikumari0927/depdeck/pkg/parser"
	"github.com/pragatikumari0927/depdeck/pkg/render"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

const maxWorkspaceHTML = 2 << 20

func runWorkspaceScan(ctx context.Context, path, target string, jsonMode bool, opt pipeline.Options, display render.Options, stdout, stderr io.Writer) int {
	root, err := workspaceRoot(path)
	if err != nil {
		reportAssessmentError(stderr, err)
		return 2
	}
	project, err := parser.ParseWorkspace(ctx, root)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}

	if target == "" {
		target = filepath.Join(root, "workspace-deck.html")
	}
	var fileTarget string
	var validate func() error
	if !jsonMode && target != "-" {
		fileTarget, validate, err = prepareOutput(ctx, target, npmOutputInputs(project.Inputs), true)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 2
		}
	}
	data, err := pipeline.AssessWorkspace(ctx, project, opt)
	if err != nil {
		reportAssessmentError(stderr, err)
		return 2
	}
	cards := 0
	for _, section := range data.Workspaces {
		cards += len(section.Dependencies) + len(section.LocalReferences)
		warnings(section.Dependencies, stderr)
	}
	if jsonMode {
		envelope := types.WrapCards("list_workspace_decks", data, time.Now(), opt.GitHub)
		if err := json.NewEncoder(stdout).Encode(envelope); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 2
		}
		return 0
	}

	// Complete the size check before writing to either output destination.
	var html workspaceHTML
	if err := display.Workspace(data, &html); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	if target == "-" {
		_, err = html.buffer.WriteTo(stdout)
	} else {
		err = replaceHTML(fileTarget, func(w io.Writer) error {
			_, err := html.buffer.WriteTo(w)
			return err
		}, validate)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	if target != "-" {
		_, _ = fmt.Fprintf(stderr, "Wrote %s (%d cards)\n", target, cards)
	}
	return 0
}

type workspaceHTML struct {
	buffer bytes.Buffer
}

func (h *workspaceHTML) Write(p []byte) (int, error) {
	if len(p) > maxWorkspaceHTML-h.buffer.Len() {
		return 0, fmt.Errorf("workspace HTML exceeds %d bytes", maxWorkspaceHTML)
	}
	return h.buffer.Write(p)
}

func workspaceRoot(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("inspect workspace input %q: %w", path, err)
	}
	if info.IsDir() {
		return filepath.EvalSymlinks(path)
	}
	parent, name := filepath.Split(path)
	if name != "package.json" {
		return "", errors.New("use a project directory or its package.json for a workspace scan")
	}
	return filepath.EvalSymlinks(parentOrCurrent(parent))
}

// Resolve the directory before cleaning the path so a parent segment after a
// directory alias still refers to the same destination during checks and writes.
func outputPath(target string) (string, error) {
	parent, name := filepath.Split(target)
	if name == "" || name == "." || name == ".." {
		return "", fmt.Errorf("output %q must name a file", target)
	}
	dir, err := filepath.EvalSymlinks(parentOrCurrent(parent))
	// Windows reports ENOTDIR for junctions inside a path. Without a parent
	// segment, cleaning cannot change its meaning. Still verify the directory
	// identity and every input alias before using the destination.
	if runtime.GOOS == "windows" && err == syscall.ENOTDIR {
		rest := strings.TrimPrefix(parent, filepath.VolumeName(parent))
		if !strings.Contains("/"+filepath.ToSlash(rest), "/../") {
			return filepath.Abs(target)
		}
	}
	if err != nil {
		return "", fmt.Errorf("inspect output directory %q: %w", parent, err)
	}
	return filepath.Abs(filepath.Join(dir, name))
}

func parentOrCurrent(parent string) string {
	if parent == "" {
		return "."
	}
	return parent
}

func protectedInput(targetPath string, targetParent os.FileInfo, inputs []parser.WorkspaceInput) (string, error) {
	targetInfo, err := os.Stat(targetPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("inspect output %q: %w", targetPath, err)
	}
	for _, input := range inputs {
		inputPath, err := filepath.Abs(input.Path)
		if err != nil {
			return "", err
		}
		if inputPath == targetPath || matchesInput(targetPath, targetInfo, targetParent, inputPath, input.Info) {
			return input.Path, nil
		}
	}
	return "", nil
}

func matchesInput(targetPath string, targetInfo, targetParent os.FileInfo, inputPath string, original os.FileInfo) bool {
	if targetInfo != nil && original != nil && os.SameFile(targetInfo, original) {
		return true
	}
	// Stat again so that an input replaced during assessment stays protected.
	current, err := os.Stat(inputPath)
	if err == nil {
		return targetInfo != nil && os.SameFile(targetInfo, current)
	}
	// Protect the adjacent lockfile path even when it does not exist, including
	// when the output directory is a filesystem alias of the project root.
	if errors.Is(err, os.ErrNotExist) && strings.EqualFold(filepath.Base(inputPath), filepath.Base(targetPath)) {
		parent, err := os.Stat(filepath.Dir(inputPath))
		return err == nil && os.SameFile(parent, targetParent)
	}
	return false
}
