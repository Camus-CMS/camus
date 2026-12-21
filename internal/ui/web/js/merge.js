// Merging two versions of a page that were changed apart from the same one (see workspace_merge.go and
// drafts_merge.go): what only the other version changed comes from it, a text both changed in different lines is put
// together line by line, and for every field both changed, and every passage of a text both changed in the same lines,
// the user chooses one version (a passage can keep both).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, h, t, tn, ui } = C;

  // The dialog of a merge. opts: title; proposal (conflicts, taken, combined, base_known, as the server proposes the
  // merge); ours and theirs, the names of the two versions, and both, the choice of a passage that keeps both (said
  // with the names where there is none); taken (the names of the fields that come from the other version → the note
  // that says so); baseUnknown, the warning where the version both began from is not known any more; send (the choices
  // → true once merged, else the dialog stays). It resolves to true once merged.
  C.mergeDialog = (opts) => {
    const { proposal } = opts;
    const choices = {};
    const keys = [];
    const shown = (side) =>
      side.exists
        ? h('div', { class: 'merge-value' }, side.text)
        : h('div', { class: 'merge-value muted' }, side.none || t('(none)'));
    const option = (key, choice, label, side) =>
      h(
        'label',
        { class: 'merge-option', 'data-choice': choice },
        h(
          'span',
          { class: 'merge-head' },
          h('input', {
            type: 'radio',
            name: 'merge-' + key,
            value: choice,
            onchange: () => {
              choices[key] = choice;
              update();
            },
          }),
          ' ',
          label,
        ),
        side ? shown(side) : null,
      );
    const lines = (text = '') => ({ exists: text !== '', text: text.replace(/\n$/, ''), none: t('(no lines)') });
    // the lines around passages to choose, as many as tell where they are (empty ones at the ends tell nothing)
    const context = (text, first, last) => {
      const all = text.split('\n');
      while (all.length && !all[0].trim()) all.shift();
      while (all.length && !all[all.length - 1].trim()) all.pop();
      let shownLines = all;
      if (first && all.length > 2) shownLines = ['…', ...all.slice(-2)];
      else if (last && all.length > 2) shownLines = [...all.slice(0, 2), '…'];
      else if (all.length > 5) shownLines = [...all.slice(0, 2), '…', ...all.slice(-2)];
      return shownLines.length ? h('div', { class: 'merge-value merge-context muted' }, shownLines.join('\n')) : null;
    };
    const choose = (conflict) => {
      if (!conflict.passages) {
        keys.push(conflict.path);
        return [
          option(conflict.path, 'ours', opts.ours, conflict.ours),
          option(conflict.path, 'theirs', opts.theirs, conflict.theirs),
        ];
      }
      return conflict.passages.map((passage, k, all) => {
        if (!passage.key) return context(passage.text, k === 0, k === all.length - 1);
        keys.push(passage.key);
        return h(
          'div',
          { class: 'merge-passage', 'data-key': passage.key },
          option(passage.key, 'ours', opts.ours, lines(passage.ours)),
          option(passage.key, 'theirs', opts.theirs, lines(passage.theirs)),
          option(
            passage.key,
            'both',
            opts.both || t('Both: first {first}, then {second}', { first: opts.ours, second: opts.theirs }),
          ),
        );
      });
    };
    const fields = proposal.conflicts.map((conflict) =>
      h(
        'fieldset',
        { class: 'merge-field', 'data-path': conflict.path },
        h('legend', {}, conflict.field),
        choose(conflict),
      ),
    );
    const named = (list) => list.map((f) => f.field).join(', ');
    const count = keys.length;
    const dlg = ui.modal({
      title: opts.title,
      content: [
        h(
          'p',
          {},
          count
            ? tn(
                count,
                'Both versions changed one place differently: choose which version it keeps. Everything else is merged.',
                'Both versions changed {n} places differently: choose for each which version it keeps. Everything else is merged.',
              )
            : t('The two versions merge without a question.'),
        ),
        proposal.taken.length
          ? h('p', { class: 'muted small', 'data-info': 'taken' }, opts.taken(named(proposal.taken)))
          : null,
        proposal.combined.length
          ? h(
              'p',
              { class: 'muted small', 'data-info': 'combined' },
              t('Put together line by line: {fields}', { fields: named(proposal.combined) }),
            )
          : null,
        proposal.base_known ? null : h('p', { class: 'banner warn', 'data-info': 'base-unknown' }, opts.baseUnknown),
        fields,
      ],
    });
    const update = () =>
      dlg.setActions([
        { label: t('Cancel'), onClick: (close) => close(false) },
        {
          label: t('Merge'),
          kind: 'primary',
          disabled: keys.some((key) => !choices[key]),
          onClick: async (close) => {
            if (await opts.send(choices)) close(true);
          },
        },
      ]);
    update();
    return dlg.closed.then((merged) => merged === true);
  };

  // The question when saving a draft finds the page saved by somebody else since the draft began (or deleted): merge
  // the two ('merge'), save the draft over it ('force'), or nothing (null). data is the answer of the server (who saved
  // or deleted the page, and for a save the page as the draft began and as it is now: what they changed); site is the
  // site of the page.
  C.askDraftChanged = (data, site) => {
    const gone = data.conflict === 'gone';
    const changed = !gone && typeof data.yaml === 'string';
    return ui.modal({
      title: t('The page has changed'),
      wide: changed,
      content: [
        h(
          'p',
          {},
          C.presence.changedBy(data.by, gone),
          ' ',
          gone
            ? t('If you save your draft, the page is created again.')
            : t(
                'Merge your draft with their changes, or save your draft anyway: then it replaces the whole page and their changes are lost.',
              ),
          gone ? '' : ' ' + C.presence.willBeTold(data.by),
        ),
        changed
          ? h(
              'details',
              { class: 'their-changes-box' },
              h('summary', {}, t('What changed')),
              C.presence.changes(data.origin || '', data.yaml, site),
            )
          : null,
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(null) },
        { label: t('Save my draft anyway'), kind: 'danger', onClick: (close) => close('force') },
        gone ? null : { label: t('Merge …'), kind: 'primary', onClick: (close) => close('merge') },
      ].filter(Boolean),
    }).closed;
  };

  // Merges the user's draft of a page with what was saved since it began, and saves the merge into the page (see
  // drafts_merge.go). It resolves to the answer of saving, or null where nothing was merged.
  C.mergeDraft = async (path, page) => {
    let proposal;
    try {
      proposal = await api.draftMergeProposal(path);
    } catch (e) {
      ui.reportError(e, t('Merging the draft'));
      return null;
    }
    let saved = null;
    const merged = await C.mergeDialog({
      title: t('Merge your draft of “{page}”', { page }),
      proposal,
      ours: t('Your draft'),
      theirs: t('Saved version'),
      both: t('Both: first your draft, then the saved version'),
      taken: (fields) => t('From the saved version: {fields}', { fields }),
      baseUnknown: t(
        'What the page was when your draft began is not known: every field the two versions hold differently is a choice, and what only one of them holds stays.',
      ),
      send: async (choices) => {
        try {
          saved = await api.mergeDraft({ path, state: proposal.state, choices });
          return true;
        } catch (e) {
          ui.reportError(e, t('Merging the draft'));
          return false;
        }
      },
    });
    return merged ? saved : null;
  };
})();
