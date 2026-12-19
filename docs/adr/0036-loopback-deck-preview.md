# ADR-0036: Serve a Deck preview on loopback

**Date:** 2026-11-30

**Status:** Proposed

**Issue:** [#81](https://github.com/pragatikumari0927/depdeck/issues/81)

**Related decisions:** [ADR-0006](0006-self-contained-deck-html.md),
[ADR-0019](0019-cli-path-and-output-contract.md)

## Context

Scan produces a self-contained HTML file. A live preview would let someone
browse an updated Deck while editing the manifest. It should reuse the
same renderer and keep the current file-based workflow.

## Proposed decision

- Add `depdeck serve [path]` with the same project input as Scan. Bind to
  `127.0.0.1` on an OS-selected port and print the exact loopback preview
  URL once the listener is ready. Do not expose a bind-address flag or
  start a browser automatically in the first release.
- Assess and render once on startup. Watch the root manifest and adjacent
  lockfile with bounded polling, a debounce window, and one scan in flight.
  Reuse the current npm cache, fetch limits, and cancellation. Reassess on
  project input change only. A browser request never triggers registry work.
  Reloading the browser shows the most recent successful render.
- Publish a complete immutable in-memory HTML snapshot after each successful
  render. Keep the last good snapshot if a later local input is unreadable,
  and tell the operator it is stale through the terminal. Do not publish a
  temporary or partly generated Deck. Shut down HTTP and assessment work
  cleanly when the user stops the command.
- Use the canonical renderer's bytes for the page and an explicit download
  endpoint. The downloaded file remains standalone and can be opened
  offline. Preview uses no CDN, background browser fetch, or reload script.
  Existing Scan continues to generate the same offline file.
- Serve only the preview and download paths under an unguessable session
  prefix on loopback. Verify the request Host against the actual local
  listener. Require a same-origin Origin header when present and reject
  browser fetch metadata from another origin when present. Allow GET and HEAD and use
  no-store headers. Keep static files, directory listings, absolute
  project paths, process configuration, and credentials outside the
  response. Apply size, connection, and time bounds and document that the
  preview URL is private to the operator's session.

## Alternatives

- Replace Scan with a web server. This would remove a useful offline
  workflow and break callers that expect a standalone file.
- Rescan on every HTTP request. This would let browser activity cause
  repeated registry work and make preview latency unpredictable.
- Add WebSockets or background reload requests. Manual reload can show the
  updated in-memory snapshot with a smaller browser and server surface.

## Verification required if accepted

- Use offline fixtures for startup, update coalescing, failed assessments,
  lockfile edits, cancellation, and stable bytes. Assert the downloaded HTML
  matches a canonical render of the same assessment data and loads offline.
- Assert loopback-only binding, Host and origin validation, path boundaries,
  request methods, and clean shutdown on supported platforms. Assert that
  HTTP traffic causes no npm requests. Keep the CLI and MCP contract tests
  for the current Scan and render paths.

## Decision needed

Approve or revise the loopback boundary, automatic reassessment on local
input changes, and browser reload behavior. Record the accepted limits and
CLI output contract in the SPEC before implementing the server.
