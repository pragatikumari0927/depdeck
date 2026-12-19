# ADR-0033: Start additional ecosystem support with Cargo

**Date:** 2026-11-30

**Status:** Proposed

**Issue:** [#78](https://github.com/pragatikumari0927/depdeck/issues/78)

**Related decisions:** [ADR-0002](0002-directs-only-deck.md),
[ADR-0009](0009-rarity-thresholds.md), [ADR-0011](0011-root-roster-and-tag-enum.md)

## Context

The npm contract treats `package.json` as a direct dependency Roster and uses
a weekly npm download count to assign Rarity. Another ecosystem can reuse
the offline Deck presentation while keeping its own declaration and registry
semantics.

Cargo's [manifest rules](https://doc.rust-lang.org/cargo/reference/specifying-dependencies.html)
define direct dependency kinds, optionality, and registry identities.
crates.io exposes version metadata and a [90-day recent download count](https://github.com/rust-lang/crates.io/blob/main/crates/crates_io_api_types/src/lib.rs).
Python's standard PyPI JSON API [does not provide a usable download count](https://docs.pypi.org/api/json/).
The [Go module proxy protocol](https://go.dev/ref/mod#goproxy-protocol) defines
version information but no download count. Cargo provides useful adoption
and publish facts through the public registry. Its dependency roles also test
whether the shared renderer can represent groups beyond npm.

## Proposed decision

### Input and Deck membership

- Add `depdeck scan --ecosystem cargo [path]` for an explicitly selected
  `Cargo.toml` package manifest or its directory. Keep npm as the default
  even when both manifests exist. The first release supports one package
  manifest per Deck. A virtual workspace root needs a package manifest
  selected explicitly.
- Read ordinary and target-specific `dependencies`, `dev-dependencies`, and
  `build-dependencies`. Record the section as the declaration's role. Preserve
  optionality separately because an optional crate can also be a build or
  development dependency. Record target selectors as written and show entries
  from all selectors, independent of the machine running depdeck.
- Keep separate declarations for the same crate across roles and targets.
  Identify a Card by role, target selector, and local declaration name.
  A rename preserves the declaration name and stores the separate registry
  name from `package`. Keep requirements as written. Local path, Git,
  alternate registry, and workspace-inherited entries stay visible with a
  factual status explaining their source or why they could not be assessed.
  Do not query crates.io for those entries. Defer workspace traversal,
  reading `Cargo.lock`, applying overrides, and resolving feature graphs.

### Source and assessment

- Default Cargo mode to a local declaration inventory. Require
  `--crates-io` for public metadata requests. Document
  that this reads public registry facts for eligible crate names and does
  not resolve configured source replacements, mirrors, or overrides.
  Do not read credential files, execute Cargo, fetch Git URLs, or try
  alternate sources. Follow the
  [crates.io data access policy](https://crates.io/data-access) before
  implementing, with a service identifier, cache, request limits, and
  response size limits.
- Use `crates.io` as the Source for public Cargo facts. Reuse transport,
  cache primitives, and renderer components. Keep Cargo decoding and version
  selection separate from npm. Match Cargo requirements and prerelease
  rules to official fixtures. Select the highest compatible unyanked version
  and label it as the assessment version. An unsupported declaration or
  missing compatible release must preserve the Card and its declared range.
- Show `downloads_90d` as "Crates.io downloads (90 days)" when available,
  including a confirmed zero. Keep the npm weekly field and Rarity absent
  on Cargo Cards. Use an "Unranked" label and omit the npm Rarity Atlas in
  the Cargo Deck. Reuse the published-age Chaos bands only when the selected
  published version has a valid timestamp. Omit Chaos if that timestamp is
  unknown. Apply no npm Check policy or npm Flavor rules to Cargo.

### Outputs and compatibility

- Generate a self-contained `cargo-deck.html` beside the scanned manifest.
  Follow the existing output controls and protect both npm and Cargo input
  manifests against replacement. Sort declarations by role, target, and
  local name for byte-stable HTML. Label the ecosystem and the registry
  data source in the Deck.
- For `--json`, use the shared envelope with a distinct
  `tool: "list_cargo_deck"` and `data.ecosystem: "cargo"`. Specify a separate
  Cargo item shape for declaration name, registry name, role, target,
  optionality, version requirement, assessment facts, and Source status.
  Keep the npm payload, schema behavior, CLI defaults, and MCP tool
  inventory as they are. Define any future Cargo Check or MCP support
  in a separate accepted decision.

## Verification required if accepted

- Compare dependency membership and requirements with documented Cargo
  fixtures, including renames, target selectors, optional/build entries,
  unsupported sources, yanked releases, and scoped output behavior.
- Use fixture HTTP to test the crates.io response shape, missing and zero
  recent counts, age boundaries, and rate limits. Assert that normal Cargo
  inventory mode and unsupported declarations make no registry requests.
- Retain npm CLI, MCP, Check, and 47-Card renderer regressions. Verify
  Cargo JSON identity, stable offline HTML, filters, escaping, and size
  on the agreed representative Cargo fixture.

## Decision needed

Confirm Cargo as the first additional ecosystem. Approve or revise the
explicit public registry opt-in, the separate Cargo result shape, and
the decision to leave npm Rarity and Check out of the first Cargo Deck.
Update the SPEC and decision index once the new contract is accepted.
