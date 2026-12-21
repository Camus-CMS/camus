'use strict';
// The people of a part of a site, a folder, a page or a file (see partpeople_api.go): who names them, and what an
// editor who is not among them sees.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

async function open(t, hash, opts = {}) {
  const server = await startServer({ sites: ['demo'], ...opts });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t, { junk: true });
  return { server, ui };
}

test('An administrator names the people of a folder in the content view', async (t) => {
  const { server, ui } = await open(t, '#/content/demo/tour');
  await ui.waitFor(() => ui.q('[data-menu=folder]'), 'the menu of the folder');
  ui.click(ui.menuItem('[data-menu=folder]', 'folder-people'));
  const editors = await ui.waitFor(() => ui.q('.dialog [data-people=editor]'), 'its editors');
  assert.ok(ui.q('.dialog [data-people=manager]'), 'an administrator names its managers as well');
  assert.match(ui.text(ui.dialog()), /Leute des Ordners \/tour/);
  await ui.choosePeople(editors, { users: ['berta'] });
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(server.read('site-store/demo.yaml'), /parts:\n {2}\/tour:\n {4}editors:\n {6}users: \[berta\]\n/);

  // the folder is marked in the folder above it; the administrator changes it all the same
  ui.window.location.hash = '#/content/demo';
  await ui.waitFor(() => ui.q('tr[data-name=tour] [data-mark=part-people]'), 'the mark of the folder');
  assert.match(ui.q('tr[data-name=tour] [data-mark=part-people]').title, /Du gehörst zu denen/);
  assert.equal(ui.q('[data-info=part-people]'), null);
});

test('An editor outside the people of a folder reads its pages, with a note', async (t) => {
  const { ui } = await open(t, '#/content/demo/tour', {
    roles: ['editor'],
    files: {
      'site-store/demo.yaml':
        'hosts: [demo.localtest.me]\ndefault: true\nparts:\n  /tour: {editors: {users: [berta]}}\n',
    },
  });
  const note = await ui.waitFor(() => ui.q('[data-info=part-people]'), 'the note in the folder');
  assert.match(ui.text(note), /Nur die Leute von \/tour ändern das/);
  assert.equal(ui.menuItem('[data-menu=folder]', 'folder-people'), null, 'an editor names nobody');

  ui.window.location.hash = '#/edit/sites/demo/tour/editing.yaml';
  const inEditor = await ui.waitFor(() => ui.q('.editor-body') && ui.q('[data-info=part-people]'), 'the note');
  assert.match(ui.text(inEditor), /\/tour/);

  ui.window.location.hash = '#/content/demo';
  await ui.waitFor(() => ui.q('tr[data-name=tour] [data-mark=part-people]'), 'the mark of the folder');
  assert.match(ui.q('tr[data-name=tour] [data-mark=part-people]').title, /Nur sie ändern/);
  assert.equal(ui.q('[data-info=part-people]'), null, 'no note outside the folder');
});

test('An administrator names the people of a page in its menu', async (t) => {
  const { server, ui } = await open(t, '#/content/demo/tour');
  const row = await ui.waitFor(() => ui.q('tr[data-name="editing.yaml"]'), 'the page');
  ui.click(ui.q('[data-menu=more]', row));
  ui.click(await ui.waitFor(() => ui.q('[data-action=people]', row), 'the people in the menu'));
  const editors = await ui.waitFor(() => ui.q('.dialog [data-people=editor]'), 'its editors');
  assert.match(ui.text(ui.dialog()), /Leute der Seite \/tour\/editing\.yaml/);
  assert.match(ui.text(ui.dialog()), /Beim Verschieben nimmt es seine Leute mit/);
  await ui.choosePeople(editors, { users: ['berta'] });
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(
    server.read('site-store/demo.yaml'),
    /parts:\n {2}\/tour\/editing\.yaml:\n {4}editors:\n {6}users: \[berta\]\n/,
  );
  await ui.waitFor(() => ui.q('tr[data-name="editing.yaml"] [data-mark=part-people]'), 'the mark of the page');
  assert.equal(ui.q('tr[data-name="access.yaml"] [data-mark=part-people]'), null, 'the page beside it has none');
});

test('An editor outside the people of a page reads it, with a note; the pages beside it stay theirs', async (t) => {
  const { ui } = await open(t, '#/content/demo/tour', {
    roles: ['editor'],
    files: {
      'site-store/demo.yaml':
        'hosts: [demo.localtest.me]\ndefault: true\nparts:\n  /tour/editing.yaml: {editors: {users: [berta]}}\n',
    },
  });
  await ui.waitFor(() => ui.q('tr[data-name="editing.yaml"] [data-mark=part-people]'), 'the mark of the page');
  assert.match(ui.q('tr[data-name="editing.yaml"] [data-mark=part-people]').title, /Nur sie ändern es/);
  assert.equal(ui.q('[data-info=part-people]'), null, 'no note in the folder');
  ui.click(ui.q('tr[data-name="editing.yaml"] [data-menu=more]'));
  assert.ok(ui.q('tr[data-name="editing.yaml"] [data-action=copy]'), 'the menu is open');
  assert.equal(ui.q('[data-action=people]'), null, 'an editor names nobody');

  ui.window.location.hash = '#/edit/sites/demo/tour/editing.yaml';
  const note = await ui.waitFor(() => ui.q('.editor-body') && ui.q('[data-info=part-people]'), 'the note');
  assert.match(ui.text(note), /Nur die Leute von \/tour\/editing\.yaml ändern das/);
  ui.window.location.hash = '#/edit/sites/demo/tour/access.yaml';
  await ui.waitFor(() => ui.q('.editor-body') && !ui.q('[data-info=part-people]'), 'no note beside it');
});

test('An administrator hides a folder from everybody else and names its readers', async (t) => {
  const { server, ui } = await open(t, '#/content/demo/tour');
  await ui.waitFor(() => ui.q('[data-menu=folder]'), 'the menu of the folder');
  ui.click(ui.menuItem('[data-menu=folder]', 'folder-people'));
  const editors = await ui.waitFor(() => ui.q('.dialog [data-people=editor]'), 'its editors');
  const readers = ui.q('.dialog [data-people=reader]');
  assert.ok(readers.closest('[hidden]'), 'the readers only once it is hidden');
  assert.match(ui.text(ui.dialog()), /Die Live-Site zeigt, was davon veröffentlicht ist/);
  ui.check(ui.q('.dialog [data-act=hidden]'), true);
  assert.equal(readers.closest('[hidden]'), null, 'the readers once it is hidden');
  await ui.choosePeople(editors, { users: ['berta'] });
  await ui.choosePeople(readers, { users: ['carl'] });
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(
    server.read('site-store/demo.yaml'),
    /\/tour:\n {4}editors:\n {6}users: \[berta\]\n {4}readers:\n {6}users: \[carl\]\n {4}hidden: true\n/,
  );

  ui.window.location.hash = '#/content/demo';
  await ui.waitFor(() => ui.q('tr[data-name=tour] [data-mark=part-hidden]'), 'the mark of the hidden folder');
  assert.match(ui.q('tr[data-name=tour] [data-mark=part-hidden]').title, /Verborgen/);
});

test('An editor outside the people of a hidden folder does not see it', async (t) => {
  const { ui } = await open(t, '#/content/demo', {
    roles: ['editor'],
    files: {
      'site-store/demo.yaml':
        'hosts: [demo.localtest.me]\ndefault: true\nparts:\n  /tour: {editors: {users: [berta]}, hidden: true}\n',
    },
  });
  await ui.waitFor(() => ui.q('tr[data-name="index.yaml"]'), 'the folder of the site');
  assert.equal(ui.q('tr[data-name=tour]'), null, 'the hidden folder is not there');
});
