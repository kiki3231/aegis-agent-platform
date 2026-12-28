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

    def test_go_runtime_services_use_supported_alpine(self):
        for service in ("engine_a", "engine_b", "ingest", "mcp"):
            self.assertEqual(stack.IMAGES[service], "alpine:3.24")

    def test_admin_explicit_redis_timeouts_are_exercised(self):
        state = self.state()
        state["project"] = "test-project"
        environment = stack.compose_document(state, Path.cwd(), Path.cwd())["services"]["admin"]["environment"]
        self.assertEqual(environment["SPRING_DATA_REDIS_TIMEOUT"], "2s")
        self.assertEqual(environment["SPRING_DATA_REDIS_CONNECT_TIMEOUT"], "2s")

    def test_cached_images_are_inspected_without_pull_and_deduplicated(self):
        details = [{"Id": "sha256:verified", "RepoDigests": ["alpine@sha256:digest"], "RepoTags": ["alpine:3.24"]}]
        with tempfile.TemporaryDirectory() as directory, mock.patch.object(stack, "run", side_effect=["cached-id", json.dumps(details)]) as execute:
            report = stack.prepare_images(Path(directory), ["alpine:3.24", "alpine:3.24"])
            self.assertTrue(report["complete"])
            self.assertEqual(len(report["images"]), 1)
            self.assertEqual(report["images"][0]["image_id"], "sha256:verified")
            self.assertEqual(report["images"][0]["repo_digests"], ["alpine@sha256:digest"])
            self.assertEqual(execute.call_count, 2)
            self.assertEqual(execute.call_args_list[0].args, ("docker", "image", "ls", "--quiet", "--filter", "reference=alpine:3.24"))
            self.assertTrue(all(command["passed"] for command in report["commands"]))

    def test_missing_image_is_pulled_once_before_inspection(self):
        details = [{"Id": "sha256:pulled", "RepoDigests": ["alpine@sha256:digest"]}]
        with tempfile.TemporaryDirectory() as directory, mock.patch.object(stack, "run", side_effect=["", "download completed", json.dumps(details)]) as execute:
            report = stack.prepare_images(Path(directory), ["alpine:3.24"])
            self.assertFalse(report["images"][0]["cached"])
            self.assertEqual(execute.call_args_list[1].args, ("docker", "image", "pull", "alpine:3.24"))
            self.assertLessEqual(execute.call_args_list[1].kwargs["timeout"], 120)
            self.assertEqual(report["commands"][1]["output"], "download completed")

    def test_registry_failure_is_recorded_and_propagated(self):
        with tempfile.TemporaryDirectory() as directory, mock.patch.object(stack, "run", side_effect=["", RuntimeError("registry unavailable")]):
            with self.assertRaisesRegex(RuntimeError, "registry unavailable"):
                stack.prepare_images(Path(directory), ["alpine:3.24"])
            saved = json.loads((Path(directory) / "images-preparation.json").read_text(encoding="utf-8"))
            self.assertFalse(saved["complete"])
            self.assertFalse(saved["commands"][-1]["passed"])
            self.assertIn("registry unavailable", saved["error"])

    def test_empty_inspection_result_is_a_failure(self):
        with tempfile.TemporaryDirectory() as directory, mock.patch.object(stack, "run", side_effect=["cached", "[]"]):
            with self.assertRaisesRegex(ValueError, "unambiguous identity"):
                stack.prepare_images(Path(directory), ["alpine:3.24"])
            saved = json.loads((Path(directory) / "images-preparation.json").read_text(encoding="utf-8"))
            self.assertFalse(saved["complete"])
            self.assertEqual(saved["images"], [])

    def test_image_preparation_total_deadline_is_bounded(self):
        with tempfile.TemporaryDirectory() as directory, mock.patch.object(stack.time, "monotonic", side_effect=[0, 601]), mock.patch.object(stack, "run") as execute:
            with self.assertRaisesRegex(RuntimeError, "600s deadline"):
                stack.prepare_images(Path(directory), ["alpine:3.24"])
            execute.assert_not_called()

    def test_daemon_list_or_inspection_failure_does_not_become_a_cache_miss(self):
        for outcomes, commands in (([RuntimeError("daemon down")], 1), (["cached", RuntimeError("inspect failed")], 2)):
            with self.subTest(outcomes=str(outcomes)), tempfile.TemporaryDirectory() as directory, mock.patch.object(stack, "run", side_effect=outcomes) as execute:
                with self.assertRaises(RuntimeError):
                    stack.prepare_images(Path(directory), ["alpine:3.24"])
                self.assertEqual(execute.call_count, commands)
                self.assertFalse(any(call.args[:3] == ("docker", "image", "pull") for call in execute.call_args_list))

    def test_image_preparation_fails_before_resource_state_and_without_fake_cleanup(self):
        with tempfile.TemporaryDirectory() as directory:
            binaries = Path(directory) / "bin"
            binaries.mkdir()
            for name in ("engine", "ingest", "mcp-demo", "admin.jar"):
                (binaries / name).write_bytes(b"verified")
            state = Path(directory) / "state.json"
            with mock.patch.object(stack, "binary_manifest"), mock.patch.object(stack, "run", return_value="commit") as execute, mock.patch.object(stack, "prepare_images", side_effect=RuntimeError("image unavailable")) as prepare, mock.patch.object(stack, "capture") as capture, mock.patch.object(stack, "cleanup") as cleanup:
                with self.assertRaisesRegex(RuntimeError, "image unavailable"):
                    stack.launch(state, binaries)
                prepare.assert_called_once_with(state.parent)
                self.assertFalse(state.exists())
                self.assertFalse((state.parent / "compose.json").exists())
                self.assertEqual(execute.call_count, 1)
                capture.assert_not_called()
                cleanup.assert_not_called()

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
            with mock.patch.object(stack, "binary_manifest"), mock.patch.object(stack, "prepare_images"), mock.patch.object(stack, "run", side_effect=["commit", RuntimeError("compose failed")]), mock.patch.object(stack, "capture", side_effect=capture), mock.patch.object(stack, "cleanup", side_effect=cleanup):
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
