'use strict';
// The kinds of field for a time of day, an e-mail address, a phone number and a color, and a choice of several
// (schema.FieldDef.Multiple), and of a range on a slider, in the form (js/schema-form.js), the table of entries
// (js/entries.js) and the small form in the page (inline/values.js); and the conditions of the fields of a form page,
// whose setting "Only when the field" suggests the inputs and choices of the same form (schema.FormConditions), in the
// form and in the settings of an element in the page. An extension of the test defines a type "office" with all of
// them.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, stagedFile } = require('./harness');

const OFFICES = {
  '../extensions/offices/extension.yaml': 'title: Offices\nversion: 1.0.0\ndescription: The offices of a club.\n',
  '../extensions/offices/types.yaml': `types:
  office:
    title: Office
    fields:
      - {name: opens, label: Opens at, type: time}
      - {name: email, label: E-mail, type: email}
      - {name: phone, label: Phone, type: phone}
      - {name: color, label: Color, type: color}
      - name: days
        label: Open on
        type: select
        options: [mon, tue, sat]
        labels: {mon: Monday, tue: Tuesday, sat: Saturday}
        multiple: true
      - {name: saturday, label: On Saturdays, type: text, when: {days: sat}}
      - {name: seats, label: Seats, type: range, min: 10, max: 40, step: 5}
      - name: staff
        label: Staff
        type: list
        fields:
          - {name: name, label: Name, type: text}
          - {name: mail, label: Mail, type: email}
          - {name: badge, label: Badge, type: color}
          - {name: from, label: From, type: time}
`,
  'sites/blog/office.yaml': `type: office
title: Town office
fields:
  opens: 7:30 pm
  email: ada(at)example.org
  phone: +49 30 1234567
  color: "#1D5FA8"
  days: [mon]
  seats: 25
  staff:
    - id: ada01
      name: Ada
      mail: ada@example.org
      badge: "#aa0000"
      from: "09:00"
`,
  'sites/blog/contact.yaml': `type: form
title: Write to us
fields:
  inputs:
    - {type: form-input, label: Your name, kind: text}
    - type: form-choice
      label: Are you a member?
      options: |
        Yes
        No
    - {type: form-input, label: Member number, kind: text, when_field: Are you a member?, when_values: "Yes"}
    - {type: form-choice, label: Topic, options: "Tickets\\nProgram"}
`,
};

function serverFiles() {
  const site = stagedFile('content/sites/blog/_site.yaml');
  return {
    ...OFFICES,
    'sites/blog/_site.yaml': site.replace('  theme: aurora\n', '  theme: aurora\n  extensions: [aurora, offices]\n'),
  };
}

async function open(t, hash, ready, opts = {}) {
  const server = await startServer({ files: serverFiles() });
  t.after(() => server.stop());
  const ui = await openUI(server, hash, opts);
  ui.closeAfter(t, { junk: !opts.url });
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}

const box = (ui, name) => ui.q('.schema-field[data-field="' + name + '"]');
const problemOf = (ui, name) => {
  const el = ui.q(':scope > .field-problem', box(ui, name));
  return el.hidden ? '' : ui.text(el);
};

test('The form has inputs of their kinds for a time, an e-mail address, a phone number, a color and a choice of several', async (t) => {
  const file = 'sites/blog/office.yaml';
  const { server, ui } = await open(t, '#/edit/' + file, '.schema-field[data-field=days]');
  const email = ui.q('input', box(ui, 'email'));
  const phone = ui.q('input', box(ui, 'phone'));
  assert.deepEqual([email.type, phone.type], ['email', 'tel'], 'a phone shows the keyboard of digits');
  assert.equal(problemOf(ui, 'email'), 'Ist keine E-Mail-Adresse wie ada@example.org.');
  assert.equal(problemOf(ui, 'phone'), '');
  ui.set(email, 'ada@example.org');
  assert.equal(problemOf(ui, 'email'), '');
  ui.set(phone, 'call us');
  assert.equal(problemOf(ui, 'phone'), 'Ist keine Telefonnummer: Ziffern, Leerzeichen und + ( ) - / .');
  ui.set(phone, '+49 (30) 123-45');

  // a time the input for one cannot show stays as text, to be put right
  const opens = ui.q('input', box(ui, 'opens'));
  assert.deepEqual([opens.type, opens.value], ['text', '7:30 pm']);
  assert.equal(problemOf(ui, 'opens'), 'Ist keine Uhrzeit wie 19:30.');
  ui.set(opens, '19:30');
  assert.equal(problemOf(ui, 'opens'), '');

  // a color: its code, and the picker of the browser beside it, which follows the code and sets it
  const code = ui.q('input.color-code', box(ui, 'color'));
  const picker = ui.q('input[type=color]', box(ui, 'color'));
  assert.equal(ui.q('label', box(ui, 'color')).htmlFor, code.id, 'the label names the code');
  assert.deepEqual([code.value, picker.value], ['#1D5FA8', '#1d5fa8']);
  assert.equal(picker.getAttribute('aria-label'), 'Farbe von „Color“ wählen');
  ui.set(code, 'blue');
  assert.equal(problemOf(ui, 'color'), 'Ist keine Farbe: # und sechs hexadezimale Ziffern wie #1d5fa8.');
  ui.set(picker, '#00aa55');
  assert.equal(code.value, '#00aa55');
  assert.equal(problemOf(ui, 'color'), '');

  // a choice of several: a box for each option, in a group named by the label of the field
  const group = ui.q('.choice-boxes', box(ui, 'days'));
  assert.equal(group.getAttribute('role'), 'group');
  assert.equal(ui.text(ui.q('#' + group.getAttribute('aria-labelledby'))), 'Open on');
  const boxes = ui.qa('input[type=checkbox]', group);
  assert.deepEqual(
    boxes.map((input) => [ui.text(input.closest('label')), input.checked]),
    [
      ['Monday', true],
      ['Tuesday', false],
      ['Saturday', false],
    ],
  );
  // a field shown on a condition that names the choice of several: while one of its options is ticked
  assert.equal(box(ui, 'saturday').hidden, true);
  ui.check(boxes[2], true);
  assert.equal(box(ui, 'saturday').hidden, false, 'open on Saturdays');
  ui.set(ui.q('input', box(ui, 'saturday')), 'Only in the morning');
  ui.check(boxes[1], true);
  ui.check(boxes[1], false);

  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /saturday: Only in the morning/.test(server.read(file)), 'saved');
  const saved = server.read(file);
  for (const want of [
    /opens: "19:30"\n/,
    /email: ada@example\.org\n/,
    /phone: "\+49 \(30\) 123-45"\n/,
    /color: "#00aa55"\n/,
    /days: \[mon, sat\]\n/,
  ])
    assert.match(saved, want);
});

test('A range is set on a slider in its bounds and its steps, and cleared again', async (t) => {
  const file = 'sites/blog/office.yaml';
  const { server, ui } = await open(t, '#/edit/' + file, '.schema-field[data-field=seats]');
  const slider = ui.q('input[type=range]', box(ui, 'seats'));
  const shown = ui.q('output', box(ui, 'seats'));
  const clear = ui.q('[data-act=clear-range]', box(ui, 'seats'));
  assert.equal(ui.q('label', box(ui, 'seats')).htmlFor, slider.id, 'the label names the slider');
  assert.deepEqual([slider.min, slider.max, slider.step, slider.value], ['10', '40', '5', '25']);
  assert.deepEqual([ui.text(shown), ui.text(clear), clear.hidden], ['25', 'Leeren', false]);
  ui.set(slider, '35');
  assert.equal(ui.text(shown), '35', 'the number beside the slider follows it');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /\n {2}seats: 35\n/.test(server.read(file)), 'saved');

  // cleared, the range has no number: the slider stands faded at the smallest value
  ui.click(clear);
  assert.deepEqual([ui.text(shown), slider.value, clear.hidden], ['–', '10', true]);
  assert.ok(slider.classList.contains('unset'));
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => !/seats:/.test(server.read(file)), 'saved without the range');
});

test('In the page, a range is shown with a bar and set on a slider in the small form', async (t) => {
  const { server, ui } = await open(t, '', '.camus-bar', { url: '/office', ready: '.camus-bar' });
  const field = (path) => ui.q('[data-camus-field="' + path + '"]');
  const form = () => ui.q('.camus-overlay form.camus-settings');
  await ui.waitFor(() => field('fields.seats') && field('fields.seats').getAttribute('aria-label'), 'the definitions');
  assert.equal(ui.text(field('fields.seats')), '25');
  const bar = ui.q('span[aria-hidden=true] span', field('fields.seats'));
  assert.match(bar.getAttribute('style'), /width:50%/, '25 lies halfway between 10 and 40');

  ui.click(field('fields.seats'));
  await ui.waitFor(() => form(), 'the small form of the range');
  const slider = ui.q('input[type=range]', form());
  assert.deepEqual([slider.min, slider.max, slider.step, slider.value], ['10', '40', '5', '25']);
  ui.set(slider, '15');
  assert.equal(ui.text(ui.q('output', form())), '15');
  ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
  await ui.waitFor(() => ui.state.navigations.length > 0, 'the page reloads to show the value');
  const res = await server.api('GET', '/models/sites/blog/office.yaml?draft=1');
  assert.match(res.json.yaml, /\n {2}seats: 15\n/);
});

test('In the table of entries, a cell has the input of the kind of its field', async (t) => {
  const { ui } = await open(t, '#/edit/sites/blog/office.yaml', '.entries-field[data-entries=staff]');
  const staff = ui.q('.entries-field[data-entries=staff]');
  ui.click(ui.q('[data-act=entries-view]', staff));
  const table = await ui.waitFor(() => ui.q('table.entries-table', staff), 'the table');
  const cell = (name) => ui.q('tr[data-entry=ada01] td[data-field=' + name + '] .entry-cell', table);
  assert.equal(ui.q('input', cell('mail')).type, 'email');
  assert.equal(ui.q('input', cell('mail')).getAttribute('aria-label'), 'Mail – Ada · ada@example.org');
  assert.deepEqual([ui.q('input', cell('from')).type, ui.q('input', cell('from')).value], ['time', '09:00']);
  assert.equal(ui.q('input.color-code', cell('badge')).value, '#aa0000');
  assert.equal(ui.q('input[type=color]', cell('badge')).value, '#aa0000');
});

test('In the page, a choice of several is ticked in the small form, an address and a number typed in inputs of their kinds', async (t) => {
  const { server, ui } = await open(t, '', '.camus-bar', { url: '/office', ready: '.camus-bar' });
  const field = (path) => ui.q('[data-camus-field="' + path + '"]');
  const form = () => ui.q('.camus-overlay form.camus-settings');
  await ui.waitFor(() => field('fields.days') && field('fields.days').getAttribute('aria-label'), 'the definitions');
  assert.equal(ui.text(field('fields.days')), 'Monday');
  // while the page is edited, an address is no link: a click changes it
  assert.equal(ui.q('a', field('fields.phone')), null);
  assert.equal(ui.text(field('fields.phone')), '+49 30 1234567');
  const swatch = ui.q('span[aria-hidden=true]', field('fields.color'));
  assert.ok(swatch && /background/.test(swatch.getAttribute('style')), 'a color with a swatch of it');
  assert.equal(ui.text(field('fields.color')), '#1D5FA8');

  ui.click(field('fields.email'));
  await ui.waitFor(() => form(), 'the small form of the address');
  const address = ui.q('input', form());
  assert.deepEqual([address.type, address.value], ['email', 'ada(at)example.org']);
  ui.set(address, 'ada at example.org');
  ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
  assert.ok(form() && address.validity.typeMismatch, 'the browser keeps what is no address from being applied');
  ui.click(ui.byText('.camus-overlay button', 'Abbrechen'));
  // a number the browser lets through is checked all the same
  ui.click(field('fields.phone'));
  await ui.waitFor(() => form(), 'the small form of the phone');
  assert.equal(ui.q('input', form()).type, 'tel');
  ui.set(ui.q('input', form()), 'call us');
  ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
  assert.equal(
    ui.text(ui.q('.camus-problem', form())),
    '„Telefon“: Ist keine Telefonnummer: Ziffern, Leerzeichen und + ( ) - / .',
  );
  ui.click(ui.byText('.camus-overlay button', 'Abbrechen'));

  ui.click(field('fields.days'));
  await ui.waitFor(() => form(), 'the small form of the days');
  const group = ui.q('.camus-choices', form());
  assert.deepEqual([group.getAttribute('role'), group.getAttribute('aria-label')], ['group', 'Open on']);
  const boxes = ui.qa('input[type=checkbox]', group);
  assert.deepEqual(
    boxes.map((input) => input.checked),
    [true, false, false],
  );
  ui.check(boxes[0], false);
  ui.check(boxes[2], true);
  ui.check(boxes[1], true);
  ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
  await ui.waitFor(() => ui.state.navigations.length > 0, 'the page reloads to show the value');
  const res = await server.api('GET', '/models/sites/blog/office.yaml?draft=1');
  assert.match(res.json.yaml, /days: \[tue, sat\]\n/, 'the options ticked, in their order');
});

test('The setting “Only when the field” of a field of a form suggests the other fields of the same form', async (t) => {
  const { server, ui } = await open(t, '#/edit/sites/blog/contact.yaml', '.elements-editor');
  const cards = ui.qa('.schema-field[data-field=inputs] .elements-editor[data-depth="0"] > .el-card');
  assert.equal(cards.length, 4);
  const when = ui.q(':scope > .el-body [data-field=when_field] input', cards[2]);
  assert.equal(when.value, 'Are you a member?');
  when.focus();
  assert.deepEqual(
    ui.qa('#' + when.getAttribute('list') + ' option').map((option) => option.value),
    ['Your name', 'Are you a member?', 'Topic'],
  );
  const values = ui.q(':scope > .el-body [data-field=when_values] textarea', cards[2]);
  assert.equal(values.value, 'Yes');
  const is = ui.q(':scope > .el-body [data-field=when_is] select', cards[3]);
  assert.deepEqual(
    ui.qa('option', is).map((option) => ui.text(option)),
    ['–', 'einer dieser Werte', 'keiner dieser Werte', 'ausgefüllt', 'leer', 'mehr als', 'weniger als'],
  );
  // a field names the others, not itself
  const own = ui.q(':scope > .el-body [data-field=when_field] input', cards[3]);
  own.focus();
  assert.deepEqual(
    ui.qa('#' + own.getAttribute('list') + ' option').map((option) => option.value),
    ['Your name', 'Are you a member?', 'Member number'],
  );
  // a field the form does not have, an option the choice does not offer: named while typed
  const problemIn = (card, name) => {
    const el = ui.q(':scope > .el-body [data-field=' + name + '] > .field-problem', card);
    return el.hidden ? '' : ui.text(el);
  };
  ui.set(own, 'Shoe size');
  assert.equal(problemIn(cards[3], 'when_field'), 'Das Formular hat kein anderes Feld, das so heißt.');
  ui.set(values, 'yes\nMaybe');
  assert.equal(problemIn(cards[2], 'when_values'), '„Are you a member?“ hat keine Möglichkeit „Maybe“.');
  ui.set(values, 'yes');
  assert.equal(problemIn(cards[2], 'when_values'), '', 'upper and lower case alike');
  ui.set(own, 'Member number');
  assert.equal(problemIn(cards[3], 'when_field'), '');
  ui.set(is, 'filled');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(
    () =>
      /label: Topic(.|\n)*when_field: Member number(.|\n)*when_is: filled/.test(server.read('sites/blog/contact.yaml')),
    'saved',
  );
});

test('In the page, the settings of a field of a form suggest the other fields of the same form', async (t) => {
  const { ui } = await open(t, '', '.camus-bar', { url: '/contact', ready: '.camus-bar' });
  const wrapper = await ui.waitFor(
    () => ui.q('[data-camus-element="fields.inputs.2"] > .camus-eltools [data-act=settings]'),
    'the tools of the member number',
  );
  ui.click(wrapper);
  const dialog = await ui.waitFor(() => ui.q('.camus-settings'), 'the settings');
  const row = ui
    .qa('.camus-setrow', dialog)
    .find((r) => ui.text(r.querySelector('label')).replace(/ \*$/, '') === 'Nur wenn das Feld');
  const input = ui.q('input', row);
  assert.equal(input.value, 'Are you a member?');
  input.focus();
  assert.deepEqual(
    ui.qa('#' + input.getAttribute('list') + ' option').map((option) => option.value),
    ['Your name', 'Are you a member?', 'Topic'],
  );
  ui.click(ui.byText('.camus-overlay button', 'Abbrechen'));
});

// The list of its fields is required, so the new page has it, empty; the first one is added in the page itself, whose
// form is switched off while it is edited, but not the tools in it (see render.Env.switchedOff).
test('A new form page takes its first field in the page', async (t) => {
  const { server, ui } = await open(t, '#/content/blog', 'tr[data-name="contact.yaml"]');
  ui.click(ui.byText('button', 'Neue Seite'));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  ui.set(ui.q('.dialog input[aria-label=Titel]'), 'Registration');
  ui.set(ui.q('.dialog select[aria-label=Typ]'), 'form');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => server.exists('sites/blog/registration.yaml'), 'the page');
  assert.match(server.read('sites/blog/registration.yaml'), /^ {2}inputs: \[\]$/m);

  const page = await openUI(server, '', { url: '/registration', ready: '.camus-bar' });
  page.closeAfter(t);
  const add = () => page.q('[data-camus-elements="fields.inputs"] > .camus-eladd button');
  await page.addElement(await page.waitFor(add, 'the button for the first field'), 'form-input');
  await page.waitFor(() => page.state.navigations.length, 'the page loads anew with the field');
  const added = page.state.responses.filter((response) => response.path === '/_camus/api/elements');
  assert.deepEqual(
    added.map((response) => response.status),
    [200],
  );
});
