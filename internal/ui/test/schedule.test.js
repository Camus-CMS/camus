'use strict';
// Changes with a time (publish/schedule.go): a publisher schedules them, they wait under "Approvals" until then, and
// other publishes leave them out; "Publish now" makes them live early.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const PATH_A = 'sites/demo/guide/a.yaml';
const PATH_B = 'sites/demo/guide/b.yaml';
const FILES = {
  'sites/demo/guide/index.yaml': 'type: page\ntitle: Guide\n',
  [PATH_A]: 'type: page\ntitle: Erste\nfields:\n  body: Original A\n',
  [PATH_B]: 'type: page\ntitle: Zweite\nfields:\n  body: Original B\n',
};

// A time hours ahead, as an <input type="datetime-local"> takes it: in the time zone of the browser, which is that of
// the test.
function ahead(hours) {
  const at = new Date(Date.now() + hours * 3600e3);
  const two = (n) => String(n).padStart(2, '0');
  const day = at.getFullYear() + '-' + two(at.getMonth() + 1) + '-' + two(at.getDate());
  return day + 'T' + two(at.getHours()) + ':' + two(at.getMinutes());
}

const dialogButton = (ui, label) => ui.qa('.dialog footer button').find((b) => ui.text(b) === label);

test('Scheduled publishing: waits under "Approvals", stays out of other publishes, goes live now if asked', async (t) => {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  server.write(PATH_A, server.read(PATH_A).replace('Original A', 'Zur Messe'));
  const ui = await openUI(server, '#/changes');
  ui.closeAfter(t);

  const button = () => ui.q('.card[data-scope="site:demo"] footer button');
  await ui.waitFor(button, 'the group of the demo');
  ui.click(button());
  await ui.waitFor(() => dialogButton(ui, 'Veröffentlichen'), 'the dialog');
  const when = ui.q('.dialog [data-info=when]');
  assert.ok(ui.q('input[value=now]', when).checked, 'now, unless a time is chosen');
  ui.set(ui.q('.dialog input[type=text]'), 'Zur Messe');
  const later = ahead(1);
  ui.set(ui.q('input[type=datetime-local]', when), later);
  assert.ok(ui.q('input[value=at]', when).checked, 'picking a time chooses it');
  await ui.waitFor(() => dialogButton(ui, 'Planen'), 'publishing becomes scheduling');
  assert.ok(!dialogButton(ui, 'Veröffentlichen'));
  assert.match(ui.text(ui.q('.dialog [data-info=when-info]')), /von selbst live/);
  ui.click(dialogButton(ui, 'Planen'));
  await ui.waitFor(() => ui.toasts().some((x) => /Geplant: Es geht am .* live/.test(x)), 'scheduled');

  const { open } = (await server.api('GET', '/approvals')).json;
  assert.equal(open.length, 1);
  assert.equal(open[0].state, 'scheduled');
  assert.equal(new Date(open[0].live_at).getTime(), new Date(later).getTime(), 'the time as it was chosen');
  // it waits: the change is still one of the working tree, marked with its time
  await ui.waitFor(() => ui.q('.card[data-scope="site:demo"] [data-info=waits]'), 'the group waits');
  assert.equal(ui.text(ui.q('.card[data-scope="site:demo"] [data-info=waits]')), 'geplant');
  assert.match(ui.text(ui.q('.card[data-scope="site:demo"] li.change [data-info=scheduled]')), /geht am .* live/);
  // nobody has to approve it: the note above says what it waits for
  assert.equal(ui.text(ui.q('[data-info=approvals]')), '1 Antrag wartet auf seinen Zeitpunkt');

  // another change goes live now; the scheduled one stays out, and the dialog says so
  server.write(PATH_B, server.read(PATH_B).replace('Original B', 'Sofort'));
  await ui.go('#/approvals');
  await ui.go('#/changes');
  await ui.waitFor(() => ui.q('.card[data-scope="site:demo"] [data-info=partly]'), 'partly scheduled');
  ui.click(button());
  await ui.waitFor(() => ui.q('.dialog [data-info=held]'), 'what the publish leaves out');
  assert.match(
    ui.text(ui.q('.dialog [data-info=held]')),
    /„Zur Messe“ von tester geht am .* live; 1 dieser Änderungen wartet darauf und bleibt bis dahin draußen/,
  );
  assert.ok(ui.q('.dialog [data-act=take-held]').closest('label').hidden, 'publishing now does not take it along');
  ui.click(dialogButton(ui, 'Veröffentlichen'));
  await ui.waitFor(() => ui.toasts().some((x) => /Das Release ist live/.test(x)), 'published');
  const changes = (await server.api('GET', '/changes')).json.changes.map((c) => c.path);
  assert.deepEqual(changes, ['/' + PATH_A], 'b went live, a waits for its time');

  await ui.go('#/approvals');
  await ui.waitFor(() => ui.q('[data-view=approvals] .card[data-request]'), 'the request');
  const card = ui.q('[data-view=approvals] .card[data-request]');
  assert.match(ui.text(card), /Geplant von tester/);
  assert.match(ui.text(card.querySelector('[data-info=live-at]')), /Geht am .* live/);
  assert.ok(!card.querySelector('[data-act=approve]'), 'nothing to approve where no approval is required');
  ui.click(card.querySelector('[data-act=now]'));
  await ui.waitFor(() => dialogButton(ui, 'Jetzt veröffentlichen'), 'the question');
  ui.click(dialogButton(ui, 'Jetzt veröffentlichen'));
  await ui.waitFor(() => ui.toasts().some((x) => /Es ist jetzt live/.test(x)), 'live now');
  await ui.waitFor(() => ui.q('table.approvals tr[data-request]'), 'decided');
  assert.match(ui.text(ui.q('table.approvals tbody tr')), /Zur Messe.*tester.*live gegangen/);
  assert.deepEqual((await server.api('GET', '/changes')).json.changes, [], 'everything is live');
  const activations = (await server.api('GET', '/activations')).json;
  const last = activations[activations.length - 1];
  assert.ok(last.scheduled, 'the activation says it went live as a request with a time');
  assert.equal(last.by, 'tester');
});
