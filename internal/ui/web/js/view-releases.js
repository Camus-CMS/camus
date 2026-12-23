// Releases: history, changes per release, rollback and restoring into the working tree.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, changeRow, clear, countChips, fmtDate, h, restore, state, t, tn, ui } = C;
  C.views = C.views || {};

  async function releasesView(root) {
    const content = h('div', {});
    root.append(
      h(
        'div',
        { class: 'page-head' },
        h('h1', {}, t('Releases')),
        h('button', { type: 'button', class: 'btn', onclick: () => draw() }, t('Reload')),
      ),
      content,
    );
    const canAct = state.me.publisher || state.me.admin;
    // Where an approval is required, only a release that was live before can go live again from here (a rollback);
    // any other goes live through an approval (see view-approvals.js).
    const approvalRequired = !!(state.me.approval && state.me.approval.required);

    async function showChanges(release) {
      let diff;
      try {
        diff = await api.releaseChanges(release.id, { limit: 200 });
      } catch (e) {
        ui.reportError(e, t('Loading the changes'));
        return;
      }
      ui.modal({
        title: t('Changes in {release}', { release: release.id }),
        wide: true,
        content: [
          h(
            'p',
            { class: 'muted' },
            diff.base
              ? t('Compared with {release}', { release: diff.base })
              : t('This is the first release: everything counts as new.'),
          ),
          h('p', {}, countChips(diff.total, diff.unseen)),
          h('ul', { class: 'changes' }, diff.changes.map(changeRow)),
          diff.truncated ? h('p', { class: 'muted' }, t('… more changes not listed.')) : null,
        ],
        actions: [{ label: t('Close'), kind: 'primary', onClick: (close) => close() }],
      });
    }

    async function activate(release) {
      if (
        !(await ui.confirmDialog({
          title: t('Make the release live'),
          message: t(
            'The release “{release}” goes live right away. This is also the way back to an earlier state (rollback). The working tree stays unchanged.',
            { release: release.id },
          ),
          confirmLabel: t('Make live'),
          danger: true,
        }))
      )
        return;
      try {
        await api.activate(release.id, t('From the editorial UI'));
        ui.toast(t('The release is live now.'), 'success');
        draw();
        if (C.updateBadge) C.updateBadge(); // other changes, against another live state
      } catch (e) {
        ui.reportError(e, t('Make live'));
      }
    }

    async function checkout(release) {
      const prune = h('input', { type: 'checkbox' });
      const ok = await ui.modal({
        title: t('Restore into the working tree'),
        content: [
          h(
            'p',
            {},
            t(
              'All files of the release “{release}” are written into the working tree. Files with the same name are overwritten, including unsaved drafts of them.',
              { release: release.id },
            ),
          ),
          h('label', { class: 'check' }, prune, ' ', t('Remove files that did not exist in this release')),
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close(false) },
          { label: t('Restore'), kind: 'danger', onClick: (close) => close(true) },
        ],
      }).closed;
      if (!ok) return;
      try {
        const res = await api.checkout(release.id, prune.checked);
        const parts = [tn(res.written, '{n} file restored', '{n} files restored')];
        if (res.deleted) parts.push(t('{n} removed', { n: res.deleted }));
        ui.toast(parts.join(', ') + '.', 'success');
        if (C.updateBadge) C.updateBadge(); // other changes, in another working tree
      } catch (e) {
        ui.reportError(e, t('Restore'));
      }
    }

    // What the live servers answered when they were told of the last release that went live (live.notify): whether
    // each serves it. Nothing where the editorial server tells them nothing; they look themselves then.
    function liveServers(answer, live) {
      if (!answer || !answer.configured || !answer.release) return null;
      const servers = answer.servers || [];
      const serving = servers.filter((server) => !server.error && server.release === answer.release);
      const behind = servers.filter((server) => !serving.includes(server));
      const current = answer.release === live;
      return h(
        'div',
        {
          class: ['banner', behind.length && current && 'warn'],
          'data-live-servers': answer.served ? 'served' : 'behind',
        },
        h(
          'p',
          {},
          t('{n} of {total} live servers serve {release}', {
            n: serving.length,
            total: servers.length,
            release: answer.release.slice(0, 22),
          }),
          ' · ',
          h('span', { class: 'muted' }, t('told {time}', { time: fmtDate(answer.at) })),
        ),
        behind.length
          ? h(
              'ul',
              { class: 'small' },
              behind.map((server) =>
                h(
                  'li',
                  {},
                  h('code', {}, server.address),
                  server.replica ? ' (' + server.replica + ')' : '',
                  ': ',
                  server.error ||
                    t('serves {release}', { release: server.release ? server.release.slice(0, 22) : t('nothing') }),
                ),
              ),
            )
          : null,
        behind.length && current
          ? h(
              'p',
              { class: 'muted small' },
              t('A live server that did not hear of it looks for the release itself soon (live.poll_interval).'),
            )
          : null,
      );
    }

    async function draw() {
      clear(content).append(h('p', { class: 'muted' }, t('Loading …')));
      let rels, acts, servers;
      try {
        [rels, acts, servers] = await Promise.all([
          api.releases(),
          api.activations(),
          api.liveServers().catch(() => null),
        ]);
      } catch (e) {
        clear(content);
        ui.reportError(e, t('Loading the releases'));
        return;
      }
      rels = rels || [];
      acts = acts || [];
      clear(content);
      const live = acts.length ? acts[acts.length - 1].release_id : null;
      const wasLive = new Set(acts.map((a) => a.release_id));
      const told = liveServers(servers, live);
      if (told) content.append(told);
      if (!rels.length) {
        content.append(
          h(
            'div',
            { class: 'empty' },
            h('p', {}, t('There is no release yet.')),
            h('p', { class: 'muted' }, t('Publish for the first time under “Changes”.')),
          ),
        );
        return;
      }
      content.append(
        h(
          'table',
          { class: 'table releases' },
          h(
            'thead',
            {},
            h(
              'tr',
              {},
              [t('Time'), t('Release'), t('By'), t('Note'), t('Files'), ''].map((label) => h('th', {}, label)),
            ),
          ),
          h(
            'tbody',
            {},
            rels.map((release) =>
              h(
                'tr',
                { 'data-id': release.id, class: [release.id === live && 'live'] },
                h('td', {}, fmtDate(release.created_at)),
                h(
                  'td',
                  {},
                  release.id === live
                    ? h('span', { class: 'chip ok' }, t('live'))
                    : wasLive.has(release.id)
                      ? h('span', { class: 'chip' }, t('was live'))
                      : h('span', { class: 'chip' }, t('never live')),
                  // the id names the release where one speaks of it; it holds the time beside it, so it stands back
                  h('div', {}, h('code', { class: 'release-id', title: release.id }, release.id.slice(0, 22))),
                  release.paths && release.paths.length
                    ? h(
                        'div',
                        { class: 'muted small' },
                        t('Partial publish: {paths}', { paths: release.paths.join(', ') }),
                        release.unseen
                          ? [' ', tn(release.unseen, 'and {n} path you do not see', 'and {n} paths you do not see')]
                          : null,
                      )
                    : null,
                ),
                h('td', {}, release.author || ''),
                h('td', {}, release.message || ''),
                h('td', {}, String(release.files)),
                h(
                  'td',
                  { class: 'actions' },
                  h(
                    'button',
                    { type: 'button', class: 'btn small', onclick: () => showChanges(release) },
                    t('Changes'),
                  ),
                  h(
                    'button',
                    {
                      type: 'button',
                      class: 'btn small',
                      title: t('Look at the files of this release and bring single ones back'),
                      onclick: () => restore.browse({ release: release.id }),
                    },
                    t('Files …'),
                  ),
                  release.id === live
                    ? null
                    : h(
                        'button',
                        {
                          type: 'button',
                          class: 'btn small',
                          disabled: !canAct || (approvalRequired && !wasLive.has(release.id)),
                          title:
                            approvalRequired && !wasLive.has(release.id)
                              ? t('A release that was never live goes live only through an approval.')
                              : null,
                          onclick: () => activate(release),
                        },
                        t('Make live'),
                      ),
                  h(
                    'button',
                    { type: 'button', class: 'btn small', disabled: !canAct, onclick: () => checkout(release) },
                    t('Restore'),
                  ),
                ),
              ),
            ),
          ),
        ),
      );
      content.append(
        h('h2', {}, t('What was live when?')),
        h(
          'ol',
          { class: 'timeline' },
          [...acts]
            .reverse()
            .map((activation) =>
              h(
                'li',
                {},
                h('strong', {}, fmtDate(activation.at)),
                ' · ',
                h('code', {}, activation.release_id.slice(0, 22)),
                ' · ',
                activation.by || '',
                activation.approval ? [' ', h('span', { class: 'chip ok' }, t('approved'))] : null,
                activation.emergency ? [' ', h('span', { class: 'chip deleted' }, t('emergency'))] : null,
                activation.scheduled
                  ? [
                      ' ',
                      h(
                        'span',
                        { class: 'chip', 'data-info': 'scheduled', title: fmtDate(activation.scheduled) },
                        t('scheduled'),
                      ),
                    ]
                  : null,
                activation.reason ? h('span', { class: 'muted' }, ' · ' + activation.reason) : null,
              ),
            ),
        ),
      );
    }
    draw();
  }

  C.views.releases = releasesView;
})();
