// Direct editing: injected into the rendered page in the editorial UI (see render.InjectEditor). The theme marks
// editable places with data-camus-field/-kind (Env.Field); these scripts make them editable and save changes with
// PATCH to the admin API. They work exclusively with text (textContent, createElement): content is never inserted as
// HTML.
//
// Every change goes into the editor's draft of the page (see package draft on the server): typed text a moment after
// the last keystroke (at once when the focus leaves the field, the page is left or the saved page is shown), and the
// content elements and the values at once. The server renders the page from the draft; only "Save" makes the draft the
// page, "Discard" throws it away, and following a link away from a page with a draft asks which of the two it is to be
// (unless the user always keeps drafts). The form editor of the editorial UI works on the same draft.
//
// The editor is several classic scripts that share window.Camus.inline (E), loaded in this order (see
// render.EditorScripts): core (this one: what the page is, the texts, the helpers, talking to the server), place,
// devices (the page as on a tablet or a phone), runs, drafts, accessibility (the check of the draft), ui-dialog (a
// dialog of the editorial UI over the page), publish, bar (the bar at the bottom and its menu), presence (who else
// works on the page), texttools (what a text has beside typing), media (the picker of files), describe (what an image
// can be described with), then one script per kind of field (text, values, image, references, entries, blocks),
// settings (what the page does not show), comments (those of the editors on the page) and write (the AI service, which
// writes and revises texts), then ../inline.js, which starts it, and elements (the content elements). Each one takes
// from E at its top what the scripts before it add, and adds its own at its end. Where the page is not edited, this one
// adds nothing and the others do nothing.
//
// The texts are in the language of the editorial UI (i18n.js, injected in front of these scripts). The page itself
// keeps its own language, so everything the editor adds carries the UI's language in a lang attribute.
(function () {
  'use strict';
  const C = window.Camus;
  // framed: the page is in the frame of the device view (inline/devices.js), which shows it as on a tablet or a phone
  // over the page itself; it is edited there as in the window.
  const framed = window.name === 'camus-device';
  const info = editInfo();
  if (!info) return;

  // What the server tells the editor about the page (the meta "camus-edit"); null where the editor stays silent: the
  // page has no such meta, or it is only the preview inside the editorial UI.
  function editInfo() {
    const metaEl = document.querySelector('meta[name="camus-edit"]');
    if (!metaEl) return null;
    let parsed;
    try {
      parsed = JSON.parse(metaEl.content);
    } catch {
      return null;
    }
    try {
      if (!framed && window.parent !== window && window.parent.Camus) return null;
    } catch {
      /* a foreign frame: carry on */
    }
    return parsed;
  }

  const { t, tn, i18n } = window.Camus;
  const LANG = i18n.lang;
  const DIR = i18n.dir;
  // Material icons (js/icons.js), with a class no theme styles
  const icon = (name) => window.Camus.icon(name, 'camus-ic');

  // ---- Helpers -----------------------------------------------------------------------------------
  // An element of the editor in the language of the UI (lang: LANG, as every one that lies over the page has) is
  // written in its direction too: the page keeps its own, the bar of an Arabic UI goes from right to left on an English
  // page and the other way round.
  function h(tag, attrs, ...kids) {
    const el = document.createElement(tag);
    for (const k of Object.keys(attrs || {})) {
      const v = attrs[k];
      if (v === undefined || v === null || v === false) continue;
      if (k === 'class') el.className = v;
      else if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
      else if (v === true) el.setAttribute(k, '');
      else el.setAttribute(k, String(v));
    }
    if (attrs && attrs.lang === LANG && !attrs.dir) el.setAttribute('dir', DIR);
    for (const kid of kids.flat(Infinity)) {
      if (kid === null || kid === undefined || kid === false) continue;
      el.append(kid instanceof Node ? kid : document.createTextNode(String(kid)));
    }
    return el;
  }
  // the spaces collapsed to one and the ends trimmed; a no-break space alone between two characters stays (one next to
  // another space is what a browser put there for a typed one)
  const norm = (t) =>
    String(t)
      .replace(/\s+/g, (s) => (s === '\u00a0' ? s : ' '))
      .trim();

  // Whether the page shows an element: one the theme hides here (on a phone, say) it does not.
  function isShown(node) {
    for (let el = node; el; el = el.parentElement) if (getComputedStyle(el).display === 'none') return false;
    return true;
  }

  // Draft | Saved, while the editor keeps a draft of the page: go(saved) shows the other one. A segmented button; the
  // one shown is checked.
  function versionSwitch(showingSaved, go) {
    const btn = (label, title, saved) =>
      h(
        'button',
        {
          type: 'button',
          class: 'camus-seg',
          title,
          'aria-pressed': String(saved === showingSaved),
          'data-act': saved ? 'show-saved' : 'show-draft',
          onclick: () => {
            if (saved !== showingSaved) go(saved);
          },
        },
        saved === showingSaved ? icon('check') : null,
        label,
      );
    return h(
      'div',
      { class: 'camus-switch camus-version', role: 'group', 'aria-label': t('Version') },
      btn(t('Draft'), t('Your draft of this page'), false),
      btn(t('Saved'), t('The page as it is saved (to compare)'), true),
    );
  }

  // Who changed the page, as a sentence, as the editorial UI says it (js/presence.js): by is the "by" of a conflict or
  // a heartbeat (who, and when; null where the server does not know it), deleted whether they deleted the page.
  function changedBy(by, deleted) {
    if (!by) return deleted ? t('Someone deleted this page.') : t('Someone else saved this page.');
    const at = new Date(by.at);
    const values = {
      name: by.name || by.user,
      date: isNaN(at) ? '' : at.toLocaleString(LANG, { dateStyle: 'medium', timeStyle: 'short' }),
    };
    if (by.you)
      return deleted
        ? t('You deleted this page in another window ({date}).', values)
        : t('You saved this page in another window ({date}).', values);
    return deleted ? t('{name} deleted this page ({date}).', values) : t('{name} saved this page ({date}).', values);
  }

  // ---- Toolbar of the page, messages, saving ---------------------------------------------
  function toast(msg, isError) {
    const el = h(
      'div',
      { class: 'camus-toast' + (isError ? ' error' : ''), role: isError ? 'alert' : 'status', lang: LANG },
      msg,
    );
    document.body.append(el);
    setTimeout(() => el.remove(), isError ? 9000 : 3500);
  }

  // A button is a text button, or filled: "primary" for the one that goes on, "danger" for the one that removes
  // something. extra: more content below the text. The answer closes the dialog.
  function dialog(title, text, buttons, extra) {
    const overlay = h('div', { class: 'camus-overlay', lang: LANG });
    const close = () => {
      overlay.remove();
      C.dialogs.refresh(); // the page is no longer inert
    };
    overlay.append(
      h(
        'div',
        { class: 'camus-dialog', role: 'dialog', 'aria-modal': 'true', 'aria-label': title },
        h('strong', {}, title),
        h('p', {}, text),
        extra,
        h(
          'div',
          { class: 'camus-row' },
          buttons.map((button) =>
            h(
              'button',
              {
                type: 'button',
                class: 'camus-btn' + (button.danger ? ' danger' : button.primary ? ' primary' : ''),
                onclick: () => {
                  close();
                  button.run && button.run();
                },
              },
              button.label,
            ),
          ),
        ),
      ),
    );
    document.body.append(overlay);
    const first = overlay.querySelector('button');
    if (first) first.focus();
    return close;
  }

  // The user as the admin API describes them: their settings, and what they may do (loaded once); null where the server
  // does not say.
  let mePromise = null;
  function me() {
    if (!mePromise) {
      mePromise = fetch('/_camus/api/me', { credentials: 'same-origin' })
        .then((res) => (res.ok ? res.json() : null))
        .catch(() => null);
    }
    return mePromise;
  }

  const apiPath = () => '/_camus/api/models' + info.path.split('/').map(encodeURIComponent).join('/');

  // The element definitions, column layouts and translations of this site, from the admin API (loaded once, when first
  // needed).
  let sitesPromise = null;
  function allSites() {
    if (!sitesPromise) {
      sitesPromise = fetch('/_camus/api/sites', { credentials: 'same-origin' })
        .then((r) => r.json())
        .catch(() => []);
    }
    return sitesPromise;
  }
  let sitePromise = null;
  function siteInfo() {
    if (!sitePromise) {
      sitePromise = allSites()
        .then((sites) => i18n.localizeSite(sites.find((x) => x.name === info.site)))
        .catch(() => null)
        .then((site) => site || { elements: {}, column_layouts: [] });
    }
    return sitePromise;
  }

  // The library as the admin API describes it (loaded once, when first needed); null where there is none.
  let libraryPromise = null;
  function libraryInfo() {
    if (!libraryPromise) {
      libraryPromise = fetch('/_camus/api/library', { credentials: 'same-origin' })
        .then((r) => (r.ok ? r.json() : null))
        .catch(() => null);
    }
    return libraryPromise;
  }
  // The language the files of the library are described in first: that of the first site, as in the details of a file
  // (metaLanguages in js/view-media.js).
  const libraryLanguage = () =>
    allSites().then((sites) => (Array.isArray(sites) && sites[0] && (sites[0].languages || [])[0]) || 'en');

  // The pages of the site (loaded once, when first needed): what a link or a list of references can lead to.
  let pagesPromise = null;
  // Which of the references lead into a hidden part of the site the user does not see (a Set; empty where the server
  // cannot say): the editor names them so, not as broken.
  function unseenRefs(refs) {
    if (!refs.length) return Promise.resolve(new Set());
    return post('/_camus/api/sites/' + encodeURIComponent(info.site) + '/unseen', { refs })
      .then((r) => (r.ok ? r.json() : { unseen: [] }))
      .then((answer) => new Set(answer.unseen))
      .catch(() => new Set());
  }

  function sitePages() {
    if (!pagesPromise) {
      pagesPromise = fetch('/_camus/api/sites/' + encodeURIComponent(info.site) + '/pages', {
        credentials: 'same-origin',
      })
        .then((r) => (r.ok ? r.json() : []))
        .catch(() => []);
    }
    return pagesPromise;
  }

  // The tags of the pages, files and folders of the site (loaded once, when first needed): the suggestions for tags.
  let tagsPromise = null;
  function siteTags() {
    if (!tagsPromise) {
      tagsPromise = fetch('/_camus/api/sites/' + encodeURIComponent(info.site) + '/tags', {
        credentials: 'same-origin',
      })
        .then((r) => (r.ok ? r.json() : []))
        .catch(() => []);
    }
    return tagsPromise;
  }

  // ---- Choosing by folder ----------------------------------------------------------------------------------------
  // The pickers of the page (files: inline/media.js, pages: inline/values.js) show their entries as a list or by
  // folder: a tree of the folders beside the entries of the one chosen, the way back up above them (see
  // js/filetree.js). How they show them and the folder chosen last stay in the browser, under the keys of the picker of
  // the form.
  const VIEW_KEY = 'camus.pickerView';
  const FOLDER_KEY = 'camus.pickerFolder';
  function stored(key) {
    try {
      return JSON.parse(localStorage.getItem(key));
    } catch {
      return null;
    }
  }
  function store(key, value) {
    try {
      localStorage.setItem(key, JSON.stringify(value));
    } catch {
      /* not remembered */
    }
  }

  // folderBrowser(entries, {redraw, endSearch}): entries is the element that shows the entries (tiles, a list of
  // pages), redraw() draws them again, endSearch() empties the search when a folder is chosen. Gives views (the switch
  // between the list and the folders), el (the tree and the way up beside entries) and show(items, {key, rootName,
  // searching, pathOf, order}): the entries of the folder chosen under key, with the tree drawn, or null where all are
  // to show (as a list, or what a search finds). The tree shows at first only the way to the chosen folder and what
  // lies directly in it: a click on a folder chooses it and opens it (once more: closes it again), the arrow before it
  // only opens or closes it.
  function folderBrowser(entries, { redraw, endSearch }) {
    let view = stored(VIEW_KEY) === 'folders' ? 'folders' : 'list';
    const chosen = stored(FOLDER_KEY) || {};
    const opened = new Map(); // key → the folders open in the tree
    const tree = h('nav', { class: 'camus-tree', 'aria-label': t('Folders'), hidden: true });
    const crumbs = h('div', { class: 'camus-crumbs', hidden: true });
    const el = h('div', { class: 'camus-browse' }, tree, h('div', { class: 'camus-files' }, crumbs, entries));
    const views = h(
      'div',
      { class: 'camus-switch', role: 'group', 'aria-label': t('Show as') },
      [
        ['list', 'list', t('List')],
        ['folders', 'folder', t('Folders')],
      ].map(([id, glyph, label]) =>
        h(
          'button',
          {
            type: 'button',
            class: 'camus-seg',
            'data-view': id,
            onclick: () => {
              view = id;
              store(VIEW_KEY, id);
              redraw();
            },
          },
          icon(glyph),
          label,
        ),
      ),
    );
    let shownFolder = null; // the folder whose entries show (none in the list or while searching)
    function show(items, { key, rootName, searching, pathOf, order }) {
      for (const button of views.children) button.setAttribute('aria-pressed', String(button.dataset.view === view));
      const byFolder = view === 'folders';
      el.classList.toggle('by-folder', byFolder);
      tree.hidden = crumbs.hidden = !byFolder;
      shownFolder = null;
      if (!byFolder) return null;
      const all = C.fileTree.of(items, { pathOf, order });
      let folder = chosen[key];
      if (!all.folders.some((f) => f.path === folder))
        folder = (all.folders.find((f) => f.files) || all.folders[0]).path;
      if (!searching) shownFolder = folder;
      const { wayTo } = C.fileTree;
      if (!opened.has(key)) opened.set(key, new Set(wayTo(folder)));
      const open = opened.get(key);
      const toggle = (path) => {
        if (open.has(path)) open.delete(path);
        else open.add(path);
      };
      const go = (path) => {
        if (path === folder && !searching) toggle(path);
        else for (const at of wayTo(path)) open.add(at);
        chosen[key] = path;
        store(FOLDER_KEY, chosen);
        endSearch();
        redraw();
      };
      // a folder shows where every folder it is in is open
      const shown = (entry) => !entry.parent || wayTo(entry.parent).every((at) => open.has(at));
      tree.replaceChildren();
      for (const entry of all.folders.filter(shown)) {
        const name = entry.path === '/' ? rootName : entry.name;
        const isOpen = open.has(entry.path);
        const row = h(
          'div',
          { class: 'camus-node' },
          entry.subfolders
            ? h(
                'button',
                {
                  type: 'button',
                  class: 'camus-twisty' + (isOpen ? ' open' : ''),
                  'data-toggle': entry.path,
                  'aria-expanded': String(isOpen),
                  'aria-label': isOpen ? t('Close “{name}”', { name }) : t('Open “{name}”', { name }),
                  onclick: () => {
                    toggle(entry.path);
                    redraw();
                  },
                },
                icon('caret-down'),
              )
            : h('span', { class: 'camus-twisty' }),
          h(
            'button',
            {
              type: 'button',
              class: 'camus-folder',
              'data-folder': entry.path,
              'aria-current': !searching && entry.path === folder ? 'true' : null,
              'aria-expanded': entry.subfolders ? String(isOpen) : null,
              onclick: () => go(entry.path),
            },
            icon('folder'),
            h('span', {}, name),
            h('small', {}, String(entry.total)),
          ),
        );
        row.style.paddingInlineStart = entry.depth * 16 + 'px';
        tree.append(row);
      }
      crumbs.replaceChildren();
      if (searching) crumbs.append(t('Found in every folder'));
      else {
        const parts = folder === '/' ? [] : folder.slice(1).split('/');
        const steps = [['/', rootName], ...parts.map((part, i) => ['/' + parts.slice(0, i + 1).join('/'), part])];
        steps.forEach(([path, name], i) => {
          if (i) crumbs.append(' / ');
          crumbs.append(
            i === steps.length - 1
              ? h('strong', {}, name)
              : h('button', { type: 'button', 'data-folder': path, onclick: () => go(path) }, name),
          );
        });
      }
      return searching ? null : all.filesIn(folder);
    }
    return { el, views, show, folder: () => shownFolder };
  }

  // The placeholders of empty fields come from the theme's templates, in the theme's language: translated with the
  // theme's translations. Those the core writes for the fields of a type without a view of its own are the label of
  // the field with " …" after it (see render.Env.Fields): without a translation of their own, the label is translated.
  async function translatePlaceholders() {
    const site = await siteInfo();
    const translate = (text) => {
      const own = i18n.themeText(site.translations, text);
      if (own !== text || !text.endsWith(' …')) return own;
      return i18n.themeText(site.translations, text.slice(0, -2)) + ' …';
    };
    for (const el of document.querySelectorAll('[data-camus-placeholder]')) {
      el.setAttribute('data-camus-placeholder', translate(el.getAttribute('data-camus-placeholder')));
    }
  }

  const post = (url, body) =>
    fetch(url, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });

  // Goes to the editorial UI (url): from the frame of the device view in the window around it, which the UI fills.
  function toUI(url) {
    (framed ? window.top : window).location.href = url;
  }

  // The address of this page showing the draft, or (saved) the saved page beside it, to compare.
  function viewUrl(saved) {
    const u = new URL(location.href);
    if (saved) u.searchParams.set('camus-draft', 'off');
    else u.searchParams.delete('camus-draft');
    return u.pathname + u.search + u.hash;
  }

  C.inline = {
    LANG,
    apiPath,
    changedBy,
    dialog,
    folderBrowser,
    framed,
    h,
    i18n,
    icon,
    info,
    isShown,
    libraryInfo,
    libraryLanguage,
    me,
    norm,
    post,
    siteInfo,
    sitePages,
    siteTags,
    t,
    tn,
    toUI,
    toast,
    translatePlaceholders,
    unseenRefs,
    versionSwitch,
    viewUrl,
  };
})();
