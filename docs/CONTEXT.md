# Depdeck

Depdeck turns direct dependency declarations into a Deck of Cards and shares the same facts with humans and agents.

## Language

**Dependency**:
A direct dependency declared in a project manifest. Transitive dependencies never add Cards.
_Avoid_: package, module, library, transitive (when meaning a Deck member)

**Roster**:
The direct npm declarations from the three supported Tags in one `package.json`. A Workspace Deck keeps a separate Roster for the root and each selected member. Lockfiles never add Cards.
_Avoid_: lockfile, install tree, node_modules

**Tag**:
The single npm list that supplies a Dependency. Within one Roster, the first occurrence of a name wins in the order `dependencies`, `devDependencies`, `optionalDependencies`.
_Avoid_: tags, kind, group

**Declared version**:
The string declared for an npm Dependency in the Roster, preserved in `version`.
_Avoid_: version_range, spec, constraint (when meaning this field)

**Assessment version**:
The published npm version selected for facts at scan time. Use `dist-tags.latest` when it satisfies the Declared version; otherwise use the highest matching stable version. This value does not replace the Declared version or populate `resolved_version`. `last_publish` is the publish time of this selected version.

**Resolved version**:
The version pinned for a direct dependency by the root npm `package-lock.json` when a supported lockfile entry exists (`resolved_version` in the shared contract). For npm, Depdeck reads lockfile formats 1, 2 and 3. Missing, unsupported, malformed, or unmatched entries leave the field empty. This field does not add dependencies to the Roster or replace the Declared version.
_Avoid_: installed version, pinned version (use this term)

**Cargo declaration**:
One direct entry in a package's `Cargo.toml`. The local `name` can be an alias for the crate's `package`. The optional `requirement` preserves the declared text. The [Cargo inventory](SPEC.md#cargo-inventory) includes all targets regardless of the host or which features are active.

**Role**:
The Cargo table that supplies a declaration. The Cargo Atlas displays `normal` as Runtime, `dev` as Development and `build` as Build. Target and optionality are separate from Role. Filtering leaves the Atlas totals unchanged.

**Locked version**:
With Cargo weights enabled, `locked_version` records a direct pin from the adjacent `Cargo.lock` that matches an exact stable requirement such as `=1.2.3`. A matched pin can still lack a verified local archive.

**Card**:
The presentation of one npm Dependency or one Cargo declaration. A package gets a separate Card in each npm Roster. A crate gets a separate Card for each role, target and local name combination. A standalone npm Card from `get_card` carries no project membership.
_Avoid_: tile, widget, badge

**Deck**:
The collection of Cards for a project. Both Faces can render one self-contained HTML file. Default filenames are `deck.html` for npm, `workspace-deck.html` for CLI npm workspaces and `cargo-deck.html` for Cargo.
_Avoid_: report, listing, dashboard, live preview

**Package weight**:
An HTML comparison of individual packages. A measured zero counts as known. Unavailable sizes stay out of the ranking. These sizes describe package files and exclude installation overhead.

- Ordinary npm Decks rank up to five Dependencies by `unpacked_size_bytes`, the unpacked file size npm reports for the Assessment version. Coverage counts known sizes across the full Roster.
- With Cargo weights enabled, `archive_bytes` measures the compressed, verified local `.crate` archive. `content_bytes` sums its uncompressed regular file contents. Coverage counts every measured Card across all declarations. The ranking shows up to five distinct pairs of package name and locked version by content bytes, largest first. Two measured Cards for the same pair count twice toward coverage and once in the ranking.

**Flavor**:
The personality text applied to a Card. v1 settings are `rule` and `none`. `ai` is reserved and rejected, not silently turned into `rule`.
_Avoid_: blurb, copy, lore (until Flavor includes lore)

**Flavor source**:
Which template tier produced Flavor: `rule_full` (stats present) or `rule_name_only` (fetch failed; name hash only). Distinct from Fetch error: errors say the Source failed; Flavor source says which template ran.
_Avoid_: flavor_mode (that is the `--flavor` setting)

**Face**:
The human CLI or the agent MCP adapter. Both use the same npm assessment and offline Cargo inventory. Flavor, Rarity, Chaos and Check apply only to npm.
_Avoid_: frontend, UI, wrapper CLI (when meaning the MCP Face)

**Fetch error**:
A structured failure to enrich a Dependency from one Source. The Card still exists; unknown stats stay unknown (not faked as Common or zero-as-rank).
_Avoid_: exception, 404 (when meaning this attached fact)

**Source**:
Where enrichment comes from. npm supplies package facts. An explicit GitHub request adds public repository stars after npm assessment. Fetch concurrency is bounded per Source, and only a network call consumes a slot.
_Avoid_: registry, API (when meaning this named origin)

**Rarity**:
The Card's popularity tier after a successful npm fetch: `Common`, `Rare`, `Epic`, or `Legendary`, from weekly downloads (`>=10000` / `>=5000` / `>=1000` / else). Omitted when fetch failed — not Common.
_Avoid_: rank, star rank (GitHub stars do not determine Rarity)

**Chaos**:
A 0.0–1.0 staleness score from last npm publish (within 2 years = 0.0, within 5 years = 0.6, older = 1.0). Omitted on degraded Cards.
_Avoid_: risk, health (Check is the verdict; Chaos is one input)

**Check**:
A Face-specific verdict over a Deck: pass/fail plus flagged Dependencies. Fetch errors do not fail Check unless every fetch failed (CLI) or as policy `fail_on_fetch_errors` (default false).
_Avoid_: audit, scan (scan produces the Deck; Check judges it)
