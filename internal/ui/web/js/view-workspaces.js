// Workspaces: parts of a site that a group of editors changes apart from the working tree, standing on the live state
// (see workspaces_api.go). Publishers define them: a site, its folders and pages that can be changed in it, the
// members, its managers and reviewers, and whether the working tree may change those meanwhile; its managers change who
// works in it. Whoever works in one chooses it here or in the top bar; from
// then on every view shows it. Each lists its changes against the live state: a change whose file went live in another
// state since is a conflict, which is kept (publishing it overwrites that state), merged with that state field by
// field, or given up. Changes can also be taken into the working tree without publishing them, to be published from
// there.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, baseName, clear, currentSite, fmtDate, h, icon, put, siteLabel, state, t, tn, ui, workspace } = C;
  C.views = C.views || {};

  const KIND = {
    added: ['+', t('New'), 'added'],
    modified: ['~', t('Changed'), 'modified'],
    deleted: ['−', t('Deleted'), 'deleted'],
  };
  // a workspace with reviewers, who approve what it publishes; with managers, who decide who works in it
  const { anybody } = C.people;
  const reviewed = (space) => anybody(space.reviewers);
  const managed = (space) => anybody(space.managers);

  // The folders and pages that can be changed in a workspace, as chips, chosen in a dialog (see pickers.js) from the
  // site siteOf() names.
  function pathsField(paths, siteOf) {
    let current = [...(paths || [])];
    const chips = h('div', { class: 'chosen' });
    const label = (path) => (path === '/' ? t('The whole site') : path);
    function draw() {
      clear(chips);
      for (const path of current)
        chips.append(
          h(
            'span',
            { class: 'chip who-chip path-chip', 'data-path': path },
            icon(path === '/' ? 'public' : /\.[a-z0-9]+$/i.test(path) ? 'page' : 'folder'),
            label(path),
            h(
              'button',
              {
                type: 'button',
                class: 'chip-remove',
                'aria-label': t('Remove “{name}”', { name: label(path) }),
                title: t('Remove'),
                onclick: () => {
                  current = current.filter((x) => x !== path);
                  draw();
                },
              },
              icon('close'),
            ),
          ),
        );
      if (!current.length) chips.append(h('span', { class: 'muted small' }, t('Nothing chosen yet.')));
    }
    draw();
    const pick = h(
      'button',
      {
        type: 'button',
        class: 'btn small',
        'data-act': 'pick-paths',
        onclick: async () => {
          const picked = await C.pickers.pickPaths(siteOf(), current);
          if (!picked) return;
          current = picked;
          draw();
        },
      },
      icon('folder'),
      t('Choose …'),
    );
    return {
      el: h(
        'div',
        { class: 'stack people-field', 'data-paths': '' },
        h('strong', {}, t('Folders and pages')),
        h('div', { class: 'row wrap chosen-row' }, chips, pick),
        h(
          'p',
          { class: 'muted small' },
          t(
            'Only these can be changed in the workspace; everything else can be read. A folder holds everything in it.',
          ),
        ),
      ),
      value: () => [...current],
      // another site: what was chosen in the one before does not lie in it
      reset: () => {
        current = [];
        draw();
      },
    };
  }

  // The fields of a workspace, shared by the dialogs to create and to change one. The site stays while the workspace
  // has changes: they belong to it. A manager (limited) changes only who works in it and its description.
  function workspaceFields(def, limited = false) {
    const description = h(
      'textarea',
      { rows: 2, 'data-field': 'description', 'aria-label': t('Description') },
      def.description || '',
    );
    const members = C.people.field(
      'members',
      { users: def.users, groups: def.groups, roles: def.roles },
      {
        label: t('Members'),
        title: t('Choose the members'),
        hint: t(
          'Whoever is chosen, is in one of the groups or has one of the roles, works in it with the role “editor”; publishers may work in every workspace.',
        ),
      },
    );
    const membersValue = () => ({ description: description.value.trim(), ...members.value() });
    if (limited)
      return {
        el: [h('label', { class: 'stack' }, t('Description (optional)'), description), members.el],
        value: membersValue,
      };
    const site = h(
      'select',
      {
        'data-field': 'site',
        'aria-label': t('Site'),
        disabled: def.changes > 0,
        onchange: () => paths.reset(),
      },
      state.sites
        .filter((s) => s.publishes || s.name === def.site) // who publishes a site sets up its workspaces
        .map((s) => h('option', { value: s.name, selected: s.name === def.site }, siteLabel(s))),
    );
    const paths = pathsField(def.paths, () => site.value);
    const managers = C.people.field('manager', def.managers, {
      label: t('Managers'),
      title: t('Choose the managers'),
      hint: t(
        'Managers decide who works in the workspace, and only they take its changes into the working tree; without reviewers, they publish it, also without the role “publisher”. Members then discard only the changes they alone wrote. They need the role “editor”.',
      ),
    });
    const reviewers = C.people.field('reviewer', def.reviewers, {
      label: t('Reviewers'),
      title: t('Choose the reviewers'),
      hint: t(
        'With reviewers, the changes of the workspace go live only once one of them approved them, even where publishing needs no approval otherwise, and only they take changes into the working tree; none they wrote themselves. They need the role “editor”. Without reviewers, the publishers decide.',
      ),
    });
    const exclusive = h('input', { type: 'checkbox', 'data-field': 'exclusive', checked: !!def.exclusive });
    return {
      el: [
        h('label', { class: 'stack' }, t('Description (optional)'), description),
        h('label', { class: 'stack' }, t('Site'), site),
        def.changes > 0
          ? h('p', { class: 'muted small' }, t('The site stays while the workspace has changes in it.'))
          : null,
        paths.el,
        members.el,
        managers.el,
        reviewers.el,
        h(
          'label',
          { class: 'check' },
          exclusive,
          ' ',
          t('Exclusive'),
          h(
            'span',
            { class: 'muted small' },
            ' – ',
            t('while the workspace exists, its folders and pages cannot be changed in the working tree'),
          ),
        ),
      ],
      value: () => ({
        ...membersValue(),
        site: site.value,
        paths: paths.value(),
        managers: managers.value(),
        reviewers: reviewers.value(),
        exclusive: exclusive.checked,
      }),
    };
  }

  function showError(box, e) {
    if (!(e instanceof api.ApiError)) throw e;
    put(clear(box), h('p', {}, e.message));
    box.hidden = false;
  }

  async function workspacesView(root) {
    const me = state.me;
    // who publishes a site sets up its workspaces and changes all of them (see site.Site.Publishes)
    const mayDefine = !!(me.workspaces && state.sites.some((s) => s.publishes));
    const publishes = (space) => !!(state.sites.find((s) => s.name === space.site) || {}).publishes;
    const content = h('div', {});
    // the groups of the user management, for their titles on the cards
    let groups = [];
    const loadGroups = async () => {
      if (groups.length || !me.users_managed) return;
      try {
        groups = await api.groups();
      } catch (e) {
        ui.reportError(e, t('Loading the groups'));
      }
    };
    if (mayDefine) await loadGroups();
    const groupTitle = (name) => {
      const group = groups.find((g) => g.name === name);
      return group && group.title ? group.title : name;
    };
    root.append(
      h(
        'div',
        { class: 'page-head' },
        h('h1', {}, t('Workspaces')),
        mayDefine && state.sites.length
          ? h(
              'button',
              { type: 'button', class: 'btn primary', 'data-act': 'new-workspace', onclick: () => createDialog() },
              icon('add'),
              t('New workspace'),
            )
          : null,
      ),
      content,
    );

    // After a change: the switch in the top bar, then this view.
    async function changed(message) {
      if (message) ui.toast(message, 'success');
      await C.reloadWorkspaces();
      await draw();
    }

    function createDialog() {
      const title = h('input', {
        type: 'text',
        'data-field': 'title',
        'aria-label': t('Title'),
        autocomplete: 'off',
      });
      const current = currentSite();
      const fields = workspaceFields({ site: current && current.name });
      const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
      ui.modal({
        title: t('New workspace'),
        wide: true,
        content: [h('label', { class: 'stack' }, t('Title'), title), fields.el, msg],
        actions: [
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: t('Create'),
            kind: 'primary',
            onClick: async (close) => {
              msg.hidden = true;
              try {
                const created = await api.createWorkspace({
                  title: title.value.trim(),
                  ...fields.value(),
                });
                await changed(t('Workspace “{workspace}” created.', { workspace: created.title }));
                close();
              } catch (e) {
                showError(msg, e);
              }
            },
          },
        ],
      });
      title.focus();
    }

    // Who publishes its site changes all of a workspace, one of its managers who works in it.
    async function editDialog(space) {
      await loadGroups();
      const title = h('input', {
        type: 'text',
        'data-field': 'title',
        value: space.title,
        'aria-label': t('Title'),
        autocomplete: 'off',
      });
      const fields = workspaceFields(space, !publishes(space));
      const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
      ui.modal({
        title: t('Edit workspace “{workspace}”', { workspace: space.title }),
        wide: true,
        content: [h('label', { class: 'stack' }, t('Title'), title), fields.el, msg],
        actions: [
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: t('Save'),
            kind: 'primary',
            onClick: async (close) => {
              msg.hidden = true;
              try {
                await api.updateWorkspace(space.name, { title: title.value.trim(), ...fields.value() });
                await changed(t('Saved.'));
                close();
              } catch (e) {
                showError(msg, e);
              }
            },
          },
        ],
      });
    }

    async function deleteDialog(space) {
      let dry;
      try {
        dry = await api.deleteWorkspace(space.name, true);
      } catch (e) {
        ui.reportError(e, t('Deleting the workspace'));
        return;
      }
      const ok = await ui.confirmDialog({
        title: t('Delete the workspace “{workspace}”?', { workspace: space.title }),
        message: dry.changes
          ? tn(
              dry.changes,
              'Its change that is not live is lost. What it published stays live.',
              'Its {n} changes that are not live are lost. What it published stays live.',
            )
          : t('It has no changes that are not live. What it published stays live.'),
        confirmLabel: t('Delete'),
        danger: true,
      });
      if (!ok) return;
      try {
        await api.deleteWorkspace(space.name, false);
      } catch (e) {
        ui.reportError(e, t('Deleting the workspace'));
        return;
      }
      await changed(t('Workspace “{workspace}” deleted.', { workspace: space.title }));
    }

    async function choose(name) {
      await C.chooseWorkspace(name); // draws this view again
    }

    // The changes of a workspace, below its card: each with who made it and when, a conflict with its three ways out,
    // taking it into the working tree, and discarding. Pages link to the editor only inside the workspace (elsewhere it
    // would show another state).
    async function showChanges(space, box) {
      put(clear(box), h('p', { class: 'muted' }, t('Loading …')));
      let data;
      try {
        data = await api.workspaceChanges(space.name);
      } catch (e) {
        clear(box);
        ui.reportError(e, t('Loading the changes'));
        return;
      }
      const inside = !!workspace() && workspace().name === space.name;
      // where the workspace has managers or reviewers, only they take its changes into the working tree; where it has
      // managers, a member discards only what they alone wrote
      const mayTake = space.may_take;
      const again = async (message) => {
        if (message) ui.toast(message, 'success');
        await draw();
      };
      const act = async (button, fn, message) => {
        try {
          await ui.busy(button, fn);
        } catch (e) {
          ui.reportError(e, t('Changing the workspace'));
          return;
        }
        await again(message);
      };
      // Takes changes into the working tree without publishing them (paths: none for every change). Where the working
      // tree changed a file since, it asks whether to overwrite that there, or to take only the others.
      const take = async (button, paths) => {
        const send = (only, overwrite) => ui.busy(button, () => api.takeWorkspace(space.name, only, overwrite));
        let done;
        try {
          done = await send(paths, false);
        } catch (refusal) {
          if (!(refusal instanceof api.ApiError) || refusal.data.code !== 'working_tree_changed') {
            ui.reportError(refusal, t('Taking the changes'));
            return;
          }
          const changed = refusal.data.changed || [];
          const others = (paths.length ? paths : data.changes.map((c) => c.path)).filter((p) => !changed.includes(p));
          // a page or metadata the working tree changed too can be merged with it, one at a time
          const mergeable = (p) => {
            const change = data.changes.find((c) => c.path === p);
            return change && change.kind !== 'deleted' && /\.ya?ml$/.test(p) ? change : null;
          };
          const asked = ui.modal({
            title: tn(changed.length, 'The working tree changed it too', 'The working tree changed {n} of them too'),
            content: [
              h(
                'p',
                {},
                tn(
                  changed.length,
                  'This file changed in the working tree since the workspace changed it. Taking it overwrites that change; merging keeps both.',
                  'These files changed in the working tree since the workspace changed them. Taking them overwrites those changes; merging one keeps both.',
                ),
              ),
              h(
                'ul',
                { class: 'changed-paths', 'data-info': 'tree-changed' },
                changed.map((changedPath) =>
                  h(
                    'li',
                    { 'data-path': changedPath },
                    h('code', {}, changedPath),
                    mergeable(changedPath)
                      ? [
                          ' ',
                          h(
                            'button',
                            {
                              type: 'button',
                              class: 'btn small',
                              'data-act': 'merge-tree',
                              title: t('Merge the two versions field by field into the working tree'),
                              onclick: () => asked.close('merge:' + changedPath),
                            },
                            t('Merge …'),
                          ),
                        ]
                      : null,
                  ),
                ),
              ),
            ],
            actions: [
              { label: t('Cancel'), onClick: (close) => close(null) },
              others.length ? { label: t('Only the others'), onClick: (close) => close('others') } : null,
              { label: t('Overwrite'), kind: 'danger', onClick: (close) => close('overwrite') },
            ].filter(Boolean),
          });
          const choice = await asked.closed;
          if (!choice) return;
          if (choice.startsWith('merge:')) {
            const change = mergeable(choice.slice('merge:'.length));
            return merge(change, change.title || baseName(change.path), true);
          }
          try {
            done = await (choice === 'overwrite' ? send(paths, true) : send(others, false));
          } catch (err) {
            ui.reportError(err, t('Taking the changes'));
            return;
          }
        }
        await again(tn(done.taken, 'Taken into the working tree.', '{n} changes taken into the working tree.'));
      };
      // Merges a change field by field with the live version, where that is a conflict, or (tree) with the working
      // tree, which changed it too: what only the other version changed comes from it, and where both changed, the user
      // chooses. Merged with the working tree, the change goes there.
      const merge = async (change, name, tree = false) => {
        let proposal;
        try {
          proposal = await api.workspaceMergeProposal(space.name, change.path, tree);
        } catch (e) {
          ui.reportError(e, t('Merging the change'));
          return;
        }
        const merged = await C.mergeDialog({
          title: tree ? t('Merge “{name}” into the working tree', { name }) : t('Merge “{name}”', { name }),
          proposal,
          ours: t('Workspace'),
          theirs: tree ? t('Working tree') : t('Live'),
          taken: (fields) =>
            tree ? t('From the working tree: {fields}', { fields }) : t('From the live version: {fields}', { fields }),
          baseUnknown: t(
            'What was live when the workspace changed it is not known any more: every field the two versions hold differently is a choice, and what only one of them holds stays.',
          ),
          send: async (choices) => {
            try {
              await api.mergeWorkspace(space.name, {
                path: change.path,
                state: proposal.state,
                choices,
                with: tree ? 'tree' : 'live',
              });
              return true;
            } catch (e) {
              ui.reportError(e, t('Merging the change'));
              return false;
            }
          },
        });
        if (merged)
          await again(
            tree
              ? t('Merged into the working tree.')
              : t('Merged: publishing it overwrites nothing that is not in it.'),
          );
      };
      const row = (change) => {
        const [sym, label, cls] = KIND[change.kind];
        const name = change.title || baseName(change.path);
        const discard = !change.may_discard
          ? null
          : h(
              'button',
              {
                type: 'button',
                class: 'btn small',
                'data-act': change.conflict ? 'give-up' : 'discard',
                title: change.conflict ? t('Drop the change: the workspace shows what is live now') : null,
                onclick: async () => {
                  const sure = await ui.confirmDialog({
                    title: t('Discard the change of “{name}”?', { name }),
                    message: t('The workspace shows what is live of it again.'),
                    confirmLabel: change.conflict ? t('Give up') : t('Discard'),
                    danger: true,
                  });
                  if (sure)
                    await act(
                      discard,
                      () =>
                        change.conflict
                          ? api.resolveWorkspace(space.name, change.path, false)
                          : api.discardWorkspace(space.name, [change.path]),
                      t('Discarded.'),
                    );
                },
              },
              change.conflict ? t('Give up') : t('Discard'),
            );
        const keep = change.conflict
          ? h(
              'button',
              {
                type: 'button',
                class: 'btn small',
                'data-act': 'keep',
                title: t('Keep the change: publishing it overwrites what went live in the meantime'),
                onclick: () =>
                  act(
                    keep,
                    () => api.resolveWorkspace(space.name, change.path, true),
                    t('Kept: publishing it overwrites what went live in the meantime.'),
                  ),
              },
              t('Keep'),
            )
          : null;
        const mergeOne =
          change.conflict && change.kind === 'modified' && /\.ya?ml$/.test(change.path)
            ? h(
                'button',
                {
                  type: 'button',
                  class: 'btn small',
                  'data-act': 'merge',
                  title: t('Merge the two versions field by field'),
                  onclick: () => merge(change, name),
                },
                t('Merge …'),
              )
            : null;
        const takeOne = mayTake
          ? h(
              'button',
              {
                type: 'button',
                class: 'btn small',
                'data-act': 'take',
                title: t('Take the change into the working tree without publishing it: it leaves the workspace'),
                onclick: () => take(takeOne, [change.path]),
              },
              t('To the working tree'),
            )
          : null;
        return h(
          'li',
          { class: 'change', 'data-path': change.path },
          h('span', { class: ['badge', cls], title: label }, sym),
          h(
            'span',
            { class: 'grow' },
            inside && change.title && change.kind !== 'deleted'
              ? h('a', { href: '#/edit' + change.path }, name)
              : h('span', {}, name),
            h('small', { class: 'muted' }, ' ', change.path),
            h('small', { class: 'muted block' }, [change.by, fmtDate(change.at)].filter(Boolean).join(' · ')),
          ),
          change.conflict
            ? h(
                'span',
                {
                  class: 'chip conflict',
                  'data-info': 'conflict',
                  title: t('It went live in another state since the workspace changed it.'),
                },
                icon('warning'),
                t('Conflict'),
              )
            : null,
          keep,
          mergeOne,
          takeOne,
          discard,
        );
      };
      // the changes in hidden parts of the site the user does not see: counted, not named; what takes in all of the
      // changes is left to somebody who sees them (the server refuses it)
      const unseenNote = data.unseen
        ? h(
            'p',
            { class: 'muted', 'data-info': 'unseen' },
            tn(
              data.unseen,
              'The workspace holds a change in a part you do not see; only somebody who sees it takes or discards all of its changes.',
              'The workspace holds {n} changes in parts you do not see; only somebody who sees them takes or discards all of its changes.',
            ),
          )
        : null;
      if (!data.changes.length) {
        put(clear(box), unseenNote || h('p', { class: 'muted' }, t('No changes: the workspace shows the live state.')));
        return;
      }
      const discardsAll = !data.unseen && data.changes.every((change) => change.may_discard);
      const discardAll = !discardsAll
        ? null
        : h(
            'button',
            {
              type: 'button',
              class: 'btn',
              'data-act': 'discard-all',
              onclick: async () => {
                const sure = await ui.confirmDialog({
                  title: t('Discard every change of “{workspace}”?', { workspace: space.title }),
                  message: tn(
                    data.changes.length,
                    'The change is gone; the workspace shows the live state again.',
                    'The {n} changes are gone; the workspace shows the live state again.',
                  ),
                  confirmLabel: t('Discard all'),
                  danger: true,
                });
                if (sure) await act(discardAll, () => api.discardWorkspace(space.name, []), t('Discarded.'));
              },
            },
            t('Discard all …'),
          );
      const takesAll = mayTake && !data.unseen;
      const takeAll = takesAll
        ? h(
            'button',
            {
              type: 'button',
              class: 'btn',
              'data-act': 'take-all',
              onclick: async () => {
                const sure = await ui.confirmDialog({
                  title: t('Take every change of “{workspace}” into the working tree?', { workspace: space.title }),
                  message: tn(
                    data.changes.length,
                    'The change goes into the working tree, not live: it is published from there. The workspace shows the live state again.',
                    'The {n} changes go into the working tree, not live: they are published from there. The workspace shows the live state again.',
                  ),
                  confirmLabel: t('Take all'),
                });
                if (sure) await take(takeAll, []);
              },
            },
            t('Take all into the working tree …'),
          )
        : null;
      put(
        clear(box),
        data.conflicts
          ? h(
              'p',
              { class: 'banner warn', 'data-info': 'conflicts' },
              tn(
                data.conflicts,
                'A change went live in another state since the workspace changed it. Keep it (publishing overwrites what is live), merge it with that state, or give it up; until then it cannot be published.',
                '{n} changes went live in another state since the workspace changed them. Keep each (publishing overwrites what is live), merge it with that state, or give it up; until then they cannot be published.',
              ),
            )
          : null,
        h('ul', { class: 'changes' }, data.changes.map(row)),
        unseenNote,
        h(
          'div',
          { class: 'row wrap' },
          inside
            ? h('a', { class: 'btn primary', href: '#/changes', 'data-act': 'publish' }, t('Publish under “Changes”'))
            : null,
          takeAll,
          discardAll,
        ),
      );
    }

    // A workspace as a card: its title with what marks it, the site, the folders and pages that can be changed in it,
    // its members, managers and reviewers, and what can be done: working in it (or going back to the working tree), its
    // changes, and for a publisher changing and deleting it (for a manager changing who works in it).
    function card(space) {
      const current = workspace();
      const inside = !!current && current.name === space.name;
      const changesBox = h('div', { class: 'workspace-changes', hidden: !inside });
      const toggle = h(
        'button',
        {
          type: 'button',
          class: 'btn',
          'data-act': 'changes',
          'aria-expanded': String(inside),
          onclick: () => {
            const open = changesBox.hidden;
            changesBox.hidden = !open;
            toggle.setAttribute('aria-expanded', String(open));
            if (open) showChanges(space, changesBox);
          },
        },
        tn(space.changes, '{n} change', '{n} changes'),
      );
      if (inside) showChanges(space, changesBox);
      const named = (who) => [
        ...(who.users || []),
        ...(who.groups || []).map((group) => t('group “{group}”', { group: groupTitle(group) })),
        ...(who.roles || []).map((role) => t('role “{role}”', { role })),
      ];
      const members = named(space);
      return h(
        'section',
        { class: ['card', 'workspace', inside && 'current'], 'data-workspace': space.name },
        h(
          'header',
          { class: 'card-head' },
          h(
            'h3',
            {},
            space.title,
            ' ',
            inside ? h('span', { class: 'chip ok', 'data-info': 'current' }, t('You work here')) : null,
            ' ',
            space.exclusive ? h('span', { class: 'chip', 'data-info': 'exclusive' }, t('exclusive')) : null,
            ' ',
            space.manager ? h('span', { class: 'chip', 'data-info': 'manager' }, t('You manage it')) : null,
            ' ',
            space.reviewer ? h('span', { class: 'chip', 'data-info': 'reviewer' }, t('You review it')) : null,
            ' ',
            space.conflicts
              ? h(
                  'span',
                  { class: 'chip conflict', 'data-info': 'conflicts' },
                  tn(space.conflicts, '{n} conflict', '{n} conflicts'),
                )
              : null,
          ),
          publishes(space) || space.manager
            ? ui.menu(
                t('More'),
                [
                  { id: 'edit', label: t('Edit …'), icon: 'edit', onClick: () => editDialog(space) },
                  publishes(space)
                    ? { id: 'delete', label: t('Delete …'), icon: 'delete', onClick: () => deleteDialog(space) }
                    : null,
                ].filter(Boolean),
                { id: 'workspace-' + space.name },
              )
            : null,
        ),
        space.description ? h('p', {}, space.description) : null,
        h(
          'dl',
          { class: 'facts workspace-facts' },
          h('dt', {}, t('Site')),
          h('dd', {}, space.site),
          h('dt', {}, t('Folders and pages')),
          h(
            'dd',
            {},
            space.paths.map((p) => h('code', { class: 'path' }, p)),
          ),
          h('dt', {}, t('Members')),
          h('dd', {}, members.length ? members.join(', ') : h('span', { class: 'muted' }, t('only publishers'))),
          managed(space) ? h('dt', {}, t('Managers')) : null,
          managed(space) ? h('dd', { 'data-info': 'managers' }, named(space.managers).join(', ')) : null,
          reviewed(space) ? h('dt', {}, t('Reviewers')) : null,
          reviewed(space) ? h('dd', { 'data-info': 'reviewers' }, named(space.reviewers).join(', ')) : null,
        ),
        h(
          'div',
          { class: 'row wrap workspace-actions' },
          inside
            ? h(
                'button',
                { type: 'button', class: 'btn', 'data-act': 'leave', onclick: () => choose('') },
                t('Back to the working tree'),
              )
            : h(
                'button',
                {
                  type: 'button',
                  class: 'btn primary',
                  'data-act': 'enter',
                  disabled: !space.may_enter,
                  onclick: () => choose(space.name),
                },
                t('Work here'),
              ),
          toggle,
        ),
        changesBox,
      );
    }

    // The workspaces, drawn again after every change; a draw that a later one overtook is dropped.
    let latestDraw = 0;
    async function draw() {
      const thisDraw = ++latestDraw;
      if (!content.querySelector('[data-workspace], .empty'))
        clear(content).append(h('p', { class: 'muted' }, t('Loading …')));
      let data;
      try {
        data = await api.workspaces();
      } catch (e) {
        if (thisDraw !== latestDraw) return;
        clear(content);
        ui.reportError(e, t('Loading the workspaces'));
        return;
      }
      if (thisDraw !== latestDraw) return;
      const explanation = h(
        'p',
        { class: 'muted small workspace-note' },
        t(
          'A workspace stands on the live state. Its changes stay in it, apart from the working tree and from other workspaces, until they are published from it (under “Changes”, while you work in it) or taken into the working tree, to be published from there. The working tree follows a publish wherever it held what was live.',
        ),
      );
      if (!data.enabled) {
        put(clear(content), h('div', { class: 'empty' }, h('p', {}, t('This server keeps no workspaces.'))));
        return;
      }
      if (!data.workspaces.length) {
        put(
          clear(content),
          h(
            'div',
            { class: 'empty' },
            h('p', {}, mayDefine ? t('There is no workspace yet.') : t('You are no member of a workspace.')),
            mayDefine && state.sites.length
              ? h(
                  'p',
                  {},
                  h(
                    'button',
                    { type: 'button', class: 'btn primary', onclick: () => createDialog() },
                    t('Create the first workspace'),
                  ),
                )
              : null,
          ),
          explanation,
        );
        return;
      }
      const current = workspace();
      put(
        clear(content),
        current
          ? null
          : h(
              'p',
              { class: 'banner', 'data-info': 'working-tree' },
              t('You work in the working tree. Choose “Work here” to change a part of a site apart from it.'),
            ),
        data.workspaces.map(card),
        explanation,
      );
    }
    draw();
  }

  C.views.workspaces = workspacesView;
})();
