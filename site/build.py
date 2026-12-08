#!/usr/bin/env python3
"""Render TopicTree's English and Traditional Chinese product pages.

Usage: python3 site/build.py --output <empty or new folder> [--install-sh <file>]
       [--version <v>] [--revision <short commit>] [--date <YYYY-MM-DD>]
The output folder holds index.html, zh-TW/index.html and shared assets/.
With --install-sh it also holds install.sh at the root.
"""

import argparse
import json
import re
import shutil
import subprocess
from datetime import datetime, timezone
from html import escape
from html.parser import HTMLParser
from pathlib import Path
from posixpath import dirname, relpath
from string import Template

SOURCE = Path(__file__).resolve().parent
PAGES = {
    "en": ("index.html", "English", "content.json"),
    "zh-Hant-TW": ("zh-TW/index.html", "中文", "content.zh-TW.json"),
}
OWN_ASSETS = ("site.css", "site.js")
# The logo kit's files the page uses, copied from assets/ (put there from the kit).
LOGO_ASSETS = (
    "topictree-logo.svg", "topictree-logo-dark.svg", "favicon.ico", "favicon.svg", "apple-touch-icon.png",
    "icon-192.png", "icon-512.png", "icon-maskable-512.png", "site.webmanifest",
)
FIXED = ("lang", "alternates", "language_switch", "asset_path", "release_line")


class Anchors(HTMLParser):
    def __init__(self):
        super().__init__()
        self.ids, self.links = set(), set()

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if a.get("id"):
            if a["id"] in self.ids:
                raise ValueError(f"duplicate anchor: {a['id']}")
            self.ids.add(a["id"])
        if tag == "a" and a.get("href", "").startswith("#"):
            self.links.add(a["href"][1:])


def template_keys(text):
    """The $names a template or string uses."""
    return {m.group("named") or m.group("braced") for m in Template.pattern.finditer(text)
            if m.group("named") or m.group("braced")}


def render(content, template, *, lang, version, revision, date):
    """The page for one language. Strings are HTML; `$link_<name>` in a string is that language's link."""
    page_dir = dirname(PAGES[lang][0]) or "."
    alternates, switch = [], ""
    for locale, (page, label, _filename) in PAGES.items():
        href = escape(relpath(page, page_dir))
        alternates.append(f'<link rel="alternate" hreflang="{locale}" href="{href}">')
        if locale != lang:
            switch += f'<a lang="{locale}" hreflang="{locale}" href="{href}">{label}</a>'
    links = {f"link_{key}": escape(url) for key, url in content["links"].items()}
    strings = {key: Template(value).substitute(links) for key, value in content["strings"].items()}
    strings["release_line"] = strings["release_line"].format(
        version=escape(version), date=f'<time datetime="{escape(date)}">{escape(date)}</time>',
        revision=f"<code>{escape(revision)}</code>")
    return template.substitute(
        strings, **links, lang=lang, alternates="\n".join(alternates), language_switch=switch,
        asset_path=f'{"./" if page_dir == "." else ""}{relpath("assets", page_dir)}')


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--output", required=True, type=Path)
    ap.add_argument("--install-sh", type=Path)
    ap.add_argument("--version", help="release version (default: version in go/main.go)")
    ap.add_argument("--revision", help="short commit (default: current checkout's HEAD)")
    ap.add_argument("--date", metavar="YYYY-MM-DD", help="build date (default: today in UTC)")
    args = ap.parse_args()
    out = args.output
    if out.exists() and any(out.iterdir()):
        raise SystemExit(f"{out} is not empty")
    if args.version is None:
        go_source = (SOURCE.parent / "go" / "main.go").read_text(encoding="utf-8")
        match = re.search(r'^[ \t]*version[ \t]*=[ \t]*"([^"\n]+)"', go_source, re.MULTILINE)
        if match is None:
            ap.error("could not read the version constant in go/main.go")
        args.version = match.group(1)
    if args.revision is None:
        args.revision = subprocess.check_output(
            ["git", "rev-parse", "--short", "HEAD"], cwd=SOURCE.parent, text=True
        ).strip()
    if args.date is None:
        args.date = datetime.now(timezone.utc).date().isoformat()
    text = (SOURCE / "index.html.tmpl").read_text(encoding="utf-8")
    template = Template(text)
    pages = {}
    for lang, (page, _label, filename) in PAGES.items():
        content = json.loads((SOURCE / filename).read_text(encoding="utf-8"))
        missing = sorted(k for k in template_keys(text) - set(content["strings"]) - set(FIXED)
                         if not k.startswith("link_") or k[5:] not in content["links"])
        if missing:
            raise SystemExit(f"{filename}: no value for {', '.join(missing)}")
        html = render(content, template, lang=lang, version=args.version, revision=args.revision, date=args.date)
        anchors = Anchors()
        anchors.feed(html)
        lost = sorted(anchors.links - anchors.ids)
        if lost:
            raise SystemExit(f"{page}: links to missing anchors: {', '.join(lost)}")
        pages[page] = html
    (out / "assets" / "fonts").mkdir(parents=True, exist_ok=True)
    for page, html in pages.items():
        destination = out / page
        destination.parent.mkdir(parents=True, exist_ok=True)
        destination.write_text(html, encoding="utf-8")
    for name in OWN_ASSETS + LOGO_ASSETS:
        shutil.copy2(SOURCE / "assets" / name, out / "assets" / name)
    for font in sorted((SOURCE / "assets" / "fonts").iterdir()):
        shutil.copy2(font, out / "assets" / "fonts" / font.name)
    if args.install_sh:
        shutil.copy2(args.install_sh, out / "install.sh")
    print(f"built {out} (release {args.version}, as of {args.date}, {args.revision})")


if __name__ == "__main__":
    main()
