'use strict';
// Values edited directly in the real page: a choice, a date, a date with a time, a link. The page shows them otherwise
// than they are stored ("Teilzeit" for part-time), so a click opens a small form; the value goes into the draft and the
// page reloads to show it.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, stagedFile } = require('./harness');

// The blog runs on Aurora; with the extension Club it has job offers, which Aurora shows with the views of the
// extension.
const SITE = stagedFile('content/sites/blog/_site.yaml').replace(
  '  theme: aurora\n',
  '  theme: aurora\n  extensions: [club]\n',
);
const JOB = `type: job
title: Trainerin gesucht
fields:
  location: Sporthalle   # wo
  employment: part-time
  deadline: "2026-11-30"
  apply_url: mailto:jugend@example.org
  teaser: Zwei Nachmittage pro Woche.
`;
const OPEN_JOB = 'type: job\ntitle: Kassenwart\nfields:\n  location: Vereinsheim\n';

async function editPage(t, url, files = {}) {
  const server = await startServer({
    files: {
      'sites/blog/_site.yaml': SITE,
      'sites/blog/jobs/trainerin.yaml': JOB,
      'sites/blog/jobs/kasse.yaml': OPEN_JOB,
      ...files,
    },
  });
  const ui = await openUI(server, '', { url, ready: '.camus-bar' });
  ui.closeAfter(t, { server });
  return { server, ui };
}

const field = (ui, p) => ui.q('[data-camus-field="' + p + '"]');
const form = (ui) => ui.q('.camus-overlay form.camus-settings');
async function open(ui, p) {
  await ui.waitFor(() => field(ui, p) && field(ui, p).getAttribute('aria-label'), 'the definition of ' + p);
  ui.click(field(ui, p));
  return ui.waitFor(() => form(ui), 'the form of ' + p);
}
const apply = (ui) => ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
const reloaded = (ui) => ui.waitFor(() => ui.state.navigations.length > 0, 'the page reloads to show the value');
// the answers to PATCH (the form also reads the stored values from the same address)
const patches = (ui, file) =>
  ui.state.responses.filter(
    (r) => r.path === '/_camus/api/models/sites/blog/' + file && r.json && 'comments_preserved' in r.json,
  );
async function draftOf(server, file) {
  const res = await server.api('GET', '/models/sites/blog/' + file + '?draft=1');
  assert.equal(res.json.draft, true, 'there is a draft');
  return res.json.yaml;
}

test('A choice: the page shows the label, the form offers the options of the field; the new value goes into the draft', async (t) => {
  const { server, ui } = await editPage(t, '/jobs/trainerin');
  const kind = field(ui, 'fields.employment');
  assert.equal(ui.text(kind), 'Part-time', 'the label in the language of the page');
  assert.equal(kind.getAttribute('role'), 'button');
  await open(ui, 'fields.employment');
  assert.equal(kind.getAttribute('aria-label'), '„Art der Stelle“ ändern: Part-time');
  const select = ui.q('select', form(ui));
  // an optional choice can be emptied; the options carry the labels of the definition, in the language of the UI
  assert.deepEqual(
    ui.qa('option', select).map((o) => [o.value, ui.text(o)]),
    [
      ['', '–'],
      ['volunteer', 'Ehrenamt'],
      ['part-time', 'Teilzeit'],
      ['full-time', 'Vollzeit'],
      ['internship', 'Praktikum'],
    ],
  );
  assert.equal(select.value, 'part-time');
  ui.set(select, 'full-time');
  apply(ui);
  await reloaded(ui);
  assert.equal(
    await draftOf(server, 'jobs/trainerin.yaml'),
    JOB.replace('employment: part-time', 'employment: full-time'),
    'only that line, the comment stays',
  );
  assert.equal(server.read('sites/blog/jobs/trainerin.yaml'), JOB, 'the page itself waits for "Save"');
});

test('A date: emptied, the optional field is left out; an offer without one invites to add it', async (t) => {
  const { server, ui } = await editPage(t, '/jobs/trainerin');
  const deadline = field(ui, 'fields.deadline');
  assert.equal(deadline.localName, 'time', 'the theme marks the date itself');
  await open(ui, 'fields.deadline');
  const input = ui.q('input', form(ui));
  assert.equal(input.type, 'date');
  assert.equal(input.value, '2026-11-30');
  assert.match(ui.text(form(ui)), /Leer: offen, bis die Stelle besetzt ist/, 'with the help text of the field');
  ui.set(input, '');
  apply(ui);
  await reloaded(ui);
  assert.deepEqual(
    patches(ui, 'jobs/trainerin.yaml').map((r) => r.status),
    [200],
  );
  assert.equal(await draftOf(server, 'jobs/trainerin.yaml'), JOB.replace('  deadline: "2026-11-30"\n', ''));
});

test('An empty value shows a placeholder; choosing one adds the field', async (t) => {
  const { server, ui } = await editPage(t, '/jobs/kasse');
  const deadline = field(ui, 'fields.deadline');
  await ui.waitFor(
    () => deadline.dataset.camusPlaceholder === 'Bewerbungsfrist hinzufügen …',
    'the translated placeholder',
  );
  assert.equal(ui.text(deadline), '');
  assert.equal(field(ui, 'fields.employment').dataset.camusPlaceholder, 'Art der Stelle hinzufügen …');
  await open(ui, 'fields.employment');
  assert.equal(ui.q('select', form(ui)).value, '', 'nothing chosen yet');
  ui.set(ui.q('select', form(ui)), 'volunteer');
  apply(ui);
  await reloaded(ui);
  assert.equal(await draftOf(server, 'jobs/kasse.yaml'), OPEN_JOB + '  employment: volunteer\n');
});

test('A link: the button does not lead away, a value that is no link is refused, cancelling changes nothing', async (t) => {
  const { ui } = await editPage(t, '/jobs/trainerin');
  const link = field(ui, 'fields.apply_url');
  assert.equal(link.localName, 'a');
  await ui.waitFor(() => link.getAttribute('aria-label'), 'the definition');
  const click = new ui.window.MouseEvent('click', { bubbles: true, cancelable: true });
  link.dispatchEvent(click);
  assert.ok(click.defaultPrevented, 'the link does not lead away while editing');
  await ui.waitFor(() => form(ui), 'the form');
  const input = ui.q('input', form(ui));
  assert.equal(input.value, 'mailto:jugend@example.org');
  ui.set(input, 'jugend@example.org');
  apply(ui);
  assert.match(ui.text(ui.q('.camus-problem')), /„Bewerbung“ muss ein Link sein/);
  assert.ok(form(ui), 'the form stays open');
  ui.key(form(ui), 'Escape');
  assert.equal(form(ui), null);
  await ui.settle();
  assert.equal(patches(ui, 'jobs/trainerin.yaml').length, 0, 'nothing was sent');
  assert.equal(ui.state.navigations.length, 0);
  assert.match(ui.text(ui.q('.camus-bar')), /Keine Änderungen/);
});

test('Typed text goes into the draft together with the value, in one request', async (t) => {
  const { server, ui } = await editPage(t, '/jobs/trainerin');
  ui.type(field(ui, 'fields.location'), 'Turnhalle');
  await open(ui, 'fields.apply_url');
  ui.set(ui.q('input', form(ui)), 'https://example.org/bewerbung');
  apply(ui);
  await reloaded(ui);
  assert.deepEqual(
    patches(ui, 'jobs/trainerin.yaml').map((r) => [r.status, r.json.draft]),
    [[200, true]],
  );
  assert.equal(
    await draftOf(server, 'jobs/trainerin.yaml'),
    JOB.replace('location: Sporthalle   # wo', 'location: Turnhalle   # wo').replace(
      'mailto:jugend@example.org',
      'https://example.org/bewerbung',
    ),
  );
});

test('The time of an event: start and end in one form, the end not before the start, "all day" for a date alone', async (t) => {
  const file = 'events/open-source-fair-nordhafen-2026.yaml';
  const { server, ui } = await editPage(t, '/events/open-source-fair-nordhafen-2026');
  const before = server.read('sites/blog/' + file);
  await open(ui, 'fields.start');
  assert.deepEqual(
    ui.qa('.camus-setrow > label', form(ui)).map((l) => ui.text(l)),
    ['Beginn *', 'Ende'],
    'the end belongs to the start (not_before)',
  );
  const [start, end] = ui.qa('.camus-setrow input:not([type=checkbox])', form(ui));
  assert.deepEqual(
    [start.type, start.value, end.type, end.value],
    ['date', '2026-11-26', 'date', '2026-11-27'],
    'a date alone is all day',
  );
  const allDay = ui.qa('.camus-check input', form(ui));
  assert.deepEqual(
    allDay.map((c) => c.checked),
    [true, true],
  );
  ui.set(end, '2026-11-01');
  apply(ui);
  assert.match(ui.text(ui.q('.camus-problem')), /„Ende“ liegt vor „Beginn“/);
  // with a time: the end on the evening of the first day
  ui.check(allDay[1], false);
  assert.equal(end.type, 'datetime-local');
  ui.set(end, '2026-11-26T20:00');
  apply(ui);
  await reloaded(ui);
  assert.equal(
    await draftOf(server, file),
    before.replace('end: "2026-11-27"', 'end: "2026-11-26T20:00"'),
    'only the end changed',
  );
});

test('An article: its date in the byline is a value of its metadata', async (t) => {
  const { server, ui } = await editPage(t, '/posts/hello-camus');
  const file = 'sites/blog/posts/hello-camus.yaml';
  const date = /date: "?([\d-]+)"?/.exec(server.read(file))[1];
  assert.equal(field(ui, 'meta.date').dataset.camusKind, 'datetime');
  await open(ui, 'meta.date');
  assert.equal(ui.q('input', form(ui)).value, date);
  ui.set(ui.q('input', form(ui)), '2026-01-02');
  apply(ui);
  await reloaded(ui);
  assert.match(await draftOf(server, 'posts/hello-camus.yaml'), /\n {2}date: "2026-01-02"/);
});

const POST = `type: article
title: Summer party
meta:
  date: "2026-06-01"
  author: Anna Miller
  tags: [Extensions, Party]
fields:
  teaser: A day in the park.
  body: Bring a cake.
`;
const BARE_POST = 'type: article\ntitle: Notes\nfields:\n  body: Some words.\n';
const POSTS = { 'sites/blog/posts/party.yaml': POST, 'sites/blog/posts/notes.yaml': BARE_POST };

test('An article: a click on the author in the byline changes them, not the words around the name', async (t) => {
  const { server, ui } = await editPage(t, '/posts/party', POSTS);
  const author = field(ui, 'meta.author');
  assert.equal(ui.text(author), 'by Anna Miller');
  await open(ui, 'meta.author');
  assert.equal(author.getAttribute('aria-label'), '„Autor oder Autorin“ ändern: by Anna Miller');
  const input = ui.q('input', form(ui));
  assert.equal(input.value, 'Anna Miller', 'the name alone');
  ui.set(input, 'Ben Clark');
  apply(ui);
  await reloaded(ui);
  assert.equal(await draftOf(server, 'posts/party.yaml'), POST.replace('Anna Miller', 'Ben Clark'));
});

test('An article: a click on its tags changes them, with the tags of the site as suggestions', async (t) => {
  const { server, ui } = await editPage(t, '/posts/party', POSTS);
  assert.deepEqual(
    ui.qa('li', field(ui, 'meta.tags')).map((li) => ui.text(li)),
    ['Extensions', 'Party'],
  );
  await open(ui, 'meta.tags');
  assert.equal(field(ui, 'meta.tags').getAttribute('aria-label'), '„Schlagwörter“ ändern: Extensions, Party');
  const input = ui.q('.camus-tag-input input', form(ui));
  const list = ui.q('.camus-tag-suggestions', form(ui));
  assert.equal(input.value, 'Extensions, Party');
  assert.ok(list.hidden, 'no suggestions before anything is typed');
  // "Operat…" is completed from the tags of the other posts
  await ui.waitFor(() => {
    ui.set(input, 'Extensions, Party, Operat');
    return !list.hidden;
  }, 'suggestions');
  assert.deepEqual(
    ui.qa('.camus-tag-suggestion', list).map((li) => li.firstChild.textContent),
    ['Operations'],
  );
  // Escape closes the list and leaves the form open
  ui.key(input, 'Escape');
  assert.ok(list.hidden && form(ui));
  ui.set(input, 'Extensions, Operat');
  ui.key(input, 'ArrowDown');
  ui.key(input, 'Enter');
  assert.equal(input.value, 'Extensions, Operations, ');
  ui.set(input, 'Extensions, Operations, operations, ');
  apply(ui);
  await reloaded(ui);
  assert.equal(
    await draftOf(server, 'posts/party.yaml'),
    POST.replace('[Extensions, Party]', '[Extensions, Operations]'),
    'in brackets as before, without the repeat that differs only in case',
  );
});

test('An article without an author and tags has a place for each while editing, and none for visitors', async (t) => {
  const { server, ui } = await editPage(t, '/posts/notes', POSTS);
  await ui.waitFor(() => /hinzufügen/.test(field(ui, 'meta.tags').dataset.camusPlaceholder), 'the placeholders');
  assert.equal(field(ui, 'meta.author').dataset.camusPlaceholder, 'Autor oder Autorin hinzufügen …');
  assert.equal(field(ui, 'meta.tags').dataset.camusPlaceholder, 'Schlagwörter hinzufügen …');
  await open(ui, 'meta.tags');
  ui.set(ui.q('.camus-tag-input input', form(ui)), 'Notes, Office');
  apply(ui);
  await reloaded(ui);
  assert.match(await draftOf(server, 'posts/notes.yaml'), /\nmeta:\n {2}tags:\n {4}- Notes\n {4}- Office\n/);
});

test('An article of the newspaper: its author, its date and its tags are values too', async (t) => {
  const server = await startServer({
    sites: ['blog', 'demo', 'rundschau'],
    files: {
      'site-store/blog.yaml': 'hosts: [blog.localtest.me]\nlanguages: [en, de]\n',
      'site-store/rundschau.yaml': 'hosts: [rundschau.localtest.me, 127.0.0.1]\n',
    },
  });
  t.after(() => server.stop());
  const ui = await openUI(server, '', { url: '/kultur/jazzkeller-40', ready: '.camus-bar' });
  ui.closeAfter(t);
  assert.deepEqual(
    ['meta.author', 'meta.date', 'meta.tags'].map((p) => field(ui, p) && field(ui, p).dataset.camusKind),
    ['value', 'datetime', 'value'],
  );
});
