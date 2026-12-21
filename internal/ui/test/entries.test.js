'use strict';
// Lists of entries in the form (a field "list", see js/entries.js): an extension of the test defines a type "board"
// with a list of members, each with a name (the same in every language), a role, a date and a text. The entries are
// added, opened, moved and deleted as cards, edited as a table, and a translation has the texts of the entries of its
// original, by their ids.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, stagedFile } = require('./harness');

const BOARD = {
  '../extensions/board/extension.yaml': 'title: Board\nversion: 1.0.0\ndescription: The board of a club.\n',
  '../extensions/board/types.yaml': `types:
  board:
    title: Board
    fields:
      - name: members
        label: Members
        type: list
        max: 3
        fields:
          - {name: name, label: Name, type: text, required: true, translate: false}
          - {name: role, label: Role, type: text}
          - {name: from, label: From, type: date}
          - {name: about, label: About, type: textarea}
`,
  'sites/blog/board.yaml': `type: board
title: Board
fields:
  members:
    - id: anna1
      name: Anna Berg
      role: Chair
      from: "2026-01-01"
    - id: ben22
      name: Ben Cho
      role: Treasurer
`,
  'sites/blog/de/board.yaml': `type: board
title: Vorstand
meta:
  translation_of: ref:/board
fields:
  members:
    - id: anna1
      role: Vorsitzende
`,
};

async function open(t, hash, ready, files = {}) {
  const site = stagedFile('content/sites/blog/_site.yaml');
  const server = await startServer({
    files: {
      ...BOARD,
      'sites/blog/_site.yaml': site.replace('  theme: aurora\n', '  theme: aurora\n  extensions: [aurora, board]\n'),
      ...files,
    },
  });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t, { junk: true });
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}

const members = (ui) => ui.q('.entries-field[data-entries=members]');
const cards = (ui) => ui.qa('.entries-field[data-entries=members] .entries-list > [data-entry]');
const summaries = (ui) => cards(ui).map((card) => ui.text(card.querySelector('.entry-summary')));
const act = (root, name) => root.querySelector(':scope > .entry-head [data-act="' + name + '"]');

async function save(ui, server, file, pattern) {
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => pattern.test(server.read(file)), 'saved');
  return server.read(file);
}

test('Entries are added, opened, moved and deleted as cards, and saved with their ids', async (t) => {
  const file = 'sites/blog/board.yaml';
  const { server, ui } = await open(t, '#/edit/' + file, '.entries-field[data-entries=members]');
  const group = members(ui);
  assert.equal(group.getAttribute('role'), 'group');
  assert.equal(ui.text(ui.q('#' + group.getAttribute('aria-labelledby'))), 'Members');
  assert.deepEqual(summaries(ui), ['Anna Berg · Chair', 'Ben Cho · Treasurer']);
  assert.ok(
    cards(ui).every((card) => card.querySelector('.entry-body').hidden),
    'the entries begin closed',
  );

  // an entry opens to its fields; what is typed shows in its summary
  const ben = cards(ui)[1];
  ui.click(act(ben, 'toggle-entry'));
  assert.equal(act(ben, 'toggle-entry').getAttribute('aria-expanded'), 'true');
  const role = ben.querySelector('.schema-field[data-field=role] input');
  assert.equal(role.value, 'Treasurer');
  ui.set(role, 'Treasurer and secretary');
  assert.equal(ui.text(ben.querySelector('.entry-summary')), 'Ben Cho · Treasurer and secretary');

  // a new entry comes at the end, open, with an id of its own; then there are as many as there may be
  ui.click(ui.q('[data-act=add-entry]', group));
  const fresh = cards(ui)[2];
  assert.match(fresh.dataset.entry, /^[a-z][a-z0-9]{4}$/);
  assert.equal(ui.doc.activeElement, fresh.querySelector('.schema-field[data-field=name] input'));
  ui.set(ui.doc.activeElement, 'Cleo Diaz');
  assert.ok(ui.q('[data-act=add-entry]', group).disabled);
  assert.match(ui.text(group), /Mehr sind nicht vorgesehen \(3\)/);

  // up with the button, the focus stays with the entry; down with the arrow key on its handle
  ui.click(act(fresh, 'up'));
  assert.deepEqual(summaries(ui), ['Anna Berg · Chair', 'Cleo Diaz', 'Ben Cho · Treasurer and secretary']);
  assert.equal(ui.doc.activeElement, act(cards(ui)[1], 'up'));
  ui.key(act(cards(ui)[0], 'drag'), 'ArrowDown');
  assert.deepEqual(summaries(ui), ['Cleo Diaz', 'Anna Berg · Chair', 'Ben Cho · Treasurer and secretary']);
  assert.equal(ui.doc.activeElement, act(cards(ui)[1], 'drag'));

  // deleting asks first
  ui.click(act(cards(ui)[1], 'remove-entry'));
  await ui.waitFor(() => ui.dialog(), 'the question');
  assert.match(ui.text(ui.dialog()), /Der Eintrag „Anna Berg · Chair“ und alles darin wird entfernt/);
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => cards(ui).length === 2, 'the entry gone');
  assert.ok(!ui.q('[data-act=add-entry]', group).disabled);

  const id = cards(ui)[0].dataset.entry;
  const saved = await save(ui, server, file, /Cleo Diaz/);
  assert.match(
    saved,
    new RegExp(
      'members:\\n\\s+- id: ' +
        id +
        '\\n\\s+name: Cleo Diaz\\n\\s+- id: ben22\\n\\s+name: Ben Cho\\n' +
        '\\s+role: Treasurer and secretary\\n',
    ),
  );
  assert.doesNotMatch(saved, /anna1/);
});

test('As a table, the short fields of the entries are columns and the others open below the row', async (t) => {
  const { ui } = await open(t, '#/edit/sites/blog/board.yaml', '.entries-field[data-entries=members]');
  ui.click(ui.q('[data-act=entries-view]', members(ui)));
  const table = await ui.waitFor(() => ui.q('table.entries-table', members(ui)), 'the table');
  assert.equal(ui.q('[data-act=entries-view]', members(ui)).getAttribute('aria-pressed'), 'true');
  assert.deepEqual(
    ui.qa('thead th', table).map((th) => ui.text(th)),
    // "From" is a text the core translates: the labels of an entry's fields are translated like those of a page
    ['Verschieben', 'Name *', 'Rolle', 'Von', 'Aktionen'],
  );
  const anna = ui.q('tr[data-entry=anna1]', table);
  const name = ui.q('td[data-field=name] input', anna);
  assert.equal(name.getAttribute('aria-label'), 'Name – Anna Berg · Chair');
  assert.equal(name.getAttribute('aria-invalid'), 'false');
  ui.set(name, '');
  assert.equal(name.getAttribute('aria-invalid'), 'true', 'a required field that is empty is marked');
  ui.set(name, 'Anna Berg-Lund');

  // the text is no short field: it opens below the row
  const more = ui.q('[data-act=toggle-entry]', anna);
  assert.equal(more.getAttribute('aria-label'), 'Weitere Felder von „Anna Berg · Chair“');
  const below = ui.q('#' + more.getAttribute('aria-controls'));
  assert.ok(below.hidden);
  ui.click(more);
  assert.ok(!below.hidden && ui.q('.schema-field[data-field=about] textarea', below));
  assert.equal(ui.q('.schema-field[data-field=role]', below), null, 'the short ones are in the row');
  assert.deepEqual(JSON.parse(ui.window.localStorage.getItem('camus.entries.view')), { members: 'table' });
});

test('A translation has the texts of the entries of its original, by their ids', async (t) => {
  const file = 'sites/blog/de/board.yaml';
  const { server, ui } = await open(t, '#/edit/' + file, '.entries-field[data-entries=members]');
  const group = members(ui);
  assert.ok(group.classList.contains('translated'));
  assert.equal(ui.q('[data-act=add-entry]', group), null, 'the entries are those of the original');
  assert.equal(ui.q('[data-act=drag], [data-act=remove-entry]', group), null);
  assert.deepEqual(
    cards(ui).map((card) => card.dataset.entry),
    ['anna1', 'ben22'],
  );
  const [anna, ben] = cards(ui);
  const name = anna.querySelector('.schema-field[data-field=name]');
  assert.ok(name.hasAttribute('data-shared') && !name.querySelector('input'), 'the name is the same in every language');
  assert.equal(ui.text(name.querySelector('.shared-value')), 'Anna Berg');
  const role = anna.querySelector('.schema-field[data-field=role]');
  assert.equal(role.querySelector('input').value, 'Vorsitzende');
  assert.equal(ui.text(role.querySelector('.original-body')), 'Chair');
  assert.ok(anna.querySelector('[data-untranslated]').hidden);
  assert.ok(!ben.querySelector('[data-untranslated]').hidden, 'Ben’s role is not translated yet');
  assert.equal(ui.text(ben.querySelector('[data-untranslated]')), 'Noch nicht übersetzt');

  ui.set(ben.querySelector('.schema-field[data-field=role] input'), 'Kassenwart');
  assert.ok(ben.querySelector('[data-untranslated]').hidden);
  const saved = await save(ui, server, file, /Kassenwart/);
  assert.match(saved, /members:\n\s+- id: anna1\n\s+role: Vorsitzende\n\s+- id: ben22\n\s+role: Kassenwart\n/);
  assert.doesNotMatch(saved, /name:|from:/, 'what is the same in every language stays with the original');
});

// The fields of a content element are not the fields of the page: in a translation, an element's field of the same
// name as one the page shares with its original has an input, and shows no text of the original's page.
test('In a translation, the fields of a content element are its own', async (t) => {
  const file = 'sites/blog/de/posts/bilder.yaml';
  const { ui } = await open(t, '#/edit/' + file, '.el-card', {
    'sites/blog/posts/pictures.yaml':
      'type: article\ntitle: Pictures\nfields:\n  image: ref:/media/about.png\n  body: The text of the page.\n',
    [file]:
      'type: article\ntitle: Bilder\nmeta:\n  translation_of: ref:/posts/pictures\nfields:\n  elements:\n' +
      '    - {type: image, image: ref:/media/about.png, alt: Ein Bild}\n    - {type: text, body: Ein Text.}\n',
  });
  assert.ok(ui.qa('.schema-field[data-field=image][data-shared]').some((f) => !f.closest('.el-card')));
  const image = ui.q('.el-card[data-type=image] .schema-field[data-field=image]');
  assert.ok(!image.hasAttribute('data-shared') && image.querySelector('input'), 'the image of the element is its own');
  assert.equal(ui.q('.el-card .original-text'), null, 'the text of the page is not that of the element');
});

// The history names a value of an entry by the list, the entry (its first texts) and the label of its field.
test('What changed in an entry is named by its list, the entry and its field', async (t) => {
  const file = 'sites/blog/board.yaml';
  const { server, ui } = await open(t, '#/edit/' + file, '.entries-field[data-entries=members]');
  assert.equal((await server.api('POST', '/publish', { message: 'Board' })).status, 201);
  server.write(file, BOARD[file].replace('role: Treasurer', 'role: Treasurer and secretary'));
  await ui.go('#/history/' + file);
  const change = await ui.waitFor(() => ui.q('.history-change'), 'the changes');
  assert.equal(ui.text(ui.q('.history-field strong', change)), 'Members › Ben Cho · Treasurer and secretary › Rolle');
  assert.match(ui.text(change), /Treasurer → Treasurer and secretary/);
});

// The labels of the fields of an entry are translated by the extension, like those of the page: the board of the demo
// site, whose extension Demo has them in German, also those of a list in an entry.
test('The fields of an entry have the labels the extension translates', async (t) => {
  const { ui } = await open(t, '#/edit/sites/demo/team/board.yaml', '.entries-field[data-entries=committees]');
  const label = (root) => ui.text(ui.q(':scope > .schema-label', root)).replace(/ \*$/, '');
  assert.equal(label(members(ui).closest('.schema-field')), 'Mitglieder des Vorstands');
  const anna = cards(ui)[0];
  ui.click(act(anna, 'toggle-entry'));
  assert.equal(label(anna.querySelector('.schema-field[data-field=role]')), 'Amt');
  assert.equal(label(anna.querySelector('.schema-field[data-field=since]')), 'Seit');
  const events = ui.q('.entries-field[data-entries=committees] .entries-list > [data-entry]');
  ui.click(act(events, 'toggle-entry'));
  assert.equal(label(events.querySelector('.schema-field[data-field=task]')), 'Aufgabe');
  assert.equal(label(events.querySelector('.schema-field[data-field=members]')), 'Mitglieder');
});

test('Comments on the title and on a field of an entry: the words marked, the entry followed, lost with it', async (t) => {
  const file = 'sites/blog/board.yaml';
  const { server, ui } = await open(t, '#/edit/' + file, '.entries-field[data-entries=members]');
  const comments = async () => (await server.api('GET', '/tasks?subject=/' + file + '&state=open')).json.tasks;
  const comment = async (root, input, from, to, text) => {
    input.focus();
    input.setSelectionRange(from, to);
    await ui.waitFor(() => ui.q(':scope > [data-act=comment-field]', root), 'the button of the field');
    ui.click(ui.q(':scope > [data-act=comment-field]', root));
    await ui.waitFor(() => ui.dialog() && ui.q('[data-field=comment-text]', ui.dialog()), 'the dialog');
    const where = ui.text(ui.q('[data-info=comment-field]', ui.dialog()));
    ui.set(ui.q('[data-field=comment-text]', ui.dialog()), text);
    ui.click(ui.byText('.dialog footer button', 'Kommentieren'));
    await ui.waitFor(() => !ui.dialog(), 'written');
    return where;
  };
  const marked = () => ui.qa('.comment-marks .comment-mark').map((mark) => mark.textContent);

  // on words of the title: the words marked in a copy laid over the input
  const titleField = ui.q('.title-field');
  assert.match(await comment(titleField, ui.q('.title-input'), 0, 5, 'Board, or Executive board?'), /„Titel“/);
  await ui.waitFor(() => ui.q('.field-comments [data-comment]', titleField), 'the comment at the title');
  await ui.waitFor(() => marked().includes('Board'), 'the words marked');

  // on the role of the second member, which the server ties to its entry
  const ben = () => ui.q('[data-entry=ben22]', members(ui));
  ui.click(act(ben(), 'toggle-entry'));
  const role = () => ui.q('.schema-field[data-field=role]', ben());
  const where = await comment(role(), ui.q('input', role()), 0, 9, 'Is he still the treasurer?');
  assert.equal(where, 'Am Feld „Members › Ben Cho · Treasurer › Rolle“');
  let [, onRole] = (await comments()).sort((a, b) => a.title.localeCompare(b.title));
  assert.equal(onRole.title, 'Is he still the treasurer?');
  assert.deepEqual(
    [onRole.anchor.field, onRole.anchor.entry, onRole.anchor.quote],
    ['fields.members.1.role', 'ben22', 'Treasurer'],
  );
  await ui.waitFor(() => ui.q('.field-comments [data-comment]', role()) && marked().includes('Treasurer'), 'marked');

  // closed, the entry shows it below its head; moved up, the comment goes along, in the form and on the server
  ui.click(act(ben(), 'toggle-entry'));
  await ui.waitFor(() => ui.q(':scope > .field-comments [data-comment]', ben()), 'the comment below the head');
  await ui.waitFor(() => !marked().includes('Treasurer'), 'a closed entry shows no marks');
  ui.click(act(ben(), 'up'));
  await ui.waitFor(() => ben().dataset.index === '0', 'moved up');
  await ui.waitFor(() => ui.q(':scope > .field-comments [data-comment]', ben()), 'the comment went along');
  await save(ui, server, file, /members:\n {4}- id: ben22/);
  [, onRole] = (await comments()).sort((a, b) => a.title.localeCompare(b.title));
  assert.deepEqual(onRole.anchor_info, { field: 'fields.members.0.role' });

  // opened, its entry opens, and closed again, its words are chosen in the input
  ui.click(ui.q(':scope > .field-comments [data-comment]', ben()));
  await ui.waitFor(() => ui.dialog() && ui.q('.comment-thread', ui.dialog()), 'its dialog');
  assert.ok(!ui.q(':scope > .entry-body', ben()).hidden, 'the entry is open');
  ui.click(ui.byText('.dialog footer button', 'Schließen'));
  await ui.waitFor(() => !ui.dialog() && ui.doc.activeElement === ui.q('input', role()), 'the input has the focus');
  const input = ui.q('input', role());
  assert.equal(input.value.slice(input.selectionStart, input.selectionEnd), 'Treasurer');

  // the entry deleted: the comment stays, lost, at the list
  ui.click(act(ben(), 'remove-entry'));
  await ui.waitFor(() => ui.dialog(), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => !ben(), 'deleted');
  await save(ui, server, file, /^(?![\s\S]*ben22)/);
  [, onRole] = (await comments()).sort((a, b) => a.title.localeCompare(b.title));
  assert.deepEqual(onRole.anchor_info, { field: 'fields.members', lost: true });
  await ui.go('#/edit/' + file + '?comment=' + onRole.id);
  await ui.waitFor(() => ui.dialog() && ui.q('.comment-thread', ui.dialog()), 'opened again');
  ui.click(ui.byText('.dialog footer button', 'Schließen'));
  const list = () => ui.q('.schema-field[data-field=members]');
  await ui.waitFor(() => ui.q(':scope > .field-comments .chip.lost', list()), 'lost, at the list');
});
