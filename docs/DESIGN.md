# DESIGN — depdeck Card and Deck tokens

For current HTML guidance, see [Pixel Archive](#pixel-archive-v2--pixel-utility-pop)
and the [shared template](../pkg/render/templates/deck.html). The sections
from Card anatomy through Flavor voice preserve the npm v1 baseline. See
[CONTEXT](CONTEXT.md) for terms and [SPEC](SPEC.md) for the contract.

## Card anatomy

Top to bottom on one Card. One line each.

- Rarity indicator — color swatch plus label `Common` | `Rare` | `Epic` | `Legendary`; field `rarity`. Empty `rarity` gets no hue and no Common stand-in (ADR-0003).
- Name and version — fields `name`, `version`.
- Stats row — weekly downloads, age, chaos, license; fields `weekly_downloads`, `last_publish` (age is derived), `chaos`, `license`.
- Flavor text — field `flavor_text`.
- Special move — field `special_move`; omit when flavor is `none` (no `special_move`, empty `flavor_source`).
- Error indicator — render when `errors` is non-empty.

## Rarity tokens

One named color per tier. Assignment cutoffs live in ADR-0009; this file does not copy them. Mid-chroma so the same hex reads as border or label on light and dark.

- `rarity-common` `#64748B` (v1)
- `rarity-rare` `#2563EB` (v1)
- `rarity-epic` `#7C3AED` (v1)
- `rarity-legendary` `#B45309` (v1)

## Typography

- `font-html` (v1 baseline): `system-ui, "Segoe UI", Roboto, Helvetica, Arial, sans-serif` — HTML Deck only; no external font loads (ADR-0006).
- `font-terminal` (v1 baseline): `ui-monospace, "Cascadia Mono", Consolas, monospace`

The live Pixel Archive template uses `--font-html: system-ui, "Segoe UI", sans-serif` and `--font-display: ui-monospace, "Cascadia Mono", Consolas, monospace`.

## Layout

Target: 47 Cards readable in one desktop page; one column on mobile.

- `card-width` 220px (v1)
- `card-gap` 12px (v1)
- `breakpoint-stack` 640px (v1) — single column below this width
- `breakpoint-wide` 1280px (v1) — six-column grid; 47 Cards ≈ eight rows

Self-contained Deck file: ADR-0006.

## Terminal tokens

These v1 terminal tokens are unimplemented. There is no terminal Deck
renderer or lipgloss dependency in the current code.

lipgloss color names, same rarity hues, shifted for terminal contrast (v1).

- `term-rarity-common` `gray`
- `term-rarity-rare` `blue`
- `term-rarity-epic` `magenta`
- `term-rarity-legendary` `yellow`

`NO_COLOR`: strip all ANSI. Rarity is the text label only.

## Error token

- `error-ink` `#B91C1C` (v1) — error indicator when `errors` is non-empty.

## Flavor voice

Flavor is a deterministic caption of that Card’s own fields; it invents no maintainer, purpose, or GitHub facts. ADR-0005 distinguishes `rule`, `none`, and `ai`.

## Pixel Archive v2 — Pixel Utility Pop

npm and Cargo share one offline HTML design with a Swiss grid, pixel
emblems and beveled Windows 95/98 controls. An optional project label titles the Deck.
Keep the declared Cargo package name and version, when available, visible
even with a custom title.

### Typography, grid, and chrome

- Use the local system sans-serif stack for body copy at 14–16 px with at least
  1.4 line height. Use the local monospace `--font-display` stack for short,
  bold window titles, Atlas labels, and Card headings. Keep names and notes in
  mixed case and allow long names and versions to wrap. Draw pixels in artwork
  and borders so text remains clear at zoom.
- Use `--space-1` through `--space-4` (4, 8, 12, and 16 px) for insets and
  gaps. Align labels and values across Cards. Use `minmax(0, 1fr)` for tracks
  containing long text and keep page padding within the available width.
- Use `--archive-surface` (#16263B), `--archive-panel` (#101D31),
  `--archive-line` (#6A83A4), `--archive-ink` (#F1F5FB), and
  `--archive-muted` (#B9CADF) for the window and its panels. Use a compact
  title bar and square, beveled controls. Give buttons visible default, hover,
  pressed, and keyboard-focus states. Use `aria-pressed` for the active group
  button. Window decoration stays non-interactive.

### Card identity and artwork

Place the full name heading above the 2:1 illustration in a square-cornered
frame. Keep names and version requirements readable at full length. Use
decorative, locally embedded artwork on a shared geometric backdrop. Reserve
reviewed logos for exact npm package names. Generate a deterministic pixel
motif for other names, using a separate namespace for Cargo crates. See
[ADR-0026](adr/0026-offline-package-artwork.md) for provenance and licensing.

### Rarity and Cards

| Label | CSS custom property | Color | Seal |
| --- | --- | --- | --- |
| Legendary | `--rarity-legendary` | #FFDF79 | Gold crown with a star |
| Epic | `--rarity-epic` | #E0A6FF | Violet six-point crest |
| Rare | `--rarity-rare` | #87F2FF | Cyan faceted crystal |
| Common | `--rarity-common` | #D9E5F2 | Slate pixel shield |
| Unknown | `--rarity-unknown` | #FFD8B4 | Peach question mark with a detached pixel |

For npm, reuse each inline SVG seal on the Card and in the Rarity Atlas.
Keep the seal separate from the illustration. Pair each seal with its text
label and show the count, threshold and explanation in the Atlas. Include
zero counts. Under [ADR-0009](adr/0009-rarity-thresholds.md), known zero
belongs to Common. Unknown means the Card has no verified rank.

### Cargo Atlas and Cards

Count declarations across all targets. Pair each role label with the same
shape in the Atlas and on Cards so readers can distinguish roles without
color. Use a triangle for Runtime, a diamond for Development and a square
for Build. Show the local declaration name as the heading and list the crate
separately for aliases. Keep target, source and optionality distinct from
role. Cargo Cards omit npm Rarity, Chaos and Flavor. See
[ADR-0038](adr/0038-offline-cargo-inventory.md).

### Field Journal and Archive Notices

On assessed npm Cards, use a quiet inset panel for the Field Journal.
Keep Flavor separate from two notes. The first links weekly downloads to
the seal. The second covers the dependency group, publish date, recency
at assessment and license. Give missing facts plain labels. With
`--flavor none`, keep the notes and omit Flavor and Special Move.

Use a bordered Archive Notice with a square caution emblem, heading,
plain-language explanation and a next step where useful. Give each distinct
message a static, named note. Map the five fetch kinds and a neutral fallback
to fixed copy. Keep structured errors on the CLI and MCP Faces. Avoid treating
unavailable data as zero or implying that Rarity, Chaos or license availability
measures security.

### Finding Cards

Label the local search field **Find by name**. Trim the query and match it as
a case-insensitive literal substring of the visible Card name. For a
renamed Cargo crate, match both the alias and the declared crate name.
Combine the match with
the selected npm Tag or Cargo role across the entire Deck, including all
workspace sections. Clearing the field keeps the group. **All Cards** keeps
the query. Update the visible count and distinguish no matches from an empty
Deck. Keep Card order, Atlas totals and package weight rankings fixed.

### Responsive and accessible behavior

- At 320–639 px, use one Card column and stack the Atlas above the Deck.
  Keep counts visible and initially fold the reference panels when JavaScript
  is enabled. Allow the controls to wrap. At 640–1023 px, use an Atlas above a
  two-column Deck. From 1024 px, use an Atlas sidebar and a Deck grid that
  uses two Card columns through 1279 px and three from 1280 px.
- Use a named Atlas section, visible text labels, and decorative SVGs hidden
  from assistive technology. Make the reference toggle, navigation links,
  search field and group buttons keyboard-operable with visible focus.
  Announce visible count changes with a polite live region.
  Check text contrast at 4.5:1 and essential control boundaries and focus
  indicators at 3:1. Keep transitions and scrolling effects off.
- Keep one deterministic HTML file with local fonts, embedded CSS, reusable
  SVG symbols and static JavaScript. Make zero external asset requests and
  keep all Cards readable without JavaScript. Use document scrolling.
  Measure large Decks before optimizing. Avoid new UI dependencies.
  The ordinary 47-Card npm fixture must stay under 150,000 uncompressed
  bytes ([ADR-0006](adr/0006-self-contained-deck-html.md)). See the
  [SPEC](SPEC.md) for Workspace and Cargo limits.

### File-level plan

The original npm Pixel Archive rollout on `main` followed these steps.

1. `pkg/render/render.go` builds the renderer-only view and full-Deck counts
   from assessed dependencies. `pkg/render/templates/deck.html` defines the
   five symbols, tier tokens, and Atlas. `pkg/render/render_test.go` checks
   cutoffs, known zero, Unknown, fixed references, determinism, and size.
2. Extend the renderer view and template for fixed Archive Notices and the
   Field Journal. Replace the existing raw-error assertion with checks for
   readable Notices. Keep scoring, fetching, and public response types intact.
3. Apply the planned chrome and responsive Card grid in the template.
   Extend `scripts/deck-filter.test.cjs` for the live visible count.
   Verify Go-rendered 0-, 1-, 6-, and 47-Card fixtures at 320, 390, 768, and
   1440 px. Check keyboard focus, contrast, reduced motion, scrolling, long
   names, hostile text, filter behavior, and zero external requests.
4. Record the full-layout checks in `docs/TESTING.md`. Update the README demo
   with a capture from the Go renderer once the full layout is verified.
