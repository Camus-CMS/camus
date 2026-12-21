// Direct editing: the state of the editor (the fields, the version of the page, whether there is a draft), the bar at
// the bottom of the page, and putting the typed text into the draft, saving, discarding and leaving (see
// inline/core.js).
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const {
    LANG,
    apiPath,
    changedBy,
    deviceSwitch,
    dialog,
    goKeepingPlace,
    reloadKeepingPlace,
    h,
    icon,
    info,
    post,
    showBar,
    t,
    tn,
    toUI,
    toast,
    versionSwitch,
    viewUrl,
  } = E;

  // ---- State -------------------------------------------------------------------------------------
  const fields = new Map(); // path → {path, kind, node, get(), orig}
  let version = info.version;
  let draft = !!info.draft; // the editor keeps a draft of this page (the server has it)
  const hasDraft = () => draft;
  // the version of the page (or of the draft) the editor works on
  const getVersion = () => version;
  const setVersion = (v) => {
    version = v;
  };
  let keepDrafts = false; // the user's setting: leaving a page with a draft keeps it without asking
  const keepsDrafts = () => keepDrafts;
  const setKeepDrafts = (keep) => {
    keepDrafts = keep;
  };
  const comparing = !!info.saved; // the saved page is shown beside the draft, to compare: nothing is editable
  const bar = { el: null, status: null, save: null, discard: null, switcher: null, undo: null, redo: null };
  // The changes of the draft that can be undone and done again (see draft.Steps on the server): every change that went
  // into the draft is a step, the typed text until a pause as much as a moved element.
  const steps = { undo: info.undo || 0, redo: info.redo || 0 };
  const DRAFT_DELAY = 800; // ms after the last keystroke before the text goes into the draft

  function dirtyFields() {
    return [...fields.values()].filter((f) => f.get() !== f.orig);
  }
  function refreshBar() {
    if (comparing) return;
    const unsaved = dirtyFields().length;
    if (draft)
      bar.status.textContent = info.stale ? t('Draft – the page was saved since it began') : t('Draft, not saved yet');
    else bar.status.textContent = unsaved ? tn(unsaved, '{n} unsaved change', '{n} unsaved changes') : t('No changes');
    const changes = draft || unsaved > 0;
    bar.el.classList.toggle('dirty', changes);
    bar.save.disabled = !changes;
    bar.discard.disabled = !changes; // nothing to throw away
    // Draft | Saved: once there is a draft (and gone again when the changes were undone)
    if (draft && !bar.switcher) bar.switcher = versionSwitch(false, showVersion);
    if (draft && !bar.switcher.isConnected)
      bar.el.querySelector('.camus-devices, .camus-devslot, .camus-grow').before(bar.switcher);
    if (!draft && bar.switcher) bar.switcher.remove();
    // typed text that is not in the draft yet becomes a step when it is undone; done again after it, nothing can be
    bar.undo.disabled = comparing || (!steps.undo && !unsaved);
    bar.redo.disabled = comparing || !steps.redo || unsaved > 0;
  }

  // A change of the editor: the bar shows it, and the text goes into the draft once the typing pauses.
  let flushTimer = null;
  let held = false; // a conflict waits for the editor's answer: nothing goes into the draft until then
  function changed() {
    refreshBar();
    clearTimeout(flushTimer);
    if (!held && dirtyFields().length) flushTimer = setTimeout(() => flush(), DRAFT_DELAY);
  }
  function reloadAs(saved) {
    const target = viewUrl(saved);
    if (target === location.pathname + location.search + location.hash) location.reload();
    else location.href = target;
  }

  // Sends the typed text into the editor's draft of the page, and with it the chosen values (entries of "set"). True
  // when it arrived; on a conflict the dialog offers to send it anyway (retry).
  async function sendText(force, retry, values) {
    const sent = dirtyFields().map((f) => ({ f, value: f.get() }));
    const set = [...sent.map(({ f, value }) => ({ path: f.path, value })), ...(values || [])];
    if (!set.length) return true;
    bar.status.textContent = t('Updating the draft …');
    const body = { version: force ? '' : version, set, draft: true };
    // kept over a version somebody else saved meanwhile, before there was a draft: what the typed fields were, so that
    // whoever saved that version hears what of it is lost once the draft is saved (see overwritten.go)
    if (force && !draft)
      body.was = sent
        .filter(({ f }) => f.orig !== undefined && f.orig !== null)
        .map(({ f }) => ({ path: f.path, value: f.orig }));
    let res, data;
    try {
      res = await fetch(apiPath(), {
        method: 'PATCH',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      data = await res.json().catch(() => ({}));
    } catch {
      toast(t('No connection to the server.'), true);
      refreshBar();
      return false;
    }
    if (res.status === 409) {
      held = true;
      refreshBar();
      dialog(
        t('Someone was faster'),
        data.conflict === 'draft'
          ? t(
              'Your draft of this page was changed in another window. If you go on, your changes overwrite it only in the fields you edited.',
            )
          : changedBy(data.by, false) +
              ' ' +
              t('If you go on, your changes overwrite theirs only in the fields you edited.'),
        [
          { label: t('Cancel') },
          {
            label: t('Reload (discard my changes)'),
            run: () => {
              held = false;
              dirtyFields().forEach((f) => {
                f.orig = f.get();
              });
              location.reload();
            },
          },
          {
            label: t('Keep my changes'),
            primary: true,
            run: () => {
              held = false;
              retry();
            },
          },
        ],
      );
      return false;
    }
    if (!res.ok) {
      toast(t('Cannot save: {error}', { error: data.error || t('Error {status}', { status: res.status }) }), true);
      refreshBar();
      return false;
    }
    version = data.version;
    draft = !!data.draft; // a draft that came back to the saved page is gone
    if (!draft) info.stale = false;
    for (const { f, value } of sent) f.orig = value; // what was typed meanwhile follows with the next one
    steps.undo += 1; // a step, after which nothing undone can be done again
    steps.redo = 0;
    refreshBar();
    checkLater();
    if (data.comments_preserved === false)
      toast(t('Note: comments in the YAML file were lost (the file is written in an unusual way).'), true);
    return true;
  }

  // The typed text goes into the draft, and the page itself stays as it is. The draft keeps it until the page is saved.
  // One request after the other, each on the version the one before it left. then: what to do once it has arrived after
  // a conflict was answered (save, leave the page).
  let queue = Promise.resolve(true);
  function flush(force, then, values) {
    clearTimeout(flushTimer);
    const run = queue.then(() =>
      sendText(
        force,
        () => {
          flush(true, then, values).then((ok) => {
            if (ok && then) then();
          });
        },
        values,
      ),
    );
    queue = run.catch(() => false);
    return run;
  }
  // inTurn(fn): fn, once what is on its way into the draft has arrived, and what is typed meanwhile waits for it. Every
  // request that changes the draft, or makes it the page, goes on the version the one before it left: text typed while
  // a slow save ran went on the version the save replaced, and met itself as a conflict.
  function inTurn(fn) {
    const run = queue.then(fn);
    queue = run.then(
      () => true,
      () => false,
    );
    return run;
  }
  // Leaving a field puts its text into the draft at once (not when the focus only moves on to the dialog of a
  // conflict).
  function leaveField() {
    if (!held && !document.querySelector('.camus-overlay') && dirtyFields().length) flush();
  }

  // The page then shows exactly what the theme renders from it; what was typed while it saved goes into a new draft
  // first (once the save is done, see inTurn), so that the reload keeps it.
  function saved() {
    bar.status.textContent = t('Saved');
    const ev = new CustomEvent('camus:saved', { cancelable: true, detail: { path: info.path, version } });
    document.dispatchEvent(ev);
    if (ev.defaultPrevented) return;
    const show = () => reloadAs(false);
    flush(false, show).then((ok) => ok && show());
  }

  // Saving: the last typed text goes into the draft, then the draft becomes the page. If somebody saved the page since
  // the draft began, the draft would replace that: the editor decides.
  async function save(force) {
    if (comparing) return;
    if (!(await flush(false, () => save(force)))) return;
    if (!draft) {
      refreshBar();
      return;
    } // the changes were undone: nothing to save
    await saveDraft(force);
  }

  // makes the draft the page, in turn with the typed text (see inTurn)
  const saveDraft = (force) => inTurn(() => draftToPage(force));
  async function draftToPage(force) {
    bar.save.disabled = true;
    bar.status.textContent = t('Saving …');
    let res, data;
    try {
      res = await post('/_camus/api/drafts/save', { path: info.path, version, force: !!force });
      data = await res.json().catch(() => ({}));
    } catch {
      toast(t('No connection to the server.'), true);
      refreshBar();
      return;
    }
    if (res.status === 409 && (data.conflict === 'changed' || data.conflict === 'gone')) {
      refreshBar();
      const gone = data.conflict === 'gone';
      dialog(
        t('The page has changed'),
        changedBy(data.by, gone) +
          ' ' +
          (gone
            ? t('If you save your draft, the page is created again.')
            : t(
                'Merge your draft with their changes, or save your draft anyway: then it replaces the whole page and their changes are lost.',
              )),
        [
          { label: t('Cancel') },
          gone ? null : { label: t('Look at the saved page'), run: () => reloadAs(true) },
          { label: t('Save my draft anyway'), run: () => saveDraft(true) },
          gone ? null : { label: t('Merge'), primary: true, run: () => mergeDraft() },
        ].filter(Boolean),
      );
      return;
    }
    if (res.status === 409) {
      // another window changed the draft
      refreshBar();
      dialog(
        t('Someone was faster'),
        t('Your draft of this page was changed in another window. Reload the page to see it.'),
        [{ label: t('Cancel') }, { label: t('Reload'), primary: true, run: () => location.reload() }],
      );
      return;
    }
    if (!res.ok) {
      toast(t('Cannot save: {error}', { error: data.error || t('Error {status}', { status: res.status }) }), true);
      refreshBar();
      return;
    }
    version = data.version;
    draft = false;
    if (bar.switcher) bar.switcher.remove();
    saved();
  }

  // Merges the draft with what was saved since it began (see drafts_merge.go): where the two changed different things,
  // the merge is saved at once; where both changed the same, the editor of the editorial UI asks which to keep.
  const mergeDraft = () => inTurn(mergeNow);
  async function mergeNow() {
    bar.save.disabled = true;
    bar.status.textContent = t('Merging …');
    let res, data;
    try {
      res = await fetch('/_camus/api/drafts/merge?path=' + encodeURIComponent(info.path), {
        credentials: 'same-origin',
      });
      data = await res.json().catch(() => ({}));
      if (res.ok && data.conflicts.length) {
        refreshBar();
        dialog(
          t('Both changed the same'),
          tn(
            data.conflicts.length,
            'Your draft and the saved page changed one field differently: choose in the editor which version it keeps.',
            'Your draft and the saved page changed {n} fields differently: choose in the editor which version each keeps.',
          ),
          [
            { label: t('Cancel') },
            {
              label: t('Open the editor'),
              primary: true,
              run: () => toUI('/_camus/ui/#/edit' + info.path),
            },
          ],
        );
        return;
      }
      if (res.ok) {
        res = await post('/_camus/api/drafts/merge', { path: info.path, state: data.state, choices: {} });
        data = await res.json().catch(() => ({}));
      }
    } catch {
      toast(t('No connection to the server.'), true);
      refreshBar();
      return;
    }
    if (!res.ok) {
      toast(t('Cannot merge: {error}', { error: data.error || t('Error {status}', { status: res.status }) }), true);
      refreshBar();
      return;
    }
    version = data.version;
    draft = false;
    if (bar.switcher) bar.switcher.remove();
    saved();
  }

  // Throws the draft away, and with it the text still on its way into it (leaving the field to click "Discard" sends
  // it). True when it is gone.
  async function dropDraft() {
    clearTimeout(flushTimer);
    held = true; // nothing more goes into the draft
    await queue;
    if (draft) {
      let res, data;
      try {
        res = await post('/_camus/api/drafts/discard', { path: info.path });
        data = await res.json().catch(() => ({}));
      } catch {
        held = false;
        toast(t('No connection to the server.'), true);
        return false;
      }
      if (!res.ok) {
        held = false;
        toast(t('Cannot discard: {error}', { error: data.error || t('Error {status}', { status: res.status }) }), true);
        return false;
      }
    }
    for (const f of fields.values()) f.orig = f.get();
    return true;
  }

  function discard() {
    if (!draft && !dirtyFields().length) return;
    const throwAway = async () => {
      if (await dropDraft()) reloadAs(false);
    };
    dialog(
      draft ? t('Discard the draft?') : t('Discard changes?'),
      draft
        ? t('All changes to this page since it was last saved are lost.')
        : t('All unsaved changes of this page are lost.'),
      [{ label: t('Cancel') }, { label: t('Discard'), danger: true, run: throwAway }],
    );
  }

  // Leaving the page: the typed text goes into the draft, and then the draft waits for the next visit or is thrown
  // away, as the editor chooses (asked unless they always keep drafts). keep: the same page comes back (in the view),
  // at the same place: nothing to ask.
  async function leave(url, keep) {
    const go = () => (keep ? goKeepingPlace(url) : (location.href = url));
    if (!(await flush(false, () => leave(url, keep)))) return;
    if (keep || !draft || keepDrafts) {
      go();
      return;
    }
    const always = h('input', { type: 'checkbox', 'data-field': 'keep-always' });
    dialog(
      t('Keep the draft?'),
      t(
        'Your changes to this page are in a draft and not saved yet. Keep the draft to go on later, here or in the page, or throw it away.',
      ),
      [
        { label: t('Stay') },
        {
          label: t('Discard draft'),
          danger: true,
          run: async () => {
            if (await dropDraft()) go();
          },
        },
        {
          label: t('Keep draft'),
          primary: true,
          run: async () => {
            if (always.checked) await keepAlways();
            go();
          },
        },
      ],
      h('label', { class: 'camus-check' }, always, ' ', t('Always keep my drafts from now on, without asking')),
    );
  }

  // The setting "always keep drafts when leaving", chosen in the question above (it is in the settings of the editorial
  // UI as well).
  async function keepAlways() {
    try {
      const res = await fetch('/_camus/api/me/settings', {
        method: 'PATCH',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ keep_drafts: true }),
      });
      if (res.ok) keepDrafts = true;
    } catch {
      /* the draft is kept anyway; the next time asks again */
    }
  }

  // Undoes the last change of the draft (back), or does the change undone last again: the typed text that is not in the
  // draft yet goes into it first, as a step of its own. The page is then shown anew, as the draft has it now, at the
  // same place.
  async function step(back) {
    if (comparing || held) return;
    if (!(await flush(false, () => step(back)))) return;
    await inTurn(() => takeStep(back));
  }
  async function takeStep(back) {
    if (!(back ? steps.undo : steps.redo)) return;
    bar.status.textContent = back ? t('Undoing …') : t('Doing it again …');
    let res, data;
    try {
      res = await post('/_camus/api/drafts/' + (back ? 'undo' : 'redo'), { path: info.path, version });
      data = await res.json().catch(() => ({}));
    } catch {
      toast(t('No connection to the server.'), true);
      refreshBar();
      return;
    }
    if (res.status === 409 && data.nothing) {
      steps[back ? 'undo' : 'redo'] = 0;
      refreshBar();
      return;
    }
    if (res.status === 409) {
      refreshBar();
      dialog(
        t('Someone was faster'),
        t('Your draft of this page was changed in another window. Reload the page to see it.'),
        [{ label: t('Cancel') }, { label: t('Reload'), primary: true, run: () => location.reload() }],
      );
      return;
    }
    if (!res.ok) {
      toast(
        t('That does not work: {error}', { error: data.error || t('Error {status}', { status: res.status }) }),
        true,
      );
      refreshBar();
      return;
    }
    reloadKeepingPlace(); // the page shows the draft as the step left it
  }
  // Ctrl+Z (⌘Z) undoes, Ctrl+Shift+Z (⌘⇧Z) and Ctrl+Y do again, in the fields of the page as well: there the editor
  // changes more than the browser's own undo knows of. Dialogs and their fields keep the browser's own.
  function stepKey(e) {
    if (!(e.metaKey || e.ctrlKey) || e.altKey || comparing) return;
    const key = e.key.toLowerCase();
    const back = key === 'z' && !e.shiftKey;
    if (!back && !(key === 'z' && e.shiftKey) && !(key === 'y' && !e.shiftKey)) return;
    if (e.target.closest && e.target.closest('.camus-overlay, input, textarea, select')) return;
    e.preventDefault();
    e.stopPropagation();
    step(back);
  }

  // Draft or saved page: the switch is there while there is a draft.
  async function showVersion(showSaved) {
    const go = () => goKeepingPlace(viewUrl(showSaved));
    if (await flush(false, go)) go();
  }

  // ---- Accessibility -----------------------------------------------------------------------------
  // The check of accessibility (js/accessibility.js): the button in the bar counts what it finds in the content of the
  // draft, a moment after the text went into it, and opens the list; a finding in the content leads to its place in
  // the page.
  const a11y = { button: null, count: null, timer: null };
  // the findings of the draft as the server has it, shown on the button; null where the check could not run (the
  // button stays without a number). One check at a time: a click and every pause in the typing join it.
  const checks = window.Camus.accessibility.runner(async () => {
    let report = null;
    try {
      const res = await fetch('/_camus/api/accessibility' + info.path.split('/').map(encodeURIComponent).join('/'), {
        credentials: 'same-origin',
      });
      if (res.ok) report = await res.json();
    } catch {
      /* no number */
    }
    window.Camus.accessibility.show(report, a11y.button, a11y.count);
    // the name of the button holds the number seen on it (on a phone its word gives way to the number alone), for
    // those who speak the names of buttons to the computer (WCAG 2.1, 2.5.3); its title says what the number counts
    const number = a11y.count.hidden ? '' : ' ' + a11y.count.textContent;
    a11y.button.setAttribute('aria-label', t('Accessibility') + number);
    return report;
  });
  // the draft changed on the server: the check after the next pause sees it
  function checkLater() {
    clearTimeout(a11y.timer);
    checks.changed();
    if (a11y.button) a11y.timer = setTimeout(checkNow, 1500);
  }
  function checkNow() {
    clearTimeout(a11y.timer);
    return checks.now();
  }
  // accessibilityDialog checks the page as the draft has it, saving what is typed first, and lists what the check
  // finds; a finding picked leads to its place in the page. The list comes once, however often the button is clicked
  // while it is on its way (slow storage takes seconds).
  async function accessibilityDialog() {
    const { accessibility } = window.Camus;
    if (accessibility.isBusy(a11y.button)) return;
    const report = await accessibility.busy(a11y.button, 'camus-spinner', async () => {
      if (dirtyFields().length && !(await flush())) return undefined;
      return checkNow();
    });
    if (report === undefined) return; // what was typed could not go into the draft, which says why
    if (!report) {
      toast(t('The check of accessibility could not run.'), true);
      return;
    }
    let close = null;
    const list = report.checked
      ? accessibility.list(report.findings, {
          onPick: (finding) => {
            close();
            showFinding(finding);
          },
        })
      : null;
    close = dialog(t('Accessibility'), accessibility.intro(report), [{ label: t('Close'), primary: true }], list);
  }
  // Leads to where a finding lies in the page, marked for a moment.
  function showFinding(finding) {
    const place = placeOfFinding(finding);
    if (!place) return;
    if (place.scrollIntoView) place.scrollIntoView({ block: 'center', behavior: 'smooth' });
    // one mark at a time; on the same place it starts anew
    for (const marked of document.querySelectorAll('.camus-a11y-flash')) marked.classList.remove('camus-a11y-flash');
    void place.offsetWidth;
    place.classList.add('camus-a11y-flash');
    setTimeout(() => place.classList.remove('camus-a11y-flash'), 2000);
    if (place.isContentEditable) place.focus({ preventScroll: true });
  }
  // Where a finding lies in the page: its field, else the content element it lies in, else the field around it
  // ("fields.gallery" for "fields.gallery.0").
  function placeOfFinding(finding) {
    const marked = (attribute, value) =>
      [...document.querySelectorAll('[' + attribute + ']')].find((node) => node.getAttribute(attribute) === value);
    const field = finding.field || '';
    let place = field && marked('data-camus-field', field);
    let element = finding.element || '';
    while (!place && element) {
      place = marked('data-camus-element', element);
      const outer = element.replace(/\.columns\.\d+\.elements\.\d+$/, ''); // the columns it lies in
      element = outer === element ? '' : outer;
    }
    for (let around = field; !place && around.includes('.');) {
      around = around.slice(0, around.lastIndexOf('.'));
      place = marked('data-camus-field', around);
    }
    return place || null;
  }

  function buildBar() {
    bar.status = h(
      'span',
      { class: 'camus-status', role: 'status' },
      comparing ? t('The saved page – your draft is unchanged') : t('No changes'),
    );
    bar.save = h(
      'button',
      { type: 'button', class: 'camus-btn primary', disabled: true, onclick: () => save(false) },
      t('Save'),
    );
    bar.discard = h(
      'button',
      { type: 'button', class: 'camus-btn text', disabled: !draft, onclick: discard },
      t('Discard'),
    );
    const exit = h(
      'button',
      {
        type: 'button',
        class: 'camus-btn',
        title: t('Look at the page without the editing bar'),
        onclick: () =>
          leave('/_camus/edit?mode=off&to=' + encodeURIComponent(location.pathname + location.search), true),
      },
      icon('visibility'),
      h('span', { class: 'camus-long' }, t('View without editing')),
      h('span', { class: 'camus-short' }, t('Just view')),
    );
    const mac = /Mac|iPhone|iPad/.test(navigator.platform);
    bar.undo = h(
      'button',
      {
        type: 'button',
        class: 'camus-iconbtn',
        title: t('Undo a step') + (mac ? ' (⌘Z)' : ' (Ctrl+Z)'),
        'aria-label': t('Undo a step'),
        disabled: true,
        onclick: () => step(true),
      },
      icon('undo'),
    );
    bar.redo = h(
      'button',
      {
        type: 'button',
        class: 'camus-iconbtn',
        title: t('Redo a step') + (mac ? ' (⇧⌘Z)' : ' (Ctrl+Y)'),
        'aria-label': t('Redo a step'),
        disabled: true,
        onclick: () => step(false),
      },
      icon('redo'),
    );
    if (!comparing) document.addEventListener('keydown', stepKey, true);
    if (!comparing) {
      a11y.count = h('span', { class: 'camus-a11y-count', hidden: true });
      a11y.button = h(
        'button',
        {
          type: 'button',
          class: 'camus-btn',
          'data-act': 'accessibility',
          'aria-label': t('Accessibility'),
          title: t('What keeps people with disabilities from using the page'),
          onclick: accessibilityDialog,
        },
        icon('accessibility'),
        h('span', { class: 'camus-long' }, t('Accessibility')),
        ' ', // the word and the number are two (in its name too); the bar lays them out with a gap
        a11y.count,
      );
    }
    bar.switcher = draft ? versionSwitch(comparing, showVersion) : null;
    // The state stands below the title, so that one row holds the switches and the buttons as well. On narrow screens
    // the buttons form a second row, and on a phone the title, the long labels and the devices give way (inline.css).
    // In the frame of the device view the bar stands below the frame (inline/devices.js).
    bar.el = h(
      'div',
      { class: 'camus-bar', role: 'region', 'aria-label': t('Direct editing'), lang: LANG },
      h(
        'div',
        { class: 'camus-head' },
        icon('edit'),
        h(
          'div',
          { class: 'camus-heading' },
          h('strong', { class: 'camus-title camus-long' }, t('Direct editing')),
          bar.status,
        ),
      ),
      bar.switcher,
      deviceSwitch(),
      h('span', { class: 'camus-grow' }),
      h(
        'div',
        { class: 'camus-actions' },
        a11y.button,
        comparing ? null : [bar.undo, bar.redo],
        bar.discard,
        comparing ? null : bar.save,
        exit,
      ),
    );
    showBar(bar.el);
    document.body.classList.add('camus-editing');
    if (a11y.button) checkNow();
  }

  Object.assign(E, {
    bar,
    buildBar,
    changed,
    comparing,
    dirtyFields,
    fields,
    flush,
    getVersion,
    hasDraft,
    inTurn,
    keepsDrafts,
    leave,
    leaveField,
    refreshBar,
    save,
    setKeepDrafts,
    setVersion,
  });
})();
