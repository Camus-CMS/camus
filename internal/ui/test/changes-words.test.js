'use strict';
// "Changes" in the words of the editors: a site by its title, its parts by the titles of their pages, a page by its
// title and its address, with the fields that changed named as its form names them.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const PAGE = 'sites/demo/guide/a.yaml';
const page = (title, teaser, body) => `type: page\ntitle: ${title}\nfields:\n  body: ${body}\n  teaser: ${teaser}\n`;
const FILES = {
  'sites/demo/guide/index.yaml': 'type: page\ntitle: Our guide\n',
  [PAGE]: page('First steps', 'How it begins', 'The text'),
};

test('Changes name sites, parts and pages by their titles, and the fields that changed in a page', async (t) => {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  server.write(PAGE, page('First steps, anew', 'How it begins now', 'The text, rewritten'));
  server.write('sites/demo/_navigation.yaml', server.read('sites/demo/_navigation.yaml') + '\n# changed\n');
  server.write('sites/blog/index.yaml', server.read('sites/blog/index.yaml') + '\n# changed\n');
  const ui = await openUI(server, '#/changes');
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q('.card[data-scope="site:demo"] .parts'), 'the parts of the demo site');

  assert.equal(ui.text(ui.q('.card[data-scope="site:blog"] h3')), 'Site „Camus Journal“', 'the site by its title');
  const parts = ui.qa('.card[data-scope="site:demo"] .parts li').map((li) => ui.text(li));
  assert.ok(
    parts.some((text) => /^Our guide guide /.test(text)),
    'a folder by the title of its page, where it lies beside it: ' + parts,
  );
  assert.ok(
    parts.some((text) => /^Navigation /.test(text)),
    'the navigation by what it is: ' + parts,
  );
  assert.ok(!parts.some((text) => text.includes('/sites/')), 'no path of a file: ' + parts);
  const guide = ui.q('.card[data-scope="site:demo"] .parts input[data-path="/sites/demo/guide"]');
  assert.equal(guide.getAttribute('aria-label'), 'Our guide', 'the box is named as the editor knows it');

  const row = ui
    .qa('.card[data-scope="site:demo"] li.change')
    .find((li) => ui.q('input[data-path="/' + PAGE + '"]', li));
  assert.match(ui.text(row), /First steps, anew \/guide\/a/, 'the page by its title and address');
  assert.equal(
    ui.text(ui.q('[data-info=fields]', row)),
    'Geändert: Titel, Kurzbeschreibung, Text',
    'by the names of the form, in its order',
  );
  assert.deepEqual(ui.state.errors, []);
});
