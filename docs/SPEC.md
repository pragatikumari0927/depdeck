# SPEC — depdeck v1

Frozen v1 technical contract. Claims are checkable against code. Index of why: [DECISIONS.md](DECISIONS.md). Successor ADRs 0016–0021 and 0027 update the original decisions for v1. Changing a marked claim requires changing the cited ADR first.

The [Workspace Deck](#workspace-deck) adds a CLI-only opt-in to this contract.
The [dependency appendix](#dependency-appendix) is opt-in for root npm scans.
[GitHub enrichment](#github-enrichment) adds public repository stars by explicit request.

[Cargo inventory](#cargo-inventory) is opt-in on both faces. The npm flow and defaults below apply unless Cargo is selected.

## Non-goals

Current builds do not implement: `--flavor=ai` runtime (flag errors); `depdeck serve`; MCP `audit` / `search_deck` / `compare_decks`; private-registry auth; transitive traversal or treating peer and bundled declarations as direct Cards. The root `package-lock.json` may supply `resolved_version` for direct dependencies only; other lockfile formats are not read. The registry selects a version that matches the declared npm range. MCP `render_html` was not implemented; the additive `render_deck` tool uses the canonical renderer.

Requires ADR-0002, ADR-0005, ADR-0007, ADR-0011, and DECISIONS.md v2 to change.

## Package map

| Package | Responsibility |
|---------|----------------|
| `pkg/types` | Shared Dependency, FetchError, Envelope, Check types |
| `pkg/cache` | On-disk HTTP cache |
| `pkg/parser` | Root npm Roster, direct npm lockfile versions and explicit Cargo declarations |
| `pkg/registry` | npm fetch, range selection, semaphore 8, cache-aware |
| `pkg/stats` | Rarity, Chaos, Check flagging |
| `pkg/flavor` | `rule` / `none`; `ai` is an error |
| `pkg/render` | HTML bytes from npm assessments or Cargo declarations |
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

- Dependency: `name`, `version` (always declared range/exact), `resolved_version` (omitempty), `tag`, `weekly_downloads` (omitempty), `unpacked_size_bytes` (omitempty), `rarity` (omitempty), `chaos` (omitempty; Go representation is *float64 so omitempty distinguishes unknown from zero.), `last_publish` (omitempty), `license` (omitempty), `flavor_text` (omitempty), `special_move` (omitempty), `flavor_source` (omitempty), `errors` (omitempty).
- No top-level `stars` or `issues` fields. The GitHub contract adds
  an optional `github` object only to opted-in Cards.
- `tag`: `dependencies` | `devDependencies` | `optionalDependencies`.
- `rarity`: `Common` | `Rare` | `Epic` | `Legendary` or omitted.
- `flavor_source`: `rule_full` | `rule_name_only` or omitted.
- FetchError: `source`, `kind`, `detail`. Top-level `errors` entries use `source: "npm"`. The GitHub contract adds `source: "github"` only within `github.error`. `kind` uses the Go type `FetchKind` and encodes as one of these JSON strings: `not_found`, `timeout`, `rate_limit`, `network`, or `parse`.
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
| `scan` | `list_deck` | npm `{ "dependencies": [ Dependency, ... ] }` with optional `additional` or [Cargo inventory](#cargo-inventory) |
| `check` | `check_deck` | `{ "pass", "flagged", "reason", "policy", "dependencies" }` |
| (none) | `get_card` | one standalone Card, without project-only fields |
| (none) | `render_deck` | `{ "output", "cards", "bytes" }` for a generated HTML Deck |

The default `schema_version` is `"1.1"`, the first supported shipped baseline. The earlier documented MCP 1.0 shape was not shipped. Consumers check the major component only. JSON is not byte-identical across runs (`generated_at`). HTML must not contain `generated_at`.

`generated_by` and MCP `serverInfo.version` use the same application version. Go installs from a valid tagged depdeck module report the semver version without its leading `v` (for example, module `v1.1.0` reports `1.1.0`). Release linker versions remain authoritative; local or unverified builds report `dev`. The published v1.0.0 Go module binary predates this normalization and reports `depdeck v1.0.0` and MCP version `v1.0.0`.

Requires ADR-0008 to change.

## CLI surface

Commands: `scan [path]`, `check [path]`, `doctor`, and `mcp`. Path is optional for `scan` and `check`. Without it, use the current directory and read its `package.json`. A supplied path can name `package.json` or its directory. A missing or invalid manifest returns exit `2`. `doctor` reports the embedded Go runtime, compares the running executable with the `depdeck` command on the process's PATH, and checks the cache directory. These local diagnostics are advisory. They do not contact npm, write files, create the cache directory, or change permissions. Windows ACL permissions are not inspected. `depdeck --version` and `depdeck version` print the build version. `depdeck mcp` starts the stdio MCP server and takes no arguments.

Scan accepts `--ecosystem npm` (default) or [`--ecosystem cargo`](#cargo-inventory).

Flags for npm `scan` and `check`: `--json`, `--flavor` (default `rule`), `--no-cache`. `scan` also accepts `--include` for the root npm appendix, `--github` and `--out` (default `deck.html` next to that `package.json`; `-` writes HTML to stdout).

- `--json`: envelope on stdout; no HTML file.
- Default `scan`: write HTML; one line on stderr `Wrote <path> (N cards)`, where `<path>` is the output file.
- Plain `check` writes one human-readable verdict line to stdout. `--json` carries the stable reason codes. Fetch warnings go to stderr.
- File output may replace a previous Deck. Protect the input manifest and adjacent `package-lock.json`, `Cargo.toml` and `Cargo.lock`, including aliases. Reserve these adjacent paths even when absent. Check before assessment and again before atomic replacement. See [Workspace outputs](#outputs) for the additional member manifests.
- No `--both`.
- `--flavor=ai`: exit `2`; stderr contains `ai` and `v1.1`; no rule Flavor; no HTML.

Exit codes: `0` success / check pass; `1` check flagged; `2` usage or `--flavor=ai`; `3` check when every Dependency has fetch Errors.

Requires ADR-0001, ADR-0005, ADR-0006, ADR-0010, ADR-0019, ADR-0021.

## MCP surface

Tools: `list_deck`, `get_card`, `check_deck`, and `render_deck`. Use the official Go SDK pinned in [go.mod](../go.mod) and explicit `inputSchema`. `flavor` enum is `rule` | `none` (`ai` is schema failure, not runtime fallback). The minimum Go version is `1.26.12` per ADR-0023.

- `list_deck`: `{ path, tag?, flavor?, ecosystem?, cargo_weights?, github?, include? }`
- `get_card`: `{ name, flavor?, github? }` — public npm lookup with no Roster path
- `check_deck`: `{ path }`
- `render_deck`: `{ path, out?, flavor?, ecosystem?, cargo_weights?, project_label?, github?, include? }` — writes the canonical HTML Deck to a new `.html` file under the project; `out` defaults to `deck.html` for npm or `cargo-deck.html` for Cargo and existing files are never overwritten.

The CLI and MCP use the same pipeline. MCP project paths follow the caller's working directory. Standalone Card responses omit `version`, `tag`, and `resolved_version`.

`isError` is used for invalid arguments, assessment failures, or output failures. npm 404 / 429 / timeout / all-fetch-failed remain successful assessments with `errors` on Dependencies.

Descriptions:

- `list_deck`: List direct dependencies in a root package.json by default. Use tag for one npm group and flavor for rule or none. Results include npm Fetch errors. For offline Cargo.toml declarations across all targets, set ecosystem to cargo and omit tag and flavor. Set cargo_weights to true to verify exact direct pins and measure cached public crates without downloading. For npm, set github to true to request public stars for repositories declared by npm.
- `get_card`: Look up facts for one public npm package by name, such as react or @scope/package. Use flavor to choose rule or none. Call list_deck to check project membership. If npm data is unavailable, the Card includes a Fetch error. Set github to true to request public stars for repositories declared by npm.
- `check_deck`: Evaluate direct dependencies against the default publish-age and license-declaration policy. Returns the verdict, policy, flagged dependencies, and assessed dependencies with any Fetch errors. Chaos reflects publish age, and Rarity reflects weekly downloads. Use a vulnerability scanner for security findings.
- `render_deck`: Create a self-contained Pixel Archive HTML Deck in the project. npm is the default and may contact npm. Use project_label for an optional display title. For offline Cargo.toml declarations, set ecosystem to cargo and omit flavor. Set cargo_weights to true to measure verified local public crates. Use out for a new relative .html file. Defaults to deck.html for npm or cargo-deck.html for Cargo. Never overwrites a file. Returns relative path, Card count and byte size. For npm, set github to true to request public stars for repositories declared by npm.

Requires ADR-0007, ADR-0003, ADR-0005, ADR-0021, ADR-0025 and ADR-0038.

## Check policy

Returned as `data.policy`. v1 defaults:

| Field | Value | Flag when |
|-------|--------|-----------|
| `chaos_score_max` | `0.5` | Chaos greater than 0.5 |
| `age_years_max` | `null` | not enforced |
| `require_license` | `true` | license empty or entirely Unicode whitespace after successful fetch |
| `fail_on_fetch_errors` | `false` | never flag solely for fetch errors |

Degraded Cards (non-empty `errors`) are not flagged for Chaos, age, or license.

After removing control and format characters, treat a whitespace-only npm license
as missing. Preserve the remaining text of a nonblank declaration.

Requires ADR-0010, ADR-0003.

## Parser

Match npm manifest and lockfile keys exactly after decoding JSON escapes.
Ignore differently capitalized fields, including in workspace manifests.
For example, `Dependencies` cannot add to or clear `dependencies`, and
`Version` cannot supply a lockfile pin.

Reject duplicate direct dependency groups or duplicate package names within a
group after decoding JSON escapes. Workspace scans also reject repeated
`name` or `workspaces` keys. Names shared across groups keep the existing
Tag priority. These errors stop assessment before any registry requests.

A duplicate recognized lockfile header field or malformed JSON invalidates
all pins. For a well-formed table, omit just the affected pin for repeated
direct entries, duplicate or non-string versions, or whitespace-only versions.
Preserve nonblank strings exactly. For v2/v3 a present `link` must occur once
and be the literal `false` to allow a pin. Ignore `link` in v1. These rules
never change the declared version or remove a Card. See
[ADR-0039](adr/0039-unambiguous-npm-inputs.md).

Reads the root `package.json` and, when available, the adjacent root `package-lock.json`. Rejects manifest files larger than 4 MiB. Reads at most 64 MiB of lockfile data. Ordinary Scan, Check, and MCP ignore `workspaces` and nested manifests. The parser emits directs from `dependencies`, `devDependencies`, `optionalDependencies`, in Tag order and sorted by name within each Tag. Peer and bundled declarations stay outside the direct Roster. Duplicate name: first Tag in order `dependencies`, `devDependencies`, `optionalDependencies`. Supports npm package-lock formats 1, 2, and 3; other formats and lockfile errors leave `resolved_version` empty and do not prevent parsing the manifest. Only exact root entries for manifest dependencies can populate `resolved_version`; nested/transitive entries never add Cards or set a direct version. `version` is always the declared string. See [ADR-0027](adr/0027-direct-lockfile-version-enrichment.md).

Requires ADR-0002, ADR-0011.

## Cargo inventory

Cargo stays offline. Omit the GitHub option or set it to false. Reject
`--github` or `github: true` with Cargo before reading the project,
initializing caches, sending requests or writing output. A future Cargo
lookup needs a separate decision on repository identity, privacy, cache
rules, security and network limits.

[ADR-0038](adr/0038-offline-cargo-inventory.md) extends the npm defaults
only for explicit Cargo requests. The default reads **declarations only**.

- CLI `scan --ecosystem cargo [--cargo-weights] [--json | --out FILE] [path]`. Use a directory
  or its Cargo.toml. The default is the current directory. Write
  `cargo-deck.html` beside Cargo.toml unless given a .html destination or
  `-` for stdout. Keep the Scan streams, success line and atomic replacement
  checks. Protect both ecosystems' manifests and adjacent lockfiles, including
  aliases. Reject explicit --workspaces, --flavor and --no-cache.
- MCP list_deck and render_deck accept the same optional ecosystem enum
  (npm, cargo). Require path. For Cargo omit tag and flavor. Keep exclusive,
  confined MCP creation and the existing render result (schema 1.1,
  output, cards, bytes). Check and get_card remain npm-only.
- Parse one local package, never a virtual workspace. Do not search parents
  or descend into members. Read only regular Cargo.toml files up to 4 MiB.
  Limit each projected text field to 1,024 UTF-8 bytes and reject control
  characters. Never initialize npm, contact registries, follow declared
  sources or execute project code. Only explicit weight requests may read
  the adjacent lockfile and local public archive cache. Reject invalid TOML, duplicate keys,
  malformed dependency shapes and more than 256 declarations. Invalid input
  or failed output returns CLI 2 or MCP failure. Empty inventory succeeds.
- At the package root and under targets, editions 2015 (also the default),
  2018 and 2021 accept `dev_dependencies` and `build_dependencies`. The
  hyphenated table takes precedence in the same scope. Reject underscore
  spellings for 2024 or when the edition cannot be established locally.
- Allow at most one string selector (`branch`, `tag` or `rev`) and only on
  a Git dependency. Reject `:`, `/`, `\` and `@` in decoded package names,
  dependency keys, renamed crate names, package versions and dependency
  requirements. Do not echo rejected values or evaluate ranges.
- Emit one Card per declaration, sorted by normal, dev, build, then target
  (unconditional first) and local name in ascending UTF-8 order. Include
  target-specific tables independent of host and optionality. No activation,
  semantic range evaluation, version selection or claim of installation.
- CLI scan and MCP list_deck retain their tool names and envelope. Cargo
  data uses schema 1.6 with ecosystem "cargo", package {name, version?},
  lock_status "not_read", weights_requested false and declarations (empty
  array when none). Each entry contains name (local), package (declared
  package or local name), role, target? (selector), requirement? (verbatim),
  optional? (omit if inherited and unspecified), source_kind (registry, path,
  git, alternate_registry or workspace), pin_status "not_assessed" and
  size_status "not_requested". Do not expose paths, URLs or credentials.
- Render the same offline HTML through both faces, up to 2 MiB before any
  output. Filter by role and show target scope, source and optionality.
  The Cargo Atlas counts all declarations by role. Display normal as Runtime,
  dev as Development and build as Build. Optionality and target are separate.
  Keep totals fixed when filtering. Do not apply npm Tags, Rarity, Flavor,
  Chaos or policy verdicts to crates. Existing npm schemas stay unchanged.

### Optional direct crate measurements

- Only CLI Cargo Scan with `--cargo-weights` and Cargo list_deck or render_deck
  with `cargo_weights: true` opt in. Reject true for npm. Keep schema 1.6
  for Cargo inventory. Set weights_requested true. Set lock_status to
  `read` for a supported lock with a matching root, otherwise `unavailable`.
- Read only an adjacent regular Cargo.lock v4 up to 4 MiB and 16,384
  packages. Require a unique source-free root matching the package name
  and version. Match a direct edge by package name (including renames),
  exact stable `=M.m.p`, unambiguous lock identity, canonical public
  crates.io source and a 64-digit hexadecimal SHA-256. Reject ambiguous
  names, duplicates, ranges and unverifiable pins. Use only ASCII public
  crate names of 1–64 letters, digits, underscores or hyphens for lookup.
- A matched declaration has pin_status `matched` and locked_version.
  Otherwise pin_status is `unavailable` and locked_version is absent.
  A verified archive adds size_status `verified` and
  `size: {archive_bytes, content_bytes}` (nonnegative integers). Measure
  compressed .crate bytes and uncompressed regular file contents separately.
  Missing, corrupt, over-budget or unsupported evidence gives size_status
  `unavailable` with no size object. Preserve measured zero. These are
  local consistency checks against project-supplied checksums.
- Use local public cache files under absolute CARGO_HOME (default .cargo
  in the user home) only. No downloads or extraction. Verify before
  decompression. Limit each compressed file to 16 MiB and its expanded
  tar stream to 128 MiB and 16,384 entries. Share 64 MiB compressed and
  256 MiB expanded budgets per request in declaration order. At most two
  measurements run concurrently per process. Reject unsafe archives.
- Rank up to five distinct measured package/version pairs across all
  declarations by content bytes descending, then package and version in
  UTF-8 order. Show compressed sizes separately. Preserve every Card and
  report coverage. No transitive, installed or compiled size is inferred.

## HTML project label

`scan --project-label TEXT` (HTML only, including npm workspaces) and
`render_deck` input `project_label` set the escaped display title. Use 1–256
UTF-8 bytes, no control characters or blank labels. Do not infer labels
from local paths. Preserve the Cargo package name and version separately.
Without a label retain the original heading. Never use labels in assessments,
cache keys, lookups, policy, filenames or structured results.
## Dependency appendix

[ADR-0034](adr/0034-opt-in-dependency-appendix.md) accepts root peer and
bundled declarations only. Published v1.1.0 does not include this option.

- Use `scan --include peer`, `--include bundled` or one comma-separated
  pair in either order. Reject an empty, repeated or unknown selection,
  including `transitive`. Reject the option on Check, with `--workspaces`
  or with `--ecosystem cargo`.
- MCP `list_deck` and `render_deck` accept optional `include`, an array of
  one or two unique strings from `peer` and `bundled`. A list Tag filter
  applies only to direct Cards. The appendix describes the entire root.
  Reject `include` with Cargo before reading the project or writing output.
- Without a selection, ignore these declarations, omit `additional` and
  preserve default HTML. Read the selected fields from the same 4 MiB
  manifest snapshot as the Roster. Never assess appendix rows, follow
  their values as paths or URLs, or add registry or cache requests.

### Declaration rules

1. Emit one `peer` row per valid `peerDependencies` name and string range.
   Read `peerDependenciesMeta[name].optional`. An absent flag means false.
   For invalid metadata, keep the range, omit `optional` and warn. Metadata
   alone creates no peer.
2. Accept `bundleDependencies` and `bundledDependencies`. Arrays name
   packages. True selects the keys in `dependencies` only. False selects
   none. Compare normalized sets when both spellings occur. If they differ,
   warn and omit bundled rows. Ignore duplicates within a set. Use the
   direct Roster's winning declaration if present. Keep unmatched names
   with no version and warn. Do not infer versions from peers or lockfiles.
3. Use the supported npm name validation. Skip invalid names and invalid
   peer requirements. Omit bundled requirements containing control
   characters. Report malformed selected fields and entries with fixed
   warnings. Keep valid rows from the same category. Preserve overlap
   across roles and the direct Roster. Sort peers before bundled entries,
   then by exact name in ascending byte order.

### Output and limits

Scan JSON and `list_deck` add `data.additional` only on opt-in. Keep
schema `1.1` by default and `1.3` with GitHub enrichment. Only direct Cards
can trigger GitHub lookups. Example for an optional peer with no bundled declarations:

```json
{
  "entries": [
    {"kind":"peer","name":"@demo/host","declared_version":"^2","optional":true,"source":"package.json"}
  ],
  "coverage": {"peer":"complete","bundled":"complete"},
  "warnings": []
}
```

Use arrays even when empty. Coverage contains only requested categories.
A missing declaration group is complete and empty. A warning makes that
category `partial`. Warnings are deduplicated strings. Omit empty
`declared_version` values. Only peers carry `optional`. No appendix rows
have a Tag, Rarity, Chaos, Flavor or Check outcome.

Limit the combined entries to 2,000 and each bundle set to 2,000 names.
Enforce the row limit before assessment. Cap the complete opt-in HTML at
512 KiB (524,288 bytes), measured after escaping. This byte cap does not
apply to JSON or ordinary Decks. On overflow return CLI exit 2 or an MCP
tool error without partial stdout, target creation or replacement. Keep
existing file protections. Warnings alone do not fail the request.

Show the declarations in keyboard-accessible disclosure sections below the
Cards. Preserve Atlas totals and direct filters. The Scan success message
and `render_deck` metadata count only direct Cards. Report the full HTML
byte count. The existing workspace and default size contracts still apply.

## Workspace Deck

[ADR-0031](adr/0031-opt-in-npm-workspace-deck.md) defines this additive CLI
mode. Ordinary Scan, Check, and MCP use the root-only contract above.

### Activation and discovery

- Only `depdeck scan --workspaces [path]` enables discovery. An absent or false
  flag keeps ordinary Scan behavior, including ignoring the `workspaces` field
  even when its value has the wrong type. Check and all MCP tools keep their
  current inputs and behavior. The selected directory is the root for this
  scan, even if it is itself a member of another project. Never search upward.
- Opt-in accepts a root directory or its `package.json`. Read only that
  manifest's `workspaces`. An absent field or empty array means zero members.
  Otherwise require an array of strings. Reject null and object-form declarations.
- Support slash-separated relative literal directory paths and at most one
  whole-segment `*` per pattern, such as `packages/*`. An optional leading
  `./` and a single trailing slash are allowed. Match literal segments against
  on-disk names case-sensitively. `*` matches one non-hidden directory segment.
  Reject empty, `.` and `..` segments after normalization, absolute paths,
  backslashes, volume-qualified paths, control characters, `?`, bracket or
  brace expressions, leading `!`, extglobs, and `*` outside its own segment.
  Reject platform-invalid paths. Exclude `node_modules`, `.git`, `.hg`, and
  `.svn` case-insensitively at any depth. A literal segment naming one of
  those directories is invalid. Glob expansion skips them.
- A literal must select a directory with a readable regular `package.json`.
  A glob can match zero members. A matched directory with no `package.json`
  contributes no member. Fail if a selected manifest exists and is unreadable
  or invalid. Ignore members' own `workspaces` fields. Deduplicate repeated
  matches by normalized path. Reject distinct paths that name the same
  directory. The caller-selected root directory may itself be an alias.
  Once opened, use it as the filesystem boundary. Read relative to that
  handle. Reject links and junctions in selected paths below the root,
  including manifest files. Keep reads confined during concurrent changes.
- The root and every member must be JSON objects and follow the existing
  direct-dependency rules. An omitted `name` or an empty string has no label.
  A present `name` must be a string. Validate nonempty names with depdeck's npm
  name validator.
  Reject duplicate nonempty member names. The root name is a Deck label and
  does not enter the member-name index.

### Limits and failure handling

| Per Workspace Deck | Maximum |
|--------------------|--------:|
| Declared patterns, counting duplicates | 32 |
| UTF-8 bytes per declared pattern and per normalized member path | 512 |
| Segments per normalized path, counting a wildcard as one | 8 |
| Directory entries examined, counting repeated reads | 4,096 |
| Distinct members, excluding root | 32 |
| Bytes of each manifest | 4 MiB |
| Combined bytes of root and member manifests | 8 MiB |
| Direct Cards across all sections, including local references | 256 |
| Concurrent npm assessments across all sections | 8 |
| Uncompressed HTML output | 2 MiB |

Allow each maximum. Reject over-limit input, invalid patterns, unsafe paths,
and invalid manifests with exit `2` before npm lookup or Deck output. Count
manifest bytes actually read and count Cards after per-manifest Tag
deduplication. The optional adjacent root lockfile retains its separate
64 MiB budget. Reject oversized HTML with exit `2` before emitting HTML bytes
or replacing a file. Report errors on stderr. npm Fetch errors for public
dependencies remain degraded Cards with the existing Scan exit behavior.

### Sections and local references

- Include the root as path `.` and sort members by slash-separated relative
  path in byte order. Label the Deck with the root name or `npm Workspace Deck`.
  Show each section's path and its name when present. Sort Cards within each
  section by name, then Tag, using the existing per-manifest Tag precedence.
  The same dependency can appear in multiple sections, each with its own
  declared version and Tag.
- A dependency key that exactly matches a named member is a local reference.
  Apply this rule to root and member sections, including member self-references.
  Keep the declared string even if its range differs from the member's version
  or it uses `npm:` or `file:`. This classification records a name match and
  does not assert what npm would install. Do not follow aliases or file
  declarations to find a member. A dependency matching only the root name
  follows the existing registry path. A nonmatching key keeps the current
  npm assessment behavior for its declared string.
- Local references create no registry or cache requests. Show them as Unknown
  Cards labeled `Local workspace reference`, with a target member path and
  no fabricated Fetch error, npm statistics, or Flavor. Apply existing facts,
  Rarity, Chaos, Fetch, and Flavor rules to public dependencies. Only assessed
  root dependencies can receive `resolved_version` from the adjacent root
  `package-lock.json` under ADR-0027. Ignore a linked or unreadable optional
  lockfile and never read member lockfiles.

### Outputs

- Keep the existing Scan streams, flags, and `--json`/`--out` conflict.
  Default to `workspace-deck.html` beside the root manifest. `--out -` emits
  HTML on stdout. File output uses atomic replacement and reports
  `Wrote <path> (N cards)` on stderr. Count all Cards, including local references.
  Reject the path of any input manifest or the adjacent root npm lockfile.
  Reserve `Cargo.toml` and `Cargo.lock` beside each selected manifest, even when absent.
  Reject aliases of those files, including symlinks, hard links, and junctions.
  Check before assessment and again immediately before replacement.
- The HTML uses the canonical escaped Card markup and embedded assets.
  Provide keyboard-accessible section navigation and one global Rarity Atlas
  counted from all Cards, including local Unknown Cards. Group filters apply
  across all sections and leave Atlas totals unchanged. Keep deterministic
  HTML for identical assessed inputs. The ordinary 47-Card size target stays
  under 150,000 bytes.
- `--json` emits the shared envelope with `schema_version: "1.2"` and
  `tool: "list_workspace_decks"`. This additive result requires an explicit
  opt-in. Ordinary Scan, Check, and MCP keep schema `1.1` and their existing
  tool names and shapes. In schema `1.2`, `data` contains only `workspaces`,
  an ordered array with at least the root section. Each section has `path`,
  optional `name`, `dependencies` (the existing Dependency shape), and
  `local_references`. Each local reference has `name`, `version`, `tag`,
  and `workspace_path` (a named member's relative path). Encode both
  `dependencies` and `local_references` as arrays even when empty, ordered
  by name, then Tag. The envelope's `generated_at` remains a timestamp.

Example opt-in response with one local reference and an empty member section.

```json
{
  "schema_version": "1.2",
  "generated_at": "2026-12-08T00:00:00Z",
  "generated_by": "depdeck dev",
  "tool": "list_workspace_decks",
  "data": {
    "workspaces": [
      {
        "path": ".",
        "name": "demo-root",
        "dependencies": [],
        "local_references": [
          {
            "name": "@demo/ui",
            "version": "^1.0.0",
            "tag": "dependencies",
            "workspace_path": "packages/ui"
          }
        ]
      },
      {
        "path": "packages/ui",
        "name": "@demo/ui",
        "dependencies": [],
        "local_references": []
      }
    ]
  }
}
```

### Verification before shipping

Extend `testdata/workspace/` and use offline registry fixtures. Cover the
default CLI and MCP behavior, overlapping patterns, empty and invalid inputs,
duplicate names, case handling, links and junctions, limits at and above the
maximum, output aliases, and cancellation. Verify zero npm lookups for local
references, repeat dependencies with different ranges and Tags, and root-only
lockfile enrichment. Cover JSON shape, output streams, deterministic HTML,
Atlas counts, filters, keyboard access, escaping, and offline rendering.
Exercise Linux, macOS, and Windows filesystems.

## Registry

For npm metadata, select `dist-tags.latest` only when it is published and satisfies the declared range. Otherwise select the highest matching stable version. A prerelease is selected only when `latest` explicitly names it and the range allows it under npm's same major, minor, and patch rule. Only complete published version keys are eligible. If stable versions have equal precedence because only build metadata differs, use the lexicographically first key for the fallback. Read `license` and `last_publish` from the selected version; `last_publish` means its publish time at assessment, not the document modification time. Preserve the declared version in `version` and any lockfile pin in `resolved_version`. The registry lookup neither uses nor sets `resolved_version`. Unsupported declarations produce npm `parse` errors; no match produces npm `not_found`.

Prefer the selected version's nonblank `license` string. Otherwise use that
version's legacy `licenses` array. Read only exact `type` string fields, apply
the same character filtering, trim surrounding whitespace, discard blank and
duplicate values, and join the remaining values in order with ` OR `. Ignore
URLs and malformed entries. Leave the license empty if neither source supplies
a declaration. Cache the resulting string without the legacy array.

Fresh older cache entries remain usable until expiry. If any version lacks
a license in an expired entry that predates this fallback, request the full
document without its ETag once. A CLI `--no-cache` run bypasses old entries.

Require one complete npm metadata JSON document with a versions object. Discard a cached document without this object before conditional refresh. Reject extra values or non-whitespace after the document. A timeout or transport failure while reading the body keeps its `timeout` or `network` kind and a fixed diagnostic.

Stream successful npm metadata JSON and retain only the fields used for version selection, license, last_publish, and unpacked size. Bound the bytes read from a metadata response to 128 MiB and the retained metadata document to 32 MiB. Bound downloads response bodies to 256 KiB. Classify non-200 responses by status without reading their bodies. A 304 refreshes a valid stale metadata entry. Reject cross-origin and scheme-changing redirects, and allow at most ten same-origin redirects.

Match npm metadata, downloads, and GitHub response keys exactly, as the parser does for manifest and lockfile keys. Ignore differently capitalized keys, so a field such as `License`, `Downloads`, or `Stargazers_Count` does not supply a value (`1787d60`).

Requires ADR-0017, ADR-0004.

## GitHub enrichment

[ADR-0032](adr/0032-opt-in-github-enrichment.md) defines this additive
contract. The default CLI and MCP paths remain npm-only.

### Activation and scope

- CLI Scan accepts `--github` with or without `--workspaces`. MCP
  `list_deck`, `get_card`, and `render_deck` accept optional boolean
  `github`. Only true enables GitHub lookups. Absent or false preserves
  npm-only output and network behavior. Reject non-boolean values,
  including null. CLI Check and `check_deck` accept no GitHub option.
- The feature reports the public star count of the GitHub repository
  declared by npm. Issue counts, GitHub search, repository contents,
  private repositories, and authenticated requests are outside scope.
- Run GitHub enrichment after npm assessment and Flavor. Enrich only
  Cards with successful npm assessment. Workspace-local references skip
  both sources. In MCP `list_deck`, apply the existing Tag filter before
  GitHub work so the opt-in looks up only repositories represented in the
  returned Cards.

### Repository identity and requests

- Use the repository field from the same published npm version selected
  for license and publish date. Use the package-level repository only if
  the version field is absent. A present null, invalid, or unsupported
  value leaves the Card without a GitHub identity.
- Accept a repository string or the string `url` from a repository
  object. Supported forms are `https://github.com/owner/repo`,
  `git+https://github.com/owner/repo`, and `github:owner/repo`, with one
  optional terminal slash and one optional `.git` suffix. Ignore the
  object's `directory` when determining repository identity. Reject
  values over 512 UTF-8 bytes, whitespace, controls, encoded characters,
  credentials, explicit ports, query strings, fragments, other hosts,
  and paths with extra or empty segments.
- Accept owner names of 1 to 39 ASCII letters, digits, or hyphens, starting
  and ending with a letter or digit. Accept repository names of 1 to 100
  ASCII letters, digits, dots, underscores, or hyphens after suffix
  removal. Reject the reserved segments `.` and `..`. Convert both
  segments to lowercase to get `owner/repo` for results, deduplication,
  and cache keys.
- Send `GET https://api.github.com/repos/{owner}/{repo}` using the validated
  identity. Never request the npm-declared URL itself. Reject redirects.
  Send no credentials, project paths, package names, declared versions, or
  local metadata to GitHub. Use only the validated repository identity,
  standard request headers, and an optional cached ETag.
- Limit response bodies to 256 KiB. On 200 require a matching normalized
  `full_name`, an explicit `private: false`, and a nonnegative integer
  `stargazers_count` in signed 64-bit range. If `visibility` is present,
  require `public`. Discard the rest of the response. Treat absent,
  invalid, or mismatched required fields as `parse`.

### Budgets and failure handling

- Deduplicate by normalized identity across the entire assessment. Sort
  unique identities in byte order before scheduling. Grouped scans share
  the same GitHub budget across sections, and duplicates share one result.
- Check GitHub cache entries before network work. One GitHub network
  request may be in flight per process. This limit is independent of npm's
  pool. A cache hit uses neither a network slot nor an attempt.
- Allow at most 20 network attempts per assessment, including
  conditional requests, within an eight-second network deadline that
  includes time waiting for the GitHub slot. Apply the deadline to in-flight
  requests. An in-flight timeout is a Fetch error. Unattempted cache misses
  after an exhausted budget or deadline use `skipped: "budget"`.
- Status 429 is a rate limit. Status 403 is a rate limit when it carries
  `X-RateLimit-Remaining: 0`, a `Retry-After` header, or a bounded JSON
  `message` that contains `rate limit` case-insensitively. On a rate
  limit, return `rate_limit` for that attempt, keep valid cached facts,
  and mark remaining misses `skipped: "rate_limit"`. Make no further
  network attempts in that assessment. GitHub supplies a shared quota
  for unauthenticated clients on the same IP.
- Map 404 to `not_found`. Map request timeout to `timeout`, oversized or
  invalid success payloads to `parse`, and transport failures, refused
  redirects, or other unexpected statuses to `network`. Use fixed
  diagnostics. Exclude upstream body text, headers, URLs, and transport
  details from the result. A canceled parent context follows the existing
  CLI or MCP cancellation path.

### Results and compatibility

- Add optional `github` to assessed Dependencies and standalone Cards.
  When present, it contains `repository` and exactly one of `stars`,
  `error`, or `skipped`. A verified zero is present as `"stars": 0`.
  An attempted lookup failure uses the existing FetchError shape in
  `github.error` with `source: "github"`. Unattempted misses use the skip
  reasons above. Omit the object when the opt-in is off or there is no
  usable identity.
- Top-level `errors` remains npm-only. GitHub facts, errors, and skip
  reasons leave npm fields, Rarity, Chaos, Flavor, Check, and the existing
  npm diagnostics and exit rules intact. GitHub availability does not
  affect MCP tool error status.
- Opt-in CLI Scan JSON and MCP `list_deck` and `get_card` use schema
  `1.3`, even if all Cards lack GitHub data. Preserve the existing tool
  names, including `list_workspace_decks` for grouped CLI JSON. Without
  GitHub opt-in the npm-only versions remain `1.1` for ordinary CLI and
  MCP and `1.2` for Workspace Scan. MCP `render_deck` keeps its schema
  `1.1` output path, Card count, and byte size envelope.
- Opt-in HTML adds a GitHub repository row with the escaped identity and
  the star count or fixed text for unavailable data. Treat it separately
  from npm Archive Notices and keep the generated HTML offline. Identical
  assessed inputs produce identical bytes. Preserve the existing
  single-Roster size regression for npm-only output and the 2 MiB
  Workspace Deck limit for grouped output. Measure opt-in HTML separately.

Example `github` field for a verified zero-star repository.

```json
{
  "github": {
    "repository": "example/fixture",
    "stars": 0
  }
}
```

### Cache compatibility

- Store GitHub data under Source `github` and the normalized repository
  key. Reuse the existing 24-hour 200 and one-hour 404 rules. Send
  `If-None-Match` for a validated stale success entry with an ETag and
  refresh the TTL on 304 only when a matching cached success body exists.
  Keep success bodies to a bounded projection of repository identity
  and star count, at most 1 KiB decoded and 4 KiB per encoded cache entry.
  Cache only validated successes and 404 outcomes. Treat malformed
  entries and cache read errors as misses. A cache write error leaves
  the completed lookup result intact. CLI `--no-cache` applies to both
  Sources.
- Slim npm metadata may retain normalized repository identities and
  enough presence information to preserve the version-level fallback
  rule. Limit the added projection to 256 KiB per packument within the
  existing 32 MiB retained npm document cap. If the projection exceeds
  either bound, omit it and keep the npm facts usable. Mark entries that
  evaluated repository metadata so a known absence is distinct from a
  legacy entry. Omit the marker too if it would exceed the retained cap.
- Treat a fresh legacy npm cache entry as usable for npm assessment.
  GitHub data is absent until the next full refresh or a CLI
  `--no-cache` run. For expired entries that predate the repository
  projection, an opt-in npm lookup requests a full response without
  the stale ETag. It uses the existing npm request budget and status
  handling. Normal npm-only reads and revalidation remain unchanged.

### Verification before shipping

Use injectable transports, synthetic npm and GitHub fixtures, and temporary
caches. Cover selected-version precedence and fallback, malformed identity
and response data, redirects, known zero, positive and negative cache
entries, 304 and legacy-cache refresh, rate limits, deadlines, cancellation,
and workspace deduplication. Exercise all opted-in CLI and MCP paths and
compare default JSON, HTML, Check verdicts, and npm Flavors to baseline.
Assert zero live npm or GitHub requests during tests. Verify escaped,
byte-deterministic HTML with the offline Chromium fixtures.

## Stats

**Package size (unpacked)** ([ADR-0028](adr/0028-npm-unpacked-package-size.md))
measures the published package files in bytes before filesystem overhead.
It excludes dependencies and does not measure an installation.

- Read `versions[selected].dist.unpackedSize` for the same npm version as
  the license. Do not use the lockfile pin or request a tarball.
- Accept JSON integer literals from 0 through 9,007,199,254,740,991 inclusive.
  Omit missing or invalid sizes without degrading the Card. A degraded
  Card omits size even if only the downloads request failed.
- Retain sizes per version within the existing 32 MiB metadata limit.
  If needed, discard all optional sizes before enforcing the limit.
  Old cache entries without sizes remain valid, including after a 304.
- Emit optional `unpacked_size_bytes` on assessed Dependencies and standalone
  Cards in CLI and MCP results. Preserve known zero. Keep schema versions,
  `render_deck` output metadata, Rarity, Chaos, Flavor and Check unchanged.
- In HTML, show `0 B` for zero and `Unavailable` for missing size. Use B,
  KiB, MiB, GiB, TiB or PiB with at most one decimal place.

Weekly downloads → Rarity: `>=10000` Legendary, `>=5000` Epic, `>=1000` Rare, else Common (successful fetch only). A valid zero is present as `weekly_downloads: 0`. An unknown count is omitted. Failure to fetch or parse downloads degrades the Card; unknown values are not zero.

Chaos from last npm publish vs now: within 2 years `0.0`; within 5 years `0.6`; older or missing last-publish on successful fetch `1.0`. Omitted on degraded Cards.

Requires ADR-0009, ADR-0010.

## Flavor

Modes: `rule` (default), `none`. Mode `ai` returns an error whose message contains `ai` and `v1.1`. CLI maps that to exit `2`. No silent `rule` fallback.

`rule` + `len(errors) > 0` → `flavor_source` `rule_name_only` (name hash). Else `rule_full` (name + stats). Zero downloads is not degraded. `none` clears `flavor_text`, `special_move`, and `flavor_source`. Templates do not mention GitHub issues.

Requires ADR-0005.

## Render

One self-contained HTML file. `html/template` only. No `template.HTML` / `template.JS` on fetched strings. Filter `<script>` is a static template string. Same Dependency slice (stable sort by `name`) → identical bytes. No timestamps or random IDs. Default path: `deck.html` next to scanned `package.json`. Target under 150 KB uncompressed for 47 Cards. No `depdeck serve`. Card artwork uses a small exact-name catalog of reviewed local SVG symbols and a deterministic, original pixel-art fallback; artwork is decorative, independent of Rarity, and never selected by keyword. No runtime asset requests.

The local **Find by name** field matches a trimmed, case-insensitive literal
substring of a Card name, including either name on a renamed Cargo crate.
Apply it together with the selected group across all sections. Keep the
original order, Atlas counts and weight ranking. Filtering never contacts a
service or changes assessment data.

Requires ADR-0006 and ADR-0026.

### Package weight

For npm, include a static **Package weight** section only in ordinary
root-only HTML Decks. It must work offline without JavaScript. Use the full Roster
regardless of active filters. Exclude the ranking from Workspace Decks. Preserve Card order.

- Show the number of known unpacked sizes out of all direct Dependencies
  and the number unavailable. Distinguish an empty Roster from a nonempty
  Roster with no reported sizes.
- List up to five Dependencies with the largest known sizes. Sort by exact
  `unpacked_size_bytes` descending, breaking ties by name in ascending
  UTF-8 byte order. Show each name and size using the [Card size format](#stats).
  Count and rank zero as known (`0 B`). Exclude unavailable sizes from the list.
- Compare individual published packages only. Do not sum sizes or estimate
  installation space. Use existing assessment data with no additional
  requests, file writes, or dependencies. Keep CLI and MCP interfaces,
  schemas, and assessment unchanged.

## Cache

Root: `os.UserCacheDir()/depdeck/` unless overridden. One file per package: filename `sha256(source + ":" + name + ":" + ttl_class)`. Value JSON `{etag, status, fetched_at, body}`. Read encoded metadata entries up to 48 MiB and downloads entries up to 384 KiB. Oversized or malformed cache entries are misses.

TTL: 200+body 24h; 304 resets 24h; 404 1h. Do not cache 429, 5xx, timeouts, network errors. `--no-cache` skips reads and writes. `check` in CI reads cache. Tests never use the real user cache dir. Cache is keyed by package name, not project.

Requires ADR-0004.

## Test seam

One seam: `pipeline.Run` and `pipeline.Check` return `[]Dependency` / `CheckData`. Tests inject fixture HTTP and a temp cache. Assert observable JSON, Check pass/flagged/policy, HTML bytes/escaping/path, CLI exit codes, MCP `isError` vs `errors`. Tests use local fixtures for npm and the opt-in GitHub Source. Never dial `registry.npmjs.org`, `api.npmjs.org`, or `api.github.com` from tests.

Parser negative: `testdata/workspace/` root vs nested `package.json` — only root Roster names.

Render: call `Render` twice; `bytes.Equal`.

`doctor` tests override the cache base and assert that diagnostics do not create
it or call the registry. Permission wording is tested for Unix, Windows, and
other platform cases; Windows ACLs are not inferred from portable mode bits.

Requires ADR-0001, ADR-0004, ADR-0006, ADR-0011.
