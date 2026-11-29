import contextlib
import hashlib
import io
import unittest
from unittest.mock import call, patch
from urllib.error import HTTPError

import check


class DownloadTest(unittest.TestCase):
    def setUp(self):
        self.name = "StatusCode.csv"
        self.url = check.SOURCES[self.name]

    def http_error(self, code):
        return HTTPError(self.url, code, "", None, io.BytesIO())

    def test_two_temporary_http_errors_before_success(self):
        expected = b"reviewed schema"
        results = [self.http_error(500), self.http_error(502), io.BytesIO(expected)]
        digest = hashlib.sha256(expected).hexdigest()
        with (
            patch("builtins.open", return_value=io.StringIO(f"{digest} {self.name}\n")),
            patch.object(check.urllib.request, "urlopen", side_effect=results) as urlopen,
            patch("time.sleep") as sleep,
            contextlib.redirect_stdout(io.StringIO()),
        ):
            self.assertEqual(check.fetch(), {self.name: expected.decode()})
        self.assertEqual(urlopen.call_args_list, [call(self.url, timeout=300)] * 3)
        self.assertEqual(sleep.call_args_list, [call(1), call(2)])

    def test_persistent_http_error_raises_after_three_attempts(self):
        results = [self.http_error(500) for _ in range(3)]
        with (
            patch.object(check.urllib.request, "urlopen", side_effect=results) as urlopen,
            patch("time.sleep"),
            contextlib.redirect_stdout(io.StringIO()),
        ):
            with self.assertRaises(HTTPError) as raised:
                check.download(self.name)
        self.assertEqual(raised.exception.code, 500)
        self.assertEqual(urlopen.call_count, 3)

    def test_nontransient_http_error_raises_immediately(self):
        with patch.object(check.urllib.request, "urlopen", side_effect=self.http_error(404)) as urlopen:
            with self.assertRaises(HTTPError) as raised:
                check.download(self.name)
        self.assertEqual(raised.exception.code, 404)
        urlopen.assert_called_once_with(self.url, timeout=300)

    def test_fetch_checks_reviewed_digest(self):
        with (
            patch.object(check, "download", return_value=b"changed upstream bytes") as download,
            contextlib.redirect_stdout(io.StringIO()),
        ):
            with self.assertRaises(SystemExit) as raised:
                check.fetch()
        self.assertEqual(raised.exception.code, 2)
        download.assert_called_once()


if __name__ == "__main__":
    unittest.main()
