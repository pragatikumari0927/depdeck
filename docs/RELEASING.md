# Release process

Publishing is a separate final action. Prepare the artifacts and review the
candidate before authorizing a tag, release, or tap change. See
[published releases](https://github.com/pragatikumari0927/depdeck/releases)
for shipped versions and [the roadmap](PHASES.md) for changes on `main`.

## Candidate preflight

1. Review the candidate commit and the [v1 acceptance and security evidence](https://github.com/pragatikumari0927/depdeck/blob/510113e561b931b1d888b247026322b082d8c30d/.scratch/depdeck-v1/issues/15-security-and-acceptance.md).
2. Run the [test workflow](../.github/workflows/test.yml) on the candidate.
   Manually dispatch [release preflight](../.github/workflows/release-preflight.yml)
   on the candidate ref with the intended stable version (X.Y.Z or vX.Y.Z). Record the run and the tested commit for the six
   archives and the staged macOS Homebrew install.
3. Use Go 1.27.5 to verify the candidate build. Install the official prebuilt GoReleaser
   OSS 2.20.3 and git-cliff 2.14.2 binaries. Verify their SHA-256 digests
   against the upstream release metadata. Install govulncheck 1.10.0.
4. In a fresh checkout of the exact candidate, confirm `dist/` is absent,
   populate the Go module cache, and run the snapshot commands below.
5. Review `LICENSE`, `THIRD_PARTY_NOTICES.txt`, the changelog, the
   [release notes](../RELEASE_NOTES.md), and the README demo. Check that the
   working tree is clean and verify the expected tag and tap access.

```sh
set -euo pipefail
git fetch origin --tags
# Default to release/VERSION. To override, pass the workflow input as an argument.
RELEASE_VERSION="$(python3 scripts/release_version.py)"
export RELEASE_VERSION
export GOTOOLCHAIN=local
test "$(go env GOVERSION)" = 'go1.27.5'
go mod download
GOPROXY=off govulncheck -show version ./...
goreleaser check
GOPROXY=off goreleaser release --snapshot --skip=publish
python3 scripts/verify-release.py dist --version "$RELEASE_VERSION" --expected-commit "$(git rev-parse HEAD)" --expect-render-deck --expected-go-version go1.27.5 --govulncheck "$(command -v govulncheck)"
```

For candidate snapshots, `--expected-commit` checks GoReleaser metadata
against the checkout, checks each binary’s module and OS/architecture, and
matches its embedded dependency versions to the notice headers in that archive.
For an installed binary, pass `--notices` with its installed notices file.
Omit the snapshot commit check for historical downloads without metadata.
Review the archive checksums and staged install evidence in the workflow summary.

The verifier requires the approved version on every archive and checks the
expected OS and architecture combinations, archive members and SHA-256, then
checks the embedded compiler in every archive. Pass
`--govulncheck` with the pinned scanner path to scan each extracted binary as
well as the source tree. The candidate command also requires the
`render_deck` MCP tool and runs the host's extracted binary through CLI and MCP
smoke tests, including an offline Deck render. Omit `--expect-render-deck` only
when verifying the published v1.0.0 archive set, which predates curated
package artwork and has the original three MCP tools. GoReleaser and the staged formula use the same validated
version. Update `release/VERSION` when preparing a new candidate. Release-related
PRs and the configured stabilization branches use this file. Manual dispatches
use the explicit input. Both paths reject versions already tagged. Use a
fresh checkout for each snapshot comparison. GoReleaser writes to `dist/`.
Keep it disposable and verify its path before any cleanup.

Preview Conventional Commits since the latest tag with
`git-cliff --config cliff.toml --unreleased`. Use the preview to update the
curated **Unreleased** entries in [CHANGELOG.md](../CHANGELOG.md). For the
approved release, record its version and actual publication date. Preserve
the existing released sections.

For a tagged Go install, the module version in build metadata is
`vX.Y.Z` and the application reports `X.Y.Z`, like the archives and Homebrew.
The Go job in the [public install workflow](../.github/workflows/public-release-installs.yml)
checks the embedded module path, module version, compiler, and application
version. Enter the published tag that the public Homebrew tap currently
serves when dispatching the workflow. Both install jobs check that version.
The verifier recognizes the historical `v1.0.0` application identity only for
the official v1.0.0 Go module install.

## Source-built Homebrew formula

The [formula template](../release/Formula/depdeck.rb.in) builds
`./cmd/depdeck` from source. Its test checks the version and the Check
envelope. The preflight workflow serves a Git archive of the candidate on
loopback, installs via a disposable tap, and runs `brew test`. It uses
the candidate version for the staged formula. The staged and public checks
require the embedded compiler to match Homebrew's installed Go and require
a stable version at or above Go 1.27.5. Release archives and public Go
module installs still use the exact release compiler. The production
formula uses the GitHub tarball and version for the approved tag.

After publication is authorized and the tag exists, download its exact source
tarball. Confirm that the remote tag resolves to the reviewed commit. Set
`tag` to the approved tag, save the source tarball as `depdeck-$tag.tar.gz`,
and generate the formula into a checkout of the tap.

```sh
node scripts/release-formula.mjs "$tag" "depdeck-$tag.tar.gz" /path/to/homebrew-tap/Formula/depdeck.rb
```

## Publishing controls for v1.2.0

**Staging is locked.** The reviewer ID in [the guard](../scripts/publisher_guard.py)
is zero. The guard stops before requesting an environment. The
[policy tests](../scripts/test_publisher_guard.py) also assert this lock.
Merging the workflow does not create a tag, a draft, or a release.

The release and the [Homebrew tap](https://github.com/pragatikumari0927/homebrew-tap/blob/main/PUBLISHING.md)
use separate job tokens issued by GitHub in their own repositories. There is
no shared credential or stored publishing token. Run [Verify release access](../.github/workflows/publisher-access.yml)
on main as the repository owner. It checks the installation's single repository
and negotiates a Git push with `--dry-run`. This checks access without exercising
release creation, tag creation, or branch protection rules.

### Before enabling staging

1. Wait for the owner to designate an independent reviewer with access to both
   repositories. Verify their numeric GitHub user ID. Configure the
   `depdeck-release` environment with only that reviewer. Prevent self-review,
   disable administrator bypass, and allow only the exact `main` branch.
   Apply the corresponding policy to `depdeck-tap` in the tap repository.
2. In separate reviewed changes, pin the reviewer ID and adapt the lock tests
   to assert that ID and exercise the zero-ID refusal. Never accept the reviewer
   as a dispatch input. Recheck both access workflows and both environment
   policies. Check the main branch rules and protect release tags.
3. On the resulting Depdeck main commit, verify the latest test and release
   preflight runs, including the staged Homebrew install. Record the full commit
   and the SHA-256 of `checksums.txt` from preflight. Discard earlier results
   when the candidate changes. Run preflight before tagging.
4. Obtain explicit permission to tag that commit. Once the tag exists, the
   owner may start a fresh [draft workflow](../.github/workflows/stage-release.yml)
   on main with the recorded commit and digest. The reviewer must check both
   against the preflight run before approving this run. Reruns are refused.

The build job verifies an offline GoReleaser snapshot and the approved digest
with read-only access. A separate job checks the tag, commit, manifest and
archives, then prepares an unpublished draft for the existing tag. It cannot
create a missing tag through this command. Inspect the assets and release
notes before separately authorizing publication. These checks govern the
workflow. They do not revoke a maintainer's direct repository privileges.

## Publication and rollback

After separate publication approval, publish the reviewed draft. Follow the
tap's approval process for a formula proposal using the exact published source
tarball digest. Review the URL, version, SHA-256 and staged install in the tap
PR before merging. Verify public `brew install` and the versioned `go install`
command from a clean environment. Once both public installs pass, update
the shared PR default tag in the [public install workflow](../.github/workflows/public-release-installs.yml)
to match the public Homebrew tap.

If a published artifact is wrong, stop distribution, mark the release as
withdrawn, and publish corrected artifacts under a new version. Preserve the
old tag and document the change.
