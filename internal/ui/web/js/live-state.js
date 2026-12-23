// Whether a page is live as it is saved, in a few words: the chip beside "Saved" in the editor (js/publish-page.js) and
// the one in the bar of direct editing (inline/publish.js), which loads this file too.
//
//   C.liveState(change)   change: what GET /_camus/api/changes says of the page, or nothing where it is live as saved.
//                         → { kind, label, moving }: kind is ok, added, modified or draft (on its way: published,
//                         scheduled or waiting for approval as it is); moving while its release is being prepared,
//                         which another look soon sees done.
(function () {
  'use strict';
  const C = window.Camus;
  const { i18n, t } = C;

  C.liveState = (change) => {
    if (!change) return { kind: 'ok', label: t('Live as saved') };
    // what was published or submitted, unless the page was changed again since
    if (change.preparing && !change.preparing_changed)
      return { kind: 'draft', label: t('being published'), moving: true };
    if (change.pending && !change.pending_changed) {
      if (!change.scheduled) return { kind: 'draft', label: t('waits for approval') };
      const at = new Date(change.live_at);
      const time = isNaN(at)
        ? change.live_at || ''
        : at.toLocaleString(i18n.locale, { dateStyle: 'medium', timeStyle: 'short' });
      return { kind: 'draft', label: t('goes live on {time}', { time }) };
    }
    return change.kind === 'added'
      ? { kind: 'added', label: t('Never published') }
      : { kind: 'modified', label: t('Changes not live yet') };
  };
})();
