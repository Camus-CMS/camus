'use strict';
// "Änderungen zurücknehmen": put a page (or everything changed in a folder) back to the state that is live. It is the
// undo for what is not published yet.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const PATH_A = 'sites/demo/guide/a.yaml';
const PATH_B = 'sites/demo/guide/b.yaml';
const FILES = {
  'sites/demo/guide/index.yaml': 'type: page\ntitle: Guide\n',
  [PATH_A]: 'type: page\ntitle: Erste\nfields:\n  body: Original A   # Kommentar\n',
  [PATH_B]: 'type: page\ntitle: Zweite\nfields:\n  body: Original B\n',
};

async function session(t, hash = '#/content/demo/guide') {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  return { server, hash };
}
async function open(t, server, hash, ready) {
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'ready: ' + ready);
  return ui;
}
const row = (ui, name) => ui.q('tr[data-name="' + name + '"]');
const menuActions = (ui, name) => {
  ui.click(ui.q('[data-menu=more]', row(ui, name)));
  const a = ui.qa('[role=menuitem]', ui.q('.menu', row(ui, name))).map((i) => i.dataset.action);
  ui.key(ui.doc.activeElement, 'Escape');
  return a;
};

test('A changed page can be taken back to what is live: byte for byte, with a preview first', async (t) => {
  const { server, hash } = await session(t);
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  const original = server.read(PATH_A);
  server.write(PATH_A, original.replace('Original A', 'Meine Änderung'));
  const ui = await open(t, server, hash, 'tr[data-name="a.yaml"]');
  await ui.waitFor(() => ui.q('.badge.modified', row(ui, 'a.yaml')), 'the page shows as changed');

  // only the changed page offers it (both have a history: they were published)
  assert.deepEqual(menuActions(ui, 'a.yaml'), [
    'duplicate',
    'copy',
    'move',
    'revert',
    'history',
    'preview-link',
    'people',
    'task',
    'delete',
  ]);
  assert.deepEqual(
    menuActions(ui, 'b.yaml'),
    ['duplicate', 'copy', 'move', 'history', 'preview-link', 'people', 'task', 'delete'],
    'an unchanged page has nothing to take back',
  );

  ui.click(ui.q('[data-menu=more]', row(ui, 'a.yaml')));
  ui.click(ui.q('[data-action=revert]', row(ui, 'a.yaml')));
  await ui.waitFor(() => ui.dialog() && /zurückgesetzt/.test(ui.text(ui.dialog())), 'the preview');
  const dialog = ui.dialog();
  assert.match(ui.text(dialog.querySelector('h2, .dialog-title, header') || dialog), /Änderungen zurücknehmen/);
  assert.match(ui.text(dialog), /1 Datei wird auf den Live-Stand zurückgesetzt/);
  assert.match(ui.text(dialog), /\/sites\/demo\/guide\/a\.yaml/);
  assert.match(ui.text(dialog), /Deine Änderungen daran gehen dabei verloren/);
  assert.equal(ui.q('input[type=checkbox]', dialog), null, 'no separate question: taking back is the point');
  assert.match(server.read(PATH_A), /Meine Änderung/, 'the preview writes nothing');

  ui.click(ui.byText('.dialog footer button', 'Zurücknehmen (1)'));
  await ui.waitFor(() => server.read(PATH_A) === original, 'taken back');
  assert.equal(server.read(PATH_A), original, 'byte for byte, the comment included');
  await ui.waitFor(
    () => row(ui, 'a.yaml') && !ui.q('.badge.modified', row(ui, 'a.yaml')),
    'the list is drawn again, and the page is no longer marked as changed',
  );
  assert.deepEqual(
    menuActions(ui, 'a.yaml'),
    ['duplicate', 'copy', 'move', 'history', 'preview-link', 'people', 'task', 'delete'],
    'and nothing left to take back',
  );
  assert.ok(
    ui.toasts().some((x) => /Änderungen zurückgenommen: 1 Datei zurückgesetzt/.test(x)),
    ui.toasts().join(' | '),
  );
});

test('New pages cannot be taken back (there is nothing live to go back to), and without a release nothing is offered', async (t) => {
  const { server, hash } = await session(t);
  // no release yet: everything is new
  let ui = await open(t, server, hash, 'tr[data-name="a.yaml"]');
  assert.deepEqual(
    menuActions(ui, 'a.yaml'),
    ['duplicate', 'copy', 'move', 'preview-link', 'people', 'task', 'delete'],
    'no live state, so no way back to it',
  );
  await ui.close();
  // after a release a brand-new page still has no way back
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  server.write('sites/demo/guide/neu.yaml', 'type: page\ntitle: Neu\n');
  ui = await open(t, server, hash, 'tr[data-name="neu.yaml"]');
  await ui.waitFor(() => ui.q('.badge.added', row(ui, 'neu.yaml')), 'marked as new');
  assert.deepEqual(
    menuActions(ui, 'neu.yaml'),
    ['duplicate', 'copy', 'move', 'preview-link', 'people', 'task', 'delete'],
    'and no history yet',
  );
});

test('A folder: all changes below it are taken back at once, new pages stay', async (t) => {
  const { server } = await session(t);
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  const [originalA, originalB] = [server.read(PATH_A), server.read(PATH_B)];
  server.write(PATH_A, originalA.replace('Original A', 'Eins geändert'));
  server.write(PATH_B, originalB.replace('Original B', 'Zwei geändert'));
  server.write('sites/demo/guide/neu.yaml', 'type: page\ntitle: Neu\n');
  const ui = await open(t, server, '#/content/demo', 'tr[data-name="guide"]');
  await ui.waitFor(() => ui.q('.badge.modified', row(ui, 'guide')), 'the folder shows as changed');
  assert.ok(menuActions(ui, 'guide').includes('revert'), 'the folder offers it');

  ui.click(ui.q('[data-menu=more]', row(ui, 'guide')));
  ui.click(ui.q('[data-action=revert]', row(ui, 'guide')));
  await ui.waitFor(() => ui.dialog() && /zurückgesetzt/.test(ui.text(ui.dialog())), 'the preview');
  assert.match(ui.text(ui.dialog()), /2 Dateien werden auf den Live-Stand zurückgesetzt/);
  assert.match(ui.text(ui.dialog()), /Neue Dateien, die es live noch nicht gibt, bleiben erhalten/);
  ui.click(ui.byText('.dialog footer button', 'Zurücknehmen (2)'));
  await ui.waitFor(() => server.read(PATH_A) === originalA && server.read(PATH_B) === originalB, 'both taken back');
  assert.ok(server.exists('sites/demo/guide/neu.yaml'), 'the new page stays');
});

test('In the overview of changes a changed page has a "Zurücknehmen" button, like a deleted one has "Wiederherstellen"', async (t) => {
  const { server } = await session(t);
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  const original = server.read(PATH_A);
  server.write(PATH_A, original.replace('Original A', 'Meine Änderung'));
  server.write('sites/demo/guide/neu.yaml', 'type: page\ntitle: Neu\n');
  const ui = await open(t, server, '#/changes', '.card[data-scope="site:demo"]');
  const rows = ui.qa('.card[data-scope="site:demo"] li.change');
  const changed = rows.find((r) => r.dataset.path === '/' + PATH_A);
  const added = rows.find((r) => r.dataset.path === '/sites/demo/guide/neu.yaml');
  assert.ok(ui.q('[data-act=revert]', changed), 'a changed page can be taken back');
  assert.equal(ui.q('[data-act=revert]', added), null, 'a new one cannot');
  ui.click(ui.q('[data-act=revert]', changed));
  await ui.waitFor(() => ui.dialog() && /zurückgesetzt/.test(ui.text(ui.dialog())), 'the preview');
  ui.click(ui.byText('.dialog footer button', 'Zurücknehmen (1)'));
  await ui.waitFor(() => server.read(PATH_A) === original, 'taken back');
  await ui.waitFor(() => !ui.q(`li.change[data-path="/${PATH_A}"]`), 'the change is gone from the list');
});
