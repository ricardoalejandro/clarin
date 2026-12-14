#!/usr/bin/env python3
"""Synchronize local source and invoke bounded builds on the new VPS only.

No application tests or compilation run on this PC. Secrets and runtime data
are never included in the archive. Bootstrap the CPU guard before using sync.
"""

from __future__ import annotations

import argparse
import datetime as dt
import hashlib
import io
import json
import os
import pathlib
import re
import shlex
import subprocess
import sys
import tarfile
import tempfile

REPO = pathlib.Path(__file__).resolve().parents[2]
BASE = "/root/deploy/clarin"
SOURCE = BASE + "/source"
SSH_OPTIONS = ["-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "HostKeyAlgorithms=ssh-ed25519", "-o", "UpdateHostKeys=no", "-o", "ConnectTimeout=8"]
OPS_PREFIXES = ("deploy/validation/", "deploy/portainer/", "deploy/migration/")
OPS_FILES = {"package.json", "package-lock.json", "docker-compose.yml"}  # QA tooling and upstream edge-test fixture
PREFIXES = ("backend/", "frontend/", "codex-bridge/", "offline-signer/", "tests/", *OPS_PREFIXES, ".codex/skills/")
ROOT_FILES = {"CHANGELOG.md", "version.sh", "THIRD_PARTY_NOTICES.md", "AGENTS.md", "package.json", "package-lock.json", "docker-compose.yml"}
ROOT_FILES.update({"docs/mcp-mensajeria.md", "docs/qa/mcp-events-dot-compatibility.md"})
DEPLOY_FILES = {"deploy/Dockerfile.backend", "deploy/Dockerfile.frontend", "deploy/Dockerfile.codex-bridge", "deploy/Dockerfile.offline-signer"}
EXCLUDED_PARTS = {".git", "node_modules", ".next", ".runtime", "sessions", "wa_sessions", "backups", "test-results", "playwright-report", "coverage", "__pycache__", ".cache"}
EXCLUDED_EXTENSIONS = {".env", ".db", ".sqlite", ".sqlite3", ".log", ".tar", ".gz", ".sql", ".csv", ".xlsx", ".pem", ".key", ".pfx", ".p12"}
MIGRATION_QUERIES = {
    "deploy/migration/postgres_inventory.sql",
    "deploy/migration/postgres_continuity.sql",
    "deploy/migration/postgres_backup_links.sql",
    "deploy/migration/media_references.sql",
}
SOURCE_SQL_FILES = MIGRATION_QUERIES | {
    "backend/pkg/database/private_line_history.sql",  # Required by go:embed.
}
BUNDLE_MANIFEST_SHA = "f95ea21652c653b7890db2ba04ede915c8726866bb1270a4f8ad4de844f713dc"
WRAPPER_SHA = "ea89d74a177adc4b3cfc0852ba8b1e7d1d3d2d5a3db976e5491fc253bea9af91"


def allowed(name: str) -> bool:
    path = pathlib.PurePosixPath(name)
    if path.is_absolute() or ".." in path.parts or str(path) != name or "\\" in name:
        return False
    if name.startswith("deploy/migration/") and path.suffix.lower() not in {".py", ".sh", ".sql"}:
        return False
    if any(part in EXCLUDED_PARTS or part == ".env" or part.startswith(".env.") for part in path.parts):
        return False
    if path.name in {"tsconfig.tsbuildinfo", "access.txt", "validation.env", "admin-password", "admin-password.txt", "portainer-access.txt"}:
        return False
    if (path.suffix.lower() in EXCLUDED_EXTENSIONS and name not in SOURCE_SQL_FILES
            and not re.fullmatch(r"backend/pkg/database/migrations/[a-z0-9_]+\.sql", name)):
        return False
    # Generated browser bundles are rebuilt on the VPS.
    if any(name.startswith(prefix) for prefix in ("frontend/public/offline-v3/", "frontend/public/offline-v4/", "frontend/public/offline-v5/")):
        return False
    return (name.startswith(PREFIXES) or name in ROOT_FILES or name in DEPLOY_FILES
            or bool(re.fullmatch(r"playwright(?:\.[a-z0-9-]+)?\.config\.ts", name)))


def ssh(args: argparse.Namespace, command: list[str]) -> None:
    subprocess.run(["ssh", *SSH_OPTIONS, args.host, shlex.join(command)], check=True)


def physical(path: pathlib.Path, directory: bool = False) -> pathlib.Path:
    if not path.is_absolute() or path.resolve(strict=True) != path or path.is_symlink():
        raise ValueError("Expected a physical path")
    if directory:
        if not path.is_dir():
            raise ValueError("Directory required")
    elif not path.is_file() or path.stat().st_nlink != 1:
        raise ValueError("Regular single-link file required")
    return path


def file_sha(path: pathlib.Path) -> str:
    with physical(path).open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def verified_inventory(root: pathlib.Path) -> set[str]:
    physical(root, directory=True)
    files = set()
    for path in root.rglob("*"):
        physical(path, path.is_dir())
        if path.is_file():
            files.add(path.relative_to(root).as_posix())
    return files


def verify_buildkit_bundle(root: pathlib.Path, wrapper: pathlib.Path) -> None:
    """Use only the existing pinned BuildKit v0.35.1 bundle, never download it."""
    manifest = root / "bundle-manifest.json"
    if file_sha(manifest) != BUNDLE_MANIFEST_SHA or file_sha(wrapper) != WRAPPER_SHA:
        raise ValueError("Unrecognized BuildKit bundle or launcher")
    spec = json.loads(manifest.read_bytes())
    if (spec["wrapper_sha256"] != WRAPPER_SHA or not os.access(wrapper, os.X_OK)
            or verified_inventory(root) != set(spec["files"]) | {manifest.name, spec["archive"]}
            or file_sha(root / spec["archive"]) != spec["archive_sha256"]):
        raise ValueError("BuildKit archive or inventory mismatch")
    for name, record in spec["files"].items():
        binary = root / name
        if (not os.access(binary, os.X_OK) or binary.stat().st_size != record["bytes"]
                or file_sha(binary) != record["sha256"]):
            raise ValueError("Invalid BuildKit binary")


def verify_release_source(source: pathlib.Path) -> dict:
    manifest = json.loads(physical(source / "deployment-manifest.json").read_bytes())
    hashes = manifest["file_sha256"]
    if (not re.fullmatch(r"[0-9a-f]{40}", manifest["commit"])
            or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,127}", manifest["build_version"])
            or manifest["build_version"] == "dev" or not hashes
            or sorted(hashes) != sorted(manifest["files"])
            or verified_inventory(source) != set(hashes) | {"deployment-manifest.json"}):
        raise ValueError("Invalid release inventory or identity")
    digest = hashlib.sha256()
    for name in sorted(hashes):
        if not allowed(name):
            raise ValueError("Forbidden build input")
        data = (source / name).read_bytes()
        if hashlib.sha256(data).hexdigest() != hashes[name]:
            raise ValueError("Changed build input")
        digest.update(name.encode() + b"\0" + data)
    if digest.hexdigest() != manifest["source_sha256"]:
        raise ValueError("Source projection checksum mismatch")
    return manifest


def check_build_inputs(args: argparse.Namespace) -> None:
    """Local Linux check invoked by the installed, trusted build.sh under the task guard."""
    root, recipes = args.root, args.recipes
    if (not re.fullmatch(re.escape(BASE) + r"/releases/manual/[A-Za-z0-9_.-]+", str(root))
            or root.name in (".", "..") or physical(root, True).stat().st_mode & 0o077):
        raise ValueError("Expected a private release directory")
    for path in (root / "artifacts", root / "logs", root / "contexts"):
        path.mkdir(mode=0o700, exist_ok=True)
        if physical(path, True).stat().st_mode & 0o077:
            raise ValueError("Expected a private build directory")
    if physical(recipes, True).is_relative_to(root / "source"):
        raise ValueError("Recipes must be installed independently of candidate code")
    if physical(recipes / "buildkitd.toml").read_bytes() != (
            b"[worker.oci]\n  max-parallelism = 1\n\n[worker.containerd]\n  enabled = false\n"):
        raise ValueError("Unexpected builder parallelism")
    if args.bundle:
        verify_buildkit_bundle(args.bundle, args.wrapper)
    manifest = verify_release_source(root / "source")
    print(manifest["commit"], manifest["source_sha256"], manifest["build_version"],
          file_sha(recipes / ("Dockerfile." + args.service)))


def guard_command(args: argparse.Namespace, command: list[str]) -> list[str]:
    return ["python3", args.guard_script, "--state-dir", args.guard_state_dir, "run", "--cwd", SOURCE, "--", *command]


def tracked_eol_metadata(raw: bytes) -> dict[str, tuple[str, tuple[str, ...]]]:
    """Read Git's index newline classification without changing the checkout."""
    result = {}
    for entry in raw.decode("utf-8").split("\0"):
        if not entry:
            continue
        metadata, separator, name = entry.partition("\t")
        fields = metadata.split()
        if not separator or not fields or not fields[0].startswith("i/"):
            raise ValueError("Invalid Git newline metadata")
        attributes = tuple(metadata.partition("attr/")[2].split())
        result[name] = (fields[0], attributes)
    return result


def canonical_source_bytes(name: str, content: bytes,
                           tracked_eol: dict[str, tuple[str, tuple[str, ...]]]) -> bytes:
    """Restore Git-canonical LF bytes while retaining every local text edit.

    Index CRLF/mixed files and explicit -text attributes are intentional byte
    content. Binary files must never pass through a text decoder/re-encoder.
    Only untracked operational files keep the original extension-based rule.
    """
    if name in tracked_eol:
        index_kind, attributes = tracked_eol[name]
        if index_kind == "i/lf" and "-text" not in attributes:
            return content.replace(b"\r\n", b"\n")
        return content
    file = pathlib.PurePosixPath(name)
    if file.suffix in {".sh", ".py", ".toml", ".sql"} or file.name.startswith("Dockerfile") or file.name in {".dockerignore", "autorizar-eros"}:
        return content.replace(b"\r\n", b"\n")
    return content


def archive_source(target: pathlib.Path, ops_only: bool = False) -> tuple[str, int]:
    tracked = subprocess.check_output(["git", "ls-files", "-z"], cwd=REPO).decode("utf-8").split("\0")
    eol = tracked_eol_metadata(subprocess.check_output(["git", "ls-files", "--eol", "-z"], cwd=REPO))
    candidates = {name for name in tracked if name and allowed(name)}
    for directory in OPS_PREFIXES:
        candidates.update(p.relative_to(REPO).as_posix() for p in (REPO / directory).rglob("*") if p.is_file() and allowed(p.relative_to(REPO).as_posix()))
    commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=REPO, text=True).strip()
    source_hash = hashlib.sha256()
    files: list[str] = []
    file_hashes: dict[str, str] = {}
    transferred = 0
    with tarfile.open(target, "w") as archive:
        for name in sorted(candidates):
            path = REPO / name
            if not path.is_file():
                continue
            if not path.resolve().is_relative_to(REPO):
                raise ValueError("Source symlink leaves repository")
            content = canonical_source_bytes(name, path.read_bytes(), eol)
            source_hash.update(name.encode() + b"\0" + content)
            files.append(name)
            file_hashes[name] = hashlib.sha256(content).hexdigest()
            if ops_only and not (name.startswith(OPS_PREFIXES) or name in OPS_FILES):
                continue
            entry = tarfile.TarInfo(name)
            entry.size = len(content)
            entry.mode = 0o755 if path.suffix == ".sh" or name == "deploy/portainer/autorizar-eros" else 0o644
            archive.addfile(entry, io.BytesIO(content))
            transferred += 1
        stamp = dt.datetime.now(dt.timezone.utc).strftime("%Y.%m.%d-%H%M%S")
        manifest = {"commit": commit, "source_sha256": source_hash.hexdigest(), "build_version": f"{stamp}-{commit[:12]}-{source_hash.hexdigest()[:12]}", "files": files,
                    "file_sha256": file_hashes, "sync_mode": "ops" if ops_only else "full"}
        data = json.dumps(manifest, indent=2).encode() + b"\n"
        entry = tarfile.TarInfo("deployment-manifest.json")
        entry.size, entry.mode = len(data), 0o644
        archive.addfile(entry, io.BytesIO(data))
    return hashlib.sha256(target.read_bytes()).hexdigest(), transferred


EXTRACT_SCRIPT = """import hashlib,json,pathlib,sys,tarfile
archive=pathlib.Path(sys.argv[1]); root=pathlib.Path(sys.argv[2]).resolve()
if hashlib.sha256(archive.read_bytes()).hexdigest()!=sys.argv[3]: raise SystemExit('Archive checksum mismatch')
ops_prefixes=('deploy/validation/','deploy/portainer/','deploy/migration/')
ops_files={'package.json','package-lock.json','docker-compose.yml'}
def operational(name): return name.startswith(ops_prefixes) or name in ops_files
def release_inputs(manifest):
 return {name:digest for name,digest in manifest.get('file_sha256',{}).items()
         if name.startswith(('backend/','frontend/','deploy/validation/Dockerfile.')) or name=='CHANGELOG.md'}
with tarfile.open(archive) as tf:
 members=tf.getmembers()
 names=set()
 for m in members:
  p=root/m.name
  if not m.isfile() or m.name in names or not p.resolve().is_relative_to(root): raise SystemExit('Unsafe archive entry')
  names.add(m.name)
 incoming=json.load(tf.extractfile('deployment-manifest.json'))
 previous=root/'deployment-manifest.json'
 old=json.loads(previous.read_text()) if previous.exists() else {}
 ops_only=incoming.get('sync_mode')=='ops'
 hashes=incoming.get('file_sha256',{})
 if set(hashes)!=set(incoming['files']): raise SystemExit('Incomplete source manifest')
 if ops_only:
  if not old: raise SystemExit('Initial synchronization must include the full source')
  if any(name!='deployment-manifest.json' and not operational(name) for name in names): raise SystemExit('Non-operational file in operational synchronization')
  for name in incoming['files']:
   if operational(name): continue
   p=root/name
   if p.is_symlink() or not p.is_file() or not p.resolve().is_relative_to(root) or hashlib.sha256(p.read_bytes()).hexdigest()!=hashes[name]: raise SystemExit('Application source differs; use a full synchronization')
  if any(not operational(name) for name in set(old.get('files',[]))-set(incoming['files'])): raise SystemExit('Application source was removed; use a full synchronization')
 # Preserve the release of the two application images across full retries and
 # operations-only syncs, including from manifests created before this check.
 if old.get('build_version') and release_inputs(old)==release_inputs(incoming):
  incoming['build_version']=old['build_version']
 for name in names-{'deployment-manifest.json'}:
  if name not in hashes or hashlib.sha256(tf.extractfile(name).read()).hexdigest()!=hashes[name]: raise SystemExit('Source file checksum mismatch')
 if previous.exists():
  for name in set(old.get('files',[]))-set(incoming['files']):
   p=root/name
   if not p.is_symlink() and p.is_file() and p.resolve().is_relative_to(root): p.unlink()
 tf.extractall(root,filter='data')
 previous.write_text(json.dumps(incoming,indent=2)+'\\n')
 verified=hashlib.sha256()
 for name in sorted(incoming['files']):
  p=root/name
  if p.is_symlink() or not p.is_file() or not p.resolve().is_relative_to(root): raise SystemExit('Synchronized source file is unavailable')
  data=p.read_bytes()
  if hashlib.sha256(data).hexdigest()!=hashes[name]: raise SystemExit('Synchronized source checksum mismatch')
  verified.update(name.encode()+b'\\0'+data)
 if verified.hexdigest()!=incoming['source_sha256']: raise SystemExit('Synchronized source manifest mismatch')
archive.unlink()
print('Source synchronized; mode='+incoming['sync_mode']+'; commit='+incoming['commit']+'; source_sha256='+incoming['source_sha256'])
"""


def selftest() -> int:
    """Exercise synchronization safety on the Linux VPS without using SSH."""
    import unittest
    from unittest import mock

    class SynchronizationTests(unittest.TestCase):
        def setUp(self):
            self.temporary = tempfile.TemporaryDirectory(prefix="clarin-sync-test-")
            self.addCleanup(self.temporary.cleanup)
            base = pathlib.Path(self.temporary.name)
            self.local, self.remote = base / "local", base / "remote"
            self.local.mkdir()
            self.remote.mkdir()
            fixtures = {"backend/main.go": b"package main\n", "frontend/main.js": b"export default true\n",
                        "package.json": b'{"private":true}\n', "package-lock.json": b'{}\n',
                        "deploy/validation/task.py": b"# original helper\r\n"}
            for name, content in fixtures.items():
                destination = self.local / name
                destination.parent.mkdir(parents=True, exist_ok=True)
                destination.write_bytes(content)
            self.tracked = list(fixtures)
            self.repository = mock.patch.dict(globals(), {"REPO": self.local})
            self.repository.start()
            self.addCleanup(self.repository.stop)
            self.git = mock.patch.object(subprocess, "check_output", side_effect=self.git_output)
            self.git.start()
            self.addCleanup(self.git.stop)
            self.archive_number = 0

        def git_output(self, command, **_options):
            if command[1] == "ls-files":
                if "--eol" in command:
                    return "".join("i/lf    w/lf    attr/\t" + name + "\0" for name in self.tracked).encode()
                return ("\0".join(self.tracked) + "\0").encode()
            if command[1] == "rev-parse":
                return "4d280332e69140038653be684c10eb40c9840654\n"
            raise AssertionError("Unexpected test command")

        def synchronize(self, ops_only=False):
            self.archive_number += 1
            archive = self.local.parent / ("source-" + str(self.archive_number) + ".tar")
            checksum, _ = archive_source(archive, ops_only)
            result = subprocess.run([sys.executable, "-c", EXTRACT_SCRIPT, str(archive), str(self.remote), checksum],
                                    capture_output=True, text=True)
            return result

        def test_ops_only_preserves_application_and_build_version(self):
            self.assertEqual(self.synchronize().returncode, 0)
            before = json.loads((self.remote / "deployment-manifest.json").read_text())
            (self.local / "deploy/validation/task.py").write_text("# updated helper\n")
            result = self.synchronize(True)
            self.assertEqual(result.returncode, 0)
            after = json.loads((self.remote / "deployment-manifest.json").read_text())
            self.assertEqual(after["build_version"], before["build_version"])
            self.assertEqual((self.remote / "backend/main.go").read_bytes(), b"package main\n")
            self.assertEqual((self.remote / "deploy/validation/task.py").read_text(), "# updated helper\n")
            self.assertEqual(set(after["files"]), set(self.tracked))

        def test_ops_only_refuses_changed_application_before_writing(self):
            self.assertEqual(self.synchronize().returncode, 0)
            old_manifest = (self.remote / "deployment-manifest.json").read_bytes()
            (self.local / "backend/main.go").write_text("package changed\n")
            (self.local / "deploy/validation/task.py").write_text("# must not be applied\n")
            self.assertNotEqual(self.synchronize(True).returncode, 0)
            self.assertEqual((self.remote / "backend/main.go").read_bytes(), b"package main\n")
            self.assertEqual((self.remote / "deployment-manifest.json").read_bytes(), old_manifest)
            self.assertEqual((self.remote / "deploy/validation/task.py").read_text(), "# original helper\n")

        def test_full_resync_after_ops_edit_preserves_legacy_release(self):
            self.assertEqual(self.synchronize().returncode, 0)
            manifest = self.remote / "deployment-manifest.json"
            old = json.loads(manifest.read_text())
            old["build_version"] = "2026.11.29-231953-4d280332e691"
            manifest.write_text(json.dumps(old))
            (self.local / "deploy/validation/task.py").write_text("# edited operation\n")
            self.assertEqual(self.synchronize().returncode, 0)
            self.assertEqual(json.loads(manifest.read_text())["build_version"], old["build_version"])
            (self.local / "frontend/main.js").write_text("export default false\n")
            self.assertEqual(self.synchronize().returncode, 0)
            self.assertNotEqual(json.loads(manifest.read_text())["build_version"], old["build_version"])

        def test_ops_only_dockerfile_change_advances_release(self):
            self.assertEqual(self.synchronize().returncode, 0)
            manifest = self.remote / "deployment-manifest.json"
            old = json.loads(manifest.read_text())["build_version"]
            (self.local / "deploy/validation/Dockerfile.frontend").write_text("FROM scratch\n")
            self.assertEqual(self.synchronize(True).returncode, 0)
            self.assertNotEqual(json.loads(manifest.read_text())["build_version"], old)

        def test_ops_only_removes_only_manifest_owned_old_operations(self):
            self.assertEqual(self.synchronize().returncode, 0)
            (self.remote / "operator-note.txt").write_text("preserve operator work\n")
            (self.local / "deploy/validation/task.py").unlink()
            self.tracked.remove("deploy/validation/task.py")
            self.assertEqual(self.synchronize(True).returncode, 0)
            self.assertFalse((self.remote / "deploy/validation/task.py").exists())
            self.assertTrue((self.remote / "backend/main.go").is_file())
            self.assertTrue((self.remote / "operator-note.txt").is_file())

        def test_initial_ops_only_is_rejected(self):
            self.assertNotEqual(self.synchronize(True).returncode, 0)
            self.assertEqual(list(self.remote.iterdir()), [])

        def test_private_files_and_paths_are_excluded(self):
            for name in ("deploy/portainer/admin-password", "deploy/portainer/private.env", "deploy/validation/.env",
                         "deploy/portainer/.env.production", "backend/sessions/private.db", "../outside.py",
                         "deploy/migration/old-production.sql", "deploy/migration/clarin.dump",
                         "deploy/migration/inventory.json", "deploy/migration/dump.rdb"):
                self.assertFalse(allowed(name))
            self.assertTrue(allowed("deploy/portainer/browser-smoke.mjs"))
            for name in MIGRATION_QUERIES:
                self.assertTrue(allowed(name))

        def test_embedded_sql_survives_source_sync(self):
            name = "backend/pkg/database/private_line_history.sql"
            embedded = self.local / name
            embedded.parent.mkdir(parents=True, exist_ok=True)
            embedded.write_text("SELECT 'synthetic migration';\n")
            self.tracked.append(name)
            unrelated = "backend/pkg/database/private-backup.sql"
            (self.local / unrelated).write_text("SELECT 'private backup';\n")
            self.tracked.append(unrelated)
            self.assertEqual(self.synchronize().returncode, 0)
            self.assertEqual((self.remote / name).read_bytes(), embedded.read_bytes())
            self.assertFalse((self.remote / unrelated).exists())

        def test_lf_index_restores_checkout_crlf_and_keeps_local_edits(self):
            metadata = {"frontend/evidence.json": ("i/lf", ())}
            content = b'{\r\n  "edited_locally": true\r\n}\r\n'
            self.assertEqual(canonical_source_bytes("frontend/evidence.json", content, metadata),
                             b'{\n  "edited_locally": true\n}\n')
            already_lf = b'{"edited_locally": true}\n'
            self.assertEqual(canonical_source_bytes("frontend/evidence.json", already_lf, metadata), already_lf)

        def test_binary_explicit_minus_text_and_intentional_crlf_are_preserved(self):
            binary = b'\x00\xff\r\n\x80binary\r\n'
            for kind, attributes in (("i/-text", ()), ("i/lf", ("-text",)), ("i/crlf", ()), ("i/mixed", ())):
                self.assertEqual(canonical_source_bytes("frontend/asset.bin", binary,
                                                       {"frontend/asset.bin": (kind, attributes)}), binary)
            crlf = b'intentionally committed\r\n'
            self.assertEqual(canonical_source_bytes("frontend/legal.txt", crlf,
                                                   {"frontend/legal.txt": ("i/crlf", ())}), crlf)

        def test_eol_parser_honors_attributes_and_filename_spaces(self):
            raw = b'i/lf    w/crlf  attr/-text\tfrontend/a file.txt\0i/-text w/-text attr/\tfrontend/font.woff2\0'
            parsed = tracked_eol_metadata(raw)
            self.assertEqual(parsed["frontend/a file.txt"], ("i/lf", ("-text",)))
            self.assertEqual(parsed["frontend/font.woff2"][0], "i/-text")

        def test_untracked_operational_shell_is_normalized_without_decoding(self):
            self.assertEqual(canonical_source_bytes("deploy/portainer/task.sh", b'echo local_edit\r\n', {}),
                             b'echo local_edit\n')

        def test_full_sync_restores_canonical_evidence_bytes(self):
            evidence = self.local / "frontend/evidence.json"
            evidence.write_bytes(b'{\r\n  "local_edit": true\r\n}\r\n')
            self.tracked.append("frontend/evidence.json")
            self.assertEqual(self.synchronize().returncode, 0)
            self.assertEqual((self.remote / "frontend/evidence.json").read_bytes(), b'{\n  "local_edit": true\n}\n')
            self.assertEqual(evidence.read_bytes(), b'{\r\n  "local_edit": true\r\n}\r\n')

    suite = unittest.defaultTestLoader.loadTestsFromTestCase(SynchronizationTests)
    return 0 if unittest.TextTestRunner(verbosity=2).run(suite).wasSuccessful() else 1


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--host", default="vps_kvm2", choices=["vps_kvm2"])
    parser.add_argument("--guard-state-dir")
    parser.add_argument("--guard-script", default=BASE + "/ops/cpu_guard.py")
    commands = parser.add_subparsers(dest="command", required=True)
    check = commands.add_parser("check-build-inputs")
    check.add_argument("root", type=pathlib.Path)
    check.add_argument("recipes", type=pathlib.Path)
    check.add_argument("service", choices=["backend", "frontend", "codex-bridge", "offline-signer"])
    check.add_argument("--bundle", type=pathlib.Path)
    check.add_argument("--wrapper", type=pathlib.Path)
    sync = commands.add_parser("sync")
    sync.add_argument("--ops-only", action="store_true",
                      help="Update deployment scripts only after verifying the existing application source")
    commands.add_parser("status")
    commands.add_parser("selftest")
    build = commands.add_parser("build")
    build.add_argument("--only", choices=["backend", "frontend", "codex-bridge", "offline-signer"])
    args = parser.parse_args()
    if args.command == "check-build-inputs":
        check_build_inputs(args)
        return
    if args.command == "selftest":
        if os.name != "posix":
            parser.error("Run synchronization tests only on the Linux VPS")
        raise SystemExit(selftest())
    if not args.guard_state_dir:
        parser.error("--guard-state-dir is required for server operations")
    if not args.guard_state_dir.startswith(("/run/clarin-validation", BASE + "/logs/cpu-")):
        parser.error("Use the dedicated monitor state directory under /run/clarin-validation or /root/deploy/clarin/logs/cpu-")
    if args.command == "status":
        ssh(args, ["python3", args.guard_script, "--state-dir", args.guard_state_dir, "status"])
    elif args.command == "sync":
        ssh(args, ["python3", args.guard_script, "--state-dir", args.guard_state_dir, "status"])
        ssh(args, ["mkdir", "-p", SOURCE])
        with tempfile.TemporaryDirectory(prefix="clarin-source-") as temporary:
            target = pathlib.Path(temporary) / "source.tar"
            checksum, count = archive_source(target, args.ops_only)
            remote_archive = BASE + "/source-" + checksum[:16] + ".tar"
            # Limit encryption/I/O load while the monitor remains active remotely.
            subprocess.run(["scp", *SSH_OPTIONS, "-l", "16384", str(target), args.host + ":" + remote_archive], check=True)
            ssh(args, guard_command(args, ["python3", "-c", EXTRACT_SCRIPT, remote_archive, SOURCE, checksum]))
            print(f"Transferred {count} source files; archive_sha256={checksum}")
    elif args.command == "build":
        command = ["env", "CLARIN_GUARD_STATE_DIR=" + args.guard_state_dir, "CLARIN_GUARD_SCRIPT=" + args.guard_script, "bash", SOURCE + "/deploy/validation/build.sh"]
        if args.only:
            command.extend(["--only", args.only])
        ssh(args, guard_command(args, command))


if __name__ == "__main__":
    main()
