'use strict';
// Preview links in the interface: the "More" menu of a page or a folder makes one in a dialog, which shows the new
// address and the links that show the page, to copy again or to withdraw; the dashboard lists the user's own. Whoever
// has the address sees the page as it is saved, without signing in.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const FILES = {
  'sites/demo/vorschau/index.yaml': 'type: page\ntitle: Vorschau\n',
  'sites/demo/vorschau/neu.yaml': 'type: page\ntitle: Neue Seite\n',
};

const row = (ui, name) => ui.q('tr[data-name="' + name + '"]');
const card = (ui) => ui.q('.dash-card[data-card=preview-links]');

test('A preview link is made in the menu of a page, opened without signing in, and withdrawn', async (t) => {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/content/demo/vorschau');
  ui.closeAfter(t);
  await ui.waitFor(() => row(ui, 'neu.yaml'), 'the folder');

  // a page: the menu of its row
  ui.click(ui.q('[data-menu=more]', row(ui, 'neu.yaml')));
  ui.click(ui.q('[data-action=preview-link]', row(ui, 'neu.yaml')));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  assert.equal(ui.text(ui.q('.dialog h2')), 'Vorschau-Link');
  assert.match(ui.text(ui.q('.dialog .dialog-body')), /die Seite „Neue Seite“ im jetzt gespeicherten Stand/);
  assert.equal(ui.q('.dialog [data-field=days]').value, '7', 'a week, unless the server allows less');
  ui.set(ui.q('.dialog [data-field=days]'), '3');
  ui.set(ui.q('.dialog [data-field=note]'), 'für Bob');
  ui.click(ui.byText('.dialog footer button', 'Link erstellen'));
  await ui.waitFor(() => ui.q('.dialog [data-field=address]'), 'the new link');
  const address = ui.q('.dialog [data-field=address]').value;
  assert.match(address, /^http:\/\/[^/]+\/_camus\/preview-link\/[A-Za-z0-9_-]{43}\/vorschau\/neu$/);
  await ui.waitFor(() => ui.qa('.dialog [data-link]').length === 1, 'the link among those that show the page');
  assert.match(ui.text(ui.q('.dialog [data-link]')), /für Bob · noch nicht geöffnet/);
  const made = await server.api('GET', '/preview-links');
  assert.equal(made.json.length, 1);
  assert.equal(made.json[0].note, 'für Bob');
  const days = (Date.parse(made.json[0].expires) - Date.now()) / 86400e3;
  assert.ok(days > 2.9 && days <= 3, 'three days: ' + days);

  // whoever has the address sees the page, without signing in, with the band of the preview
  const page = await fetch(address, { headers: { Accept: 'text/html', 'Accept-Language': 'de' } });
  assert.equal(page.status, 200);
  const html = await page.text();
  assert.match(html, /Neue Seite/);
  assert.match(html, /Vorschau, nicht veröffentlicht/);
  assert.equal(page.headers.get('referrer-policy'), 'no-referrer');
  ui.click(ui.byText('.dialog footer button', 'Schließen'));

  // a folder: the menu of its row, one level up
  await ui.go('#/content/demo');
  await ui.waitFor(() => row(ui, 'vorschau'), 'the site');
  ui.click(ui.q('[data-menu=more]', row(ui, 'vorschau')));
  ui.click(ui.q('[data-action=preview-link]', row(ui, 'vorschau')));
  await ui.waitFor(() => ui.dialog(), 'the dialog of the folder');
  assert.match(ui.text(ui.q('.dialog .dialog-body')), /den Ordner vorschau mit allem darin/);
  await ui.settle();
  assert.equal(ui.qa('.dialog [data-link]').length, 0, 'the link of a page does not show its folder');
  ui.click(ui.byText('.dialog footer button', 'Link erstellen'));
  await ui.waitFor(() => ui.q('.dialog [data-field=address]'), 'the link of the folder');
  const folder = ui.q('.dialog [data-field=address]').value;
  assert.match(folder, /\/_camus\/preview-link\/[A-Za-z0-9_-]{43}\/vorschau\/$/);
  await ui.waitFor(() => ui.qa('.dialog [data-link]').length === 1, 'the link among those that show the folder');
  ui.click(ui.byText('.dialog footer button', 'Schließen'));
  const inside = await fetch(folder + 'neu', { headers: { Accept: 'text/html' } });
  assert.equal(inside.status, 200, 'a page in the folder');
  assert.match(await inside.text(), /Neue Seite/);

  // the dashboard lists both, the one that ends first on top; withdrawn there, a link opens nothing any longer, and
  // the card goes with the last one
  await ui.go('#/dashboard');
  await ui.waitFor(() => card(ui) && ui.qa('[data-link]', card(ui)).length === 2, 'the card of the preview links');
  assert.equal(ui.text(ui.q('.dash-title', card(ui))), 'Meine Vorschau-Links');
  assert.match(ui.text(ui.q('[data-link]', card(ui))), /demo \/vorschau\/neu.*für Bob/);
  for (const left of [1, 0]) {
    ui.click(ui.q('[data-act=withdraw-link]', card(ui)));
    await ui.waitFor(() => ui.byText('.dialog footer button', 'Zurückziehen'), 'the question');
    ui.click(ui.byText('.dialog footer button', 'Zurückziehen'));
    await ui.waitFor(
      () => (left ? card(ui) && ui.qa('[data-link]', card(ui)).length === left : !card(ui)),
      'withdrawn',
    );
  }
  assert.equal((await fetch(address)).status, 404);
  assert.equal((await fetch(folder + 'neu')).status, 404);
  assert.equal((await server.api('GET', '/preview-links')).json.length, 0);
});
