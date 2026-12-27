import importlib.util
from pathlib import Path
import unittest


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


if __name__ == "__main__":
    unittest.main()
