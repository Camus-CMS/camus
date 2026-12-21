'use strict';
// Content elements in an entry of a list and in an object (a field of the kind "elements" in their fields): in the
// page each such list has its "add" button, named by its field, offers the elements its field holds, and changes go
// into the draft at their place in the entry; the small form of an entry leaves them to the page; the form edits them
// in the entry; the type editor offers them among the fields of an entry, not among those of the page. An extension of
// the test defines a type "club" with an object "office" and a list of teams, each with elements of its own.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { startServer, openUI, stagedFile } = require('./harness');

const CLUBS = {
  '../extensions/clubs/extension.yaml':
    'title: Clubs\nversion: 1.0.0\ndescription: The clubs of a town.\neditable: true\n',
  '../extensions/clubs/types.yaml': `types:
  club:
    title: Club
    fields:
      - {name: name, label: Name, type: text}
      - name: office
        label: Office
        type: object
        fields:
          - {name: street, label: Street, type: text}
          - {name: notes, label: Notes, type: elements}
      - name: teams
        label: Teams
        type: list
        fields:
          - {name: name, label: Team, type: text, required: true}
          - {name: more, label: More, type: elements, types: [text, button]}
`,
  'sites/blog/club.yaml': `type: club
title: Lindenhain Club
fields:
  name: Lindenhain Club
  office:
    street: 12 Linden Road
  teams:
    - id: juniors
      name: Juniors
      more:
        - {type: text, body: Training on Mondays}
    - id: seniors
      name: Seniors
`,
};

function serverFiles() {
  const site = stagedFile('content/sites/blog/_site.yaml');
  return {
    ...CLUBS,
    'sites/blog/_site.yaml': site.replace('  theme: aurora\n', '  theme: aurora\n  extensions: [aurora, clubs]\n'),
  };
}

async function open(t, hash, ready, opts = {}) {
  const server = await startServer({ files: serverFiles() });
  t.after(() => server.stop());
  const ui = await openUI(server, hash, opts);
  if (opts.url) ui.doc.addEventListener('camus:saved', (e) => e.preventDefault()); // jsdom cannot reload the page
  ui.closeAfter(t, { junk: !opts.url });
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}

const draftOf = async (server) => (await server.api('GET', '/models/sites/blog/club.yaml?draft=1')).json.yaml;
const posted = (ui) => ui.state.responses.filter((r) => r.path === '/_camus/api/elements');

test('In the page, the elements of an entry and of an object are added and removed where they stand', async (t) => {
  const { server, ui } = await open(t, '', '.camus-eltools', { url: '/club', ready: '.camus-bar' });
  const list = (listPath) => ui.q('[data-camus-elements="' + listPath + '"]');
  const addButton = (listPath) => ui.q(':scope > .camus-eladd button', list(listPath));
  assert.equal(ui.q('[data-camus-element="fields.teams.0.more.0"]').dataset.camusElementType, 'text');
  for (const listPath of ['fields.teams.0.more', 'fields.teams.1.more', 'fields.office.notes']) {
    assert.ok(addButton(listPath), 'every list of elements can take one: ' + listPath);
  }
  assert.equal(
    ui.text(ui.q(':scope > .camus-eladd .camus-eltype', list('fields.teams.1.more'))),
    'More',
    'a list is named by its field',
  );
  assert.equal(ui.q('[data-camus-elements="fields.teams"]'), null, 'the list of entries holds no elements itself');

  // the dialog offers the elements the field holds
  assert.deepEqual(await ui.offeredElements(addButton('fields.teams.1.more')), ['text', 'button']);
  await ui.addElement(addButton('fields.teams.1.more'), 'button');
  await ui.waitFor(() => posted(ui).length === 1, 'the insert');
  assert.equal(posted(ui)[0].status, 200);
  let draft = await draftOf(server);
  assert.match(draft, /\n {4}- id: seniors\n {6}name: Seniors\n {6}more:\n {8}- type: button\n/);

  // an element of an entry is removed from its list
  ui.click(ui.q(':scope > .camus-eltools [data-act=delete]', ui.q('[data-camus-element="fields.teams.0.more.0"]')));
  ui.click(ui.byText('.camus-dialog button', 'Löschen'));
  await ui.waitFor(() => posted(ui).length === 2, 'the removal');
  draft = await draftOf(server);
  assert.doesNotMatch(draft, /Training on Mondays/);
  assert.match(draft, /\n {4}- id: juniors\n {6}name: Juniors\n {6}more: \[\]\n/);

  // and one goes into an object that has none yet
  const offered = await ui.offeredElements(addButton('fields.office.notes'));
  assert.ok(offered.includes('columns'), 'a field without types holds every element');
  await ui.addElement(addButton('fields.office.notes'), 'text');
  await ui.waitFor(() => posted(ui).length === 3, 'the insert into the object');
  assert.equal(posted(ui)[2].status, 200);
  assert.match(await draftOf(server), /\n {2}office:\n {4}street: 12 Linden Road\n {4}notes:\n {6}- type: text\n/);
});

test('The small form of an entry leaves its elements to the page', async (t) => {
  const { ui } = await open(t, '', '.camus-bar', { url: '/club', ready: '.camus-bar' });
  await ui.waitFor(() => ui.q('[data-camus-item="fields.teams.0"] [data-act=edit-entry]'), 'the entry toolbars');
  ui.click(ui.q('[data-camus-item="fields.teams.0"] [data-act=edit-entry]'));
  const form = await ui.waitFor(() => ui.q('.camus-overlay form.camus-settings'), 'the small form of the entry');
  assert.deepEqual(
    ui.qa('.camus-setrow label', form).map((label) => ui.text(label)),
    ['Team *'],
  );
  assert.equal(
    ui.text(ui.q('.camus-hint', form)),
    'Die Elemente von „More“ änderst du in der Seite in diesem Eintrag, oder im Formular.',
  );
  ui.click(ui.byText('.camus-overlay button', 'Abbrechen'));
});

test('The form edits the elements of an entry in the entry', async (t) => {
  const file = 'sites/blog/club.yaml';
  const { server, ui } = await open(t, '#/edit/' + file, '.entries-field[data-entries=teams]');
  const teams = ui.q('.entries-field[data-entries=teams]');
  ui.click(ui.q('[data-entry=seniors] [data-act=toggle-entry]', teams));
  const editor = ui.q('[data-entry=seniors] .schema-field[data-field=more] .elements-editor', teams);
  assert.ok(editor, 'the entry has an editor of its elements');
  const add = () => ui.q(':scope > .el-add [data-act=add-element]', editor);
  assert.deepEqual(await ui.offeredElements(add()), ['text', 'button']);
  await ui.addElement(add(), 'text');
  const card = ui.q(':scope > .el-card[data-type=text]', editor);
  ui.set(ui.q('[data-field=body] textarea, [data-field=body] .block-field', card), 'Training on Thursdays');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /Training on Thursdays/.test(server.read(file)), 'saved');
  assert.match(
    server.read(file),
    /\n {4}- id: seniors\n {6}name: Seniors\n {6}more:\n {8}- type: text\n {10}body: Training on Thursdays\n/,
  );
});

test('The type editor offers content elements among the fields of an entry, not among those of the page', async (t) => {
  const { server, ui } = await open(t, '#/extensions/types', 'section[data-source=clubs] tr[data-type=club]');
  ui.click(ui.q('section[data-source=clubs] tr[data-type=club] [data-act=edit-type]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of the type');
  const input = (root, name) => root.querySelector('[data-input="' + name + '"]');
  const kindsOf = (row) => [...input(row, 'kind').options].map((option) => option.value);
  const rows = ui.qa('.dialog .type-field');
  const teams = rows.find((row) => input(row, 'label').value === 'Teams');
  const more = ui.qa('.type-field', ui.q('.type-entries', teams)).find((row) => input(row, 'label').value === 'More');
  assert.equal(input(more, 'kind').value, 'elements');
  assert.ok(!kindsOf(teams).includes('elements'), 'the page has its elements in the box of the type');
  ui.click(ui.q('[data-act=add-field]', ui.q('.type-entries', teams)));
  const added = ui.qa('.type-field', ui.q('.type-entries', teams)).at(-1);
  assert.ok(kindsOf(added).includes('elements'));
  ui.set(input(added, 'label'), 'Pictures');
  ui.set(input(added, 'kind'), 'elements');
  ui.click(ui.byText('footer button', 'Speichern', ui.dialog()));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  const written = fs.readFileSync(path.join(server.dir, 'extensions', 'clubs', 'types.yaml'), 'utf8');
  assert.match(written, / {10}- \{name: pictures, label: Pictures, type: elements\}\n/);
  assert.match(written, / {10}- \{name: more, label: More, type: elements, types: \[text, button\]\}\n/);
});
