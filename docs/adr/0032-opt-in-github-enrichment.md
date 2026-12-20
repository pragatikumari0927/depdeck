# ADR-0032: Offer opt-in GitHub repository facts

**Date:** 2026-11-30

**Status:** Accepted

**Implementation:** Available in source builds with #77.

**Issue:** [#77](https://github.com/pragatikumari0927/depdeck/issues/77)

**Amends:** [ADR-0003](0003-degraded-cards-and-fetch.md) to allow a second
Source within the opt-in GitHub result. Top-level Fetch errors remain npm-only.

**Related decisions:** [ADR-0004](0004-on-disk-http-cache.md),
[ADR-0008](0008-json-envelope.md),
[ADR-0009](0009-rarity-thresholds.md),
[ADR-0025](0025-mcp-canonical-deck-renderer.md), and
[ADR-0031](0031-opt-in-npm-workspace-deck.md).

## Context

npm package metadata can identify an upstream repository. Multiple npm
packages can share it, and the declaration can become stale. A repository's
public star count provides context about that repository. npm downloads
remain the basis for each package's Rarity.

The current pipeline uses top-level `errors` to identify failed npm lookups.
Stats, Flavor, renderer notices, and Check depend on that meaning. GitHub
is an optional source of context after those steps.

## Decision

1. **Make GitHub a per-call opt-in.** Add CLI Scan `--github` and optional
   boolean `github` to MCP `list_deck`, `get_card`, and `render_deck`.
   Keep Check on its npm-only path. Adopt public repository stars as
   the first fact. Issue counts, credentials, and private data are
   outside scope.
2. **Use the repository declared by npm.** The selected version's
   repository field takes precedence. Fall back to package-level
   metadata only when that field is absent. Validate and normalize
   the owner and repo from supported GitHub HTTPS and npm shorthand
   forms. Use a fixed public GitHub API endpoint and reject redirects.
   Send only the repository identity. Accept stars only from a
   matching public repository response.
3. **Record independent results.** Return the normalized repository and
   known stars, a nested GitHub Fetch error, or a skip reason in an
   optional `github` field. A GitHub failure preserves all existing
   npm facts and decisions. Opted-in JSON carrying Cards uses schema
   1.3, including grouped scans. The default 1.1 and workspace-only 1.2
   responses keep their shapes. The `render_deck` envelope remains 1.1.
4. **Bound GitHub separately.** Run after npm assessment, deduplicate
   repositories across Cards, and consult the cache first. Allow one
   in-flight GitHub request per process and at most 20 network
   attempts and eight seconds per assessment. Stop new requests for a
   rate-limited assessment. Skip npm-degraded Cards and workspace-local
   references. Preserve the existing Tag filter's selection in
   MCP `list_deck` before starting GitHub work.
5. **Preserve cache compatibility.** Key GitHub entries by their own
   Source and normalized repo. Reuse the existing positive, negative,
   and ETag cache rules. Keep only bounded, normalized repository
   data in npm and GitHub caches. Reuse fresh legacy npm cache
   entries, and request an unconditional npm refresh for expired
   legacy entries during opt-in. `--no-cache` bypasses both caches.

The [GitHub enrichment SPEC](../SPEC.md#github-enrichment)
owns the supported syntax, result shapes, status handling, exact limits,
and verification criteria.

## Alternatives

- Search GitHub by npm package name. A match would be a guess, and search
  would disclose a package identity without an npm-declared repository.
- Put GitHub errors in the existing `errors` array. This would change
  Rarity, Flavor, and Check paths that use the array to detect npm failure.
- Fetch GitHub data by default or require credentials. Default calls would
  contact a new service, and credentials would add a private-data boundary.

## Verification before shipping

Use offline clients and synthetic fixtures to verify repository identity,
Source-specific failures, cache migration, budgets, and Linux, macOS, and
Windows behavior. Preserve npm-only CLI and MCP contracts, deterministic
HTML, and the single-Roster size regression. Check the opt-in renderer and
both Workspace Deck paths against the SPEC.
