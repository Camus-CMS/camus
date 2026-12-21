'use strict';
// The rail of a wide window opens and closes with the menu button, as the drawer of a narrow one does: open, its
// entries show their icons and names under the headings of their groups, and the administration folds away; closed,
// the icons alone, with the name of an entry in a tip. And the dashboard fills its cards anew in place when the user
// comes back to it from another tab or program.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const root = (ui) => ui.doc.documentElement;
const toggle = (ui) => ui.q('#nav-toggle');
const tip = (ui) => ui.q('.rail-tip');
const hover = (ui, el) => el.dispatchEvent(new ui.window.MouseEvent('mouseover', { bubbles: true }));

test('The menu button opens and closes the rail of a wide window, which names its icons in a tip', async (t) => {
  const server = await startServer();
  t.after(() => server.stop());
  assert.equal((await server.api('POST', '/tasks', { title: 'Check the imprint', assignee: 'tester' })).status, 201);
  const ui = await openUI(server, '#/dashboard');
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q('#tasks-count:not([hidden])'), 'the number of the tasks');

  // a window of 1024 pixels, as the tests' window is, starts with the rail closed; the button says so
  assert.ok(root(ui).classList.contains('rail-closed'), 'closed below 1200 pixels');
  assert.equal(toggle(ui).getAttribute('aria-expanded'), 'false');
  assert.equal(toggle(ui).getAttribute('aria-controls'), 'nav');

  // the groups after the first under their headings, which the closed rail hides behind a line
  assert.deepEqual(
    ui.qa('#nav .rail-heading').map((heading) => ui.text(heading)),
    ['Veröffentlichen', 'Verwaltung'],
  );
  const groups = ui.qa('#nav .rail-group[role=group]');
  assert.deepEqual(
    groups.map((group) => ui.text(ui.doc.getElementById(group.getAttribute('aria-labelledby')))),
    ['Veröffentlichen', 'Verwaltung'],
  );
  assert.ok(
    groups.every((group) => ui.q('.rail-divider', group)),
    'a line before each',
  );

  // pointing at an icon shows its name and its number beside it; leaving the rail and Escape take the tip away; the
  // link keeps its name for a screen reader, the tip is hidden from it
  const tasks = ui.q('#nav [data-nav=tasks]');
  hover(ui, tasks);
  assert.equal(tip(ui).hidden, false);
  assert.equal(ui.text(tip(ui)), 'Aufgaben · 1');
  assert.equal(tip(ui).getAttribute('aria-hidden'), 'true');
  assert.equal(ui.text(ui.q('.rail-label', tasks)), 'Aufgaben');
  ui.q('#nav').dispatchEvent(new ui.window.MouseEvent('mouseleave', { relatedTarget: ui.q('#main') }));
  assert.equal(tip(ui).hidden, true);
  ui.q('#nav [data-nav=search]').dispatchEvent(new ui.window.FocusEvent('focusin', { bubbles: true }));
  assert.equal(ui.text(tip(ui)), 'Suchen', 'the focus shows it too');
  ui.key(ui.doc.body, 'Escape');
  assert.equal(tip(ui).hidden, true);

  // The button opens the rail, which this browser remembers; the open rail shows the names and no tip.
  ui.click(toggle(ui));
  assert.ok(!root(ui).classList.contains('rail-closed'), 'open');
  assert.equal(toggle(ui).getAttribute('aria-expanded'), 'true');
  assert.equal(ui.window.localStorage.getItem('camus.rail'), 'open');
  hover(ui, tasks);
  assert.equal(tip(ui).hidden, true);
  await ui.go('#/content');
  assert.ok(!root(ui).classList.contains('rail-closed'), 'still open in another view');

  // The administration folds away, as this browser remembers across the views, and then shows the entry of the view
  // one is in alone (app.css: .folded hides the others).
  const heading = () => ui.q('#nav button.rail-heading');
  assert.equal(ui.text(heading()), 'Verwaltung');
  assert.equal(heading().getAttribute('aria-expanded'), 'true');
  ui.click(heading());
  assert.equal(heading().getAttribute('aria-expanded'), 'false');
  assert.ok(heading().closest('.rail-group').classList.contains('folded'));
  assert.equal(ui.window.localStorage.getItem('camus.rail-folded'), 'true');
  await ui.go('#/extensions');
  assert.ok(heading().closest('.rail-group').classList.contains('folded'), 'still folded');
  assert.ok(ui.q('#nav .folded [data-nav=extensions].active'), 'the view one is in, which stays shown');
  ui.click(heading());
  assert.ok(!heading().closest('.rail-group').classList.contains('folded'), 'open again');

  // and the button closes the rail again
  ui.click(toggle(ui));
  assert.ok(root(ui).classList.contains('rail-closed'));
  assert.equal(ui.window.localStorage.getItem('camus.rail'), 'closed');
});

test('Coming back to the dashboard fills its cards anew in place', async (t) => {
  const server = await startServer();
  t.after(() => server.stop());
  const ui = await openUI(server, '#/dashboard');
  ui.closeAfter(t);
  await ui.waitFor(() => !ui.q('.dash-card[aria-busy]'), 'every card loaded');
  const tasksCard = ui.q('.dash-card[data-card=tasks]');
  assert.ok(tasksCard.classList.contains('quiet'), 'nothing to do yet');
  assert.equal(ui.q('.dash-card[data-card=preview-links]'), null, 'no preview links: no card');
  // the clock of the page stands still from here on, so that a slow server does not make the moments below longer
  const now = Date.now();
  ui.window.Date.now = () => now;
  ui.click(ui.byText('[data-view=dashboard] .page-head button', 'Neu laden'));
  await ui.waitFor(() => !ui.q('.dash-card[aria-busy]'), 'loaded at the moment that stands still');

  // meanwhile, in another tab: a task for the user, a preview link
  assert.equal((await server.api('POST', '/tasks', { title: 'Check the imprint', assignee: 'tester' })).status, 201);
  const link = await server.api('POST', '/preview-links', { paths: ['/sites/blog/index.yaml'], days: 1 });
  assert.equal(link.status, 201, link.text);

  // the window gets the focus back in the moment of loading: too soon to load again (coming back fires two events)
  ui.window.dispatchEvent(new ui.window.Event('focus'));
  await ui.settle();
  assert.ok(tasksCard.classList.contains('quiet'), 'not loaded again within seconds');

  // a minute later: the cards fill anew, the same cards in their places, and the card that had nothing to show comes
  // back
  ui.window.Date.now = () => now + 60000;
  ui.doc.dispatchEvent(new ui.window.Event('visibilitychange'));
  await ui.waitFor(() => /Check the imprint/.test(ui.text(tasksCard)), 'the new task in the card');
  assert.equal(ui.q('.dash-card[data-card=tasks]'), tasksCard, 'filled in place, not drawn anew');
  await ui.waitFor(() => ui.q('.dash-card[data-card=preview-links]'), 'the card of the preview links back');
  await ui.waitFor(() => ui.text(ui.q('#tasks-count')) === '1', 'the number in the rail as well');
});
