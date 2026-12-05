#!/usr/bin/env python3
"""Credential/configuration checks; execute only on the new VPS.

Assertions involving generated secrets use booleans and generic messages, so a
failed test never includes either secret value in unittest's diagnostic output.
"""

import base64
import hashlib
import hmac
import importlib.util
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest
from urllib.parse import urlsplit


FOLDER = Path(__file__).resolve().parent
REPOSITORY = FOLDER.parents[1]
GENERATOR = FOLDER / "generate_env.py"
TEMPLATE = FOLDER / "environment.template.json"
SPEC = importlib.util.spec_from_file_location("clarin_validation_configuration", GENERATOR)
CONFIGURATION = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CONFIGURATION)


def read_env(path):
    return {
        key: value
        for line in path.read_text(encoding="utf-8").splitlines()
        if line and not line.startswith("#")
        for key, separator, value in [line.partition("=")]
        if separator
    }


def digest(path):
    return hashlib.sha256(path.read_bytes()).digest()


class TemplateResolutionTests(unittest.TestCase):
    def test_defaults_apply_to_missing_or_empty_values(self):
        for values in ({}, {"SETTING": ""}):
            with self.subTest(empty=bool(values)):
                self.assertEqual(CONFIGURATION.resolve_template("${SETTING:-fallback}", values), "fallback")
        self.assertEqual(CONFIGURATION.resolve_template("${SETTING:-fallback}", {"SETTING": "explicit"}), "explicit")

    def test_required_values_fail_closed_when_missing_or_empty(self):
        for values in ({}, {"SETTING": ""}):
            with self.subTest(empty=bool(values)):
                with self.assertRaisesRegex(ValueError, "Required configuration variable is missing: SETTING"):
                    CONFIGURATION.resolve_template("${SETTING:?required}", values)

    def test_json_quotes_dollars_and_backslashes_are_preserved(self):
        synthetic = json.dumps({"test-key": "synthetic/$literal+base64==", "quote": "a'b\\c"})
        actual = CONFIGURATION.resolve_template("${KEYRING}", {"KEYRING": synthetic})
        self.assertTrue(hmac.compare_digest(actual, synthetic), "Template resolution changed a literal value")
        self.assertEqual(CONFIGURATION.resolve_template("${ABSENT}", {}), "")

    def test_malformed_placeholders_and_multiline_values_are_rejected(self):
        for value in ("${SETTING-bad}", "line1\nline2", "line1\rline2", "nul\0value"):
            with self.subTest(case=value.replace("\n", "newline").replace("\r", "return").replace("\0", "nul")):
                with self.assertRaises(ValueError):
                    CONFIGURATION.resolve_template(value, {})

    def test_compose_references_private_raw_files_without_inline_credentials(self):
        compose = json.loads((FOLDER / "compose.json").read_text(encoding="utf-8"))
        template = json.loads(TEMPLATE.read_text(encoding="utf-8"))
        self.assertEqual(set(compose["services"]), set(template) | {"mcp-file-egress"})
        for name, service in compose["services"].items():
            with self.subTest(service=name):
                if name == "backend":
                    self.assertEqual(service["environment"], {"MCP_FILE_EGRESS_SOCKET": "/run/clarin-mcp-fetch/worker.sock"})
                else:
                    self.assertNotIn("environment", service)
                self.assertFalse("ports" in service, "A validation service publishes a host port")
                if name == "mcp-file-egress":
                    self.assertNotIn("env_file", service)
                    continue
                self.assertEqual(service["env_file"], [{
                    "path": "/etc/dokploy/clarin-validation-config/" + name + ".env", "format": "raw",
                }])
        self.assertTrue(all(volume["name"].startswith("clarin_validation_")
                            for volume in compose["volumes"].values()), "Validation storage overlaps a different stack")


@unittest.skipUnless(os.name == "posix" and os.geteuid() == 0, "Requires root on the new Linux VPS")
class PrivateGenerationTests(unittest.TestCase):
    def run_generator(self, master, services):
        return subprocess.run(
            [sys.executable, str(GENERATOR), "--directory", str(master),
             "--service-directory", str(services), "--template", str(TEMPLATE)],
            capture_output=True, text=True, timeout=30, check=False,
        )

    def assert_success(self, result):
        self.assertTrue(result.returncode == 0, "Credential generator failed; output intentionally withheld")

    def assert_private_modes(self, master, services):
        for directory in (master, services):
            self.assertEqual(stat.S_IMODE(directory.stat().st_mode), 0o700)
        files = [master / "validation.env", master / "access.txt", *services.glob("*.env")]
        for path in files:
            with self.subTest(private_file=path.name):
                self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o600)

    def test_idempotence_permissions_internal_endpoints_and_secret_boundaries(self):
        with tempfile.TemporaryDirectory(prefix="clarin-config-check-", dir="/tmp") as temporary:
            task = Path(temporary)
            master = task / "master"
            services = task / "services"
            self.assert_success(first := self.run_generator(master, services))
            values = read_env(master / "validation.env")
            original = {name: digest(master / name) for name in ("validation.env", "access.txt")}
            original_services = {path.name: digest(path) for path in services.glob("*.env")}
            self.assertEqual(len(original_services), 8)
            self.assert_private_modes(master, services)

            # The next run must repair accidental broad modes without rotating credentials.
            os.chmod(master / "validation.env", 0o644)
            os.chmod(master / "access.txt", 0o644)
            self.assert_success(second := self.run_generator(master, services))
            self.assert_private_modes(master, services)
            self.assertTrue(all(hmac.compare_digest(expected, digest(master / name))
                                for name, expected in original.items()), "Master credentials or access instructions changed")
            self.assertTrue(all(hmac.compare_digest(expected, digest(services / name))
                                for name, expected in original_services.items()), "Derived environments changed on an identical run")

            runtime = {path.stem: read_env(path) for path in services.glob("*.env")}
            backend = runtime["backend"]
            worker = runtime["task-preview-worker"]
            database = urlsplit(backend["DATABASE_URL"])
            redis = urlsplit(backend["REDIS_URL"])
            self.assertEqual(database.hostname, "postgres")
            self.assertEqual(database.port, 5432)
            self.assertEqual(redis.hostname, "redis")
            self.assertEqual(redis.port, 6379)
            self.assertEqual(backend["MINIO_ENDPOINT"], "minio:9000")
            self.assertEqual(backend["EROS_CODEX_BRIDGE_URL"], "http://codex-bridge:8787")
            self.assertEqual(backend["EROS_MCP_BASE_URL"], "http://backend:8081/mcp")
            self.assertTrue(hmac.compare_digest(database.password, values["POSTGRES_PASSWORD"]), "Database credential mismatch")
            self.assertTrue(hmac.compare_digest(redis.password, values["REDIS_PASSWORD"]), "Redis credential mismatch")
            for key in ("JWT_SECRET", "ADMIN_PASSWORD", "UTILITIES_VAULT_MASTER_KEYS"):
                self.assertTrue(hmac.compare_digest(backend[key], values[key]), "Backend credential mismatch")
            self.assertTrue(hmac.compare_digest(worker["JWT_SECRET"], backend["JWT_SECRET"]), "Worker JWT mismatch")
            self.assertTrue(hmac.compare_digest(worker["DATABASE_URL"], backend["DATABASE_URL"]), "Worker database mismatch")
            self.assertTrue(hmac.compare_digest(runtime["codex-bridge"]["EROS_CODEX_BRIDGE_TOKEN"],
                                               backend["EROS_CODEX_BRIDGE_TOKEN"]), "Internal bridge credential mismatch")
            self.assertTrue(len(values["JWT_SECRET"]) >= 48, "JWT secret is too short")
            self.assertTrue(len(values["POSTGRES_PASSWORD"]) >= 32, "Database password is too short")
            self.assertTrue(len(values["ADMIN_PASSWORD"]) >= 24, "Administrator password is too short")
            keyring = json.loads(backend["UTILITIES_VAULT_MASTER_KEYS"])
            self.assertEqual(len(base64.b64decode(keyring[values["UTILITIES_VAULT_ACTIVE_KEY_ID"]], validate=True)), 32)

            providers = ("GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET", "GOOGLE_REDIRECT_URI", "GEMINI_API_KEY",
                         "GROQ_API_KEY", "EROS_MCP_ACCESS_TOKEN", "WHATSAPP_CLOUD_APP_ID", "WHATSAPP_CLOUD_APP_SECRET",
                         "WHATSAPP_CLOUD_VERIFY_TOKEN", "KOMMO_ACCESS_TOKEN", "KOMMO_CLIENT_SECRET", "MEDIA_SOCKS5_PROXY")
            self.assertTrue(all(backend.get(key) == "" for key in providers), "An external provider is configured")
            self.assertTrue(all(backend[key] == "false" for key in (
                "EROS_ENABLED", "KOMMO_OUTBOX_ENABLED", "WHATSAPP_STATUS_ENABLED", "WHATSAPP_STATUS_SYNC_ENABLED",
                "OFFLINE_V3_ENABLED", "OFFLINE_V4_ENABLED", "OFFLINE_V5_ENABLED")), "A deferred integration is enabled")
            self.assertTrue("JWT_SECRET" not in runtime["postgres"], "A service received an unnecessary credential")
            self.assertTrue("POSTGRES_PASSWORD" not in runtime["frontend"], "A service received an unnecessary credential")
            self.assertTrue("ADMIN_PASSWORD" not in runtime["redis"], "A service received an unnecessary credential")
            self.assertTrue("EROS_CODEX_BRIDGE_TOKEN" not in runtime["minio"], "A service received an unnecessary credential")

            output = first.stdout + first.stderr + second.stdout + second.stderr
            sensitive = ("POSTGRES_PASSWORD", "REDIS_PASSWORD", "MINIO_ROOT_PASSWORD", "JWT_SECRET",
                         "ADMIN_PASSWORD", "EROS_CODEX_BRIDGE_TOKEN", "UTILITIES_VAULT_MASTER_KEYS")
            self.assertTrue(all(values[key] not in output for key in sensitive), "A generated credential appeared in process output")
            public_files = (GENERATOR, TEMPLATE, FOLDER / "compose.json", FOLDER / "README.md")
            self.assertTrue(all(values[key] not in path.read_text(encoding="utf-8")
                                for path in public_files for key in sensitive), "Generated credentials entered a public source artifact")
            self.assertFalse(any(FOLDER.glob("*.env")), "A generated environment file entered the deployment source folder")
            for source in (REPOSITORY, REPOSITORY / "backend", REPOSITORY / "frontend"):
                self.assertFalse((source / ".env").exists(), "A private environment file entered an application source folder")

    def test_symlinked_private_directory_is_rejected_without_writing(self):
        with tempfile.TemporaryDirectory(prefix="clarin-config-check-", dir="/tmp") as temporary:
            task = Path(temporary)
            target = task / "target"
            target.mkdir()
            link = task / "master-link"
            link.symlink_to(target, target_is_directory=True)
            result = self.run_generator(link, task / "services")
            self.assertTrue(result.returncode != 0, "Generator accepted a symlinked private directory")
            self.assertFalse(any(target.iterdir()), "Generator wrote through a symlink")


if __name__ == "__main__":
    unittest.main(verbosity=2)
