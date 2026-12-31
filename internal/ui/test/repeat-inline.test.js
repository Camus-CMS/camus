'use strict';
// A recurring event edited in its real page: the rule opens with the inputs of the editor, and each further date of the
// series is a value of its own whose small form cancels or moves it and gives it a note. In a translation the rule is
// the original's, so a date there offers only its note, which goes into the translation.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const COURSE = 'events/course.yaml';
const KURS = 'de/events/kurs.yaml';
const FILES = {
  ['sites/blog/' + COURSE]: `type: event
title: Course
fields:
  start: "2030-05-04T10:00"
  end: "2030-05-04T12:00"
  location: Hall
  repeat:
    every: week
    count: 6
`,
  ['sites/blog/' + KURS]: 'type: event\ntitle: Kurs\nmeta:\n  translation_of: ref:/events/course\n',
};

async function editPage(t, url, files = {}) {
  const server = await startServer({ files: { ...FILES, ...files } });
  const ui = await openUI(server, '', { url, ready: '.camus-bar' });
  ui.closeAfter(t, { server });
  return { server, ui };
}

const form = (ui) => ui.q('.camus-overlay form.camus-settings');
const dates = (ui) => ui.qa('[data-camus-kind=series-date]');
const dateOn = (ui, day) => ui.q('[data-camus-kind=series-date][data-camus-date="' + day + '"]');
const apply = (ui) => ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
const reloaded = (ui) => ui.waitFor(() => ui.state.navigations.length > 0, 'the page reloads to show the change');
async function draftOf(server, file) {
  const res = await server.api('GET', '/models/sites/blog/' + file + '?draft=1');
  assert.equal(res.json.draft, true, 'there is a draft');
  return res.json.yaml;
}

test('A further date of the series is moved and gets a note in its page; both go into the draft', async (t) => {
  const { server, ui } = await editPage(t, '/events/course');
  await ui.waitFor(() => dates(ui).length && dates(ui)[0].getAttribute('role') === 'button', 'the dates');
  assert.deepEqual(
    dates(ui).map((n) => n.dataset.camusDate),
    ['2030-05-04', '2030-05-11', '2030-05-18', '2030-05-25', '2030-06-01'],
    'the upcoming dates (while it is edited from the first), each a value',
  );
  assert.ok(
    dates(ui).every((n) => n.hasAttribute('data-camus-rule')),
    'the page has the rule as its own',
  );
  assert.match(dateOn(ui, '2030-05-18').getAttribute('aria-label'), /^Diesen Termin ändern: /);

  ui.click(dateOn(ui, '2030-05-18'));
  await ui.waitFor(() => form(ui), 'the form of the date');
  assert.match(ui.text(form(ui)), /Der Termin am Sa\., 18\. Mai 2030/);
  const state = ui.q('[data-date=state]', form(ui));
  assert.equal(state.value, 'planned', 'it takes place as planned');
  const toRow = ui.q('[data-date=to]', form(ui)).closest('.camus-setrow');
  assert.ok(toRow.hidden, 'no new date while it stays');

  // moved without a date: the form says what is missing
  ui.set(state, 'moved');
  const to = ui.q('[data-date=to]', form(ui));
  assert.ok(!toRow.hidden);
  assert.equal(to.type, 'datetime-local', 'the series has a time of day');
  assert.equal(to.value, '2030-05-18T10:00', 'it begins at the date, at the time of the series');
  assert.ok(!to.parentElement.hasAttribute('data-empty'), 'and shows it');
  ui.set(to, '');
  apply(ui);
  assert.equal(ui.text(ui.q('.camus-problem', form(ui))), 'Sag, wann er stattdessen stattfindet.');

  ui.set(to, '2030-05-19T10:00');
  ui.set(ui.q('[data-date=note]', form(ui)), 'On Sunday, the hall is busy on Saturday.');
  apply(ui);
  await reloaded(ui);
  const draft = await draftOf(server, COURSE);
  assert.match(draft, /repeat:\n {4}every: week\n {4}count: 6\n {4}changes:\n/, 'the rule keeps its order');
  assert.match(draft, /- date: "?2030-05-18"?\n\s+to: "?2030-05-19T10:00"?/);
  assert.match(draft, /date_notes:\n\s+"?2030-05-18"?: On Sunday, the hall is busy on Saturday\./);
});

test('A date already changed opens as it is; back to planned with an emptied note, both are gone', async (t) => {
  const changed = FILES['sites/blog/' + COURSE].replace(
    '    count: 6\n',
    '    count: 6\n    changes:\n      - {date: "2030-05-25", cancelled: true}\n  date_notes:\n    "2030-05-25": Holiday\n',
  );
  const { server, ui } = await editPage(t, '/events/course', { ['sites/blog/' + COURSE]: changed });
  await ui.waitFor(() => dateOn(ui, '2030-05-25') && dateOn(ui, '2030-05-25').getAttribute('role'), 'the dates');
  assert.match(ui.text(dateOn(ui, '2030-05-25')), /Cancelled: Holiday/, 'the page says it with the note');

  ui.click(dateOn(ui, '2030-05-25'));
  await ui.waitFor(() => form(ui), 'the form of the date');
  assert.equal(ui.q('[data-date=state]', form(ui)).value, 'cancelled');
  assert.equal(ui.q('[data-date=note]', form(ui)).value, 'Holiday');
  ui.set(ui.q('[data-date=state]', form(ui)), 'planned');
  ui.set(ui.q('[data-date=note]', form(ui)), '');
  apply(ui);
  await reloaded(ui);
  const draft = await draftOf(server, COURSE);
  assert.match(draft, /repeat:\n {4}every: week\n {4}count: 6\n/);
  assert.doesNotMatch(draft, /changes|date_notes|Holiday/, 'no change and no note left');
});

test('The rule opens in the page with the inputs of the editor; every second week goes into the draft', async (t) => {
  const { server, ui } = await editPage(t, '/events/course');
  const rule = () => ui.q('[data-camus-field="fields.repeat"][data-camus-kind=value]');
  await ui.waitFor(() => rule() && rule().getAttribute('aria-label'), 'the definition of the rule');
  assert.match(rule().getAttribute('aria-label'), /^„Wiederholung“ ändern: /);
  ui.click(rule());
  await ui.waitFor(() => form(ui) && ui.q('[data-repeat=every]', form(ui)), 'the form of the rule');
  assert.equal(ui.q('[data-repeat=every]', form(ui)).value, 'week');
  assert.equal(ui.q('[data-repeat=count]', form(ui)).value, '6');
  ui.set(ui.q('[data-repeat=interval]', form(ui)), '2');
  apply(ui);
  await reloaded(ui);
  const draft = await draftOf(server, COURSE);
  assert.match(draft, /every: week/);
  assert.match(draft, /interval: 2/);
  assert.match(draft, /count: 6/);
});

test('In a translation a date offers only its note, which goes into the translation; the rule stays the original’s', async (t) => {
  const { server, ui } = await editPage(t, '/de/events/kurs');
  await ui.waitFor(() => dates(ui).length && dates(ui)[0].getAttribute('role') === 'button', 'the dates');
  assert.ok(!dates(ui).some((n) => n.hasAttribute('data-camus-rule')), 'the rule is shared');
  assert.ok(!ui.q('[data-camus-field="fields.repeat"][data-camus-kind=value]'), 'nor is the rule itself a value');

  ui.click(dateOn(ui, '2030-05-11'));
  await ui.waitFor(() => form(ui), 'the form of the date');
  assert.ok(!ui.q('[data-date=state]', form(ui)), 'no choice of the rule');
  ui.set(ui.q('[data-date=note]', form(ui)), 'Mit Gebärdensprache');
  apply(ui);
  await reloaded(ui);
  assert.match(await draftOf(server, KURS), /date_notes:\n\s+"?2030-05-11"?: Mit Gebärdensprache/);
  const original = await server.api('GET', '/models/sites/blog/' + COURSE + '?draft=1');
  assert.notEqual(original.json.draft, true, 'the original stays as it is');
});
