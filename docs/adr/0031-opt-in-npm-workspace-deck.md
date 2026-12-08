# ADR-0031: Offer an opt-in npm Workspace Deck

**Date:** 2026-11-30

**Decision recorded:** 2026-12-08

**Status:** Accepted

**Implementation:** Pending

**Issue:** [#76](https://github.com/pragatikumari0927/depdeck/issues/76)

**Amends:** [ADR-0011](0011-root-roster-and-tag-enum.md) to permit an explicit
CLI Scan mode. Its root-only default and single Tag rule still apply.

**Related decisions:** [ADR-0002](0002-directs-only-deck.md),
[ADR-0008](0008-json-envelope.md),
[ADR-0018](0018-assessment-and-envelope-shapes.md),
[ADR-0019](0019-cli-path-and-output-contract.md), and
[ADR-0027](0027-direct-lockfile-version-enrichment.md).

## Context

[npm workspaces](https://docs.npmjs.com/cli/v11/using-npm/workspaces/) allow a
root manifest to declare local member packages. Two members can declare the
same dependency with different versions or Tags. One flattened Roster loses
those distinctions. Automatic traversal also expands which files a routine
Scan reads and which package names it sends to npm.

## Decision

1. **Require explicit CLI opt-in.** Add `depdeck scan --workspaces [path]`.
   Ordinary Scan, Check, and MCP project tools continue to read the selected
   root only. A missing or false flag leaves even malformed workspace
   declarations outside the default Scan contract. MCP adds no tool or input
   for the Workspace Deck.
2. **Group by manifest.** Make one Deck with the root first, then members in
   root-relative path order. Use the root's name or `npm Workspace Deck` as
   the title. A member's path identifies the section and its declared name
   can label it. Keep Tag precedence within each section and preserve
   repeated dependencies across sections.
3. **Support a bounded subset of npm patterns.** Accept arrays of literal
   relative paths and paths with one whole-segment `*`. A literal requires a
   member manifest. An unmatched glob contributes no members.
   Reject unsupported syntax and invalid input. Validate every selected
   manifest before scheduling npm lookups. Exclude dependency and
   version-control directories and reject traversal through links or
   junctions. Use [npm's workspace mapper](https://github.com/npm/map-workspaces)
   to inform offline fixtures for the supported subset.
4. **Use exact member-name matches for local references.** This convention
   keeps local workspace names out of registry requests even when a
   declaration differs from the member's version. Record the declared
   string and target path without asserting npm's installation result.
   Display an Unknown Card labeled as a local reference and omit npm facts
   and Fetch errors for that Card. Reject duplicate member names. Keep the
   root lockfile's role from ADR-0027 for assessed root dependencies.
5. **Keep the existing interfaces stable.** Use `workspace-deck.html` for
   opt-in file output, preserve the `--out` and stdout conventions, and
   protect the manifests and root lockfile from replacement. Workspace
   JSON uses the shared envelope with the additive schema `1.2` and tool
   discriminator `list_workspace_decks`. Clients continue to receive
   schema `1.1` on all existing paths. One global Atlas counts every Card
   before filtering, including local Unknown Cards.
6. **Bound the work for one invocation.** Limit discovery to 32 patterns,
   4,096 examined directory entries, and 32 members. Limit manifests to
   8 MiB combined and the Deck to 256 Cards and 2 MiB of HTML. Keep one
   eight-worker assessment budget. These are initial resource limits, with
   256 Cards allowing several times the 47-Card ordinary Deck size fixture.
   The caps limit exposure even when a small manifest specifies a broad glob.
   The SPEC defines exact accounting and required boundary tests.

The [Workspace Deck SPEC](../SPEC.md#workspace-deck-implementation-pending)
owns the normative syntax, limits, result shapes, and verification criteria.

## Alternatives

- Enable traversal automatically. This changes which files and package
  names routine CLI and MCP calls process.
- Flatten by dependency name or write one HTML file per member. Flattening
  loses declaration context. Separate files complicate browsing an archive.
- Match npm's full glob and installation behavior or invoke npm. Full
  resolution would expand the contract to hoisting, aliases, package-manager
  configuration, and subprocess execution. A bounded manifest subset meets
  the use case without that expansion.

## Verification before shipping

Use the existing root-only fixture as a compatibility guard and extend it
for grouped output. Follow the SPEC verification matrix. The documentation
records the decision now and the implementation will ship separately.
