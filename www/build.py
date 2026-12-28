#!/usr/bin/env python3
"""Builds servera.build into www/public, from www/src: what every page shares (site.css, site.js), the
home page (home.*), the templates (templates.css, templates.js and the files in templates/), the
privacy policy and the support page (privacy.html, support.html), and what search engines and AI
assistants read (sitemap.xml, robots.txt, llms.txt, copies in Markdown, structured data). The mark
comes from web/src/app/mark.ts. Run it after changing any of them, and commit what it writes:

    python3 www/build.py

`--og` also renders the social previews of the list of templates and of each template, which are their
first screens, with headless Chrome (set CHROME if it is not in /Applications). `--og=n8n,ghost` renders
only the ones named (`templates`, a template's key, or `home-tr` for the home page in Turkish). The English
home page's, og.png, is made by hand.

`--words` prints every sentence of the home page and the support page, for a translation (www/src/words/).
"""
from __future__ import annotations

import datetime
import hashlib
import html
import json
import math
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile
import unicodedata

ROOT = pathlib.Path(__file__).resolve().parent
REPO = ROOT.parent
PUBLIC = ROOT / "public"
SRC = ROOT / "src"
SITE = "https://servera.build"
DOCS = "https://docs.servera.build"
GITHUB_URL = "https://github.com/servera-build/servera"
TITLE = "Servera · Your apps, on your servers, with a way back"
DESCRIPTION = ("An open-source alternative to Railway: your apps and databases on your own servers, with a way back "
               "from a bad deploy, a deleted database, a careless agent or a lost server.")
INSTALL = "curl -fsSL https://get.servera.build | sudo bash"
STORE_ID = "6848118140"
STORE = f"https://apps.apple.com/app/id{STORE_ID}"
MAC = "https://github.com/servera-build/ios/releases/latest/download/Servera.dmg"


def git(*args: str) -> str:
    try:
        return subprocess.run(["git", *args], cwd=REPO, capture_output=True, text=True, check=True).stdout.strip()
    except (OSError, subprocess.CalledProcessError):
        return ""


# The release the page names: the newest release in CHANGELOG.md, so the release commit itself
# builds the page that names it.
VERSION = (re.search(r"^## (v\d[^ ]*) \(", (REPO / "CHANGELOG.md").read_text(), re.M) or [None, git("describe", "--tags", "--abbrev=0") or "v0.1.0"])[1]


def changed(*paths: str) -> str:
    """When any of these files last changed, as a date (for sitemap.xml): today, when the change is
    not in git yet, as the built page is committed with it."""
    if git("status", "--porcelain", "--", *paths):
        return datetime.date.today().isoformat()
    dates = [git("log", "-1", "--format=%cs", "--", p) for p in paths]
    return max([d for d in dates if d] or ["2026-12-20"])


# --- the mark, icons and templates ------------------------------------------------------------

MARK_TS = (REPO / "web/src/app/mark.ts").read_text()
HALVES = re.findall(r"'([^']+)'", re.search(r"export const MARK_HALVES =(.*?)(?:\n\n|\nexport|\Z)", MARK_TS, re.S).group(1))
MARK = '<svg viewBox="3 3 26 26" fill="currentColor" aria-hidden="true">' + "".join(f'<path d="{d}"/>' for d in HALVES) + "</svg>"
LOGOS = REPO / "web/src/assets/logos"
PG = (LOGOS / "postgresql.svg").read_text().strip().replace("<svg ", '<svg aria-hidden="true" ', 1)
GITHUB = ('<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M12 .3a12 12 0 0 0-3.8 23.38c.6.12.83-.26.83-.57v-2.02c-3.34.72-4.04-1.61-4.04-1.61-.55-1.39-1.34-1.76-1.34-1.76-1.09-.74.08-.73.08-.73 1.2.09 1.84 1.24 1.84 1.24 1.07 1.83 2.81 1.3 3.5 1 .1-.78.42-1.31.76-1.61-2.66-.3-5.47-1.33-5.47-5.93 0-1.31.47-2.38 1.24-3.22-.13-.3-.54-1.52.12-3.18 0 0 1-.32 3.3 1.23a11.5 11.5 0 0 1 6 0c2.28-1.55 3.29-1.23 3.29-1.23.66 1.66.25 2.88.12 3.18a4.65 4.65 0 0 1 1.23 3.22c0 4.61-2.8 5.63-5.48 5.92.43.37.81 1.1.81 2.22v3.29c0 .32.22.69.83.57A12 12 0 0 0 12 .3"/></svg>')


def meta(compose: str, key: str) -> str:
    m = re.search(rf"^  {key}: (.+)$", compose, re.M)
    return m.group(1).strip().strip('"') if m else ""


def scope_svg(svg: str, prefix: str) -> str:
    """An icon's own ids and classes, renamed after its template: inline on one page, a <style> in
    one icon or a gradient's id would otherwise reach every other icon."""
    svg = re.sub(r"<\?xml[^>]*>\s*", "", svg)
    for name in set(re.findall(r'\bid="([^"]+)"', svg)):
        svg = re.sub(rf'\bid="{re.escape(name)}"', f'id="{prefix}-{name}"', svg)
        svg = svg.replace(f"url(#{name})", f"url(#{prefix}-{name})").replace(f'href="#{name}"', f'href="#{prefix}-{name}"')
    for name in set(c for cls in re.findall(r'\bclass="([^"]+)"', svg) for c in cls.split()):
        svg = re.sub(rf'(?<=class=")([^"]*\b){re.escape(name)}\b', rf"\g<1>{prefix}-{name}", svg)
        svg = re.sub(rf"\.{re.escape(name)}\b(?=[^{{}}]*\{{)", f".{prefix}-{name}", svg)
    return svg


def slim(svg: str) -> str:
    """The same picture in fewer letters: no comments and no blanks, and no decimals nobody sees."""
    box = re.search(r'viewBox="[^"]*?([\d.]+)[ ,]+([\d.]+)"', svg) or re.search(r'width="([\d.]+)\D+?([\d.]+)', svg)
    size = max(map(float, box.groups()))
    places = 3 if size < 40 else 2 if size < 300 else 1
    svg = re.sub(r">\s+<", "><", re.sub(r"<!--.*?-->|<(metadata|title|desc)\b.*?</\1>", "", svg, flags=re.S))
    # Cut, not rounded: "1.9996.5" are two numbers, and have to stay two.
    return re.sub(r"(\.\d{%d})\d+" % places, r"\1", svg)


def load_templates() -> list[dict]:
    """The templates a project can start from (not the retired ones), with their marks."""
    out = []
    for d in sorted((REPO / "templates").iterdir()):
        compose_f, icon_f = d / "compose.yaml", d / "icon.svg"
        if not compose_f.exists() or not icon_f.exists():
            continue
        compose = compose_f.read_text()
        if re.search(r"^  retired:", compose, re.M):
            continue
        icon = scope_svg(slim(icon_f.read_text().strip()), d.name)
        full = bool(re.search(r"icon:\s*\{[^}]*full:\s*true", compose))
        color = (re.search(r'icon:\s*\{[^}]*color:\s*"(#[0-9a-fA-F]{3,8})"', compose) or [None, ""])[1]
        if not full:
            # One shape in one colour, as the dashboard draws it.
            icon = re.sub(r"((?:fill|stroke)(?:=[\"']|:))(?:#[0-9a-fA-F]{3,8}|white|black)", r"\1currentColor", icon)
        icon = icon.replace("<svg ", '<svg aria-hidden="true" ' if full else '<svg fill="currentColor" aria-hidden="true" ', 1)
        out.append({"key": d.name, "name": meta(compose, "name") or d.name, "category": meta(compose, "category"),
                    "description": meta(compose, "description"), "icon": icon, "full": full, "color": color})
    return sorted(out, key=lambda t: t["name"].lower())


TEMPLATES = load_templates()

# --- the languages -----------------------------------------------------------------------------
# English stands at the root, each other language under a path of its own. A sentence is known by its
# English words: www/src/words/<path>.json says each of them, and the build stops when one is missing,
# left over, or has lost a link. What the templates say of themselves is in words/templates/<path>.json
# and may be missing, as anybody adds a template in English: until it is said, the list shows the
# English words, and a template has a page in a language only when all of it is said. "type" makes the headlines smaller where a language needs more letters: in a wide
# window, in an upright one, and the same for the headline of the clock. "lines" is how many the
# sentence under a headline may take in a wide window, "word" the size of the names in the pill.


class Tongue:
    seen: dict[str, None] = {}

    def __init__(self, path: str, lang: str, name: str, locale: str, *, way: str = "ltr",
                 type: tuple = (1, 1, 1, 1), lines: int = 1, word: tuple = (1, 1)):
        self.path, self.lang, self.name, self.locale, self.way = path, lang, name, locale, way
        self.home = f"/{path}/" if path else "/"
        self.between = "" if lang[:2] in ("zh", "ja") else " "
        self.stop = "." if self.between else "。"
        self.words = json.loads((SRC / "words" / f"{path}.json").read_text()) if path else None
        self.catalogue = json.loads((SRC / "words/templates" / f"{path}.json").read_text()) if path else {}
        self.css = "" if not path else (
            ":root{" + "".join(f"--{k}:{v:g};" for k, v in zip(("type", "type-tall", "type-time", "type-time-tall"), type))
            + f"--lines:{lines};--word-by:{word[0]:g};--word-by-phone:{word[1]:g}}}")

    def __call__(self, text: str) -> str:
        Tongue.seen[text] = None
        return text if self.words is None else self.words.get(text, text)

    def at(self, page: str) -> str:
        """The address of a page in this language: "" (home), "support", "templates/umami/"."""
        return self.home + page

    def has(self, page: str) -> bool:
        """Whether the page exists in this language."""
        if self.words is None or page in ("", "support", "privacy", "templates/"):
            return True
        t = next((t for t in TEMPLATES if page == f"templates/{t['key']}/"), None)
        return bool(t) and all(text in self.catalogue for text in (t["description"], t["signing"]) if text)

    def of(self, text: str) -> str:
        """What a template says of itself, in English while this language does not say it."""
        return self.catalogue.get(text, text)

    def lead(self, text: str) -> str:
        """Points the links between the site's own pages at the ones in this language, where there are."""
        def to(m: re.Match) -> str:
            page, hash_, place = m[1].partition("#")
            return f'href="{self.at(page)}{hash_}{place}"' if self.has(page) else m[0]
        return text if self.words is None else re.sub(r'(?<=<a )href="/([^"]*)"(?! hreflang)', to, re.sub(
            r'<a class="([^"]*)" href="(/[^"]*)"(?! hreflang)', r'<a href="\2" class="\1"', text))

    def fill(self, text: str) -> str:
        """Says every [[sentence]] of a page; one with a | is a headline in two halves."""
        def say(m: re.Match) -> str:
            half, bar, other = self(" ".join(m[1].split())).partition("|")
            return f"<span>{half}</span>{self.between}<span>{other}</span>" if bar else half
        return re.sub(r"\[\[(.*?)\]\]", say, text, flags=re.S)


EN = Tongue("", "en", "English", "en_US")
TONGUES = [
    EN,
    Tongue("de", "de", "Deutsch", "de_DE", type=(1, .83, 1, .9), word=(.96, .95)),
    Tongue("es", "es", "Español", "es_ES", type=(1, .96, 1, .92), word=(.95, 1)),
    Tongue("fr", "fr", "Français", "fr_FR", type=(1, .92, 1, .98)),
    Tongue("pt-br", "pt-BR", "Português", "pt_BR", type=(1, .87, 1, 1), word=(.91, .96)),
    Tongue("tr", "tr", "Türkçe", "tr_TR", type=(1, .92, 1, 1)),
    Tongue("ru", "ru", "Русский", "ru_RU", type=(1, .92, 1, 1), word=(.85, 1)),
    Tongue("ar", "ar", "العربية", "ar_AR", way="rtl"),
    Tongue("zh", "zh-Hans", "简体中文", "zh_CN"),
    Tongue("ja", "ja", "日本語", "ja_JP", type=(.93, .86, 1, 1)),
]


def in_script(text: str) -> list[str]:
    """The sentences a script says: every string inside a call of tr()."""
    out = []
    for m in re.finditer(r"\btr\(", text):
        depth, i = 1, m.end()
        while depth:
            c = text[i]
            if c == "'":
                end = i + 1
                while text[end] != "'":
                    end += 1
                out.append(text[i + 1:end])
                i = end
            depth += (c == "(") - (c == ")")
            i += 1
    return list(dict.fromkeys(out))


def speaking(page: str) -> list[Tongue]:
    """The languages that have a page."""
    return [t for t in TONGUES if t.has(page)]


SAID = in_script((SRC / "home.js").read_text())
for sentence in SAID:
    EN(sentence)


def check_words() -> None:
    """Every language says every sentence, with the same links, places and halves."""
    kept = lambda text: sorted(re.findall(r"<[^>]+>|\{+\w+\}+|\||\[(?:\w+:)?", text))
    wrong = []
    for tongue in TONGUES[1:]:
        for text in Tongue.seen:
            said = tongue.words.get(text)
            if not said:
                wrong.append(f"{tongue.path}: not said yet: {text}")
            elif kept(said) != kept(text):
                wrong.append(f"{tongue.path}: lost or gained a link, a place or a half: {text}")
            elif '"' in re.sub(r"<[^>]+>", "", said):
                wrong.append(f"{tongue.path}: a straight quotation mark: {text}")
        wrong += [f"{tongue.path}: nobody says this any more: {text}" for text in tongue.words if text not in Tongue.seen]
    if wrong:
        sys.exit("www/src/words does not fit the pages:\n  " + "\n  ".join(wrong))


# --- the page frame ----------------------------------------------------------------------------

CSS = (SRC / "site.css").read_text()


def nav(place: str = "", path: str = "", tongue: Tongue = EN) -> str:
    """The bar. Among the templates it says so beside the mark, as the dashboard's bar says where one is.
    The empty link is for site.js: a reader's own language, where there is one."""
    current = ' aria-current="page"' if path == "templates/" else ""
    here = f'<a class="here" href="{tongue.at("templates/")}"{current}>{place}</a>' if place else ""
    return f"""<nav id="nav" aria-label="Servera"><div class="wrap">
  <a class="brand" href="{tongue.home}" aria-label="{tongue("Servera home")}">{MARK}<span>Servera</span></a>{here}
  <a class="tongue" hidden></a><a href="{tongue.home}#apps">{tongue("Apps")}</a><a href="{DOCS}">{tongue("Docs")}</a><a href="{GITHUB_URL}">GitHub</a>
  <a class="btn btn-primary" href="{tongue.home}#start">{tongue("Install")}</a>
</div></nav>"""


def footer(tongue: Tongue = EN, page: str | None = None) -> str:
    """The foot. A page that other languages have too (page) lists them there, as plain links."""
    release = f'<a href="{GITHUB_URL}/blob/main/CHANGELOG.md">{VERSION}</a>'
    others = "" if page is None else (
        f'<details class="tongues"><summary>{tongue.name}</summary><ul>' + "".join(
            f'<li><a href="{t.at(page)}" hreflang="{t.lang}" lang="{t.lang}" dir="{t.way}"' + ' aria-current="true"' * (t is tongue) + f">{t.name}</a></li>"
            for t in speaking(page)) + "</ul></details>")
    return f"""<footer><div class="wrap">
  <span>{tongue("Open source, Apache 2.0. Public preview, {release}").replace("{release}", release)}</span>
  <div class="fl"><a href="{tongue.at("templates/")}">{tongue("Templates")}</a><a href="{DOCS}">{tongue("Docs")}</a><a href="{GITHUB_URL}">GitHub</a><a href="{tongue.at("support")}">{tongue("Support")}</a><a href="{tongue.at("privacy")}">{tongue("Privacy")}</a>{others}</div>
</div></footer>"""


ORG = {"@type": "Organization", "@id": f"{SITE}/#org", "name": "Servera", "url": SITE,
       "logo": f"{SITE}/icon-512.png", "sameAs": ["https://github.com/servera-build", GITHUB_URL]}


def write(path: str, text: str) -> None:
    out = PUBLIC / path
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(text)


def frame(path: str, title: str, description: str, body: str, *, script: bool = False, ld: list | None = None,
          markdown: str | None = None, og: str = "/og.png", css: str = "", js: str = "", place: str = "",
          tongue: Tongue = EN, page: str | None = None) -> str:
    """A whole page: its head (title, description, canonical address, social preview, structured
    data), the navigation, the body and the footer. A page that other languages have too says its name
    (page) instead of a path, and names all of them to search engines, itself included."""
    if page is not None:
        path = tongue.at(page)[1:]
    url = f"{SITE}/{path}"
    graph = json.dumps({"@context": "https://schema.org", "@graph": [ORG, *(ld or [])]}, separators=(",", ":"))
    alt = f'\n<link rel="alternate" type="text/markdown" href="{markdown}">' if markdown else ""
    if page is not None:
        alt += "".join(f'\n<link rel="alternate" hreflang="{code}" href="{SITE}{t.at(page)}">'
                       for code, t in [*((t.lang, t) for t in speaking(page)), ("x-default", EN)])
        locales = f'\n<meta property="og:locale" content="{tongue.locale}">' + "".join(
            f'\n<meta property="og:locale:alternate" content="{t.locale}">' for t in speaking(page) if t is not tongue)
    else:
        locales = ""
    # The script's address changes with it, so that a page never runs with the script of another day.
    scripts = "".join(f'\n<script src="/{name}?{hashlib.sha256((SRC / name).read_bytes()).hexdigest()[:8]}" defer></script>'
                      for name in ["site.js"] * script + [js] * bool(js))
    if js == "home.js" and tongue is not EN:
        said = json.dumps({text: tongue(text) for text in SAID}, ensure_ascii=False, separators=(",", ":")).replace("<", "\\u003c")
        scripts = f'\n<script type="application/json" id="words">{said}</script>' + scripts
    text = f"""<!doctype html>
<html lang="{tongue.lang}"{' dir="rtl"' if tongue.way == "rtl" else ""}>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{html.escape(title)}</title>
<meta name="description" content="{html.escape(description)}">
<link rel="canonical" href="{url}">{alt}
<meta name="apple-itunes-app" content="app-id={STORE_ID}">
<meta name="theme-color" content="#ffffff" media="(prefers-color-scheme: light)">
<meta name="theme-color" content="#000000" media="(prefers-color-scheme: dark)">
<meta property="og:type" content="website">
<meta property="og:site_name" content="Servera">{locales}
<meta property="og:title" content="{html.escape(title)}">
<meta property="og:description" content="{html.escape(description)}">
<meta property="og:url" content="{url}">
<meta property="og:image" content="{SITE}{og}">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
<meta name="twitter:card" content="summary_large_image">
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
<link rel="apple-touch-icon" href="/apple-touch-icon.png">
<style>{CSS}{css}{tongue.css}</style>
<script type="application/ld+json">{graph}</script>{scripts}
<script defer src="https://stats.servera.build/script.js" data-website-id="b889ff53-2dc8-44b9-80c3-c29e756568b6" data-domains="servera.build" data-do-not-track="true"></script>
</head>
<body>
{nav(place, page or path, tongue)}
{tongue.lead(body.strip())}
{footer(tongue, page)}
</body>
</html>
"""
    # What another language leads to in English says so.
    return text if tongue is EN else re.sub(
        r'(<a (?:class="[^"]*" )?href="(?:https://docs\.servera\.build|https://github\.com|/templates/)[^"]*")(?! hreflang)', r'\1 hreflang="en"', text)


def fill(text: str, **values: str) -> str:
    for key, value in values.items():
        text = text.replace("{{" + key + "}}", value)
    assert "{{" not in text, re.findall(r"\{\{\w+\}\}", text)
    return text.strip()


PUBLIC.mkdir(exist_ok=True)

# The day the policy last said something else, by hand: a comma is no new policy.
# How wide a text is, in ems, a little too much rather than too little.
NARROW = {**dict.fromkeys("iljI.' ’", .3), **dict.fromkeys("frt-", .42), **dict.fromkeys("mwMWжмшщюыфЖМШЩЮЫФ", .9), **dict.fromkeys("ABCDEFGHJKLNOPQRSTUVXYZ", .72)}


def ems(text: str) -> float:
    return sum(1 if unicodedata.east_asian_width(c) == "W" else NARROW.get(c, .62 if "а" <= c.lower() <= "я" else .58) for c in text)


def longest(headline: str) -> str:
    """The style that keeps a headline's longest part, a word or a link, inside a narrow window."""
    links = [plain_words(m) for m in re.findall(r"<a [^>]*>(.*?)</a>", headline)]
    return f'style="--word:{max(map(ems, plain_words(headline).split() + links)):.2f}"'


def plain_words(text: str) -> str:
    return html.unescape(re.sub(r"<[^>]+>", "", text))


for tongue in TONGUES:
    # A translation says what it is, and which text counts.
    source = "" if tongue is EN else tongue.fill('\n<p class="soft">[[This is a translation. Where it differs, <a href="/privacy" hreflang="en">the English policy</a> applies.]]</p>')
    EN("This is a translation. Where it differs, <a href=\"/privacy\" hreflang=\"en\">the English policy</a> applies.")
    write(tongue.at("privacy")[1:] + "/index.html", frame(
        "", tongue("Privacy Policy · Servera"), tongue("What the Servera app, its push relay and this website do with your data."), f"""
<main class="policy"><div class="head"><h1 {longest(tongue("Privacy."))}>{tongue("Privacy.")}</h1></div>
{fill(tongue.fill((SRC / "privacy.html").read_text()), UPDATED=tongue("28 December 2026"), SOURCE=source)}
</main>""", script=True, tongue=tongue, page="privacy"))

for tongue in TONGUES:
    write(tongue.at("support")[1:] + "/index.html", frame(
        "", tongue("Support · Servera"), tongue("Help with Servera and the Servera app: the docs, the discussions, and where to report a problem."), f"""
<main class="help"><div class="head"><h1>{tongue.fill("[[Stuck?|Ask.]]")}</h1></div>
{fill(tongue.fill((SRC / "support.html").read_text()), DOCS=DOCS, GITHUB=GITHUB_URL)}
</main>""", script=True, tongue=tongue, page="support"))

LOST = 'Nothing here but <a href="/">a way back.</a>'
for tongue in TONGUES:
    write(tongue.at("404.html")[1:], frame(tongue.at("404")[1:], tongue("Not found · Servera"), tongue("Nothing lives at this address."), f"""
<main class="nowhere"><h1 {longest(tongue(LOST))}>{tongue(LOST)}</h1></main>
""", tongue=tongue))

# --- the home page -----------------------------------------------------------------------------


# The two maps of the page stand still in the HTML, one picture for each shape of the window, so
# that they are whole before and without the script. home.js moves the same cables: where they rest
# is worked out in both the same way (lie, even, slopes and thread there), from the numbers in
# home.css.

HOME_CSS = (SRC / "home.css").read_text()
PLUG = 34
PLUG_PATH = ("M-17 4a4 4 0 0 1 4-4h26a4 4 0 0 1 4 4v9c0 6.5-4.5 11.5-10 13.200V28H-7v-1.800C-12.500 24.500-17 19.500-17 13Z"
             "M-5.900 29.600H5.900l-.4 2.600h-11ZM-5.100 33.800H5.100l-.5 2.600h-9.200Z")
PINS = "M-9.750-11.400a1.600 1.600 0 0 1 1.600-1.600h1.300a1.600 1.600 0 0 1 1.600 1.600V3h-4.500ZM5.250-11.400a1.600 1.600 0 0 1 1.600-1.600h1.300a1.600 1.600 0 0 1 1.600 1.600V3h-4.500Z"
# How the last scene's plug lies on the pill, from where its cable comes out: the plug, its neck and
# the points of the cable, as they came to rest when it was let go.
LOOSE = [(127.1, -20), (93.1, -20), (72.2, -10), (49, -10), (25.9, -10), (3, -13.3), (-14.7, -28.2), (-27.1, -47.7),
         (-43, -64.7), (-66.2, -65.7), (-83.4, -49.8), (-83.7, -26.4), (-67, -10), (-43.9, -10), (-20.8, -10), (0, 0)]


def shapes() -> dict[str, tuple[dict, dict]]:
    """The numbers of both scenes in every shape of the window, read from home.css."""
    def numbers(selector: str) -> list[dict]:
        return [{k: float(v) for k, v in re.findall(r"--(\w+):(-?[\d.]+);", block + ";")}
                for block in re.findall(rf"(?m)^\s*{re.escape(selector)}\{{(.*?)\}}", HOME_CSS, re.S)]
    wide, tall, phone, long, flat = numbers(".stage")
    last, last_phone, last_short, last_flat = numbers("#yard")
    tall = wide | tall
    phone = tall | phone
    return {"wide": (wide, wide | last), "tall": (tall, tall | last),
            "phone": (phone, phone | last | last_phone), "long": (phone | long, phone | last | last_phone),
            "short": (phone, phone | last | last_phone | last_short),
            "flat": (wide | flat, wide | flat | last | last_flat)}


def lie(h: tuple, r: tuple, side: int, size: float, flip: int, under: float) -> list[tuple]:
    y = h[1] + PLUG * size
    low = max(y, under)
    d = r[1] - low
    a = min(50, d * .36) * flip
    line = [(h[0], y)] if low > y else []
    for i in range(97):
        t = i / 96
        o, q = h[0] + side * 60, math.pi * t
        if side and t < .5:
            line.append((h[0] + side * 30 * (1 - math.cos(2 * q)), y + d * 1.2 * t))
        elif side:
            line.append((o + (r[0] - o) * (1 - math.sin(q)), y + d * (.6 - .4 * math.cos(q))))
        else:
            line.append((h[0] + (r[0] - h[0]) * t - a * math.sin(2 * math.pi * t) * math.sin(math.pi * t) * (.85 + .3 * t), low + d * t))
    return line


def even(line: list[tuple], n: int) -> list[tuple]:
    at = [0.0]
    for a, b in zip(line, line[1:]):
        at.append(at[-1] + math.dist(a, b))
    out, i = [], 0
    for k in range(n):
        want = at[-1] * k / (n - 1)
        while i < len(line) - 2 and at[i + 1] < want:
            i += 1
        q = (want - at[i]) / ((at[i + 1] - at[i]) or 1)
        out.append(tuple(a + (b - a) * q for a, b in zip(line[i], line[i + 1])))
    return out


def slopes(q: list[float], first: float) -> list[float]:
    n, c, v = len(q) - 1, [0.0], [first]
    for i in range(1, n + 1):
        m = (4 if i < n else 2) - c[-1]
        c.append(1 / m)
        v.append((3 * (q[min(i + 1, n)] - q[i - 1]) - v[-1]) / m)
    for i in range(n - 1, 0, -1):
        v[i] -= c[i] * v[i + 1]
    return v


def thread(p: list[tuple]) -> str:
    h, t, s = p[:3]
    k = math.dist(s, t) / (math.dist(t, h) or 1)
    x, y = [q[0] for q in p[1:]], [q[1] for q in p[1:]]
    vx, vy = slopes(x, (t[0] - h[0]) * k), slopes(y, (t[1] - h[1]) * k)
    d = f"M{h[0] + (t[0] - h[0]) * .7:.1f} {h[1] + (t[1] - h[1]) * .7:.1f}L{t[0]:.1f} {t[1]:.1f}"
    for i in range(1, len(x)):
        d += (f"C{x[i - 1] + vx[i - 1] / 3:.1f} {y[i - 1] + vy[i - 1] / 3:.1f} "
              f"{x[i] - vx[i] / 3:.1f} {y[i] - vy[i] / 3:.1f} {x[i]:.1f} {y[i]:.1f}")
    return d


def still(name: str, g: dict) -> str:
    """The first scene at rest: the lines between the services, the three cables and their plugs."""
    card = lambda k: (g[k + "x"] + g["pad"], g[k + "y"] + g["top"], g[k + "w"] - 2 * g["pad"], g["card"])
    s, t = card("s"), card("p")
    if t[1] < s[1] + s[3] + 60 and t[0] + t[2] < s[0]:
        x, y, ex, ty = s[0] - 4, s[1] + s[3] / 2, t[0] + t[2], t[1] + t[3] / 2
        m = (x + ex) / 2
        r = min(14, x - m, (ty - y) / 2)
        uses = (f"M{x:g} {y:g}H{m + r:g}Q{m:g} {y:g} {m:g} {y + r:g}V{ty - r:g}Q{m:g} {ty:g} {m - r:g} {ty:g}H{ex + 7:g}",
                f"M{ex:g} {ty:g}L{ex + 7:g} {ty - 4.5:g}V{ty + 4.5:g}Z")
    else:
        x, y, ty = (max(s[0], t[0]) + min(s[0] + s[2], t[0] + t[2])) / 2, s[1] + s[3] + 4, t[1]
        uses = f"M{x:g} {y:g}V{ty - 7:g}", f"M{x:g} {ty:g}L{x - 4.5:g} {ty - 7:g}H{x + 4.5:g}Z"
    disk = g["py"] + g["top"] + g["card"] + g["drop"] / 2
    pair = f'<path class="l" d="M{g["px"] + g["pw"] + 5:g} {disk:g}H{g["bx"] - 5:g}"/>' if name in ("wide", "tall", "flat") else ""
    cables = plugs = ""
    upright = g["py"] > g["sy"] + g["sh"]
    for k in "psb":
        h = (g[k + "x"] + g[k + "w"] / 2, g[k + "y"] + g[k + "h"])
        side = -1 if h[0] < g["lx"] else 1 if h[0] > g["lx"] + g["lw"] else 0
        r = (h[0], g["ly"] + 6) if not side else (g["lx"] + 12 if side < 0 else g["lx"] + g["lw"] - 12, g["ly"] + g["lh"] / 2)
        under = g["py"] + g["ph"] if k == "s" and upright else 0
        cables += thread([h, *even(lie(h, r, side, g["plug"], -1 if k == "b" else 1, under), 15)])
        plugs += f'<use href="#plug" transform="translate({h[0]:g} {h[1]:g}) scale({g["plug"]:g})"/>'
    return (f'<svg class="still {name}" viewBox="0 0 {g["W"]:g} {g["H"]:g}" aria-hidden="true"><path class="l" d="{uses[0]}"/>'
            f'<path class="tip" d="{uses[1]}"/>{pair}<path class="c" d="{cables}"/>{plugs}</svg>')


def loose(names: str, g: dict) -> str:
    """The last scene before anyone has touched it: a plug that lies on the pill."""
    (hx, hy), (tx, ty) = LOOSE[:2]
    turn = math.degrees(math.atan2(ty - hy, tx - hx)) - 90
    x, y = (g["sx"] + g["sw"] / 2), g["ly"] + 6
    return (f'<svg class="still {names}" viewBox="0 0 {g["W"]:g} {g["H"]:g}" aria-hidden="true"><g transform="translate({x:g} {y:g}) scale({g["plug"]:g})">'
            f'<path class="c" d="{thread(LOOSE)}"/><g transform="translate({hx:g} {hy:g}) rotate({turn:g})"><use href="#pins"/><use href="#plug"/></g></g></svg>')


SHAPES = shapes()
STILL = (f'<svg width="0" height="0" class="still" aria-hidden="true"><defs><path id="plug" d="{PLUG_PATH}"/><path id="pins" d="{PINS}"/></defs></svg>'
         + "".join(still(name, g) for name, (g, _) in SHAPES.items() if name != "short"))
LAST = "".join(loose(names, SHAPES[names.split()[0]][1]) for names in ("wide", "tall", "phone long", "short", "flat"))
curl, _, shell = INSTALL.partition(" | ")


def line_in(tongue: Tongue) -> str:
    return (f'<div class="line"><code><span>{curl}</span> <span>| {shell}</span></code>'
            f'<button type="button" data-copy="{INSTALL}" aria-label="{tongue("Copy the install line")}"><span><i>{tongue("Copy")}</i><i>{tongue("Copied")}</i></span></button></div>')


# The product itself, in the reader's light or dark and for the width of the window.
PRODUCT = ("<picture>" + "".join(
    f'<source srcset="/product{phone}-{look}.webp" width="{w}" height="{h}" media="{narrow}(prefers-color-scheme:{look})">'
    for phone, narrow, w, h in (("-phone", "(max-width:600px) and ", 390, 640), ("", "", 1120, 752)) for look in ("light", "dark"))
    + '<img src="/product-light.webp" width="1120" height="752" loading="lazy" decoding="async" alt="[[The backups of a Postgres database '
    'in Servera: any second since 16 December can be restored, and the last test restore passed two days ago.]]"></picture>')

# The iPhone app, with the map of its demo.
PHONE = ('<picture><source srcset="/app-dark.webp" media="(prefers-color-scheme:dark)">'
         '<img src="/app-light.webp" width="800" height="1740" loading="lazy" decoding="async" alt="[[The iPhone app shows the map of a '
         'project: a website uses an API, the API uses Postgres and Redis, and a worker runs beside them.]]"></picture>')

HOME = re.sub(r"\s*<!--.*?-->", "", (SRC / "home.html").read_text(), flags=re.S)
UNWRITTEN: dict[str, None] = {}


def ways_in(tongue: Tongue) -> dict[str, tuple]:
    """The ways to break the map: what the pill says, and the answers in words."""
    ways = {}
    for row in re.search(r"\{\{WAYS\n(.*?)\n\s*\}\}", HOME, re.S)[1].splitlines():
        key, name, short, answer, guide = re.split(r"\s*\|\s*", row.strip())
        link = f"{DOCS}/guides/{guide}"
        if not (REPO / "docs/guides" / f"{guide.split('#')[0]}.md").exists():
            link = ""
            UNWRITTEN[f"“{name}”: docs/guides/{guide}.md"] = None
        ways[key] = tongue(name), tongue(short), re.sub(r"\[(.*?)\]", rf'<a href="{link}">\1</a>' if link else r"\1", tongue(answer)), link
    return ways


def home_in(tongue: Tongue) -> str:
    """The home page's body in a language."""
    ways = ways_in(tongue)
    home = re.sub(r"\{\{WAYS.*?\}\}", lambda _: f'<div class="ways" dir="{tongue.way}" role="group" aria-label="{tongue("Ways to break it")}">' + "".join(
        f'<button type="button" data-way="{key}"' + f' data-guide="{link}"' * bool(link) + f'><span>{name}</span><span>{short}</span></button>'
        for key, (name, short, _, link) in ways.items()) + "</div>", HOME, count=1, flags=re.S)
    home = re.sub(r"\{\{WITH (\w+)\}\}(.*?)\{\{/WITH\}\}", lambda m: m[2] if m[1] in ways else "", home, flags=re.S)
    home = home.replace("{{ANSWERS}}", "\n    ".join(f"<div><dt>{name}.</dt><dd>{answer}</dd></div>" for name, _, answer, _ in ways.values()))
    home = re.sub(r"\{\{PULL (\w+)\}\}", lambda m: tongue("Pull the plug of {server}").replace("{server}", m[1]), home)
    home = tongue.fill(home.replace("{{PRODUCT}}", PRODUCT).replace("{{PHONE}}", PHONE))
    for key, value in {"MARK": MARK, "GITHUB": GITHUB, "PG": scope_svg(PG, "a"), "PG2": scope_svg(PG, "b"), "DOCS": DOCS, "MAC": MAC, "STORE": STORE,
                       "GITHUB_URL": GITHUB_URL, "DIR": tongue.way,
                       "COUNT": str(len(TEMPLATES)), "STILL": STILL, "LAST": LAST, "LINE": line_in(tongue),
                       "LOOSE": " ".join(f"{x:g},{y:g}" for x, y in LOOSE)}.items():
        home = home.replace("{{" + key + "}}", value)
    assert "{{" not in home and "[[" not in home, re.findall(r"\{\{\w+\}\}|\[\[.*", home)
    return home


APP = {"@type": "SoftwareApplication", "@id": f"{SITE}/#app", "name": "Servera", "url": SITE,
       "description": DESCRIPTION, "applicationCategory": "DeveloperApplication", "operatingSystem": "Linux",
       "softwareVersion": VERSION.lstrip("v"), "license": "https://www.apache.org/licenses/LICENSE-2.0",
       "offers": {"@type": "Offer", "price": "0", "priceCurrency": "USD"}, "publisher": {"@id": f"{SITE}/#org"}}
CODE = {"@type": "SoftwareSourceCode", "name": "Servera", "codeRepository": GITHUB_URL,
        "license": "https://www.apache.org/licenses/LICENSE-2.0", "programmingLanguage": ["Go", "TypeScript", "Swift"],
        "targetProduct": {"@id": f"{SITE}/#app"}}
WEBSITE = {"@type": "WebSite", "@id": f"{SITE}/#website", "url": SITE, "name": "Servera", "publisher": {"@id": f"{SITE}/#org"}}
# Which pictures --og renders, and which page has one of its own.
OG = next((a.partition("=")[2].split(",") if "=" in a else [""] for a in sys.argv if a.split("=")[0] == "--og"), None)


def rendering(name: str) -> bool:
    return OG is not None and (OG == [""] or name in OG)


def og_of(key: str) -> str:
    """The page's own preview when it has one (or is about to be rendered), else the site's."""
    path = f"/og/{key}.png"
    return path if rendering(key.split("/")[-1]) or (PUBLIC / path.lstrip("/")).exists() else "/og.png"


for tongue in TONGUES:
    page = {"@type": "WebPage", "@id": f"{SITE}{tongue.home}#page", "url": f"{SITE}{tongue.home}", "name": tongue(TITLE), "description": tongue(DESCRIPTION),
            "inLanguage": tongue.lang, "isPartOf": {"@id": f"{SITE}/#website"}, "about": {"@id": f"{SITE}/#app"}}
    write(tongue.home[1:] + "index.html", frame(
        "", tongue(TITLE), tongue(DESCRIPTION), home_in(tongue), script=True, ld=[WEBSITE, page, {**APP, "description": tongue(DESCRIPTION)}, CODE],
        markdown="/index.md" if tongue is EN else None, og="/og.png" if tongue is EN else og_of(f"home-{tongue.path}"),
        css=HOME_CSS, js="home.js", tongue=tongue, page=""))
home, WAYS = home_in(EN), ways_in(EN)
for name in ("site.js", "home.js"):
    write(name, (SRC / name).read_text())

# The same page in Markdown, for AI assistants and agents that ask for it (llmstxt.org): its own
# sentences, with the links.


def plain(text: str) -> str:
    text = re.sub(r'<a href="([^"]+)">(.*?)</a>', lambda m: f"[{m[2]}]({SITE + m[1] if m[1].startswith('/') else m[1]})", text)
    return html.unescape(re.sub(r"<[^>]+>", "", text)).replace("\u00a0", " ")


def sections(page: str) -> str:
    title, back = re.search(r'<section class="screen time".*?<h2>(.*?)</h2>\s*<p>(.*?)</p>', page, re.S).groups()
    facts = re.findall(r"<p>(.*?)</p>", re.search(r'<section class="facts">(.*?)</section>', page, re.S)[1], re.S)
    out = "## What breaks, and what happens\n\n"
    out += "\n".join(f"- **{plain(name)}.** {plain(answer)}" for name, _, answer, _ in WAYS.values())
    out += f"\n- **{plain(title)}** {plain(back)}\n\n"
    return out + "\n\n".join(plain(p) for p in facts) + "\n\n"


write("index.md", f"""# Servera

{DESCRIPTION}

- License: Apache 2.0, without a paid tier. Source: {GITHUB_URL}
- A public preview. Current release: {VERSION}
- Install on a server (Ubuntu 24.04 or 26.04, 2 GB of memory, ports 80 and 443): `{INSTALL}`
- Without a server: Servera for Mac turns the Mac itself into one, and publishes its apps through a free Cloudflare account ({DOCS}/guides/your-own-computer). Download: {MAC}
- For iPhone and iPad: Servera on the App Store ({STORE}). It shows the same projects as the dashboard and notifies you when something breaks ({DOCS}/guides/phones)
- Documentation: {DOCS}

{sections(home)}""".rstrip() + "\n")

# --- the templates ------------------------------------------------------------------------------
# A page for each, made only of what Servera itself knows about it: what it is, the services it
# creates, how the first sign-in is protected (SIGN_IN_GUIDE), and that it is deployed and checked
# every night. Nothing is copied from the app's own site.

SIGN_IN_GUIDE = "docs/guides/template-sign-in.md"

MANAGED = {"postgres": "postgresql", "pgvector/pgvector": "postgresql", "postgis/postgis": "postgresql", "mysql": "mysql",
           "mariadb": "mariadb", "mongo": "mongodb", "redis": "redis", "valkey/valkey": "redis"}
SECRET = re.compile(r"\$\{([A-Z0-9_]+)\}")
STROKES = ('<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" '
           'stroke-linejoin="round" aria-hidden="true">{}</svg>')
BUCKET = STROKES.format('<rect width="20" height="5" x="2" y="3" rx="1"/><path d="M4 8v11a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8M10 12h4"/>')
IMAGE = STROKES.format('<path d="M22 7.7c0-.6-.4-1.2-.8-1.5l-6.3-3.9a1.72 1.72 0 0 0-1.7 0l-10.3 6c-.5.2-.9.8-.9 1.4v6.6c0 .5.4 1.2.8 1.5l6.3 3.9a1.72 1.72 '
                       '0 0 0 1.7 0l10.3-6c.5-.3.9-1 .9-1.5ZM10 21.9V14L2.1 9.1M10 14l11.9-6.9M14 19.8v-8.1M18 17.5V9.4"/>')
PLUS = STROKES.format('<path d="M12 4v16M4 12h16"/>')


def services_of(compose: str) -> list[dict]:
    """The services in a template's Compose file, read from its plain two-space layout: the one with
    a domain first."""
    block = compose.split("\nservices:\n", 1)[1]
    block = re.split(r"\n(?=[a-z])", block, maxsplit=1)[0]
    found = re.findall(r"^  ([a-z0-9][a-z0-9_-]*):\n(.*?)(?=^  [a-z0-9][a-z0-9_-]*:\n|\Z)", block, re.S | re.M)
    out = []
    for key, body in found:
        image = (re.search(r"^    image: (\S+)", body, re.M) or [None, ""])[1]
        name = (re.search(r"x-servera: \{[^}]*name: ([^,}]+)", body) or [None, key])[1].strip()
        base = image.split(":")[0].split("@")[0]
        kind = "database" if base in MANAGED else "bucket" if re.search(r"(minio|silo|rustfs|garage)", base) else "app"
        waits = re.search(r"^    depends_on: \[(.+)\]", body, re.M)
        calls = {k for k, _ in found if k != key and re.search(rf"(?<![\w.-]){k}:\d{{2,5}}\b", body)}
        out.append({"key": key, "name": name, "image": image, "kind": kind, "base": base,
                    "public": bool(re.search(r"^    ports:", body, re.M)),
                    "uses": calls | set(waits[1].replace(" ", "").split(",") if waits else []),
                    "volumes": re.findall(r"^      - [a-z0-9_-]+:(/[^\s:]*)", body, re.M) if kind == "app" else []})
    return sorted(out, key=lambda s: not s["public"])


def sign_ins() -> dict[str, str]:
    """The table of SIGN_IN_GUIDE, by template name."""
    guide = (REPO / SIGN_IN_GUIDE).read_text()
    return {name.strip(): text.strip() for name, text in re.findall(r"^\| ([^|]+?) \| (.+?) \|$", guide, re.M)
            if name.strip() not in ("Template", "---")}


def marked(text: str) -> str:
    """The guide's Markdown as HTML: code, strong words and links to other sites are all it uses."""
    text = re.sub(r"`([^`]+)`", r"<code>\1</code>", html.escape(text, quote=False))
    text = re.sub(r"\[([^\]]+)\]\((https://[^)\s]+)\)", r'<a href="\2">\1</a>', text)
    return re.sub(r"\*\*([^*]+)\*\*", r"<b>\1</b>", text)


def fold(text: str) -> str:
    """Small letters without their marks, words apart: "Uptime-Kuma" and "uptime kuma" are one name (fold
    in templates.js)."""
    bare = "".join(c for c in unicodedata.normalize("NFD", text.lower()) if unicodedata.category(c)[0] != "M")
    return re.sub(r"[\W_]+", " ", bare.replace("ı", "i")).strip()


# What the dashboard knows about words, so that its search and the one here find the same: the
# products people know, and how the catalogue speaks of their kind.
FIND_TS = (REPO / "web/src/features/add/find.ts").read_text()
KIND = re.findall(r"^  '?(\w+)'?: '([^']+)',$", re.search(r"const KIND: .*?\{\n(.*?)\n\}", FIND_TS, re.S)[1], re.M)
STORES = "Postgres|MySQL|MariaDB|MongoDB|SQLite|Redis|Valkey"


def purpose(description: str) -> str:
    """What it is for: the first sentence without where it keeps its data (purpose in find.ts)."""
    return re.sub(rf",? (?:on|over|with its data in) (?:\w+(?: with \w+)?(?:, | and ))*(?:{STORES})\b[^,]*$", "",
                  re.split(r";|\. ", description)[0].rstrip("."))


def in_short(t: dict) -> str:
    """The same for one line: cut where a part of the sentence ends, never inside a list."""
    text = re.sub(r"^(?:An?|The) (.)", lambda m: m[1].upper(), re.sub(r" \([^)]*\)", "", purpose(t["description"])))
    ends = [m.start() for m in re.finditer(r",? (?:with|on|over|for|by|as|signing|that) ", text) if m.start() <= 92]
    return text if len(text) <= 92 else re.sub(r"(, \w+ (or|and)|, \w+| or| and)$", "", text[:([i for i in ends if text[i] == ","] or ends)[-1]])


SIGN_IN = sign_ins()
for t in TEMPLATES:
    compose = (REPO / "templates" / t["key"] / "compose.yaml").read_text()
    t["license"] = meta(compose, "license")
    t["website"] = meta(compose, "website")
    t["services"] = services_of(compose)
    t["secrets"] = sorted({v for v in SECRET.findall(compose)
                           if re.search(r"(PASSWORD|SECRET|TOKEN|_KEY$|_PASS$)", v)})
    t["signing"] = SIGN_IN.get(t["name"], "")
    t["changed"] = changed(f"templates/{t['key']}")
    t["short"] = in_short(t)
    said = f" {fold(t['category'])} {fold(purpose(t['description']))} "
    t["kin"] = " ".join(product for product, kind in KIND if f" {kind}" in said)

TPL_CSS = (SRC / "templates.css").read_text()


def curly(text: str) -> str:
    """The apostrophes and quotation marks of print, outside of code."""
    parts = re.split(r"(<code>.*?</code>|<[^>]+>)", text)
    return "".join(p if i % 2 else re.sub(r"(^|[\s(])\"", "\\1“", p).replace('"', "”").replace("'", "’") for i, p in enumerate(parts))


# The map of a template: a card for each service, as on the dashboard's map, in units of its own.
# What uses others stands on the left, what is used on the right; on a phone the app is on top and
# what it brings along below it. (x, y) is a place on the wide map, (a, b) on the narrow one.
CARD, STRIP, ROWS, WIDE, BETWEEN = 80, 34, 26, 280, 110
CARD_P, STRIP_P, ROWS_P, HALF_P, W_P = 64, 28, 20, 162, 350


def path_of(services: list[dict], at: dict, edges: set) -> str:
    """The lines of the wide map: one trunk between the columns, and straight down inside one."""
    d = tips = ""
    m, right, r = WIDE + BETWEEN / 2, WIDE + BETWEEN, 14
    across = [(s, t) for s, t in sorted(edges) if at[s][0] != at[t][0]]
    if across:
        ends = {k: at[k][1] + CARD / 2 for edge in across for k in edge}
        heads = {t for _, t in across}
        low, high = min(ends.values()), max(ends.values())
        turn = {}
        for k, y in ends.items():
            left = at[k][0] == 0
            x = (WIDE if left else right) + (0 if k not in heads else 7 if left else -7) + (4 if left and k not in heads else -4 if not left and k not in heads else 0)
            if k in heads:
                tx, way = (WIDE, 1) if left else (right, -1)
                tips += f"M{tx} {y:g}L{tx + 7 * way} {y - 4.5:g}V{y + 4.5:g}Z"
            alone = sum(1 for v in ends.values() if v == y) == 1
            if low != high and alone and y in (low, high):
                turn[y] = r
                d += f"M{x:g} {y:g}H{m - r if left else m + r:g}Q{m:g} {y:g} {m:g} {y + r if y == low else y - r:g}"
            else:
                d += f"M{x:g} {y:g}H{m:g}"
        if low != high:
            d += f"M{m:g} {low + turn.get(low, 0):g}V{high - turn.get(high, 0):g}"
    for s, t in sorted(edges):
        (x, a), (z, b) = at[s], at[t]
        if x != z:
            continue
        up, down = sorted((s, t), key=lambda k: at[k][1])
        foot, top = at[up][1] + CARD + STRIP * at[up + "?"], at[down][1]
        if top - foot > ROWS + 1:
            continue
        c = x + WIDE / 2
        d += f"M{c:g} {foot + 4:g}V{top - 7:g}" if t == down else f"M{c:g} {foot + 7:g}V{top - 4:g}"
        tips += f"M{c:g} {top:g}L{c - 4.5:g} {top - 7:g}H{c + 4.5:g}Z" if t == down else f"M{c:g} {foot:g}L{c - 4.5:g} {foot + 7:g}H{c + 4.5:g}Z"
    return f'<path d="{d}"/><path class="tip" d="{tips}"/>'


def map_of(t: dict, tongue: Tongue) -> tuple[str, str]:
    """The cards and lines of a template, and the size of its maps."""
    services = t["services"]
    app = services[0]
    keys = {s["key"] for s in services}
    calls = {(s["key"], u) for s in services for u in s["uses"] & keys}
    # Where two name each other, the one that has the domain uses the other.
    edges = {(s, u) for s, u in calls if (u, s) not in calls or s == app["key"]}
    for s in services:
        s["strip"] = (s["volumes"][0] if len(s["volumes"]) == 1 else tongue("{n} volumes").replace("{n}", str(len(s["volumes"])))) if s["volumes"] else \
            s["image"].split("/")[-1] if s["kind"] == "database" else ""
    rest = [s for s in services if s is not app and s["uses"] & keys - {app["key"]}]
    right = [s for s in services if s is not app and s not in rest]
    left = [app]
    while rest:
        # Below a service stands what it uses, so that a line can join them.
        used = [s for s in rest if (left[-1]["key"], s["key"]) in edges]
        left.append(min(used, key=lambda s: any((s["key"], r["key"]) in edges for r in right)) if used else rest[0])
        rest.remove(left[-1])
    columns = [left, right]
    tall = [sum(CARD + STRIP * bool(s["strip"]) + ROWS for s in c) - ROWS for c in columns]
    H, W = max(tall), WIDE * (2 if columns[1] else 1) + BETWEEN * bool(columns[1])
    at: dict = {}
    for i, column in enumerate(columns):
        # One beside one: their middles on one line, whatever hangs under them.
        y = 0 if len(left) == len(columns[1]) == 1 else (H - tall[i]) / 2
        for s in column:
            at[s["key"]], at[s["key"] + "?"] = (i * (WIDE + BETWEEN), y), bool(s["strip"])
            y += CARD + STRIP * bool(s["strip"]) + ROWS
    t["tall"] = H > 400
    lines = path_of(services, at, edges)

    # The narrow map: a trunk goes down from the app, between two columns.
    narrow, others = {app["key"]: (0, 0, W_P)}, services[1:]
    y = foot = CARD_P + STRIP_P * bool(app["strip"])
    d = tips = ""
    used = {u for _, u in edges}
    if len(others) == 1:
        o = others[0]
        y += 30
        narrow[o["key"]] = (0, y, W_P)
        c = W_P / 2
        d = f"M{c:g} {foot + 4}V{y - 7}" if o["key"] in used else f"M{c:g} {foot + 7}V{y - 4}"
        tips = f"M{c:g} {y}L{c - 4.5:g} {y - 7}H{c + 4.5:g}Z" if o["key"] in used else f"M{c:g} {foot}L{c - 4.5:g} {foot + 7}H{c + 4.5:g}Z"
        H_P = y + CARD_P + STRIP_P * bool(o["strip"])
    else:
        H_P, c = foot, W_P / 2
        for i in range(0, len(others), 2):
            y = H_P + ROWS_P
            for j, o in enumerate(others[i:i + 2]):
                narrow[o["key"]] = (j * (W_P - HALF_P), y, HALF_P)
                x, way, head_ = (HALF_P, 1, o["key"] in used) if j == 0 else (W_P - HALF_P, -1, o["key"] in used)
                m = y + CARD_P / 2
                last = i + 2 >= len(others)
                d += (f"M{c:g} {m - 8:g}Q{c:g} {m:g} {c - 8 * way:g} {m:g}" if last else f"M{c:g} {m:g}") + f"H{x + 5 * way:g}"
                if head_:
                    tips += f"M{x} {m:g}l{6 * way} -4v8Z"
            H_P = y + max(CARD_P + STRIP_P * bool(o["strip"]) for o in others[i:i + 2])
        if others:
            d += f"M{c:g} {foot + 4}V{m - 8:g}"
    narrow_lines = f'<path d="{d}"/><path class="tip" d="{tips}"/>'

    cards = ""
    for n, s in enumerate(services):
        x, y = at[s["key"]]
        a, b, w = narrow[s["key"]]
        own = s is app or fold(t["key"]).split()[0] in fold(s["image"]).replace(" ", "") or s["base"].split("/")[0].startswith("lang")
        art = ((LOGOS / f"{MANAGED[s['base']]}.svg").read_text().strip() if s["kind"] == "database" else BUCKET if s["kind"] == "bucket"
               else t["icon"] if own else (LOGOS / "rabbitmq.svg").read_text().strip() if s["base"] == "rabbitmq" else ICONS.get(s["key"], IMAGE))
        art = scope_svg(art, f"s{n}")
        if "aria-hidden" not in art:
            art = art.replace("<svg ", '<svg aria-hidden="true" ', 1)
        brand = f'--brand:{t["color"]};' if own and t["color"] else ""
        address = f"<em>{t['key']}.example.com</em>" if s["public"] else ""
        strip = f'<div class="disk">{html.escape(s["strip"])}</div>' if s["strip"] else ""
        cards += (f'<li style="{brand}--x:{x:g};--y:{y:g};--a:{a:g};--b:{b:g};--w:{w}"><div class="card">{art}'
                  f'<p><b>{html.escape(s["name"])}</b>{address}</p><i></i></div>{strip}</li>')
    size = f"--W:{W};--H:{H:g};--V:{W_P};--K:{H_P:g}" + ";--most:1.25" * (len(services) == 1)
    return (f'<div class="map"><svg class="wide" viewBox="0 0 {W} {H:g}" aria-hidden="true">{lines}</svg>'
            f'<svg class="narrow" viewBox="0 0 {W_P} {H_P:g}" aria-hidden="true">{narrow_lines}</svg>'
            f'<ul aria-label="{tongue("What it creates")}">{cards}</ul></div>'), size


ICONS = {t["key"]: t["icon"] for t in TEMPLATES}
def split_also(text: str) -> tuple[str, str]:
    """A description in two: what it is, and what else there is to know, behind the semicolon."""
    says, _, also = curly(html.escape(text, quote=False)).rstrip(".").partition("; ")
    return says, also


def template_page(t: dict, tongue: Tongue) -> None:
    key, name = t["key"], t["name"]
    here = f"templates/{key}/"
    url = tongue.at(here)[1:]
    told = lambda text: tongue(text).replace("{name}", html.escape(name))
    source = f"{GITHUB_URL}/blob/main/templates/{key}/compose.yaml"
    names = ", ".join(s["name"] for s in t["services"])
    picture, size = map_of(t, tongue)
    # The first sentence says how one gets in; a long answer keeps the rest behind it.
    signing, rest = curly(marked(tongue.of(t["signing"]))), ""
    if len(re.sub(r"<[^>]+>", "", signing)) > 260:
        first = re.match(r"(.*?(?:[^\d\s.]|</code>)[.])\s+(?=[A-ZÇĞİÖŞÜА-ЯЁ<])", signing)
        signing, rest = first[1], signing[first.end():]
    more = f"<details><summary>{tongue('More')}</summary><p>{rest}</p></details>" if rest else ""
    website = f'<a href="{html.escape(t["website"])}">{html.escape(t["website"].split("//")[-1].removeprefix("www.").rstrip("/"))}</a>' if t["website"] else ""
    kind = tongue.of(t["category"])
    facts = [f'<a href="{tongue.at("templates/")}#{fold(kind).replace(" ", "-")}">{html.escape(kind)}</a>',
             html.escape(t["license"]), website, tongue('<a href="{source}">Compose file</a>, deployed and checked every night').replace("{source}", source)]
    says, also = split_also(tongue.of(t["description"]))
    # What the first sign-in says as well is not said twice; the English words tell.
    twice = " ".join(split_also(t["description"])[1].split()[:4]) in curly(marked(t["signing"])).lower()
    first = "İ" if tongue.path == "tr" and also[:1] == "i" else also[:1].upper()
    also = f"<p>{first}{also[1:]}.</p>" if also and not twice else ""
    body = f"""<main class="app">
<section class="first" style="{size}">
<div class="head"><h1 style="--word:{max(map(ems, name.split())):.2f};--em:{ems(name):.2f}"><span>{html.escape(name)}</span></h1><p>{says}.</p></div>
<div class="room">{picture}</div>
<div class="run">
<div class="line" style="--n:{len(key) + 15}"><code>servera add -t {key}</code><button type="button" data-copy="servera add -t {key}" aria-label="{tongue("Copy the command")}"><span><i>{tongue("Copy")}</i><i>{tongue("Copied")}</i></span></button></div>
<p>{told("Or press + on your dashboard and type {name}.")}{tongue.between}<span>{tongue('No Servera yet? <a href="/#start">One line installs it.</a>')}</span></p>
</div>
</section>
<section class="know">
<p><b>{tongue("First sign-in.")}</b> {signing}</p>{more}{also}
<p class="quiet">{" · ".join(f for f in facts if f)}</p>
</section>
</main>"""
    crumbs = {"@type": "BreadcrumbList", "itemListElement": [
        {"@type": "ListItem", "position": 1, "name": tongue("Templates"), "item": SITE + tongue.at("templates/")},
        {"@type": "ListItem", "position": 2, "name": name, "item": f"{SITE}/{url}"}]}
    about = {"@type": "SoftwareApplication", "name": name, "applicationCategory": t["category"],
             **({"url": t["website"]} if t["website"] else {}), **({"license": t["license"]} if t["license"] else {})}
    page = {"@type": "WebPage", "@id": f"{SITE}/{url}", "url": f"{SITE}/{url}", "name": tongue("{name} on Servera").replace("{name}", name),
            "inLanguage": tongue.lang, "dateModified": t["changed"], "about": about, "isPartOf": {"@id": f"{SITE}/#website"}}
    description = (tongue("Self-host {name} on your own server with Servera: {names}, set up in one step.").replace("{names}", names).replace("{name}", name)
                   + " " + tongue.of(t["description"]))
    write(f"{url}index.html", frame("", tongue("Self-host {name} · Servera").replace("{name}", name), description[:300], body, script=True, css=TPL_CSS,
                                    ld=[WEBSITE, page, crumbs], markdown=f"/{here}index.md" if tongue is EN else None,
                                    og=og_of(f"templates/{key}"), place=tongue("Templates"), tongue=tongue, page=here))
    if tongue is not EN:
        return
    kinds = {"database": "managed database", "bucket": "bucket"}
    write(f"{url}index.md", f"""# {name} on Servera

{t['description']}

- Category: {t['category']}
- License: {t['license'] or 'unknown'}
{f"- Website: {t['website']}" + chr(10) if t['website'] else ''}- Compose file, deployed and checked every night: {source}

## What it creates

""" + "\n".join(f"- {s['name']}: {kinds.get(s['kind']) or ('on its own domain' if s['public'] else 'private')} (`{s['image']}`)"
                for s in t["services"]) + f"""

Generated for it: {', '.join(t['secrets']) or 'nothing'}.

## The first sign-in

{plain(marked(t['signing']))}

## Start it

`servera add -t {key}`, or press + on a Servera dashboard and type {name}.
""")


for t in TEMPLATES:
    for tongue in speaking(f"templates/{t['key']}/"):
        template_page(t, tongue)


def entry(t: dict, tongue: Tongue) -> str:
    """A name on the wall, with the words that find it: in another language its own and the English ones."""
    here, short = f"templates/{t['key']}/", tongue.of(t["short"])
    both = lambda said, english: fold(english) if tongue is EN else " ".join(dict.fromkeys([fold(said), fold(english)]))
    style = f' style="--brand:{t["color"]}"' if t["color"] else ""
    words = "".join(f' data-{k}="{html.escape(v)}"' for k, v in (
        ("names", fold(t["name"]) + ("" if fold(t["key"]) == fold(t["name"]) else "|" + fold(t["key"]))),
        ("kind", both(tongue.of(t["category"]), t["category"])), ("about", both(short, purpose(t["description"]))), ("kin", t["kin"]), ("short", short)) if v)
    return f'<li{style}{words}><a href="{(tongue if tongue.has(here) else EN).at(here)}">{t["icon"]}<span>{html.escape(t["name"])}</span></a></li>'


ASK = f"{GITHUB_URL}/issues/new?title=Template:%20"
COUNT = len(TEMPLATES)
# Words that tell nothing about an app, in every language: a search for "a free app for notes" is one for notes.
NOTHING = "a an and app apps for free my of on own self server software the to with"
for tongue in TONGUES:
    count = lambda text: tongue(text).replace("{count}", str(COUNT))
    # The sentence that is finished by typing: where the name goes is up to the language.
    field = (f'<span class="field"><span>{tongue("what?")}</span><input type="text" aria-label="{tongue("Search templates")}" aria-describedby="say" '
             'autocomplete="off" autocapitalize="off" autocorrect="off" spellcheck="false" enterkeyhint="go"></span>')
    # What templates.js says, and the words it leaves out of a search.
    extra = f' data-none="{tongue("Not here yet. An image or a Compose file runs, too.")}" data-ask="{tongue("Ask for {text}")}" data-stop="{tongue.stop}"' + (
        "" if tongue is EN else f' data-nothing="{fold(tongue(NOTHING))}"')
    EN(NOTHING)
    write(tongue.at("templates/")[1:] + "index.html", frame(
        "", count("{count} apps to self-host · Servera Templates"),
        count("Self-host {count} apps on your own server with Servera, each with the databases it needs: {names} and more.").replace(
            "{names}", ("、" if tongue.stop == "。" else "، " if tongue.way == "rtl" else ", ").join(t["name"] for t in TEMPLATES[:12])),
        f"""<main class="all">
<div class="head"><h1>{tongue("Run {field}").replace("{field}", field)}</h1>
<p id="say" role="status">{count("{count} apps with the databases they need.")}{tongue.between}<span>{tongue("Type a name, or what it is for.")}</span></p></div>
<ul{extra}>{"".join(entry(t, tongue) for t in TEMPLATES)}<li class="ask"><a href="{ASK}">{PLUS}<span>{tongue("Ask for one")}</span></a></li></ul>
</main>""", script=True, css=TPL_CSS, js="templates.js", ld=[WEBSITE], markdown="/templates/index.md" if tongue is EN else None,
        og=og_of("templates") if tongue is EN else og_of(f"templates-{tongue.path}"), place=tongue("Templates"), tongue=tongue, page="templates/"))
if "--words" in sys.argv:
    print(json.dumps({"every page": list(Tongue.seen), "templates": [
        *dict.fromkeys(t["category"] for t in TEMPLATES), *(t["short"] for t in TEMPLATES)],
        "template pages": [text for t in TEMPLATES for text in (t["description"], t["signing"]) if text]}, ensure_ascii=False, indent=1))
    sys.exit()
check_words()
write("templates.js", (SRC / "templates.js").read_text())
write("templates/index.md", f"""# Servera templates

{COUNT} apps, each with the databases it needs. Start one with `servera add -t <key>`, or press + on a Servera
dashboard and type its name. Each has a page of its own in Markdown, `/templates/<key>/index.md`.

""" + "\n".join(f"- [{t['name']}]({SITE}/templates/{t['key']}/) (`{t['key']}`, {t['category']}): {t['description']}" for t in TEMPLATES) + "\n")

# --- what crawlers read ------------------------------------------------------------------------



def in_all(page: str, *sources: str) -> str:
    """A page: an entry for each language that has it, and in each of them all the others."""
    has = speaking(page)
    said = lambda t: [f"www/src/words/{'templates/' * page.startswith('templates/')}{t.path}.json"] * bool(t.path)
    if has == [EN]:
        return f"  <url><loc>{SITE}/{page}</loc><lastmod>{changed(*sources)}</lastmod></url>\n"
    links = "".join(f'<xhtml:link rel="alternate" hreflang="{code}" href="{SITE}{t.at(page)}"/>'
                    for code, t in [*((t.lang, t) for t in has), ("x-default", EN)])
    return "".join(f"  <url><loc>{SITE}{t.at(page)}</loc><lastmod>{changed(*sources, *said(t))}</lastmod>{links}</url>\n" for t in has)


write("sitemap.xml", '<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">\n'
      + in_all("", "www/src/home.html", "www/src/home.js") + in_all("support", "www/src/support.html")
      + in_all("privacy", "www/src/privacy.html") + in_all("templates/", "templates", "www/src/templates.js")
      + "".join(in_all(f"templates/{t['key']}/", f"templates/{t['key']}", SIGN_IN_GUIDE) for t in TEMPLATES) + "</urlset>\n")

# Search engines, AI search and AI training are all welcome: an open-source project wants to be
# known. Each group is named so the choice is on record.
BOTS = ["Googlebot", "Bingbot", "OAI-SearchBot", "ChatGPT-User", "GPTBot", "Claude-SearchBot", "Claude-User",
        "ClaudeBot", "PerplexityBot", "Perplexity-User", "Google-Extended", "Applebot", "Applebot-Extended", "CCBot"]
write("robots.txt", "".join(f"User-agent: {b}\n" for b in BOTS) + "Allow: /\n\nUser-agent: *\nAllow: /\n\n"
      f"Sitemap: {SITE}/sitemap.xml\n")

write("llms.txt", f"""# Servera

> {DESCRIPTION}

Servera is installed on your own Linux servers with one line and is free and open source (Apache 2.0). It runs apps
from a Git repository, a folder, an image or a Compose file, managed databases, buckets, functions and cron jobs, with
domains, previews of pull requests and backups that are test-restored every week, on one server or several.

## Start here

- [What Servera is, in Markdown]({SITE}/index.md)
- [Installation]({DOCS}/guides/installation): one line on Ubuntu 24.04 or 26.04
- [AI agents]({DOCS}/guides/agents): the CLI and the MCP server
- [Put an app online]({DOCS}/guides/new-project): repositories, databases, images and templates
- [iPhone, iPad and Mac apps]({DOCS}/guides/phones)
- [The {COUNT} templates]({SITE}/templates/index.md): apps with the databases they need
- [Moving from Railway]({DOCS}/guides/import-from-railway)

## Reference

- [Source code]({GITHUB_URL})
- [Documentation]({DOCS})
- [Changelog]({GITHUB_URL}/blob/main/CHANGELOG.md)
""")

# --- icons --------------------------------------------------------------------------------------

for name in ("favicon.svg", "apple-touch-icon.png", "icon-512.png"):
    shutil.copyfile(REPO / "web/public" / name, PUBLIC / name)

# --- the social previews -----------------------------------------------------------------------


def picture(page: str, out: str, css: str) -> None:
    """The first screen of a page as it stands without its script, by headless Chrome: a window of 960 by
    504 drawn at 1200 by 630, so that its words are still read at the size a chat shows it."""
    chrome = os.environ.get("CHROME", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
    text = re.sub(r"<script.*?</script>", "", (PUBLIC / page).read_text(), flags=re.S)
    text = text.replace("</style>", f"#nav a:not(.brand),footer{{display:none!important}}{css}</style>", 1)
    (PUBLIC / out).parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory() as work:
        source = pathlib.Path(work) / "page.html"
        source.write_text(text)
        subprocess.run([chrome, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--force-device-scale-factor=1.25",
                        "--window-size=960,504", f"--screenshot={PUBLIC / out}", source.as_uri()], check=True, capture_output=True)
    print("rendered", out)


for tongue in TONGUES[1:]:
    if rendering(f"home-{tongue.path}"):
        picture(f"{tongue.path}/index.html", f"og/home-{tongue.path}.png", ".first{height:448px!important}")
for tongue in TONGUES:
    name = f"templates-{tongue.path}" if tongue.path else "templates"
    if not rendering(name):
        continue
    picture(tongue.at("templates/")[1:] + "index.html", f"og/{name}.png", ".all{height:448px;min-height:0;overflow:hidden}.all .head{padding-top:6px}.all ul{margin-top:24px;font-size:16.5px}.ask{display:none!important}")
for t in TEMPLATES:
    if rendering(t["key"]):
        # A map too tall for the picture runs out of it.
        css = ".know,.run{display:none}.app .first{height:448px;min-height:0}.app .head{padding-top:6px}.room{min-height:0;margin-block:20px 32px}"
        if t["tall"]:
            css += ".room{container-type:inline-size;place-items:start center;overflow:hidden;-webkit-mask:linear-gradient(#000 60%,transparent)}.map{--u:1px}"
        picture(f"templates/{t['key']}/index.html", f"og/templates/{t['key']}.png", css)

print("built", PUBLIC, f"({COUNT} templates, {VERSION})")
# Nothing to stop for: these are shown in English until somebody says them.
for tongue in TONGUES[1:]:
    asked = {text for t in TEMPLATES for text in (t["category"], t["short"])}
    known = asked | {text for t in TEMPLATES for text in (t["description"], t["signing"])}
    late, gone = [text for text in sorted(asked) if text not in tongue.catalogue], [text for text in tongue.catalogue if text not in known]
    # A language that has pages of templates means to have them all.
    pages = [t["key"] for t in TEMPLATES if not tongue.has(f"templates/{t['key']}/")]
    pages = pages if len(pages) < len(TEMPLATES) else []
    if late or gone or pages:
        print(f"words/templates/{tongue.path}.json: {len(late)} of the list in English still, {len(gone)} no longer asked for"
              + (f", no page yet for {', '.join(pages)}" if pages else ""))
if UNWRITTEN:
    print("\nNOT READY TO GO OUT. The home page shows what this repository has no guide for:\n  " + "\n  ".join(UNWRITTEN)
          + "\nMerge it, or take its line out of WAYS in www/src/home.html (www/README.md, Before it goes out).", file=sys.stderr)
