# ADR-0023: Use patched Go toolchains for source and release builds

**Date:** 2026-11-20
**Status:** accepted
**Supersedes:** [ADR-0020](0020-go-security-minimum.md).

## Decision

Set the minimum Go compiler to 1.26.11 and keep Go 1.26 language compatibility.
Test the minimum and current stable versions in CI. Use the current security
patch when building from source. On the Go 1.27 line, use 1.27.4 or a later
security patch.

Use Go 1.27.4 for the current release archives. Preflight verifies the exact
compiler, disables automatic toolchain switching, and runs govulncheck under
that compiler before packaging. Record the compiler embedded in the staged
Homebrew executable. Recheck the upstream Go security releases before the
next release.

## Rationale

The Go 1.26.9 source scan reached certificate verification used by depdeck's
HTTPS client. Go 1.26.10 fixes the affected certificate trust behavior.
Go 1.26.11 also includes the November fixes to the standard library and build
toolchain. Source scans with 1.26.11 and 1.27.4 reported no findings.
[Certificate advisory](https://pkg.go.dev/vuln/GO-2026-6809) ·
[Go release history](https://go.dev/doc/devel/release)

## Consequences

The minimum affects builds from current source. See [ADR-0017](0017-go-runtime-and-npm-version-ranges.md) for the MCP SDK
and semver dependency history. CLI, MCP, JSON, HTML, and archive
formats retain their existing contracts.

## Update: December 2026 security patches

**Date:** 2026-12-25

Go 1.26.12 and Go 1.27.5 (released 2026-12-08) fix standard-library
vulnerabilities that govulncheck reports as reachable from depdeck when it is
built with 1.26.11 or 1.27.4. The minimum Go compiler is now 1.26.12, and
release archives and public Go module installs use Go 1.27.5. The staged and
public Homebrew checks require a compiler at or above Go 1.27.5. CI runs
govulncheck on stable Go and on both pinned versions, read from `go.mod` and
`release-preflight.yml`. The published v1.1.0 archives were built with Go
1.27.4 and are unchanged; the next release uses the bumped toolchain.
