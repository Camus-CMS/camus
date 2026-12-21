// The user's drafts, as other views need them: the question what becomes of a draft when its editor is left, and the
// chip that marks a draft (in the content list, in the list of drafts).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, h, icon, state, t, tn, ui } = C;

  const UNSAVED = () => t('There are unsaved changes. Leave the page anyway?');

  // What becomes of a draft when its editor is left: kept for later, or thrown away. Whoever always keeps drafts (their
  // settings) is not asked, unless changes could not go into the draft (lost). Resolves to "keep", "discard" or "stay".
  async function leaveDraft({ lost }) {
    const settings = (state.me && state.me.settings) || {};
    if (settings.keep_drafts) return !lost || window.confirm(UNSAVED()) ? 'keep' : 'stay';
    const always = h('input', { type: 'checkbox', 'data-field': 'keep-always' });
    const dlg = ui.modal({
      title: t('Keep the draft?'),
      content: [
        h(
          'p',
          {},
          t(
            'Your changes to this page are in a draft and not saved yet. Keep the draft to go on later, here or in the page, or throw it away.',
          ),
        ),
        lost
          ? h(
              'p',
              { class: 'banner warn' },
              t('Your last changes could not go into the draft; they are lost when you leave.'),
            )
          : null,
        h('label', { class: 'check' }, always, ' ', t('Always keep my drafts from now on, without asking')),
      ],
      actions: [
        { label: t('Stay'), onClick: (close) => close('stay') },
        { label: t('Discard draft'), kind: 'danger', onClick: (close) => close('discard') },
        { label: t('Keep draft'), kind: 'primary', onClick: (close) => close('keep') },
      ],
    });
    const keep = dlg.foot.querySelector('.btn.primary');
    if (keep) keep.focus(); // Enter keeps the draft (the dialog would focus the checkbox first)
    const choice = (await dlg.closed) || 'stay';
    if (choice === 'keep' && always.checked) {
      try {
        state.me.settings = await api.saveSettings({ keep_drafts: true });
        ui.toast(t('Drafts are kept from now on. You can change that in your settings.'), 'success');
      } catch (e) {
        ui.reportError(e, t('Saving the setting'));
      }
    }
    return choice;
  }

  // The chip of a draft: a draft, or the drafts in a folder (count). One whose page was saved since it began or is gone
  // is a conflict.
  function draftChip(draft, count) {
    const conflict = !!(draft.stale || draft.gone);
    const label = count
      ? tn(count, '{n} draft', '{n} drafts')
      : draft.gone
        ? t('Draft · page deleted')
        : draft.stale
          ? t('Draft · conflict')
          : t('Draft');
    const title = count
      ? conflict
        ? t('Your drafts of pages in this folder; one of the pages was saved since your draft of it began')
        : t('Your drafts of pages in this folder')
      : draft.gone
        ? t('The page was deleted after your draft began: saving the draft creates it again')
        : draft.stale
          ? t('The page was saved since your draft began: saving the draft would replace that')
          : t('You have a draft of this page that is not saved yet');
    return h(
      'span',
      { class: ['chip', conflict ? 'conflict' : 'draft'], title, 'data-draft': conflict ? 'conflict' : 'draft' },
      icon('drafts'),
      label,
    );
  }

  Object.assign(C, { leaveDraft, draftChip });
})();
