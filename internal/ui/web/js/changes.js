// The changes of the working tree or of a release, as rows and counts: the views "Changes" and "Releases" show them.
(function () {
  'use strict';
  const C = window.Camus;
  const { baseName, fmtDate, h, restore, state, t, tn } = C;

  const KIND = {
    added: ['+', t('New'), 'added'],
    modified: ['~', t('Changed'), 'modified'],
    deleted: ['−', t('Deleted'), 'deleted'],
  };

  // the numbers of new, changed and deleted files, as chips; unseen: the changes in hidden parts of a site the user
  // does not see, which the comparison leaves out (see publish.Diff.Unseen)
  function countChips(counts, unseen) {
    return h(
      'span',
      { class: 'counts' },
      counts.added ? h('span', { class: 'chip added' }, t('+{n} new', { n: counts.added })) : null,
      counts.modified ? h('span', { class: 'chip modified' }, t('~{n} changed', { n: counts.modified })) : null,
      counts.deleted ? h('span', { class: 'chip deleted' }, t('−{n} deleted', { n: counts.deleted })) : null,
      unseen
        ? h('span', { class: 'chip', 'data-info': 'unseen' }, tn(unseen, '{n} you do not see', '{n} you do not see'))
        : null,
    );
  }

  // The metadata of a file or folder (".../_meta/x.jpg.yaml", ".../_meta/_folder.yaml") are named after what they
  // describe.
  const metaSubject = (p) => p.replace(/\/_meta\/_folder\.yaml$/, '').replace(/\/_meta\/([^/]+)\.ya?ml$/, '/$1');

  // What kind of file a change is, as a chip (nothing for a plain file).
  const TYPES = {
    model: t('Page'),
    meta: t('Metadata'),
    theme: t('Theme'),
    extension: t('Extension'),
    language: t('Language pack'),
  };
  const typeChip = (change) => (TYPES[change.type] ? h('span', { class: 'chip' }, TYPES[change.type]) : null);

  // A change of the working tree that waits for approval, or for its time: as it was submitted, or changed since.
  function pendingChip(change) {
    if (!change.pending) return null;
    if (change.pending_changed)
      return h('span', { class: 'chip modified', 'data-info': 'pending-changed' }, t('changed since it was submitted'));
    if (change.scheduled)
      return h(
        'span',
        { class: 'chip draft', 'data-info': 'scheduled' },
        t('goes live on {time}', { time: fmtDate(change.live_at) }),
      );
    return h(
      'span',
      { class: 'chip draft', 'data-info': 'pending' },
      change.live_at ? t('waits for approval, for {time}', { time: fmtDate(change.live_at) }) : t('waits for approval'),
    );
  }

  // A change of the working tree that a release being prepared takes live (see publish/prepare.go): as it is, or in an
  // earlier state, published before it changed again.
  const goingLive = (change) => !!change.preparing && !change.preparing_changed;
  function preparingChip(change) {
    if (!change.preparing) return null;
    return change.preparing_changed
      ? h('span', { class: 'chip modified', 'data-info': 'going-live-changed' }, t('changed since it was published'))
      : h('span', { class: 'chip draft', 'data-info': 'going-live' }, t('being published'));
  }

  // What a change is called: the title of a page, the name of a file (the metadata of a file or folder by what they
  // describe).
  const changeName = (change) =>
    change.title || baseName(change.type === 'meta' ? metaSubject(change.path) : change.path);
  // the badge of what kind of change it is (+, ~, −)
  function kindBadge(change) {
    const [sym, label, cls] = KIND[change.kind];
    return h('span', { class: ['badge', cls], title: label }, sym);
  }

  // The site a change lies in (null for a theme, an extension …).
  const siteOfChange = (change) =>
    change.scope && change.scope.startsWith('site:')
      ? state.sites.find((s) => s.name === change.scope.slice('site:'.length)) || null
      : null;
  // Where a change lies, as an editor knows it: a page by its address on the site, a file by its path in the site; the
  // path of the file outside a site.
  function whereOf(change) {
    if (change.url) return change.url;
    const site = siteOfChange(change);
    return site && site.root && change.path.startsWith(site.root + '/')
      ? change.path.slice(site.root.length + 1)
      : change.path;
  }
  // FIELDS_SHOWN: the fields a row names of a changed page; the others it counts.
  const FIELDS_SHOWN = 4;
  // What changed in a page, by the names of its form ("Changed: Title, Text"), where the list says (see NameFields).
  function fieldsLine(change) {
    if (!change.fields || !change.fields.length || !C.compare) return null;
    const names = C.compare.fieldNames(change.fields, change.page_type, siteOfChange(change));
    if (!names.length) return null;
    const shown = names.slice(0, FIELDS_SHOWN).join(', ');
    const more = names.length - FIELDS_SHOWN;
    return h(
      'small',
      { class: 'muted change-fields', 'data-info': 'fields' },
      more > 0
        ? tn(more, 'Changed: {fields} and {n} more', 'Changed: {fields} and {n} more', { fields: shown })
        : t('Changed: {fields}', { fields: shown }),
    );
  }

  // A row of the list of changes. opts.restoreFrom: the release from which deleted files can be brought back (the
  // state that is live). opts.history: a changed or deleted page links to its history. opts.href(change): where its
  // name leads (otherwise a page that is there to the editor). opts.box: the box that chooses it for publishing, in
  // front. opts.note: a chip after its kind (who else wrote it, see ownChoice).
  function changeRow(change, opts) {
    const options = opts || {};
    const name = changeName(change);
    const href = options.href
      ? options.href(change)
      : change.type === 'model' && change.kind !== 'deleted'
        ? '#/edit' + change.path
        : null;
    return h(
      'li',
      { class: 'change', 'data-path': change.path },
      options.box || null,
      kindBadge(change),
      h(
        'span',
        { class: 'grow' },
        href ? h('a', { href }, name) : h('span', {}, name),
        h('small', { class: 'muted' }, ' ', whereOf(change)),
        fieldsLine(change),
      ),
      typeChip(change),
      options.note || null,
      preparingChip(change),
      pendingChip(change),
      options.history && change.type === 'model' && change.kind !== 'added'
        ? h(
            'a',
            {
              class: 'btn small',
              href: '#/history' + change.path,
              'data-act': 'history',
              title: t('The published states of this page'),
            },
            t('History'),
          )
        : null,
      // what is on its way live is not undone from the live state, which it is about to replace
      options.restoreFrom && change.kind === 'deleted' && !goingLive(change)
        ? h(
            'button',
            {
              type: 'button',
              class: 'btn small',
              title: t('Restore from the live state'),
              onclick: () =>
                restore.flow({
                  release: opts.restoreFrom,
                  path: change.path,
                  label: change.title || baseName(change.path),
                  onDone: opts.onDone,
                }),
            },
            t('Restore'),
          )
        : null,
      options.restoreFrom && change.kind === 'modified' && !goingLive(change)
        ? h(
            'button',
            {
              type: 'button',
              class: 'btn small',
              'data-act': 'revert',
              title: t('Undo my changes: reset to the live state'),
              onclick: () =>
                restore.flow({
                  release: opts.restoreFrom,
                  path: change.path,
                  label: change.title || baseName(change.path),
                  revert: true,
                  onDone: opts.onDone,
                }),
            },
            t('Undo'),
          )
        : null,
    );
  }

  // The changes the user wrote (user: their name; the list asked with authors=true, see publish.NameAuthors), as a list
  // to choose from for publishing them together: in the editor (publish-page.js) and under "Changes", "Only mine". One
  // that holds the work of others as well, or of somebody nobody can name (a change from outside Camus), starts
  // unticked and says so: publishing it takes that work live too. So does one that waits for approval as it is, or is
  // being published: it is on its way already. selection() gives the paths ticked, null for none.
  function ownChoice(changes, user) {
    const rows = changes
      .filter((change) => (change.authors || []).includes(user))
      .map((change) => {
        const others = change.authors.filter((name) => name !== user).join(', ');
        const unknown = !!change.authors_unknown;
        const mixed = !!others || unknown;
        const settled = goingLive(change) || (!!change.pending && !change.pending_changed);
        const box = h('input', { type: 'checkbox', checked: !mixed && !settled, 'aria-label': changeName(change) });
        const note = mixed
          ? h(
              'span',
              { class: 'chip modified', 'data-info': 'others' },
              others && unknown
                ? t('also by {names} and from outside Camus', { names: others })
                : others
                  ? t('also by {names}', { names: others })
                  : t('also changed outside Camus'),
            )
          : null;
        return { change, box, el: changeRow(change, { box, note }) };
      });
    return {
      count: rows.length,
      rows,
      el: h(
        'ul',
        { class: 'changes own-changes' },
        rows.map((row) => row.el),
      ),
      selection() {
        const paths = rows.filter((row) => row.box.checked).map((row) => row.change.path);
        return paths.length ? { paths, with_files: true } : null;
      },
      // the scopes of the changes ticked (a site, the library …), for who publishes them
      scopes: () => [...new Set(rows.filter((row) => row.box.checked).map((row) => row.change.scope))],
    };
  }

  // NOTE_NAMES: the pages, themes and extensions a suggested note names in each kind of change; it counts the others.
  const NOTE_NAMES = 3;
  // What a note calls a change: a theme, an extension or a language pack by its name; the navigation, the settings
  // and the not-found page of a site by what they are; a page by its title, else by its name.
  function noteName(change) {
    const [scope, name] = (change.scope || '').split(':');
    if (change.type === 'theme' && scope === 'theme') return t('Theme {name}', { name });
    if (change.type === 'extension' && scope === 'extension') return t('Extension {name}', { name });
    if (change.type === 'language' && scope === 'language') return t('Language pack {name}', { name });
    const file = baseName(change.path);
    if (/^_navigation\.ya?ml$/.test(file)) return t('Navigation');
    if (/^_site\.ya?ml$/.test(file)) return t('Site settings');
    if (file === '_404.yaml') return t('Not-found page');
    return changeName(change);
  }

  // noteOf suggests the note of a release (see view-changes.js) from the changes it makes: by kind, the pages by
  // their titles, the themes and extensions by their names, the files counted (a file and its details as one), as
  // "New: Concert in May, 2 files · Changed: Home". truncated: the list holds only some of the changes ("…" at the
  // end). "" for none.
  function noteOf(changes, truncated) {
    const kinds = [
      ['added', (items) => t('New: {items}', { items })],
      ['modified', (items) => t('Changed: {items}', { items })],
      ['deleted', (items) => t('Deleted: {items}', { items })],
    ];
    const parts = [];
    for (const [kind, line] of kinds) {
      const names = [];
      const files = new Set();
      for (const change of changes) {
        if (change.kind !== kind) continue;
        const named = change.type !== 'file' && change.type !== 'meta';
        if (!named) files.add(change.type === 'meta' ? metaSubject(change.path) : change.path);
        else if (!names.includes(noteName(change))) names.push(noteName(change));
      }
      const items = [];
      if (names.length > NOTE_NAMES)
        items.push(
          tn(names.length - NOTE_NAMES, '{names} and {n} more', '{names} and {n} more', {
            names: names.slice(0, NOTE_NAMES).join(', '),
          }),
        );
      else items.push(...names);
      if (files.size) items.push(tn(files.size, '{n} file', '{n} files'));
      if (items.length) parts.push(line(items.join(', ')));
    }
    return parts.join(' · ') + (parts.length && truncated ? ' …' : '');
  }

  Object.assign(C, { changeName, changeRow, countChips, kindBadge, noteOf, ownChoice, typeChip });
})();
