import importlib.util
from pathlib import Path
import unittest
from unittest import mock
import tempfile


SPEC = importlib.util.spec_from_file_location("aegis_driver", Path(__file__).with_name("drive.py"))
DRIVER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(DRIVER)


class StreamingParserTests(unittest.TestCase):
    def test_id_after_data_and_multiline_crlf(self):
        frames = list(DRIVER.events_from_lines([b"event: done\r\n", b'data: {"ok":\r\n', b"data: true}\r\n", b"id: 9\r\n", b"\r\n"]))
        self.assertEqual(frames, [{"event": "done", "data": {"ok": True}, "id": 9}])

    def test_comments_and_metadata_do_not_create_fake_events(self):
        frames = list(DRIVER.events_from_lines([b": heartbeat\n", b"\n", b"id: 1\n", b"\n"]))
        self.assertEqual(frames, [])

    def test_unterminated_frame_is_not_committed(self):
        self.assertEqual(list(DRIVER.events_from_lines([b'event: done\n', b'data: {"ok":true}\n'])), [])

    def test_invalid_json_is_a_failure(self):
        with self.assertRaises(ValueError):
            list(DRIVER.events_from_lines([b"data: broken\n", b"\n"]))


class EvidenceTests(unittest.TestCase):
    def driver(self, directory):
        path = Path(directory) / "state.json"
        path.write_text('{"urls":{"admin":"http://127.0.0.1:1"},"id":"test","commit":"test","mcp_stdio_command":"/app/mcp-demo"}', encoding="utf-8")
        return DRIVER.Driver(path)

    def test_database_observation_forces_read_only_and_is_recorded(self):
        with tempfile.TemporaryDirectory() as directory:
            driver = self.driver(directory)
            with mock.patch.object(driver, "owned_container", return_value="owned-postgres"), mock.patch.object(driver, "docker", return_value="1") as docker:
                self.assertEqual(driver.sql("SELECT count(*) FROM messages"), "1")
                self.assertIn("PGOPTIONS=-c default_transaction_read_only=on", docker.call_args.args)
            self.assertEqual(driver.actions[-1]["result"], "1")
            with self.assertRaises(AssertionError):
                driver.sql("DELETE FROM messages")

    def test_login_failure_preserves_evidence(self):
        with tempfile.TemporaryDirectory() as directory:
            driver = self.driver(directory)
            with mock.patch.object(driver, "login", side_effect=RuntimeError("login failed")):
                with self.assertRaisesRegex(RuntimeError, "login failed"):
                    driver.run([])
            self.assertTrue((driver.directory / "actions.json").is_file())
            self.assertTrue((driver.directory / "results.json").is_file())

    def test_mcp_checks_private_http_rejection_and_real_stdio_registration(self):
        with tempfile.TemporaryDirectory() as directory:
            driver = self.driver(directory)
            private_name = driver.prefix + "-mcp-http-private"
            stdio_name = driver.prefix + "-mcp-stdio"
            registrations = []
            def api(method, path, body=None, **kwargs):
                if method == "GET" and path.endswith("/versions"):
                    return [{"workers": [{"definition": {"name": "worker"}, "agent_version": 1}]}]
                if method == "POST" and path == "/api/v1/mcp-servers":
                    registrations.append(body)
                    return {"id": len(registrations), **body}
                self.fail("unexpected API call")
            def docker(*arguments):
                if arguments[0] == "logs":
                    return "msg=mcp_apply_spec_failed server=" + private_name + ' err="禁止访问内网地址 172.18.0.2 (dns-rebind guard)"\n' + "msg=mcp_attached server=" + stdio_name + " tools=2 transport=stdio\n"
                if arguments[0] == "exec":
                    name = arguments[-2].rsplit("/", 1)[-1]
                    return DRIVER.json.dumps(next(item for item in registrations if item["name"] == name))
                self.fail("unexpected Docker call")
            chats = [([{"event": "done", "data": {"final_answer": "42"}}], {}),
                     ([{"event": "tool_result", "data": {"result": "verification-mcp-echo"}}], {})]
            with mock.patch.object(driver, "create_agent", side_effect=[1, 2, 3]), mock.patch.object(driver, "chat", side_effect=chats), mock.patch.object(driver, "api", side_effect=api), mock.patch.object(driver, "sql", return_value="1") as sql, mock.patch.object(driver, "owned_container", side_effect=lambda service: service), mock.patch.object(driver, "docker", side_effect=docker):
                driver.supervisor_mcp()
            self.assertEqual([item["transport"] for item in registrations], ["streamable_http", "stdio"])
            self.assertEqual(registrations[0]["endpoint"], "http://mcp:18080")
            self.assertEqual(registrations[1]["endpoint"], "/app/mcp-demo")
            self.assertEqual(registrations[1]["args"], ["-mode=stdio"])
            self.assertTrue(all("aggregate_id='" in call.args[0] for call in sql.call_args_list))
            self.assertTrue(any(action.get("evidence") == "MCP private HTTP rejected" for action in driver.actions))
            self.assertTrue(any(action.get("evidence") == "MCP stdio tools/list completed" for action in driver.actions))

    def test_mcp_log_matching_never_accepts_failure_or_another_server(self):
        with tempfile.TemporaryDirectory() as directory:
            driver = self.driver(directory)
            logs = "msg=mcp_apply_spec_failed server=target err=failed\nmsg=mcp_attached server=target-other tools=2\n"
            with mock.patch.object(driver, "owned_container", return_value="engine"), mock.patch.object(driver, "docker", return_value=logs):
                self.assertEqual(driver.mcp_log("engine_a", "mcp_attached", "target"), "")

    def test_docker_logs_retains_stderr_application_logs(self):
        with tempfile.TemporaryDirectory() as directory:
            driver = self.driver(directory)
            completed = DRIVER.subprocess.CompletedProcess([], 0, "stdout log\n", "stderr log\n")
            with mock.patch.object(DRIVER.subprocess, "run", return_value=completed):
                self.assertIn("stderr log", driver.docker("logs", "owned-engine"))
                self.assertEqual(driver.docker("inspect", "owned-engine"), "stdout log")


if __name__ == "__main__":
    unittest.main()
