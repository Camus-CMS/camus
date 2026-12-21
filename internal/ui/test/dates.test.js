'use strict';
// A field for a date or a time says "not set" while it is empty, where Safari would show the day of today as if the
// field held it, and a button beside it empties it (js/datefield.js): in the form of the editor, here with the times an
// element is shown from and until; in the page, see the settings of an element in elements-inline.test.js.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const FILE = 'sites/blog/posts/tickets.yaml';
const FILES = {
  [FILE]: `type: article
title: Tickets
fields:
  elements:
    - type: text
      body: The sale begins soon.
      shown_from: "2027-01-01T09:00"
`,
};

test('An empty date says it is not set, and a date that is set is emptied with the button beside it', async (t) => {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/edit/' + FILE, { ready: '.section' });
  ui.closeAfter(t);
  const byLabel = (name) => {
    const label = ui.qa('label').find((candidate) => ui.text(candidate) === name);
    assert.ok(label, 'a field "' + name + '"');
    return ui.q('#' + label.htmlFor);
  };
  const from = byLabel('Sichtbar ab');
  const until = byLabel('Sichtbar bis');
  await ui.openTabOf(from); // the tab of the display
  const parts = (input) => {
    const wrapper = input.closest('.date-field');
    return { wrapper, unset: ui.q('.date-unset', wrapper), clear: ui.q('button.date-clear', wrapper) };
  };

  // empty: "not set" stands over it, which a screen reader leaves to the input itself; there is nothing to empty
  const empty = parts(until);
  assert.equal(empty.wrapper.hasAttribute('data-empty'), true);
  assert.equal(ui.text(empty.unset), 'nicht gesetzt');
  assert.equal(empty.unset.getAttribute('aria-hidden'), 'true');
  assert.equal(empty.clear.hidden, true);
  // a date typed in: the button empties it again
  ui.set(until, '2027-02-01T18:00');
  assert.equal(empty.wrapper.hasAttribute('data-empty'), false);
  assert.equal(empty.clear.hidden, false);
  assert.equal(empty.clear.getAttribute('aria-label'), 'Leeren');

  // set: the button empties it, tells the form as typing would, and gives the field the focus
  const set = parts(from);
  assert.equal(from.value, '2027-01-01T09:00');
  assert.equal(set.wrapper.hasAttribute('data-empty'), false);
  ui.click(set.clear);
  assert.equal(from.value, '');
  assert.equal(set.wrapper.hasAttribute('data-empty'), true);
  assert.equal(set.clear.hidden, true);
  assert.equal(ui.window.document.activeElement, from);

  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => !/shown_from/.test(server.read(FILE)), 'saved without the time it was shown from');
  assert.match(server.read(FILE), /shown_until: "?2027-02-01T18:00"?/);
});
