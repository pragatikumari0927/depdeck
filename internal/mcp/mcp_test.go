package mcpface

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pragatikumari0927/depdeck/internal/pipeline"
	"github.com/pragatikumari0927/depdeck/pkg/types"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type missingRegistry struct{}

func (missingRegistry) Fetch(_ context.Context, name, version string) (*types.Dependency, error) {
	return &types.Dependency{Name: name, Version: version, Errors: []types.FetchError{{Source: "npm", Kind: types.FetchNotFound, Detail: "missing"}}}, nil
}

func TestSDKToolsAndStandaloneCard(t *testing.T) {
	ctx := context.Background()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	server := New(pipeline.Options{Registry: missingRegistry{}})
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = clientSession.Close(); _ = serverSession.Wait() }()
	listed, err := clientSession.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	wantDescriptions := map[string]string{
		"list_deck":   "List direct dependencies in a root package.json by default. Use tag for one npm group and flavor for rule or none. Results include npm Fetch errors. For offline Cargo.toml declarations across all targets, set ecosystem to cargo and omit tag and flavor. Set cargo_weights to true to verify exact direct pins and measure cached public crates without downloading. For npm, set github to true to request public stars for repositories declared by npm.",
		"get_card":    "Look up facts for one public npm package by name, such as react or @scope/package. Use flavor to choose rule or none. Call list_deck to check project membership. If npm data is unavailable, the Card includes a Fetch error. Set github to true to request public stars for repositories declared by npm.",
		"check_deck":  "Evaluate direct dependencies against the default publish-age and license-declaration policy. Returns the verdict, policy, flagged dependencies, and assessed dependencies with any Fetch errors. Chaos reflects publish age, and Rarity reflects weekly downloads. Use a vulnerability scanner for security findings.",
		"render_deck": "Create a self-contained Pixel Archive HTML Deck in the project. npm is the default and may contact npm. Use project_label for an optional display title. For offline Cargo.toml declarations, set ecosystem to cargo and omit flavor. Set cargo_weights to true to measure verified local public crates. Use out for a new relative .html file. Defaults to deck.html for npm or cargo-deck.html for Cargo. Never overwrites a file. Returns relative path, Card count and byte size. For npm, set github to true to request public stars for repositories declared by npm.",
	}
	if len(listed.Tools) != len(wantDescriptions) {
		t.Fatalf("tools = %+v", listed.Tools)
	}
	for _, tool := range listed.Tools {
		if want := wantDescriptions[tool.Name]; want == "" || tool.Description != want {
			t.Errorf("%s description = %q, want %q", tool.Name, tool.Description, want)
		}
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var definition struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(raw, &definition); err != nil {
			t.Fatal(err)
		}
		properties := definition.Properties
		if _, ok := properties["include"]; ok != (tool.Name == "list_deck" || tool.Name == "render_deck") {
			t.Errorf("wrong include support on %s", tool.Name)
		}
		if arg, ok := properties["github"]; tool.Name == "check_deck" {
			if ok {
				t.Fatal("check_deck must stay npm-only")
			}
		} else {
			var field struct{ Type string }
			if !ok || json.Unmarshal(arg, &field) != nil || field.Type != "boolean" {
				t.Errorf("%s github schema = %s", tool.Name, arg)
			}
		}
		if tool.Name == "render_deck" {
			encoded, err := json.Marshal(tool.InputSchema)
			if err != nil {
				t.Fatal(err)
			}
			var schema struct {
				Properties           map[string]json.RawMessage `json:"properties"`
				Required             []string                   `json:"required"`
				AdditionalProperties *bool                      `json:"additionalProperties"`
			}
			if err := json.Unmarshal(encoded, &schema); err != nil {
				t.Fatal(err)
			}
			if len(schema.Properties) != 8 || len(schema.Required) != 1 || schema.Required[0] != "path" ||
				schema.AdditionalProperties == nil || *schema.AdditionalProperties {
				t.Errorf("%s schema = %s", tool.Name, encoded)
			}
			for _, property := range []string{"path", "out", "flavor", "ecosystem", "cargo_weights", "project_label", "github", "include"} {
				if _, ok := schema.Properties[property]; !ok {
					t.Errorf("%s schema omits %q: %s", tool.Name, property, encoded)
				}
			}
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"list_deck", "render_deck"} {
		for _, include := range []any{[]string{}, []string{"peer", "peer"}, []string{"transitive"}, "peer", nil} {
			result, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: map[string]any{"path": dir, "include": include}})
			if err == nil && !result.IsError {
				t.Errorf("%s accepted include=%v", tool, include)
			}
		}
	}
	for _, tc := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"list_deck", map[string]any{"path": " "}, "set path to a project directory or a package.json file"},
		{"check_deck", map[string]any{"path": " "}, "set path to a project directory or a package.json file"},
		{"render_deck", map[string]any{"path": " "}, "set path to a project directory or a package.json file"},
		{"get_card", map[string]any{"name": "../private"}, "use an npm package name such as react or @scope/package"},
		{"list_deck", map[string]any{"path": t.TempDir()}, "could not assess the project, check that path points to a readable package.json"},
		{"check_deck", map[string]any{"path": t.TempDir()}, "could not assess the project, check that path points to a readable package.json"},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			result, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: tc.tool, Arguments: tc.args})
			if err != nil || !result.IsError || len(result.Content) != 1 {
				t.Fatalf("%s = %+v, error = %v", tc.tool, result, err)
			}
			if text, ok := result.Content[0].(*mcp.TextContent); !ok || text.Text != tc.want {
				t.Errorf("%s returned %+v, want %q", tc.tool, result.Content, tc.want)
			}
		})
	}
	result, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: "get_card", Arguments: map[string]any{"name": "missing"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("npm 404 is a tool error: %+v", result)
	}
	b, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var envelope map[string]any
	if err := json.Unmarshal(b, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope["tool"] != "get_card" || envelope["schema_version"] != "1.1" {
		t.Fatalf("envelope = %s", b)
	}
	card := envelope["data"].(map[string]any)
	if _, ok := card["version"]; ok {
		t.Fatalf("standalone Card has project version: %s", b)
	}
	if _, ok := card["tag"]; ok {
		t.Fatalf("standalone Card has project tag: %s", b)
	}
	if _, ok := card["errors"]; !ok {
		t.Fatalf("missing npm errors: %s", b)
	}
	bad, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: "get_card", Arguments: map[string]any{"name": "missing", "flavor": "ai"}})
	if err != nil {
		t.Fatal(err)
	}
	if !bad.IsError {
		t.Fatalf("ai must be a tool error: %+v", bad)
	}
}

type panicRegistry struct{}

func (panicRegistry) Fetch(context.Context, string, string) (*types.Dependency, error) {
	panic("private path and transport details")
}

func TestPanicInAssessmentIsSanitized(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "package.json"), []byte(`{"dependencies":{"pkg":"*"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	server := New(pipeline.Options{Registry: panicRegistry{}})
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(); _ = serverSession.Wait() }()

	for _, call := range []*mcp.CallToolParams{
		{Name: "get_card", Arguments: map[string]any{"name": "pkg"}},
		{Name: "list_deck", Arguments: map[string]any{"path": project}},
	} {
		result, err := session.CallTool(ctx, call)
		if err != nil || !result.IsError || len(result.Content) != 1 {
			t.Fatalf("%s = %+v, error = %v", call.Name, result, err)
		}
		content, ok := result.Content[0].(*mcp.TextContent)
		if !ok || strings.Contains(content.Text, "private") {
			t.Fatalf("%s returned panic details: %+v", call.Name, result.Content)
		}
	}
}
