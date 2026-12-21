'use strict';
// The dashboard: where the UI starts unless the settings name another area. Its cards show what waits for the user (the
// requests they may decide about, their tasks, their drafts, their own requests) and lead to their areas.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { startServer, openUI } = require('./harness');

const ADMIN = { user: 'rosa', password: 'ein langes Passwort' };
const EMIL = { user: 'emil', password: 'Emils neues Passwort 1' }; // editor
const BERT = { user: 'bert', password: 'Berts neues Passwort 1' }; // editor and publisher

// Opens the UI (as the account, where one is given) and checks at the end that nothing went wrong in it.
async function open(t, server, hash, account) {
  const jar = account ? await server.jarFor(account.user, account.password) : undefined;
  const ui = await openUI(server, hash, { jar });
  ui.closeAfter(t, { junk: true });
  await ui.waitFor(() => ui.q('[data-view=dashboard] .dash-card'), 'the dashboard');
  await ui.waitFor(() => !ui.q('.dash-card[aria-busy]'), 'every card loaded');
  return ui;
}

const cards = (ui) => ui.qa('.dash-card').map((card) => card.dataset.card);
const card = (ui, id) => ui.q('.dash-card[data-card=' + id + ']');
const quiet = (ui) => ui.qa('.dash-card.quiet').map((element) => element.dataset.card);
const count = (ui, id) => {
  const el = ui.q('[data-count]', card(ui, id));
  return el.hidden ? '' : ui.text(el);
};
const entries = (ui, id) => ui.qa('.dash-list > li .dash-main > :first-child', card(ui, id)).map((el) => ui.text(el));

test('The UI starts at the dashboard: the tasks for me, my drafts, what is not published yet', async (t) => {
  const server = await startServer();
  t.after(() => server.stop());
  // an overdue task for the user, one without a day, one for somebody else
  for (const task of [
    { title: 'Impressum prüfen', assignee: 'tester', due: '2020-01-01' },
    { title: 'Bilder beschreiben', assignee: 'tester' },
    { title: 'Nicht meine', assignee: 'dev' },
  ])
    assert.equal((await server.api('POST', '/tasks', task)).status, 201);
  const draft = await server.api('PATCH', '/models/sites/blog/index.yaml', {
    draft: true,
    set: [{ path: 'title', value: 'Im Entwurf' }],
  });
  assert.equal(draft.status, 200, draft.text);

  const ui = await open(t, server, '');
  assert.equal(ui.window.location.hash, '#/dashboard');
  assert.equal(ui.text(ui.q('#nav a[aria-current=page]')), 'Dashboard');
  assert.equal(ui.q('.brand').getAttribute('href'), '#/dashboard');
  assert.equal(ui.text(ui.q('[data-view=dashboard] h1')), 'Dashboard');
  // nothing was submitted: no card of the user's own requests, and nothing counted by a view a program adds; the cards
  // with nothing to show come last, slim ("quiet"), each group in its own order
  assert.deepEqual(cards(ui), ['tasks', 'drafts', 'changes', 'decide', 'live', 'hints']);
  assert.deepEqual(quiet(ui), ['decide', 'live', 'hints']);

  assert.match(ui.text(card(ui, 'decide')), /Nichts wartet auf deine Entscheidung/);
  assert.equal(count(ui, 'decide'), '');

  // the tasks: the overdue one first, the count in the error color
  assert.deepEqual(entries(ui, 'tasks'), ['Impressum prüfen', 'Bilder beschreiben']);
  assert.equal(count(ui, 'tasks'), '2');
  assert.ok(ui.q('[data-count]', card(ui, 'tasks')).classList.contains('alert'));
  assert.equal(ui.text(ui.q('[data-info=overdue]', card(ui, 'tasks'))), 'eine überfällig');
  assert.equal(ui.text(ui.q('.dash-title a', card(ui, 'tasks'))), 'Meine Aufgaben');
  assert.equal(ui.q('.dash-title a', card(ui, 'tasks')).getAttribute('href'), '#/tasks?show=mine');

  // the draft leads to the editor
  assert.equal(count(ui, 'drafts'), '1');
  const link = ui.q('.dash-list a', card(ui, 'drafts'));
  assert.equal(ui.text(link), 'Im Entwurf');
  assert.equal(link.getAttribute('href'), '#/edit/sites/blog/index.yaml');

  // nothing is live yet: everything counts as not published
  assert.match(count(ui, 'changes'), /^\d+$/);
  assert.ok(ui.q('[data-scope="site:blog"]', card(ui, 'changes')), 'the blog');
  assert.match(ui.text(card(ui, 'live')), /Noch ist nichts live gegangen/);

  // A task done in its dialog leaves the card, and the rail counts one less.
  ui.click(ui.byText('.dash-card[data-card=tasks] .task-title', 'Bilder beschreiben'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of the task');
  ui.set(ui.q('[data-field=state]', ui.dialog()), 'done');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => entries(ui, 'tasks').join() === 'Impressum prüfen', 'the task done');
  await ui.waitFor(() => ui.text(ui.q('#tasks-count')) === '1', 'the rail');
  assert.equal(count(ui, 'tasks'), '1');

  // With the last task done the card has nothing to show: it is quiet and goes among the quiet ones, in its place
  // there, where nothing in the grid has the focus.
  ui.click(ui.byText('.dash-card[data-card=tasks] .task-title', 'Impressum prüfen'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of the last task');
  ui.set(ui.q('[data-field=state]', ui.dialog()), 'done');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => quiet(ui).includes('tasks'), 'the card quiet');
  ui.doc.activeElement.blur();
  ui.click(ui.byText('[data-view=dashboard] .page-head button', 'Neu laden'));
  await ui.waitFor(() => !ui.q('.dash-card[aria-busy]') && quiet(ui).length === 4, 'the cards drawn again');
  assert.deepEqual(cards(ui), ['drafts', 'changes', 'decide', 'tasks', 'live', 'hints']);

  // The start area chosen in the settings comes before the dashboard.
  assert.equal((await server.api('PATCH', '/me/settings', { start_view: 'changes' })).status, 200);
  const changes = await openUI(server, '');
  t.after(() => changes.close());
  await changes.waitFor(() => changes.window.location.hash === '#/changes', 'the changes');
  await changes.waitFor(() => changes.q('[data-view=changes] .card'), 'the changes shown');
  await changes.settle();
});

test('Not published yet names a site by its title, an extension by its kind and name', async (t) => {
  const server = await startServer();
  t.after(() => server.stop());
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  server.write('sites/blog/about.yaml', server.read('sites/blog/about.yaml') + '\n# changed\n');
  fs.appendFileSync(path.join(server.dir, 'extensions/culture/extension.yaml'), '\n# changed\n');
  const ui = await open(t, server, '');
  const names = ui.qa('.dash-list > li .dash-main', card(ui, 'changes')).map((element) => ui.text(element));
  assert.deepEqual(names.sort(), ['Camus Journal', 'Erweiterung „culture“']);
});

// Adds the account with roles, its password changed after the first sign-in; server.api() is rosa afterwards.
async function addAccount(server, account, roles) {
  await server.login(ADMIN.user, ADMIN.password);
  const first = account.password + ' erst';
  assert.equal((await server.api('POST', '/users', { username: account.user, roles, password: first })).status, 201);
  const cookie = await server.login(account.user, first);
  const res = await fetch(server.base + '/_camus/auth/password', {
    method: 'POST',
    headers: { Cookie: cookie, 'Content-Type': 'application/json' },
    body: JSON.stringify({ current: first, new: account.password }),
  });
  assert.equal(res.status, 204);
  await server.login(ADMIN.user, ADMIN.password);
}

test('A request: whoever submitted it sees it among their requests, a publisher among what to decide', async (t) => {
  const server = await startServer({ auth: ADMIN, config: 'approval: {required: true}' });
  t.after(() => server.stop());
  await addAccount(server, EMIL, ['editor']);
  await addAccount(server, BERT, ['editor', 'publisher']);
  // Emil changes the title of the blog and submits it.
  await server.login(EMIL.user, EMIL.password);
  const page = (await server.api('GET', '/resources/sites/blog/index.yaml')).text;
  const saved = await server.api(
    'PUT',
    '/resources/sites/blog/index.yaml',
    page.replace(/^title: .*$/m, 'title: Neuer Blog-Titel'),
  );
  assert.equal(saved.status, 204);
  const submitted = await server.api('POST', '/approvals', { message: 'Neuer Titel des Blogs' });
  assert.equal(submitted.status, 201, submitted.text);
  const id = submitted.json.id;

  const emil = await open(t, server, '', EMIL);
  assert.ok(!card(emil, 'decide'), 'an editor decides nothing');
  assert.deepEqual(entries(emil, 'requests'), ['Neuer Titel des Blogs']);
  assert.equal(count(emil, 'requests'), '1');
  assert.equal(emil.text(emil.q('.chip', card(emil, 'requests'))), 'wartet');

  const bert = await open(t, server, '', BERT);
  assert.ok(!card(bert, 'requests'), 'bert submitted nothing');
  assert.deepEqual(entries(bert, 'decide'), ['Neuer Titel des Blogs']);
  assert.equal(count(bert, 'decide'), '1');
  assert.ok(bert.q('[data-count]', card(bert, 'decide')).classList.contains('alert'));
  assert.equal(bert.q('.dash-list a', card(bert, 'decide')).getAttribute('href'), '#/approvals/' + id);
  assert.match(bert.text(card(bert, 'decide')), /Eingereicht von emil/);
});
