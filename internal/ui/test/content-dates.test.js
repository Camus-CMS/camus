'use strict';
// Events in the content list: every page shows the day it is about (the start of an event), a folder of events and
// its folders of years come newest first, and "New event" puts a new event where the events lie, into the folder of
// the year of its start.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const event = (title, start) => `type: event\ntitle: ${title}\nfields:\n  start: "${start}"\n  location: Hall\n`;
const FILES = {
  'sites/demo/program/index.yaml': 'type: page\ntitle: Program\n',
  'sites/demo/program/music/index.yaml': 'type: page\ntitle: Music\n',
  'sites/demo/program/music/2026/strings.yaml': event('String quartet', '2026-05-01T19:00'),
  'sites/demo/program/music/2027/brass.yaml': event('Brass morning', '2027-03-01'),
  'sites/demo/program/music/2027/zither.yaml': event('Zither night', '2027-09-10T20:00'),
  'sites/demo/program/talks/index.yaml': 'type: page\ntitle: Talks\n',
  'sites/demo/program/talks/2027/stars.yaml': event('Of the stars', '2027-12-01T18:00'),
};

async function open(t, hash) {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q('.content-table tbody tr'), 'the list');
  return { server, ui };
}

const names = (ui) => ui.qa('.content-table tbody tr').map((row) => row.dataset.name);
const sortOf = (ui, column) =>
  ui.q('.content-table th button[data-sort=' + column + ']').parentElement.getAttribute('aria-sort');

test('The content list shows the date of each page, and a folder of events and of years newest first', async (t) => {
  const { ui } = await open(t, '#/content/demo/program/music');
  assert.deepEqual(names(ui), ['index.yaml', '2027', '2026'], 'the years newest first');
  assert.equal(sortOf(ui, 'date'), 'descending');

  await ui.go('#/content/demo/program/music/2027');
  await ui.waitFor(() => names(ui).includes('zither.yaml'), 'the events of 2027');
  assert.deepEqual(names(ui), ['zither.yaml', 'brass.yaml'], 'the events newest first');
  const dateOf = (name) => ui.text(ui.q(`tr[data-name="${name}"] td.date-col`));
  assert.match(dateOf('zither.yaml'), /10\.09\.2027.*20:00/, 'with the time');
  assert.equal(dateOf('brass.yaml'), '01.03.2027', 'a day alone, all day');

  ui.click(ui.q('button[data-sort=title]'));
  assert.deepEqual(names(ui), ['brass.yaml', 'zither.yaml'], 'by the title, as chosen');
  assert.equal(sortOf(ui, 'title'), 'ascending');
  ui.click(ui.q('button[data-sort=date]'));
  assert.deepEqual(names(ui), ['zither.yaml', 'brass.yaml'], 'the date sorts newest first at once');

  await ui.go('#/content/demo/program');
  await ui.waitFor(() => names(ui).includes('talks'), 'the program');
  assert.deepEqual(names(ui), ['index.yaml', 'talks', 'music'], 'chosen: by the newest event in each folder');
  assert.deepEqual(ui.state.errors, []);
});

test('"New event" puts the event into the folder chosen, there into the folder of the year of its start', async (t) => {
  const { server, ui } = await open(t, '#/content/demo/program');
  const button = ui.q('[data-act=new-event]');
  assert.ok(!button.hidden, 'events lie below the program');
  ui.click(button);
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  const dialog = ui.dialog();
  const folder = ui.q('select', dialog);
  assert.deepEqual(
    ui.qa('option', folder).map((option) => ui.text(option)),
    ['Music', 'Talks'],
    'the folders of the events, by their titles',
  );
  ui.set(ui.q('input[type=text]', dialog), 'Brass evening');
  ui.set(folder, ui.qa('option', folder).find((option) => ui.text(option) === 'Talks').value);
  ui.set(ui.q('input[type=date]', dialog), '2028-04-02');
  ui.set(ui.q('input[type=time]', dialog), '19:30');
  assert.match(ui.text(ui.q('[data-info=where]', dialog)), /\/program\/talks\/2028\/brass-evening\.yaml/);
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  const file = 'sites/demo/program/talks/2028/brass-evening.yaml';
  await ui.waitFor(() => server.exists(file), 'the event made');
  const made = server.read(file);
  assert.match(made, /^type: event$/m);
  assert.match(made, /^title: Brass evening$/m);
  assert.match(made, /start: "?2028-04-02T19:30"?/);
  await ui.waitFor(() => ui.window.location.hash === '#/edit/' + file, 'the editor');

  // where the events lie in the folder itself, there is nothing to choose, and a day alone is all day
  await ui.go('#/content/demo/events');
  await ui.waitFor(() => names(ui).includes('advent-market.yaml'), 'the events');
  ui.click(ui.q('[data-act=new-event]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  assert.equal(ui.q('select', ui.dialog()), null, 'one folder: no choice');
  ui.set(ui.q('.dialog input[type=text]'), 'Spring fair');
  ui.set(ui.q('.dialog input[type=date]'), '2028-05-01');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => server.exists('sites/demo/events/spring-fair.yaml'), 'the event made');
  assert.match(server.read('sites/demo/events/spring-fair.yaml'), /start: "?2028-05-01"?$/m);
  assert.deepEqual(ui.state.errors, []);
});

test('Without events below a folder there is no "New event"', async (t) => {
  const { ui } = await open(t, '#/content/demo/news');
  assert.ok(ui.q('[data-act=new-event]').hidden);
});
