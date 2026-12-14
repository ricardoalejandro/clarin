"""Manual image-only changes for the existing Clarín production stack.

Snapshots and plans contain private Portainer data. Persist them only in the
owner-only release directory. Only verify() returns a displayable receipt.
The caller owns the release lock, user authorization, guard and artifact proofs.
"""
from __future__ import annotations

import json
import os
import re
import socket
import subprocess
import time
import urllib.error
import urllib.request

from portainer_api import API

ORIGIN = "https://clarin.naperu.cloud"
TARGETS = {"backend", "mcp-file-egress", "frontend"}
SERVICES = TARGETS | {"postgres", "redis", "minio", "codex-bridge", "offline-signer", "task-preview-worker"}
VOLUMES = {"postgres": "postgres_data", "redis": "redis_data", "minio": "minio_data",
           "backend": "whatsapp_sessions", "codex-bridge": "codex_home"}
LIMITS = ("NanoCpus CpuQuota CpuPeriod CpuShares CpuRealtimeQuota CpuRealtimePeriod "
          "CpusetCpus CpusetMems BlkioWeight Memory MemoryReservation MemorySwap PidsLimit CgroupParent").split()
DIGEST = re.compile(r"sha256:[0-9a-f]{64}")
VERSION = re.compile(r"[a-zA-Z0-9][a-zA-Z0-9._-]{0,99}")


class StackError(RuntimeError):
    """Only constant, non-sensitive reason codes."""


class UncertainActivation(StackError):
    """The response to a PUT is missing. Reconcile without writing again."""


def _require(ok, reason):
    if not ok:
        raise StackError(reason)


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        raise StackError("unexpected_redirect")


def _opener():
    return urllib.request.build_opener(urllib.request.ProxyHandler({}), _NoRedirect())


class _StackAPI(API):
    """No HTTP response dumps on errors. Snapshots can only authenticate and read."""

    def request(self, path, method="GET", value=None):
        _require(method == "GET" and re.fullmatch(r"/api/(?:endpoints|stacks(?:/[0-9]+(?:/file)?)?)", path)
                 or method == "POST" and path == "/api/auth", "unexpected_portainer_request")
        return self._send(path, method, value)

    def update(self, before, content):
        self._send(f"/api/stacks/{before['id']}?endpointId={before['endpoint']}", "PUT",
                   {"StackFileContent": content, "Env": before["env"], "PullImage": False, "Prune": False})

    def _send(self, path, method, value):
        headers = {"Content-Type": "application/json"}
        if self.token:
            headers["Authorization"] = "Bearer " + self.token
        data = json.dumps(value).encode() if value is not None else None
        request = urllib.request.Request(self.url + path, data, headers, method=method)
        try:
            with self.opener.open(request, timeout=120 if method == "PUT" else 12) as response:
                raw = response.read(32 * 1024 * 1024 + 1)
                _require(len(raw) <= 32 * 1024 * 1024, "portainer_response_too_large")
                return json.loads(raw) if raw else None
        except (OSError, ValueError) as exc:
            if method == "PUT":
                raise UncertainActivation("activation_uncertain_reconcile_before_any_further_action") from None
            raise StackError("portainer_read_failed") from None


def _connect():
    _require(socket.gethostname().split(".")[0] == "srv2210725" and os.geteuid() == 0,
             "wrong_host_or_user")
    api = _StackAPI()
    api.opener = _opener()
    api.login()
    return api


def _live(api):
    endpoint = api.environment()
    matches = [s for s in api.request("/api/stacks")
               if s["Name"] == "clarin" and s["EndpointId"] == endpoint]
    _require(len(matches) == 1 and matches[0]["Type"] == 2, "expected_one_standalone_stack")
    stack = matches[0]["Id"]
    _require(type(stack) is int and type(endpoint) is int, "invalid_portainer_ids")
    path = f"/api/stacks/{stack}"
    before = api.request(path)
    content = api.request(path + "/file")["StackFileContent"]
    after = api.request(path)
    keys = ("Id", "Name", "EndpointId", "Type", "Env", "UpdatedBy", "UpdateDate")
    _require(all(before.get(k) == after.get(k) for k in keys)
             and (after["Id"], after["EndpointId"], after["Name"], after["Type"]) == (stack, endpoint, "clarin", 2)
             and (after["Env"] is None or isinstance(after["Env"], list)), "stack_changed_during_snapshot")
    return dict(id=stack, endpoint=endpoint, content=content, env=after["Env"])


def _docker(*args, body=None, env=None, logs=False):
    result = subprocess.run(["docker", *args], input=body, env=env, timeout=20,
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT if logs else subprocess.PIPE)
    _require(result.returncode == 0, "docker_check_failed")
    return result.stdout


def _runtime():
    ids = _docker("ps", "-aq", "--filter", "label=com.docker.compose.project=clarin").decode().split()
    _require(len(ids) == len(SERVICES) and all(re.fullmatch("[0-9a-f]{12,64}", x) for x in ids),
             "incomplete_container_inventory")
    rows = {}
    for obj in json.loads(_docker("container", "inspect", *ids)):
        labels = obj["Config"]["Labels"]
        name = labels["com.docker.compose.service"]
        _require(labels["com.docker.compose.project"] == "clarin" and name not in rows
                 and DIGEST.fullmatch(obj["Image"]), "unexpected_container")
        mounts = [{k: m.get(k) for k in ("Type", "Name", "Source", "Destination", "RW", "Propagation")}
                  for m in obj["Mounts"]]
        rows[name] = dict(container=obj["Id"], image=obj["Image"], status=obj["State"]["Status"],
                          health=obj["State"].get("Health", {}).get("Status", "none"),
                          started=obj["State"]["StartedAt"], restarts=obj["RestartCount"],
                          resources={k: obj["HostConfig"].get(k) for k in LIMITS},
                          networks=sorted(obj["NetworkSettings"]["Networks"]),
                          mounts=sorted(mounts, key=lambda m: m["Destination"]))
    _require(set(rows) == SERVICES, "unexpected_project_services")
    for name, volume in VOLUMES.items():
        _require(any(m["Name"] == "clarin_migration_" + volume for m in rows[name]["mounts"]),
                 "expected_migration_volume_missing")
    return rows


def _compose(content, env):
    """Resolve image references and effective hashes without returning env-file bodies."""
    doc = json.loads(content)
    _require(set(doc["services"]) == SERVICES, "unexpected_stack_services")
    context = dict(PATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
                   HOME="/root", LC_ALL="C", DOCKER_HOST="unix:///var/run/docker.sock")
    for entry in env or []:
        key = entry["name"]
        _require(re.fullmatch("[a-zA-Z_][a-zA-Z_0-9]*", key) and key not in context
                 and not key.startswith(("LD_", "DOCKER_", "COMPOSE_", "DYLD_", "BASH_", "PYTHON")),
                 "unsafe_compose_environment")
        context[key] = entry["value"]
    cmd = ("compose", "-p", "clarin", "--env-file", "/dev/null", "-f", "-", "config")
    raw = _docker(*cmd, "--hash", "*", body=content.encode(), env=context)
    hashes = dict(line.split() for line in raw.decode().splitlines() if line.strip())
    _require(set(hashes) == SERVICES, "incomplete_compose_hashes")
    for spec in doc["services"].values():
        spec.pop("env_file", None)
    resolved = json.loads(_docker(*cmd, "--format", "json", body=json.dumps(doc).encode(), env=context))
    refs = {name: svc["image"] for name, svc in resolved["services"].items()}
    _require(set(refs) == SERVICES and all(r and not r.startswith("-") for r in refs.values())
             and refs["backend"] == refs["mcp-file-egress"], "stack_image_inventory_invalid")
    return refs, hashes


def _artifacts(refs):
    names = sorted(refs)
    rows = json.loads(_docker("image", "inspect", *(refs[n] for n in names)))
    _require(len(rows) == len(names), "image_inventory_incomplete")
    ids = {name: img["Id"] for name, img in zip(names, rows)}
    versions = {((img.get("Config") or {}).get("Labels") or {}).get("io.clarin.build-version")
                for name, img in zip(names, rows) if name in TARGETS}
    _require(all(DIGEST.fullmatch(i) for i in ids.values()) and len(versions) == 1
             and VERSION.fullmatch(next(iter(versions)) or "") and "dev" not in versions,
             "image_identity_or_version_mismatch")
    return ids, versions.pop()


def snapshot():
    """Private return value. Unhealthy targets are observable for manual recovery."""
    api = _connect()
    panel = _live(api)
    rows = _runtime()
    refs, hashes = _compose(panel["content"], panel["env"])
    ids, version = _artifacts(refs)
    _require(ids == {n: r["image"] for n, r in rows.items()}, "live_image_drift")
    _require(_live(api) == panel and _runtime() == rows, "live_state_unstable")
    return dict(**panel, runtime=rows, images=refs, hashes=hashes, ids=ids, version=version)


def _set_version(service, version):
    values = service.setdefault("environment", {})
    key = "NEXT_PUBLIC_BUILD_VERSION"
    if isinstance(values, dict):
        values[key] = version
    else:
        _require(isinstance(values, list) and all(isinstance(x, str) for x in values),
                 "invalid_frontend_environment")
        found = [i for i, item in enumerate(values) if item.partition("=")[0] == key]
        _require(len(found) <= 1, "ambiguous_frontend_version")
        if found:
            values[found[0]] = key + "=" + version
        else:
            values.append(key + "=" + version)


def _healthy(rows):
    return all(r["status"] == "running" and
               (r["health"] == "healthy" or n == "task-preview-worker" and r["health"] == "none")
               for n, r in rows.items())


def _transform(content, images, version):
    _require(images and set(images) <= TARGETS and
             ("backend" in images) == ("mcp-file-egress" in images)
             and images.get("backend") == images.get("mcp-file-egress"), "invalid_service_selection")
    _require(VERSION.fullmatch(version) and version != "dev", "invalid_version")
    document = json.loads(content)
    for name, service in document["services"].items():
        if name not in images:
            deps = service.get("depends_on", {})
            if isinstance(deps, dict):
                _require(not any(isinstance(deps.get(n), dict) and deps[n].get("restart")
                                 for n in images), "dependent_restart_refused")
            continue
        repository = "frontend" if name == "frontend" else "backend"
        _require(re.fullmatch(r"clarin-release/" + repository + r":[\w][\w.-]{0,127}", images[name], re.ASCII)
                 and service.get("pull_policy") == "never" and not service.get("build")
                 and service.get("healthcheck", {}).get("test"), "unsafe_image_or_policy")
        service["image"] = images[name]
        if name == "frontend":
            _set_version(service, version)
    return document


def plan(before, images, version):
    _require(_healthy(before["runtime"]), "production_not_healthy")
    content = json.dumps(_transform(before["content"], images, version), ensure_ascii=False, indent=2)
    refs, hashes = _compose(content, before["env"])
    ids, actual = _artifacts(refs)
    _require(refs == {**before["images"], **images} and actual == version, "candidate_image_mismatch")
    for key, values in (("ids", ids), ("hashes", hashes)):
        _require({n for n in SERVICES if values[n] != before[key][n]} == set(images),
                 "unexpected_effective_service_changes")
    return dict(content=content, images=refs, hashes=hashes, ids=ids, version=version, changed=sorted(images))


def _matching_rows(before, target, rows):
    for name, initial in before["runtime"].items():
        if name not in target["changed"]:
            _require(rows[name] == initial, "unrequested_sibling_changed")
        else:
            _require(rows[name]["image"] == target["ids"][name] and
                     all(rows[name][k] == initial[k] for k in ("resources", "networks", "mounts")),
                     "target_image_mount_or_limit_mismatch")


def _selected(before, target, live):
    return (all(live[k] == before[k] for k in ("id", "endpoint", "env"))
            and json.loads(live["content"]) == json.loads(target["content"]))


def rollback_plan(before, target, current):
    """Only construct an inverse for the exact previously selected deployment."""
    _require(_selected(before, target, current) and all(current[k] == target[k]
             for k in ("images", "hashes", "ids", "version")), "rollback_stack_drift")
    _matching_rows(before, target, current["runtime"])
    _check_inverse(current, before, target["changed"])
    return {**{k: before[k] for k in ("content", "images", "hashes", "ids", "version")},
            "changed": target["changed"], "rollback": True}


def _check_inverse(current, before, changed):
    _require(_transform(before["content"], {n: current["images"][n] for n in changed},
                        current["version"]) == json.loads(current["content"]), "rollback_configuration_drift")
    for key in ("images", "hashes", "ids"):
        _require({n for n in SERVICES if before[key][n] != current[key][n]} == set(changed),
                 "rollback_service_inventory_drift")
    _require(_artifacts(before["images"]) == (before["ids"], before["version"]) and
             _compose(before["content"], current["env"]) == (before["images"], before["hashes"]),
             "rollback_artifacts_changed")


def _admitted(admit):
    _require(callable(admit) and admit() is not False, "admission_required")


def apply(before, target, admit):
    """Single PUT. A lost response requires read-only reconciliation, never a retry."""
    _admitted(admit)
    _require(snapshot() == before, "drift_since_snapshot")
    if target.get("rollback"):
        _check_inverse(before, target, target["changed"])
    else:
        _require(plan(before, {n: target["images"][n] for n in target["changed"]},
                      target["version"]) == target, "plan_changed")
    api = _connect()
    _require(_selected(before, before, _live(api)) and _runtime() == before["runtime"],
             "last_minute_drift")
    _admitted(admit)
    api.update(before, target["content"])


def _public(path, expected=200):
    try:
        with _opener().open(ORIGIN + path, timeout=10) as response:
            _require(response.status == expected, "unexpected_public_status")
            return response.read(1024 * 1024)
    except urllib.error.HTTPError as error:
        if error.code == expected == 401 and error.headers.get("WWW-Authenticate", "").startswith("Bearer "):
            return b""
        raise StackError("public_probe_failed") from None


def _probes(rows, version):
    backend = rows["backend"]["container"]
    frontend = rows["frontend"]["container"]
    check = ("exec", backend, "wget", "-qO-")
    health = json.loads(_docker(*check, "http://127.0.0.1:8080/health"))
    _require(health["status"] == "healthy" and
             all(health["dependencies"][key]["ok"] is True for key in ("postgres", "redis")),
             "database_or_cache_not_healthy")
    api = json.loads(_docker(*check, "http://127.0.0.1:8080/api/version"))
    manifest = json.loads(_docker("exec", frontend, "cat", "/app/public/offline-v5/manifest.json"))
    _require(api["version"] == manifest["build_id"] == json.loads(_public("/api/version"))["version"]
             == version, "deployed_version_mismatch")
    _require(_public("/sw.js"), "service_worker_missing")
    resource = json.loads(_public("/.well-known/oauth-protected-resource"))
    issuer = json.loads(_public("/.well-known/oauth-authorization-server"))
    _require(resource["resource"] == ORIGIN + "/mcp" and ORIGIN in resource["authorization_servers"]
             and issuer["issuer"] == ORIGIN and "S256" in issuer["code_challenge_methods_supported"],
             "oauth_discovery_mismatch")
    _public("/mcp", 401)
    for name in TARGETS:
        tail = _docker("logs", "--since", rows[name]["started"], "--tail", "150",
                       rows[name]["container"], logs=True)
        _require(not re.search(rb"(?i)panic:|fatal error:|failed to run migrations|failed to migrate "
                               rb"event pipelines|failed to seed (?:admin|template surveys)", tail),
                 "startup_log_requires_review")


def verify(before, target, admit, timeout=300):
    """Read-only after a PUT, including reconciliation of a lost response."""
    deadline = time.monotonic() + timeout
    while True:
        _admitted(admit)
        if time.monotonic() >= deadline:
            raise StackError("verification_timeout_reconcile_before_any_further_action")
        try:
            # Poll the local runtime first. Only resolve the complete Compose
            # document again once the expected containers can serve requests.
            rows = _runtime()
            if not _healthy(rows) or any(rows[n]["image"] != target["ids"][n] for n in target["changed"]):
                time.sleep(3)
                continue
            current = snapshot()
        except StackError as error:
            if str(error) not in {"live_state_unstable", "live_image_drift",
                                  "incomplete_container_inventory", "docker_check_failed"}:
                raise
        else:
            if _selected(before, target, current):
                _matching_rows(before, target, current["runtime"])
                _require(all(current[k] == target[k] for k in ("images", "hashes", "ids", "version")),
                         "activated_configuration_drift")
                if _healthy(current["runtime"]):
                    _admitted(admit)
                    _probes(current["runtime"], target["version"])
                    _admitted(admit)
                    return dict(version=target["version"], changed=target["changed"], services=len(SERVICES),
                                healthy=True, postgres=True, redis=True, oauth=True, unauthorized_mcp=401)
            else:
                _require(_selected(before, before, current), "unexpected_stack_during_activation")
        time.sleep(3)
