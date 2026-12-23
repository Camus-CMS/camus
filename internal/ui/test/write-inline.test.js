'use strict';
// The AI service writes and revises the texts of the page that is edited directly (inline/write.js): the sparkle in the
// toolbar of a text, its menu, and the dialogs of the editorial UI over the page. The service is the fakeAI of the
// harness, whose suggestion is "Neu: " and the text it got. The same in the form is tested in ai.test.js.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const POST = 'sites/blog/posts/ai-probe.yaml';
const SITE = (uses) => `hosts: [blog.localtest.me, 127.0.0.1]\nlanguages: [en, de]\nai: [${uses}]\n`;
const FILES = {
  [POST]:
    'type: article\ntitle: AI probe\nmeta:\n  date: 2026-12-01\nfields:\n  teaser: A short try.\n  body: |\n' +
    '    The first paragraph.\n\n    The **second** paragraph. {#second}\n',
};

async function session(t, { uses = 'write' } = {}) {
  const server = await startServer({ ai: true, files: { ...FILES, 'site-store/blog.yaml': SITE(uses) } });
  const ui = await openUI(server, '', { url: '/_camus/preview/blog/posts/ai-probe', ready: '.camus-bar' });
  ui.closeAfter(t, { server });
  return { server, ui };
}

const sparkle = (ui) => ui.q('.camus-tools:not([hidden]) [data-act=ai-write]:not([hidden])');
const blocks = (ui) => ui.qa('.camus-blocks > p');
const bodyInDraft = async (server) => {
  const { data, draft } = (await server.api('GET', '/models/' + POST + '?draft=1')).json;
  return { draft: !!draft, ...data };
};

// Chooses an action in the menu of the sparkle of a text (el).
async function choose(ui, el, action) {
  el.focus();
  ui.click(await ui.waitFor(() => sparkle(ui), 'the sparkle in the toolbar'));
  const item = ui.q('.camus-aimenu [data-act=ai-' + action + ']');
  assert.ok(item, 'the menu has ' + action);
  ui.click(item);
}

// The dialog of the UI over the page, as it is now: the title, its buttons and its fields.
async function dialogNamed(ui, title) {
  const frame = await ui.waitFor(() => ui.q('.camus-uidialog.shown[data-dialog=write] iframe'), 'the dialog');
  const doc = frame.contentDocument;
  const dialog = await ui.waitFor(() => {
    const open = [...doc.querySelectorAll('.dialog')].at(-1);
    return open && ui.text(open.querySelector('h1, h2, header')).startsWith(title) && open;
  }, title);
  const press = (label) =>
    ui.click([...dialog.querySelectorAll('footer button')].find((button) => ui.text(button) === label));
  const set = (el, value) => {
    el.value = value;
    el.dispatchEvent(new doc.defaultView.Event('input', { bubbles: true }));
  };
  return { dialog, press, set };
}
const closed = (ui) => ui.waitFor(() => !ui.q('.camus-uidialog'), 'the dialog closed');

test('In running text the service improves the paragraph one is in, and only a taken suggestion goes in', async (t) => {
  const { server, ui } = await session(t);
  await choose(ui, blocks(ui)[1], 'improve');
  const first = await dialogNamed(ui, 'Vorschlag des KI-Dienstes');
  const request = server.ai.requests[0].messages.map((message) => message.content).join('\n');
  assert.match(request, /The \*\*second\*\* paragraph\./, 'the paragraph with its marks');
  assert.doesNotMatch(request, /first paragraph|\{#second\}/, 'and nothing of the others, nor its anchor');
  first.press('Abbrechen');
  await closed(ui);
  assert.equal(blocks(ui)[1].textContent, 'The second paragraph.', 'given up: as it was');
  assert.equal((await bodyInDraft(server)).draft, false);

  ui.type(blocks(ui)[0], 'The first paragraph, typed.');
  await choose(ui, blocks(ui)[1], 'improve');
  const again = await dialogNamed(ui, 'Vorschlag des KI-Dienstes');
  const input = again.dialog.querySelector('textarea');
  assert.equal(input.value, 'Neu: The **second** paragraph.');
  again.set(input, 'A **better** paragraph.\n\n- and a list');
  again.press('Übernehmen');
  await closed(ui);
  await ui.waitFor(() => ui.q('.camus-blocks strong') && ui.text(blocks(ui)[1]) === 'A better paragraph.', 'taken');
  assert.equal(ui.text(ui.q('.camus-blocks > ul')), 'and a list', 'maybe several blocks');
  assert.equal(blocks(ui)[0].textContent, 'The first paragraph, typed.');
  await ui.waitFor(async () => /better/.test((await bodyInDraft(server)).fields.body), 'in the draft');
  assert.match(
    (await bodyInDraft(server)).fields.body,
    /^The first paragraph, typed\.\n\nA \*\*better\*\* paragraph\. \{#second\}\n\n- and a list\s*$/,
    'the paragraph keeps its anchor',
  );
  assert.match(server.read(POST), /second/, 'the page itself waits for the save');
  // "Undo" takes back the suggestion alone, not what was typed before it
  ui.click(ui.q('.camus-bar [aria-label="Rückgängig"]'));
  await ui.waitFor(async () => /second/.test((await bodyInDraft(server)).fields.body), 'undone');
  assert.match((await bodyInDraft(server)).fields.body, /^The first paragraph, typed\.\n\nThe \*\*second/);
  assert.deepEqual(ui.state.errors, []);
});

test('A line of text has the sparkle too: it is revised as one says, and has no notes to be written from', async (t) => {
  const { server, ui } = await session(t);
  const title = ui.q('h1[data-camus-field="title"]');
  title.focus();
  ui.click(await ui.waitFor(() => sparkle(ui), 'the sparkle'));
  const items = ui.qa('.camus-aimenu [role=menuitem]');
  assert.deepEqual(
    items.map((item) => ui.text(item)),
    ['Verbessern', 'Kürzen', 'Nach meinen Vorgaben überarbeiten …'],
  );
  assert.equal(ui.doc.activeElement, items[0]);
  assert.ok(sparkle(ui), 'the toolbar stays while its menu is open');
  items[0].dispatchEvent(new ui.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  assert.equal(ui.q('.camus-aimenu'), null);
  assert.equal(ui.doc.activeElement, title, 'Escape leads back into the text');
  ui.click(sparkle(ui));
  blocks(ui)[0].focus();
  assert.equal(ui.q('.camus-aimenu'), null, 'the menu closes when the keyboard moves on');

  await choose(ui, title, 'ask');
  const asked = await dialogNamed(ui, 'Nach meinen Vorgaben');
  asked.set(asked.dialog.querySelector('textarea'), 'for children');
  asked.press('Schreiben');
  const review = await dialogNamed(ui, 'Vorschlag des KI-Dienstes');
  assert.match(server.ai.requests[0].messages[0].content, /for children/);
  assert.equal(review.dialog.querySelector('input').value, 'Neu: AI probe');
  review.press('Übernehmen');
  await closed(ui);
  assert.equal(title.textContent, 'Neu: AI probe');
  await ui.waitFor(async () => (await bodyInDraft(server)).title === 'Neu: AI probe', 'in the draft');
  assert.deepEqual(ui.state.errors, []);
});

test('The page settings have the description written from the page', async (t) => {
  const { server, ui } = await session(t);
  await ui.waitFor(() => ui.barItem('page-settings'), 'the page settings');
  ui.click(ui.barItem('page-settings'));
  const row = await ui.waitFor(() => ui.q('.camus-overlay [data-setting=description]'), 'the description');
  const button = ui.q('[data-act=write-description]', row);
  assert.equal(ui.text(button), 'Beschreibung aus der Seite schreiben');
  ui.click(button);
  const review = await dialogNamed(ui, 'Vorschlag des KI-Dienstes');
  assert.match(server.ai.requests[0].messages[1].content, /AI probe\n\nA short try\.\n\nThe first paragraph\./);
  review.set(review.dialog.querySelector('textarea'), 'What the probe is about.');
  review.press('Übernehmen');
  await closed(ui);
  assert.equal(ui.q('textarea', row).value, 'What the probe is about.');
  assert.equal((await bodyInDraft(server)).draft, false, 'only "Apply" puts it into the draft');
  ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
  await ui.waitFor(async () => /probe is about/.test(JSON.stringify(await bodyInDraft(server))), 'the draft');
  assert.deepEqual(ui.state.errors, []);
});

test('A site that does not use the service for writing has no sparkle', async (t) => {
  const { ui } = await session(t, { uses: 'translate' });
  blocks(ui)[0].focus();
  await ui.waitFor(() => ui.q('.camus-tools:not([hidden]) [data-act=comment]:not([hidden])'), 'the toolbar');
  assert.equal(sparkle(ui), null);
  await ui.waitFor(() => ui.barItem('page-settings'), 'the page settings');
  ui.click(ui.barItem('page-settings'));
  await ui.waitFor(() => ui.q('.camus-overlay [data-setting=description]'), 'the description');
  assert.equal(ui.q('[data-act=write-description]'), null);
});
