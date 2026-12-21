'use strict';
// A page with a time from which the live site no longer shows it (meta.offline_at, "Offline ab" in its metadata, or
// that of a folder it lies in): the list of the folder marks it, off the net or from when, and the editor sets and
// removes the time; a folder gets its time in a dialog of its own, and its files go with it; so does the whole site, in
// the dialog of its root. A link to what goes off the net is a hint.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const FILES = {
  'sites/demo/guide/vorbei.yaml': 'type: page\ntitle: Winterfest\nmeta: {offline_at: "2020-01-31T12:00"}\n',
  'sites/demo/guide/bald.yaml': 'type: page\ntitle: Sommerfest\nmeta:\n  offline_at: "2099-06-30T18:00"\n',
  'sites/demo/guide/bleibt.yaml': 'type: page\ntitle: Bleibt\n',
  'sites/demo/fest/_meta/_folder.yaml': 'offline_at: "2099-06-30T18:00"\n',
  'sites/demo/fest/programm/tanz.yaml': 'type: page\ntitle: Tanz\n',
  'sites/demo/fest/programm/plan.pdf': '%PDF-1.4\n',
  'sites/demo/guide/flyer.pdf': '%PDF-1.4\n',
  'sites/demo/winter/_meta/_folder.yaml': 'offline_at: "2020-01-31T12:00"\n',
  'sites/demo/winter/alt.pdf': '%PDF-1.4\n',
  'sites/demo/guide/links.yaml': "type: page\ntitle: Links\nfields: {body: '[Tanz](ref:/fest/programm/tanz)'}\n",
};

async function open(t, hash, ready) {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}

const section = (ui, title) =>
  ui.qa('details.section').find((d) => ui.text(d.querySelector('summary')).startsWith(title));

test('The list marks a page that is off the net and one that will be; the editor takes the time off', async (t) => {
  const { server, ui } = await open(t, '#/content/demo/guide', 'tr[data-name="vorbei.yaml"]');

  const gone = ui.q('tr[data-name="vorbei.yaml"] [data-mark=offline]');
  assert.ok(gone, 'the page whose time has come is marked');
  assert.equal(ui.text(gone), 'offline');
  assert.match(gone.title, /^Seit .*2020.* vom Netz: Die Live-Site zeigt die Seite nicht mehr\./);
  const ahead = ui.q('tr[data-name="bald.yaml"] [data-mark=offline-ahead]');
  assert.ok(ahead, 'the page whose time lies ahead says from when');
  assert.match(ui.text(ahead), /^offline ab .*2099/);
  assert.match(ahead.title, /^Ab .*2099.* zeigt die Live-Site die Seite nicht mehr/);
  assert.equal(ui.q('tr[data-name="bald.yaml"] [data-mark=offline]'), null);
  assert.equal(ui.q('tr[data-name="bleibt.yaml"] .chip.offline'), null, 'a page without a time has no mark');

  // the editor: the field of the metadata, with what it does
  await ui.go('#/edit/sites/demo/guide/bald.yaml');
  await ui.waitFor(() => section(ui, 'Metadaten'), 'the metadata');
  const field = ui.q('.schema-field[data-field=offline_at]', section(ui, 'Metadaten'));
  assert.equal(ui.text(field.querySelector('.schema-label')), 'Offline ab');
  assert.match(ui.text(field), /zeigt die Live-Site die Seite von selbst nicht mehr/);
  const input = field.querySelector('input');
  assert.equal(input.type, 'datetime-local');
  assert.equal(input.value, '2099-06-30T18:00');

  ui.set(input, '');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => !/offline_at/.test(server.read('sites/demo/guide/bald.yaml')), 'saved without the time');
  await ui.go('#/content/demo/guide');
  await ui.waitFor(() => ui.q('tr[data-name="bald.yaml"]'), 'the list again');
  assert.equal(ui.q('tr[data-name="bald.yaml"] .chip.offline'), null, 'the mark is gone with the time');
  assert.ok(ui.q('tr[data-name="vorbei.yaml"] [data-mark=offline]'), 'the other one keeps its mark');
});

test('A folder with a time marks itself, its pages, its files and its list; the dialog of a folder sets one', async (t) => {
  const { server, ui } = await open(t, '#/content/demo', 'tr[data-name="fest"]');
  const ahead = ui.q('tr[data-name="fest"] [data-mark=offline-ahead]');
  assert.ok(ahead, 'the folder with a time of its own is marked');
  assert.match(ahead.title, /^Ab .*2099.* zeigt die Live-Site die Seiten und Dateien des Ordners nicht mehr/);
  assert.equal(ui.q('tr[data-name="guide"] .chip.offline'), null, 'a folder without a time has no mark');

  await ui.go('#/content/demo/fest/programm');
  await ui.waitFor(() => ui.q('tr[data-name="tanz.yaml"] [data-mark=offline-ahead]'), 'the page in the folder below');
  assert.match(
    ui.q('tr[data-name="tanz.yaml"] [data-mark=offline-ahead]').title,
    /^Ab .*2099.* zeigt die Live-Site die Seite nicht mehr \(„Offline ab“ des Ordners \/fest\)/,
  );
  assert.match(
    ui.text(ui.q('.offline-banner')),
    /Seiten und Dateien dieses Ordners nicht mehr \(festgelegt im Ordner \/fest\)/,
  );
  const file = ui.q('tr[data-name="plan.pdf"] [data-mark=offline-ahead]');
  assert.ok(file, 'the file goes with the folder');
  assert.match(
    file.title,
    /^Ab .*2099.* liefert die Live-Site die Datei nicht mehr aus \(„Offline ab“ des Ordners \/fest\)/,
  );

  // the time of a folder has come: its files are off the net
  await ui.go('#/content/demo/winter');
  await ui.waitFor(() => ui.q('tr[data-name="alt.pdf"] [data-mark=offline]'), 'the file off the net');
  assert.match(
    ui.q('tr[data-name="alt.pdf"] [data-mark=offline]').title,
    /^Seit .*2020.* vom Netz: Die Live-Site liefert die Datei nicht mehr aus \(„Offline ab“ des Ordners \/winter\)/,
  );
  assert.match(ui.text(ui.q('.offline-banner')), /^Seit .*2020.* Seiten und Dateien dieses Ordners nicht mehr/);

  // a folder gets a time of its own in the dialog
  await ui.go('#/content/demo/guide');
  await ui.waitFor(() => ui.q('[data-menu=folder] + .menu [data-action=folder-offline]'), 'the item');
  assert.equal(ui.q('.offline-banner'), null, 'no line while the folder has no time');
  assert.equal(ui.q('tr[data-name="flyer.pdf"] .chip.offline'), null, 'a file of a folder without a time has no mark');
  ui.click(ui.menuItem('[data-menu=folder]', 'folder-offline'));
  await ui.waitFor(() => ui.q('[data-section=folder-offline] input'), 'the dialog');
  const input = ui.q('[data-section=folder-offline] input');
  assert.equal(input.type, 'datetime-local');
  ui.set(input, '2099-07-01T10:00');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(
    () => /offline_at/.test(server.read('sites/demo/guide/_meta/_folder.yaml') || ''),
    'the time in the metadata of the folder',
  );
  await ui.waitFor(() => ui.q('.offline-banner'), 'the line above the list');
  assert.match(ui.text(ui.q('.offline-banner')), /^Ab .*2099.* dieses Ordners nicht mehr \(„Offline ab …“\)/);
  await ui.waitFor(() => ui.q('tr[data-name="bleibt.yaml"] [data-mark=offline-ahead]'), 'its pages are marked');
  assert.ok(ui.q('tr[data-name="flyer.pdf"] [data-mark=offline-ahead]'), 'and its files');
});

test('The root of a site sets the time of the whole site; a link to what goes offline is a hint', async (t) => {
  const { server, ui } = await open(t, '#/content/demo', '[data-menu=folder] + .menu [data-action=site-offline]');
  assert.equal(ui.q('.offline-banner'), null, 'no line while the site has no time');
  assert.equal(ui.menuItem('[data-menu=folder]', 'folder-offline'), null, 'the root has the item of the site');
  ui.click(ui.menuItem('[data-menu=folder]', 'site-offline'));
  await ui.waitFor(() => ui.q('[data-section=site-offline] input'), 'the dialog');
  const input = ui.q('[data-section=site-offline] input');
  assert.equal(input.type, 'datetime-local');
  assert.match(ui.text(ui.q('[data-section=site-offline]')), /keine Seite und keine Datei der Site mehr/);
  ui.set(input, '2099-08-01T09:00');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(
    () => /offline_at/.test(server.read('sites/demo/_site.yaml') || ''),
    'the time in the site settings',
  );
  assert.match(server.read('sites/demo/_site.yaml'), /offline_at: ["']?2099-08-01T09:00/);
  await ui.waitFor(() => ui.q('.offline-banner'), 'the line above the list');
  assert.match(
    ui.text(ui.q('.offline-banner')),
    /^Ab .*2099.* keine Seite und keine Datei der Site mehr \(„Offline ab …“ in der Wurzel der Site\)/,
  );

  await ui.go('#/content/demo/guide');
  await ui.waitFor(() => ui.q('tr[data-name="bleibt.yaml"] [data-mark=offline-ahead]'), 'its pages are marked');
  assert.match(ui.q('tr[data-name="bleibt.yaml"] [data-mark=offline-ahead]').title, /mit der ganzen Site/);
  assert.match(ui.q('tr[data-name="flyer.pdf"] [data-mark=offline-ahead]').title, /mit der ganzen Site/);
  assert.match(
    ui.q('tr[data-name="vorbei.yaml"] [data-mark=offline]').title,
    /Seite nicht mehr/,
    'a page with an earlier time of its own keeps it',
  );

  // the page that links into the folder with a time is a hint
  await ui.go('#/tasks?show=hints&subject=' + encodeURIComponent('/sites/demo/guide/links.yaml'));
  await ui.waitFor(() => ui.q('tr[data-hint=offline]'), 'the hint');
  const hint = ui.q('tr[data-hint=offline]');
  assert.equal(hint.dataset.key, 'offline:/fest/programm/tanz');
  assert.equal(ui.text(hint.querySelector('.hint-label')), 'Verweis auf etwas, das offline geht');
  assert.match(
    ui.text(hint.querySelector('.hint-detail')),
    /^Zeigt auf \/fest\/programm\/tanz, das am .*2099.* mit dem Ordner \/fest vom Netz geht\./,
  );
  assert.ok(ui.q('tr[data-hint=offline] [data-act=fix]'), 'a button leads to the page');
});
