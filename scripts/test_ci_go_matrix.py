"""Check the matrix output consumed by the test workflow."""

import io
import json
import os
import unittest
from contextlib import redirect_stdout
from unittest.mock import patch

from scripts import ci_go_matrix


class GoMatrixTests(unittest.TestCase):
    def test_runner_selection(self):
        for event, macos in (
            ("pull_request", "macos-26-intel"),
            ("push", "macos-latest"),
            ("workflow_dispatch", "macos-latest"),
            (None, "macos-latest"),
        ):
            with self.subTest(event=event):
                output = io.StringIO()
                env = {"GITHUB_EVENT_NAME": event} if event else {}
                with patch.dict(os.environ, env, clear=True), redirect_stdout(output):
                    ci_go_matrix.main()
                fields = dict(line.split("=", 1) for line in output.getvalue().splitlines())
                self.assertCountEqual(json.loads(fields["include"]), [
                    {"os": "ubuntu-latest", "go": "minimum"},
                    {"os": "ubuntu-latest", "go": "stable"},
                    {"os": "windows-latest", "go": "minimum"},
                    {"os": "windows-latest", "go": "stable"},
                    {"os": macos, "go": "stable"},
                ])
