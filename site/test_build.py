"""Checks for the page sources: both languages fill the same template completely."""

import json
import re
import unittest
from string import Template

import build


def load(filename):
    return json.loads((build.SOURCE / filename).read_text(encoding="utf-8"))


class PageSources(unittest.TestCase):
    def setUp(self):
        self.text = (build.SOURCE / "index.html.tmpl").read_text(encoding="utf-8")
        self.contents = {lang: load(filename) for lang, (_page, _label, filename) in build.PAGES.items()}

    def test_languages_have_the_same_keys(self):
        en, zh = self.contents["en"], self.contents["zh-Hant-TW"]
        self.assertEqual(set(en["strings"]), set(zh["strings"]))
        self.assertEqual(set(en["links"]), set(zh["links"]))

    def test_template_needs_only_known_keys(self):
        for lang, content in self.contents.items():
            known = set(content["strings"]) | {f"link_{k}" for k in content["links"]} | set(build.FIXED)
            self.assertEqual(build.template_keys(self.text) - known, set(), lang)

    def test_strings_use_only_known_links(self):
        for lang, content in self.contents.items():
            links = {f"link_{k}" for k in content["links"]}
            for key, value in content["strings"].items():
                self.assertEqual(build.template_keys(value) - links, set(), f"{lang} {key}")

    def test_rendered_pages_leave_nothing_unfilled(self):
        for lang, content in self.contents.items():
            html = build.render(content, Template(self.text), lang=lang,
                                version="1.2.3", revision="abc1234", date="2024-01-02")
            self.assertIsNone(re.search(r"\$[a-z_{]|\{(version|date|revision)\}", html), lang)
            self.assertIn(f'<html lang="{lang}">', html)
            anchors = build.Anchors()
            anchors.feed(html)
            self.assertEqual(anchors.links - anchors.ids, set(), lang)

    def test_language_switch_points_at_the_other_page(self):
        html = build.render(self.contents["en"], Template(self.text), lang="en",
                            version="1", revision="r", date="2024-01-02")
        self.assertIn('href="zh-TW/index.html">中文</a>', html)
        self.assertNotIn('href="index.html">English</a>', html)


if __name__ == "__main__":
    unittest.main()
