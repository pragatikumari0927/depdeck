# ADR-0029: Export one Card as a deterministic PNG

**Date:** 2026-11-25

**Status:** Proposed

**Issue:** [#83](https://github.com/pragatikumari0927/depdeck/issues/83)

This proposal does not change the current CLI or renderer contract until it is
accepted.

## Context

ADR-0006 defines `scan` as one deterministic, self-contained HTML Deck.
Issue #83 requests an individual Card image without replacing that Deck or
changing the default `scan` output. ADR-0026 requires artwork to stay local,
reviewed, deterministic, and independent of Rarity.

The HTML renderer depends on browser layout and platform fonts. Capturing its
screen output would need a browser at runtime and could produce different
pixels across browser versions, operating systems, and font installations.
A PNG renderer therefore needs its own drawing path while sharing the same
assessed Card data.

## Proposed decision

- Add a separate CLI command, `depdeck export-card`, with a required exact
  `--name` and an optional project path. The name must match a direct Card in
  the project's root manifest. The command uses the shared assessment pipeline
  and does not replace or alter `scan` or `deck.html`.
- Accept `--out` for an explicit output path. By default, write a safe,
  deterministic filename under a `cards/` directory beside `package.json`,
  derived from the complete package identity. Refuse to overwrite an existing
  PNG. Keep all generated file paths separate from the manifest and lockfile.
- Render the PNG with a separate Go raster drawer using the standard-library
  `image`, `image/draw`, and `image/png` packages. Share the assessed Card
  view-model, Rarity, Field Journal, Notice, and artwork identity logic with
  the HTML renderer; do not duplicate assessment or fetch logic.
- Draw an original 5×7 bitmap font as checked-in Go source data. Use a fixed
  scale and palette. This avoids platform-installed fonts and external font
  files, and suits the pixel-art design. Package names are validated npm names;
  tests must cover every character the Card text can contain.
- Use a fixed 960-pixel width and a content-driven height capped at 2400 pixels.
  Wrap long names and copy at word or character boundaries without clipping.
  Reject output that cannot fit within the cap with a clear error; never silently
  truncate a package name or factual value.
- Render the rarity seal and package artwork separately. Draw curated artwork
  only for exact catalog identities with the existing provenance and trademark
  rules. Draw the deterministic hash fallback for other package names. Do not
  convert fetched strings into SVG, CSS, or executable markup.
- Include the declared version, resolved version when present, rarity or
  Unknown state, available statistics, Field Journal, Special Move, and an
  Archive Notice for degraded data. The PNG is a static image and carries no
  interactive filters or Atlas.
- Preserve known facts when another registry fact is unavailable, and show
  unavailable values as Unknown rather than zero. Keep Check policy and exit
  semantics unchanged.
- Encode PNG output deterministically for identical assessed data and renderer
  version. The HTML Deck remains byte-deterministic under ADR-0006.

## Consequences

The PNG is a single Card export, not a second Deck format. Its visual layout
will follow the Pixel Archive colors and card reading order, but it will not
match browser typography pixel for pixel. The fixed bitmap font, raster
geometry, palette, and artwork mapping must be covered by rendering fixtures.

The command needs no browser, Node runtime, network asset, or added Go module.
Assessment may still contact npm as `scan` does; opening or viewing the
resulting PNG is offline. If assessment data is unavailable, the Card remains
exportable with Unknown values and a readable Notice.

## Alternatives considered

- **Capture the existing HTML Card in Chromium:** rejected because it adds a
  browser runtime requirement and makes PNG bytes depend on browser and font
  versions.
- **Add a browser automation dependency to the executable:** rejected because
  it still requires a separately installed browser and expands the release
  and support surface.
- **Use a third-party Go raster package and external font:** deferred because
  the standard library is sufficient for pixel drawing and the font would add
  a dependency and license obligation.
- **Replace or modify `scan` output:** rejected because it conflicts with
  ADR-0006 and would break existing command behavior.

## Verification required if accepted

- Offline fixtures cover every Rarity, Unknown, known zero downloads, missing
  fields, degraded Cards, long and scoped names, special characters, and
  hostile values.
- Tests verify output naming, existing-file refusal, path safety, output cap,
  no manifest or lockfile replacement, and no external asset requests.
- Same fixture and renderer version produce byte-identical PNG bytes.
- Pixel snapshots cover Vite's curated mark, fallback artwork, every rarity
  seal, and Archive Notices at native size.
- CLI tests preserve current `scan`, `check`, JSON, MCP, and exit-code behavior.
- The PNG remains within a documented file-size budget for the maximum
  supported Card height.

## Decision needed

Confirm the separate `export-card` command, exact-name direct-dependency scope,
fixed-width raster format, and custom bitmap font. If exact visual parity with
the HTML Card is required instead, approve the browser runtime and its version
management as a separate tradeoff.
