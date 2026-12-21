'use strict';
// An episode of the extension Podcast, edited in the real page: its number shows as "Folge 1" and whether it is
// explicit as a yes or no, so each is a value whose small form has the input of its field, a field for a number within
// the bounds of the definition and a box to tick; the value goes into the draft as a number and as true or false.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, stagedFile } = require('./harness');

const EPISODE = 'folgen/wochenmarkt.yaml';
const STORED = stagedFile('content/sites/hoerweite/' + EPISODE);

// The podcast Hörweite on Studio, in German, opened on 127.0.0.1 (where the other tests have the blog).
async function editPage(t, url) {
  const server = await startServer({
    sites: ['blog', 'demo', 'hoerweite'],
    files: {
      'site-store/blog.yaml': 'hosts: [blog.localtest.me]\nlanguages: [en, de]\n',
      'site-store/hoerweite.yaml': 'hosts: [hoerweite.localtest.me, 127.0.0.1]\nlanguages: [de]\n',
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
  const res = await server.api('GET', '/models/sites/hoerweite/' + EPISODE + '?draft=1');
  assert.equal(res.json.draft, true, 'there is a draft');
  return res.json.yaml;
}

test('A number: the page shows "Folge 1", the form a field for a number within the bounds of the field', async (t) => {
  const { server, ui } = await editPage(t, '/folgen/wochenmarkt');
  const number = field(ui, 'fields.episode');
  assert.equal(number.dataset.camusKind, 'value');
  assert.equal(ui.text(number), 'Folge 1');
  await open(ui, 'fields.episode');
  const input = ui.q('input', form(ui));
  assert.equal(input.type, 'number');
  assert.equal(input.value, '1');
  assert.equal(input.min, '1');
  assert.equal(input.max, '100000');
  ui.set(input, '7');
  apply(ui);
  await reloaded(ui);
  assert.equal(await draftOf(server), STORED.replace('  episode: 1\n', '  episode: 7\n'), 'a number, not a text');
});

test('Yes or no: the page shows "Nein", the form a box to tick; ticked, the field is true', async (t) => {
  const { server, ui } = await editPage(t, '/folgen/wochenmarkt');
  const explicit = field(ui, 'fields.explicit');
  assert.equal(explicit.dataset.camusKind, 'value');
  assert.equal(ui.text(explicit), 'Nein');
  await open(ui, 'fields.explicit');
  const box = ui.q('input', form(ui));
  assert.equal(box.type, 'checkbox');
  assert.equal(box.checked, false, 'not set: no');
  box.checked = true;
  box.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
  apply(ui);
  await reloaded(ui);
  const draft = await draftOf(server);
  assert.match(draft, /^ {2}explicit: true$/m);
  assert.equal(draft.replace(/^ {2}explicit: true\n/m, ''), STORED, 'only the field is added');
});
