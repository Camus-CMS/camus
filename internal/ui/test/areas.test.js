'use strict';
// Areas of content elements besides the page's own: the sidebar of the demo site (its extension Demo gives it to
// articles and pages, the built-in theme shows it), which the pages below inherit. The home page holds three elements
// of it; a post shows them, can hide each of them, take nothing, and add its own. In the page the inherited ones have a
// toolbar of their own; in the form a list with a checkbox each.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

// the demo site on the address the browser opens (the blog elsewhere)
const SITES = {
  'site-store/demo.yaml': 'hosts: [127.0.0.1]\ndefault: true\ntimezone: Europe/Berlin\nlanguages: [en, de]\n',
  'site-store/blog.yaml': 'hosts: [blog.localtest.me]\nlanguages: [en, de]\n',
};
const POST = 'sites/demo/news/hello-camus.yaml';
const HIDING = 'sites/demo/news/multisite.yaml'; // hides the contact of the home page

async function start(t, files = {}) {
  const server = await startServer({ files: { ...SITES, ...files } });
  t.after(() => server.stop());
  return server;
}
async function open(t, server, hash, opts) {
  const ui = await openUI(server, hash, opts);
  ui.closeAfter(t);
  return ui;
}
async function draftOf(server, file) {
  const res = await server.api('GET', '/models/' + file + '?draft=1');
  assert.equal(res.json.draft, true, 'there is a draft');
  return res.json.yaml;
}
const reloaded = (ui) => ui.waitFor(() => ui.state.navigations.length > 0, 'the page reloads');
const page = (t, server, url) => open(t, server, '', { url, ready: '.camus-bar' });

test('In the page: the sidebar of the home page shows on a post, each element of it with a toolbar to hide it here', async (t) => {
  const server = await start(t);
  const ui = await page(t, server, '/news/hello-camus');
  const aside = ui.q('aside.sidebar[data-camus-elements="fields.sidebar"]');
  assert.ok(aside, 'the built-in theme shows the area beside the text');
  assert.equal(aside.dataset.camusInherits, 'on');
  await ui.waitFor(() => ui.qa('.camus-inherited-el .camus-eltools', aside).length === 3, 'the toolbars');
  assert.deepEqual(
    ui.qa('[data-camus-inherited]', aside).map((e) => e.dataset.camusInherited),
    ['welcome', 'events', 'contact'],
  );
  assert.equal(
    ui.q('[data-camus-inherited="contact"]', aside).nextElementSibling,
    ui.q('[data-camus-element="fields.sidebar.0"]', aside),
    'its own come after the inherited',
  );
  const contact = ui.q('[data-camus-inherited="contact"]', aside);
  assert.match(ui.text(contact), /club@example\.org/);
  assert.equal(ui.text(ui.q('.camus-eltype', contact)), 'Von „Welcome to Camus“');
  assert.equal(ui.q('[data-act=origin]', contact).getAttribute('href'), '/_camus/ui/#/edit/sites/demo/index.yaml');
  assert.equal(ui.q('[data-camus-element]', contact), null, 'no marks of its own: it belongs to the home page');
  const end = ui.q(':scope > .camus-eladd', aside);
  assert.match(ui.text(end), /^Marginalspalte.*Element.*Nichts erben$/, 'the end of the area');

  ui.click(ui.q('[data-act=hide]', contact));
  await reloaded(ui);
  assert.match(await draftOf(server, POST), /\n {2}inherit:\n {4}sidebar:\n {6}hide:\n {8}- contact\n/);
  assert.doesNotMatch(server.read(POST), /inherit/, 'the page itself waits for "Save"');
});

test('In the page: a hidden element comes back; nothing inherited; an own element gets an id', async (t) => {
  const server = await start(t);
  const ui = await page(t, server, '/news/multisite');
  const contact = await ui.waitFor(
    () => ui.q('[data-camus-inherited="contact"].camus-hidden-el'),
    'hidden, while editing',
  );
  assert.equal(ui.text(ui.q('.camus-eltype', contact)), 'Hier ausgeblendet');
  ui.click(ui.q('[data-act=show]', contact));
  await reloaded(ui);
  assert.doesNotMatch(await draftOf(server, HIDING), /inherit/, 'shown again: nothing left to say');

  const next = await page(t, server, '/news/multisite');
  await next.waitFor(() => next.q('aside.sidebar [data-act=inherit-off]'), 'the end of the area');
  next.click(next.q('aside.sidebar [data-act=inherit-off]'));
  await reloaded(next);
  assert.match(await draftOf(server, HIDING), /\n {2}inherit:\n {4}sidebar: false\n/);

  const third = await page(t, server, '/news/multisite');
  const aside = await third.waitFor(() => third.q('aside.sidebar[data-camus-inherits="off"]'), 'nothing inherited');
  assert.ok(aside.classList.contains('sidebar-empty'), 'empty, below the text');
  assert.equal(third.qa('[data-camus-inherited]', aside).length, 0);
  await third.waitFor(() => third.q('[data-act=inherit-on]', aside), 'and it can inherit again');
  await third.addElement(third.q(':scope > .camus-eladd [data-act=add]', aside), 'text');
  await reloaded(third);
  assert.match(await draftOf(server, HIDING), /\n {2}sidebar:\n {4}- type: text\n {6}id: [a-z0-9]{6}\n/);
});

test('A page of a type without the area shows none, also while edited; the team takes nothing', async (t) => {
  const server = await start(t);
  const archive = await page(t, server, '/events/archive');
  assert.equal(archive.q('aside.sidebar'), null, 'an event overview has no sidebar');
  const team = await page(t, server, '/team');
  const aside = team.q('aside.sidebar');
  assert.ok(aside.classList.contains('sidebar-empty') && aside.dataset.camusInherits === 'off');
  assert.equal(team.q('[data-camus-inherited]', aside), null);
});

test('In the form: what the pages above pass on, each to show here or not; and own elements with an id', async (t) => {
  const server = await start(t);
  const ui = await open(t, server, '#/edit/' + POST, { ready: '.section' });
  const field = await ui.waitFor(() => ui.q('.schema-field[data-field=sidebar]'), 'the sidebar');
  assert.equal(ui.text(ui.q('.schema-label', field)), 'Marginalspalte');
  await ui.waitFor(() => ui.qa('.inherited-item', field).length === 3, 'what the home page passes on');
  assert.deepEqual(
    ui.qa('.inherited-item', field).map((item) => [item.dataset.id, ui.text(item.querySelector('a'))]),
    [
      ['welcome', 'von „Welcome to Camus“'],
      ['events', 'von „Welcome to Camus“'],
      ['contact', 'von „Welcome to Camus“'],
    ],
  );
  assert.equal(ui.q('.inherited-item a', field).getAttribute('href'), '#/edit/sites/demo/index.yaml');
  assert.equal(ui.qa('.el-card', field).length, 1, 'its own element below');
  const save = async (what) => {
    ui.click(ui.byText('button', 'Speichern'));
    await ui.waitFor(() => ui.text(ui.q('.page-head .chip')) === 'Gespeichert', what);
    return server.read(POST);
  };
  ui.check(ui.q('.inherited-item[data-id=contact] input', field), false);
  assert.ok(ui.q('.inherited-item[data-id=contact]', field).classList.contains('hidden'));
  assert.match(await save('hidden'), /\n {2}inherit:\n {4}sidebar:\n {6}hide:\n {8}- contact\n/);
  const more = ui.qa('details.nested-section').find((d) => /Weitere Felder/.test(ui.text(d.querySelector('summary'))));
  assert.ok(!more || !/inherit/.test(ui.text(more)), 'the metadata "inherit" is the area\'s, not one more field');

  ui.check(ui.q('[data-act=inherit-nothing]', field), true);
  assert.match(ui.text(field), /Diese Seite übernimmt davon nichts/);
  assert.match(await save('nothing'), /\n {2}inherit:\n {4}sidebar: false\n/);
  ui.check(ui.q('[data-act=inherit-nothing]', field), false);

  await ui.addElement(ui.q('[data-act=add-element]', field), 'text');
  const saved = await save('own element');
  assert.match(
    saved,
    /\n {2}sidebar:\n {4}- type: text\n {6}id: onlyhere\n {6}body: [^\n]+\n {4}- type: text\n {6}id: [a-z0-9]{6}\n/,
    'a second own element at the end, with an id',
  );
  assert.doesNotMatch(saved, /inherit/, 'everything inherited again');
});
