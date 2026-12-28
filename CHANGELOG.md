# Changelog

This project follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- Scan declared npm workspaces with `depdeck scan --workspaces` (#130).
- See unpacked bytes for the assessed npm version and rank the largest known
  direct packages in the offline Deck (#142, #143).
- Request public GitHub star counts with `--github` or the MCP equivalent (#144).
- Scan Cargo manifests offline, search Cards, label a Deck and optionally
  measure verified local crate archives (#145).
- Optionally show root peer and bundled declarations
  without adding Cards or changing Check results (#147).

### Changed

- Reduce allocations when reading large npm lockfiles by retaining only
  direct pins while still checking the entire table for duplicates (#160).
- Require Go 1.26.12 or newer for source builds (#157). Update the MCP Go
  SDK to v1.9.1 (#131).

### Fixed

- Check optional lockfiles before opening them (#116). Protect manifests,
  lockfiles and replacement files when writing or cancelling Deck output
  (#140, #141).
- Validate npm ranges and associate metadata with the eligible version.
  Match npm manifest, lockfile, registry and GitHub JSON keys exactly
  (#140, #144, #146).
- Reject duplicate npm dependency groups and ambiguous entries within a
  group. Omit unreliable lockfile pins, including whitespace-only versions
  (#159).
- Prevent npm Scan from overwriting `Cargo.toml` or `Cargo.lock` beside a
  scanned manifest, including in workspace members (#164).
- Treat whitespace-only npm licenses as missing in Check (#165).
- Recover license types from the selected npm version's legacy `licenses`
  array when it lacks a nonblank `license` string (#166).
- Count measured Cargo Cards correctly when several roles reference the
  same crate version (#145).

## [1.1.0] - 2026-12-04

See the [v1.1.0 release notes](https://github.com/pragatikumari0927/depdeck/blob/v1.1.0/RELEASE_NOTES.md).

### Added

- Add `depdeck doctor` for local setup diagnostics. It reports the embedded Go
  runtime, which executable resolves on PATH, and cache directory status
  (#111).
- Add the Pixel Archive Deck with pixel-art Rarity seals, the Rarity Atlas,
  dependency group filters, Field Journals, and readable Archive Notices
  (#24, #26).
- Add the `render_deck` MCP tool. It writes the canonical self-contained HTML
  Deck inside the project and refuses to overwrite an existing file (#59).
- Add deterministic package identity artwork, with a curated Vite mark and an
  original fallback for other names. Keep artwork separate from Rarity (#68).
- Add offline Chromium regression coverage for the generated Pixel Archive
  (#65, #69).
- Read resolved versions for direct dependencies from the root npm
  `package-lock.json` (formats 1–3). Keep the manifest's declared versions and
  Card membership (#107).

### Changed

- Explain CLI options, manifest errors, and Check verdicts in plain English.
  Keep the documented Scan success line, exit codes, and JSON schema 1.1
  (#39, #42).
- Clarify when to use each MCP tool and what its results measure. Keep existing
  tool names and schemas; the MCP server now exposes four tools (#39, #59).
- Revise the README to show the Pixel Archive interface and distinguish the
  published 1.0.0 binaries from builds of `main` (#36).
- Refresh the README demo and add original depdeck branding and setup prompts
  (#66, #70).
- Restrict permissions on newly created Unix cache directories without
  changing existing cache directories (#67).

### Fixed

- Return `data.dependencies: []` for empty Checks in CLI JSON and MCP (#38).
- Normalize the version reported by future tagged Go module installs to match
  the archives and Homebrew, starting with `1.1.0`. The release verifier still
  accepts the published `v1.0.0` Go install with its original identity (#92).
- Show missing weekly download counts as unknown and keep a valid count of
  zero as Common (#108).
- Treat null, empty, and whitespace-only manifest versions as unsupported
  declarations instead of selecting an unrelated latest release. Standalone
  `get_card` lookups still use the latest npm version.
- Stream npm packuments and keep only the fields used for version selection,
  license, and last_publish so packages whose full metadata exceeds 32 MiB,
  including `vite`, still get a real Card. Cap bytes read at 128 MiB and
  retained metadata at 32 MiB (#97).

### Security

- Raise the minimum Go toolchain to 1.26.11. Build release archives with
  Go 1.27.4 and scan for known vulnerabilities with that compiler before
  packaging (#48).
- Include the Vite artwork's source attribution and MIT license in release
  notices; preserve its trademark disclaimer.

## [1.0.0] - 2026-11-13

### Added

- Rarity, Chaos, policy per ADR-0009/0010 (b156a23)
- Dependency, Rarity, Tag, FetchError structs (420b921)
- Add SpecialMove per ADR-0013 (ec1c8b5)
- Rule-based generator per ADR-0005 (0dd7244)
- On-disk HTTP cache per ADR-0004 (e0665ab)
- Root package.json reader per ADR-0011 (9d90d48)
- Self-contained deck.html per ADR-0006 (1e584ee)
- Render(deps, io.Writer) per ADR-0006 (b55c8af)
- Assemble depdeck v1 release candidate (f8b485e)

### Changed

- Initial commit before agent setup (fa0a2b8)
- CI vet step, DECISIONS index row, platform-aware -race hook (6463007)
- Add SPEC, CONTEXT, AGENTS, ADRs 0001-0011, agent scaffold (eb2e7aa)
- Normalize DECISIONS.md Locked table to 3-column format (1362078)
- Add go.mod (module depdeck, Go 1.22) (6346d2b)
- Align Core types with Go representation (ebfb8a0)
- Add card tokens, typography, layout (ca9c9bc)
- Relax pkg/types freeze to allow additive fields (bc2b33c)
- Note ParseFile takes a file path in 07-pipeline (0665240)
- Add .cursorignore for artifacts, caches, secrets (f78f3af)
- Move deck.html under pkg/render for embed (ce3de98)
- Tighten ADR immutability instruction (81b62ef)
- Update package map for pkg/render/templates move (15213c9)
- Add runtime flow section (7371437)
- Add PHASES.md roadmap and git workflow (c0eb380)
- Remove dead extends preamble from Go rules (91301d8)
- Add RULES.md rule index; track archived ponytail rule (f6c66a1)
- Add outbound-HTTP context timeout pattern (6fe1350)
- Fix section levels; add concurrency pattern (f1e8a80)
- Add .gitignore; pin Engram writes to depdeck (ed6075a)
- Align hooks, testing, DEVELOPMENT on skip and race (b62de14)
- Ignore local Cursor state and npm residue (660d5c4)
- Log deferred decision on .agents/skills tracking (0fab3c3)
- Record ripgrep install paths for Windows (3dfeeee)
- Route shell search through ripgrep (dc78e3c)
- Index shell-search rule (6d70f19)
- Add verify-depdeck CLI verification skill (e8ec477)
- Add .md rule wrappers for Cursor .mdc rules (d1a477b)
- Migrate rules to full-content copies; enforce rg (215c3c6)
- Record Grok Build as primary agent (ADR-0015) (f22352c)
- Add README for depdeck v1 (04683b4)
- Redesign README with diagrams, badges and honest v1 status (97850a8)
- Enable Dependabot for Go and Actions (cb75397)
- Untrack local agent config folders (633b255)
- Add banner and designed diagram images to README (3a89dc6)
- Mark unbuilt features as planned (c4964d8)
- Update Go prerequisite to 1.26.9 (e65d04c)
- Bump actions/setup-go from 5 to 7 (710336d)
- Close v1 security and acceptance ticket (4262e03)

### Fixed

- Wrap errors with %w; clean tmp on rename fail (1f5aaee)
- Require Go 1.26.9 to clear 8 stdlib vulnerabilities (91ae97c)
