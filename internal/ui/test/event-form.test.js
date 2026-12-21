'use strict';
// The form of an event: its fields in two tabs, when and where, then the texts and images, and an extension's fields
// where it puts them (the extension Culture of the site Kulturkreis: the category first among the texts, the doors
// after the start, admission and tickets in a tab of their own). The notes on single dates show once the event
// repeats; the start it moved from only while it takes place and does not repeat, and the note on its date only while
// it does not repeat.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const FILE = 'sites/kulturkreis/programm/musik/2027/test-night.yaml';
const FILES = {
  [FILE]: 'type: event\ntitle: Test night\nfields:\n  start: "2027-05-07T20:00"\n  location: Hall\n',
};

const field = (ui, name) => ui.q('.schema-field[data-field=' + name + ']');
const tabNames = (ui) => ui.qa('.schema-tabs [role=tab]').map((tab) => ui.text(tab));
const fieldsIn = (ui, group) =>
  ui.qa('.schema-panel[data-group=' + group + '] > .schema-field').map((box) => box.dataset.field);

test('The form of an event has tabs, and the fields of an extension stand where it puts them', async (t) => {
  const server = await startServer({ files: FILES, sites: ['demo', 'kulturkreis'] });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/edit/' + FILE, { ready: '.schema-field[data-field=repeat]' });
  ui.closeAfter(t);

  assert.deepEqual(tabNames(ui), ['Termin und Ort', 'Text und Bilder', 'Eintritt und Tickets']);
  assert.deepEqual(fieldsIn(ui, 'date'), [
    'start',
    'doors',
    'end',
    'repeat',
    'date_notes',
    'status',
    'moved_from',
    'date_note',
    'venue',
    'location',
    'address',
  ]);
  assert.deepEqual(fieldsIn(ui, 'text'), ['category', 'teaser', 'image', 'image_alt', 'images', 'body', 'elements']);
  assert.deepEqual(fieldsIn(ui, 'tickets'), ['price', 'ticket_url', 'sold_out']);
  assert.equal(ui.q('.schema-panel[data-group=date]').hidden, false, 'when and where come first');

  // the status in words; the start it moved from while it takes place, the note on its date while it does not repeat
  const status = ui.q('select', field(ui, 'status'));
  assert.deepEqual(
    [...status.options].map((option) => ui.text(option)),
    ['–', 'Fällt aus', 'Verschoben, neuer Termin folgt'],
  );
  assert.equal(ui.text(ui.q('label', field(ui, 'moved_from'))), 'Verlegt vom');
  assert.equal(field(ui, 'moved_from').hidden, false, 'an event that takes place can have moved');
  assert.equal(field(ui, 'date_note').hidden, false, 'an event that does not repeat has a note on its date');
  ui.set(status, 'cancelled');
  await ui.waitFor(() => field(ui, 'moved_from').hidden, 'no start before for a cancelled event');
  assert.equal(field(ui, 'date_note').hidden, false, 'a cancelled event says why');
  ui.set(status, '');
  await ui.waitFor(() => !field(ui, 'moved_from').hidden, 'the start before again, once it takes place');

  // the notes on single dates show once the event repeats, instead of the note on its date and the start it moved from
  assert.equal(field(ui, 'date_notes').hidden, true, 'no notes on dates while the event does not repeat');
  ui.set(ui.q('[data-repeat=every]', field(ui, 'repeat')), 'week');
  await ui.waitFor(() => !field(ui, 'date_notes').hidden, 'the notes on dates of a weekly event');
  assert.equal(field(ui, 'date_note').hidden, true, 'a series has notes per date');
  assert.equal(field(ui, 'moved_from').hidden, true, 'a series moves single dates');
  assert.equal(field(ui, 'status').hidden, false, 'a whole series can be cancelled');
});
