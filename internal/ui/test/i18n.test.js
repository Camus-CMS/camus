'use strict';
// Languages: the UI starts in English, German can be chosen (top bar, sign-in pages); the choice applies to the UI, the
// sign-in pages, direct editing in the page and the texts of the theme. A language written from right to left turns
// them around. The other tests run in German (see harness.js) and so check the German texts.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, zipOf } = require('./harness');

async function session(t, opts = {}, hash = '') {
  const server = await startServer(opts);
  const ui = await openUI(server, hash, opts);
  ui.closeAfter(t, { junk: true, server });
  return { server, ui };
}

const navLabels = (ui) => ui.qa('#nav a').map((a) => ui.text(a).replace(/\d+$/, ''));
const stored = (ui) => {
  const cookie = ui.jar.getCookiesSync(ui.window.location.origin + '/_camus/').find((c) => c.key === 'camus_lang');
  return cookie ? cookie.value : null;
};

test('Without a choice the UI is English: frame, views, dialogs and the texts of the theme', async (t) => {
  const { ui } = await session(t, { lang: null });
  assert.equal(ui.doc.documentElement.lang, 'en');
  assert.deepEqual(navLabels(ui), [
    'Dashboard',
    'Content',
    'Media',
    'Drafts',
    'Tasks',
    'Search',
    'Trash',
    'Workspaces',
    'Changes',
    'Approvals',
    'Releases',
    'Sites',
    'Extensions',
    'Maintenance',
  ]);
  assert.equal(ui.text(ui.q('.skip')), 'Skip to content');
  assert.match(ui.doc.title, /^Dashboard – Camus Editorial$/);
  const select = ui.q('#lang-select');
  assert.deepEqual(
    ui.qa('option', select).map((o) => [o.value, ui.text(o)]),
    [
      ['en', 'English'],
      ['de', 'Deutsch'],
    ],
  );
  assert.equal(select.value, 'en');
  assert.equal(stored(ui), null, 'nothing is stored before someone chooses');
  await ui.waitFor(() => ui.q('[data-card=tasks] [data-count]') && !ui.q('.dash-card[aria-busy]'), 'the dashboard');
  assert.equal(ui.text(ui.q('[data-card=tasks] .dash-title')), 'My tasks');
  await ui.go('#/changes');
  await ui.waitFor(() => ui.byText('button', 'Publish everything'), 'the changes');
  assert.match(ui.text(ui.q('.live-info')), /Nothing is live yet/);

  await ui.go('#/content/blog/posts');
  await ui.waitFor(() => ui.q('tr[data-name="hello-camus.yaml"]'), 'the folder');
  assert.deepEqual(
    ui.qa('thead th').map((th) => ui.text(th)),
    ['Title', 'Date', 'File', 'Kind', 'Status', ''],
  );
  ui.click(ui.byText('button', 'New page'));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  // the folder by the title of its page, not by its path
  assert.equal(ui.text(ui.q('.dialog h2')), 'New page in Posts');
  ui.set(ui.q('.dialog input[aria-label=Title]'), 'An English post');
  assert.match(ui.text(ui.dialog()), /Address: \/posts\/an-english-post · File: \/posts\/an-english-post\.yaml/);
  // the types of the theme are named in English (their names come from theme.yaml)
  assert.ok(ui.qa('.dialog select[aria-label=Type] option').some((o) => ui.text(o) === 'Article'));
  ui.click(ui.byText('.dialog button', 'Cancel'));

  // The form: labels, help texts and the names of elements come from the theme, in English.
  await ui.go('#/edit/sites/blog/posts/hello-camus.yaml');
  await ui.waitFor(() => ui.q('[data-view=edit] .schema'), 'the editor');
  const labels = ui.qa('.schema-label').map((l) => ui.text(l).replace(/ \*$/, ''));
  assert.ok(
    labels.includes('Short description') && labels.includes('Cover image') && labels.includes('Date'),
    labels.join(', '),
  );
  assert.equal(ui.text(ui.q('[data-view=edit] .chip')), 'Saved');
  // the real view of the page takes the language along (to another host, where this browser has not chosen yet)
  assert.match(
    ui.byText('a.btn', 'Edit in the page').getAttribute('href'),
    /^\/_camus\/open\/blog\/posts\/hello-camus#camus-lang=en$/,
  );
});

test('The choice in the top bar is stored and the page reloads; German from then on', async (t) => {
  const server = await startServer();
  t.after(() => server.stop());
  const en = await openUI(server, '', { lang: null });
  t.after(() => en.close()); // after its requests: the list of changes may still be loading when the test ends
  en.set(en.q('#lang-select'), 'de');
  await en.waitFor(() => en.state.navigations.length > 0, 'the page reloads');
  assert.equal(stored(en), 'de');

  const de = await openUI(server, '#/changes', { lang: 'de' });
  de.closeAfter(t);
  assert.equal(de.doc.documentElement.lang, 'de');
  assert.deepEqual(navLabels(de), [
    'Dashboard',
    'Inhalte',
    'Medien',
    'Entwürfe',
    'Aufgaben',
    'Suchen',
    'Papierkorb',
    'Workspaces',
    'Änderungen',
    'Freigaben',
    'Releases',
    'Sites',
    'Erweiterungen',
    'Wartung',
  ]);
  assert.equal(de.q('#lang-select').value, 'de');
  assert.equal(de.q('#lang-select').getAttribute('aria-label'), 'Sprache');
  // the texts of the theme in German
  await de.go('#/edit/sites/blog/posts/hello-camus.yaml');
  await de.waitFor(() => de.q('[data-view=edit] .schema'), 'the editor');
  const labels = de.qa('.schema-label').map((l) => de.text(l).replace(/ \*$/, ''));
  assert.ok(
    labels.includes('Kurzbeschreibung') && labels.includes('Titelbild') && labels.includes('Datum'),
    labels.join(', '),
  );
});

test('With unsaved changes, switching the language asks first; "no" keeps everything as it is', async (t) => {
  const { ui } = await session(t, { lang: null, confirm: false }, '#/edit/sites/blog/posts/hello-camus.yaml');
  await ui.waitFor(() => ui.q('[data-view=edit] input[aria-label=Title]'), 'the editor');
  ui.set(ui.q('[data-view=edit] input[aria-label=Title]'), 'Changed, not saved');
  ui.set(ui.q('#lang-select'), 'de');
  assert.deepEqual(ui.state.confirms, ['There are unsaved changes. Leave the page anyway?']);
  assert.equal(ui.q('#lang-select').value, 'en');
  assert.equal(stored(ui), null);
  assert.equal(ui.state.navigations.length, 0);
});

test('Messages of the server come in the wording and language of the UI', async (t) => {
  const { ui } = await session(t, { lang: null }, '#/content/blog/posts');
  await ui.waitFor(() => ui.q('tr[data-name="hello-camus.yaml"] [data-menu=more]'), 'the folder');
  // Renaming a page onto another one: the server answers "/sites/blog/posts/index.yaml already exists"; the dialog says
  // it in a sentence.
  ui.click(ui.q('tr[data-name="hello-camus.yaml"] [data-menu=more]'));
  ui.click(ui.q('tr[data-name="hello-camus.yaml"] .menu [data-action=move]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  assert.equal(ui.text(ui.q('.dialog h2')), 'Page “posts/hello-camus.yaml”');
  ui.set(ui.q('.dialog [data-field=address]'), '/posts/index');
  await ui.waitFor(() => ui.q('.dialog [data-kind=conflicts]'), 'the conflict');
  assert.equal(ui.text(ui.q('.dialog [data-kind=conflicts] li')), '“/sites/blog/posts/index.yaml” already exists.');
  assert.ok(ui.byText('.dialog footer button', 'Move').disabled);
  ui.click(ui.byText('.dialog footer button', 'Cancel'));
});

test('Sign-in pages: English without a choice, the language can be chosen there, server messages are translated', async (t) => {
  const server = await startServer({ auth: { user: 'rosa', password: 'ein langes Passwort' } });
  t.after(() => server.stop());
  const submit = (ui) =>
    ui.q('#form').dispatchEvent(new ui.window.Event('submit', { bubbles: true, cancelable: true }));
  const wrongPassword = async (ui) => {
    ui.set(ui.q('#username'), 'rosa');
    ui.set(ui.q('#password'), 'falsch');
    submit(ui);
    await ui.waitFor(() => !ui.q('#error').hidden, 'the message');
    return ui.text(ui.q('#error'));
  };

  const en = await openUI(server, '', { url: '/_camus/login', ready: '#lang option', lang: null });
  t.after(() => en.close());
  assert.equal(en.doc.documentElement.lang, 'en');
  assert.equal(en.doc.title, 'Sign in – Camus');
  assert.equal(en.text(en.q('h1')), 'Sign in');
  assert.equal(en.q('#lang').value, 'en');
  submit(en);
  assert.equal(en.text(en.q('#error')), 'Please enter your name and password.');
  assert.equal(await wrongPassword(en), 'Name or password is wrong.');
  en.set(en.q('#lang'), 'de');
  assert.equal(stored(en), 'de');
  await en.waitFor(() => en.state.navigations.length > 0, 'the page reloads');

  const de = await openUI(server, '', { url: '/_camus/login', ready: '#lang option', lang: 'de' });
  t.after(() => de.close());
  assert.equal(de.doc.title, 'Anmelden – Camus');
  assert.equal(de.text(de.q('h1')), 'Anmelden');
  assert.equal(de.text(de.q('label[for=password]')), 'Passwort');
  assert.equal(await wrongPassword(de), 'Name oder Passwort stimmt nicht.');

  const setup = await openUI(server, '', { url: '/_camus/setup', ready: '#lang option', lang: 'de' });
  t.after(() => setup.close());
  assert.equal(setup.text(setup.q('h1')), 'Einrichtung');
  assert.equal(setup.text(setup.q('#submit')), 'Administrator anlegen');
});

test('Direct editing in the page speaks the language of the UI; the page keeps its own', async (t) => {
  const files = { 'sites/blog/leer.yaml': 'type: page\ntitle: Leer\n' };
  const server = await startServer({ files });
  t.after(() => server.stop());
  const open = async (url, lang) => {
    const ui = await openUI(server, '', { url, ready: '.camus-bar', lang });
    ui.closeAfter(t);
    return ui;
  };
  const en = await open('/leer', null);
  const pageLang = en.doc.documentElement.lang;
  assert.equal(en.q('.camus-bar').lang, 'en');
  assert.match(en.text(en.q('.camus-bar')), /Direct editing.*No changes.*Save.*Publish ….*More/);
  assert.equal(
    en.q('.camus-blocks > p').dataset.camusPlaceholder,
    'Write text …',
    'the placeholder of the theme, in English',
  );

  const de = await open('/leer', 'de');
  assert.equal(de.doc.documentElement.lang, pageLang, 'the page keeps the language of its theme');
  assert.equal(de.q('.camus-bar').lang, 'de');
  assert.match(de.text(de.q('.camus-bar')), /Direkt bearbeiten.*Keine Änderungen.*Speichern.*Veröffentlichen ….*Mehr/);
  await de.waitFor(
    () => de.q('.camus-blocks > p').dataset.camusPlaceholder === 'Text schreiben …',
    'the placeholder translated by the theme',
  );

  // Opened from the UI (C.openURL), the page brings the UI's language along in its fragment: taken over, removed from
  // the address, and the page loads again in it.
  const handed = await openUI(server, '', { url: '/leer#camus-lang=de', ready: 'body', lang: null });
  t.after(() => handed.close());
  await handed.waitFor(() => handed.state.navigations.length > 0, 'the page reloads');
  assert.equal(stored(handed), 'de');
  assert.equal(handed.window.location.hash, '');
});

test('A language written from right to left turns the UI, the sign-in pages and the bar of direct editing around', async (t) => {
  const account = { user: 'rosa', password: 'a long password of hers' };
  const files = { 'sites/blog/empty.yaml': 'type: page\ntitle: Empty\n' };
  const server = await startServer({ files, auth: account });
  t.after(() => server.stop());
  await server.login(account.user, account.password);
  const pack = zipOf({
    'ar/language.yaml': 'code: ar\nname: العربية\n',
    'ar/editorial.yaml': '"Changes": "التغييرات"\n',
  });
  assert.equal((await server.api('PUT', '/languages/ar', pack)).status, 201);

  const signIn = await openUI(server, '', { url: '/_camus/login', ready: '#lang option', lang: 'ar' });
  t.after(() => signIn.close());
  assert.equal(signIn.doc.documentElement.lang, 'ar');
  assert.equal(signIn.doc.documentElement.dir, 'rtl');

  const ui = await openUI(server, '#/edit/sites/blog/empty.yaml', {
    jar: await server.jarFor(account.user, account.password),
    lang: 'ar',
  });
  ui.closeAfter(t);
  assert.equal(ui.doc.documentElement.lang, 'ar');
  assert.equal(ui.doc.documentElement.dir, 'rtl');
  assert.equal(ui.text(ui.q('#nav a[href="#/changes"]')).replace(/\d+$/, ''), 'التغييرات');
  // The form is at the start of the line, at the right: the left arrow gives it more room, the right one less.
  await ui.waitFor(() => ui.q('.split-handle'), 'the editor');
  const handle = ui.q('.split-handle');
  const width = () => Number(handle.getAttribute('aria-valuenow'));
  const before = width();
  const press = (key) => handle.dispatchEvent(new ui.window.KeyboardEvent('keydown', { key, bubbles: true }));
  press('ArrowLeft');
  assert.equal(width(), before + 2, 'the left arrow widens the form');
  press('ArrowRight');
  assert.equal(width(), before, 'the right arrow narrows it again');

  // The bar of direct editing goes from right to left on a page that keeps its own direction.
  const page = await openUI(server, '', {
    url: '/empty',
    ready: '.camus-bar',
    jar: await server.jarFor(account.user, account.password),
    lang: 'ar',
  });
  page.closeAfter(t);
  assert.equal(page.q('.camus-bar').lang, 'ar');
  assert.equal(page.q('.camus-bar').dir, 'rtl');
  assert.equal(page.doc.documentElement.dir, '', 'the page keeps its own direction');
});
