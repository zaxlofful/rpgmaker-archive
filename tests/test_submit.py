import json
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from scripts import submit


class SubmitTests(unittest.TestCase):
    def test_compute_pending_urls_subtractions(self):
        discovered = {
            "https://forums.rpgmakerweb.com/threads/a.1/": {},
            "https://forums.rpgmakerweb.com/threads/b.2/": {},
            "https://forums.rpgmakerweb.com/threads/c.3/": {},
            "https://forums.rpgmakerweb.com/threads/d.4/": {},
        }
        archived = {"https://forums.rpgmakerweb.com/threads/a.1/"}
        failed = {"https://forums.rpgmakerweb.com/threads/b.2/"}
        excluded = {"https://forums.rpgmakerweb.com/threads/c.3/"}

        pending = submit.compute_pending_urls(discovered, archived, failed, excluded)
        self.assertEqual(pending, ["https://forums.rpgmakerweb.com/threads/d.4/"])

    def test_shard_assignment_deterministic(self):
        url = "https://forums.rpgmakerweb.com/threads/demo.99/"
        a = submit.shard_assignment(url, 10)
        b = submit.shard_assignment(url, 10)
        self.assertEqual(a, b)
        self.assertTrue(0 <= a < 10)

    def test_append_jsonl(self):
        with tempfile.TemporaryDirectory() as td:
            path = Path(td) / "out.jsonl"
            submit.append_jsonl(path, {"url": "u1"})
            submit.append_jsonl(path, {"url": "u2"})
            lines = path.read_text(encoding="utf-8").strip().splitlines()
            self.assertEqual(len(lines), 2)
            self.assertEqual(json.loads(lines[0])["url"], "u1")
            self.assertEqual(json.loads(lines[1])["url"], "u2")

    @mock.patch("scripts.submit.waybackpy.Url")
    def test_wayback_existing_capture(self, mock_url_cls):
        mock_wayback = mock.Mock()
        mock_wayback.newest.return_value = mock.Mock(
            archive_url="https://web.archive.org/web/20260612000000/https://forums.rpgmakerweb.com/threads/a.1/",
            timestamp="20260612000000",
        )
        mock_url_cls.return_value = mock_wayback

        result = submit.submit_or_detect_existing("https://forums.rpgmakerweb.com/threads/a.1/", None)
        self.assertTrue(result.already_present)
        self.assertEqual(result.archive_timestamp, "20260612000000")

    @mock.patch("scripts.submit.waybackpy.Url")
    def test_wayback_save_when_missing(self, mock_url_cls):
        mock_wayback = mock.Mock()
        mock_wayback.newest.side_effect = Exception("No capture")
        mock_wayback.save.return_value = mock.Mock(
            archive_url="https://web.archive.org/web/20260612120000/https://forums.rpgmakerweb.com/threads/b.2/",
            timestamp="20260612120000",
        )
        mock_url_cls.return_value = mock_wayback

        result = submit.submit_or_detect_existing("https://forums.rpgmakerweb.com/threads/b.2/", None)
        self.assertFalse(result.already_present)
        self.assertEqual(result.archive_timestamp, "20260612120000")


if __name__ == "__main__":
    unittest.main()
