"""Exercise operator decisions with synthetic receipts, no network, Docker or SQL."""
from argparse import Namespace
from contextlib import contextmanager
import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import manual_mirror  # Also locate remote.py in a development checkout.
import release_server as server


PREVIOUS = "20261214T010101Z-abcdef123456"
CHANGE = "202612130001_example"


class Sandbox(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name).resolve()
        self.root = self.home / ("f" * 64)
        self.root.mkdir()
        self.job = self.home / "job"
        self.job.mkdir()
        self.state = self.home / "guard"
        for key, path in dict(HOME=self.home, HISTORY=self.home, SOURCE=self.home / "source",
                              BUNDLE=self.home, BASE=self.home, PARENT_STATE=self.home / "parent-state.json").items():
            self.enterContext(patch.object(server, key, path))
        self.run = self.enterContext(patch.object(server, "run"))
        self.process = self.enterContext(patch.object(server.subprocess, "run",
                                                    side_effect=AssertionError("unexpected process")))
        self.admit = self.enterContext(patch.object(server, "admit", return_value={"mode": "running"}))
        self.apply = self.enterContext(patch.object(server.stack, "apply"))
        self.docker = self.enterContext(patch.object(server.stack, "_docker"))
        self.before = dict(version="v1", ids={"backend": "old"}, runtime={
            "backend": {"status": "running", "health": "healthy"}})
        self.old = dict(commit="1" * 40, build_version="v1")
        self.manifest = dict(commit="2" * 40, build_version="v1", source_sha256="3" * 64)

    def receipt(self):
        return server.read(self.job / "receipt.json")

    def test_qa_limit_is_opt_in_and_does_not_survive_failure(self):
        source = self.home / "qa/manual-source"
        source.mkdir(parents=True)
        server.save(self.home / "release-inputs.json", dict(carrier_image_id="sha256:" + "a" * 64))
        budgets = []

        @contextmanager
        def observe(job, *, budget):
            budgets.append(budget)
            server.save(job / "cpu.json", {})
            yield self.home / ("cpu-manual-" + job.name)

        self.enterContext(patch.object(server.resources, "monitored", observe))
        self.enterContext(patch.object(server.resources, "admit"))
        verify = self.enterContext(patch.object(server.remote, "verify_release_source"))
        self.process.side_effect = [RuntimeError("cancelled"), None]
        with self.assertRaisesRegex(RuntimeError, "cancelled"):
            server.qa(["build", "--only", "frontend", "--limitar-cpu", "30"])
        result = server.qa(["build", "--only", "frontend"])
        self.assertEqual(budgets, [30, None])
        self.assertEqual(result["cpu_policy"], "observe")
        self.assertEqual(verify.call_args.args[0], source)
        limited, ordinary = [call.args[0] for call in self.process.call_args_list]
        self.assertIn("--limitar-cpu", limited)
        self.assertIn("CLARIN_COMPILE_BUDGET=30", limited)
        self.assertIn("--slice=clarinbuild.slice", ordinary)
        self.assertIn("CLARIN_IMAGE_TAG=" + result["job"], ordinary)
        self.assertIn("CLARIN_QA_SOURCE_DIR=" + str(source), ordinary)
        for option in ("--limitar-cpu", "cpu_guard", "CPUQuota", "CLARIN_GUARD", "CLARIN_PRODUCTION"):
            self.assertNotIn(option, str(ordinary))
        self.apply.assert_not_called()

    def test_qa_sync_cannot_target_live_mirror_through_a_symlink(self):
        live = self.home / "source"
        live.mkdir()
        (self.home / "qa").mkdir()
        (self.home / "qa/manual-source").symlink_to(live, target_is_directory=True)
        with self.assertRaisesRegex(server.Blocked, "unsafe_qa_source"):
            server.qa(["sync", "a" * 64])
        self.run.assert_not_called()
        self.assertEqual(list(live.iterdir()), [])


class Pipeline(Sandbox):
    def setUp(self):
        super().setUp()
        self.selected = dict(blockers=[], services=["backend", "mcp-file-egress"],
                             migrations=[CHANGE], compatible=True)
        self.target = dict(ids={"backend": "candidate", "mcp-file-egress": "candidate"},
                           version="v1", changed=self.selected["services"])
        self.current = self.enterContext(patch.object(manual_mirror, "verify_current", return_value=self.old))
        self.promote = self.enterContext(patch.object(manual_mirror, "promote", return_value=self.manifest))
        self.snapshot = self.enterContext(patch.object(server.stack, "snapshot", return_value=self.before))
        self.plan = self.enterContext(patch.object(server.stack, "plan", return_value=self.target))
        self.rollback = self.enterContext(patch.object(server.stack, "rollback_plan",
                                                      return_value={**self.before, "rollback": True}))
        self.verify = self.enterContext(patch.object(server.stack, "verify", return_value={"healthy": True}))
        self.enterContext(patch.object(server, "materialize", return_value=(self.root, self.selected, self.manifest)))
        self.build = self.enterContext(patch.object(server, "build", return_value=dict(
            image="clarin-release/backend:example", image_id="candidate", archive_sha256="a" * 64)))
        self.enterContext(patch.object(server.database, "validate_catalog", return_value=[{"id": CHANGE}]))
        self.sql = self.enterContext(patch.object(server.database, "migrate"))
        self.pending = [{"id": CHANGE, "status": "pending"}]
        self.applied = [{"id": CHANGE, "status": "applied"}]
        self.sql.side_effect = [self.pending, self.applied, self.applied]

    def perform(self, action):
        args = Namespace(action=action, receipt=PREVIOUS if action == "revertir" else None,
                         confirmar_reversion=action == "revertir",
                         qa="tested-sha")
        server.save(self.job / "action.json", vars(args))
        return server.perform(self.job, self.state, args)

    def test_prepare_validates_pending_catalog_without_activating(self):
        self.assertEqual(self.perform("preparar"), "prepared")
        self.build.assert_called_once()
        self.assertEqual(self.plan.call_args.args[1]["mcp-file-egress"], self.build.return_value["image"])
        self.assertEqual([call.args[2] for call in self.sql.call_args_list], ["status"])
        self.assertEqual(self.receipt()["migrations"], self.pending)
        self.run.assert_not_called()
        self.apply.assert_not_called()
        self.promote.assert_not_called()

    def test_analysis_and_blocked_publication_cannot_prepare_artifacts(self):
        self.assertEqual(self.perform("analizar"), "analyzed")
        self.selected["blockers"].append("undeclared_services")
        self.assertEqual(self.perform("publicar"), "blocked")
        self.build.assert_not_called()
        self.sql.assert_not_called()
        self.apply.assert_not_called()

    def test_unexpected_migration_stops_before_sql_write(self):
        self.sql.side_effect = [[dict(id="202612130002_other", status="pending")]]
        with self.assertRaisesRegex(server.Blocked, "unexpected_pending_migrations"):
            self.perform("publicar")
        self.sql.assert_called_once()
        self.apply.assert_not_called()

    def test_sql_failure_never_submits_put_or_updates_mirror(self):
        self.sql.side_effect = [self.pending, server.Blocked("failed_sql")]
        with self.assertRaisesRegex(server.Blocked, "failed_sql"):
            self.perform("publicar")
        self.assertEqual([call.args[2] for call in self.sql.call_args_list], ["status", "pending"])
        self.run.assert_not_called()
        self.apply.assert_not_called()
        self.promote.assert_not_called()
        self.assertTrue(self.receipt()["migration_started"])
        self.assertFalse(self.receipt().get("activation_requested"))

    def test_verification_failure_records_uncertainty_without_rollback(self):
        self.verify.side_effect = server.stack.StackError("bad_health")
        server.save(self.job / "action.json", {"action": "publicar",
                                               "package": "a" * 64, "qa": "tested-sha"})
        server.checkpoint(self.job, status="running")
        with patch.object(Path, "read_text", return_value="0::/clarinbuild.slice/test.scope"), \
                patch.object(server, "receive"), patch.object(sys, "stdin", Namespace(buffer=io.BytesIO())):
            server.worker(self.job)
        self.apply.assert_called_once()
        self.rollback.assert_not_called()
        self.promote.assert_not_called()
        self.assertEqual(self.receipt()["status"], "unconfirmed")
        self.run.assert_not_called()

    def test_timeout_after_put_reconciles_once_before_promotion(self):
        self.apply.side_effect = server.stack.UncertainActivation("simulated_missing_response")
        self.assertEqual(self.perform("publicar"), "published")
        self.run.assert_not_called()
        self.apply.assert_called_once()
        self.verify.assert_called_once()
        self.rollback.assert_not_called()
        self.assertTrue(self.receipt()["uncertain_response"])
        self.assertTrue(self.receipt()["runtime_verified"])
        self.promote.assert_called_once_with(server.SOURCE, self.root / "source", self.job / "mirror", self.old)

    def prior_attempt(self, compatible=True):
        previous = self.home / PREVIOUS
        previous.mkdir()
        self.target["version"] = "v2"
        server.save(previous / "receipt.json", dict(action="publicar", activation_requested=True,
                    impact=dict(compatible=compatible), base=self.old["commit"], commit=self.manifest["commit"],
                    pr=48, version="v2", ids=self.target["ids"]))
        server.save(previous / "live-before.json", self.before)
        server.save(previous / "plan.json", self.target)
        self.snapshot.return_value = {**self.before, **self.target}
        return previous

    def test_explicit_reversal_after_unconfirmed_frontend_keeps_old_mirror(self):
        self.prior_attempt()
        self.assertEqual(self.perform("revertir"), "reverted")
        self.rollback.assert_called_once()
        self.apply.assert_called_once()
        self.assertTrue(self.apply.call_args.args[1]["rollback"])
        self.promote.assert_not_called()
        self.sql.assert_not_called()

    def test_explicit_reversal_restores_the_verified_predecessor_without_down_sql(self):
        previous = self.prior_attempt()
        live = dict(self.manifest, build_version="v2")
        self.current.side_effect = lambda path: live if path == server.SOURCE else self.old
        self.promote.return_value = self.old
        self.assertEqual(self.perform("revertir"), "reverted")
        self.promote.assert_called_once_with(server.SOURCE, previous / "mirror/source", self.job / "mirror", live)
        self.verify.assert_called_once()
        self.apply.assert_called_once()
        self.sql.assert_not_called()

    def test_incompatible_release_cannot_be_reverted(self):
        self.prior_attempt(compatible=False)
        self.current.return_value = dict(self.manifest, build_version="v2")
        with self.assertRaisesRegex(server.Blocked, "incompatible_or_unrelated_rollback"):
            self.perform("revertir")
        self.apply.assert_not_called()


class AuthorizationAndBuild(Sandbox):
    def test_transfer_refuses_truncated_or_oversized_package(self):
        with self.assertRaisesRegex(server.Blocked, "transfer_incomplete"):
            server.receive(io.BytesIO(b"short"), self.job / "short.tgz", "a" * 64)
        with patch.object(server, "LIMIT", 3), self.assertRaisesRegex(server.Blocked, "oversized_transfer"):
            server.receive(io.BytesIO(b"oversize"), self.job / "big.tgz", "a" * 64)

    def test_cpu_observation_does_not_throttle_build(self):
        server.save(self.home / "release-inputs.json", {"carrier_image_id": "sha256:" + "2" * 64})
        self.admit.return_value = dict(mode="running", latest={"cpu": 100.0}, crossings60=12)
        self.process.side_effect = server.Blocked("checked_build")
        with self.assertRaisesRegex(server.Blocked, "checked_build"):
            server.build(self.root, "backend", self.manifest, self.state)
        env = self.process.call_args.kwargs["env"]
        self.assertEqual(env["CLARIN_PRODUCTION_MONITOR"], "1")
        self.assertNotIn("CLARIN_COMPILE_BUDGET", env)
        self.assertNotIn("CLARIN_DAEMON_LIMITS_SCRIPT", env)
        self.run.assert_not_called()

    def test_revert_requires_explicit_confirmation(self):
        with patch.object(server, "host"), patch.object(sys, "argv", ["server", "revertir", PREVIOUS]):
            with self.assertRaisesRegex(server.Blocked, "explicit_rollback_required"):
                server.main()
        self.run.assert_not_called()
        self.apply.assert_not_called()

    def test_foreign_shared_budget_is_not_adopted(self):
        server.save(self.job / "action.json", {"action": "publicar", "package": None})
        server.save(server.PARENT_STATE, {"owner": "other"})
        server.checkpoint(self.job, status="running")
        with patch.object(server, "production_monitor") as monitor:
            server.owner(self.job)
            monitor.assert_not_called()
        self.assertTrue(server.PARENT_STATE.exists())
        self.run.assert_not_called()
        self.assertEqual(self.receipt()["reason"], "legacy_quota_cleanup_pending")

    def test_reuse_receipt_requires_live_image_and_same_recipe(self):
        carrier = "sha256:" + "1" * 64
        server.save(self.home / "release-inputs.json", {"carrier_image_id": carrier})
        recipe = self.home / "Dockerfile.backend"
        recipe.write_text("FROM scratch\n")
        (self.root / "artifacts").mkdir()
        proof = dict(self.manifest, service="backend", image="clarin-release/backend:pr-" + self.root.name[:24],
                     image_id="sha256:" + "2" * 64, status="loaded_and_verified", archive_sha256="4" * 64,
                     recipe_sha256=server.remote.file_sha(recipe), buildkit_image=carrier)
        server.save(self.root / "artifacts/backend.json", proof)
        labels = {"io.clarin.source-sha256": proof["source_sha256"],
                  "org.opencontainers.image.revision": proof["commit"],
                  "io.clarin.build-version": proof["build_version"],
                  "io.clarin.build-recipe-sha256": proof["recipe_sha256"]}
        self.docker.return_value = json.dumps([{"Id": proof["image_id"], "Config": {"Labels": labels}}])
        args = self.root, "backend", self.manifest, self.state
        self.assertEqual(server.build(*args), proof)
        self.docker.return_value = json.dumps([{"Id": "sha256:" + "5" * 64, "Config": {"Labels": labels}}])
        with self.assertRaisesRegex(server.Blocked, "artifact_replaced"):
            server.build(*args)
        recipe.write_text("FROM changed\n")
        with self.assertRaisesRegex(server.Blocked, "invalid_image_receipt"):
            server.build(*args)
        self.process.assert_not_called()


if __name__ == "__main__":
    unittest.main()
