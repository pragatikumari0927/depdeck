# ADR-0034: Show additional dependency roles in an opt-in appendix

**Date:** 2026-11-30

**Status:** Accepted on 2026-12-19 for peer and bundled declarations (Slice 1).
Transitive traversal remains proposed.

**Amends:** ADR-0002 only for an explicitly requested declaration appendix.
The Roster, Card membership and single Tag rule stay unchanged.

**Issue:** [#79](https://github.com/pragatikumari0927/depdeck/issues/79)

**Related decisions:** [ADR-0002](0002-directs-only-deck.md),
[ADR-0011](0011-root-roster-and-tag-enum.md),
[ADR-0027](0027-direct-lockfile-version-enrichment.md)

## Context

The current Deck represents the root direct dependency Roster. The
lockfile reader in ADR-0027 records a version pin for a direct entry. It
does not resolve dependency edges, which are needed to tell a transitive
instance from an unrelated record in the lockfile.

## Decision for Slice 1

A peer requirement describes compatibility. A bundled declaration records
packaging intent. Neither proves installation or archive contents. Keep these
facts in a separate, labeled appendix so they cannot affect Card counts,
Tags, assessment, Flavor, Check or Atlas totals.

Root Scan accepts `--include peer,bundled` or either category alone.
MCP `list_deck` and `render_deck` accept the same selection as a unique
`include` array. A Tag filter selects direct Cards only. Check, standalone
lookups and Workspace Decks have no appendix option.

Read both roles from the same root manifest snapshot as the direct Roster.
Use the peer's own range and optional metadata. Honor both bundle spellings,
arrays and booleans. Expand true from `dependencies` only. If the spellings
disagree, show a warning and no bundled rows. Keep overlapping roles,
deduplicate within each role and sort peers first, then bundled names.
Use the existing direct declaration precedence for bundled version context.

CLI Scan JSON and MCP list responses add optional `data.additional` in
schema 1.1 (1.3 with GitHub enrichment). Cargo rejects the selection.
Existing requests omit it. Render metadata remains unchanged.
Use the existing HTML renderer, with a combined 2,000-row ceiling and a
512 KiB limit on the whole opt-in page. Keep the ordinary 47-Card fixture
below 150,000 bytes. Appendix rows require no extra fetches or cache reads.

The [SPEC](../SPEC.md#dependency-appendix) defines error handling, output
fields and exact limits.

## Deferred proposal for Slice 2

The following traversal requires separate approval. Slice 1 rejects
`transitive` and does not traverse any lockfile edges.

- `transitive` lists reachable instances from npm lockfile versions 2 and 3.
  Use the `packages` map, dependency edges, and npm's resolution order from
  each issuer, including hoisting and scoped names. Seed traversal with root
  direct dependencies. Include an instance only when reached from another
  package and it has no matching root direct instance. Key by lockfile
  package path so distinct versions or locations remain distinct. Keep
  an explicit status for missing, unsupported, or partially understood
  lockfiles. Flag stale roots whose declarations disagree with the manifest.
  Stop at unresolved edges and explain the resulting coverage gap.
  Do not infer reachability from path depth alone. Do not execute npm, read
  installed packages, or follow lockfile links outside the project.

See npm's definitions of [peer and bundle declarations](https://docs.npmjs.com/cli/v11/configuring-npm/package-json)
and the [lockfile package map](https://docs.npmjs.com/cli/v11/configuring-npm/package-lock-json).

## Verification

Use offline manifests for overlapping roles, optional peers, malformed fields,
aliases, booleans, conflicting declarations and both limits. Compare real CLI
and MCP responses, default output, request counts and escaped HTML. Verify
keyboard navigation and layout in Chromium.

Before considering Slice 2, test hoisted, nested, scoped and unrelated
instances, duplicates, cycles, stale roots, missing edges, workspace links
and traversal bounds on reviewed lockfile fixtures.
