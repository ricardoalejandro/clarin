"""Synthetic CLI checks. Docker and PostgreSQL are never contacted."""
import hashlib
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import manual_database as db
from release_guard import Blocked


IMAGE = "sha256:" + "4" * 64
CID = "2" * 64
SQL = b"SELECT 1;\n"
ITEM = dict(id="202612130001_example", checksum=hashlib.sha256(SQL).hexdigest())


def answer(status=None, **kw):
    item = {**ITEM, **kw}
    if status:
        item["status"] = status
    return json.dumps({"migrations": [item]}).encode()


class Catalog(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.source = Path(tmp.name).resolve()
        self.sql = self.source / "backend" / "pkg" / "database" / "migrations"
        self.sql.parent.mkdir(parents=True)
        self.admit = Mock(return_value=True)

    def test_legacy_binaries_never_run(self):
        with patch.object(db, "_run") as run:
            self.assertEqual(db.validate_catalog(self.source, IMAGE), [])
            self.assertEqual(db.migrate(IMAGE, [], "pending", self.admit), [])
            run.assert_not_called()
        (self.sql.parent / "versioned.go").touch()
        with self.assertRaisesRegex(Blocked, "missing_migration_catalog"):
            db.validate_catalog(self.source, IMAGE)

    def test_catalog_normalizes_newlines_and_rejects_changed_source(self):
        self.sql.mkdir()
        file = self.sql / (ITEM["id"] + ".sql")
        file.write_bytes(SQL.replace(b"\n", b"\r\n"))
        with patch.object(db, "_run", return_value=answer()) as run:
            self.assertEqual(db.validate_catalog(self.source, IMAGE, self.admit), [ITEM])
            run.assert_called_once_with(IMAGE, "catalog", self.admit)
            file.write_bytes(b"SELECT 2;\n")
            with self.assertRaisesRegex(Blocked, "catalog_mismatch"):
                db.validate_catalog(self.source, IMAGE, self.admit)

    def test_order_and_complete_catalog_required(self):
        self.sql.mkdir()
        for suffix in ("first", "second"):
            (self.sql / ("202612130001_" + suffix + ".sql")).write_bytes(SQL)
        with self.assertRaisesRegex(Blocked, "sequence_invalid"):
            db.validate_catalog(self.source, IMAGE, self.admit)
        with self.assertRaisesRegex(db.stack.StackError, "response_invalid"):
            db._validated(answer(), [ITEM, ITEM], "status")
        with self.assertRaisesRegex(Blocked, "status_invalid"):
            db._validated(answer("pending"), [ITEM], "pending")

    def test_rechecks_status_before_pending_and_discards_extra_fields(self):
        with patch.object(db, "_run", side_effect=[answer("pending"), answer("applied", ignored=True)]) as run:
            self.assertEqual(db.migrate(IMAGE, [ITEM], "pending", self.admit), [dict(ITEM, status="applied")])
            self.assertEqual([c.args[1] for c in run.call_args_list], ["status", "pending"])
        with patch.object(db, "_run", return_value=answer("applied")) as run:
            db.migrate(IMAGE, [ITEM], "pending", self.admit)
            run.assert_called_once_with(IMAGE, "status", self.admit)

    def test_checksums_and_invalid_commands_fail_before_mutation(self):
        with patch.object(db, "_run", return_value=answer("pending", checksum="f" * 64)) as run:
            with self.assertRaises(Blocked):
                db.migrate(IMAGE, [ITEM], "pending", self.admit)
            run.assert_called_once_with(IMAGE, "status", self.admit)
            with self.assertRaises(Blocked):
                db.migrate(IMAGE, [ITEM], "down", self.admit)


class Execution(unittest.TestCase):
    def setUp(self):
        self.private_value = "postgresql://postgres:5432/synthetic"
        self.host = patch.object(db, "host")
        self.host.start()
        self.addCleanup(self.host.stop)
        self.database = patch.object(db, "_database", return_value=("clarin_internal", self.private_value))
        self.connection = self.database.start()
        self.addCleanup(self.database.stop)
        self.state = dict(Id=CID, Image=IMAGE, Config={}, Mounts=[],
                          HostConfig=dict(NanoCpus=100_000_000, Memory=128 * 1024**2, Privileged=False,
                                          CgroupParent="clarinbuild.slice"))
        self.commands = []

    def docker(self, *args, **kw):
        self.commands.append(args)
        self.assertNotIn(self.private_value, " ".join(args))
        if args[0] == "create":
            self.state["Name"] = "/" + args[args.index("--name") + 1]
            self.state["Config"]["Labels"] = dict([args[args.index("--label") + 1].split("=")])
            self.state["HostConfig"]["NetworkMode"] = args[args.index("--network") + 1]
            if args[-1] == "catalog":
                self.assertEqual(self.state["HostConfig"]["NetworkMode"], "none")
                self.assertNotIn("DATABASE_URL", kw["env"])
            else:
                self.assertEqual(kw["env"]["DATABASE_URL"], self.private_value)
                self.assertIn("DATABASE_URL", args)
            return CID.encode()
        if args[:2] == ("container", "inspect"):
            return json.dumps([self.state]).encode()
        if args[0] == "ps":
            return CID.encode()
        self.assertEqual(args, ("container", "rm", "--force", CID))

    def test_offline_catalog_no_database_contact(self):
        with patch.object(db.stack, "_docker", self.docker), patch.object(db.subprocess, "run") as start:
            start.return_value = Mock(returncode=0, stdout=answer())
            self.assertEqual(db._run(IMAGE, "catalog", lambda: True), answer())
            self.connection.assert_not_called()
            self.assertEqual(self.commands[-1], ("container", "rm", "--force", CID))

    def test_cleanup_on_failed_database_command_and_no_secrets_in_argv(self):
        with patch.object(db.stack, "_docker", self.docker), patch.object(db.subprocess, "run") as start:
            start.return_value = Mock(returncode=1, stderr=self.private_value)
            with self.assertRaisesRegex(Blocked, "^migration_failed_check_status_before_retry$"):
                db._run(IMAGE, "pending", lambda: True)
            self.assertEqual(self.commands[-1], ("container", "rm", "--force", CID))

    def test_no_foreign_cleanup_or_launch_after_guard_trip(self):
        with patch.object(db.stack, "_docker", self.docker), patch.object(db.subprocess, "run") as start:
            with self.assertRaises(db.stack.StackError):
                db._run(IMAGE, "pending", Mock(side_effect=[True, True, False]))
            self.assertEqual(self.commands[-1], ("container", "rm", "--force", CID))
            self.commands.clear()
            self.state["Image"] = "foreign"
            with self.assertRaisesRegex(Blocked, "cleanup_identity_changed"):
                db._run(IMAGE, "status", lambda: True)
            start.assert_not_called()
            self.assertFalse(any("rm" in args for args in self.commands))

    def test_target_network_and_host_must_match(self):
        self.database.stop()
        rows = {"backend": {"container": CID, "networks": ["clarin_internal", "proxy"]},
                "postgres": {"networks": ["clarin_internal"], "health": "healthy", "status": "running"}}
        with patch.object(db.stack, "_runtime", return_value=rows), patch.object(db.stack, "_docker") as docker:
            docker.return_value = json.dumps(["DATABASE_URL=" + self.private_value])
            self.assertEqual(db._database(), ("clarin_internal", self.private_value))
            docker.return_value = json.dumps(["DATABASE_URL=" + self.private_value + "?host=elsewhere"])
            with self.assertRaisesRegex(Blocked, "unexpected_database_target"):
                db._database()


if __name__ == "__main__":
    unittest.main()
