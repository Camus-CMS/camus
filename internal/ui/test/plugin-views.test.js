'use strict';
// The views of the plugins (see plugin-views.js and plugin/views.go): a plugin made up for the test keeps spam out and
// shows what it holds back, in a view of its own and in a card on the dashboard, as data the UI draws: a heading,
// figures, a notice, a table with a button for each row, links to its other part, out and into the editor, and a form.
// A button starts its action, after its question; the view shows itself anew after it.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { startServer, openUI } = require('./harness');

// The plugin at an address: held are the comments it holds back; asked the requests of its views, done those of its
// actions.
async function fakeGuard(t) {
  const guard = { held: ['Cheap pills', 'Free money'], asked: [], done: [] };
  const manifest = {
    api: 'camus.plugin/v1alpha1',
    id: 'guard',
    version: '1.0.0',
    title: 'Spam guard',
    views: [{ name: 'spam', label: 'Spam caught', description: 'What the guard keeps out', card: true }],
    actions: [
      {
        id: 'release',
        context: 'view',
        label: 'Release',
        role: 'editor',
        confirm: 'Release the comment?',
        params: [{ name: 'key', label: 'Key', required: true }],
      },
      {
        id: 'note',
        context: 'view',
        label: 'Add a note',
        role: 'editor',
        params: [{ name: 'text', label: 'Note', type: 'textarea', required: true }],
      },
    ],
    translations: {
      de: {
        'Spam guard': 'Spamwächter',
        'Spam caught': 'Abgefangener Spam',
        'What the guard keeps out': 'Was der Wächter fernhält',
        Release: 'Freigeben',
        'Release the comment?': 'Den Kommentar freigeben?',
        'Add a note': 'Notiz anlegen',
        Note: 'Notiz',
      },
    },
  };
  function view(req) {
    if (req.card) {
      if (!guard.held.length) return { blocks: [] };
      return {
        count: guard.held.length,
        alert: true,
        blocks: [{ kind: 'list', items: guard.held.map((text) => ({ text, chip: 'spam' })) }],
      };
    }
    const part = (req.params && req.params.part) || '1';
    return {
      blocks: [
        { kind: 'chart', text: 'a kind the UI does not know' },
        { kind: 'heading', text: 'Held back' },
        { kind: 'figures', figures: [{ label: 'Held', value: String(guard.held.length), detail: 'part ' + part }] },
        { kind: 'notice', tone: 'warning', text: 'Look at them soon.' },
        {
          kind: 'table',
          columns: ['Comment', 'Page'],
          rows: guard.held.map((text) => ({
            cells: [{ text }, { text: 'Several sites', link: { page: '/news/multisite' } }],
            buttons: [{ action: 'release', params: { key: text } }],
          })),
        },
        {
          kind: 'links',
          links: [
            { text: 'Older', view: 'spam', params: { part: '2' } },
            { text: 'The guard', url: 'https://guard.example/held' },
            { text: 'A script', url: 'javascript:alert(1)' },
          ],
        },
        { kind: 'form', action: 'note', values: { text: 'Watch out' } },
      ],
    };
  }
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (d) => (body += d));
    req.on('end', () => {
      res.setHeader('Content-Type', 'application/json');
      if (req.method === 'GET' && req.url === '/v1alpha1/health') return res.end('{}');
      if (req.method === 'GET' && req.url === '/v1alpha1/manifest') return res.end(JSON.stringify(manifest));
      if (req.method === 'POST' && req.url === '/v1alpha1/views/spam') {
        const asked = JSON.parse(body);
        guard.asked.push(asked);
        return res.end(JSON.stringify(view(asked)));
      }
      const action = /^\/v1alpha1\/actions\/(release|note)$/.exec(req.url);
      if (req.method === 'POST' && action) {
        const asked = JSON.parse(body);
        guard.done.push({ action: action[1], params: asked.params });
        if (action[1] === 'release') guard.held = guard.held.filter((text) => text !== asked.params.key);
        return res.end(JSON.stringify({ message: action[1] === 'release' ? 'Released.' : 'Noted.' }));
      }
      res.statusCode = 404;
      res.end('{"error":"no such thing"}');
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  t.after(() => server.close());
  guard.url = `http://127.0.0.1:${server.address().port}`;
  return guard;
}

async function start(t) {
  const guard = await fakeGuard(t);
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-views-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const server = await startServer({
    config: `plugin_data: {dir: ${dir}}\nplugins:\n  guard: {url: "${guard.url}", rights: [views, actions]}\n`,
    files: {
      'site-store/demo.yaml':
        'hosts: [localhost, demo.localtest.me]\ndefault: true\nlanguages: [en, de]\nplugins: {guard: {}}\n',
    },
  });
  t.after(() => server.stop());
  return { server, guard };
}

test('The view of a plugin shows what it holds back, and its buttons and form start its actions', async (t) => {
  const { server, guard } = await start(t);
  const ui = await openUI(server, '#/plugins/demo');
  ui.closeAfter(t, { junk: true });
  const link = await ui.waitFor(() => ui.q('.site-plugins [data-plugin=guard] [data-view=spam]'), 'the link');
  assert.equal(ui.text(link), 'Abgefangener Spam');
  assert.match(ui.text(link.parentElement), /Was der Wächter fernhält/);
  ui.click(link);

  const view = () => ui.q('.plugin-view');
  await ui.waitFor(() => view() && ui.q('table', view()), 'the view');
  assert.equal(ui.text(ui.q('h1')), 'Abgefangener Spam');
  assert.match(ui.text(ui.q('.page-head')), /Eine Ansicht des Plugins „Spamwächter“ für/);
  assert.deepEqual(guard.asked.at(-1).language, 'de', 'the plugin hears the language of the UI');
  assert.equal(guard.asked.at(-1).card, undefined);
  assert.equal(ui.text(ui.q('h2.plugin-heading', view())), 'Held back');
  assert.match(ui.text(ui.q('.stats-tile', view())), /^2\s*Held\s*part 1$/);
  assert.equal(ui.text(ui.q('.banner.warn', view())), 'Look at them soon.');
  assert.ok(!/a kind the UI does not know/.test(ui.text(view())), 'a block of an unknown kind is left out');
  const rows = () => ui.qa('tbody tr', view());
  assert.equal(rows().length, 2);
  assert.ok(ui.q('a[href="#/edit/sites/demo/news/multisite.yaml"]', rows()[0]), 'a link to the page in the editor');
  assert.equal(ui.q('a[href="#/plugins/demo/guard/spam?part=2"]', view()).textContent, 'Older');
  const out = ui.byText('.plugin-links a', 'The guard', view());
  assert.equal(out.getAttribute('href'), 'https://guard.example/held');
  assert.equal(out.getAttribute('target'), '_blank');
  assert.ok(!ui.byText('.plugin-links a', 'A script', view()), 'no link to a script');

  // a button of a row: its question, then the action, and the view anew
  ui.click(ui.q('[data-action=release]', rows()[0]));
  const question = await ui.waitFor(() => ui.dialog(), 'the question');
  assert.match(ui.text(question), /Den Kommentar freigeben\?/);
  ui.click(ui.byText('.dialog footer button', 'Starten'));
  await ui.waitFor(() => ui.toasts().includes('Released.'), 'the answer');
  await ui.waitFor(() => rows().length === 1, 'the view anew');
  assert.deepEqual(guard.done[0], { action: 'release', params: { key: 'Cheap pills' } });
  assert.match(ui.text(ui.q('.stats-tile', view())), /^1\s*Held/);

  // the form: its fields, filled as the plugin says, and required
  const form = ui.q('form[data-form=note]', view());
  const note = ui.q('[data-plugin-field=text]', form);
  assert.equal(note.value, 'Watch out');
  ui.set(note, ' ');
  ui.click(ui.q('button[type=submit]', form));
  assert.match(ui.text(ui.q('.banner.error', form)), /„Notiz“ ist ein Pflichtfeld/);
  ui.set(note, 'Two more from the same address');
  ui.click(ui.byText('button', 'Notiz anlegen', form));
  await ui.waitFor(() => ui.toasts().includes('Noted.'), 'the note');
  assert.deepEqual(guard.done[1], { action: 'note', params: { text: 'Two more from the same address' } });

  // the other part of the list
  ui.click(ui.q('a[href="#/plugins/demo/guard/spam?part=2"]', view()));
  await ui.waitFor(() => guard.asked.at(-1).params && guard.asked.at(-1).params.part === '2', 'the second part');
  await ui.waitFor(() => /part 2/.test(ui.text(ui.q('.stats-tile'))), 'the second part shown');
});

test('The dashboard shows the card of the view while the plugin has something for it', async (t) => {
  const { server, guard } = await start(t);
  const ui = await openUI(server, '#/dashboard');
  ui.closeAfter(t);
  const card = () => ui.q('[data-card="plugin:demo:guard:spam"]');
  await ui.waitFor(() => card() && ui.q('.dash-list', card()), 'the card of the plugin');
  assert.equal(ui.text(ui.q('.dash-title', card())), 'Abgefangener Spam');
  assert.equal(ui.q('.dash-title a', card()).getAttribute('href'), '#/plugins/demo/guard/spam');
  assert.equal(ui.text(ui.q('[data-count]', card())), '2');
  assert.ok(ui.q('[data-count].alert', card()), 'the number asks for something to be done');
  assert.deepEqual(
    ui.qa('.dash-list li', card()).map((li) => ui.text(ui.q('.dash-main', li)) + ' / ' + ui.text(ui.q('.chip', li))),
    ['Cheap pills / spam', 'Free money / spam'],
  );
  assert.equal(guard.asked.at(-1).card, true);
  // with nothing held back, the card is left out
  guard.held = [];
  ui.click(ui.byText('.page-head button', 'Neu laden'));
  await ui.waitFor(() => guard.asked.filter((asked) => asked.card).length === 2, 'asked again');
  await ui.settle();
  assert.ok(!card(), 'no card');
  assert.ok(ui.q('[data-card=tasks]'), 'the other cards stay');
});
