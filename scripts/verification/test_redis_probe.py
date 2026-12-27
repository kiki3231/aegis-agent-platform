"""Contracts for Redis unavailability without touching a real Docker daemon."""

import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest import mock


SPEC = importlib.util.spec_from_file_location("redis_probe", Path(__file__).with_name("redis_probe.py"))
probe = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(probe)


class RedisProbeTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.directory = Path(self.temporary.name)
        self.state_path = self.directory / "state.json"
        self.state = {"phase": "ready", "id": "owned-stack", "commit": "test-commit",
                      "containers": {"redis": "owned-redis"}, "urls": {"fixture": "http://127.0.0.1:1234"}}
        self.paused = False
        self.pause_error = None
        self.driver = mock.Mock()
        self.driver.directory = self.directory
        self.driver.prefix = "verify-unique"
        self.driver.sql.return_value = "0"
        self.driver.docker.return_value = "PONG"
        self.driver.chat.side_effect = [
            ([{"event": "error", "data": {"code": "REDIS_UNAVAILABLE"}}], {}),
            ([{"event": "done", "data": {"final_answer": "verify-unique-redis-restored-normal-request"}}], {})]
        self.driver.event.side_effect = lambda events, name: next(event["data"] for event in events if event["event"] == name)
        self.driver.wait.side_effect = lambda description, predicate, timeout: self.assertTrue(predicate())
        self.load = self.patch(probe.stack, "load_state", return_value=self.state)
        self.factory = self.patch(probe.drive, "Driver", return_value=self.driver)
        self.inspect = self.patch(probe.stack, "inspect_owned", side_effect=self.inspect_owned)
        self.execute = self.patch(probe.stack, "run", side_effect=self.run_command)
        self.doctor = self.patch(probe.stack, "doctor")
        self.observations = self.patch(probe, "observations", return_value={"requests": []})

    def patch(self, owner, name, **kwargs):
        patcher = mock.patch.object(owner, name, **kwargs)
        result = patcher.start()
        self.addCleanup(patcher.stop)
        return result

    def inspect_owned(self, identifier, stack_id):
        self.assertIn(identifier, ("owned-redis", "immutable-redis-id"))
        self.assertEqual(stack_id, "owned-stack")
        return {"Id": "immutable-redis-id", "State": {"Running": True, "Paused": self.paused,
                                                       "Health": {"Status": "healthy"}}}

    def run_command(self, *arguments, timeout):
        self.assertEqual(arguments[0], "docker")
        self.assertEqual(arguments[2], "immutable-redis-id")
        self.assertEqual(timeout, 30)
        self.assertIn(arguments[1], ("pause", "unpause"))
        self.paused = arguments[1] == "pause"
        if self.paused and self.pause_error:
            raise self.pause_error
        return ""

    def report(self):
        return json.loads((self.directory / "redis-failclosed.json").read_text(encoding="utf-8"))

    def test_success_proves_rejection_recovery_and_strict_doctor(self):
        report = probe.run_probe(self.state_path)
        self.assertTrue(report["passed"])
        self.assertTrue(report["restored"])
        self.assertEqual(report["llm_calls"], 0)
        self.assertEqual(report["persisted_runs"], 0)
        self.load.assert_called_once_with(self.state_path.resolve())
        self.assertEqual([call.args[1] for call in self.execute.call_args_list], ["pause", "unpause"])
        self.doctor.assert_called_once_with(self.state, self.state_path.resolve())
        self.driver.save.assert_called_once()
        self.assertEqual(self.report(), report)

    def test_chat_failure_restores_redis_and_keeps_failure(self):
        self.driver.chat.side_effect = RuntimeError("chat failed")
        with self.assertRaisesRegex(RuntimeError, "chat failed"):
            probe.run_probe(self.state_path)
        self.assertFalse(self.paused)
        self.assertTrue(self.report()["restored"])
        self.assertFalse(self.report()["passed"])
        self.driver.save.assert_called_once()

    def test_pause_took_effect_then_timed_out_is_compensated(self):
        self.pause_error = RuntimeError("pause command timed out")
        with self.assertRaisesRegex(RuntimeError, "pause command timed out"):
            probe.run_probe(self.state_path)
        self.assertFalse(self.paused)
        self.assertTrue(self.report()["restored"])
        self.assertEqual([call.args[1] for call in self.execute.call_args_list], ["pause", "unpause"])
        self.driver.chat.assert_not_called()

    def test_label_mismatch_refuses_all_mutation(self):
        self.inspect.side_effect = ValueError("mismatched ownership label")
        with self.assertRaisesRegex(ValueError, "ownership label"):
            probe.run_probe(self.state_path)
        self.execute.assert_not_called()
        self.driver.chat.assert_not_called()

    def test_doctor_failure_remains_failure_after_recovery(self):
        self.doctor.side_effect = RuntimeError("Doctor failed")
        with self.assertRaisesRegex(RuntimeError, "Doctor failed"):
            probe.run_probe(self.state_path)
        self.assertFalse(self.paused)
        self.assertTrue(self.report()["restored"])
        self.assertFalse(self.report()["passed"])

    def test_durable_run_is_rejected(self):
        self.driver.sql.side_effect = ["0", "1"]
        with self.assertRaisesRegex(AssertionError, "durable run"):
            probe.run_probe(self.state_path)
        self.assertFalse(self.paused)

    def test_old_request_cannot_create_run_after_restoration(self):
        self.driver.sql.side_effect = ["0", "0", "1"]
        with self.assertRaisesRegex(AssertionError, "durable run"):
            probe.run_probe(self.state_path)
        self.assertTrue(self.report()["restored"])
        self.assertFalse(self.report()["passed"])

    def test_old_request_cannot_reach_llm_after_restoration(self):
        self.observations.side_effect = [
            {"requests": []}, {"requests": []},
            {"requests": [{"messages": [{"role": "user", "content": "verify-unique-redis-paused-must-not-execute"}]}]}]
        with self.assertRaisesRegex(AssertionError, "LLM request"):
            probe.run_probe(self.state_path)
        self.assertTrue(self.report()["restored"])
        self.assertFalse(self.report()["passed"])

    def test_failure_cannot_emit_execution_events(self):
        self.driver.chat.side_effect = [([
            {"event": "error", "data": {"code": "REDIS_UNAVAILABLE"}},
            {"event": "token", "data": {"text": "unexpected"}}], {})]
        with self.assertRaisesRegex(AssertionError, "execution output"):
            probe.run_probe(self.state_path)
        self.assertFalse(self.paused)

    def test_unrelated_error_cannot_pass(self):
        self.driver.chat.side_effect = [([{"event": "error", "data": {"code": "UNRELATED"}}], {})]
        with self.assertRaisesRegex(AssertionError, "unrelated reason"):
            probe.run_probe(self.state_path)
        self.assertFalse(self.paused)

    def test_changed_immutable_id_refuses_pause(self):
        self.inspect.side_effect = [self.inspect_owned("owned-redis", "owned-stack"),
                                    {"Id": "replacement-container", "State": {"Running": True, "Paused": False}}]
        with self.assertRaisesRegex(AssertionError, "immutable container ID"):
            probe.run_probe(self.state_path)
        self.execute.assert_not_called()

    def test_canonical_state_failure_prevents_all_resource_access(self):
        self.load.side_effect = ValueError("noncanonical verification ID")
        with self.assertRaisesRegex(ValueError, "noncanonical"):
            probe.run_probe(self.state_path)
        self.inspect.assert_not_called()
        self.factory.assert_not_called()
        self.execute.assert_not_called()

    def test_health_timeout_cannot_reach_doctor_or_pass(self):
        def wait(description, predicate, timeout):
            self.assertEqual(timeout, 30)
            if description.startswith("Docker"):
                raise AssertionError("health timed out")
            self.assertTrue(predicate())
        self.driver.wait.side_effect = wait
        with self.assertRaisesRegex(AssertionError, "health timed out"):
            probe.run_probe(self.state_path)
        self.doctor.assert_not_called()
        self.assertTrue(self.report()["restored"])
        self.assertFalse(self.report()["passed"])

    def test_cli_has_no_repository_override(self):
        with self.assertRaises(SystemExit) as error:
            probe.main(["--state", str(self.state_path), "--repository", "elsewhere"])
        self.assertEqual(error.exception.code, 2)
        self.load.assert_not_called()


if __name__ == "__main__":
    unittest.main()
