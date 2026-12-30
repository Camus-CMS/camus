'use strict';
// Sites (administrators): create, change, take off the net, rename and delete the sites of the site store.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { startServer, openUI, everySite } = require('./harness');

// Every demo site is in the store these tests look at; they publish nothing.
async function open(t, opts = {}) {
  const server = await startServer({ sites: everySite, ...opts });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/sites');
  ui.closeAfter(t, { junk: true });
  await ui.waitFor(() => ui.q('tr[data-site]'), 'the sites');
  return { server, ui };
}
const row = (ui, name) => ui.q('tr[data-site="' + name + '"]');
function choose(ui, name, action) {
  ui.click(ui.q('[data-menu="site-' + name + '"]'));
  ui.click(ui.q('tr[data-site="' + name + '"] [data-action=' + action + ']'));
}
async function menuAction(ui, name, action) {
  choose(ui, name, action);
  await ui.waitFor(() => ui.dialog(), action);
}
const field = (ui, name) => ui.q('.dialog [data-field=' + name + ']');

test('The sites of the store with their addresses; a new site gets a home page and is in the selector at once', async (t) => {
  const { server, ui } = await open(t);
  assert.deepEqual(
    ui.qa('tr[data-site]').map((r) => r.dataset.site),
    ['blog', 'demo', 'fachtag', 'handbook', 'hoerweite', 'kulturkreis', 'lindenhain', 'rundschau'],
  );
  assert.match(ui.text(row(ui, 'demo')), /Standard-Site/);
  assert.match(ui.text(row(ui, 'blog')), /blog\.localtest\.me.*127\.0\.0\.1/);
  assert.doesNotMatch(ui.text(ui.q('table.sites')), /live/, 'nothing is live: no comparison');

  ui.click(ui.q('[data-act=new-site]'));
  await ui.waitFor(() => ui.dialog() && field(ui, 'theme'), 'the dialog with the themes');
  assert.equal(field(ui, 'default').checked, false, 'a further site is not the default one');
  ui.set(field(ui, 'title'), 'Unser Laden');
  assert.equal(field(ui, 'name').value, 'unser-laden', 'the name follows the title');
  ui.set(field(ui, 'name'), 'laden');
  ui.set(field(ui, 'hosts'), 'blog.localtest.me');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(
    () => /gehört schon zur Site „blog“/.test(ui.text(ui.q('.dialog .banner.error'))),
    'a host that is taken',
  );
  ui.set(field(ui, 'hosts'), 'laden.localtest.me\n*.laden.localtest.me');
  ui.set(field(ui, 'timezone'), 'Europe/Berlin');
  ui.set(field(ui, 'theme'), 'paper');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => row(ui, 'laden'), 'the new site in the list');
  assert.ok(ui.toasts().some((x) => /Site „laden“ angelegt, mit einer Startseite/.test(x)));
  assert.equal(
    server.read('site-store/laden.yaml'),
    'title: Unser Laden\nhosts: [laden.localtest.me, "*.laden.localtest.me"]\ntimezone: Europe/Berlin\n',
    'the title names the site and its home page',
  );
  assert.match(server.read('sites/laden/index.yaml'), /title: Unser Laden/);
  assert.match(server.read('sites/laden/_site.yaml'), /theme: paper/);
  assert.match(ui.text(row(ui, 'laden')), /paper/);
  assert.ok(
    ui.qa('#site-select option').some((o) => o.value === 'laden' && ui.text(o) === 'Unser Laden'),
    'the selector knows the new site, by its title',
  );
  assert.match(ui.text(row(ui, 'laden')), /Unser Laden \(laden\)/);
});

// On a new installation the dashboard says that there is no site yet, and the first site is the default one: it
// answers every address, also the one a platform gave.
test('The first site is the default site', async (t) => {
  const server = await startServer({ sites: [] });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/dashboard');
  ui.closeAfter(t, { junk: true });
  await ui.waitFor(() => ui.q('[data-view=dashboard] .empty'), 'the dashboard without a site');
  assert.match(ui.text(ui.q('[data-view=dashboard] .empty')), /Es gibt noch keine Site\./);
  ui.click(ui.byText('[data-view=dashboard] .empty a', 'Site anlegen'));
  await ui.waitFor(() => ui.byText('.empty button', 'Erste Site anlegen'), 'the list without a site');
  ui.click(ui.byText('.empty button', 'Erste Site anlegen'));
  await ui.waitFor(() => ui.dialog() && field(ui, 'theme'), 'the dialog with the themes');
  assert.equal(field(ui, 'default').checked, true, 'the first site is the default one');
  ui.set(field(ui, 'title'), 'Our Shop');
  ui.set(field(ui, 'theme'), 'paper');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => row(ui, 'our-shop'), 'the new site in the list');
  assert.match(server.read('site-store/our-shop.yaml'), /^default: true$/m);
});

test('Changing a site, taking it off the net, renaming and deleting it', async (t) => {
  const { server, ui } = await open(t);

  await menuAction(ui, 'kulturkreis', 'edit');
  ui.click(field(ui, 'default'));
  assert.equal(field(ui, 'block_ai_crawlers').checked, false, 'AI crawlers may read the site by default');
  assert.match(ui.text(field(ui, 'block_ai_crawlers').closest('label')), /Crawler von KI-Modellen aussperren/);
  ui.click(field(ui, 'block_ai_crawlers'));
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => /Standard-Site/.test(ui.text(row(ui, 'kulturkreis'))), 'the new default site');
  assert.doesNotMatch(ui.text(row(ui, 'demo')), /Standard-Site/, 'demo is not the default site any more');
  assert.doesNotMatch(server.read('site-store/demo.yaml'), /default/);
  assert.match(server.read('site-store/kulturkreis.yaml'), /^block_ai_crawlers: true$/m);

  await menuAction(ui, 'blog', 'disable');
  ui.click(ui.byText('.dialog footer button', 'Vom Netz nehmen'));
  await ui.waitFor(() => /vom Netz/.test(ui.text(row(ui, 'blog'))), 'off the net');
  assert.match(server.read('site-store/blog.yaml'), /disabled: true/);
  assert.ok(
    ui.qa('#site-select option').some((o) => o.value === 'blog' && ui.text(o) === 'Camus Journal · vom Netz'),
    'the selector says so, with the site_title of its theme',
  );
  choose(ui, 'blog', 'enable'); // putting it back asks nothing
  await ui.waitFor(() => row(ui, 'blog') && !/vom Netz/.test(ui.text(row(ui, 'blog'))), 'back on the net');

  await menuAction(ui, 'blog', 'rename');
  ui.set(field(ui, 'name'), 'journal');
  ui.click(ui.byText('.dialog footer button', 'Prüfen'));
  await ui.waitFor(
    () => /Aus dem Ordner \/sites\/blog wird \/sites\/journal/.test(ui.text(ui.dialog())),
    'what happens',
  );
  ui.click(ui.byText('.dialog footer button', 'Umbenennen'));
  await ui.waitFor(() => row(ui, 'journal'), 'renamed');
  assert.ok(server.exists('sites/journal/index.yaml') && !server.exists('sites/blog'), 'the folder moved along');
  assert.ok(!server.exists('site-store/blog.yaml') && server.exists('site-store/journal.yaml'));

  await menuAction(ui, 'journal', 'delete');
  assert.match(
    ui.text(ui.dialog()),
    /Löscht die Definition der Site und ihren Ordner \/sites\/journal mit allem darin: \d+ Dateien/,
  );
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => !row(ui, 'journal'), 'deleted');
  assert.ok(!server.exists('sites/journal') && !server.exists('site-store/journal.yaml'));
  assert.ok(!ui.qa('#site-select option').some((o) => o.value === 'journal'), 'gone from the selector');
});

test('A deleted site waits in the trash: the message brings it back at once, the trash later', async (t) => {
  const { server, ui } = await open(t);
  const before = server.read('site-store/fachtag.yaml');
  const deleteIt = async () => {
    await menuAction(ui, 'fachtag', 'delete');
    assert.match(ui.text(ui.dialog()), /30 Tage lang aus dem Papierkorb zurückholen/);
    ui.click(ui.byText('.dialog footer button', 'Löschen'));
    await ui.waitFor(() => !row(ui, 'fachtag'), 'deleted');
    assert.ok(!server.exists('sites/fachtag') && !server.exists('site-store/fachtag.yaml'));
  };
  await deleteIt();
  await ui.waitFor(() => ui.q('.toast [data-act=undo-delete]'), 'the message');
  ui.click(ui.q('.toast [data-act=undo-delete]'));
  await ui.waitFor(() => row(ui, 'fachtag'), 'back in the list');
  assert.equal(server.read('site-store/fachtag.yaml'), before, 'the definition as it was');
  assert.ok(server.exists('sites/fachtag/program'), 'with its content');
  assert.ok(
    ui.qa('#site-select option').some((o) => o.value === 'fachtag'),
    'and in the selector again',
  );

  await deleteIt();
  await ui.go('#/trash');
  const entry = () => ui.q('[data-view=trash] tr[data-path="/sites/fachtag"]');
  await ui.waitFor(entry, 'in the trash');
  assert.match(ui.text(entry()), /fachtag.*\d+ Dateien/);
  assert.equal(ui.q('.trash-name', entry()).title, 'Site');
  ui.click(ui.q('[data-act=restore]', entry()));
  await ui.waitFor(() => !entry(), 'brought back');
  assert.equal(server.read('site-store/fachtag.yaml'), before);
  assert.ok(
    ui.qa('#site-select option').some((o) => o.value === 'fachtag'),
    'in the selector at once',
  );
});

test('Whether visitors register on a site: it needs the public address', async (t) => {
  const { server, ui } = await open(t);
  await menuAction(ui, 'kulturkreis', 'edit');
  ui.set(field(ui, 'base_url'), '');
  ui.set(field(ui, 'registration'), 'open');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => ui.q('.dialog .banner.error:not([hidden])'), 'no public address');
  assert.match(ui.text(ui.q('.dialog .banner.error')), /nur mit einer öffentlichen Adresse registrieren/);

  ui.set(field(ui, 'base_url'), 'https://kulturkreis.localtest.me');
  ui.set(field(ui, 'registration'), 'approval');
  ui.set(field(ui, 'registration_notify'), 'Vorstand@example.org, vorstand@example.org');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  const saved = server.read('site-store/kulturkreis.yaml');
  assert.match(saved, /registration: approval/);
  assert.match(saved, /registration_notify: \[[Vv]orstand@example\.org\]/);

  await menuAction(ui, 'kulturkreis', 'edit');
  assert.equal(field(ui, 'registration').value, 'approval');
  ui.set(field(ui, 'registration'), '');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => ui.q('.dialog .banner.error:not([hidden])'), 'whom to tell without registering');
  assert.match(ui.text(ui.q('.dialog .banner.error')), /zählt nur, wo sich Besucher registrieren/);
  ui.set(field(ui, 'registration_notify'), '');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved again');
  assert.doesNotMatch(server.read('site-store/kulturkreis.yaml'), /registration/);
});

test('A further language gets hosts of its own: a row per language, which follows the field of the languages', async (t) => {
  const { server, ui } = await open(t);
  await menuAction(ui, 'blog', 'edit');
  const hostsOf = (lang) => ui.q('.dialog [data-language-hosts="' + lang + '"]');
  const baseOf = (lang) => ui.q('.dialog [data-language-base="' + lang + '"]');
  assert.ok(hostsOf('de') && !hostsOf('en'), 'a row for the further language, none for the first');
  ui.set(hostsOf('de'), 'blog-de.localtest.me, www.blog-de.localtest.me');
  ui.set(baseOf('de'), 'https://blog-de.localtest.me');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => ui.q('.dialog .banner.error:not([hidden])'), 'no public address of the site');
  assert.match(ui.text(ui.q('.dialog .banner.error')), /braucht die öffentliche Adresse der Site/);

  ui.set(field(ui, 'base_url'), 'https://blog.localtest.me');
  ui.set(field(ui, 'languages'), 'en, de, fr');
  assert.equal(hostsOf('de').value, 'blog-de.localtest.me, www.blog-de.localtest.me', 'what was typed stays');
  assert.ok(hostsOf('fr'), 'a row for the new language');
  ui.set(baseOf('de'), 'https://elsewhere.localtest.me');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(
    () => /gehört zu keinem ihrer Hosts/.test(ui.text(ui.q('.dialog .banner.error'))),
    'an address that is none of its hosts',
  );
  ui.set(baseOf('de'), 'https://blog-de.localtest.me');
  ui.set(field(ui, 'languages'), 'en, de');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(
    server.read('site-store/blog.yaml'),
    /language_hosts:\n  de:\n    hosts: \[blog-de\.localtest\.me, www\.blog-de\.localtest\.me\]\n    base_url: https:\/\/blog-de\.localtest\.me\n/,
  );
  assert.match(ui.text(row(ui, 'blog')), /de blog-de\.localtest\.me.*de https:\/\/blog-de\.localtest\.me/);

  await menuAction(ui, 'blog', 'edit');
  assert.equal(baseOf('de').value, 'https://blog-de.localtest.me', 'as saved');
  ui.set(hostsOf('de'), '');
  ui.set(baseOf('de'), '');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved again');
  assert.doesNotMatch(server.read('site-store/blog.yaml'), /language_hosts/);
});

test('A language falls back to others: a row per language, which follows the field of the languages', async (t) => {
  const { server, ui } = await open(t);
  await menuAction(ui, 'blog', 'edit');
  const chainOf = (lang) => ui.q('.dialog [data-language-fallback="' + lang + '"]');
  assert.ok(chainOf('en') && chainOf('de'), 'a row for every language');
  assert.equal(chainOf('de').placeholder, 'en', 'the other languages as the example');
  assert.equal(chainOf('de').getAttribute('aria-label'), 'Ersatzsprachen für de');
  ui.set(chainOf('de'), 'en');
  ui.set(field(ui, 'languages'), 'en, de, fr');
  assert.equal(chainOf('de').value, 'en', 'what was typed stays');
  ui.set(chainOf('fr'), 'es, de');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => ui.q('.dialog .banner.error:not([hidden])'), 'a language the site does not have');
  assert.match(
    ui.text(ui.q('.dialog .banner.error')),
    /es ist keine Sprache der Site und kann nicht für fr einspringen/,
  );
  ui.set(chainOf('fr'), 'de, en');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(server.read('site-store/blog.yaml'), /fallbacks: \{de: \[en\], fr: \[de, en\]\}/);

  await menuAction(ui, 'blog', 'edit');
  assert.equal(chainOf('fr').value, 'de, en', 'as saved');
  ui.set(chainOf('de'), '');
  ui.set(chainOf('fr'), '');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved again');
  assert.doesNotMatch(server.read('site-store/blog.yaml'), /fallbacks/);
});

test('A site lets its visitors sign in through the services of the configuration', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-visitors-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const { server, ui } = await open(t, {
    config:
      `visitors: {dir: ${dir}, providers: [{name: google, type: google, client_id: abc, client_secret_env: CAMUS_UNSET}, ` +
      `{name: sso, type: oidc, title: Vereinskonto, issuer: "https://sso.example.org", client_id: abc, client_secret_env: CAMUS_UNSET}]}\n` +
      'mail: {from: noreply@example.org}\n',
  });
  await menuAction(ui, 'kulturkreis', 'edit');
  const service = (name) => ui.q('.dialog input[data-sign-in=' + name + ']');
  assert.ok(service('google') && service('sso'), 'the services of the configuration');
  assert.match(ui.text(ui.dialog()), /Besucher melden sich auch an mit.*Google.*Vereinskonto/);
  assert.match(ui.text(ui.dialog()), /https:\/\/<host>\/-\/account\/auth\/<name>\/callback/);
  ui.check(service('sso'), true);
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(server.read('site-store/kulturkreis.yaml'), /sign_in: \[sso\]/);

  await menuAction(ui, 'kulturkreis', 'edit');
  assert.ok(service('sso').checked && !service('google').checked, 'as saved');
  ui.check(service('sso'), false);
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved again');
  assert.doesNotMatch(server.read('site-store/kulturkreis.yaml'), /sign_in/);

  // The services know the callback below the path of the functions the site names.
  await menuAction(ui, 'kulturkreis', 'edit');
  ui.q('.dialog input[data-field=functions_prefix]').value = '/_site/';
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved with a path of the functions');
  assert.match(server.read('site-store/kulturkreis.yaml'), /functions_prefix: \/_site\//);
  await menuAction(ui, 'kulturkreis', 'edit');
  assert.equal(ui.q('.dialog input[data-field=functions_prefix]').value, '/_site/');
  assert.match(ui.text(ui.dialog()), /https:\/\/<host>\/_site\/account\/auth\/<name>\/callback/);
});

test('Only administrators see the sites', async (t) => {
  const server = await startServer({ roles: ['editor', 'publisher'] });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/changes');
  t.after(() => ui.close());
  assert.ok(!ui.byText('#nav a', 'Sites'), 'no entry in the rail');
  const r = await server.api('GET', '/site-store');
  assert.equal(r.status, 403);
});

test('An administrator names the managers and editors of a site; then nobody else sees it', async (t) => {
  const { server, ui } = await open(t);
  await menuAction(ui, 'kulturkreis', 'people');
  const managers = await ui.waitFor(() => ui.q('.dialog [data-people=manager]'), 'the people of the site');
  await ui.choosePeople(managers, { users: ['mara'] });
  await ui.choosePeople(ui.q('.dialog [data-people=editor]'), { users: ['berta', 'nora'] });
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => /eigene Leute/.test(ui.text(row(ui, 'kulturkreis'))), 'the site has people of its own');
  assert.match(server.read('site-store/kulturkreis.yaml'), /managers:\n  users: \[mara\]\n/);
  assert.match(server.read('site-store/kulturkreis.yaml'), /editors:\n  users: \[berta, nora\]\n/);
  // the administrator still sees it in the selector
  assert.ok(ui.qa('#site-select option').some((o) => o.value === 'kulturkreis'));
});

test('The dialogs of a site choose its managers and editors as well', async (t) => {
  const { server, ui } = await open(t);
  // a new site: the people are among its fields
  ui.click(ui.q('[data-act=new-site]'));
  await ui.waitFor(() => ui.dialog() && field(ui, 'theme'), 'the dialog to create a site');
  const people = ui.q('.dialog [data-section=people]');
  assert.ok(ui.q('[data-people=manager]', people) && ui.q('[data-people=editor]', people), 'managers and editors');
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');

  // a site there is: chosen in its dialog, saved with the rest of it
  await menuAction(ui, 'kulturkreis', 'edit');
  await ui.choosePeople(ui.q('.dialog [data-people=manager]'), { users: ['mara'], groups: ['vorstand'] });
  await ui.choosePeople(ui.q('.dialog [data-people=editor]'), { roles: ['redaktion'] });
  assert.ok(ui.q('.dialog [data-people=manager] [data-who="group:vorstand"]'));
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => /eigene Leute/.test(ui.text(row(ui, 'kulturkreis'))), 'the site has people of its own');
  const stored = server.read('site-store/kulturkreis.yaml');
  assert.match(stored, /managers:\n  users: \[mara\]\n  groups: \[vorstand\]\n/);
  assert.match(stored, /editors:\n  roles: \[redaktion\]\n/);

  // taken away again: the site is open
  await menuAction(ui, 'kulturkreis', 'edit');
  const managers = await ui.waitFor(() => ui.q('.dialog [data-people=manager]'), 'its managers');
  assert.ok(ui.q('[data-who="user:mara"]', managers), 'the dialog shows them');
  for (const remove of ui.qa('.dialog [data-section=people] .chip-remove')) ui.click(remove);
  assert.match(ui.text(managers), /Noch niemand/);
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => row(ui, 'kulturkreis') && !/eigene Leute/.test(ui.text(row(ui, 'kulturkreis'))), 'open again');
  assert.doesNotMatch(server.read('site-store/kulturkreis.yaml'), /managers|editors/);
});

test('The manager of a site names its editors; the site is not offered to others', async (t) => {
  const people = 'managers: {users: [tester]}\neditors: {users: [berta]}\n';
  const server = await startServer({
    roles: ['editor'],
    sites: ['blog', 'demo', 'kulturkreis'],
    files: { 'site-store/kulturkreis.yaml': 'hosts: [kulturkreis.localtest.me]\n' + people },
  });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/sites');
  ui.closeAfter(t, { junk: true });
  await ui.waitFor(() => row(ui, 'kulturkreis'), 'the site the tester manages');
  assert.equal(ui.qa('tr[data-site]').length, 1, 'only the managed site');
  assert.ok(!ui.q('[data-act=new-site]'), 'a manager creates no site');
  assert.ok(ui.q('[data-nav=sites]'), 'the rail offers the sites');
  ui.click(ui.q('tr[data-site=kulturkreis] [data-act=people]'));
  const editors = await ui.waitFor(() => ui.q('.dialog [data-people=editor]'), 'the editors');
  assert.ok(ui.q('[data-who="user:berta"]', editors), 'berta is one of them');
  assert.ok(!ui.q('.dialog [data-people=manager]'), 'a manager does not name managers');
  await ui.choosePeople(editors, { users: ['nora'] });
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(server.read('site-store/kulturkreis.yaml'), /editors:\n  users: \[berta, nora\]\n/);
  assert.match(server.read('site-store/kulturkreis.yaml'), /managers:\n  users: \[tester\]\n/);
});

// A small export of WordPress: a post, a page and an image, whose old site is gone (its address is on no network).
const WORDPRESS_EXPORT = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
  <title>Garden Club</title><link>http://127.0.0.1:9</link><language>en-US</language>
  <wp:wxr_version>1.2</wp:wxr_version>
  <item><title>Tomatoes</title><wp:post_id>10</wp:post_id><wp:status>inherit</wp:status>
    <wp:post_type>attachment</wp:post_type>
    <wp:attachment_url>http://127.0.0.1:9/wp-content/uploads/2024/05/tomatoes.jpg</wp:attachment_url></item>
  <item><title>Hello world</title><link>http://127.0.0.1:9/2024/05/hello-world/</link><wp:post_id>1</wp:post_id>
    <wp:post_date>2024-05-12 14:30:00</wp:post_date><wp:post_name>hello-world</wp:post_name>
    <wp:status>publish</wp:status><wp:post_type>post</wp:post_type>
    <content:encoded><![CDATA[<p>We grow <strong>tomatoes</strong>.</p>
<p><img src="http://127.0.0.1:9/wp-content/uploads/2024/05/tomatoes.jpg" alt="Tomatoes"></p>]]></content:encoded></item>
  <item><title>About us</title><link>http://127.0.0.1:9/our-club/</link><wp:post_id>20</wp:post_id>
    <wp:post_name>our-club</wp:post_name><wp:status>publish</wp:status><wp:post_type>page</wp:post_type>
    <content:encoded><![CDATA[<p>A club.</p>]]></content:encoded></item>
</channel>
</rss>
`;

test('A site from WordPress: the check says what the import would do, the import does it and reports', async (t) => {
  const { server, ui } = await open(t);
  await menuAction(ui, 'blog', 'import');
  assert.equal(ui.dialog().getAttribute('role'), 'dialog');
  ui.set(field(ui, 'posts'), 'garden');
  const file = field(ui, 'file');
  Object.defineProperty(file, 'files', {
    value: [new ui.window.File([WORDPRESS_EXPORT], 'garden.WordPress.xml', { type: 'text/xml' })],
  });
  file.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
  await ui.waitFor(() => field(ui, 'kind').value === 'wordpress', 'the export recognized');
  assert.equal(ui.text(ui.q('.dialog [data-info=recognized]')), 'Erkannt: ein Export aus WordPress.');
  assert.equal(ui.q('.dialog [data-kind=wordpress]').hidden, false);
  assert.equal(ui.q('.dialog [data-kind=typo3]').hidden, true);

  ui.click(ui.byText('.dialog footer button', 'Prüfen'));
  await ui.waitFor(() => ui.q('.dialog [data-report=check]'), 'the report of the check');
  assert.match(ui.text(ui.q('.dialog [data-report=check]')), /Was der Import tun würde.*3 Seiten und Beiträge/);
  assert.ok(!server.exists('sites/blog/garden/hello-world.yaml'), 'a check writes nothing');

  ui.click(ui.byText('.dialog footer button', 'Importieren'));
  await ui.waitFor(() => ui.q('.dialog [data-report=import]'), 'the report of the import');
  const report = ui.text(ui.q('.dialog [data-report=import]'));
  assert.match(report, /Was der Import getan hat/);
  assert.match(report, /1 Weiterleitung von einer alten Adresse/);
  assert.match(report, /1 Datei ließ sich nicht übernehmen.*Ihre Adresse liegt nicht im Internet/);
  assert.match(report, /Beitrag „Hello world“: Ein Bild, das sich nicht holen ließ \(.*\), wurde zu einem Link/);
  assert.match(server.read('sites/blog/garden/hello-world.yaml'), /We grow \*\*tomatoes\*\*\./);
  assert.match(server.read('sites/blog/our-club.yaml'), /title: About us/);
  await ui.waitFor(() => ui.byText('.dialog footer button', 'Zum Inhalt'), 'the way to the content');
});

// A new site that names no language takes that of the site imported into it, and the report says so; where a site names
// another one, the report says what that means, and nothing changes.
test('An import gives a new site its language, and says where a site has another one', async (t) => {
  const { server, ui } = await open(t);
  const german = WORDPRESS_EXPORT.replace('en-US', 'de-DE');
  const importInto = async (name) => {
    await menuAction(ui, name, 'import');
    const file = field(ui, 'file');
    Object.defineProperty(file, 'files', { value: [new ui.window.File([german], 'garden.xml', { type: 'text/xml' })] });
    file.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
    await ui.waitFor(() => field(ui, 'kind').value === 'wordpress', 'the export recognized');
    ui.click(ui.byText('.dialog footer button', 'Importieren'));
    await ui.waitFor(() => ui.q('.dialog [data-report=import]'), 'the report of the import');
    const report = ui.q('.dialog [data-report=import]');
    const said = { text: ui.text(report), other: ui.text(report.querySelector('[data-site-language]')) };
    await ui.waitFor(() => ui.byText('.dialog footer button', 'Schließen'), 'the end of the import');
    ui.click(ui.byText('.dialog footer button', 'Schließen'));
    await ui.waitFor(() => !ui.dialog(), 'the dialog closed');
    return said;
  };

  ui.click(ui.q('[data-act=new-site]'));
  await ui.waitFor(() => ui.dialog() && field(ui, 'theme'), 'the dialog with the themes');
  ui.set(field(ui, 'title'), 'Garden');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => row(ui, 'garden'), 'the new site in the list');
  const taken = await importInto('garden');
  assert.match(taken.text, /Die Sprache dieser Site, von der alten übernommen: Deutsch/);
  assert.equal(taken.other, '');
  assert.match(server.read('site-store/garden.yaml'), /^title: Garden\n(timezone: .+\n)?languages: \[de\]\n$/);

  const before = server.read('site-store/demo.yaml');
  const other = await importInto('demo');
  assert.match(other.text, /Die Sprache der Site in WordPress: de/);
  assert.match(other.other, /Die Sprache der Seiten ist Deutsch, die erste Sprache dieser Site aber Englisch/);
  assert.equal(server.read('site-store/demo.yaml'), before);
});

// A small export of TYPO3: the home page and a page with a text, its translation into Danish (which the site does
// not have) and a page that is hidden.
const TYPO3_EXPORT = (() => {
  const row = (table, uid, fields) =>
    `<tablerow index="${table}:${uid}" type="array"><fieldlist index="data" type="array">` +
    `<field index="uid">${uid}</field>` +
    Object.entries(fields)
      .map(([name, value]) => `<field index="${name}">${value}</field>`)
      .join('') +
    '</fieldlist></tablerow>';
  return (
    '<?xml version="1.0" encoding="utf-8" standalone="yes" ?><T3RecordDocument>' +
    '<header type="array"><meta type="array"><TYPO3_version>13.4.20</TYPO3_version></meta></header>' +
    '<records type="array">' +
    row('pages', 1, { pid: 0, title: 'Garden Club', slug: '/', doktype: 1, is_siteroot: 1 }) +
    row('pages', 2, { pid: 1, title: 'Our beds', slug: '/our-beds', doktype: 1, sorting: 1 }) +
    row('pages', 3, {
      pid: 1,
      title: 'Vores bede',
      slug: '/vores-bede',
      doktype: 1,
      sys_language_uid: 2,
      l10n_parent: 2,
    }) +
    row('pages', 4, { pid: 1, title: 'Members', slug: '/members', doktype: 1, hidden: 1, sorting: 2 }) +
    row('tt_content', 1, { pid: 2, CType: 'text', colPos: 0, bodytext: '&lt;p&gt;Tomatoes and beans.&lt;/p&gt;' }) +
    '</records></T3RecordDocument>'
  );
})();

test('A site from TYPO3: the import takes the pages and names the language the site lacks', async (t) => {
  const { server, ui } = await open(t);
  await menuAction(ui, 'blog', 'import');
  assert.equal(ui.dialog().getAttribute('role'), 'dialog');
  ui.set(field(ui, 'languages'), '0:en, 2:da');
  const file = field(ui, 'file');
  Object.defineProperty(file, 'files', {
    value: [new ui.window.File([TYPO3_EXPORT], 'garden.xml', { type: 'text/xml' })],
  });
  file.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
  await ui.waitFor(() => field(ui, 'kind').value === 'typo3', 'the export recognized');

  ui.click(ui.byText('.dialog footer button', 'Importieren'));
  await ui.waitFor(() => ui.q('.dialog [data-report=import]'), 'the report of the import');
  const report = ui.text(ui.q('.dialog [data-report=import]'));
  assert.match(report, /1 Seite oder Nachricht/);
  assert.match(report, /Die Übersetzungen in da wurden nicht übernommen/);
  assert.match(report, /1 versteckte Seite/);
  assert.match(server.read('sites/blog/our-beds.yaml'), /Tomatoes and beans\./);
  assert.ok(!server.exists('sites/blog/da/vores-bede.yaml'), 'no page in a language the site lacks');
});

// The export of a site downloads a ZIP archive of it; the import dialog of another site recognizes it as an export of
// Camus and takes its pages, its files and the home page in place of the empty one of a new site.
test('A site is exported, and its export is recognized and imported into a new site', async (t) => {
  const { server, ui } = await open(t, {
    files: {
      'site-store/copy.yaml': 'hosts: [copy.localtest.me]\n',
      'sites/copy/index.yaml': 'type: page\ntitle: copy\n',
    },
  });
  const anchors = ui.window.HTMLAnchorElement.prototype;
  const click = anchors.click;
  let downloaded = null;
  anchors.click = function () {
    downloaded = this;
  };
  t.after(() => {
    anchors.click = click;
  });
  choose(ui, 'demo', 'export');
  await ui.waitFor(() => downloaded, 'the download');
  assert.match(downloaded.href, /\/_camus\/api\/sites\/demo\/export$/);
  assert.ok(downloaded.hasAttribute('download'));
  const res = await ui.window.fetch(downloaded.href);
  assert.equal(res.status, 200);
  const archive = Buffer.from(await res.arrayBuffer());

  await menuAction(ui, 'copy', 'import');
  const file = field(ui, 'file');
  Object.defineProperty(file, 'files', {
    value: [new ui.window.File([archive], 'demo.zip', { type: 'application/zip' })],
  });
  file.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
  await ui.waitFor(() => field(ui, 'kind').value === 'camus', 'the export recognized');
  assert.equal(ui.text(ui.q('.dialog [data-info=recognized]')), 'Erkannt: ein Export aus Camus.');
  assert.equal(ui.q('.dialog [data-kind=camus]').hidden, false);
  assert.equal(ui.q('.dialog [data-kind=wordpress]').hidden, true);

  ui.click(ui.byText('.dialog footer button', 'Importieren'));
  await ui.waitFor(() => ui.q('.dialog [data-report=import]'), 'the report of the import');
  assert.match(ui.text(ui.q('.dialog [data-report=import]')), /Was der Import getan hat/);
  assert.equal(
    server.read('sites/copy/index.yaml'),
    server.read('sites/demo/index.yaml'),
    'the home page of the export',
  );
  assert.equal(server.read('sites/copy/tour/index.yaml'), server.read('sites/demo/tour/index.yaml'));
  assert.ok(server.exists('sites/copy/media/photos/lake.jpg'));
  assert.equal(
    server.read('sites/copy/media/photos/_meta/lake.jpg.yaml'),
    server.read('sites/demo/media/photos/_meta/lake.jpg.yaml'),
    'the metadata of a file as they are',
  );
});
