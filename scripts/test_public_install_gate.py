"""Cover scope decisions and fail-closed public install check results."""

from pathlib import Path
import subprocess
import tempfile
import unittest

from scripts.check_public_install_gate import check_results, public_installs_required


class ResultTests(unittest.TestCase):
    def test_allows_only_the_two_expected_pass_cases(self):
        check_results("success", "true", "success", "success")
        check_results("success", "false", "skipped", "skipped")

    def test_scope_errors_and_unexpected_installs_fail(self):
        for result in (
            ("failure", "false", "skipped", "skipped"),
            ("success", "", "skipped", "skipped"),
            ("success", "true", "failure", "success"),
            ("success", "true", "success", "cancelled"),
            ("success", "true", "skipped", "success"),
            ("success", "false", "success", "skipped"),
        ):
            with self.subTest(result=result), self.assertRaises(SystemExit):
                check_results(*result)

    def test_manual_dispatch_always_runs_installs(self):
        self.assertTrue(public_installs_required(None, "workflow_dispatch", "", ""))


class GitScopeTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.repo = Path(temp.name)
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.name", "Depdeck fixture")
        self.git("config", "user.email", "fixture@example.invalid")
        self.git("config", "core.autocrlf", "false")
        self.verifier = self.repo / "scripts/verify-release.py"
        self.verifier.parent.mkdir()
        self.verifier.write_bytes(b"base\n")
        self.git("add", ".")
        self.git("commit", "-qm", "Base")
        self.base = self.git("rev-parse", "HEAD")
        self.git("switch", "-qc", "topic")

    def git(self, *args):
        return subprocess.check_output(
            ["git", "-C", self.repo, *args], stderr=subprocess.STDOUT, text=True
        ).strip()

    def merge_fixture(self):
        self.git("add", "--all")
        self.git("commit", "-qm", "Topic")
        self.git("switch", "-q", "main")
        self.git("merge", "--no-ff", "-qm", "Fixture merge", "topic")
        return self.git("rev-parse", "HEAD")

    def test_docs_only_merge_skips_installs(self):
        (self.repo / "README.md").write_bytes(b"edit\n")
        merge = self.merge_fixture()
        self.assertFalse(public_installs_required(self.repo, "pull_request", self.base, merge))

    def test_renamed_verifier_after_many_unrelated_paths_runs_installs(self):
        docs = self.repo / "docs"
        docs.mkdir()
        for index in range(305):
            (docs / f"doc {index:03d}.md").write_bytes(b"edit\n")
        self.verifier.rename(self.verifier.with_name("moved.py"))
        merge = self.merge_fixture()
        self.assertTrue(public_installs_required(self.repo, "pull_request", self.base, merge))

    def test_wrong_base_fails(self):
        (self.repo / "README.md").write_bytes(b"edit\n")
        merge = self.merge_fixture()
        wrong_base = self.git("rev-parse", "topic")
        with self.assertRaisesRegex(SystemExit, "base SHA"):
            public_installs_required(self.repo, "pull_request", wrong_base, merge)

    def test_non_merge_commit_fails(self):
        with self.assertRaisesRegex(SystemExit, "base SHA"):
            public_installs_required(self.repo, "pull_request", self.base, self.base)
