'use strict';
// Types (Extensions → Types, see types.js): the types of Camus and of the extensions with their fields; an
// administrator makes an extension for a site, defines a type in it with fields of several kinds, adds a field to a
// type of Camus, and makes a field required although a page lacks it, after the question that names the page. An
// editor sees the types without changing them.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { startServer, openUI } = require('./harness');

async function open(t, opts = {}) {
  const server = await startServer(opts);
  t.after(() => server.stop());
  const ui = await openUI(server, '#/extensions/types');
  ui.closeAfter(t, { junk: true });
  await ui.waitFor(() => ui.q('section[data-source=core] tr[data-type=article]'), 'the types of Camus');
  return { server, ui };
}

const card = (ui, source) => ui.q('section[data-source="' + source + '"]');
const input = (root, name) => root.querySelector('[data-input="' + name + '"]');
const fieldRows = (ui) => ui.qa('.dialog .type-field');

// addField adds a field at the end of the list of the dialog with its label and kind.
function addField(ui, label, kind) {
  ui.click(ui.q('.dialog [data-act=add-field]'));
  const row = fieldRows(ui).at(-1);
  ui.set(input(row, 'label'), label);
  ui.set(input(row, 'kind'), kind);
  return row;
}

async function save(ui) {
  const dialog = ui.dialog();
  ui.click(ui.byText('footer button', 'Speichern', dialog));
  await ui.waitFor(() => !dialog.isConnected, 'the dialog closed after saving');
}

test('An administrator makes an extension for a site and defines a type of their own in it', async (t) => {
  const { server, ui } = await open(t);
  const typesFile = () => fs.readFileSync(path.join(server.dir, 'extensions', 'jobs', 'types.yaml'), 'utf8');
  assert.match(ui.text(card(ui, 'core')), /Artikel/, 'the types of Camus, in the language of the UI');
  assert.equal(ui.q('section[data-source=core] [data-act=edit-type]'), null, 'the types of Camus stay as they are');

  ui.click(ui.q('[data-act=new-extension]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of a new extension');
  ui.set(input(ui.dialog(), 'extension-title'), 'Jobs');
  assert.equal(input(ui.dialog(), 'extension-name').value, 'jobs', 'the name follows the title');
  ui.check(ui.q('.dialog [data-site=demo]'), true);
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => card(ui, 'jobs'), 'the new extension');
  assert.match(ui.text(card(ui, 'jobs')), /Hier angelegt.*Genutzt von demo.*Noch keine Typen/);
  assert.match(server.read('sites/demo/_site.yaml'), /- jobs/, 'the site uses it');

  // a new type starts with a short description, an image and a text
  ui.click(ui.q('section[data-source=jobs] [data-act=new-type]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of a new type');
  ui.set(input(ui.dialog(), 'type-title'), 'Opening');
  assert.equal(input(ui.dialog(), 'type-name').value, 'opening', 'the name follows the title');
  assert.deepEqual(
    fieldRows(ui).map((row) => input(row, 'label').value + ':' + input(row, 'kind').value),
    ['Kurzbeschreibung:textarea', 'Bild:image', 'Text:blocks'],
  );
  ui.click(ui.q('[data-act=remove-field]', fieldRows(ui)[1]));
  const place = addField(ui, 'Place', 'text');
  ui.check(input(place, 'required'), true);
  assert.equal(input(place, 'name').value, 'place', 'the name follows the label');
  assert.match(ui.text(place), /Eine Zeile/, 'what a page makes of the kind');
  const work = addField(ui, 'Kind of work', 'select');
  assert.equal(input(work, 'options').closest('label').hidden, false, 'the options of a choice');
  assert.equal(input(work, 'min').closest('.row').hidden, true, 'no bounds for a choice');
  ui.set(input(work, 'options'), 'Part-time\nFull-time');
  const hours = addField(ui, 'Hours a week', 'number');
  ui.set(input(hours, 'max'), '40');
  // the texts of the type in the other language of the UI, beside each
  const translations = ui.q('.dialog [data-section=translations]');
  translations.open = true;
  translations.dispatchEvent(new ui.window.Event('toggle'));
  const place2 = ui.qa('tr', translations).find((row) => ui.text(row).startsWith('Place'));
  ui.set(ui.q('input[data-translation=en]', place2), 'Location');
  await save(ui);
  await ui.waitFor(() => ui.q('section[data-source=jobs] tr[data-type=opening]'), 'the new type in the list');
  assert.match(ui.text(ui.q('tr[data-type=opening]')), /Place \(Kurzer Text\).*Kind of work \(Auswahl\)/);
  const written = typesFile();
  for (const want of [
    '      - {name: teaser, label: Kurzbeschreibung, type: textarea}\n',
    '      - {name: place, label: Place, type: text, required: true}\n',
    '      - {name: kind_of_work, label: Kind of work, type: select, options: [part-time, full-time], ' +
      'labels: {part-time: Part-time, full-time: Full-time}}\n',
    '      - {name: hours_a_week, label: Hours a week, type: number, max: 40}\n',
    '    "Place": Location\n',
  ])
    assert.ok(written.includes(want), 'types.yaml misses ' + JSON.stringify(want) + ':\n' + written);
  assert.doesNotMatch(written, /name: image\b/, 'the field removed');

  // a field added to a type of Camus
  server.write('sites/demo/jobs/cook.yaml', 'type: opening\ntitle: Cook\nfields:\n  place: Harbor\n');
  ui.click(ui.q('section[data-source=jobs] [data-act=extend-type]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog to add fields');
  ui.set(input(ui.dialog(), 'extend-type'), 'article');
  assert.equal(ui.q('.dialog [data-input=required]'), null, 'an added field cannot be required');
  addField(ui, 'Source', 'url');
  await save(ui);
  await ui.waitFor(() => ui.q('section[data-source=jobs] tr[data-extends=article]'), 'the type added to');
  assert.match(typesFile(), /extend:\n {2}article:\n {4}fields:\n {6}- \{name: source, label: Source, type: url\}/);

  // made required, the field a page lacks: the question names it, and the type is saved once confirmed
  const opening = ui.q('section[data-source=jobs] tr[data-type=opening]');
  assert.match(ui.text(opening), /1 Seite/);
  assert.equal(ui.q('[data-act=delete-type]', opening).disabled, true, 'a type pages have cannot be deleted');
  ui.click(ui.q('[data-act=edit-type]', opening));
  await ui.waitFor(() => ui.dialog(), 'the dialog of the type');
  const work2 = fieldRows(ui).find((row) => input(row, 'label').value === 'Kind of work');
  assert.equal(input(work2, 'name').disabled, true, 'the name of a saved field stays');
  ui.check(input(work2, 'required'), true);
  const dialog = ui.dialog();
  ui.click(ui.byText('footer button', 'Speichern', dialog));
  const question = await ui.waitFor(
    () => ui.qa('.dialog').find((d) => d.querySelector('[data-info=failing]')),
    'the question about the pages',
  );
  assert.match(
    ui.text(question),
    /Eine Seite würde beim Veröffentlichen scheitern.*\/sites\/demo\/jobs\/cook\.yaml – "Kind of work" is required/,
  );
  ui.click(ui.byText('footer button', 'Trotzdem speichern', question));
  await ui.waitFor(() => !dialog.isConnected, 'the dialog closed after saving');
  assert.match(typesFile(), /name: kind_of_work, label: Kind of work, type: select, required: true/);
});

test('An editor sees the types and their fields without changing them', async (t) => {
  const { ui } = await open(t, { roles: ['editor'] });
  assert.ok(ui.q('section[data-source=club] tr[data-type=job]'), 'the types of an extension');
  assert.match(ui.text(ui.q('section[data-source=club]')), /Genutzt von demo/);
  // a text the extension leaves untranslated, translated by the language pack, as the form of a page shows it
  assert.match(ui.text(ui.q('section[data-source=club] tr[data-type=job]')), /Kurzbeschreibung/);
  for (const act of ['new-extension', 'new-type', 'edit-type', 'extend-type'])
    assert.equal(ui.q('[data-act=' + act + ']'), null, act);
});

test('A field added to an event stands in a tab of it, right after a field there', async (t) => {
  const { server, ui } = await open(t);
  const typesFile = () => fs.readFileSync(path.join(server.dir, 'extensions', 'parking', 'types.yaml'), 'utf8');
  ui.click(ui.q('[data-act=new-extension]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of a new extension');
  ui.set(input(ui.dialog(), 'extension-title'), 'Parking');
  ui.check(ui.q('.dialog [data-site=demo]'), true);
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => card(ui, 'parking'), 'the new extension');

  ui.click(ui.q('section[data-source=parking] [data-act=extend-type]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog to add fields');
  ui.set(input(ui.dialog(), 'extend-type'), 'event');
  const row = addField(ui, 'Parking', 'text');
  const options = (name) => [...input(row, name).options].map((option) => option.textContent);
  assert.deepEqual(options('group'), ['Termin und Ort', 'Text und Bilder'], 'the tabs of an event');
  assert.deepEqual(options('place').slice(0, 3), ['Am Ende', 'Nach „Beginn“', 'Nach „Ende“']);
  ui.set(input(row, 'group'), 'text');
  assert.equal(options('place')[1], 'Nach „Kurzbeschreibung“', 'the fields of the tab chosen');
  ui.set(input(row, 'group'), 'date');
  ui.set(input(row, 'place'), 'after:location');
  await save(ui);
  assert.match(typesFile(), /- \{name: parking, label: Parking, type: text, group: date, after: location\}/);

  // the form of an event shows it there
  server.write('sites/demo/events/test-fair.yaml', 'type: event\ntitle: Fair\nfields:\n  start: "2027-05-07"\n');
  await ui.go('#/edit/sites/demo/events/test-fair.yaml');
  await ui.waitFor(() => ui.q('.schema-field[data-field=parking]'), 'the form of an event');
  const fields = ui.qa('.schema-panel[data-group=date] > .schema-field').map((box) => box.dataset.field);
  assert.deepEqual(fields.slice(-3), ['location', 'parking', 'address']);
});

test('A type of their own has a list of entries, each with fields of its own', async (t) => {
  const { server, ui } = await open(t);
  ui.click(ui.q('[data-act=new-extension]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of a new extension');
  ui.set(input(ui.dialog(), 'extension-title'), 'Clubs');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => card(ui, 'clubs'), 'the new extension');
  ui.click(ui.q('section[data-source=clubs] [data-act=new-type]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of a new type');
  ui.set(input(ui.dialog(), 'type-title'), 'Board');
  for (const row of fieldRows(ui)) ui.click(ui.q('[data-act=remove-field]', row));

  const members = addField(ui, 'Members', 'list');
  const entries = ui.q('.type-entries', members);
  assert.equal(entries.hidden, false, 'the fields of an entry, beneath the line of the list');
  assert.equal(input(members, 'same').closest('label').hidden, false, 'a list can be the same in every language');
  // entryField adds a field to the entries of a list (box: its .type-entries)
  const entryField = (box, label, kind) => {
    ui.click(ui.q(':scope > div > .row > [data-act=add-field]', box));
    const row = ui.qa(':scope > div > .type-fields > .type-field', box).at(-1);
    ui.set(input(row, 'label'), label);
    ui.set(input(row, 'kind'), kind);
    return row;
  };
  const name = entryField(entries, 'Name', 'text');
  ui.check(input(name, 'required'), true);
  ui.check(input(name, 'same'), true);
  entryField(entries, 'Role', 'text');
  const photo = entryField(entries, 'Photo', 'image');
  assert.equal(input(photo, 'same').closest('label').hidden, true, 'an image is the same in every language anyway');
  const links = entryField(entries, 'Links', 'list');
  entryField(ui.q('.type-entries', links), 'Address', 'url');
  // lists go three deep: the entries of a list in the links have no list
  const deeper = entryField(ui.q('.type-entries', links), 'Sources', 'list');
  const deepest = entryField(ui.q('.type-entries', deeper), 'Text', 'text');
  assert.ok(!ui.qa('option', input(deepest, 'kind')).some((option) => option.value === 'list'), 'no fourth list');
  ui.click(ui.q('[data-act=remove-field]', deeper));
  ui.set(ui.q(':scope > details [data-input=list-max]', members), '20');
  // the form of an entry in tabs: the photo in a tab of its own
  assert.equal(input(photo, 'group').closest('label').hidden, true, 'no tabs yet');
  for (const label of ['Person', 'Picture']) {
    ui.click(ui.q(':scope > .type-entry-tabs [data-act=add-group]', entries));
    ui.set(input(ui.qa(':scope > .type-entry-tabs .type-group', entries).at(-1), 'group-label'), label);
  }
  assert.deepEqual(
    ui.qa('option', input(photo, 'group')).map((option) => option.value),
    ['person', 'picture'],
    'the tabs of an entry, not those of the type',
  );
  ui.set(input(photo, 'group'), 'picture');
  await save(ui);

  await ui.waitFor(() => ui.q('section[data-source=clubs] tr[data-type=board]'), 'the new type in the list');
  assert.match(ui.text(ui.q('tr[data-type=board]')), /Members \(Liste von Einträgen\)/);
  const written = fs.readFileSync(path.join(server.dir, 'extensions', 'clubs', 'types.yaml'), 'utf8');
  const want =
    '      - name: members\n        label: Members\n        type: list\n        max: 20\n        groups:\n' +
    '          - {name: person, label: Person}\n          - {name: picture, label: Picture}\n        fields:\n' +
    '          - {name: name, label: Name, type: text, required: true, translate: false, group: person}\n' +
    '          - {name: role, label: Role, type: text, group: person}\n' +
    '          - {name: photo, label: Photo, type: image, group: picture}\n' +
    '          - name: links\n            label: Links\n            type: list\n            group: person\n' +
    '            fields:\n' +
    '              - {name: address, label: Address, type: url}\n';
  assert.ok(written.includes(want), 'types.yaml:\n' + written);
});

test('A type of their own has tabs, fields side by side, rules of a text and fields shown on a condition', async (t) => {
  const { server, ui } = await open(t);
  ui.click(ui.q('[data-act=new-extension]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of a new extension');
  ui.set(input(ui.dialog(), 'extension-title'), 'Jobs');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => card(ui, 'jobs'), 'the new extension');
  ui.click(ui.q('section[data-source=jobs] [data-act=new-type]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of a new type');
  ui.set(input(ui.dialog(), 'type-title'), 'Vacancy');
  for (const row of fieldRows(ui)) ui.click(ui.q('[data-act=remove-field]', row));

  // without tabs, a field offers none
  const place = addField(ui, 'Place', 'text');
  assert.equal(input(place, 'group').closest('label').hidden, true, 'no tabs yet');
  ui.set(input(place, 'width'), '1/2');
  ui.set(input(place, 'placeholder'), 'e.g. Town hall');
  // two tabs: a field is in the first until it is put elsewhere
  const addTab = (label, help) => {
    ui.click(ui.q('.dialog [data-act=add-group]'));
    const row = ui.qa('.dialog .type-group').at(-1);
    ui.set(input(row, 'group-label'), label);
    if (help) ui.set(input(row, 'group-help'), help);
  };
  addTab('Offer');
  addTab('Applying', 'How and until when.');
  assert.equal(input(place, 'group').closest('label').hidden, false);
  assert.deepEqual(
    ui.qa('option', input(place, 'group')).map((option) => [option.value, ui.text(option)]),
    [
      ['offer', 'Offer'],
      ['applying', 'Applying'],
    ],
  );
  assert.equal(input(place, 'group').value, 'offer');

  const kind = addField(ui, 'Kind of work', 'select');
  ui.set(input(kind, 'options'), 'Volunteer\nPart-time');
  ui.set(input(kind, 'width'), '1/2');
  assert.equal(input(kind, 'placeholder').closest('label').hidden, true, 'a choice has no placeholder');
  const hours = addField(ui, 'Hours a week', 'number');
  // the fields beside it a condition can name: the text and the choice
  assert.deepEqual(
    ui.qa('option', input(hours, 'when-field')).map((option) => option.value),
    ['', 'place', 'kind_of_work'],
  );
  ui.set(input(hours, 'when-field'), 'kind_of_work');
  const options = ui.qa('[data-input=when-option]', hours);
  assert.deepEqual(
    options.map((box) => ui.text(box.closest('label'))),
    ['Volunteer', 'Part-time'],
    'the options of the choice, by their labels',
  );
  ui.check(options[1], true);
  const summary = addField(ui, 'Summary', 'textarea');
  assert.equal(input(summary, 'pattern').closest('label').hidden, true, 'a pattern is for a line of text');
  ui.set(input(summary, 'min-length'), '10');
  ui.set(input(summary, 'max-length'), '160');
  const reference = addField(ui, 'Reference', 'text');
  ui.set(input(reference, 'group'), 'applying');
  ui.set(input(reference, 'pattern'), '[A-Z]{2}-[0-9]{4}');
  const isOpen = addField(ui, 'Open', 'boolean');
  ui.set(input(isOpen, 'group'), 'applying');
  const deadline = addField(ui, 'Apply by', 'date');
  ui.set(input(deadline, 'group'), 'applying');
  ui.set(input(deadline, 'when-field'), 'open');
  assert.equal(input(deadline, 'when-value').value, 'true', 'yes, at first');

  // the tabs and the placeholder are texts to translate
  const translations = ui.q('.dialog [data-section=translations]');
  translations.open = true;
  translations.dispatchEvent(new ui.window.Event('toggle'));
  const texts = ui.qa('tbody tr > td:first-child', translations).map((cell) => ui.text(cell));
  for (const text of ['Offer', 'Applying', 'How and until when.', 'e.g. Town hall'])
    assert.ok(texts.includes(text), text);
  await save(ui);

  await ui.waitFor(() => ui.q('section[data-source=jobs] tr[data-type=vacancy]'), 'the new type in the list');
  const written = fs.readFileSync(path.join(server.dir, 'extensions', 'jobs', 'types.yaml'), 'utf8');
  for (const want of [
    '    groups:\n      - {name: offer, label: Offer}\n' +
      '      - {name: applying, label: Applying, help: How and until when.}\n',
    '      - {name: place, label: Place, type: text, group: offer, width: 1/2, placeholder: e.g. Town hall}\n',
    'name: hours_a_week, label: Hours a week, type: number, group: offer, when: {kind_of_work: part-time}}\n',
    '      - {name: summary, label: Summary, type: textarea, group: offer, min_length: 10, max_length: 160}\n',
    '      - {name: reference, label: Reference, type: text, group: applying, pattern: "[A-Z]{2}-[0-9]{4}"}\n',
    '      - {name: apply_by, label: Apply by, type: date, group: applying, when: {open: "true"}}\n',
  ])
    assert.ok(written.includes(want), 'types.yaml misses ' + JSON.stringify(want) + ':\n' + written);

  // opened again, the dialog shows what was saved
  ui.click(ui.q('section[data-source=jobs] tr[data-type=vacancy] [data-act=edit-type]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of the type');
  const row = (label) => fieldRows(ui).find((other) => input(other, 'label').value === label);
  assert.deepEqual(
    ui.qa('.dialog .type-group [data-input=group-label]').map((el) => el.value),
    ['Offer', 'Applying'],
  );
  assert.equal(input(row('Reference'), 'group').value, 'applying');
  assert.equal(input(row('Place'), 'width').value, '1/2');
  assert.equal(input(row('Hours a week'), 'when-field').value, 'kind_of_work');
  assert.deepEqual(
    ui.qa('[data-input=when-option]', row('Hours a week')).map((box) => box.checked),
    [false, true],
  );
  assert.equal(input(row('Apply by'), 'when-value').value, 'true');
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
});

test('A field of a type of their own shows by several conditions: none of, more and less than, filled in', async (t) => {
  const { server, ui } = await open(t);
  ui.click(ui.q('[data-act=new-extension]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of a new extension');
  ui.set(input(ui.dialog(), 'extension-title'), 'Rooms');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => card(ui, 'rooms'), 'the new extension');
  ui.click(ui.q('section[data-source=rooms] [data-act=new-type]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of a new type');
  ui.set(input(ui.dialog(), 'type-title'), 'Room');
  for (const row of fieldRows(ui)) ui.click(ui.q('[data-act=remove-field]', row));
  const kind = addField(ui, 'Kind', 'select');
  ui.set(input(kind, 'options'), 'Hall\nKitchen');
  addField(ui, 'Seats', 'number');
  addField(ui, 'Note', 'text');
  addField(ui, 'Accessible', 'boolean');
  const rules = addField(ui, 'House rules', 'text');
  const lines = () => ui.qa('.type-when-row', rules);
  const comparisons = (line) => ui.qa('option', input(line, 'when-is')).map((option) => ui.text(option));
  const addLine = (field) => {
    ui.click(ui.q('[data-act=add-condition]', rules));
    ui.set(input(lines().at(-1), 'when-field'), field);
    return lines().at(-1);
  };

  assert.equal(lines().length, 1, 'one line to begin with');
  assert.equal(ui.q('[data-act=remove-condition]', lines()[0]).hidden, true, 'the first line is set to Always');
  ui.set(input(lines()[0], 'when-field'), 'kind');
  assert.deepEqual(comparisons(lines()[0]), ['eines von', 'keines von', 'ausgefüllt', 'leer'], 'a choice');
  ui.set(input(lines()[0], 'when-is'), 'none-of');
  ui.check(ui.qa('[data-input=when-option]', lines()[0])[1], true);
  const more = addLine('seats');
  assert.match(ui.text(more), /und wenn/);
  assert.deepEqual(comparisons(more), ['eines von', 'keines von', 'mehr als', 'weniger als', 'ausgefüllt', 'leer']);
  ui.set(input(more, 'when-is'), 'more');
  ui.set(input(more, 'when-number'), '10');
  const less = addLine('seats');
  ui.set(input(less, 'when-is'), 'less');
  ui.set(input(less, 'when-number'), '200');
  const note = addLine('note');
  ui.set(input(note, 'when-is'), 'filled');
  assert.equal(input(note, 'when-text'), null, 'filled in needs no values');
  const accessible = addLine('accessible');
  assert.equal(input(accessible, 'when-is').closest('label').hidden, true, 'a yes or no is yes or no');
  ui.set(input(accessible, 'when-value'), 'false');
  const removed = addLine('note');
  ui.click(ui.q('[data-act=remove-condition]', removed));
  assert.equal(lines().length, 5, 'a line removed');
  await save(ui);

  await ui.waitFor(() => ui.q('section[data-source=rooms] tr[data-type=room]'), 'the new type in the list');
  const written = fs.readFileSync(path.join(server.dir, 'extensions', 'rooms', 'types.yaml'), 'utf8');
  const want =
    '      - {name: house_rules, label: House rules, type: text, when: {accessible: "false", kind: {not: kitchen}, ' +
    'note: {not: ""}, seats: {more: 10, less: 200}}}\n';
  assert.ok(written.includes(want), 'types.yaml misses ' + JSON.stringify(want) + ':\n' + written);

  // opened again, a line for each comparison
  ui.click(ui.q('section[data-source=rooms] tr[data-type=room] [data-act=edit-type]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of the type');
  const again = fieldRows(ui).find((row) => input(row, 'label').value === 'House rules');
  assert.deepEqual(
    ui.qa('.type-when-row', again).map((line) => {
      const is = input(line, 'when-is');
      const value = input(line, 'when-number') || input(line, 'when-value');
      const ticked = ui.qa('[data-input=when-option]', line).filter((box) => box.checked);
      return [
        input(line, 'when-field').value,
        is.closest('label').hidden ? '' : is.value,
        value ? value.value : ticked.map((box) => box.value).join(),
      ].join(' ');
    }),
    ['accessible  false', 'kind none-of kitchen', 'note filled ', 'seats more 10', 'seats less 200'],
  );
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
});

test('A type of their own has a time, an e-mail address, a phone number, a color, a range and a choice of several', async (t) => {
  const { server, ui } = await open(t);
  ui.click(ui.q('[data-act=new-extension]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of a new extension');
  ui.set(input(ui.dialog(), 'extension-title'), 'Offices');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => card(ui, 'offices'), 'the new extension');
  ui.click(ui.q('section[data-source=offices] [data-act=new-type]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of a new type');
  ui.set(input(ui.dialog(), 'type-title'), 'Office');
  for (const row of fieldRows(ui)) ui.click(ui.q('[data-act=remove-field]', row));

  const kinds = ui.qa('option', input(addField(ui, 'Opens at', 'time'), 'kind')).map((option) => option.value);
  for (const kind of ['time', 'email', 'phone', 'color']) assert.ok(kinds.includes(kind), kind + ' is offered');
  const email = addField(ui, 'E-mail', 'email');
  assert.equal(input(email, 'placeholder').closest('label').hidden, false, 'an e-mail address has a placeholder');
  ui.set(input(email, 'placeholder'), 'name@example.org');
  addField(ui, 'Phone', 'phone');
  const color = addField(ui, 'Color', 'color');
  assert.equal(input(color, 'placeholder').closest('label').hidden, true, 'a color has none');
  assert.equal(input(color, 'step').closest('.row').hidden, true, 'nor bounds and steps');
  // a range: a slider between its bounds, in its steps
  const seats = addField(ui, 'Seats', 'range');
  assert.ok(kinds.includes('range'), 'a range is offered');
  assert.equal(input(seats, 'step').closest('.row').hidden, false, 'a range has bounds and steps');
  ui.set(input(seats, 'min'), '10');
  ui.set(input(seats, 'max'), '40');
  ui.set(input(seats, 'step'), '5');
  const days = addField(ui, 'Open on', 'select');
  ui.set(input(days, 'options'), 'Monday\nSaturday');
  assert.equal(input(days, 'multiple').closest('div').hidden, false, 'a choice can be one of several');
  ui.check(input(days, 'multiple'), true);
  // a condition can name the choice of several
  const note = addField(ui, 'Note', 'text');
  ui.set(input(note, 'when-field'), 'open_on');
  ui.check(ui.qa('[data-input=when-option]', note)[1], true);
  await save(ui);

  await ui.waitFor(() => ui.q('section[data-source=offices] tr[data-type=office]'), 'the new type in the list');
  const written = fs.readFileSync(path.join(server.dir, 'extensions', 'offices', 'types.yaml'), 'utf8');
  for (const want of [
    '      - {name: opens_at, label: Opens at, type: time}\n',
    '      - {name: e_mail, label: E-mail, type: email, placeholder: name@example.org}\n',
    '      - {name: phone, label: Phone, type: phone}\n',
    '      - {name: color, label: Color, type: color}\n',
    '      - {name: seats, label: Seats, type: range, min: 10, max: 40, step: 5}\n',
    '      - {name: open_on, label: Open on, type: select, options: [monday, saturday], ' +
      'labels: {monday: Monday, saturday: Saturday}, multiple: true}\n',
    '      - {name: note, label: Note, type: text, when: {open_on: saturday}}\n',
  ])
    assert.ok(written.includes(want), 'types.yaml misses ' + JSON.stringify(want) + ':\n' + written);

  // opened again, the choice is still one of several
  ui.click(ui.q('section[data-source=offices] tr[data-type=office] [data-act=edit-type]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of the type');
  const again = fieldRows(ui).find((row) => input(row, 'label').value === 'Open on');
  assert.equal(input(again, 'multiple').checked, true);
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
});

// A type of their own has the other end of a field of references (a field "referring"): the field of references it is
// the other end of, as type and field, without "required"; a page of the type lists and changes the pages that name it
// (see referring.test.js).
test('A type of their own lists the pages of another type that name its pages', async (t) => {
  const { server, ui } = await open(t);
  ui.click(ui.q('[data-act=new-extension]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of a new extension');
  ui.set(input(ui.dialog(), 'extension-title'), 'Talks');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => card(ui, 'talks'), 'the new extension');
  const newType = async (title) => {
    ui.click(ui.q('section[data-source=talks] [data-act=new-type]'));
    await ui.waitFor(() => ui.dialog(), 'the dialog of a new type');
    ui.set(input(ui.dialog(), 'type-title'), title);
    for (const row of fieldRows(ui)) ui.click(ui.q('[data-act=remove-field]', row));
  };
  await newType('Talk');
  addField(ui, 'Speakers', 'references');
  await save(ui);
  await ui.waitFor(() => ui.q('section[data-source=talks] tr[data-type=talk]'), 'the talk');

  await newType('Speaker');
  const talks = addField(ui, 'Talks', 'referring');
  assert.equal(input(talks, 'required').closest('label').hidden, true, 'nothing to require');
  assert.equal(input(talks, 'of').closest('div').hidden, false, 'the field it is the other end of');
  assert.equal(input(talks, 'only').closest('.row').hidden, true, 'not what references name');
  ui.set(input(talks, 'of'), 'talk.speakers');
  await save(ui);
  await ui.waitFor(() => ui.q('section[data-source=talks] tr[data-type=speaker]'), 'the speaker');
  const written = fs.readFileSync(path.join(server.dir, 'extensions', 'talks', 'types.yaml'), 'utf8');
  assert.ok(
    written.includes('      - {name: talks, label: Talks, type: referring, of: talk.speakers}\n'),
    'types.yaml:\n' + written,
  );
});
