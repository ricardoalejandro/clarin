#!/usr/bin/env python3
"""Verify the new, empty Clarin stack without printing private runtime data.

Run on vps_kvm2: baseline --output <private.json> before deploying, then
verify --baseline <private.json> --report <private.json>. Credentials are read
only in memory. TLS certificate validation is mandatory. No production writes,
database backups, device connections, or integration calls are performed.
"""
from __future__ import annotations

import argparse
import base64
import datetime as dt
import hashlib
import hmac
import http.client
import http.cookiejar
from http.cookies import SimpleCookie
import json
import os
from pathlib import Path
import re
import socket
import ssl
import struct
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request
import uuid

APP_HOST = "clarin.naperu.cloud"
MASTER_INSTANCE_URL = "https://clarin-preview-179-236-90-70.sslip.io"
MEDIA_HOST = "clarin-media-preview-179-236-90-70.sslip.io"
VALIDATION_IP = "179.236.90.70"
LEGACY_IP = "72.61.37.46"
APP_URL = "https://" + APP_HOST
MEDIA_URL = "https://" + MEDIA_HOST
CONTAINERS = tuple("clarin-validation-" + name for name in (
    "postgres", "redis", "minio", "backend", "mcp-file-egress", "task-preview-worker", "frontend"))
MAX_BODY = 4 * 1024 * 1024
WS_MAGIC = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"


def private_json(path: Path, value: dict) -> None:
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    if path.is_symlink():
        raise ValueError("Report path must not be a symlink")
    temporary = path.with_name(path.name + "." + uuid.uuid4().hex + ".tmp")
    descriptor = os.open(temporary, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
    with os.fdopen(descriptor, "w", encoding="utf-8") as stream:
        json.dump(value, stream, indent=2)
        stream.write("\n")
    temporary.replace(path)


def docker(*args: str, stdin: bytes | None = None, timeout: int = 30,
           include_stderr: bool = False) -> bytes:
    result = subprocess.run(["docker", *args], input=stdin, stdout=subprocess.PIPE,
                            stderr=subprocess.PIPE, timeout=timeout, check=False)
    if result.returncode:
        raise RuntimeError("Docker verification command failed")
    return result.stdout + (b"\n" + result.stderr if include_stderr else b"")


def container_states(names: tuple | list) -> list[dict]:
    if not names:
        return []
    template = ('{"name":{{json .Name}},"state":{{json .State.Status}},'
                '"running":{{json .State.Running}},'
                '"health":{{if .State.Health}}{{json .State.Health.Status}}{{else}}null{{end}},'
                '"image":{{json .Image}},"restarts":{{json .RestartCount}},'
                '"started":{{json .State.StartedAt}}}')
    output = docker("inspect", "--format", template, *names).decode()
    return [json.loads(line) for line in output.splitlines() if line.strip()]


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class Client:
    def __init__(self, cookies: bool = False):
        self.jar = http.cookiejar.CookieJar()
        handlers = [urllib.request.ProxyHandler({}), NoRedirect(),
                    urllib.request.HTTPSHandler(context=ssl.create_default_context())]
        if cookies:
            handlers.append(urllib.request.HTTPCookieProcessor(self.jar))
        self.opener = urllib.request.build_opener(*handlers)

    def request(self, url: str, method: str = "GET", body: bytes | None = None,
                headers: dict | None = None) -> tuple[int, object, bytes]:
        request = urllib.request.Request(url, data=body, method=method,
                                         headers={"User-Agent": "Clarin-Deployment-Verification/1", **(headers or {})})
        try:
            response = self.opener.open(request, timeout=30)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            content = response.read(MAX_BODY + 1)
            if len(content) > MAX_BODY:
                raise ValueError("Verification response exceeds size limit")
            return response.status, response.headers, content


def read_env(path: Path) -> dict:
    details = path.stat()
    if path.is_symlink() or not path.is_file() or details.st_uid != os.geteuid() or details.st_mode & 0o077:
        raise ValueError("Credential file must be private and owned by this user")
    result = {}
    for line in path.read_text().splitlines():
        if line and not line.startswith("#"):
            key, separator, value = line.partition("=")
            if not separator or key in result:
                raise ValueError("Invalid credential file structure")
            result[key] = value
    for key in ("ADMIN_USER", "ADMIN_PASSWORD", "MINIO_ROOT_USER", "MINIO_ROOT_PASSWORD"):
        if not result.get(key):
            raise ValueError("Required validation credential is missing")
    if (result.get("PUBLIC_URL", "").rstrip("/") != MASTER_INSTANCE_URL or
            result.get("MINIO_PUBLIC_URL", "").rstrip("/") != MEDIA_URL):
        raise ValueError("Credential file does not belong to the validation instance")
    return result


def cookie_contract(headers) -> bool:
    cookies = SimpleCookie()
    for value in headers.get_all("Set-Cookie", []):
        cookies.load(value)
    for name, same_site, path in (("auth-token", "lax", "/"),
                                  ("refresh-token", "strict", "/api/auth")):
        cookie = cookies.get(name)
        if cookie is None or not cookie.value or not cookie["secure"] or not cookie["httponly"]:
            return False
        if cookie["samesite"].lower() != same_site or cookie["path"] != path:
            return False
    return True


def ws_accept(key: str) -> str:
    return base64.b64encode(hashlib.sha1((key + WS_MAGIC).encode()).digest()).decode()


def websocket(cookie: str | None) -> int:
    key = base64.b64encode(os.urandom(16)).decode()
    headers = ["GET /ws HTTP/1.1", "Host: " + APP_HOST,
               "Connection: Upgrade", "Upgrade: websocket", "Sec-WebSocket-Version: 13",
               "Sec-WebSocket-Key: " + key, "Origin: " + APP_URL]
    if cookie:
        headers.append("Cookie: auth-token=" + cookie)
    context = ssl.create_default_context()
    with socket.create_connection((APP_HOST, 443), timeout=30) as raw:
        with context.wrap_socket(raw, server_hostname=APP_HOST) as connection:
            connection.sendall(("\r\n".join(headers) + "\r\n\r\n").encode())
            data = b""
            while b"\r\n\r\n" not in data:
                chunk = connection.recv(4096)
                if not chunk or len(data) + len(chunk) > 65536:
                    raise ValueError("Incomplete WebSocket handshake")
                data += chunk
            lines = data.split(b"\r\n\r\n", 1)[0].decode("iso-8859-1").split("\r\n")
            status = int(lines[0].split(" ", 2)[1])
            response_headers = {k.lower(): v.strip() for k, _, v in
                                (line.partition(":") for line in lines[1:])}
            if status == 101:
                if response_headers.get("sec-websocket-accept") != ws_accept(key):
                    raise ValueError("WebSocket handshake signature is invalid")
                payload, mask = struct.pack("!H", 1000), os.urandom(4)
                masked = bytes(value ^ mask[index % 4] for index, value in enumerate(payload))
                connection.sendall(b"\x88\x82" + mask + masked)
            return status


def s3_headers(method: str, path: str, payload: bytes, access: str, secret: str,
               now: dt.datetime | None = None) -> dict:
    now = now or dt.datetime.now(dt.timezone.utc)
    timestamp, date = now.strftime("%Y%m%dT%H%M%SZ"), now.strftime("%Y%m%d")
    digest = hashlib.sha256(payload).hexdigest()
    signed = "host;x-amz-content-sha256;x-amz-date"
    canonical_headers = f"host:{MEDIA_HOST}\nx-amz-content-sha256:{digest}\nx-amz-date:{timestamp}\n"
    canonical = "\n".join((method, path, "", canonical_headers, signed, digest))
    scope = date + "/us-east-1/s3/aws4_request"
    to_sign = "\n".join(("AWS4-HMAC-SHA256", timestamp, scope,
                          hashlib.sha256(canonical.encode()).hexdigest()))
    key = ("AWS4" + secret).encode()
    for part in (date, "us-east-1", "s3", "aws4_request"):
        key = hmac.new(key, part.encode(), hashlib.sha256).digest()
    signature = hmac.new(key, to_sign.encode(), hashlib.sha256).hexdigest()
    return {"Host": MEDIA_HOST, "x-amz-content-sha256": digest, "x-amz-date": timestamp,
            "Authorization": f"AWS4-HMAC-SHA256 Credential={access}/{scope}, SignedHeaders={signed}, Signature={signature}"}


def verify_storage(client: Client, env: dict, account: str, ledger: Path) -> dict:
    # Only this new random, account-prefixed object can be removed by the test.
    if ledger.exists() or ledger.is_symlink():
        raise ValueError("Previous synthetic storage ledger requires cleanup before retry")
    account = str(uuid.UUID(account))
    key = account + "/deployment-check/" + uuid.uuid4().hex + ".bin"
    path = urllib.parse.quote("/clarin-media/" + key, safe="/")
    payload = b"clarin-validation-storage-check\n" + os.urandom(16)
    private_json(ledger, {"synthetic_object": key, "created": False})
    attempted, created, removed = False, False, False

    def request(method, data=b""):
        return client.request(MEDIA_URL + path, method, data if method == "PUT" else None,
                              s3_headers(method, path, data, env["MINIO_ROOT_USER"], env["MINIO_ROOT_PASSWORD"]))

    try:
        attempted = True
        status, _, _ = request("PUT", payload)
        if status != 200:
            raise ValueError("Synthetic object upload failed")
        created = True
        private_json(ledger, {"synthetic_object": key, "created": True})
        status, _, content = request("GET")
        if status != 200 or content != payload:
            raise ValueError("Synthetic object round trip failed")
        # HEAD proves that precisely our known synthetic object exists before deletion.
        status, headers, _ = request("HEAD")
        if status != 200 or int(headers.get("Content-Length", "-1")) != len(payload):
            raise ValueError("Synthetic object metadata mismatch")
    finally:
        # Also clean up when an upload succeeded but its response was lost.
        if attempted:
            status, _, _ = request("HEAD")
            if status == 404:
                removed = True
            elif status == 200:
                status, _, _ = request("DELETE")
                removed = status in (200, 204)
                if removed:
                    status, _, _ = request("HEAD")
                    removed = status == 404
        if not attempted or removed:
            ledger.unlink(missing_ok=True)
        if attempted and not removed:
            raise ValueError("Synthetic object cleanup failed; private ledger retained")
    return {"round_trip": True, "removed": removed, "bytes": len(payload)}


def legacy_health() -> int:
    # The canonical name now serves the new VPS. Keep the legacy baseline
    # bound to the previous machine, preserving TLS verification and SNI.
    with socket.create_connection((LEGACY_IP, 443), timeout=30) as raw:
        with ssl.create_default_context().wrap_socket(raw, server_hostname=APP_HOST) as tls:
            tls.sendall(f"GET /health HTTP/1.1\r\nHost: {APP_HOST}\r\nConnection: close\r\n\r\n".encode())
            with http.client.HTTPResponse(tls) as response:
                response.begin()
                return response.status


def baseline() -> dict:
    try:
        production_public = {"status": legacy_health()}
    except Exception as error:
        # Retain the pre-existing public endpoint failure without weakening TLS
        # verification or exposing exception text/URLs/HTTP bodies.
        underlying = error.reason if isinstance(error, urllib.error.URLError) else error
        production_public = {"status": None, "error_type": type(underlying).__name__}
    return {"production_health_status": production_public["status"],
            "production_public_health": production_public,
            "captured": dt.datetime.now(dt.timezone.utc).isoformat()}


class Report:
    def __init__(self):
        self.checks: dict[str, dict] = {}

    def check(self, name, function):
        try:
            details = function()
            self.checks[name] = {"ok": True, "details": details}
        except Exception as error:
            # Exception text, HTTP body, credentials and sessions never enter output.
            self.checks[name] = {"ok": False, "error_type": type(error).__name__}
            if isinstance(error, CheckFailure):
                self.checks[name]["reason"] = str(error)

    def output(self):
        return {"ok": all(check["ok"] for check in self.checks.values()),
                "checks": self.checks,
                "checked": dt.datetime.now(dt.timezone.utc).isoformat()}


class CheckFailure(Exception):
    """Only constant, developer-authored diagnostic strings belong here."""


def require(condition: bool, message: str) -> None:
    if not condition:
        raise CheckFailure(message)


def summarize_logs(raw: str) -> dict:
    """Publish counts only; never forward startup credentials or request data."""
    return {"lines_inspected": len(raw.splitlines()),
            "fatal_markers": len(re.findall(r"(?im)(?:^|\s)(?:panic:|fatal(?:\s|:)|segmentation fault)", raw)),
            "sql_error_markers": len(re.findall(r"(?i:\bSQLSTATE\b)|\bERROR:", raw))}


def deployed_version_matches(client: Client, expected: str) -> bool:
    headers = {"Cache-Control": "no-cache"}
    api_status, api_headers, body = client.request(APP_URL + "/api/version", headers=headers)
    sw_status, _, script = client.request(APP_URL + "/sw.js", headers=headers)
    build = re.search(rb'^const BUILD_ID = "([a-zA-Z0-9._-]+)";$', script, re.MULTILINE)
    return bool(expected and expected != "dev" and api_status == sw_status == 200 and build and
                json.loads(body) == {"version": expected} and
                api_headers.get("X-Clarin-Version") == build.group(1).decode("ascii") == expected)


def commit_matches(manifest: dict, prefix: str | None) -> bool:
    # A backend-only release retains the previous frontend's public token.
    if prefix is None:
        return True
    return bool(re.fullmatch(r"[0-9a-fA-F]{7,40}", prefix) and
                manifest["commit"].startswith(prefix.lower()))


def verify_health(client: Client) -> dict:
    status, _, body = client.request(APP_URL + "/health")
    require(status == 200 and json.loads(body) == {"status": "healthy"}, "Unexpected public health response")
    value = json.loads(docker("exec", "clarin-validation-backend", "wget", "-qO-", "http://127.0.0.1:8080/health"))
    require(value["status"] == "healthy", "Unhealthy API")
    dependencies = value["dependencies"]
    require(dependencies["postgres"]["ok"] and dependencies["redis"]["ok"], "Unavailable dependencies")
    require(value["whatsapp"]["devices_connected"] == 0 and value["whatsapp"]["devices_total"] == 0, "Unexpected WhatsApp device")
    return {"postgres": True, "redis": True, "whatsapp_devices": 0, "tls_verified": True}


def verify(env_file: Path, expected_commit: str | None, before: Path | None, report_file: Path) -> int:
    for host in (APP_HOST, MEDIA_HOST):
        addresses = {addr[4][0] for addr in socket.getaddrinfo(host, 443, type=socket.SOCK_STREAM)}
        require(addresses == {VALIDATION_IP}, "Validation DNS points outside the new VPS")
    env, client, authenticated, report = read_env(env_file), Client(), Client(cookies=True), Report()
    session = {}

    def inspect_stack():
        states = container_states(CONTAINERS)
        require(len(states) == len(CONTAINERS), "Missing containers")
        require(all(state["running"] and state["health"] in (None, "healthy") for state in states), "Unhealthy containers")
        return states
    report.check("containers", inspect_stack)

    def isolated_configuration():
        raw = docker("inspect", "--format", "{{json .Config.Env}}", "clarin-validation-backend")
        effective = dict(value.split("=", 1) for value in json.loads(raw) if "=" in value)
        disabled = ("EROS_ENABLED", "WHATSAPP_STATUS_ENABLED", "WHATSAPP_STATUS_SYNC_ENABLED",
                    "WHATSAPP_GROUP_CHATS_ENABLED", "WHATSAPP_NATIVE_FORWARDING_ENABLED")
        require(all(effective.get(key) == "false" for key in disabled), "External feature flag is enabled")
        require(all(value == "false" for key, value in effective.items()
                    if key.startswith("OFFLINE_") and key.endswith("ENABLED")), "Offline feature flag is enabled")
        provider_keys = ("KOMMO_ACCESS_TOKEN", "KOMMO_CLIENT_SECRET", "KOMMO_WEBHOOK_SECRET",
                         "META_STUDIO_ENCRYPTION_KEY", "META_SOCIAL_APP_SECRET", "META_ADS_APP_ID",
                         "META_SOCIAL_APP_ID", "META_SOCIAL_CONFIG_ID",
                         "WHATSAPP_CLOUD_APP_SECRET", "WHATSAPP_CLOUD_VERIFY_TOKEN",
                         "WHATSAPP_CLOUD_TOKEN_ENCRYPTION_KEY", "GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET",
                         "GEMINI_API_KEY", "GROQ_API_KEY", "TURNSTILE_SECRET_KEY", "EROS_MCP_ACCESS_TOKEN")
        require(all(not effective.get(key) for key in provider_keys), "Production provider credential is present")
        require(urllib.parse.urlsplit(effective["DATABASE_URL"]).hostname == "postgres" and
                urllib.parse.urlsplit(effective["REDIS_URL"]).hostname == "redis" and
                effective["MINIO_ENDPOINT"] == "minio:9000", "A storage endpoint is not internal")
        require(effective.get("PUBLIC_URL") == APP_URL and effective.get("CORS_ORIGINS") == APP_URL and
                effective.get("MINIO_PUBLIC_URL") == MEDIA_URL, "A public URL points outside validation")
        require(not effective.get("MEDIA_SOCKS5_PROXY"), "Old media proxy is configured")
        for name in CONTAINERS:
            mounts = json.loads(docker("inspect", "--format", "{{json .Mounts}}", name))
            require(all((mount["Type"] == "tmpfs" and mount.get("Destination") == "/tmp") or
                        (mount["Type"] == "volume" and mount.get("Name", "").startswith("clarin_validation_"))
                        for mount in mounts), "A container uses an unexpected persistent mount")
        return {"providers_configured": 0, "production_integrations_disabled": True,
                "internal_storage_endpoints": True, "new_volume_names": True}
    report.check("isolated_configuration", isolated_configuration)

    report.check("health", lambda: verify_health(client))

    def version():
        manifest = json.loads(Path("/root/deploy/clarin/source/deployment-manifest.json").read_text())
        expected = manifest["build_version"]
        require(commit_matches(manifest, expected_commit), "Unexpected release commit")
        require(deployed_version_matches(client, expected), "Frontend and API must both serve the expected release")
        return {"frontend_api_manifest_match": True}
    report.check("version", version)

    def login():
        body = json.dumps({"username": env["ADMIN_USER"], "password": env["ADMIN_PASSWORD"]}).encode()
        status, headers, raw = authenticated.request(APP_URL + "/api/auth/login", "POST", body,
                            {"Content-Type": "application/json", "Origin": APP_URL})
        result = json.loads(raw)
        require(status == 200 and result.get("success") is True, "Login failed")
        require(cookie_contract(headers), "Unsafe auth cookie attributes")
        session["account"] = result["user"]["account_id"]
        session["cookie"] = next(cookie.value for cookie in authenticated.jar if cookie.name == "auth-token")
        return {"authenticated": True, "secure_http_only_cookies": True}
    report.check("admin_login", login)

    def dashboard():
        require("cookie" in session, "Login prerequisite failed")
        status, headers, body = authenticated.request(APP_URL + "/dashboard")
        require(status == 200 and "text/html" in headers.get("Content-Type", "") and b"<html" in body.lower(), "Dashboard unavailable")
        api_status, _, api_body = authenticated.request(APP_URL + "/api/dashboard/summary?period=30d")
        summary = json.loads(api_body)
        require(api_status == 200 and summary.get("success") is True and
                isinstance(summary.get("dashboard"), dict), "Dashboard API unavailable")
        return {"http_status": status, "api_status": api_status,
                "browser_rendering_requires_separate_smoke": True}
    report.check("dashboard", dashboard)

    def authorized_ws():
        require("cookie" in session, "Login prerequisite failed")
        require(websocket(session["cookie"]) == 101, "Authorized WebSocket upgrade failed")
        return {"http_status": 101}
    report.check("websocket_authenticated", authorized_ws)

    def unauthorized_ws():
        require(websocket(None) == 401, "Unauthenticated WebSocket was not rejected")
        return {"http_status": 401}
    report.check("websocket_unauthenticated", unauthorized_ws)

    def unauthorized_mcp():
        status, _, _ = client.request(APP_URL + "/mcp")
        require(status == 401, "Unauthenticated MCP was not rejected")
        return {"http_status": status}
    report.check("mcp_unauthenticated", unauthorized_mcp)

    def counts():
        sql = ("SELECT json_build_object('contacts',(SELECT count(*) FROM contacts),"
               "'leads',(SELECT count(*) FROM leads),'devices',(SELECT count(*) FROM devices));")
        command = 'exec psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "$1"'
        raw = docker("exec", "clarin-validation-postgres", "sh", "-c", command, "verification", sql)
        value = json.loads(raw)
        require(set(value) == {"contacts", "leads", "devices"} and all(type(v) is int and v == 0 for v in value.values()), "Database is not empty")
        return value
    report.check("empty_database", counts)

    def storage():
        require("account" in session, "Login prerequisite failed")
        return verify_storage(client, env, session["account"], report_file.with_name("synthetic-storage-ledger.json"))
    report.check("minio_storage", storage)

    def logs():
        summaries = {}
        for name in ("clarin-validation-backend", "clarin-validation-frontend"):
            raw = docker("logs", "--tail", "100", name, include_stderr=True).decode("utf-8", "replace")
            summaries[name] = summarize_logs(raw)
            require(summaries[name]["fatal_markers"] == 0, "Fatal log marker found")
            require(summaries[name]["sql_error_markers"] == 0, "SQL or runtime error log marker requires private inspection")
        return summaries
    report.check("runtime_logs", logs)

    def other_services():
        after = baseline()
        public = after["production_public_health"]
        preexisting_tls_failure = False
        if before:
            original = json.loads(before.read_text())
            original_public = original.get("production_public_health",
                                           {"status": original.get("production_health_status")})
            require(original_public == public, "Old public endpoint status changed")
            preexisting_tls_failure = public.get("error_type") == "SSLCertVerificationError"
        require(public.get("status") == 200 or preexisting_tls_failure,
                "Old public health endpoint failed; inspect old runtime through SSH")
        return {"old_production_public_health_status": public.get("status"),
                "old_public_tls_preexisting_failure": preexisting_tls_failure,
                "old_runtime_ssh_verification_required": preexisting_tls_failure}
    # Old production is verified separately over SSH by the operator. An
    # optional public baseline can establish that its TLS status is unchanged.
    if before:
        report.check("old_public_endpoint_unchanged", other_services)

    def logout():
        require("cookie" in session, "Login prerequisite failed")
        status, _, _ = authenticated.request(APP_URL + "/api/auth/logout", "POST", b"{}",
                          {"Content-Type": "application/json", "Origin": APP_URL})
        require(status == 200, "Verification session logout failed")
        return {"session_closed": True}
    report.check("verification_session_logout", logout)
    value = report.output()
    private_json(report_file, value)
    print(json.dumps(value))
    return 0 if value["ok"] else 1


def selftest() -> int:
    import email.message
    import unittest
    from unittest import mock

    class ProtocolTests(unittest.TestCase):
        def test_master_identity_is_independent_of_current_public_origin(self):
            import tempfile
            fixture = ("ADMIN_USER=test\nADMIN_PASSWORD=test\nMINIO_ROOT_USER=test\n"
                       f"MINIO_ROOT_PASSWORD=test\nMINIO_PUBLIC_URL={MEDIA_URL}\n")
            with tempfile.TemporaryDirectory() as directory:
                file = Path(directory) / "synthetic.env"
                file.touch(mode=0o600)
                file.write_text(fixture + f"PUBLIC_URL={MASTER_INSTANCE_URL}\n")
                self.assertEqual(read_env(file)["PUBLIC_URL"], MASTER_INSTANCE_URL)
                file.write_text(fixture + f"PUBLIC_URL={APP_URL}\n")
                with self.assertRaises(ValueError):
                    read_env(file)

        def test_same_commit_from_different_builds_is_not_a_matching_release(self):
            release = "2026.11.30-005530-4d280332e691"
            older = "2026.11.29-231953-4d280332e691"
            for frontend, header, matches in ((release, release, True), (older, release, False),
                                              (release, older, False)):
                client = mock.Mock()
                client.request.side_effect = [
                    (200, {"X-Clarin-Version": header}, json.dumps({"version": release}).encode()),
                    (200, {}, ('const BUILD_ID = "' + frontend + '";\n').encode())]
                self.assertEqual(deployed_version_matches(client, release), matches)

        def test_public_version_rejects_technical_history(self):
            client = mock.Mock()
            client.request.side_effect = [
                (200, {"X-Clarin-Version": "v1"}, b'{"version":"v1","changelog":"internal"}'),
                (200, {}, b'const BUILD_ID = "v1";')]
            self.assertFalse(deployed_version_matches(client, "v1"))

        def test_commit_check_is_independent_of_public_build_id(self):
            manifest = {"commit": "0123456789" * 4, "build_version": "deadbeef"}
            for valid in (None, "0123456", manifest["commit"]):
                self.assertTrue(commit_matches(manifest, valid))
            for invalid in ("", "012", "12345678", "deadbeef", "invalid"):
                self.assertFalse(commit_matches(manifest, invalid))

        def test_public_health_is_minimal_and_internal_checks_remain_mandatory(self):
            client = mock.Mock()
            client.request.return_value = (200, {}, b'{"status":"healthy"}')
            internal = {"status": "healthy", "dependencies": {"postgres": {"ok": True}, "redis": {"ok": True}},
                        "whatsapp": {"devices_connected": 0, "devices_total": 0}}
            with mock.patch(__name__ + ".docker", side_effect=lambda *args: json.dumps(internal)) as probe:
                self.assertTrue(verify_health(client)["postgres"])
                probe.assert_called_once_with("exec", "clarin-validation-backend", "wget", "-qO-", "http://127.0.0.1:8080/health")
                for name in ("postgres", "redis"):
                    internal["dependencies"][name]["ok"] = False
                    with self.assertRaises(CheckFailure):
                        verify_health(client)
                    internal["dependencies"][name]["ok"] = True
                internal["whatsapp"]["devices_total"] = 1
                with self.assertRaises(CheckFailure):
                    verify_health(client)
                internal["whatsapp"]["devices_total"] = 0
                client.request.return_value = (200, {}, json.dumps(internal).encode())
                with self.assertRaises(CheckFailure):
                    verify_health(client)

        def test_websocket_accept_rfc_example(self):
            self.assertEqual(ws_accept("dGhlIHNhbXBsZSBub25jZQ=="), "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=")

        def test_cookie_contract_rejects_insecure_or_missing_flags(self):
            headers = email.message.Message()
            headers.add_header("Set-Cookie", "auth-token=fake; Path=/; HttpOnly; Secure; SameSite=Lax")
            headers.add_header("Set-Cookie", "refresh-token=fake; Path=/api/auth; HttpOnly; Secure; SameSite=Strict")
            self.assertTrue(cookie_contract(headers))
            bad = email.message.Message()
            bad.add_header("Set-Cookie", "auth-token=fake; Path=/; HttpOnly; SameSite=Lax")
            self.assertFalse(cookie_contract(bad))

        def test_s3_signature_binds_method_path_and_payload(self):
            now = dt.datetime(2026, 1, 2, tzinfo=dt.timezone.utc)
            original = s3_headers("PUT", "/bucket/key", b"one", "test", "not-a-real-secret", now)
            self.assertEqual(original["x-amz-content-sha256"], hashlib.sha256(b"one").hexdigest())
            for method, path, payload in (("GET", "/bucket/key", b"one"),
                                          ("PUT", "/bucket/other", b"one"),
                                          ("PUT", "/bucket/key", b"two")):
                self.assertNotEqual(original["Authorization"], s3_headers(method, path, payload, "test", "not-a-real-secret", now)["Authorization"])

        def test_preexisting_production_tls_failure_is_recorded_without_details(self):
            failure = urllib.error.URLError(ssl.SSLCertVerificationError("private-error-detail"))
            module = sys.modules[__name__]
            with mock.patch.object(module, "legacy_health", side_effect=failure):
                value = baseline()
            self.assertEqual(value["production_public_health"],
                             {"status": None, "error_type": "SSLCertVerificationError"})
            self.assertNotIn("private-error-detail", json.dumps(value))

        def test_runtime_error_markers_require_attention(self):
            self.assertEqual(summarize_logs("healthy startup\n")["sql_error_markers"], 0)
            for message in ("ERROR: relation missing", "query failed (SQLSTATE 42703)"):
                self.assertGreater(summarize_logs(message)["sql_error_markers"], 0)
            self.assertGreater(summarize_logs("panic: synthetic failure")["fatal_markers"], 0)

        def test_websocket_read_error_is_not_a_postgresql_error(self):
            for code in (1000, 1006):
                message = f"[WS Client] Read error: websocket: close {code}"
                self.assertEqual(summarize_logs(message)["sql_error_markers"], 0)
            self.assertGreater(summarize_logs("query failed (sqlstate 42703)")["sql_error_markers"], 0)

        def test_previous_storage_ledger_is_preserved(self):
            import tempfile
            with tempfile.TemporaryDirectory() as directory:
                ledger = Path(directory) / "synthetic-storage-ledger.json"
                ledger.write_text("previous-test-ledger")
                with self.assertRaises(ValueError):
                    verify_storage(mock.Mock(), {}, str(uuid.uuid4()), ledger)
                self.assertEqual(ledger.read_text(), "previous-test-ledger")

        def test_runtime_includes_egress_but_no_optional_auxiliary_containers(self):
            self.assertEqual(len(CONTAINERS), 7)
            self.assertIn("clarin-validation-mcp-file-egress", CONTAINERS)
            self.assertFalse(any("signer" in name or "codex" in name for name in CONTAINERS))

    suite = unittest.defaultTestLoader.loadTestsFromTestCase(ProtocolTests)
    return 0 if unittest.TextTestRunner(verbosity=2).run(suite).wasSuccessful() else 1


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    capture = sub.add_parser("baseline")
    capture.add_argument("--output", type=Path, required=True)
    check = sub.add_parser("verify")
    check.add_argument("--env-file", type=Path, default=Path("/root/deploy/clarin/config/validation.env"))
    check.add_argument("--expected-commit", help="Match the deployment manifest commit by its 7–40 digit hexadecimal prefix")
    check.add_argument("--baseline", type=Path)
    check.add_argument("--report", type=Path, default=Path("/root/deploy/clarin/logs/runtime-verification.json"))
    sub.add_parser("selftest")
    args = parser.parse_args()
    if args.command == "selftest":
        return selftest()
    if os.name != "posix" or os.geteuid() != 0:
        raise ValueError("Run runtime verification as root on the new VPS")
    os.umask(0o077)
    if args.command == "baseline":
        value = baseline()
        private_json(args.output, value)
        print(json.dumps({"baseline_saved": True,
                          "production_public_health": value["production_public_health"]}))
        return 0
    return verify(args.env_file, args.expected_commit, args.baseline, args.report)


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except Exception as error:
        print(json.dumps({"ok": False, "error_type": type(error).__name__}), file=sys.stderr)
        raise SystemExit(1)
