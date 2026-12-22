# ADR-0038 · Offline Cargo declarations on both faces

**Status** Accepted 2026-12-20 for [#78](https://github.com/pragatikumari0927/depdeck/issues/78). Slice 1 covers declarations and rendering. The accepted follow-up adds opt-in measurements, a role Atlas and display labels.

## Decision

An explicit Cargo request selects one package's Cargo.toml before npm setup.
Keep npm as the default. Extend [ADR-0001](0001-two-faces-same-core.md),
[ADR-0008](0008-json-envelope.md), [ADR-0019](0019-cli-path-and-output-contract.md),
[ADR-0021](0021-cli-and-mcp-wording.md) and [ADR-0025](0025-mcp-canonical-deck-renderer.md) for Cargo only.
Use one typed inventory in CLI Scan and MCP list_deck and the canonical
renderer for Scan and render_deck. Keep four MCP tools. The earlier
[Cargo proposal](0033-cargo-as-second-ecosystem.md) deferred MCP and lock
support. This decision replaces those parts of the proposal and leaves
Python inventory independent.

A [Cargo declaration](https://doc.rust-lang.org/cargo/reference/specifying-dependencies.html)
identifies a requirement, local alias, role and possible target condition.
One crate can appear in several roles. Preserve each declaration across all
targets. Never infer host activation, installation, usage or a resolved
version. npm Tag, Rarity, Chaos, Flavor, Check and the npm registry client
do not apply. See the [wire and file contract](../SPEC.md#cargo-inventory).

Use the pinned MIT-licensed github.com/pelletier/go-toml/v2 v2.4.3 only
for TOML decoding. Go has no standard TOML parser. Hand parsing misses
quoted target tables, dotted keys and duplicate definitions. Use bounded
manifest reads. Do not run Cargo or read paths, Git URLs or credentials.

## Accepted follow-up · Local measurements and display identity

Cargo stays offline. Omit the GitHub option or set it to false. Reject
`--github` or `github: true` with Cargo before reading the project,
initializing caches, sending requests or writing output. A future Cargo
lookup needs a separate decision on repository identity, privacy, cache
rules, security and network limits.

Read only adjacent [Cargo.lock](https://doc.rust-lang.org/cargo/guide/cargo-toml-vs-cargo-lock.html)
v4 with a matching root, unique direct edge, canonical crates.io source,
valid checksum and matching exact stable =M.m.p requirement. Leave
unsupported, ambiguous or stale pins unavailable. A bare version can be a range.

Only explicit --cargo-weights or cargo_weights true may inspect matching
local public .crate archives. Verify the complete compressed SHA-256 against
the lock before bounded in-memory decompression. Never extract or download.
Rank the five largest known regular-file byte sums, once per distinct locked
identity across roles, with coverage, target scope and zero distinct from
unavailable. No installation, executable or tree-size estimate. Preserve
the [npm metric](0028-npm-unpacked-package-size.md). Report compressed
archive bytes separately from regular-file content bytes. Unverified
sizes are unavailable. Default requests still skip the lock and cache.

Use the Cargo Atlas to count Runtime (normal), Development and Build
declarations across targets. Cargo has no npm download rank. A supplied
HTML-only project label may title any Deck. Keep the declared Cargo package
visible and never use a filesystem name as an implicit label. Extend the
list_deck and render_deck descriptions and schemas as specified in the
[contract](../SPEC.md#cargo-inventory).
