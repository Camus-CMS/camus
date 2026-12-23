'use strict';
// A service of the extension Civic services, edited in the real page: every field of it shows, also a text of several
// lines the page shows as a list (the documents) and the other names it shows in a sentence; each is a value whose
// small form has the input of its field. The lists of its life events, offices and contact persons name pages of one
// type each, and the pickers, in the page and in the form, offer only those.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, stagedFile } = require('./harness');

const SERVICE = 'leistungen/personalausweis.yaml';
const STORED = stagedFile('content/sites/lindenhain/' + SERVICE);
const OFFICES = [
  '/dienststellen/bauaufsicht',
  '/dienststellen/betriebshof',
  '/dienststellen/buergerbuero',
  '/dienststellen/ordnungsamt',
  '/dienststellen/soziales',
  '/dienststellen/stadtkasse',
  '/dienststellen/standesamt',
  '/dienststellen/zulassungsstelle',
];

// The town Lindenhain on Agora, opened on 127.0.0.1 (where the other tests have the blog).
async function editPage(t, url) {
  const server = await startServer({
    sites: ['blog', 'demo', 'lindenhain'],
    files: {
      'site-store/blog.yaml': 'hosts: [blog.localtest.me]\nlanguages: [en, de]\n',
      'site-store/lindenhain.yaml': 'hosts: [lindenhain.localtest.me, 127.0.0.1]\n',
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
async function draftOf(server) {
  const res = await server.api('GET', '/models/sites/lindenhain/' + SERVICE + '?draft=1');
  assert.equal(res.json.draft, true, 'there is a draft');
  return res.json.yaml;
}

test('Every field of a service is marked in the page, each with the kind its input needs', async (t) => {
  const { ui } = await editPage(t, '/leistungen/personalausweis');
  await ui.waitFor(() => field(ui, 'fields.documents').getAttribute('aria-label'), 'the values');
  const marked = Object.fromEntries(
    ui.qa('[data-camus-field]').map((n) => [n.dataset.camusField, n.dataset.camusKind]),
  );
  assert.deepEqual(marked, {
    title: 'text',
    'fields.teaser': 'plain',
    'fields.aliases': 'value',
    'fields.online': 'url',
    'fields.appointment': 'url',
    'fields.requirements': 'blocks',
    'fields.documents': 'value',
    'fields.fees': 'value',
    'fields.duration': 'text',
    'fields.deadlines': 'text',
    'fields.forms': 'references',
    'fields.offices': 'references',
    'fields.contacts': 'references',
    'fields.legal': 'value',
    'fields.easy': 'blocks',
    'fields.body': 'blocks',
    'fields.life_events': 'references',
    'fields.service_key': 'text',
  });
  assert.equal(field(ui, 'fields.online').dataset.camusPlaceholder, 'Link zum Online-Antrag hinzufügen …');
});

test('The documents: a text box with one entry per line; a new line goes into the draft', async (t) => {
  const { server, ui } = await editPage(t, '/leistungen/personalausweis');
  assert.equal(ui.qa('li', field(ui, 'fields.documents')).length, 3, 'the page shows the lines as a list');
  await open(ui, 'fields.documents');
  const box = ui.q('textarea', form(ui));
  assert.ok(box, 'a text box');
  assert.equal(box.value.split('\n').length, 3);
  ui.set(box, box.value + '\nDie Meldebescheinigung');
  apply(ui);
  await reloaded(ui);
  assert.equal(
    await draftOf(server),
    STORED.replace(
      '    Bei Kindern: die Geburtsurkunde\n',
      '    Bei Kindern: die Geburtsurkunde\n    Die Meldebescheinigung\n',
    ),
    'only the lines of the documents',
  );
});

test('The other names: tags, separated by commas, saved as a list', async (t) => {
  const { server, ui } = await editPage(t, '/leistungen/personalausweis');
  assert.match(ui.text(field(ui, 'fields.aliases')), /Perso, Ausweis, Identitätskarte/, 'in a sentence');
  await open(ui, 'fields.aliases');
  const input = ui.q('.camus-tag-input input', form(ui));
  assert.equal(input.value, 'Perso, Ausweis, Identitätskarte');
  assert.match(ui.text(form(ui)), /durch Kommas getrennt/, 'as the help of the field says');
  ui.set(input, 'Perso, ,  Ausweisdokument  ,');
  apply(ui);
  await reloaded(ui);
  assert.match(
    await draftOf(server),
    /\n {2}aliases: \[Perso, Ausweisdokument\]\n {2}life_events:/,
    'empty entries are left out',
  );
});

test('The offices of a service: the picker in the page offers only offices', async (t) => {
  const { ui } = await editPage(t, '/leistungen/personalausweis');
  const add = () => ui.q('.camus-refadd [data-act=add-page]', field(ui, 'fields.offices'));
  await ui.waitFor(add, 'the tools of the list');
  ui.click(add());
  const picker = await ui.waitFor(
    () => ui.qa('.camus-overlay .camus-dialog').find((d) => ui.q('.camus-pageitem', d)),
    'the page picker',
  );
  assert.deepEqual(
    ui
      .qa('.camus-pageitem small', picker)
      .map((s) => ui.text(s))
      .sort(),
    OFFICES,
  );
  ui.key(picker, 'Escape');
});

test('The contact persons of a service: the picker of the form offers only contact persons', async (t) => {
  const server = await startServer({ sites: ['blog', 'demo', 'lindenhain'] });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/edit/sites/lindenhain/' + SERVICE);
  ui.closeAfter(t);
  const add = () => ui.q('[data-field=contacts] [data-act=add-ref]');
  await ui.waitFor(add, 'the contact persons');
  ui.click(add());
  await ui.waitFor(() => ui.q('.dialog .picker-item'), 'the picker');
  const urls = ui.qa('.dialog .picker-item small').map((s) => ui.text(s).trim());
  assert.equal(urls.length, 11, 'the eleven contact persons');
  assert.ok(
    urls.every((u) => u.startsWith('/ansprechpersonen/')),
    urls.join(', '),
  );
  ui.key(ui.q('.dialog'), 'Escape');
});
