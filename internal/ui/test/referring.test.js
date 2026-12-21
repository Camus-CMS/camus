'use strict';
// The other end of references (a field "referring", see admin/referring_api.go): the form of a venue lists the events
// whose venue page it is, adds one there and removes one, and each change saves the event at once; the German venue
// shows the events of its original, and changes none.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const field = '[data-field=events]';

test('The form of a venue: its events are added and removed there, and saved in the events', async (t) => {
  const server = await startServer();
  t.after(() => server.stop());
  const ui = await openUI(server, '#/edit/sites/demo/venues/town-hall.yaml');
  ui.closeAfter(t);
  const titles = () => ui.qa(field + ' .refs-item strong').map((s) => ui.text(s));
  await ui.waitFor(() => titles().length, 'the events of the town hall');
  assert.deepEqual(titles(), ["New Year's Eve concert", 'Spring concert'], 'by their titles');
  assert.equal(ui.text(ui.q('#sf-events-label')), 'Veranstaltungen', 'the label of the field, in German');
  assert.match(ui.text(ui.q(field)), /ändert das ihr Feld „Seite des Veranstaltungsorts“ und speichert jene Seite/);
  assert.match(ui.text(ui.q(field)), /nur eine Seite: Fügst du sie hier hinzu, ersetzt das/);
  assert.equal(
    ui.q(field + ' .refs-item a').getAttribute('href'),
    '#/edit/sites/demo/events/new-years-eve-concert.yaml',
  );

  // the advent market, which names no venue page, takes the town hall, and keeps the venue it has
  ui.click(ui.q(field + ' [data-act=add-referring]'));
  await ui.waitFor(() => ui.q('.dialog .picker-item'), 'the page picker');
  const offered = ui.qa('.dialog .picker-item').map((b) => ui.text(b.querySelector('strong')));
  assert.ok(offered.includes('Advent market') && !offered.includes('Town hall'), 'events only: ' + offered);
  ui.click(ui.qa('.dialog .picker-item').find((b) => /Advent market/.test(ui.text(b))));
  await ui.waitFor(() => titles().length === 3, 'the advent market among the events');
  assert.deepEqual(titles(), ['Advent market', "New Year's Eve concert", 'Spring concert']);
  assert.ok(ui.toasts().includes('„Advent market“ ist gespeichert.'), ui.toasts().join(' | '));
  const market = server.read('sites/demo/events/advent-market.yaml');
  assert.match(market, /venue:\W+ref:\/venues\/town-hall\W/, 'saved in the event');
  assert.match(market, /location: "?Castle square"?/, 'its venue stays');
  assert.equal(ui.window.document.activeElement, ui.q(field + ' [data-act=add-referring]'), 'the focus stays');

  // the spring concert leaves; the focus goes to the button of the event after it
  const remove = ui.qa(field + ' [data-act=remove]')[2];
  assert.equal(remove.getAttribute('aria-label'), '„Spring concert“ entfernen');
  ui.click(remove);
  await ui.waitFor(() => titles().length === 2, 'the spring concert gone');
  assert.doesNotMatch(server.read('sites/demo/events/spring-concert.yaml'), /venue:/, 'without a venue page now');
  assert.equal(ui.window.document.activeElement, ui.qa(field + ' [data-act=remove]')[1], 'the focus');
  const save = ui.qa('button.btn.primary').find((b) => ui.text(b) === 'Speichern');
  assert.ok(save && save.disabled, 'the town hall itself has nothing to save');
  assert.deepEqual(server.listDir('drafts') || [], [], 'nor a draft');
});

test('The form of a German venue: the events of its original, without changing them', async (t) => {
  const server = await startServer();
  t.after(() => server.stop());
  const ui = await openUI(server, '#/edit/sites/demo/de/venues/stadthalle.yaml');
  ui.closeAfter(t);
  await ui.waitFor(() => ui.qa(field + ' .refs-item').length, 'the events of the town hall');
  assert.deepEqual(
    ui.qa(field + ' .refs-item strong').map((s) => ui.text(s)),
    ["New Year's Eve concert", 'Spring concert'],
  );
  assert.equal(ui.q(field + ' [data-act=remove]'), null, 'nothing to remove');
  assert.equal(ui.q(field + ' [data-act=add-referring]').hidden, true, 'nothing to add');
  const original = ui.qa(field + ' a').find((a) => ui.text(a) === 'Original bearbeiten');
  assert.equal(original && original.getAttribute('href'), '#/edit/sites/demo/venues/town-hall.yaml');
});
