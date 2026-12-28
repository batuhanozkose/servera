// servera.build: what every page shares. Each part runs only where the page has it.
const $$ = (s, r = document) => [...r.querySelectorAll(s)];

// Copy: the word turns for a moment. Where the browser does not allow it the text is selected
// instead, ready for the reader's own keys.
$$('[data-copy]').forEach((b) => b.addEventListener('click', async () => {
  try {
    await navigator.clipboard.writeText(b.dataset.copy);
  } catch {
    const text = b.parentElement.querySelector('code');
    if (text) getSelection().selectAllChildren(text);
    return;
  }
  b.classList.add('done');
  setTimeout(() => b.classList.remove('done'), 1600);
}));

// Languages: nobody is sent anywhere. A reader whose browser prefers another language that the page
// has finds that one, by its own name, in the bar.
const tongues = document.querySelector('.tongues');
if (tongues) {
  const links = $$('a', tongues), one = document.querySelector('#nav .tongue');
  for (const wish of navigator.languages ?? []) {
    // Written Chinese is two languages, and this is the simplified one.
    if (/^zh-(hant|tw|hk|mo)/i.test(wish)) continue;
    const link = links.find((a) => a.lang.split('-')[0] === wish.toLowerCase().split('-')[0]);
    if (!link) continue;
    if (!link.hasAttribute('aria-current')) Object.assign(one, { href: link.href, hreflang: link.lang, lang: link.lang, textContent: link.textContent, hidden: false });
    break;
  }
  addEventListener('click', (e) => { if (!tongues.contains(e.target)) tongues.open = false; });
  addEventListener('keydown', (e) => {
    if (e.key !== 'Escape' || !tongues.open) return;
    if (tongues.contains(document.activeElement)) tongues.firstChild.focus();
    tongues.open = false;
  });
}
