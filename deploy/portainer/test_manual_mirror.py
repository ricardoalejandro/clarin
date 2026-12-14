"""Synthetic mirror transactions without Docker or production data."""
import hashlib
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import manual_mirror as mirror


def inventory(root, files, revision):
    hashes, projection = {}, hashlib.sha256()
    root.mkdir(mode=0o700)
    for name, body in sorted(files.items()):
        file = root / name
        file.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        file.write_bytes(body)
        hashes[name] = hashlib.sha256(body).hexdigest()
        projection.update(name.encode() + b"\0" + body)
    manifest = dict(commit=revision * 40, build_version="build-" + revision,
                    source_sha256=projection.hexdigest(), files=list(files), file_sha256=hashes)
    (root / mirror.MANIFEST).write_text(json.dumps(manifest))
    return manifest


class MirrorTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        base = Path(temp.name).resolve()
        self.root, self.source, self.history = base / "root", base / "candidate", base / "history"
        self.old = inventory(self.root, {"backend/main.go": b"old", "frontend/old.ts": b"retire",
                                        "docs/mcp-mensajeria.md": b"keep",
                                        "docs/qa/mcp-events-dot-compatibility.md": b"v1"}, "1")
        self.new = inventory(self.source, {"backend/main.go": b"new", "tests/nested/file.ts": b"added",
                                          "docs/mcp-mensajeria.md": b"keep"}, "2")
        self.extra = self.root / "backend/.env"
        self.extra.write_bytes(b"synthetic")

    def promote(self):
        return mirror.promote(self.root, self.source, self.history, self.old)

    def test_promote_replay_and_revert_with_private_extras(self):
        extra = self.extra.stat()
        unchanged = (self.root / "docs/mcp-mensajeria.md").stat().st_ino
        read = Path.read_bytes

        def private_check(path):
            if path.name == ".env":
                raise AssertionError("unowned file read")
            return read(path)

        with patch.object(Path, "read_bytes", private_check):
            self.assertEqual(self.promote(), self.new)
            self.assertEqual(self.promote(), self.new)
            self.assertFalse((self.root / "frontend/old.ts").exists())
            self.assertEqual((self.root / "docs/mcp-mensajeria.md").stat().st_ino, unchanged)
            recovery = self.history / "source"
            self.assertEqual(mirror.verify_release_source(recovery), self.old)
            self.assertFalse((recovery / "backend/.env").exists())
            self.assertFalse((recovery / "docs/mcp-mensajeria.md").samefile(self.root / "docs/mcp-mensajeria.md"))
            mirror.promote(self.root, recovery, self.history.parent / "rollback", self.new)
            self.assertEqual(mirror.verify_current(self.root), self.old)
        self.assertEqual(extra.st_ino, self.extra.stat().st_ino)
        self.assertEqual(extra.st_mtime_ns, self.extra.stat().st_mtime_ns)
        self.assertEqual(self.extra.read_bytes(), b"synthetic")

    def test_extra_collision_even_when_bytes_match(self):
        extra = self.root / "tests/nested/file.ts"
        extra.parent.mkdir(parents=True)
        extra.write_bytes(b"added")
        with self.assertRaisesRegex(ValueError, "collision"):
            self.promote()
        self.assertEqual(mirror.verify_current(self.root), self.old)
        self.assertFalse(self.history.exists())

    def test_rejects_changed_source_and_runtime(self):
        with self.assertRaisesRegex(ValueError, "snapshot_drift"):
            mirror.promote(self.root, self.source, self.history, dict(self.old, commit="3" * 40))
        (self.source / "backend/main.go").write_bytes(b"changed")
        with self.assertRaises(ValueError):
            self.promote()
        self.assertEqual(mirror.verify_current(self.root), self.old)
        (self.root / "backend/main.go").write_bytes(b"changed")
        with self.assertRaisesRegex(ValueError, "mirror_file_changed"):
            mirror.verify_current(self.root)

    def test_resume_after_interruption_publishes_manifest_last(self):
        real = mirror._publish

        def interrupted(staged, target, *, replace):
            if target == self.root / mirror.MANIFEST:
                raise OSError("interruption")
            real(staged, target, replace=replace)

        with patch.object(mirror, "_publish", interrupted):
            with self.assertRaises(OSError):
                self.promote()
        self.assertEqual(json.loads((self.root / mirror.MANIFEST).read_bytes()), self.old)
        self.assertEqual(mirror.verify_current(self.history / "source"), self.old)
        self.assertEqual(self.promote(), self.new)

    def test_modified_pending_file_stops_resume(self):
        real = mirror._publish

        def interrupted(staged, target, *, replace):
            if target == self.root / "backend/main.go":
                raise OSError("interruption")
            real(staged, target, replace=replace)

        with patch.object(mirror, "_publish", interrupted):
            with self.assertRaises(OSError):
                self.promote()
        (self.history / "pending/backend/main.go").write_bytes(b"modified")
        with self.assertRaisesRegex(ValueError, "staged_file_changed"):
            self.promote()
        self.assertEqual(mirror.verify_current(self.root), self.old)

    def test_candidate_includes_extra_or_history_overlaps_mirror(self):
        with self.assertRaisesRegex(ValueError, "overlapping_history"):
            mirror.promote(self.root, self.source, self.root / "backup", self.old)
        (self.source / "backend/.env").write_bytes(b"synthetic")
        with self.assertRaises(ValueError):
            self.promote()
        self.assertEqual(mirror.verify_current(self.root), self.old)


if __name__ == "__main__":
    unittest.main()
