# Testing

Use a patched Go toolchain that meets the minimum in `go.mod`. Application
tests use local fixtures and may start loopback HTTP servers. Download missing
Go modules before running tests. Application tests do not depend on live npm.

## Checks

Run these commands from the repository root:

```sh
go test ./...
go vet ./...
go test -race ./...
```

Run the race check where the Go toolchain and compiler support it. Record any platform limit. Run the repository lint and security checks described in [DEVELOPMENT.md](DEVELOPMENT.md) and [SECURITY.md](SECURITY.md).

The [CI workflow](../.github/workflows/test.yml) tests the minimum and stable Go
versions on Linux and Windows, and stable Go on macOS. The minimum comes from
the `go.mod` `go` line.

Pull requests run the native macOS suite on Intel (`macos-26-intel`) and
cross-compile the CLI and test binaries for Apple Silicon with CGO disabled.
This keeps PRs out of the congested arm64 queue. Pushes to `main`, tag pushes
and manual runs still execute the suite on Apple Silicon (`macos-latest`).
Both paths require a successful native test run. An abandoned job fails the gate.

The Linux jobs run race tests and the
stable Linux job records statement coverage. The security job runs the Node
tests, Go lint, vulnerability scanning, and secret scanning. Vulnerability
scanning runs govulncheck three times: on stable Go, on the `go.mod` minimum,
and on the release compiler pinned in `release-preflight.yml`.
The `quality-gate` job depends on the complete test matrix, browser job, and
security job. It runs even when a dependency fails or is skipped, and succeeds
only when all three job results are `success`.

[Protect main](https://github.com/pragatikumari0927/depdeck/rules/27721173)
requires `quality-gate` and `public-install-gate`. Pull request branches
must be up to date with `main` before merging. The
[public install workflow](../.github/workflows/public-release-installs.yml)
runs the Go and Homebrew installs when a PR changes the install workflow or
its verification inputs. For other PRs, the gate verifies that both installers
were intentionally skipped.

CI runs on pull requests, pushes to `main`, and tag pushes. Feature branch
pushes run CI through their open pull request. To check a branch before
opening one, a maintainer can run the `test` workflow for that branch from
the GitHub Actions tab.

## Acceptance coverage

- Parser: valid and invalid manifests, omitted and empty fields, unsupported declarations, and size limits.
- Cache: round trips, expiry, corruption, bounded reads, and write failures.
- Registry: semver selection compatible with common npm ranges, malformed data, timeouts, redirects, body limits, and fetch errors.
- Pipeline: all check outcomes and incomplete assessments, with a fixed clock and no network dependency.
- CLI: current-directory default, exit codes, stdout and stderr separation, JSON envelope, HTML output, and write failures.
- MCP: all four tools, schema major-version use, structured content, tool errors, a preserved assessment when npm fetch fails, and canonical Deck rendering with offline fixtures.
- HTML: hostile package names and versions do not create markup or script.

For each ticket, record commands and results in its completion notes. Do not claim a check passed if it did not run.

## Cargo declarations

Run `go test ./... -run 'Cargo|TestReleaseBinaryOffline' -count=1` and
`go test ./pkg/parser -run '^$' -fuzz '^FuzzCargoManifest$' -fuzztime=5s`.
The process test uses the built CLI and an SDK stdio session without a
usable npm cache. Check the independent declaration values, both envelope
identities, identical HTML and refusal to overwrite. Parser tests cover
quoted target tables, aliases, malformed and duplicate TOML, and limits.

For local acceptance, copy only the selected package's Cargo.toml and
Cargo.lock to a disposable directory. Do not install or compile the package.
For casefile-exec 0.1.0, expect five normal Cards and one development Card.
Both Windows declarations of windows-sys survive, and libc retains its Linux
selector on every host. Compare CLI --out - with MCP cargo-deck.html.
Check filters, keyboard focus, offline loading and no npm rank or policy.
Manually select **Runtime** in `cargo-deck.html` and enter part of a visible
Card’s local name in **Find by name**. Only matching Runtime Cards should
remain. Clear the field to restore all Runtime Cards. Cargo Atlas totals
should stay fixed throughout.

For opt-in measurements use a temporary CARGO_HOME and a synthetic archive.
Compare `--cargo-weights` with `cargo_weights: true`. Verify compressed bytes
and regular file contents independently. Repeated roles share one ranking
entry. Compare HTML with matching `--project-label` and `project_label`.
Run `go test ./pkg/parser ./pkg/render ./cmd/depdeck -run 'Cargo|TestReleaseBinaryOffline' -count=1`.
No real cache contents are required.

## Package weight and HTML size

Run the [renderer tests](../pkg/render/render_test.go) and benchmark from the repository root.

```sh
go test ./pkg/render -run '^(TestPackageSize|TestPackageWeight.*|TestDeckSizeFor47Cards)$' -count=1 -v
go test ./pkg/render -run '^$' -bench '^BenchmarkRender47$' -benchmem -count=5
```

The root Deck ranks up to five known unpacked sizes by exact bytes, largest
first. The tests place 1,025 bytes ahead of 1,024 even though both display
as `1 KiB`, then break ties by ascending package name. They check escaped
names, repeatable output, known zero, missing sizes and an empty Roster.

The size test logs the uncompressed HTML length and fails at 150,000 bytes
or more. The benchmark renders the same 47-Card fixture to `io.Discard`
and reports time and allocations per render. It excludes npm and file I/O.

## GitHub enrichment

```sh
go test ./internal/github ./pkg/registry -count=1
go test ./cmd/depdeck -run 'TestGitHubRouting|TestReleaseBinaryOffline' -count=1
```

The transport tests inspect the fixed destination and headers. The subprocess
tests use loopback npm and GitHub fixtures and separate temporary caches.
The release-binary test uses seeded entries and a proxy that records unexpected
requests. No GitHub credentials or live registry calls are needed.
The Chromium workspace fixture checks a verified zero and a failed lookup
in the rendered Cards. The root fixture checks that default Cards omit the
repository row. Neither fixture contacts GitHub.

## Pixel Archive verification

This historical record covers the Pixel Archive feature branch on 2026-11-14
with Go 1.27.4, Node 24.19.0, and Chromium 157 on Windows. The race suite used
WSL Linux and GCC 16.2.0. The executable read a seeded cache based on the
six-card Pixel Archive v2 reference. The fixture values are sample npm facts.
Use a CI run for the commit under review to verify later changes.

| Check | Result |
| --- | --- |
| `go test -json ./... -count=1` | 11 packages and 162 tests and subtests passed, with zero skips. Includes renderer, CLI process, and MCP tests. |
| `go test -race ./... -count=1` | All 11 packages passed under WSL Linux. |
| `go vet ./...`, `golangci-lint run ./...`, `go mod verify`, `git diff --check` | Passed. golangci-lint 2.14.0 reported zero issues. |
| `node --test scripts/codex-go-checks.test.cjs scripts/deck-filter.test.cjs` | Four tests passed. |
| Built CLI and MCP stdio | CLI `scan` and `check` data matched MCP `list_deck` and `check_deck`. `get_card` preserved its standalone shape. The degraded Card retained its structured `not_found` error. |
| Browser, local HTML file | All five seals rendered. Atlas counts were 2 / 1 / 1 / 1 / 1 across all Tag filters. The Field Journal and Archive Notice matched the fixture facts. Hostile names, versions, and license strings stayed inert. The Deck made zero external requests. |
| Responsive layout | No horizontal overflow at 320, 390, 768, 1024, or 1440 px. Keyboard focus, reduced motion, forced colors, and the accessibility tree were checked in Chromium. |
| Determinism and size | Repeated CLI renders were byte-identical. The six-Card Deck was 31,685 bytes. The 47-Card CLI stress fixture was 96,372 bytes, and the repository size fixture was 107,101 bytes. Both 47-Card files were below 150,000 bytes. |

The CLI process suite also covers a successful package lookup followed by a
downloads 404 or 500 and a registry record dated in the future. It checks
the HTML messages and the original JSON error kinds and publish date.

## Pixel Archive browser regression

Run `node --test scripts/deck-filter.test.cjs` to check the inline script
without a browser. It tests how name search combines with group filters,
updates the visible count and handles zero matches.

The `browser` job in the test workflow runs an offline Chromium regression on
pushes to main, tag pushes, pull requests and manual dispatch. The required `quality-gate` depends on it.
The job uses Node 24.22.3, the Playwright version pinned in
[CI](../.github/workflows/test.yml) to install Chromium, and the Go 1.26.12
minimum toolchain. It adds one Ubuntu runner and downloads Chromium plus its
system libraries; the exact duration depends on GitHub-hosted runner cache and
package download time.

The test builds a temporary Deck by running
`scripts/browser-fixture/main.go` through the production Go HTML renderer. The
fixture is synthetic, includes the curated `vite` artwork, generated fallback
artwork, all five Rarity states, all three dependency groups, degraded Cards,
and hostile package text. It does not contact npm or use a project cache. The
test renders the ordinary, appendix, Workspace and two Cargo fixtures twice
and compares the output bytes before opening each Deck as a local file in Chromium. The
Workspace Deck includes a local reference and checks keyboard navigation
between manifest sections. The appendix fixture checks keyboard disclosure,
escaped requirements, warning visibility, the 512 KiB limit and filter
independence. Generate it with `go run ./scripts/browser-fixture --appendix`.
The offline process tests compare Scan and MCP results and check that
declarations add no registry requests.

The browser check covers:

- Requests stay within the local HTML file and embedded data URLs.
- Runtime, Development, Optional, and All Cards filters, including hidden
  Card layout and unchanged Rarity Atlas totals.
- On every Deck, typing `<SCRIPT>` in **Find by name** matches only
  the Card with literal `<script>` in its name.
- The Cargo fixtures check Runtime, Development and Build filters, fixed
  Cargo Atlas totals, target-specific declarations, optionality and generated
  artwork. Searching for a crate or its local alias combines with the role
  filter. With synthetic measurements, two roles for the same crate count as
  two Cards but share one ranking entry. Without opt-in the size rows and
  Package weight panel stay absent.
- At 390 CSS pixels, the reference panels start folded. Keyboard users can
  open them with Space and keep focus on the control after resizing.
- Under every filter the root Deck shows **Package weight** with
  `3 of 7 known · 4 unavailable`, followed by `optional-rare` (512 KiB),
  `runtime-legendary` (240 KiB) and `vite` (0 B). The Workspace Deck omits
  the section and uses the same Card name typography.
- With forced colors and reduced motion enabled, the selected filter has a
  double border, scrolling uses `auto` and the Package weight checks still hold.
- The five Atlas counts, semantic landmarks, labeled filter controls, and
  keyboard-visible focus.
- The curated Vite symbol and generated fallback both have visible geometry at
  Card size, and the Rarity seal remains separate.
- Hostile package names and versions as escaped text.
- No horizontal overflow in Card names or Package weight rows at 100% and
  200% root text size at 320, 390, 768, 1024, and 1440 CSS pixels.

Run the check locally with Node 24 and a Chromium executable:

```sh
go run ./scripts/browser-fixture > /tmp/depdeck-browser-fixture.html
go run ./scripts/browser-fixture --workspaces > /tmp/depdeck-workspace-fixture.html
go run ./scripts/browser-fixture --cargo > /tmp/depdeck-cargo-fixture.html
go run ./scripts/browser-fixture --cargo-weights > /tmp/depdeck-cargo-weights.html
node scripts/verify-deck-reflow.cjs /path/to/chromium
```

Set `DEPDECK_SCREENSHOT_DIR` to save full-page PNGs of both Cargo fixtures
at 390 and 1440 CSS pixels with 100% text. CI retains the four images for
seven days as `cargo-deck-screenshots`. Review them visually alongside the
automated geometry and interaction checks. There is no pixel comparison.

The browser test generates its own disposable fixture files. The
`go run` commands are optional for manual inspection. Use
`node_modules/.bin/playwright` from the pinned version to install Chromium as
shown in `.github/workflows/test.yml`. On Windows, pass the path to a local
Chrome or Chromium executable.
GitHub's Ubuntu runner uses AppArmor to restrict the unprivileged user
namespaces that Chromium's sandbox needs. The workflow sets
`kernel.apparmor_restrict_unprivileged_userns=0` on the disposable runner before
the browser step, so CI runs Chromium with its sandbox on. If a local Linux
machine shows "No usable sandbox", use the same setting or an AppArmor profile
for the Chromium binary. Set `DEPDECK_CHROMIUM_NO_SANDBOX=1` only as a last
resort on a disposable machine.

This automation runs Chromium only. It does not claim Firefox, Safari,
screen-reader, or automated WCAG audit coverage. The existing Go renderer tests
remain responsible for the complete HTML contract and escaping regressions.

The [desktop screenshot](assets/pixel-archive-desktop.png) and
[mobile screenshot](assets/pixel-archive-mobile.png) are crops of the
CLI-generated Deck. The [current README demo](assets/deck-demo.gif) is a live
scan of `react`, `vite`, `chalk`, `typescript`, and `fsevents` against the
public package registry on 25 Nov 2026. The Go binary wrote a self-contained
HTML Deck from that scan; headless Chrome then filmed the All, Runtime,
Development, and Optional filters. The five Cards are `chalk` (Legendary,
Runtime), `fsevents` (Legendary, Optional), `react` (Legendary, Runtime),
`typescript` (Legendary, Development), and `vite` (Unknown, Runtime). `vite`
shows as Unknown because the registry response exceeded the size limit in
effect at the time (issue #97). The other facts are live registry results from the
capture date. The GIF includes package identity artwork: the curated Vite
mark and deterministic fallback art, separate from the Rarity seal.

The GIF is 960 by 1050 pixels and has six frames: All (1400 ms), Runtime
(920 ms), Development (880 ms), Optional (920 ms), All (1800 ms), and a
final 40 ms All frame left by the encoder. Visible Card counts are 5, 3, 1,
and 1 for All, Runtime, Development, and Optional. Atlas totals stay at four
Legendary and one Unknown after filtering. The [mobile
screenshot](assets/pixel-archive-mobile.png) is from the same Deck. The
desktop screenshot predates package artwork and is retained as earlier test
evidence. This capture used Chromium. Firefox, Safari, and screen readers
were outside this run.

<img src="assets/pixel-archive-mobile.png" alt="Mobile Deck with collection summary, Rarity Atlas, Tag filters, and the first Card, including package identity artwork" width="375">

## Fuzzing and assessment benchmark

Short fuzz runs exercise the public manifest parser, npm metadata parser, and
MCP output-path validator. Longer campaigns can increase `-fuzztime`:

```sh
go test ./pkg/parser -run '^$' -fuzz FuzzParseFile -fuzztime 30s
go test ./pkg/registry -run '^$' -fuzz FuzzParsePackument -fuzztime 30s
go test ./internal/mcp -run '^$' -fuzz FuzzCleanDeckOutput -fuzztime 30s
go test ./internal/github -run '^$' -fuzz FuzzDeclaration -fuzztime 30s
```

The 47-package shared-pipeline benchmark uses a loopback npm fixture. Each
cold scan starts with a fresh cache and must make 94 requests, one for metadata
and one for downloads per package. Each timed warm scan must make zero requests.
Each iteration also checks for fetch errors and verifies the expected license and download count. Check `requests/op` as well as the exit code. The benchmark reports Go allocations
(`B/op`). It excludes process RSS, HTML rendering and process startup.

```sh
go test ./internal/pipeline -run '^$' -bench BenchmarkPipelineColdWarmScan47 -benchmem -count=5 -benchtime=1x
```
