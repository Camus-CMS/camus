// Small helpers. All content is inserted as text, never as HTML (no innerHTML),
// so that content from the CMS (titles, fields, file names) can never smuggle in markup.
(function () {
  'use strict';
  const C = (window.Camus = window.Camus || {});
  const { i18n } = C;

  const PROPS = new Set([
    'value',
    'checked',
    'disabled',
    'selected',
    'indeterminate',
    'multiple',
    'readOnly',
    'hidden',
  ]);

  function append(el, kids) {
    for (const k of kids.flat(Infinity)) {
      if (k === null || k === undefined || k === false) continue;
      el.append(k instanceof Node ? k : document.createTextNode(String(k)));
    }
  }

  // h('div', {class: 'x', onclick: fn}, 'Text', child…) builds an element.
  function h(tag, attrs, ...kids) {
    const el = document.createElement(tag);
    let value;
    if (attrs) {
      for (const k of Object.keys(attrs)) {
        const attrValue = attrs[k];
        if (attrValue === undefined || attrValue === null || attrValue === false) continue;
        if (k === 'class') el.className = Array.isArray(attrValue) ? attrValue.filter(Boolean).join(' ') : attrValue;
        else if (k === 'style' && typeof attrValue === 'object')
          Object.assign(el.style, attrValue); // CSSOM: allowed under a strict CSP
        else if (k === 'dataset') Object.assign(el.dataset, attrValue);
        else if (k.startsWith('on') && typeof attrValue === 'function') el.addEventListener(k.slice(2), attrValue);
        else if (k === 'value') value = attrValue;
        else if (PROPS.has(k)) el[k] = attrValue;
        else if (attrValue === true) el.setAttribute(k, '');
        else el.setAttribute(k, String(attrValue));
      }
    }
    append(el, kids);
    if (value !== undefined) el.value = value; // only set after the <option> children
    return el;
  }

  // put(el, ...children): like el.append, but null/false are skipped and arrays are flattened
  // (Node.append would insert them as the text "null" or "[object …]").
  function put(el, ...kids) {
    append(el, kids);
    return el;
  }

  function clear(el) {
    while (el.firstChild) el.removeChild(el.firstChild);
    return el;
  }

  // A size in decimal units (1 KB = 1000 bytes), as the quotas of the server are written ("5GB").
  function fmtBytes(n) {
    if (n < 1000) return n + ' B';
    if (n < 1e6) return (n / 1e3).toFixed(n < 1e4 ? 1 : 0) + ' KB';
    if (n < 1e9) return (n / 1e6).toFixed(1) + ' MB';
    return (n / 1e9).toFixed(1) + ' GB';
  }

  function fmtDate(iso) {
    const d = new Date(iso);
    if (isNaN(d)) return iso || '';
    return d.toLocaleString(i18n.locale, { dateStyle: 'medium', timeStyle: 'short' });
  }

  // A day ("2026-12-31", or a point in time) in the language of the UI, without a time.
  function fmtDay(value) {
    const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(String(value || ''));
    const d = m ? new Date(+m[1], +m[2] - 1, +m[3]) : new Date(value);
    if (isNaN(d)) return value || '';
    return d.toLocaleDateString(i18n.locale, { dateStyle: 'medium' });
  }

  // A point in time as an <input type="datetime-local"> takes it: in the time zone of the browser, to the minute.
  function localInput(value) {
    const date = new Date(value);
    if (isNaN(date)) return '';
    const two = (n) => String(n).padStart(2, '0');
    const day = date.getFullYear() + '-' + two(date.getMonth() + 1) + '-' + two(date.getDate());
    return day + 'T' + two(date.getHours()) + ':' + two(date.getMinutes());
  }

  function todayISO() {
    const d = new Date();
    const p = (n) => String(n).padStart(2, '0');
    return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate());
  }

  // Suitable for file names/URLs: lower case, umlauts resolved, the rest turned into "-".
  function slug(s) {
    return String(s)
      .toLowerCase()
      .replace(/ä/g, 'ae')
      .replace(/ö/g, 'oe')
      .replace(/ü/g, 'ue')
      .replace(/ß/g, 'ss')
      .replace(/[^a-z0-9._/-]+/g, '-')
      .replace(/-+/g, '-')
      .replace(/^-+|-+$/g, '');
  }

  const encPath = (p) => String(p).split('/').map(encodeURIComponent).join('/');
  const baseName = (p) => String(p).replace(/\/+$/, '').split('/').pop();
  const dirName = (p) => {
    const i = String(p).replace(/\/+$/, '').lastIndexOf('/');
    return i <= 0 ? '/' : p.slice(0, i);
  };
  const joinPath = (...parts) => '/' + parts.join('/').split('/').filter(Boolean).join('/');
  const extOf = (p) => {
    const m = /\.([A-Za-z0-9]+)$/.exec(p);
    return m ? m[1].toLowerCase() : '';
  };

  async function copyText(text) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      const ta = h('textarea', { value: text, style: { position: 'fixed', opacity: '0' } });
      document.body.append(ta);
      ta.select();
      let ok = false;
      try {
        ok = document.execCommand('copy');
      } catch {
        /* ignore */
      }
      ta.remove();
      return ok;
    }
  }

  // How strong a sign-in has to be (the "needs" of an account, see authz.Strength), the weakest first.
  const STRENGTH = { one_factor: 0, two_factors: 1, phishing_resistant: 2, device_bound: 3 };

  function debounce(fn, ms) {
    let t;
    return (...a) => {
      clearTimeout(t);
      t = setTimeout(() => fn(...a), ms);
    };
  }

  // The views a program built on Core adds to the UI (see ui.Addition in ui/additions.go). Its scripts, loaded after
  // those of Core and before app.js, add each with C.views[id] and addView({…}), which tells app.js how to show it:
  //   id      the name of the view, as in C.views
  //   route   the addresses it shows (a RegExp on location.hash); params(match) what it reads of them; title its title
  //   nav     its entry in the rail, or none: group (0 the work on the content, 1 the way to the live sites, 2 the
  //           administration), href, label, icon (a name of icons.js), visible(me) whether who is signed in sees it
  //           (me as GET /_camus/api/me answers), and count(), a promise of the number on its icon (0: none)
  const addedViews = [];
  function addView(view) {
    addedViews.push(view);
  }

  Object.assign(C, {
    addView,
    addedViews,
    h,
    put,
    clear,
    fmtBytes,
    fmtDate,
    fmtDay,
    localInput,
    todayISO,
    slug,
    encPath,
    baseName,
    dirName,
    joinPath,
    extOf,
    copyText,
    debounce,
    STRENGTH,
  });
})();
