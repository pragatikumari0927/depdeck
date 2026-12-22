package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Reuse the release binary, isolated cache and outbound request trap.
func testCargoProcess(t *testing.T, command func(context.Context, ...string) *exec.Cmd) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Cargo.toml")
	if err := os.WriteFile(path, []byte(`[package]
name="demo"
version="0.1.0"
[dependencies]
alias={package="real",version="^2",optional=true}
[target.'cfg(windows)'.dev-dependencies]
alias={package="real",version="=2.0.0"}
`), 0600); err != nil {
		t.Fatal(err)
	}
	// Neither face may initialize the npm cache before dispatching Cargo.
	cargoHome := t.TempDir()
	isolated := func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := command(ctx, args...)
		cmd.Dir = dir
		cmd.Env = append(cmd.Env, "LocalAppData=", "XDG_CACHE_HOME=", "HOME=", "CARGO_HOME="+cargoHome)
		return cmd
	}
	ctx, session := connectMCP(t, isolated)
	args := map[string]any{"ecosystem": "cargo", "path": path}
	stdout, stderr := cliResult(t, isolated, 0, "scan", "--ecosystem", "cargo", "--json")
	if stderr != "" {
		t.Fatal(stderr)
	}
	var want any
	if err := json.Unmarshal([]byte(`{"ecosystem":"cargo","package":{"name":"demo","version":"0.1.0"},"lock_status":"not_read","weights_requested":false,"declarations":[
 {"name":"alias","package":"real","requirement":"^2","role":"normal","optional":true,"source_kind":"registry","pin_status":"not_assessed","size_status":"not_requested"},
 {"name":"alias","package":"real","requirement":"=2.0.0","role":"dev","target":"cfg(windows)","optional":false,"source_kind":"registry","pin_status":"not_assessed","size_status":"not_requested"}]}`), &want); err != nil {
		t.Fatal(err)
	}
	for tool, raw := range map[string][]byte{"scan": []byte(stdout), "list_deck": callData(ctx, t, session, "list_deck", args)} {
		var env wireEnvelope
		var got any
		if json.Unmarshal(raw, &env) != nil || env.Tool != tool || env.SchemaVersion != "1.6" || env.GeneratedBy != "depdeck 1.0.0-test" || json.Unmarshal(env.Data, &got) != nil || !reflect.DeepEqual(want, got) {
			t.Fatalf("%s: %s", tool, raw)
		}
	}
	cliHTML, _ := cliResult(t, isolated, 0, "scan", "--ecosystem=cargo", "--out", "-", path)
	meta := decodeData[struct {
		Output       string
		Cards, Bytes int
	}](t, callData(ctx, t, session, "render_deck", args), "render_deck", "1.0.0-test")
	report := filepath.Join(dir, "cargo-deck.html")
	html, err := os.ReadFile(report)
	if err != nil || meta.Output != "cargo-deck.html" || meta.Cards != 2 || meta.Bytes != len(html) || string(html) != cliHTML || !strings.Contains(cliHTML, "cfg(windows)") || strings.Contains(cliHTML, "Rarity Atlas") {
		t.Fatalf("render mismatch: %+v %v", meta, err)
	}
	t.Run("GitHub disabled", func(t *testing.T) {
		plain, _ := cliResult(t, isolated, 0, "scan", "--ecosystem=cargo", "--github=false", "--out=-")
		opts := map[string]any{"path": dir, "ecosystem": "cargo", "github": false}
		raw := callData(ctx, t, session, "list_deck", opts)
		var env wireEnvelope
		var got any
		if json.Unmarshal(raw, &env) != nil || env.SchemaVersion != "1.6" ||
			json.Unmarshal(env.Data, &got) != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("false changed Cargo declarations: %s", raw)
		}
		opts["out"] = "disabled.html"
		callData(ctx, t, session, "render_deck", opts)
		data, err := os.ReadFile(filepath.Join(dir, "disabled.html"))
		if err != nil || plain != cliHTML || string(data) != plain {
			t.Fatal("false changed Cargo output")
		}
	})
	t.Run("GitHub enabled on CLI", func(t *testing.T) {
		out, diagnostic := cliResult(t, isolated, 2, "scan", "--ecosystem=cargo", "--github", "--out=blocked.html")
		if out != "" || !strings.Contains(diagnostic, "Omit --github") {
			t.Fatalf("unexpected output: %q %q", out, diagnostic)
		}
		if _, err := os.Lstat(filepath.Join(dir, "blocked.html")); !os.IsNotExist(err) {
			t.Fatal("invalid request created a file")
		}
	})
	for _, tool := range []string{"list_deck", "render_deck"} {
		t.Run("GitHub enabled on "+tool, func(t *testing.T) {
			opts := map[string]any{"path": dir, "ecosystem": "cargo", "github": true}
			if tool == "render_deck" {
				opts["out"] = "rejected.html"
			}
			res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: opts})
			if err != nil || !res.IsError || len(res.Content) == 0 {
				t.Fatalf("wanted a Cargo tool error, got %+v, %v", res, err)
			}
			message, ok := res.Content[0].(*mcp.TextContent)
			if !ok || !strings.Contains(message.Text, "omit github") || res.StructuredContent != nil {
				t.Fatalf("unexpected tool error: %+v", res)
			}
			if _, err := os.Lstat(filepath.Join(dir, "rejected.html")); !os.IsNotExist(err) {
				t.Fatal("invalid request created a file")
			}
		})
	}
	t.Run("weight and label options", func(t *testing.T) {
		const label = "case <&> demo"
		scan, _ := cliResult(t, isolated, 0, "scan", "--ecosystem=cargo", "--cargo-weights", "--json")
		opts := map[string]any{"path": path, "ecosystem": "cargo", "cargo_weights": true}
		want := map[string]any{}
		if err := json.Unmarshal([]byte(stdout), &want); err != nil {
			t.Fatal(err)
		}
		expected := want["data"].(map[string]any)
		expected["lock_status"], expected["weights_requested"] = "unavailable", true
		for _, item := range expected["declarations"].([]any) {
			row := item.(map[string]any)
			row["pin_status"], row["size_status"] = "unavailable", "unavailable"
		}
		for _, raw := range [][]byte{[]byte(scan), callData(ctx, t, session, "list_deck", opts)} {
			var result map[string]any
			if json.Unmarshal(raw, &result) != nil || result["schema_version"] != "1.6" || !reflect.DeepEqual(result["data"], expected) {
				t.Fatalf("unexpected Cargo inventory: %s", raw)
			}
		}
		opts["project_label"], opts["out"] = label, "label.html"
		got, _ := cliResult(t, isolated, 0, "scan", "--ecosystem=cargo", "--cargo-weights", "--out=-", "--project-label", label)
		callData(ctx, t, session, "render_deck", opts)
		saved, err := os.ReadFile(filepath.Join(dir, "label.html"))
		if err != nil || got != string(saved) || !strings.Contains(got, "<h1>case &lt;&amp;&gt; demo</h1>") ||
			!strings.Contains(got, "Cargo package") || !strings.Contains(got, "Cargo Atlas") || !strings.Contains(got, "Unavailable") {
			t.Fatal("labelled weighted Deck mismatch")
		}
		if !bytes.Contains(saved, []byte("0 of 2 Cards measured · 0 distinct crate versions")) {
			t.Error("expected 0 of 2 Cards measured · 0 distinct crate versions")
		}
		cliResult(t, isolated, 2, "scan", "--project-label", label, "--json")
		cliResult(t, isolated, 2, "scan", "--cargo-weights")
		for _, tool := range []string{"list_deck", "render_deck"} {
			res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: map[string]any{"path": dir, "cargo_weights": true}})
			if err != nil || !res.IsError {
				t.Errorf("accepted npm weights on %s", tool)
			}
		}
	})
	for _, out := range []string{"cargo-deck.html", "../escape.html", "new/sub.html", "Cargo.toml"} {
		args["out"] = out
		r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "render_deck", Arguments: args})
		if err != nil || !r.IsError {
			t.Fatalf("unsafe path %s: %+v %v", out, r, err)
		}
	}
	for _, bad := range []map[string]any{{"path": dir, "ecosystem": "cargo", "tag": "dependencies"}, {"path": dir, "ecosystem": "cargo", "flavor": "none"}} {
		r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_deck", Arguments: bad})
		if err != nil || !r.IsError {
			t.Fatalf("invalid combination: %+v %v", r, err)
		}
	}
	for _, flag := range []string{"--flavor=none", "--no-cache", "--workspaces", "--out=Cargo.lock", "--ecosystem=other"} {
		cliResult(t, isolated, 2, "scan", "--ecosystem=cargo", flag)
	}
	if err := os.WriteFile(report, []byte("old report"), 0600); err != nil {
		t.Fatal(err)
	}
	out, msg := cliResult(t, isolated, 0, "scan", "--ecosystem=cargo")
	again, err := os.ReadFile(report)
	if out != "" || !strings.Contains(msg, "cargo-deck.html (2 cards)") || err != nil || string(again) != cliHTML {
		t.Fatalf("CLI file: %s %s %v", out, msg, err)
	}

	t.Run("legacy tables", func(t *testing.T) {
		const manifest = "[package]\nname='demo'\nedition='2021'\n[dev_dependencies]\nx='1'\n[target.'cfg(unix)'.build_dependencies]\ny='2'"
		if err := os.WriteFile(path, []byte(manifest), 0600); err != nil {
			t.Fatal(err)
		}
		out, _ := cliResult(t, isolated, 0, "scan", "--ecosystem=cargo", "--json")
		for _, raw := range [][]byte{[]byte(out), callData(ctx, t, session, "list_deck", map[string]any{"path": path, "ecosystem": "cargo"})} {
			var env struct {
				Data struct {
					Declarations []struct{ Name, Role, Target string }
				}
			}
			if err := json.Unmarshal(raw, &env); err != nil {
				t.Fatal(err)
			}
			d := env.Data.Declarations
			if len(d) != 2 || d[0].Name != "x" || d[0].Role != "dev" || d[1].Name != "y" || d[1].Role != "build" || d[1].Target != "cfg(unix)" {
				t.Fatalf("wrong legacy inventory: %+v", d)
			}
		}
	})
	const deps = "[package]\nname='demo'\n[dependencies]\n"
	for _, tc := range []struct{ name, manifest string }{
		{"branch", deps + "a={git='https://private.invalid',branch=17}"},
		{"refs", deps + "a={git='https://private.invalid',branch='a',rev='b'}"},
		{"version", deps + "a={version='https://private.invalid/pkg'}"},
		{"root name", "[package]\nname='https://private.invalid/pkg'\n[dependencies]\na='1'"},
		{"local name", deps + "'../private.invalid/pkg'='1'"},
		{"renamed crate", deps + "a={version='1',package='https://private.invalid/pkg'}"},
	} {
		t.Run("invalid "+tc.name, func(t *testing.T) {
			file := tc.name + ".html"
			if err := os.WriteFile(path, []byte(tc.manifest), 0600); err != nil {
				t.Fatal(err)
			}
			for _, tool := range []string{"list_deck", "render_deck"} {
				input := map[string]any{"path": path, "ecosystem": "cargo"}
				if tool == "render_deck" {
					input["out"] = file
				}
				r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: input})
				raw, marshalErr := json.Marshal(r)
				if err != nil || marshalErr != nil || r == nil || !r.IsError || strings.Contains(string(raw), "private.invalid") {
					t.Errorf("%s failed to reject or redact the invalid declaration", tool)
				}
			}
			for _, flag := range []string{"--json", "--out=-", "--out=" + file, "--out=cargo-deck.html"} {
				out, msg := cliResult(t, isolated, 2, "scan", "--ecosystem=cargo", flag)
				if out != "" || msg == "" || strings.Contains(msg, "private.invalid") {
					t.Errorf("%s disclosed input or produced output", flag)
				}
			}
			if saved, err := os.ReadFile(report); err != nil || string(saved) != cliHTML {
				t.Fatal("invalid declaration replaced the existing report")
			}
			if _, err := os.Stat(filepath.Join(dir, file)); !os.IsNotExist(err) {
				t.Fatal("invalid declaration produced a file")
			}
		})
	}
	t.Run("verified archive through both faces", func(t *testing.T) {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		w := tar.NewWriter(gz)
		if err := w.WriteHeader(&tar.Header{Name: "real-2.0.0/file", Size: 3, Mode: 0600}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("abc")); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(cargoHome, "registry", "cache", "index.crates.io-1949cf8c6b5b557f")
		if err := os.MkdirAll(target, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, "real-2.0.0.crate"), buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		lock := fmt.Sprintf(`version=4
[[package]]
name="demo"
version="0.1.0"
dependencies=["real"]
[[package]]
name="real"
version="2.0.0"
source="registry+https://github.com/rust-lang/crates.io-index"
checksum="%x"
`, sha256.Sum256(buf.Bytes()))
		if err := os.WriteFile(filepath.Join(dir, "Cargo.lock"), []byte(lock), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("[package]\nname='demo'\nversion='0.1.0'\n[dependencies]\nalias={package='real',version='=2.0.0'}"), 0600); err != nil {
			t.Fatal(err)
		}
		in := map[string]any{"path": dir, "ecosystem": "cargo", "cargo_weights": true}
		raw, _ := cliResult(t, isolated, 0, "scan", "--ecosystem=cargo", "--cargo-weights", "--json")
		for _, v := range [][]byte{[]byte(raw), callData(ctx, t, session, "list_deck", in)} {
			var env struct {
				Data struct{ Declarations []map[string]any }
			}
			if json.Unmarshal(v, &env) != nil || len(env.Data.Declarations) != 1 {
				t.Fatalf("missing declaration: %s", v)
			}
			row := env.Data.Declarations[0]
			if row["locked_version"] != "2.0.0" || row["size_status"] != "verified" || !reflect.DeepEqual(row["size"], map[string]any{"content_bytes": float64(3), "archive_bytes": float64(buf.Len())}) {
				t.Fatalf("wrong measurements: %s", v)
			}
		}
		in["out"] = "verified.html"
		callData(ctx, t, session, "render_deck", in)
		page, _ := cliResult(t, isolated, 0, "scan", "--ecosystem=cargo", "--cargo-weights", "--out=-")
		saved, err := os.ReadFile(filepath.Join(dir, "verified.html"))
		if err != nil || string(saved) != page || !strings.Contains(page, ">3 B</data>") || !strings.Contains(page, fmt.Sprintf("%d B compressed", buf.Len())) {
			t.Fatal("missing or inconsistent measured bytes")
		}
		if !bytes.Contains(saved, []byte("1 of 1 Card measured · 1 distinct crate version")) {
			t.Error("expected 1 of 1 Card measured · 1 distinct crate version")
		}
		ordinary, _ := cliResult(t, isolated, 0, "scan", "--ecosystem=cargo", "--json")
		if strings.Contains(ordinary, "content_bytes") || !strings.Contains(ordinary, `"lock_status":"not_read"`) {
			t.Fatal("measurement affected defaults")
		}
	})

}
