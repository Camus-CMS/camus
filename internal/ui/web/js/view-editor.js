// Page editor: form or YAML mode, preview, saving with a conflict check.
//
// Every change goes into the user's draft of the page (see package draft on the server), the same one that editing in
// the page uses: a moment after the last keystroke, and at once when the focus leaves a field. The preview shows the
// draft. Only "Save" makes it the page, "Discard" throws it away, and leaving the editor with a draft asks which of the
// two it is to be (unless the user always keeps drafts). The settings of a site are the exception: they are saved at
// once through an endpoint of their own, which checks the roles per part, and their preview is the home page with the
// saved settings.
(function () {
  'use strict';
  const C = window.Camus;
  const {
    access,
    api,
    baseName,
    clear,
    deleteFlow,
    dirName,
    elements,
    encPath,
    fmtDate,
    form,
    guard,
    h,
    icon,
    leaveDraft,
    navigation,
    openURL,
    put,
    relocate,
    schemaEditor,
    siteByName,
    siteSettings,
    state,
    t,
    tn,
    ui,
    changeNote,
  } = C;
  C.views = C.views || {};

  const clone = (v) => JSON.parse(JSON.stringify(v));

  const DRAFT_DELAY = 500; // ms after the last change before it goes into the draft

  // The page to edit: the user's draft of it if there is one (the settings of a site have none). A site without
  // _site.yaml uses the defaults; its settings open as an empty file, which saving creates. When the page cannot be
  // loaded, root says so and the answer is null.
  async function loadDoc(root, path) {
    const owner = (state.sites || []).find((s) => siteSettings.isConfig(path, s));
    try {
      return await api.model(path, owner ? null : { draft: 1 });
    } catch (e) {
      if (owner && e.status === 404) {
        const data = { type: 'site', title: owner.name, fields: {} };
        return { path, site: owner.name, version: '', type: 'site', title: owner.name, url: '', yaml: '', data };
      }
      root.append(
        h(
          'div',
          { class: 'empty' },
          h('p', {}, e.status === 404 ? t('This page does not exist (any more).') : e.message),
          h('p', {}, h('a', { href: '#/content' }, t('Back to the content'))),
        ),
      );
      return null;
    }
  }

  // Whether the preview of the editor of doc shows the page itself: one with an address, or the not-found page, which
  // shows at any address the site does not have; not the home page that shows the navigation or the settings of a site.
  const showsItself = (doc, isNotFound) => !!doc.url || isNotFound;

  // The state of the editor for the page doc.
  function stateOf(doc) {
    return {
      mode: doc.data ? 'form' : 'yaml',
      data: doc.data ? clone(doc.data) : null,
      yaml: doc.yaml,
      serverYAML: doc.yaml, // what the server holds for this editor: the draft, or the page
      // the page as the changes of this editor began from (for a draft, as the draft began): what somebody who saved
      // since changed is compared from
      base: doc.draft ? doc.origin || '' : doc.yaml,
      savedComments: !!doc.has_comments, // the server's lexer decides (a Markdown heading in a text is no comment)
      version: doc.version, // of the draft, or of the page
      draft: !!doc.draft, // the user keeps a draft of the page
      stale: !!doc.stale, // the page was saved since the draft began
      dirty: false, // changes that are not in the draft yet (for the settings of a site: not saved yet)
      failed: false, // the last changes could not go into the draft
      preview: localStorage.getItem('camus.preview') !== 'off',
    };
  }

  // How many changes of the draft can be undone and done again.
  const stepsOf = (doc) => ({ undo: doc.undo || 0, redo: doc.redo || 0 });

  // The way back to the folder of the page: the site, then the folders by the titles of their pages, as the content
  // list names them (modelDoc.Folders; a page that came without them by the names of its folders).
  function folderTrail(site, doc, dirOfPath) {
    const folders =
      doc.folders ||
      dirOfPath
        .split('/')
        .filter(Boolean)
        .map((_, i, all) => ({ path: '/' + all.slice(0, i + 1).join('/') }));
    return [
      C.siteLabel(site) || doc.site,
      ...folders.map((folder) => C.folderLabel(site, folder.path, folder.title)),
    ].join(' › ');
  }

  // The button that undoes a change of the draft (back), or does one again, with its keys in its title.
  const MAC = /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);
  function stepButton(back, onclick) {
    const label = back ? t('Undo a step') : t('Redo a step');
    const keys = MAC ? (back ? '⌘Z' : '⇧⌘Z') : back ? 'Ctrl+Z' : 'Ctrl+Y';
    return h(
      'button',
      { type: 'button', class: 'btn', title: label + ' (' + keys + ')', 'aria-label': label, onclick },
      icon(back ? 'undo' : 'redo'),
    );
  }

  // A note above the banners where the page can be read, not saved: it lies outside the workspace the user works in, or
  // in a folder whose people keep them out.
  function noteOutside(banners, path) {
    const note = changeNote(path);
    if (note) banners.before(note);
  }

  // The check of accessibility (accessibility.js) in the editor: the button counts what the check finds in the content
  // of the draft, a moment after the last change (later), and opens the list. flush puts the changes into the draft
  // first; a finding in the content leads to its field (onPick). Not for the settings of a site (useDraft false), the
  // navigation and a page without an address.
  function accessibilityCheck(doc, { useDraft, flush, onPick }) {
    const shown = useDraft && doc.type !== 'navigation' && !!doc.url;
    const count = h('span', { class: 'a11y-count', hidden: true });
    const button = h(
      'button',
      {
        type: 'button',
        class: 'btn',
        'data-act': 'accessibility',
        hidden: !shown,
        title: t('What keeps people with disabilities from using the page'),
        onclick: () => open(),
      },
      icon('accessibility'),
      t('Accessibility'),
      count,
    );
    // the findings of the draft as the server has it, shown on the button; null where the check could not run (the
    // button stays without a number). One check at a time: a click and every pause in the typing join it.
    const checks = C.accessibility.runner(async () => {
      const report = await api.accessibility(doc.path).catch(() => null);
      if (button.isConnected) C.accessibility.show(report, button, count);
      return report;
    });
    let timer = null;
    // the draft changed on the server (every save goes through reloadPreview): the check after the next pause sees it
    const later = () => {
      clearTimeout(timer);
      checks.changed();
      if (shown) timer = setTimeout(now, 1500);
    };
    function now() {
      clearTimeout(timer);
      if (!shown || !button.isConnected) return Promise.resolve(null); // the editor has gone
      return checks.now();
    }
    // The list, once, however often the button is clicked while it is on its way (slow storage takes seconds).
    async function open() {
      if (C.accessibility.isBusy(button)) return;
      const report = await C.accessibility.busy(button, 'btn-spinner', async () => {
        await flush();
        return now();
      });
      if (!button.isConnected) return; // the user went on to another view meanwhile
      if (!report) {
        ui.toast(t('The check of accessibility could not run.'), 'error');
        return;
      }
      const dlg = ui.modal({
        title: t('Accessibility'),
        wide: true,
        content: [
          h('p', { class: 'muted' }, C.accessibility.intro(report)),
          report.checked
            ? C.accessibility.list(report.findings, {
                onPick: (finding) => {
                  dlg.close();
                  onPick(finding);
                },
              })
            : null,
        ],
        actions: [{ label: t('Close'), onClick: (close) => close() }],
      });
    }
    return { button, later, now };
  }

  // Calls then() whenever the window grows or shrinks across the width of a media query, as long as element is in the
  // page.
  function onAcross(query, element, then) {
    if (!window.matchMedia) return;
    const list = window.matchMedia(query);
    const across = () => {
      if (!element.isConnected) list.removeEventListener('change', across);
      else then();
    };
    list.addEventListener('change', across);
  }

  // The width the preview draws the page at. A theme lays out a page by its width, and beside the form the preview is
  // mostly as narrow as a phone: as wide as the preview (fit), or as wide as a phone, a tablet or a desktop shows it,
  // made smaller where the preview is narrower (app.css, --device-scale); remembered in the browser.
  const DEVICES = { phone: 390, tablet: 768, desktop: 1280 };
  const DEVICE_KEY = 'camus.preview-width';
  const DEVICE_ICONS = { fit: 'fit-width', phone: 'smartphone', tablet: 'tablet', desktop: 'desktop' };

  // previewSizes(stage, moved): the buttons that choose the width (el), and size(), which fits the stage of the preview
  // to the width and its room; it fits itself when the room changes (the handle beside the preview, the window).
  // bar(el) is the bar above the stage: where it takes two lines, the page is lower by the second (app.css,
  // --preview-bar-h). moved() is told once the page is laid out at another width; stop() ends the watching.
  function previewSizes(stage, moved) {
    const stored = localStorage.getItem(DEVICE_KEY);
    let device = DEVICES[stored] ? stored : 'fit';
    const names = { fit: t('Fit'), phone: t('Phone'), tablet: t('Tablet'), desktop: t('Desktop') };
    const buttons = Object.keys(DEVICE_ICONS).map((name) =>
      h(
        'button',
        {
          type: 'button',
          class: 'segment',
          'data-device': name,
          'aria-label': names[name],
          title: DEVICES[name]
            ? t('{device}, {n} pixels wide', { device: names[name], n: DEVICES[name] })
            : t('As wide as the preview'),
          onclick: () => {
            device = name;
            localStorage.setItem(DEVICE_KEY, name);
            size();
            requestAnimationFrame(moved);
          },
        },
        icon(DEVICE_ICONS[name]),
      ),
    );
    let shownBar = null;
    function size() {
      const pane = stage.parentElement;
      if (pane && shownBar && shownBar.isConnected && shownBar.offsetHeight)
        pane.style.setProperty('--preview-bar-h', shownBar.offsetHeight + 'px');
      for (const button of buttons) button.setAttribute('aria-pressed', String(button.dataset.device === device));
      const width = DEVICES[device];
      if (!width) {
        delete stage.dataset.device;
        stage.style.removeProperty('--device-width');
        stage.style.removeProperty('--device-scale');
        return;
      }
      const room = stage.clientWidth; // none before it is laid out
      const scale = room > 0 ? Math.min(1, Math.floor((room / width) * 1e4) / 1e4) : 1;
      stage.dataset.device = device;
      stage.style.setProperty('--device-width', width + 'px');
      stage.style.setProperty('--device-scale', String(scale));
    }
    const sizes = window.ResizeObserver ? new ResizeObserver(() => size()) : null;
    if (sizes) sizes.observe(stage);
    size();
    return {
      el: h(
        'div',
        { class: 'segmented preview-devices', role: 'group', 'aria-label': t('Width of the preview') },
        buttons,
      ),
      size,
      bar(el) {
        if (sizes && shownBar) sizes.unobserve(shownBar);
        shownBar = el;
        if (sizes) sizes.observe(el);
        size();
      },
      stop: () => sizes && sizes.disconnect(),
    };
  }

  async function editView(root, params) {
    const path = params.path;
    // the settings of a site are saved directly; every other page goes through the user's draft
    const useDraft = !(C.state.sites || []).some((s) => siteSettings.isConfig(path, s));
    const doc = await loadDoc(root, path);
    if (!doc) return;
    const site = siteByName(doc.site) || {};
    const dirOfPath = dirName(path).slice((site.root || '').length) || '';
    const state = stateOf(doc);
    // what the help assistant learns of where the editor is (see ai.js), and whether the editor holds changes of the
    // user that a change of the assistant would not show over
    C.state.editing = {
      path,
      site: doc.site,
      get type() {
        return (state.data && state.data.type) || '';
      },
      get changed() {
        return Boolean(state.dirty || held);
      },
    };

    const status = h('span', { class: 'chip' });
    // whether the page is live as saved, and the button that takes it (or all the user's changes) live (see
    // publish-page.js); what is not saved yet is saved first
    const pageLive = C.publishPage.liveState(path);
    const publishBtn = C.publishPage.button({
      path,
      site: doc.site,
      title: () => doc.title || baseName(path),
      prepare: async () => {
        if (state.dirty || state.draft || timer) await save(false);
        return !state.dirty && !state.draft;
      },
      done: () => {
        pageLive.update();
        if (C.updateBadge) C.updateBadge();
      },
    });
    // who else has the page open or keeps a draft of it (see presence.js)
    const presenceLine = h('p', { class: 'presence', role: 'status', hidden: true });
    const banners = h('div', { class: 'banners' });
    // that somebody saved the page over changes of this user, until they say they have seen it (see presence.js)
    const noticeBox = h('div', { class: 'notices', hidden: true });
    const body = h('div', { class: 'editor-body' });
    const tabs = h('div', { class: 'tabs', role: 'tablist' });
    const previewPane = h('section', { class: 'preview-pane', 'aria-label': t('Preview') });
    const saveBtn = h('button', { type: 'button', class: 'btn primary', onclick: () => save(false) }, t('Save'));
    const discardBtn = h(
      'button',
      {
        type: 'button',
        class: 'btn',
        hidden: true,
        title: t('Throw the draft away and go back to the saved page'),
        onclick: () => discard(),
      },
      t('Discard'),
    );
    // The changes of the draft step by step: undone, and done again (the server keeps them, see draft/steps.go).
    const steps = stepsOf(doc);
    const undoBtn = stepButton(true, () => step(true));
    const redoBtn = stepButton(false, () => step(false));
    let stepping = false; // an undo or a redo is on its way
    const previewNote = h('span', {});
    // the button that shows the preview beside the form, or no more; where it does not fit there, it is a tab instead
    // (see choosePreview)
    const previewBtn = h(
      'button',
      {
        type: 'button',
        class: 'btn toggle preview-toggle',
        onclick: () => {
          state.preview = !state.preview;
          localStorage.setItem('camus.preview', state.preview ? 'on' : 'off');
          layout();
        },
      },
      icon('visibility'),
      t('Preview'),
    );
    // Editing happens in the page itself: the button opens it in its real view (normal address).
    const openBtn = h(
      'a',
      {
        class: 'btn',
        target: '_blank',
        rel: 'noopener',
        hidden: !doc.url,
        href: openURL(doc.site, doc.url || '/'),
        title: t('Open the page in its real view and edit it right there'),
      },
      icon('open-in-new'),
      t('Edit in the page'),
    );
    const a11y = accessibilityCheck(doc, {
      useDraft,
      flush: () => (state.dirty || timer ? writeDraft() : null),
      onPick: (finding) => showFinding(finding),
    });
    // Leads to where a finding lies in the form: the title, a field of the page or of a content element
    // ("fields.body", "fields.elements.2.image", into columns "fields.elements.3.columns.0.elements.1.text"), else the
    // card of the element it lies in.
    async function showFinding(finding) {
      if (state.mode !== 'form') await setMode('form');
      const place = state.mode === 'form' ? C.formPreview.placeOf(body, finding.field || finding.element) : null;
      if (place) showPlace(place);
    }
    // Shows a place of the form: its tab chosen, its folds open, in the middle of the form and marked for a moment,
    // and its input focused.
    function showPlace(place) {
      C.revealField(place);
      if (place.scrollIntoView) place.scrollIntoView({ block: 'center', behavior: 'smooth' });
      // one mark at a time; on the same place it starts anew
      for (const marked of body.querySelectorAll('.place-flash')) marked.classList.remove('place-flash');
      void place.offsetWidth;
      place.classList.add('place-flash');
      setTimeout(() => place.classList.remove('place-flash'), 2000);
      const input = place.matches('input, textarea, select')
        ? place
        : place.querySelector('input:not([type=hidden]), textarea, select, [contenteditable="true"]');
      if (input) input.focus({ preventScroll: true });
    }
    const main = h('div', { class: 'editor-main' });
    // The border between the form and the preview: dragging the handle (or its arrow keys, Shift for bigger steps)
    // gives the one more room than the other, remembered in the browser; a double click returns to the default, in
    // which the preview gets the larger part.
    const SPLIT = { default: 40, min: 20, max: 75 };
    const clampSplit = (v) => Math.min(SPLIT.max, Math.max(SPLIT.min, v));
    let split = clampSplit(parseFloat(localStorage.getItem('camus.split')) || SPLIT.default);
    const handle = h('div', {
      class: 'split-handle',
      role: 'separator',
      tabindex: '0',
      'aria-orientation': 'vertical',
      'aria-controls': 'editor-pane',
      'aria-label': t('Width of the form'),
      'aria-valuemin': String(SPLIT.min),
      'aria-valuemax': String(SPLIT.max),
      title: t('Drag to share the width between the form and the preview'),
    });
    function setSplit(v, keep) {
      split = clampSplit(v);
      main.style.setProperty('--split', split + '%');
      handle.setAttribute('aria-valuenow', String(Math.round(split)));
      if (keep) localStorage.setItem('camus.split', String(Math.round(split)));
    }
    handle.addEventListener('pointerdown', (e) => {
      if (e.button !== 0) return;
      e.preventDefault();
      if (handle.setPointerCapture) handle.setPointerCapture(e.pointerId);
      main.classList.add('resizing'); // the preview must not swallow the pointer while it moves over it
      const box = main.getBoundingClientRect();
      // the form is at the start of the line: at the right where it goes from right to left
      const fromStart = (ev) => (C.i18n.dir === 'rtl' ? box.right - ev.clientX : ev.clientX - box.left);
      const move = (ev) => setSplit(((fromStart(ev) - handle.offsetWidth / 2) / box.width) * 100);
      const end = () => {
        handle.removeEventListener('pointermove', move);
        handle.removeEventListener('pointerup', end);
        handle.removeEventListener('pointercancel', end);
        main.classList.remove('resizing');
        setSplit(split, true);
      };
      handle.addEventListener('pointermove', move);
      handle.addEventListener('pointerup', end);
      handle.addEventListener('pointercancel', end);
    });
    handle.addEventListener('keydown', (e) => {
      const step = e.shiftKey ? 10 : 2;
      const to = {
        [C.i18n.backward]: split - step,
        [C.i18n.forward]: split + step,
        Home: SPLIT.min,
        End: SPLIT.max,
      }[e.key];
      if (to === undefined) return;
      e.preventDefault();
      setSplit(to, true);
    });
    handle.addEventListener('dblclick', () => setSplit(SPLIT.default, true));
    setSplit(split);
    const titleEl = h(
      'h1',
      {},
      doc.type === 'site' && siteSettings.isConfig(path, site)
        ? t('Settings of the site “{name}”', { name: doc.site })
        : doc.title || baseName(path),
    );

    function markDirty(v) {
      state.dirty = v !== false;
      if (!state.dirty) state.failed = false;
      if (useDraft && state.dirty) schedule();
      showState();
    }

    // The state in the head (and in the preview's bar): saved, a draft, or changes that did not reach the draft.
    function showState() {
      if (!useDraft) {
        status.className = 'chip ' + (state.dirty ? 'modified' : 'ok');
        status.textContent = state.dirty ? t('Unsaved changes') : t('Saved');
        return;
      }
      const drafted = state.draft || state.dirty;
      status.className = 'chip ' + (state.failed ? 'deleted' : drafted ? 'modified' : 'ok');
      status.textContent = state.failed
        ? t('Not in the draft yet')
        : !drafted
          ? t('Saved')
          : state.stale
            ? t('Draft – the page was saved since it began')
            : t('Draft, not saved yet');
      saveBtn.disabled = !drafted;
      discardBtn.hidden = !drafted;
      // what is not in the draft yet is a step to undo once it is; a change made after an undo ends what can be redone
      undoBtn.disabled = stepping || held || (!steps.undo && !state.dirty);
      redoBtn.disabled = stepping || held || !steps.redo || state.dirty;
      previewNote.textContent = isNavigation
        ? drafted
          ? t('The home page with your draft of the navigation')
          : t('The home page with the saved navigation')
        : drafted
          ? t('Preview of your draft')
          : t('Preview of the saved state');
    }

    const problemList = (e) =>
      (e.data.problems || []).length
        ? h(
            'ul',
            { class: 'problems' },
            e.data.problems.map((p) => h('li', {}, p)),
          )
        : null;

    function banner(kind, ...content) {
      const b = h('div', { class: ['banner', kind], role: kind === 'error' ? 'alert' : 'status' }, content);
      banners.append(b);
      return b;
    }

    // The preview in the UI is a plain preview (without the editing bar, independent of the mode of the real view) of
    // the user's drafts: this page's, and the others' it shows (the navigation, the teasers of other pages). The
    // navigation and the settings of a site have no address of their own but show on every page: their preview is the
    // home page. The not-found page shows at an address the site does not have, and its own is never one.
    const isNavigation = doc.type === 'navigation';
    const isSiteConfig = () => !!state.data && state.data.type === 'site' && siteSettings.isConfig(path, site);
    const isNotFound = path === site.root + '/_404.yaml';
    const previewPath = doc.url || (isNavigation || isSiteConfig() ? '/' : isNotFound ? '/_404' : '');
    // The preview of a page that shows itself carries the marks of its fields and content elements: the preview follows
    // the form by them, and a click in it leads to the form (see formpreview.js). The page in a new tab needs none.
    const previewIsPage = showsItself(doc, isNotFound);
    const previewSrc = (marks) =>
      api.previewURL(
        doc.site,
        previewPath,
        'camus-view=plain' + (useDraft ? '&camus-draft=on' : '') + (marks && previewIsPage ? '&camus-marks=on' : ''),
      );
    // Whether the preview follows the form as it scrolls: where both stand side by side, each scrolling on its own
    // (app.css), and the form shows the fields; remembered in the browser.
    const followBox = h('input', {
      type: 'checkbox',
      checked: localStorage.getItem('camus.preview-follow') !== 'off',
      onchange: () => {
        localStorage.setItem('camus.preview-follow', followBox.checked ? 'on' : 'off');
        if (linked) linked.follow();
      },
    });
    const followLabel = h(
      'label',
      { class: 'check preview-follow', title: t('A click in the preview shows its place in the form') },
      followBox,
      ' ',
      t('Scroll with the form'),
    );
    let linked = null; // the form and the preview joined, once both are there (see formpreview.js)

    // The preview loads again after every change. The new page loads behind the one shown and takes its place once it
    // is there, at the same scroll position: the preview neither flashes nor jumps to the top while somebody types.
    const stage = h('div', { class: 'preview-stage' });
    let frame = previewFrame();
    let loading = null;
    stage.append(frame);
    // the page is laid out anew at another width: the places that the form and the preview share moved
    const widths = previewSizes(stage, () => linked && linked.follow());
    function previewFrame() {
      const made = h('iframe', { class: 'preview-frame', title: t('Preview of the page') });
      made.addEventListener('load', () => {
        if (linked) linked.wire(made);
        if (comments) comments.preview(made); // the words of the comments are marked in the page too
      });
      return made;
    }
    function reloadPreview() {
      a11y.later(); // what the check finds changes with the page
      if (!previewPath || !frame.isConnected) return; // a hidden preview loads when it is shown again
      if (loading) loading.remove();
      const next = (loading = previewFrame());
      next.classList.add('loading');
      const show = () => {
        if (loading !== next) return;
        loading = null;
        clearTimeout(slow);
        let scrollTop = 0;
        try {
          scrollTop = frame.contentWindow.scrollY || 0;
        } catch {
          /* not loaded */
        }
        try {
          next.contentWindow.scrollTo({ top: scrollTop, behavior: 'instant' });
        } catch {
          /* not loaded */
        }
        next.classList.remove('loading');
        frame.remove();
        frame = next;
        if (linked) linked.follow(); // the form may have grown or shrunk with the change
      };
      const slow = setTimeout(show, 8000); // a page that never says it has loaded is shown anyway
      next.addEventListener('load', show, { once: true });
      next.src = previewSrc(true);
      stage.append(next);
    }

    // Where the window is too narrow for the preview beside the form (app.css), the preview is a tab of its own beside
    // the form and the YAML, instead of standing below a form that may be long. onPreview: that tab is chosen.
    const NARROW = '(max-width: 999px)';
    const tabbed = () => !!(window.matchMedia && window.matchMedia(NARROW).matches);
    let onPreview = false;
    // What was changed goes into the draft first, so that the preview shows it.
    function choosePreview(on) {
      if (on && useDraft && (state.dirty || timer) && !held && !closed) writeDraft();
      onPreview = on;
      renderTabs();
      layout();
    }
    // a window that grows or shrinks across the border shows the form again, beside the preview or without it
    onAcross(NARROW, main, () => choosePreview(false));

    function layout() {
      // a hidden preview is taken out of the page, so that it does not load again after every change
      const shown = onPreview || (state.preview && !tabbed());
      main.classList.toggle('with-preview', shown);
      main.classList.toggle('on-preview', onPreview);
      handle.hidden = !shown;
      previewBtn.setAttribute('aria-pressed', String(state.preview));
      clear(previewPane);
      if (!shown) return;
      if (previewPath) {
        if (!frame.getAttribute('src')) frame.src = previewSrc(true);
        if (!useDraft) previewNote.textContent = t('The home page with the saved settings');
        const bar = h(
          'div',
          { class: 'preview-bar muted' },
          previewNote,
          ' · ',
          h(
            'a',
            { href: previewSrc(false), target: '_blank', rel: 'noopener' },
            t('in a new tab'),
            icon('open-in-new'),
          ),
          previewIsPage ? followLabel : null,
          widths.el,
        );
        previewPane.append(bar, stage);
        widths.bar(bar);
      } else {
        previewPane.append(
          h(
            'div',
            { class: 'empty' },
            h('p', {}, t('This page is not public.')),
            h(
              'p',
              { class: 'muted' },
              t('Files in folders starting with “_” or “.” are never served and have no preview.'),
            ),
          ),
        );
      }
    }

    // ---- Form --------------------------------------------------------------------------------
    function renderForm() {
      if (isSiteConfig()) {
        renderSiteConfigForm();
        return;
      }
      const page = state.data;
      const spec = formModel(page);
      const brokenNavigation =
        page.type === 'navigation' && !spec.navigation
          ? h(
              'div',
              { class: 'banner warn' },
              t(
                'The menu editor cannot show this navigation: not every entry is made of a label, a link and perhaps a submenu. Edit it with the fields below or as YAML.',
              ),
            )
          : null;
      put(
        clear(body),
        spec.translation.outdated,
        brokenNavigation,
        h(
          'div',
          { class: 'grid-2' },
          h(
            'div',
            // a comment can be on the title (see comments.js)
            { class: 'stack title-field' },
            h('label', { class: 'stack' }, t('Title'), titleInput(page)),
            spec.translation.title,
          ),
          typeField(page, spec),
        ),
        metaSection(spec),
        accessSection(spec),
        channelsSection(spec, page),
        spec.navigation ? navigationSection(spec) : spec.schema ? schemaSection(spec) : contentSection(spec),
        elementsSection(spec),
        otherKeysSection(page, spec.ctx),
      );
    }

    // that saving the settings in the form loses the comments of the file (a page saved from the form keeps them: the
    // server writes only what changed)
    function commentsBanner(text) {
      return state.savedComments ? h('div', { class: 'banner warn' }, text) : null;
    }

    // theme, extensions and settings of the site: an editor of their own (site-settings.js)
    function renderSiteConfigForm() {
      const d = state.data;
      if (!d.fields || typeof d.fields !== 'object' || Array.isArray(d.fields)) d.fields = {};
      put(
        clear(body),
        commentsBanner(t('This file contains comments. Saving in the form loses them; in YAML mode they are kept.')),
        siteSettings.editor(d.fields, {
          site: doc.site,
          siteInfo: site,
          me: C.state.me || {},
          onChange: () => markDirty(),
        }),
      );
    }

    // What the form of a translation shows of its original (doc.translation, see translations_api.go): per section the
    // fields it shares with it (shown with the value of the original, without an input) and the texts of the original
    // (folded beneath the inputs), and the title of the original. Empty for an original.
    function translationContext() {
      const original = doc.translation && doc.translation.original;
      const none = { fields: {}, meta: {}, title: null, outdated: null };
      if (!original) return none;
      const data = original.data && typeof original.data === 'object' ? original.data : {};
      // what the original said when the translation last followed it, while it does not follow it any more
      const outdated = original.outdated && state.data.meta?.translation_base !== original.base;
      const before = outdated && original.before && typeof original.before === 'object' ? original.before : null;
      const lang = original.lang.toUpperCase();
      const link = original.path ? '#/edit' + original.path : '';
      const object = (value) => (value && typeof value === 'object' && !Array.isArray(value) ? value : {});
      // lists: the lists of entries the translation has texts of, entry by entry (see js/entries.js)
      const section = (key, names, lists) => {
        const values = object(data[key]);
        return {
          shared: { names: new Set(names), values, lang, link, lists: object(lists) },
          original: { values, lang, before: before && object(before[key]) },
        };
      };
      const title = typeof data.title === 'string' ? data.title : '';
      const titleThen = before && typeof before.title === 'string' ? before.title : title;
      return {
        fields: section('fields', original.shared.fields, original.shared.lists),
        meta: section('meta', original.shared.meta),
        title: title || titleThen ? C.originalNote(title, lang, titleThen) : null,
        outdated: outdated ? outdatedBanner(original, !!before) : null,
      };
    }

    // The original's texts changed since the translation last followed them: where the changes are shown, and a button
    // that makes the translation follow the texts as they are now (with the next save).
    function outdatedBanner(original, shown) {
      const follow = () => {
        state.data.meta = state.data.meta || {};
        state.data.meta.translation_base = original.base;
        markDirty();
        renderForm();
      };
      return h(
        'div',
        { class: 'banner warn', role: 'status', 'data-outdated': '' },
        h('p', {}, t('The original has changed since this translation last followed it.')),
        h(
          'p',
          { class: 'small' },
          shown
            ? t('The changes are shown beneath the fields.')
            : t('Which texts changed cannot be shown: the original was never published as it was then.'),
        ),
        h(
          'div',
          { class: 'row' },
          C.ai.can(site, 'translate')
            ? h(
                'button',
                {
                  type: 'button',
                  class: 'btn small',
                  'data-pretranslate': 'changed',
                  onclick: () => pretranslate('changed'),
                },
                icon('ai'),
                t('Pre-translate the changed texts'),
              )
            : null,
          h('button', { type: 'button', class: 'btn small', onclick: follow }, t('Mark as up to date')),
        ),
      );
    }

    // The AI service translates the texts of the original into the user's draft of this translation: all of them, or
    // those that changed since the translation last followed it (only "changed"). The editor then shows the draft,
    // which the user checks and saves.
    async function pretranslate(only) {
      if (
        only === 'all' &&
        !(await ui.confirmDialog({
          title: t('Pre-translate all texts?'),
          message: t(
            'The AI service translates every text of the original anew, into your draft: the texts of this translation are replaced. You check the draft and save it.',
          ),
          confirmLabel: t('Pre-translate'),
        }))
      )
        return;
      if (!(await writeDraft())) return;
      let unknown = false;
      const out = await C.ai.run(t('Pre-translating'), async (signal) => {
        try {
          return await api.pretranslate({ path, only: only === 'changed' ? 'changed' : 'all' }, signal);
        } catch (e) {
          if (!(e instanceof api.ApiError) || e.data.code !== 'base_unknown') throw e;
          unknown = true;
          return null;
        }
      });
      if (unknown) {
        const all = await ui.confirmDialog({
          title: t('Pre-translate all texts?'),
          message: t(
            'Which texts of the original changed is not known: it was never published as this translation followed it. The AI service can translate all of its texts anew, into your draft.',
          ),
          confirmLabel: t('Pre-translate all texts'),
        });
        if (all) await pretranslate('all-confirmed');
        return;
      }
      if (!out) return;
      closed = true; // the editor is drawn anew with the draft
      await C.refresh();
      const missing = out.untranslated || [];
      if (!missing.length) {
        ui.toast(
          out.translated
            ? tn(
                out.translated,
                'One text pre-translated into your draft. Check it and save it.',
                '{n} texts pre-translated into your draft. Check them and save them.',
              )
            : t('There was nothing to translate.'),
          'success',
        );
        return;
      }
      ui.modal({
        title: t('Not every text was translated'),
        content: [
          h(
            'p',
            {},
            t('These texts stay as the original has them: the AI service gave no translation that keeps their links.'),
          ),
          h(
            'ul',
            { class: 'problems' },
            missing.map((m) => h('li', {}, h('code', {}, m.field), ' – ', api.message(m.reason))),
          ),
        ],
        actions: [{ label: t('OK'), kind: 'primary', onClick: (close) => close(null) }],
      });
    }

    // The languages of the site with the version of the page in each: the one edited here, links to the others, and
    // those it has none in; for a translation also its original. Nothing on a site with one language.
    function languagesLine() {
      const tr = doc.translation;
      const langs = site.languages || [];
      if (!tr || langs.length < 2) return null;
      const original = tr.original;
      const title = original && original.data && typeof original.data.title === 'string' ? original.data.title : '';
      return h(
        'p',
        { class: 'editor-langs' },
        langs.map((lang) => {
          const label = lang.toUpperCase();
          if (lang === tr.lang) return h('span', { class: 'chip lang current', 'aria-current': 'true' }, label);
          if (tr.versions[lang]) {
            return h('a', { class: 'chip lang', href: '#/edit' + tr.versions[lang], hreflang: lang }, label);
          }
          if (doc.path.endsWith('/_site.yaml')) return null;
          return h(
            'button',
            {
              type: 'button',
              class: 'chip lang missing',
              'data-translate': lang,
              title: t('Translate into {lang} …', { lang: label }),
              onclick: async () => {
                const made = await C.translate.open(site, path, lang);
                if (made) location.hash = '#/edit' + made;
              },
            },
            '+ ' + label,
          );
        }),
        original
          ? h(
              'span',
              { class: 'muted small' },
              t('Translation of'),
              ' ',
              original.path
                ? h('a', { href: '#/edit' + original.path }, title || baseName(original.path))
                : h('code', {}, original.lang),
            )
          : null,
        original && original.path && C.ai.can(site, 'translate')
          ? h(
              'button',
              {
                type: 'button',
                class: 'btn small',
                'data-pretranslate': 'all',
                title: t('The AI service translates the texts of the original into your draft'),
                onclick: () => pretranslate('all'),
              },
              icon('ai'),
              t('Pre-translate'),
            )
          : null,
      );
    }

    // What the sections of the form are drawn from: the page, its sections, and what its type says about them.
    function formModel(page) {
      // Missing sections (meta/fields) only become real fields once something is in them. The state lives next to the
      // data, never inside it.
      const isObj = (v) => v && typeof v === 'object' && !Array.isArray(v);
      const attached = { meta: isObj(page.meta), fields: isObj(page.fields) };
      const sections = { meta: attached.meta ? page.meta : {}, fields: attached.fields ? page.fields : {} };
      const attach = () => {
        for (const key of ['meta', 'fields']) {
          if (!attached[key] && Object.keys(sections[key]).length) {
            page[key] = sections[key];
            attached[key] = true;
          }
        }
      };
      const ctx = {
        site: doc.site,
        siteInfo: site,
        // the file of the page and its metadata: an area it inherits writes what it takes in "inherit"
        pagePath: path,
        pageMeta: sections.meta,
        // the type of the page: a pattern offers no patterns among its elements (see elements.js)
        pageType: page.type,
        onChange: () => {
          attach();
          markDirty();
        },
        // the AI service writes and revises the texts of the fields (see ai.js)
        ai: C.ai.can(site, 'write') ? { path, page: () => C.ai.pageText(page) } : null,
      };
      // The navigation (type "navigation", usually _navigation.yaml) is no page type of the theme: its menu has an
      // editor of its own, and the shared metadata (a date) means nothing for it. A navigation the editor cannot show
      // stays with the general fields.
      const isNavigation = page.type === 'navigation' && navigation.fits(sections.fields.items);
      const schema = site.schemas && site.schemas[page.type];
      // The metadata fields of this type: those of its schema (shared fields and its own; empty for an event), or the
      // shared ones for a type without a schema.
      const metaDefs = schema ? schema.meta || [] : isNavigation ? [] : site.meta || [];
      // Content elements (text, lists, columns, ...) have an editor of their own. It is offered for every page that has
      // elements, for types whose schema has an "elements" field (page has one), and for a schema-less type called
      // "page"; the generic editors then skip the field.
      const hasElementsField = !!(schema && schema.fields.some((f) => f.name === 'elements' && f.type === 'elements'));
      const translation = translationContext();
      const offersElements =
        !!site.elements &&
        (hasElementsField || Array.isArray(sections.fields.elements) || (!schema && page.type === 'page'));
      return {
        ctx,
        sections,
        navigation: isNavigation,
        schema,
        schemaNames: new Set(schema ? schema.fields.map((f) => f.name) : []),
        metaDefs,
        // the link of a translation to its original is shown in the head (languagesLine), not among the further fields
        metaNames: new Set([
          ...metaDefs.map((f) => f.name),
          ...(translation.meta.shared ? ['translation_of', 'translation_base'] : []),
          // what the page takes of the areas it inherits: the areas show it
          ...(schema && schema.fields.some((f) => f.inherit) ? ['inherit'] : []),
          // who may see the page: a section of its own (accessSection); the channels it is sent to as well
          'access',
          'channels',
        ]),
        translation,
        hasElementsField,
        offersElements,
        skipElements: offersElements ? new Set(['elements']) : null,
      };
    }

    function titleInput(page) {
      const oninput = (e) => {
        page.title = e.target.value;
        markDirty();
      };
      return h('input', {
        type: 'text',
        class: 'title-input',
        value: page.title || '',
        'aria-label': t('Title'),
        oninput,
      });
    }

    // How a type is named in the choice: its title (see C.typeLabels), or that it has none or is unknown.
    function typeLabel(typ) {
      const types = site.types || [];
      if (!typ) return t('– no type –');
      if (!types.includes(typ)) return t('{type} (unknown type)', { type: typ });
      return C.typeLabels(site, types).get(typ);
    }

    // The type decides the template and the fields of the form, so it is a choice among the types of the site (the
    // page's own value stays selectable even if nobody knows it), and a change redraws the form; fields the new type
    // does not know stay under "More fields". The type of a navigation is fixed.
    function typeField(page, spec) {
      if (spec.navigation) {
        const fixed = h(
          'span',
          { class: 'type-fixed' },
          t('Navigation'),
          ' ',
          h('small', { class: 'muted' }, t('the menu of the site')),
        );
        return h('div', { class: 'stack' }, t('Type'), fixed);
      }
      const types = site.types || [];
      const onchange = async (e) => {
        const to = e.target.value;
        e.target.value = page.type || ''; // only changes once confirmed
        const redirect =
          to === 'redirect'
            ? ' ' + t('A redirect shows no content of its own; it leads to the address in the field “target”.')
            : '';
        const confirmed = await ui.confirmDialog({
          title: t('Change type'),
          confirmLabel: t('Change type'),
          message:
            t(
              'The type decides with which template the page appears and which fields the form offers. Fields that “{type}” does not know are kept under “More fields”.',
              { type: typeLabel(to) },
            ) + redirect,
        });
        if (!confirmed) return;
        page.type = to;
        markDirty();
        renderForm();
      };
      const options = (types.includes(page.type || '') ? types : [page.type || '', ...types]).map((typ) =>
        h('option', { value: typ }, typeLabel(typ)),
      );
      return h(
        'label',
        { class: 'stack' },
        t('Type'),
        h('select', { 'aria-label': t('Type'), value: page.type || '', onchange }, options),
      );
    }

    // "More fields": what a section holds beyond the fields excluded (those the form shows otherwise); null if there is
    // nothing more.
    function moreFields(obj, ctx, exclude) {
      if (!Object.keys(obj).some((k) => !exclude.has(k))) return null;
      return h(
        'details',
        { class: 'section nested-section' },
        h('summary', {}, t('More fields')),
        form.groupEditor(obj, { ...ctx, exclude }),
      );
    }

    // the fields of a section without a schema, in the generic editor
    function plainSection(spec, key, label, hint) {
      const { ctx, sections, skipElements } = spec;
      return h(
        'details',
        { class: 'section', open: true },
        h('summary', {}, label, h('small', { class: 'muted' }, ' ', hint)),
        form.groupEditor(sections[key], key === 'fields' && skipElements ? { ...ctx, exclude: skipElements } : ctx),
      );
    }

    const contentSection = (spec) => plainSection(spec, 'fields', t('Content'), t('Texts, images, references …'));

    function navigationSection(spec) {
      const { ctx, sections, skipElements } = spec;
      return h(
        'details',
        { class: 'section nav-section', open: true },
        h(
          'summary',
          {},
          t('Menu'),
          h(
            'small',
            { class: 'muted' },
            ' ',
            t('Drag an entry by ⋮⋮ or use the arrows; → puts it in the submenu of the entry above.'),
          ),
        ),
        navigation.editor(sections.fields, 'items', ctx),
        moreFields(sections.fields, ctx, new Set(['items', ...(skipElements || [])])),
      );
    }

    // the fields of the schema of the type; fields the schema does not know stay reachable (and are never lost)
    function schemaSection(spec) {
      const { ctx, sections, schema, schemaNames, skipElements } = spec;
      return h(
        'details',
        { class: 'section', open: true },
        h(
          'summary',
          {},
          schema.title || t('Fields'),
          h('small', { class: 'muted' }, ' ', schema.description ? '' : t('Fields of this type')),
        ),
        schema.description ? h('p', { class: 'muted small' }, schema.description) : null,
        schemaEditor(sections.fields, schema, { ...ctx, ...spec.translation.fields }),
        moreFields(sections.fields, ctx, new Set([...schemaNames, ...(skipElements || [])])),
      );
    }

    // the content elements, in an editor of their own (unless the schema shows them as a field)
    function elementsSection(spec) {
      if (!spec.offersElements || spec.hasElementsField) return null;
      return h(
        'details',
        { class: 'section elements-section', open: true },
        h(
          'summary',
          {},
          t('Content elements'),
          h('small', { class: 'muted' }, ' ', t('Text, images, lists, columns …')),
        ),
        elements.editor(spec.sections.fields, 'elements', spec.ctx),
      );
    }

    // "Metadata" appears where the type has metadata fields, with typed inputs; meta keys the schema does not know stay
    // reachable under "More fields". A type without any (an event) shows the section only if the page already has
    // something in it.
    function metaSection(spec) {
      const { ctx, sections, metaDefs, metaNames } = spec;
      const hasMore = Object.keys(sections.meta).some((k) => !metaNames.has(k));
      if (!metaDefs.length) return hasMore ? plainSection(spec, 'meta', t('Metadata'), t('Further details')) : null;
      return h(
        'details',
        { class: 'section', open: true },
        h(
          'summary',
          {},
          t('Metadata'),
          h('small', { class: 'muted' }, ' ', metaDefs.map((f) => f.label || f.name).join(', ')),
        ),
        schemaEditor(
          sections.meta,
          // in the tabs of the metadata (schema.Registry.MetaGroups), from two on
          { fields: metaDefs, groups: (spec.schema || site).meta_groups, title: t('Metadata') },
          { ...ctx, idPrefix: 'meta-', section: 'meta', ...spec.translation.meta },
        ),
        moreFields(sections.meta, ctx, metaNames),
      );
    }

    // Who may see the page on the live site (access.js): the field "access" of its metadata. A page without an address
    // (its name or a folder above starts with "_" or ".") is never served, so nobody needs to be kept from it.
    function accessSection(spec) {
      if (!doc.url) return null;
      return access.section(spec.sections.meta, { site: doc.site, address: doc.url, onChange: spec.ctx.onChange });
    }

    // The places outside Camus the page is sent to (channels.js): "channels" in its metadata. A page without an address
    // is never published, so it goes nowhere either.
    function channelsSection(spec, page) {
      if (!doc.url || spec.navigation) return null;
      const title = page && typeof page.title === 'string' ? page.title : '';
      return C.channels.section(spec.sections.meta, {
        site: doc.site,
        path,
        title,
        onChange: spec.ctx.onChange,
        page: page ? () => C.ai.pageText(page) : null, // for the AI service, which suggests values of the fields
        propose,
      });
    }

    // The fields of the page that take a value a plugin proposes (the address of its ticket shop, see
    // C.channels.noteParts): those of its type the page holds itself (not one a translation shares with its original),
    // taken through the input of the form, so that it takes the value as typed. The lines of the notes then no longer
    // offer it; apply answers false where it could not take it.
    const propose = {
      has: (field) => {
        const schema = site.schemas && state.data && site.schemas[state.data.type];
        const shared = (doc.translation && doc.translation.original && doc.translation.original.shared) || {};
        return !!schema && schema.fields.some((f) => f.name === field) && !(shared.fields || []).includes(field);
      },
      value: (field) => {
        const fields = state.data && state.data.fields;
        return fields && typeof fields === 'object' ? fields[field] : undefined;
      },
      apply: (field, value) => {
        if (state.mode !== 'form') {
          ui.toast(t('Switch to the form to take it over.'), 'info');
          return false;
        }
        const input = document.getElementById('sf-' + field);
        if (input && (input.tagName === 'INPUT' || input.tagName === 'TEXTAREA')) {
          input.value = value;
          input.dispatchEvent(new Event('input', { bubbles: true }));
          input.dispatchEvent(new Event('change', { bubbles: true }));
        } else {
          const page = state.data;
          if (!page.fields || typeof page.fields !== 'object' || Array.isArray(page.fields)) page.fields = {};
          page.fields[field] = value;
          markDirty();
          renderForm();
        }
        C.notesChanged(doc.site, path);
        return true;
      },
    };

    // the keys of the page beside type, title, meta and fields
    function otherKeysSection(page, ctx) {
      const known = new Set(['type', 'title', 'meta', 'fields']);
      if (!Object.keys(page).some((k) => !known.has(k))) return null;
      return h(
        'details',
        { class: 'section', open: true },
        h('summary', {}, t('More fields')),
        form.groupEditor(page, { ...ctx, exclude: known }),
      );
    }

    // ---- YAML --------------------------------------------------------------------------------
    function renderYAML() {
      const ta = h('textarea', {
        class: 'yaml',
        spellcheck: 'false',
        value: state.yaml,
        'aria-label': 'YAML',
        wrap: 'off',
        oninput: (e) => {
          state.yaml = e.target.value;
          markDirty();
        },
        onkeydown: (e) => {
          if (e.key === 'Tab' && !e.shiftKey) {
            // indent instead of changing the focus
            e.preventDefault();
            const s = ta.selectionStart;
            ta.value = ta.value.slice(0, s) + '  ' + ta.value.slice(ta.selectionEnd);
            ta.selectionStart = ta.selectionEnd = s + 2;
            ta.dispatchEvent(new Event('input'));
          }
        },
      });
      put(
        clear(body),
        doc.parse_error && !state.data
          ? h('div', { class: 'banner error' }, t('The file is not valid YAML: {error}', { error: doc.parse_error }))
          : null,
        ta,
      );
    }

    function renderTabs() {
      clear(tabs);
      for (const [id, label] of [
        ['form', t('Form')],
        ['yaml', 'YAML'],
      ]) {
        const chosen = !onPreview && state.mode === id;
        tabs.append(
          h(
            'button',
            {
              type: 'button',
              role: 'tab',
              // "true" or "false": h() writes true as an empty attribute, which says nothing of a tab
              'aria-selected': String(chosen),
              class: ['tab', chosen && 'active'],
              onclick: () => setMode(id),
            },
            label,
          ),
        );
      }
      // only where the preview does not fit beside the form (app.css)
      tabs.append(
        h(
          'button',
          {
            type: 'button',
            role: 'tab',
            'aria-selected': String(onPreview),
            class: ['tab', 'preview-tab', onPreview && 'active'],
            onclick: () => choosePreview(true),
          },
          t('Preview'),
        ),
      );
    }

    function render() {
      renderTabs();
      state.mode === 'form' ? renderForm() : renderYAML();
    }

    // The changes made so far go into the draft first: the YAML shows the draft as the server keeps it (unchanged: the
    // page with its comments), and the form must not write the YAML, comments and all, into the draft when nothing was
    // changed in it.
    async function setMode(to) {
      if (onPreview) choosePreview(false); // the form or the YAML shows again
      if (to === state.mode) return;
      try {
        if (to === 'yaml') {
          if (useDraft) await writeDraft();
          state.yaml = state.dirty ? (await api.convert({ data: state.data })).yaml : state.serverYAML;
        } else {
          const result = await api.convert({ yaml: state.yaml });
          if (result.parse_error) {
            ui.toast(t('The YAML is still invalid: {error}', { error: result.parse_error }), 'error');
            return;
          }
          if (useDraft) await writeDraft();
          else if (
            state.dirty &&
            result.has_comments &&
            !(await ui.confirmDialog({
              title: t('Changes to comments will be lost'),
              message: t(
                'The form cannot show comments. What you changed in them since the last save is lost; the comments of the saved page stay.',
              ),
              confirmLabel: t('Switch anyway'),
            }))
          )
            return;
          state.data = result.data;
          state.savedComments = !!result.has_comments;
        }
      } catch (e) {
        ui.reportError(e, t('Switching'));
        return;
      }
      state.mode = to;
      render();
    }

    // ---- The draft --------------------------------------------------------------------------------
    // Requests to the server go one after the other, so that each one starts from the version the one before it left.
    let queue = Promise.resolve();
    const serial = (fn) => {
      const run = queue.then(fn);
      queue = run.catch(() => {});
      return run;
    };
    let timer = null;
    let changes = 0; // counts the changes, so that one made while the draft was being written is not taken for written
    let held = false; // a conflict waits for the user's answer: nothing goes into the draft until then
    let closed = false; // the editor has gone (or the page was deleted): nothing more goes into the draft
    let refused = null; // why the server did not take the last changes into the draft (YAML that is not a page …)
    const problem = h('div', { class: 'banner warn', role: 'status' }); // beside the banners while there is a problem

    function schedule() {
      changes++;
      if (held || closed) return;
      clearTimeout(timer);
      timer = setTimeout(() => writeDraft(), DRAFT_DELAY);
    }

    // Puts what is not in the draft yet into it. True when the draft holds every change. then: what to do once a
    // conflict is answered with "Keep my version" (go on saving). quiet: the editor is closing, there is nobody to ask;
    // a problem is only reported.
    function writeDraft(force, then, quiet) {
      clearTimeout(timer);
      timer = null;
      return serial(() => sendDraft(force, then, quiet));
    }

    // What goes into the draft: the page as the form or the YAML has it. Kept over a version not seen, also what the
    // changes began from, so that whoever saved that version hears what of it is lost once the draft is saved (see
    // overwritten.go).
    function draftBody(force) {
      const body = state.mode === 'form' ? { data: state.data } : { yaml: state.yaml };
      if (force && keptOver !== null) body.origin = keptOver;
      return { ...body, draft: true, version: force ? '' : state.version };
    }

    async function sendDraft(force, then, quiet) {
      if (!state.dirty) return true;
      const sent = changes;
      let res;
      try {
        res = await api.saveModel(path, draftBody(force));
      } catch (e) {
        if (!(e instanceof api.ApiError)) throw e;
        state.failed = true;
        showState();
        if (quiet) {
          ui.toast(
            t('Your last changes to “{page}” could not go into the draft: {error}', {
              page: doc.title || baseName(path),
              error: e.message,
            }),
            'error',
          );
        } else if (e.status === 409) {
          held = true;
          draftConflict(e.data, then);
        } else if (e.status === 422 || e.status === 400) {
          // YAML that is not (yet) a page, a page the server cannot read: said beside the form
          refused = e;
          put(clear(problem), t('Not in the draft yet: {error}', { error: e.message }), problemList(e));
          if (!problem.isConnected) banners.after(problem);
        } else {
          ui.reportError(e, t('Draft'));
        }
        return false;
      }
      // a draft began, or ended: the number of drafts at the navigation changes
      const began = !state.draft !== !res.draft;
      state.version = res.version;
      state.draft = !!res.draft;
      if (!state.draft) {
        state.stale = false;
        state.base = res.yaml; // the changes were undone: the next ones begin from the page
      }
      if (began && C.updateBadge) C.updateBadge();
      if (began && watching) watching.beat(); // the others see at once that this editor changes the page, or no more
      if (res.yaml !== state.serverYAML) {
        steps.undo += 1; // the server kept the text before the change (see store in drafts_api.go)
        steps.redo = 0;
      }
      state.serverYAML = res.yaml;
      if (res.rewritten) noteRewritten();
      state.failed = false;
      refused = null;
      problem.remove();
      if (changes === sent) state.dirty = false;
      showState();
      reloadPreview();
      return true;
    }

    // The server could not write the change of the form into the page as it is (a file laid out in an unusual way): it
    // wrote the page anew, which loses its comments and the formatting of its other fields. Said once per editor.
    let rewrittenSaid = false;
    function noteRewritten() {
      if (rewrittenSaid) return;
      rewrittenSaid = true;
      ui.toast(
        t(
          'The page could not be changed in place and was written anew: its comments and the formatting of the other fields are gone.',
        ),
        'info',
      );
    }

    // The page the changes of this editor began from, while they go into a draft that begins over a version somebody
    // else saved meanwhile ("Keep my version"); null otherwise.
    let keptOver = null;

    // Somebody else saved the page since this editor opened it (there was no draft yet): who, and what they changed; or
    // another window changed the draft.
    function draftConflict(data, then) {
      const changed = data.conflict !== 'draft';
      ui.modal({
        title: t('Someone was faster'),
        wide: changed,
        content: changed
          ? [
              h(
                'p',
                {},
                C.presence.changedBy(data.by, false),
                ' ',
                t('If you keep your version, it overwrites their changes.'),
                ' ',
                C.presence.willBeTold(data.by),
              ),
              theirChanges(state.base, data.yaml || ''),
            ]
          : [
              h(
                'p',
                {},
                t(
                  'Your draft of this page was changed in another window. If you keep your version, it replaces that draft.',
                ),
              ),
            ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: t('Reload (discard my changes)'),
            onClick: (close) => {
              close();
              held = false;
              markDirty(false);
              C.refresh();
            },
          },
          {
            label: t('Keep my version'),
            kind: 'danger',
            onClick: async (close) => {
              close();
              held = false;
              keptOver = changed && !state.draft ? state.base : null;
              if (changed) state.base = data.yaml || ''; // the draft begins from the page as it is now
              const written = await writeDraft(true);
              keptOver = null;
              if (written && then) then();
            },
          },
        ],
      });
    }

    // ---- Who else works on the page ------------------------------------------------------------------------------
    // The heartbeat of the editor (see presence.js) names who else has the page open or keeps a draft of it, and says
    // when somebody saved the page since the version this editor works on. An editor without changes then shows the
    // page as saved now; one with changes keeps them and says so, with what the other person changed.
    let saving = 0; // saves on their way: the save a heartbeat hears of meanwhile may be this editor's own
    let heardOf = null; // the version of the page (or 'gone') the editor last heard was saved meanwhile
    let meanwhileNote = null; // the note of it, above the banners
    let watching = null; // the heartbeat, once the editor shows

    // What somebody else changed: compared from before (the YAML the changes of this editor began from) to after.
    const theirChanges = (before, after) =>
      h(
        'details',
        { class: 'their-changes-box', open: true },
        h('summary', {}, t('What changed')),
        C.presence.changes(before, after, site),
      );

    function onPresence(answer) {
      C.presence.show(presenceLine, answer.others || [], answer.elsewhere);
      if (!closed) C.presence.notices(noticeBox, answer.notices || []);
      if (closed || saving) return;
      if (answer.gone) {
        if (heardOf !== 'gone') {
          heardOf = 'gone';
          savedMeanwhile(answer.by, true);
        }
        return;
      }
      if (!answer.behind || answer.version === state.version || answer.version === heardOf) return;
      heardOf = answer.version;
      const untouched = useDraft ? !state.dirty && !state.draft && !held && !state.failed : !state.dirty;
      if (untouched) return void takeSaved(answer);
      if (state.draft) {
        state.stale = true;
        showState();
      }
      savedMeanwhile(answer.by);
    }

    // Somebody saved the page, and this editor holds no changes: it shows the page as it is saved now.
    async function takeSaved(answer) {
      let fresh;
      try {
        fresh = await api.model(path, useDraft ? { draft: 1 } : null);
      } catch {
        heardOf = null; // the next heartbeat tries again
        return;
      }
      if (closed) return;
      if (state.dirty || state.draft || held) return void savedMeanwhile(answer.by); // changes began meanwhile
      const next = stateOf(fresh);
      for (const key of ['data', 'yaml', 'serverYAML', 'base', 'savedComments', 'version', 'draft', 'stale'])
        state[key] = next[key];
      if (!state.data) state.mode = 'yaml';
      if (!isSiteConfig()) {
        doc.title = fresh.title;
        titleEl.textContent = fresh.title || baseName(path);
      }
      savedMeanwhile(null);
      render();
      showState();
      reloadPreview();
      ui.toast(C.presence.changedBy(answer.by, false) + ' ' + t('You see the page as saved now.'), 'info');
    }

    // The note that somebody saved the page (deleted: deleted it) while this editor holds changes, with what they
    // changed and, for a draft, merging the two; null: no note (any more).
    function savedMeanwhile(by, deleted) {
      if (meanwhileNote) meanwhileNote.remove();
      meanwhileNote = null;
      if (by === null) {
        heardOf = null;
        return;
      }
      const changes = useDraft ? state.draft || state.dirty : state.dirty;
      const next = deleted
        ? changes
          ? t('Saving creates it again with your version.')
          : ''
        : useDraft
          ? t('Your changes stay: saving asks whether to merge them with theirs.')
          : t('Your changes stay: saving asks whether to overwrite theirs.');
      meanwhileNote = h(
        'div',
        { class: 'banner warn', role: 'status', 'data-info': deleted ? 'deleted-meanwhile' : 'saved-meanwhile' },
        h('span', {}, C.presence.changedBy(by, !!deleted), ' ', next),
        deleted
          ? null
          : h(
              'span',
              { class: 'row' },
              h(
                'button',
                { type: 'button', class: 'btn small', 'data-act': 'their-changes', onclick: () => showTheirs(by) },
                t('What changed?'),
              ),
              useDraft && state.draft
                ? h(
                    'button',
                    { type: 'button', class: 'btn small primary', 'data-act': 'merge', onclick: () => mergeNow() },
                    t('Merge …'),
                  )
                : null,
            ),
      );
      banners.before(meanwhileNote);
    }

    // What the other person changed: from the page the changes of this editor began from to the page as saved now.
    async function showTheirs(by) {
      let now;
      try {
        now = await api.model(path);
      } catch (e) {
        return void ui.reportError(e, t('What changed?'));
      }
      ui.modal({
        title: t('What changed?'),
        wide: true,
        content: [h('p', {}, C.presence.changedBy(by, false)), C.presence.changes(state.base, now.yaml, site)],
        actions: [{ label: t('Close'), onClick: (close) => close() }],
      });
    }

    // ---- Saving -----------------------------------------------------------------------------------------------------
    // The save on its way, with what it asks: whoever leaves meanwhile waits for it (onLeave), for until it is done the
    // editor still has a draft and changes that are not saved.
    let underWay = null;
    function save(force) {
      const run = saveNow(force);
      const done = run
        .catch(() => {}) // whoever called save hears of it
        .then(() => {
          if (underWay === done) underWay = null; // else a save that followed from this one
        });
      underWay = done;
      return run;
    }
    // The changes go into the draft, then the draft becomes the page. If somebody saved the page since the draft began,
    // the draft would replace that: the editor decides.
    async function saveNow(force) {
      if (!useDraft) return saveDirect(force);
      clear(banners);
      if (!(await writeDraft(false, () => save(force)))) {
        if (refused) {
          problem.remove();
          banner('error', t('Cannot save: {error}', { error: refused.message }), problemList(refused));
        }
        return;
      }
      if (!state.draft) return; // the changes were undone: the draft is gone, nothing to save
      saving++;
      try {
        await ui.busy(saveBtn, () =>
          serial(async () => {
            const r = await api.saveDraft({ path, version: state.version, force: !!force });
            state.version = r.version;
            state.draft = state.stale = false;
            state.serverYAML = state.base = r.yaml;
            state.savedComments = !!r.has_comments;
            Object.assign(steps, { undo: 0, redo: 0 }); // saving ends the steps of the draft
          }),
        );
      } catch (e) {
        showState();
        if (!(e instanceof api.ApiError)) throw e;
        if (e.status === 409 && (e.data.conflict === 'changed' || e.data.conflict === 'gone')) {
          const choice = await C.askDraftChanged(e.data, site);
          if (choice === 'force') save(true);
          else if (choice === 'merge') await mergeNow();
          return;
        }
        if (e.status === 409) {
          if (
            await ui.confirmDialog({
              title: t('Someone was faster'),
              message: t('Your draft of this page was changed in another window. Reload the page to see it.'),
              confirmLabel: t('Reload'),
            })
          ) {
            markDirty(false);
            C.refresh();
          }
          return;
        }
        if (e.status === 422 || e.status === 400) {
          banner('error', t('Cannot save: {error}', { error: e.message }), problemList(e));
          return;
        }
        return void ui.reportError(e, t('Save'));
      } finally {
        saving--;
      }
      savedMeanwhile(null);
      if (watching) watching.beat();
      showState();
      ui.toast(t('Saved. It goes live when you publish.'), 'success');
      if (C.updateBadge) C.updateBadge();
      pageLive.update();
      reloadPreview();
    }

    // Merges the draft with what somebody saved since it began, and saves the merge (see merge.js); the editor shows
    // the page as merged.
    async function mergeNow() {
      if (!(await writeDraft()) || !state.draft) return;
      let merged;
      saving++;
      try {
        merged = await C.mergeDraft(path, doc.title || baseName(path));
      } finally {
        saving--;
      }
      if (!merged) return;
      markDirty(false);
      ui.toast(t('Merged and saved. It goes live when you publish.'), 'success');
      if (C.updateBadge) C.updateBadge();
      pageLive.update();
      C.refresh(); // the page as merged
    }

    // Undoes the last change of the draft (back), or does the change undone last again. What is not in the draft yet
    // goes there first, as a change of its own; the form then shows the draft as the step left it.
    async function step(back) {
      if (!useDraft || held || closed || stepping) return;
      stepping = true;
      showState();
      try {
        if (state.dirty && !(await writeDraft())) return;
        if (!(back ? steps.undo : steps.redo)) return;
        try {
          await serial(() => api.stepDraft(path, back, state.version));
        } catch (e) {
          if (!(e instanceof api.ApiError) || e.status !== 409) throw e;
          if (e.data.nothing) {
            steps[back ? 'undo' : 'redo'] = 0; // another window used them up
            return;
          }
          if (
            await ui.confirmDialog({
              title: t('Someone was faster'),
              message: t('Your draft of this page was changed in another window. Reload the page to see it.'),
              confirmLabel: t('Reload'),
            })
          ) {
            closed = true;
            C.refresh();
          }
          return;
        }
        await showDraft();
      } catch (e) {
        ui.reportError(e, back ? t('Undo a step') : t('Redo a step'));
      } finally {
        stepping = false;
        showState();
      }
    }

    // The form (or the YAML) shows the draft as the server keeps it now, after an undo or a redo.
    async function showDraft() {
      const fresh = await api.model(path, { draft: 1 });
      if (closed) return;
      const began = !state.draft !== !fresh.draft;
      const next = stateOf(fresh);
      for (const key of ['data', 'yaml', 'serverYAML', 'base', 'savedComments', 'version', 'draft', 'stale'])
        state[key] = next[key];
      if (!state.data) state.mode = 'yaml';
      Object.assign(steps, stepsOf(fresh));
      state.dirty = false;
      doc.title = fresh.title;
      titleEl.textContent = fresh.title || baseName(path);
      if (began && C.updateBadge) C.updateBadge();
      if (began && watching) watching.beat();
      const [y, inPane] = [window.scrollY, pane.scrollTop]; // the form stays where it was
      render();
      window.scrollTo(0, y);
      pane.scrollTop = inPane;
      reloadPreview();
    }

    async function discard() {
      if (
        !(await ui.confirmDialog({
          title: t('Discard the draft?'),
          message: t('All changes to this page since it was last saved are lost.'),
          confirmLabel: t('Discard'),
          danger: true,
        }))
      )
        return;
      clearTimeout(timer);
      closed = true; // what is still on its way is thrown away as well
      try {
        await serial(() => api.discardDraft(path));
      } catch (e) {
        closed = false;
        return void ui.reportError(e, t('Discard'));
      }
      markDirty(false);
      C.refresh(); // the saved page
    }

    // The settings of a site: the form goes through PUT /sites/{site}/config, which checks the roles per part and the
    // theme's schema; their YAML is saved as it is.
    async function saveDirect(force) {
      clear(banners);
      const asConfig = state.mode === 'form' && isSiteConfig();
      const payload = asConfig
        ? { ...siteSettings.payload(state.data.fields || {}, site), version: state.version, force: !!force }
        : state.mode === 'form'
          ? { data: state.data }
          : { yaml: state.yaml };
      if (!force && !asConfig) payload.version = state.version;
      let res;
      saving++;
      try {
        res = await ui.busy(saveBtn, () =>
          asConfig ? api.saveSiteConfig(doc.site, payload) : api.saveModel(path, payload),
        );
      } catch (e) {
        return saveFailed(e);
      } finally {
        saving--;
      }
      savedMeanwhile(null);
      state.version = res.version;
      state.serverYAML = state.base = res.yaml;
      state.savedComments = !!res.has_comments;
      if (res.rewritten) noteRewritten();
      if (state.mode === 'yaml') state.yaml = res.yaml;
      markDirty(false);
      if (asConfig) siteConfigSaved(res);
      else ui.toast(t('Saved. It goes live when you publish.'), 'success');
      pageLive.update();
      reloadPreview();
    }

    // What a save that failed answers: a conflict with another person, a page deleted in the meantime (it can be
    // created again), or what the server refuses.
    async function saveFailed(e) {
      if (!(e instanceof api.ApiError)) throw e;
      if (e.status === 409 && e.data.conflict === 'changed') return conflict(e.data);
      if (e.status === 409 && e.data.conflict === 'deleted') {
        const again = await ui.confirmDialog({
          title: t('The page was deleted'),
          message: C.presence.changedBy(e.data.by, true) + ' ' + t('Create it again with your version?'),
          confirmLabel: t('Create again'),
        });
        if (again) return save(true);
        return;
      }
      if (e.status === 422 || e.status === 400) {
        banner('error', t('Cannot save: {error}', { error: e.message }), problemList(e));
        return;
      }
      ui.reportError(e, t('Save'));
    }

    // The settings of a site were saved. The server may have dropped settings the new theme does not know: the form
    // shows what was saved. The other views learn the new types and elements of the site (its theme and extensions may
    // have changed).
    function siteConfigSaved(res) {
      if (res.data) {
        state.data = clone(res.data);
        renderForm();
      }
      api
        .sites()
        .then((sites) => {
          C.state.sites = sites;
        })
        .catch(() => {});
      const dropped = res.dropped_settings || [];
      ui.toast(
        dropped.length
          ? t('Saved; the new theme does not know these settings: {names}. It goes live when you publish.', {
              names: dropped.join(', '),
            })
          : t('Saved. It goes live when you publish.'),
        'success',
      );
    }

    function conflict(data) {
      ui.modal({
        title: t('Someone was faster'),
        wide: true,
        content: [
          h('p', {}, C.presence.changedBy(data.by, false), ' ', t('If you save now, you overwrite their changes.')),
          theirChanges(state.base, data.yaml || ''),
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: t('Reload (discard my changes)'),
            onClick: (close) => {
              close();
              markDirty(false);
              C.refresh();
            },
          },
          {
            label: t('Save my version'),
            kind: 'danger',
            onClick: (close) => {
              close();
              saveDirect(true);
            },
          },
        ],
      });
    }

    // "More": duplicate, copy elsewhere, rename/move. The operation works on the saved page, so a draft must be saved
    // (or discarded) first; afterwards the editor opens the page at its new place (or the copy). And the history of the
    // page.
    function moreMenu() {
      const site = C.state.sites.find((s) => s.name === doc.site);
      const items = relocate
        .menuItems({
          site,
          path,
          isDir: false,
          title: doc.title,
          onDone: ({ to }) => {
            markDirty(false);
            location.hash = '#/edit' + to;
          },
        })
        .map((item) => ({
          ...item,
          onClick: () =>
            state.dirty || state.draft ? ui.toast(t('Please save the page first.'), 'info') : item.onClick(),
        }));
      // the published and saved states of the page; looking at them needs no saving
      items.push({ id: 'history', label: t('History'), onClick: () => (location.hash = '#/history' + path) });
      // a preview link shows the page as it is saved (see preview-links.js): what is not saved yet does not show
      if (C.previewLinks.maxDays() && !/^_/.test(path.split('/').pop()))
        items.push({
          id: 'preview-link',
          label: t('Preview link …'),
          title: t('Show this page to somebody before it is published'),
          onClick: () =>
            state.dirty || state.draft
              ? ui.toast(t('Please save the page first.'), 'info')
              : C.previewLinks.dialog({ path, isDir: false, title: doc.title }),
        });
      // Deleting is the last item, out of the way of the buttons used all the time; it asks first, and the page goes
      // into the trash, draft or not.
      items.push({
        id: 'delete',
        label: t('Delete'),
        icon: 'delete',
        danger: true,
        onClick: async () => {
          if (await deleteFlow(path, doc.title || baseName(path))) {
            closed = true;
            markDirty(false);
            location.hash = '#/content/' + encodeURIComponent(doc.site) + encPath(dirOfPath);
          }
        },
      });
      return ui.menu(t('More'), items, { id: 'more' });
    }

    // How often visitors viewed the page on the live site in the last 30 days (the visitor statistics, where the live
    // servers count the visits), a link to its views day by day; shown once it is read. A file whose name begins with
    // "_" (the settings of a site, its navigation) is no page.
    function viewsLink() {
      const link = h('a', {
        class: 'page-views',
        'data-info': 'page-views',
        hidden: true,
        href: '#/statistics?' + new URLSearchParams({ site: doc.site, path }),
      });
      if (!(C.state.me && C.state.me.analytics) || baseName(path).startsWith('_')) return link;
      api
        .analytics({ site: doc.site, path, days: 30 })
        .then((report) => {
          if (!report.enabled || !report.page) return;
          link.textContent = report.page.views
            ? tn(report.page.views, 'Viewed once in the last 30 days', 'Viewed {n} times in the last 30 days')
            : t('Not viewed in the last 30 days');
          link.hidden = false;
        })
        .catch(() => {}); // only a note
      return link;
    }

    // The newsletters the page is an article of (an article overview that sends its new articles whole, see
    // newsletter_api.go), as saved: for each what became of the page, whether it goes out once it is live or went out
    // to how many, and the page as the e-mail, which whoever edits it sends to themselves to try. Shown once read.
    function newsletterLine() {
      const line = h('div', { class: 'newsletter-line', 'data-info': 'newsletter', hidden: true });
      if (!(C.state.me && C.state.me.newsletters) || doc.type !== 'article') return line;
      api
        .issueStates(doc.site, path)
        .then((answer) => {
          const newsletters = answer.newsletters || [];
          if (!newsletters.length) return;
          put(
            clear(line),
            newsletters.map((newsletter) =>
              h(
                'p',
                { class: newsletter.failed ? 'small warn-text' : 'muted small', 'data-list': newsletter.list },
                icon('mail'),
                ' ',
                issueState(newsletter),
                ' ',
                h(
                  'button',
                  {
                    type: 'button',
                    class: 'btn small',
                    'data-act': 'issue-sample',
                    onclick: () =>
                      state.dirty || state.draft
                        ? ui.toast(t('Please save the page first.'), 'info')
                        : C.mailSample({
                            title: t('“{title}” as an e-mail', { title: doc.title || baseName(path) }),
                            intro: t(
                              'As the subscribers of “{newsletter}” get it once it is live, from the page as it is saved.',
                              { newsletter: newsletter.title },
                            ),
                            load: () => api.issueSample(doc.site, path, newsletter.list),
                            frame: api.issueSampleFrame(doc.site, path, newsletter.list),
                            send: () => api.sendIssueSample(doc.site, path, newsletter.list),
                          }),
                  },
                  t('Show as e-mail'),
                ),
              ),
            ),
          );
          line.hidden = false;
        })
        .catch(() => {}); // only a note
      return line;
    }

    // What became of the page in a newsletter, in words.
    function issueState(newsletter) {
      const values = {
        title: newsletter.title,
        n: newsletter.subscribers,
        wait: C.issueWait(),
      };
      const sent = newsletter.sent;
      switch (newsletter.state) {
        case 'new':
          return newsletter.subscribers
            ? tn(
                newsletter.subscribers,
                'Newsletter “{title}”: goes to its subscriber {wait} after it went live.',
                'Newsletter “{title}”: goes to its {n} subscribers {wait} after it went live.',
                values,
              )
            : t('Newsletter “{title}”: it has no subscribers yet.', values);
        case 'waiting':
          if (!newsletter.subscribers) return t('Newsletter “{title}”: it has no subscribers yet.', values);
          if (newsletter.failed)
            return t(
              'Newsletter “{title}”: the e-mail of the article cannot be made; it waits and is tried again every minute ({reason}).',
              { ...values, reason: newsletter.failed },
            );
          return tn(
            newsletter.subscribers,
            'Newsletter “{title}”: it is live and goes to its subscriber shortly.',
            'Newsletter “{title}”: it is live and goes to its {n} subscribers shortly.',
            values,
          );
        case 'sent':
          if (!sent.done)
            return t('Newsletter “{title}”: it is being sent to {n} addresses.', { ...values, n: sent.recipients });
          if (sent.dropped) return t('Newsletter “{title}”: it was not sent to all, it waited too long.', values);
          return sent.refused
            ? t(
                'Newsletter “{title}”: it went to {delivered} addresses on {date}; the mail server refused {refused}.',
                {
                  ...values,
                  delivered: sent.delivered,
                  refused: sent.refused,
                  date: fmtDate(sent.done),
                },
              )
            : t('Newsletter “{title}”: it went to {delivered} addresses on {date}.', {
                ...values,
                delivered: sent.delivered,
                date: fmtDate(sent.done),
              });
        default:
          return t('Newsletter “{title}”: it is not sent (again), the overview knew it already.', values);
      }
    }

    // ---- Layout ----------------------------------------------------------------------------------
    const onKey = (e) => {
      if (!(e.ctrlKey || e.metaKey) || e.altKey) return;
      const key = e.key.toLowerCase();
      if (key === 's') {
        e.preventDefault();
        save(false);
        return;
      }
      // Ctrl+Z (⌘Z) undoes a step of the draft, Ctrl+Shift+Z (⇧⌘Z) and Ctrl+Y do it again, in running text too (as in
      // the page: its editor changes more than the browser's own undo knows of); in a field, and in a dialog, the
      // browser undoes the typing as it always does.
      const back = key === 'z' && !e.shiftKey;
      if (!useDraft || (!back && !(key === 'z' && e.shiftKey) && !(key === 'y' && !e.shiftKey))) return;
      const at = e.target;
      if (at.closest && at.closest('input, textarea, select, .overlay, .camus-overlay')) return;
      e.preventDefault();
      step(back);
    };
    window.addEventListener('keydown', onKey);

    // Leaving the editor with a draft: keep it for later, or throw it away (C.leaveDraft). Changes still on their way
    // into the draft go there first; what cannot (a conflict, YAML that is no page) is said, because it is lost when
    // the editor goes. A save on its way is waited for: what it saves is no draft any more, and nothing is asked. Only
    // a reload or closing the window leaves without asking, and the draft stays.
    async function onLeave() {
      while (underWay) await underWay;
      if (!useDraft) return !state.dirty || window.confirm(t('There are unsaved changes. Leave the page anyway?'));
      if (closed) return true;
      if (state.dirty && !held && !state.failed) await writeDraft(false, null, true);
      const lost = state.failed || held || state.dirty;
      if (!state.draft) return !lost || window.confirm(t('There are unsaved changes. Leave the page anyway?'));
      const choice = await leaveDraft({ lost });
      if (choice === 'stay') return false;
      closed = true; // nothing more goes into the draft, whatever happens to it
      if (choice === 'discard') {
        try {
          await serial(() => api.discardDraft(path));
        } catch (e) {
          closed = false;
          ui.reportError(e, t('Discard'));
          return false;
        }
        ui.toast(t('Draft of “{page}” discarded.', { page: doc.title || baseName(path) }), 'success');
      }
      return true;
    }
    // Changes still on their way into the draft arrive when the editor gives way to another view (onLeave sends them).
    guard.set((o) => (useDraft ? state.failed || held || (state.dirty && !!o.unload) : state.dirty), onLeave);
    markDirty(false);

    // Where the screen has room for the form and the preview side by side, the form scrolls on its own, with a
    // scrollbar of its own beside it (app.css), and the preview may follow it.
    const pane = h('section', { class: 'editor-pane', id: 'editor-pane' }, tabs, body);
    main.append(pane, handle, previewPane);
    const paneScrolls = () => getComputedStyle(pane).overflowY !== 'visible';
    linked = C.formPreview.link({
      pane,
      body,
      frame: () => frame,
      covered: () => tabs.offsetHeight,
      follows: () => state.preview && previewIsPage && followBox.checked && state.mode === 'form' && paneScrolls(),
      // a click in the preview: the place in the form, while the form shows the fields (on the tab of the preview,
      // the form shows again)
      pick: (fieldPath) => {
        const place = state.mode === 'form' ? C.formPreview.placeOf(body, fieldPath) : null;
        if (place && onPreview) choosePreview(false);
        if (place) showPlace(place);
        return !!place;
      },
    });
    // The open tasks of the page, the comments on its places among them, which the form shows at their fields too (see
    // comments.js): a comment written there is a task the strip shows, a comment opened from the strip shows its place.
    let comments = null;
    const taskStrip = C.tasks.strip(path, {
      label: doc.title,
      onChange: () => comments && comments.refresh(),
      onComment: (task) => comments && comments.open(task),
    });
    // The head is as low as it can be, for it stays above the form and the preview while they scroll: the way back and
    // the title beside the buttons, and below both, across the whole width, what is known of the page (its file, its
    // state, its languages, its tasks). Where the head does not stay, the buttons that save stand at the foot of the
    // window (app.css), so that a change far down the form is saved without going back up.
    const folderLabel = folderTrail(site, doc, dirOfPath);
    const head = h(
      'div',
      { class: 'page-head editor-head' },
      h(
        'div',
        { class: 'grow editor-title' },
        h(
          'nav',
          { class: 'breadcrumbs', 'aria-label': t('Folder of the page') },
          h(
            'a',
            { href: '#/content/' + encodeURIComponent(doc.site) + encPath(dirOfPath) },
            icon('arrow-back'),
            folderLabel,
          ),
        ),
        titleEl,
      ),
      // the buttons wrap: in one line they stood out of a narrow window, which then scrolled sideways
      h(
        'div',
        { class: 'row wrap editor-tools' },
        openBtn,
        previewBtn,
        a11y.button,
        moreMenu(),
        h(
          'div',
          { class: 'save-bar' },
          useDraft ? [h('span', { class: 'steps' }, undoBtn, redoBtn), discardBtn] : null,
          saveBtn,
          publishBtn,
        ),
      ),
      h(
        'div',
        { class: 'editor-info' },
        h(
          'div',
          { class: 'editor-meta muted' },
          h('code', {}, path),
          status,
          pageLive.el,
          viewsLink(),
          languagesLine(),
          taskStrip,
        ),
        newsletterLine(),
        presenceLine,
        C.pluginStrip(doc.site, path, { title: doc.title, propose }),
      ),
    );
    root.append(head, noticeBox, banners, main);
    noteOutside(banners, path);
    a11y.now();
    pageLive.update();
    // The head sticks below the top bar while the form scrolls (app.css, where the screen has room for it), and the
    // tabs below it. Its height places the preview and the tabs below it, theirs keeps what gets focused in the form
    // clear of them (only read while an editor head is shown), and once the head sticks it gets a line that sets it off
    // from the form underneath.
    const measure = () => {
      if (!head.isConnected) return;
      document.documentElement.style.setProperty('--editor-head-h', head.offsetHeight + 'px');
      document.documentElement.style.setProperty('--editor-tabs-h', tabs.offsetHeight + 'px');
    };
    const sizes = window.ResizeObserver ? new ResizeObserver(measure) : null;
    if (sizes) [head, tabs].forEach((stuck) => sizes.observe(stuck));
    measure();
    const onScroll = () => {
      const top = parseFloat(getComputedStyle(head).top); // "auto" where it does not stick
      head.classList.toggle(
        'stuck',
        !Number.isNaN(top) &&
          (pane.scrollTop > 0 || (window.scrollY > 0 && head.getBoundingClientRect().top <= top + 1)),
      );
    };
    window.addEventListener('scroll', onScroll, { passive: true });
    pane.addEventListener('scroll', onScroll, { passive: true });
    // Leaving a field puts its change into the draft at once (the preview follows), and so does following the link into
    // the page.
    if (useDraft) {
      body.addEventListener('focusout', () => {
        if (state.dirty && !held && !closed) writeDraft();
      });
      openBtn.addEventListener('click', () => {
        if (state.dirty && !held && !closed) writeDraft();
      });
    }
    render();
    layout();
    showState();
    comments = C.comments.attach(body, {
      path,
      // the passage of a new comment is looked for in the draft
      flush: () => (useDraft && (state.dirty || timer) && !held && !closed ? writeDraft() : null),
      onChange: () => taskStrip.refresh(),
      open: params.comment,
    });
    watching = C.presence.watch(path, {
      version: () => state.version,
      changing: () => (useDraft ? state.dirty || state.draft : state.dirty),
      onAnswer: onPresence,
    });

    return () => {
      watching.stop();
      comments.stop();
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('scroll', onScroll);
      linked.stop();
      if (sizes) sizes.disconnect();
      widths.stop();
      guard.clear();
      if (useDraft && state.dirty && !held && !closed) writeDraft(false, null, true);
      closed = true;
      if (C.state.editing && C.state.editing.path === path) C.state.editing = null;
    };
  }

  C.views.edit = editView;
})();
