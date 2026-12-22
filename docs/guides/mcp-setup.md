# Connect depdeck over MCP

[Model Context Protocol (MCP)](https://modelcontextprotocol.io/docs/getting-started/intro)
lets a coding agent discover and call tools. Depdeck uses **stdio**, short for
standard input and output. Your client launches `depdeck mcp` as a local
child process and exchanges MCP messages with it while the session is open.

Running `depdeck mcp` directly can look idle. It is waiting for protocol
messages, so use your client's MCP tool view to check the connection. Press
Ctrl+C if you started it manually. Depdeck needs no listening port or MCP
server URL. An assessment can look up package names in the public npm registry.
A saved HTML Deck from `depdeck scan` or MCP `render_deck` opens and filters
offline. Your coding client's own settings govern where it processes the tool
results.

`render_deck` writes a new HTML file inside the selected project when called.
It never replaces an existing file or creates directories. Review the output
path in the tool call; use the CLI if you need to choose a destination outside
the project.

## Install depdeck first

Choose a [v1.1.0 archive](https://github.com/pragatikumari0927/depdeck/releases/tag/v1.1.0),
install through [Homebrew](../../README.md#install-v110), or use a patched Go
toolchain. If you need Go, follow the
[official Go installation guide](https://go.dev/doc/install).

```sh
go version
go install github.com/pragatikumari0927/depdeck/cmd/depdeck@v1.1.0
```

The v1.1.0 server exposes `list_deck`, `get_card`, `check_deck`, and
`render_deck`. If your client still shows only the first three tools, it may
be launching the older v1.0.0 executable. Check the path in its `command`
setting and run that executable with `--version`. Point the client at the
updated executable and restart it. Review the scope before changing a
shared client configuration.

To build the latest source, follow the
[README source install](../../README.md#try-the-pixel-archive-from-main).
For [offline Cargo inventory](#read-a-cargo-package-offline) and custom
HTML titles, use a checkout that includes those unreleased changes.

`PATH` is the list of directories a process searches for executables. If
`depdeck --version` succeeds in your client's environment, continue to
[Codex](#codex-cli) or choose [another client](#other-coding-agents-and-editors).
If you installed with Go and the command cannot be found, use the platform
steps below.

### Native Windows (PowerShell)

```powershell
$depdeckBin = go env GOBIN
if (-not $depdeckBin) {
    $depdeckGoPath = ((go env GOPATH) -split ';', 2)[0]
    $depdeckBin = Join-Path $depdeckGoPath 'bin'
}
$depdeckExe = Join-Path $depdeckBin 'depdeck.exe'
$env:Path = "$depdeckBin;$env:Path"
depdeck --version
```

If you extracted an archive, use its actual directory for `$depdeckBin`.
Native Windows clients need the Windows executable. Set the path explicitly
if an IDE started earlier cannot see the updated `PATH`.

### WSL, Linux, and macOS

Run installation and setup from the environment that will launch the server.

- In **WSL**, install depdeck using Linux Go inside the distro. Use Linux paths
  when the MCP process runs there. For a Windows drive, a project path may
  look like `/mnt/c/path/to/project`.
- On **Linux**, use the Linux executable and POSIX paths such as `/home/…`.
- On **macOS**, use the macOS executable and POSIX paths such as `/Users/…`.
  If you use the published Homebrew install, `command -v depdeck` gives its path.

```sh
depdeck_bin="$(go env GOBIN)"
if [ -z "$depdeck_bin" ]; then
  depdeck_bin="$(go env GOPATH | cut -d: -f1)/bin"
fi
export PATH="$depdeck_bin:$PATH"
depdeck --version
```

If you extracted an archive, use its actual directory for `depdeck_bin`. These
PATH changes apply to the current terminal. Start your client from that
environment or use an absolute executable path. With a remote workspace or
WSL integration, check where the client launches the server before choosing
the executable and its project paths.

## Codex CLI

Run these commands to register depdeck and inspect the entry. The add command
writes to Codex's user configuration, normally `~/.codex/config.toml`
(`%USERPROFILE%\.codex\config.toml` on native Windows).

```sh
codex mcp add depdeck -- depdeck mcp
codex mcp list
codex mcp get depdeck
```

If the client cannot find `depdeck` on PATH, register the absolute executable
path resolved in the install step. If you already added the entry, remove
that entry first.

```powershell
codex mcp add depdeck -- "$depdeckExe" mcp
```

```sh
codex mcp add depdeck -- "$depdeck_bin/depdeck" mcp
```

If you used Homebrew or an extracted archive, substitute its absolute
executable path in the same command. Open a fresh `codex` session in your
project and enter `/mcp`. See [Verify the tools](#verify-the-tools) for the
expected inventory. The `list` and `get` commands inspect registrations.

For a trusted workspace-specific setup, add this table to the project's
`.codex/config.toml` and open Codex in that workspace. Choose a single scope
for depdeck to avoid conflicting entries.

```toml
[mcp_servers.depdeck]
command = "depdeck"
args = ["mcp"]
```

For the Codex IDE extension, open its gear menu, choose **MCP servers**, then
**Add server** and **STDIO**. Set the command to the executable and the argument
to `mcp`. Save and restart the extension. See the
[official Codex MCP guide](https://developers.openai.com/codex/mcp).

Remove a user entry with `codex mcp remove depdeck`, then run `codex mcp list`.
For the project-file option, remove only the `[mcp_servers.depdeck]` table.

## Generic stdio JSON

Use this example for clients that read an `mcpServers` object. Merge the entry
into the client's existing object. Set `command` to the executable and pass
each argument as its own array item. Choose `stdio` or **local command** if
the client asks for a transport.

```json
{
  "mcpServers": {
    "depdeck": {
      "command": "depdeck",
      "args": ["mcp"]
    }
  }
}
```

For an absolute path, replace only the `command` value. JSON needs escaped
Windows backslashes, for example `"C:\\path\\to\\depdeck.exe"`. In a terminal,
quote a path that contains spaces. Keep filesystem paths local to the
environment that runs the server.

## Other coding agents and editors

Use one of the following configurations, then open the client's MCP view or
a new session. Approve the resulting launch if your client prompts you to
trust the workspace or server. Other clients can use the same executable
and argument in their local stdio settings.

### Claude Code

From the project you want to assess, use **local** scope. Claude Code stores
this per-project registration in its personal configuration. A shared project
configuration uses `.mcp.json` and has its own approval prompt.

```sh
claude mcp add --transport stdio --scope local depdeck -- depdeck mcp
claude mcp list
claude mcp get depdeck
```

Open a Claude Code session in that project and enter `/mcp`. Remove the local
entry from the same project with `claude mcp remove --scope local depdeck`.
See [Claude Code MCP configuration](https://code.claude.com/docs/en/mcp).

### Cursor

Add the [generic JSON entry](#generic-stdio-json) to `.cursor/mcp.json` in
the project, or to `~/.cursor/mcp.json` for user scope. Confirm the server
is enabled in Cursor's customization controls and check its available tools
in the Agent panel. See [Cursor MCP configuration](https://cursor.com/docs/mcp).

### Grok Build CLI

The following adds a user-scoped server. For an approved project-local
configuration, add `--scope project` before `--` from the project directory.
Grok Build writes that entry to `.grok/config.toml`.

```sh
grok mcp add depdeck -- depdeck mcp
grok mcp list
grok mcp doctor depdeck
```

Remove the user entry with `grok mcp remove depdeck`. For a project entry,
remove its `[mcp_servers.depdeck]` table from the project file. See the
[official Grok Build MCP guide](https://docs.x.ai/build/features/mcp-servers).

### Hermes Agent

These commands edit and check the current Hermes profile's configuration
(`~/.hermes/config.yaml` for the default profile).

```sh
hermes mcp add depdeck --command depdeck --args mcp
hermes mcp list
hermes mcp test depdeck
```

For manual configuration, merge this entry under `mcp_servers` in that YAML.

```yaml
mcp_servers:
  depdeck:
    command: depdeck
    args: [mcp]
```

Remove it with `hermes mcp remove depdeck`. See the
[Hermes command reference](https://hermes-agent.nousresearch.com/docs/reference/cli-commands)
and [MCP configuration reference](https://hermes-agent.nousresearch.com/docs/reference/mcp-config-reference).

### GitHub Copilot in VS Code and Copilot CLI

In recent VS Code, run **MCP: Add Server** and choose **Command (stdio)**.
Enter `depdeck mcp` as the launch command and `depdeck` as the name. Choose
**Copilot Global** for user scope or workspace-root `.mcp.json` when offered.
The Copilot harness uses `mcpServers`. For its user file, `mcp-config.json`
under the Copilot home directory, use this entry. Set the command to an
absolute path if necessary.

```json
{
  "mcpServers": {
    "depdeck": {
      "type": "stdio",
      "command": "depdeck",
      "args": ["mcp"],
      "tools": ["list_deck", "get_card", "check_deck", "render_deck"]
    }
  }
}
```

This allowlist works with v1.1.0 and current source builds. If you still run
v1.0.0, omit `render_deck` from the list.

The older editor-managed `.vscode/mcp.json` uses a top-level `servers`
object. Use the client's current configuration destination and schema.
See [VS Code's MCP configuration reference](https://code.visualstudio.com/docs/agents/reference/mcp-configuration).

### Google Antigravity

In the Antigravity IDE, open the Agent panel's **… → MCP Servers → Manage MCP
Servers → View raw config**. Add the local server to `mcpServers`. The IDE
supports a global configuration at `~/.gemini/config/mcp_config.json` and a
workspace configuration at `.agents/mcp_config.json`. The same locations are
used by Antigravity CLI; open its interactive MCP manager with `/mcp`.

```json
{
  "mcpServers": {
    "depdeck": {
      "command": "depdeck",
      "args": ["mcp"]
    }
  }
}
```

On Windows, use the full path to `depdeck.exe` if the client cannot resolve
PATH. See the [official Antigravity MCP guide](https://antigravity.google/docs/ide-mcp).

### Qoder CLI and IDE

From the project directory, Qoder CLI adds a local-scoped stdio server by
default.

```sh
qoder mcp add depdeck -- depdeck mcp
qoder mcp list
```

Reload an already running CLI session with `/mcp reload`. Remove the local
entry with `qoder mcp remove depdeck`.

In Qoder IDE, open **Qoder IDE Settings → MCP → My Servers → + Add**. Choose
STDIO and enter command `depdeck` with argument `mcp`. The JSON shape is:

```json
{
  "mcpServers": {
    "depdeck": {
      "command": "depdeck",
      "args": ["mcp"]
    }
  }
}
```

See the [Qoder CLI guide](https://docs.qoder.com/cli/mcp-servers) and
[Qoder IDE guide](https://docs.qoder.com/user-guide/chat/model-context-protocol).

### OpenCode

Run this from the project that should use depdeck. OpenCode writes the entry
to the project configuration.

```sh
opencode mcp add depdeck -- depdeck mcp
opencode mcp list
```

For manual configuration, put this entry under `mcp.servers` in
`opencode.jsonc`:

```jsonc
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "depdeck": {
        "type": "local",
        "command": ["depdeck", "mcp"]
      }
    }
  }
}
```

Use `/mcps` in OpenCode to inspect or reconnect servers. See the
[OpenCode MCP guide](https://opencode.ai/docs/mcp-servers/).

### Kiro IDE

Enable MCP in Kiro settings, then run **Kiro: Open workspace MCP config
(JSON)** from the Command Palette. Add the entry under `mcpServers` in
`.kiro/settings/mcp.json`. The user-level file is `~/.kiro/settings/mcp.json`.
Kiro reconnects servers when you save the file. See the
[Kiro MCP configuration guide](https://kiro.dev/docs/mcp/configuration/).

### More desktop clients

| Client | Where to configure a local server |
| --- | --- |
| Claude Desktop | Open **Settings → Developer → Edit Config**. Merge the generic JSON entry in `claude_desktop_config.json` and restart the app. [Local server guide](https://modelcontextprotocol.io/docs/develop/connect-local-servers) |
| JetBrains AI Assistant | Open **Settings → Tools → AI Assistant → Model Context Protocol (MCP)**, add a server, choose **STDIO**, and provide its command configuration. Your organization may manage which servers you can add. [JetBrains guide](https://www.jetbrains.com/help/ai-assistant/mcp.html) |
| Zed | Choose **Settings → AI → MCP Servers → Add Server → Add Local Server**. Use command `depdeck` and argument `mcp`. Zed stores it under `context_servers`. [Zed guide](https://zed.dev/docs/ai/mcp) |
| Cline | In the extension's MCP Servers panel, open **Configure MCP Servers** and merge the generic entry in `cline_mcp_settings.json`. [Cline MCP guide](https://docs.cline.bot/mcp/mcp-overview) |
| Windsurf Cascade | The former Windsurf MCP documentation URL currently redirects to Devin Local documentation. Use the MCP settings in your installed version and confirm its current schema; this guide does not prescribe the legacy config path. [Former MCP docs URL](https://docs.windsurf.com/windsurf/cascade/mcp) |
| Devin Local | Merge the generic JSON entry in the project's `.devin/mcp_config.json`, or use the user config path for your platform. Run `devin mcp list` in the CLI to inspect the registration. [Devin MCP guide](https://docs.devin.ai/cli/extensibility/mcp/configuration) |

For any client configured by file, remove the `depdeck` entry from the scope
where you added it and reload the client. Keep the other server definitions.

## Copyable setup prompt

Paste this into a coding agent that can run terminal commands.

```text
Help me connect depdeck to my coding client as a local stdio MCP server.
Use depdeck's docs/guides/mcp-setup.md for setup. Identify my client and the
OS and environment where it launches child processes. Check Go, depdeck
--version, and the resolved executable path.

Show me the exact install or registration command and the config file and
scope it will change. Ask me before installing anything or writing a
persistent configuration. After approval, add only the depdeck entry.
Use the absolute executable if PATH is unavailable. Launch it with the
single argument mcp. Keep the existing server entries.

After reloading the client, confirm that list_deck, get_card, check_deck,
and render_deck appear in the server's tool list. Do not call the tools or
create a Deck during setup. Report the results, any step I must do in the
client, and how to remove the new configuration.
```

## Verify the tools

Look for these four tools under the `depdeck` entry. Some clients show a
server prefix before each name. The table shows the default npm behavior.
Use an absolute path to a project directory or its `package.json`.

| Tool | Required input | What it returns |
| --- | --- | --- |
| `list_deck` | `path` | Assessment of the root project's direct dependencies. Optionally supply `tag` or `flavor`. |
| `get_card` | npm package `name` | Public npm facts for one package, independent of any project. Optionally supply `flavor`. |
| `check_deck` | `path` | Default policy verdict, flagged and assessed dependencies, and any Fetch errors on their Cards. |
| `render_deck` | `path`; optional `out`, `flavor` | Writes the canonical self-contained Pixel Archive HTML and returns its relative path, Card count, and byte size. It defaults to `deck.html`, never overwrites an existing file, and keeps output inside the project. |

The npm tag values are `dependencies`, `devDependencies`, and
`optionalDependencies`. Flavor accepts `rule` and `none`.
Default npm calls use schema `1.1`. Check the major version of
`schema_version` and read `data` by shape.
The [output contract](../SPEC.md#envelope) explains the data shapes and
the [MCP contract](../SPEC.md#mcp-surface) lists the arguments.
For an empty Check, v1.1.0 and current source builds return `data.dependencies: []`.
The published `v1.0.0` release omits that field for empty Checks.

A project with `{}` in `package.json` can verify the project tools and create
an empty Deck without npm access. On a source checkout, run the repository's
offline tests to verify all four tool calls, including `get_card` and
`render_deck`, without relying on live npm.

```sh
go test ./cmd/depdeck ./internal/mcp -count=1
```

### Look up GitHub stars

This option is off by default. Use a source build that offers `github` in
the tool's input schema. Published v1.1.0 lacks this option. A lookup sends
the repository owner and name from npm metadata to GitHub without credentials.
Leave it off if you cannot share those names.

For example, ask your agent to check the project's development dependencies.

> Use depdeck’s `list_deck` with `tag` set to `devDependencies` and `github`
> set to true. Group packages by repository. Show missing counts separately
> and keep verified zeros. Do not write any files.

Here are the tool arguments. Replace the example path with your project path.

```json
{"path": "/home/me/atlas", "tag": "devDependencies", "github": true}
```

Only the selected group gets GitHub lookups. Read each entry in
`data.dependencies`. Several packages can share a repository. Count its
stars once if you report a total.

| Card field | Meaning |
| --- | --- |
| `github.stars` | Verified star count, including zero. |
| `github.error` | The lookup failed. Keep the npm facts. |
| `github.skipped` | No lookup was attempted. |
| No `github` field | No usable repository identity on this Card. |

With `github: true`, `list_deck` and `get_card` return schema `1.3` even
when no stars are available. For a saved Deck, call `render_deck` with
`path` and `github: true` and omit `tag`. Its reply still describes the
HTML file (schema `1.1`). `check_deck` does not accept `github`.
See [GitHub enrichment](../SPEC.md#github-enrichment) for the lookup rules.

### Read a Cargo package offline

Published v1.1.0 lacks Cargo support and custom titles. Point the client at
the executable built from this checkout and reload it. Check that
`list_deck` and `render_deck` offer `ecosystem` and `cargo_weights`.
Only `render_deck` offers `project_label`.

Call `list_deck` with the absolute path to one local package directory or
its `Cargo.toml`. Select a member directly if the workspace root has no
`[package]` table. Omit `tag` and `flavor`. Cargo stays offline, so leave
out `github` or set it to `false`. Setting it to `true` rejects the request
before reading the project. Both `get_card` and `check_deck` remain npm-only.

```json
{"path": "/home/me/atlas", "ecosystem": "cargo"}
```

Read `data.declarations` for one entry per declaration across all targets
(schema `1.6`). A crate can appear in multiple roles. This call skips the
lockfile and cache. It neither runs Cargo nor contacts a registry.

To create `cargo-deck.html` beside the manifest and request local crate
measurements, call `render_deck` with these arguments.

```json
{
  "path": "/home/me/atlas",
  "ecosystem": "cargo",
  "cargo_weights": true,
  "project_label": "Atlas"
}
```

If the file exists, choose a new relative `.html` path in `out` inside the
project. The result reports `data.output`, `data.cards` and the HTML file's
`data.bytes` (schema `1.1`). For npm or Cargo, `project_label` changes only
the HTML title. Use 1–256 UTF-8 bytes of nonblank text without control
characters. The label leaves the filename and package identity unchanged.

For sizes in JSON, add `"cargo_weights": true` to the `list_deck` example.
Measurements need an exact direct pin such as `=1.2.3`, a matching adjacent
`Cargo.lock` v4 entry and a cached public crate that passes checksum
verification. Neither tool downloads crates. For `size_status` of `verified`,
read `size.archive_bytes` for compressed bytes and `size.content_bytes`
for regular file contents. Keep measured zeros separate from `unavailable`.
For example, if one verified crate version appears in both Runtime and
Build, count two measured Cards and one entry in the weight ranking.
See the [Cargo inventory contract](../SPEC.md#cargo-inventory) for limits.

### Compare package sizes

The steps below apply to npm. For [Cargo](#read-a-cargo-package-offline),
use `data.declarations` and rank distinct pairs of `package` and
`locked_version` by verified `size.content_bytes`. Keep `size.archive_bytes`
separate. It measures the compressed local archive.

Published v1.1.0 predates package sizes. Point your client at a
[source build](../../README.md#try-the-pixel-archive-from-main) that includes
Package weight and reload the client.
For the same inputs as the root HTML **Package weight** panel, call
`list_deck` with the project's absolute `path` and omit `tag` to include
Runtime, Development, and Optional dependencies. This produces data without
writing a Deck.

1. Read `data.dependencies`. Count how many entries have `unpacked_size_bytes`
   out of all direct dependencies. Count zero as known. Report the remaining
   count as unavailable. If the tool fails, report the error instead.
2. Sort known sizes largest first, breaking ties by exact package name in
   ascending UTF-8 byte order. Report up to five names and their byte counts.
   Use this one result. A separate `get_card` lookup can select a different version.
3. If the user wants the HTML Deck, call `render_deck` with the same `path`.
   Its `data.bytes` measures the HTML file. Filtering Cards in the saved Deck
   leaves the ranking and coverage unchanged.

Each size covers one published package at the npm version depdeck selected
for the declared range. That version can differ from the lockfile's
`resolved_version`. Avoid inferring dependency tree size, installed disk
usage, bundle size, or potential savings from these values.

### Prompts to try

1. “Use depdeck's `list_deck` on the absolute path to this project's root.
   Summarize its direct runtime, development, and optional dependencies.
   Tell me which npm facts are unavailable.”
2. “Use depdeck's `get_card` for `react`. Explain its weekly downloads,
   Rarity, publish date, and license declaration.”
3. “Run depdeck's `check_deck` on the absolute path to this project's root.
   Explain which Cards triggered the default publish-age or license
   policy, and list incomplete npm lookups separately.”
4. “Use depdeck's `render_deck` on the absolute path to this project's root.
   Create the canonical Pixel Archive. If the default `deck.html` already
   exists, do not overwrite it; ask me to choose another relative `.html`
   path. Report the output path and Card count.”

Check flags assessed Cards with Chaos above `0.5` or a missing license
declaration after a successful lookup. Chaos reflects publish age and Rarity
reflects weekly downloads. A Fetch error means facts are missing. Use a
vulnerability scanner for security findings.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| Executable missing or `ENOENT` | Run `depdeck --version` where the client launches subprocesses. Use the absolute Windows or POSIX executable path. A GUI may have inherited an earlier PATH. |
| Server exits or the client waits for a URL | Select local stdio and check the executable and its single `mcp` argument. Inspect the client's MCP diagnostics. `scan` and `check` are one-shot CLI commands. |
| Looks idle in a terminal | The process waits for protocol messages. Start the tool from the MCP client and check the tool inventory there. |
| Server configured but tools missing | Check the scope, enable the server, review any trust or policy prompt, and start a new session or reload the client. |
| Project path or manifest error | Use an absolute directory or manifest path accessible to the server. Check Windows versus WSL paths. For `Cargo.toml`, set `ecosystem` to `cargo` explicitly. |
| Tool responds with Fetch errors | The connection worked. Check access to public npm and explain unavailable facts separately from policy flags. |
| Agent only accepts a remote URL | Use a client that launches stdio processes, or run `depdeck scan --json .` or `depdeck check --json .` in an accessible terminal. |
