# SPEC — depdeck v1

Frozen v1 technical contract. Claims are checkable against code. Index of why: [DECISIONS.md](DECISIONS.md). Successor ADRs 0016–0021 and 0027 update the original decisions for v1. Changing a marked claim requires changing the cited ADR first.

## Non-goals

v1 does not implement: GitHub enrichment; workspace walk; `--flavor=ai` runtime (flag errors); `depdeck serve`; MCP `audit` / `search_deck` / `compare_decks`; private-registry auth; transitives, `peerDependencies`, or `bundledDependencies` on the Deck. The root `package-lock.json` may supply `resolved_version` for direct dependencies only; other lockfile formats are not read. The registry selects a version that matches the declared npm range. MCP `render_html` was not implemented; the additive `render_deck` tool uses the canonical renderer.

Requires ADR-0002, ADR-0005, ADR-0007, ADR-0011, and DECISIONS.md v2 to change.

## Package map

| Package | Responsibility |
|---------|----------------|
| `pkg/types` | Shared Dependency, FetchError, Envelope, Check types |
| `pkg/cache` | On-disk HTTP cache |
| `pkg/parser` | Root `package.json` Roster and direct versions from supported `package-lock.json` formats |
| `pkg/registry` | npm fetch, range selection, semaphore 8, cache-aware |
| `pkg/stats` | Rarity, Chaos, Check flagging |
| `pkg/flavor` | `rule` / `none`; `ai` is an error |
| `pkg/render` | HTML bytes from Dependencies |
| `internal/pipeline` | parse → fetch → stats → flavor |
| `internal/cli` | `scan`, `check`, `doctor`, flags, exit codes |
| `internal/mcp` | `list_deck`, `get_card`, `check_deck`, `render_deck` |
| `cmd/depdeck` | Wiring only |
| `pkg/render/templates/` | deck.html, embedded via go:embed |
| `testdata/` | Fixture npm responses |

`internal/pipeline` has no `os.Stdout`, `flag.Parse`, or `os.Exit`. Requires ADR-0001 to change.

## Runtime flow

`depdeck scan [path]` executes:

  1. Parse     internal/cli reads <path>/package.json via pkg/parser
  2. Cache     pkg/cache checks for cached npm responses
  3. Fetch     pkg/registry fetches uncached deps, bounded at 8 concurrent
  4. Stats     pkg/stats.Apply computes Rarity, Chaos per dep
  5. Flavor    pkg/flavor.Apply fills SpecialMove, FlavorText, FlavorSource
  6. Render    pkg/render.Render writes deck.html (unless --json)

`depdeck check [path]` is identical through step 5, then evaluates
pkg/stats.Flagged and exits 1 if any dependency is flagged.

Both CLI and MCP call the same pipeline. See ADR-0001.

## Core types

Checkable against `pkg/types`. JSON names:

- Dependency: `name`, `version` (always declared range/exact), `resolved_version` (omitempty), `tag`, `weekly_downloads` (omitempty), `rarity` (omitempty), `chaos` (omitempty; Go representation is *float64 so omitempty distinguishes unknown from zero.), `last_publish` (omitempty), `license` (omitempty), `flavor_text` (omitempty), `special_move` (omitempty), `flavor_source` (omitempty), `errors` (omitempty).
- No `stars` or `issues` fields.
- `tag`: `dependencies` | `devDependencies` | `optionalDependencies`.
- `rarity`: `Common` | `Rare` | `Epic` | `Legendary` or omitted.
- `flavor_source`: `rule_full` | `rule_name_only` or omitted.
- FetchError: `source`, `kind`, `detail`. `source` is always `"npm"` in v1. `kind` uses the Go type `FetchKind` and encodes as one of these JSON strings: `not_found`, `timeout`, `rate_limit`, `network`, or `parse`.
- Empty Rarity is not Common.
- Check data contains `pass`, `flagged`, `reason`, `policy`, and the full assessed `dependencies` list.
- Standalone MCP Card output contains npm facts and errors. It omits project-only `version`, `tag`, and `resolved_version`.
- Version matching uses `github.com/Masterminds/semver/v3` v3.5.0. Test supported npm range forms against npm behavior. Do not silently replace an unsupported range with `latest`.

Requires ADR-0001, ADR-0002, ADR-0003, ADR-0011.

## Envelope

Successful CLI `--json` and MCP results:

```json
{
  "schema_version": "1.1",
  "generated_at": "<RFC3339 UTC>",
  "generated_by": "depdeck x.y.z",
  "tool": "<name>",
  "data": {}
}
```

| `tool` (CLI) | `tool` (MCP) | `data` |
|--------------|--------------|--------|
| `scan` | `list_deck` | `{ "dependencies": [ Dependency, ... ] }` |
| `check` | `check_deck` | `{ "pass", "flagged", "reason", "policy", "dependencies" }` |
| (none) | `get_card` | one standalone Card, without project-only fields |
| (none) | `render_deck` | `{ "output", "cards", "bytes" }` for a generated HTML Deck |

`schema_version` is `"1.1"`, the first supported shipped baseline. The earlier documented MCP 1.0 shape was not shipped. Consumers check the major component only. JSON is not byte-identical across runs (`generated_at`). HTML must not contain `generated_at`.

`generated_by` and MCP `serverInfo.version` use the same application version. Go installs from a valid tagged depdeck module report the semver version without its leading `v` (for example, module `v1.1.0` reports `1.1.0`). Release linker versions remain authoritative; local or unverified builds report `dev`. The published v1.0.0 Go module binary predates this normalization and reports `depdeck v1.0.0` and MCP version `v1.0.0`.

Requires ADR-0008 to change.

## CLI surface

Commands: `scan [path]`, `check [path]`, `doctor`, and `mcp`. Path is optional for `scan` and `check`. Without it, use the current directory and read its `package.json`. A supplied path can name `package.json` or its directory. A missing or invalid manifest returns exit `2`. `doctor` reports the embedded Go runtime, compares the running executable with the `depdeck` command on the process's PATH, and checks the cache directory. These local diagnostics are advisory. They do not contact npm, write files, create the cache directory, or change permissions. Windows ACL permissions are not inspected. `depdeck --version` and `depdeck version` print the build version. `depdeck mcp` starts the stdio MCP server and takes no arguments.

Flags for `scan` and `check`: `--json`, `--flavor` (default `rule`), `--no-cache`. `scan` also accepts `--out` (default `deck.html` next to that `package.json`; `-` writes HTML to stdout).

- `--json`: envelope on stdout; no HTML file.
- Default `scan`: write HTML; one line on stderr `Wrote <path> (N cards)`, where `<path>` is the output file.
- Plain `check` writes one human-readable verdict line to stdout. `--json` carries the stable reason codes. Fetch warnings go to stderr.
- No `--both`.
- `--flavor=ai`: exit `2`; stderr contains `ai` and `v1.1`; no rule Flavor; no HTML.

Exit codes: `0` success / check pass; `1` check flagged; `2` usage or `--flavor=ai`; `3` check when every Dependency has fetch Errors.

Requires ADR-0001, ADR-0005, ADR-0006, ADR-0010, ADR-0019, ADR-0021.

## MCP surface

Tools: `list_deck`, `get_card`, `check_deck`, and `render_deck`. Use the official Go SDK v1.8.0 and explicit `inputSchema`. `flavor` enum is `rule` | `none` (`ai` is schema failure, not runtime fallback). The minimum Go version is `1.26.11` per ADR-0023.

- `list_deck`: `{ path, tag?, flavor? }`
- `get_card`: `{ name, flavor? }` — npm only; no Roster path
- `check_deck`: `{ path }`
- `render_deck`: `{ path, out?, flavor? }` — writes the canonical HTML Deck to a new `.html` file under the project; `out` defaults to `deck.html` and existing files are never overwritten.

The CLI and MCP use the same pipeline. MCP project paths follow the caller's working directory. Standalone Card responses omit `version`, `tag`, and `resolved_version`.

`isError` is used for invalid arguments, assessment failures, or output failures. npm 404 / 429 / timeout / all-fetch-failed remain successful assessments with `errors` on Dependencies.

Descriptions:

- `list_deck`: List assessment data for direct dependencies in a project's root package.json. Use path for the project directory or manifest, tag to select one dependency group, and flavor to choose rule or none. Results include Fetch errors when npm data is unavailable.
- `get_card`: Look up facts for one public npm package by name, such as react or @scope/package. Use flavor to choose rule or none. Call list_deck to check project membership. If npm data is unavailable, the Card includes a Fetch error.
- `check_deck`: Evaluate direct dependencies against the default publish-age and license-declaration policy. Returns the verdict, policy, flagged dependencies, and assessed dependencies with any Fetch errors. Chaos reflects publish age, and Rarity reflects weekly downloads. Use a vulnerability scanner for security findings.
- `render_deck`: Create a self-contained Pixel Archive HTML Deck from a project's direct dependencies using depdeck's canonical renderer. Use when the user wants the visual Deck, rather than recreating HTML from assessment data. This may contact npm. Writes a new .html file under the project directory and never overwrites an existing file; out is an optional relative path and defaults to deck.html. Returns the relative output path, Card count, and byte size.

Requires ADR-0007, ADR-0003, ADR-0005, ADR-0021, ADR-0025.

## Check policy

Returned as `data.policy`. v1 defaults:

| Field | Value | Flag when |
|-------|--------|-----------|
| `chaos_score_max` | `0.5` | Chaos greater than 0.5 |
| `age_years_max` | `null` | not enforced |
| `require_license` | `true` | license empty after successful fetch |
| `fail_on_fetch_errors` | `false` | never flag solely for fetch errors |

Degraded Cards (non-empty `errors`) are not flagged for Chaos, age, or license.

Requires ADR-0010, ADR-0003.

## Parser

Reads the root `package.json` and, when available, the adjacent root `package-lock.json`. Rejects manifest files larger than 4 MiB. Reads at most 64 MiB of lockfile data. Ignores `workspaces` and nested manifests. Emits directs from `dependencies`, `devDependencies`, `optionalDependencies`, in Tag order and sorted by name within each Tag. Skips `peerDependencies` and `bundledDependencies`. Duplicate name: first Tag in order `dependencies`, `devDependencies`, `optionalDependencies`. Supports npm package-lock formats 1, 2, and 3; other formats and lockfile errors leave `resolved_version` empty and do not prevent parsing the manifest. Only exact root entries for manifest dependencies can populate `resolved_version`; nested/transitive entries never add Cards or set a direct version. `version` is always the declared string. See [ADR-0027](adr/0027-direct-lockfile-version-enrichment.md).

Requires ADR-0002, ADR-0011.

## Registry

For npm metadata, select `dist-tags.latest` only when it is published and satisfies the declared range. Otherwise select the highest matching stable version. A prerelease is selected only when `latest` explicitly names it and the range allows it under npm's same major, minor, and patch rule. Read `license` and `last_publish` from the selected version; `last_publish` means its publish time at assessment, not the document modification time. Preserve the declared version in `version` and any lockfile pin in `resolved_version`. The registry lookup neither uses nor sets `resolved_version`. Unsupported declarations produce npm `parse` errors; no match produces npm `not_found`.

Stream successful npm metadata JSON and retain only the fields used for version selection, license, and last_publish. Bound the bytes read from a metadata response to 128 MiB and the retained metadata document to 32 MiB. Bound downloads response bodies to 256 KiB. Classify non-200 responses by status without reading their bodies. A 304 refreshes a valid stale metadata entry. Reject cross-origin and scheme-changing redirects, and allow at most ten same-origin redirects.

Requires ADR-0017, ADR-0004.

## Stats

Weekly downloads → Rarity: `>=10000` Legendary, `>=5000` Epic, `>=1000` Rare, else Common (successful fetch only). A valid zero is present as `weekly_downloads: 0`. An unknown count is omitted. Failure to fetch or parse downloads degrades the Card; unknown values are not zero.

Chaos from last npm publish vs now: within 2 years `0.0`; within 5 years `0.6`; older or missing last-publish on successful fetch `1.0`. Omitted on degraded Cards.

Requires ADR-0009, ADR-0010.

## Flavor

Modes: `rule` (default), `none`. Mode `ai` returns an error whose message contains `ai` and `v1.1`. CLI maps that to exit `2`. No silent `rule` fallback.

`rule` + `len(errors) > 0` → `flavor_source` `rule_name_only` (name hash). Else `rule_full` (name + stats). Zero downloads is not degraded. `none` clears `flavor_text`, `special_move`, and `flavor_source`. Templates do not mention GitHub issues.

Requires ADR-0005.

## Render

One self-contained HTML file. `html/template` only. No `template.HTML` / `template.JS` on fetched strings. Filter `<script>` is a static template string. Same Dependency slice (stable sort by `name`) → identical bytes. No timestamps or random IDs. Default path: `deck.html` next to scanned `package.json`. Target under 150 KB uncompressed for 47 Cards. No `depdeck serve`. Card artwork uses a small exact-name catalog of reviewed local SVG symbols and a deterministic, original pixel-art fallback; artwork is decorative, independent of Rarity, and never selected by keyword. No runtime asset requests.

Requires ADR-0006 and ADR-0026.

## Cache

Root: `os.UserCacheDir()/depdeck/` unless overridden. One file per package: filename `sha256(source + ":" + name + ":" + ttl_class)`. Value JSON `{etag, status, fetched_at, body}`. Read encoded metadata entries up to 48 MiB and downloads entries up to 384 KiB. Oversized or malformed cache entries are misses.

TTL: 200+body 24h; 304 resets 24h; 404 1h. Do not cache 429, 5xx, timeouts, network errors. `--no-cache` skips reads and writes. `check` in CI reads cache. Tests never use the real user cache dir. Cache is keyed by package name, not project.

Requires ADR-0004.

## Test seam

One seam: `pipeline.Run` and `pipeline.Check` return `[]Dependency` / `CheckData`. Tests inject fixture HTTP and a temp cache. Assert observable JSON, Check pass/flagged/policy, HTML bytes/escaping/path, CLI exit codes, MCP `isError` vs `errors`. Tests never dial `registry.npmjs.org` or `api.npmjs.org`.

Parser negative: `testdata/workspace/` root vs nested `package.json` — only root Roster names.

Render: call `Render` twice; `bytes.Equal`.

`doctor` tests override the cache base and assert that diagnostics do not create
it or call the registry. Permission wording is tested for Unix, Windows, and
other platform cases; Windows ACLs are not inferred from portable mode bits.

Requires ADR-0001, ADR-0004, ADR-0006, ADR-0011.
