// Languages of the editorial UI.
//
// The texts in the code are English: English is the source language and the default. Every visible text goes through
// t() (or tn() when it depends on a number, tf() when a part of it is an element), which looks it up in the catalog of
// the chosen language. A text without an entry stays English, so a missing translation is visible but harmless; ui's
// tests check that the German catalog is complete. Placeholders in braces ("{name}") are filled in after the lookup, so
// a translation can put them where its grammar wants them.
//
// The catalogs are those of the language packs (internal/langpack: editorial.yaml): German is built in, further
// languages are installed. The server sends the one of the chosen language in lang.js, which the page loads before this
// file: it sets window.CamusLanguage to the language, its direction ("rtl" for Arabic or Hebrew, see
// langpack.Direction), the languages to choose from and the translations. A text with a number in it may have a form
// for each plural category of the language (Intl.PluralRules), which tn() picks.
//
// The choice is kept in the user's settings on the server and remembered by the browser in the cookie camus_lang, which
// the sign-in pages use too and the server reads for lang.js; after signing in the settings decide (app.js). Changing
// it reloads the page: every view, menu and constant is then built in the new language. This file is also loaded on
// pages with direct editing (render.InjectEditor), for inline.js.
(function () {
  'use strict';
  const C = (window.Camus = window.Camus || {});

  const COOKIE = 'camus_lang';
  const given = window.CamusLanguage || {
    lang: 'en',
    dir: 'ltr',
    languages: { en: 'English' },
    order: ['en'],
    texts: {},
  };
  // The languages offered, each named in its own language, in their order.
  const LANGUAGES = {};
  for (const code of given.order) LANGUAGES[code] = given.languages[code];
  const lang = given.lang;
  const dir = given.dir === 'rtl' ? 'rtl' : 'ltr';
  // The arrow keys that go on and back along a line (to the next tab, to indent): where the line goes from right to
  // left, the left one goes on.
  const forward = dir === 'rtl' ? 'ArrowLeft' : 'ArrowRight';
  const backward = dir === 'rtl' ? 'ArrowRight' : 'ArrowLeft';
  const catalogs = { [lang]: Object.assign({}, given.texts) };
  let rules = null;
  try {
    rules = new Intl.PluralRules(lang);
  } catch {
    /* a language the browser does not know: one for 1, the other form for every other number */
  }

  // A page opened from the UI on another host brings the UI's language along in its fragment (see C.openURL): taken
  // over, and where this host had another one, the page loads again in it.
  const handed = /^#camus-lang=([a-z]{2,3}(?:-[A-Z]{2})?)$/.exec(location.hash);
  if (handed) {
    history.replaceState(history.state, '', location.pathname + location.search);
    if (handed[1] !== lang && choose(handed[1])) location.reload();
  }

  // The entry of a text in the catalog: a string, or the forms of a text with a number in it.
  function entry(text) {
    const catalog = catalogs[lang];
    return catalog && catalog[text];
  }

  function lookup(text) {
    const found = entry(text);
    return (found && typeof found === 'object' ? found.other : found) || text;
  }

  function fill(s, params) {
    return params ? s.replace(/\{(\w+)\}/g, (m, k) => (k in params ? String(params[k]) : m)) : s;
  }

  // t('Delete “{name}”?', {name}) → the text in the chosen language, placeholders filled in.
  function t(text, params) {
    return fill(lookup(text), params);
  }

  // tn(n, '{n} file', '{n} files'): the form of the chosen language for n, where its catalog has forms for the text
  // (under the English text for the others); else the English text for one (for 1) or the others, translated.
  function tn(count, one, other, params) {
    const found = entry(other);
    if (found && typeof found === 'object') {
      const category = rules ? rules.select(count) : count === 1 ? 'one' : 'other';
      const form = ['=' + count, category, 'other'].find((key) => typeof found[key] === 'string');
      return fill(form ? found[form] : other, { ...params, n: count });
    }
    return t(count === 1 ? one : other, { ...params, n: count });
  }

  // tf('From release {id}', {id: h('code', …)}) → ['From release ', <code>]: like t(), for texts with elements in them
  // (h() takes the list).
  function tf(text, params) {
    return lookup(text)
      .split(/\{(\w+)\}/)
      .map((part, i) => (i % 2 ? (part in params ? params[part] : '{' + part + '}') : part))
      .filter((part) => part !== '');
  }

  // Adds texts to the catalog of a language: those of what a program adds to the UI (see ui/additions.go).
  function add(code, entries) {
    catalogs[code] = Object.assign(catalogs[code] || {}, entries);
  }

  // Remembers a language for the next start (the caller reloads the page); false when the browser cannot remember it.
  // On a page outside /_camus/ (direct editing on the host of a site) the cookie is not to be seen, only set.
  function choose(code) {
    if (!LANGUAGES[code]) return false;
    const set = COOKIE + '=' + code;
    try {
      document.cookie = set + '; Path=/_camus/; Max-Age=31536000; SameSite=Lax';
      return location.pathname.startsWith('/_camus/')
        ? document.cookie.split(/;\s*/).includes(set)
        : navigator.cookieEnabled;
    } catch {
      return false; /* cookies blocked: only this page */
    }
  }

  // ---- Texts of the theme -------------------------------------------------------------------------------------------
  // Names of page types and elements, labels and help texts of fields come from theme.yaml, written in the language of
  // the theme. A theme can translate them (section "translations"); the admin API passes them on as {language: {text:
  // translation}}.
  function themeText(translations, text) {
    const own = translations && translations[lang];
    return (typeof text === 'string' && own && own[text]) || text;
  }

  function localizeText(obj, key, tr) {
    if (obj[key]) obj[key] = themeText(tr, obj[key]);
  }
  function localizeFields(fields, tr) {
    for (const f of fields || []) {
      localizeText(f, 'label', tr);
      localizeText(f, 'help', tr);
      localizeText(f, 'placeholder', tr);
      for (const option of Object.keys(f.labels || {})) localizeText(f.labels, option, tr);
      localizeFields(f.fields, tr); // the fields of the entries of a list
    }
  }
  function localizeDef(def, tr) {
    localizeText(def, 'title', tr);
    localizeText(def, 'description', tr);
    localizeFields(def.fields, tr);
    localizeFields(def.meta, tr);
    for (const group of def.groups || []) {
      localizeText(group, 'label', tr);
      localizeText(group, 'help', tr);
    }
  }

  // Translates the theme texts of a site object of the admin API (/api/sites) in place.
  // The labels of the styles: a theme translates its own with its translations, the core those it brings
  // (internal/theme/styles.go).
  function localizeStyles(styles, tr) {
    const core = {
      Lead: t('Lead'),
      Notice: t('Notice'),
      Warning: t('Warning'),
      'Small print': t('Small print'),
      Centered: t('Centered'),
      'Accent color': t('Accent color'),
      Large: t('Large'),
      Small: t('Small'),
    };
    for (const style of [...(styles.blocks || []), ...(styles.text || [])]) {
      const own = themeText(tr, style.label);
      style.label = own !== style.label ? own : core[style.label] || style.label || style.name;
    }
  }

  function localizeSite(site) {
    const tr = site && site.translations;
    if (site && site.styles) localizeStyles(site.styles, tr);
    if (!tr || !tr[lang]) return site;
    for (const def of Object.values(site.schemas || {})) localizeDef(def, tr);
    for (const def of Object.values(site.elements || {})) localizeDef(def, tr);
    for (const category of site.element_categories || []) localizeText(category, 'label', tr);
    localizeFields(site.meta, tr);
    localizeFields(site.file_meta, tr);
    localizeFields(site.folder_meta, tr);
    return site;
  }

  // The name of a language in the language of the UI ("fr": "French", in German "Französisch"); its code where the
  // browser cannot name it.
  function languageName(code) {
    try {
      return new Intl.DisplayNames([lang], { type: 'language' }).of(code) || code;
    } catch {
      return code;
    }
  }

  C.i18n = {
    lang,
    dir,
    forward,
    backward,
    languages: LANGUAGES,
    locale: lang,
    add,
    choose,
    t,
    tn,
    tf,
    themeText,
    localizeSite,
    languageName,
  };
  C.t = t;
  C.tn = tn;
  C.tf = tf;
})();
