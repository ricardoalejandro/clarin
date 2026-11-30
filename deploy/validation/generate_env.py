#!/usr/bin/env python3
"""Create this empty validation instance's credentials on the new VPS only.

No values are printed. Existing credentials are reused, never rotated implicitly.
Run as root outside the source checkout; generated files must not enter Git.
"""

import argparse
import base64
import json
import os
from pathlib import Path
import re
import secrets
import stat
import tempfile


APP_URL = "https://clarin-preview-179-236-90-70.sslip.io"
MEDIA_URL = "https://clarin-media-preview-179-236-90-70.sslip.io"
DEFAULT_DIRECTORY = Path("/root/deploy/clarin/config")
DEFAULT_SERVICE_DIRECTORY = Path("/etc/dokploy/clarin-validation-config")
PLACEHOLDER = re.compile(r"\$\{([A-Z_][A-Z0-9_]*)(?:(:-|:\?)([^{}]*))?\}")


def read_existing(path):
    if path.is_symlink() or not path.is_file():
        raise ValueError("Existing environment path must be a regular file")
    if path.stat().st_uid != os.geteuid():
        raise ValueError("Environment file is owned by a different user")
    os.chmod(path, 0o600)
    result = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        if line and not line.startswith("#"):
            key, separator, value = line.partition("=")
            if not separator or key in result:
                raise ValueError("Invalid existing environment structure")
            result[key] = value
    required = ("POSTGRES_PASSWORD", "REDIS_PASSWORD", "MINIO_ROOT_PASSWORD",
                "JWT_SECRET", "ADMIN_USER", "ADMIN_PASSWORD", "EROS_CODEX_BRIDGE_TOKEN")
    if any(not result.get(key) for key in required):
        raise ValueError("Existing environment lacks required credentials; refusing to overwrite")
    return result


def private_create(path, content):
    descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(descriptor, "w", encoding="utf-8", newline="\n") as handle:
        handle.write(content)
        handle.flush()
        os.fsync(handle.fileno())


def resolve_template(value, values):
    """Resolve only the public template syntax, without logging either input."""
    if not isinstance(value, str):
        raise ValueError("Environment template values must be strings")

    def replace(match):
        key, operator, default = match.groups()
        actual = values.get(key, "")
        if operator == ":?" and not actual:
            raise ValueError("Required configuration variable is missing: " + key)
        if operator == ":-" and not actual:
            return default
        return actual

    resolved = PLACEHOLDER.sub(replace, value)
    if "${" in resolved or any(character in resolved for character in "\r\n\0"):
        raise ValueError("Unsupported environment template syntax or multiline value")
    return resolved


def private_replace(path, content):
    """Atomically regenerate derived files; the master credentials never rotate."""
    if path.exists() or path.is_symlink():
        if path.is_symlink() or not path.is_file() or path.stat().st_uid != os.geteuid():
            raise ValueError("Derived environment target must be a root-owned regular file")
    descriptor, temporary = tempfile.mkstemp(prefix="." + path.name + ".", dir=path.parent)
    try:
        with os.fdopen(descriptor, "w", encoding="utf-8", newline="\n") as handle:
            handle.write(content)
            handle.flush()
            os.fsync(handle.fileno())
        os.replace(temporary, path)
        os.chmod(path, 0o600)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def generate_service_files(directory, template_path, values):
    if any(parent.is_symlink() for parent in (directory, *directory.parents)):
        raise ValueError("Derived environment directory must not traverse symlinks")
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    if directory.stat().st_uid != os.geteuid():
        raise ValueError("Derived environment directory is owned by a different user")
    os.chmod(directory, 0o700)
    template = json.loads(template_path.read_text(encoding="utf-8"))
    rendered = {}
    for service, environment in template.items():
        if not re.fullmatch(r"[a-z0-9][a-z0-9-]*", service) or not isinstance(environment, dict):
            raise ValueError("Invalid service environment template structure")
        lines = []
        for key, value in environment.items():
            if not re.fullmatch(r"[A-Z_][A-Z0-9_]*", key):
                raise ValueError("Invalid environment variable name in public template")
            lines.append(key + "=" + resolve_template(value, values))
        rendered[service] = "\n".join(lines) + "\n"
    for service, content in rendered.items():
        private_replace(directory / (service + ".env"), content)
    return len(rendered)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--directory", type=Path, default=DEFAULT_DIRECTORY)
    parser.add_argument("--service-directory", type=Path, default=DEFAULT_SERVICE_DIRECTORY)
    parser.add_argument("--template", type=Path, default=Path(__file__).with_name("environment.template.json"))
    args = parser.parse_args()
    if os.name != "posix" or os.geteuid() != 0:
        parser.error("Run this credential generator as root on the new Linux VPS")
    directory = args.directory.absolute()
    source = Path(__file__).resolve().parents[2]
    if directory == source or source in directory.parents:
        parser.error("Credential directory must be outside the source checkout")
    service_directory = args.service_directory.absolute()
    if service_directory == source or source in service_directory.parents:
        parser.error("Derived environment directory must be outside the source checkout")
    if any(parent.is_symlink() for parent in (directory, *directory.parents)):
        parser.error("Credential directory must not traverse symlinks")
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    if directory.stat().st_uid != os.geteuid():
        parser.error("Credential directory is owned by a different user")
    os.chmod(directory, stat.S_IRWXU)
    env_path = directory / "validation.env"
    access_path = directory / "access.txt"
    if env_path.exists() or env_path.is_symlink():
        values = read_existing(env_path)
        created = False
    else:
        values = {
            "POSTGRES_IMAGE": "postgres@sha256:4327b9fd295502f326f44153a1045a7170ddbfffed1c3829798328556cfd09e2",
            "REDIS_IMAGE": "redis@sha256:ee64a64eaab618d88051c3ade8f6352d11531fcf79d9a4818b9b183d8c1d18ba",
            "MINIO_IMAGE": "minio/minio@sha256:14cea493d9a34af32f524e538b8346cf79f3321eff8e708c1e2960462bd8936e",
            "POSTGRES_USER": "clarin",
            "POSTGRES_DB": "clarin",
            "POSTGRES_PASSWORD": secrets.token_hex(32),
            "REDIS_PASSWORD": secrets.token_hex(32),
            "MINIO_ROOT_USER": "clarin_validation",
            "MINIO_ROOT_PASSWORD": secrets.token_hex(32),
            "JWT_SECRET": secrets.token_urlsafe(48),
            "ADMIN_USER": "admin_clarin",
            "ADMIN_EMAIL": "admin@clarin.local",
            "ADMIN_PASSWORD": secrets.token_urlsafe(24),
            "EROS_CODEX_BRIDGE_TOKEN": secrets.token_urlsafe(32),
            "UTILITIES_VAULT_ACTIVE_KEY_ID": "validation-v1",
            "UTILITIES_VAULT_MASTER_KEYS": json.dumps({"validation-v1": base64.b64encode(secrets.token_bytes(32)).decode("ascii")}, separators=(",", ":")),
            "PUBLIC_URL": APP_URL,
            "MINIO_PUBLIC_URL": MEDIA_URL,
            "CORS_ORIGINS": APP_URL,
            "NEXT_PUBLIC_API_URL": APP_URL,
            "NEXT_PUBLIC_WS_URL": APP_URL.replace("https://", "wss://"),
            "NEXT_PUBLIC_APP_URL": APP_URL,
            "NEXT_PUBLIC_MARKETING_URL": APP_URL,
            "EROS_ENABLED": "false",
            "KOMMO_OUTBOX_ENABLED": "false",
            "WHATSAPP_STATUS_ENABLED": "false",
            "WHATSAPP_STATUS_SYNC_ENABLED": "false",
            "WHATSAPP_GROUP_CHATS_ENABLED": "false",
            "WHATSAPP_NATIVE_FORWARDING_ENABLED": "false",
        }
        private_create(env_path, "# Empty validation instance; never commit or print.\n" +
                       "".join(f"{key}={value}\n" for key, value in values.items()))
        created = True
    if access_path.exists() or access_path.is_symlink():
        if access_path.is_symlink() or not access_path.is_file():
            parser.error("Existing access path must be a regular file")
        if access_path.stat().st_uid != os.geteuid():
            parser.error("Existing access file is owned by a different user")
        os.chmod(access_path, 0o600)
    else:
        private_create(access_path, "Clarin: validation instance with an empty database\n"
                       f"URL: {APP_URL}\n"
                       f"Username: {values['ADMIN_USER']}\n"
                       f"Password: {values['ADMIN_PASSWORD']}\n"
                       "Keep this file private. Do not paste its contents into logs or Git.\n")
    count = generate_service_files(service_directory, args.template, values)
    print("Validation credentials created privately." if created else "Existing validation credentials preserved.")
    print("Environment file: " + str(env_path))
    print("Private access file: " + str(access_path))
    print("Private per-service environment files updated: " + str(count))


if __name__ == "__main__":
    main()
