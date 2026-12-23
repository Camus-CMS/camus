'use strict';
// Publishing from the page that is edited directly: the chip of the bar that says whether the page is live as saved
// (inline/publish.js), the button that saves and publishes it through the dialog of the editorial UI over the page
// (inline/ui-dialog.js, js/page-dialog.js), and the menu "More" with the eye beside it (inline/bar.js).
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const PAGE = 'sites/demo/guide/a.yaml';
const OTHER = 'sites/demo/guide/b.yaml';
const IMAGE = 'sites/demo/media/new.png';
const page = (title, body) => `type: page\ntitle: ${title}\nfields:\n  body: ${body}\n`;
const FILES = {
  'sites/demo/guide/index.yaml': 'type: page\ntitle: Guide\n',
  [PAGE]: page('First', 'Original A'),
  [OTHER]: page('Second', 'Original B'),
};
const URL_OF_PAGE = '/_camus/preview/demo/guide/a';
const ADMIN = { user: 'rosa', password: 'a long password of rosa' };
const EDITOR = { user: 'emil', password: 'a long password of emil' };

const changed = async (server) => (await server.api('GET', '/changes')).json.changes.map((c) => c.path).sort();
const releases = async (server) => (await server.api('GET', '/releases')).json;
const draftOf = async (server, rel) => (await server.api('GET', '/models/' + rel + '?draft=1')).json.draft === true;
const live = (ui) => ui.q('.camus-bar [data-info=live-state]');
const liveSays = (ui, text) => ui.waitFor(() => !live(ui).hidden && ui.text(live(ui)) === text, 'the chip: ' + text);
const publishButton = (ui) => ui.q('.camus-bar [data-act=publish-page]');
const toasts = (ui) => ui.qa('.camus-toast').map((el) => ui.text(el));

async function save(server, rel, yaml) {
  const res = await server.api('PUT', '/models/' + rel, { yaml });
  assert.equal(res.status, 200, res.text);
}

// A site of which everything is live, its server and what a test changes after that (change). With editor the user is
// Emil, who has the role editor alone and so may not publish; else the tester of the harness, who may.
async function session(t, { change, editor = false } = {}) {
  const server = await startServer({ files: FILES, auth: editor ? ADMIN : null });
  t.after(() => server.stop());
  if (editor) await server.login(ADMIN.user, ADMIN.password);
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  if (editor) {
    const first = EDITOR.password + ' at first';
    const account = { username: EDITOR.user, roles: ['editor'], password: first };
    assert.equal((await server.api('POST', '/users', account)).status, 201);
    const cookie = await server.login(EDITOR.user, first);
    const answer = await fetch(server.base + '/_camus/auth/password', {
      method: 'POST',
      headers: { Cookie: cookie, 'Content-Type': 'application/json' },
      body: JSON.stringify({ current: first, new: EDITOR.password }),
    });
    assert.equal(answer.status, 204);
    await server.login(EDITOR.user, EDITOR.password);
  }
  if (change) await change(server);
  return server;
}

// Opens the page as it is edited directly. jsdom cannot load it again after it was saved: saved counts how often it
// would have, and what it is to say then is in the storage of the session.
async function openPage(t, server, { url = URL_OF_PAGE, jar, session: stored } = {}) {
  const ui = await openUI(server, '', { url, ready: '.camus-bar', jar, session: stored });
  ui.closeAfter(t, { server });
  ui.saved = 0;
  ui.doc.addEventListener('camus:saved', (e) => {
    e.preventDefault();
    ui.saved++;
  });
  return ui;
}

// The dialog of the UI over the page, once it shows: the document of its frame, and its buttons.
async function pageDialog(ui, kind) {
  const el = await ui.waitFor(() => ui.q('.camus-uidialog.shown[data-dialog=' + kind + ']'), 'the dialog ' + kind);
  const doc = el.querySelector('iframe').contentDocument;
  const button = (label) => [...doc.querySelectorAll('.dialog footer button')].find((b) => ui.text(b) === label);
  return { el, doc, button, dialog: () => doc.querySelector('.dialog') };
}
const closed = (ui) => ui.waitFor(() => !ui.q('.camus-uidialog'), 'the dialog closed');

test('A page that is saved but not live is published from the page, with nothing but its image beside it', async (t) => {
  const server = await session(t, {
    change: async (srv) => {
      srv.write(IMAGE, 'a picture');
      await save(srv, PAGE, page('First', 'Changed A') + '  image: "ref:/media/new.png"\n');
      await save(srv, OTHER, page('Second', 'Changed B'));
    },
  });
  const ui = await openPage(t, server);
  await liveSays(ui, 'Änderungen noch nicht live');
  assert.equal(live(ui).dataset.state, 'modified');
  assert.equal(ui.text(publishButton(ui)), 'Veröffentlichen …');

  publishButton(ui).focus();
  ui.click(publishButton(ui));
  const { el, doc, dialog, button } = await pageDialog(ui, 'publish');
  assert.deepEqual(
    [el.getAttribute('role'), el.getAttribute('aria-modal'), el.getAttribute('aria-label')],
    ['dialog', 'true', 'Veröffentlichen'],
  );
  assert.ok(ui.q('.camus-bar').closest('[inert]'), 'the page behind the dialog is inert');
  assert.ok(doc.documentElement.classList.contains('page-dialog'), 'the UI draws nothing but the dialog');
  assert.match(ui.text(dialog()), /Die Prüfung war erfolgreich/, 'the check at once: there is nothing to choose');
  assert.equal(doc.querySelector('.dialog [data-choice]'), null, 'only this page');
  assert.equal(doc.querySelector('.dialog input[type=text]').value, 'Neu: 1 Datei · Geändert: First');

  ui.click(button('Veröffentlichen'));
  await closed(ui);
  assert.ok(
    toasts(ui).some((x) => /Das Release ist live/.test(x)),
    'the page says what the dialog had to say',
  );
  await liveSays(ui, 'Live wie gespeichert');
  assert.equal(live(ui).dataset.state, 'ok');
  assert.equal(ui.doc.activeElement, publishButton(ui), 'the focus is back');
  assert.equal(ui.q('[inert]'), null, 'and the page usable');
  assert.equal(ui.saved, 0, 'nothing was saved, so the page stays');
  assert.equal((await releases(server))[0].message, 'Neu: 1 Datei · Geändert: First');
  assert.deepEqual(await changed(server), ['/' + OTHER], 'the other page waits');
  assert.deepEqual(ui.state.errors, []);
});

test('What was typed is saved first, then published, and the page says so once it loaded again', async (t) => {
  const server = await session(t);
  const ui = await openPage(t, server);
  await liveSays(ui, 'Live wie gespeichert');
  ui.type(ui.q('h1'), 'First, typed');
  ui.click(publishButton(ui));
  const { button } = await pageDialog(ui, 'publish');
  assert.match(server.read(PAGE), /title: First, typed/, 'saved before the check');
  ui.click(button('Veröffentlichen'));
  await closed(ui);
  await ui.waitFor(() => ui.saved === 1, 'the page loads again as saved');
  assert.deepEqual(await changed(server), [], 'it is live');

  // the page after it: it says what the dialog said, once
  const kept = ui.window.sessionStorage.getItem('camus.inline.published');
  assert.match(kept, /Das Release ist live/);
  const again = await openPage(t, server, { session: { 'camus.inline.published': kept } });
  assert.ok(toasts(again).some((x) => /Das Release ist live/.test(x)));
  assert.equal(again.window.sessionStorage.getItem('camus.inline.published'), null);
  await liveSays(again, 'Live wie gespeichert');
});

test('Closing the dialog publishes nothing; what was typed stays saved', async (t) => {
  const server = await session(t);
  const ui = await openPage(t, server);
  ui.type(ui.q('h1'), 'First, typed');
  ui.click(publishButton(ui));
  const { button } = await pageDialog(ui, 'publish');
  ui.click(button('Abbrechen'));
  await closed(ui);
  await ui.waitFor(() => ui.saved === 1, 'the page loads again as saved');
  assert.equal(ui.window.sessionStorage.getItem('camus.inline.published'), '[]', 'there is nothing to say');
  assert.deepEqual(await changed(server), ['/' + PAGE]);
  assert.equal((await releases(server)).length, 1);
});

test('A page that is live as saved has nothing to publish: the bar says so, without a dialog', async (t) => {
  const server = await session(t);
  const ui = await openPage(t, server);
  await liveSays(ui, 'Live wie gespeichert');
  ui.click(publishButton(ui));
  ui.click(publishButton(ui)); // a second click changes nothing
  await ui.waitFor(() => toasts(ui).length, 'the message');
  assert.deepEqual(toasts(ui), ['Nichts zu veröffentlichen: Die Seite ist live wie gespeichert.']);
  assert.equal(ui.q('.camus-uidialog'), null);
  assert.equal(publishButton(ui).hasAttribute('aria-busy'), false);
  assert.equal((await releases(server)).length, 1);
});

test('If somebody else saved the page meanwhile, nothing is published before the editor decided', async (t) => {
  const server = await session(t);
  const ui = await openPage(t, server);
  ui.type(ui.q('h1'), 'First, typed');
  await ui.waitFor(() => draftOf(server, PAGE), 'the draft');
  server.write(PAGE, page('First, of somebody else', 'Original A'));
  ui.click(publishButton(ui));
  await ui.waitFor(() => ui.q('.camus-dialog'), 'the question');
  assert.equal(ui.q('.camus-uidialog'), null, 'no dialog to publish');
  assert.match(server.read(PAGE), /of somebody else/, 'their page stands');
  assert.equal((await releases(server)).length, 1);
});

test('Who may not publish submits the page for approval from the page', async (t) => {
  const server = await session(t, {
    editor: true,
    change: (srv) => save(srv, PAGE, page('First', 'Changed A')),
  });
  const ui = await openPage(t, server, { jar: await server.jarFor(EDITOR.user, EDITOR.password) });
  await ui.waitFor(() => ui.q('.camus-long', publishButton(ui)), 'the label');
  assert.equal(ui.text(ui.q('.camus-long', publishButton(ui))), 'Zur Freigabe einreichen …');
  assert.equal(ui.text(ui.q('.camus-short', publishButton(ui))), 'Einreichen …', 'on a phone');
  ui.click(publishButton(ui));
  const { button } = await pageDialog(ui, 'publish');
  assert.equal(button('Veröffentlichen'), undefined);
  ui.click(button('Zur Freigabe einreichen'));
  await closed(ui);
  await liveSays(ui, 'wartet auf Freigabe');
  assert.equal(live(ui).dataset.state, 'draft');
  const { open } = (await server.api('GET', '/approvals')).json;
  assert.deepEqual(
    open.map((request) => request.paths),
    [['/' + PAGE]],
  );
  assert.deepEqual(await changed(server), ['/' + PAGE], 'nothing went live');
});

test('A page never published says so; a link in the dialog opens its view of the UI in the window', async (t) => {
  const server = await session(t, { change: (srv) => save(srv, 'sites/demo/guide/new.yaml', page('New', 'N')) });
  const ui = await openPage(t, server, { url: '/_camus/preview/demo/guide/new' });
  await liveSays(ui, 'Noch nie veröffentlicht');
  assert.equal(live(ui).dataset.state, 'added');
  ui.click(publishButton(ui));
  const { doc } = await pageDialog(ui, 'publish');
  const before = ui.state.navigations.length;
  const link = doc.querySelector('.dialog a[href^="#/"]');
  assert.ok(link, 'the list of changes links the page');
  ui.click(link);
  await closed(ui);
  await ui.waitFor(() => ui.state.navigations.length > before, 'the window goes to the UI');
  assert.equal((await releases(server)).length, 1);
});

test('The menu "More" is worked with the keys, and gives the focus back', async (t) => {
  const server = await session(t);
  const ui = await openPage(t, server);
  // the settings are there once the definitions of the site are loaded, the preview link once the user is known, the
  // comments once the server said them
  const items = ['page-settings', 'preview-link', 'comments'];
  await ui.waitFor(() => items.every((act) => ui.barItem(act)), 'the whole menu');
  ui.click(ui.q('.camus-bar [data-act=more]'));
  const more = ui.q('.camus-bar [data-act=more]');
  assert.deepEqual([more.getAttribute('aria-haspopup'), more.getAttribute('aria-expanded')], ['menu', 'false']);
  more.focus();
  ui.click(more);
  assert.equal(more.getAttribute('aria-expanded'), 'true');
  const menu = ui.q('.camus-bar [role=menu]');
  assert.deepEqual(
    ui.qa('[role=menuitem]', menu).map((item) => item.dataset.act),
    ['open-form', 'page-settings', 'preview-link', 'history', 'comments', 'accessibility', 'discard'],
  );
  assert.ok(ui.qa('[role=menuitem]', menu).at(-1).disabled, 'without a draft nothing to discard');
  const at = () => ui.doc.activeElement.dataset.act;
  const press = (key) =>
    ui.doc.activeElement.dispatchEvent(new ui.window.KeyboardEvent('keydown', { key, bubbles: true }));
  assert.equal(at(), 'open-form', 'the focus is on the first item');
  press('ArrowDown');
  assert.equal(at(), 'page-settings');
  press('End');
  assert.equal(at(), 'accessibility', 'the last one that can be chosen');
  press('ArrowDown');
  assert.equal(at(), 'open-form', 'round to the first');
  press('ArrowUp');
  assert.equal(at(), 'accessibility', 'and back');
  press('Home');
  assert.equal(at(), 'open-form');
  press('Escape');
  assert.equal(ui.q('.camus-bar [role=menu]'), null);
  assert.equal(ui.doc.activeElement, more);
  assert.equal(more.getAttribute('aria-expanded'), 'false');

  // a click elsewhere closes it too
  ui.click(more);
  ui.q('h1').dispatchEvent(new ui.window.MouseEvent('mousedown', { bubbles: true }));
  assert.equal(ui.q('.camus-bar [role=menu]'), null);
});

test('The menu makes a preview link in the dialog of the UI, over the page', async (t) => {
  const server = await session(t);
  const ui = await openPage(t, server);
  await ui.settle();
  ui.click(ui.barItem('preview-link'));
  const { doc, dialog, button } = await pageDialog(ui, 'preview-link');
  assert.match(ui.text(dialog()), /die Seite „First“/);
  ui.click(button('Link erstellen'));
  await ui.waitFor(() => doc.querySelector('.dialog [data-field=address]'), 'the link');
  const address = doc.querySelector('.dialog [data-field=address]').value;
  assert.match(await (await fetch(address)).text(), /<h1[^>]*>First<\/h1>/, 'it shows the page');
  ui.click(doc.querySelector('.dialog footer button'));
  await closed(ui);
  assert.equal(ui.doc.activeElement, ui.q('.camus-bar [data-act=more]'), 'the focus is on the button of the menu');
});

test('Looking at the saved page beside the draft, the bar offers nothing that changes the page', async (t) => {
  const server = await session(t);
  const ui = await openPage(t, server);
  ui.type(ui.q('h1'), 'First, drafted');
  await ui.waitFor(() => draftOf(server, PAGE), 'the draft');
  // where the bar has no room for the switch Draft | Saved, the menu has it (inline.css shows one of the two)
  await ui.waitFor(() => ui.q('.camus-bar .camus-version'), 'the switch');
  const item = ui.barItem('look-saved');
  assert.ok(item.parentElement.classList.contains('camus-noswitch'));
  const before = ui.state.navigations.length;
  ui.click(item);
  await ui.waitFor(() => ui.state.navigations.length > before, 'the window goes to the saved page');

  const saved = await openPage(t, server, { url: URL_OF_PAGE + '?camus-draft=off' });
  assert.equal(ui.text(saved.q('h1')), 'First', 'the saved page');
  assert.ok(saved.q('.camus-bar.comparing'));
  assert.equal(saved.q('.camus-bar [data-act=save]'), null, 'neither saving');
  assert.equal(publishButton(saved), null, 'nor publishing');
  assert.ok(saved.q('.camus-bar [data-act=view]'), 'the eye is always there');
  assert.equal(saved.barItem('look-saved'), null);
  assert.equal(saved.barItem('accessibility'), null, 'the check is of the draft');
});
