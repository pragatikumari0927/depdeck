import unittest
from pathlib import Path

from scripts.release_version import resolve


class ReleaseVersionTests(unittest.TestCase):
    def test_stable_version(self):
        for value in ("v1.2.0", "1.2.0", "v20.12.33"):
            self.assertEqual(resolve(value, ["v1.1.0"]), value.removeprefix("v"))

    def test_bad_input(self):
        for value in ("", "1.2", "1.2.03", "1.2.0-rc1", "v1.2.0\nBAD=1", "../1.2.0", "1.2.0 "):
            with self.subTest(value=value), self.assertRaises(ValueError):
                resolve(value, [])

    def test_existing_tag(self):
        for tag in ("1.1.0", "v1.1.0"):
            with self.assertRaises(ValueError):
                resolve("v1.1.0", [tag])

    def test_candidate_file(self):
        value = Path("release/VERSION").read_text().strip()
        self.assertEqual(resolve(value, []), value)
