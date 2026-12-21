'use strict';
// Choosing several entries of the content list, and deleting, moving and copying them at once.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const FILES = {
  'sites/demo/pile/a.yaml': 'type: page\ntitle: A\nfields:\n  next: ref:/pile/b\n',
  'sites/demo/pile/b.yaml': 'type: page\ntitle: B\n',
  'sites/demo/pile/c.yaml': 'type: page\ntitle: C\n',
  'sites/demo/pile/plan.txt': 'A plan\n',
  'sites/demo/pile/old/d.yaml': 'type: page\ntitle: D\n',
  'sites/demo/refers.yaml': 'type: page\ntitle: Refers\nfields:\n  link: ref:/pile/c\n',
  'sites/demo/target/c.yaml': 'type: page\ntitle: Another C\n',
};

async function open(t, hash = '#/content/demo/pile') {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q('tr[data-name] [data-pick]'), 'the list');
  return { server, ui };
}
const row = (ui, name) => ui.q('tr[data-name="' + name + '"]');
const bar = (ui) => ui.q('.content-selection');
const mouse = (ui, type, target, keys = {}) =>
  target.dispatchEvent(new ui.window.MouseEvent(type, { bubbles: true, cancelable: true, button: 0, ...keys }));
// a click on the icon of a row, with Shift where shift
const pick = (ui, name, shift) => mouse(ui, 'click', ui.q('[data-pick]', row(ui, name)), { shiftKey: !!shift });
// a click on the free room of a row (its kind), with the keys given
const clickRow = (ui, name, keys) => mouse(ui, 'click', ui.q('.kind-col', row(ui, name)), keys);
// what pressed next: the mouse or a finger
function press(ui, pointerType) {
  const event = new ui.window.Event('pointerdown', { bubbles: true });
  Object.defineProperty(event, 'pointerType', { value: pointerType });
  ui.q('.file-list').dispatchEvent(event);
}
const key = (ui, keyName, keys = {}) =>
  ui.doc.body.dispatchEvent(
    new ui.window.KeyboardEvent('keydown', { key: keyName, bubbles: true, cancelable: true, ...keys }),
  );
const chosen = (ui) => ui.qa('tr.selected').map((tr) => tr.dataset.name);
async function chooseAndAct(ui, names, act) {
  for (const name of names) pick(ui, name);
  ui.click(ui.q('[data-act=' + act + ']', bar(ui)));
  return ui.waitFor(() => ui.dialog(), 'the dialog');
}

test('The icon of a row chooses it and turns into a check mark, the row as in a file manager', async (t) => {
  const { ui } = await open(t);
  assert.equal(bar(ui).hidden, true, 'no bar while nothing is chosen');
  const icon = ui.q('[data-pick]', row(ui, 'a.yaml'));
  assert.equal(icon.tagName, 'BUTTON');
  assert.equal(icon.getAttribute('aria-label'), 'a.yaml auswählen');
  assert.equal(icon.getAttribute('aria-pressed'), 'false');
  assert.ok(ui.q('[data-icon=page]', icon) && ui.q('.pick-check', icon), 'the icon of the page and the check mark');
  assert.equal(ui.q('a [data-icon=page]', row(ui, 'a.yaml')), null, 'the link of the title has no icon of its own');

  pick(ui, 'a.yaml');
  assert.equal(icon.getAttribute('aria-pressed'), 'true');
  assert.equal(bar(ui).hidden, false);
  assert.match(ui.text(bar(ui)), /^1 Eintrag ausgewählt/);
  assert.deepEqual(
    ui.qa('button', bar(ui)).map((button) => ui.text(button)),
    ['Verschieben nach …', 'Kopieren nach …', 'Löschen', 'Alle auswählen', 'Auswahl aufheben'],
  );
  pick(ui, 'c.yaml');
  assert.deepEqual(chosen(ui), ['a.yaml', 'c.yaml'], 'an icon chooses besides the others');
  pick(ui, 'a.yaml');
  assert.deepEqual(chosen(ui), ['c.yaml'], 'and no longer');

  // a click on the row chooses it alone, a second one no longer; Ctrl or ⌘ besides the others, Shift those between
  clickRow(ui, 'b.yaml');
  assert.deepEqual(chosen(ui), ['b.yaml']);
  clickRow(ui, 'b.yaml');
  assert.deepEqual(chosen(ui), []);
  clickRow(ui, 'a.yaml');
  clickRow(ui, 'plan.txt', { metaKey: true });
  assert.deepEqual(chosen(ui), ['a.yaml', 'plan.txt']);
  clickRow(ui, 'b.yaml', { shiftKey: true });
  assert.deepEqual(chosen(ui), ['a.yaml', 'b.yaml', 'c.yaml', 'plan.txt'], 'from the one clicked before');
  clickRow(ui, 'old', { ctrlKey: true });
  assert.deepEqual(chosen(ui), ['old', 'a.yaml', 'b.yaml', 'c.yaml', 'plan.txt']);
  clickRow(ui, 'old', { ctrlKey: true });
  ui.window.addEventListener('click', (e) => e.preventDefault(), { capture: true, once: true }); // stays here
  mouse(ui, 'click', ui.q('td:first-child a', row(ui, 'b.yaml')));
  const more = ui.q('td.actions button', row(ui, 'b.yaml'));
  mouse(ui, 'click', more);
  mouse(ui, 'click', more);
  assert.deepEqual(chosen(ui), ['a.yaml', 'b.yaml', 'c.yaml', 'plan.txt'], 'links and buttons choose nothing');
  ui.click(ui.q('[data-act=clear-selection]'));
  assert.deepEqual(chosen(ui), []);
  assert.equal(bar(ui).hidden, true);
});

test('A finger chooses one row after another, the mouse sweeps over them, the keys choose all or none', async (t) => {
  const { ui } = await open(t);
  press(ui, 'touch');
  clickRow(ui, 'a.yaml');
  clickRow(ui, 'c.yaml');
  assert.deepEqual(chosen(ui), ['a.yaml', 'c.yaml'], 'a tap on the row chooses as the icon does');
  clickRow(ui, 'a.yaml');
  assert.deepEqual(chosen(ui), ['c.yaml']);

  press(ui, 'mouse');
  mouse(ui, 'mousedown', ui.q('.kind-col', row(ui, 'a.yaml')));
  mouse(ui, 'mousemove', ui.q('.status', row(ui, 'b.yaml')));
  mouse(ui, 'mousemove', ui.q('.kind-col', row(ui, 'plan.txt')));
  assert.deepEqual(chosen(ui), ['a.yaml', 'b.yaml', 'c.yaml', 'plan.txt'], 'the rows swept over');
  mouse(ui, 'mousemove', ui.q('.kind-col', row(ui, 'b.yaml')));
  mouse(ui, 'mouseup', ui.doc.body);
  clickRow(ui, 'b.yaml');
  assert.deepEqual(chosen(ui), ['a.yaml', 'b.yaml'], 'back again, and the click that ends it chooses nothing more');
  await new Promise((resolve) => setTimeout(resolve, 0));
  mouse(ui, 'mousedown', ui.q('.kind-col', row(ui, 'old')), { metaKey: true });
  mouse(ui, 'mousemove', ui.q('.kind-col', row(ui, 'old')));
  mouse(ui, 'mousemove', ui.q('.kind-col', row(ui, 'plan.txt')));
  mouse(ui, 'mouseup', ui.doc.body);
  assert.deepEqual(chosen(ui), ['old', 'a.yaml', 'b.yaml', 'c.yaml', 'plan.txt'], 'with ⌘ besides the others');
  await new Promise((resolve) => setTimeout(resolve, 0));

  // Escape that closes a menu leaves the choice
  const more = ui.q('td.actions [data-menu="more"]', row(ui, 'c.yaml'));
  ui.click(more);
  assert.equal(more.getAttribute('aria-expanded'), 'true');
  key(ui, 'Escape');
  assert.equal(more.getAttribute('aria-expanded'), 'false', 'the menu is closed');
  assert.deepEqual(chosen(ui), ['old', 'a.yaml', 'b.yaml', 'c.yaml', 'plan.txt']);
  key(ui, 'Escape');
  assert.deepEqual(chosen(ui), []);
  key(ui, 'a', { metaKey: true });
  assert.deepEqual(chosen(ui), ['old', 'a.yaml', 'b.yaml', 'c.yaml', 'plan.txt']);
  assert.equal(ui.q('[data-act=select-all]', bar(ui)), null, 'nothing more to choose');
  key(ui, 'Escape');
  pick(ui, 'b.yaml');
  ui.click(ui.q('[data-act=select-all]', bar(ui)));
  assert.match(ui.text(bar(ui)), /^5 Einträge ausgewählt/);

  // the choice stays when the list is sorted anew
  key(ui, 'Escape');
  pick(ui, 'b.yaml');
  ui.click(ui.q('[data-sort=file]'));
  assert.deepEqual(chosen(ui), ['b.yaml']);

  // the settings, the navigation and the not-found page of the site stay where they are
  await ui.go('#/content/demo');
  await ui.waitFor(() => row(ui, 'pile'), 'the root');
  assert.ok(ui.q('[data-pick]', row(ui, 'pile')));
  for (const name of ['_site.yaml', '_navigation.yaml', '_404.yaml']) {
    assert.equal(ui.q('[data-pick]', row(ui, name)), null, name + ' has no icon that chooses');
    // its icon stands where those of the others do, and the name of its file beside it, not below it
    assert.ok(ui.q('.entry-title > .lead > .ic', row(ui, name)), name + ' has its icon in front');
    assert.equal(ui.q('a .ic', ui.q('td', row(ui, name))), null, name + ': the link holds no icon');
    assert.ok(ui.q('.entry-title > div > .file-inline', row(ui, name)), name + ': the name of its file');
    clickRow(ui, name);
  }
  assert.deepEqual(chosen(ui), []);
});

test('The icon of an entry says its kind by its symbol and the color of its badge', async (t) => {
  const server = await startServer({
    files: {
      ...FILES,
      'site-store/demo.yaml': 'hosts: [127.0.0.1]\ndefault: true\nlanguages: [en, de]\n',
      'sites/demo/de/index.yaml': 'type: page\ntitle: Welcome\n',
      'sites/demo/hello.yaml': 'type: page\ntitle: Hello\n',
      'sites/demo/notes.txt': 'Notes\n',
    },
  });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/content/demo');
  ui.closeAfter(t);
  await ui.waitFor(() => row(ui, 'de'), 'the root');
  const expected = {
    'index.yaml': ['home', 'page'],
    'hello.yaml': ['page', 'page'],
    pile: ['folder', 'folder'],
    de: ['translate', 'language'],
    'notes.txt': ['file', 'neutral'],
    '_site.yaml': ['tune', 'neutral'],
    '_navigation.yaml': ['account-tree', 'neutral'],
    '_404.yaml': ['link-off', 'neutral'],
  };
  for (const [name, [symbol, tone]] of Object.entries(expected)) {
    const lead = ui.q('.entry-title > :is(.pick, .lead)', row(ui, name));
    assert.ok(lead, name + ' has an icon in front');
    assert.equal(ui.q('.ic', lead).dataset.icon, symbol, name + ': its symbol');
    assert.ok(lead.classList.contains('tone-' + tone), name + ': the color of ' + tone);
  }

  // below the root, de is a folder like any other, and the page of a folder is no home page
  await ui.go('#/content/demo/de');
  await ui.waitFor(() => row(ui, 'index.yaml'), 'the folder');
  assert.equal(ui.q('[data-pick] .ic', row(ui, 'index.yaml')).dataset.icon, 'page');
});

test('What is chosen is deleted at once, the references among it not holding it up, and comes back', async (t) => {
  const { server, ui } = await open(t);
  await chooseAndAct(ui, ['a.yaml', 'b.yaml', 'old'], 'delete-chosen');
  assert.equal(ui.text(ui.q('.dialog h2')), '3 Einträge löschen');
  assert.match(ui.text(ui.dialog()), /Gelöscht werden: 3 Einträge mit 3 Dateien \(3 Seiten, 0 andere Dateien\)\./);
  assert.deepEqual(
    ui.qa('.dialog .restore-list code').map((code) => ui.text(code)),
    ['/pile/old', '/pile/a.yaml', '/pile/b.yaml'],
  );
  assert.equal(ui.q('.dialog [data-kind=referrers]'), null, 'a refers to b, which goes as well');
  ui.click(ui.byText('.dialog footer button', 'Löschen (3 Dateien)'));
  await ui.waitFor(() => !row(ui, 'a.yaml') && !row(ui, 'old'), 'gone from the list');
  for (const file of ['pile/a.yaml', 'pile/b.yaml', 'pile/old/d.yaml'])
    assert.ok(!server.exists('sites/demo/' + file), file + ' is gone');
  assert.ok(server.exists('sites/demo/pile/c.yaml'), 'what was not chosen stays');
  assert.equal(bar(ui).hidden, true, 'the choice is gone with them');
  assert.ok(
    ui.toasts().some((x) => /3 Einträge gelöscht \(3 Dateien\)\. Sie bleiben 30 Tage im Papierkorb\./.test(x)),
    ui.toasts().join(' | '),
  );
  assert.equal((await server.api('GET', '/trash')).json.length, 3, 'a deletion of its own for each');

  ui.click(ui.q('.toast [data-act=undo-delete]'));
  await ui.waitFor(() => row(ui, 'a.yaml') && row(ui, 'old'), 'back in the list');
  assert.equal(server.read('sites/demo/pile/a.yaml'), FILES['sites/demo/pile/a.yaml']);
  assert.ok(server.exists('sites/demo/pile/old/d.yaml'));
  assert.ok(ui.toasts().some((x) => /3 Einträge sind wieder da, wo sie waren\./.test(x)));
  assert.deepEqual((await server.api('GET', '/trash')).json, [], 'out of the trash');
});

test('What is chosen stays while pages that stay refer to it', async (t) => {
  const { server, ui } = await open(t);
  await chooseAndAct(ui, ['c.yaml', 'plan.txt'], 'delete-chosen');
  const block = ui.q('.dialog [data-kind=referrers]');
  assert.match(ui.text(block), /Noch nicht möglich: Seiten, die bleiben, verweisen auf Ausgewähltes\./);
  assert.match(ui.text(block), /\/pile\/c\.yaml ← \/refers\.yaml/);
  assert.deepEqual(
    ui.qa('.dialog footer button').map((button) => ui.text(button)),
    ['Schließen'],
  );
  ui.click(ui.byText('.dialog footer button', 'Schließen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
  assert.ok(server.exists('sites/demo/pile/c.yaml') && server.exists('sites/demo/pile/plan.txt'));
  assert.deepEqual(chosen(ui), ['c.yaml', 'plan.txt'], 'the choice stays');
});

test('What is chosen moves into one folder, the references to it following', async (t) => {
  const { server, ui } = await open(t);
  await chooseAndAct(ui, ['a.yaml', 'c.yaml'], 'move-chosen');
  assert.equal(ui.text(ui.q('.dialog h2')), '2 Einträge verschieben');
  const confirm = () => ui.byText('.dialog footer button', 'Verschieben');
  assert.match(ui.text(ui.q('.dialog [data-kind=failure]')), /Wähle den Zielordner\./);
  assert.ok(confirm().disabled);

  // a page of that name is there already: the entry says so, and nothing can happen
  ui.set(ui.q('.dialog input[aria-label=Zielordner]'), '/target');
  const failed = await ui.waitFor(() => ui.q('.dialog li.failed'), 'the conflict');
  assert.equal(failed.dataset.source, '/sites/demo/pile/c.yaml');
  assert.match(ui.text(ui.q('[data-kind=problems]', failed)), /gibt es schon/);
  assert.ok(confirm().disabled);

  ui.set(ui.q('.dialog input[aria-label=Zielordner]'), 'moved');
  await ui.waitFor(() => ui.q('.dialog .relocate-many') && !ui.q('.dialog li.failed'), 'the plan');
  assert.match(ui.text(ui.q('.dialog .relocate-summary')), /Verschiebt 2 Einträge nach \/moved\./);
  assert.deepEqual(
    ui.qa('.dialog .relocate-many > li').map((li) => ui.text(li)),
    ['/pile/a.yaml → /moved/a.yaml', '/pile/c.yaml → /moved/c.yaml'],
  );
  assert.match(ui.text(ui.q('.dialog [data-kind=rewrites]')), /1 andere Seite wird angepasst\./);
  await ui.waitFor(() => !confirm().disabled, 'ready');
  ui.click(confirm());
  await ui.waitFor(() => !ui.dialog() && !row(ui, 'a.yaml'), 'moved');
  assert.ok(server.exists('sites/demo/moved/a.yaml') && server.exists('sites/demo/moved/c.yaml'));
  assert.ok(!server.exists('sites/demo/pile/a.yaml') && !server.exists('sites/demo/pile/c.yaml'));
  assert.match(server.read('sites/demo/refers.yaml'), /ref:\/moved\/c/, 'the reference follows');
  assert.ok(ui.toasts().some((x) => /2 Einträge verschoben\./.test(x)));
  assert.equal(bar(ui).hidden, true);
});

test('What is chosen is copied into one folder and stays where it is', async (t) => {
  const { server, ui } = await open(t);
  await chooseAndAct(ui, ['b.yaml', 'plan.txt'], 'copy-chosen');
  assert.equal(ui.text(ui.q('.dialog h2')), '2 Einträge kopieren');
  assert.equal(ui.q('.dialog select[aria-label=Ziel-Site]').value, 'demo', 'into this site, or another one');
  ui.set(ui.q('.dialog input[aria-label=Zielordner]'), '/copies');
  const confirm = () => ui.byText('.dialog footer button', 'Kopieren');
  await ui.waitFor(() => ui.q('.dialog .relocate-many') && !confirm().disabled, 'the plan');
  ui.click(confirm());
  await ui.waitFor(() => !ui.dialog(), 'copied');
  for (const name of ['b.yaml', 'plan.txt']) {
    assert.equal(server.read('sites/demo/copies/' + name), server.read('sites/demo/pile/' + name), name);
  }
  assert.ok(ui.toasts().some((x) => /2 Einträge kopiert\./.test(x)));
});
