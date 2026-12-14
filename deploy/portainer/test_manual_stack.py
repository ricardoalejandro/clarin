"""Only synthetic images, Portainer responses and Docker metadata, never a live deployment."""
import copy
import hashlib
import json
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import manual_stack as stack


def digest(value):
    return "sha256:" + hashlib.sha256(json.dumps(value, sort_keys=True).encode()).hexdigest()


def compose(content, env):
    services = json.loads(content)["services"]
    return ({k: v["image"] for k, v in services.items()}, {k: digest(v) for k, v in services.items()})


def artifacts(refs):
    return {n: digest(i) for n, i in refs.items()}, refs["frontend"].split(":")[1]


def fixture():
    services = {}
    for name in stack.SERVICES:
        repo = "backend" if name == "mcp-file-egress" else name
        services[name] = dict(image=f"clarin-release/{repo}:v1", pull_policy="never",
                              healthcheck={"test": ["CMD", "true"]}, cpus=.5)
    services["frontend"]["environment"] = ["OTHER=preserve", "NEXT_PUBLIC_BUILD_VERSION=v1"]
    content = json.dumps({"services": services, "volumes": {"private": {"external": True}}})
    refs, hashes = compose(content, [])
    ids, version = artifacts(refs)
    rows = {n: dict(container="container-" + n, image=image, status="running",
                    health="none" if n == "task-preview-worker" else "healthy",
                    resources={"CgroupParent": "private"}, mounts=[], networks=["local"])
            for n, image in ids.items()}
    return dict(id=1, endpoint=2, content=content, env=[{"name": "FLAG", "value": "preserved"}],
                images=refs, ids=ids, runtime=rows, hashes=hashes, version=version)


class TestStack(unittest.TestCase):
    def setUp(self):
        self.before = fixture()
        self.images = {n: self.before["images"][n].replace(":v1", ":v2") for n in stack.TARGETS}
        self.api = Mock()
        self.api.update = Mock()
        self.patches = patch.multiple(stack, _connect=Mock(return_value=self.api),
                                      _compose=compose, _artifacts=artifacts)
        self.patches.start()
        self.addCleanup(self.patches.stop)
        self.plan = stack.plan(self.before, self.images, "v2")
        self.current = copy.deepcopy({**self.before, **self.plan})
        self.current.pop("changed")
        for n in self.images:
            self.current["runtime"][n].update(container="new-" + n, image=self.current["ids"][n])

    def runtime(self, state):
        panel = {k: state[k] for k in ("id", "endpoint", "content", "env")}
        return patch.multiple(stack, _live=Mock(return_value=panel), _runtime=Mock(return_value=state["runtime"]))

    def test_snapshot_and_plan_are_read_only(self):
        with self.runtime(self.before):
            before = stack.snapshot()
        self.assertEqual(before, fixture())
        self.assertEqual(self.plan["changed"], sorted(self.images))
        updated = json.loads(self.plan["content"])
        self.assertEqual(updated["services"]["frontend"]["environment"],
                         ["OTHER=preserve", "NEXT_PUBLIC_BUILD_VERSION=v2"])
        self.assertEqual(updated["volumes"], json.loads(before["content"])["volumes"])
        self.api.update.assert_not_called()

    def test_backend_selective_release_requires_egress_and_compatible_version(self):
        backend = {"backend": self.images["backend"]}
        with self.assertRaises(stack.StackError):
            stack.plan(self.before, backend, "v1")
        backend["mcp-file-egress"] = backend["backend"]
        target = stack.plan(self.before, backend, "v1")
        self.assertEqual(set(target["changed"]), set(backend))
        self.assertEqual(target["ids"]["frontend"], self.before["ids"]["frontend"])
        with self.assertRaisesRegex(stack.StackError, "candidate_image_mismatch"):
            stack.plan(self.before, backend, "v2")

    def test_extra_restart_or_foreign_image_refused(self):
        with self.assertRaises(stack.StackError):
            stack.plan(self.before, {"postgres": "external"}, "v2")
        doc = json.loads(self.before["content"])
        doc["services"]["task-preview-worker"]["depends_on"] = {"backend": {"restart": True}}
        with self.assertRaisesRegex(stack.StackError, "dependent_restart"):
            stack.plan({**self.before, "content": json.dumps(doc)}, self.images, "v2")

    def test_lost_response_no_repeat_or_implicit_rollback(self):
        self.api.update.side_effect = TimeoutError()
        with self.runtime(self.before), self.assertRaises(TimeoutError):
            stack.apply(self.before, self.plan, lambda: None)
        self.api.update.assert_called_once_with(self.before, self.plan["content"])
        with self.runtime(self.current), patch.object(stack, "_probes") as probes:
            receipt = stack.verify(self.before, self.plan, lambda: None)
        self.assertTrue(receipt["healthy"])
        self.assertNotIn("preserved", json.dumps(receipt))
        probes.assert_called_once_with(self.current["runtime"], "v2")
        self.api.update.assert_called_once()

    def test_guard_failure_before_put(self):
        with self.runtime(self.before), self.assertRaisesRegex(stack.StackError, "admission"):
            stack.apply(self.before, self.plan, Mock(side_effect=[True, False]))
        self.api.update.assert_not_called()

    def test_drift_or_modified_plan_blocks_put(self):
        with self.runtime(self.current), self.assertRaisesRegex(stack.StackError, "drift"):
            stack.apply(self.before, self.plan, lambda: None)
        modified = {**self.plan, "content": self.before["content"]}
        with self.runtime(self.before), self.assertRaisesRegex(stack.StackError, "plan_changed"):
            stack.apply(self.before, modified, lambda: None)
        self.api.update.assert_not_called()

    def test_rollback_requires_explicit_apply_and_allows_unhealthy_target(self):
        self.current["runtime"]["frontend"]["health"] = "unhealthy"
        inverse = stack.rollback_plan(self.before, self.plan, self.current)
        self.api.update.assert_not_called()
        with self.runtime(self.current):
            stack.apply(self.current, inverse, lambda: None)
        self.api.update.assert_called_once_with(self.current, self.before["content"])

    def test_rollback_refuses_unrelated_resource_change(self):
        self.current["runtime"]["backend"]["mounts"].append({"Name": "different"})
        with self.assertRaisesRegex(stack.StackError, "mount"):
            stack.rollback_plan(self.before, self.plan, self.current)
        self.api.update.assert_not_called()

    def test_rollback_refuses_foreign_stack_or_modified_sibling(self):
        with self.assertRaisesRegex(stack.StackError, "drift"):
            stack.rollback_plan(self.before, self.plan, {**self.current, "env": []})
        self.current["runtime"]["redis"]["container"] = "restarted"
        with self.runtime(self.current), self.assertRaisesRegex(stack.StackError, "sibling"):
            stack.verify(self.before, self.plan, lambda: None)
        self.api.update.assert_not_called()

    def test_timeout_does_not_switch_images(self):
        with self.assertRaisesRegex(stack.StackError, "timeout"):
            stack.verify(self.before, self.plan, lambda: None, timeout=0)
        self.api.update.assert_not_called()

    def test_logs_never_rendered_on_failure(self):
        rows = {n: {"container": n, "started": "now"} for n in stack.TARGETS}
        health = {"status": "healthy", "dependencies": {"postgres": {"ok": True}, "redis": {"ok": True}}}
        runtime = [json.dumps(health), '{"version":"v2"}', '{"build_id":"v2"}', b"panic: private message"]
        probes = ['{"version":"v2"}', b"sw", json.dumps({"resource": stack.ORIGIN + "/mcp",
                  "authorization_servers": [stack.ORIGIN]}), json.dumps({"issuer": stack.ORIGIN,
                  "code_challenge_methods_supported": ["S256"]}), b""]
        with patch.object(stack, "_docker", side_effect=runtime), patch.object(stack, "_public", side_effect=probes):
            with self.assertRaisesRegex(stack.StackError, "^startup_log_requires_review$"):
                stack._probes(rows, "v2")


class TestAPI(unittest.TestCase):
    def test_only_explicit_update_can_send_put(self):
        client = object.__new__(stack._StackAPI)
        client._send = Mock()
        with self.assertRaises(stack.StackError):
            client.request("/api/stacks/1", "PUT", {})
        client._send.assert_not_called()
        before = fixture()
        client.update(before, "content")
        client._send.assert_called_once_with("/api/stacks/1?endpointId=2", "PUT",
                                            {"StackFileContent": "content", "Env": before["env"],
                                             "PullImage": False, "Prune": False})

    def test_version_mismatch_refused(self):
        rows = [{"Id": digest(i), "Config": {"Labels": {"io.clarin.build-version": f"v{i}"}}}
                for i in range(2)]
        with patch.object(stack, "_docker", return_value=json.dumps(rows)):
            with self.assertRaisesRegex(stack.StackError, "image_identity"):
                stack._artifacts({"backend": "b", "frontend": "f"})


if __name__ == "__main__":
    unittest.main()
