'use strict';
// The checks of the plugins (see plugin.Check, publish/pluginchecks.go): a plugin made up for the test checks the
// articles before they go live. A guarantee without its conditions holds the release, which the dialog of the publish
// refuses with the page and where to read more; an offer gets a hint in the dialog. The card of the plugin says what
// it checks, when it works on its own, and what it keeps in Camus.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { startServer, openUI } = require('./harness');

// The plugin at an address: asked is the addresses of the pages of each check.
async function fakeLegal(t) {
  const legal = { asked: [] };
  const manifest = {
    api: 'camus.plugin/v1alpha1',
    id: 'legal',
    version: '1.0.0',
    title: 'Legal check',
    checks: [{ name: 'claims', label: 'Claims', description: 'What the articles promise', page_types: ['article'] }],
    schedules: [{ name: 'rules', cron: '0 3 * * *', time_zone: 'Europe/Berlin', description: 'Fetch the rules' }],
    store: { collections: [{ name: 'seen', description: 'The pages it checked' }] },
    translations: {
      de: {
        'Legal check': 'Rechtsprüfung',
        Claims: 'Werbeaussagen',
        'What the articles promise': 'Was die Artikel versprechen',
        'Fetch the rules': 'Die Regeln holen',
        'The pages it checked': 'Die geprüften Seiten',
      },
    },
  };
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (d) => (body += d));
    req.on('end', () => {
      res.setHeader('Content-Type', 'application/json');
      if (req.method === 'GET' && req.url === '/v1alpha1/health') return res.end('{}');
      if (req.method === 'GET' && req.url === '/v1alpha1/manifest') return res.end(JSON.stringify(manifest));
      if (req.method !== 'POST' || req.url !== '/v1alpha1/checks/claims') {
        res.statusCode = 404;
        return res.end('{"error":"no such thing"}');
      }
      const { pages } = JSON.parse(body);
      legal.asked.push(pages.map((page) => page.url));
      const findings = [];
      for (const page of pages) {
        if (/Guaranteed/.test(page.title)) {
          findings.push({
            page: page.url,
            message: 'A guarantee needs its conditions',
            link: 'https://legal.example/rules#guarantee',
            hold: true,
          });
        }
        if (/Offer/.test(page.title)) findings.push({ page: page.url, message: 'Say how long the offer lasts' });
      }
      res.end(JSON.stringify({ findings }));
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  t.after(() => server.close());
  legal.url = `http://127.0.0.1:${server.address().port}`;
  return legal;
}

async function start(t) {
  const legal = await fakeLegal(t);
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-checks-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const server = await startServer({
    config: `plugin_data: {dir: ${dir}}\nplugins:\n  legal: {url: "${legal.url}", rights: [checks, schedules, store]}\n`,
    files: {
      'site-store/demo.yaml':
        'hosts: [localhost, demo.localtest.me]\ndefault: true\nlanguages: [en, de]\nplugins: {legal: {}}\n',
    },
  });
  t.after(() => server.stop());
  const first = await server.api('POST', '/publish', { message: 'First release' });
  assert.equal(first.status, 201, first.text);
  return { server, legal };
}

const ARTICLE = 'sites/demo/news/multisite.yaml';

test('A check of a plugin holds a publish, and the dialog names the page and where to read more', async (t) => {
  const { server, legal } = await start(t);
  assert.ok(legal.asked.length > 0, 'the articles of the first release were checked');
  const ui = await openUI(server, '#/changes');
  ui.closeAfter(t);
  const article = server.read(ARTICLE);
  server.write(ARTICLE, article.replace('title: Several sites, one server', 'title: Guaranteed uptime'));
  await ui.go('#/changes');
  const publish = () => ui.q('.card[data-scope="site:demo"] footer button');
  await ui.waitFor(publish, 'the changes of the demo');
  ui.click(publish());
  const dialog = await ui.waitFor(() => ui.q('.dialog .plugin-findings') && ui.dialog(), 'refused');
  assert.match(ui.text(dialog), /Das Veröffentlichen wird abgelehnt: Eine Prüfung eines Plugins hält es auf\./);
  assert.match(ui.text(dialog), /Was die Prüfungen der Plugins gefunden haben/);
  const finding = ui.q('li[data-path="/sites/demo/news/multisite.yaml"]', dialog);
  assert.match(ui.text(finding), /Legal check · Claims: \/sites\/demo\/news\/multisite\.yaml Bearbeiten/);
  assert.match(ui.text(finding), /A guarantee needs its conditions Mehr dazu/);
  assert.ok(ui.q('a[href="#/edit/sites/demo/news/multisite.yaml"]', finding), 'a link to the editor');
  assert.equal(ui.q('a[target=_blank]', finding).getAttribute('href'), 'https://legal.example/rules#guarantee');
  assert.deepEqual(legal.asked.at(-1), ['/news/multisite'], 'only what changed');
  ui.click(ui.byText('.dialog footer button', 'Schließen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');

  // An offer is a hint: the dialog shows it, and the release may go.
  server.write(ARTICLE, article.replace('title: Several sites, one server', 'title: Offer of the week'));
  await ui.go('#/changes');
  await ui.waitFor(publish, 'the changes of the demo again');
  ui.click(publish());
  const hints = await ui.waitFor(() => ui.q('.dialog [data-info=plugin-checks]'), 'the hint');
  assert.match(ui.text(hints), /Die Prüfungen der Plugins weisen auf Folgendes hin:/);
  assert.match(ui.text(hints), /Say how long the offer lasts/);
  assert.ok(!ui.q('a[target=_blank]', hints), 'no link where the plugin gave none');
  // the link to the editor closes the dialog
  ui.click(ui.q('a[href="#/edit/sites/demo/news/multisite.yaml"]', hints));
  await ui.waitFor(() => !ui.dialog(), 'closed');
});

test('The card of a plugin says what it checks, when it works on its own and what it keeps', async (t) => {
  const { server } = await start(t);
  const ui = await openUI(server, '#/plugins/demo');
  ui.closeAfter(t);
  const card = await ui.waitFor(() => ui.q('.site-plugins [data-plugin=legal] .plugin-work'), 'the card');
  assert.match(ui.text(card), /Bevor Seiten live gehen, prüft es:\s*Werbeaussagen \(article\) – Was die Artikel/);
  assert.match(
    ui.text(card),
    /Zu diesen Zeiten arbeitet es von selbst:\s*Die Regeln holen 0 3 \* \* \* Europe\/Berlin/,
  );
  assert.match(ui.text(card), /Es legt eigene Daten in Camus ab: Die geprüften Seiten\./);

  // the administrator sees the rights it has, with what each lets it do
  ui.click(ui.q('[data-card=server-plugins] tr[data-plugin=legal] [data-act=rights]'));
  const item = (name) => ui.q('.dialog [data-right=' + name + ']');
  await ui.waitFor(() => item('store'), 'the rights');
  assert.match(ui.text(item('checks')), /Seiten prüfen, bevor sie live gehen\s*in der Konfiguration gewährt/);
  assert.match(ui.text(item('checks')), /Die Seiten der Typen article, die alle sehen dürfen, wie sie live gingen/);
  assert.match(ui.text(item('schedules')), /Zu Zeiten arbeiten/);
  assert.match(ui.text(item('store')), /Daten in Camus ablegen.*höchstens 16 MiB je Sammlung/);
});
