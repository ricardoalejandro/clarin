"""Shared, declarative PR contract. Never evaluate shell or SQL from a declaration."""
import hashlib
import re
from pathlib import PurePosixPath

from release_guard import check

CHANGES = "deploy/portainer/changes/"
MIGRATIONS = "backend/pkg/database/migrations/"
SQL = re.compile(r"[0-9]{12}_[a-z][a-z0-9_]*")
APP = {"backend", "frontend"}
AUX = {"codex-bridge", "offline-signer", "task-preview-worker"}
FIELDS = {"summary", "services", "database", "migrations", "configuration", "storage",
          "checks", "recovery", "compatible"}


def note(name):
    return bool(re.fullmatch(CHANGES + r"[a-z0-9][a-z0-9_-]{2,95}\.json", name))


# PR 55 replaces the phone constraint and splits the insert trigger in one
# Goose transaction. Only the independently installed operator owns these pins.
NOTICE_MIGRATION = "202612150001_mcp_private_notices"
NOTICE_RELEASE = (55, "e9d7d193410c147bff86f73314b5c0881a771505",
                  "6fd1c51a16545330087ce91943a5126e2082a3a0")
NOTICE_SQL_SHA256 = "fe66f0b3e8fb9a83c179e3fa4099478cfa278dee3bf514feb134a5dba3e24017"
NOTICE_SOURCE_SHA256 = "2a1653540140dfcbba20749465e5c68c1307273b22a90544beda83e844f58186"
NOTICE_INVENTORY_SHA256 = "b36d8d6686aa2625c4f12fb641460f463ba6ffe04ad19a664407d6731fdc0e00"


def review_sql(selection, read_file, *, pr=None, base=None, commit=None):
    """Conservative triage for the short path. A human must still review every query."""
    if NOTICE_MIGRATION in selection["migrations"]:
        data = read_file(MIGRATIONS + NOTICE_MIGRATION + ".sql")
        if ((pr, base, commit) == NOTICE_RELEASE
                and selection["migrations"] == [NOTICE_MIGRATION]
                and selection["services"] == ["backend", "frontend", "mcp-file-egress"]
                and selection["compatible"] and not selection["blockers"]
                and hashlib.sha256(data).hexdigest() == NOTICE_SQL_SHA256):
            selection["reviewed_sql_sha256"] = NOTICE_SQL_SHA256
            return
        selection["blockers"] = sorted(set(selection["blockers"]) | {"review_non_additive_sql"})
        return
    for migration in selection["migrations"]:
        raw = read_file(MIGRATIONS + migration + ".sql").decode().replace("\r\n", "\n")
        sql = re.sub(r"--[^\n]*", "", raw).upper()
        if (not raw.startswith("-- +goose Up\n") or "NO TRANSACTION" in raw.upper()
                or "+GOOSE ENVSUB ON" in raw.upper() or "+GOOSE DOWN" in raw.upper()
                or re.search(r"\b(?:DROP|TRUNCATE|RENAME|COMMIT|ROLLBACK|CONCURRENTLY)\b"
                             r"|\bDELETE\s+FROM\b|\bUPDATE\s+(?!CASCADE\b|RESTRICT\b|NO\s+ACTION\b)"
                             r"|\bALTER\s+(?:COLUMN\s+)?[^;]*\b(?:TYPE|SET\s+NOT\s+NULL)\b", sql)):
            selection["blockers"] = sorted(set(selection["blockers"]) | {"review_non_additive_sql"})
            break


def validate(item):
    check(isinstance(item, dict) and set(item) == FIELDS, "invalid_manifest_fields")
    for key in ("summary", "recovery"):
        check(isinstance(item[key], str) and 10 <= len(item[key].strip()) <= 800, "missing_description")
    for key in ("services", "migrations", "checks", "configuration"):
        values = item[key]
        check(isinstance(values, list) and all(isinstance(s, str) and 0 < len(s.strip()) <= 256
              for s in values) and len(values) == len(set(values)), "invalid_manifest_list")
    check(item["checks"] and set(item["services"]) <= APP | AUX | {"mcp-file-egress"}
          and ("backend" in item["services"]) == ("mcp-file-egress" in item["services"])
          and all(re.fullmatch(r"[A-Z][A-Z0-9_]*", k) for k in item["configuration"])
          and type(item["compatible"]) is bool and type(item["storage"]) is bool,
          "invalid_impact_or_missing_checks")
    check(item["database"] in ("none", "queries", "expand", "data", "contract")
          and bool(item["migrations"]) == (item["database"] in ("expand", "data", "contract"))
          and all(SQL.fullmatch(x) for x in item["migrations"]), "invalid_migration_declaration")


def impact(paths, added, declarations):
    """Compare declared work to the entire delta, including unreleased ancestors."""
    declared, required, migrations, reasons = set(), set(), set(), set()
    listed = []
    for item in declarations:
        validate(item)
        declared.update(item["services"])
        listed.extend(item["migrations"])
        if item["configuration"] or item["storage"] or not item["compatible"]:
            reasons.add("review_configuration_storage_or_incompatibility")
        if item["database"] in ("contract", "data"):
            reasons.add("separate_data_or_destructive_operation")
    for name in paths:
        path = PurePosixPath(name)
        check(not path.is_absolute() and ".." not in path.parts and str(path) == name and "\\" not in name,
              "invalid_change_path")
        if name.startswith(CHANGES):
            check(note(name) and name in added, "release_notes_are_append_only")
        elif name.startswith(MIGRATIONS):
            check(name in added and path.suffix == ".sql" and SQL.fullmatch(path.stem)
                  and path.parent.as_posix() == MIGRATIONS.rstrip("/"), "immutable_or_invalid_sql")
            migrations.add(path.stem)
        elif path.name.startswith(".env"):
            reasons.add("review_stack_changes")
        elif path.suffix.lower() == ".sql":
            reasons.add("unversioned_sql")
        elif ((name.startswith("backend/") and name.endswith("_test.go")) or
              (name.startswith("frontend/") and (re.search(r"\.(test|spec)\.[jt]sx?$", name)
                                                or name.endswith(".tsbuildinfo")))):
            continue
        elif name.startswith("backend/") and not name.endswith(".md"):
            required.update(["backend", "mcp-file-egress"])
            if name.startswith("backend/internal/taskpreview/"):
                required.add("task-preview-worker")
        elif name.startswith("frontend/") and not name.endswith(".md"):
            required.add("frontend")
        elif path.parts[0] in AUX:
            required.add(path.parts[0])
        elif name in {"docker-compose.yml", "deploy/portainer/compose.json", "deploy/portainer/infra.compose.json",
                      "deploy/portainer/environment.template.json", "deploy/portainer/production_stack.py"} or (
                name.startswith(("infra/", "deploy/migration/"))):
            reasons.add("review_stack_changes")
        elif not (name.startswith(("deploy/portainer/", "deploy/validation/", "tests/", ".github/",
                                   "docs/", ".codex/", "scripts/qa/"))
                  or name.endswith((".md", ".txt")) or name in {"Makefile", ".gitignore", ".gitattributes"}):
            reasons.add("unclassified_change")
    if migrations:
        required.update(["backend", "mcp-file-egress"])
    if not declarations and (required or migrations or reasons):
        reasons.add("missing_manifest")
    if not required <= declared:
        reasons.add("undeclared_services")
    if set(listed) != migrations or len(set(listed)) != len(listed):
        reasons.add("migration_inventory_mismatch")
    if len({x[:12] for x in listed}) != len(set(listed)):
        reasons.add("duplicate_migration_sequence")
    if any(p.startswith("backend/internal/repository/") and p.endswith(".go") and not p.endswith("_test.go")
           for p in paths) and not any(d["database"] != "none" for d in declarations):
        reasons.add("review_repository_sql")
    if any(p.startswith("backend/pkg/database/") and p.endswith((".sql", ".go")) and not p.endswith("_test.go")
           for p in paths) and not migrations:
        reasons.add("review_db_without_migration")
    services = declared | required
    if services & AUX:
        reasons.add("requires_auxiliary_service_plan")
    # NEXT_PUBLIC_BUILD_VERSION is baked into Next and must match the API.
    if "frontend" in services:
        services.update(["backend", "mcp-file-egress"])
    return dict(services=sorted(services), migrations=sorted(migrations), blockers=sorted(reasons),
                checks=[c for item in declarations for c in item["checks"]],
                recovery=[item["recovery"] for item in declarations],
                summary=[item["summary"] for item in declarations],
                compatible=bool(declarations) and all(d["compatible"] for d in declarations))
