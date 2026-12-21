// History of a page: its states, newest first: the releases in which it came, changed or went, above them a state that
// waits for an approval, and between them, where the server keeps their contents, the states it was saved in (see
// history_api.go); and what changed between two of them, or between one of them and the working state: field by field
// with the names the schema gives them, line by line in the YAML, or side by side (see compare.js).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, baseName, clear, compare, fmtDate, h, icon, state, t } = C;
  C.views = C.views || {};

  const KIND = {
    added: ['added', t('New')],
    modified: ['modified', t('Changed')],
    deleted: ['deleted', t('Deleted')],
  };
  // The working state as it relates to the live one (FileHistory.working): what it says, and its chip from KIND.
  const WORKING = {
    same: [t('Unchanged since it was published')],
    modified: [t('Changed since it was published'), 'modified'],
    added: [t('New, not published yet'), 'added'],
    deleted: [t('Deleted, but still live'), 'deleted'],
    absent: [t('Deleted, and no longer live'), 'deleted'],
  };
  // The page is missing in this state: deleted in a release, or not in the working tree.
  const gone = (item) => item.kind === 'deleted' || item.kind === 'absent';

  // withState: a save to compare the working state with at first (the SHA-256 of what it saved), such as the version
  // somebody saved over (see overwritten.go).
  async function historyView(root, { path, from, withState }) {
    let history;
    try {
      history = await api.history(path);
    } catch (e) {
      root.append(h('div', { class: 'banner error' }, api.message(e)));
      return;
    }
    // The states to choose from, newest first: the working state (also where it is as live: compared with the live
    // one it then shows no differences), the releases that wait for an approval, then the releases that changed the
    // page and the saves, by their time.
    const saves = history.saves || [];
    const items = [
      { working: true, kind: history.working, submitted: history.submitted },
      ...history.versions.filter((version) => version.pending).map((version) => ({ ...version })),
      ...timeline(
        history.versions.filter((version) => !version.pending),
        saves,
      ),
    ];
    // What a state is compared with at first: the working state and a state that waits for an approval with the live
    // one (their labels say how they differ from it), any other with the one before it.
    const liveItem = items.find((item) => item.live);
    const baseOf = (item) =>
      (item.working || item.pending) && liveItem && liveItem !== item
        ? liveItem
        : items[items.indexOf(item) + 1] || null;
    const docs = new Map(); // item → the page in that state (null where it is missing)
    const docOf = (item) => {
      if (!docs.has(item))
        docs.set(
          item,
          gone(item)
            ? Promise.resolve(null)
            : item.working
              ? api.model(path)
              : item.saved
                ? api.savedModel(item.state, path)
                : api.releaseModel(item.release, path),
        );
      return docs.get(item);
    };
    const site = state.sites.find((s) => s.root && path.startsWith(s.root + '/'));
    const latest = items.find((item) => !gone(item));
    const latestDoc = latest ? await docOf(latest).catch(() => null) : null;
    const name = (latestDoc && latestDoc.title) || baseName(path);
    const inWorkingTree = history.working !== 'deleted' && history.working !== 'absent';
    const back = backLink(from, path, inWorkingTree);

    root.append(
      h(
        'div',
        { class: 'page-head' },
        h(
          'div',
          { class: 'grow' },
          back ? h('nav', { class: 'breadcrumbs' }, back) : null,
          h('h1', {}, t('History of “{page}”', { page: name })),
          h('p', { class: 'muted' }, h('code', {}, path)),
        ),
      ),
    );
    if (!history.versions.length && !saves.length) {
      const keeps = state.me && state.me.saves;
      root.append(
        h(
          'div',
          { class: 'empty' },
          h('p', {}, t('This page has not been published yet.')),
          h(
            'p',
            { class: 'muted' },
            keeps
              ? t('Its history begins when it is saved or published.')
              : t('Its history begins with the first release that holds it.'),
          ),
        ),
      );
      return;
    }

    const list = h('ul', { class: 'history-versions', 'aria-label': t('Versions') });
    const shownPane = h('section', { class: 'history-compare', 'aria-live': 'polite' });
    const layout = h('div', { class: 'history' }, list, shownPane);
    root.append(
      layout,
      ...(history.truncated ? [h('p', { class: 'muted' }, t('… older versions are not listed.'))] : []),
    );

    let chosen = items[0];
    let base = baseOf(chosen); // what the chosen state is compared with
    const asked = withState && items.find((item) => item.saved && item.state === withState);
    if (asked && asked !== chosen) base = asked;
    let mode = 'fields';
    let ignoreFormat = true; // the YAML as the form writes it (see compare.js)
    let draws = 0;

    function drawList() {
      clear(list).append(
        ...items.map((item) =>
          h(
            'li',
            {},
            h(
              'button',
              {
                type: 'button',
                class: ['history-version', item.saved ? 'saved' : null],
                'aria-pressed': String(item === chosen),
                'data-release': stateOf(item),
                onclick: () => {
                  chosen = item;
                  base = baseOf(item);
                  drawList();
                  drawCompare();
                },
              },
              versionLabel(item),
            ),
          ),
        ),
      );
    }

    async function drawCompare() {
      const my = ++draws;
      // side by side the pages get the whole width: the versions move above them
      layout.classList.toggle('visual', mode === 'visual');
      root.classList.toggle('wide', mode === 'visual');
      clear(shownPane).append(h('p', { class: 'muted' }, t('Loading …')));
      let shown;
      try {
        shown = await comparison();
      } catch (e) {
        if (my === draws) clear(shownPane).append(h('div', { class: 'banner error' }, api.message(e)));
        return;
      }
      if (my === draws) clear(shownPane).append(compareHead(), ...shown); // else something else was chosen meanwhile
    }

    // What the chosen state differs in from the one it is compared with, shown the chosen way.
    async function comparison() {
      const [after, before] = await Promise.all([docOf(chosen), base ? docOf(base) : null]);
      return compare.page({
        before,
        after,
        site,
        mode,
        ignoreFormat,
        sides: [sideOf(site, base, before), sideOf(site, chosen, after)],
      });
    }

    // What is compared with what, the choice of the older state, and how: fields, YAML or the pages side by side.
    function compareHead() {
      const older = items.slice(items.indexOf(chosen) + 1);
      const select = h(
        'select',
        {
          'aria-label': t('Compare with'),
          onchange: (e) => {
            base = e.target.value === '' ? null : older[Number(e.target.value)];
            drawCompare();
          },
        },
        ...older.map((item, i) => h('option', { value: String(i), selected: item === base }, plainLabel(item))),
        h('option', { value: '', selected: !base }, t('nothing (the page as a whole)')),
      );
      return h(
        'div',
        { class: 'history-compare-head' },
        h('h2', {}, plainLabel(chosen)),
        h('label', { class: 'row' }, t('Compared with'), ' ', select),
        compare.controls({
          mode,
          ignoreFormat,
          onMode: (id) => {
            mode = id;
            drawCompare();
          },
          onIgnoreFormat: (ignore) => {
            ignoreFormat = ignore;
            drawCompare();
          },
        }),
      );
    }

    drawList();
    drawCompare();
  }

  // Back to where the history was opened from: the content list (in its folder), the changes or the editor. Opened as
  // it is, back to the editor of the page while it is in the working tree.
  function backLink(from, path, inWorkingTree) {
    const views = [
      [/^#\/content(\/|$)/, t('Back to the content')],
      [/^#\/changes$/, t('Back to the changes')],
      [/^#\/edit\//, t('Back to the editor')],
    ];
    const view = from && views.find(([re]) => re.test(from));
    if (view) return h('a', { href: from }, icon('arrow-back'), view[1]);
    return inWorkingTree ? h('a', { href: '#/edit' + path }, icon('arrow-back'), t('Back to the editor')) : null;
  }

  // ---- The states --------------------------------------------------------------------------------------------------

  // The releases that changed the page and its saves, newest first: a save comes below the release made after it.
  function timeline(versions, saves) {
    const at = (item) => Date.parse(item.saved ? item.saved_at : item.created_at);
    const states = [...versions.map((version) => ({ ...version })), ...saves.map((save) => ({ ...save, saved: true }))];
    return states.sort((a, b) => at(b) - at(a));
  }
  // What names a state: the release, "saved:" and the SHA-256 of what was saved, or the working state.
  const stateOf = (item) => item.release || (item.saved ? 'saved:' + item.state : 'working');

  function versionLabel(item) {
    if (item.saved)
      return [
        h('strong', {}, fmtDate(item.saved_at)),
        h('small', { class: 'muted' }, item.user ? t('Saved by {user}', { user: item.user }) : t('Saved')),
        item.kind === 'added'
          ? h('span', { class: 'row' }, h('span', { class: ['chip', KIND.added[0]] }, KIND.added[1]))
          : null,
      ];
    if (item.working) {
      const [says, kind] = WORKING[item.kind];
      return [
        h('strong', {}, t('Working state')),
        h('small', { class: 'muted' }, says),
        kind || item.submitted
          ? h(
              'span',
              { class: 'row' },
              kind ? h('span', { class: ['chip', KIND[kind][0]] }, KIND[kind][1]) : null,
              item.submitted ? h('span', { class: 'chip draft' }, t('submitted')) : null,
            )
          : null,
      ];
    }
    return [
      h('strong', {}, fmtDate(item.created_at)),
      h('small', { class: 'muted' }, [item.author, item.message].filter(Boolean).join(' · ') || item.release),
      h(
        'span',
        { class: 'row' },
        h('span', { class: ['chip', KIND[item.kind][0]] }, KIND[item.kind][1]),
        item.live ? h('span', { class: 'chip ok' }, t('live')) : null,
        item.pending ? h('span', { class: 'chip draft' }, t('waits for approval')) : null,
      ),
    ];
  }
  const plainLabel = (item) =>
    item.working
      ? t('Working state')
      : item.saved
        ? item.user
          ? t('Saved on {date} by {user}', { date: fmtDate(item.saved_at), user: item.user })
          : t('Saved on {date}', { date: fmtDate(item.saved_at) })
        : item.pending
          ? t('Submitted on {date}, waits for approval', { date: fmtDate(item.created_at) })
          : t('Release of {date}', { date: fmtDate(item.created_at) }) + (item.live ? ' (' + t('live') + ')' : '');

  // A side of the pages side by side (see compare.sideBySide): the page in the state item, or why there is nothing to
  // show.
  function sideOf(site, item, doc) {
    const url = item && doc && doc.url && site ? previewURL(site, item, doc.url) : null;
    let reason = null;
    if (!item) reason = t('Nothing to compare with.');
    else if (!doc) reason = t('The page does not exist in this state.');
    else if (!url) reason = t('The page has no address of its own: there is nothing to show.');
    return {
      caption: item ? plainLabel(item) : t('nothing (the page as a whole)'),
      url,
      reason,
      state: item ? stateOf(item) : 'nothing',
    };
  }
  // The working state is the saved page (not a draft of it); a save shows the page as it saved it, among the other
  // pages as they are; a release shows the page as it holds it.
  const previewURL = (site, item, publicPath) =>
    item.working
      ? api.previewURL(site.name, publicPath, 'camus-view=plain')
      : item.saved
        ? api.previewURL(site.name, publicPath, 'camus-view=plain&camus-state=' + encodeURIComponent(item.state))
        : api.releasePreviewURL(item.release, site.name, publicPath);

  C.views.history = historyView;
})();
