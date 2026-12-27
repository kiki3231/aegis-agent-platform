"""Safety and lifecycle contracts for the disposable Docker harness."""

import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest import mock


SPEC = importlib.util.spec_from_file_location("verification_stack", Path(__file__).with_name("stack.py"))
stack = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(stack)


class StackContractTests(unittest.TestCase):
    def state(self):
        identifier = "12345678-1234-4123-8123-123456789abc"
        prefix = "aegis-e2e-" + identifier[:12]
        return {"id": identifier, "containers": {service: prefix + "-" + service.replace("_", "-") for service in stack.SERVICES},
                "network": prefix + "-net", "phase": "ready"}

    def test_missing_state_is_refused(self):
        with tempfile.TemporaryDirectory() as directory:
            with self.assertRaisesRegex(ValueError, "does not exist"):
                stack.load_state(Path(directory) / "missing.json")

    def test_relative_state_path_is_refused(self):
        with self.assertRaisesRegex(ValueError, "absolute path"):
            stack.absolute_path("state.json")

    def test_resource_names_must_match_full_state_identity(self):
        state = self.state()
        state["containers"]["postgres"] = "ap-postgres"
        with self.assertRaisesRegex(ValueError, "resource names"):
            stack.validate_state(state)

    def test_wrong_label_is_refused_before_any_deletion(self):
        state = self.state()
        response = subprocess.CompletedProcess([], 0, json.dumps([{"Config": {"Labels": {stack.LABEL: "another-run"}}}]), "")
        with mock.patch.object(stack.subprocess, "run", return_value=response), mock.patch.object(stack, "run") as mutation:
            with self.assertRaisesRegex(ValueError, "mismatched ownership label"):
                stack.cleanup(state, Path("unused.json"))
            mutation.assert_not_called()

    def test_complete_resource_set_is_checked_before_deletion(self):
        state = self.state()
        with mock.patch.object(stack, "inspect_owned", side_effect=[{"Id": "owned-container"}, ValueError("wrong label")]), mock.patch.object(stack, "run") as mutation:
            with self.assertRaises(ValueError):
                stack.cleanup(state, Path("unused.json"))
            mutation.assert_not_called()

    def test_wrong_network_ownership_prevents_all_container_deletion(self):
        state = self.state()
        inspections = [{"Id": "container-" + str(index)} for index in range(len(stack.SERVICES))]
        inspections.append(ValueError("wrong network label"))
        with mock.patch.object(stack, "inspect_owned", side_effect=inspections), mock.patch.object(stack, "run") as mutation:
            with self.assertRaisesRegex(ValueError, "network label"):
                stack.cleanup(state, Path("unused.json"))
            mutation.assert_not_called()

    def test_all_services_are_labelled_and_publish_only_dynamic_loopback_ports(self):
        state = self.state()
        state["project"] = "test-project"
        document = stack.compose_document(state, Path.cwd(), Path.cwd())
        self.assertNotIn("volumes", document)
        self.assertEqual(document["networks"]["verification"]["labels"], {stack.LABEL: state["id"]})
        for service in document["services"].values():
            self.assertEqual(service["labels"], {stack.LABEL: state["id"]})
            for binding in service["ports"]:
                self.assertEqual(binding["host_ip"], "127.0.0.1")
                self.assertEqual(binding["published"], "0")
            for binding in service.get("volumes", []):
                self.assertEqual(binding["type"], "bind")
                self.assertTrue(binding["read_only"])

    def test_observed_wildcard_port_is_refused(self):
        state = self.state()
        state["ports"] = {}
        details = {"NetworkSettings": {"Ports": {"5432/tcp": [{"HostIp": "0.0.0.0", "HostPort": "5432"}]}}}
        with mock.patch.object(stack, "inspect_owned", return_value=details):
            with self.assertRaisesRegex(ValueError, "loopback-only"):
                stack.resolve_ports(state)

    def test_both_engines_receive_verified_readonly_stdio_binary(self):
        state = self.state()
        state["project"] = "test-project"
        binaries = Path.cwd() / "verified-bin"
        document = stack.compose_document(state, Path.cwd(), binaries)
        for name in ("engine-a", "engine-b"):
            bindings = document["services"][name]["volumes"]
            self.assertIn(stack.bind(binaries / "mcp-demo", "/app/mcp-demo"), bindings)

    def test_doctor_rejects_engine_stdio_binary_hash_mismatch(self):
        state = self.state()
        state.update({"commit": "recorded", "binaries": "verified-bin", "mcp_stdio_command": "/app/mcp-demo"})
        manifest = {"binaries": [{"name": "engine", "sha256": "engine-hash"}, {"name": "mcp-demo", "sha256": "demo-hash"}]}
        network = {"Id": "network-id", "Name": state["network"]}
        container = {"State": {"Running": True}, "Image": "image", "Config": {"Image": "test"}, "Created": "now"}
        state["containers"] = {"engine_a": state["containers"]["engine_a"]}
        with tempfile.TemporaryDirectory() as directory, mock.patch.object(stack, "binary_manifest", return_value=manifest), mock.patch.object(stack, "inspect_owned", side_effect=[network, container]), mock.patch.object(stack, "resolve_ports"), mock.patch.object(stack, "run", side_effect=["engine-hash /proc/1/exe", "wrong-hash /app/mcp-demo"]) as execute:
            with self.assertRaisesRegex(ValueError, "stdio.*recorded build"):
                stack.doctor(state, Path(directory) / "state.json")
            self.assertEqual(execute.call_args.args[-1], "/app/mcp-demo")

    def test_repeated_cleanup_is_safe(self):
        state = self.state()
        with tempfile.TemporaryDirectory() as directory, mock.patch.object(stack, "inspect_owned", return_value=None), mock.patch.object(stack, "run") as mutation:
            path = Path(directory) / "state.json"
            stack.cleanup(state, path)
            stack.cleanup(state, path)
            self.assertEqual(state["phase"], "cleaned")
            mutation.assert_not_called()

    def test_existing_ready_launch_only_observes(self):
        state = self.state()
        with tempfile.TemporaryDirectory() as directory, mock.patch.object(stack, "doctor") as doctor, mock.patch.object(stack, "run") as mutation:
            path = Path(directory) / "state.json"
            stack.write_json(path, state)
            self.assertEqual(stack.launch(path, path.parent), state)
            doctor.assert_called_once()
            mutation.assert_not_called()

    def test_nonzero_native_exit_is_failure(self):
        response = subprocess.CompletedProcess([], 9, "partial output", "required operation failed")
        with mock.patch.object(stack.subprocess, "run", return_value=response):
            with self.assertRaisesRegex(RuntimeError, "exited 9"):
                stack.run("docker", "version")

    def test_native_timeout_is_failure(self):
        with mock.patch.object(stack.subprocess, "run", side_effect=subprocess.TimeoutExpired("docker", 3)):
            with self.assertRaisesRegex(RuntimeError, "timed out"):
                stack.run("docker", "version", timeout=3)

    def test_launch_failure_captures_before_cleanup_even_when_capture_fails(self):
        actions = []
        with tempfile.TemporaryDirectory() as directory:
            binaries = Path(directory) / "bin"
            binaries.mkdir()
            for name in ("engine", "ingest", "mcp-demo", "admin.jar"):
                (binaries / name).write_bytes(b"verified")
            state_path = Path(directory) / "state.json"
            def capture(state, path):
                actions.append("capture")
                raise RuntimeError("capture unavailable")
            def cleanup(state, path):
                actions.append("cleanup")
            with mock.patch.object(stack, "binary_manifest"), mock.patch.object(stack, "run", side_effect=["commit", RuntimeError("compose failed")]), mock.patch.object(stack, "capture", side_effect=capture), mock.patch.object(stack, "cleanup", side_effect=cleanup):
                with self.assertRaisesRegex(RuntimeError, "Launch failed"):
                    stack.launch(state_path, binaries)
            self.assertEqual(actions, ["capture", "cleanup"])
            self.assertEqual(stack.load_state(state_path)["phase"], "launch_failed")

    def test_doctor_checks_recorded_commit_before_live_inspection(self):
        state = self.state()
        state.update({"commit": "running-commit", "binaries": "recorded-binaries"})
        with mock.patch.object(stack, "binary_manifest", side_effect=ValueError("stop after provenance")) as manifest, mock.patch.object(stack, "inspect_owned") as inspect:
            with self.assertRaisesRegex(ValueError, "provenance"):
                stack.doctor(state, Path("unused.json"))
            manifest.assert_called_once_with("recorded-binaries", "running-commit")
            inspect.assert_not_called()

    def test_doctor_refreshes_dynamic_ports_before_health_checks(self):
        state = self.state()
        state.update({"commit": "running-commit", "binaries": "recorded-binaries", "ports": {"engine_a": 31000}, "urls": {"engine_a": "http://127.0.0.1:31000"}})
        def refresh(current):
            current["ports"]["engine_a"] = 32000
            current["urls"]["engine_a"] = "http://127.0.0.1:32000"
        manifest = {"binaries": []}
        network = {"Id": "network-id", "Name": state["network"]}
        container = {"State": {"Running": False}, "Image": "image", "Config": {"Image": "test"}, "Created": "now"}
        with tempfile.TemporaryDirectory() as directory, mock.patch.object(stack, "binary_manifest", return_value=manifest), mock.patch.object(stack, "inspect_owned", side_effect=[network, container]), mock.patch.object(stack, "resolve_ports", side_effect=refresh) as resolve:
            path = Path(directory) / "state.json"
            with self.assertRaisesRegex(RuntimeError, "not healthy"):
                stack.doctor(state, path)
            resolve.assert_called_once_with(state)
            saved = stack.load_state(path)
            self.assertEqual(saved["ports"]["engine_a"], 32000)
            self.assertEqual(saved["urls"]["engine_a"], "http://127.0.0.1:32000")

    def test_manifest_rejects_commit_mismatch_and_modified_binary(self):
        with tempfile.TemporaryDirectory() as directory:
            binaries = Path(directory)
            artifacts = []
            for name in ("engine", "ingest", "mcp-demo", "admin.jar"):
                (binaries / name).write_bytes(name.encode())
                artifacts.append({"name": name, "sha256": hashlib.sha256(name.encode()).hexdigest()})
            stack.write_json(binaries / "manifest.json", {"commit": "recorded", "checks": [{"passed": True}], "binaries": artifacts})
            self.assertEqual(stack.binary_manifest(binaries, "recorded")["commit"], "recorded")
            with self.assertRaisesRegex(ValueError, "recorded commit"):
                stack.binary_manifest(binaries, "different")
            (binaries / "engine").write_bytes(b"modified")
            with self.assertRaisesRegex(ValueError, "hash differs"):
                stack.binary_manifest(binaries, "recorded")

    def test_cleanup_uses_immutable_ids_and_continues_after_failure(self):
        state = self.state()
        identifiers = [{"Id": "container-" + str(i)} for i in range(len(stack.SERVICES))]
        network = {"Id": "network-id"}
        inspections = identifiers + [network] + [dict(item) for item in reversed(identifiers)] + [network]
        mutations = [RuntimeError("one removal failed")] + [""] * len(stack.SERVICES)
        with tempfile.TemporaryDirectory() as directory, mock.patch.object(stack, "inspect_owned", side_effect=inspections), mock.patch.object(stack, "run", side_effect=mutations) as mutation:
            with self.assertRaisesRegex(RuntimeError, "Cleanup incomplete"):
                stack.cleanup(state, Path(directory) / "state.json")
            self.assertEqual(state["phase"], "cleanup_failed")
            self.assertEqual(mutation.call_count, len(stack.SERVICES) + 1)
            self.assertEqual(mutation.call_args_list[0].args[-1], "container-9")
            self.assertEqual(mutation.call_args_list[-1].args[-1], "network-id")


if __name__ == "__main__":
    unittest.main()
