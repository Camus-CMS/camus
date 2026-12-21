'use strict';
// The history of a page: its published states, newest first, and where the server keeps them its saves between them;
// and what changed between two of them, or between one of them and the working state: field by field, line by line,
// or the two pages side by side.
const crypto = require('node:crypto');
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const PAGE = 'sites/demo/guide/a.yaml';
const HASH = '#/history/' + PAGE;
const version = (title, body, elements) =>
  'type: page\ntitle: ' + title + '\nfields:\n  body: ' + body + '\n  elements:\n' + elements.join('');
const TEXT = '    - {type: text, body: Absatz eins}\n';
// long enough to be compared word by word
const GARDEN = 'Ein Satz über den Garten hinter dem Haus, in dem im Sommer die Rosen blühen.';
const BIGGER = GARDEN.replace('den Garten', 'den großen Garten');
const IMAGE = "    - {type: image, image: 'ref:/media/camus.svg'}\n";

async function session(t, options = {}) {
  const server = await startServer({
    ...options,
    files: {
      'sites/demo/guide/index.yaml': 'type: page\ntitle: Guide\n',
      [PAGE]: version('Erste Fassung', GARDEN, [TEXT, IMAGE]),
    },
  });
  t.after(() => server.stop());
  return server;
}
async function open(t, server, hash, ready) {
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'ready: ' + ready);
  return ui;
}
async function publish(server, message) {
  const res = await server.api('POST', '/publish', { message });
  assert.equal(res.status, 201, message);
  return res.json.id;
}
const versions = (ui) =>
  ui.qa('.history-version').map((button) => ({
    release: button.dataset.release,
    pressed: button.getAttribute('aria-pressed') === 'true',
    text: ui.text(button),
  }));
const changeOf = (ui, label) =>
  ui.qa('.history-change').find((li) => ui.text(li.querySelector('.history-field')).startsWith(label));
const shown = (ui) => ui.text(ui.q('.history-compare'));
// side by side: what each pane shows, the address of the page or why there is none
const frames = (ui) =>
  ui.qa('.history-pane').map((pane) => {
    const frame = pane.querySelector('iframe');
    return frame ? frame.getAttribute('src') : ui.text(pane.querySelector('.history-missing'));
  });

test('The states of a page, newest first; the working state against the live one, field by field, line by line and side by side', async (t) => {
  const server = await session(t);
  const first = await publish(server, 'Erste');
  server.write(PAGE, version('Zweite Fassung', BIGGER, [IMAGE, TEXT]));
  const second = await publish(server, 'Zweite');
  server.write(PAGE, version('Dritte Fassung', BIGGER, [IMAGE, TEXT]).replace('fields:\n', 'fields:\n  teaser: Neu\n'));

  const ui = await open(t, server, HASH, '.history-change');
  assert.match(ui.text(ui.q('h1')), /Verlauf von „Dritte Fassung“/);
  const list = versions(ui);
  assert.deepEqual(
    list.map((item) => item.release),
    ['working', second, first],
    'the working state first, then the releases, newest first',
  );
  assert.match(list[0].text, /Arbeitsstand.*Seit der Veröffentlichung geändert/);
  assert.match(list[1].text, /Zweite.*Geändert.*live/);
  assert.match(list[2].text, /Erste.*Neu/);
  assert.ok(list[0].pressed, 'the newest state is chosen');

  // the working state against the live release: what changed since, under the names of the form
  assert.match(shown(ui), /Verglichen mit/);
  const title = changeOf(ui, 'Titel');
  assert.ok(title, shown(ui));
  assert.equal(ui.text(title.querySelector('del')), 'Zweite Fassung');
  assert.equal(ui.text(title.querySelector('ins')), 'Dritte Fassung');
  const teaser = changeOf(ui, 'Kurzbeschreibung');
  assert.match(ui.text(teaser), /Hinzugefügt.*Neu/);
  assert.equal(ui.qa('.history-change').length, 2, 'nothing else changed: ' + shown(ui));

  // line by line
  ui.click(ui.byText('.history-compare-head button', 'YAML'));
  await ui.waitFor(() => ui.q('.diff-lines'), 'the lines');
  const lines = ui.qa('.diff-line').map((line) => [line.classList[1] || '', ui.text(line)]);
  assert.deepEqual(
    lines.filter(([kind]) => kind === 'add' || kind === 'del'),
    [
      ['del', '− title: Zweite Fassung'],
      ['add', '+ title: Dritte Fassung'],
      ['add', '+ teaser: Neu'],
    ],
  );

  // side by side: the live release (rendered from the release) on the left, the saved page on the right
  ui.click(ui.byText('.history-compare-head button', 'Nebeneinander'));
  await ui.waitFor(() => ui.qa('.history-pane').length === 2, 'the two pages');
  assert.deepEqual(frames(ui), [
    '/_camus/preview-release/' + second + '/demo/guide/a',
    '/_camus/preview/demo/guide/a?camus-view=plain',
  ]);
  assert.ok(ui.q('.history-visual input[type=checkbox]').checked, 'they scroll together');
  ui.set(ui.q('.history-compare-head select'), '');
  await ui.waitFor(() => ui.q('.history-missing'), 'compared with nothing');
  assert.deepEqual(frames(ui), ['Nichts zum Vergleichen.', '/_camus/preview/demo/guide/a?camus-view=plain']);

  ui.click(ui.byText('.history-compare-head button', 'Felder'));
  await ui.waitFor(() => ui.q('.history-change'), 'the fields again');

  // the second release against the first: a word that came, an element that moved
  ui.click(ui.q('.history-version[data-release="' + second + '"]'));
  await ui.waitFor(() => changeOf(ui, 'Text'), 'the second release');
  assert.match(ui.text(ui.q('.history-compare h2')), /Release vom .* \(live\)/);
  const body = changeOf(ui, 'Text');
  assert.deepEqual(
    ui.qa('ins, del', body).map((el) => el.tagName.toLowerCase() + ':' + el.textContent),
    ['ins:großen '],
    'a long text shows the words that changed',
  );
  const moved = ui.qa('.history-change.moved');
  assert.equal(moved.length, 1, shown(ui));
  assert.match(ui.text(moved[0]), /Inhaltselemente › 2\. .*Verschoben.*von Stelle 1 an Stelle 2/);

  // compared with nothing, everything of the page came
  ui.set(ui.q('.history-compare-head select'), '');
  await ui.waitFor(() => changeOf(ui, 'Typ'), 'compared with nothing');
  assert.ok(
    ui.qa('.history-change').every((li) => li.classList.contains('added')),
    shown(ui),
  );

  // the first release is the oldest: it is compared with nothing at once
  ui.click(ui.q('.history-version[data-release="' + first + '"]'));
  await ui.waitFor(() => /Erste Fassung/.test(shown(ui)) && changeOf(ui, 'Typ'), 'the first release');
  assert.equal(ui.qa('.history-compare-head select option').length, 1, 'there is nothing older');
});

test('Where the server keeps every save, the history shows the saves between the releases, and compares them', async (t) => {
  const server = await session(t, { keepSaves: true });
  const first = await publish(server, 'Erste');
  const save = async (p, yaml) => {
    const res = await server.api('PUT', '/models/' + p, { yaml });
    assert.equal(res.status, 200, yaml);
    return crypto.createHash('sha256').update(yaml).digest('hex');
  };
  const second = await save(PAGE, version('Zweite Fassung', GARDEN, [TEXT, IMAGE]));
  const published = await publish(server, 'Zweite');
  const third = await save(PAGE, version('Dritte Fassung', GARDEN, [TEXT, IMAGE]));

  let ui = await open(t, server, HASH, '.history-change');
  const list = versions(ui);
  assert.deepEqual(
    list.map((item) => item.release),
    ['working', 'saved:' + third, published, 'saved:' + second, first],
    'the saves between the releases, by their time',
  );
  assert.match(list[1].text, /Gespeichert von tester/);
  assert.match(list[3].text, /Gespeichert von tester/);
  assert.ok(ui.q('.history-version[data-release="saved:' + third + '"]').classList.contains('saved'));

  // a save against the state before it: the release it was saved after
  ui.click(ui.q('.history-version[data-release="saved:' + second + '"]'));
  await ui.waitFor(() => /Gespeichert am/.test(ui.text(ui.q('.history-compare h2'))), 'the save');
  await ui.waitFor(() => changeOf(ui, 'Titel'), 'what it changed');
  assert.match(ui.text(ui.q('.history-compare h2')), /Gespeichert am .* von tester/);
  assert.match(ui.text(ui.q('.history-compare-head')), /Verglichen mit.*Release vom/);
  const title = changeOf(ui, 'Titel');
  assert.equal(ui.text(title.querySelector('del')), 'Erste Fassung');
  assert.equal(ui.text(title.querySelector('ins')), 'Zweite Fassung');
  assert.equal(ui.qa('.history-change').length, 1, 'nothing else changed: ' + shown(ui));

  // side by side: the save among the pages as they are
  ui.click(ui.byText('.history-compare-head button', 'Nebeneinander'));
  await ui.waitFor(() => ui.qa('.history-pane').length === 2, 'the two pages');
  const saved = '/_camus/preview/demo/guide/a?camus-view=plain&camus-state=' + second;
  assert.deepEqual(frames(ui), ['/_camus/preview-release/' + first + '/demo/guide/a', saved]);
  const page = await fetch(server.base + saved);
  assert.equal(page.status, 200);
  assert.match(await page.text(), /Zweite Fassung/);
  await ui.close();

  // a page never published has a history once it is saved
  const fresh = await save('sites/demo/guide/neu.yaml', 'type: page\ntitle: Neu\n');
  ui = await open(t, server, '#/history/sites/demo/guide/neu.yaml', '.history-version');
  assert.deepEqual(
    versions(ui).map((item) => item.release),
    ['working', 'saved:' + fresh],
  );
  assert.match(versions(ui)[1].text, /Gespeichert von tester.*Neu/);
});

test('A deleted page keeps its history; a page never published has none', async (t) => {
  const server = await session(t);
  const first = await publish(server, 'Erste');
  server.remove(PAGE);
  const gone = await publish(server, 'Weg damit');
  server.write('sites/demo/guide/neu.yaml', 'type: page\ntitle: Neu\n');

  let ui = await open(t, server, HASH, '.history-version');
  assert.equal(ui.q('.breadcrumbs'), null, 'no way back to an editor: the page is gone');
  const list = versions(ui);
  assert.deepEqual(
    list.map((item) => item.release),
    ['working', gone, first],
  );
  assert.match(list[0].text, /Arbeitsstand.*Gelöscht, auch nicht mehr live/);
  assert.match(list[1].text, /Gelöscht.*live/);
  await ui.waitFor(() => ui.q('.history-same'), 'the working state is as live: nothing there and nothing live');
  ui.click(ui.q('.history-version[data-release="' + gone + '"]'));
  await ui.waitFor(() => ui.q('.history-change'), 'the comparison');
  assert.ok(
    ui.qa('.history-change').every((li) => li.classList.contains('removed')),
    shown(ui),
  );
  ui.click(ui.byText('.history-compare-head button', 'Nebeneinander'));
  await ui.waitFor(() => ui.qa('.history-pane').length === 2, 'side by side');
  assert.deepEqual(frames(ui), [
    '/_camus/preview-release/' + first + '/demo/guide/a',
    'In diesem Stand gibt es die Seite nicht.',
  ]);
  await ui.close();

  ui = await open(t, server, '#/history/sites/demo/guide/neu.yaml', '.empty');
  assert.match(ui.text(ui.q('.empty')), /noch nicht veröffentlicht/);
});

test('Right after publishing the working state is there as well: as live, without differences', async (t) => {
  const server = await session(t);
  const first = await publish(server, 'Erste');

  const ui = await open(t, server, HASH, '.history-compare-head');
  const list = versions(ui);
  assert.deepEqual(
    list.map((item) => item.release),
    ['working', first],
  );
  assert.match(list[0].text, /Arbeitsstand.*Seit der Veröffentlichung unverändert/);
  assert.ok(list[0].pressed, 'the working state is chosen');
  assert.match(list[1].text, /Erste.*Neu.*live/);
  await ui.waitFor(() => ui.q('.history-same'), 'no differences to the live release');
  assert.match(ui.text(ui.q('.history-compare-head')), /Verglichen mit.*Release vom .* \(live\)/);

  // the release itself is the first: everything of the page came with it
  ui.click(ui.q('.history-version[data-release="' + first + '"]'));
  await ui.waitFor(() => changeOf(ui, 'Typ'), 'the first release');
  assert.ok(
    ui.qa('.history-change').every((li) => li.classList.contains('added')),
    shown(ui),
  );
});

test('Side by side a button marks what changed: in the older page what went, in the newer one what came', async (t) => {
  const server = await session(t);
  await publish(server, 'Erste');
  server.write(PAGE, version('Zweite Fassung', BIGGER + ' Ein neuer Satz.', [TEXT]));

  const ui = await open(t, server, HASH, '.history-change');
  ui.click(ui.byText('.history-compare-head button', 'Nebeneinander'));
  const pages = () => ui.qa('.history-frame').map((frame) => frame.contentWindow);
  const loaded = (view) => view.document.readyState === 'complete' && /Fassung/.test(view.document.body.textContent);
  await ui.waitFor(() => pages().length === 2 && pages().every(loaded), 'the two pages');
  // jsdom has no CSS Custom Highlight API. This one paints as Safari 18 does: the words a highlight gains or loses are
  // painted anew, but what the registry drops or replaces stays painted (WebKit bugs 306396 and 321567).
  const painted = new Map(); // a page → its words that show marked: range → the name of the highlight they show as
  for (const view of pages()) {
    const shown = new Map();
    const registry = new Map();
    painted.set(view, shown);
    view.Highlight = class extends Set {
      add(range) {
        super.add(range);
        if (this.name) shown.set(range, this.name);
        return this;
      }
      delete(range) {
        shown.delete(range);
        return super.delete(range);
      }
      clear() {
        for (const range of this) shown.delete(range);
        super.clear();
      }
    };
    view.CSS = {
      highlights: {
        get: (name) => registry.get(name),
        set(name, highlight) {
          registry.set(name, highlight);
          highlight.name = name;
          for (const range of highlight) shown.set(range, name);
          return this;
        },
        delete: (name) => registry.delete(name),
        get size() {
          return registry.size;
        },
      },
    };
  }
  const shownAs = (view, name) =>
    [...painted.get(view)].filter(([, as]) => as === name).map(([range]) => range.toString());
  const button = () => ui.byText('.history-visual-bar button', 'Änderungen hervorheben');
  const note = () => ui.text(ui.q('.history-marks-note'));
  const marked = (view, kind) => [...(view.CSS.highlights.get(kind) || [])].map((range) => range.toString());
  const images = (view) =>
    [...view.document.querySelectorAll('[data-camus-change]')].map(
      (el) => el.getAttribute('data-camus-change') + ' ' + el.getAttribute('src').split('?')[0].split('/').pop(),
    );
  assert.equal(button().getAttribute('aria-pressed'), 'false', 'off at first');
  assert.equal(note(), '');

  ui.click(button());
  await ui.waitFor(() => note(), 'the marks');
  const [older, newer] = pages();
  assert.ok(marked(older, 'camus-removed').includes('Erste'), marked(older, 'camus-removed').join(' | '));
  assert.ok(!marked(older, 'camus-added').length, 'the older page shows only what went');
  assert.deepEqual(images(older), ['camus-removed camus.svg'], 'the image that went');
  const came = marked(newer, 'camus-added');
  assert.ok(came.includes('Zweite') && came.includes('großen'), came.join(' | '));
  // a sentence that came after another comes with its own full stop, not with the one before it
  assert.ok(came.includes('Ein neuer Satz.'), came.join(' | '));
  assert.ok(!marked(newer, 'camus-removed').length && !images(newer).length, 'the newer page shows only what came');
  const count = Number(note().match(/^(\d+) Änderungen$/)[1]);
  assert.ok(ui.q('.history-visual').classList.contains('marking'));

  // the arrows lead from change to change, round from the last to the first and back; the one jumped to is marked
  // more strongly in either page
  const arrow = (label) => ui.q('.history-marks-steps button[aria-label="' + label + '"]');
  assert.ok(!ui.q('.history-marks-steps').hidden);
  const current = () =>
    pages().map((view) =>
      [
        ...marked(view, 'camus-removed-current'),
        ...marked(view, 'camus-added-current'),
        ...[...view.document.querySelectorAll('[data-camus-current]')].map(() => 'image'),
      ].join(' '),
    );
  const seen = [];
  for (let n = 1; n <= count; n++) {
    ui.click(arrow('Nächste Änderung'));
    assert.equal(note(), 'Änderung ' + n + ' von ' + count);
    seen.push(current());
  }
  assert.ok(
    seen.some(([went, came]) => /Erste/.test(went) && /Zweite/.test(came)),
    'the title: ' + JSON.stringify(seen),
  );
  assert.ok(
    seen.some(([went, came]) => went === 'image' && came === ''),
    'the image that went: ' + JSON.stringify(seen),
  );
  assert.ok(
    seen.some(([went, came]) => went === '' && came === 'Ein neuer Satz.'),
    'the sentence that came: ' + JSON.stringify(seen),
  );
  ui.click(arrow('Nächste Änderung'));
  assert.equal(note(), 'Änderung 1 von ' + count, 'after the last the first');
  ui.click(arrow('Vorige Änderung'));
  assert.equal(note(), 'Änderung ' + count + ' von ' + count, 'before the first the last');
  assert.deepEqual(current(), seen[count - 1]);

  // the pages show what is marked now and nothing else: a change jumped to before is no longer marked more strongly,
  // and off is off, also after "Scroll together" was switched off and on (Safari 18 left the marks there)
  const showsWhatIsMarked = () => {
    for (const view of pages())
      for (const name of ['camus-removed', 'camus-added', 'camus-removed-current', 'camus-added-current'])
        assert.deepEqual(shownAs(view, name).sort(), marked(view, name).sort(), name);
  };
  showsWhatIsMarked();
  const together = ui.q('.history-visual-bar input[type=checkbox]');
  ui.click(together);
  ui.click(together);
  assert.ok(together.checked);
  ui.click(button());
  assert.equal(note(), '');
  for (const view of pages()) assert.deepEqual([...painted.get(view).values()], [], 'nothing shows marked');
  ui.click(button());
  assert.equal(note(), count + ' Änderungen');
  showsWhatIsMarked();
  ui.click(button());
  for (const view of pages()) assert.deepEqual([...painted.get(view).values()], [], 'and off again');
  ui.click(button());

  // the choice holds for the next comparison, and the browser remembers it
  assert.equal(ui.window.localStorage.getItem('camus.compare.marks'), 'on');
  ui.click(ui.byText('.history-compare-head button', 'Felder'));
  await ui.waitFor(() => ui.q('.history-change'), 'the fields');
  ui.click(ui.byText('.history-compare-head button', 'Nebeneinander'));
  await ui.waitFor(() => ui.q('.history-visual-bar'), 'side by side again');
  assert.equal(button().getAttribute('aria-pressed'), 'true');

  // off: the marks are gone
  ui.click(button());
  assert.equal(note(), '');
  for (const view of pages()) {
    // the pages drawn anew after "Felder" have no highlights of the test, and jsdom has CSS, but not its highlights
    if (view.CSS && view.CSS.highlights) assert.equal(view.CSS.highlights.size, 0);
    assert.deepEqual(images(view), []);
  }
  assert.ok(!ui.q('.history-visual').classList.contains('marking'));
  assert.equal(ui.window.localStorage.getItem('camus.compare.marks'), 'off');

  // compared with nothing there is one page: nothing to mark
  ui.set(ui.q('.history-compare-head select'), '');
  await ui.waitFor(() => ui.q('.history-missing'), 'compared with nothing');
  assert.equal(ui.q('.history-visual-bar button'), null);
});

test('The history is reached from the editor, the content list and the changes, and leads back there', async (t) => {
  const server = await session(t);
  await publish(server, 'Erste');
  server.write(PAGE, version('Zweite Fassung', 'Ein Satz.', [TEXT]));
  server.write('sites/demo/guide/neu.yaml', 'type: page\ntitle: Neu\n');
  // the way back: what the link says and where it leads
  const back = (ui) => {
    const link = ui.q('[data-view=history] .breadcrumbs a');
    return link && [ui.text(link), link.getAttribute('href')];
  };

  let ui = await open(t, server, '#/edit/' + PAGE, '[data-menu=more]');
  ui.click(ui.q('[data-menu=more]'));
  ui.click(ui.q('[data-action=history]'));
  await ui.waitFor(() => ui.q('.history-version'), 'the history');
  assert.equal(ui.window.location.hash, HASH);
  assert.deepEqual(back(ui), ['Zurück zum Editor', '#/edit/' + PAGE]);
  await ui.close();

  // from the content list: back into the folder it showed, also when the history is come back to
  ui = await open(t, server, '#/content/demo/guide', 'tr[data-name="a.yaml"]');
  const page = ui.q('tr[data-name="a.yaml"]');
  ui.click(ui.q('[data-menu=more]', page));
  ui.click(ui.q('[data-action=history]', page));
  await ui.waitFor(() => ui.q('.history-version'), 'the history');
  assert.deepEqual(back(ui), ['Zurück zu den Inhalten', '#/content/demo/guide']);
  await ui.go('#/changes');
  await ui.waitFor(() => ui.q('[data-view=changes] li.change'), 'elsewhere');
  ui.window.history.back();
  await ui.waitFor(() => ui.q('.history-version'), 'the history again');
  assert.deepEqual(back(ui), ['Zurück zu den Inhalten', '#/content/demo/guide']);
  await ui.close();

  // from the changes: back to them; opened as it is, back to the editor
  ui = await open(t, server, '#/changes', 'li.change');
  const row = (path) => ui.q(`li.change[data-path="${path}"]`);
  assert.equal(row('/sites/demo/guide/a.yaml').querySelector('[data-act=history]').getAttribute('href'), HASH);
  assert.equal(row('/sites/demo/guide/neu.yaml').querySelector('[data-act=history]'), null, 'a new page has none yet');
  ui.click(row('/sites/demo/guide/a.yaml').querySelector('[data-act=history]'));
  await ui.waitFor(() => ui.q('.history-version'), 'the history');
  assert.deepEqual(back(ui), ['Zurück zu den Änderungen', '#/changes']);
  await ui.close();

  ui = await open(t, server, HASH, '.history-version');
  assert.deepEqual(back(ui), ['Zurück zum Editor', '#/edit/' + PAGE]);
});

test('The comparison: the lines that stay, the words that changed, and list items that changed, came, went or moved', async (t) => {
  const server = await session(t);
  const ui = await open(t, server, '#/changes', '#main');
  // the results come from the window of the page: as plain data they compare with the expected ones
  const plainData = (value) => JSON.parse(JSON.stringify(value));
  const { window } = ui;
  const diffLines = (...args) => plainData(window.Camus.diffLines(...args));
  const diffWords = (...args) => plainData(window.Camus.diffWords(...args));
  const compareData = (...args) => plainData(window.Camus.compareData(...args));
  assert.deepEqual(
    diffLines('a\nb\nc\n', 'a\nc\nd\n').map((step) => step.op + ':' + step.value),
    ['same:a', 'del:b', 'same:c', 'add:d'],
  );
  assert.deepEqual(diffWords('Der kleine Hund bellt.', 'Der große Hund bellt laut.'), [
    { op: 'same', text: 'Der ' },
    { op: 'del', text: 'kleine' },
    { op: 'add', text: 'große' },
    { op: 'same', text: ' Hund bellt' },
    { op: 'add', text: ' laut' },
    { op: 'same', text: '.' },
  ]);
  const plain = (changes) =>
    changes.map(
      (change) =>
        change.kind +
        ' ' +
        change.path.join('.') +
        (change.kind === 'moved' ? ' ' + change.from + '→' + change.to : ''),
    );
  const [a, b, c] = [{ type: 'a' }, { type: 'b' }, { type: 'c' }];
  assert.deepEqual(
    plain(
      compareData(
        { title: 'A', fields: { list: [{ type: 'x', n: 1 }, a], order: [a, b, c], gone: [a, b] } },
        { title: 'B', fields: { list: [{ type: 'x', n: 2 }, a], order: [c, a, b], gone: [a], tags: ['t'] } },
      ),
    ),
    [
      'changed title',
      'changed fields.list.0.n', // an item changed in its place
      'moved fields.order.0 2→0', // an item went and came back unchanged elsewhere
      'removed fields.gone.1',
      'added fields.tags',
    ],
  );
  assert.deepEqual(compareData({ a: [1, 2] }, { a: [1, 2] }), [], 'equal data has no changes');
});

test('A change of the formatting alone is no change: the YAML compares as the form writes it, unless told otherwise', async (t) => {
  const server = await session(t);
  server.write(PAGE, 'type: page\ntitle: Format\nfields:\n  body: "Ein Text"\n  tags: [a, b]\n');
  await publish(server, 'Erste');
  server.write(PAGE, 'type: page\ntitle: Format\nfields:\n  body: Ein Text\n  tags:\n    - a\n    - b\n');

  const ui = await open(t, server, HASH, '.history-compare-head');
  await ui.waitFor(() => ui.q('.history-same'), 'the fields: no change');
  ui.click(ui.byText('.history-compare-head button', 'YAML'));
  await ui.waitFor(() => ui.q('.history-compare-head input[type=checkbox]'), 'the YAML');
  const ignore = ui.q('.history-compare-head input[type=checkbox]');
  assert.ok(ignore.checked, 'formatting is ignored at first');
  await ui.waitFor(() => ui.q('.history-same'), 'no change in the content');
  ui.check(ignore, false);
  await ui.waitFor(() => ui.q('.diff-line.del'), 'the lines as they are in the files');
  const changed = ui.qa('.diff-line.add, .diff-line.del').map((line) => ui.text(line));
  assert.deepEqual(changed, ['− body: "Ein Text"', '− tags: [a, b]', '+ body: Ein Text', '+ tags:', '+ - a', '+ - b']);
});
