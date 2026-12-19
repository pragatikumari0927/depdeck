# ADR-0030: Compare two project dependency rosters

**Date:** 2026-11-25

**Status:** Proposed

**Issue:** [#82](https://github.com/pragatikumari0927/depdeck/issues/82)

This proposal defines only project comparison. It does not add tools or
commands until accepted.

## Context

The v1 Deck is the direct-dependency Roster from a project's root
`package.json`. A comparison can either describe manifest changes or compare
registry assessments. Re-fetching npm for both projects mixes dependency
changes with facts that can change between scans. Reading a saved HTML Deck
also couples the tool to presentation markup.

The smallest stable comparison is between two root manifests and their
supported npm lockfiles. depdeck already parses these inputs and can report
declared and resolved versions without registry access. This preserves the
direct-only boundary in ADR-0002 and works offline.

## Proposed decision

- Add CLI command `depdeck compare <before-path> <after-path>`. Each path names
  a project directory or its `package.json`. The command reads only each root
  manifest and adjacent supported `package-lock.json` using `pkg/parser`.
- Add MCP tool `compare_decks` with inputs `{ before_path, after_path }`. It
  calls the same comparison core as the CLI. MCP paths use the caller's working
  directory, as existing project tools do.
- Compare direct dependencies by exact package name. Report:
  - `added`: names present only after;
  - `removed`: names present only before;
  - `changed`: names present in both where the Tag, declared `version`, or
    optional `resolved_version` differs, with before and after values;
  - `unchanged_count`: names whose compared fields are equal.
- Do not compare downloads, Rarity, Chaos, License, Field Journal, Fetch
  errors, or other time-sensitive npm enrichment. A missing lockfile version
  remains omitted; it is not guessed. If one side has a resolved version and
  the other does not, report that as a resolved-version change.
- Sort each result list by exact package name. Compare declared version
  strings as written; do not normalize semver ranges. A dependency moving
  between dependency Tags is a change. A rename appears as one removal and one
  addition.
- Return the same data shape from CLI JSON (`tool: "compare"`) and MCP
  (`tool: "compare_decks"`) inside the existing schema 1.1 envelope. Human
  output summarizes the counts and lists the changes. Differences are a
  successful comparison: exit `0`. Invalid arguments or unreadable/invalid
  manifests return exit `2`. Do not add a `--fail-on-change` policy in this
  change.
- The command and tool are read-only and make no network calls. They do not
  write HTML, JSON, or other project files.
- Keep `audit` and `search_deck` deferred. In particular, do not call this
  comparison a security audit or vulnerability scan. `render_deck` remains the
  canonical visual renderer; the historical name `render_html` stays unused.

## Consequences

This feature answers **what changed in the project manifests and supported
lockfiles**. It does not compare historical npm facts or claim that either
project currently has those versions installed. Users who need registry facts
can run `scan --json` for each project separately; that is outside this
comparison result.

The tool adds a CLI command and an MCP input schema without changing existing
commands, assessment tools, Check, or the JSON schema major version. ADR-0007
and ADR-0025 remain historically accurate for their original scopes; the
accepted-decision index and SPEC inventory must be extended if this proposal is
accepted.

## Alternatives considered

- **Re-run npm assessment for two project paths:** rejected because it adds
  network latency and makes a source change hard to distinguish from registry
  facts changing over time.
- **Parse HTML Decks:** rejected because HTML is a presentation, not a stable
  machine contract.
- **Compare JSON scan snapshots:** deferred. It would compare historical
  assessed facts, but needs input-file validation, schema-version handling,
  and a separate contract for degraded or mixed-schema snapshots.
- **Add `audit`, `search_deck`, or `battle` now:** rejected from this scope.
  `audit` has no accepted meaning and must not imply vulnerability scanning;
  `search_deck` is also undefined. The explicit CLI name `compare` is clearer
  than adding a playful alias before users have a stable contract.

## Verification required if accepted

- Offline fixtures cover empty rosters, added and removed names, declared
  version changes, resolved-version changes, Tag moves, unchanged dependencies,
  missing and malformed lockfiles, invalid manifests, and duplicate Tag rules.
- CLI and MCP expose equivalent data and deterministic ordering; CLI JSON uses
  the shared envelope and differences exit `0`.
- Tests prove that neither interface contacts the registry or writes files.
- Existing CLI and MCP names, schemas, assessment behavior, Check policy, and
  `render_deck` output remain unchanged.

## Decision needed

Confirm that comparison means root direct-dependency manifest and lockfile
changes only. If the intended behavior compares saved assessment snapshots or
current npm facts, that is a different contract and should be designed
separately.
