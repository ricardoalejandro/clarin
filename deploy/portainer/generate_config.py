#!/usr/bin/env python3
"""Prepare private Portainer/Clarin configuration on the new VPS.

The existing empty-instance master is read without changing its contents.
This program never prints credentials and never edits Traefik or ACME data.
"""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import re
import secrets
import tempfile


# The master was provisioned for the original preview. Its identity is
# independent of the public hostname rendered into service environments.
MASTER_INSTANCE_URL = "https://clarin-preview-179-236-90-70.sslip.io"
PANEL_URL = "https://dokploy.naperu.cloud"
MASTER_DIRECTORY = Path("/root/deploy/clarin/config")
SERVICE_DIRECTORY = Path("/etc/clarin/validation")
PORTAINER_DIRECTORY = Path("/etc/clarin/portainer")
PLACEHOLDER = re.compile(r"\$\{([A-Z_][A-Z0-9_]*)(?:(:-|:\?)([^{}]*))?\}")
SERVICES = {"postgres", "redis", "minio", "backend", "task-preview-worker", "frontend"}


def private_directory(directory: Path, source: Path) -> Path:
    directory = directory.absolute()
    if directory == source or source in directory.parents:
        raise ValueError("Private configuration must stay outside the source checkout")
    if any(parent.is_symlink() for parent in (directory, *directory.parents)):
        raise ValueError("Private directory must not traverse symlinks")
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    if directory.stat().st_uid != os.geteuid():
        raise ValueError("Private directory is owned by a different user")
    os.chmod(directory, 0o700)
    return directory


def private_file(path: Path) -> None:
    if path.is_symlink() or not path.is_file() or path.stat().st_uid != os.geteuid():
        raise ValueError("Private file must be a regular file owned by this user")
    os.chmod(path, 0o600)


def read_master(path: Path) -> dict:
    private_file(path)
    values = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        if not line or line.startswith("#"):
            continue
        key, separator, value = line.partition("=")
        if not separator or key in values or not re.fullmatch(r"[A-Z_][A-Z0-9_]*", key):
            raise ValueError("Invalid master environment structure")
        values[key] = value
    required = ("POSTGRES_PASSWORD", "REDIS_PASSWORD", "MINIO_ROOT_PASSWORD", "JWT_SECRET",
                "ADMIN_USER", "ADMIN_PASSWORD", "UTILITIES_VAULT_ACTIVE_KEY_ID", "UTILITIES_VAULT_MASTER_KEYS")
    if any(not values.get(key) for key in required):
        raise ValueError("Existing master lacks required credentials; refusing to rotate them")
    for key in ("TURNSTILE_SITE_KEY", "TURNSTILE_SECRET_KEY"):
        if not values.get(key, "").strip():
            raise ValueError("Missing login verification configuration: " + key)
    if values.get("PUBLIC_URL", MASTER_INSTANCE_URL).rstrip("/") != MASTER_INSTANCE_URL:
        raise ValueError("Master belongs to a different application instance")
    return values


def resolve_template(value: str, values: dict) -> str:
    if not isinstance(value, str):
        raise ValueError("Environment template values must be strings")
    # Validate the public template before substitution. Credential text stays
    # opaque, including literal dollar signs or ${...} in a private value.
    if "${" in PLACEHOLDER.sub("", value):
        raise ValueError("Unsupported environment template syntax")

    def replace(match):
        key, operator, default = match.groups()
        actual = values.get(key, "")
        if operator == ":?" and not actual:
            raise ValueError("Required configuration variable is missing: " + key)
        return default if operator == ":-" and not actual else actual

    resolved = PLACEHOLDER.sub(replace, value)
    if any(character in resolved for character in "\r\n\0"):
        raise ValueError("Multiline environment values are unsupported")
    return resolved


def private_create(path: Path, content: str) -> None:
    descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(descriptor, "w", encoding="utf-8", newline="\n") as stream:
        stream.write(content)
        stream.flush()
        os.fsync(stream.fileno())


def private_replace(path: Path, content: str) -> None:
    if path.exists() or path.is_symlink():
        private_file(path)
    descriptor, temporary = tempfile.mkstemp(prefix="." + path.name + ".", dir=path.parent)
    try:
        with os.fdopen(descriptor, "w", encoding="utf-8", newline="\n") as stream:
            stream.write(content)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, path)
        os.chmod(path, 0o600)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def render_services(template_path: Path, values: dict) -> dict:
    template = json.loads(template_path.read_text(encoding="utf-8"))
    if set(template) != SERVICES:
        raise ValueError("Template must contain exactly the six application services")
    rendered = {}
    for service, environment in template.items():
        if not isinstance(environment, dict):
            raise ValueError("Invalid service environment structure")
        lines = []
        for key, value in environment.items():
            if not re.fullmatch(r"[A-Z_][A-Z0-9_]*", key):
                raise ValueError("Invalid environment variable name")
            lines.append(key + "=" + resolve_template(value, values))
        rendered[service] = "\n".join(lines) + "\n"
    return rendered


def prepare(master_directory: Path, service_directory: Path, portainer_directory: Path,
            template_path: Path) -> dict:
    source = Path(__file__).resolve().parents[2]
    master_directory = private_directory(master_directory, source)
    values = read_master(master_directory / "validation.env")
    rendered = render_services(template_path, values)
    service_directory = private_directory(service_directory, source)
    portainer_directory = private_directory(portainer_directory, source)
    password_path = portainer_directory / "admin-password"
    if password_path.exists() or password_path.is_symlink():
        private_file(password_path)
        password = password_path.read_text(encoding="utf-8")
        if len(password) < 12 or any(character in password for character in "\r\n\0"):
            raise ValueError("Existing Portainer bootstrap password is invalid")
    else:
        password = secrets.token_urlsafe(36)
        private_create(password_path, password)
    access_path = master_directory / "portainer-access.txt"
    if access_path.exists() or access_path.is_symlink():
        private_file(access_path)
    else:
        private_create(access_path, "Portainer: Clarin VPS administration\n"
                       f"URL: {PANEL_URL}\nUsername: admin\nPassword: {password}\n"
                       "Private initial credentials. Never paste into logs, reports or Git.\n")
    for service, content in rendered.items():
        private_replace(service_directory / (service + ".env"), content)
    return {"master_preserved": True, "service_files": len(rendered),
            "portainer_access_file": str(access_path), "secrets_printed": False}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--master-directory", type=Path, default=MASTER_DIRECTORY)
    parser.add_argument("--service-directory", type=Path, default=SERVICE_DIRECTORY)
    parser.add_argument("--portainer-directory", type=Path, default=PORTAINER_DIRECTORY)
    parser.add_argument("--template", type=Path, default=Path(__file__).with_name("environment.template.json"))
    args = parser.parse_args()
    if os.name != "posix" or os.geteuid() != 0:
        parser.error("Run as root on the new Linux VPS")
    os.umask(0o077)
    print(json.dumps(prepare(args.master_directory, args.service_directory,
                             args.portainer_directory, args.template)))
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except Exception as error:
        # File contents and subprocess responses must never enter command output.
        print(json.dumps({"ok": False, "error_type": type(error).__name__}))
        raise SystemExit(1)
