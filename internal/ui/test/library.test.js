'use strict';
// The library (docs/DAM.md, 4.2.1): a source of its own in the media view and in the pickers; its files are lib:/…,
// used on the pages of every site, and its changes are a group of their own.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);

async function open(t, hash, ready, opts) {
  const server = await startServer({});
  t.after(() => server.stop());
  const ui = await openUI(server, hash, opts && opts.url ? { url: opts.url, ready } : undefined);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}
const card = (ui, p) => ui.q(`.media-card[data-path="${p}"]`);
const LOGO = '/media/camus-zeichen.svg'; // in the library of the demo, used by the blog and the demo site

test('Media: the library is a source of its own, its files are lib:/… and used on the pages of every site', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card');
  const tabs = ui.qa('.media-sources a');
  assert.deepEqual(
    tabs.map((a) => ui.text(a)),
    ['Site „Camus Journal“', 'Bibliothek'],
    'the site by its title',
  );
  assert.equal(ui.text(ui.q('[data-view=media] h1')), 'Medien – Camus Journal');
  assert.equal(tabs[0].getAttribute('aria-current'), 'page');
  assert.ok(!card(ui, LOGO), 'the files of the library are not those of the site');

  await ui.go('#/media/library');
  await ui.waitFor(() => card(ui, LOGO), 'the library');
  assert.equal(ui.text(ui.q('[data-view=media] h1')), 'Medien – Bibliothek');
  assert.equal(ui.q('#site-select').value, 'blog', 'the library is no site: the chosen one stays');
  assert.equal(ui.text(ui.q('.use-chip', card(ui, LOGO))), 'Auf 6 Seiten');

  // The details name the pages of every site that use it.
  ui.click(ui.q('[data-act=meta]', card(ui, LOGO)));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog [data-info=uses] a'), 'details');
  assert.equal(
    ui.q('.dialog #file-meta-sf-alt').value,
    'A terracotta ball on a dark brown slope, on a light sand background',
  );
  assert.deepEqual(
    ui.qa('.dialog [data-info=uses] a').map((a) => [ui.text(a), a.getAttribute('href')]),
    [
      ['blog: /about', '#/edit/sites/blog/about.yaml'],
      ['blog: /de/about', '#/edit/sites/blog/de/about.yaml'],
      ['demo: /building-blocks', '#/edit/sites/demo/building-blocks.yaml'],
      ['demo: /de/bausteine', '#/edit/sites/demo/de/bausteine.yaml'],
      ['demo: /de/tour/bilder', '#/edit/sites/demo/de/tour/bilder.yaml'],
      ['demo: /tour/images', '#/edit/sites/demo/tour/images.yaml'],
    ],
  );
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');

  // Uploaded into the library; a file in use cannot be deleted.
  const file = ui.q('input[type=file]');
  Object.defineProperty(file, 'files', {
    value: [new ui.window.File([PNG], 'Partner.png', { type: 'image/png' })],
    configurable: true,
  });
  file.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
  await ui.waitFor(() => card(ui, '/media/partner.png'), 'uploaded');
  assert.ok(server.exists('library/media/partner.png'));
  assert.equal(ui.text(ui.q('.use-chip', card(ui, '/media/partner.png'))), 'Nicht verwendet');
  ui.click(ui.menuItem(ui.q('[data-menu=more]', card(ui, LOGO)), 'delete'));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog footer button', 'Löschen'), 'question');
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => ui.dialog() && /noch in Verwendung|verweisen/.test(ui.text(ui.dialog())), 'refused');
  assert.ok(server.exists('library' + LOGO));
});

test('The picker of the form offers the files of the library, as lib:/…', async (t) => {
  const { ui } = await open(t, '#/edit/sites/blog/posts/hello-camus.yaml', '[data-view=edit] .editor-main');
  ui.click(ui.q('[data-field=image] button'));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog .picker-sources [data-source=library]'), 'picker');
  ui.click(ui.q('.dialog .picker-sources [data-source=library]'));
  await ui.waitFor(() => ui.qa('.dialog .picker-item').some((b) => /camus-zeichen\.svg/.test(ui.text(b))), 'library');
  ui.click(ui.qa('.dialog .picker-item').find((b) => /camus-zeichen\.svg/.test(ui.text(b))));
  await ui.waitFor(() => !ui.dialog(), 'chosen');
  assert.equal(ui.q('[data-field=image] input').value, 'lib:/media/camus-zeichen.svg');
});

test('Direct editing: the image picker in the page offers the library as well', async (t) => {
  const { ui } = await open(t, '', '.camus-bar', { url: '/posts/hello-camus' });
  await ui.waitFor(() => ui.q('.camus-image'), 'the cover image can be changed');
  ui.click(ui.q('.camus-image'));
  ui.click(await ui.waitFor(() => ui.q('[data-act=pick-image]'), 'the form of the image'));
  await ui.waitFor(() => ui.q('[data-source=library]'), 'picker');
  ui.click(ui.q('[data-source=library]'));
  assert.deepEqual(
    ui.qa('.camus-pick').map((b) => b.title),
    [LOGO],
  );
  ui.click(ui.q('.camus-pick'));
  const chosen = await ui.waitFor(() => ui.q('.camus-imagefield img[src*="camus-zeichen.svg"]'), 'the image chosen');
  assert.match(chosen.getAttribute('src'), /^\/_camus\/preview\/library\/media\/camus-zeichen\.svg/);
  assert.equal(ui.text(ui.q('.camus-imagefield small')), 'camus-zeichen.svg (Bibliothek)');
});

test('Changes: the library is a group of its own', async (t) => {
  const { ui } = await open(t, '#/changes', '.summary');
  const group = await ui.waitFor(() => ui.q('[data-view=changes] .card[data-scope=library]'), 'the group');
  assert.match(ui.text(group), /Bibliothek \(von allen Sites verwendet\)/);
});
