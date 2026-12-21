'use strict';
// The trash (view-trash.js): what is deleted waits there for some days. The message of a deletion takes it back at
// once; the view of the trash brings it back later, or removes it for good.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const FILES = {
  'sites/demo/entwurf.yaml': 'type: page\ntitle: Nie veröffentlicht\nfields:\n  teaser: Noch nirgends live\n',
  'sites/demo/archiv/index.yaml': 'type: page\ntitle: Archiv\n',
  'sites/demo/archiv/a.yaml': 'type: page\ntitle: A\n',
  'sites/demo/archiv/plan.pdf': '%PDF-1.4 plan',
  'sites/demo/archiv/_meta/plan.pdf.yaml': 'title: Der Plan\n',
  'sites/demo/alt.yaml': 'type: page\ntitle: Alt\n',
};

async function open(t, hash) {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t, { junk: true });
  return { server, ui };
}

const row = (ui, name) => ui.q('tr[data-name="' + name + '"]');

// Deletes the row named so in the content view, as the item of its menu "More" (action) and the question do.
async function deleteRow(ui, name, action, label) {
  await ui.waitFor(() => ui.q('[data-menu=more]', row(ui, name)), name);
  ui.click(ui.menuItem(ui.q('[data-menu=more]', row(ui, name)), action));
  await ui.waitFor(() => ui.dialog(), 'the question');
  const question = ui.text(ui.dialog());
  ui.click(ui.byText('.dialog footer button', label));
  await ui.waitFor(() => !row(ui, name), 'deleted');
  return question;
}

test('A deleted page comes back at once with "Undo" in the message', async (t) => {
  const { server, ui } = await open(t, '#/content/demo');
  await ui.waitFor(() => row(ui, 'entwurf.yaml'), 'the page');
  assert.ok(ui.q('[data-nav=trash]'), 'the trash in the navigation');
  const question = await deleteRow(ui, 'entwurf.yaml', 'delete', 'Löschen');
  assert.match(question, /30 Tage lang aus dem Papierkorb zurückholen/);
  assert.ok(!server.exists('sites/demo/entwurf.yaml'));
  await ui.waitFor(
    () => ui.toasts().some((x) => /Gelöscht\. Es bleibt 30 Tage im Papierkorb\./.test(x)),
    'the message',
  );

  ui.click(ui.q('.toast [data-act=undo-delete]'));
  await ui.waitFor(() => row(ui, 'entwurf.yaml'), 'in the list again');
  assert.equal(server.read('sites/demo/entwurf.yaml'), FILES['sites/demo/entwurf.yaml'], 'as it was');
  assert.ok(ui.toasts().some((x) => /„entwurf\.yaml“ ist wieder da, wo es war\./.test(x)));
  const trash = (await server.api('GET', '/trash')).json;
  assert.deepEqual(trash, [], 'out of the trash');
});

test('The trash brings a folder back with everything in it and removes others for good', async (t) => {
  const { server, ui } = await open(t, '#/content/demo');
  await ui.waitFor(() => row(ui, 'archiv'), 'the folder');
  await deleteRow(ui, 'archiv', 'delete-folder', 'Ordner löschen (4 Dateien)');
  await deleteRow(ui, 'alt.yaml', 'delete', 'Löschen');
  assert.ok(!server.exists('sites/demo/archiv/_meta/plan.pdf.yaml'));

  await ui.go('#/trash');
  const entry = (path) => ui.q('[data-view=trash] tr[data-path="' + path + '"]');
  await ui.waitFor(() => entry('/sites/demo/archiv') && entry('/sites/demo/alt.yaml'), 'both in the trash');
  assert.match(ui.text(entry('/sites/demo/archiv')), /archiv.*4 Dateien/);
  assert.match(ui.text(entry('/sites/demo/alt.yaml')), /Alt/, 'a page with its title');

  ui.click(ui.q('[data-act=restore]', entry('/sites/demo/archiv')));
  await ui.waitFor(() => !entry('/sites/demo/archiv'), 'brought back');
  for (const file of Object.keys(FILES).filter((f) => f.startsWith('sites/demo/archiv/'))) {
    assert.equal(server.read(file), FILES[file], file + ' wie es war');
  }

  ui.click(ui.q('[data-act=remove]', entry('/sites/demo/alt.yaml')));
  await ui.waitFor(() => ui.dialog() && /Endgültig entfernen\?/.test(ui.text(ui.dialog())), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Endgültig entfernen'));
  await ui.waitFor(() => /Der Papierkorb ist leer\./.test(ui.text(ui.q('[data-view=trash]'))), 'empty');
  assert.ok(!server.exists('sites/demo/alt.yaml'), 'gone for good');
});

test('The drafts of a deleted page wait with it in the trash and come back with it', async (t) => {
  const { server, ui } = await open(t, '#/content/demo');
  const draft = await server.api('PATCH', '/models/sites/demo/alt.yaml', {
    draft: true,
    set: [{ path: 'title', value: 'Alt, im Entwurf' }],
  });
  assert.equal(draft.status, 200, draft.text);
  await deleteRow(ui, 'alt.yaml', 'delete', 'Löschen');

  await ui.go('#/trash');
  const entry = () => ui.q('[data-view=trash] tr[data-path="/sites/demo/alt.yaml"]');
  await ui.waitFor(entry, 'in the trash');
  assert.match(ui.text(entry()), /Alt.*1 Entwurf/, 'with its draft');
  ui.click(ui.q('[data-act=restore]', entry()));
  await ui.waitFor(() => !entry(), 'brought back');
  const back = (await server.api('GET', '/models/sites/demo/alt.yaml?draft=1')).json;
  assert.equal(back.draft, true, 'the draft is back');
  assert.ok(!back.stale, 'and stands on the page');
  assert.match(back.yaml, /title: Alt, im Entwurf/);
});
