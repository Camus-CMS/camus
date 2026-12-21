'use strict';
// The calendar: what goes live and what goes off the net at a time, a month at a time in Changes and the next things
// to come on the dashboard, each at its day and time in the time zone of its site.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const FILES = {
  'sites/demo/guide/past.yaml': 'type: page\ntitle: Winter party\nmeta: {offline_at: "2020-01-31T12:00"}\n',
  'sites/demo/guide/soon.yaml': 'type: page\ntitle: Summer party\nmeta: {offline_at: "2099-06-30T18:00"}\n',
  'sites/demo/fair/_meta/_folder.yaml': 'offline_at: "2099-06-30T20:00"\n',
  'sites/demo/fair/program.yaml': 'type: page\ntitle: Program\n',
};

async function open(t, hash, ready) {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}

const lines = (ui) =>
  ui
    .qa('[data-calendar] .calendar-entry')
    .map((entry) =>
      [
        ui.text(entry.querySelector('time')),
        ui.text(entry.querySelector('.dash-main > a')),
        ...ui.qa('.chip', entry).map((chip) => ui.text(chip)),
      ].join(' | '),
    );

test('Changes shows the calendar of a month, by the day, and goes to the months before and after', async (t) => {
  const { ui } = await open(t, '#/changes?show=calendar&month=2099-06', '[data-calendar] .calendar-date');

  assert.equal(ui.text(ui.q('[data-calendar] .calendar-month')), 'Juni 2099');
  assert.equal(ui.q('.changes-show [aria-current=page]').dataset.show, 'calendar');
  const day = ui.q('[data-calendar] .calendar-date');
  assert.equal(day.dataset.day, '2099-06-30');
  assert.match(ui.text(day.querySelector('h3')), /30\. Juni/);
  assert.deepEqual(lines(ui), [
    '18:00 | Summer party | geht vom Netz | noch nicht veröffentlicht',
    '20:00 | /fair | geht vom Netz | Ordner | noch nicht veröffentlicht',
  ]);
  assert.equal(
    ui.q('[data-calendar] .calendar-entry a').getAttribute('href'),
    '#/edit/sites/demo/guide/soon.yaml',
    'a page opens in the editor',
  );

  ui.click(ui.q('[data-calendar] button[aria-label="Der Monat danach"]'));
  await ui.waitFor(() => ui.text(ui.q('[data-calendar] .calendar-month')) === 'Juli 2099', 'the month after');
  await ui.waitFor(() => ui.q('[data-calendar] .empty'), 'nothing in it');
  assert.equal(ui.window.location.hash, '#/changes?show=calendar&month=2099-07');

  await ui.go('#/changes?show=calendar&month=2020-01');
  await ui.waitFor(() => ui.q('[data-calendar] .calendar-entry'), 'a month that is over');
  assert.deepEqual(lines(ui), ['12:00 | Winter party | ging vom Netz | noch nicht veröffentlicht']);

  ui.click(ui.q('.changes-show [data-show=changes]'));
  await ui.waitFor(() => ui.q('[data-view=changes] .card'), 'what is not published yet');
  await ui.settle();
});

test('The dashboard names what comes next and leads to the calendar', async (t) => {
  const { ui } = await open(t, '#/dashboard', '.dash-card[data-card=calendar] .calendar-entry');

  const card = ui.q('.dash-card[data-card=calendar]');
  assert.equal(ui.text(card.querySelector('.dash-title')), 'Demnächst');
  assert.deepEqual(
    ui.qa('.calendar-entry .dash-main > a', card).map((link) => ui.text(link)),
    ['Summer party', '/fair'],
    'what lies ahead, not what is over',
  );
  assert.match(ui.text(card.querySelector('.calendar-day')), /30\. Juni/);
  assert.equal(card.querySelector('footer a').getAttribute('href'), '#/changes?show=calendar');
  await ui.settle();
});
