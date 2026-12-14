"""Local audit copy and operator installation use only intended inputs."""
import ast
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import clarin_release as client
import install_release as installer
from release_guard import Blocked


class ClientTest(unittest.TestCase):
    def setUp(self):
        self.job = dict(id="20261214T010203Z-123456789abc", action="publicar", status="published",
                        base="1" * 40, commit="a" * 40, pr=88, finished="20261214T010405Z",
                        runtime_verified=True, checks=dict(healthy=True, services=9))

    def test_no_success_on_partial_response_or_uncertain_switch(self):
        self.assertTrue(client.confirmed("publicar", self.job))
        for diff in (dict(finished=None), dict(checks={}), dict(runtime_verified=False),
                     dict(action="preparar"), dict(status="unconfirmed"), dict(status="running")):
            self.assertFalse(client.confirmed("publicar", dict(self.job, **diff)))
        for action in ("publicar", "preparar"):
            self.assertTrue(client.confirmed(action, dict(self.job, action=action, status="no_runtime_change")))
        self.assertFalse(client.confirmed("revertir", self.job))

    def test_receipt_hides_free_text_and_private_payloads(self):
        item = dict(self.job, env=["private"], files=["private"], qa="private",
                    impact=dict(services=["backend"], migrations=[], summary=["private"], blockers=[]),
                    prior_ids=dict(backend="sha256:" + "f"*64), migrations=[
                        dict(id="202612130001_table", checksum="f"*64, status="applied", sql="private")])
        item["checks"]["output"] = "private"
        with tempfile.TemporaryDirectory() as tmp, patch.object(
                client, "HISTORY", Path(tmp).resolve() / ".private" / "receipts"):
            record = client.summary(item)
            client.archive(record)
            restored = json.loads((client.HISTORY / (self.job["id"] + ".json")).read_bytes())
            self.assertNotIn("private", json.dumps(restored))
            self.assertEqual(restored["migrations"][0]["status"], "applied")
            self.assertEqual(restored["prior_ids"], item["prior_ids"])
            self.assertTrue(client.confirmed("publicar", restored))
            with self.assertRaises(Blocked):
                client.archive(dict(record, id="../other"))

    def test_install_uses_only_git_blobs_from_pinned_revision(self):
        sha = self.job["commit"]
        def git(*args):
            if args[0] == "ls-tree":
                self.assertEqual(args[1], sha)
                return b"100644 blob " + b"x" * 40
            self.assertTrue(args[1].startswith(sha + ":deploy/"))
            return b"script\r\n"
        with patch.object(installer, "resolve", return_value=sha), patch.object(installer, "git", side_effect=git):
            with self.assertRaises(Blocked):
                installer.payload("HEAD")
            program, digest = installer.payload(sha)
        self.assertEqual(len(digest), 64)
        call = ast.parse(program).body[-1].value
        files = ast.literal_eval(call.args[1])
        self.assertIn("release_server.py", files)
        self.assertIn("build.sh", files)
        self.assertNotIn("clarin_release.py", files)
        self.assertFalse(any(f.startswith("test") or "/" in f for f in files))


if __name__ == "__main__":
    unittest.main()
