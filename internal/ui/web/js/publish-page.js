// Publishing from the editor (see view-editor.js): beside "Saved", whether the page is live as it is saved; and the
// button that takes it live. What goes live is chosen in a dialog: the page as saved, with the images and files it
// shows (with_files, see own_changes.go), or all the changes the user wrote, from a list (C.ownChoice). The check, the
// note and the time follow as under "Changes" (C.publishing.flow); who may not publish submits it for approval.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, fmtDate, h, ownChoice, publishing, t, tn, ui } = C;

  // The state of the page at path against the live site, as a chip; update() asks the server again (after a save or a
  // publish). It stays hidden where the server cannot tell.
  function liveState(path) {
    const chip = h('span', { class: 'chip', 'data-info': 'live-state', hidden: true });
    async function update() {
      let data;
      try {
        data = await api.changes({ path, limit: 1 });
      } catch {
        chip.hidden = true;
        return null;
      }
      const change = data.changes[0];
      const [cls, label] = !change
        ? ['ok', t('Live as saved')]
        : change.preparing && !change.preparing_changed
          ? ['draft', t('being published')]
          : change.pending && !change.pending_changed
            ? change.scheduled
              ? ['draft', t('goes live on {time}', { time: fmtDate(change.live_at) })]
              : ['draft', t('waits for approval')]
            : change.kind === 'added'
              ? ['added', t('Never published')]
              : ['modified', t('Changes not live yet')];
      chip.className = 'chip ' + cls;
      chip.textContent = label;
      chip.hidden = false;
      return change || null;
    }
    return { el: chip, update };
  }

  // The button that publishes from the editor. opts: path of the page, title() its title, site the name of its site,
  // prepare() saves what is not saved yet (false: it could not, nothing goes live), done() follows a publish or a
  // submission.
  function button(opts) {
    const me = () => C.state.me || {};
    const direct = () => publishing.canPublish() && publishing.publishesScope('site:' + opts.site);
    const btn = h(
      'button',
      {
        type: 'button',
        class: 'btn',
        'data-act': 'publish-page',
        hidden: !publishing.canAct(),
        onclick: () => ui.busy(btn, run),
      },
      direct() ? t('Publish …') : t('Submit for approval …'),
    );

    async function run() {
      if (!(await opts.prepare())) return;
      let data;
      try {
        data = await api.changes({ limit: 5000, authors: 'true' });
      } catch (e) {
        ui.reportError(e, t('Loading the changes'));
        return;
      }
      const pageChange = data.changes.find((change) => change.path === opts.path) || null;
      const own = ownChoice(data.changes, me().user);
      if (!pageChange && !own.count) {
        ui.toast(t('Nothing to publish: the page is live as saved, and you have no other changes.'), 'info');
        return;
      }
      const chosen = await choose(pageChange, own, data.truncated);
      if (!chosen) return;
      const ownDirect = () =>
        publishing.canPublish() && own.scopes().every((scope) => publishing.publishesScope(scope));
      const sent = await publishing.flow(chosen.selection, chosen.page ? direct() : ownDirect());
      if (sent) opts.done();
    }

    // The dialog that chooses what goes live: the page, or all the user's changes (own). It resolves to the selection
    // and whether it is the page, or null.
    function choose(pageChange, own, truncated) {
      const name = 'publish-what';
      const pageRadio = h('input', {
        type: 'radio',
        name,
        value: 'page',
        checked: !!pageChange,
        disabled: !pageChange,
        'data-choice': 'page',
        onchange: () => update(),
      });
      const ownRadio = h('input', {
        type: 'radio',
        name,
        value: 'own',
        checked: !pageChange,
        disabled: !own.count,
        'data-choice': 'own',
        onchange: () => update(),
      });
      const ownList = h('div', { class: 'own-list', hidden: true }, own.el);
      const option = (radio, label, note) =>
        h(
          'label',
          { class: 'check publish-choice' },
          radio,
          ' ',
          h('span', {}, h('strong', {}, label), h('br'), h('span', { class: 'muted small' }, note)),
        );
      const content = [
        h(
          'fieldset',
          { class: 'publish-what' },
          h('legend', {}, t('What is to go live?')),
          option(
            pageRadio,
            t('This page'),
            pageChange
              ? t('“{title}” as saved, with the images and files it shows.', { title: opts.title() })
              : t('It is live as saved.'),
          ),
          option(
            ownRadio,
            t('All my changes'),
            own.count
              ? tn(
                  own.count,
                  'The one change you made that is not live yet.',
                  'The {n} changes you made that are not live yet, to choose from.',
                )
              : t('You have no changes that are not live yet.'),
          ),
        ),
        ownList,
        truncated ? h('p', { class: 'muted' }, t('The list is shortened; the numbers above are complete.')) : null,
      ];
      const pickPage = () => pageRadio.checked;
      const actions = () => [
        { label: t('Cancel'), onClick: (close) => close(null) },
        {
          label: pickPage() ? t('Check …') : t('Check selection …'),
          kind: 'primary',
          onClick: (close) => {
            if (pickPage()) {
              close({ page: true, selection: { paths: [opts.path], with_files: true } });
              return;
            }
            const selection = own.selection();
            if (!selection) {
              ui.toast(t('Choose at least one change.'), 'error');
              return;
            }
            close({ page: false, selection });
          },
        },
      ];
      const dlg = ui.modal({
        title: direct() ? t('Publish') : t('Submit for approval'),
        wide: true,
        content,
        actions: actions(),
      });
      function update() {
        ownList.hidden = pickPage();
        dlg.setActions(actions());
      }
      update();
      return dlg.closed;
    }

    return btn;
  }

  C.publishPage = { button, liveState };
})();
