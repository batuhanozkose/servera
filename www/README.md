# servera.build

The project's site at `servera.build`: the home page, and the privacy policy and support page the
App Store links to.

| Path | Page |
|---|---|
| `/` | Home: a small company to break, the second before a mistake, and the line that installs it |
| `/tr/`, `/de/`, … | The same pages in nine other languages, see below: home, `support`, `privacy`, `templates/`, and `404.html` |
| `/tr/templates/<key>/` | The page of a template, in Turkish only so far |
| `/templates/` | Every template on one wall; "Run what?" is finished by typing and the names that answer stand out |
| `/templates/<key>/` | One page per template: the map of what it creates, the command that starts it, how the first sign-in works |
| `/privacy` | Privacy policy for the app, the push relay and this site |
| `/support` | Where to get help |
| `/404.html` | An address that leads nowhere |
| `/index.md`, `/templates/index.md`, `/templates/<key>/index.md`, `/llms.txt` | The home page and the templates in Markdown (a template's also names the secrets generated for it), and a short guide to the project for AI assistants |
| `/sitemap.xml`, `/robots.txt` | For search engines; every crawler is allowed, AI search and training included |

`build.py` writes everything in `public/` from:

- `src/home.html`, `src/home.css` and `src/home.js`: the home page, see below;
- `src/words/<language>.json`: the pages in another language, and `src/words/templates/<language>.json`: what the
  templates say of themselves in it;
- `src/site.css` and `src/site.js`: what every page shares, with the dashboard's tokens for light and
  dark, which follow the reader's setting;
- `src/templates.css` and `src/templates.js`: the list of templates and a template's page;
- `src/privacy.html` and `src/support.html`: what these two pages say; when the policy changes, change
  the date in `build.py` too, and both in every language;
- each template's `compose.yaml` (its description, license, website, services and secrets) and the
  table in `docs/guides/template-sign-in.md`, for the template pages; a template is listed
  there before its page says how to sign in;
- the mark in `web/src/app/mark.ts`, and the release from `CHANGELOG.md`.

Edit those, not the HTML, then build and commit `public/`:

```bash
python3 www/build.py
```

`--og` also renders the social previews of the list and of every template (`public/og/`), which are their
first screens, with headless Chrome; `--og=n8n,ghost` only those named (`templates` is the list). A new
template shows the home page's preview until its own is rendered. `--og=home-tr` renders the home page's in Turkish, and so
for each language: do it when its first headline changes; `--og=templates-tr` renders the list in Turkish. A template's page
shows the English preview in every language. The English home page's, `public/og.png`, is a
picture of its map with one plug out and is made by hand.

## The languages

The home page, the support page, the privacy policy and the list of templates speak ten languages, and a template's page
two ([ADR 0141](../docs/adr/0141-languages.md)). English stands at `/`; each other language has a path of its own.

- **A sentence is known by its English words.** In `home.html`, `support.html`, `privacy.html` and the texts of `build.py` it stands in
  `[[double brackets]]` or in a call of `tongue()`, in `home.js` in a call of `tr()`; `|` parts a headline into its two
  halves, and `{n}` is a place for a value. `src/words/<language>.json` holds each sentence and what it is in that language.
- **Change a sentence, and all nine need it.** The build names what is missing, left over, or has lost a link, and stops.
  `python3 www/build.py --words` prints every sentence, for a new language.
- **What a template says may be missing.** `src/words/templates/<language>.json` holds the categories, the line of each
  template in the list and, for its page, its `description` and its row of `template-sign-in.md`, each under its
  English words. The list shows the English line until it is there, and links to the English page until both texts of the page
  are. The build says what is missing or left over and goes on, so a new template needs English only.
- **The search finds the words of the page's language and the English ones.** `NOTHING` in `build.py` is the list of words that
  tell nothing in a search ("a free app for"), and each language has its own.
- **Links between the site's pages are written in English,** `/templates/`; `Tongue.lead` turns each into the page of the
  reader's language where there is one.
- **To add a language,** write its file, add its line to `TONGUES` in `build.py` and its path to `nginx.conf`, then look at
  the page in a wide window, an upright one and a phone. The numbers in its line make the headlines and the names in
  the pill smaller where that language needs more letters; every headline of `home.js` has to fit, not only the first.
- **The map keeps its left and right** in Arabic; the words around it run from right to left.
- **No reader is redirected.** `site.js` shows the name of the reader's own language in the bar where there is one.

## The templates

- **The search finds what the dashboard's finds.** `templates.js` weighs words as
  `web/src/features/add/find.ts` does, and `build.py` reads the names of other products ("notion" finds
  a wiki) from that file: change the weighing in both. What is typed stands in the address, so
  `/templates/#wiki` is a link to a search; the category on a template's page is one.
- **The map is read from `compose.yaml`:** a card for each service, its domain, its volumes, the version
  of a database, and a line where a service names another's address or waits for it (`depends_on`). It is drawn twice,
  for a wide window and for a phone.
- **The line under a name** is the template's `description` up to its first semicolon; what follows
  stands further down. In the list it is cut to one line.

## The home page

Three scenes, each one moved by the reader's hand and none by scrolling, and the apps before the last:

1. **Go ahead. Break it.** A map of a small company: a shop, its Postgres and a standby, on three
   servers that hang by their cables. Servera itself runs on helsinki, the one with the mark: without
   it the apps go on, and nothing is moved. The reader breaks it, by the ways in the pill or by pulling
   a plug, and the map answers as Servera does. While something is broken, what depends on it says so.
2. **You forgot the WHERE. Go back one second.** The clock and the seconds of that shop's database,
   around the one that emptied its orders. The strip is dragged, thrown, tapped or moved with the
   arrow keys, and the button in the headline goes back a second at a time.
3. **Leave your desk.** The apps for iPhone, iPad and Mac: the App Store, the newest disk image, and the
   first screen of a project. "Apps" in the menu of every page leads here (`/#apps`).
4. **Now plug in yours.** The same parts and a server that is not plugged in yet: copying the
   line that installs Servera plugs it in.

- **Every answer is true.** What the headline and the cards say comes from the guides:
  [deleted things](../docs/guides/deleted.md), [backups](../docs/guides/backups.md),
  [high availability](../docs/guides/high-availability.md) and
  [several servers](../docs/guides/servers.md), and the guides of the first visitor (a broken
  version) and of what an agent has to ask for. When one of them changes, change the sentence in
  `home.js` (and in the other languages), and the same answer in `home.html`, where it stands in words for a reader without the
  script and for `index.md`.
- **A way is one line** in the `{{WAYS}}` block of `home.html`: its key, its name, its name on a
  phone, its answer in words and the guide that proves it. Words in `[brackets]` lead to that guide
  once it is in `docs/guides`; until then they are only words, and the build says that the site is not
  ready. Take the line out and that way is gone from the pill, from the page without the script, from
  `index.md` and from what has to be tried before the pill opens; `home.js` needs no change.
- **The number that runs was measured:** 37 seconds is the median of the 72-hour test in
  [high availability](../docs/guides/high-availability.md#measured). It is
  counted from zero, about fourteen seconds in one. Other waits are said in words ("A few minutes."),
  because an installation can set them.
- **Sizes are in `home.css` only.** The map is drawn in units of its own; `.stage` has the place of
  every part, once for each shape of the window (wide, upright, a phone, a tall phone, a low window). `home.js`
  reads these numbers to move the parts, and `build.py` reads them to draw the cables into the HTML,
  so the page is whole before the script runs and without it. The line of a resting cable is worked
  out in both (`lie`, `even`, `slopes` and `thread`): change them together.
- **`home.js`** has one loop that runs only while something moves. A cable that is plugged in swings
  about its drawn curve; one that is pulled is a rope. The ways are plays, one at a time: a new one
  ends the one before and makes everything well again first. If nobody touches the page, the first
  plug slips twice and falls after 18 seconds, so that a reader who only looks sees an answer too.
  What the cards say is worked out in one place (`tell`) from what runs, never set by a play.
- **The dashboard is shown once,** by the Backups page of a sample project: `public/product-*.webp`, for a
  wide window (1120 × 752) and a phone (390 × 640), light and dark, at twice that size. They are made by hand;
  take them again when that page changes, and say in `build.py` what they show.
- **The phone is a real screen** of the app's demo: `public/app-dark.webp` and `app-light.webp`, 800 × 1740, from an
  iPhone simulator with its clock at 9:41 (`xcrun simctl launch booted build.servera.app -demo YES -look dark
  -at /projects/storefront`). Take them again when the app's map changes.
- **Safari on an iPhone shows Apple's own banner** for the app on every page: the `apple-itunes-app` line in
  `build.py`, with the same `STORE_ID` as the links.
- With reduced motion nothing flies or swings, there are no visitors, and the words still change.
  Everything works by keyboard, and what happens is told to a screen reader in one sentence.

## Before it goes out

A push to `main` that touches `www/` puts the site out, so what it says has to be released first:

1. The first visitor (`docs/guides/first-visitor.md`) and an agent that has to ask
   (`docs/guides/ask-first.md`) are merged. `build.py` warns until both guides are here.
2. A release of Servera and of the Mac app has them, and Put Back, `--private` and Use This Mac.
3. `python3 www/build.py` ran after that release, so that the footer names it.

What is not ready by then goes: take its line out of `{{WAYS}}` and out of the project's `README.md`.

## Where it runs

It runs as a Servera service on the project's own installation (nginx, `Dockerfile`, root directory
`www`), with the custom domain `servera.build`. It deploys on its own when a push to `main` changes
a file under `www/` (watch path `/www/**`); pushes that touch only the rest of the repository leave
it alone. To try it before a push, build the image and open it on port 8080:

```bash
docker build -t servera-www www && docker run --rm -p 127.0.0.1:8080:8080 servera-www
```
