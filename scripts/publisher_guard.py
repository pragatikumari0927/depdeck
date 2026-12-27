"""Fail closed before requesting an environment and again after approval."""

import http.client
import json
import os
import re
import sys

UPSTREAM = "pragatikumari0927/depdeck"
REPOSITORY = "pragatikumari0927/depdeck"
ENVIRONMENT = "depdeck-release"
# Leave zero until the owner designates a reviewer in a reviewed change.
REVIEWER_ID = 0
TAG = "v1.2.0"


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def get(path, repo=REPOSITORY):
    headers = {"User-Agent": "depdeck-publisher", "Accept": "application/vnd.github+json"}
    if repo == REPOSITORY:
        headers["Authorization"] = "Bearer " + os.environ["GH_TOKEN"]
    client = http.client.HTTPSConnection("api.github.com", timeout=15)
    try:
        client.request("GET", f"/repos/{repo}/{path}", headers=headers)
        response = client.getresponse()
        require(response.status == 200, f"Cannot verify {path} (HTTP {response.status})")
        return json.loads(response.read())
    finally:
        client.close()


def check_environment(env, policies, reviewer):
    require(env["name"] == ENVIRONMENT, "Wrong environment")
    rules = [r for r in env["protection_rules"] if r["type"] == "required_reviewers"]
    require(len(rules) == 1 and rules[0].get("prevent_self_review") is True,
            "Independent review must be required")
    identities = [(r["type"], r["reviewer"]["id"]) for r in rules[0]["reviewers"]]
    require(identities == [("User", reviewer)], "Unexpected reviewer policy")
    scope = env.get("deployment_branch_policy") or {}
    branches = [(b.get("type"), b["name"]) for b in policies["branch_policies"]]
    require(scope.get("custom_branch_policies") is True and policies["total_count"] == 1
            and branches == [("branch", "main")], "Only the main branch may deploy")


def check_approval(history, env, reviewer):
    # A skipped environment or administrator bypass is not an approval.
    require(len(history) == 1, "Expected one independent approval")
    decision = history[0]
    require(decision["state"] == "approved" and decision["user"]["id"] == reviewer
            and any(e["id"] == env["id"] and e["name"] == ENVIRONMENT
                    for e in decision["environments"]), "Missing approval for this environment")


def check_inputs(candidate, digest):
    require(re.fullmatch(r"[0-9a-f]{40}", candidate), "Expected a full candidate commit")
    require(re.fullmatch(r"[0-9a-f]{64}", digest), "Expected a SHA-256 digest")


def check_tag(candidate):
    obj = get(f"git/ref/tags/{TAG}", UPSTREAM)["object"]
    if obj["type"] == "tag":
        obj = get("git/tags/" + obj["sha"], UPSTREAM)["object"]
    require(obj["type"] == "commit" and obj["sha"] == candidate, "Tag does not select candidate")


def check_source(candidate):
    require(candidate == os.environ["GITHUB_SHA"], "Release must use current main")
    for workflow in ("test", "release-preflight"):
        path = f"actions/workflows/{workflow}.yml/runs?head_sha={candidate}&per_page=100"
        runs = [r for r in get(path)["workflow_runs"]
                if r["head_sha"] == candidate and r["head_branch"] == "main"
                and r["event"] in ("push", "workflow_dispatch")
                and r["head_repository"]["full_name"] == REPOSITORY]
        require(runs and max(runs, key=lambda r: r["run_number"])["conclusion"] == "success",
                f"Missing successful {workflow} run for this commit")


def check(approved):
    require(REVIEWER_ID > 0, "Publishing locked until a reviewer is designated")
    e = os.environ
    require(e["GITHUB_REPOSITORY"] == REPOSITORY and e["GITHUB_REF"] == "refs/heads/main"
            and e["GITHUB_EVENT_NAME"] == "workflow_dispatch" and e["GITHUB_RUN_ATTEMPT"] == "1",
            "Expected a fresh manual run on main")
    require(str(REVIEWER_ID) != e["GITHUB_ACTOR_ID"], "Self-review is forbidden")
    candidate = e["CANDIDATE"]
    check_inputs(candidate, e["EXPECTED_SHA256"])
    require(get("git/ref/heads/main")["object"]["sha"] == e["GITHUB_SHA"], "Stale main commit")
    base = "environments/" + ENVIRONMENT
    env = get(base)
    check_environment(env, get(base + "/deployment-branch-policies"), REVIEWER_ID)
    check_tag(candidate)
    check_source(candidate)
    if approved:
        history = get(f"actions/runs/{e['GITHUB_RUN_ID']}/approvals")
        check_approval(history, env, REVIEWER_ID)
    print(f"Verified {TAG} at {candidate} for {ENVIRONMENT}")


if __name__ == "__main__":
    require(sys.argv[1:] in (["before"], ["after"]), "Expected before or after")
    check(approved=sys.argv[1] == "after")
