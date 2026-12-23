'use strict';
// Tags: the metadata of files and folders in the media view (dialog, filter, choosing several, uploading into a
// filter), the suggestions that pages, files and folders share, and the filter of the pickers.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);

const FILES = {
  'sites/blog/media/fest/buehne.svg':
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>',
  'sites/blog/media/fest/publikum.svg':
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><circle r="1"/></svg>',
  'sites/blog/media/fest/_meta/publikum.svg.yaml': 'tags: [Sommerfest]\n',
};

async function open(t, hash, ready, opts) {
  const server = await startServer({ files: FILES, ...opts });
  t.after(() => server.stop());
  const ui = await openUI(server, hash, opts && opts.url ? { url: opts.url, ready } : undefined);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}
const card = (ui, p) => ui.q(`.media-card[data-path="${p}"]`);
const shown = (ui) =>
  ui
    .qa('.media-card')
    .map((c) => c.dataset.path)
    .sort();
const chip = (ui, tag, root) => ui.q(`.filter-chip[data-tag="${tag}"]`, root);
const tagsOn = (ui, p) => ui.qa('.chip.tag', card(ui, p)).map((c) => ui.text(c));

test('Media: a file gets tags in a dialog, with the tags of the pages as suggestions; the filter and the search find it', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card');
  assert.deepEqual(tagsOn(ui, '/media/fest/publikum.svg'), ['Sommerfest'], 'the tags are shown on the card');
  assert.deepEqual(
    ui.qa('.filter-chip').map((c) => ui.text(c)),
    ['Sommerfest 1', 'Ohne Schlagwörter'],
    'the filter offers the tags of the media',
  );
  assert.equal(ui.q('.tag-filter [data-act=all-tags]'), null, 'few tags: all of them, no button for more');

  ui.click(ui.q('[data-act=meta]', card(ui, '/media/fest/buehne.svg')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog .tag-input input'), 'dialog');
  assert.match(ui.text(ui.q('.dialog h2')), /Metadaten von „buehne\.svg“/);
  const input = ui.q('.dialog .tag-input input');
  // "Redak…" is completed from the tags of the blog's posts; Enter takes the highlighted suggestion.
  await ui.waitFor(async () => {
    ui.set(input, 'Bühne, Redak');
    return !ui.q('.dialog .tag-suggestions').hidden;
  }, 'suggestions');
  assert.deepEqual(
    ui.qa('.dialog .tag-suggestion').map((li) => li.firstChild.textContent),
    ['Redaktion'],
  );
  ui.key(input, 'ArrowDown');
  assert.equal(ui.q('.dialog .tag-suggestion').getAttribute('aria-selected'), 'true');
  ui.key(input, 'Enter');
  assert.equal(input.value, 'Bühne, Redaktion, ');
  assert.ok(ui.q('.dialog .tag-suggestions').hidden, 'the list closes');
  // Escape closes an open list, not the dialog
  ui.set(input, 'Bühne, Redaktion, so');
  await ui.waitFor(() => !ui.q('.dialog .tag-suggestions').hidden, 'suggestions again');
  assert.deepEqual(
    ui.qa('.dialog .tag-suggestion').map((li) => li.firstChild.textContent),
    ['Sommerfest'],
  );
  ui.key(input, 'Escape');
  assert.ok(ui.dialog() && ui.q('.dialog .tag-suggestions').hidden);
  ui.set(input, 'Bühne, Redaktion, bühne');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.equal(
    server.read('sites/blog/media/fest/_meta/buehne.svg.yaml'),
    'tags:\n- Bühne\n- Redaktion\n',
    'without the repeat that differs only in case',
  );
  assert.deepEqual(tagsOn(ui, '/media/fest/buehne.svg'), ['Bühne', 'Redaktion']);
  assert.ok(ui.toasts().some((x) => /Gespeichert/.test(x)));

  // The filter: a tag narrows the view, two narrow it to what has both; "Ohne Schlagwörter" shows the rest.
  ui.click(chip(ui, 'Redaktion'));
  assert.deepEqual(shown(ui), ['/media/fest/buehne.svg']);
  assert.equal(chip(ui, 'Redaktion').getAttribute('aria-pressed'), 'true');
  ui.click(chip(ui, 'Bühne'));
  assert.deepEqual(shown(ui), ['/media/fest/buehne.svg']);
  ui.click(chip(ui, 'Bühne'));
  ui.click(chip(ui, 'Redaktion'));
  ui.click(ui.q('.filter-chip[data-untagged]'));
  assert.ok(
    !shown(ui).includes('/media/fest/buehne.svg') &&
      !shown(ui).includes('/media/fest/publikum.svg') &&
      shown(ui).includes('/media/hero.jpg'),
  );
  ui.click(ui.byText('.tag-filter button', 'Alle zeigen'));
  // The search finds tags too.
  ui.set(ui.q('.media-tools input[type=search]'), 'sommer');
  await ui.waitFor(() => shown(ui).length === 1, 'search (debounced)');
  assert.deepEqual(shown(ui), ['/media/fest/publikum.svg']);
});

test('Media: a folder has tags of its own, and filtering by one shows the folder with everything in it', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card');
  const head = () => ui.q('.media-folder[data-folder="/media/fest"] .media-folder-head');
  ui.click(ui.q('[data-act=folder-tags]', head()));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog .tag-input input'), 'dialog');
  assert.match(ui.text(ui.q('.dialog h2')), /Metadaten des Ordners \/media\/fest/);
  ui.set(ui.q('.dialog .tag-input input'), 'Fotos 2026');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.equal(server.read('sites/blog/media/fest/_meta/_folder.yaml'), 'tags:\n- Fotos 2026\n');
  assert.deepEqual(
    ui.qa('.chip.tag', head()).map((c) => ui.text(c)),
    ['Fotos 2026'],
  );
  ui.click(chip(ui, 'Fotos 2026'));
  assert.deepEqual(
    shown(ui),
    ['/media/fest/buehne.svg', '/media/fest/publikum.svg'],
    'the folder with both files, the untagged one too',
  );
  ui.click(ui.byText('.tag-filter button', 'Alle zeigen'));
  assert.ok(shown(ui).includes('/media/hero.jpg'));
});

test('Media: of many tags the filter shows the most used and every chosen one, and the others after a click', async (t) => {
  const twice = ['Autumn', 'Choir', 'Dance', 'Exhibition', 'Festival', 'Harbor', 'Island', 'Jazz', 'Lecture'];
  const once = ['Bridge', 'Garden', 'Kitchen', 'Museum', 'Night'];
  const svg = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>';
  const files = {
    ...FILES,
    'sites/blog/media/many/one.svg': svg,
    'sites/blog/media/many/two.svg': svg,
    'sites/blog/media/many/_meta/one.svg.yaml': `tags: [${[...twice, ...once].join(', ')}]\n`,
    'sites/blog/media/many/_meta/two.svg.yaml': `tags: [${twice.join(', ')}]\n`,
  };
  const { ui } = await open(t, '#/media/blog', '.media-card', { files });
  const chips = () => ui.qa('.tag-filter .filter-chip').map((c) => ui.text(c));
  // 15 tags: the nine used twice, and of those used once the first by name, in the order of the names
  assert.deepEqual(chips(), [
    'Autumn 2',
    'Bridge 1',
    'Choir 2',
    'Dance 2',
    'Exhibition 2',
    'Festival 2',
    'Harbor 2',
    'Island 2',
    'Jazz 2',
    'Lecture 2',
    'Ohne Schlagwörter',
  ]);
  const more = ui.q('.tag-filter [data-act=all-tags]');
  assert.equal(ui.text(more), 'Alle 15 Schlagwörter');
  assert.equal(more.getAttribute('aria-expanded'), 'false');

  // all of them, and the focus stays on the button, which now folds them again
  more.focus();
  ui.click(more);
  assert.equal(chips().length, 16);
  assert.ok(chips().includes('Museum 1') && chips().includes('Sommerfest 1'));
  const fewer = ui.doc.activeElement;
  assert.equal(fewer.dataset.act, 'all-tags', 'the focus on the button drawn anew');
  assert.equal(ui.text(fewer), 'Weniger');
  assert.equal(fewer.getAttribute('aria-expanded'), 'true');

  // a chosen tag stays in sight when the filter folds again
  ui.click(chip(ui, 'Museum'));
  assert.deepEqual(shown(ui), ['/media/many/one.svg']);
  ui.click(ui.q('.tag-filter [data-act=all-tags]'));
  assert.equal(chip(ui, 'Museum').getAttribute('aria-pressed'), 'true', 'chosen, so shown');
  assert.equal(chip(ui, 'Garden'), null, 'used once and not chosen: folded away');
  assert.equal(ui.text(ui.q('.tag-filter [data-act=all-tags]')), 'Alle 15 Schlagwörter');
});

test('Media: several chosen files get a tag at once and lose it again; what is uploaded into a filter gets its tags', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card');
  const choose = (p) => ui.check(ui.q('.media-check input', card(ui, p)), true);
  choose('/media/fest/buehne.svg');
  choose('/media/fest/publikum.svg');
  assert.match(ui.text(ui.q('.selection-bar')), /2 Dateien ausgewählt/);
  assert.ok(card(ui, '/media/fest/buehne.svg').classList.contains('selected'));

  ui.click(ui.q('[data-act=add-tags]'));
  await ui.waitFor(() => ui.dialog(), 'dialog');
  assert.match(ui.text(ui.dialog()), /Diese Schlagwörter bekommen die 2 ausgewählten Dateien/);
  ui.set(ui.q('.dialog .tag-input input'), 'Sommerfest, Juli');
  ui.click(ui.byText('.dialog footer button', 'Hinzufügen'));
  await ui.waitFor(() => !ui.dialog(), 'done');
  assert.equal(server.read('sites/blog/media/fest/_meta/buehne.svg.yaml'), 'tags:\n- Sommerfest\n- Juli\n');
  assert.equal(
    server.read('sites/blog/media/fest/_meta/publikum.svg.yaml'),
    'tags:\n- Sommerfest\n- Juli\n',
    'a tag it had already is not repeated',
  );
  assert.ok(ui.toasts().some((x) => /Schlagwörter von 2 Dateien/.test(x)));

  // Removing offers the tags the chosen files have.
  ui.click(ui.q('[data-act=remove-tags]'));
  await ui.waitFor(() => ui.dialog(), 'dialog');
  ui.click(ui.byText('.dialog .present-tags button', 'Juli'));
  assert.equal(ui.q('.dialog .tag-input input').value, 'Juli, ');
  ui.click(ui.byText('.dialog footer button', 'Entfernen'));
  await ui.waitFor(() => !ui.dialog(), 'done');
  assert.equal(server.read('sites/blog/media/fest/_meta/buehne.svg.yaml'), 'tags:\n- Sommerfest\n');
  ui.click(ui.q('[data-act=clear-selection]'));
  assert.ok(ui.q('.selection-bar').hidden);

  // Filtered by a tag, new files get it, and say so beforehand; otherwise they would vanish from the view.
  ui.click(chip(ui, 'Sommerfest'));
  assert.match(ui.text(ui.q('[data-kind=upload-tags]')), /Neue Dateien bekommen die Schlagwörter Sommerfest/);
  const file = ui.q('input[type=file]');
  Object.defineProperty(file, 'files', {
    value: [new ui.window.File([PNG], 'Neu.png', { type: 'image/png' })],
    configurable: true,
  });
  file.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
  await ui.waitFor(() => card(ui, '/media/neu.png'), 'the new file shows in the filtered view');
  assert.equal(server.read('sites/blog/media/_meta/neu.png.yaml'), 'tags:\n- Sommerfest\n');
  assert.deepEqual(tagsOn(ui, '/media/neu.png'), ['Sommerfest']);

  // Deleting the file takes its metadata along.
  ui.click(ui.menuItem(ui.q('[data-menu=more]', card(ui, '/media/neu.png')), 'delete'));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog footer button', 'Löschen'), 'question');
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => !card(ui, '/media/neu.png'), 'gone');
  assert.ok(!server.exists('sites/blog/media/neu.png') && !server.exists('sites/blog/media/_meta/neu.png.yaml'));
});

test('The tags of a page get the tags of the files as suggestions, and the media picker filters by them', async (t) => {
  const { ui } = await open(t, '#/edit/sites/blog/posts/hello-camus.yaml', '[data-view=edit] .editor-main');
  const input = ui.q('[data-field=tags] input');
  assert.equal(input.getAttribute('role'), 'combobox');
  const before = input.value;
  await ui.waitFor(async () => {
    ui.set(input, before + ', Somm');
    return !ui.q('[data-field=tags] .tag-suggestions').hidden;
  }, 'suggestions');
  assert.deepEqual(
    ui.qa('[data-field=tags] .tag-suggestion').map((li) => li.firstChild.textContent),
    ['Sommerfest'],
    'the tag of a picture',
  );
  // a press of the mouse takes it (before the input loses the focus)
  ui.q('[data-field=tags] .tag-suggestion').dispatchEvent(
    new ui.window.MouseEvent('mousedown', { bubbles: true, cancelable: true }),
  );
  assert.equal(input.value, before + ', Sommerfest, ');

  // The picker of the cover image: the chips narrow the media to those with the tag.
  ui.click(ui.q('[data-field=image] button'));
  await ui.waitFor(() => ui.dialog() && ui.qa('.dialog .picker-item').length > 2, 'picker');
  ui.click(chip(ui, 'Sommerfest', ui.dialog()));
  assert.deepEqual(
    ui.qa('.dialog .picker-item').map((b) => ui.text(b.querySelector('strong'))),
    ['publikum.svg'],
  );
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
});

test('Direct editing: the image picker in the page filters by tags', async (t) => {
  const { ui } = await open(t, '', '.camus-bar', { url: '/posts/hello-camus' });
  await ui.waitFor(() => ui.q('.camus-image'), 'the cover image can be changed');
  ui.click(ui.q('.camus-image'));
  ui.click(await ui.waitFor(() => ui.q('[data-act=pick-image]'), 'the form of the image'));
  await ui.waitFor(() => ui.qa('.camus-pick').length > 2, 'picker');
  const tagChip = ui.qa('.camus-tags .camus-chip').find((b) => /Sommerfest/.test(ui.text(b)));
  assert.ok(tagChip, 'the tags of the images');
  ui.click(tagChip);
  assert.equal(tagChip.getAttribute('aria-pressed'), 'true');
  assert.deepEqual(
    ui.qa('.camus-pick').map((b) => b.title),
    ['/media/fest/publikum.svg'],
  );
  ui.set(ui.q('.camus-search'), 'xyz');
  await ui.waitFor(() => ui.qa('.camus-pick').length === 0, 'the search (once the typing pauses)');
  ui.key(ui.q('.camus-search'), 'Escape');
});
