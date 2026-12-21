'use strict';
// Content elements in the form editor: adding, configuring, moving and deleting, columns, and what must survive saving.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const PAGE = 'type: page\ntitle: Start\nfields:\n  body: Hallo\n';

async function session(t, files, hash = '#/edit/sites/demo/start.yaml') {
  const server = await startServer({ files: { 'sites/demo/start.yaml': PAGE, ...files } });
  t.after(() => server.stop());
  const ui = await openUI(server, hash, { ready: '[data-view=editor], .section' });
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q('.elements-editor'), 'the elements editor');
  return { server, ui };
}

const elementsOf = (ui, scope) => ui.qa(':scope > .el-card', scope || ui.q('.elements-editor'));
// adds an element of the type at the end of the list (an .elements-editor), through the dialog of its button
const addTo = (ui, editor, type) => ui.addElement(ui.q(':scope > .el-add [data-act=add-element]', editor), type);
const field = (card, name) =>
  card.querySelector(
    ':scope > .el-body [data-field=' +
      name +
      '] input, :scope > .el-body [data-field=' +
      name +
      '] textarea, :scope > .el-body [data-field=' +
      name +
      '] select, :scope > .el-body [data-field=' +
      name +
      '] .block-field',
  );
// Saving is done when the page says "Gespeichert" and no longer "Ungespeicherte Änderungen": an old toast proves
// nothing.
const status = (ui) => ui.text(ui.q('.page-head .chip'));
const save = async (ui) => {
  await ui.waitFor(() => status(ui) === 'Entwurf, noch nicht gespeichert', 'something to save');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => status(ui) === 'Gespeichert', 'saved');
};

test('A page offers content elements; the list starts empty and is left out of the file until something is added', async (t) => {
  const { server, ui } = await session(t);
  const section = ui.q('.elements-editor').closest('.schema-field, .elements-section');
  assert.match(ui.text(section), /Inhaltselemente/);
  assert.match(ui.text(ui.q('.el-empty', section)), /Noch keine Elemente/);
  // the field is shown once: the page has a schema with an "elements" field, and the other editors skip it (the other
  // list of elements is the sidebar, an area that the demo site's extension Demo gives pages)
  assert.deepEqual(
    ui.qa('.elements-editor[data-depth="0"]').map((e) => e.closest('.schema-field').dataset.field),
    ['elements', 'sidebar'],
  );
  // the button opens a dialog that shows the elements under the categories of the site, the core elements in a fixed
  // order, then those of the site's extensions by their names (the demo site uses Club and Demo: job-list, team-list),
  // with their titles, and last the patterns of the site
  const dialog = await ui.openElements(ui.q('[data-act=add-element]', section));
  assert.equal(dialog.getAttribute('role'), 'dialog');
  assert.equal(dialog.getAttribute('aria-modal'), 'true');
  assert.equal(ui.text(ui.q('#' + dialog.getAttribute('aria-labelledby'))), 'Element hinzufügen');
  assert.equal(ui.doc.activeElement, ui.q('.camus-elpick-search', dialog), 'the search has the focus');
  const shown = () =>
    ui
      .qa('.camus-elpick-group:not([hidden])', dialog)
      .map((group) => [
        ui.text(ui.q('h3', group)),
        ...ui.qa('li:not([hidden]) .camus-elpick-name', group).map((name) => ui.text(name)),
      ]);
  assert.deepEqual(shown(), [
    ['Text', 'Text', 'Zitat', 'Hinweis', 'Reiter', 'Fragen und Antworten', 'Trenner'],
    [
      'Medien und Dateien',
      'Bild',
      'Bild und Text',
      'Galerie',
      'Video',
      'Audio',
      'Video von YouTube oder Vimeo',
      'Karte',
      'Downloads',
    ],
    ['Hervorheben', 'Bühne', 'Karten', 'Person', 'Kennzahlen', 'Button'],
    ['Listen', 'Artikelliste', 'Eventliste', 'Seitenliste', 'Stellenliste', 'Team'],
    ['Formulare', 'Formular', 'E-Mail-Abo'],
    ['Aufbau', 'Spalten'],
    ['Muster', 'Try it yourself'],
  ]);
  // a tile shows the title and the description of the element, which name it
  const video = ui.q('[data-type=video]', dialog);
  assert.match(ui.text(video), /^Video Eine Videodatei/);
  assert.equal(video.getAttribute('title'), ui.text(ui.q('.camus-elpick-text', video)), 'the description whole');

  // the search filters as it is typed, by title, description and category, each word on its own, without regard to
  // case and accents, and says how many it found
  const search = ui.q('.camus-elpick-search', dialog);
  ui.set(search, 'BUHNE');
  assert.deepEqual(shown(), [['Hervorheben', 'Bühne']]);
  assert.equal(ui.text(ui.q('[role=status]', dialog)), '1 Element');
  ui.set(search, 'liste team');
  assert.deepEqual(shown(), [['Listen', 'Team']], 'the category is searched too');
  ui.set(search, 'nothing like it');
  assert.deepEqual(shown(), []);
  assert.ok(!ui.q('.camus-elpick-none', dialog).hidden, 'it says that nothing matches');
  ui.set(search, '');
  assert.equal(shown().length, 7, 'an empty search shows everything again');
  ui.key(search, 'Escape');
  assert.equal(ui.q('.camus-elpicker'), null, 'Escape closes the dialog');
  assert.ok(!/elements/.test(server.read('sites/demo/start.yaml')), 'nothing was written');
});

test('Other types do not offer content elements, but a page that has them does, whatever its type', async (t) => {
  // an event has no field "elements" (pages and articles do)
  const server = await startServer({
    files: {
      'sites/demo/concert.yaml': 'type: event\ntitle: A\nfields:\n  teaser: t\n',
      'sites/demo/with.yaml': 'type: event\ntitle: B\nfields:\n  elements:\n    - {type: text, body: x}\n',
    },
  });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/edit/sites/demo/concert.yaml');
  t.after(() => ui.close());
  await ui.waitFor(() => ui.q('.section'), 'form');
  assert.equal(ui.q('.elements-section'), null, 'an event without elements has no elements editor');
  await ui.go('#/edit/sites/demo/with.yaml');
  const editor = await ui.waitFor(
    () => ui.q('.elements-section .elements-editor'),
    'the elements editor appears for a page that already has elements',
  );
  assert.equal(elementsOf(ui, editor).length, 1);
});

test('Add, configure, move and delete elements; the saved file holds exactly what the editor shows', async (t) => {
  const { server, ui } = await session(t);
  const root = ui.q('.elements-editor');
  await addTo(ui, root, 'text');
  await addTo(ui, root, 'article-list');
  await addTo(ui, root, 'event-list');
  assert.deepEqual(
    elementsOf(ui).map((c) => c.dataset.type),
    ['text', 'article-list', 'event-list'],
  );

  // new elements come with the defaults of their definition
  const [text, posts, events] = elementsOf(ui);
  assert.equal(field(posts, 'source').value, '/posts');
  assert.equal(field(posts, 'limit').value, '3');
  assert.equal(field(posts, 'layout').value, 'cards');
  assert.equal(field(events, 'source').value, '/events');
  assert.equal(field(events, 'phase').value, 'upcoming');
  // a required field that is still empty says so
  assert.match(ui.text(text.querySelector('.field-problem')), /Pflichtfeld/);

  ui.set(field(text, 'body'), '## Willkommen\n\nEin Absatz.');
  assert.equal(text.querySelector('.field-problem').hidden, true);
  assert.match(ui.text(text.querySelector('.el-summary')), /Willkommen/, 'the collapsed summary follows the content');
  ui.set(field(posts, 'title'), 'Neues');
  ui.set(field(posts, 'source'), '/news');
  ui.set(field(posts, 'limit'), '5');
  ui.set(field(posts, 'layout'), 'list');
  ui.set(field(events, 'limit'), '2');
  assert.match(ui.text(posts.querySelector('.el-summary')), /Neues · \/news · × 5/);

  // move the events element to the top, then the text down again
  ui.click(ui.q('[data-act=up]', elementsOf(ui)[2]));
  ui.click(ui.q('[data-act=up]', elementsOf(ui)[1]));
  assert.deepEqual(
    elementsOf(ui).map((c) => c.dataset.type),
    ['event-list', 'text', 'article-list'],
  );
  assert.ok(
    ui.q('[data-act=up]', elementsOf(ui)[0]).disabled && ui.q('[data-act=down]', elementsOf(ui)[2]).disabled,
    'the ends of the list cannot move further',
  );
  ui.click(ui.q('[data-act=down]', elementsOf(ui)[0]));
  assert.deepEqual(
    elementsOf(ui).map((c) => c.dataset.type),
    ['text', 'event-list', 'article-list'],
  );

  await save(ui);
  const saved = server.read('sites/demo/start.yaml');
  assert.match(saved, /elements:\n/);
  assert.ok(
    saved.indexOf('type: text') < saved.indexOf('type: event-list') &&
      saved.indexOf('type: event-list') < saved.indexOf('type: article-list'),
    'the order is the order on screen:\n' + saved,
  );
  assert.match(saved, /source: \/news/);
  assert.match(saved, /limit: 5/);
  assert.match(saved, /body: Hallo/, 'the rest of the page is kept');

  // delete one (after the confirmation), and the file follows
  ui.click(ui.q('[data-act=delete]', elementsOf(ui)[1]));
  await ui.waitFor(() => ui.dialog(), 'confirmation');
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => elementsOf(ui).length === 2, 'deleted');
  await save(ui);
  assert.ok(!/type: event-list/.test(server.read('sites/demo/start.yaml')));
  // deleting the last ones leaves no empty list behind
  for (let n = 0; n < 2; n++) {
    ui.click(ui.q('[data-act=delete]', elementsOf(ui)[0]));
    await ui.waitFor(() => ui.dialog(), 'confirmation');
    ui.click(ui.byText('.dialog footer button', 'Löschen'));
    await ui.waitFor(() => elementsOf(ui).length === 1 - n, 'deleted');
  }
  await save(ui);
  assert.ok(!/elements/.test(server.read('sites/demo/start.yaml')), 'an empty list is left out of the file');
});

// The form of an element has two tabs: its own settings, and those of its display (an anchor, a background, the times
// it is shown from and until), which go into the element like the others.
test('An element has its own settings in a tab, and those of its display in another', async (t) => {
  const { server, ui } = await session(t);
  await addTo(ui, ui.q('.elements-editor'), 'note');
  const [card] = elementsOf(ui);
  const tabs = ui.qa(':scope > .el-body .schema-tabs [role=tab]', card);
  // the text of the new note is still missing: its tab says so
  assert.deepEqual(
    tabs.map((tab) => ui.text(tab)),
    ['Inhalt 1 Problem', 'Anzeige'],
  );
  ui.click(tabs[1]);
  await ui.waitFor(() => tabs[1].getAttribute('aria-selected') === 'true', 'the tab of the display');
  ui.set(field(card, 'anchor'), 'opening');
  ui.set(field(card, 'background'), 'framed');
  ui.click(tabs[0]);
  ui.set(field(card, 'body'), 'Open from nine.');
  await save(ui);
  const saved = server.read('sites/demo/start.yaml');
  assert.match(saved, /anchor: opening/);
  assert.match(saved, /background: framed/);
});

test('The folder field suggests the folders that really hold pages', async (t) => {
  const { ui } = await session(t);
  await addTo(ui, ui.q('.elements-editor'), 'article-list');
  const input = field(elementsOf(ui)[0], 'source');
  await ui.waitFor(() => ui.doc.getElementById(input.getAttribute('list')).children.length > 0, 'suggestions');
  const options = ui.qa('option', ui.doc.getElementById(input.getAttribute('list'))).map((o) => o.value);
  assert.ok(options.includes('/news'), 'the demo site has a folder news with pages: ' + options);
  assert.ok(
    !options.some((o) => o.includes('_') || o.startsWith('/media')),
    'no hidden or media-only folders: ' + options,
  );
  assert.equal(input.getAttribute('spellcheck'), 'false');
  // ids are unique although every element has a field called "source"
  await addTo(ui, ui.q('.elements-editor'), 'event-list');
  const ids = ui.qa('.elements-editor [id]').map((e) => e.id);
  assert.equal(new Set(ids).size, ids.length, 'unique ids: ' + ids);
});

test('A list of pages suggests the types of the site, and the fields of the type chosen for its order', async (t) => {
  const { ui } = await session(t);
  await addTo(ui, ui.q('.elements-editor'), 'page-list');
  const card = elementsOf(ui)[0];
  const suggested = (input) => {
    input.dispatchEvent(new ui.window.Event('focus'));
    return ui.qa('option', ui.doc.getElementById(input.getAttribute('list'))).map((o) => o.value);
  };
  const types = suggested(field(card, 'page_type'));
  assert.ok(types.includes('article') && types.includes('job'), 'the types of the site: ' + types);
  assert.ok(!types.includes('redirect'), 'no redirect: ' + types);
  ui.set(field(card, 'page_type'), 'job');
  assert.deepEqual(suggested(field(card, 'sort_field')), [
    'location',
    'employment',
    'deadline',
    'apply_url',
    'teaser',
    'body',
  ]);
  assert.deepEqual(suggested(field(card, 'until')), ['deadline'], 'the fields with a date');
});

test('Columns: nested lists per column, a change of layout loses nothing, and columns can be nested once', async (t) => {
  const { server, ui } = await session(t);
  await addTo(ui, ui.q('.elements-editor'), 'columns');
  const columns = elementsOf(ui)[0];
  const cols = () => ui.qa(':scope > .el-body > .el-columns-editor > .el-column', columns);
  assert.equal(cols().length, 2, 'the default layout has two columns');
  assert.equal(field(columns, 'layout').value, '1:1');
  assert.deepEqual(
    ui
      .qa('option', field(columns, 'layout'))
      .map((o) => ui.text(o))
      .slice(0, 3),
    ['Zwei gleiche Spalten', 'Drei gleiche Spalten', 'Vier gleiche Spalten'],
  );

  await addTo(ui, cols()[0].querySelector('.elements-editor'), 'text');
  ui.set(field(cols()[0].querySelector('.el-card'), 'body'), 'links');
  await addTo(ui, cols()[1].querySelector('.elements-editor'), 'event-list');

  // three columns: a third one appears, empty
  ui.set(field(columns, 'layout'), '1:1:1');
  assert.equal(cols().length, 3);
  assert.match(ui.text(cols()[2]), /Diese Spalte ist leer/);
  await addTo(ui, cols()[2].querySelector('.elements-editor'), 'article-list');
  // back to a 2:1 layout: the third column goes, its post list moves into the last remaining column instead of being
  // lost
  ui.set(field(columns, 'layout'), '2:1');
  assert.equal(cols().length, 2);
  assert.deepEqual(
    ui.qa('.el-card', cols()[1]).map((c) => c.dataset.type),
    ['event-list', 'article-list'],
  );
  assert.match(ui.text(cols()[0].querySelector('.el-column-head')), /Spalte 1 von 2 \(Anteil 2\)/);

  // nesting: columns inside columns is allowed once; inside the nested columns the menu has no "Spalten" any more
  const menuTypes = (editor) => ui.offeredElements(ui.q(':scope > .el-add [data-act=add-element]', editor));
  assert.ok((await menuTypes(ui.q('.elements-editor'))).includes('columns'), 'on the page');
  const first = cols()[0].querySelector('.elements-editor');
  assert.ok((await menuTypes(first)).includes('columns'), 'inside a column');
  await addTo(ui, first, 'columns');
  const nested = first.querySelector('.el-card[data-type=columns] .el-column .elements-editor');
  const offered = await menuTypes(nested);
  assert.ok(!offered.includes('columns'), 'inside the nested columns the container is no longer offered');
  assert.ok(offered.includes('text'), 'but everything else is');

  await save(ui);
  const saved = server.read('sites/demo/start.yaml');
  assert.match(saved, /layout: "?2:1"?/);
  assert.match(saved, /type: columns/);
  assert.match(saved, /body: links/);
  assert.equal(
    (saved.match(/- elements:/g) || []).length >= 2,
    true,
    'every column is stored as a list of its own:\n' + saved,
  );
  // what the editor wrote passes the server's own rules
  const res = await server.api('POST', '/publish', { dry_run: true, paths: ['/sites/demo/start.yaml'] });
  assert.notEqual(res.status, 422, JSON.stringify(res.json));
});

test('An element type the theme does not know is kept as it is, and says so', async (t) => {
  const { server, ui } = await session(t, {
    'sites/demo/start.yaml':
      'type: page\ntitle: Start\nfields:\n  elements:\n    - {type: slideshow, speed: 3}\n    - {type: text, body: bleibt}\n',
  });
  const cards = elementsOf(ui);
  assert.deepEqual(
    cards.map((c) => c.dataset.type),
    ['slideshow', 'text'],
  );
  assert.ok(cards[0].classList.contains('unknown'));
  assert.match(ui.text(cards[0]), /kennt das Element „slideshow“ nicht/);
  ui.set(field(cards[1], 'body'), 'geändert');
  await save(ui);
  const saved = server.read('sites/demo/start.yaml');
  assert.match(saved, /slideshow/);
  assert.match(saved, /speed: 3/);
  assert.match(saved, /geändert/);
});

test('The raw YAML and the form show the same elements', async (t) => {
  const { server, ui } = await session(t);
  await addTo(ui, ui.q('.elements-editor'), 'article-list');
  ui.click(ui.byText('button', 'YAML'));
  await ui.waitFor(() => ui.q('textarea.yaml'), 'YAML mode');
  assert.match(ui.q('textarea.yaml').value, /elements:\n\s+- type: article-list\n\s+source: \/posts/);
  ui.click(ui.byText('button', 'Formular'));
  await ui.waitFor(() => ui.q('.elements-editor'), 'back in the form');
  assert.equal(elementsOf(ui).length, 1);
  void server;
});

test('New elements can also go in between: before the first, between two, and inside a column', async (t) => {
  const { server, ui } = await session(t, {
    'sites/demo/start.yaml':
      'type: page\ntitle: Start\nfields:\n  elements:\n    - {type: text, body: eins}\n    - {type: text, body: zwei}\n',
  });
  const root = ui.q('.elements-editor');
  const between = (editor) => ui.qa(':scope > .el-between', editor);
  const bodies = () =>
    elementsOf(ui).map((c) => (field(c, 'body') || field(c, 'source') || { value: c.dataset.type }).value);
  assert.equal(between(root).length, 2, 'one insertion point in front of every element');
  assert.deepEqual(
    between(root).map((b) => b.dataset.index),
    ['0', '1'],
  );
  assert.match(ui.q('button', between(root)[0]).getAttribute('aria-label'), /am Anfang/);
  assert.match(ui.q('button', between(root)[1]).getAttribute('aria-label'), /vor Element 2/);

  // between the two texts
  await ui.addElement(ui.q('[data-act=insert-element]', between(root)[1]), 'article-list');
  assert.deepEqual(bodies(), ['eins', '/posts', 'zwei']);
  // before the first one
  await ui.addElement(ui.q('[data-act=insert-element]', between(ui.q('.elements-editor'))[0]), 'event-list');
  assert.deepEqual(bodies(), ['/events', 'eins', '/posts', 'zwei']);
  assert.equal(between(ui.q('.elements-editor')).length, 4, 'the insertion points follow the list');
  // the old button at the end still appends
  await addTo(ui, ui.q('.elements-editor'), 'image');
  assert.deepEqual(
    elementsOf(ui).map((c) => c.dataset.type),
    ['event-list', 'text', 'article-list', 'text', 'image'],
  );

  await save(ui);
  const saved = server.read('sites/demo/start.yaml');
  const order = ['type: event-list', 'body: eins', 'type: article-list', 'body: zwei', 'type: image'].map((x) =>
    saved.indexOf(x),
  );
  assert.ok(
    order.every((n, i) => n >= 0 && (i === 0 || n > order[i - 1])),
    'the file has the order of the screen:\n' + saved,
  );
});

test('In a column the insertion points work the same, and an empty list only offers the button at the end', async (t) => {
  const { ui } = await session(t);
  await addTo(ui, ui.q('.elements-editor'), 'columns');
  const column = ui.q('.el-column .elements-editor');
  assert.equal(ui.qa(':scope > .el-between', column).length, 0, 'an empty column has no insertion points');
  await addTo(ui, column, 'text');
  await addTo(ui, column, 'text');
  assert.equal(ui.qa(':scope > .el-between', column).length, 2);
  await ui.addElement(ui.q(':scope > .el-between [data-act=insert-element]', column), 'image');
  assert.deepEqual(
    ui.qa(':scope > .el-card', column).map((c) => c.dataset.type),
    ['image', 'text', 'text'],
  );
  // columns nested once: the dialog of an insertion point inside a column offers them, one level deeper it does not
  const insert = () => ui.q(':scope > .el-between [data-act=insert-element]', column);
  assert.ok((await ui.offeredElements(insert())).includes('columns'), 'columns inside a column: allowed once');
  // nest columns in the column, from an insertion point
  await ui.addElement(insert(), 'columns');
  const nested = ui.q('.el-card[data-type=columns] .el-column .elements-editor', column);
  assert.ok(nested, 'the nested columns have lists of their own');
  const offered = await ui.offeredElements(ui.q(':scope > .el-add [data-act=add-element]', nested));
  assert.ok(!offered.includes('columns'), 'one level deeper columns are no longer offered');
  assert.ok(offered.includes('text'));
});

// A page with a text, a post list and two columns: a text in the left one, the right one empty.
const WITH_COLUMNS = `type: page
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

// The elements as the form shows them: a text by its text, another element by its type, columns in brackets with "|"
// between them ("eins, article-list, [links | ]").
function outline(ui, editor = ui.q('.elements-editor')) {
  return elementsOf(ui, editor)
    .map((card) => {
      if (card.dataset.type === 'text') return field(card, 'body').value;
      if (card.dataset.type !== 'columns') return card.dataset.type;
      const lists = ui.qa(':scope > .el-body > .el-columns-editor > .el-column > .elements-editor', card);
      return '[' + lists.map((list) => outline(ui, list)).join(' | ') + ']';
    })
    .join(', ');
}
const handleOf = (ui, card) => ui.q(':scope > .el-head [data-act=drag]', card);
const columnsOf = (ui, card) => ui.qa(':scope > .el-body > .el-columns-editor > .el-column', card);

// Drags a card by its handle, with the pointer events of a mouse or a finger, to the point (30, clientY) over target,
// and lets go there (drop) or puts it back with Escape: where the line shows that it lands ("list @gap", null for
// nowhere), and the name on the chip that follows the pointer.
function dragTo(ui, card, target, { clientY = 30, drop = false } = {}) {
  const win = ui.window;
  const handle = handleOf(ui, card);
  // jsdom knows neither PointerEvent nor elementFromPoint: mouse events of the pointer types, and the element under
  // the point is the target
  const pointer = (type, el, y) =>
    el.dispatchEvent(new win.MouseEvent(type, { bubbles: true, cancelable: true, button: 0, clientX: 30, clientY: y }));
  ui.doc.elementFromPoint = () => target;
  pointer('pointerdown', handle, clientY - 20);
  pointer('pointermove', target, clientY);
  const line = ui.q('.drop-line');
  const chip = ui.q('.drag-chip');
  const result = { shown: line && !line.hidden ? line.dataset.spot : null, chip: chip && ui.text(chip) };
  if (drop) pointer('pointerup', target, clientY);
  else ui.key(handle, 'Escape');
  return result;
}

test('Dragging a card: before or after another, into a column (an empty one too, or onto its head) or out of it; never into itself or where it is', async (t) => {
  const { server, ui } = await session(t, { 'sites/demo/start.yaml': WITH_COLUMNS });
  assert.equal(outline(ui), 'eins, article-list, [links | ]');
  const [eins, posts, columns] = elementsOf(ui);
  const [left, right] = columnsOf(ui, columns);
  const links = elementsOf(ui, left.querySelector('.elements-editor'))[0];
  // jsdom lays nothing out: the cards of the page one above the other, as a browser would have them
  for (const [card, top, bottom] of [
    [eins, 0, 100],
    [posts, 120, 220],
    [columns, 240, 640],
  ])
    card.getBoundingClientRect = () => ({ top, bottom, height: bottom - top, left: 0, right: 600, width: 600 });

  const cases = [
    // the upper half of the posts is where the text is already, the lower half behind them
    [eins, posts, 130, null],
    [eins, posts, 200, 'elements @2'],
    // into the empty right column, also onto its head
    [eins, right.querySelector('.elements-editor'), 30, 'elements.2.columns.1.elements @0'],
    [eins, right.querySelector('.el-column-head'), 30, 'elements.2.columns.1.elements @0'],
    // out of the left column onto the page, in front of everything
    [links, eins, 10, 'elements @0'],
    // the columns not into themselves, but anywhere on the page
    [columns, right.querySelector('.elements-editor'), 30, null],
    [columns, eins, 10, 'elements @0'],
  ];
  for (const [card, target, y, want] of cases)
    assert.equal(dragTo(ui, card, target, { clientY: y }).shown, want, card.dataset.type + ' at ' + y);
  assert.equal(dragTo(ui, posts, eins, { clientY: 10 }).chip, 'Artikelliste', 'the chip names what is dragged');
  // Escape put each one back: nothing of the drag is left, nothing changed
  assert.equal(ui.q('.drop-line, .drag-chip, .el-card.dragged'), null);
  assert.ok(!ui.doc.documentElement.classList.contains('element-dragging'));
  assert.equal(outline(ui), 'eins, article-list, [links | ]');

  // dropped into the empty column: the text leaves the page for it, and that is what gets saved
  dragTo(ui, eins, right.querySelector('.elements-editor'), { drop: true });
  assert.equal(outline(ui), 'article-list, [links | eins]');
  assert.equal(ui.q('.drop-line, .drag-chip, .el-card.dragged'), null, 'the drag is over');
  await save(ui);
  const saved = server.read('sites/demo/start.yaml');
  assert.match(
    saved,
    /- elements:\n\s+- type: text\n\s+body: links\n\s+- elements:\n\s+- type: text\n\s+body: eins/,
    saved,
  );
  assert.ok(saved.indexOf('type: article-list') < saved.indexOf('type: columns'), saved);
});

test('In the form too, columns go into a column once: what would nest them deeper cannot be dropped there', async (t) => {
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
  const { ui } = await session(t, { 'sites/demo/start.yaml': page });
  const [text, columnsA, columnsB] = elementsOf(ui);
  const columnsC = elementsOf(ui, columnsOf(ui, columnsB)[0].querySelector('.elements-editor'))[0];
  const intoA = columnsOf(ui, columnsA)[1].querySelector('.elements-editor');
  const intoC = columnsOf(ui, columnsC)[0].querySelector('.elements-editor');
  const takes = (card, target) => dragTo(ui, card, target).shown !== null;
  assert.equal(takes(columnsB, intoA), false, 'B holds columns: not into a column');
  assert.equal(takes(columnsC, intoA), true, 'C holds none: into a column');
  assert.equal(takes(columnsA, intoC), false, 'A not into a column of nested columns');
  assert.equal(takes(text, intoC), true, 'a text goes anywhere');
});

test('A click on the handle of a card gives it to the arrow keys: up and down, left and right into the column beside it', async (t) => {
  const { ui } = await session(t, { 'sites/demo/start.yaml': WITH_COLUMNS });
  const card = (type, scope) => elementsOf(ui, scope).find((c) => c.dataset.type === type);
  const handle = handleOf(ui, elementsOf(ui)[0]);
  assert.equal(handle.getAttribute('aria-label'), '„Text“ verschieben (Pfeiltasten)');
  // pressed and released without moving: no drag, but the focus (Safari gives a button none on a click)
  for (const type of ['pointerdown', 'pointerup'])
    handle.dispatchEvent(new ui.window.MouseEvent(type, { bubbles: true, cancelable: true, button: 0 }));
  assert.equal(ui.doc.activeElement, handle);
  assert.equal(ui.q('.drag-chip'), null, 'a click is no drag');
  assert.deepEqual(
    ui.qa('.el-card.current').map((c) => c.dataset.type),
    ['text'],
    'the card of the keys is marked',
  );
  // where it cannot go nothing happens, and the page does not scroll either
  for (const key of ['ArrowUp', 'ArrowLeft', 'ArrowRight']) {
    const down = new ui.window.KeyboardEvent('keydown', { key, bubbles: true, cancelable: true });
    handle.dispatchEvent(down);
    assert.ok(down.defaultPrevented, key);
  }
  assert.equal(outline(ui), 'eins, article-list, [links | ]');

  // down: the form is drawn again, and the handle of the moved card has the focus, marked as before
  ui.key(handle, 'ArrowDown');
  assert.equal(outline(ui), 'article-list, eins, [links | ]');
  assert.equal(ui.doc.activeElement, handleOf(ui, elementsOf(ui)[1]));
  assert.ok(elementsOf(ui)[1].classList.contains('current'));
  // the text in the left column goes right, and back
  const leftText = () => card('text', columnsOf(ui, card('columns'))[0].querySelector('.elements-editor'));
  ui.key(handleOf(ui, leftText()), 'ArrowRight');
  assert.equal(outline(ui), 'article-list, eins, [ | links]');
  assert.equal(ui.doc.activeElement.closest('.el-column').dataset.column, '1');
  ui.key(ui.doc.activeElement, 'ArrowLeft');
  assert.equal(outline(ui), 'article-list, eins, [links | ]');
  // Escape lets it go
  ui.key(ui.doc.activeElement, 'Escape');
  assert.equal(ui.qa('.el-card.current').length, 0);
  await save(ui);
});

test('An image element can be cut to an aspect ratio, and to another one on narrow screens', async (t) => {
  const { server, ui } = await session(t);
  await addTo(ui, ui.q('.elements-editor'), 'image');
  const [image] = elementsOf(ui);
  const ratio = field(image, 'ratio');
  assert.equal(ratio.tagName, 'SELECT');
  assert.deepEqual(
    [...ratio.options].map((o) => o.value),
    ['', '16:9', '16:10', '3:2', '4:3', '1:1'],
    'the ratios the server cuts, or none',
  );
  assert.equal(ratio.options[0].textContent, 'Wie das Bild ist');
  ui.set(field(image, 'image'), 'ref:/media/about.png');
  ui.set(ratio, '16:9');
  ui.set(field(image, 'ratio_narrow'), '1:1');
  await save(ui);
  assert.match(server.read('sites/demo/start.yaml'), /ratio: "?16:9"?\n\s+ratio_narrow: "?1:1"?/);
});

// Two patterns of the demo site: one synced, one copied into the pages that insert it.
const PATTERNS = {
  'sites/demo/_patterns/opening-hours.yaml':
    'type: pattern\ntitle: Opening hours\nfields:\n  synced: true\n  elements:\n    - {type: text, body: Open every day.}\n',
  'sites/demo/_patterns/greeting.yaml':
    'type: pattern\ntitle: Greeting\nfields:\n  synced: false\n  elements:\n' +
    '    - {id: hello, type: text, body: Hello.}\n    - {type: divider}\n',
};

test('Patterns: the dialog inserts a synced one as the element that shows it and copies one that is not; a card detaches it, and saves its element as a pattern', async (t) => {
  const { server, ui } = await session(t, PATTERNS);
  const root = ui.q('.elements-editor');
  const add = () => ui.q(':scope > .el-add [data-act=add-element]', root);
  const offered = await ui.offeredElements(add());
  // after the elements, by title (the third is the demo site's own)
  assert.deepEqual(offered.slice(-3), [
    'pattern:/_patterns/greeting',
    'pattern:/_patterns/opening-hours',
    'pattern:/_patterns/try-it',
  ]);
  assert.ok(!offered.includes('pattern'), 'the element that shows a pattern comes with the patterns, not on its own');

  await ui.addElement(add(), 'pattern:/_patterns/opening-hours');
  await ui.waitFor(() => elementsOf(ui).length === 1, 'the synced pattern');
  const [shown] = elementsOf(ui);
  assert.equal(shown.dataset.type, 'pattern');
  assert.equal(ui.text(ui.q('.el-summary', shown)), 'Opening hours');
  assert.equal(
    ui.q('[data-act=edit-pattern]', shown).getAttribute('href'),
    '#/edit/sites/demo/_patterns/opening-hours.yaml',
  );

  await ui.addElement(add(), 'pattern:/_patterns/greeting');
  await ui.waitFor(() => elementsOf(ui).length === 3, 'the copy of the other pattern');
  assert.deepEqual(
    elementsOf(ui).map((c) => c.dataset.type),
    ['pattern', 'text', 'divider'],
  );

  // detached, the synced pattern becomes a copy of its elements, changed here alone
  ui.click(ui.q('[data-act=detach-pattern]', elementsOf(ui)[0]));
  await ui.waitFor(() => elementsOf(ui)[0].dataset.type === 'text', 'the detached pattern');
  assert.equal(ui.text(ui.q('.el-summary', elementsOf(ui)[0])), 'Open every day.');

  // the greeting saved as a new synced pattern takes its place as the element that shows it
  ui.click(ui.q('[data-act=save-pattern]', elementsOf(ui)[1]));
  const dialog = await ui.waitFor(() => ui.q('.dialog[role=dialog]'), 'the dialog');
  const name = ui.q('input[type=text]', dialog);
  assert.equal(name.value, 'Hello.', 'it suggests the text of the element');
  name.value = 'Welcome words';
  ui.click(ui.byText('button', 'Speichern', dialog));
  await ui.waitFor(() => elementsOf(ui)[1].dataset.type === 'pattern', 'the new pattern in the page');
  const pattern = server.read('sites/demo/_patterns/welcome-words.yaml');
  assert.match(pattern, /^type: pattern\ntitle: Welcome words\n/);
  assert.match(pattern, /synced: true/);
  assert.match(pattern, /body: Hello\./);
  assert.ok(!/hello/.test(pattern), 'without the id it had in the pattern it was copied from');
  assert.equal(ui.text(ui.q('.el-summary', elementsOf(ui)[1])), 'Welcome words');
  assert.ok(
    (await ui.offeredElements(add())).includes('pattern:/_patterns/welcome-words'),
    'the dialog offers it at once',
  );

  await save(ui);
  const saved = server.read('sites/demo/start.yaml');
  assert.match(saved, /body: Open every day\./);
  assert.match(saved, /type: pattern\n\s+pattern:\n\s+- ref:\/_patterns\/welcome-words/);
  assert.match(saved, /type: divider/);
});

test('A pattern offers no patterns among its elements', async (t) => {
  const { ui } = await session(t, PATTERNS, '#/edit/sites/demo/_patterns/opening-hours.yaml');
  await ui.waitFor(() => elementsOf(ui).length === 1, 'the elements of the pattern');
  const offered = await ui.offeredElements(ui.q(':scope > .el-add [data-act=add-element]', ui.q('.elements-editor')));
  assert.ok(offered.includes('text') && !offered.some((choice) => choice.startsWith('pattern')), offered.join(' '));
  assert.equal(ui.q('[data-act=save-pattern]'), null);
});
