// Applies the saved theme before first paint to avoid a flash. A file rather than an inline
// script, so the Content-Security-Policy can forbid inline scripts.
;(function () {
  try {
    var t = localStorage.getItem('servera.theme') || 'system'
    if (t === 'system') t = matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
    document.documentElement.dataset.theme = t
  } catch (e) {}
})()
