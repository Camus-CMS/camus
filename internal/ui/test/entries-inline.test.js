'use strict';
// A list of entries edited directly in the page (inline/entries.js): an extension of the test defines a type "board"
// with a list of members, shown by the template of lists Camus comes with. Every entry gets a toolbar (drag it
// elsewhere, earlier, later, edit it in a small form, delete it), the end of the list adds one, and the values of an
// entry are edited where they stand. Every change goes into the draft at once and the page reloads to show it.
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
        fields:
          - {name: name, label: Name, type: text, required: true, translate: false}
          - {name: role, label: Role, type: text}
          - {name: from, label: From, type: date}
`,
  'sites/blog/board.yaml': `type: board
title: Board
fields:
  members:
    - id: anna1
      name: Anna Berg
      role: Chair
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
    - id: ben22
      role: Kassenwart
`,
};

async function editPage(t, url, files = {}) {
  const site = stagedFile('content/sites/blog/_site.yaml');
  const server = await startServer({
    files: {
      ...BOARD,
      ...files,
      'sites/blog/_site.yaml': site.replace('  theme: aurora\n', '  theme: aurora\n  extensions: [aurora, board]\n'),
    },
  });
  const ui = await openUI(server, '', { url, ready: '.camus-bar' });
  ui.closeAfter(t, { server });
  return { server, ui };
}

const LIST = 'fields.members';
const list = (ui) => ui.q('[data-camus-field="' + LIST + '"]');
const item = (ui, i) => ui.q('[data-camus-item="' + LIST + '.' + i + '"]');
// the members are short values: the template shows them as a table, and the toolbar of a row is in its last cell
const tool = (ui, i, act) => ui.q(':scope > td:last-child > .camus-eltools [data-act=' + act + ']', item(ui, i));
const adder = (ui) => ui.q('.camus-entryadd [data-act=add-entry]', list(ui));
const decorated = (ui) => ui.waitFor(() => list(ui) && adder(ui), 'the tools of the list');
const reloaded = (ui) => ui.waitFor(() => ui.state.navigations.length > 0, 'the page reloads to show the list');
const form = (ui) => ui.q('.camus-overlay form[data-entry-form]');
const input = (ui, label) => {
  const labelEl = ui.qa('label', form(ui)).find((l) => ui.text(l).replace(/ \*$/, '') === label);
  return labelEl && ui.q('#' + labelEl.getAttribute('for'), form(ui));
};
async function draftOf(server, file) {
  const res = await server.api('GET', '/models/sites/blog/' + file + '?draft=1');
  assert.equal(res.json.draft, true, 'there is a draft');
  return res.json.yaml;
}

test('Every entry of a list gets a toolbar, and its values are edited where they stand', async (t) => {
  const { ui } = await editPage(t, '/board');
  await decorated(ui);
  assert.equal(list(ui).dataset.camusKind, 'list');
  assert.equal(item(ui, 0).tagName, 'TR', 'a row of the table');
  assert.deepEqual(
    ui.qa('.camus-eltools', list(ui)).map((bar) => bar.getAttribute('aria-label')),
    ['Anna Berg · Chair', 'Ben Cho · Treasurer'],
    'each named by its first texts',
  );
  assert.deepEqual(
    ui.qa('[data-act]', ui.q('.camus-eltools', item(ui, 1))).map((b) => [b.dataset.act, b.getAttribute('aria-label')]),
    [
      ['drag', '„Ben Cho · Treasurer“ verschieben (Pfeiltasten)'],
      ['earlier', '„Ben Cho · Treasurer“ weiter nach vorn'],
      ['later', '„Ben Cho · Treasurer“ weiter nach hinten'],
      ['edit-entry', '„Ben Cho · Treasurer“ bearbeiten'],
      ['remove', '„Ben Cho · Treasurer“ löschen'],
    ],
  );
  assert.equal(tool(ui, 0, 'earlier').disabled, true, 'the first cannot go earlier');
  assert.equal(tool(ui, 1, 'later').disabled, true, 'the last cannot go later');
  assert.equal(ui.text(adder(ui)), 'Eintrag hinzufügen');
  const role = ui.q('[data-camus-field="fields.members.1.role"]', item(ui, 1));
  assert.ok(role, 'the role is a field of its own');
  assert.equal(role.dataset.camusKind, 'text');
});

test('Later goes into the draft as the whole list, with the ids of the entries', async (t) => {
  const { server, ui } = await editPage(t, '/board');
  await decorated(ui);
  ui.click(tool(ui, 0, 'later'));
  await reloaded(ui);
  assert.match(
    await draftOf(server, 'board.yaml'),
    /members:\n\s+- id: ben22\n\s+name: Ben Cho\n\s+role: Treasurer\n\s+- id: anna1\n\s+name: Anna Berg\n/,
  );
  assert.equal(server.read('sites/blog/board.yaml'), BOARD['sites/blog/board.yaml'], 'the page waits for "Save"');
});

test('An entry is edited in a small form, and a new one gets its id from the server', async (t) => {
  const { server, ui } = await editPage(t, '/board');
  await decorated(ui);
  ui.click(adder(ui));
  await ui.waitFor(() => form(ui), 'the form of a new entry');
  assert.equal(form(ui).getAttribute('aria-label'), 'Neuer Eintrag in „Members“');
  assert.equal(ui.doc.activeElement, input(ui, 'Name'), 'the first field has the focus');
  ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
  assert.match(ui.text(ui.q('.camus-problem', form(ui))), /Name/, 'the name is required');
  ui.set(input(ui, 'Name'), 'Cleo Diaz');
  ui.set(input(ui, 'Von'), '2026-03-01'); // "From", as the core translates it
  ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
  await reloaded(ui);
  assert.match(
    await draftOf(server, 'board.yaml'),
    /role: Treasurer\n\s+- id: [a-z][a-z0-9]{3,15}\n\s+name: Cleo Diaz\n\s+from: "?2026-03-01"?\n/,
  );
});

test('Deleting an entry asks first', async (t) => {
  const { server, ui } = await editPage(t, '/board');
  await decorated(ui);
  ui.click(tool(ui, 1, 'remove'));
  const question = await ui.waitFor(() => ui.q('.camus-overlay .camus-dialog'), 'the question');
  assert.match(ui.text(question), /Der Eintrag „Ben Cho · Treasurer“ und alles darin wird entfernt/);
  ui.click(ui.byText('.camus-overlay button', 'Löschen'));
  await reloaded(ui);
  const draft = await draftOf(server, 'board.yaml');
  assert.match(draft, /anna1/);
  assert.doesNotMatch(draft, /ben22|Ben Cho/);
});

test('In a translation the entries are the original’s: only their texts are marked, by their ids', async (t) => {
  const { ui } = await editPage(t, '/de/board');
  await ui.waitFor(() => ui.q('[data-camus-field="fields.members.0.role"]'), 'the translated role');
  assert.equal(list(ui), null, 'which entries there are is the original’s');
  assert.equal(ui.q('[data-camus-item]'), null);
  assert.equal(ui.q('.camus-entryadd'), null);
  // Ben is the second entry of the original and the first of the translation; Anna's role is not translated yet
  const roles = ui.qa('[data-camus-field$=".role"]');
  assert.deepEqual(
    roles.map((role) => [role.dataset.camusField, ui.text(role)]),
    [['fields.members.0.role', 'Kassenwart']],
  );
  assert.match(ui.text(ui.doc.body), /Chair/, 'the role of the original, where there is no translation');
});

test('The cards of the element “cards” are entries of a list in the page too, and not in its settings', async (t) => {
  const page = `type: page
title: Cards
fields:
  elements:
    - type: cards
      title: What we do
      cards:
        - {id: concerts, title: Concerts, text: Six a season.}
        - {id: readings, title: Readings}
`;
  const { server, ui } = await editPage(t, '/cards', { 'sites/blog/cards.yaml': page });
  const CARDS = 'fields.elements.0.cards';
  const cards = () => ui.q('[data-camus-field="' + CARDS + '"]');
  const add = () => ui.q('.camus-entryadd [data-act=add-entry]', cards());
  await ui.waitFor(() => cards() && add(), 'the tools of the cards');
  assert.deepEqual(
    ui.qa('.camus-eltools', cards()).map((bar) => bar.getAttribute('aria-label')),
    ['Concerts · Six a season.', 'Readings'],
  );
  const element = ui.q('[data-camus-element="fields.elements.0"]');
  ui.click(ui.q(':scope > .camus-eltools [data-act=settings]', element));
  const settings = await ui.waitFor(() => ui.q('.camus-settings'), 'the settings of the element');
  const labels = ui.qa('label', settings).map((label) => ui.text(label).replace(/ \*$/, ''));
  assert.ok(labels.includes('Format der Bilder') && !labels.includes('Karten'), labels.join(', '));
  ui.click(ui.byText('.camus-overlay button', 'Abbrechen'));
  ui.click(add());
  await ui.waitFor(() => form(ui), 'the form of a new card');
  ui.set(input(ui, 'Überschrift'), 'Walks');
  ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
  await reloaded(ui);
  assert.match(
    await draftOf(server, 'cards.yaml'),
    /- id: readings\n\s+title: Readings\n\s+- id: [a-z][a-z0-9]{3,15}\n\s+title: Walks\n/,
  );
});

test('A list shown as a description list stays one: terms stay terms, the toolbars go into the descriptions, adding beside it', async (t) => {
  const page = `type: page
title: Figures
fields:
  elements:
    - type: stats
      title: In numbers
      figures:
        - {id: members, value: "120", label: Members}
        - {id: concerts, value: "6", label: Concerts a season}
`;
  const { ui } = await editPage(t, '/figures', { 'sites/blog/figures.yaml': page });
  const figures = () => ui.q('[data-camus-field="fields.elements.0.figures"]');
  const add = await ui.waitFor(
    () => figures() && ui.q('.camus-entryadd [data-act=add-entry]'),
    'the tools of the figures',
  );
  const list = figures();
  assert.equal(list.tagName, 'DL');
  assert.deepEqual(
    [...list.children].map((group) => [...group.children].map((child) => child.tagName)),
    [
      ['DT', 'DD'],
      ['DT', 'DD'],
    ],
    'a description list holds groups of terms and descriptions only',
  );
  assert.deepEqual(
    ui.qa('.camus-eltools', list).map((bar) => [bar.parentElement.tagName, bar.getAttribute('aria-label')]),
    [
      ['DD', '120 · Members'],
      ['DD', '6 · Concerts a season'],
    ],
    'the toolbar of a figure is in its description',
  );
  const label = ui.q('dt', list);
  assert.equal(label.getAttribute('contenteditable'), 'true', 'what it counts is typed in place');
  assert.equal(label.getAttribute('role'), null, 'and stays a term: the list holds those only');
  assert.equal(add.closest('.camus-entryadd'), list.nextElementSibling, 'adding is beside the list');
});
