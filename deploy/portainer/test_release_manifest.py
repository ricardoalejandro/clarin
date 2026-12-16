"""The PR contract and Git-to-server package, including the reviewed notice SQL."""
from contextlib import nullcontext
import hashlib
import io
import json
import os
from pathlib import Path
import sys
import tarfile
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import clarin_release as client
import release_manifest as rules
import release_server as server
from release_guard import Blocked


BASE, COMMIT = "a" * 40, "b" * 40
SQL_ID = "202612130001_example"
SQL_PATH = rules.MIGRATIONS + SQL_ID + ".sql"
NOTE = rules.CHANGES + "example.json"
PAIR = ["backend", "mcp-file-egress"]
NOTICE_PATH = rules.MIGRATIONS + rules.NOTICE_MIGRATION + ".sql"


def notice_sql():
    # The transport uses Git blobs, even in CRLF working directories.
    return (Path(__file__).resolve().parents[2] / NOTICE_PATH).read_bytes().replace(b"\r\n", b"\n")


def declaration(**changes):
    value = dict(summary="Add an optional field", recovery="Restore the previous application",
                 services=PAIR, database="expand", migrations=[SQL_ID], configuration=[],
                 storage=False, checks=["Confirm the default value"], compatible=True)
    return {**value, **changes}


def impact(paths, notes, added=None):
    return rules.impact(paths, set(paths if added is None else added), notes)


class Contract(unittest.TestCase):
    def test_notice_review_is_bound_to_one_release_and_exact_sql(self):
        pr, base, commit = rules.NOTICE_RELEASE
        data = notice_sql()
        note = declaration(services=PAIR + ["frontend"], migrations=[rules.NOTICE_MIGRATION])

        def review(number=pr, prior=base, head=commit, sql=data, other=False, **changes):
            notes = [{**note, **changes}]
            paths = [NOTICE_PATH]
            if other:
                notes.append(declaration())
                paths.append(SQL_PATH)
            selected = impact(paths, notes)
            rules.review_sql(selected, lambda path: sql, pr=number, base=prior, commit=head)
            return selected

        accepted = review()
        self.assertEqual(accepted["blockers"], [])
        self.assertEqual(accepted["reviewed_sql_sha256"], hashlib.sha256(data).hexdigest())
        for change in (dict(number=None), dict(number=54), dict(prior=BASE), dict(head=COMMIT),
                       dict(sql=data+b"\n"), dict(sql=b"-- +goose Up\nSELECT 1;\n"),
                       dict(other=True), dict(services=PAIR), dict(compatible=False),
                       dict(storage=True), dict(database="contract")):
            with self.subTest(change=list(change)):
                denied = review(**change)
                self.assertIn("review_non_additive_sql", denied["blockers"])
                self.assertNotIn("reviewed_sql_sha256", denied)
        self.assertIn("review_configuration_storage_or_incompatibility", review(storage=True)["blockers"])

    def test_expand_and_queries_have_distinct_inventory(self):
        selected = impact([SQL_PATH, NOTE], [declaration()])
        self.assertEqual(selected["services"], PAIR)
        self.assertEqual(selected["migrations"], [SQL_ID])
        self.assertEqual(selected["blockers"], [])
        paths = ["backend/internal/repository/example.go"]
        self.assertIn("review_repository_sql", impact(paths, [])["blockers"])
        only_query = declaration(database="queries", migrations=[])
        self.assertFalse(impact(paths, [only_query])["blockers"])
        self.assertIn("migration_inventory_mismatch", impact([SQL_PATH], [only_query])["blockers"])
        self.assertIn("migration_inventory_mismatch", impact([NOTE], [declaration()])["blockers"])

    def test_append_only_sql_and_release_notes(self):
        for name in (NOTE, SQL_PATH, rules.MIGRATIONS + "old.sql",
                     rules.MIGRATIONS + "nested/" + SQL_ID + ".sql", rules.CHANGES + "INVALID.json"):
            with self.subTest(name=name), self.assertRaises(Blocked):
                impact([name], [], added=[] if name in (NOTE, SQL_PATH) else [name])

    def test_unversioned_sql_is_flagged_before_it_can_be_filtered_by_the_packager(self):
        for name in ("backend/pkg/database/change.sql", "deploy/portainer/update.SQL",
                     "frontend/src/change.sql", "tests/seed.sql", "docs/backfill.sql"):
            with self.subTest(name=name):
                self.assertFalse(client.remote.allowed(name))
                selected = impact([name, SQL_PATH], [declaration()])
                self.assertIn("unversioned_sql", selected["blockers"])
        # Existing embedded queries can be packaged unchanged. Editing them is still reviewed.
        for name in client.remote.SOURCE_SQL_FILES:
            self.assertTrue(client.remote.allowed(name))
            self.assertIn("unversioned_sql", impact([name], [], added=[])["blockers"])

    def test_identical_timestamp_is_ambiguous_even_with_distinct_names(self):
        second = "202612130001_second"
        other = rules.MIGRATIONS + second + ".sql"
        result = impact([SQL_PATH, other], [declaration(), declaration(migrations=[second])])
        self.assertIn("duplicate_migration_sequence", result["blockers"])
        self.assertIn("migration_inventory_mismatch",
                      impact([SQL_PATH], [declaration(), declaration()])["blockers"])

    def test_mislabeled_sql_cannot_use_short_path(self):
        for text in ("DROP TABLE x", "ALTER TABLE x RENAME TO y", "DELETE FROM x",
                     "ALTER TABLE x ALTER COLUMN n SET NOT NULL", "UPDATE x SET a = 1",
                     "-- +goose NO TRANSACTION", "TRUNCATE x"):
            selected = impact([SQL_PATH], [declaration()])
            rules.review_sql(selected, lambda path: ("-- +goose Up\n" + text).encode())
            self.assertIn("review_non_additive_sql", selected["blockers"])

    def test_unsupported_scopes_and_unsafe_operations_require_separate_review(self):
        for db in ("data", "contract"):
            selected = impact([SQL_PATH], [declaration(database=db)])
            self.assertIn("separate_data_or_destructive_operation", selected["blockers"])
        for change in (dict(configuration=["EXAMPLE_FLAG"]), dict(storage=True), dict(compatible=False)):
            result = impact([SQL_PATH], [declaration(**change)])
            self.assertIn("review_configuration_storage_or_incompatibility", result["blockers"])
        for name in ("docker-compose.yml", "deploy/portainer/compose.json", "backend/.env.production"):
            with self.subTest(name=name):
                self.assertIn("review_stack_changes", impact([name], [])["blockers"])
        self.assertIn("requires_auxiliary_service_plan",
                      impact(["backend/internal/taskpreview/preview.go"], [])["blockers"])

    def test_invalid_fields_and_paths_are_not_commands(self):
        for change in (dict(script="arbitrary"), dict(configuration=["not a name"]),
                       dict(services=["backend"]), dict(services=["not-a-service"]),
                       dict(checks=[]), dict(checks=["duplicate", "duplicate"]),
                       dict(compatible=1), dict(migrations=[]), dict(database="none"),
                       dict(migrations=["../other.sql"]), dict(recovery="")):
            with self.subTest(keys=list(change)), self.assertRaises(Blocked):
                rules.validate(declaration(**change))
        for name in ("/backend/test.go", "backend/../test.go", "backend\\name.go", "backend//test.go"):
            with self.subTest(name=name), self.assertRaises(Blocked):
                impact([name], [])

    def test_only_tests_and_docs_do_not_rebuild_the_application(self):
        selected = impact(["backend/cmd/server/migration_test.go", "frontend/src/a.test.tsx",
                           "frontend/src/a.spec.ts", "frontend/tsconfig.tsbuildinfo",
                           "tests/check.spec.ts", "docs/example.md"], [])
        self.assertEqual(selected["services"], [])
        self.assertEqual(selected["blockers"], [])

    def test_ui_refreshes_public_version_pair_and_undeclared_services_block(self):
        paths = ["frontend/src/app/page.tsx"]
        missing = impact(paths, [])
        self.assertIn("undeclared_services", missing["blockers"])
        self.assertIn("missing_manifest", missing["blockers"])
        selected = impact(paths, [declaration(database="none", migrations=[], services=["frontend"])])
        self.assertEqual(set(selected["services"]), {"backend", "frontend", "mcp-file-egress"})
        self.assertEqual(selected["blockers"], [])

    def test_changes_reads_all_ancestors_and_only_new_notes(self):
        paths = [SQL_PATH, NOTE, "backend/main.go"]

        def fake_git(*args):
            if args == ("merge-base", BASE, COMMIT):
                return (BASE + "\n").encode()
            if args == ("show", COMMIT + ":" + NOTE):
                return json.dumps(declaration()).encode()
            if args == ("show", COMMIT + ":" + SQL_PATH):
                return b"-- +goose Up\nSELECT 1;\n"
            self.assertEqual(args[:6], ("diff", "--no-renames", "-z", "--name-only", BASE, COMMIT))
            members = paths[:2] if "--diff-filter=A" in args else paths
            return ("\0".join(members) + "\0").encode()

        with patch.object(client, "git", side_effect=fake_git):
            request = client.changes(BASE, COMMIT)
        self.assertEqual(request["paths"], sorted(paths))
        self.assertEqual(request["added"], sorted(paths[:2]))
        self.assertEqual(request["notes"], [declaration()])
        self.assertFalse(request["impact"]["blockers"])
        with patch.object(client, "git", return_value=COMMIT.encode()), self.assertRaisesRegex(Blocked, "divergent"):
            client.changes(BASE, COMMIT)


class Package(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name).resolve()
        self.recipes = self.base / "operator"
        self.recipes.mkdir()
        for name in ("build.sh", "Dockerfile.backend", "Dockerfile.frontend", "buildkitd.toml", "remote.py"):
            (self.recipes / name).write_bytes(name.encode())
        self.enterContext(patch.object(server, "ROOT", self.base / "releases"))
        self.enterContext(patch.object(server, "HOME", self.recipes))
        if os.name == "nt":
            def windows_private(path):
                path.mkdir(exist_ok=True, parents=True)
                return path
            self.enterContext(patch.object(server, "private", windows_private))
        self.blobs = {NOTE: json.dumps(declaration()).encode(), SQL_PATH: b"-- +goose Up\nSELECT 1;\n",
                      "backend/main.go": b"package main\n", "tests/case.spec.ts": b"test",
                      "backend/.env": b"excluded", "frontend/tsconfig.tsbuildinfo": b"generated"}
        self.old = dict(commit=BASE, file_sha256={"backend/main.go": hashlib.sha256(
            self.blobs["backend/main.go"]).hexdigest()}, build_version="v1")
        self.request = dict(pr=99, commit=COMMIT, base=BASE, paths=[NOTE, SQL_PATH], added=[NOTE, SQL_PATH],
                            notes=[declaration()], impact=impact([NOTE, SQL_PATH], [declaration()]))

    def package(self, key, mode="100644"):
        """Mock the Git object transport, retaining the real tar writer and reader."""
        job = self.base / key
        job.mkdir()
        tree, batch_output = bytearray(), bytearray()
        for name, data in sorted(self.blobs.items()):
            oid = hashlib.sha1(b"blob %d\0" % len(data) + data).hexdigest()
            tree.extend(f"{mode} blob {oid}\t{name}\0".encode())
            if client.remote.allowed(name):
                batch_output.extend(f"{oid} blob {len(data)}\n".encode() + data + b"\n")
        batch = SimpleNamespace(stdin=io.BytesIO(), stdout=io.BytesIO(batch_output), wait=lambda: 0)
        with patch.object(client, "git", return_value=bytes(tree)) as git, \
                patch.object(client.subprocess, "Popen", return_value=nullcontext(batch)), \
                (job / "source.tgz").open("xb") as stream:
            client.write_package(stream, self.request)
            git.assert_called_once_with("ls-tree", "-rz", self.request["commit"])
        return job

    def test_notice_package_requires_server_side_review_and_full_inventory(self):
        pr, base, commit = rules.NOTICE_RELEASE
        note = declaration(services=PAIR + ["frontend"], migrations=[rules.NOTICE_MIGRATION])
        self.blobs = {NOTE: json.dumps(note).encode(), NOTICE_PATH: notice_sql()}
        paths = sorted(self.blobs)
        self.old = dict(self.old, commit=base, file_sha256={})
        selected = impact(paths, [note])
        rules.review_sql(selected, self.blobs.__getitem__, pr=pr, base=base, commit=commit)
        self.request = dict(pr=pr, base=base, commit=commit, paths=paths, added=paths,
                            notes=[note], impact=selected)
        job = self.package("different-source")
        _, denied, manifest = server.materialize(job, self.old)
        self.assertIn("reviewed_source_mismatch", denied["blockers"])
        with patch.object(rules, "NOTICE_SOURCE_SHA256", manifest["source_sha256"]):
            _, denied, _ = server.materialize(self.package("different-inventory"), self.old)
            self.assertIn("reviewed_source_mismatch", denied["blockers"])
            inventory = json.dumps(manifest["file_sha256"], sort_keys=True).encode()
            with patch.object(rules, "NOTICE_INVENTORY_SHA256", hashlib.sha256(inventory).hexdigest()):
                accepted = self.package("reviewed")
                server.materialize(accepted, self.old)
                result = client.summary(server.read(accepted / "receipt.json"))["impact"]
                self.assertEqual(result["blockers"], [])
                self.assertEqual(result["reviewed_sql_sha256"], rules.NOTICE_SQL_SHA256)
        self.blobs[NOTICE_PATH] += b"\n"
        with self.assertRaisesRegex(Blocked, "manifest_disagreement"):
            server.materialize(self.package("forged-review"), self.old)

    def test_committed_sql_bytes_and_hashes_survive_prepare_and_cache_reuse(self):
        job = self.package("first")
        root, selected, manifest = server.materialize(job, self.old)
        self.assertEqual(selected, self.request["impact"])
        self.assertEqual(manifest["build_version"], "v1")
        self.assertEqual(set(manifest["files"]), {NOTE, SQL_PATH, "tests/case.spec.ts", "backend/main.go"})
        self.assertEqual((root / "source" / SQL_PATH).read_bytes(), self.blobs[SQL_PATH])
        self.assertEqual(client.remote.verify_release_source(root / "source"), manifest)
        self.assertEqual(server.materialize(self.package("second"), self.old)[0], root)
        (self.recipes / "Dockerfile.backend").write_bytes(b"changed")
        self.assertNotEqual(server.materialize(self.package("third"), self.old)[0], root)

    def test_cached_tree_cannot_drift(self):
        root, _, _ = server.materialize(self.package("first"), self.old)
        (root / "source" / SQL_PATH).write_bytes(b"changed")
        with self.assertRaises((ValueError, Blocked)):
            server.materialize(self.package("repeat"), self.old)

    def test_reuse_sends_metadata_only_and_rechecks_every_input(self):
        key = "20261214T001100Z-123456abcdef"
        self.enterContext(patch.object(server, "HISTORY", self.base))
        previous = self.package(key)
        original = server.materialize(previous, self.old)
        server.checkpoint(previous, id=key, finished="done", action="analizar", status="analyzed")

        def retry(folder, **edits):
            job = self.base / folder
            job.mkdir()
            with (job / "source.tgz").open("xb") as stream, patch.object(
                    client, "git", side_effect=AssertionError("no blob transfer")):
                client.write_package(stream, {**self.request, "reuse": key, **edits})
            return server.materialize(job, self.old)

        self.assertEqual(retry("same"), original)
        with self.assertRaises(Blocked):
            retry("other", pr=100)
        with self.assertRaises(Blocked):
            retry("moved", commit="c" * 40)
        server.checkpoint(previous, action="preparar", status="failed")
        with self.assertRaises(Blocked):
            retry("failed")
        server.checkpoint(previous, status="prepared")
        self.assertEqual(retry("prepared"), original)
        (self.recipes / "build.sh").write_bytes(b"new recipe")
        with self.assertRaisesRegex(Blocked, "cached_inputs_changed"):
            retry("changed")
        (original[0] / "source" / SQL_PATH).write_bytes(b"changed SQL")
        with self.assertRaises(ValueError):
            retry("tampered")

    def test_unreported_runtime_change_blocks_even_with_correct_tar_checksums(self):
        self.blobs["backend/main.go"] = b"other content"
        job = self.package("hidden")
        _, selected, _ = server.materialize(job, self.old)
        self.assertIn("runtime_diff_outside_git_delta", selected["blockers"])
        self.assertEqual(server.read(job / "receipt.json")["unexplained"], ["backend/main.go"])

    def test_wrong_base_and_falsified_client_result(self):
        with self.assertRaisesRegex(Blocked, "wrong_production_base"):
            server.materialize(self.package("moved"), dict(self.old, commit="c" * 40))
        self.request["impact"]["services"] = []
        with self.assertRaisesRegex(Blocked, "manifest_disagreement"):
            server.materialize(self.package("changed"), self.old)

    def test_declared_new_migration_must_actually_be_new_and_present(self):
        previous = dict(self.old, file_sha256={**self.old["file_sha256"],
                                               SQL_PATH: hashlib.sha256(self.blobs[SQL_PATH]).hexdigest()})
        with self.assertRaisesRegex(Blocked, "invalid_addition_inventory"):
            server.materialize(self.package("already-present"), previous)
        del self.blobs[SQL_PATH]
        with self.assertRaisesRegex(Blocked, "invalid_addition_inventory"):
            server.materialize(self.package("absent"), self.old)

    def test_added_note_outside_delta_cannot_authorize_a_release(self):
        self.request["paths"] = [SQL_PATH]
        with self.assertRaisesRegex(Blocked, "invalid_addition_inventory"):
            server.materialize(self.package("omitted-note"), self.old)

    def test_git_links_and_unpackageable_migrations_are_rejected(self):
        with self.assertRaisesRegex(Blocked, "nonphysical_git_entry"):
            self.package("link", mode="120000")
        self.blobs[rules.MIGRATIONS + "invalid-name.sql"] = b"SELECT 1;"
        with self.assertRaisesRegex(Blocked, "migration_excluded_by_packager"):
            self.package("invalid")

    def test_unsafe_archive_entries_and_bad_inventory(self):
        regular = ("backend/main.go", tarfile.REGTYPE)
        metadata = (".request.json", tarfile.REGTYPE)
        scenarios = [[("../outside", tarfile.REGTYPE)], [((self.base / "absolute").as_posix(), tarfile.REGTYPE)],
                     [("backend/.env", tarfile.REGTYPE)], [("backend/link", tarfile.SYMTYPE)],
                     [("backend/link", tarfile.LNKTYPE)], [("backend/device", tarfile.CHRTYPE)],
                     [regular, regular], [metadata, regular], [regular, metadata], [regular]]
        for index, members in enumerate(scenarios):
            with self.subTest(index=index):
                path = self.base / f"malformed-{index}.tgz"
                with tarfile.open(path, "w:gz") as archive:
                    for name, kind in members:
                        member = tarfile.TarInfo(name)
                        member.type = kind
                        body = b'{"hashes": {}}' if name == metadata[0] else b""
                        member.size = len(body)
                        archive.addfile(member, io.BytesIO(body))
                with self.assertRaises(Blocked):
                    server.unpack(path, self.base / f"extracted-{index}")
        self.assertFalse((self.base / "outside").exists())


if __name__ == "__main__":
    unittest.main()
