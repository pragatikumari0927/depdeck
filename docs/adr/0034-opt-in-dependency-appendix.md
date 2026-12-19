# ADR-0034: Show additional dependency roles in an opt-in appendix

**Date:** 2026-11-30

**Status:** Proposed

**Issue:** [#79](https://github.com/pragatikumari0927/depdeck/issues/79)

**Related decisions:** [ADR-0002](0002-directs-only-deck.md),
[ADR-0011](0011-root-roster-and-tag-enum.md),
[ADR-0027](0027-direct-lockfile-version-enrichment.md)

## Context

The current Deck represents the root direct dependency Roster. The
lockfile reader in ADR-0027 records a version pin for a direct entry. It
does not resolve dependency edges, which are needed to tell a transitive
instance from an unrelated record in the lockfile.

## Proposed decision

- Add an explicit `depdeck scan --include peer,bundled,transitive [path]`
  option. Allow callers to pick any subset. Keep ordinary Scan, Check,
  Rarity Atlas counts, and existing MCP behavior tied to the direct Roster.
  Use a labeled appendix in HTML and an optional `data.additional` object
  in the existing Scan envelope. Place the category on appendix entries
  as a separate `kind`. Leave the direct Card Tag enum and its meaning intact.
- `peer` lists each root `peerDependencies` declaration with its range and
  `peerDependenciesMeta.optional` flag. It makes no claim about installation.
  Preserve the peer declaration when the same name also has a direct Card.
- `bundled` lists the package names declared for bundling. Honor both
  `bundleDependencies` and `bundledDependencies` and npm's array and boolean
  forms. If both keys supply conflicting declarations, report the ambiguity.
  Attach an existing declared version when available. Explain any bundled
  name with no matching declaration. Treat this as packaging intent without
  claiming that a published archive contains the package.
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
- Use lockfile versions and manifest declarations as source facts for
  appendix rows. Avoid registry calls for these rows. Keep downloads, Chaos,
  Flavor, policy verdicts, and rarity seals on the direct Deck. An appendix
  row shows its role, declared requirement or lockfile version when known,
  and its documented source.
- Sort by kind, package name, and lockfile path. Preserve the 150 KB budget
  for the standard 47-Card fixture. Set a separate limit for appendix work,
  with a proposed cap of 2,000 rows and 512 KiB for the resulting HTML.
  Return a clear error before writing output on limit violations. Prove
  path containment and traversal bounds before adding the transitive mode.

See npm's definitions of [peer and bundle declarations](https://docs.npmjs.com/cli/v11/configuring-npm/package-json)
and the [lockfile package map](https://docs.npmjs.com/cli/v11/configuring-npm/package-lock-json).

## Verification required if accepted

- Build the peer and bundle slice first. Test alias spellings, booleans,
  optional peers, overlap with direct dependencies, and malformed entries.
- Compare transitive traversal against npm-generated offline fixtures with
  hoisted and nested instances, optional packages, missing edges, cycles,
  workspace links, duplicates, and unrelated lockfile records. Check
  stable ordering, JSON shape, HTML escaping, size, and zero additional
  network requests. Retain all root-only Scan and Check tests.

## Decision needed

Approve or revise the appendix and the reachable-lockfile definition of
transitive. Set the bounds against representative fixtures before accepting
an update to the SPEC. Keep ADR-0002 in effect for standard Decks.
