'use strict';
// The search of the editorial UI (view-search.js, search_api.go): it finds the pages of every site as they are saved,
// also those the search of a site leaves out, and leads to the editor; the second view shows what visitors searched
// for.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { startServer, openUI } = require('./harness');

const FILES = {
  'sites/demo/guide/zauberflöte.yaml':
    'type: page\ntitle: Die Zauberflöte\nfields:\n  teaser: Eine Oper für die ganze Familie.\n',
  'sites/demo/guide/still.yaml': 'type: page\ntitle: Zauberei im Stillen\nmeta: {noindex: true}\n',
  'sites/blog/zauber.yaml': 'type: page\ntitle: Zauber im Blog\n',
};

// open starts the server, lets options.before (if any) do what is to be there first, and opens the UI.
async function open(t, hash, ready, options = {}) {
  const { before, ...rest } = options;
  const server = await startServer({ files: FILES, ...rest });
  t.after(() => server.stop());
  if (before) await before(server);
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}

const hit = (ui, path) => ui.q(`.search-hits li[data-path="${path}"]`);

test('The search finds the pages of every site, marks what the site search leaves out and opens the editor', async (t) => {
  const { ui } = await open(t, '#/search', '.search-form');
  assert.ok(ui.q('[data-nav=search][aria-current=page]'), 'the rail shows the search');
  assert.match(ui.text(ui.q('.search-summary')), /Sucht Wörter im Titel/);

  ui.set(ui.q('.search-form input[name=q]'), 'zauber');
  ui.click(ui.q('.search-form button[type=submit]'));
  await ui.waitFor(() => hit(ui, '/sites/blog/zauber.yaml'), 'the pages found');
  assert.match(ui.window.location.hash, /^#\/search\?q=zauber$/, 'the query is in the address');
  const opera = hit(ui, '/sites/demo/guide/zauberflöte.yaml');
  assert.ok(opera, 'a beginning of a word finds the whole word');
  assert.equal(ui.text(ui.q('.search-hit-title mark', opera)), 'Zauberflöte');
  assert.ok(!ui.q('[data-info=unlisted]', opera));
  const quiet = hit(ui, '/sites/demo/guide/still.yaml');
  assert.match(ui.text(ui.q('[data-info=unlisted]', quiet)), /Nicht in der Suche der Site/);
  assert.match(ui.text(ui.q('.search-summary')), /Seiten gefunden\./);
  ui.assertNoJunk();

  // one site
  ui.set(ui.q('.search-form [data-act=site]'), 'blog');
  assert.match(ui.window.location.hash, /site=blog/);
  await ui.waitFor(() => ui.qa('.search-hits li').length === 1, 'only the page of the blog');
  assert.ok(hit(ui, '/sites/blog/zauber.yaml'));
  assert.ok(!ui.qa('.search-hits .chip').some((chip) => ui.text(chip) === 'blog'), 'one site: not named on its pages');

  // a typo, and to the editor
  await ui.go('#/search?q=zauberflote');
  const found = await ui.waitFor(() => hit(ui, '/sites/demo/guide/zauberflöte.yaml'), 'without the umlaut');
  ui.click(ui.q('.search-hit-title', found));
  await ui.waitFor(
    () => decodeURIComponent(ui.window.location.hash) === '#/edit/sites/demo/guide/zauberflöte.yaml',
    'the editor',
  );
});

test('What visitors search for: the queries searched most, those that found nothing, and what the pages say now', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-search-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const day = new Date().toISOString().slice(0, 10); // the server counts the days of a site in its time zone: UTC here
  fs.mkdirSync(path.join(dir, day));
  fs.writeFileSync(
    path.join(dir, day, 'live-1.json'),
    JSON.stringify({
      demo: {
        queries: { zauberflöte: { searches: 5, empty: 0 }, parkplatz: { searches: 3, empty: 3 } },
        withheld: { searches: 1, empty: 1 },
        beyond: { searches: 2, empty: 1 },
      },
    }),
  );
  const { ui } = await open(t, '#/search?show=statistics', '[data-list=top]', {
    config: `search: {statistics: {dir: ${dir}}}`,
  });
  assert.match(ui.text(ui.q('[data-info=statistics-summary]')), /^11 Suchen vom .* bis .*, 5 fanden nichts\.$/);
  assert.match(ui.text(ui.q('.view')), /Eine Suche ist ohne ihre Wörter gezählt: Sie sahen aus/);
  assert.match(ui.text(ui.q('.view')), /2 Suchen sind ohne ihre Wörter gezählt: Ihre Tage hatten mehr verschiedene/);
  const rows = (list) =>
    ui.qa(`[data-list=${list}] tbody tr`).map((row) => [...row.cells].map((cell) => ui.text(cell)).join('|'));
  assert.deepEqual(rows('top'), ['zauberflöte|5|', 'parkplatz|3|3']);
  assert.deepEqual(rows('missing'), ['parkplatz|3|Synonyme …']);
  ui.assertNoJunk();

  // a query leads to what the pages say about it now
  ui.click(ui.qa('[data-list=top] a').find((a) => ui.text(a) === 'zauberflöte'));
  await ui.waitFor(() => hit(ui, '/sites/demo/guide/zauberflöte.yaml'), 'the pages found');
  assert.ok(ui.q('[data-show=pages][aria-pressed=true]'));
});

test('The search of the live sites: nothing while nothing is live; a publisher reads it again as a release of what is live', async (t) => {
  const { ui } = await open(t, '#/search', '.search-form');
  await ui.settle();
  assert.ok(ui.q('[data-info=live-search]').hidden, 'nothing is live: nothing to say');

  const published = async (server) => assert.equal((await server.api('POST', '/publish', {})).status, 201);
  const { server, ui: after } = await open(t, '#/search?show=statistics', '[data-info=statistics-off]', {
    before: published,
  });
  const live = await after.waitFor(() => after.q('[data-info=live-search]:not([hidden])'), 'what the live search is');
  assert.equal(live.dataset.state, 'current');
  assert.match(after.text(live), /^Die Suche der Live-Sites kennt die Seiten des Release vom /);
  after.click(after.q('[data-act=rebuild-search]', live));
  await after.waitFor(
    () => after.toasts().some((x) => /Die Suche ist neu aufgebaut: Das Release ist live\./.test(x)),
    'read again',
  );
  const releases = (await server.api('GET', '/releases')).json;
  const rebuilt = releases.find((r) => r.message === 'Suche neu aufgebaut');
  assert.ok(rebuilt, 'a release of its own, named in the history');
  assert.equal(rebuilt.files, releases.find((r) => r.id === rebuilt.parent).files, 'with what was live');
  assert.equal((await server.api('GET', '/search/live')).json.release, rebuilt.id, 'live');
});

test('Without a directory the statistics say how to turn them on', async (t) => {
  const { ui } = await open(t, '#/search?show=statistics', '[data-info=statistics-off]');
  assert.match(ui.text(ui.q('[data-info=statistics-off]')), /search\.statistics\.dir/);
});

test('Synonyms: a query that found nothing begins a rule, a line that is no rule is named, the rules are saved', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-search-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const day = new Date().toISOString().slice(0, 10); // the server counts the days of a site in its time zone: UTC here
  fs.mkdirSync(path.join(dir, day));
  fs.writeFileSync(
    path.join(dir, day, 'live-1.json'),
    JSON.stringify({ demo: { queries: { parkplatz: { searches: 2, empty: 2 } } } }),
  );
  const { server, ui } = await open(t, '#/search?show=statistics&site=demo', '[data-list=missing]', {
    config: `search: {statistics: {dir: ${dir}}}`,
  });
  ui.click(ui.q('[data-list=missing] [data-act=as-synonym]'));
  const area = await ui.waitFor(() => ui.q('.synonyms textarea'), 'the rules of the site');
  assert.ok(ui.q('[data-show=synonyms][aria-pressed=true]'));
  assert.equal(area.value, 'parkplatz, ', 'the query begins a rule');
  assert.ok(!/add=/.test(ui.window.location.hash), 'not again on a reload');
  assert.match(ui.text(ui.q('.synonyms label')), /^Regeln der Site /);

  ui.set(area, 'parkplatz, Stellplatz\nFest');
  ui.click(ui.q('[data-act=save-synonyms]'));
  await ui.waitFor(() => ui.q('.synonym-problems li'), 'the line that is no rule');
  assert.equal(
    ui.text(ui.q('.synonym-problems li')),
    'Zeile 2: Eine Regel nennt zwei oder mehr Wörter, durch Kommas getrennt, oder Wörter => Wörter.',
  );

  ui.set(area, '# Parken\n\nparkplatz, Stellplatz');
  ui.click(ui.q('[data-act=save-synonyms]'));
  await ui.waitFor(
    () => ui.toasts().some((x) => /^Gespeichert\. Die Live-Site verwendet die Synonyme/.test(x)),
    'saved',
  );
  assert.equal(area.value, '# Parken\nparkplatz, Stellplatz', 'as saved, without the empty line');
  assert.ok(!ui.q('.synonym-problems li'));
  const saved = (await server.api('GET', '/sites/demo/synonyms')).json;
  assert.deepEqual(Object.values(saved.synonyms), [['# Parken', 'parkplatz, Stellplatz']]);
  ui.assertNoJunk();

  // a second save over what is saved now
  ui.set(area, '# Parken\nparkplatz, Stellplatz, Garage');
  ui.click(ui.q('[data-act=save-synonyms]'));
  await ui.waitFor(() => ui.toasts().filter((x) => /^Gespeichert/.test(x)).length === 2, 'saved again');
});
