# ADR-0028: Report npm package unpacked size

**Date:** 2026-11-25

**Status:** Proposed

**Issue:** [#84](https://github.com/pragatikumari0927/depdeck/issues/84)

This is a proposal for review. It does not change the current SPEC, JSON,
HTML, CLI, or MCP contracts until accepted.

## Context

Issue #84 asks for an `install_size` statistic, but npm's registry does not
report the disk space a project will use after installation. Its package
metadata includes the optional `dist.unpackedSize` value, which npm defines as
the total bytes of the unpacked files in the published tarball. It does not
include dependency trees, filesystem allocation, package-manager metadata, or
other `node_modules` overhead. See the [npm registry package metadata
specification](https://github.com/npm/registry/blob/main/docs/responses/package-metadata.md#dist).

depdeck selects an npm assessment version from the declared version range.
That version may differ from the root lockfile's `resolved_version`. Calling
the registry value an installed size would therefore promise more than the
available data proves.

## Proposed decision

- Expose an optional `unpacked_size_bytes` field on `Dependency` and the
  standalone MCP `Card`. Represent it as an optional integer; omit it when
  missing or invalid, and preserve a registry-reported zero as zero.
- Read it from `dist.unpackedSize` for the version selected by depdeck's
  existing registry version-selection rules. Do not fetch the tarball or add a
  network request.
- Label the value **Package size (unpacked)** in the HTML Deck. Describe it as
  the published payload size for the assessed npm version, not installed disk
  usage and not the size of the full dependency tree.
- If package metadata contains a non-negative integer size, retain that known
  fact even when a separate weekly-download lookup fails. Omit it when package
  metadata itself could not be verified. Keep weekly-download Unknown distinct
  from zero.
- Do not use this field in Rarity, Chaos, or Check. Preserve the current Check
  policy, exit codes, tool names, and assessment semantics.
- Keep it optional in JSON schema 1.1. No schema version bump is required for
  this additive field. Existing cached packuments without the field remain
  valid; size stays unavailable from those entries until their normal cache
  refresh.

## Consequences

The field is a useful comparison of one selected package payload. It is not a
prediction of installed project size. Consumers must handle its absence. Cards
may show an available package size while another fact, such as weekly
downloads, has a Fetch error.

The current metadata stream retains only the fields depdeck uses. Supporting
this field requires retaining the selected version's `dist.unpackedSize`,
validating it as a non-negative integer, and carrying it through CLI JSON, MCP,
and HTML without changing other facts. Tests must use local fixtures and must
not download package tarballs.

## Alternatives considered

- **Call it `install_size`:** rejected in this proposal because the metadata
  value does not represent installed filesystem usage.
- **Measure the tarball's compressed byte length:** deferred because it needs
  a tarball request and still does not measure unpacked or installed size.
- **Extract packages locally and measure `node_modules`:** rejected for this
  statistic because depdeck does not install packages and must remain
  observational.
- **Use the lockfile's resolved version:** deferred. That would need registry
  lookup by an exact version and a separate rule for projects without a
  supported lockfile. This proposal keeps the existing assessed-version
  behavior.
- **Use size in Check:** rejected because package size is descriptive context,
  not a pass/fail policy in the current product.

## Verification required if accepted

- Fixture tests cover known size, known zero, absent size, null, negative,
  fractional, wrong-type, and out-of-range values.
- When several versions exist, size follows the same version selected for
  license and publish recency.
- A size from successful package metadata remains visible if the separate
  downloads request fails; size is absent if package metadata fails.
- CLI JSON, `list_deck`, `get_card`, `check_deck`, `render_deck`, and HTML
  preserve their existing contracts and display the same verified fact.
- Check results and exit codes do not change because of size.
- Identical assessment inputs produce deterministic HTML; tests make no live
  npm requests and download no tarballs.

## Decision needed

Review the proposed public field name and label. If `install_size` is required,
define it as the npm unpacked package payload and explain that it is not
installed disk usage. Otherwise, accept `unpacked_size_bytes` as proposed.
