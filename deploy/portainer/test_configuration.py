#!/usr/bin/env python3
"""Run on the new VPS only; tests use temporary, synthetic configuration."""
from __future__ import annotations

import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile
import unittest


HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("portainer_config", HERE / "generate_config.py")
config = importlib.util.module_from_spec(spec)
spec.loader.exec_module(config)


def parsed_env(path):
    return dict(line.split("=", 1) for line in path.read_text().splitlines()
                if line and not line.startswith("#"))


def master_values():
    # Synthetic values only; assertions never render credential dictionaries.
    return {"POSTGRES_USER": "clarin", "POSTGRES_DB": "clarin",
            "POSTGRES_PASSWORD": "unit-postgres-credential", "REDIS_PASSWORD": "unit-redis-credential",
            "MINIO_ROOT_USER": "unit_minio", "MINIO_ROOT_PASSWORD": "unit-minio-credential",
            "JWT_SECRET": "unit-jwt-credential", "ADMIN_USER": "unit_admin",
            "TURNSTILE_SITE_KEY": "synthetic-public-widget", "TURNSTILE_SECRET_KEY": "synthetic-private-widget",
            "ADMIN_PASSWORD": "unit-admin-credential", "ADMIN_EMAIL": "admin@example.invalid",
            "UTILITIES_VAULT_ACTIVE_KEY_ID": "unit-v1",
            "UTILITIES_VAULT_MASTER_KEYS": '{"unit-v1":"dGVzdC12YWx1ZQ=="}',
            "PUBLIC_URL": config.MASTER_INSTANCE_URL}


class TemplateTests(unittest.TestCase):
    def test_backend_builder_limits_huge_pages_without_changing_runtime(self):
        dockerfile = (HERE.parent / "validation/Dockerfile.backend").read_text()
        builder, runtime = dockerfile.rsplit("\nFROM ", 1)
        self.assertIn("GODEBUG=disablethp=1", builder)
        self.assertNotIn("GODEBUG", runtime)

    def test_resolution_preserves_json_and_applies_defaults(self):
        value = '{"id":"single\'double\\\"$\\\\"}'
        self.assertTrue(config.resolve_template("${VALUE:?required}", {"VALUE": value}) == value)
        opaque = "unit-${literal-dollar-expression}"
        self.assertTrue(config.resolve_template("${VALUE:?required}", {"VALUE": opaque}) == opaque)
        self.assertEqual(config.resolve_template("${VALUE:-fallback}", {}), "fallback")
        self.assertEqual(config.resolve_template("${VALUE:-fallback}", {"VALUE": ""}), "fallback")
        self.assertEqual(config.resolve_template("literal-${MISSING}", {}), "literal-")

    def test_required_and_unsafe_values_are_rejected(self):
        for values in ({}, {"VALUE": ""}):
            with self.assertRaises(ValueError):
                config.resolve_template("${VALUE:?required}", values)
        for value in ("${VALUE:+unsupported}", "literal\nnewline", "literal\0null"):
            with self.assertRaises(ValueError):
                config.resolve_template(value, {})

    def test_application_uses_private_env_and_isolated_file_egress(self):
        app = json.loads((HERE / "compose.json").read_text())
        self.assertEqual(set(app["services"]), config.SERVICES | {"mcp-file-egress"})
        self.assertEqual(app["services"]["backend"]["image"], app["services"]["task-preview-worker"]["image"])
        for name, service in app["services"].items():
            self.assertNotIn("build", service)
            self.assertNotIn("ports", service)
            if name == "backend":
                self.assertEqual(service["environment"]["MCP_FILE_EGRESS_SOCKET"], "/run/clarin-mcp-fetch/worker.sock")
                self.assertFalse(set(service["environment"]) - {"MCP_FILE_EGRESS_SOCKET", "MCP_OPENAI_FILE_ORIGINS"})
            else:
                self.assertNotIn("environment", service)
            if name == "mcp-file-egress":
                self.assertNotIn("env_file", service)
            else:
                self.assertEqual(service["env_file"], [{"path": "/etc/clarin/validation/" + name + ".env", "format": "raw"}])
            self.assertTrue(set(service.get("depends_on", {})).issubset(app["services"]))
        self.assertTrue(all(volume["name"].startswith("clarin_validation_") for volume in app["volumes"].values()))
        labels = "\n".join(label for service in app["services"].values() for label in service.get("labels", []))
        self.assertIn("clarin-proxy", labels)
        self.assertNotIn("dokploy-network", labels)
        self.assertIn("2097152", labels)
        self.assertIn("16384", labels)

    def test_file_egress_has_only_a_unix_socket_and_its_own_network(self):
        for manifest in (HERE / "compose.json", HERE.parent / "validation" / "compose.json"):
            with self.subTest(manifest=manifest):
                app = json.loads(manifest.read_text())
                backend, worker = (app["services"][name] for name in ("backend", "mcp-file-egress"))
                self.assertEqual(worker["image"], backend["image"])
                self.assertEqual(worker["command"], ["/app/clarin", "mcp-file-egress"])
                self.assertEqual(worker["healthcheck"]["test"], ["CMD", "/app/clarin", "mcp-file-egress-health"])
                self.assertEqual(worker["user"], "65532:65532")
                self.assertTrue(worker["read_only"])
                self.assertEqual(worker["cap_drop"], ["ALL"])
                self.assertIn("no-new-privileges:true", worker["security_opt"])
                self.assertEqual(worker["networks"], ["mcp-file-egress"])
                self.assertFalse(app["networks"]["mcp-file-egress"].get("internal"))
                self.assertEqual(worker["volumes"], ["mcp_file_socket:/run/clarin-mcp-fetch"])
                self.assertIn("uid=65532", app["volumes"]["mcp_file_socket"]["driver_opts"]["o"])
                self.assertIn("mcp_file_socket:/run/clarin-mcp-fetch:ro", backend["volumes"])
                self.assertIn("mcp-file-egress", backend["depends_on"])
                self.assertFalse(set(worker) & {"environment","env_file","ports","secrets","privileged","cap_add","network_mode"})
                self.assertTrue(0 < worker["cpus"] <= 1 and 0 < worker["pids_limit"] <= 128 and worker["mem_limit"])

    def test_portainer_uses_own_volume_and_private_admin_entrypoint(self):
        infra = json.loads((HERE / "infra.compose.json").read_text())
        self.assertEqual(set(infra["services"]), {"portainer", "traefik"})
        portainer = infra["services"]["portainer"]
        self.assertNotIn("ports", portainer)
        self.assertIn("--admin-password-file", portainer["command"])
        self.assertIn("--http-enabled", portainer["command"])
        self.assertIn("https://dokploy.naperu.cloud", portainer["command"])
        self.assertIn("/etc/clarin/validation:/etc/clarin/validation:ro", portainer["volumes"])
        self.assertEqual(infra["volumes"]["portainer_data"]["name"], "clarin_portainer_data")
        self.assertEqual(set(infra["services"]["traefik"]["ports"]), {"80:80", "443:443", "443:443/udp"})

    def test_routes_use_canonical_host_and_preview_redirect_keeps_path_and_query(self):
        app = json.loads((HERE / "compose.json").read_text())["services"]
        host = "clarin.naperu.cloud"
        preview = "clarin-preview-179-236-90-70.sslip.io"
        backend_rules = [label for label in app["backend"]["labels"] if ".rule=" in label]
        self.assertTrue(backend_rules and all("Host(`" + host + "`)" in label for label in backend_rules))
        labels = dict(label.split("=", 1) for label in app["frontend"]["labels"])
        routers = "traefik.http.routers.clarin-validation-"
        self.assertEqual(labels[routers + "frontend-app.rule"], "Host(`" + host + "`)")
        for alias in ("preview", "preview-http"):
            self.assertEqual(labels[routers + alias + ".rule"], "Host(`" + preview + "`)")
            self.assertEqual(labels[routers + alias + ".middlewares"], "clarin-validation-canonical")
        redirect = "traefik.http.middlewares.clarin-validation-canonical.redirectregex."
        pattern = labels[redirect + "regex"]
        replacement = labels[redirect + "replacement"]
        self.assertEqual(replacement, "https://" + host + "$${1}")
        for scheme in ("http", "https"):
            match = re.fullmatch(pattern, scheme + "://" + preview + "/dashboard/chats?filter=unread")
            self.assertIsNotNone(match)
            self.assertEqual(match.group(1), "/dashboard/chats?filter=unread")


@unittest.skipUnless(os.name == "posix" and os.geteuid() == 0, "Run integration checks as root on the new VPS")
class PrivateConfigurationTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="clarin-portainer-config-test-")
        self.root = Path(self.temporary.name)
        self.master = self.root / "master"
        self.services = self.root / "services"
        self.portainer = self.root / "portainer"
        self.master.mkdir(mode=0o700)
        self.values = master_values()
        self.env = self.master / "validation.env"
        self.env.write_text("".join(key + "=" + value + "\n" for key, value in self.values.items()))
        self.env.chmod(0o600)

    def tearDown(self):
        self.temporary.cleanup()

    def invoke(self, service_directory=None):
        return subprocess.run([sys.executable, str(HERE / "generate_config.py"),
                               "--master-directory", str(self.master),
                               "--service-directory", str(service_directory or self.services),
                               "--portainer-directory", str(self.portainer)],
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)

    def test_master_and_bootstrap_credentials_are_idempotent_and_private(self):
        original = hashlib.sha256(self.env.read_bytes()).hexdigest()
        first = self.invoke()
        self.assertTrue(first.returncode == 0, "Initial private generation failed")
        files = [self.env, self.master / "portainer-access.txt", self.portainer / "admin-password"]
        files += sorted(self.services.glob("*.env"))
        before = {str(path): hashlib.sha256(path.read_bytes()).hexdigest() for path in files}
        second = self.invoke()
        self.assertTrue(second.returncode == 0, "Repeated private generation failed")
        self.assertTrue(original == hashlib.sha256(self.env.read_bytes()).hexdigest(), "Master contents changed")
        self.assertTrue(before == {str(path): hashlib.sha256(path.read_bytes()).hexdigest() for path in files}, "Credentials changed")
        self.assertTrue(all(stat.S_IMODE(path.stat().st_mode) == 0o600 for path in files), "A private file is accessible to other users")
        self.assertTrue(all(stat.S_IMODE(path.stat().st_mode) == 0o700 for path in (self.master, self.services, self.portainer)), "A private directory is accessible to other users")
        output = first.stdout + first.stderr + second.stdout + second.stderr
        secrets = [self.values[key] for key in ("POSTGRES_PASSWORD", "REDIS_PASSWORD", "MINIO_ROOT_PASSWORD", "JWT_SECRET", "ADMIN_PASSWORD", "TURNSTILE_SECRET_KEY")]
        secrets.append((self.portainer / "admin-password").read_text())
        self.assertTrue(all(secret not in output for secret in secrets), "A credential was printed")

    def test_internal_endpoints_and_per_service_secret_boundaries(self):
        result = self.invoke()
        self.assertTrue(result.returncode == 0, "Private generation failed")
        values = {name: parsed_env(self.services / (name + ".env")) for name in config.SERVICES}
        backend, worker = values["backend"], values["task-preview-worker"]
        self.assertTrue(backend["DATABASE_URL"] == worker["DATABASE_URL"] and "@postgres:5432/" in backend["DATABASE_URL"], "Database endpoint mismatch")
        self.assertTrue("@redis:6379/0" in backend["REDIS_URL"], "Redis endpoint mismatch")
        self.assertTrue(backend["MINIO_ENDPOINT"] == "minio:9000", "MinIO endpoint mismatch")
        self.assertTrue(backend["JWT_SECRET"] == self.values["JWT_SECRET"], "JWT mismatch")
        self.assertTrue(backend["ENV"] == worker["ENV"] == "production", "Production hardening changed")
        self.assertTrue(all(backend[key] == worker[key] for key in ("ADMIN_USER", "ADMIN_PASSWORD", "ADMIN_EMAIL", "PUBLIC_URL")), "Worker bootstrap identity differs from backend")
        self.assertEqual(backend["PUBLIC_URL"], "https://clarin.naperu.cloud")
        self.assertEqual(backend["CORS_ORIGINS"], backend["PUBLIC_URL"])
        self.assertEqual(values["frontend"]["NEXT_PUBLIC_API_URL"], backend["PUBLIC_URL"])
        self.assertTrue(all(backend[key] == self.values[key] for key in ("ADMIN_USER", "ADMIN_PASSWORD", "ADMIN_EMAIL")), "Bootstrap identity differs from master")
        self.assertEqual(backend["LOGIN_TURNSTILE_REQUIRED"], "true")
        for key in ("TURNSTILE_SITE_KEY", "TURNSTILE_SECRET_KEY"):
            self.assertTrue(backend[key] == self.values[key], "Backend needs both login verification keys")
            self.assertTrue(all(key not in values[name] for name in config.SERVICES if name != "backend"),
                            "Login verification key crossed its service boundary")
        self.assertTrue(backend["UTILITIES_VAULT_MASTER_KEYS"] == self.values["UTILITIES_VAULT_MASTER_KEYS"], "Vault JSON changed")
        self.assertTrue(all(backend.get(key) == "false" for key in ("EROS_ENABLED", "WHATSAPP_STATUS_ENABLED", "WHATSAPP_STATUS_SYNC_ENABLED")), "A disabled feature is enabled")
        self.assertTrue(all(not value for key, value in backend.items() if key in ("GOOGLE_CLIENT_SECRET", "GEMINI_API_KEY", "GROQ_API_KEY", "KOMMO_ACCESS_TOKEN", "WHATSAPP_CLOUD_APP_SECRET")), "External provider configured")
        self.assertTrue(all("POSTGRES_PASSWORD" not in values[name] for name in config.SERVICES if name != "postgres"), "Database password crossed its service boundary")
        self.assertTrue(all("ADMIN_PASSWORD" not in values[name] for name in ("postgres", "redis", "minio", "frontend")), "Admin credential crossed its service boundary")
        self.assertFalse((self.services / "offline-signer.env").exists())
        self.assertFalse((self.services / "codex-bridge.env").exists())

    def test_incomplete_turnstile_leaves_running_configuration_intact(self):
        self.assertEqual(self.invoke().returncode, 0)
        before = {p.name: p.read_bytes() for p in self.services.glob("*.env")}
        for key in ("TURNSTILE_SITE_KEY", "TURNSTILE_SECRET_KEY"):
            for missing in (None, "", " "):
                values = self.values.copy()
                if missing is None:
                    del values[key]
                else:
                    values[key] = missing
                self.env.write_text("".join(k + "=" + v + "\n" for k, v in values.items()))
                self.assertNotEqual(self.invoke().returncode, 0)
                self.assertTrue(before == {p.name: p.read_bytes() for p in self.services.glob("*.env")})

    def test_symlink_destination_is_rejected_without_writing(self):
        target = self.root / "unrelated"
        target.mkdir()
        linked = self.root / "linked"
        linked.symlink_to(target, target_is_directory=True)
        result = self.invoke(linked)
        self.assertTrue(result.returncode != 0, "Symlink destination was accepted")
        self.assertTrue(not list(target.iterdir()), "Symlink target was modified")


if __name__ == "__main__":
    unittest.main(verbosity=2)
