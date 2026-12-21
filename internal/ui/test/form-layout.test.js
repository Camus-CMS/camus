'use strict';
// The layout of the form of a type (schema/layout.go, js/schema-form.js, js/field-rules.js): an extension of the test
// defines a type "vacancy" whose fields stand in two tabs, two of them side by side, some shown only while others have
// certain values (one of them, none of them, more than a number), a text with a length and one with a pattern. The form
// shows the tabs with the number of their problems, the widths, the conditions, a counter of characters and the
// problems of a text; the table of entries and the small form of an entry in the page follow the conditions too. The
// form of an entry of the tasks, and the metadata, have tabs of their own.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, stagedFile } = require('./harness');

const JOBS = {
  '../extensions/jobs/extension.yaml': 'title: Jobs\nversion: 1.0.0\ndescription: Vacancies of a club.\n',
  '../extensions/jobs/types.yaml': `types:
  vacancy:
    title: Vacancy
    groups:
      - {name: offer, label: Offer}
      - {name: apply, label: Applying, help: How and until when.}
    fields:
      - {name: place, label: Place, type: text, width: 1/2, placeholder: "e.g. Town hall"}
      - {name: kind, label: Kind of work, type: select, options: [volunteer, part-time, full-time], width: 1/2}
      - {name: hours, label: Hours a week, type: number, required: true, when: {kind: part-time}}
      - {name: overtime, label: Overtime, type: text, when: {hours: {more: 10}, kind: {not: volunteer}}}
      - {name: summary, label: Summary, type: textarea, min_length: 10, max_length: 40}
      - name: tasks
        label: Tasks
        type: list
        groups: [{name: what, label: What}, {name: leading, label: Leading}]
        fields:
          - {name: task, label: Task, type: text, required: true}
          - {name: lead, label: Leads, type: boolean, group: leading}
          - {name: who, label: Who leads, type: text, when: {lead: true}, group: leading}
      - {name: reference, label: Reference, type: text, pattern: "[A-Z]{2}-[0-9]{4}", group: apply}
      - {name: open, label: Open, type: boolean, group: apply}
      - {name: deadline, label: Apply by, type: date, required: true, when: {open: true}, group: apply}
    meta_groups:
      - {name: general, label: General}
      - {name: search, label: Search engines}
    meta:
      - {name: keywords, label: Keywords, type: text, group: search}
`,
  'sites/blog/vacancy.yaml': `type: vacancy
title: Choir leader
fields:
  kind: volunteer
  summary: Short
  reference: ab-12
  tasks:
    - id: task1
      task: Lead the choir
      lead: true
      who: Anna Berg
    - id: task2
      task: Bake a cake
`,
};

function serverFiles() {
  const site = stagedFile('content/sites/blog/_site.yaml');
  return {
    ...JOBS,
    'sites/blog/_site.yaml': site.replace('  theme: aurora\n', '  theme: aurora\n  extensions: [aurora, jobs]\n'),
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

test('The fields stand in tabs, as wide as they say, and show only while their condition holds', async (t) => {
  const file = 'sites/blog/vacancy.yaml';
  const { server, ui } = await open(t, '#/edit/' + file, '.schema-tabs');
  const tabs = ui.qa('[role=tab]', ui.q('#tab-offer').parentElement); // those of the type, not of its metadata
  assert.deepEqual(
    tabs.map((tab) => ui.text(tab.firstChild)),
    ['Offer', 'Applying'],
  );
  assert.deepEqual(
    tabs.map((tab) => tab.getAttribute('aria-selected')),
    ['true', 'false'],
  );
  const [offer, apply] = tabs.map((tab) => ui.q('#' + tab.getAttribute('aria-controls')));
  assert.equal(offer.getAttribute('role'), 'tabpanel');
  assert.ok(!offer.hidden && apply.hidden, 'the panel of the first tab');
  assert.ok(offer.contains(box(ui, 'place')) && offer.contains(box(ui, 'tasks')), 'a field without a tab: the first');
  assert.ok(apply.contains(box(ui, 'reference')) && apply.contains(box(ui, 'deadline')));
  assert.equal(ui.text(ui.q('.schema-group-help', apply)), 'How and until when.');

  // two fields side by side, on the grid of the panel
  assert.ok(offer.classList.contains('schema-grid'));
  assert.deepEqual(
    [box(ui, 'place').dataset.width, box(ui, 'kind').dataset.width, box(ui, 'summary').dataset.width],
    ['1/2', '1/2', undefined],
  );
  assert.equal(ui.q('input', box(ui, 'place')).placeholder, 'e.g. Town hall');

  // the hours show only for part-time work, the deadline only while applications are open
  assert.ok(box(ui, 'hours').hidden && box(ui, 'deadline').hidden);
  // the summary is too short, the reference has not the form asked for: a problem in each tab
  const summary = ui.q('textarea', box(ui, 'summary'));
  const counter = ui.q('#' + summary.getAttribute('aria-describedby'));
  assert.equal(ui.text(counter), '5 von höchstens 40 Zeichen');
  assert.equal(problemOf(ui, 'summary'), 'Mindestens 10 Zeichen, jetzt 5.');
  assert.equal(problemOf(ui, 'reference'), 'Hat nicht die Form, die das Feld verlangt.');
  const badges = () => tabs.map((tab) => (tab.querySelector('.tab-problems').hidden ? '' : ui.text(tab.lastChild)));
  assert.deepEqual(badges(), ['1 Problem', '1 Problem']);

  ui.set(ui.q('select', box(ui, 'kind')), 'part-time');
  assert.ok(!box(ui, 'hours').hidden, 'part-time work has hours');
  assert.equal(problemOf(ui, 'hours'), 'Pflichtfeld');
  assert.deepEqual(badges(), ['2 Probleme', '1 Problem']);
  assert.ok(box(ui, 'overtime').hidden, 'no overtime without hours');
  ui.set(ui.q('input', box(ui, 'hours')), '8');
  assert.ok(box(ui, 'overtime').hidden, 'nor at eight hours');
  ui.set(ui.q('input', box(ui, 'hours')), '12');
  assert.ok(!box(ui, 'overtime').hidden, 'more than ten hours, and not as a volunteer');
  ui.set(summary, 'Leads the choir on Thursdays and Sundays.');
  assert.equal(ui.text(counter), '41 von höchstens 40 Zeichen');
  assert.ok(counter.classList.contains('over'));
  assert.equal(problemOf(ui, 'summary'), 'Höchstens 40 Zeichen, jetzt 41.');
  ui.set(summary, 'Leads the choir on Thursdays.');
  assert.deepEqual(badges(), ['', '1 Problem']);

  // the arrow keys go from tab to tab
  ui.key(tabs[0], 'ArrowRight');
  assert.equal(tabs[1].getAttribute('aria-selected'), 'true');
  assert.equal(ui.doc.activeElement, tabs[1]);
  assert.ok(offer.hidden && !apply.hidden);
  ui.set(ui.q('input', box(ui, 'reference')), 'CH-26');
  assert.equal(problemOf(ui, 'reference'), 'Hat nicht die Form, die das Feld verlangt.', 'two letters, four digits');
  ui.set(ui.q('input', box(ui, 'reference')), 'CH-2026');
  assert.equal(problemOf(ui, 'reference'), '');
  ui.check(ui.q('input', box(ui, 'open')), true);
  assert.ok(!box(ui, 'deadline').hidden);
  assert.deepEqual(badges(), ['', '1 Problem'], 'the deadline is required now');
  ui.key(tabs[1], 'Home');
  assert.equal(tabs[0].getAttribute('aria-selected'), 'true');

  // a field that does not show keeps its value
  ui.set(ui.q('select', box(ui, 'kind')), 'volunteer');
  assert.ok(box(ui, 'hours').hidden && box(ui, 'overtime').hidden);
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /reference: CH-2026/.test(server.read(file)), 'saved');
  assert.match(server.read(file), /kind: volunteer\n(.|\n)*hours: 12\n/);
});

test('The form of an entry and the metadata stand in tabs of their own', async (t) => {
  const { ui } = await open(t, '#/edit/sites/blog/vacancy.yaml', '.entries-field[data-entries=tasks]');
  const panelOf = (tab) => ui.q('#' + tab.getAttribute('aria-controls'));
  const tabsOf = (list) => ui.qa('[role=tab]', list);
  const card = (id) => ui.q('.entries-field[data-entries=tasks] [data-entry=' + id + ']');
  ui.click(ui.q('[data-act=toggle-entry]', card('task1')));
  const tablist = ui.q('.entry-body .schema-tabs', card('task1'));
  assert.equal(tablist.getAttribute('aria-label'), 'Tasks');
  const [what, leading] = tabsOf(tablist);
  assert.deepEqual([ui.text(what.firstChild), ui.text(leading.firstChild)], ['What', 'Leading']);
  const field = (id, name) => ui.q('.schema-field[data-field="' + name + '"]', card(id));
  assert.ok(panelOf(what).contains(field('task1', 'task')) && !panelOf(what).hidden);
  assert.ok(panelOf(leading).contains(field('task1', 'who')) && panelOf(leading).hidden);
  ui.click(leading);
  assert.ok(!panelOf(leading).hidden && panelOf(what).hidden, 'the leader of the choir');
  // the tabs of each entry are its own
  const second = tabsOf(ui.q('.entry-body .schema-tabs', card('task2')));
  assert.notEqual(second[0].id, what.id);
  assert.ok(panelOf(second[1]).contains(field('task2', 'lead')));

  // the metadata: the shared fields in the first tab, a field of the type in the one it names
  const metaTabs = tabsOf(ui.q('#meta-tab-general').parentElement);
  assert.equal(metaTabs[0].parentElement.getAttribute('aria-label'), 'Metadaten');
  assert.deepEqual(
    metaTabs.map((tab) => ui.text(tab.firstChild)),
    ['General', 'Search engines'],
  );
  assert.ok(panelOf(metaTabs[0]).contains(box(ui, 'date')) && panelOf(metaTabs[0]).contains(box(ui, 'description')));
  assert.ok(panelOf(metaTabs[1]).contains(box(ui, 'keywords')) && panelOf(metaTabs[1]).hidden);
  ui.key(metaTabs[0], 'ArrowRight');
  assert.ok(!panelOf(metaTabs[1]).hidden);
});

test('In the table of entries, a cell shows only while the condition of its field holds', async (t) => {
  const { ui } = await open(t, '#/edit/sites/blog/vacancy.yaml', '.entries-field[data-entries=tasks]');
  const tasks = ui.q('.entries-field[data-entries=tasks]');
  ui.click(ui.q('[data-act=entries-view]', tasks));
  const table = await ui.waitFor(() => ui.q('table.entries-table', tasks), 'the table');
  const cell = (id, name) => ui.q('tr[data-entry=' + id + '] td[data-field=' + name + '] .entry-cell', table);
  assert.equal(cell('task1', 'who').hidden, false, 'the choir has a leader');
  assert.equal(cell('task2', 'who').hidden, true, 'the cake has none');
  ui.check(ui.q('input', cell('task2', 'lead')), true);
  assert.equal(cell('task2', 'who').hidden, false);
});

test('In the page, a field that does not show is left out, and the small form of an entry follows the conditions', async (t) => {
  const { ui } = await open(t, '', '.camus-bar', { url: '/vacancy', ready: '.camus-bar' });
  const field = (path) => ui.q('[data-camus-field="' + path + '"]');
  await ui.waitFor(() => field('fields.place').dataset.camusPlaceholder === 'e.g. Town hall', 'the own placeholder');
  assert.equal(field('fields.hours'), null, 'a volunteer has no hours');
  assert.equal(field('fields.tasks.1.who'), null, 'the cake has no leader');
  assert.ok(field('fields.tasks.0.who'), 'the choir has one');

  const adder = await ui.waitFor(() => ui.q('.camus-entryadd [data-act=add-entry]', field('fields.tasks')), 'tools');
  ui.click(adder);
  const form = await ui.waitFor(() => ui.q('.camus-overlay form[data-entry-form]'), 'the form of a new entry');
  const row = (label) =>
    ui.qa('.camus-setrow', form).find((r) => ui.text(r.querySelector('label')).replace(/ \*$/, '') === label);
  assert.equal(row('Who leads').hidden, true);
  assert.equal(ui.doc.activeElement, ui.q('input', row('Task')));
  ui.check(ui.q('input', row('Leads')), true);
  assert.equal(row('Who leads').hidden, false, 'once ticked, the leader is asked for');
  ui.check(ui.q('input', row('Leads')), false);
  assert.equal(row('Who leads').hidden, true);
  ui.click(ui.byText('.camus-overlay button', 'Abbrechen'));
});
