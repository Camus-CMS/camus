'use strict';
// The rule of a recurring event (js/repeat-rule.js): how often, on which weekdays or which day of the month,
// until when, the days left out, and single dates cancelled or moved. The start is the first date; the choices follow
// it. Beside it the notes on single dates (the field date_notes), one line for each changed date and each noted one.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const FILE = 'sites/demo/termine/kurs.yaml';
const FILES = {
  [FILE]: 'type: event\ntitle: Kurs\nfields:\n  start: "2026-11-03T19:00"\n  location: Halle\n',
};

async function open(t, files = FILES) {
  const server = await startServer({ files });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/edit/' + FILE, { ready: '.schema-field[data-field=repeat]' });
  ui.closeAfter(t);
  return { server, ui };
}

const field = (ui, name) => ui.q('.schema-field[data-field=' + name + ']');
const rule = (ui) => field(ui, 'repeat');

test('A weekly rule with a second weekday, a last day and a day left out is saved as the field repeat', async (t) => {
  const { server, ui } = await open(t);
  assert.match(ui.text(rule(ui)), /Wiederholung/);
  assert.equal(ui.q('[data-repeat=every]', rule(ui)).value, '', 'it does not repeat yet');
  ui.set(ui.q('[data-repeat=every]', rule(ui)), 'week');

  const day = (code) => ui.q('.repeat-days input[value=' + code + ']', rule(ui));
  await ui.waitFor(() => day('tu'), 'the weekdays');
  assert.ok(day('tu').checked && day('tu').disabled, 'the weekday of the start is always one');
  ui.check(day('th'), true);

  ui.check(ui.q('input[type=radio][value=until]', rule(ui)), true);
  await ui.waitFor(() => ui.q('[data-repeat=until]', rule(ui)), 'the last day');
  assert.equal(ui.q('[data-repeat=until]', rule(ui)).value, '2026-11-03', 'it begins at the start');
  ui.set(ui.q('[data-repeat=until]', rule(ui)), '2026-12-31');
  ui.click(ui.q('[data-act=add-except]', rule(ui)));
  await ui.waitFor(() => ui.q('[data-repeat=except]', rule(ui)), 'a day to leave out');
  ui.set(ui.q('[data-repeat=except]', rule(ui)), '2026-12-29');

  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /repeat:/.test(server.read(FILE)), 'saved');
  const saved = server.read(FILE);
  assert.match(saved, /every: week/);
  assert.match(saved, /days:\s*(\[tu, th\]|\n\s*- tu\n\s*- th)/);
  assert.match(saved, /until: "?2026-12-31"?/);
  assert.match(saved, /except:\s*(\["?2026-12-29"?\]|\n\s*- "?2026-12-29"?)/);
  assert.doesNotMatch(saved, /interval|count|monthly/, 'only what the rule says');
});

test('A date of the series is cancelled and another moved to another day, at the time of the start', async (t) => {
  const { server, ui } = await open(t);
  ui.set(ui.q('[data-repeat=every]', rule(ui)), 'week');
  await ui.waitFor(() => ui.q('[data-act=add-change]', rule(ui)), 'the changed dates');
  assert.match(ui.text(rule(ui)), /Geänderte Termine/);

  const rows = () => ui.qa('[data-repeat=change-date]', rule(ui));
  ui.click(ui.q('[data-act=add-change]', rule(ui)));
  await ui.waitFor(() => rows().length === 1, 'a first date to change');
  ui.set(rows()[0], '2026-11-10');
  assert.equal(ui.q('[data-repeat=change-kind]', rule(ui)).value, 'cancelled', 'a new one is cancelled');

  ui.click(ui.q('[data-act=add-change]', rule(ui)));
  await ui.waitFor(() => rows().length === 2, 'a second date to change');
  ui.set(rows()[1], '2026-11-17');
  ui.set(ui.qa('[data-repeat=change-kind]', rule(ui))[1], 'moved');
  await ui.waitFor(() => ui.q('[data-repeat=change-to]', rule(ui)), 'where it moves to');
  const to = ui.q('[data-repeat=change-to]', rule(ui));
  assert.equal(to.type, 'datetime-local', 'the start has a time of day');
  assert.equal(to.value, '2026-11-17T19:00', 'it begins at the date, at the time of the start');
  ui.set(to, '2026-11-19T19:00');

  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /changes:/.test(server.read(FILE)), 'saved');
  const saved = server.read(FILE);
  assert.match(saved, /- date: "?2026-11-10"?\n\s*cancelled: true/);
  assert.match(saved, /- date: "?2026-11-17"?\n\s*to: "?2026-11-19T19:00"?/);
});

test('The monthly choices follow the start, and "does not repeat" takes the rule away', async (t) => {
  const { server, ui } = await open(t);
  ui.set(ui.q('[data-repeat=every]', rule(ui)), 'month');
  const choices = () => ui.qa('input[name$=-monthly]', rule(ui)).map((input) => ui.text(input.parentElement));
  await ui.waitFor(() => choices().length, 'the choices of a month');
  assert.deepEqual(choices(), ['Am 3.', 'Am ersten Dienstag'], 'the 3rd is the first Tuesday, not the last');

  // the start moves to the last Tuesday of November: the choices with it
  ui.set(field(ui, 'start').querySelector('input[type=datetime-local]'), '2026-11-24T19:00');
  await ui.waitFor(() => choices().length === 3, 'the last Tuesday');
  assert.deepEqual(choices(), ['Am 24.', 'Am vierten Dienstag', 'Am letzten Dienstag']);
  ui.check(ui.q('input[name$=-monthly][value=last]', rule(ui)), true);
  ui.check(ui.q('input[type=radio][value=count]', rule(ui)), true);
  await ui.waitFor(() => ui.q('[data-repeat=count]', rule(ui)), 'how many times');
  ui.set(ui.q('[data-repeat=count]', rule(ui)), '6');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /monthly: last/.test(server.read(FILE)), 'saved');
  assert.match(server.read(FILE), /every: month/);
  assert.match(server.read(FILE), /count: 6/);

  ui.set(ui.q('[data-repeat=every]', rule(ui)), '');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => !/repeat/.test(server.read(FILE)), 'the rule is gone');
  assert.match(server.read(FILE), /start: "?2026-11-24T19:00"?/);
});

test('A changed date has a line for its note, another date of the series gets one; they are saved as date_notes', async (t) => {
  const { server, ui } = await open(t, {
    [FILE]:
      FILES[FILE] +
      '  repeat:\n    every: week\n    count: 6\n    changes:\n      - {date: "2026-11-10", cancelled: true}\n',
  });
  const notes = () => field(ui, 'date_notes');
  assert.match(ui.text(notes()), /Hinweise zu Terminen/);
  const changed = await ui.waitFor(() => ui.q('[data-note="2026-11-10"]', notes()), 'the line of the changed date');
  assert.match(ui.text(changed.closest('.date-note-line')), /fällt aus/, 'it says what the rule does with it');
  ui.set(changed, 'The hall is closed.');

  ui.click(ui.q('[data-act=add-note]', notes()));
  await ui.waitFor(() => ui.q('[data-note-date]', notes()), 'a date to note');
  ui.set(ui.q('[data-note-date]', notes()), '2026-11-24');
  ui.set(ui.q('[data-note=new]', notes()), 'With sign language.');

  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /date_notes:/.test(server.read(FILE)), 'saved');
  assert.match(
    server.read(FILE),
    /date_notes:\n\s+"2026-11-10": The hall is closed\.\n\s+"2026-11-24": With sign language\.\n/,
  );
});
