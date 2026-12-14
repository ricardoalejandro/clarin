"""Offline checks for manual release inputs. No Docker, SSH or app build."""
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import unittest
from unittest import mock


HERE = Path(__file__).resolve().parent
BUILD = (HERE / "build.sh").read_text(encoding="utf-8")
SPEC = importlib.util.spec_from_file_location("release_sources", HERE / "remote.py")
remote = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(remote)


def digest(data):
    return hashlib.sha256(data).hexdigest()


class Inputs(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.source = self.root / "source"
        self.source.mkdir()

    def inventory(self, name="backend/pkg/database/migrations/202612130001_api_keys.sql"):
        content = b"SELECT 1;\n"
        file = self.source / name
        file.parent.mkdir(parents=True, exist_ok=True)
        file.write_bytes(content)
        manifest = dict(commit="1" * 40, build_version="release-01", files=[name],
                        file_sha256={name: digest(content)},
                        source_sha256=digest(name.encode() + b"\0" + content))
        (self.source / "deployment-manifest.json").write_text(json.dumps(manifest))
        return file

    def test_qa_files_and_sql_scope(self):
        for name in ("tests/mcp-messaging.spec.ts", "playwright.config.ts",
                     "backend/pkg/database/private_line_history.sql",
                     "backend/pkg/database/migrations/202612130001_api_keys.sql"):
            self.assertTrue(remote.allowed(name), name)
        for name in ("tests/.env.production", "tests/private.sql", "tests/sessions/device.db",
                     "backend/pkg/database/backups/001.sql", "backend/pkg/database/migrations/a/b.sql",
                     "backend/pkg/database/migrations/Dump.sql", "backend/pkg/database/migrations/../dump.sql",
                     "backend/pkg/database/migrations/prod-backup.sql", "deploy/migration/old.sql"):
            self.assertFalse(remote.allowed(name), name)

    def test_source_hash_and_exact_inventory(self):
        sql = self.inventory()
        self.assertEqual(remote.verify_release_source(self.source)["commit"], "1" * 40)
        sql.write_bytes(b"SELECT 2;\n")
        with self.assertRaises(ValueError):
            remote.verify_release_source(self.source)
        self.inventory()
        (self.source / "extra").touch()
        with self.assertRaises(ValueError):
            remote.verify_release_source(self.source)

    def test_source_cannot_have_another_hard_link(self):
        file = self.inventory()
        os.link(file, self.root / "historic")
        with self.assertRaises(ValueError):
            remote.verify_release_source(self.source)

    def test_matching_manifest_cannot_allow_private_input(self):
        self.inventory("backend/private.sql")
        with self.assertRaises(ValueError):
            remote.verify_release_source(self.source)

    def test_bundle_validates_every_binary_as_well_as_wrapper_and_manifest(self):
        binary = self.root / "bin/buildkitd.exe"
        binary.parent.mkdir()
        binary.write_bytes(b"builder")
        binary.chmod(0o700)
        wrapper = self.root / "wrapper.exe"
        wrapper.write_bytes(b"launcher")
        wrapper.chmod(0o700)
        with tempfile.TemporaryDirectory() as other:
            launcher = Path(other).resolve() / "launcher.exe"
            launcher.write_bytes(wrapper.read_bytes())
            launcher.chmod(0o700)
            body = dict(wrapper_sha256=remote.file_sha(launcher), archive=wrapper.name,
                        archive_sha256=remote.file_sha(wrapper),
                        files={"bin/buildkitd.exe": dict(bytes=7, sha256=remote.file_sha(binary))})
            manifest = self.root / "bundle-manifest.json"
            manifest.write_text(json.dumps(body))
            with self.assertRaises(ValueError):
                remote.verify_buildkit_bundle(self.root, launcher)
            with mock.patch.object(remote, "BUNDLE_MANIFEST_SHA", remote.file_sha(manifest)), \
                    mock.patch.object(remote, "WRAPPER_SHA", remote.file_sha(launcher)):
                remote.verify_buildkit_bundle(self.root, launcher)
                binary.write_bytes(b"changed")
                with self.assertRaises(ValueError):
                    remote.verify_buildkit_bundle(self.root, launcher)


class ArchiveAndGuard(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.archive = self.root / "backend.tar"
        self.meta = self.root / "backend.tar.metadata.json"
        self.image = "clarin-release/backend:release-01"
        self.revision, self.source, self.recipe = "1" * 40, "2" * 64, "3" * 64
        self.version = "release-01"

    def synthetic_export(self, extra_tag=False, revision=True):
        tags = [self.image] + (["clarin-release/backend:previous"] if extra_tag else [])
        labels = {"org.opencontainers.image.revision": self.revision, "io.clarin.source-sha256": self.source,
                  "io.clarin.build-version": self.version, "io.clarin.build-recipe-sha256": self.recipe}
        config = dict(architecture="amd64", os="linux", rootfs={"diff_ids": ["sha256:" + "a" * 64]},
                      config=dict(Labels=labels, Env=["CLARIN_REVISION=" + self.revision] if revision else []))
        with tarfile.open(self.archive, "w") as archive:
            for name, value in (("manifest.json", [dict(Config="config.json", RepoTags=tags)]),
                                ("config.json", config)):
                data = json.dumps(value).encode()
                entry = tarfile.TarInfo(name)
                entry.size = len(data)
                archive.addfile(entry, io.BytesIO(data))

    def check_export(self):
        source = BUILD.split("archive_sha=$(python3", 1)[1].split("<<'PY'\n", 1)[1].split("\nPY\n", 1)[0]
        return subprocess.run([sys.executable, "-B", "-c", source, self.archive, self.image, self.meta,
                               self.revision, self.source, self.version, self.recipe, "sha256:" + "b" * 64],
                              text=True, capture_output=True)

    def test_retry_only_for_identical_archive_and_inputs(self):
        self.synthetic_export()
        self.assertEqual(self.check_export().returncode, 0)
        self.assertEqual(self.check_export().stdout.strip(), digest(self.archive.read_bytes()))
        with self.archive.open("ab") as stream:
            stream.write(b"changed")
        self.assertNotEqual(self.check_export().returncode, 0)
        self.synthetic_export()
        self.recipe = "4" * 64
        self.assertNotEqual(self.check_export().returncode, 0)

    def test_second_tag_and_missing_migration_revision_refused(self):
        self.synthetic_export(extra_tag=True)
        self.assertNotEqual(self.check_export().returncode, 0)
        self.synthetic_export(revision=False)
        self.assertNotEqual(self.check_export().returncode, 0)
        self.assertFalse(self.meta.exists())

    def test_manual_release_never_raises_reduced_budget(self):
        source = BUILD.split("await_budget() {", 1)[1].split("<<'PY'\n", 1)[1].split("\nPY\n", 1)[0]
        state = dict(mode="running", preserve_work=True, pause_threshold=55, stop_threshold=60,
                     budget_one_core_percent=15, latest={"cpu": 12})
        init = ("import time,json,sys,pathlib\n"
                f"s={state!r}\ns['monotonic']=time.monotonic()\n"
                "(pathlib.Path(sys.argv[2])/'state.json').write_text(json.dumps(s))\n")
        result = subprocess.run([sys.executable, "-B", "-c", init + source, "unused", self.root, "60", "0"],
                                env=dict(os.environ, CLARIN_RELEASE_ROOT=str(self.root)),
                                text=True, capture_output=True, timeout=5)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("15%", result.stdout)

    def test_cache_and_typecheck_contract(self):
        frontend = (HERE / "Dockerfile.frontend").read_text()
        self.assertLess(frontend.index("npm ci"), frontend.index("ARG BUILD_VERSION"))
        self.assertIn("npm run build", frontend)
        self.assertIn("--max-old-space-size=3072", frontend)
        config = next((HERE.parents[1] / "frontend").glob("next.config.*"))
        self.assertNotRegex(config.read_text(encoding="utf-8"), r"ignoreBuildErrors\s*:\s*true")
        self.assertIn("next build --webpack", json.loads((config.parent / "package.json").read_bytes())["scripts"]["build"])


if __name__ == "__main__":
    unittest.main()
