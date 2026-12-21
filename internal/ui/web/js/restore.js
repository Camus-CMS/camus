// Bring back single files or folders from a release into the working tree.
// The flow is always the same: dry run (what would happen?) → confirmation → restore.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, icon, joinPath, t, tf, tn, ui } = C;

  const MAXLIST = 20;

  function fileList(paths) {
    if (!paths || !paths.length) return null;
    const shown = paths.slice(0, MAXLIST);
    return h(
      'ul',
      { class: 'restore-list' },
      shown.map((p) => h('li', {}, h('code', {}, p))),
      paths.length > shown.length
        ? h('li', { class: 'muted' }, t('… and {n} more', { n: paths.length - shown.length }))
        : null,
    );
  }

  function failed(e, what) {
    if (!(e instanceof api.ApiError)) throw e;
    if (e.status === 404) ui.toast(t('This does not exist in this release: {what}', { what }), 'error');
    else if (e.status === 403 && /admin/.test(e.raw))
      ui.toast(t('Only an administrator may restore theme files.'), 'error');
    else ui.reportError(e, t('Restore'));
  }

  // flow({release, path, label, onDone, revert}): restore a file or a folder; true if something was written. With
  // revert the same thing is asked in other words: take back my changes, that is, put the page (or everything in the
  // folder) back to the state of the release that is live. Differing files are then reset without a separate checkbox;
  // new files stay as they are.
  async function flow(opts) {
    const what = opts.label || opts.path;
    const revert = !!opts.revert;
    let plan;
    try {
      plan = await api.restore(opts.release, { path: opts.path, dry_run: true });
    } catch (e) {
      failed(e, what);
      return false;
    }
    const nRestore = plan.counts.restore;
    const nDiffer = plan.counts.skipped; // without "overwrite" differing files stay untouched
    if (!nRestore && !nDiffer) {
      await ui.modal({
        title: t('Nothing to do'),
        content: h(
          'p',
          {},
          revert
            ? t('“{what}” has no changes compared to the live state.', { what })
            : t('“{what}” is already in the working tree exactly as in this release.', { what }),
        ),
        actions: [{ label: t('Close'), kind: 'primary', onClick: (close) => close() }],
      }).closed;
      return false;
    }
    const over = h('input', { type: 'checkbox', 'aria-label': t('Overwrite differing files'), checked: revert });
    // Requests that wait for an approval and change what is restored here: this changes the working tree, not them.
    // One's own can be withdrawn along with it (asked, never by itself: the request may hold more that should go live).
    const pending = (plan.pending || []).map((request) => ({
      request,
      withdraw: request.may_withdraw ? h('input', { type: 'checkbox' }) : null,
    }));
    const content = [
      pending.length
        ? h(
            'div',
            { class: 'banner warn', 'data-info': 'pending' },
            pending.map(({ request, withdraw }) => [
              h(
                'p',
                {},
                t(
                  'This also waits for approval in the request “{message}” by {user}. What you change here does not change the request: approved, it goes live as it was submitted.',
                  { message: request.message || t('(no note)'), user: request.by || t('unknown') },
                ),
              ),
              withdraw
                ? h('label', { class: 'check' }, withdraw, ' ', t('Withdraw this request as well'))
                : h('p', { class: 'muted' }, t('Only {user} can withdraw it.', { user: request.by || t('unknown') })),
            ]),
          )
        : null,
      h(
        'p',
        { class: 'muted' },
        tf('From release {release}: {what}', {
          release: h('code', {}, opts.release.slice(0, 22)),
          what: h('strong', {}, what),
        }),
      ),
      nRestore
        ? h(
            'div',
            { class: 'restore-block' },
            h(
              'strong',
              {},
              tn(
                nRestore,
                '{n} file is missing in the working tree and will be restored:',
                '{n} files are missing in the working tree and will be restored:',
              ),
            ),
            fileList(plan.restore),
          )
        : null,
      nDiffer && revert
        ? h(
            'div',
            { class: 'restore-block', 'data-kind': 'revert' },
            h(
              'strong',
              {},
              tn(nDiffer, '{n} file will be reset to the live state:', '{n} files will be reset to the live state:'),
            ),
            fileList(plan.skipped),
            h(
              'p',
              { class: 'muted' },
              t('Your changes to them will be lost. New files that are not live yet are kept.'),
            ),
          )
        : null,
      nDiffer && !revert
        ? h(
            'div',
            { class: 'restore-block' },
            h(
              'strong',
              {},
              tn(
                nDiffer,
                '{n} file differs from the release in the working tree',
                '{n} files differ from the release in the working tree',
              ),
            ),
            ' ',
            tn(nDiffer, 'and stays untouched for now:', 'and stay untouched for now:'),
            fileList(plan.skipped),
            h(
              'label',
              { class: 'check restore-over' },
              over,
              ' ',
              tn(
                nDiffer,
                'Reset this file to the state of the release as well. Its current changes will be lost.',
                'Reset these files to the state of the release as well. Their current changes will be lost.',
              ),
            ),
          )
        : null,
      plan.same
        ? h(
            'p',
            { class: 'muted' },
            tn(plan.same, '{n} file is identical already.', '{n} files are identical already.'),
          )
        : null,
      h('p', { class: 'muted small' }, t('This only changes the working tree. It goes live with the next publish.')),
    ];
    const dlg = ui.modal({ title: revert ? t('Undo changes') : t('Restore'), wide: true, content, actions: [] });
    const refresh = () => {
      const count = nRestore + (over.checked ? nDiffer : 0);
      dlg.setActions([
        { label: t('Cancel'), onClick: (close) => close(false) },
        {
          label: revert ? t('Undo ({n})', { n: count }) : t('Restore ({n})', { n: count }),
          kind: over.checked ? 'danger' : 'primary',
          disabled: count === 0,
          onClick: async (close) => {
            try {
              const res = await api.restore(opts.release, { path: opts.path, overwrite: over.checked });
              const parts = [];
              if (res.counts.restore || !revert)
                parts.push(tn(res.counts.restore, '{n} file restored', '{n} files restored'));
              if (res.counts.overwrite)
                parts.push(
                  revert
                    ? tn(res.counts.overwrite, '{n} file reset', '{n} files reset')
                    : t('{n} reset', { n: res.counts.overwrite }),
                );
              const done = parts.join(', ');
              ui.toast(
                revert
                  ? t('Changes undone: {done}. Live after publishing.', { done })
                  : t('{done}. Live after publishing.', { done }),
                'success',
              );
              close(true);
              for (const { request, withdraw } of pending) {
                if (!withdraw || !withdraw.checked) continue;
                try {
                  await api.decideApproval(request.id, 'withdraw');
                  ui.toast(
                    t('The request “{message}” is withdrawn.', { message: request.message || t('(no note)') }),
                    'success',
                  );
                } catch (e) {
                  ui.reportRefusal(e, t('Withdraw'));
                }
              }
              if (C.updateBadge) C.updateBadge();
              if (opts.onDone) opts.onDone();
            } catch (e) {
              close(false);
              failed(e, what);
            }
          },
        },
      ]);
    };
    over.addEventListener('change', refresh);
    refresh();
    return (await dlg.closed) === true;
  }

  // browse({release}): look through the content of a release and bring things back selectively.
  function browse(opts) {
    let path = '/';
    let onlyDiff = false;
    const body = h('div', {});
    const dlg = ui.modal({
      title: t('Files in the release'),
      wide: true,
      content: body,
      actions: [{ label: t('Close'), kind: 'primary', onClick: (close) => close() }],
    });

    async function draw() {
      clear(body).append(h('p', { class: 'muted' }, t('Loading …')));
      let tree;
      try {
        tree = await api.releaseTree(opts.release, path);
      } catch (e) {
        clear(body);
        failed(e, path);
        return;
      }
      const crumbs = [
        h(
          'a',
          {
            href: '#',
            onclick: (ev) => {
              ev.preventDefault();
              path = '/';
              draw();
            },
          },
          t('Release'),
        ),
      ];
      let acc = '';
      for (const seg of path.split('/').filter(Boolean)) {
        acc += '/' + seg;
        const to = acc;
        crumbs.push(
          ' / ',
          h(
            'a',
            {
              href: '#',
              onclick: (ev) => {
                ev.preventDefault();
                path = to;
                draw();
              },
            },
            seg,
          ),
        );
      }
      const here = h(
        'button',
        {
          type: 'button',
          class: 'btn small',
          onclick: async () => {
            if (
              await flow({
                release: opts.release,
                path,
                label: path === '/' ? t('the whole release') : path,
                onDone: draw,
              })
            )
              draw();
          },
        },
        path === '/' ? t('Restore everything missing') : t('Restore this folder'),
      );
      const filter = h('input', {
        type: 'checkbox',
        checked: onlyDiff,
        onchange: (e) => {
          onlyDiff = e.target.checked;
          draw();
        },
      });
      const rows = [];
      for (const en of tree.entries) {
        const full = joinPath(path, en.name);
        const diff = en.dir ? en.missing + en.differs : en.status === 'same' ? 0 : 1;
        if (onlyDiff && !diff) continue;
        let state;
        if (en.dir) {
          state = diff
            ? h(
                'span',
                {},
                en.missing
                  ? h('span', { class: 'chip deleted' }, tn(en.missing, '{n} is missing', '{n} are missing'))
                  : null,
                ' ',
                en.differs ? h('span', { class: 'chip modified' }, tn(en.differs, '{n} differs', '{n} differ')) : null,
              )
            : h(
                'span',
                { class: 'muted' },
                t('✓ complete ({files})', { files: tn(en.files, '{n} file', '{n} files') }),
              );
        } else {
          state =
            en.status === 'missing'
              ? h('span', { class: 'chip deleted' }, t('missing'))
              : en.status === 'differs'
                ? h('span', { class: 'chip modified' }, t('differs'))
                : h('span', { class: 'muted' }, t('✓ same'));
        }
        rows.push(
          h(
            'tr',
            { 'data-name': en.name },
            h(
              'td',
              {},
              en.dir
                ? h(
                    'a',
                    {
                      href: '#',
                      onclick: (ev) => {
                        ev.preventDefault();
                        path = full;
                        draw();
                      },
                    },
                    icon('folder'),
                    en.name,
                  )
                : h('span', {}, icon('page'), en.name),
            ),
            h('td', {}, state),
            h(
              'td',
              { class: 'actions' },
              diff
                ? h(
                    'button',
                    {
                      type: 'button',
                      class: 'btn small',
                      onclick: async () => {
                        if (await flow({ release: opts.release, path: full, label: full, onDone: draw })) draw();
                      },
                    },
                    t('Restore'),
                  )
                : null,
            ),
          ),
        );
      }
      clear(body).append(
        h(
          'p',
          { class: 'muted' },
          tf('Release {release} · what is missing in the working tree or differs?', {
            release: h('code', {}, opts.release.slice(0, 22)),
          }),
        ),
        h(
          'div',
          { class: 'row restore-bar' },
          h('nav', { class: 'breadcrumbs grow', 'aria-label': t('Path in the release') }, crumbs),
          h('label', { class: 'check' }, filter, ' ', t('Only differences')),
          here,
        ),
        rows.length
          ? h(
              'table',
              { class: 'table' },
              h(
                'thead',
                {},
                h('tr', {}, h('th', {}, t('Name')), h('th', {}, t('In the working tree')), h('th', {}, '')),
              ),
              h('tbody', {}, rows),
            )
          : h(
              'div',
              { class: 'empty' },
              h('p', {}, onlyDiff ? t('There are no differences here.') : t('This folder is empty.')),
            ),
      );
    }
    draw();
    return dlg;
  }

  C.restore = { flow, browse };
})();
