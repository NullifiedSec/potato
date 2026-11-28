import importlib.util
from pathlib import Path
import unittest
spec=importlib.util.spec_from_file_location("assetbuild",Path(__file__).with_name("build.py"))
mod=importlib.util.module_from_spec(spec);spec.loader.exec_module(mod)
class SVGTests(unittest.TestCase):
    def test_safe(self):
        out=mod.safe_svg(b'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><title>Potato &amp; friend</title><path d="M 0 0 L 9 9" stroke="#123456"/></svg>')
        self.assertIn(b'Potato &amp; friend',out)
        self.assertEqual(out,mod.safe_svg(out))
    def test_reject(self):
        cases=[
          b'<script>alert(1)</script>',
          b'<image href="https://example.org/a.png"/>',
          b'<foreignObject/>',
          b'<rect onclick="alert(1)"/>',
          b'<path fill="url(https://example.org/a)"/>',
          b'<g style="fill:red"/>',
          b'<use href="#x"/>',
          b'<animate attributeName="x"/>',
          b'<path d="M 1e999 0"/>',
          b'<g xmlns="https://example.org/"/>',
        ]
        for case in cases:
            with self.subTest(case=case):
                with self.assertRaises(ValueError):mod.safe_svg(b'<svg xmlns="http://www.w3.org/2000/svg">'+case+b'</svg>')
        for raw in [b'<!DOCTYPE svg [<!ENTITY x SYSTEM "file:///etc/passwd">]><svg/>',b'<?xml-stylesheet href="https://example.org/x"?><svg/>']:
            with self.assertRaises(ValueError):mod.safe_svg(raw)
if __name__=="__main__":unittest.main()
