# ADR-0028: Report npm package unpacked size

**Date:** 2026-11-25

**Status:** Accepted for Slice 1 on 2026-12-19

**Issue:** [#84](https://github.com/pragatikumari0927/depdeck/issues/84)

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

## Decision

Expose `unpacked_size_bytes` on a successfully assessed Dependency and on
the standalone MCP Card. Use the selected version's `dist.unpackedSize`
from the same npm metadata as the license and publication date. Keep the
existing range selection even if a lockfile records a different version.

- Accept JSON integer literals from 0 through 9,007,199,254,740,991. This
  keeps the byte count exact in clients that use binary64 numbers. Omit
  missing, null, invalid and out-of-range values without a new Fetch error.
- Preserve the existing degraded-Card contract. A failed metadata or
  downloads lookup omits size along with the other npm facts. Showing
  partial facts would require a separate decision about source failures.
- Display **Package size (unpacked)** in the HTML Deck. Use binary units
  and distinguish `0 B` from `Unavailable`. Keep exact bytes in JSON.
- Keep size out of Rarity, Chaos, Flavor and Check policy. Preserve CLI
  exit codes, MCP inputs, render metadata and existing schema versions.

## Consequences

The cache serves different ranges for one package. Keep only the optional
size from each version's `dist` object. Never request a tarball. If the
extra fields would exceed the retained metadata limit, omit them for the
whole document before applying the existing limit. Older entries remain
usable. A 304 response refreshes the same facts. Only a new metadata body
can supply a missing size.

Consumers can compare individual published payloads. An `install_size`
field would imply knowledge of the local filesystem. Compressed download
length and the sum of dependency sizes answer different questions. Neither
belongs in this statistic.

## Verification

Use offline fixtures for selection across ranges, invalid sizes, known zero,
legacy cache entries, conditional refresh, retention bounds and failed
downloads. Check request counts, CLI and MCP parity, unchanged policy
results and the visible HTML label and missing state.
