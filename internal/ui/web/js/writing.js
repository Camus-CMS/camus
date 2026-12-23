// What the AI service can do with the text of a field, for its menu in the form (js/ai.js) and in the page that is
// edited directly (inline/write.js).
(function () {
  'use strict';
  const C = window.Camus;
  const { t } = C;

  // The kinds of field a text is written for, by the type of the field.
  const KINDS = { text: 'line', textarea: 'plain', blocks: 'markdown' };

  // The ways of writing and revising the text of a field, as far as they fit it: a teaser and a description for
  // search engines come from the texts of the whole page, for the fields with those names.
  function actionsFor(field) {
    const actions = [];
    if (field.type !== 'text') actions.push(['draft', t('Write from notes …')]);
    actions.push(['improve', t('Improve')], ['shorten', t('Shorten')]);
    if (field.name === 'teaser' || field.name === 'intro') actions.push(['teaser', t('Write a teaser from the page')]);
    if (field.name === 'description') actions.push(['description', t('Write a description from the page')]);
    actions.push(['ask', t('Revise as I say …')]);
    return actions;
  }

  // Whether an action revises the text there is, and so needs one.
  const revises = (action) => ['improve', 'shorten', 'ask'].includes(action);

  C.writing = { KINDS, actionsFor, revises };
})();
