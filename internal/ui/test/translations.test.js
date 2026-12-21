'use strict';
// Content in several languages in the editorial UI: the blog has a German part (content/sites/blog/de), whose pages
// name their English originals.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

async function open(t, hash, ready, opts = {}) {
  const server = await startServer(opts);
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}

test('The form of a translation shows what it shares with its original without an input, and the texts of the original', async (t) => {
  const file = 'sites/blog/de/events/nordhafen-dev-expo-2026.yaml';
  const { server, ui } = await open(t, '#/edit/' + file, '.schema-field[data-field=start]');
  const start = ui.q('.schema-field[data-field=start]');
  assert.ok(start.hasAttribute('data-shared'), 'the start is the same in every language');
  assert.ok(!start.querySelector('input'), 'without an input');
  assert.equal(ui.text(start.querySelector('.shared-value')), '20.05.2026, 09:00');
  assert.match(ui.text(start), /In jeder Sprache gleich: kommt aus dem Original \(EN\)/);
  assert.equal(start.querySelector('a').getAttribute('href'), '#/edit/sites/blog/events/nordhafen-dev-expo-2026.yaml');
  assert.ok(ui.q('.schema-field[data-field=image][data-shared]'), 'so is the image');

  const where = ui.q('.schema-field[data-field=location]');
  assert.ok(!where.hasAttribute('data-shared') && where.querySelector('input'), 'the venue is its own');
  assert.equal(ui.text(where.querySelector('.original-text summary')), 'Original (EN)');
  assert.equal(ui.text(where.querySelector('.original-body')), 'Exhibition center Nordhafen, hall 3');
  assert.ok(
    ui.qa('.original-body').some((body) => ui.text(body) === 'Nordhafen Dev Expo 2026'),
    'the title of the original',
  );

  const langs = ui.q('.editor-langs');
  assert.deepEqual(
    ui
      .qa('.chip.lang', langs)
      .map((chip) => [ui.text(chip), chip.getAttribute('href') || chip.getAttribute('aria-current')]),
    [
      ['EN', '#/edit/sites/blog/events/nordhafen-dev-expo-2026.yaml'],
      ['DE', 'true'],
    ],
  );
  assert.match(ui.text(langs), /Übersetzung von Nordhafen Dev Expo 2026/);
  assert.ok(!ui.q('input[aria-label=translation_of]'), 'the link to the original is no further field');

  // Saving the form writes the own fields only; the shared ones stay with the original.
  ui.set(where.querySelector('input'), 'Messehalle 3');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /location: Messehalle 3/.test(server.read(file)), 'saved');
  assert.doesNotMatch(server.read(file), /start:|image:/);
});

test('The form of an original links its translations', async (t) => {
  const { ui } = await open(t, '#/edit/sites/blog/events/nordhafen-dev-expo-2026.yaml', '.editor-langs');
  assert.ok(ui.q('.schema-field[data-field=start] input'), 'an original edits its start');
  assert.ok(!ui.q('.original-text'), 'and shows no original');
  assert.deepEqual(
    ui.qa('.editor-langs .chip.lang').map((chip) => chip.getAttribute('href') || chip.getAttribute('aria-current')),
    ['true', '#/edit/sites/blog/de/events/nordhafen-dev-expo-2026.yaml'],
  );
  assert.doesNotMatch(ui.text(ui.q('.editor-langs')), /Übersetzung von/);
});

// Every shipped post has its German version: the tests translate a post of their own.
const untranslated = {
  'sites/blog/posts/new.yaml': 'type: article\ntitle: New\nfields:\n  teaser: Themes live in the release.\n',
};

test('The content list links the versions of a page and translates it into a language it has none in', async (t) => {
  const { server, ui } = await open(t, '#/content/blog/posts', 'tr[data-name="new.yaml"]', { files: untranslated });
  const row = (name) => ui.q('tr[data-name="' + name + '"]');
  const link = row('hello-camus.yaml').querySelector('a.chip.lang');
  assert.equal(ui.text(link), 'DE');
  assert.equal(link.getAttribute('href'), '#/edit/sites/blog/de/posts/hello-camus.yaml');
  const button = row('new.yaml').querySelector('button[data-translate=de]');
  assert.equal(ui.text(button), '+ DE');

  ui.click(button);
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog .translate-address input'), 'the dialog');
  assert.equal(ui.text(ui.q('.dialog h2')), 'Übersetzen nach DE');
  assert.deepEqual(
    ui.qa('.dialog .translate-address code').map((code) => ui.text(code)),
    ['/de', 'posts'],
    'the folder of the language, and the version of the folder of the original',
  );
  const name = ui.q('.dialog .translate-address input');
  assert.equal(name.value, 'new', "the original's name to begin with");
  const confirm = () => ui.byText('.dialog footer button', 'Übersetzen');
  ui.set(name, 'hello-camus');
  await ui.waitFor(() => /gibt es schon/.test(ui.text(ui.dialog())), 'a name that is taken');
  assert.ok(confirm().disabled);
  ui.set(name, 'neu');
  await ui.waitFor(() => !confirm().disabled, 'a free name');
  ui.click(confirm());
  await ui.waitFor(
    () => ui.window.location.hash === '#/edit/sites/blog/de/posts/neu.yaml',
    'the editor of the translation',
  );
  const made = server.read('sites/blog/de/posts/neu.yaml');
  assert.match(made, /translation_of: ref:\/posts\/new/);
  assert.doesNotMatch(made, /date:|image: /, 'what is the same in every language stays with the original');
  await ui.waitFor(() => ui.q('.schema-field[data-field=date][data-shared]'), 'the form of the translation');
});

test('A translation whose original changed says so, shows what changed, and follows it again when told', async (t) => {
  const server = await startServer({ files: untranslated });
  t.after(() => server.stop());
  const made = await server.api('POST', '/translations', {
    source: '/sites/blog/posts/new.yaml',
    lang: 'de',
    target: '/de/posts/neu',
  });
  assert.equal(made.status, 201);
  assert.equal((await server.api('POST', '/publish', {})).status, 201);
  const original = 'sites/blog/posts/new.yaml';
  server.write(
    original,
    server.read(original).replace('Themes live in the release', 'Themes live safely in the release'),
  );

  const ui = await openUI(server, '#/content/blog/posts');
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q('tr[data-name="new.yaml"] a.chip.lang'), 'the list');
  assert.ok(ui.q('tr[data-name="new.yaml"] a.chip.lang').classList.contains('outdated'));
  assert.ok(!ui.q('tr[data-name="hello-camus.yaml"] a.chip.lang').classList.contains('outdated'));

  const file = 'sites/blog/de/posts/neu.yaml';
  await ui.go('#/edit/' + file);
  await ui.waitFor(() => ui.q('[data-outdated]'), 'the note');
  assert.match(ui.text(ui.q('[data-outdated]')), /Die Änderungen stehen unter den Feldern/);
  const teaser = ui.q('.schema-field[data-field=teaser] .original-text');
  assert.ok(teaser.classList.contains('changed') && teaser.open);
  assert.match(ui.text(teaser.querySelector('summary')), /Im Original geändert \(EN\)/);
  assert.deepEqual(
    ui.qa('ins', teaser).map((ins) => ui.text(ins)),
    ['safely'],
  );
  const before = server.read(file);
  ui.click(ui.byText('[data-outdated] button', 'Als aktuell markieren'));
  assert.ok(!ui.q('[data-outdated]') && !ui.q('.original-text.changed'), 'it follows the original again');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => server.read(file) !== before, 'saved');
  const base = /translation_base: (\w+)/.exec(server.read(file))[1];
  assert.notEqual(base, /translation_base: (\w+)/.exec(before)[1]);
  const doc = (await server.api('GET', '/models/' + file)).json;
  assert.equal(doc.translation.original.outdated, undefined);
});

test('Deleting an original asks what becomes of its translations: one of them can become the original', async (t) => {
  const { server, ui } = await open(t, '#/content/blog/events', 'tr[data-name="nordhafen-dev-expo-2026.yaml"]');
  ui.click(ui.menuItem(ui.q('[data-menu=more]', ui.q('tr[data-name="nordhafen-dev-expo-2026.yaml"]')), 'delete'));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog input[type=radio]'), 'the dialog');
  assert.match(
    ui.text(ui.dialog()),
    /Sie ist das Original dieser Übersetzungen:.*DE.*\/sites\/blog\/de\/events\/nordhafen-dev-expo-2026\.yaml/s,
  );
  ui.click(ui.q('.dialog input[type=radio][value=de]'));
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => !server.exists('sites/blog/events/nordhafen-dev-expo-2026.yaml'), 'deleted');
  const german = server.read('sites/blog/de/events/nordhafen-dev-expo-2026.yaml');
  assert.doesNotMatch(german, /translation_of/, 'the German version is the original now');
});

test('After an original moved, its translations can move into the versions of its new folder', async (t) => {
  const { server, ui } = await open(t, '#/content/blog/posts', 'tr[data-name="hello-camus.yaml"]', {
    files: {
      'sites/blog/archive/index.yaml': 'type: page\ntitle: Archive\n',
      'sites/blog/de/archiv/index.yaml': 'type: page\ntitle: Archiv\nmeta: {translation_of: ref:/archive}\n',
    },
  });
  ui.click(ui.q('[data-menu=more]', ui.q('tr[data-name="hello-camus.yaml"]')));
  ui.click(ui.q('[data-action=move]', ui.q('tr[data-name="hello-camus.yaml"]')));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  ui.set(ui.q('.dialog [data-field=address]'), '/archive/hello-camus');
  await ui.waitFor(() => !ui.byText('.dialog footer button', 'Verschieben').disabled, 'the plan');
  ui.click(ui.byText('.dialog footer button', 'Verschieben'));
  await ui.waitFor(() => ui.dialog() && /mitverschieben/.test(ui.text(ui.q('.dialog h2'))), 'the translations');
  assert.match(ui.text(ui.dialog()), /DE \/de\/posts\/hello-camus\.yaml → \/de\/archiv\/hello-camus\.yaml/);
  ui.click(ui.byText('.dialog footer button', 'Verschieben'));
  // the new file comes before the old one goes: the move is done when both are so
  await ui.waitFor(
    () =>
      server.exists('sites/blog/de/archiv/hello-camus.yaml') && !server.exists('sites/blog/de/posts/hello-camus.yaml'),
    'moved along',
  );
  assert.match(server.read('sites/blog/de/archiv/hello-camus.yaml'), /translation_of: ref:\/archive\/hello-camus/);
});

test('A folder links its versions in the content list and is translated as a folder', async (t) => {
  const { server, ui } = await open(t, '#/content/blog', 'tr[data-name=events]', {
    files: { 'sites/blog/manual/a.yaml': 'type: page\ntitle: A\n' },
  });
  assert.equal(
    ui.q('tr[data-name=events] a.chip.lang').getAttribute('href'),
    '#/content/blog/de/events',
    'the version of the folder',
  );
  assert.equal(
    ui.q('tr[data-name=de] a.chip.lang').getAttribute('href'),
    '#/content/blog',
    'the folder of the language',
  );
  ui.click(ui.q('tr[data-name=manual] button[data-translate=de]'));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog .translate-address input'), 'the dialog');
  assert.match(ui.text(ui.dialog()), /Seiten werden einzeln übersetzt/);
  ui.set(ui.q('.dialog .translate-address input'), 'handbuch');
  await ui.waitFor(() => /Neuer Ordner \/de\/handbuch/.test(ui.text(ui.dialog())), 'the plan');
  ui.click(ui.byText('.dialog footer button', 'Übersetzen'));
  await ui.waitFor(() => ui.window.location.hash === '#/content/blog/de/handbuch', 'in the new folder');
  assert.match(server.read('sites/blog/de/handbuch/_meta/_folder.yaml'), /translation_of: ref:\/manual/);
});

test('The settings of a site have their texts in each further language', async (t) => {
  const { server, ui } = await open(t, '#/edit/sites/blog/_site.yaml', '.setting-translations[data-lang=de]');
  const footer = ui.q('.setting-translations[data-lang=de] input[aria-label="footer_text auf DE"]');
  assert.equal(footer.value, 'Gebaut mit Camus');
  assert.equal(footer.placeholder, 'Built with Camus', 'the setting as it is');
  assert.ok(!ui.q('.setting-translations input[aria-label="accent auf DE"]'), 'a color is the same in every language');
  ui.set(ui.q('.setting-translations input[aria-label="tagline auf DE"]'), 'Notizen über Camus');
  ui.set(footer, '');
  await ui.waitFor(() => /Ungespeicherte/.test(ui.text(ui.q('.page-head'))), 'something to save');
  ui.click(ui.byText('.page-head button', 'Speichern'));
  await ui.waitFor(() => /Notizen über Camus/.test(server.read('sites/blog/_site.yaml')), 'saved');
  const saved = server.read('sites/blog/_site.yaml');
  assert.match(saved, /translations:\n\s+de:\n\s+tagline: Notizen über Camus/);
  assert.doesNotMatch(saved, /Gebaut mit Camus/, 'an emptied text is left out');
});

test('The settings show a default of the theme as the pages of each language show it', async (t) => {
  const { ui } = await open(t, '#/edit/sites/demo/_site.yaml', '.setting-translations[data-lang=en]', {
    files: {
      'site-store/demo.yaml': 'hosts: [demo.localtest.me]\ntimezone: Europe/Berlin\nlanguages: [de, en]\n',
      'sites/demo/_site.yaml': 'type: site\ntitle: demo\nfields:\n  theme: paper\n',
    },
  });
  const tagline = ui.q('.setting[data-setting=tagline]');
  assert.equal(tagline.querySelector('input').value, 'Geschrieben auf Papier', 'in German, the first language');
  assert.ok(tagline.querySelector('.chip.modified').hidden, 'the default, not a text of the site');
  const english = ui.q('.setting-translations input[aria-label="tagline auf EN"]');
  assert.equal(english.value, '');
  assert.equal(english.placeholder, 'Written on paper', 'as the English pages show it');
});

test('The metadata of a file have their texts in the further languages', async (t) => {
  const { server, ui } = await open(t, '#/media/library', '.media-card[data-path="/media/camus-zeichen.svg"]');
  ui.click(ui.q('[data-act=meta]', ui.q('.media-card[data-path="/media/camus-zeichen.svg"]')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog .meta-translation[data-lang=de]'), 'the dialog');
  const german = ui.q('.dialog .meta-translation[data-lang=de]');
  assert.ok(german.open, 'it has texts in German');
  assert.match(ui.text(german.querySelector('summary')), /Texte auf DE/);
  const alt = german.querySelector('#file-meta-de-sf-alt');
  assert.match(alt.value, /^Eine terrakottafarbene Kugel/);
  assert.ok(!german.querySelector('[data-field=focus]') && !german.querySelector('[data-field=tags]'), 'only texts');
  ui.set(alt, 'Eine Kugel am Hang');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(
    () => /alt: Eine Kugel am Hang/.test(server.read('library/media/_meta/camus-zeichen.svg.yaml')),
    'saved',
  );
  assert.match(
    server.read('library/media/_meta/camus-zeichen.svg.yaml'),
    /alt: A terracotta ball/,
    'the text as it is stays',
  );
});
