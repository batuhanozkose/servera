# 0141. Languages: few, whole, and the site first

- **Status:** Accepted
- **Date:** 2026-12-29

## Context

Everything Servera says is in English: about 3,000 sentences in the dashboard, 1,500 in the server, and those of
the iPhone, Mac and Android apps. People who run servers in other languages find us less easily and read us more
slowly. The release before 1.0 takes fixes only, and a translation touches nearly every screen.

Two projects like ours have tried. Dokploy had about eighteen languages, most of them empty or half done, and took
all of them out again in 2026. Coolify lists twenty, but its file holds 51 sentences, so a translated dashboard is
still an English one.

## Decision

**The website now, the product after 1.0.** servera.build's home page and support page speak English, German,
Spanish, French, Brazilian Portuguese, Turkish, Russian, Arabic, Simplified Chinese and Japanese.

- **Each language has its own address:** English at `/`, the others under a path, `/tr/` and `/tr/support`. Every page
  names all its languages (`hreflang`, itself included, and `x-default` for English), is its own canonical page, and
  stands in the sitemap with the others.
- **Nobody is redirected.** Neither the browser's language nor the address of the visitor decides. A reader whose
  browser prefers another of our languages finds its name in the bar; the foot lists all of them.
- **A sentence is known by its English words.** `www/src/words/<language>.json` says each of them. The build stops when
  one is missing, is left over, or has lost a link, so that no language is ever half there.
- **What stays in English says so** in its links: the docs, the pages of the templates, the privacy policy.

**The product, after 1.0 and after shared volumes and the import from Coolify:**

- The texts leave the code first, with English as the only language, in the dashboard and the apps. The server sends a
  code and its values with what it says, beside the English sentence that scripts and older apps read.
- Turkish comes first, whole, in the dashboard and the apps, because its words can be judged here. Then Spanish,
  Brazilian Portuguese and Chinese; others when people ask for them. Arabic comes last: its screens run from right to left.
- A language is released when it is whole. A test fails when a sentence is missing, as on the site.
- Logs, commands, the API and words that developers say in English (deploy, volume) stay as they are. So do the guides,
  about 100,000 words, for now.

## Alternatives considered

- **All languages before 1.0:** the largest change to the screens in the weeks that should have the fewest.
- **A domain for each language, or `?lang=`:** the first splits what the site has earned with search engines, the second
  is not recommended by them.
- **Redirecting by browser or country:** search engines come from one country and with no language, and would see one
  page only; people who chose a link would be sent elsewhere.
- **Pages of the templates in every language:** 94 pages by ten languages, with a text for each new template in all of
  them. It would be out of date with the first template somebody contributes.

## Consequences

- A changed sentence on the home page needs nine others before the site can be built. That is meant.
- The home page's headlines are fitted to each language's longest one (`TONGUES` in `www/build.py`).
