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
        path.write_text('{"urls":{"admin":"http://127.0.0.1:1"},"id":"test","commit":"test"}', encoding="utf-8")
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


if __name__ == "__main__":
    unittest.main()
