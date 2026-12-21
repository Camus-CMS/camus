// The trash (see trash_api.go on the server): what was deleted in the last days, a page, a file, a folder or a whole
// site with all that was in it and the drafts of its pages, as it was when it went. From here it comes back where it
// was, or goes for good; and the message of a deletion brings it back at once (C.trash.deleted).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, baseName, clear, fmtDate, h, icon, siteByName, state, t, tn, ui } = C;
  C.views = C.views || {};

  const days = () => (state.me && state.me.trash_days) || 0;

  // The name of a deletion: the title of a page, else the name of what was deleted.
  const nameOf = (item) => item.title || baseName(item.path);

  // A dialog that says something about a deletion and lists what it concerns.
  const listDialog = (title, text, items) =>
    ui.modal({
      title,
      content: [
        h('p', {}, text),
        h(
          'ul',
          { class: 'restore-list' },
          items.map((item) => h('li', {}, item)),
        ),
      ],
      actions: [{ label: t('Close'), kind: 'primary', onClick: (close) => close() }],
    });

  // Brings a deletion back. It resolves to true once it is back, and says so unless quiet; where other files took its
  // place meanwhile, or the sites as they are now leave no room for a site, it says why not. Translations changed since
  // the deletion of their original keep what they say now: it names them.
  async function restore(item, quiet) {
    let res;
    try {
      res = await api.restoreTrash(item.id);
    } catch (e) {
      const conflict = e instanceof api.ApiError && e.status === 409 && e.data.conflict;
      const title = t('“{name}” cannot come back', { name: nameOf(item) });
      if (conflict === 'taken')
        listDialog(
          title,
          t('Other files are where it was now. Move or delete them first, then bring it back.'),
          e.data.taken.map((p) => h('code', {}, p)),
        );
      else if (conflict === 'site')
        listDialog(
          title,
          t('The other sites no longer leave room for it. Change them first, then bring it back.'),
          e.data.site_problems.map((p) => api.message(p)),
        );
      else ui.reportError(e, t('Restore'));
      return false;
    }
    if (!quiet) ui.toast(t('“{name}” is back where it was.', { name: nameOf(item) }), 'success');
    if (res.kind === 'site') await C.reloadSites();
    if (res.not_relinked && res.not_relinked.length)
      listDialog(
        t('“{name}” is back where it was.', { name: nameOf(item) }),
        tn(
          res.not_relinked.length,
          'This page was changed since the deletion and stays as it is: link it to the original again yourself if it should translate it.',
          'These pages were changed since the deletion and stay as they are: link them to the original again yourself if they should translate it.',
        ),
        res.not_relinked.map((p) => h('code', {}, p)),
      );
    if (C.updateBadge) C.updateBadge(); // a change less
    return true;
  }

  // What a question before a deletion adds about the trash: that it comes back from there ("" without a trash).
  const note = () =>
    days()
      ? ' ' +
        tn(
          days(),
          'It can be brought back from the trash for {n} day.',
          'It can be brought back from the trash for {n} days.',
        )
      : '';

  // The message of a deletion: res is the answer of the server (see trashed in trash_api.go), done what it did
  // ("Deleted.", say), name what it deleted. Where the deletion went into the trash, the message brings it back with a
  // click.
  function deleted(res, done, name) {
    if (res && res.too_large_for_trash) {
      ui.toast(done + ' ' + t('It was too large for the trash and is gone for good.'), 'success', 8000);
      return;
    }
    if (!res || !res.trash) {
      ui.toast(done, 'success');
      return;
    }
    const el = ui.toast(
      done + ' ' + tn(days(), 'It stays in the trash for {n} day.', 'It stays in the trash for {n} days.'),
      'success',
      10000,
    );
    el.append(
      ' ',
      h(
        'button',
        {
          type: 'button',
          class: 'toast-action',
          'data-act': 'undo-delete',
          onclick: async () => {
            el.remove();
            if (await restore({ id: res.trash, path: name, title: name })) C.refresh();
          },
        },
        t('Undo'),
      ),
    );
  }

  // The message of a deletion of several entries at once (parts: [{path, trash, too_large_for_trash}], see
  // deletion_api.go): "Undo" brings all of them back.
  function deletedAll(parts, done) {
    const kept = parts.filter((part) => part.trash);
    let text = done;
    if (parts.some((part) => part.too_large_for_trash))
      text += ' ' + t('Part of it was too large for the trash and is gone for good.');
    if (!kept.length) {
      ui.toast(text, 'success', 8000);
      return;
    }
    const el = ui.toast(
      text + ' ' + tn(days(), 'They stay in the trash for {n} day.', 'They stay in the trash for {n} days.'),
      'success',
      10000,
    );
    el.append(
      ' ',
      h(
        'button',
        {
          type: 'button',
          class: 'toast-action',
          'data-act': 'undo-delete',
          onclick: async () => {
            el.remove();
            let back = 0;
            for (const part of kept)
              if (await restore({ id: part.trash, path: part.path, title: baseName(part.path) }, true)) back++;
            if (back)
              ui.toast(tn(back, '{n} entry is back where it was.', '{n} entries are back where they were.'), 'success');
            C.refresh();
          },
        },
        t('Undo'),
      ),
    );
  }

  async function trashView(root) {
    const list = h('div', {});
    const space = state.me && state.me.workspaces && state.me.workspaces.current;
    root.append(
      h(
        'div',
        { class: 'page-head' },
        h('h1', {}, t('Trash')),
        h('button', { type: 'button', class: 'btn', onclick: () => draw() }, t('Reload')),
      ),
      h(
        'p',
        { class: 'muted' },
        tn(
          days(),
          'What was deleted in the last day, as it was when it went. It comes back where it was; after that it is gone for good.',
          'What was deleted in the last {n} days, as it was when it went. It comes back where it was; after that it is gone for good.',
        ),
        space ? ' ' + t('These are the deletions in the workspace “{name}”.', { name: space.title || space.name }) : '',
      ),
      list,
    );

    async function removeForGood(item) {
      if (
        !(await ui.confirmDialog({
          title: t('Remove for good?'),
          message: t('“{name}” can no longer be brought back then.', { name: nameOf(item) }),
          confirmLabel: t('Remove for good'),
          danger: true,
        }))
      )
        return;
      try {
        await api.removeTrash(item.id);
      } catch (e) {
        ui.reportError(e, t('Remove for good'));
        return;
      }
      ui.toast(t('“{name}” is gone for good.', { name: nameOf(item) }), 'success');
      draw();
    }

    const KIND = {
      page: ['page', t('Page')],
      file: ['file', t('File')],
      folder: ['folder', t('Folder')],
      site: ['public', t('Site')],
    };

    function row(item) {
      const site = siteByName(item.site) || {};
      const rel = site.root && item.path.startsWith(site.root) ? item.path.slice(site.root.length) || '/' : item.path;
      const [symbol, kind] = KIND[item.kind] || KIND.file;
      const files = [
        item.file_count > 1 ? tn(item.file_count, '{n} file', '{n} files') : '',
        item.draft_count ? tn(item.draft_count, '{n} draft', '{n} drafts') : '',
      ]
        .filter(Boolean)
        .join(' · ');
      return h(
        'tr',
        { 'data-id': item.id, 'data-path': item.path },
        h(
          'td',
          {},
          h('span', { class: 'trash-name', title: kind }, icon(symbol), nameOf(item)),
          h('small', { class: 'muted' }, ' ', rel, files ? ' · ' + files : ''),
        ),
        h('td', {}, item.site || ''),
        h('td', {}, item.name || item.user, h('br'), h('small', { class: 'muted' }, fmtDate(item.deleted))),
        h('td', {}, fmtDate(item.expires)),
        h(
          'td',
          { class: 'actions' },
          item.may_restore
            ? h(
                'button',
                {
                  type: 'button',
                  class: 'btn small',
                  'data-act': 'restore',
                  onclick: async () => {
                    if (await restore(item)) draw();
                  },
                },
                icon('restore'),
                t('Restore'),
              )
            : null,
          item.may_remove
            ? h(
                'button',
                {
                  type: 'button',
                  class: 'btn small danger-text',
                  'data-act': 'remove',
                  onclick: () => removeForGood(item),
                },
                t('Remove for good'),
              )
            : null,
        ),
      );
    }

    async function draw() {
      let items;
      try {
        items = await api.trash();
      } catch (e) {
        ui.reportError(e, t('Loading the trash'));
        return;
      }
      clear(list);
      if (!items.length) {
        list.append(
          h(
            'div',
            { class: 'empty' },
            h('p', {}, t('The trash is empty.')),
            h(
              'p',
              { class: 'muted' },
              tn(
                days(),
                'A page, a file, a folder or a site you delete stays here for {n} day, with the drafts of its pages.',
                'A page, a file, a folder or a site you delete stays here for {n} days, with the drafts of its pages.',
              ),
            ),
          ),
        );
        return;
      }
      list.append(
        h(
          'table',
          { class: 'table trash' },
          h(
            'thead',
            {},
            h(
              'tr',
              {},
              h('th', {}, t('Deleted')),
              h('th', {}, t('Site')),
              h('th', {}, t('By')),
              h('th', {}, t('Gone for good on')),
              h('th', {}, ''),
            ),
          ),
          h('tbody', {}, items.map(row)),
        ),
      );
    }
    await draw();
  }

  C.trash = { deleted, deletedAll, note, restore };
  C.views.trash = trashView;
})();
