# TopicTree's product page

`build.py` generates the static English and Traditional Chinese product pages with Python 3's standard library.
Update both `content.json` and `content.zh-TW.json` when changing the page.

```sh
out=$(mktemp -d) && python3 site/build.py --output "$out" --install-sh install.sh
```

Open `$out/index.html` for English or `$out/zh-TW/index.html` for Traditional Chinese. Both pages share
`$out/assets/`. The installer is served from `$out/install.sh`.

## How the page is put together

`index.html.tmpl` holds the markup and the four pictures as inline SVG. Every piece of text, including the
pictures' labels and accessible descriptions, is a `$name` filled from the content file of each language;
`$link_<name>` inside a string is that language's link from the file's `links`. Strings are HTML.
`assets/site.css` and `assets/site.js` (the copy button) are shared by both pages. `test_build.py` checks
that both content files have the same keys and fill the template completely; the scenario case `tests/cases/tt72-site-build` runs it.

Every sentence must hold for the Release the page is published with: the Pages workflow builds the page
from the published Release's tag.

## Fonts

`assets/fonts/` holds IBM Plex Sans and IBM Plex Mono (Latin-1 WOFF2 files as published by IBM) under the
SIL Open Font License in `assets/fonts/OFL.txt`. Chinese text uses the system's fonts.

## The logo

`assets/topictree-logo.svg` and the icons come from the logo kit; do not edit them by hand.
