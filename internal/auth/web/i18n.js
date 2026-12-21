// Languages of the sign-in pages. The texts come from the server in the language the browser chose (lang.js, loaded
// before this file, sets window.CamusLanguage; see internal/langpack): the server keeps the choice in the cookie
// camus_lang, which the editorial UI (ui/web/js/i18n.js) uses too, so these pages speak the language last used in this
// browser. After signing in the user's settings decide, except for a language chosen here just now: that one goes into
// the settings. The server writes the e-mails of a sign-in in this language as well.
//
// The pages are written in English. Elements marked with data-i18n get their text in the chosen language; the scripts
// use t() for theirs and message() for the messages of the server, which are English too. auth's tests check that every
// text has a German entry (signin.yaml of the German pack). A language written from right to left (lang.js says so)
// turns the page around.
(function () {
  'use strict';
  const given = window.CamusLanguage || { lang: 'en', languages: { en: 'English' }, order: ['en'], texts: {} };
  const lang = given.lang;
  const catalog = given.texts;

  function t(text, params) {
    const entry = catalog[text];
    const s = (entry && typeof entry === 'object' ? entry.other : entry) || text;
    return params ? s.replace(/\{(\w+)\}/g, (m, k) => (k in params ? String(params[k]) : m)) : s;
  }

  // A message of the server in the chosen language (the ones with a number in them by pattern, the others word for
  // word).
  function message(text) {
    const wait = /^Too many attempts\. Please try again in (\d+) minutes?\.$/.exec(text);
    if (wait)
      return wait[1] === '1'
        ? t('Too many attempts. Please try again in {n} minute.', { n: 1 })
        : t('Too many attempts. Please try again in {n} minutes.', { n: wait[1] });
    return t(text);
  }

  document.documentElement.lang = lang;
  document.documentElement.dir = given.dir === 'rtl' ? 'rtl' : 'ltr';
  document.title = t(document.title);
  // (a text that spans lines in the page counts with single spaces)
  for (const el of document.querySelectorAll('[data-i18n]'))
    el.textContent = t(el.textContent.trim().replace(/\s+/g, ' '));

  // The choice of the language: a new one reloads the page, which then gets its texts.
  const select = document.getElementById('lang');
  if (select) {
    for (const code of given.order) {
      const option = document.createElement('option');
      option.value = code;
      option.lang = code;
      option.textContent = given.languages[code];
      select.append(option);
    }
    select.value = lang;
    // The choice made here is the user's new one: the UI takes it into their settings after signing in (the mark in the
    // session of the tab).
    select.addEventListener('change', () => {
      try {
        document.cookie = 'camus_lang=' + select.value + '; Path=/_camus/; Max-Age=31536000; SameSite=Lax';
        sessionStorage.setItem('camus.lang-chosen', select.value);
      } catch {
        /* storage blocked */
      }
      location.reload();
    });
  }

  window.CamusAuth = { lang, t, message };
})();
