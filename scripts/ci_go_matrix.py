"""Print the pinned Go versions and the CI test matrix as GitHub step outputs.

minimum_go  the "go" line of go.mod, the minimum source-build toolchain.
release_go  the exact compiler release-preflight.yml installs for releases.
include     test legs: minimum and stable Go on Linux and Windows, and stable
            Go on macOS (Intel for pull requests, Apple Silicon otherwise).
"""

import json
import os
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
VERSION = r"[0-9]+\.[0-9]+\.[0-9]+"


def minimum_go(go_mod):
    match = re.search(r"^go (" + VERSION + r")\s*$", go_mod, re.MULTILINE)
    if not match:
        raise SystemExit("go.mod has no 'go X.Y.Z' line")
    return match.group(1)


def release_go(preflight):
    versions = set(re.findall(r"^\s*go-version: '(" + VERSION + r")'\s*$", preflight, re.MULTILINE))
    if len(versions) != 1:
        raise SystemExit(f"Expected one pinned release go-version in release-preflight.yml, found {sorted(versions)}")
    return versions.pop()


def test_legs(event):
    legs = [{"os": os_name, "go": go} for os_name in ("ubuntu-latest", "windows-latest")
            for go in ("minimum", "stable")]
    macos = "macos-26-intel" if event == "pull_request" else "macos-latest"
    legs.append({"os": macos, "go": "stable"})
    return legs


def main():
    minimum = minimum_go((ROOT / "go.mod").read_text())
    release = release_go((ROOT / ".github" / "workflows" / "release-preflight.yml").read_text())
    print(f"minimum_go={minimum}")
    print(f"release_go={release}")
    legs = test_legs(os.getenv("GITHUB_EVENT_NAME"))
    print("include=" + json.dumps(legs, separators=(",", ":")))


if __name__ == "__main__":
    main()
