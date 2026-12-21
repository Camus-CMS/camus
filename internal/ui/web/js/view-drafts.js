// Drafts: every page the user keeps a draft of (from the form or from editing in the page), with what happened to the
// page since, and saving or throwing a draft away from here.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, baseName, clear, draftChip, fmtDate, h, icon, openURL, siteByName, t, ui } = C;
  C.views = C.views || {};

  async function draftsView(root) {
    const list = h('div', {});
    root.append(
      h(
        'div',
        { class: 'page-head' },
        h('h1', {}, t('Drafts')),
        h('button', { type: 'button', class: 'btn', onclick: () => draw() }, t('Reload')),
      ),
      h(
        'p',
        { class: 'muted' },
        t('Your changes that are not saved yet, from the form and from editing in the page. Nobody else sees them.'),
      ),
      list,
    );

    // Saving from here: the draft becomes the page. If the page was saved since the draft began (or is gone), that is
    // asked first.
    async function save(draft, force) {
      try {
        await api.saveDraft({ path: draft.path, version: draft.version, force: !!force });
      } catch (e) {
        if (!(e instanceof api.ApiError)) throw e;
        if (e.status === 409 && (e.data.conflict === 'changed' || e.data.conflict === 'gone')) {
          const choice = await C.askDraftChanged(e.data, siteByName(draft.site));
          if (choice === 'force') save(draft, true);
          else if (choice === 'merge' && (await C.mergeDraft(draft.path, draft.title || baseName(draft.path)))) {
            ui.toast(t('Merged and saved. It goes live when you publish.'), 'success');
            draw();
          }
          return;
        }
        if (e.status === 409) {
          ui.toast(t('Your draft of this page was changed in another window. Reload the page to see it.'), 'error');
          draw();
          return;
        }
        ui.reportError(e, t('Save'));
        return;
      }
      ui.toast(t('Saved. It goes live when you publish.'), 'success');
      draw();
    }

    async function discard(draft) {
      if (
        !(await ui.confirmDialog({
          title: t('Discard the draft?'),
          message: t('All changes to “{page}” since it was last saved are lost.', {
            page: draft.title || baseName(draft.path),
          }),
          confirmLabel: t('Discard'),
          danger: true,
        }))
      )
        return;
      try {
        await api.discardDraft(draft.path);
      } catch (e) {
        ui.reportError(e, t('Discard'));
        return;
      }
      ui.toast(t('Draft of “{page}” discarded.', { page: draft.title || baseName(draft.path) }), 'success');
      draw();
    }

    async function draw() {
      let drafts;
      try {
        drafts = await api.drafts();
      } catch (e) {
        ui.reportError(e, t('Loading the drafts'));
        return;
      }
      if (C.updateBadge) C.updateBadge();
      clear(list);
      if (!drafts.length) {
        list.append(
          h(
            'div',
            { class: 'empty' },
            h('p', {}, t('You have no drafts.')),
            h(
              'p',
              { class: 'muted' },
              t('A draft begins with your first change to a page, in the form or in the page itself.'),
            ),
          ),
        );
        return;
      }
      const tbody = h(
        'tbody',
        {},
        drafts.map((draft) => {
          const site = siteByName(draft.site) || {};
          const rel = draft.path.slice((site.root || '').length);
          const name = draft.title || baseName(draft.path);
          return h(
            'tr',
            { 'data-path': draft.path },
            h(
              'td',
              {},
              draft.gone
                ? h('span', {}, icon('page'), name)
                : h('a', { href: '#/edit' + draft.path }, icon('page'), name),
              h('small', { class: 'muted' }, ' ', rel),
            ),
            h('td', {}, draft.site),
            h('td', {}, fmtDate(draft.updated)),
            h('td', {}, draftChip(draft)),
            h(
              'td',
              { class: 'actions' },
              draft.gone ? null : h('a', { class: 'btn small', href: '#/edit' + draft.path }, t('Edit')),
              draft.url
                ? h(
                    'a',
                    {
                      class: 'btn small',
                      target: '_blank',
                      rel: 'noopener',
                      title: t('Open the page in its real view and edit it right there'),
                      href: openURL(draft.site, draft.url),
                    },
                    icon('open-in-new'),
                    t('In page'),
                  )
                : null,
              h(
                'button',
                { type: 'button', class: 'btn small', 'data-act': 'save', onclick: () => save(draft) },
                t('Save'),
              ),
              h(
                'button',
                {
                  type: 'button',
                  class: 'btn small danger-text',
                  'data-act': 'discard',
                  onclick: () => discard(draft),
                },
                t('Discard'),
              ),
            ),
          );
        }),
      );
      list.append(
        h(
          'table',
          { class: 'table drafts' },
          h(
            'thead',
            {},
            h(
              'tr',
              {},
              h('th', {}, t('Page')),
              h('th', {}, t('Site')),
              h('th', {}, t('Last change')),
              h('th', {}, t('Status')),
              h('th', {}, ''),
            ),
          ),
          tbody,
        ),
      );
    }
    await draw();
  }

  C.views.drafts = draftsView;
})();
