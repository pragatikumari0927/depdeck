"""Classify PR changes and evaluate the public install gate."""

import argparse
from pathlib import Path
import re
import subprocess


INSTALL_INPUTS = {
    b".github/workflows/public-release-installs.yml",
    b"scripts/check_public_install_gate.py",
    b"scripts/test_public_install_gate.py",
    b"scripts/verify-release.py",
}


def public_installs_required(cwd, event, base_sha, merge_sha):
    if event == "workflow_dispatch":
        return True
    if event != "pull_request":
        raise SystemExit(f"Unexpected public install event: {event}")
    if not all(re.fullmatch(r"[0-9a-f]{40}", value) for value in (base_sha, merge_sha)):
        raise SystemExit("Expected full PR base and test merge commit SHAs.")

    parents = subprocess.check_output(
        ["git", "rev-list", "--parents", "-n", "1", merge_sha], cwd=cwd, text=True
    ).split()
    if len(parents) != 3 or parents[:2] != [merge_sha, base_sha]:
        raise SystemExit("PR test merge commit does not have the expected base SHA as its first parent.")

    changed = subprocess.check_output(
        ["git", "diff", "--name-only", "--no-renames", "-z", base_sha, merge_sha, "--"],
        cwd=cwd,
    )
    return bool(INSTALL_INPUTS.intersection(changed.split(b"\0")))


def check_results(scope, run_installs, public_go, public_homebrew):
    expected = {"true": "success", "false": "skipped"}.get(run_installs)
    if scope != "success" or expected is None or public_go != expected or public_homebrew != expected:
        raise SystemExit(
            f"Public install gate failed: scope={scope!r}, run_installs={run_installs!r}, "
            f"public-go={public_go!r}, public-homebrew={public_homebrew!r}"
        )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    scope = commands.add_parser("scope")
    scope.add_argument("event")
    scope.add_argument("base_sha")
    scope.add_argument("merge_sha")
    verify = commands.add_parser("verify")
    verify.add_argument("scope")
    verify.add_argument("run_installs")
    verify.add_argument("public_go")
    verify.add_argument("public_homebrew")
    args = parser.parse_args()

    if args.command == "scope":
        required = public_installs_required(Path.cwd(), args.event, args.base_sha, args.merge_sha)
        print(f"run_installs={str(required).lower()}")
        return
    check_results(args.scope, args.run_installs, args.public_go, args.public_homebrew)
    print("Public install gate passed.")


if __name__ == "__main__":
    main()
