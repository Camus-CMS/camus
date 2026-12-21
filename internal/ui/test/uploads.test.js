'use strict';
// Stage 2 of docs/DAM.md in the UI: a duplicate is asked about before it is uploaded, an archive is unpacked into the
// folder, fields are set for many files at once, the media view shows the storage and the twins, and the sites take a
// quota and the rule that images need a description.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, zipOf } = require('./harness');

const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);

const HEIC = Buffer.from(
  [
    'AAAAGGZ0eXBoZWljAAAAAG1pZjFoZWljAAABRm1ldGEAAAAAAAAAIWhkbHIAAAAAAAAAAHBpY3QAAAAAAAAAAAAAAAAAAAAADnBp',
    'dG0AAAAAAAEAAAAoaWluZgAAAAAAAQAAABppbmZlAgAAAAABAABodmMxaW1hZ2UAAAAAHmlsb2MAAAAARAAAAQABAAAAAQAAAWYA',
    'AAA3AAAAxWlwcnAAAACmaXBjbwAAABRpc3BlAAAAAAAAACAAAAAQAAAAEHBpeGkAAAAAAwgICAAAAGdodmNDAQFgAAAAsAAAAAAA',
    'HvAA/P34+AAADwOgAAEAF0ABDAH//wFgAAADALAAAAMAAAMAHqwJoQABABtCAQEBYAAAAwCwAAADAAADAB6gQhFlrTksIICiAAEA',
    'B0QBwHGBmSAAAAATY29scm5jbHgAAQANAAaAAAAAF2lwbWEAAAAAAAAAAQABBIGCgwQAAAA/bWRhdAAAADMoAawrgOykH/Elf+zv',
    'sudhlhDO393Xad2ej+cejBNtXGYo09HWYGadoyXa5oj/t9f2TN4=',
  ].join(''),
  'base64',
); // 32 × 16, red on the left and blue on the right, as an iPhone stores a photo

const FILES = {
  'site-store/blog.yaml': 'hosts: [blog.localtest.me, 127.0.0.1]\nquota: 1GB\n',
  'sites/blog/media/stapel/eins.png': PNG,
  'sites/blog/media/stapel/zwei.png': PNG,
};

async function open(t, hash, ready) {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}
const card = (ui, p) => ui.q(`.media-card[data-path="${p}"]`);
function choose(ui, files) {
  const input = ui.q('input[type=file]');
  Object.defineProperty(input, 'files', { value: files, configurable: true });
  input.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
}

test('Media: the storage, and files that are there twice', async (t) => {
  const { ui } = await open(t, '#/media/blog', '.media-card');
  await ui.waitFor(() => !ui.q('[data-info=storage]').hidden, 'storage');
  assert.match(ui.text(ui.q('[data-info=storage]')), /^[\d.]+ (B|KB|MB) von 1\.0 GB belegt$/);
  assert.ok(ui.q('[data-state=twins]', card(ui, '/media/stapel/eins.png')), 'a twin');
  const show = ui.q('[data-act=show]');
  show.value = 'twins';
  show.dispatchEvent(new ui.window.Event('change'));
  assert.deepEqual(
    ui.qa('.media-card').map((c) => c.dataset.path),
    ['/media/stapel/eins.png', '/media/stapel/zwei.png'],
  );
});

test('Media: a file that is there already is asked about, skipped or uploaded all the same', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card');
  choose(ui, [new ui.window.File([PNG], 'Dritte.png', { type: 'image/png' })]);
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog [data-info=duplicates]'), 'the question');
  assert.match(ui.text(ui.q('.dialog h2')), /„Dritte\.png“ gibt es schon/);
  assert.match(ui.text(ui.q('.dialog [data-info=duplicates]')), /ref:\/media\/stapel\/eins\.png \(Site „blog“\)/);
  ui.click(ui.byText('.dialog footer button', 'Überspringen'));
  await ui.waitFor(() => !ui.dialog(), 'skipped');
  assert.ok(!server.exists('sites/blog/media/dritte.png'), 'not uploaded');

  choose(ui, [new ui.window.File([PNG], 'Dritte.png', { type: 'image/png' })]);
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog [data-info=duplicates]'), 'the question again');
  ui.click(ui.byText('.dialog footer button', 'Trotzdem hochladen'));
  await ui.waitFor(() => card(ui, '/media/dritte.png'), 'uploaded all the same');
});

test('Media: a ZIP archive is unpacked into the folder, and what it skipped is named', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card');
  const archive = zipOf({
    'Plakate/Sommer Fest.PNG': Buffer.concat([PNG, Buffer.from('anders')]),
    'Plakate/programm.txt': 'Programm',
    'werkzeug.exe': 'MZ',
  });
  choose(ui, [new ui.window.File([archive], 'Fest.zip', { type: 'application/zip' })]);
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog [data-info=skipped]'), 'the skipped files');
  assert.match(
    ui.text(ui.q('.dialog [data-info=skipped]')),
    /werkzeug\.exe – Dieser Dateityp ist nicht erlaubt: \.exe\./,
  );
  ui.click(ui.byText('.dialog footer button', 'OK'));
  await ui.waitFor(() => card(ui, '/media/plakate/sommer-fest.png'), 'unpacked');
  assert.ok(server.exists('sites/blog/media/plakate/programm.txt'));
});

test('Media: fields are set for many chosen files at once', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card');
  for (const p of ['/media/stapel/eins.png', '/media/stapel/zwei.png'])
    ui.check(ui.q('.media-check input', card(ui, p)), true);
  ui.click(ui.q('[data-act=set-fields]'));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog #bulk-meta-sf-credit'), 'the dialog');
  assert.ok(!ui.q('.dialog #bulk-meta-sf-tags'), 'the tags have actions of their own');
  ui.set(ui.q('.dialog #bulk-meta-sf-credit'), 'Foto: Anna Berg');
  ui.click(ui.byText('.dialog footer button', 'Setzen'));
  await ui.waitFor(() => !ui.dialog(), 'set');
  assert.equal(server.read('sites/blog/media/stapel/_meta/eins.png.yaml'), 'credit: "Foto: Anna Berg"\n');
  assert.equal(server.read('sites/blog/media/stapel/_meta/zwei.png.yaml'), 'credit: "Foto: Anna Berg"\n');
});

test('Sites: a quota and accessibility required', async (t) => {
  const { server, ui } = await open(t, '#/sites', '[data-view=sites] tr[data-site=demo]');
  ui.click(ui.byText('button', 'Bearbeiten', ui.q('tr[data-site=demo]')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog [data-field=quota]'), 'the form');
  ui.set(ui.q('.dialog [data-field=quota]'), '5GB');
  const accessibility = ui.q('.dialog [data-field=accessibility]');
  assert.deepEqual(
    [...accessibility.options].map((option) => option.textContent),
    ['Die Prüfung sagt, was sie findet', 'Fehler im Inhalt halten das Veröffentlichen auf'],
  );
  ui.set(accessibility, 'required');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(server.read('site-store/demo.yaml'), /quota: 5GB\naccessibility: required\n/);
});

test('Media: an iPhone photo (HEIC) arrives as a JPEG', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card');
  choose(ui, [new ui.window.File([HEIC], 'IMG_0815.HEIC', { type: 'image/heic' })]);
  await ui.waitFor(() => ui.toasts().some((x) => /1 HEIC-Foto wurde zu einem JPEG/.test(x)), 'said');
  assert.ok(server.exists('sites/blog/media/img_0815.jpg') && !server.exists('sites/blog/media/img_0815.heic'));
  assert.deepEqual([...server.readBytes('sites/blog/media/img_0815.jpg').subarray(0, 2)], [0xff, 0xd8], 'a JPEG');
  await ui.waitFor(() => card(ui, '/media/img_0815.jpg'), 'listed as a JPEG');
});
