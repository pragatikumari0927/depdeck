"""Resolve one stable, unpublished version for all preflight jobs."""

from pathlib import Path
import re
import subprocess
import sys


def resolve(candidate, tags):
    match = re.fullmatch(r"v?((?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*))", candidate)
    if not match:
        raise ValueError("Expected a stable version such as v1.2.0 or 1.2.0")
    version = match[1]
    if version in tags or "v" + version in tags:
        raise ValueError(f"Version {version} is already tagged")
    return version


if __name__ == "__main__":
    candidate = sys.argv[1] if len(sys.argv) == 2 else Path("release/VERSION").read_text().strip()
    tags = subprocess.check_output(["git", "tag", "--list"], text=True).splitlines()
    try:
        print(resolve(candidate, tags))
    except ValueError as error:
        sys.exit(str(error))
