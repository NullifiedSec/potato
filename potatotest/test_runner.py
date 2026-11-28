import unittest
from runner import percentile, Resources, markdown, load
from unittest.mock import patch

class Tests(unittest.TestCase):
    def test_percentile(self):
        self.assertEqual(percentile(list(range(1,101)), .95), 95)
        self.assertEqual(percentile([4], .99), 4)
        self.assertIsNone(percentile([], .95))
    def test_resources(self):
        p = Resources()
        p.feed('<link rel="stylesheet" href="/a.css"><img src="/x.png"><script></script>')
        self.assertEqual(p.urls, ["/a.css", "/x.png"])
        self.assertEqual(p.scripts, 1)
    def test_fail_fast_load(self):
        with patch("runner.request", side_effect=OSError("test connection failure")):
            r = load(1,[{"name":"fixture"}],4,5,None,fail_fast=True)
        self.assertTrue(r["aborted_on_error"])
        self.assertGreaterEqual(r["errors"],1)
        self.assertLessEqual(r["errors"],4)
        self.assertEqual(r["successes"],0)
    def test_failed_report(self):
        r = {"utc":"test","image_id":"id","host":"host","manifest_sha256":"sha",
             "runs":[{"profile":"absolute","passed":False,"error":"limit not enforced"}]}
        self.assertIn("FAIL", markdown(r))
        self.assertIn("limit not enforced", markdown(r))

if __name__ == "__main__":
    unittest.main()
