# Project phases

Use [SPEC.md](SPEC.md) for the current contract and [DECISIONS.md](DECISIONS.md)
for the accepted architecture decisions.

## Published v1.0.0

Depdeck v1.0.0 was published on 2026-11-13. It includes `scan`, `check`, and
the stdio MCP server for direct npm dependencies. It produces self-contained
HTML Decks with the original Card layout. The release provides six archives
and a checksum manifest. [GitHub release](https://github.com/pragatikumari0927/depdeck/releases/tag/v1.0.0)

The [archived completion plan](https://github.com/pragatikumari0927/depdeck/blob/510113e561b931b1d888b247026322b082d8c30d/.scratch/depdeck-v1/COMPLETION_PLAN.md)
and [roadmap at the v1.0.0 tag](https://github.com/pragatikumari0927/depdeck/blob/v1.0.0/docs/PHASES.md)
preserve the original ticket list and release criteria. The
[publication record](https://github.com/pragatikumari0927/depdeck/pull/23) covers archive verification and the
public Go and Homebrew install checks.

## Published v1.1.0

Depdeck v1.1.0 was published on 2026-12-04. It provides six archives and
a checksum manifest. [GitHub release](https://github.com/pragatikumari0927/depdeck/releases/tag/v1.1.0)

The implementation and release documentation were reviewed in
[#73](https://github.com/pragatikumari0927/depdeck/pull/73), which finalized
the closure documentation after
[#71](https://github.com/pragatikumari0927/depdeck/pull/71) and
[#72](https://github.com/pragatikumari0927/depdeck/pull/72), the
[post-merge test workflow](https://github.com/pragatikumari0927/depdeck/actions/runs/45532168280)
passed on that closure commit.

- `depdeck doctor` reports the embedded Go runtime, the executable on PATH,
  and cache directory status. It runs locally and leaves the project and
  cache intact. [PR #111](https://github.com/pragatikumari0927/depdeck/pull/111)
- Pixel Archive adds the Rarity Atlas, group filters, Field Journals, Archive
  Notices, deterministic package artwork, and the `render_deck` MCP tool.
- CLI and MCP wording, empty Check results, and manifest version selection
  have focused regressions. The assessment and JSON/MCP contracts remain stable.
- npm lockfiles can supply direct resolved versions. Cards distinguish missing
  weekly download counts from zero.
- New Unix cache directories use owner-only permissions. Release archives
  include the Vite artwork attribution, MIT license, and trademark disclaimer.
- Browser regression coverage checks generated HTML offline in Chromium.
- Source builds require Go 1.26.12; release artifacts use Go 1.27.5, with
  vulnerability scans in release preflight. See
  [ADR-0023](adr/0023-go-patched-toolchains.md).

See the [changelog](../CHANGELOG.md),
[v1.1.0 release notes](../RELEASE_NOTES.md), and
[release guide](RELEASING.md).

## Unreleased

[Cargo inventory](SPEC.md#cargo-inventory) reads one package's direct
declarations offline through Scan, list_deck and render_deck. Explicit weight requests use
Cargo.lock and verified local public archives. No Cargo ranking by popularity.

[ADR-0028](adr/0028-npm-unpacked-package-size.md) adds the unpacked size
of the assessed npm package when available. The root Deck compares up to
five direct packages in [Package weight](SPEC.md#package-weight).
Installed disk usage and partial facts on degraded Cards remain outside
this change.

[GitHub enrichment](SPEC.md#github-enrichment) adds public repository stars
to opted-in Scans and MCP list, lookup and render calls.

The [Workspace Deck](SPEC.md#workspace-deck) adds opt-in npm workspace
traversal to CLI Scan with `depdeck scan --workspaces`
([#130](https://github.com/pragatikumari0927/depdeck/pull/130)). Check, MCP
and ordinary Scan still read one npm project at a time.

## Deferred ideas

These ideas have no assigned release version.

- AI-generated Flavor. `rule` and `none` are supported. The `ai` flag still
  returns an error.
- Individual Card PNG export.
- Ecosystems beyond npm and Cargo, Yarn and pnpm lockfile support,
  `depdeck battle` for Deck comparison, and graph analysis.

## Contributing

Use the [contributing guide](../CONTRIBUTING.md) to open a focused PR. Follow
the [agent workflow](agents/README.md) for worktree and local setup, and the
[testing guide](TESTING.md) for recording evidence.
