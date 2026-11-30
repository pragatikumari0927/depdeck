# ADR-0035: Route private npm lookups through explicit local configuration

**Date:** 2026-11-30

**Status:** Proposed

**Issue:** [#80](https://github.com/pragatikumari0927/depdeck/issues/80)

**Related decisions:** [ADR-0003](0003-degraded-cards-and-fetch.md),
[ADR-0004](0004-on-disk-http-cache.md),
[Threat model](../THREAT_MODEL.md)

## Context

depdeck currently uses fixed public npm endpoints. A private registry
can expose package metadata with a bearer token and may have no public
download counts. The critical choice is which data can leave the machine
and which configuration can direct an authenticated request.

## Proposed decision

- Add an explicit `depdeck scan --registry-config <path> [project]` mode.
  Read the named user-supplied config once and describe it as trusted
  operator input. Keep the no-config Scan path on its existing public
  endpoints. A config maps exact npm names and scopes to named routes.
  Each route is either public npm or an approved HTTPS origin and fixed
  base path. Exact names take precedence over scopes. Reject conflicting
  routes and leave unmatched names unassessed in this mode. Never
  infer a route from the manifest, lockfile, or URLs returned by a registry.
- Private routes reference token environment variable names. Keep token
  values out of configuration files, command arguments, MCP input, Go
  errors, cache keys, and generated output. Use scoped credentials for the
  exact configured origin and path. Use the platform TLS trust store,
  reject redirects and response-supplied follow-up URLs, and enforce existing
  request timeouts and size limits. Defer npm configuration discovery,
  token refresh, Basic authentication, and insecure TLS modes.
- Fetch metadata only for private routes. Do not send private names to npm's
  public downloads API or fall back to any other route after an error.
  Show the selected version's publish and license fields when verified.
  Leave weekly downloads and Rarity unavailable, keeping that state
  separate from a metadata failure. Do not move private results into
  Check until a separate decision covers its publish age, license, and
  complete failure semantics.
- Use an additive private result with a logical Source value such as
  `npm_private`. Use only generic source labels in HTML and JSON. Map
  401 and 403 to explicit authentication and access-denied result kinds
  for this opt-in result. Keep existing public npm codes unchanged.
  Return bounded fixed messages and never include raw response bodies,
  URLs, credentials, or headers. Reject response fields that echo the
  configured credential before they reach the shared result. Treat a
  missing token as a local input error before any request for that scan.
- Bypass persistent caching for authenticated metadata initially. If added
  later, key it to a grant and an origin without storing secrets, and
  define revocation handling. Use separate per-route networking bounds
  and preserve the current public cache and Rarity rules for expressly
  public entries.
- Document that private names and metadata can appear in the resulting Deck
  and JSON. The operator controls output destinations. Keep this first
  release CLI-only and add no credential parameters to the MCP tools.

This approach follows the principle in npm's
[credential scoping documentation](https://docs.npmjs.com/cli/v11/configuring-npm/npmrc#auth-related-configuration)
of sending a credential only to its intended registry. It does not
interpret `.npmrc` files.

## Verification required if accepted

- Use offline TLS fixtures to verify explicit routing, scope precedence,
  mismatches, missing tokens, auth responses, unavailable downloads,
  and preserved public behavior. Assert credentials are confined to
  configured requests and private names are absent from public requests.
- Assert that logs and generated output exclude credentials and internal
  endpoint details, and that authenticated responses leave no persistent
  cache entries. Exercise redirect handling, bounded bodies, and the same
  configuration behavior on Windows, Linux, and macOS.

## Decision needed

Approve the config source, route defaults, and first release's bearer
token and private-metadata scope. Admit the additional result shape and
Source through the SPEC and accepted ADR before implementing them.
