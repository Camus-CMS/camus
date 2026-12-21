'use strict';
// Content elements edited directly in the real page: toolbars, inserting, moving, deleting, settings, columns, and the
// interplay with text editing.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const PAGE = `type: page
title: Start
fields:
  elements:
    - {type: text, body: eins}
    - {type: article-list, source: /posts, limit: 2}
    - type: columns
      layout: "1:1"
      columns:
        - elements: [{type: text, body: links}]
        - elements: []
`;

// Opens the page like an editor does on the editorial server (normal address, 127.0.0.1 is the blog site).
// before(server) runs before the page is opened (e.g. to begin a draft); session: what the page before left in the
// session storage.
async function editPage(t, files = {}, { before, url = '/start', session } = {}) {
  const server = await startServer({ files: { 'sites/blog/start.yaml': PAGE, ...files } });
  if (before) await before(server);
  const ui = await openUI(server, '', { url, ready: '.camus-bar', session });
  ui.doc.addEventListener('camus:saved', (e) => e.preventDefault()); // jsdom cannot reload the page
  ui.closeAfter(t, { server });
  if (!url.includes('camus-draft=off')) await ui.waitFor(() => ui.q('.camus-eltools'), 'the element toolbars');
  return { server, ui };
}

const file = (server) => server.read('sites/blog/start.yaml');
// Changes in the page go into the editor's draft of it (the page itself stays as it is until "Save"): what the draft
// holds now.
async function draftOf(server) {
  const res = await server.api('GET', '/models/sites/blog/start.yaml?draft=1');
  assert.equal(res.json.draft, true, 'there is a draft');
  return res.json.yaml;
}
const wrapper = (ui, path) => ui.q('[data-camus-element="' + path + '"]');
const tool = (ui, path, act) => ui.q(':scope > .camus-eltools [data-act=' + act + ']', wrapper(ui, path));
const reloaded = (ui, before) =>
  ui.waitFor(() => ui.state.navigations.length > before, 'the page reloads after a change');
const posted = (ui) => ui.state.responses.filter((r) => r.path === '/_camus/api/elements');

test('Every element has a toolbar and every list an "add" button; the ends of a list cannot move further', async (t) => {
  const { ui } = await editPage(t);
  assert.deepEqual(
    ui.qa('[data-camus-element]').map((e) => e.dataset.camusElementType),
    ['text', 'article-list', 'columns', 'text'],
  );
  for (const path of [
    'fields.elements.0',
    'fields.elements.1',
    'fields.elements.2',
    'fields.elements.2.columns.0.elements.0',
  ]) {
    const bar = ui.q(':scope > .camus-eltools', wrapper(ui, path));
    assert.ok(bar, 'toolbar for ' + path);
    assert.equal(bar.getAttribute('role'), 'toolbar');
    assert.ok(bar.getAttribute('aria-label'));
  }
  assert.ok(tool(ui, 'fields.elements.0', 'up').disabled && !tool(ui, 'fields.elements.0', 'down').disabled);
  assert.ok(tool(ui, 'fields.elements.2', 'down').disabled && !tool(ui, 'fields.elements.2', 'up').disabled);
  // every element has settings: a text element (whose text is edited in place) those of its display
  assert.ok(['0', '1', '2'].every((index) => tool(ui, 'fields.elements.' + index, 'settings')));
  // one "add" button per list: the page, and each of the two columns (the empty one invites to add)
  assert.deepEqual(
    ui.qa('[data-camus-elements]').map((l) => l.dataset.camusElements),
    ['fields.elements', 'fields.elements.2.columns.0.elements', 'fields.elements.2.columns.1.elements'],
  );
  assert.equal(ui.qa('.camus-eladd').length, 3);
  assert.match(
    ui.text(ui.q(':scope > .camus-eladd', ui.q('[data-camus-elements="fields.elements.2.columns.1.elements"]'))),
    /^Element hinzufügen$/,
  );
});

test('Insert: the dialog offers the elements of the theme by their categories, the keys go through them, and the new one is written with its defaults', async (t) => {
  const { server, ui } = await editPage(t);
  const add = ui.q(':scope > .camus-eladd button', ui.q('[data-camus-elements="fields.elements"]'));
  assert.equal(add.getAttribute('aria-haspopup'), 'dialog');
  const dialog = await ui.openElements(add);
  assert.equal(dialog.getAttribute('aria-modal'), 'true');
  assert.deepEqual(
    ui
      .qa('.camus-elpick-group', dialog)
      .map((group) => [ui.text(ui.q('h3', group)), ...ui.qa('.camus-elpick', group).map((tile) => tile.dataset.type)]),
    [
      ['Text', 'text', 'quote', 'note', 'tabs', 'faq', 'divider'],
      ['Medien und Dateien', 'image', 'media-text', 'gallery', 'video', 'audio', 'embed', 'map', 'downloads'],
      ['Hervorheben', 'hero', 'cards', 'person', 'stats', 'button'],
      ['Listen', 'article-list', 'event-list', 'page-list'],
      ['Formulare', 'form', 'subscribe'],
      ['Aufbau', 'columns'],
    ],
  );
  // ArrowDown goes from the search to the first tile; the arrow keys go through the tiles (up and down by rows, which
  // jsdom does not lay out: one by one), Home and End to the first and the last, left from the first back to the search
  const search = ui.q('.camus-elpick-search', dialog);
  assert.equal(ui.doc.activeElement, search);
  const focused = () => ui.doc.activeElement.dataset.type || ui.doc.activeElement.className;
  const press = (key) => {
    ui.key(ui.doc.activeElement, key);
    return focused();
  };
  assert.deepEqual(['ArrowDown', 'ArrowRight', 'ArrowDown', 'ArrowUp', 'End', 'Home', 'ArrowLeft'].map(press), [
    'text',
    'quote',
    'note',
    'quote',
    'columns',
    'text',
    'camus-elpick-search',
  ]);
  // Enter in the search adds the first element it shows
  ui.set(search, 'eventliste');
  assert.deepEqual(
    ui
      .qa('.camus-elpick', dialog)
      .filter((tile) => !tile.closest('[hidden]'))
      .map((tile) => tile.dataset.type),
    ['event-list'],
  );
  ui.key(search, 'Enter');
  assert.equal(ui.q('.camus-elpicker'), null, 'the dialog closes');
  await reloaded(ui, 0);
  assert.equal(file(server), PAGE, 'the page itself stays as it is until it is saved');
  const saved = await draftOf(server);
  assert.match(saved, /type: event-list/);
  assert.match(saved, /source: \/events/);
  assert.match(saved, /limit: 3/);
  assert.match(saved, /phase: upcoming/);
  assert.ok(
    saved.indexOf('type: event-list') > saved.indexOf('type: columns'),
    'added at the end of the page list:\n' + saved,
  );
  assert.equal(posted(ui).length, 1);
  assert.equal(posted(ui)[0].status, 200);
});

test('Insert right behind a given element', async (t) => {
  const { server, ui } = await editPage(t);
  await ui.addElement(tool(ui, 'fields.elements.0', 'insert'), 'image'); // "+" in the toolbar
  await reloaded(ui, 0);
  const saved = await draftOf(server);
  assert.ok(
    saved.indexOf('body: eins') < saved.indexOf('type: image') &&
      saved.indexOf('type: image') < saved.indexOf('type: article-list'),
    saved,
  );
});

test('Inside a column: columns can be nested once, and the nested element gets its own columns', async (t) => {
  const { server, ui } = await editPage(t);
  const add = () =>
    ui.q(':scope > .camus-eladd button', ui.q('[data-camus-elements="fields.elements.2.columns.1.elements"]'));
  assert.ok((await ui.offeredElements(add())).includes('columns'), 'columns inside a column: allowed once');
  await ui.addElement(add(), 'columns');
  await reloaded(ui, 0);
  const saved = await draftOf(server);
  assert.equal((saved.match(/type: columns/g) || []).length, 2, saved);
  // the page only sent a type and a layout; the server wrote the two columns the layout needs
  assert.equal((saved.match(/- elements: \[\]/g) || []).length >= 2, true, saved);
  assert.match(saved, /layout: "?1:1"?/);
});

test('On a page that already nests columns the dialog no longer offers them inside the nested ones', async (t) => {
  const nested = PAGE.replace(
    '        - elements: []\n',
    '        - elements:\n            - type: columns\n              layout: "1:1"\n              columns:\n                - elements: []\n                - elements: []\n',
  );
  const { ui } = await editPage(t, { 'sites/blog/start.yaml': nested });
  const offered = await ui.offeredElements(
    ui.q(
      ':scope > .camus-eladd button',
      ui.q('[data-camus-elements="fields.elements.2.columns.1.elements.0.columns.0.elements"]'),
    ),
  );
  assert.ok(!offered.includes('columns'), 'two levels in, the container is no longer offered');
  assert.ok(offered.includes('text'), 'but everything else is');
});

test('Move and delete write the new order; delete asks first', async (t) => {
  const { server, ui } = await editPage(t);
  ui.click(tool(ui, 'fields.elements.0', 'down'));
  await reloaded(ui, 0);
  let saved = await draftOf(server);
  assert.ok(
    saved.indexOf('type: article-list') < saved.indexOf('body: eins'),
    'the text moved behind the posts:\n' + saved,
  );

  ui.click(tool(ui, 'fields.elements.1', 'delete'));
  await ui.waitFor(() => ui.q('.camus-dialog'), 'confirmation');
  assert.match(ui.text(ui.q('.camus-dialog')), /Element löschen/);
  const before = posted(ui).length;
  ui.click(ui.byText('.camus-dialog button', 'Abbrechen'));
  assert.equal(posted(ui).length, before, 'declined: nothing is sent');
  ui.click(tool(ui, 'fields.elements.1', 'delete'));
  await ui.waitFor(() => ui.q('.camus-dialog'), 'confirmation');
  ui.click(ui.byText('.camus-dialog button', 'Löschen'));
  await reloaded(ui, 1);
  saved = await draftOf(server);
  assert.ok(!/body: eins/.test(saved) && /type: article-list/.test(saved), saved);
});

// jsdom lays nothing out: the boxes of the page, its elements and its columns as a browser would have them. The text
// and the posts stand one above the other, then the columns: the left one holds a text, the right one is empty, and
// both are only as high as what they hold.
function layOut(ui) {
  const boxes = {
    '[data-camus-elements="fields.elements"]': [0, 1000, 0, 800],
    '[data-camus-element="fields.elements.0"]': [0, 100, 0, 800],
    '[data-camus-element="fields.elements.1"]': [120, 220, 0, 800],
    '[data-camus-element="fields.elements.2"]': [240, 640, 0, 800],
    '[data-camus-elements="fields.elements.2.columns.0.elements"]': [240, 400, 0, 390],
    '[data-camus-element="fields.elements.2.columns.0.elements.0"]': [240, 340, 0, 390],
    '[data-camus-elements="fields.elements.2.columns.1.elements"]': [240, 300, 410, 800],
  };
  for (const [selector, [top, bottom, left, right]] of Object.entries(boxes))
    ui.q(selector).getBoundingClientRect = () => ({
      top,
      bottom,
      left,
      right,
      height: bottom - top,
      width: right - left,
    });
}

// Drags the element at path by its handle, with the pointer events of a mouse or a finger, to the point (clientX,
// clientY) over target, and lets go there (drop) or puts it back with Escape: where the line shows that it lands
// ("list @gap", null for nowhere), and the name on the chip that follows the pointer.
function dragOver(ui, path, target, { clientX = 30, clientY = 30, drop = false } = {}) {
  const win = ui.window;
  const handle = tool(ui, path, 'drag');
  // jsdom knows neither PointerEvent nor elementFromPoint: mouse events of the pointer types, and the element under
  // the point is the target
  const pointer = (type, el, x, y) =>
    el.dispatchEvent(new win.MouseEvent(type, { bubbles: true, cancelable: true, button: 0, clientX: x, clientY: y }));
  ui.doc.elementFromPoint = () => target;
  pointer('pointerdown', handle, clientX - 20, clientY - 20);
  pointer('pointermove', target, clientX, clientY);
  const line = ui.q('.camus-dropline');
  const shown = line && !line.hidden ? line.dataset.spot : null;
  const chip = ui.q('.camus-dragchip');
  const result = { shown, chip: chip && ui.text(chip) };
  if (drop) pointer('pointerup', target, clientX, clientY);
  else ui.key(handle, 'Escape');
  return result;
}

test('Dragging an element: before or after another, into a column (an empty one too, also below its end) or out of it; never into itself or where it is', async (t) => {
  const { server, ui } = await editPage(t);
  layOut(ui);
  const el = (path) => wrapper(ui, path);
  const list = (path) => ui.q('[data-camus-elements="' + path + '"]');
  const left = 'fields.elements.2.columns.0.elements';
  const right = 'fields.elements.2.columns.1.elements';
  const cases = [
    // the text at the top: the upper half of the posts is where it is already, the lower half behind them
    ['fields.elements.0', el('fields.elements.1'), 400, 130, null],
    ['fields.elements.0', el('fields.elements.1'), 400, 200, 'fields.elements @2'],
    // the gap between the posts and the columns belongs to the page
    ['fields.elements.0', list('fields.elements'), 400, 230, 'fields.elements @2'],
    ['fields.elements.0', list('fields.elements'), 400, 110, null],
    // into the left column behind its text, into the empty right one, and below the end of either column
    ['fields.elements.0', el(left + '.0'), 100, 330, left + ' @1'],
    ['fields.elements.0', list(right), 500, 260, right + ' @0'],
    ['fields.elements.0', el('fields.elements.2'), 500, 500, right + ' @0'],
    ['fields.elements.0', el('fields.elements.2'), 100, 500, left + ' @1'],
    // between the columns, in the lower half of the columns: behind them
    ['fields.elements.0', el('fields.elements.2'), 400, 600, 'fields.elements @3'],
    // out of the column onto the page
    [left + '.0', el('fields.elements.0'), 400, 10, 'fields.elements @0'],
    // the columns, not into themselves
    ['fields.elements.2', el(left + '.0'), 100, 300, null],
    ['fields.elements.2', list(right), 500, 260, null],
    ['fields.elements.2', el('fields.elements.0'), 400, 10, 'fields.elements @0'],
  ];
  for (const [from, target, x, y, want] of cases)
    assert.equal(dragOver(ui, from, target, { clientX: x, clientY: y }).shown, want, from + ' at ' + x + ',' + y);
  assert.equal(dragOver(ui, left + '.0', el('fields.elements.0')).chip, 'Text', 'the chip names what is dragged');
  // Escape put each one back: nothing of the drag is left, and nothing was sent
  assert.equal(ui.q('.camus-dropline, .camus-dragchip, .camus-dragged'), null);
  assert.ok(!ui.doc.documentElement.classList.contains('camus-dragging'));
  assert.equal(posted(ui).length, 0, 'nothing is sent before something is dropped');

  // dropped into the empty column: the text leaves the page for it
  assert.equal(
    dragOver(ui, 'fields.elements.0', list(right), { clientX: 500, clientY: 260, drop: true }).shown,
    right + ' @0',
  );
  assert.equal(ui.q('.camus-dropline, .camus-dragchip, .camus-dragged'), null, 'the drag is over');
  await reloaded(ui, 0);
  assert.equal(file(server), PAGE, 'the page itself stays as it is until it is saved');
  const saved = await draftOf(server);
  assert.match(
    saved,
    /- elements:\n\s+- \{?\s*type: text,?\s*body: links\s*\}?\n\s+- elements:\n\s+- \{?\s*type: text,?\s*body: eins/,
    saved,
  );
  assert.ok(saved.indexOf('type: article-list') < saved.indexOf('type: columns'), saved);
  assert.equal(posted(ui).length, 1);
});

test('Columns go into a column once: what would nest them deeper cannot be dropped there', async (t) => {
  // the text, columns A (a text left, nothing right), columns B (columns C left, nothing right)
  const page = `type: page
title: Start
fields:
  elements:
    - {type: text, body: eins}
    - type: columns
      layout: "1:1"
      columns:
        - elements: [{type: text, body: links}]
        - elements: []
    - type: columns
      layout: "1:1"
      columns:
        - elements:
            - type: columns
              layout: "1:1"
              columns:
                - elements: []
                - elements: []
        - elements: []
`;
  const { ui } = await editPage(t, { 'sites/blog/start.yaml': page });
  const list = (path) => ui.q('[data-camus-elements="' + path + '"]');
  const intoA = list('fields.elements.1.columns.1.elements');
  const intoC = list('fields.elements.2.columns.0.elements.0.columns.0.elements');
  const takes = (from, target) => dragOver(ui, from, target).shown !== null;
  assert.equal(takes('fields.elements.2', intoA), false, 'B holds columns: not into a column');
  assert.equal(takes('fields.elements.2.columns.0.elements.0', intoA), true, 'C holds none: into a column');
  assert.equal(takes('fields.elements.1', intoC), false, 'A not into a column of nested columns');
  assert.equal(takes('fields.elements.0', intoC), true, 'a text goes anywhere');
  assert.equal(takes('fields.elements.2', wrapper(ui, 'fields.elements.0')), true, 'B on the page: behind the text');
});

test('The arrow keys on the handle move an element up and down, and left and right into the column beside it', async (t) => {
  const { server, ui } = await editPage(t);
  const handle = (path) => tool(ui, path, 'drag');
  assert.equal(handle('fields.elements.0').getAttribute('aria-label'), '„Text“ verschieben (Pfeiltasten)');
  assert.equal(
    handle('fields.elements.0').getAttribute('title'),
    'Zum Verschieben ziehen, oder anklicken und die Pfeiltasten verwenden',
  );
  // where it cannot go nothing happens, and the page does not scroll either
  for (const [path, key] of [
    ['fields.elements.0', 'ArrowUp'],
    ['fields.elements.0', 'ArrowRight'],
    ['fields.elements.2', 'ArrowDown'],
    ['fields.elements.2.columns.0.elements.0', 'ArrowLeft'],
  ]) {
    const down = new ui.window.KeyboardEvent('keydown', { key, bubbles: true, cancelable: true });
    handle(path).dispatchEvent(down);
    assert.ok(down.defaultPrevented, path + ' ' + key);
  }
  await ui.settle();
  assert.equal(posted(ui).length, 0);

  ui.key(handle('fields.elements.2.columns.0.elements.0'), 'ArrowRight');
  await reloaded(ui, 0);
  const saved = await draftOf(server);
  assert.match(saved, /- elements: \[\]\n\s+- elements:\n\s+- \{?\s*type: text,?\s*body: links/, saved);
  assert.equal(
    ui.window.sessionStorage.getItem('camus-focus-handle'),
    'fields.elements.2.columns.1.elements.0',
    'after the reload its handle has the focus again',
  );
});

// The toolbar of an element shows while the pointer is over it (inline.css), which jsdom has no pointer for: shown, as
// under the pointer, its handle can take the focus.
const underPointer = (ui) => ui.style('.camus-el > .camus-eltools { display: flex; }');

test('A click on the handle gives the element to the arrow keys and marks it; Escape lets it go', async (t) => {
  const { ui } = await editPage(t);
  underPointer(ui);
  const handle = tool(ui, 'fields.elements.1', 'drag');
  // pressed and released without moving: no drag, but the focus (Safari gives a button none on a click)
  for (const type of ['pointerdown', 'pointerup'])
    handle.dispatchEvent(new ui.window.MouseEvent(type, { bubbles: true, cancelable: true, button: 0 }));
  assert.equal(ui.doc.activeElement, handle);
  assert.equal(ui.q('.camus-dragchip'), null, 'a click is no drag');
  assert.deepEqual(
    ui.qa('.camus-current').map((w) => w.dataset.camusElement),
    ['fields.elements.1'],
    'the element of the keys is marked',
  );
  tool(ui, 'fields.elements.0', 'drag').focus();
  assert.deepEqual(
    ui.qa('.camus-current').map((w) => w.dataset.camusElement),
    ['fields.elements.0'],
    'only one',
  );
  ui.key(tool(ui, 'fields.elements.0', 'drag'), 'Escape');
  assert.equal(ui.qa('.camus-current').length, 0);
  assert.notEqual(ui.doc.activeElement, tool(ui, 'fields.elements.0', 'drag'));
  await ui.settle();
  assert.equal(posted(ui).length, 0);
});

test('After a move with the keys the handle of the element has the focus, marked as before', async (t) => {
  const path = 'fields.elements.2.columns.0.elements.0';
  const { ui } = await editPage(t, {}, { session: { 'camus-focus-handle': path } });
  await ui.waitFor(() => ui.doc.activeElement === tool(ui, path, 'drag'), 'the focus on the handle');
  assert.ok(wrapper(ui, path).classList.contains('camus-current'));
  assert.equal(ui.window.sessionStorage.getItem('camus-focus-handle'), null, 'used once');
  underPointer(ui);
  tool(ui, 'fields.elements.0', 'drag').focus();
  assert.ok(!wrapper(ui, path).classList.contains('camus-current'), 'from then on the mark follows the focus');
});

test('Settings: a form built from the definition; only changed values are sent', async (t) => {
  const { server, ui } = await editPage(t);
  ui.click(tool(ui, 'fields.elements.1', 'settings'));
  await ui.waitFor(() => ui.q('.camus-settings'), 'settings dialog');
  const dialog = ui.q('.camus-settings');
  assert.match(ui.text(dialog), /Artikelliste – Einstellungen/);
  const labels = ui.qa('label', dialog).map((l) => ui.text(l).replace(/ \*$/, ''));
  assert.deepEqual(labels, [
    'Überschrift',
    'Ordner',
    'Anzahl',
    'Darstellung',
    'Sprungmarke',
    'Hintergrund',
    'Sichtbar ab',
    'Sichtbar bis',
  ]);
  // the dialog starts with what the page has
  const byLabel = (name) =>
    ui.q(
      '#' +
        ui
          .qa('label', dialog)
          .find((l) => ui.text(l).startsWith(name))
          .getAttribute('for'),
      dialog,
    );
  assert.equal(byLabel('Ordner').value, '/posts');
  assert.equal(byLabel('Anzahl').value, '2');
  assert.equal(byLabel('Anzahl').getAttribute('min'), '1');
  assert.equal(byLabel('Anzahl').getAttribute('max'), '50');
  // the folder field suggests the folders of the site
  await ui.waitFor(() => ui.qa('datalist option', dialog).length > 0, 'folder suggestions');
  assert.ok(ui.qa('datalist option', dialog).some((o) => o.value === '/posts'));

  ui.set(byLabel('Anzahl'), '5');
  ui.set(byLabel('Überschrift'), 'Neues');
  ui.set(byLabel('Darstellung'), 'list');
  dialog.dispatchEvent(new ui.window.Event('submit', { bubbles: true, cancelable: true }));
  await reloaded(ui, 0);
  const saved = await draftOf(server);
  assert.match(saved, /limit: 5/);
  assert.match(saved, /title: Neues/);
  assert.match(saved, /layout: list/);
  assert.match(saved, /source: \/posts/, 'what was not changed is untouched');
  assert.equal(posted(ui).length, 1);

  // nothing changed (the dialog starts with what the draft has now): nothing is sent
  const second = await editPageAgain(ui);
  void second;
});

// The settings of the display of an element follow its own below a heading: an anchor, a background left empty
// until chosen, and the times it is shown from and until, each with a calendar, "not set" while empty and a button
// that empties it.
test('Settings: the display of an element, its anchor, background and times', async (t) => {
  const { server, ui } = await editPage(t);
  ui.click(tool(ui, 'fields.elements.0', 'settings'));
  const dialog = await ui.waitFor(() => ui.q('.camus-settings'), 'settings dialog');
  const heading = ui.q('.camus-setgroup', dialog);
  assert.equal(ui.text(heading), 'Anzeige');
  assert.equal(ui.text(ui.q('label', heading.parentElement)), 'Sprungmarke');
  const byLabel = (name) =>
    ui.q(
      '#' +
        ui
          .qa('label', dialog)
          .find((l) => ui.text(l) === name)
          .getAttribute('for'),
      dialog,
    );
  assert.equal(byLabel('Hintergrund').value, '', 'no background until one is chosen');
  assert.equal(byLabel('Sichtbar ab').type, 'datetime-local');
  // an empty time says it is not set (Safari would show the day of today), one that is set is emptied by a button
  const until = byLabel('Sichtbar bis');
  const untilField = until.closest('.camus-date-field');
  const clear = ui.q('button.camus-date-clear', untilField);
  assert.equal(untilField.hasAttribute('data-empty'), true);
  assert.equal(ui.text(ui.q('.camus-date-unset', untilField)), 'nicht gesetzt');
  assert.equal(clear.hidden, true);
  ui.set(until, '2027-02-01T18:00');
  assert.equal(clear.hidden, false);
  ui.click(clear);
  assert.deepEqual([until.value, untilField.hasAttribute('data-empty')], ['', true]);
  ui.set(byLabel('Sprungmarke'), 'welcome');
  ui.set(byLabel('Hintergrund'), 'muted');
  ui.set(byLabel('Sichtbar ab'), '2027-01-01T09:00');
  dialog.dispatchEvent(new ui.window.Event('submit', { bubbles: true, cancelable: true }));
  await reloaded(ui, 0);
  const saved = await draftOf(server);
  assert.match(saved, /anchor: welcome/);
  assert.match(saved, /background: muted/);
  assert.match(saved, /shown_from: "?2027-01-01T09:00"?/);
  assert.doesNotMatch(saved, /shown_until/, 'what was left empty stays out');
});

async function editPageAgain(ui) {
  ui.click(tool(ui, 'fields.elements.1', 'settings'));
  await ui.waitFor(() => ui.q('.camus-settings'), 'settings dialog');
  const before = posted(ui).length;
  ui.q('.camus-settings').dispatchEvent(new ui.window.Event('submit', { bubbles: true, cancelable: true }));
  await new Promise((r) => setTimeout(r, 150));
  assert.equal(posted(ui).length, before, 'submitting an unchanged form sends nothing');
  assert.equal(ui.q('.camus-settings'), null, 'and closes the dialog');
}

test('Changing the layout of columns from the page adds the missing column', async (t) => {
  const { server, ui } = await editPage(t);
  ui.click(tool(ui, 'fields.elements.2', 'settings'));
  await ui.waitFor(() => ui.q('.camus-settings'), 'settings');
  const select = ui.q('.camus-settings select');
  assert.deepEqual(
    ui.qa('option', select).map((o) => o.value),
    ['1:1', '1:1:1', '1:1:1:1', '2:1', '1:2', '3:1', '1:3', '1:2:1'],
  );
  ui.set(select, '1:1:1');
  ui.q('.camus-settings').dispatchEvent(new ui.window.Event('submit', { bubbles: true, cancelable: true }));
  await reloaded(ui, 0);
  assert.equal(((await draftOf(server)).match(/- elements/g) || []).length, 3);
});

test('Typed text goes into the draft first, so the reload after a structural change loses nothing', async (t) => {
  const { server, ui } = await editPage(t);
  ui.type(ui.q('[data-camus-field="fields.elements.0.body"] > p'), 'neuer Text');
  assert.match(ui.text(ui.q('.camus-bar')), /1 ungespeicherte Änderung/);
  ui.click(tool(ui, 'fields.elements.0', 'down'));
  await reloaded(ui, 0);
  const saved = await draftOf(server);
  assert.match(saved, /neuer Text/, 'the typed text went into the draft before the move');
  assert.ok(saved.indexOf('type: article-list') < saved.indexOf('neuer Text'), 'and the move happened:\n' + saved);
  assert.equal(file(server), PAGE, 'neither touched the page');
  // the text began the draft on the page's version, and the move then used the draft's: no conflict
  const patched = ui.state.responses.filter((r) => r.path === '/_camus/api/models/sites/blog/start.yaml');
  assert.deepEqual(
    patched.map((r) => [r.status, r.json.draft]),
    [[200, true]],
  );
  assert.deepEqual(
    posted(ui).map((r) => r.status),
    [200],
  );
});

test('If somebody else saved in the meantime the editor says so instead of overwriting', async (t) => {
  const { server, ui } = await editPage(t);
  server.write('sites/blog/start.yaml', PAGE.replace('eins', 'von jemand anderem'));
  ui.click(tool(ui, 'fields.elements.1', 'delete'));
  await ui.waitFor(() => ui.q('.camus-dialog'), 'confirmation');
  ui.click(ui.byText('.camus-dialog button', 'Löschen'));
  await ui.waitFor(() => /Jemand war schneller/.test(ui.text(ui.doc.body)), 'conflict dialog');
  assert.match(file(server), /type: article-list/, 'nothing was deleted');
  assert.equal(ui.state.navigations.length, 0, 'no reload happened');
});

test('A refusal of the server is shown, not swallowed', async (t) => {
  const { server, ui } = await editPage(t);
  // the editor's own definitions are right, so provoke a refusal by making the file something the endpoint cannot
  // handle
  server.write(
    'sites/blog/start.yaml',
    'type: page\ntitle: Start\nfields:\n  elements:\n    - {type: slideshow}\n    - {type: text, body: x}\n',
  );
  ui.click(tool(ui, 'fields.elements.0', 'down'));
  await ui.waitFor(() => ui.q('.camus-toast.error, .camus-dialog'), 'a message');
  assert.equal(ui.state.navigations.length, 0, 'no reload after a refusal');
});

test('In the "view without editing" mode the page carries neither markers nor the editing script', async (t) => {
  const server = await startServer({ files: { 'sites/blog/start.yaml': PAGE } });
  t.after(() => server.stop());
  const html = await (await fetch(server.base + '/start', { headers: { Cookie: 'camus_edit=0' } })).text();
  assert.ok(!/data-camus-element/.test(html), 'no element markers');
  assert.ok(!/data-camus-elements/.test(html), 'no list markers');
  assert.ok(html.includes('class="el el-columns"'), 'but the elements themselves are there');
  const editable = await (await fetch(server.base + '/start')).text();
  assert.ok(
    /data-camus-element="fields\.elements\.2"/.test(editable) && editable.includes('/_camus/ui/inline.js'),
    'with editing on, the markers and the script are there',
  );
});

test('The settings of a list of pages suggest the types, then the fields with a date of the type chosen', async (t) => {
  const page = 'type: page\ntitle: Start\nfields:\n  elements:\n    - {type: page-list, sort: date, limit: 3}\n';
  const { ui } = await editPage(t, { 'sites/blog/start.yaml': page });
  ui.click(tool(ui, 'fields.elements.0', 'settings'));
  await ui.waitFor(() => ui.q('.camus-settings'), 'settings dialog');
  const dialog = ui.q('.camus-settings');
  const byLabel = (name) => ui.q('#' + ui.byText('label', name, dialog).getAttribute('for'), dialog);
  const suggested = (input) => {
    input.dispatchEvent(new ui.window.Event('focus'));
    return ui.qa('option', ui.doc.getElementById(input.getAttribute('list'))).map((o) => o.value);
  };
  const types = suggested(byLabel('Typ'));
  assert.ok(types.includes('article') && types.includes('event'), 'the types of the site: ' + types);
  ui.set(byLabel('Typ'), 'event');
  const dated = suggested(byLabel('Gelistet bis zum Datum in'));
  assert.ok(dated.includes('start') && dated.includes('end'), 'the fields of an event with a date: ' + dated);
  assert.ok(!dated.includes('location'), 'no field without a date: ' + dated);
});

test('An image is chosen from the media of the site, not typed: the settings dialog has the same picker as the images in the page', async (t) => {
  const page = 'type: page\ntitle: Start\nfields:\n  elements:\n    - {type: image}\n    - {type: text, body: eins}\n';
  const { server, ui } = await editPage(t, { 'sites/blog/start.yaml': page });
  ui.click(tool(ui, 'fields.elements.0', 'settings'));
  await ui.waitFor(() => ui.q('.camus-settings'), 'settings dialog');
  const dialog = ui.q('.camus-settings');
  const pick = ui.q('[data-act=pick-image]', dialog);
  assert.ok(pick, 'a button to choose an image next to the path');
  assert.equal(ui.text(pick), 'Bild wählen');
  assert.equal(ui.qa('[data-act=pick-image]', dialog).length, 1, 'only the image field has one');

  ui.click(pick);
  await ui.waitFor(() => ui.q('.camus-picker .camus-pick'), 'the media picker');
  const choices = ui.qa('.camus-picker .camus-pick').map((b) => b.getAttribute('title'));
  assert.ok(choices.includes('/media/cover-hello.svg'), 'the images of the site: ' + choices);
  // the dialog behind it stays open and is not submitted by the choice
  ui.click(ui.q('.camus-pick[title="/media/cover-hello.svg"]'));
  await ui.waitFor(() => !ui.q('.camus-picker'), 'picker closed');
  assert.ok(ui.q('.camus-settings'), 'the settings dialog is still there');
  const input = ui.q('input[type=text]', ui.q('.camus-pickrow', ui.q('.camus-settings')));
  assert.equal(input.value, 'ref:/media/cover-hello.svg');
  assert.equal(posted(ui).length, 0, 'nothing is sent before "Übernehmen"');

  ui.q('.camus-settings').dispatchEvent(new ui.window.Event('submit', { bubbles: true, cancelable: true }));
  await reloaded(ui, 0);
  assert.match(await draftOf(server), /image: ref:\/media\/cover-hello\.svg/);
});

test('Choosing nothing in the media picker changes nothing; the path can still be typed', async (t) => {
  const page =
    'type: page\ntitle: Start\nfields:\n  elements:\n    - {type: image, image: "ref:/media/cover-hello.svg"}\n';
  const { server, ui } = await editPage(t, { 'sites/blog/start.yaml': page });
  ui.click(tool(ui, 'fields.elements.0', 'settings'));
  await ui.waitFor(() => ui.q('.camus-settings'), 'settings dialog');
  const input = ui.q('.camus-pickrow input');
  assert.equal(input.value, 'ref:/media/cover-hello.svg', 'the dialog starts with the current image');
  ui.click(ui.q('[data-act=pick-image]'));
  await ui.waitFor(() => ui.q('.camus-picker'), 'picker');
  // the picker's own dialog, not the settings dialog behind it
  ui.click(ui.byText('button', 'Abbrechen', ui.q('.camus-dialog.wide')));
  await ui.waitFor(() => !ui.q('.camus-picker'), 'picker closed');
  assert.ok(ui.q('.camus-settings'), 'the settings dialog is still open');
  assert.equal(input.value, 'ref:/media/cover-hello.svg', 'cancelled: unchanged');
  ui.set(input, 'ref:/media/cover-media.svg');
  ui.q('.camus-settings').dispatchEvent(new ui.window.Event('submit', { bubbles: true, cancelable: true }));
  await reloaded(ui, 0);
  assert.match(await draftOf(server), /cover-media\.svg/);
});

// ---- The draft ------------------------------------------------------------------------------------

// Begins a draft before the page is opened, as the user who opens it: a new text element on top.
async function beginDraft(server) {
  const res = await server.api('POST', '/elements', {
    path: '/sites/blog/start.yaml',
    list: 'fields.elements',
    op: 'insert',
    index: 0,
    draft: true,
    element: { type: 'text', body: 'aus dem Entwurf' },
  });
  assert.equal(res.status, 200, res.text);
}
const hasDraft = async (server) =>
  (await server.api('GET', '/models/sites/blog/start.yaml?draft=1')).json.draft === true;

test('A page with a draft shows it, says so, and switches to the saved page with the typed text kept in the draft', async (t) => {
  const { server, ui } = await editPage(t, {}, { before: beginDraft });
  assert.match(ui.text(wrapper(ui, 'fields.elements.0')), /aus dem Entwurf/, 'the page shows the draft');
  assert.match(ui.text(ui.q('.camus-status')), /Entwurf, noch nicht gespeichert/);
  assert.ok(ui.q('.camus-bar').classList.contains('dirty'));
  assert.equal(ui.q('.camus-bar button.primary').disabled, false, 'the draft can be saved without further changes');
  assert.deepEqual(
    ui.qa('.camus-version button').map((b) => [ui.text(b), b.getAttribute('aria-pressed')]),
    [
      ['Entwurf', 'true'],
      ['Gespeichert', 'false'],
    ],
  );
  assert.equal(ui.q('.camus-version').getAttribute('role'), 'group');

  ui.type(ui.q('[data-camus-field="fields.elements.1.body"] > p'), 'getippt');
  ui.click(ui.q('[data-act=show-saved]'));
  await reloaded(ui, 0);
  assert.match(await draftOf(server), /body: getippt/, 'what was typed went into the draft first');
  assert.equal(file(server), PAGE, 'the page stays as it is');
});

test('The saved page beside a draft is only there to look at', async (t) => {
  const { ui } = await editPage(t, {}, { before: beginDraft, url: '/start?camus-draft=off' });
  assert.doesNotMatch(ui.text(ui.doc.body), /aus dem Entwurf/, 'the page as it is saved');
  assert.match(ui.text(ui.q('.camus-status')), /Die gespeicherte Seite – dein Entwurf bleibt unverändert/);
  assert.equal(ui.qa('[contenteditable]').length, 0, 'nothing is editable');
  assert.equal(ui.qa('.camus-eltools, .camus-eladd').length, 0, 'no element toolbars');
  assert.equal(ui.q('.camus-bar button.primary'), null, 'nothing to save here');
  assert.deepEqual(
    ui.qa('.camus-version button').map((b) => b.getAttribute('aria-pressed')),
    ['false', 'true'],
  );
  ui.click(ui.q('[data-act=show-draft]'));
  await reloaded(ui, 0);
});

test('Typed text goes into the draft by itself, a moment after typing or when the field is left; Save then makes it the page', async (t) => {
  const { server, ui } = await editPage(t);
  assert.equal(ui.q('.camus-version'), null, 'no draft yet, nothing to switch to');
  const text = ui.q('[data-camus-field="fields.elements.0.body"] > p');
  ui.type(text, 'von allein im Entwurf');
  assert.match(ui.text(ui.q('.camus-status')), /1 ungespeicherte Änderung/, 'right after typing it waits');
  await ui.waitFor(
    async () =>
      /body: von allein im Entwurf/.test((await server.api('GET', '/models/sites/blog/start.yaml?draft=1')).json.yaml),
    'in the draft after the pause',
  );
  assert.equal(file(server), PAGE, 'the page stays as it is');
  await ui.waitFor(() => /Entwurf, noch nicht gespeichert/.test(ui.text(ui.q('.camus-status'))), 'the bar says so');
  assert.deepEqual(
    ui.qa('.camus-version button').map((b) => ui.text(b)),
    ['Entwurf', 'Gespeichert'],
    'and offers the saved page beside it',
  );
  // leaving the field sends at once
  const title = ui.q('[data-camus-field="title"]');
  ui.type(title, 'Neuer Titel');
  title.dispatchEvent(new ui.window.FocusEvent('blur'));
  await ui.waitFor(async () => /title: Neuer Titel/.test(await draftOf(server)), 'in the draft when the field is left');
  ui.click(ui.q('.camus-bar button.primary'));
  await ui.waitFor(() => /title: Neuer Titel/.test(file(server)), 'saved');
  assert.match(file(server), /body: von allein im Entwurf/);
  assert.equal(await hasDraft(server), false, 'the draft is gone');
  assert.equal(ui.q('.camus-version'), null);
});

test('Save makes the draft the page, together with what was typed last', async (t) => {
  const { server, ui } = await editPage(t, {}, { before: beginDraft });
  ui.type(ui.q('[data-camus-field="fields.elements.1.body"] > p'), 'zuletzt getippt');
  ui.click(ui.q('.camus-bar button.primary'));
  await ui.waitFor(() => /Gespeichert/.test(ui.text(ui.q('.camus-status'))), 'saved');
  const saved = file(server);
  assert.match(saved, /body: aus dem Entwurf/);
  assert.match(saved, /body: zuletzt getippt/);
  assert.equal(await hasDraft(server), false, 'the draft is gone');
  const calls = ui.state.responses.filter((r) => /\/(models\/sites\/blog\/start\.yaml|drafts\/save)$/.test(r.path));
  assert.deepEqual(
    calls.map((r) => [r.path, r.status]),
    [
      ['/_camus/api/models/sites/blog/start.yaml', 200],
      ['/_camus/api/drafts/save', 200],
    ],
    'the text into the draft, then the draft into the page',
  );
});

test('Discard throws the draft away after asking; the page stays as it was', async (t) => {
  const { server, ui } = await editPage(t, {}, { before: beginDraft });
  ui.click(ui.byText('.camus-bar button', 'Verwerfen'));
  await ui.waitFor(() => ui.q('.camus-dialog'), 'confirmation');
  assert.match(ui.text(ui.q('.camus-dialog')), /Entwurf verwerfen\?/);
  ui.click(ui.byText('.camus-dialog button', 'Abbrechen'));
  assert.equal(await hasDraft(server), true, 'declined: the draft stays');
  ui.click(ui.byText('.camus-bar button', 'Verwerfen'));
  await ui.waitFor(() => ui.q('.camus-dialog'), 'confirmation');
  ui.click(ui.byText('.camus-dialog button', 'Verwerfen'));
  await reloaded(ui, 0);
  assert.equal(await hasDraft(server), false);
  assert.equal(file(server), PAGE);
});

test('A page somebody saved since the draft began is not replaced unasked', async (t) => {
  const other = PAGE.replace('title: Start', 'title: Von Ben');
  const { server, ui } = await editPage(
    t,
    {},
    {
      before: async (s) => {
        await beginDraft(s);
        s.write('sites/blog/start.yaml', other);
      },
    },
  );
  assert.match(ui.text(ui.q('.camus-status')), /Entwurf – die Seite wurde inzwischen gespeichert/);
  ui.click(ui.q('.camus-bar button.primary'));
  await ui.waitFor(
    () => ui.q('.camus-dialog') && /Die Seite hat sich geändert/.test(ui.text(ui.q('.camus-dialog'))),
    'conflict dialog',
  );
  assert.deepEqual(
    ui.qa('.camus-dialog button').map((b) => ui.text(b)),
    ['Abbrechen', 'Gespeicherte Seite ansehen', 'Entwurf trotzdem speichern', 'Zusammenführen'],
  );
  assert.equal(file(server), other, 'nothing replaced yet');
  ui.click(ui.byText('.camus-dialog button', 'Entwurf trotzdem speichern'));
  await ui.waitFor(() => /aus dem Entwurf/.test(file(server)), 'saved anyway');
  assert.doesNotMatch(file(server), /Von Ben/);
});

test('A draft is merged with what somebody saved since it began, and saved', async (t) => {
  const other = PAGE.replace('title: Start', 'title: Von Ben');
  const { server, ui } = await editPage(
    t,
    {},
    {
      before: async (s) => {
        await beginDraft(s);
        s.write('sites/blog/start.yaml', other);
      },
    },
  );
  ui.click(ui.q('.camus-bar button.primary'));
  await ui.waitFor(
    () => ui.q('.camus-dialog') && /Die Seite hat sich geändert/.test(ui.text(ui.q('.camus-dialog'))),
    'conflict dialog',
  );
  ui.click(ui.byText('.camus-dialog button', 'Zusammenführen'));
  await ui.waitFor(() => /aus dem Entwurf/.test(file(server)), 'merged and saved');
  assert.match(file(server), /title: Von Ben/, 'what Ben saved stays');
  await ui.waitFor(() => ui.text(ui.q('.camus-status')) === 'Gespeichert', 'saved');
  assert.equal(await hasDraft(server), false);
});

test('Where the draft and the saved page changed the same field, merging in the page leads to the editor', async (t) => {
  const { ui } = await editPage(
    t,
    {},
    {
      before: async (started) => {
        const res = await started.api('PATCH', '/models/sites/blog/start.yaml', {
          draft: true,
          set: [{ path: 'title', value: 'Im Entwurf' }],
        });
        assert.equal(res.status, 200, res.text);
        started.write('sites/blog/start.yaml', PAGE.replace('title: Start', 'title: Von Ben'));
      },
    },
  );
  ui.click(ui.q('.camus-bar button.primary'));
  await ui.waitFor(
    () => ui.q('.camus-dialog') && /Die Seite hat sich geändert/.test(ui.text(ui.q('.camus-dialog'))),
    'conflict dialog',
  );
  ui.click(ui.byText('.camus-dialog button', 'Zusammenführen'));
  await ui.waitFor(
    () => ui.q('.camus-dialog') && /Beide haben dasselbe geändert/.test(ui.text(ui.q('.camus-dialog'))),
    'the question',
  );
  assert.match(ui.text(ui.q('.camus-dialog')), /ein Feld verschieden geändert: Wähle im Editor/);
  assert.ok(ui.byText('.camus-dialog button', 'Editor öffnen'));
});

test('Without editing the page shows the draft too, with a switch to the saved page; editing always opens the draft', async (t) => {
  const server = await startServer({ files: { 'sites/blog/start.yaml': PAGE } });
  await beginDraft(server);
  const open = async (to) => {
    const ui = await openUI(server, '', {
      url: '/_camus/edit?mode=off&to=' + encodeURIComponent(to),
      ready: '.camus-pill',
    });
    ui.closeAfter(t);
    return ui;
  };
  t.after(() => server.stop());

  const ui = await open('/start');
  assert.match(ui.text(ui.doc.body), /aus dem Entwurf/, 'the draft, as it would look');
  assert.equal(ui.qa('[contenteditable], [data-camus-field], .camus-bar, .camus-eltools').length, 0, 'nothing to edit');
  const corner = ui.q('.camus-corner');
  assert.ok(corner && corner.contains(ui.q('.camus-pill')), 'the button and the switch share the corner');
  assert.deepEqual(
    ui.qa('.camus-version button', corner).map((b) => [ui.text(b), b.getAttribute('aria-pressed')]),
    [
      ['Entwurf', 'true'],
      ['Gespeichert', 'false'],
    ],
  );
  assert.equal(ui.text(ui.q('.camus-pill')), 'Bearbeiten');
  assert.equal(ui.q('.camus-pill').title, 'Du hast einen Entwurf dieser Seite, der noch nicht gespeichert ist');
  ui.click(ui.q('[data-act=show-draft]'));
  ui.click(ui.q('[data-act=show-saved]'));
  await ui.waitFor(() => ui.state.navigations.length === 1, 'to the saved page (the pressed one does nothing)');

  const saved = await open('/start?camus-draft=off');
  assert.doesNotMatch(saved.text(saved.doc.body), /aus dem Entwurf/, 'the saved page');
  assert.deepEqual(
    saved.qa('.camus-version button').map((b) => b.getAttribute('aria-pressed')),
    ['false', 'true'],
  );
  assert.equal(
    saved.q('.camus-pill').getAttribute('href'),
    '/_camus/edit?mode=on&to=%2Fstart',
    'editing works on the draft',
  );
});

test('Switching between the draft and the saved page keeps the place on the page', async (t) => {
  const { server, ui } = await editPage(t, {}, { before: beginDraft });
  Object.defineProperty(ui.window, 'scrollY', { value: 1234, configurable: true });
  ui.click(ui.q('[data-act=show-saved]'));
  await reloaded(ui, 0);
  const place = JSON.parse(ui.window.sessionStorage.getItem('camus-place'));
  assert.equal(place.path, '/start');
  assert.equal(place.y, 1234);

  // the next page at that address goes back there, once; a place left by another page or long ago is ignored
  const open = async (url, session) => {
    const next = await openUI(server, '', {
      url,
      ready: '.camus-bar, .camus-pill',
      session: { 'camus-place': JSON.stringify(session) },
    });
    next.closeAfter(t);
    return next;
  };
  const saved = await open('/start?camus-draft=off', { ...place, at: Date.now() });
  assert.deepEqual(saved.state.scrolls, [1234]);
  assert.equal(saved.window.sessionStorage.getItem('camus-place'), null, 'used once');
  const viewOnly = await open('/_camus/edit?mode=off&to=%2Fstart', { ...place, y: 640, at: Date.now() });
  assert.deepEqual(viewOnly.state.scrolls, [640], 'without editing as well');
  assert.deepEqual((await open('/start', { ...place, path: '/anders', at: Date.now() })).state.scrolls, []);
  assert.deepEqual((await open('/start', { ...place, at: Date.now() - 60000 })).state.scrolls, []);
});

test('Switching between editing and the view keeps the place on the page, both ways', async (t) => {
  const { server, ui } = await editPage(t);
  Object.defineProperty(ui.window, 'scrollY', { value: 900, configurable: true });
  ui.click(ui.byText('.camus-bar button', 'Ansicht ohne Bearbeiten'));
  await ui.waitFor(() => ui.state.navigations.length === 1, 'to the view');
  const place = JSON.parse(ui.window.sessionStorage.getItem('camus-place'));
  assert.equal(place.path, '/start');
  assert.equal(place.y, 900);

  const view = await openUI(server, '', {
    url: '/_camus/edit?mode=off&to=%2Fstart',
    ready: '.camus-pill',
    session: { 'camus-place': JSON.stringify(place) },
  });
  view.closeAfter(t);
  assert.deepEqual(view.state.scrolls, [900], 'the view opens at the same place');
  Object.defineProperty(view.window, 'scrollY', { value: 700, configurable: true });
  view.click(view.q('.camus-pill'));
  const back = JSON.parse(view.window.sessionStorage.getItem('camus-place'));
  assert.equal(back.path, '/start');
  assert.equal(back.y, 700, 'and back to editing from where the view is');
});

// The place is marked by the first content from the top of the window. A fixed or sticky header is at the top wherever
// the page is: its logo once marked the place, and every switch went back to the top of the page. jsdom lays nothing
// out, so the geometry is given.
test('The place on the page is marked by its content, never by a fixed or sticky header', async (t) => {
  const { ui } = await editPage(t);
  const header = ui.q('header');
  header.style.position = 'sticky';
  const box = (top, height) => () => ({
    top,
    bottom: top + height,
    height,
    left: 0,
    right: 800,
    width: 800,
    x: 0,
    y: top,
  });
  const inHeader = ui.qa('a, li, p, img, h1, h2, span', header);
  assert.ok(inHeader.length, 'the header holds content');
  for (const el of inHeader) el.getBoundingClientRect = box(10, 30);
  const text = ui
    .qa('main p')
    .find(
      (p) => p.textContent.trim() && !p.closest('.camus-bar, .camus-tools, .camus-add, .camus-eltools, .camus-eladd'),
    );
  text.getBoundingClientRect = box(-20, 60);
  Object.defineProperty(ui.window, 'scrollY', { value: 900, configurable: true });
  ui.click(ui.byText('.camus-bar button', 'Ansicht ohne Bearbeiten'));
  await ui.waitFor(() => ui.state.navigations.length === 1, 'to the view');
  const place = JSON.parse(ui.window.sessionStorage.getItem('camus-place'));
  assert.deepEqual(place.anchor, {
    tag: 'p',
    text: text.textContent.replace(/\s+/g, ' ').trim().slice(0, 120),
    top: -20,
  });
});

// jsdom lays nothing out, so the geometry is given: the toolbar of a block is 345 × 38, the toolbar of the element sits
// at its top right.
test('The toolbar of a block never lies on the toolbar of its element: where they would meet it moves up above it', async (t) => {
  const { ui } = await editPage(t);
  const win = ui.window;
  const elementTools = ui.q(':scope > .camus-eltools', wrapper(ui, 'fields.elements.0'));
  const block = ui.q('.camus-blocks > p', wrapper(ui, 'fields.elements.0'));
  const rect = (left, top, width, height) => ({
    left,
    top,
    width,
    height,
    right: left + width,
    bottom: top + height,
    x: left,
    y: top,
  });
  let elementToolsAt = rect(180, 100, 175, 32); // a narrow column or a phone: right above the block's text
  Object.defineProperty(win.HTMLElement.prototype, 'offsetHeight', {
    configurable: true,
    get() {
      return this.classList.contains('camus-tools') ? 38 : 0;
    },
  });
  Object.defineProperty(win.HTMLElement.prototype, 'offsetWidth', {
    configurable: true,
    get() {
      return this.classList.contains('camus-tools') ? 345 : 0;
    },
  });
  win.HTMLElement.prototype.getBoundingClientRect = function () {
    if (this === block) return rect(16, 140, 344, 60);
    return this === elementTools ? elementToolsAt : rect(0, 0, 0, 0);
  };

  block.focus();
  const toolbar = ui.q('.camus-tools:not([hidden])');
  assert.equal(
    toolbar.style.top,
    '58px',
    'above the toolbar of the element (100 - 38 - 4), not on it (140 - 38 - 8 = 94)',
  );
  assert.equal(toolbar.style.left, '16px');

  // a wide element: its toolbar is far to the right, so the toolbar of the block stays right above the block
  elementToolsAt = rect(600, 100, 175, 32);
  block.blur();
  block.focus();
  assert.equal(toolbar.style.top, '94px');
});

// ---- The page as on another device ----------------------------------------------------------------

test('The page shows as on a tablet or a phone in a frame of that size, edited there with its bar below the frame', async (t) => {
  const { server, ui } = await editPage(t);
  const devices = ui.q('.camus-bar .camus-devices');
  assert.equal(devices.getAttribute('role'), 'group');
  assert.deepEqual(
    ui.qa('button', devices).map((b) => [b.getAttribute('aria-label'), b.getAttribute('aria-pressed')]),
    [
      ['Desktop', 'true'],
      ['Tablet', 'false'],
      ['Smartphone', 'false'],
    ],
  );
  assert.equal(ui.q('[data-device=phone]', devices).title, 'Smartphone (390 × 844)');

  // what is typed goes into the draft first: the frame loads the page from it
  ui.type(ui.q('[data-camus-field="fields.elements.0.body"] > p'), 'getippt');
  ui.click(ui.q('[data-device=phone]', devices));
  const view = await ui.waitFor(() => ui.q('.camus-devview'), 'the device view');
  assert.match(await draftOf(server), /body: getippt/);
  assert.equal(view.getAttribute('role'), 'dialog');
  const frame = ui.q('iframe', view);
  assert.equal(frame.name, 'camus-device');
  assert.equal(frame.getAttribute('src'), '/start');
  assert.equal(frame.style.width, '390px', 'the width of the phone');

  // in the frame the page is edited as in the window; its bar stands below the frame, outside the page, with the
  // switch of the devices and the size in it
  const inner = () => frame.contentWindow;
  const bar = await ui.waitFor(() => ui.q('.camus-devview > .camus-bar'), 'the bar of the frame below it');
  assert.equal(inner().Camus.inline.framed, true);
  assert.equal(inner().document.querySelector('.camus-bar, .camus-devices'), null, 'nothing of it in the page');
  assert.ok(inner().document.documentElement.classList.contains('camus-docked'));
  assert.ok(ui.q('.camus-devfoot').hidden, 'the switch alone gives way to the bar');
  assert.match(ui.text(ui.q('.camus-devsize', bar)), /^390 × \d+$/);
  assert.equal(ui.doc.activeElement, ui.q('[data-device=phone]', bar));
  assert.match(inner().document.querySelector('[data-camus-field="fields.elements.0.body"]').textContent, /getippt/);
  assert.match(ui.text(ui.q('.camus-status', bar)), /Entwurf, noch nicht gespeichert/, 'the bar of the frame');

  // another device: the same frame, another size
  const shown = inner();
  ui.click(ui.q('[data-device=tablet]', bar));
  assert.equal(frame.style.width, '768px');
  assert.deepEqual(
    ui.qa('[data-device]', bar).map((b) => b.getAttribute('aria-pressed')),
    ['false', 'true', 'false'],
  );
  assert.equal(inner(), shown, 'not loaded again');

  // Escape (or Desktop): what is typed in the frame goes into the draft, and the window loads the page the frame shows
  const p = inner().document.querySelector('[data-camus-field="fields.elements.0.body"] > p');
  p.textContent = 'im Rahmen';
  p.dispatchEvent(new (inner().Event)('input', { bubbles: true }));
  ui.doc.dispatchEvent(new ui.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  await ui.waitFor(() => ui.state.navigations.length === 1, 'the page loads in the window again');
  assert.match(await draftOf(server), /body: im Rahmen/);
});

test('Without editing the switch of the devices stands beside the button, also without a draft and below the frame', async (t) => {
  const server = await startServer({ files: { 'sites/blog/start.yaml': PAGE } });
  const ui = await openUI(server, '', { url: '/_camus/edit?mode=off&to=%2Fstart', ready: '.camus-pill' });
  ui.closeAfter(t, { server });
  const corner = ui.q('.camus-corner');
  assert.ok(corner.contains(ui.q('.camus-pill')));
  assert.equal(ui.q('.camus-version'), null, 'no draft');
  assert.equal(ui.qa('.camus-devices [data-device]', corner).length, 3);
  ui.click(ui.q('[data-device=phone]', corner));
  const frame = await ui.waitFor(() => ui.q('.camus-devview iframe'), 'the device view');
  // the button of the page in the frame stands below the frame, and turns editing on in the frame
  const below = await ui.waitFor(() => ui.q('.camus-devview > .camus-corner'), 'the button of the frame below it');
  assert.equal(frame.contentWindow.document.querySelector('.camus-pill, .camus-devices'), null, 'none in the page');
  assert.equal(ui.q('.camus-pill', below).target, 'camus-device');
  assert.equal(ui.qa('.camus-devices [data-device]', below).length, 3);
  ui.click(ui.q('[data-device=desktop]', below));
  await ui.waitFor(() => ui.state.navigations.length === 1, 'the page loads in the window again');
});

// Two patterns of the blog: one synced, one copied into the pages that insert it.
const BLOG_PATTERNS = {
  'sites/blog/_patterns/opening-hours.yaml':
    'type: pattern\ntitle: Opening hours\nfields:\n  synced: true\n  elements:\n    - {type: text, body: Open every day.}\n',
  'sites/blog/_patterns/greeting.yaml':
    'type: pattern\ntitle: Greeting\nfields:\n  synced: false\n  elements:\n    - {type: text, body: Hello.}\n    - {type: divider}\n',
};

test('Patterns in the page: the dialog inserts a synced one as the element that shows it, and copies one that is not', async (t) => {
  const { server, ui } = await editPage(t, BLOG_PATTERNS);
  const dialog = await ui.openElements(tool(ui, 'fields.elements.0', 'insert'));
  const patterns = ui.qa('.camus-elpick-group', dialog).at(-1);
  assert.equal(ui.text(ui.q('h3', patterns)), 'Muster', 'the patterns come last, under a heading of their own');
  assert.deepEqual(
    ui.qa('.camus-elpick-name', patterns).map((name) => ui.text(name)),
    ['Greeting', 'Opening hours'],
  );
  assert.equal(ui.q('[data-type=pattern]', dialog), null, 'the element comes with the patterns');
  ui.click(ui.q('[data-pattern="/_patterns/opening-hours"]', dialog));
  await reloaded(ui, 0);
  let saved = await draftOf(server);
  assert.match(saved, /- type: pattern\n\s+pattern:\n\s+- ref:\/_patterns\/opening-hours\n/);
  assert.ok(saved.indexOf('body: eins') < saved.indexOf('type: pattern'), saved);
  assert.ok(!/Open every day/.test(saved), 'the elements stay in the pattern');

  await ui.addElement(tool(ui, 'fields.elements.0', 'insert'), 'pattern:/_patterns/greeting');
  await reloaded(ui, 1);
  saved = await draftOf(server);
  assert.ok(
    saved.indexOf('body: eins') < saved.indexOf('body: Hello.') &&
      saved.indexOf('body: Hello.') < saved.indexOf('type: divider') &&
      saved.indexOf('type: divider') < saved.indexOf('type: pattern'),
    'a copy of both elements behind the first:\n' + saved,
  );
});

test('A pattern in the page is named above its elements, which are no fields of the page; its toolbar opens it and detaches it, another element is saved as one', async (t) => {
  const page = PAGE.replace(
    '    - {type: article-list, source: /posts, limit: 2}\n',
    '    - {type: pattern, pattern: ["ref:/_patterns/opening-hours"]}\n',
  );
  const { server, ui } = await editPage(t, { ...BLOG_PATTERNS, 'sites/blog/start.yaml': page });
  const shown = wrapper(ui, 'fields.elements.1');
  assert.equal(shown.dataset.camusElementType, 'pattern');
  assert.equal(
    ui.text(ui.q('.camus-patternmark', shown)),
    'Muster „Opening hours“: wird im Muster geändert, für jede Seite, die es zeigt',
  );
  assert.match(ui.text(shown), /Open every day\./);
  assert.equal(ui.q('[data-camus-field], [data-camus-element]', shown), null, 'changed in the pattern, not here');
  assert.equal(
    tool(ui, 'fields.elements.1', 'edit-pattern').getAttribute('href'),
    '/_camus/ui/#/edit/sites/blog/_patterns/opening-hours.yaml',
  );
  assert.equal(tool(ui, 'fields.elements.1', 'save-pattern'), null);

  ui.click(tool(ui, 'fields.elements.1', 'detach-pattern'));
  await reloaded(ui, 0);
  let saved = await draftOf(server);
  assert.match(saved, /body: Open every day\./);
  assert.ok(!/_patterns/.test(saved), 'a copy of its elements in its place:\n' + saved);

  ui.click(tool(ui, 'fields.elements.0', 'save-pattern'));
  const dialog = await ui.waitFor(() => ui.q('.camus-dialog[aria-label="Als Muster speichern"]'), 'the dialog');
  const name = ui.q('#camus-pattern-title', dialog);
  assert.equal(name.value, 'eins', 'it suggests the text of the element');
  name.value = 'Intro';
  assert.ok(ui.q('#camus-pattern-synced', dialog).checked, 'synced, unless the editor says otherwise');
  ui.click(ui.byText('button', 'Speichern', dialog));
  await reloaded(ui, 1);
  const pattern = server.read('sites/blog/_patterns/intro.yaml');
  assert.match(pattern, /^type: pattern\ntitle: Intro\n/);
  assert.match(pattern, /body: eins/);
  saved = await draftOf(server);
  assert.match(saved, /- type: pattern\n\s+pattern:\n\s+- ref:\/_patterns\/intro\n/);
  assert.ok(!/body: eins/.test(saved), 'the pattern took the place of the element:\n' + saved);
});
