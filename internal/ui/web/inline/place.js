// Direct editing: the place on the page. Switching between editing and the view, or between the draft and the saved
// page, loads the page again; the place travels along, so the page opens where it was (see inline/core.js).
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)

  // Switching between editing and the view, or between the draft and the saved page, loads the page again, which would
  // start at the top: the place on the page travels along in the session (for this page only, and only for a moment).
  // The place is the scroll position and the first piece of content from the top of the window with its distance to it:
  // editing shows more than the view (empty fields to fill in, the toolbars), so the same text sits a little lower
  // there, and it is found again where it is now. What a fixed or sticky part of the theme holds (the header with its
  // logo) is at the top of the window wherever the page is: it never marks a place.
  const PLACE_KEY = 'camus-place';
  const EDITOR = // what the editor adds to the page
    '.camus-bar, .camus-corner, .camus-pill, .camus-tools, .camus-pins, .camus-add, .camus-eltools, .camus-eladd, .camus-refadd, .camus-refmissing, .camus-typemenu, .camus-toast, .camus-overlay, .camus-uidialog';
  const CONTENT = 'h1, h2, h3, h4, h5, h6, p, li, blockquote, figcaption, img, td, dt, dd';
  const snippet = (el) => el.textContent.replace(/\s+/g, ' ').trim().slice(0, 120);
  const sameContent = (el, anchor) =>
    anchor.src ? el.getAttribute('src') === anchor.src : snippet(el) === anchor.text;
  function pinned(el) {
    for (let node = el; node && node !== document.body; node = node.parentElement) {
      const position = getComputedStyle(node).position;
      if (position === 'fixed' || position === 'sticky') return true;
    }
    return false;
  }
  function anchorHere() {
    for (const el of document.querySelectorAll(CONTENT)) {
      if (el.closest(EDITOR)) continue;
      const box = el.getBoundingClientRect();
      if (box.height <= 0 || box.bottom <= 0 || pinned(el)) continue;
      const anchor =
        el.tagName === 'IMG'
          ? { tag: 'img', src: el.getAttribute('src') }
          : { tag: el.tagName.toLowerCase(), text: snippet(el) };
      if (anchor.src || anchor.text) return { ...anchor, top: box.top };
    }
    return null;
  }
  function keepPlace() {
    try {
      sessionStorage.setItem(
        PLACE_KEY,
        JSON.stringify({ path: location.pathname, y: window.scrollY, anchor: anchorHere(), at: Date.now() }),
      );
    } catch {
      /* storage may be blocked */
    }
  }
  function goKeepingPlace(url) {
    keepPlace();
    location.href = url;
  }
  function reloadKeepingPlace() {
    keepPlace();
    location.reload();
  }
  function restorePlace() {
    let place = null;
    try {
      place = JSON.parse(sessionStorage.getItem(PLACE_KEY) || 'null');
      sessionStorage.removeItem(PLACE_KEY);
    } catch {
      return;
    }
    if (!place || place.path !== location.pathname || !(Date.now() - place.at < 10000)) return;
    // Where the content of the anchor is now (the one nearest to the old place, should it occur more than once), else
    // the old position.
    const target = () => {
      const anchor = place.anchor;
      if (!anchor) return place.y;
      let best = null;
      for (const el of document.querySelectorAll(anchor.tag)) {
        if (el.closest(EDITOR) || !sameContent(el, anchor) || pinned(el)) continue;
        const top = el.getBoundingClientRect().top + window.scrollY - anchor.top;
        if (best === null || Math.abs(top - place.y) < Math.abs(best - place.y)) best = top;
      }
      return best === null ? place.y : best;
    };
    // at once: a theme with "scroll-behavior: smooth" would start an animation that the loading page cuts short
    const go = () => {
      const top = Math.max(0, target());
      if (Math.abs(top - window.scrollY) >= 1) window.scrollTo({ top, behavior: 'instant' });
    };
    go();
    // Images and fonts change the page until it has loaded, and the place may move or be out of reach until then. Once
    // it has loaded, go there again, unless the editor has moved on in the meantime.
    let moved = false;
    const onInput = () => {
      moved = true;
    };
    for (const type of ['wheel', 'touchmove', 'keydown'])
      window.addEventListener(type, onInput, { once: true, passive: true });
    if (document.readyState === 'complete') return;
    window.addEventListener(
      'load',
      () => {
        if (!moved) go();
      },
      { once: true },
    );
  }

  Object.assign(E, { EDITOR, goKeepingPlace, keepPlace, reloadKeepingPlace, restorePlace });
})();
