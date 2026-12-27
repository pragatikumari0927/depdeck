# ADR-0039 — Unambiguous npm inputs

**Status** Proposed

This clarifies [ADR-0027](0027-direct-lockfile-version-enrichment.md) for
direct dependency groups and lockfile pins. It leaves registry selection
and the optional peer and bundle appendix unchanged.

A repeated dependency group ending in null can silently clear the roster.
Reject repeated direct groups and repeated package names within one group
after decoding escapes. Workspace scans apply this rule to name and workspaces
as well. Ignore case variants and retain normal cross-group precedence.

The manifest determines Card membership. The lockfile supplies optional
context. Reject all pins on invalid JSON or duplicate recognized header keys.
For a valid table, isolate an ambiguous direct entry to that package. Require
one nonblank string version and preserve it verbatim. A v2/v3 link does not
establish an installed version, so omit pins on linked entries or invalid or
repeated link flags. Never follow a link. The v1 format ignores this flag.

Regression tests cover manifest errors through CLI and MCP, workspace
members, escaped duplicates, lockfile formats 1–3 and unaffected sibling pins.
