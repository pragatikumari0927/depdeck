# Depdeck v1.2.0 (unreleased)

This candidate adds offline Cargo inventory and expands npm inspection.
The [published v1.1.0 release](https://github.com/pragatikumari0927/depdeck/releases/tag/v1.1.0)
remains the version served by the public installation commands. To try the
candidate, build the reviewed source with Go 1.26.12 or newer.

## Explore an npm project

Run `depdeck scan --workspaces .` at an npm workspace root to create
`workspace-deck.html`. Each manifest gets a section. Workspace traversal
is available only in CLI Scan. A normal scan still reads the root manifest.

Search the offline Deck by package name. Package weight ranks up to five
direct dependencies by known unpacked bytes for the assessed version.
These figures exclude transitive dependencies and do not measure bundle size.

- Use `depdeck scan --include peer,bundled .` to inspect root declarations.
  In MCP, pass `"include": ["peer", "bundled"]` to `list_deck` or
  `render_deck`. These declarations add no registry requests and leave
  Card counts and Check results unchanged.
- Use `depdeck scan --github .` to request public repository stars. This
  sends the owner and repository name to GitHub without credentials.
  Leave it off for sensitive names. Missing counts mean the lookup could
  not be verified. A verified zero means the repository has no stars.

## Inspect a Rust project offline

Run `depdeck scan --ecosystem cargo .` beside a Cargo.toml, or pass
`"ecosystem": "cargo"` to MCP `list_deck` or `render_deck`. The default
scan reads the manifest. Add `--cargo-weights` for measurements from
checksum-verified local crate archives with matching exact pins and a
version 4 lockfile. The scan never downloads crates. A crate used in two
roles contributes two Cards and one entry to the size ranking.

## Upgrade considerations

Review npm manifests with duplicate dependency groups or duplicate keys
within a group. These now fail explicitly. JSON field names are case-sensitive.
Ambiguous, linked or blank lockfile pins can be omitted while the declared
dependency remains visible. Larger lockfiles require fewer allocations.

In mixed npm and Rust projects, npm Scan refuses to write a Deck to
`Cargo.toml` or `Cargo.lock` beside a scanned manifest, even if the file
doesn't exist yet. This also applies to scanned workspace members. Choose
a separate HTML filename for `--out`. MCP rendering still requires a new
destination.

The default license check in `depdeck check` and MCP `check_deck` can now
give a different result. A whitespace-only `license` no longer satisfies
the policy. If the selected npm version lacks a nonblank license string,
Depdeck reads the `type` fields in that version's legacy `licenses` array.
Distinct types appear in declaration order, joined by ` OR `. A usable
legacy declaration can therefore clear a missing-license finding. Older
cached results may persist until expiry. Use `depdeck check --no-cache`
to reassess immediately.

Scripts should check the JSON schema major version and read the data shape
for the requested tool and options.

See the [changelog](CHANGELOG.md) and [usage guide](README.md) for details.
