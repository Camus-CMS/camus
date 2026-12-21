// Maintenance (administrators only): garbage collection with a dry run.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, fmtBytes, h, state, t, tn, ui } = C;
  C.views = C.views || {};

  async function maintenanceView(root) {
    if (!state.me.admin) {
      root.append(h('div', { class: 'empty' }, h('p', {}, t('You need the role “admin” for this.'))));
      return;
    }
    const keep = h('input', { type: 'number', min: '1', value: '10', 'aria-label': t('Keep the newest releases') });
    const unact = h('input', {
      type: 'number',
      min: '0',
      value: '0',
      'aria-label': t('Delete releases that were never live after days'),
    });
    const act = h('input', {
      type: 'number',
      min: '0',
      value: '0',
      'aria-label': t('Delete releases that were live after days'),
    });
    const out = h('div', {});
    const days = (n) => (Number(n) > 0 ? Number(n) * 24 + 'h' : '');

    async function run(dry) {
      const body = {
        dry_run: dry,
        keep_last: Number(keep.value) || 10,
        prune_unactivated_older_than: days(unact.value),
        prune_activated_older_than: days(act.value),
      };
      let result;
      try {
        result = await api.gc(body);
      } catch (e) {
        ui.reportError(e, t('Clean up'));
        return;
      }
      const pruned = result.releases_pruned.length;
      const held = (result.releases_held || []).length;
      clear(out).append(
        h(
          'div',
          { class: 'card' },
          h('h3', {}, dry ? t('Dry run: this would be deleted') : t('Cleaned up')),
          h(
            'ul',
            {},
            h(
              'li',
              {},
              t('{blobs} file contents, {trees} directories ({size})', {
                blobs: result.blobs_removed,
                trees: result.trees_removed,
                size: fmtBytes(result.bytes_freed),
              }),
            ),
            h(
              'li',
              {},
              tn(pruned, '{n} release', '{n} releases') + (pruned ? ': ' + result.releases_pruned.join(', ') : ''),
            ),
            held
              ? h(
                  'li',
                  {},
                  tn(held, '{n} release stays as evidence', '{n} releases stay as evidence') +
                    ': ' +
                    result.releases_held.join(', '),
                )
              : null,
            h(
              'li',
              {},
              t('{kept} releases stay; {young} new objects are still too fresh to delete.', {
                kept: result.releases_kept,
                young: result.skipped_young,
              }),
            ),
          ),
          dry && (result.blobs_removed || result.trees_removed || pruned)
            ? h(
                'button',
                {
                  type: 'button',
                  class: 'btn danger',
                  onclick: async () => {
                    if (
                      await ui.confirmDialog({
                        title: t('Really clean up?'),
                        message: t(
                          'Deleted releases cannot be restored; there is no rollback or audit for them afterwards.',
                        ),
                        confirmLabel: t('Clean up'),
                        danger: true,
                      })
                    )
                      run(false);
                  },
                },
                t('Run now'),
              )
            : null,
        ),
      );
    }

    root.append(
      h('div', { class: 'page-head' }, h('h1', {}, t('Maintenance'))),
      h(
        'section',
        { class: 'card' },
        h('header', { class: 'card-head' }, h('h3', {}, t('Clean up (garbage collection)'))),
        h(
          'p',
          { class: 'muted' },
          t(
            'Removes file contents no release needs any more (e.g. from rejected publishes). Releases are only deleted when you set that explicitly below.',
          ),
        ),
        h(
          'div',
          { class: 'grid-3' },
          h('label', { class: 'stack' }, t('Keep the newest releases'), keep),
          h('label', { class: 'stack' }, t('Delete releases that were never live after … days (0 = never)'), unact),
          h('label', { class: 'stack' }, t('Delete releases that were live after … days (0 = never)'), act),
        ),
        h(
          'footer',
          {},
          h('button', { type: 'button', class: 'btn primary', onclick: () => run(true) }, t('Check (dry run)')),
        ),
      ),
      out,
    );
  }

  C.views.maintenance = maintenanceView;
})();
