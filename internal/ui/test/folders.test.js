'use strict';
// New folder and delete folder in the content view.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const FILES = {
  'sites/demo/archiv/index.yaml': 'type: page\ntitle: Archiv\n',
  'sites/demo/archiv/a.yaml': 'type: page\ntitle: A\nfields:\n  next: ref:/archiv/b\n',
  'sites/demo/archiv/b.yaml': 'type: page\ntitle: B\n',
  'sites/demo/archiv/2025/alt.yaml': 'type: page\ntitle: Alt\n',
  'sites/demo/serie/eins.yaml': 'type: page\ntitle: Eins\n',
  'sites/demo/notes/first.yaml': 'type: article\ntitle: First\n',
  'sites/demo/notes/second.yaml': 'type: article\ntitle: Second\n',
  'sites/demo/notes/about.yaml': 'type: page\ntitle: About the notes\n',
  // titles in another order than the names of their files
  'sites/demo/sorted/index.yaml': 'type: page\ntitle: Sorted things\n',
  'sites/demo/sorted/b-page.yaml': 'type: page\ntitle: Apples\n',
  'sites/demo/sorted/a-page.yaml': 'type: page\ntitle: Pears\n',
  'sites/demo/sorted/c-folder/index.yaml': 'type: page\ntitle: Bananas\n',
  'sites/demo/sorted/d-folder/x.yaml': 'type: page\ntitle: X\n',
  // a folder with a page, another file and a file of macOS that no list shows
  'sites/demo/odds/note.yaml': 'type: page\ntitle: Note\n',
  'sites/demo/odds/plan.txt': 'A plan\n',
  'sites/demo/odds/.DS_Store': 'Bud1\n',
  'sites/demo/liste.yaml':
    'type: page\ntitle: Liste\nfields:\n  elements:\n    - {type: article-list, source: /serie, limit: 3}\n',
};

async function open(t, hash = '#/content/demo', ready = 'tr[data-name]') {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}
const row = (ui, name) => ui.q('tr[data-name="' + name + '"]');
// the item of the menu "More" of a folder's row that deletes it
const deleteItem = (ui, name) => ui.menuItem(ui.q('[data-menu=more]', row(ui, name)), 'delete-folder');

test('Every row deletes from its menu "More", as the last item; a file whose name begins with a dot is not listed', async (t) => {
  const { ui } = await open(t, '#/content/demo/odds', 'tr[data-name="note.yaml"]');
  assert.equal(row(ui, '.DS_Store'), null, 'the file of macOS is left out');
  assert.ok(row(ui, 'plan.txt'), 'another file is listed');
  for (const name of ['note.yaml', 'plan.txt']) {
    const buttons = ui.qa('td.actions button:not(.menu-item)', row(ui, name));
    assert.ok(!buttons.some((button) => ui.text(button) === 'Löschen'), name + ': no button of its own');
    const items = ui.qa('[data-menu=more] + .menu .menu-item', row(ui, name));
    assert.equal(items[items.length - 1].dataset.action, 'delete', name + ': deleting comes last');
    assert.ok(items[items.length - 1].classList.contains('danger'), name + ': in the color of errors');
  }
  await ui.go('#/content/demo');
  await ui.waitFor(() => row(ui, 'odds'), 'the folder in the root');
  const items = ui.qa('[data-menu=more] + .menu .menu-item', row(ui, 'odds'));
  assert.equal(items[items.length - 1].dataset.action, 'delete-folder');
});

test('A new folder: the name is made safe first, the folder is created empty, and you land in it', async (t) => {
  const { server, ui } = await open(t);
  ui.click(ui.q('[data-act=new-folder]'));
  await ui.waitFor(() => ui.dialog(), 'dialog');
  assert.match(ui.text(ui.dialog()), /Neuer Ordner in \//);
  assert.match(ui.text(ui.q('.dialog p.muted')), /Gib einen Namen ein/, 'nothing yet to show');
  ui.set(ui.q('.dialog input[aria-label=Ordnername]'), 'Mein Handbuch');
  assert.equal(ui.text(ui.q('.dialog code')), '/mein-handbuch/', 'the name as it will be');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => ui.window.location.hash === '#/content/demo/mein-handbuch', 'now inside the new folder');
  await ui.waitFor(() => ui.q('.empty'), 'the empty folder');
  assert.match(ui.text(ui.q('.empty')), /Dieser Ordner ist leer/);
  assert.ok(server.listDir('sites/demo').includes('mein-handbuch'), 'the folder exists on the server');
  assert.deepEqual(server.listDir('sites/demo/mein-handbuch'), [], 'and is empty');
  assert.ok(ui.toasts().some((x) => /Ordner „mein-handbuch“ angelegt/.test(x)));

  // a page can be put into it right away
  ui.click(ui.byText('button', 'Neue Seite'));
  await ui.waitFor(() => ui.dialog(), 'dialog');
  ui.set(ui.q('.dialog input[aria-label=Titel]'), 'Einstieg');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => server.exists('sites/demo/mein-handbuch/einstieg.yaml'), 'the page is in the new folder');
});

test('A new page is offered the type most pages of its folder have, else a plain page', async (t) => {
  const { ui } = await open(t, '#/content/demo/notes');
  const offered = async () => {
    ui.click(ui.byText('button', 'Neue Seite'));
    await ui.waitFor(() => ui.dialog(), 'dialog');
    const value = ui.q('.dialog select[aria-label=Typ]').value;
    ui.key(ui.doc, 'Escape');
    await ui.waitFor(() => !ui.dialog(), 'closed');
    return value;
  };
  assert.equal(await offered(), 'article', 'two articles beside one page');
  // the root has pages of many types, most of them plain pages: not the first type by name
  await ui.go('#/content/demo');
  await ui.waitFor(() => ui.q('tr[data-name="notes"]'), 'the root');
  assert.equal(await offered(), 'page');
});

// The title and the name of the file stand in columns of their own; the page of the folder comes first, then the
// folders, each sorted by the column chosen, which the browser remembers.
test('The list shows the title and the file apart, the page of the folder first, and sorts by either', async (t) => {
  const { ui } = await open(t, '#/content/demo/sorted', 'tr[data-name="a-page.yaml"]');
  const order = () => ui.qa('.content-table tbody tr').map((tr) => tr.dataset.name);
  // the title (with the mark of the page of the folder), the file below it in a narrow list, and the file's column
  const cells = (name) => {
    const [title] = row(ui, name).cells;
    const file = ui.q('.file-col', row(ui, name));
    const mark = ui.q('[data-mark=folder-page]', title);
    return [
      ui.text(ui.q('a', title)) + (mark ? ' · ' + ui.text(mark) : ''),
      ui.text(ui.q('.file-inline', title)),
      ui.text(file),
    ];
  };
  const head = (by) => ui.q('[data-sort="' + by + '"]');

  // by the title, the default: a folder by the title of its own page, or by its name where it has none
  assert.deepEqual(order(), ['index.yaml', 'c-folder', 'd-folder', 'b-page.yaml', 'a-page.yaml']);
  assert.deepEqual(cells('index.yaml'), ['Sorted things · Seite des Ordners', 'index.yaml', 'index.yaml']);
  assert.deepEqual(cells('c-folder'), ['Bananas', 'c-folder/', 'c-folder/']);
  assert.deepEqual(cells('d-folder'), ['d-folder', 'd-folder/', 'd-folder/']);
  assert.deepEqual(cells('b-page.yaml'), ['Apples', 'b-page.yaml', 'b-page.yaml']);
  assert.equal(head('title').closest('th').getAttribute('aria-sort'), 'ascending');
  assert.equal(head('file').closest('th').hasAttribute('aria-sort'), false);

  // by the file, then the other way round; the page of the folder stays first
  ui.click(head('file'));
  assert.deepEqual(order(), ['index.yaml', 'c-folder', 'd-folder', 'a-page.yaml', 'b-page.yaml']);
  ui.click(head('file'));
  assert.deepEqual(order(), ['index.yaml', 'd-folder', 'c-folder', 'b-page.yaml', 'a-page.yaml']);
  assert.equal(head('file').closest('th').getAttribute('aria-sort'), 'descending');
  assert.equal(ui.window.document.activeElement, head('file'), 'the focus stays on the head');

  // the browser remembers it, in another folder too
  ui.window.location.hash = '#/content/demo/notes';
  await ui.waitFor(() => row(ui, 'second.yaml'), 'the other folder');
  assert.deepEqual(order(), ['second.yaml', 'first.yaml', 'about.yaml']);
  // the home page of the site is named so
  ui.window.location.hash = '#/content/demo';
  await ui.waitFor(() => row(ui, 'sorted'), 'the root');
  assert.equal(ui.text(ui.q('[data-mark=folder-page]', row(ui, 'index.yaml'))), 'Startseite');
});

// What a folder can be given besides its content stands in one menu at its head and in the menu "More" of its row in
// the folder above, so that nothing is missing in one of them; the buttons that make something stay buttons.
test('The functions of a folder stand in the menu at its head and in the menu of its row', async (t) => {
  const { ui } = await open(t);
  const actions = (menuButton) =>
    ui.qa('[data-action]', menuButton.nextElementSibling).map((item) => item.dataset.action);
  assert.ok(
    ui.q('[data-act=new-page]') && ui.q('[data-act=new-folder]') && ui.byText('.page-head button', 'Dateien hochladen'),
  );
  const head = ui.q('[data-menu=folder]');
  assert.equal(ui.text(head), 'Site', 'the root holds those of the site');
  assert.equal(head.title, 'Mehr für die Site demo');
  assert.deepEqual(actions(head), ['access', 'site-offline']);

  // the row of a folder holds them for that folder, beside copying, moving and the rest
  const more = ui.q('[data-menu=more]', row(ui, 'archiv'));
  const inRow = actions(more);
  for (const action of ['access', 'folder-offline', 'people', 'task', 'move'])
    assert.ok(inRow.includes(action), action + ' in ' + inRow.join(', '));
  ui.click(ui.menuItem(more, 'access'));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  assert.equal(ui.text(ui.q('.dialog h2')), 'Wer den Ordner /archiv sehen darf');
  ui.click(ui.byText('.dialog button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');

  // and its head the same, named for the folder
  await ui.go('#/content/demo/archiv');
  const folderHead = await ui.waitFor(() => ui.q('[data-menu=folder]'), 'the menu of the folder');
  assert.equal(ui.text(folderHead), 'Ordner');
  assert.equal(folderHead.title, 'Mehr für den Ordner /archiv');
  assert.deepEqual(actions(folderHead), ['access', 'folder-people', 'folder-offline']);
});

test('A new folder whose name starts with _ holds records, and a page can be put into it', async (t) => {
  const { server, ui } = await open(t);
  ui.click(ui.q('[data-act=new-folder]'));
  await ui.waitFor(() => ui.dialog(), 'dialog');
  ui.set(ui.q('.dialog input[aria-label=Ordnername]'), '_Orte');
  assert.equal(ui.text(ui.q('.dialog code')), '/_orte/', 'the _ in front stays');
  assert.match(ui.text(ui.q('.dialog p.muted')), /Datensätze/, 'and the dialog says what it means');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => ui.window.location.hash === '#/content/demo/_orte', 'now inside the new folder');
  await ui.waitFor(() => ui.q('[data-view=content] .empty'), 'the empty folder');
  ui.click(ui.byText('button', 'Neue Seite'));
  await ui.waitFor(() => ui.dialog(), 'dialog');
  ui.set(ui.q('.dialog input[aria-label=Titel]'), 'Bürgersaal');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => server.exists('sites/demo/_orte/buergersaal.yaml'), 'the page is in the folder of records');
});

test('A folder that exists is not created again, and a nested name is not possible with a slash', async (t) => {
  const { server, ui } = await open(t);
  ui.click(ui.q('[data-act=new-folder]'));
  await ui.waitFor(() => ui.dialog(), 'dialog');
  ui.set(ui.q('.dialog input[aria-label=Ordnername]'), 'archiv');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => ui.toasts().some((x) => /„archiv“ gibt es hier schon/.test(x)), 'refused');
  assert.ok(ui.dialog(), 'the dialog stays open to try another name');
  ui.set(ui.q('.dialog input[aria-label=Ordnername]'), 'a/b');
  assert.equal(ui.text(ui.q('.dialog code')), '/ab/', 'slashes are taken out: one folder at a time');
  ui.key(ui.doc, 'Escape');
  assert.ok(!server.listDir('sites/demo').includes('ab'), 'nothing was created');
});

test('Delete an empty folder', async (t) => {
  const { server, ui } = await open(t);
  ui.click(ui.q('[data-act=new-folder]'));
  await ui.waitFor(() => ui.dialog(), 'dialog');
  ui.set(ui.q('.dialog input[aria-label=Ordnername]'), 'leer');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  // Wait for the new folder's view to be drawn, not just for the address to change: the router ignores a change back to
  // the address it is still showing, so going back before it had left would keep the list from before the folder
  // existed.
  await ui.waitFor(
    () => ui.window.location.hash === '#/content/demo/leer' && ui.q('[data-view=content] .empty'),
    'in the empty folder',
  );
  await ui.go('#/content/demo');
  await ui.waitFor(() => row(ui, 'leer'), 'the empty folder in the list');
  ui.click(deleteItem(ui, 'leer'));
  await ui.waitFor(() => ui.dialog() && /Ordner löschen/.test(ui.text(ui.dialog())), 'the dialog');
  assert.match(ui.text(ui.dialog()), /Der Ordner „leer“ ist leer und wird entfernt/);
  ui.click(ui.byText('.dialog footer button', 'Ordner entfernen'));
  await ui.waitFor(() => !row(ui, 'leer'), 'gone from the list');
  assert.equal(server.listDir('sites/demo/leer'), null, 'the directory is gone');
});

test('Delete a folder with content: the dialog says what goes, and nothing happens before the confirmation', async (t) => {
  const { server, ui } = await open(t);
  ui.click(deleteItem(ui, 'archiv'));
  await ui.waitFor(() => ui.dialog() && /Ordner löschen/.test(ui.text(ui.dialog())), 'the dialog');
  const dialog = ui.dialog();
  assert.match(
    ui.text(dialog),
    /Der Ordner „archiv“ und alles darin wird gelöscht: 4 Dateien \(4 Seiten, 0 andere Dateien\)/,
  );
  const listed = ui.qa('.restore-list li code', dialog).map((c) => ui.text(c));
  assert.deepEqual(listed, ['2025/alt.yaml', 'a.yaml', 'b.yaml', 'index.yaml']);
  assert.equal(
    ui.q('[data-kind=referrers]', dialog),
    null,
    'the pages in the folder refer to each other, which does not count',
  );
  assert.match(ui.text(dialog), /bleibt live, bis du veröffentlichst/);
  // cancel: nothing is deleted
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
  assert.ok(server.exists('sites/demo/archiv/a.yaml'));
  // confirm
  ui.click(deleteItem(ui, 'archiv'));
  await ui.waitFor(() => ui.dialog() && /Ordner löschen/.test(ui.text(ui.dialog())), 'the dialog');
  ui.click(ui.byText('.dialog footer button', 'Ordner löschen (4 Dateien)'));
  await ui.waitFor(() => !row(ui, 'archiv'), 'the folder is gone from the list');
  assert.ok(!server.exists('sites/demo/archiv/a.yaml') && !server.exists('sites/demo/archiv/2025/alt.yaml'));
  assert.equal(server.listDir('sites/demo/archiv'), null, 'the directory itself is gone');
  assert.ok(ui.toasts().some((x) => /Ordner „archiv“ gelöscht \(4 Dateien\)/.test(x)));
});

test('A folder that pages elsewhere still refer to cannot be deleted; the dialog names them', async (t) => {
  const { server, ui } = await open(t);
  ui.click(deleteItem(ui, 'news'));
  await ui.waitFor(() => ui.dialog() && ui.q('[data-kind=referrers]', ui.dialog()), 'the dialog with the referrers');
  const dialog = ui.dialog();
  assert.match(
    ui.text(ui.q('[data-kind=referrers]', dialog)),
    /Das geht noch nicht: Seiten außerhalb des Ordners verweisen darauf/,
  );
  assert.match(
    ui.text(ui.q('[data-kind=referrers]', dialog)),
    /hello-camus\.yaml ← \/building-blocks\.yaml, \/de\/news\/hello-camus\.yaml, \/de\/tour\/seiten\.yaml, \/de\/tour\/vererbung\.yaml, \/de\/tour\/zugang\.yaml, \/tour\/access\.yaml, \/tour\/inheritance\.yaml, \/tour\/pages\.yaml/,
  );
  const buttons = ui.qa('.dialog footer button').map((b) => ui.text(b));
  assert.deepEqual(buttons, ['Schließen'], 'only a way out: there is no delete button');
  ui.click(ui.byText('.dialog footer button', 'Schließen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
  assert.ok(server.exists('sites/demo/news/hello-camus.yaml'), 'nothing was deleted');
});

test('A folder that a list uses as its source can be deleted, with a warning that says which page', async (t) => {
  const { server, ui } = await open(t);
  ui.click(deleteItem(ui, 'serie'));
  await ui.waitFor(() => ui.dialog() && ui.q('[data-kind=uses]', ui.dialog()), 'the warning');
  assert.match(ui.text(ui.q('[data-kind=uses]')), /1 Seite nutzt den Ordner als Quelle einer Liste/);
  assert.match(ui.text(ui.q('[data-kind=uses]')), /\/liste\.yaml/);
  ui.click(ui.byText('.dialog footer button', 'Ordner löschen (1 Datei)'));
  await ui.waitFor(() => !row(ui, 'serie'), 'deleted');
  assert.ok(!server.exists('sites/demo/serie/eins.yaml'));
  assert.ok(server.exists('sites/demo/liste.yaml'), 'the page that used it is untouched');
});

test('A deleted folder can be brought back from the live state, like a deleted page', async (t) => {
  const { server, ui } = await open(t);
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  ui.click(deleteItem(ui, 'archiv'));
  await ui.waitFor(() => ui.dialog() && /Ordner löschen/.test(ui.text(ui.dialog())), 'the dialog');
  ui.click(ui.byText('.dialog footer button', 'Ordner löschen (4 Dateien)'));
  await ui.waitFor(() => !server.exists('sites/demo/archiv/a.yaml'), 'deleted');
  await ui.go('#/content/demo'); // drawn again with the deleted folder as a row of its own
  await ui.waitFor(() => ui.q('tr[data-removed-dir="1"][data-name="archiv"]'), 'the deleted folder is listed');
  ui.click(ui.byText('button', 'Wiederherstellen', ui.q('tr[data-removed-dir="1"][data-name="archiv"]')));
  await ui.waitFor(() => ui.dialog() && /Wiederherstellen/.test(ui.text(ui.dialog())), 'the restore dialog');
  ui.click(ui.byText('.dialog footer button', 'Wiederherstellen (4)'));
  await ui.waitFor(
    () => server.exists('sites/demo/archiv/a.yaml') && server.exists('sites/demo/archiv/2025/alt.yaml'),
    'restored',
  );
});
