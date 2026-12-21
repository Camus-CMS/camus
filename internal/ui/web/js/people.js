// People: who has a part in something, named, in groups or with roles (users, groups, roles): the members, managers and
// reviewers of a workspace (view-workspaces.js), the managers and editors of a site (view-sites.js). A field shows them
// as chips; they are chosen in a dialog from the people and roles Camus knows (GET /people: the accounts of the
// built-in login, who appears in a task, the roles there are) and the groups (GET /groups). A name Camus does not know
// yet, say of somebody who signs in through a gateway, can be added all the same.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, debounce, h, icon, t, ui } = C;

  const KINDS = ['users', 'groups', 'roles'];
  const GLYPH = { users: 'account', groups: 'people', roles: 'lock' };
  const ONE = { users: 'user', groups: 'group', roles: 'role' }; // in data-who and data-pick: "user:ada"
  const tabLabel = (kind) => ({ users: t('People'), groups: t('Groups'), roles: t('Roles') })[kind];

  // whether somebody is named (users, groups, roles)
  const anybody = (who) => KINDS.some((kind) => ((who || {})[kind] || []).length > 0);
  const words = (text) =>
    text
      .split(/[\s,]+/)
      .map((x) => x.trim())
      .filter(Boolean);
  const copy = (who) => Object.fromEntries(KINDS.map((kind) => [kind, [...((who || {})[kind] || [])]]));

  // Who can be chosen: {users: [{name, label}], groups: [{name, label}], roles: [{name, label}]}, loaded once in a
  // while. What cannot be loaded is not offered (the names can still be typed).
  let cached = null;
  function directory() {
    if (cached && Date.now() - cached.at < 30000) return cached.promise;
    const promise = Promise.all([
      api.people().catch(() => ({ people: [], roles: [] })),
      api.groups().catch(() => []),
    ]).then(([known, groups]) => ({
      users: (known.people || []).map((p) => ({ name: p.name, label: p.display || '' })),
      groups: (groups || []).map((g) => ({ name: g.name, label: g.title || '' })),
      roles: (known.roles || []).map((name) => ({ name, label: '' })),
    }));
    cached = { at: Date.now(), promise };
    return promise;
  }
  const labelOf = (known, kind, name) => {
    const entry = known && known[kind].find((x) => x.name === name);
    return entry && entry.label ? entry.label : name;
  };

  // choose(current, title) → the people chosen ({users, groups, roles}) or null: a dialog with a tab for each kind, a
  // search over the names, and a check box for each; a name that is not there is added as typed.
  async function choose(current, title) {
    const known = await directory();
    const chosen = copy(current);
    let tab = 'users';
    let query = '';
    const tabs = h('div', { class: 'tabs', role: 'tablist' });
    const list = h('div', { class: 'picker-list people-list', role: 'group' });
    const search = h('input', {
      type: 'search',
      placeholder: t('Search or type a name …'),
      'aria-label': t('Search'),
      autocomplete: 'off',
      spellcheck: 'false',
      autocapitalize: 'none',
      oninput: debounce((e) => {
        query = e.target.value.trim();
        draw();
      }, 100),
      onkeydown: (e) => {
        if (e.key !== 'Enter') return;
        e.preventDefault();
        add();
      },
    });
    // the name typed, as a name: no spaces or commas
    const typed = () => words(query).join('-');
    function add() {
      query = search.value.trim(); // Enter can come before the search caught up
      const name = typed();
      if (!name) return;
      if (!chosen[tab].includes(name)) chosen[tab].push(name);
      query = '';
      search.value = '';
      draw();
      search.focus();
    }
    function draw() {
      clear(tabs);
      for (const kind of KINDS)
        tabs.append(
          h(
            'button',
            {
              type: 'button',
              role: 'tab',
              class: ['tab', tab === kind && 'active'],
              'aria-selected': String(tab === kind),
              'data-tab': kind,
              onclick: () => {
                tab = kind;
                draw();
              },
            },
            icon(GLYPH[kind]),
            tabLabel(kind),
            chosen[kind].length ? ' (' + chosen[kind].length + ')' : '',
          ),
        );
      clear(list);
      const names = [...new Set([...known[tab].map((x) => x.name), ...chosen[tab]])];
      const needle = query.toLowerCase();
      const shown = names
        .filter((name) => !needle || (name + ' ' + labelOf(known, tab, name)).toLowerCase().includes(needle))
        .sort((a, b) => labelOf(known, tab, a).localeCompare(labelOf(known, tab, b)));
      for (const name of shown) {
        const label = labelOf(known, tab, name);
        list.append(
          h(
            'label',
            { class: 'check picker-item' },
            h('input', {
              type: 'checkbox',
              checked: chosen[tab].includes(name),
              'data-pick': ONE[tab] + ':' + name,
              onchange: (e) => {
                chosen[tab] = e.target.checked ? [...chosen[tab], name] : chosen[tab].filter((x) => x !== name);
                draw();
              },
            }),
            icon(GLYPH[tab]),
            h('span', { class: 'grow' }, h('strong', {}, label), label !== name ? h('small', {}, ' ', name) : null),
          ),
        );
      }
      const name = typed();
      if (name && !names.includes(name))
        list.append(
          h(
            'button',
            { type: 'button', class: 'picker-item', 'data-act': 'add-typed', onclick: add },
            icon('add'),
            h('span', { class: 'grow' }, t('Add “{name}”', { name })),
          ),
        );
      if (!list.children.length)
        list.append(
          h(
            'p',
            { class: 'muted' },
            {
              users: t('Camus knows nobody yet: type a user name.'),
              groups: t('There are no groups yet: type the name of one.'),
              roles: t('Type the name of a role.'),
            }[tab],
          ),
        );
    }
    draw();
    const dlg = ui.modal({
      title,
      wide: true,
      content: [tabs, search, list],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(null) },
        { label: t('Apply'), kind: 'primary', onClick: (close) => close(chosen) },
      ],
    });
    search.focus();
    return dlg.closed;
  }

  // field(kind, people, {label, hint, title}) → {el, value()}: who has a task (kind: members, manager, reviewer,
  // editor), as chips that can be taken away, and a button that opens the dialog to choose them.
  function field(kind, people, { label, hint, title }) {
    let current = copy(people);
    let known = null;
    const chips = h('div', { class: 'chosen' });
    function draw() {
      clear(chips);
      for (const which of KINDS)
        for (const name of current[which]) {
          const shown = labelOf(known, which, name);
          chips.append(
            h(
              'span',
              { class: ['chip', 'who-chip', which], 'data-who': ONE[which] + ':' + name, title: name },
              icon(GLYPH[which]),
              shown,
              h(
                'button',
                {
                  type: 'button',
                  class: 'chip-remove',
                  'aria-label': t('Remove “{name}”', { name: shown }),
                  title: t('Remove'),
                  onclick: () => {
                    current[which] = current[which].filter((x) => x !== name);
                    draw();
                  },
                },
                icon('close'),
              ),
            ),
          );
        }
      if (!chips.children.length) chips.append(h('span', { class: 'muted small' }, t('Nobody yet')));
    }
    draw();
    directory().then((loaded) => {
      known = loaded;
      draw();
    });
    const pick = h(
      'button',
      {
        type: 'button',
        class: 'btn small',
        'data-act': 'pick-people',
        onclick: async () => {
          const picked = await choose(current, title || label);
          if (!picked) return;
          current = picked;
          draw();
        },
      },
      icon('people'),
      t('Choose …'),
    );
    return {
      el: h(
        'div',
        { class: 'stack people-field', 'data-people': kind },
        h('strong', {}, label),
        h('div', { class: 'row wrap chosen-row' }, chips, pick),
        hint ? h('p', { class: 'muted small' }, hint) : null,
      ),
      value: () => copy(current),
    };
  }

  C.people = { anybody, choose, field, forget: () => (cached = null) };
})();
