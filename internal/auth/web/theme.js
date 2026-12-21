// The color scheme of the sign-in pages: before signing in nobody's settings are known, so they take the choice this
// browser remembers from the editorial UI (js/theme.js there keeps it up to date), or the system setting. Loaded in the
// head, before the page is drawn.
(function () {
  'use strict';
  let theme = null;
  try {
    theme = localStorage.getItem('camus.theme');
  } catch {
    /* storage blocked: the system setting */
  }
  if (theme === 'light' || theme === 'dark') document.documentElement.setAttribute('data-theme', theme);
})();
