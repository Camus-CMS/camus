'use strict';
// The visitor statistics of the editorial UI (view-statistics.js, analytics_api.go, analytics_csv.go): what the live
// servers counted, read from the directory they share with the editorial server; the lists as CSV; the goals a
// publisher sets; the editor tells how often a page was viewed.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { startServer, openUI } = require('./harness');

const FILES = {
  'sites/demo/guide/zauberflöte.yaml': 'type: page\ntitle: Die Zauberflöte\n',
  'sites/blog/zauber.yaml': 'type: page\ntitle: Zauber im Blog\n',
};

async function open(t, hash, ready, options = {}) {
  const server = await startServer({ files: FILES, ...options });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}

// today as the server names its days: in the time zone of the site, which for the sites of the tests is UTC (not the
// clock of this computer, whose day begins an hour or two earlier in Europe)
const today = () => new Date().toISOString().slice(0, 10);

// A sketch of visitors (see analytics.Sketch) that saw n of them: n registers that are not empty, the same for every
// sketch of n (the same visitors).
function sketch(n) {
  const registers = Buffer.alloc(4096);
  for (let i = 0; i < n; i++) registers[i * 997] = 1;
  return registers.toString('base64');
}

test('The statistics show what the live servers counted, and the editor how often a page was viewed', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-analytics-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  fs.mkdirSync(path.join(dir, today()));
  fs.writeFileSync(
    path.join(dir, today(), 'live-1.json'),
    JSON.stringify({
      demo: {
        views: 5,
        visits: 3,
        visitors: sketch(3),
        onward: sketch(1), // one of the three went on from a page to another
        pages: {
          // both who came to the site here stayed (no onward_visitors): a bounce rate of 100 %
          '/guide/zauberflöte': { views: 3, entries: 2, visitors: sketch(2), entry_visitors: sketch(2) },
          // who came here went on, and two views told how long the page was looked at: 30 and 60 seconds
          '/': {
            views: 2,
            entries: 1,
            onward: 2,
            visitors: sketch(2),
            entry_visitors: sketch(1),
            onward_visitors: sketch(2),
            stayed: 90,
            stays: 2,
          },
        },
        events: {
          'download:/files/programm.pdf': { count: 2, visitors: sketch(1) },
          'subscribe:/news': { count: 1, visitors: sketch(1) },
        },
        not_found: { '/alt': 2 },
        sources: { 'duckduckgo.com': 2 },
        devices: { desktop: 4, mobile: 1 },
      },
    }),
  );
  const { server, ui } = await open(t, '#/statistics', '[data-list=pages]', { config: `analytics: {dir: ${dir}}` });
  assert.ok(ui.q('[data-nav=statistics][aria-current=page]'), 'the rail shows the statistics');
  assert.equal(ui.text(ui.q('[data-info=views] strong')), '5');
  assert.equal(ui.text(ui.q('[data-info=visits] strong')), '3');
  assert.equal(ui.text(ui.q('[data-info=visitors] strong')), '3');
  assert.equal(ui.text(ui.q('[data-info=bounce-rate] strong')), '67 %');
  assert.equal(ui.text(ui.q('[data-info=time] strong')), '45 s', 'the time on a page, on average');
  assert.equal(ui.qa('[data-info=chart] .stats-day').length, 30, 'a bar for each day');
  assert.match(ui.qa('[data-info=chart] .stats-day').at(-1).title, /5 Aufrufe, 3 Besuche, 3 Besucher$/);
  const rows = (list) =>
    ui.qa(`[data-list=${list}] tbody tr`).map((row) => [...row.cells].map((cell) => ui.text(cell)).join('|'));
  assert.deepEqual(rows('pages'), ['/guide/zauberflöte|demo|3|2|', '/|demo|2|2|45 s'], 'no view told the first');
  assert.equal(ui.q('[data-list=pages] tbody tr:nth-child(2) td:last-child span').title, 'Im Schnitt, aus 2 Aufrufen');
  assert.deepEqual(rows('entries'), ['/guide/zauberflöte|demo|2|67 %|100 %', '/|demo|1|33 %|0 %']);
  assert.deepEqual(rows('exits'), ['/guide/zauberflöte|demo|3|100 %'], 'from the home page everybody went on');
  assert.deepEqual(rows('downloads'), ['/files/programm.pdf|demo|2|1']);
  assert.deepEqual(rows('forms'), ['Abo|demo|/news|1|1']);
  assert.ok(!ui.q('[data-list=goals]') && !ui.q('[data-act=goals]'), 'every site: no goals to set');
  assert.deepEqual(rows('sources'), ['duckduckgo.com|2']);
  assert.deepEqual(rows('devices'), ['Desktop|4|80 %', 'Smartphone|1|20 %']);
  assert.deepEqual(
    rows('not-found').map((row) => row.split('|').slice(0, 3).join('|')),
    ['/alt|demo|2'],
  );
  assert.ok(!ui.q('[data-list=campaigns]'), 'no campaign: no list of them');
  ui.assertNoJunk();

  // each list whole as CSV, for a spreadsheet
  const csv = ui.q('[data-csv=pages]');
  assert.match(csv.href, /\/_camus\/api\/analytics\?days=30&format=csv&list=pages$/);
  const download = await ui.window.fetch(csv.href);
  assert.equal(download.status, 200);
  assert.match(
    download.headers.get('Content-Disposition'),
    /filename="statistics-pages-\d{4}-\d\d-\d\d-\d{4}-\d\d-\d\d\.csv"/,
  );
  assert.equal(
    (await download.text()).replace(/^\ufeff/, ''),
    'site,path,views,visitors,entries,exits,entry_visitors,bounced,seconds,stays,measured\n' +
      'demo,/guide/zauberflöte,3,2,2,3,2,2,0,0,false\n' +
      'demo,/,2,2,1,0,1,0,45,2,false\n',
  );
  assert.deepEqual(
    ui.qa('[data-csv]').map((link) => link.dataset.csv),
    ['days', 'pages', 'entries', 'exits', 'events', 'sources', 'devices', 'not_found'],
  );

  // one site: its pages without the column of the site
  ui.set(ui.q('[data-act=site]'), 'blog');
  await ui.waitFor(() => ui.q('.empty'), 'the blog had no visitors');
  ui.set(ui.q('[data-act=site]'), 'demo');
  await ui.waitFor(() => ui.qa('[data-list=pages] thead th').length === 4, 'the pages of the demo');
  assert.deepEqual(rows('pages'), ['/guide/zauberflöte|3|2|', '/|2|2|45 s']);
  assert.match(ui.q('[data-csv=pages]').href, /\?days=30&site=demo&format=csv&list=pages$/);

  // the goals of the demo: who publishes it sets them, and they count the days before
  assert.ok(ui.q('[data-info=no-goals]'), 'no goals yet');
  ui.click(ui.q('[data-act=goals]'));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog [data-goal]'), 'the dialog of the goals');
  const goal = (i) => ui.qa('.dialog [data-goal]')[i];
  ui.set(ui.q('[data-field=name]', goal(0)), 'Opern');
  ui.set(ui.q('[data-field=path]', goal(0)), 'guide/*');
  ui.click(ui.q('.dialog [data-act=add-goal]'));
  ui.set(ui.q('[data-field=name]', goal(1)), 'Programm');
  ui.set(ui.q('[data-field=kind]', goal(1)), 'download');
  ui.click(ui.q('.dialog [data-act=add-goal]'));
  ui.set(ui.q('[data-field=name]', goal(2)), 'Newsletter');
  ui.set(ui.q('[data-field=kind]', goal(2)), 'subscribe');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => ui.q('.dialog .banner.error:not([hidden])'), 'a path that is none');
  assert.match(ui.text(ui.q('.dialog .banner.error')), /„guide\/\*“ beim Ziel „Opern“ ist kein Pfad der Site/);
  ui.set(ui.q('[data-field=path]', goal(0)), '/guide/*');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog() && ui.q('[data-list=goals]'), 'the goals');
  assert.deepEqual(rows('goals'), [
    'Opern|/guide/*|2|67 %|3',
    'Programm|Öffnen einer Datei|1|33 %|2',
    'Newsletter|Abonnieren|1|33 %|1',
  ]);
  assert.match(server.read('site-store/demo.yaml'), /goals:\n- name: Opern\n {2}page: \/guide\/\*\n/);

  // a page viewed often opens in the editor, which says how often it was viewed and leads to its views day by day
  ui.click(ui.qa('[data-list=pages] a').find((a) => ui.text(a) === '/guide/zauberflöte'));
  const views = await ui.waitFor(() => ui.q('[data-info=page-views]:not([hidden])'), 'the views of the page');
  assert.equal(ui.text(views), 'In den letzten 30 Tagen 3-mal aufgerufen');
  ui.click(views);
  await ui.waitFor(() => ui.q('[data-info=page-total] strong'), 'the views of the page day by day');
  assert.equal(ui.text(ui.q('[data-info=page-total] strong')), '3');
  assert.equal(ui.text(ui.q('[data-info=page-bounce-rate] strong')), '100 %');
  assert.equal(ui.text(ui.q('[data-info=page-time] strong')), '–', 'no view told it');
  assert.match(ui.q('[data-csv=days]').href, /&path=.*&format=csv&list=days$/, 'the days of the page');
  assert.equal(ui.qa('[data-info=chart] .stats-day').length, 30);
  assert.ok(ui.q('[data-act=all-pages]'), 'the way back to every page');
});

test('The script of a site measures the time in the browser and tells the links followed; who publishes the site sets how it asks', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-analytics-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  fs.mkdirSync(path.join(dir, today()));
  fs.writeFileSync(
    path.join(dir, today(), 'live-1.json'),
    JSON.stringify({
      demo: {
        views: 2,
        visits: 1,
        visitors: sketch(1),
        pages: {
          // estimated from one view, measured in two: the time measured counts
          '/': {
            views: 2,
            entries: 1,
            visitors: sketch(1),
            entry_visitors: sketch(1),
            stayed: 10,
            stays: 1,
            shown: 200,
            shows: 2,
          },
        },
        events: { 'outbound:example.org/tickets': { count: 3, visitors: sketch(1) } },
      },
    }),
  );
  const { server, ui } = await open(t, '#/statistics?site=demo', '[data-list=pages]', {
    config: `analytics: {dir: ${dir}}`,
  });
  const rows = (list) =>
    ui.qa(`[data-list=${list}] tbody tr`).map((row) => [...row.cells].map((cell) => ui.text(cell)).join('|'));
  assert.equal(ui.text(ui.q('[data-info=time] strong')), '1:40 min', 'measured, not estimated');
  assert.match(ui.text(ui.q('.stats-tiles + p')), /wie das Skript der Site es gemessen hat\.$/);
  assert.deepEqual(rows('pages'), ['/|2|1|1:40 min']);
  assert.equal(
    ui.q('[data-list=pages] td:last-child span').title,
    'Im Schnitt, aus 2 Aufrufen, wie der Browser sie gemessen hat',
  );
  assert.deepEqual(rows('outbound'), ['example.org/tickets|3|1']);
  assert.ok(!ui.q('[data-list=forms]'), 'a link is no form');

  // the site has no script; who publishes it gives it one that asks first, for the next publish of the site, with a
  // privacy page and a question of its own in its language
  assert.equal(ui.text(ui.q('[data-info=script] strong')), 'Aus');
  assert.ok(!ui.q('[data-info=script-pending]'));
  ui.click(ui.q('[data-act=script]'));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog [data-field=script]'), 'the dialog of the script');
  assert.ok(ui.q('.dialog [data-info=script-question]').hidden, 'no question without asking');
  ui.set(ui.q('.dialog [data-field=script]'), 'tool');
  assert.ok(!ui.q('.dialog [data-info=script-tool]').hidden, 'how a consent tool tells the script');
  ui.set(ui.q('.dialog [data-field=script]'), 'consent');
  assert.ok(!ui.q('.dialog [data-info=script-question]').hidden);
  assert.deepEqual(
    ui.qa('.dialog [data-lang]').map((row) => ui.text(row.cells[0])),
    ['Englisch'],
  );
  ui.set(ui.q('.dialog [data-lang=en] [data-field=privacy]'), 'privacy');
  ui.set(ui.q('.dialog [data-lang=en] [data-field=question]'), 'May we measure how long you read?');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => ui.q('.dialog .banner.error:not([hidden])'), 'a privacy page without a slash');
  assert.equal(
    ui.text(ui.q('.dialog .banner.error')),
    '„privacy“ (Englisch) ist keine Seite der Site: Sie beginnt mit /, wie /datenschutz oder /datenschutz#statistik.',
  );
  ui.set(ui.q('.dialog [data-lang=en] [data-field=privacy]'), '/privacy/');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog() && ui.q('[data-info=script-pending]'), 'live with the next publish');
  assert.equal(ui.text(ui.q('[data-info=script-pending]')), 'Live mit der nächsten Veröffentlichung der Site.');
  assert.equal(ui.text(ui.q('[data-info=script] strong')), 'Mit Einwilligung, gefragt am Fuß der Seite');
  const definition = server.read('site-store/demo.yaml');
  assert.match(definition, /analytics_script: consent/);
  assert.match(definition, /privacy: \/privacy\b/);
  assert.match(definition, /question: May we measure how long you read\?/);
  ui.click(ui.q('[data-act=script]'));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog [data-field=script]'), 'the dialog again');
  assert.equal(ui.q('.dialog [data-lang=en] [data-field=privacy]').value, '/privacy');
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');

  // a goal of links to another site
  ui.click(ui.q('[data-act=goals]'));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog [data-goal]'), 'the dialog of the goals');
  const goal = ui.q('.dialog [data-goal]');
  ui.set(ui.q('[data-field=name]', goal), 'Tickets');
  ui.set(ui.q('[data-field=kind]', goal), 'outbound');
  assert.equal(ui.q('[data-field=path]', goal).placeholder, 'shop.example.org');
  ui.set(ui.q('[data-field=path]', goal), 'https://www.Example.org/tickets/');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog() && ui.q('[data-list=goals]'), 'the goals');
  assert.deepEqual(rows('goals'), ['Tickets|Folgen eines Links zu einer anderen Site example.org/tickets|1|100 %|3']);
});

test('Without a directory the statistics say how to turn them on, and the rail leaves them out', async (t) => {
  const { ui } = await open(t, '#/statistics', '[data-info=statistics-off]');
  assert.match(ui.text(ui.q('[data-info=statistics-off]')), /analytics\.dir/);
  assert.ok(!ui.q('[data-nav=statistics]'), 'no entry in the rail');
});

// An address visitors asked for in vain gets a redirect to a page of the site, or is said to be gone (410), from its
// row: a page of the type redirect at the address, which goes live with the next publish.
test('An editor makes a redirect for an address not found, or says it is gone', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-analytics-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  fs.mkdirSync(path.join(dir, today()));
  fs.writeFileSync(
    path.join(dir, today(), 'live-1.json'),
    JSON.stringify({ demo: { views: 1, visits: 1, visitors: sketch(1), not_found: { '/alt': 2, '/weg': 1 } } }),
  );
  const { server, ui } = await open(t, '#/statistics?site=demo', '[data-list=not-found]', {
    config: `analytics: {dir: ${dir}}`,
  });
  const row = (address) => ui.qa('[data-list=not-found] tbody tr').find((tr) => ui.text(tr.cells[0]) === address);

  ui.click(ui.q('[data-act=redirect]', row('/alt')));
  await ui.waitFor(() => ui.q('.dialog [data-field=target]'), 'the dialog of the redirect');
  assert.equal(ui.text(ui.q('.dialog h2')), '/alt weiterleiten');
  ui.set(ui.q('.dialog [data-field=target]'), '/guide/zauberflöte');
  ui.q('.dialog [data-field=below]').checked = true;
  ui.click(ui.byText('.dialog footer button', 'Weiterleitung anlegen'));
  await ui.waitFor(() => !ui.q('.dialog'), 'the dialog closes');
  await ui.waitFor(() => ui.q('a', row('/alt').lastElementChild), 'the cell names the redirect');
  assert.equal(ui.q('a', row('/alt').lastElementChild).getAttribute('href'), '#/edit/sites/demo/alt.yaml');
  assert.equal(
    server.read('sites/demo/alt.yaml'),
    'type: redirect\ntitle: "Redirect from /alt"\nfields:\n  target: "ref:/guide/zauberflöte"\n  status: 301\n' +
      '  below: true\n',
  );

  ui.click(ui.q('[data-act=gone]', row('/weg')));
  await ui.waitFor(() => ui.q('a', row('/weg').lastElementChild), 'the cell names the page of what is gone');
  assert.match(server.read('sites/demo/weg.yaml'), /status: 410/);
  await ui.settle();
});
