// Where an upload goes when nothing else says so, for the views of the editorial UI and for the editing in the page
// alike: the folder chosen last in the media view of a site, as the browser remembers it, else /media. And the name an
// uploaded file gets, as a reference allows it.
//
// C.uploadFolder.of(site): that folder; C.uploadFolder.remember(site, folder) keeps another one.
// C.uploadFolder.DEFAULT: /media, offered even before it exists (the first upload creates it).
// C.safeFileName(name): lower case, umlauts written out, anything else "-", the ending kept ("Stage 1.JPG" →
// "stage-1.jpg").
(function () {
  'use strict';
  const C = (window.Camus = window.Camus || {});

  const KEY = 'camus.mediaFolder'; // {site: folder}
  const DEFAULT = '/media';
  function remembered() {
    try {
      return JSON.parse(localStorage.getItem(KEY) || '{}') || {};
    } catch {
      return {};
    }
  }
  function remember(site, folder) {
    try {
      localStorage.setItem(KEY, JSON.stringify({ ...remembered(), [site]: folder }));
    } catch {
      // storage blocked: only this visit
    }
  }

  const slug = (text) =>
    String(text)
      .toLowerCase()
      .replace(/ä/g, 'ae')
      .replace(/ö/g, 'oe')
      .replace(/ü/g, 'ue')
      .replace(/ß/g, 'ss')
      .replace(/[^a-z0-9._-]+/g, '-')
      .replace(/-+/g, '-')
      .replace(/^-+|-+$/g, '');
  const safeFileName = (name) => slug(name.replace(/\.[^.]+$/, '')) + (/\.[^.]+$/.exec(name) || [''])[0].toLowerCase();

  C.uploadFolder = { DEFAULT, of: (site) => remembered()[site] || DEFAULT, remember };
  C.safeFileName = safeFileName;
})();
