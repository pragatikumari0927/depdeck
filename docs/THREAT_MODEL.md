# Threat model

## Scope

Depdeck accepts a local `package.json`, reads local cache data, calls the public npm registry, and writes JSON or self-contained HTML. The CLI and stdio MCP server share an assessment pipeline. Depdeck does not install packages or execute package scripts.

### Cargo declaration inventory

Explicit Cargo requests select one local package before initializing npm.
Treat TOML as untrusted. Bound the file, declaration count, projected fields
and HTML. Open the regular manifest through the selected directory handle.
Never follow declared paths or Git sources, invoke Cargo or execute build
scripts. Default requests skip the lockfile and all registry caches. Return source kinds
without Git URLs, paths or raw TOML diagnostics. Reports still contain local
package names, aliases and requirements. Handle them as project data.

Only explicit Cargo weights permit bounded reads of adjacent Cargo.lock
and local public crates.io cache files. The operator controls the cache
root. Never take cache paths from a tool request or project file. A caller
can learn whether an exact public archive is locally available. Treat the
lockfile as untrusted. A checksum match establishes consistency with that
file, not independent publisher authenticity. Hash the same bounded
bytes that will be parsed. Reject invalid, linked and unsafe archive entries,
truncated streams and over-budget inputs. Do not extract or download.
See [limits](SPEC.md#optional-direct-crate-measurements). Reports include
user-supplied display labels. Avoid sensitive information in these titles.

Use the same HTML escaping, CLI alias checks and exclusive MCP output
creation as npm. The selected directory and filesystem are operator inputs.
Local paths on mounted storage may still depend on the operating system's
network filesystem. The reader cannot guarantee an immutable snapshot while
another process edits a file in place.

[GitHub enrichment](SPEC.md#github-enrichment) is an explicit network
boundary. Treat npm repository declarations as untrusted. Only a validated
owner and repository may select the path under `https://api.github.com/repos/`.
Reject redirects and private or mismatched responses. Keep fixed diagnostics
and source-specific cache entries. A package's declaration can be stale or
misleading even when the public repository exists. Stars convey no security
judgment.

## Assets and boundaries

- User files and local cache data must remain private and intact.
- Registry data must not control local command execution or escape the output document.
- CLI and MCP output must represent incomplete data clearly.
- npm assessments may contact public npm and, with explicit opt-in, the public GitHub API. Treat responses from both as untrusted. Cargo inventory makes no registry requests.
- The filesystem boundary includes manifests, lockfiles, caches, local crate archives and the requested output path. Local files may be malformed or hostile.

## Threats and controls

ADR-0012 locks five threats and their mitigations. Keep each threat covered:

| Threat | Control | Evidence |
|---|---|---|
| Prompt injection through package descriptions | Ignore descriptions, strip control characters from license text, and report fixed transport diagnostics. | [Registry regressions](../pkg/registry/registry_test.go), [Flavor implementation](../pkg/flavor/rule.go) |
| Stored XSS in the HTML deck | Escape interpolated values with `html/template`, including names in Package weight. Use a static script and self-contained assets. | [Renderer tests](../pkg/render/render_test.go), [Deck template](../pkg/render/templates/deck.html) |
| Secret leakage through MCP configuration | Keep credentials out of configs. The product has no private-registry authentication. | [Read-only CI secret scan](../.github/workflows/test.yml), [security policy](SECURITY.md) |
| Cache poisoning | Hash per-package cache keys, enforce TTLs, validate cached bodies, and cache only successful or not-found responses. | [Cache tests](../pkg/cache/cache_test.go), [registry tests](../pkg/registry/registry_test.go) |
| Cache directory metadata exposure | Create missing cache directories with mode 0700 on Unix-like systems and use restrictive temporary cache files. Preserve existing directories. | [Cache permission tests](../pkg/cache/cache_permissions_unix_test.go) |
| MCP output used as agent instructions | Return typed data and fixed operational diagnostics. Keep package fields non-authoritative. | [MCP adapter tests](../internal/mcp/mcp_test.go), [stdio process tests](../cmd/depdeck/main_test.go) |
| Oversized or deeply nested manifest | Require a regular file and JSON object. Bound manifest reads to 4 MiB. | [Parser tests](../pkg/parser/parser_test.go), [process tests](../cmd/depdeck/main_test.go) |
| Workspace discovery reads outside the selected root or expands too far | Use root-relative handles, verify entry type and identity, exclude links and junctions, and cap discovery and output. Validate the selected manifests before registry work. | [Workspace parser tests](../pkg/parser/workspaces_test.go), [Workspace CLI tests](../internal/cli/workspaces_test.go) |
| Oversized, malformed, or slow registry response | Bound bodies, timeouts, and concurrent requests. Validate metadata and counts before applying facts. Omit invalid unpacked sizes from Cards and the Package weight ranking. | [Registry fixture tests](../pkg/registry/registry_test.go), [size validation tests](../pkg/registry/unpacked_size_test.go) |
| Redirect to an untrusted host | Restrict redirect origin and hops. Keep redirect URLs out of Fetch error details. | [Registry redirect tests](../pkg/registry/registry_test.go) |
| Cache file exhausts memory or supplies invalid data | Check file type, encoded size, decoded body size, entry structure, and freshness. | [Cache limit and corruption tests](../pkg/cache/cache_test.go) |
| Package data injects HTML or terminal control sequences | Escape template values and quote package names in CLI warnings. | [Renderer tests](../pkg/render/render_test.go), [CLI tests](../internal/cli/cli_test.go) |
| MCP peer sends an oversized frame or invalid arguments | Limit inbound frames to 16 MiB and validate tool arguments against explicit schemas. | [Stdio process tests](../cmd/depdeck/main_test.go) |
| CLI output overwrites a project input | Protect the selected manifests and root lockfile path. Compare original and current file identities before assessment and before atomic replacement. | [Root scan tests](../internal/cli/cli_test.go), [workspace tests](../internal/cli/workspaces_test.go) |
| MCP Deck output escapes the project or replaces an existing file | Accept only a relative `.html` path, use `os.Root` to confine path resolution, and create with exclusive semantics. Do not create directories. | [MCP render path tests](../internal/mcp/render_deck_test.go) |

## Residual risks

The public registry can be unavailable or return incomplete data. Depdeck preserves
Fetch errors in an assessment where the contract allows it. Cache hashes identify
entries. They do not authenticate data. Newly created cache directories use mode
0700 on Unix-like systems, subject to the process umask. On Unix-like systems,
cache files use mode 0600
through `os.CreateTemp` and are atomically renamed. This reduces cross-user
cache-index visibility and blocks other users from planting or replacing entries
in newly created cache roots.

Existing cache directories are not chmodded, so their current permissions remain in
effect. On Windows, mode bits do not set ACLs; new directories and files inherit
the parent ACL. A same-user process, or another user with write access to an
existing shared cache root, can still replace or poison entries. Cache reads can
follow symlinks, and a writer with access can race the stat/open sequence.
Concurrent writers use unique temporary files and atomic replacement; the last
complete replacement wins. These controls do not defend against a process running
as the same user.

The invoking user and MCP host govern filesystem access. OS permissions and mounts determine whether a path resolves to a local or remote filesystem. The CLI protects the manifest and readable lockfile identities captured while parsing. It checks output directory identity again before atomic replacement. A concurrent writer can still change a path after the final check. The MCP renderer checks the destination before registry work, confines writes to the selected project and refuses existing targets. It checks for cancellation before creation and after syncing the new file. On failure it removes the output only if the directory entry still matches the file it created. If identity is unavailable, cleanup leaves the entry in place. The identity check and removal are separate operations, so a concurrent change can still race cleanup. A process crash during a write can leave a partial new file; an authorized local actor can also change project files concurrently. The declared version is preserved in output, so project owners should keep credentials out of manifest declarations.

Update this model when a new input, output, trust boundary, or network behavior is added. Link each new mitigation to a test or review check.
