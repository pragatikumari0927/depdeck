// Package mcpface exposes the shared assessment through the MCP protocol.
package mcpface

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pragatikumari0927/depdeck/internal/pipeline"
	"github.com/pragatikumari0927/depdeck/pkg/flavor"
	"github.com/pragatikumari0927/depdeck/pkg/parser"
	"github.com/pragatikumari0927/depdeck/pkg/registry"
	"github.com/pragatikumari0927/depdeck/pkg/render"
	"github.com/pragatikumari0927/depdeck/pkg/types"
)

const maxFrameBytes = 16 << 20

type listArgs struct {
	Include      []string    `json:"include"`
	GitHub       bool        `json:"github"`
	CargoWeights bool        `json:"cargo_weights"`
	Ecosystem    string      `json:"ecosystem"`
	Path         string      `json:"path"`
	Tag          types.Tag   `json:"tag"`
	Flavor       flavor.Mode `json:"flavor"`
}

type cardArgs struct {
	GitHub bool        `json:"github"`
	Name   string      `json:"name"`
	Flavor flavor.Mode `json:"flavor"`
}

type checkArgs struct {
	Path string `json:"path"`
}

type renderDeckArgs struct {
	Include      []string    `json:"include"`
	GitHub       bool        `json:"github"`
	ProjectLabel *string     `json:"project_label"`
	CargoWeights bool        `json:"cargo_weights"`
	Ecosystem    string      `json:"ecosystem"`
	Path         string      `json:"path"`
	Out          string      `json:"out"`
	Flavor       flavor.Mode `json:"flavor"`
}

// New registers the assessment tools and the canonical HTML Deck renderer.
func New(opt pipeline.Options) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "depdeck", Version: types.BuildVersion}, nil)
	npm := sync.OnceValues(opt.WithRegistry)
	ecosystem := map[string]any{"type": "string", "enum": []string{"npm", "cargo"}}
	weights := map[string]any{"type": "boolean", "description": "Cargo only. Verify direct exact pins against Cargo.lock and cached public .crate files without downloads."}
	requiredString := map[string]any{"type": "string", "minLength": 1}
	flavorEnum := map[string]any{"type": "string", "enum": []flavor.Mode{flavor.Rule, flavor.None}}
	github := map[string]any{"type": "boolean", "description": "Opt in to public repository stars. Sends the npm-declared owner and repo to GitHub."}
	includeSchema := map[string]any{
		"type": "array", "description": "Root npm declarations only. Show peer requirements or bundled names separately from direct Cards.",
		"items":    map[string]any{"type": "string", "enum": []string{"peer", "bundled"}},
		"minItems": 1, "maxItems": 2, "uniqueItems": true,
	}
	tagEnum := map[string]any{"type": "string", "enum": []types.Tag{
		types.TagDependencies, types.TagDevDependencies, types.TagOptionalDependencies,
	}}

	register(server, "list_deck", "List direct dependencies in a root package.json by default. Use tag for one npm group and flavor for rule or none. Results include npm Fetch errors. For offline Cargo.toml declarations across all targets, set ecosystem to cargo and omit tag and flavor. Set cargo_weights to true to verify exact direct pins and measure cached public crates without downloading. For npm, set github to true to request public stars for repositories declared by npm.",
		"path", map[string]any{"path": requiredString, "ecosystem": ecosystem, "cargo_weights": weights, "include": includeSchema, "tag": tagEnum, "github": github, "flavor": flavorEnum},
		func(ctx context.Context, args listArgs) (any, error) {
			if args.Ecosystem == "cargo" && len(args.Include) > 0 {
				return nil, errors.New("omit include for Cargo. Peer and bundled declarations require npm")
			}
			if args.Ecosystem == "cargo" && args.GitHub {
				return nil, errors.New("omit github for Cargo. GitHub enrichment requires npm repository metadata")
			}
			if args.CargoWeights && args.Ecosystem != "cargo" {
				return nil, errors.New("set ecosystem to cargo for cargo_weights")
			}
			if args.Ecosystem == "cargo" {
				if args.Tag != "" || args.Flavor != "" {
					return nil, errors.New("omit tag and flavor for Cargo declarations")
				}
				p, err := pipeline.ReadCargo(ctx, args.Path, args.CargoWeights)
				if err != nil {
					return nil, err
				}
				defer func() { _ = p.Root.Close() }()
				return p.Data, nil
			}
			if strings.TrimSpace(args.Path) == "" {
				return nil, errors.New("set path to a project directory or a package.json file")
			}
			requestOpt, err := npm()
			if err != nil {
				return nil, errors.New("could not initialize the npm cache")
			}
			requestOpt.Flavor = args.Flavor
			requestOpt.GitHub = args.GitHub
			requestOpt.Tag = args.Tag
			project, err := pipeline.ReadRoot(args.Path, args.Include)
			if err != nil {
				return nil, rootError(err)
			}
			data, err := pipeline.AssessRoot(ctx, project, requestOpt)
			if err != nil {
				return nil, rootError(err)
			}
			return data, nil
		})

	register(server, "get_card", "Look up facts for one public npm package by name, such as react or @scope/package. Use flavor to choose rule or none. Call list_deck to check project membership. If npm data is unavailable, the Card includes a Fetch error. Set github to true to request public stars for repositories declared by npm.",
		"name", map[string]any{"name": requiredString, "flavor": flavorEnum, "github": github},
		func(ctx context.Context, args cardArgs) (any, error) {
			if !registry.ValidPackageName(args.Name) {
				return nil, errors.New("use an npm package name such as react or @scope/package")
			}
			requestOpt, err := npm()
			if err != nil {
				return nil, errors.New("could not initialize the npm cache")
			}
			requestOpt.Flavor = args.Flavor
			requestOpt.GitHub = args.GitHub
			dep, err := pipeline.GetCard(ctx, args.Name, requestOpt)
			if err != nil {
				return nil, errors.New("could not complete the assessment for this npm package")
			}
			return dep.StandaloneCard(), nil
		})

	register(server, "check_deck", "Evaluate direct dependencies against the default publish-age and license-declaration policy. Returns the verdict, policy, flagged dependencies, and assessed dependencies with any Fetch errors. Chaos reflects publish age, and Rarity reflects weekly downloads. Use a vulnerability scanner for security findings.",
		"path", map[string]any{"path": requiredString},
		func(ctx context.Context, args checkArgs) (any, error) {
			if strings.TrimSpace(args.Path) == "" {
				return nil, errors.New("set path to a project directory or a package.json file")
			}
			requestOpt, err := npm()
			if err != nil {
				return nil, errors.New("could not initialize the npm cache")
			}
			requestOpt.Flavor = flavor.Rule
			check, err := pipeline.Check(ctx, args.Path, requestOpt)
			if err != nil {
				return nil, rootError(err)
			}
			return check, nil
		})

	register(server, "render_deck", "Create a self-contained Pixel Archive HTML Deck in the project. npm is the default and may contact npm. Use project_label for an optional display title. For offline Cargo.toml declarations, set ecosystem to cargo and omit flavor. Set cargo_weights to true to measure verified local public crates. Use out for a new relative .html file. Defaults to deck.html for npm or cargo-deck.html for Cargo. Never overwrites a file. Returns relative path, Card count and byte size. For npm, set github to true to request public stars for repositories declared by npm.",
		"path", map[string]any{
			"path":      requiredString,
			"include":   includeSchema,
			"github":    github,
			"ecosystem": ecosystem, "cargo_weights": weights,
			"project_label": map[string]any{"type": "string", "minLength": 1, "maxLength": 256, "description": "Optional display title, at most 256 UTF-8 bytes. Does not affect package identity."},
			"out":           map[string]any{"type": "string", "description": "Optional new .html path relative to the project directory; defaults to deck.html for npm or cargo-deck.html for Cargo."},
			"flavor":        flavorEnum,
		},
		func(ctx context.Context, args renderDeckArgs) (any, error) {
			if args.Ecosystem == "cargo" && len(args.Include) > 0 {
				return nil, errors.New("omit include for Cargo. Peer and bundled declarations require npm")
			}
			if args.Ecosystem == "cargo" && args.GitHub {
				return nil, errors.New("omit github for Cargo. GitHub enrichment requires npm repository metadata")
			}
			if args.CargoWeights && args.Ecosystem != "cargo" {
				return nil, errors.New("set ecosystem to cargo for cargo_weights")
			}
			if strings.TrimSpace(args.Path) == "" {
				return nil, errors.New("set path to a project directory or a package.json file")
			}
			if args.Ecosystem == "cargo" && args.Out == "" {
				args.Out = "cargo-deck.html"
			}
			var display render.Options
			if args.ProjectLabel != nil {
				if !render.ValidLabel(*args.ProjectLabel) {
					return nil, errors.New("use 1 to 256 bytes of visible text for project_label")
				}
				display.ProjectLabel = *args.ProjectLabel
			}
			output, err := cleanDeckOutput(args.Out)
			if err != nil {
				return nil, err
			}
			if args.Ecosystem == "cargo" {
				if args.Flavor != "" {
					return nil, errors.New("omit flavor for Cargo declarations")
				}
				p, err := pipeline.ReadCargo(ctx, args.Path, args.CargoWeights)
				if err != nil {
					return nil, err
				}
				defer func() { _ = p.Root.Close() }()
				if err := checkDeckOutput(p.Root, output); err != nil {
					return nil, err
				}
				html, err := display.Cargo(p.Data)
				if err != nil {
					return nil, err
				}
				return writeHTML(ctx, p.Root, output, html, len(p.Data.Declarations))
			}
			requestOpt, err := npm()
			if err != nil {
				return nil, errors.New("could not initialize the npm cache")
			}
			requestOpt.Flavor = args.Flavor
			requestOpt.GitHub = args.GitHub
			project, err := pipeline.ReadRoot(args.Path, args.Include)
			if err != nil {
				return nil, rootError(err)
			}
			root, err := os.OpenRoot(filepath.Dir(project.Manifest.Path))
			if err != nil {
				return nil, errors.New("could not access the project directory")
			}
			defer func() { _ = root.Close() }()
			if err := checkDeckOutput(root, output); err != nil {
				return nil, err
			}
			data, err := pipeline.AssessRoot(ctx, project, requestOpt)
			if err != nil {
				return nil, rootError(err)
			}
			result, err := writeDeckFile(ctx, root, output, data, display)
			if err != nil {
				return nil, err
			}
			return result, nil
		})
	return server
}

func rootError(err error) error {
	if errors.Is(err, parser.ErrAppendixLimit) {
		return parser.ErrAppendixLimit
	}
	return errors.New("could not assess the project, check that path points to a readable package.json")
}

// ServeStdio runs one MCP session on the process input and output streams.
func ServeStdio(ctx context.Context, opt pipeline.Options) error {
	err := New(opt).Run(ctx, &mcp.StdioTransport{MaxLineLength: maxFrameBytes})
	var syntaxError *json.SyntaxError
	if errors.As(err, &syntaxError) || errors.Is(err, io.ErrUnexpectedEOF) {
		// The SDK closes the session on malformed JSON before dispatch. Stdout
		// stays open, so return a JSON-RPC parse error with the unknown ID.
		const parseError = "{\"jsonrpc\":\"2.0\",\"id\":null,\"error\":{\"code\":-32700,\"message\":\"Parse error\"}}\n"
		if _, writeErr := io.WriteString(os.Stdout, parseError); writeErr != nil {
			return writeErr
		}
		return errors.New("malformed JSON-RPC input")
	}
	return err
}

func register[Args any](server *mcp.Server, name, description, required string, properties map[string]any,
	handle func(context.Context, Args) (any, error),
) {
	tool := &mcp.Tool{
		Name: name, Description: description,
		InputSchema: map[string]any{
			"type": "object", "properties": properties,
			"required": []string{required}, "additionalProperties": false,
		},
	}
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, args Args) (_ *mcp.CallToolResult, out any, err error) {
		defer func() {
			if recover() != nil {
				out = nil
				err = errors.New("could not complete the dependency assessment")
			}
		}()
		data, err := handle(ctx, args)
		if err != nil {
			return nil, nil, err
		}
		// The SDK serializes the same envelope as structured content and JSON text.
		switch a := any(args).(type) {
		case listArgs:
			return nil, types.WrapCards(name, data, time.Now(), a.GitHub), nil
		case cardArgs:
			return nil, types.WrapCards(name, data, time.Now(), a.GitHub), nil
		}
		return nil, types.Wrap(name, data, time.Now()), nil
	})
}
