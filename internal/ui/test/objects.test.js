'use strict';
// A group of fields that belong together (a field of the kind "object", see schema/object.go): in the form its fields
// stand in a group of their own, shown on their conditions among them and kept in the page as one mapping; in a list of
// entries it is part of the form of an entry; in the page its fields are edited in place, and in the small form of an
// entry as a group; the type editor makes one with its fields. An extension of the test defines a type "club" with an
// object "office" and a list of teams, each with an object "coach".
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
          - {name: street, label: Street, type: text, required: true}
          - {name: open, label: Open, type: boolean}
          - {name: hours, label: Opening hours, type: text, when: {open: true}}
      - name: teams
        label: Teams
        type: list
        fields:
          - {name: name, label: Team, type: text, required: true}
          - name: coach
            label: Coach
            type: object
            fields:
              - {name: person, label: Name, type: text, required: true}
              - {name: mail, label: Mail, type: email}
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
      coach:
        person: Ada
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
  const server = await startServer({ files: serverFiles(), ...(opts.server || {}) });
  t.after(() => server.stop());
  const ui = await openUI(server, hash, opts);
  ui.closeAfter(t, { junk: !opts.url });
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}

const box = (ui, name, root) => ui.q('.schema-field[data-field="' + name + '"]', root);
const problemOf = (ui, field) => {
  const el = ui.q(':scope > .field-problem', field);
  return el.hidden ? '' : ui.text(el);
};

test('The fields of an object stand in a group of their own and go into the page as one mapping', async (t) => {
  const file = 'sites/blog/club.yaml';
  const { server, ui } = await open(t, '#/edit/' + file, '.object-fields[data-object=office]');
  const office = ui.q('.object-fields[data-object=office]');
  assert.equal(office.getAttribute('role'), 'group');
  assert.equal(
    ui.text(ui.q('#' + office.getAttribute('aria-labelledby'))),
    'Office',
    'the group is named by its label',
  );
  const street = ui.q('input', box(ui, 'street', office));
  assert.equal(street.value, '12 Linden Road');
  assert.equal(ui.q('label', box(ui, 'street', office)).htmlFor, street.id);
  // a field of the object shows on the condition of another of the same object
  assert.equal(box(ui, 'hours', office).hidden, true);
  ui.check(ui.q('input[type=checkbox]', box(ui, 'open', office)), true);
  assert.equal(box(ui, 'hours', office).hidden, false, 'shown once the office is open');
  ui.set(ui.q('input', box(ui, 'hours', office)), 'Tuesdays, 5 to 7 pm');
  // a required field of the object is asked for while the object has a value
  ui.set(street, '');
  assert.equal(problemOf(ui, box(ui, 'street', office)), 'Pflichtfeld');
  ui.set(street, '14 Linden Road');
  assert.equal(problemOf(ui, box(ui, 'street', office)), '');

  // the object in an entry of a list is part of the form of the entry
  const teams = ui.q('.entries-field[data-entries=teams]');
  ui.click(ui.q('[data-entry=juniors] [data-act=toggle-entry]', teams));
  const coach = ui.q('[data-entry=juniors] .object-fields[data-object=coach]', teams);
  assert.equal(ui.q('input', box(ui, 'person', coach)).value, 'Ada');
  ui.set(ui.q('input', box(ui, 'mail', coach)), 'ada@example.org');

  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /hours: Tuesdays/.test(server.read(file)), 'saved');
  const saved = server.read(file);
  assert.match(saved, /\n {2}office:\n {4}street: 14 Linden Road\n {4}open: true\n {4}hours: Tuesdays, 5 to 7 pm\n/);
  assert.match(saved, /\n {6}coach:\n {8}person: Ada\n {8}mail: ada@example\.org\n/);

  // emptied, the object leaves the entry
  for (const name of ['person', 'mail']) ui.set(ui.q('input', box(ui, name, coach)), '');
  assert.equal(problemOf(ui, box(ui, 'person', coach)), '', 'an empty object asks for nothing');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => !/coach:/.test(server.read(file)), 'saved without the coach');
});

test('In the page, a field of an object is edited in place, and an object in the small form of an entry', async (t) => {
  const { server, ui } = await open(t, '', '.camus-bar', { url: '/club', ready: '.camus-bar' });
  const field = (fieldPath) => ui.q('[data-camus-field="' + fieldPath + '"]');
  const form = () => ui.q('.camus-overlay form.camus-settings');
  await ui.waitFor(
    () => field('fields.office.open') && field('fields.office.open').getAttribute('aria-label'),
    'marks',
  );
  assert.equal(ui.text(field('fields.office.street')), '12 Linden Road');
  assert.equal(field('fields.office'), null, 'the object carries no mark of its own');

  // a yes or no of the object, in the small form of a value: its definition is found in the object
  ui.click(field('fields.office.open'));
  await ui.waitFor(() => form(), 'the small form of the value');
  ui.check(ui.q('input[type=checkbox]', form()), true);
  ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
  await ui.waitFor(() => ui.state.navigations.length > 0, 'the page reloads to show the value');
  let res = await server.api('GET', '/models/sites/blog/club.yaml?draft=1');
  assert.match(res.json.yaml, /\n {2}office:\n {4}street: 12 Linden Road\n {4}open: true\n/);

  // the small form of an entry has the fields of its object in a group named by its label
  ui.click(ui.q('[data-camus-item="fields.teams.0"] [data-act=edit-entry]'));
  await ui.waitFor(() => form(), 'the small form of the entry');
  const group = ui.q('.camus-object', form());
  assert.equal(group.getAttribute('role'), 'group');
  assert.equal(ui.text(ui.q('#' + group.getAttribute('aria-labelledby'))), 'Coach');
  const inputs = ui.qa('input', group);
  assert.deepEqual(
    inputs.map((input) => [ui.text(ui.q('label[for="' + input.id + '"]', group)), input.value]),
    [
      ['Name *', 'Ada'],
      ['Mail', ''],
    ],
  );
  // a field of the object is checked as one of the entry is
  ui.set(inputs[0], '');
  ui.set(inputs[1], 'ada@example.org');
  ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
  assert.equal(ui.text(ui.q('.camus-problem', form())), '„Coach“: „Name“ ist ein Pflichtfeld.');
  ui.set(inputs[0], 'Ada');
  ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
  await ui.waitFor(() => ui.state.navigations.length > 1, 'the page reloads to show the entry');
  res = await server.api('GET', '/models/sites/blog/club.yaml?draft=1');
  assert.match(res.json.yaml, /coach:\n {8}person: Ada\n {8}mail: ada@example\.org\n/);
});

test('The type editor makes a group of fields with its fields', async (t) => {
  const { server, ui } = await open(t, '#/extensions/types', 'section[data-source=clubs] tr[data-type=club]');
  ui.click(ui.q('section[data-source=clubs] tr[data-type=club] [data-act=edit-type]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog of the type');
  const input = (root, name) => root.querySelector('[data-input="' + name + '"]');
  const office = ui.qa('.dialog .type-field').find((row) => input(row, 'label').value === 'Office');
  assert.equal(input(office, 'kind').value, 'object');
  const entries = ui.q('.type-entries', office);
  assert.equal(ui.text(ui.q('strong', entries)), 'Felder der Gruppe');
  assert.equal(ui.q('.type-entry-tabs', entries).hidden, true, 'a group of fields has no tabs');
  ui.click(ui.q('[data-act=add-field]', entries));
  const town = ui.qa('.type-field', entries).at(-1);
  ui.set(input(town, 'label'), 'Town');
  ui.click(ui.byText('footer button', 'Speichern', ui.dialog()));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  const written = fs.readFileSync(path.join(server.dir, 'extensions', 'clubs', 'types.yaml'), 'utf8');
  assert.match(
    written,
    / {6}- name: office\n {8}label: Office\n {8}type: object\n {8}fields:\n(.*\n){3} {10}- \{name: town, label: Town, type: text\}\n/,
  );
});
