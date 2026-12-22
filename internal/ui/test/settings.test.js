'use strict';
// The user settings: color scheme, language, start site and start area, chosen in the top bar or under "My account" and
// kept with the user on the server, so another browser follows them. The browser also remembers scheme and language, to
// show them before the server answers; the site chosen while working belongs to the tab.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { startServer, openUI, everySite } = require('./harness');

const scheme = (ui) => ui.doc.documentElement.getAttribute('data-theme');
const saved = (ui) => ui.state.responses.filter((r) => r.path === '/_camus/api/me/settings' && r.status === 200);

test('The color scheme is chosen in the top bar or under "My account" and kept with the user', async (t) => {
  const server = await startServer();
  const windows = [];
  t.after(async () => {
    try {
      for (const ui of windows) {
        await ui.settle();
        ui.assertNoJunk();
        assert.deepEqual(ui.state.errors, [], 'errors in the browser');
      }
    } finally {
      for (const ui of windows) ui.window.close();
      await server.stop();
    }
  });
  const ui = await openUI(server);
  windows.push(ui);
  assert.equal(scheme(ui), null, 'nobody chose yet: the system setting decides');
  const button = ui.q('#theme [data-menu=theme]');
  assert.equal(button.getAttribute('aria-label'), 'Farbschema');
  assert.equal(button.title, 'Farbschema: System');
  ui.click(button);
  const items = ui.qa('#theme .menu-item');
  assert.deepEqual(
    items.map((i) => [ui.text(i), i.getAttribute('role'), i.getAttribute('aria-checked')]),
    [
      ['System', 'menuitemradio', 'true'],
      ['Hell', 'menuitemradio', 'false'],
      ['Dunkel', 'menuitemradio', 'false'],
    ],
  );
  ui.click(items[2]);
  assert.equal(scheme(ui), 'dark', 'shown at once');
  await ui.waitFor(() => saved(ui).length === 1, 'saved in the settings of the user');
  assert.equal(saved(ui)[0].json.theme, 'dark');
  assert.equal(ui.window.localStorage.getItem('camus.theme'), 'dark', 'and remembered by this browser');
  assert.equal(ui.q('#theme [data-menu=theme]').title, 'Farbschema: Dunkel', 'the button shows the choice');

  // Another browser remembers nothing, and still shows the user's choice once the server has answered.
  const other = await openUI(server, '#/account');
  windows.push(other);
  await other.waitFor(() => scheme(other) === 'dark', 'the choice of the user');
  await other.waitFor(() => other.q('#main .segmented'), 'the account');
  const segments = other.qa('#main .segmented .segment');
  assert.deepEqual(
    segments.map((s) => [other.text(s), s.getAttribute('aria-pressed')]),
    [
      ['System', 'false'],
      ['Hell', 'false'],
      ['Dunkel', 'true'],
    ],
  );
  other.click(segments[1]);
  assert.equal(scheme(other), 'light');
  await other.waitFor(() => saved(other).length === 1, 'saved');
  assert.deepEqual(
    segments.map((s) => s.getAttribute('aria-pressed')),
    ['false', 'true', 'false'],
  );
  other.click(segments[0]);
  assert.equal(scheme(other), null, 'back to the system setting');
  await other.waitFor(() => saved(other).length === 2, 'saved');
  assert.equal((await server.api('GET', '/me')).json.settings.theme, 'system');
});

// With every demo site, for the choice of the start site; these tests publish nothing.
async function session(t, opts = {}, hash = '') {
  const server = await startServer({ sites: everySite });
  const windows = [];
  const open = async (h = hash, o = opts) => {
    const ui = await openUI(server, h, o);
    windows.push(ui);
    return ui;
  };
  t.after(async () => {
    try {
      for (const ui of windows) {
        await ui.settle();
        ui.assertNoJunk();
        assert.deepEqual(ui.state.errors, [], 'errors in the browser');
      }
    } finally {
      for (const ui of windows) ui.window.close();
      await server.stop();
    }
  });
  return { server, open };
}
const settingsOf = async (server) => (await server.api('GET', '/me')).json.settings;
const language = (ui) => {
  const cookie = ui.jar.getCookiesSync(ui.window.location.origin + '/_camus/').find((c) => c.key === 'camus_lang');
  return cookie ? cookie.value : null;
};

test('What the editor adds to the real page follows the color scheme chosen, the page keeps its own', async (t) => {
  const server = await startServer();
  t.after(() => server.stop());
  assert.equal((await server.api('PATCH', '/me/settings', { theme: 'dark' })).status, 200);
  const ui = await openUI(server, '', { url: '/', ready: '.camus-bar' });
  ui.closeAfter(t);
  const root = ui.doc.documentElement;
  await ui.waitFor(() => root.getAttribute('data-camus-theme') === 'dark', 'the scheme of the user');
  assert.equal(root.getAttribute('data-theme'), null, 'not the attribute of the editorial UI');
  assert.equal(ui.window.localStorage.getItem('camus.theme'), 'dark', 'remembered for the next page');
});

test('The drawer of a narrow window holds the language and the color scheme, which leave the top bar there', async (t) => {
  const { server, open } = await session(t);
  const ui = await open();
  const settings = ui.q('#nav .rail-settings');
  assert.ok(settings, 'at the foot of the drawer');
  assert.equal(ui.text(ui.q('#nav label[for=rail-language]')), 'Sprache');
  assert.equal(ui.q('#rail-language').value, 'de');
  assert.equal(ui.q('#nav [data-act=rail-logout]'), null, 'nothing to sign out from without the built-in sign-in');

  // The color scheme chosen there is the one of the top bar, and the other way round.
  const dark = settings.querySelector('[data-theme-choice=dark]');
  ui.click(dark);
  assert.equal(scheme(ui), 'dark');
  assert.equal(dark.getAttribute('aria-pressed'), 'true');
  assert.equal(ui.q('#theme [data-menu=theme]').title, 'Farbschema: Dunkel', 'the top bar shows it');
  await ui.waitFor(() => saved(ui).length === 1, 'saved in the settings');
  ui.click(ui.q('#theme [data-menu=theme]'));
  ui.click(ui.qa('#theme .menu-item')[1]);
  assert.equal(settings.querySelector('[data-theme-choice=light]').getAttribute('aria-pressed'), 'true');
  await ui.waitFor(() => saved(ui).length === 2, 'saved in the settings');

  // Another view draws the drawer anew, with the choice made.
  await ui.go('#/tasks');
  await ui.waitFor(() => ui.q('[data-view=tasks]'), 'the tasks');
  const light = ui.q('#nav .rail-settings [data-theme-choice=light]');
  assert.ok(light !== settings.querySelector('[data-theme-choice=light]'), 'drawn anew');
  assert.equal(light.getAttribute('aria-pressed'), 'true');

  // The language: saved in the settings first, then the page reloads, as from the top bar.
  ui.set(ui.q('#rail-language'), 'en');
  await ui.waitFor(() => ui.state.navigations.length > 0, 'the page reloads');
  assert.equal((await settingsOf(server)).language, 'en');
});

test('The language is kept in the settings, and another browser follows them', async (t) => {
  const { server, open } = await session(t);
  const ui = await open();
  ui.set(ui.q('#lang-select'), 'en');
  await ui.waitFor(() => ui.state.navigations.length > 0, 'the page reloads');
  assert.equal((await settingsOf(server)).language, 'en', 'saved in the settings first');
  assert.equal(language(ui), 'en', 'and remembered by this browser');

  // A browser that still shows German switches once, before it builds a view.
  const other = await open('', { lang: 'de', ready: 'body' });
  await other.waitFor(() => other.state.navigations.length > 0, 'the page reloads in English');
  assert.equal(language(other), 'en');
  assert.equal(other.q('[data-view]'), null, 'no view was built in the old language');
});

test('A language chosen on the sign-in page just now goes into the settings', async (t) => {
  const { server, open } = await session(t);
  await server.api('PATCH', '/me/settings', { language: 'en' });
  // the sign-in page left the mark in the session of the tab and remembered German
  const ui = await open('', { lang: 'de', session: { 'camus.lang-chosen': 'de' } });
  await ui.waitFor(
    () => ui.state.responses.some((r) => r.path === '/_camus/api/me/settings' && r.status === 200),
    'saved',
  );
  assert.equal((await settingsOf(server)).language, 'de');
  assert.equal(ui.state.navigations.length, 0, 'no reload: the page is German already');
  assert.equal(ui.doc.documentElement.lang, 'de');
  assert.equal(ui.window.sessionStorage.getItem('camus.lang-chosen'), null, 'the mark is used up');
});

test('The UI starts at the start site and start area; the site chosen while working belongs to the tab', async (t) => {
  const { server, open } = await session(t);
  const ui = await open('#/account');
  await ui.waitFor(() => ui.q('#setting-start-site'), 'the settings');
  assert.deepEqual(
    ui.qa('#setting-start-site option').map((o) => [o.value, ui.text(o)]),
    [
      ['', 'Voreinstellung des Servers (demo)'],
      ['demo', 'demo'],
      ['blog', 'blog'],
      ['fachtag', 'fachtag'],
      ['handbook', 'handbook'],
      ['hoerweite', 'hoerweite'],
      ['kulturkreis', 'kulturkreis'],
      ['lindenhain', 'lindenhain'],
      ['rundschau', 'rundschau'],
    ],
  );
  assert.deepEqual(
    ui.qa('#setting-start-view option').map((o) => o.value),
    ['dashboard', 'changes', 'content', 'media', 'tasks', 'extensions', 'releases'],
  );
  assert.equal(ui.q('#setting-start-view').value, 'dashboard');
  ui.set(ui.q('#setting-start-site'), 'kulturkreis');
  await ui.waitFor(async () => (await settingsOf(server)).start_site === 'kulturkreis', 'the start site saved');
  ui.set(ui.q('#setting-start-view'), 'content');
  await ui.waitFor(async () => (await settingsOf(server)).start_view === 'content', 'the start area saved');
  // the server has the setting a moment before the UI has its answer
  await ui.waitFor(() => ui.toasts().filter((m) => m === 'Einstellung gespeichert.').length === 2, 'both said');

  // A new tab opens at the content of the start site.
  const tab = await open('');
  await tab.waitFor(() => tab.window.location.hash === '#/content/kulturkreis', 'the start');
  assert.equal(tab.q('#site-select').value, 'kulturkreis');
  assert.equal(tab.q('.brand').getAttribute('href'), '#/content/kulturkreis');
  // Choosing another site in the top bar is for this tab only: the settings and the next tab keep the start site.
  tab.set(tab.q('#site-select'), 'blog');
  await tab.waitFor(() => tab.window.location.hash === '#/content/blog', 'the other site');
  assert.equal(tab.window.sessionStorage.getItem('camus.site'), 'blog');
  assert.equal((await settingsOf(server)).start_site, 'kulturkreis');
  const next = await open('');
  await next.waitFor(() => next.window.location.hash === '#/content/kulturkreis', 'the start again');
  // An address says where to go: the start area is only for the UI opened without one.
  const deep = await open('#/releases');
  await deep.waitFor(() => deep.q('[data-view=releases]'), 'the releases');
  assert.equal(deep.window.location.hash, '#/releases');
});

test('"Always keep drafts when leaving the editor" is a setting of its own', async (t) => {
  const { server, open } = await session(t);
  const ui = await open('#/account');
  const box = await ui.waitFor(() => ui.q('#setting-keep-drafts'), 'the settings');
  assert.equal(box.checked, false, 'by default leaving the editor asks');
  assert.match(ui.text(box.closest('.setting')), /Entwürfe beim Verlassen des Editors immer behalten/);
  ui.check(box, true);
  await ui.waitFor(async () => (await settingsOf(server)).keep_drafts === true, 'kept');
  ui.check(box, false);
  await ui.waitFor(async () => (await settingsOf(server)).keep_drafts === false, 'and off again');
});

test('Under "My account" the user chooses which e-mails they get, at once or once a day, where the server sends any', async (t) => {
  const ADMIN = { user: 'rosa', password: 'ein langes Passwort' };
  // a catalog, so that the administrator can choose its news as well
  const folder = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-catalog-'));
  t.after(() => fs.rmSync(folder, { recursive: true, force: true }));
  const config =
    'mail: {from: noreply@example.org}\ncatalog:\n  sources:\n    - dir: ' + folder + '\n      unsigned: true\n';
  const server = await startServer({ auth: ADMIN, config });
  t.after(() => server.stop());
  const jar = await server.jarFor(ADMIN.user, ADMIN.password);
  const open = async () => {
    const ui = await openUI(server, '#/account', { jar });
    ui.closeAfter(t, { junk: true });
    await ui.waitFor(() => ui.q('[data-setting=mail]'), 'the e-mails');
    return ui;
  };
  let ui = await open();
  const hint = (ui) => ui.text(ui.q('[data-info=mail-address]'));
  assert.equal(
    hint(ui),
    'Dein Konto hat keine E-Mail-Adresse, darum bekommst du keine. Ein Administrator trägt sie unter „Benutzer“ ein.',
  );

  assert.equal((await server.api('PATCH', '/users/rosa', { email: 'rosa@example.org' })).status, 200);
  ui = await open();
  assert.equal(hint(ui), 'Sie gehen an rosa@example.org.');
  const choices = (ui) => ui.qa('[data-setting=mail] select[data-mail]');
  assert.deepEqual(
    choices(ui).map((c) => [c.dataset.mail, c.value, ui.text(ui.q('label[for=' + c.id + ']'))]),
    [
      ['approvals', 'now', 'Anträge auf Freigabe, über die ich entscheiden darf'],
      ['decisions', 'now', 'Was aus meinen Anträgen wurde, und aus denen der Workspaces, die ich leite'],
      ['tasks', 'now', 'Aufgaben für mich, und Kommentare zu meinen Aufgaben'],
      ['overwritten', 'now', 'Seiten, auf denen jemand meine Änderungen überschrieben hat'],
      ['catalog', 'now', 'Neue Versionen der installierten Erweiterungen und Themes, und zurückgezogene'],
    ],
    'every kind comes at once at first',
  );
  assert.deepEqual(
    ui.qa('option', choices(ui)[0]).map((o) => [o.value, ui.text(o)]),
    [
      ['now', 'Sofort'],
      ['digest', 'Einmal am Tag'],
      ['off', 'Gar nicht'],
    ],
  );
  const daily = (ui) => ui.q('[data-setting=digest]');
  assert.equal(daily(ui).hidden, true, 'no time while no kind is collected');

  ui.set(choices(ui)[1], 'off');
  await ui.waitFor(() => saved(ui).length === 1, 'saved');
  ui.set(choices(ui)[2], 'digest');
  await ui.waitFor(() => saved(ui).length === 2, 'saved');
  await ui.waitFor(() => !daily(ui).hidden, 'the time of the e-mail a day');
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone; // that of the browser, here of node
  assert.equal(ui.q('#setting-digest-at').value, '07:00');
  assert.equal(ui.text(ui.q('[data-info=digest-zone]')), 'In der Zeitzone ' + zone + '.');
  ui.set(ui.q('#setting-digest-at'), '18:30');
  await ui.waitFor(() => saved(ui).length === 3, 'saved');
  const settings = (await server.api('GET', '/me')).json.settings;
  const kinds = (on) => ({
    approvals: false,
    decisions: false,
    tasks: false,
    catalog: false,
    overwritten: false,
    comments: false,
    ...on,
  });
  assert.deepEqual(
    [settings.mail_off, settings.mail_digest, settings.digest_at, settings.digest_zone],
    [kinds({ decisions: true }), kinds({ tasks: true }), '18:30', zone],
  );

  // nina gives rosa a task: it waits for the e-mail a day
  const NINA = { user: 'nina', password: 'ninas langes Passwort' };
  assert.equal(
    (await server.api('POST', '/users', { username: NINA.user, roles: ['editor'], password: NINA.password + ' erst' }))
      .status,
    201,
  );
  const first = await server.login(NINA.user, NINA.password + ' erst');
  const changed = await fetch(server.base + '/_camus/auth/password', {
    method: 'POST',
    headers: { Cookie: first, 'Content-Type': 'application/json' },
    body: JSON.stringify({ current: NINA.password + ' erst', new: NINA.password }),
  });
  assert.equal(changed.status, 204);
  await server.login(NINA.user, NINA.password);
  assert.equal((await server.api('POST', '/tasks', { title: 'Plakat', assignee: 'rosa' })).status, 201);
  await server.login(ADMIN.user, ADMIN.password);
  const me = (await server.api('GET', '/me')).json;
  assert.equal(me.mail.collected, 1);
  ui = await open();
  assert.deepEqual(
    choices(ui).map((c) => c.value),
    ['now', 'off', 'digest', 'now', 'now'],
    'as the user left them',
  );
  assert.equal(ui.q('#setting-digest-at').value, '18:30');
  assert.match(ui.text(ui.q('[data-info=digest-waiting]')), /^1 E-Mail wartet auf die nächste, am .+18:30\.$/);

  // back to at once: no time any more
  ui.set(choices(ui)[2], 'now');
  await ui.waitFor(() => daily(ui).hidden, 'the time goes');
});
