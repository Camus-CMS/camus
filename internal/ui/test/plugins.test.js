'use strict';
// Plugins (see view-plugins.js): the Cloudflare plugin that comes with Camus, started by the server, against a service
// with the API of Cloudflare. Its actions for a site, its settings in the definition of a site, and the events it did
// not take, which an administrator sends again. And the Jobwall plugin, which follows the job offers: the editor of one
// shows its posting, with the actions of the plugin for the page.
const test = require('node:test');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { startServer, openUI, waitFor, ROOT } = require('./harness');

const programs = {}; // the plugins that come with Camus, each built once for the tests of this file
function pluginProgram(name) {
  if (!programs[name]) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), name + '-'));
    process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
    programs[name] = path.join(dir, name);
    execFileSync('go', ['build', '-o', programs[name], './cmd/' + name], { cwd: ROOT, stdio: 'inherit' });
  }
  return programs[name];
}

// The API of Cloudflare as far as the plugin uses it: purges is what it was asked to purge, by zone; refuse makes it
// refuse what comes (with 400, which the plugin takes as an error that does not go away).
async function fakeCloudflare(t) {
  const api = { purges: [], refuse: false };
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (d) => (body += d));
    req.on('end', () => {
      const zone = /^\/client\/v4\/zones\/([^/]+)\/purge_cache$/.exec(req.url);
      res.setHeader('Content-Type', 'application/json');
      if (!zone || req.headers.authorization !== 'Bearer cf-token' || api.refuse) {
        res.statusCode = api.refuse ? 400 : 403;
        res.end(JSON.stringify({ success: false, errors: [{ code: 1, message: 'refused by the test' }] }));
        return;
      }
      api.purges.push({ zone: zone[1], ...JSON.parse(body) });
      res.end(JSON.stringify({ success: true, errors: [], result: { id: 'x' } }));
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  t.after(() => server.close());
  api.url = `http://127.0.0.1:${server.address().port}/client/v4`;
  return api;
}

// start starts the server with the Cloudflare plugin, which the configuration grants rights ("": none, which an
// administrator grants then).
async function start(t, { rights = '[release, actions]', ...opts } = {}) {
  const cloudflare = await fakeCloudflare(t);
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-plugins-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const server = await startPlugins(t, dir, {
    config:
      `live: {poll_interval: 100ms}\nplugin_data: {dir: ${dir}}\nplugins:\n  cloudflare:\n` +
      `    exec: ${pluginProgram('camus-cloudflare')}\n` +
      `    env: {CLOUDFLARE_API_URL: "${cloudflare.url}"}\n` +
      `    pass_env: [CLOUDFLARE_API_TOKEN]\n` +
      // in its sandbox the program reaches the service beside the server only where the configuration names it
      `    sandbox: {network: ["${new URL(cloudflare.url).host}"]}\n` +
      (rights ? `    rights: ${rights}\n` : ''),
    // a secret never stands in the configuration: the plugin gets it from the environment of the server
    env: { CLOUDFLARE_API_TOKEN: 'cf-token' },
    files: {
      'site-store/blog.yaml':
        'hosts: [blog.localtest.me, 127.0.0.1]\nlanguages: [en, de]\nplugins: {cloudflare: {zone_id: z-blog}}\n',
    },
    ...opts,
  });
  return { server, cloudflare };
}

// startPlugins starts the server with the plugins of its configuration, their data in dir, and waits until they are
// ready to hear what goes live.
async function startPlugins(t, dir, opts) {
  const server = await startServer(opts);
  t.after(() => server.stop());
  // the server starts the program; it answers with its manifest soon after
  await waitFor(
    async () => {
      const list = await server.api('GET', '/plugins');
      return list.json && list.json.plugins.every((p) => p.ready);
    },
    { what: 'the plugin' },
  );
  // it heard that nothing is live yet: what goes live next goes to it
  const { plugins } = (await server.api('GET', '/plugins')).json;
  await waitFor(() => plugins.every((p) => fs.existsSync(path.join(dir, p.name, 'cursor.json'))), {
    what: 'the cursors',
  });
  return server;
}

async function open(t, server, hash) {
  const ui = await openUI(server, hash);
  ui.closeAfter(t, { junk: true });
  return ui;
}

test('A publisher empties the cache of a site, the whole site or some of its pages', async (t) => {
  const { server, cloudflare } = await start(t);
  const ui = await open(t, server, '#/plugins/blog');
  const card = () => ui.q('.site-plugins [data-plugin=cloudflare]');
  await ui.waitFor(card, 'the plugin of the site');
  assert.ok(ui.q('[data-nav=plugins][aria-current=page]'), 'the entry of the rail');
  assert.match(ui.text(card()), /Leert den Cache von Cloudflare/, 'the description, in German');

  ui.click(ui.q('[data-action=purge-site]'));
  await ui.waitFor(() => ui.dialog(), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Starten'));
  await ui.waitFor(() => ui.toasts().some((x) => /Cloudflare holt die Site neu/.test(x)), 'the answer');
  assert.deepEqual(cloudflare.purges, [{ zone: 'z-blog', hosts: ['blog.localtest.me', '127.0.0.1'] }]);

  ui.click(ui.q('[data-action=purge-paths]'));
  await ui.waitFor(() => ui.q('.dialog [data-plugin-field=paths]'), 'the dialog with the paths');
  ui.click(ui.byText('.dialog footer button', 'Starten'));
  await ui.waitFor(() => !ui.q('.dialog .banner.error').hidden, 'the paths are required');
  ui.set(ui.q('.dialog [data-plugin-field=paths]'), 'news');
  ui.click(ui.byText('.dialog footer button', 'Starten'));
  await ui.waitFor(
    () => /Das Plugin hat es nicht getan/.test(ui.text(ui.q('.dialog .banner.error'))),
    'what the plugin refused',
  );
  ui.set(ui.q('.dialog [data-plugin-field=paths]'), '/news\n/about');
  ui.click(ui.byText('.dialog footer button', 'Starten'));
  await ui.waitFor(() => ui.toasts().some((x) => /Cloudflare holt die Seiten neu/.test(x)), 'the answer');
  assert.ok(!ui.dialog(), 'the dialog closed');
  assert.deepEqual(cloudflare.purges[1].prefixes.sort(), [
    '127.0.0.1/about',
    '127.0.0.1/news',
    'blog.localtest.me/about',
    'blog.localtest.me/news',
  ]);

  // the administrators see how it runs
  const row = ui.q('[data-card=server-plugins] tr[data-plugin=cloudflare]');
  assert.match(ui.text(row), /vom Server gestartet/);
  assert.match(ui.text(row), /antwortet/);
  assert.match(ui.text(row), /blog/);
  // and how its sandbox holds it, as far as the system lets it (see internal/sandbox); off Linux it holds nothing
  const { sandbox } = (await server.api('GET', '/plugins')).json.plugins.find((p) => p.name === 'cloudflare');
  const held = ui.text(row.querySelector('[data-info=sandbox]'));
  if (process.platform !== 'linux') assert.match(held, /keine Sandbox.*Nur Linux hat die Sandbox\./);
  else if (!sandbox.holds.length) assert.match(held, /keine Sandbox/);
  else if (sandbox.lacks.length) assert.match(held, /Sandbox zum Teil.*Hier nicht gehalten: /);
  else assert.match(held, /in einer Sandbox/);
  // in a sandbox, with the hosts of the configuration that it reaches besides those granted
  if (sandbox.holds.length) {
    assert.match(held, new RegExp('Erreicht außerdem, wie die Konfiguration sagt: ' + new URL(cloudflare.url).host));
  }

  // a site that uses no plugin
  ui.window.location.hash = '#/plugins/demo';
  await ui.waitFor(() => /Die Site nutzt kein Plugin/.test(ui.text(ui.q('#main'))), 'no plugin for demo');
});

test('An editor who does not publish starts only the actions for editors', async (t) => {
  const { server } = await start(t, { roles: ['editor'] });
  const ui = await open(t, server, '#/plugins/blog');
  await ui.waitFor(() => ui.q('.site-plugins [data-plugin=cloudflare]'), 'the plugin of the site');
  assert.ok(ui.q('[data-action=purge-paths]'), 'emptying the cache of pages');
  assert.ok(!ui.q('[data-action=purge-site]'), 'not that of the whole site');
  assert.ok(!ui.q('[data-card=server-plugins]'), 'nothing of how it runs');
});

test('An administrator grants a plugin the rights it asks for, and withdraws them, one at a time', async (t) => {
  const { server, cloudflare } = await start(t, { rights: '' });
  const ui = await open(t, server, '#/plugins/blog');
  const card = () => ui.q('.site-plugins [data-plugin=cloudflare]');
  await ui.waitFor(card, 'the plugin of the site');
  assert.ok(!ui.q('[data-action=purge-site]'), 'no action before the right is granted');
  const button = () => ui.q('[data-card=server-plugins] tr[data-plugin=cloudflare] [data-act=rights]');
  assert.equal(ui.text(button()), '3 nicht gewährt');
  assert.ok(button().classList.contains('danger'));

  ui.click(button());
  const item = (name) => ui.q('.dialog [data-right=' + name + ']');
  await ui.waitFor(() => item('actions'), 'the rights');
  assert.match(ui.text(item('release')), /Hören, was live ging\s*nicht gewährt/);
  assert.match(ui.text(item('actions')), /Knöpfe in der Redaktionsoberfläche für Redakteure, Veröffentlichende/);
  // the host of its API, which it asks for as Cloudflare's own
  assert.match(
    ui.text(item('network')),
    new RegExp(
      'Hosts im Internet erreichen\\s*nicht gewährt.*Es erreicht ' + new URL(cloudflare.url).host + ' im Internet',
    ),
  );
  ui.click(ui.q('.dialog [data-act=grant-all]'));
  await ui.waitFor(() => ui.toasts().some((x) => /Jedes Recht, das es verlangt, ist gewährt/.test(x)), 'granted');
  assert.match(ui.text(item('actions')), /Aktionen anbieten\s*gewährt/);
  assert.match(ui.text(item('actions')), /Gewährt von .* Version 1\./);
  assert.ok(!ui.q('.dialog [data-act=grant-all]'), 'nothing more to grant');

  ui.click(ui.byText('.dialog [data-right=actions] button', 'Entziehen'));
  await ui.waitFor(() => /nicht gewährt/.test(ui.text(item('actions'))), 'withdrawn');
  ui.click(ui.byText('.dialog footer button', 'Schließen'));
  await ui.waitFor(() => ui.text(button()) === '1 nicht gewährt', 'the row drawn anew');
  assert.ok(!ui.q('[data-action=purge-site]'), 'the actions are gone again');
  const { plugins } = (await server.api('GET', '/plugins')).json;
  assert.deepEqual(
    plugins[0].rights.map((right) => [right.name, right.covered, right.granted && right.granted.by]),
    [
      ['release', true, 'tester'],
      ['actions', false, undefined],
      ['network', true, 'tester'],
    ],
  );

  // granted one at a time, the action is there for the publisher
  ui.click(button());
  await ui.waitFor(() => item('actions'), 'the rights');
  ui.click(ui.byText('.dialog [data-right=actions] button', 'Gewähren'));
  await ui.waitFor(() => /gewährt\s*Knöpfe/.test(ui.text(item('actions'))), 'granted again');
  ui.click(ui.byText('.dialog footer button', 'Schließen'));
  await ui.waitFor(() => ui.q('[data-action=purge-site]'), 'the action');
  ui.click(ui.q('[data-action=purge-site]'));
  await ui.waitFor(() => ui.dialog(), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Starten'));
  await ui.waitFor(() => cloudflare.purges.length === 1, 'the cache emptied');
});

test('A plugin of the live servers says what it gives the pages, and that nobody approves it', async (t) => {
  const server = await startServer({
    config:
      'plugins:\n  weather:\n' +
      `    exec: ${pluginProgram('camus-weather')}\n` +
      '    env: {WEATHER_API_URL: "http://127.0.0.1:9/v1"}\n' + // asked for nothing here: no template calls it
      '    live: true\n' +
      '    rights: [functions, routes]\n',
    files: {
      'site-store/blog.yaml':
        'hosts: [blog.localtest.me, 127.0.0.1]\nlanguages: [en, de]\n' +
        'plugins: {weather: {latitude: "51.96", longitude: "7.63"}}\n',
    },
  });
  t.after(() => server.stop());
  await waitFor(
    async () => {
      const list = await server.api('GET', '/plugins');
      return list.json && list.json.plugins.every((p) => p.ready);
    },
    { what: 'the plugin' },
  );
  const ui = await open(t, server, '#/plugins/blog');
  const card = () => ui.q('.site-plugins [data-plugin=weather]');
  await ui.waitFor(card, 'the plugin of the site');
  const live = card().querySelector('.plugin-live');
  assert.equal(live.dataset.live, 'yes');
  assert.match(ui.text(live), /Die Templates können zeigen, was es antwortet: now, day\./);
  assert.match(ui.text(live), /Es antwortet Besuchern unter \/-\/plugins\/weather\/now, \/-\/plugins\/weather\/day\./);
  assert.match(ui.text(live), /Es läuft auch auf den Live-Servern\./);
  assert.match(ui.text(live), /nicht Teil des Release, niemand gibt es frei, und der Audit-Server zeigt es nicht/);
  assert.match(ui.text(ui.q('[data-card=server-plugins] tr[data-plugin=weather]')), /auch auf den Live-Servern/);
});

test('An administrator sets which sites use the plugin, with their settings', async (t) => {
  const { server } = await start(t);
  const ui = await open(t, server, '#/sites');
  await ui.waitFor(() => ui.q('tr[data-site=blog]'), 'the sites');
  const edit = async (name) => {
    ui.click(ui.q('[data-menu="site-' + name + '"]'));
    ui.click(ui.q('tr[data-site="' + name + '"] [data-action=edit]'));
    await ui.waitFor(() => ui.q('.dialog [data-uses-plugin=cloudflare]'), 'the plugins in the dialog');
  };
  const setting = (name) => ui.q('.dialog .site-plugins [data-plugin-field=' + name + ']');

  await edit('blog');
  assert.equal(ui.q('.dialog [data-uses-plugin=cloudflare]').checked, true);
  assert.equal(setting('zone_id').value, 'z-blog');
  ui.set(setting('zone_id'), '');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => /braucht „Zonen-ID/.test(ui.text(ui.q('.dialog .banner.error'))), 'the zone is required');
  ui.set(setting('zone_id'), 'z-other');
  ui.check(setting('whole_zone'), true);
  // a select shows its options translated
  assert.deepEqual(
    [...setting('purge_by').options].map((option) => option.textContent),
    ['—', 'Pfaden', 'Tags'],
  );
  ui.set(setting('purge_by'), 'tags');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(
    server.read('site-store/blog.yaml'),
    /plugins:\n\s+cloudflare:\n\s+purge_by: tags\n\s+whole_zone: "true"\n\s+zone_id: z-other/,
  );

  await edit('blog');
  ui.check(ui.q('.dialog [data-uses-plugin=cloudflare]'), false);
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.doesNotMatch(server.read('site-store/blog.yaml'), /plugins/, 'the site uses it no more');
});

test('An event the plugin did not take waits until an administrator sends it again', async (t) => {
  const { server, cloudflare } = await start(t);
  cloudflare.refuse = true;
  assert.equal((await server.api('POST', '/publish', {})).status, 201);
  const failed = async () => {
    const list = await server.api('GET', '/plugins');
    return list.json.plugins[0].failed === 1;
  };
  await waitFor(failed, { what: 'the refused event' });

  const ui = await open(t, server, '#/plugins/blog');
  await ui.waitFor(() => ui.q('[data-card=server-plugins] [data-act=events]'), 'the plugins of the server');
  assert.match(ui.text(ui.q('[data-act=events]')), /0 warten, 1 nicht angenommen/);
  ui.click(ui.q('[data-act=events]'));
  await ui.waitFor(() => ui.q('.dialog .plugin-event'), 'the events');
  assert.match(ui.text(ui.q('.dialog .plugin-event')), /camus\.release\.live/);
  assert.match(ui.text(ui.q('.dialog .plugin-event')), /refused by the test/);

  cloudflare.refuse = false;
  ui.click(ui.byText('.dialog .plugin-event button', 'Erneut senden'));
  await ui.waitFor(() => ui.toasts().some((x) => /Das Ereignis wartet wieder/.test(x)), 'sent again');
  await waitFor(() => cloudflare.purges.length === 1, { what: 'the purge' });
  // the first release changes everything of the site (its definition is new)
  assert.deepEqual(cloudflare.purges[0], { zone: 'z-blog', hosts: ['blog.localtest.me', '127.0.0.1'] });
});

// The API of Jobwall, the job board made up for the plugin, as far as the plugin uses it: postings are those on the
// boards, by their IDs.
async function fakeJobwall(t) {
  const api = { postings: {}, keys: {}, next: 0 };
  const posting = (req, res, body) => {
    const at = /^\/v1\/boards\/([^/]+)\/postings(?:\/([^/]+))?$/.exec(req.url);
    if (!at || req.headers.authorization !== 'Bearer jw-key') return [403];
    const [, board, id] = at;
    if (req.method === 'POST' && !id) {
      const key = req.headers['idempotency-key'];
      if (!api.keys[key]) {
        api.postings['p' + ++api.next] = { board, ...JSON.parse(body) };
        if (key) api.keys[key] = 'p' + api.next;
      }
      return [201, api.keys[key] || 'p' + api.next];
    }
    if (!id || !api.postings[id]) return [404];
    if (req.method === 'DELETE') {
      delete api.postings[id];
      return [204];
    }
    api.postings[id] = { board, ...JSON.parse(body) };
    return [200, id];
  };
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (d) => (body += d));
    req.on('end', () => {
      const [status, id] = posting(req, res, body);
      res.statusCode = status;
      res.setHeader('Content-Type', 'application/json');
      res.end(id ? JSON.stringify({ id, url: 'https://jobwall.example/postings/' + id }) : '');
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  t.after(() => server.close());
  api.url = `http://127.0.0.1:${server.address().port}/v1`;
  return api;
}

test('The job offers go to Jobwall, and the editor of one shows its posting', async (t) => {
  const jobwall = await fakeJobwall(t);
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-plugins-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const server = await startPlugins(t, dir, {
    config:
      `live: {poll_interval: 100ms}\nplugin_data: {dir: ${dir}}\nplugins:\n  jobwall:\n` +
      `    exec: ${pluginProgram('camus-jobwall')}\n` +
      `    env: {JOBWALL_API_URL: "${jobwall.url}"}\n` +
      `    pass_env: [JOBWALL_API_KEY]\n` +
      `    sandbox: {network: ["${new URL(jobwall.url).host}"]}\n` +
      `    rights: [pages, actions]\n`,
    env: { JOBWALL_API_KEY: 'jw-key' },
    files: {
      'site-store/demo.yaml':
        'hosts: [localhost, demo.localtest.me]\ndefault: true\nlanguages: [en, de]\n' +
        'plugins: {jobwall: {board: lindenhain}}\n',
    },
  });
  assert.equal((await server.api('POST', '/publish', {})).status, 201);
  // the three job offers of the demo, in English and in German
  await waitFor(() => Object.keys(jobwall.postings).length === 6, { what: 'the postings' });
  const postings = Object.entries(jobwall.postings);
  const [treasurer] = postings.find(([, job]) => job.reference === 'demo:/jobs/treasurer');
  const [, kassenwart] = postings.find(([, job]) => job.reference === 'demo:/de/jobs/kassenwart');
  assert.equal(kassenwart.board, 'lindenhain');
  assert.equal(kassenwart.location, 'Vereinsheim');
  assert.equal(kassenwart.language, 'de');
  // what the German version shares with the English one
  assert.equal(kassenwart.employment, 'volunteer');
  assert.equal(kassenwart.apply, 'mailto:board@example.org');

  const ui = await open(t, server, '#/edit/sites/demo/jobs/treasurer.yaml');
  const strip = () => ui.q('.plugin-note[data-plugin=jobwall]');
  await ui.waitFor(strip, 'the posting in the editor');
  assert.match(ui.text(strip()), /Jobwall: Ausgeschrieben/);
  assert.equal(ui.q('a', strip()).getAttribute('href'), 'https://jobwall.example/postings/' + treasurer);

  ui.click(ui.q('[data-action=take-down]', strip()));
  await ui.waitFor(() => ui.dialog(), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Starten'));
  await ui.waitFor(() => ui.toasts().some((x) => /nicht mehr auf Jobwall/.test(x)), 'taken down');
  await ui.waitFor(() => /Jobwall: Zurückgezogen/.test(ui.text(strip())), 'the note on the page');
  assert.equal(jobwall.postings[treasurer], undefined);

  ui.click(ui.q('[data-action=post]', strip()));
  await ui.waitFor(() => ui.toasts().some((x) => /ist auf Jobwall/.test(x)), 'posted again');
  await ui.waitFor(() => /Jobwall: Ausgeschrieben/.test(ui.text(strip())), 'the posting on the page');
  assert.equal(Object.keys(jobwall.postings).length, 6);

  // under Plugins, the plugin says where its actions are
  await ui.go('#/plugins/demo');
  await ui.waitFor(() => ui.q('.site-plugins [data-plugin=jobwall]'), 'the plugin of the site');
  assert.match(ui.text(ui.q('.site-plugins [data-plugin=jobwall]')), /im Editor der Seiten/);

  // a page of another type shows nothing of the plugin
  await ui.go('#/edit/sites/demo/jobs/index.yaml');
  await ui.settle();
  assert.ok(ui.q('.plugin-strip').hidden, 'no plugin for the page');
});
