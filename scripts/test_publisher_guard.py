"""Approval policy and negative cases. No real tokens or network requests."""

import unittest
from unittest.mock import patch

from scripts import publisher_guard as guard


class PublisherGuardTests(unittest.TestCase):
    def setUp(self):
        self.reviewer = 17
        self.sha = "a" * 40
        self.user = {"id": self.reviewer, "type": "User"}
        self.rule = {"type": "required_reviewers", "prevent_self_review": True,
                     "reviewers": [{"type": "User", "reviewer": self.user}]}
        self.env = {"id": 11, "name": guard.ENVIRONMENT, "protection_rules": [self.rule],
                    "deployment_branch_policy": {"custom_branch_policies": True}}
        self.policy = {"total_count": 1, "branch_policies": [{"name": "main", "type": "branch"}]}
        self.review = {"user": self.user, "state": "approved",
                       "environments": [{"id": 11, "name": guard.ENVIRONMENT}]}

    def test_locked_without_designation(self):
        self.assertEqual(guard.REVIEWER_ID, 0)
        with patch.object(guard, "get") as api:
            with self.assertRaisesRegex(SystemExit, "locked"):
                guard.check(approved=False)
            api.assert_not_called()

    def test_environment_requires_one_independent_reviewer(self):
        guard.check_environment(self.env, self.policy, self.reviewer)
        for fields in ({"prevent_self_review": False}, {"reviewers": []},
                       {"reviewers": self.rule["reviewers"] * 2},
                       {"reviewers": [{"type": "User", "reviewer": {"id": 18}}]},
                       {"reviewers": [{"type": "Team", "reviewer": self.user}]}):
            with self.subTest(fields=fields), self.assertRaises(SystemExit):
                env = dict(self.env, protection_rules=[dict(self.rule, **fields)])
                guard.check_environment(env, self.policy, self.reviewer)
        for change in ({"name": "other"}, {"protection_rules": []},
                       {"deployment_branch_policy": None}):
            with self.subTest(change=change), self.assertRaises(SystemExit):
                guard.check_environment(dict(self.env, **change), self.policy, self.reviewer)

    def test_only_main(self):
        for rule in ({"name": "main", "type": "tag"}, {"name": "*", "type": "branch"}):
            with self.assertRaises(SystemExit):
                guard.check_environment(self.env, dict(self.policy, branch_policies=[rule]), self.reviewer)
        with self.assertRaises(SystemExit):
            guard.check_environment(self.env, dict(self.policy, total_count=2), self.reviewer)

    def test_exact_approval(self):
        guard.check_approval([self.review], self.env, self.reviewer)
        for entries in ([], [dict(self.review, state="rejected")], [dict(self.review, user={"id": 4})],
                        [dict(self.review, environments=[{"id": 12, "name": guard.ENVIRONMENT}])],
                        [dict(self.review, environments=[])], [self.review, self.review]):
            with self.subTest(entries=entries), self.assertRaises(SystemExit):
                guard.check_approval(entries, self.env, self.reviewer)

    def test_release_identity(self):
        ref = {"object": {"type": "commit", "sha": self.sha}}
        with patch.object(guard, "get", return_value=ref):
            guard.check_tag(self.sha)
            with self.assertRaises(SystemExit):
                guard.check_tag("b" * 40)
        tag = {"object": {"type": "tag", "sha": "c" * 40}}
        with patch.object(guard, "get", side_effect=[tag, ref]):
            guard.check_tag(self.sha)

    def test_inputs(self):
        for sha, digest in (("short", "a" * 64), (self.sha, "abc"), (self.sha + "\n", "a" * 64)):
            with self.assertRaises(SystemExit):
                guard.check_inputs(sha, digest)

    def simulate(self, *, approved=True, variables=None, replies=None):
        variables = variables or {}
        ctx = dict(GITHUB_EVENT_NAME="workflow_dispatch", GITHUB_REPOSITORY=guard.REPOSITORY,
                   GITHUB_ACTOR_ID="12", GITHUB_RUN_ATTEMPT="1", GITHUB_RUN_ID="9",
                   GITHUB_REF="refs/heads/main", GITHUB_SHA=self.sha, CANDIDATE=self.sha,
                   EXPECTED_SHA256="b" * 64)
        ctx.update(variables)
        ref = {"object": {"type": "commit", "sha": self.sha}}
        base = "environments/" + guard.ENVIRONMENT
        responses = {
            "git/ref/heads/main": ref, "git/ref/tags/v1.2.0": ref,
            base: self.env, base + "/deployment-branch-policies": self.policy,
            "actions/runs/9/approvals": [self.review],
        }
        for name in ["test", "release-preflight"]:
            responses[self.workflow(name)] = {"workflow_runs": [self.run_entry()]}
        responses.update(replies or {})
        with patch.dict(guard.os.environ, ctx, clear=True), patch.object(guard, "REVIEWER_ID", self.reviewer), \
                patch.object(guard, "get", side_effect=lambda path, *args: responses[path]) as api:
            with patch("builtins.print"):
                guard.check(approved)
            paths = [c.args[0] for c in api.call_args_list]
            self.assertEqual("actions/runs/9/approvals" in paths, approved)

    def test_before_and_after_independent_approval(self):
        self.simulate(approved=False)
        self.simulate()
        with self.assertRaises(SystemExit):
            self.simulate(replies={"actions/runs/9/approvals": []})

    def test_reject_other_context_and_stale_main(self):
        cases = dict(GITHUB_EVENT_NAME="push", GITHUB_REPOSITORY="another/repo", GITHUB_ACTOR_ID="17",
                     GITHUB_REF="refs/heads/other", GITHUB_RUN_ATTEMPT="2", GITHUB_SHA="c" * 40)
        for key, value in cases.items():
            with self.subTest(key=key), self.assertRaises(SystemExit):
                self.simulate(variables={key: value})

    def workflow(self, name):
        return f"actions/workflows/{name}.yml/runs?head_sha={self.sha}&per_page=100"

    def run_entry(self, **updates):
        row = dict(head_sha=self.sha, head_branch="main", head_repository={"full_name": guard.REPOSITORY},
                   run_number=1, event="push", conclusion="success")
        return {**row, **updates}

    def test_require_latest_green_ci_and_preflight_on_candidate(self):
        good = self.run_entry()
        for name in ("test", "release-preflight"):
            for runs in ([], [self.run_entry(head_sha="f" * 40)], [self.run_entry(event="pull_request")],
                         [self.run_entry(head_repository={"full_name": "fork/repo"})],
                         [self.run_entry(head_branch="dev")], [good, self.run_entry(run_number=2, conclusion=None)],
                         [self.run_entry(run_number=2, conclusion="failure"), good]):
                with self.subTest(name=name, runs=runs), self.assertRaises(SystemExit):
                    self.simulate(replies={self.workflow(name): {"workflow_runs": runs}})


if __name__ == "__main__":
    unittest.main()
