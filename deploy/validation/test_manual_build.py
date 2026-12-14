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

    def test_recipes_limit_parallelism_only_for_explicit_requests(self):
        backend = (HERE / "Dockerfile.backend").read_text()
        self.assertIn("GODEBUG=disablethp=1", backend)
        self.assertIn('if [ "$CLARIN_PRODUCTION" != 1 ]; then CGO_ENABLED=1 go test ./...', backend)
        for recipe, cap in ((backend, "GOMAXPROCS=1"), ((HERE / "Dockerfile.frontend").read_text(), "UV_THREADPOOL_SIZE=1")):
            self.assertIn("ARG CLARIN_LIMIT_CPU=0", recipe)
            self.assertIn(cap, recipe)
            for line in recipe.splitlines():
                if cap in line:
                    self.assertIn('if [ "$CLARIN_LIMIT_CPU" = 1 ]; then export ', line)
        self.assertNotIn("max-parallelism", (HERE / "buildkitd.toml").read_text())


@unittest.skipUnless(sys.platform.startswith("linux"), "The release worker uses Linux Bash")
class BuildModes(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.state = self.root / "cpu-manual-attempt"
        self.state.mkdir()
        self.env = dict(PATH=os.defpath, CLARIN_RELEASE_ROOT=str(self.root),
                        CLARIN_RELEASE_JOB="attempt", CLARIN_PRODUCTION_MONITOR="1",
                        CLARIN_GUARD_STATE_DIR=str(self.state))
        (self.root / "memory.high").write_text("4294967296\n")
        (self.root / "cpu.max").write_text("max 100000\n")
        (self.root / "release_guard.py").write_text(
            "def production_admit(state):\n"
            "    if not (state / 'active').exists(): raise SystemExit(42)\n"
            "    with (state / 'calls').open('a') as stream: stream.write('admit\\n')\n")
        (self.state / "active").touch()

    def shell(self, source, *args, **overrides):
        # Exercise only the selected fragments, with fake cgroups and a Bash double for Docker.
        prefix = BUILD.split("ONLY=all", 1)[0]
        guard = BUILD[BUILD.index("guard() {"):BUILD.index("\n}\nguard\n") + 3]
        script = (prefix + 'HELPER_DIR=$PWD\ndocker() { echo "$@"; }\n' + guard + source)
        script = script.replace("/sys/fs/cgroup/clarinbuild.slice", str(self.root))
        return subprocess.run(["bash", "-c", script, "build.sh", *args], cwd=self.root, env=dict(self.env, **overrides),
                              text=True, capture_output=True, timeout=5)

    def test_requires_matching_job_root_and_monitor(self):
        subprocess.run(["bash", "-n"], input=BUILD, text=True, check=True)
        for invalid in (dict(CLARIN_PRODUCTION_MONITOR=""), dict(CLARIN_RELEASE_JOB=""),
                        dict(CLARIN_RELEASE_ROOT=""), dict(CLARIN_RELEASE_JOB="different")):
            with self.subTest(invalid):
                self.assertEqual(self.shell("echo ok", **invalid).returncode, 2)
        self.assertEqual(self.shell('echo "$PRODUCTION"', CLARIN_PRODUCTION_MONITOR="",
                                    CLARIN_RELEASE_JOB="").stdout, "0\n")
        self.assertEqual(self.shell("echo ok", "--limitar-cpu").returncode, 2)

    def test_production_builder_retains_memory_parent_and_thp_without_qa_cpu_caps(self):
        start = BUILD[BUILD.index("start_builder() {"):BUILD.index("verify_builder() {")]
        labels = BUILD[BUILD.index("  BUILD_LABELS=("):BUILD.index("  WORK_DIR=$(mktemp")]
        source = ('REVISION=rev SOURCE_HASH=sha RECIPE_HASH=recipe ONLY=backend\n' + labels +
                  'echo "${BUILD_LABELS[@]}"\nguard() { :; }\n' + start +
                  'start_builder\necho "$BUILDER_OWNED"\n')
        result = self.shell(source)
        self.assertEqual(result.returncode, 0, result.stderr)
        for expected in ("--memory 4g --memory-swap 4g", "--cgroup-parent clarinbuild.slice",
                         "GODEBUG=disablethp=1", "--build-arg CLARIN_PRODUCTION=1"):
            self.assertIn(expected, result.stdout)
        for absent in ("--cpus", "GOMAXPROCS"):
            self.assertNotIn(absent, result.stdout)
        for release, limit, memory in (("", ".5", "3g"), (str(self.root), ".6", "4g")):
            options = dict(CLARIN_RELEASE_ROOT=release, CLARIN_RELEASE_JOB="", CLARIN_PRODUCTION_MONITOR="")
            qa = self.shell(source, **options)
            self.assertEqual(qa.returncode, 0, qa.stderr)
            self.assertIn(f"--memory {memory} --memory-swap {memory}", qa.stdout)
            self.assertNotIn("--cpus", qa.stdout)
            self.assertNotIn("GOMAXPROCS", qa.stdout)
            self.assertNotIn("CLARIN_PRODUCTION=1", qa.stdout)
            limited = self.shell(source, "--limitar-cpu", **options)
            self.assertEqual(limited.returncode, 0, limited.stderr)
            self.assertIn("--cpus " + limit, limited.stdout)
            self.assertIn("GOMAXPROCS=1", limited.stdout)

    def qa_start(self, *args, **overrides):
        # Run real argument handling and QA initialization under an isolated temp root.
        source = self.root / "qa/manual-source"
        operator = self.root / "ops" / ("manual-" + "a" * 64)
        source.mkdir(parents=True, exist_ok=True)
        operator.mkdir(parents=True, exist_ok=True)
        (source / "deployment-manifest.json").write_text('{"build_version":"qa-test"}')
        (operator / "buildkitd.toml").write_text((HERE / "buildkitd.toml").read_text())
        script = BUILD[:BUILD.index("# A budget reduction")]
        script += 'docker() { echo "$@"; }\n'
        script += BUILD[BUILD.index("start_builder() {"):BUILD.index("verify_builder() {")]
        script += BUILD[BUILD.index("verify_import() {"):BUILD.index("build_image() {")]
        script += ('qa_recipe "$ONLY"\nstart_builder\necho "$BUILDER_OWNED"\necho "${BUILD_LABELS[@]}"\n'
                   'verify_import\nload_archive candidate.tar\nverify_import\n')
        script = script.replace("/root/deploy/clarin", str(self.root))
        script = script.replace("/sys/fs/cgroup/clarinbuild.slice", str(self.root))
        env = dict(PATH=os.defpath, CLARIN_QA_SOURCE_DIR=str(source), CLARIN_QA_RECIPE_ROOT=str(operator))
        env.update(overrides)
        return subprocess.run(["bash", "-c", script, "build.sh", *args], cwd=self.root, env=env,
                              text=True, capture_output=True, timeout=5)

    def test_qa_start_and_load_without_guard_or_inherited_opt_in(self):
        for service in ("backend", "frontend", "offline-signer", "codex-bridge"):
            with self.subTest(service):
                result = self.qa_start("--only", service, CLARIN_COMPILE_BUDGET="invalid", LIMIT_CPU="1")
                self.assertEqual(result.returncode, 0, result.stderr)
                folder = ("ops/manual-" + "a" * 64 if service in ("backend", "frontend")
                          else "qa/manual-source/deploy")
                self.assertIn(str(self.root / folder / ("Dockerfile." + service)), result.stdout)
                self.assertIn("image load --input candidate.tar", result.stdout)
                self.assertNotIn("--cpus", result.stdout)
                self.assertNotIn("CLARIN_LIMIT_CPU=1", result.stdout)
        for invalid in (dict(CLARIN_QA_SOURCE_DIR=str(self.root / "source")),
                        dict(CLARIN_QA_RECIPE_ROOT=str(self.root / "qa/manual-source"))):
            self.assertEqual(self.qa_start("--only", "backend", **invalid).returncode, 2)
        alias = self.root / "ops" / ("manual-" + "b" * 64)
        alias.symlink_to(self.root / "qa/manual-source", target_is_directory=True)
        self.assertEqual(self.qa_start("--only", "backend", CLARIN_QA_RECIPE_ROOT=str(alias)).returncode, 2)

    def test_qa_bundle_requires_operator_validation_and_pinned_carrier(self):
        operator = self.root / "ops" / ("manual-" + "a" * 64)
        operator.mkdir(parents=True)
        checker = operator / "remote.py"
        checker.write_text("import sys\n"
                           "assert sys.argv[1] == 'check-bundle'\n"
                           "assert sys.argv[2].endswith('/buildkit-v0.35.1')\n"
                           "assert sys.argv[3].endswith('/task-thp-exec')\n")
        bundle = str(self.root / "qa-tools/mcp-events-build-9f4a24f/buildkit-v0.35.1")
        opts = dict(CLARIN_BUILDKIT_BUNDLE=bundle, CLARIN_BUILDKIT_IMAGE="sha256:" + "b" * 64)
        result = self.qa_start("--only", "backend", **opts)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("--entrypoint /opt/taskops/task-thp-exec", result.stdout)
        self.assertIn("--oci-worker-binary /opt/buildkit/bin/buildkit-runc", result.stdout)
        self.assertNotIn("--cpus", result.stdout)
        self.assertEqual(self.qa_start("--only", "backend", CLARIN_BUILDKIT_BUNDLE=bundle).returncode, 2)
        checker.write_text("raise SystemExit(45)\n")
        self.assertEqual(self.qa_start("--only", "backend", **opts).returncode, 45)

    def test_cached_volume_never_restarts_an_old_capped_builder(self):
        script = BUILD[BUILD.index("ensure_builder() {"):BUILD.index("verify_builder() {")]
        script += r'''
BUILDKIT_SOCKET_DIR=$PWD/sock
verify_builder() { echo "$BUILDER_OWNED"; }
docker() {
  case "$1 $2" in
    'image inspect'|'container inspect'|'volume inspect') echo true ;;
    'inspect --format')
      case "$3" in
        *CgroupParent*) echo clarinbuild.slice ;;
        *CgroupnsMode*) echo private ;;
        *State.Running*) echo false ;;
        *Labels*) echo true ;;
        *Id*) echo "$BUILDER_OWNED" ;;
        *) exit 90 ;;
      esac ;;
    'ps --quiet') echo "${VOLUME_OWNER:-}" ;;
    'run --detach') echo "$@" ;;
    *) exit 91 ;;
  esac
}
ensure_builder
'''
        qa = dict(CLARIN_RELEASE_ROOT="", CLARIN_RELEASE_JOB="", CLARIN_PRODUCTION_MONITOR="")
        launch = self.shell(script, **qa)
        self.assertEqual(launch.returncode, 0, launch.stderr)
        self.assertIn("--name clarin-validation-buildkit-task", launch.stdout)
        self.assertIn("type=volume,source=clarin_validation_buildkit_state", launch.stdout)
        self.assertNotIn("--cpus", launch.stdout)
        self.assertNotIn("GOMAXPROCS=1", launch.stdout)
        self.assertEqual(self.shell(script, **qa, VOLUME_OWNER="busy").returncode, 1)

    def test_opt_in_requires_task_guard_and_leaves_shared_daemons_alone(self):
        args = ("--limitar-cpu", "--only", "backend")
        self.assertNotEqual(self.qa_start(*args).returncode, 0)
        guard = self.root / "guard.py"
        guard.write_text("import pathlib, sys\n"
                         "with (pathlib.Path(sys.argv[2]) / 'guard_calls').open('a') as log:\n"
                         "    log.write(sys.argv[3] + '\\n')\n")
        result = self.qa_start(*args, CLARIN_GUARD_SCRIPT=str(guard), CLARIN_GUARD_STATE_DIR=str(self.state))
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("--cpus .5", result.stdout)
        self.assertIn("--build-arg CLARIN_LIMIT_CPU=1", result.stdout)
        calls = (self.state / "guard_calls").read_text().splitlines()
        self.assertEqual(calls.count("verify"), 2)
        self.assertEqual(calls.count("run"), 1)

    def test_import_checks_monitor_and_memory_without_budget_or_daemon_changes(self):
        self.assertNotIn("apply-parent", BUILD)
        self.assertNotIn("restore-parent", BUILD)
        source = BUILD[BUILD.index("verify_import() {"):BUILD.index("build_image() {")]
        source += "await_budget() { exit 70; }\n"
        source += "\n".join(line for line in BUILD.splitlines() if "await_budget " in line)
        source += "\nverify_import\nload_archive candidate.tar\nverify_import\n"
        result = self.shell(source)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, "image load --input candidate.tar\n")
        self.assertEqual((self.state / "calls").read_text().splitlines(), ["admit", "admit"])
        (self.state / "active").unlink()
        self.assertEqual(self.shell(source).returncode, 42)
        (self.state / "active").touch()
        (self.root / "memory.high").write_text("max\n")
        self.assertEqual(self.shell(source).returncode, 1)
        (self.root / "memory.high").write_text("4294967296\n")
        (self.root / "cpu.max").write_text("60000 100000\n")
        self.assertEqual(self.shell(source).returncode, 1)


if __name__ == "__main__":
    unittest.main()
