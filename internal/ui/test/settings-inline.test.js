'use strict';
// The settings of the page in direct editing ("Page settings …" in the menu "More", inline/settings.js): the fields of
// its metadata that the page does not show, in one small form; what the theme shows is changed where it stands.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

// An article in the built-in theme, which shows its date and its tags, but not its author.
const ARTICLE = 'sites/demo/news/lantern.yaml';
const ARTICLE_YAML = `type: article
title: Lantern walk
meta:
  date: "2026-11-11"   # St. Martin
  author: Anna Berg
  offline_at: 2026-12-24T18:00
fields:
  teaser: Through the old town.
`;
const TRANSLATION = 'sites/demo/de/news/laternen.yaml';
const TRANSLATION_YAML = `type: article
title: Laternenumzug
meta:
  translation_of: ref:/news/lantern
fields:
  teaser: Durch die Altstadt.
`;
const PREVIEW = '/_camus/preview/demo';

async function editPage(t, url, files = {}) {
  const server = await startServer({ files: { [ARTICLE]: ARTICLE_YAML, [TRANSLATION]: TRANSLATION_YAML, ...files } });
  const ui = await openUI(server, '', { url: PREVIEW + url, ready: '.camus-bar' });
  ui.closeAfter(t, { server });
  return { server, ui };
}

const form = (ui) => ui.q('.camus-overlay form.camus-settings');
const names = (ui) => ui.qa('[data-setting]', form(ui)).map((row) => row.dataset.setting);
const input = (ui, name) => ui.q('[data-setting=' + name + '] :is(input, select, textarea)', form(ui));
const apply = (ui) => ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
// the menu has the item once the definitions of the site are loaded
async function openSettings(ui) {
  ui.click(await ui.waitFor(() => ui.barItem('page-settings'), 'the item of the menu'));
  return ui.waitFor(() => form(ui), 'the settings of the page');
}
const reloaded = (ui) => ui.waitFor(() => ui.state.navigations.length > 0, 'the page reloads as the draft has it');
async function draftOf(server, file) {
  const { json } = await server.api('GET', '/models/' + file + '?draft=1');
  return json.draft ? json.yaml : null;
}

test('The settings hold what the page does not show, and go into the draft in one step', async (t) => {
  const { server, ui } = await editPage(t, '/news/lantern');
  assert.equal(ui.text(await ui.waitFor(() => ui.barItem('page-settings'), 'the item')), 'Seiteneinstellungen …');
  const dialog = await openSettings(ui);
  assert.equal(dialog.getAttribute('aria-label'), 'Seiteneinstellungen');
  assert.deepEqual(
    names(ui),
    ['description', 'noindex', 'offline_at', 'author', 'comments'],
    'without the date and the tags, which the page shows',
  );
  assert.equal(ui.doc.activeElement, input(ui, 'description'));
  assert.equal(input(ui, 'author').value, 'Anna Berg');
  assert.equal(input(ui, 'offline_at').value, '2026-12-24T18:00');

  // the length of the description follows what is typed, and belongs to the name of its input
  const count = ui.doc.getElementById(input(ui, 'description').getAttribute('aria-describedby'));
  assert.equal(ui.text(count), '0 Zeichen');
  ui.set(input(ui, 'description'), 'With lanterns through the old town.');
  assert.equal(ui.text(count), '35 Zeichen');
  // a yes or no is a box with its label behind it
  const label = ui.q('[data-setting=noindex] label', dialog);
  assert.equal(label.firstElementChild, input(ui, 'noindex'));
  assert.equal(ui.text(label), 'Vor Suchmaschinen verbergen');
  ui.click(input(ui, 'noindex'));
  ui.set(input(ui, 'offline_at'), '');
  apply(ui);
  await reloaded(ui);
  const expected = ARTICLE_YAML.replace('  offline_at: 2026-12-24T18:00\n', '').replace(
    '  author: Anna Berg\n',
    '  author: Anna Berg\n  description: With lanterns through the old town.\n  noindex: true\n',
  );
  assert.equal(await draftOf(server, ARTICLE), expected, 'an emptied one is left out, the comment stays');
  assert.equal(server.read(ARTICLE), ARTICLE_YAML, 'the page itself waits for "Save"');
  const patches = ui.state.responses.filter((r) => r.json && 'comments_preserved' in r.json);
  assert.equal(patches.length, 1, 'one step to undo');
  assert.deepEqual(ui.state.errors, []);
});

test('Without a change, or cancelled, the page stays as it is, and the focus goes back to the menu', async (t) => {
  const { server, ui } = await editPage(t, '/news/lantern');
  await openSettings(ui);
  apply(ui);
  await ui.waitFor(() => !form(ui), 'the form closed');
  assert.equal(ui.doc.activeElement, ui.q('.camus-bar [data-act=more]'));

  await openSettings(ui);
  ui.set(input(ui, 'author'), 'Somebody else');
  ui.key(input(ui, 'author'), 'Escape');
  await ui.waitFor(() => !form(ui), 'the form closed');
  assert.equal(ui.doc.activeElement, ui.q('.camus-bar [data-act=more]'));
  assert.equal(await draftOf(server, ARTICLE), null);
  assert.equal(ui.state.navigations.length, 0);
});

test('A page of a type whose theme shows no date has the date among its settings', async (t) => {
  const file = 'sites/demo/about-us.yaml';
  const { server, ui } = await editPage(t, '/about-us', { [file]: 'type: page\ntitle: About us\n' });
  await openSettings(ui);
  assert.deepEqual(names(ui), ['date', 'description', 'noindex', 'offline_at']);
  ui.set(input(ui, 'date'), '2026-12-23');
  apply(ui);
  await reloaded(ui);
  assert.match(await draftOf(server, file), /^meta:\n {2}date: "?2026-12-23"?$/m);
});

test('A translation has its own description; what it shares is named, with the way to the original', async (t) => {
  const { server, ui } = await editPage(t, '/de/news/laternen', {
    'site-store/demo.yaml': 'hosts: [demo.localtest.me]\ndefault: true\nlanguages: [en, de]\n',
  });
  await openSettings(ui);
  assert.deepEqual(names(ui), ['description', 'noindex', 'author']);
  const note = ui.q('[data-info=shared]', form(ui));
  assert.match(ui.text(note), /^In jeder Sprache gleich, aus dem Original \(EN\): .*Offline ab, Kommentare\. /);
  const link = ui.q('a', note);
  assert.equal(link.getAttribute('href'), '/_camus/ui/#/edit/' + ARTICLE);
  ui.set(input(ui, 'description'), 'Mit Laternen durch die Altstadt.');
  apply(ui);
  await reloaded(ui);
  assert.match(await draftOf(server, TRANSLATION), /^ {2}description: Mit Laternen durch die Altstadt\.$/m);

  ui.state.navigations.length = 0;
  await openSettings(ui);
  ui.click(ui.q('[data-info=shared] a', form(ui)));
  await ui.waitFor(() => !form(ui), 'the form closed');
  // there is a draft now: the page asks what becomes of it before it is left, as for every way out
  await ui.waitFor(() => /Entwurf behalten\?/.test(ui.text(ui.q('.camus-dialog'))), 'the question');
});

test('What a small form has no input for is named; a type without metadata has no settings', async (t) => {
  const TYPES = `types:
  notice:
    title: Notice
    meta:
      - {name: sources, label: Sources, type: list, fields: [{name: title, label: Title, type: text}]}
      - {name: campaign, label: Campaign, type: text, required: true}
    fields: [{name: body, label: Text, type: blocks}]
`;
  const { server, ui } = await editPage(t, '/notice', {
    '../extensions/trial/extension.yaml': 'title: Trial\nversion: 1.0.0\n',
    '../extensions/trial/types.yaml': TYPES,
    'sites/demo/notice.yaml': 'type: notice\ntitle: Closed on Monday\n',
    'sites/demo/_site.yaml': 'type: site\ntitle: demo\nfields:\n  extensions: [club, demo, trial]\n',
  });
  await openSettings(ui);
  assert.ok(!names(ui).includes('sources'));
  assert.match(ui.text(form(ui)), /Im Formular zu ändern: Sources\./);
  ui.set(input(ui, 'description'), 'Something');
  apply(ui);
  const problem = ui.q('.camus-problem', form(ui));
  assert.equal(problem.hidden, false);
  assert.equal(ui.text(problem), '„Campaign“ ist ein Pflichtfeld.');
  assert.ok(problem.closest('.camus-formfoot'), 'beside the buttons, in sight in a long form as well');
  ui.key(input(ui, 'description'), 'Escape');

  const event = await openUI(server, '', { url: PREVIEW + '/events/advent-market', ready: '.camus-bar' });
  event.closeAfter(t, { server });
  assert.equal(event.barItem('page-settings'), null);
});

test('Looking at the saved page beside the draft offers no settings', async (t) => {
  const { server, ui } = await editPage(t, '/news/lantern');
  await ui.waitFor(() => ui.barItem('page-settings'), 'the item while editing');
  const set = [{ path: 'title', value: 'Lantern walk, new' }];
  assert.equal((await server.api('PATCH', '/models/' + ARTICLE, { set, draft: true })).status, 200);
  const saved = await openUI(server, '', { url: PREVIEW + '/news/lantern?camus-draft=off', ready: '.camus-bar' });
  saved.closeAfter(t, { server });
  await new Promise((resolve) => setTimeout(resolve, 200));
  assert.equal(saved.barItem('page-settings'), null);
});
