// Preview links (see previewlinks_api.go and the package previewlink): an address that shows a page, or a folder with
// everything in it, as it is saved now, before it is published, to whoever has it, without signing in, for some days.
// The dialog of a page or a folder makes one and lists those that show it, to copy again or to withdraw; the dashboard
// lists the user's own.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, baseName, clear, copyText, fmtDate, h, icon, put, state, t, tn, ui, workspace } = C;

  const DAYS = [1, 3, 7, 14, 30, 90, 365]; // what the dialog offers, up to what the server allows

  // Whether the server makes preview links, and for how many days at most (0: it makes none).
  const maxDays = () => (state.me && state.me.preview_link_days) || 0;

  // The address of a link as whoever gets it opens it.
  const addressOf = (link) => location.origin + link.path;

  // What a link shows, in words: its first page or folder, and how many more.
  function shows(link) {
    const all = [...(link.pages || []), ...(link.folders || []).map((folder) => folder + '/')];
    const first = all.length ? all[0].replace(/^\/sites\/[^/]+/, '').replace(/\.ya?ml$/, '') || '/' : '';
    return all.length > 1 ? t('{first} and {n} more', { first, n: all.length - 1 }) : first;
  }

  // The line of a link: until when it works, for whom, when it was opened last.
  function about(link) {
    return [
      t('until {date}', { date: fmtDate(link.expires) }),
      link.note || null,
      link.last_used ? t('opened {date}', { date: fmtDate(link.last_used) }) : t('not opened yet'),
      link.mine ? null : t('by {name}', { name: link.author || link.created_by }),
      link.workspace ? t('workspace {name}', { name: link.workspace }) : null,
    ]
      .filter(Boolean)
      .join(' · ');
  }

  async function copy(link) {
    await copyText(addressOf(link));
    ui.toast(t('Link copied.'), 'success');
  }

  // Withdraws a link after asking; true when it was withdrawn.
  async function withdraw(link) {
    const sure = await ui.confirmDialog({
      title: t('Withdraw the preview link?'),
      message: t('Whoever has the link can no longer open it. This cannot be undone.'),
      confirmLabel: t('Withdraw'),
      danger: true,
    });
    if (!sure) return false;
    try {
      await api.deletePreviewLink(link.id);
    } catch (e) {
      ui.reportError(e, t('Withdraw the preview link'));
      return false;
    }
    ui.toast(t('The preview link was withdrawn.'), 'success');
    return true;
  }

  // The buttons of a link: copy its address, withdraw it.
  function buttons(link, onWithdrawn) {
    return [
      h(
        'button',
        { type: 'button', class: 'btn small', 'data-act': 'copy-link', onclick: () => copy(link) },
        icon('copy'),
        t('Copy link'),
      ),
      h(
        'button',
        {
          type: 'button',
          class: 'btn small danger-text',
          'data-act': 'withdraw-link',
          onclick: async () => {
            if (await withdraw(link)) onWithdrawn();
          },
        },
        t('Withdraw'),
      ),
    ];
  }

  // dialog({site, path, isDir, title}): makes a preview link of a page (path: its resource path) or a folder, and lists
  // those that show it.
  async function dialog({ path, isDir, title }) {
    const max = maxDays();
    if (!max) return;
    const offered = DAYS.filter((n) => n < max).concat(max);
    const days = h(
      'select',
      { 'data-field': 'days' },
      offered.map((n) =>
        h('option', { value: String(n), selected: n === Math.min(7, max) }, tn(n, '{n} day', '{n} days')),
      ),
    );
    const note = h('input', {
      type: 'text',
      maxlength: 200,
      'data-field': 'note',
      placeholder: t('For whom, say'),
    });
    const made = h('div', { class: 'preview-link-made', hidden: true });
    const existing = h('div', { class: 'preview-link-list' });
    const current = workspace();
    const what = isDir
      ? t('the folder {folder} with everything in it', { folder: title || baseName(path) })
      : t('the page “{title}”', { title: title || baseName(path) });

    async function load() {
      let links;
      try {
        links = await api.previewLinks({ path });
      } catch (e) {
        put(clear(existing), h('p', { class: 'banner error' }, e.message));
        return;
      }
      if (!links.length) {
        clear(existing);
        return;
      }
      put(
        clear(existing),
        h('h3', {}, t('Links that show it')),
        h(
          'ul',
          { class: 'dash-list' },
          links.map((link) =>
            h(
              'li',
              { 'data-link': link.id },
              h('span', {}, about(link)),
              h('span', { class: 'row' }, buttons(link, load)),
            ),
          ),
        ),
      );
    }

    const dlg = ui.modal({
      title: t('Preview link'),
      wide: true,
      content: [
        h(
          'p',
          {},
          t(
            'A preview link shows {what} as it is saved now, before it is published, to whoever has the link, without signing in. What is saved later shows as well.',
            { what },
          ),
        ),
        current
          ? h('p', { class: 'muted' }, t('It shows the workspace {name}.', { name: current.title || current.name }))
          : null,
        h('p', { class: 'muted small' }, t('Changes in direct editing that are not saved yet do not show.')),
        h(
          'div',
          { class: 'row wrap preview-link-form' },
          h('label', { class: 'stack' }, t('Valid for'), days),
          h('label', { class: 'stack grow' }, t('Note'), note),
        ),
        made,
        existing,
      ],
      actions: [
        { label: t('Close'), onClick: (close) => close(null) },
        {
          label: t('Make link'),
          kind: 'primary',
          onClick: async () => {
            let link;
            try {
              link = await api.createPreviewLink({ paths: [path], days: Number(days.value), note: note.value });
            } catch (e) {
              ui.reportError(e, t('Make the preview link'));
              return;
            }
            const copied = await copyText(addressOf(link));
            put(
              clear(made),
              h('p', { class: 'preview-link-label' }, t('The new link')),
              h(
                'div',
                { class: 'row' },
                h('input', {
                  type: 'text',
                  class: 'grow',
                  'aria-label': t('The new link'),
                  readonly: true,
                  value: addressOf(link),
                  'data-field': 'address',
                  onfocus: (e) => e.target.select(),
                }),
                h(
                  'button',
                  { type: 'button', class: 'btn', 'data-act': 'copy-new-link', onclick: () => copy(link) },
                  icon('copy'),
                  t('Copy link'),
                ),
              ),
            );
            made.hidden = false;
            note.value = '';
            ui.toast(copied ? t('The link was made and copied.') : t('The link was made.'), 'success');
            await load();
          },
        },
      ],
    });
    load();
    await dlg.closed;
  }

  // The card of the dashboard: the user's links that still work, the one that ends first on top; null without any.
  async function card(refill, shown) {
    if (!maxDays()) return null;
    const links = (await api.previewLinks()).filter((link) => link.mine);
    if (!links.length) return null;
    links.sort((a, b) => String(a.expires).localeCompare(String(b.expires)));
    return {
      count: links.length,
      content: h(
        'ul',
        { class: 'dash-list' },
        links
          .slice(0, shown)
          .map((link) =>
            h(
              'li',
              { 'data-link': link.id },
              h(
                'div',
                { class: 'dash-main' },
                h('a', { href: addressOf(link), target: '_blank', rel: 'noopener' }, link.site + ' ' + shows(link)),
                h('small', { class: 'muted' }, about(link)),
              ),
              h('div', { class: 'dash-chips' }, buttons(link, refill)),
            ),
          ),
      ),
    };
  }

  C.previewLinks = { dialog, card, maxDays };
})();
