'use strict';
// The AI assistance in the editorial UI (ai.js): writing and revising a text field, translating a page in advance into
// a draft, suggesting descriptions of an image, and what a site uses it for. The service is a fake (see fakeAI in
// harness.js), reached through the plugin that comes with Camus.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const BLOG = 'hosts: [blog.localtest.me, 127.0.0.1]\nlanguages: [en, de]\nai: [translate, write, describe]\n';

async function open(t, hash, ready, opts = {}) {
  const server = await startServer({ ai: true, files: { 'site-store/blog.yaml': BLOG }, ...opts });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t, { junk: true });
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}

const POST = 'sites/blog/posts/hello-camus.yaml';

async function draftOf(server, file) {
  const { json } = await server.api('GET', '/models/' + file + '?draft=1');
  return json.draft ? json.yaml : null;
}

test('A text field is revised with the AI service, and the editor takes the suggestion into the draft', async (t) => {
  const { server, ui } = await open(t, '#/edit/' + POST, '.schema-field[data-field=teaser] .ai-menu');
  const teaser = () => ui.q('.schema-field[data-field=teaser] textarea');
  const before = teaser().value;
  const menu = ui.q('.schema-field[data-field=teaser] .ai-menu');
  assert.equal(menu.getAttribute('aria-label'), 'Mit dem KI-Dienst schreiben');
  ui.click(menu);
  assert.deepEqual(
    ui.qa('.schema-field[data-field=teaser] .menu-item').map((item) => ui.text(item)),
    [
      'Aus Notizen schreiben …',
      'Verbessern',
      'Kürzen',
      'Teaser aus der Seite schreiben',
      'Nach meinen Vorgaben überarbeiten …',
    ],
  );
  ui.click(ui.q('.schema-field[data-field=teaser] [data-action=ai-improve]'));
  await ui.waitFor(() => /Vorschlag des KI-Dienstes/.test(ui.text(ui.dialog())), 'the suggestion');
  const suggestion = ui.q('.dialog textarea');
  assert.equal(suggestion.value, 'Neu: ' + before);
  ui.set(suggestion, 'A CMS of files.');
  ui.click(ui.byText('.dialog footer button', 'Übernehmen'));
  await ui.waitFor(() => !ui.dialog(), 'taken');
  assert.equal(teaser().value, 'A CMS of files.', 'as the editor changed it');
  await ui.waitFor(async () => /teaser: A CMS of files\./.test((await draftOf(server, POST)) || ''), 'drafted');
  assert.doesNotMatch(server.read(POST), /A CMS of files/, 'the page itself waits for the save');

  const asked = server.ai.requests[0];
  assert.match(asked.messages[0].content, /Improve the text/);
  assert.match(asked.messages[0].content, /Write in English/);
  assert.equal(asked.model, 'fake-model');
});

test('A teaser is written from the texts of the page', async (t) => {
  const { server, ui } = await open(t, '#/edit/' + POST, '.schema-field[data-field=teaser] .ai-menu');
  ui.click(ui.q('.schema-field[data-field=teaser] .ai-menu'));
  ui.click(ui.q('.schema-field[data-field=teaser] [data-action=ai-teaser]'));
  await ui.waitFor(() => /Vorschlag des KI-Dienstes/.test(ui.text(ui.dialog())), 'the suggestion');
  const page = server.ai.requests[0].messages[1].content;
  assert.match(page, /^Hello Camus\n\n/, 'the title first');
  assert.match(page, /every page is a YAML file/, 'and the texts');
  assert.doesNotMatch(page, /ref:\/media/, 'but not its links');
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
});

test('Waiting for the AI service can be given up', async (t) => {
  const { server, ui } = await open(t, '#/edit/' + POST, '.schema-field[data-field=image_alt] .ai-menu');
  server.ai.hold();
  const input = ui.q('.schema-field[data-field=image_alt] input');
  const before = input.value;
  ui.click(ui.q('.schema-field[data-field=image_alt] .ai-menu'));
  assert.ok(!ui.q('.schema-field[data-field=image_alt] [data-action=ai-draft]'), 'a line is written from no notes');
  ui.click(ui.q('.schema-field[data-field=image_alt] [data-action=ai-shorten]'));
  await ui.waitFor(() => /Der KI-Dienst arbeitet daran/.test(ui.text(ui.dialog())), 'waiting');
  await ui.waitFor(() => server.ai.requests.length === 1, 'asked');
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'given up');
  server.ai.release();
  await ui.settle();
  assert.equal(input.value, before, 'nothing changed');
  assert.ok(!ui.dialog(), 'and no suggestion comes after all');
  assert.deepEqual(ui.toasts(), []);
});

test('A translation is translated in advance into the draft, and the editor shows it', async (t) => {
  const file = 'sites/blog/de/posts/hello-camus.yaml';
  const { server, ui } = await open(t, '#/edit/' + file, '[data-pretranslate=all]');
  const saved = server.read(file);
  ui.click(ui.q('[data-pretranslate=all]'));
  await ui.waitFor(() => /Alle Texte vorübersetzen\?/.test(ui.text(ui.dialog())), 'asked');
  ui.click(ui.byText('.dialog footer button', 'Vorübersetzen'));
  await ui.waitFor(() => ui.toasts().some((x) => /Texte in deinen Entwurf vorübersetzt/.test(x)), 'done');
  await ui.waitFor(() => ui.q('.schema-field[data-field=teaser] textarea'), 'the editor anew');
  assert.match(ui.q('.schema-field[data-field=teaser] textarea').value, /^EN A CMS in which every page is a file/);
  assert.equal(ui.q('.editor-body input[aria-label=Titel]').value, 'EN Hello Camus');
  const draft = await draftOf(server, file);
  assert.match(draft, /translation_of: ref:\/posts\/hello-camus/);
  assert.match(draft, /translation_base: /, 'it follows the original as it is now');
  assert.doesNotMatch(draft, /image: /, 'the image stays with the original');
  assert.equal(server.read(file), saved, 'the page itself waits for the save');
  assert.match(server.ai.requests[0].messages[0].content, /from English into German/);
});

test('The translate dialog translates a new translation in advance', async (t) => {
  // a page of its own, which nothing has translated yet
  const files = {
    'site-store/blog.yaml': BLOG,
    'sites/blog/posts/ai-probe.yaml': 'type: article\ntitle: AI probe\nfields:\n  teaser: A try.\n',
  };
  const { server, ui } = await open(t, '#/content/blog/posts', 'tr[data-name="ai-probe.yaml"]', { files });
  ui.click(ui.q('tr[data-name="ai-probe.yaml"] button[data-translate=de]'));
  await ui.waitFor(() => ui.q('.dialog [data-field=pretranslate]'), 'the dialog');
  ui.check(ui.q('.dialog [data-field=pretranslate]'), true);
  ui.click(ui.byText('.dialog footer button', 'Übersetzen'));
  await ui.waitFor(() => /#\/edit\/sites\/blog\/de\/posts\//.test(ui.window.location.hash), 'the translation opens');
  const file = ui.window.location.hash.slice('#/edit/'.length);
  await ui.waitFor(async () => /title: EN /.test((await draftOf(server, file)) || ''), 'translated into the draft');
  assert.doesNotMatch(server.read(file), /title: EN /, 'the translation itself is as it was made');
});

test('Descriptions of an image are suggested in each language and go into the form', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card[data-path="/media/about.png"]');
  ui.click(ui.q('[data-act=meta]', ui.q('.media-card[data-path="/media/about.png"]')));
  await ui.waitFor(() => ui.q('.dialog [data-act=describe]'), 'the dialog');
  ui.set(ui.q('.dialog #file-meta-sf-caption'), 'Our team');
  ui.click(ui.q('.dialog [data-act=describe]'));
  await ui.waitFor(() => ui.q('.dialog textarea[data-lang=de]'), 'the suggestions');
  assert.equal(ui.q('.dialog textarea[data-lang=en]').value, 'An empty stage');
  ui.set(ui.q('.dialog textarea[data-lang=de]'), 'Eine leere Bühne,\nim Licht');
  ui.click(ui.byText('.dialog footer button', 'Übernehmen'));
  await ui.waitFor(() => ui.q('.dialog #file-meta-sf-alt') && ui.q('.dialog #file-meta-sf-alt').value, 'taken');
  assert.equal(ui.q('.dialog #file-meta-sf-alt').value, 'An empty stage');
  assert.equal(ui.q('.dialog #file-meta-de-sf-alt').value, 'Eine leere Bühne, im Licht');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  // the credit and the license the image had stay beside the new descriptions
  assert.equal(
    server.read('sites/blog/media/_meta/about.png.yaml'),
    'alt: An empty stage\ncaption: Our team\ncredit: Camus (demo)\n' +
      'license: Made for the demo content of Camus, free to use.\n' +
      'translations:\n  de:\n    alt: Eine leere Bühne, im Licht\n',
  );
  const asked = server.ai.requests[0].messages[1].content;
  assert.match(asked[0].text, /about\.png; caption: Our team/);
  assert.match(asked[1].image_url.url, /^data:image\/jpeg;base64,/);
});

test('An SVG is described from its code, and its details offer the suggestion as an image does', async (t) => {
  const files = {
    'site-store/blog.yaml': BLOG,
    'sites/blog/media/sun.svg':
      '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><circle cx="50" cy="50" r="30" fill="gold"/></svg>',
  };
  const { server, ui } = await open(t, '#/media/blog', '.media-card[data-path="/media/sun.svg"]', { files });
  ui.click(ui.q('[data-act=meta]', ui.q('.media-card[data-path="/media/sun.svg"]')));
  await ui.waitFor(() => ui.q('.dialog [data-act=describe]'), 'the offer of a description');
  ui.click(ui.q('.dialog [data-act=describe]'));
  await ui.waitFor(() => ui.q('.dialog textarea[data-lang=en]'), 'the suggestions');
  assert.equal(ui.q('.dialog textarea[data-lang=en]').value, 'An empty stage');
  const asked = server.ai.requests[0].messages[1].content;
  assert.match(asked, /sun\.svg/);
  assert.match(asked, /<circle cx="50" cy="50" r="30" fill="gold"\/>/);
});

test('A suggested description changes as the editor asks, in a conversation that keeps what was said', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card[data-path="/media/about.png"]');
  ui.click(ui.q('[data-act=meta]', ui.q('.media-card[data-path="/media/about.png"]')));
  await ui.waitFor(() => ui.q('.dialog [data-act=describe]'), 'the dialog');
  ui.click(ui.q('.dialog [data-act=describe]'));
  await ui.waitFor(() => ui.q('.dialog textarea[data-lang=en]'), 'the suggestions');
  ui.set(ui.q('.dialog textarea[data-lang=en]'), 'An empty stage in the light');
  ui.set(ui.q('.dialog [data-field=describe-ask]'), 'bitte detaillierter');
  ui.click(ui.q('.dialog [data-act=describe-again]'));
  await ui.waitFor(() => ui.qa('.describe-log [data-turn=assistant]').length === 2, 'the next suggestion');
  assert.deepEqual(
    ui.qa('.describe-log .help-turn').map((turn) => ui.text(turn)),
    [
      'EN: An empty stage in the lightDE: Eine leere Bühne',
      'bitte detaillierter',
      'Beschreibung auf ENBeschreibung auf DE',
    ],
  );
  assert.equal(ui.q('.dialog textarea[data-lang=en]').value, 'An empty stage with a red curtain');
  assert.equal(ui.q('.dialog [data-field=describe-ask]').value, '', 'ready for the next request');
  const messages = server.ai.requests[server.ai.requests.length - 1].messages;
  assert.equal(messages.length, 4);
  assert.deepEqual(JSON.parse(messages[2].content), { en: 'An empty stage in the light', de: 'Eine leere Bühne' });
  assert.match(messages[3].content, /: bitte detaillierter$/);
  ui.click(ui.byText('.dialog footer button', 'Übernehmen'));
  await ui.waitFor(() => ui.q('.dialog #file-meta-sf-alt') && ui.q('.dialog #file-meta-sf-alt').value, 'taken');
  assert.equal(ui.q('.dialog #file-meta-sf-alt').value, 'An empty stage with a red curtain');
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
});

test('The details of an image offer the focal point the AI service sees, once it has looked', async (t) => {
  const files = { 'site-store/blog.yaml': BLOG.replace('describe]', 'describe, focus]') };
  const { server, ui } = await open(t, '#/media/blog', '.media-card[data-path="/media/about.png"]', { files });
  const details = async () => {
    ui.click(ui.q('[data-act=meta]', ui.q('.media-card[data-path="/media/about.png"]')));
    await ui.waitFor(() => ui.q('.dialog [data-act=take-focus][data-by=ai]'), 'the suggestion of the service');
  };
  await details();
  const take = ui.q('.dialog [data-act=take-focus]');
  assert.equal(ui.text(take), 'Vorschlag übernehmen (25% 30%): Die Bühne');
  assert.equal(take.title, 'Was der KI-Dienst im Bild sieht');
  assert.ok(!ui.q('.dialog [data-info=focus-ai]'), 'no longer waiting');
  ui.click(take);
  assert.deepEqual(
    [ui.q('.dialog #file-meta-sf-focus').value, ui.q('.dialog #file-meta-sf-focus-y').value],
    ['25', '30'],
  );
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(server.read('sites/blog/media/_meta/about.png.yaml'), /focus: "?25% 30%"?/);
  const asked = server.ai.requests.filter((r) => r.messages[0].content.includes('Which point must every crop keep'));
  assert.equal(asked.length, 1);
  assert.match(asked[0].messages[0].content, /in a few words in German/);
  assert.match(asked[0].messages[1].content[0].image_url.url, /^data:image\/jpeg;base64,/);

  await details(); // the service is not asked again for the same image
  assert.equal(
    server.ai.requests.filter((r) => r.messages[0].content.includes('Which point must every crop keep')).length,
    1,
  );
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
});

test('A site names what it uses the AI service for; one that names nothing offers nothing', async (t) => {
  const { server, ui } = await open(t, '#/sites', 'tr[data-site=blog]');
  ui.click(ui.q('[data-menu="site-blog"]'));
  ui.click(ui.q('tr[data-site=blog] [data-action=edit]'));
  await ui.waitFor(() => ui.q('.dialog [data-ai=write]'), 'the dialog');
  assert.match(ui.text(ui.q('.dialog .site-ai')), /an den KI-Dienst des Servers \(fake-model\)/);
  assert.ok(ui.q('.dialog [data-ai=translate]').checked && ui.q('.dialog [data-ai=describe]').checked);
  assert.match(ui.text(ui.q('.dialog [data-ai=help]').closest('label')), /Hilfe-Assistent kennt die Site/);
  assert.match(ui.text(ui.q('.dialog [data-ai=create]').closest('label')), /Hilfe-Assistent legt Seiten an/);
  assert.match(
    ui.text(ui.q('.dialog [data-ai=tools]').closest('label')),
    /Hilfe-Assistent arbeitet mit den Werkzeugen/,
  );
  ui.click(ui.q('.dialog [data-ai=write]'));
  ui.click(ui.q('.dialog [data-ai=help]'));
  ui.click(ui.q('.dialog [data-ai=create]'));
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(server.read('site-store/blog.yaml'), /ai: \[translate, describe, help, create\]/);

  await ui.go('#/edit/' + POST);
  await ui.waitFor(() => ui.q('.schema-field[data-field=teaser] textarea'), 'the editor');
  assert.ok(!ui.q('.ai-menu'), 'nothing to write with');

  // the plugin that answers is one of the plugins of the server, used by the AI assistance
  await ui.go('#/plugins');
  const used = await ui.waitFor(() => ui.q('tr[data-plugin=ai] [data-info=ai]'), 'the plugin of the AI service');
  assert.equal(ui.text(used), 'die KI-UnterstützungModell: fake-model');
  assert.equal(ui.text(ui.q('tr[data-plugin=ai] td strong')), 'OpenAI API');
});

test('The help assistant answers in a panel beside the view, from the handbook, and knows where the editor is', async (t) => {
  const { server, ui } = await open(t, '#/edit/' + POST, '.schema-field[data-field=teaser]');
  const help = ui.q('#help');
  assert.equal(help.getAttribute('aria-label'), 'Hilfe');
  ui.click(help);
  const panel = ui.q('.help-panel');
  assert.ok(!panel.hidden && help.getAttribute('aria-expanded') === 'true', 'the panel is open');
  assert.equal(ui.text(ui.q('header h2', panel)), 'Merope');
  assert.match(ui.text(ui.q('.help-log', panel)), /^Ich bin Merope, die Hilfe-Assistentin\./);
  assert.deepEqual(
    ui.qa('.help-examples .chip', panel).map((chip) => ui.text(chip)),
    [
      'Wie lege ich eine neue Seite an?',
      'Warum sehe ich meine Änderung nicht auf der Website?',
      'Wie übersetze ich eine Seite?',
    ],
  );
  ui.set(ui.q('.help-ask textarea', panel), 'Wie lege ich eine neue Seite an?');
  ui.click(ui.byText('.help-ask button', 'Fragen', panel));
  await ui.waitFor(() => /Quellen:/.test(ui.text(ui.q('.help-turn.assistant', panel))), 'the answer');
  const reply = ui.q('.help-turn.assistant', panel);
  assert.equal(ui.text(reply.querySelector('strong')), 'Neue Seite', 'the marks of the answer are elements');
  assert.deepEqual(
    ui.qa('li', reply).map((li) => ui.text(li)),
    ['Titel eingeben', 'Typ wählen'],
  );
  assert.match(ui.text(reply.querySelector('.help-sources')), /Eine neue Seite anlegen/);
  assert.equal(ui.text(ui.q('.help-turn.user', panel)), 'Wie lege ich eine neue Seite an?');

  const asked = server.ai.requests.at(-1);
  assert.equal(asked.stream, true);
  const system = asked.messages[0].content;
  assert.match(system, /### Eine neue Seite anlegen/);
  assert.match(
    system,
    /the area edit, the page or folder \/sites\/blog\/posts\/hello-camus\.yaml \(of the type article\)/,
  );
  assert.match(system, /Answer in German/);

  // a question after it takes the conversation along
  ui.set(ui.q('.help-ask textarea', panel), 'Und wie lösche ich sie?');
  ui.key(ui.q('.help-ask textarea', panel), 'Enter');
  await ui.waitFor(
    () => ui.qa('.help-turn.assistant', panel).length === 2 && !/arbeitet/.test(ui.text(panel)),
    'the second answer',
  );
  const second = server.ai.requests.at(-1).messages;
  assert.deepEqual(
    second.slice(1).map((m) => m.role),
    ['user', 'assistant', 'user'],
  );
  assert.equal(second[3].content, 'Und wie lösche ich sie?');

  ui.click(ui.q('[data-act=help-new]', panel));
  assert.equal(ui.qa('.help-turn', panel).length, 0, 'a new conversation');
  ui.key(ui.q('.help-ask textarea', panel), 'Escape');
  assert.ok(panel.hidden, 'Escape closes it');
});

test('The help assistant knows a site that asks for it, and links the pages it answers from', async (t) => {
  const { server, ui } = await open(t, '#/content/blog', '#help', {
    files: { 'site-store/blog.yaml': BLOG.replace('describe]', 'describe, help]') },
  });
  ui.click(ui.q('#help'));
  const panel = ui.q('.help-panel');
  assert.match(ui.text(panel), /nach dieser Site/);
  assert.match(ui.text(panel), /aus der Site, formuliert vom KI-Dienst/);
  ui.set(ui.q('.help-ask textarea', panel), 'Worum geht es im Artikel Hello Camus?');
  ui.click(ui.byText('.help-ask button', 'Fragen', panel));
  await ui.waitFor(() => ui.q('.help-pages', panel), 'the pages of the answer');
  const link = ui.byText('.help-pages a', 'Hello Camus (/posts/hello-camus)', panel);
  assert.equal(link.getAttribute('href'), '#/edit/' + POST);
  const system = server.ai.requests.at(-1).messages[0].content;
  assert.match(system, /About the site:\nThe site blog, in English/);
  assert.match(system, /Page \/posts\/hello-camus, of the type Artikel: Hello Camus/);
});

test('The help assistant proposes a page it is told to make, changes it, and the editor creates it with a click', async (t) => {
  const { server, ui } = await open(t, '#/content/blog', '#help', {
    files: { 'site-store/blog.yaml': BLOG.replace('describe]', 'describe, help, create]') },
  });
  ui.click(ui.q('#help'));
  const panel = ui.q('.help-panel');
  assert.match(ui.text(panel), /Erstelle eine Seite über unser Sommerfest/);
  const tell = async (text, proposals) => {
    ui.set(ui.q('.help-ask textarea', panel), text);
    ui.click(ui.byText('.help-ask button', 'Fragen', panel));
    await ui.waitFor(() => ui.qa('.help-proposal', panel).length === proposals, 'the proposal');
    return ui.qa('.help-proposal', panel).at(-1);
  };
  let card = await tell('Erstelle eine Seite über unseren Chor', 1);
  assert.match(ui.text(card), /^Neue Seite: Unser Chor/);
  assert.match(ui.text(card), /Typ\s*Seite\s*Adresse\s*\/unser-chor\s*Menü\s*ein Eintrag auf der obersten Ebene/);
  assert.equal(ui.text(ui.q('[data-field=teaser] p:last-child', card)), 'Wir singen.');
  assert.equal(ui.text(ui.q('[data-field=body] strong', card)), 'dienstags', 'the Markdown of a text');
  assert.match(ui.text(card), /Offen gelassen: Titelbild, Bildbeschreibung, Inhaltselemente/);
  assert.ok(!server.exists('sites/blog/unser-chor.yaml'), 'nothing is written before');
  assert.equal(server.ai.requests.at(-1).response_format.type, 'json_object');

  // told what to change: the proposal so far goes along, and the new one replaces it
  card = await tell('Nenn sie lieber Der Chor', 2);
  assert.match(server.ai.requests.at(-1).messages[0].content, /The page you proposed[^\n]*\n\{"create":true/);
  assert.match(ui.text(ui.q('.help-proposal', panel)), /Ersetzt durch den Vorschlag darunter\./);
  assert.equal(ui.qa('.help-proposal', panel)[0].querySelector('button'), null, 'the replaced one has no buttons');
  assert.match(ui.text(card), /^Neue Seite: Der Chor/);

  ui.click(ui.q('[data-act=proposal-create]', card));
  await ui.waitFor(() => ui.window.location.hash === '#/edit/sites/blog/der-chor.yaml', 'the editor');
  const page = server.read('sites/blog/der-chor.yaml');
  assert.match(page, /^type: page\ntitle: Der Chor\nfields:\n  teaser: Wir singen\.\n  body: \|/);
  assert.match(page, /Komm vorbei!/);
  const menu = server.read('sites/blog/_navigation.yaml');
  assert.ok(menu.indexOf('label: Der Chor') > menu.indexOf('label: About'), 'an entry at the end of the menu');
  assert.match(menu, /label: Der Chor\n\s+url: "?ref:\/der-chor/);
  card = ui.qa('.help-proposal', panel).at(-1);
  assert.match(ui.text(card), /Angelegt\. Im Editor öffnen/);
  assert.equal(ui.q('a', card.querySelector('.help-done')).getAttribute('href'), '#/edit/sites/blog/der-chor.yaml');

  // what became of it goes along with the next message; a proposal is discarded
  await tell('Erstelle die Seite über den Chor noch einmal, lieber als Der Chor', 3);
  const history = server.ai.requests
    .at(-1)
    .messages.map((message) => message.content)
    .join('\n');
  assert.match(
    history,
    /Ich habe die Seite „Der Chor“ \(\/der-chor\) vom Typ Seite vorgeschlagen\. Du hast sie angelegt\./,
  );
  assert.equal(server.ai.requests.at(-1).messages[0].content.includes('The page you proposed'), false);
  card = ui.qa('.help-proposal', panel).at(-1);
  assert.match(ui.text(card), /Unter dieser Adresse gibt es schon eine Seite\./);
  ui.click(ui.q('[data-act=proposal-discard]', card));
  assert.match(ui.text(card.isConnected ? card : ui.qa('.help-proposal', panel).at(-1)), /Verworfen\./);
});

test('The help assistant takes the answer to its question about a page, and a yes creates the page', async (t) => {
  const { server, ui } = await open(t, '#/content/blog', '#help', {
    files: { 'site-store/blog.yaml': BLOG.replace('describe]', 'describe, help, create]') },
  });
  ui.click(ui.q('#help'));
  const panel = ui.q('.help-panel');
  const say = async (text, done) => {
    ui.set(ui.q('.help-ask textarea', panel), text);
    ui.click(ui.byText('.help-ask button', 'Fragen', panel));
    await ui.waitFor(done, text);
  };
  const answered = (n) => () => ui.qa('.help-turn.assistant', panel).length === n && !/arbeitet/.test(ui.text(panel));
  await say('Erstelle eine Seite für eine Gruppe', answered(1));
  assert.equal(ui.text(ui.qa('.help-turn.assistant', panel).at(-1)), 'Worüber soll die Seite sein?');

  // the answer to the question goes to the page as well, although it tells nothing to make
  await say('Über den Chor', () => ui.qa('.help-proposal', panel).length === 1);
  assert.match(server.ai.requests.at(-1).messages[0].content, /Your last message asked the editor about the page/);
  assert.match(ui.text(ui.q('.help-proposal', panel)), /^Neue Seite: Unser Chor/);

  // a yes creates it as the button does, without asking the model
  const requests = server.ai.requests.length;
  await say('Ja, bitte!', () => ui.window.location.hash === '#/edit/sites/blog/unser-chor.yaml');
  assert.equal(server.ai.requests.length, requests);
  assert.match(server.read('sites/blog/unser-chor.yaml'), /^type: page\ntitle: Unser Chor\n/);
  assert.match(ui.text(ui.q('.help-proposal', panel)), /Angelegt\. Im Editor öffnen/);
  assert.equal(ui.qa('.help-turn.assistant', panel).length, 2, 'the yes gets no answer of its own');
});

test('The help assistant works with the tools: it shows what it read, and makes a change once the editor allows it', async (t) => {
  const { server, ui } = await open(t, '#/edit/' + POST, '.schema-field[data-field=teaser]', {
    files: { 'site-store/blog.yaml': BLOG.replace('describe]', 'describe, tools]') },
  });
  ui.click(ui.q('#help'));
  const panel = ui.q('.help-panel');
  assert.match(ui.text(panel), /du erlaubst jede Änderung, bevor ich sie mache/);
  const ask = async (text, cards) => {
    ui.set(ui.q('.help-ask textarea', panel), text);
    ui.click(ui.byText('.help-ask button', 'Fragen', panel));
    await ui.waitFor(() => ui.qa('.help-wait', panel).length === cards, 'the change waits');
    return ui.qa('.help-wait', panel).at(-1);
  };
  const card = await ask('Change the teaser of this page.', 1);
  assert.match(ui.text(ui.q('.help-steps', panel)), /^Gelesen: \/sites\/blog\/posts\/hello-camus\.yaml/);
  assert.equal(
    ui.q('.help-steps a', panel).getAttribute('href'),
    '#/edit/' + POST,
    'the page it read opens in the editor',
  );
  assert.match(ui.text(card), /^Werte ändern in: \/sites\/blog\/posts\/hello-camus\.yaml/);
  assert.match(ui.text(card), /fields\.teaserA teaser by Merope\./);
  assert.match(ui.text(card), /In deinen Entwurf: Die Seite bleibt, wie sie ist/);
  assert.equal(await draftOf(server, POST), null, 'nothing is written before the editor allows it');

  // allowed: the change goes into the draft, the answer goes on, and the editor, which held no changes, shows it
  ui.click(ui.q('[data-act=wait-allow]', card));
  await ui.waitFor(async () => /A teaser by Merope\./.test((await draftOf(server, POST)) || ''), 'into the draft');
  await ui.waitFor(() => /The tool said/.test(ui.text(panel)), 'the answer goes on');
  // the panel draws the conversation anew with every line: the card is the first again
  const allowed = ui.qa('.help-wait', panel)[0];
  assert.match(ui.text(allowed), /Erlaubt\./);
  assert.equal(ui.q('button', allowed), null, 'decided: no buttons');
  const after = ui.qa('.help-turn.assistant', panel).at(-1);
  assert.match(ui.text(after.querySelector('.help-steps')), /In deinem Entwurf geändert: \/sites\/blog/);
  assert.equal(ui.q('.help-sources', after), null, 'the sources once');
  await ui.waitFor(
    () => ui.q('.schema-field[data-field=teaser] textarea').value === 'A teaser by Merope.',
    'the editor shows the change',
  );
  const decision = server.ai.requests.at(-1).messages;
  assert.equal(decision.at(-1).role, 'tool', 'the model goes on from the result of the change');

  // declined: nothing is written, and the next message tells the model what became of it
  const second = await ask('And the teaser once more, please.', 2);
  ui.click(ui.q('[data-act=wait-decline]', second));
  await ui.waitFor(() => /Nicht erlaubt\./.test(ui.text(ui.qa('.help-wait', panel)[1])), 'declined');
  await ui.waitFor(() => /did not allow/.test(ui.text(panel)), 'the model hears of it');
  assert.match((await draftOf(server, POST)) || '', /A teaser by Merope\./);
  ui.set(ui.q('.help-ask textarea', panel), 'Thanks.');
  ui.click(ui.byText('.help-ask button', 'Fragen', panel));
  await ui.waitFor(() => /I can help\./.test(ui.text(panel)), 'the answer');
  const told = server.ai.requests
    .at(-1)
    .messages.filter((m) => m.role === 'assistant')
    .map((m) => m.content)
    .join('\n');
  assert.match(told, /Erledigt: In deinem Entwurf geändert: \/sites\/blog\/posts\/hello-camus\.yaml/);
  assert.match(told, /Ich habe gefragt, ob ich darf: Werte ändern in: .*Du hast es nicht erlaubt\./);
});

test('The help assistant draws a picture as an SVG: the editor sees it before they allow the upload', async (t) => {
  const { server, ui } = await open(t, '#/edit/' + POST, '.schema-field[data-field=teaser]', {
    files: { 'site-store/blog.yaml': BLOG.replace('describe]', 'describe, tools]') },
  });
  ui.click(ui.q('#help'));
  const panel = ui.q('.help-panel');
  ui.set(ui.q('.help-ask textarea', panel), 'Draw a picture of a sun.');
  ui.click(ui.byText('.help-ask button', 'Fragen', panel));
  await ui.waitFor(() => ui.qa('.help-wait', panel).length === 1, 'the upload waits');
  const card = ui.q('.help-wait', panel);
  assert.match(ui.text(card), /^Die Datei \/media\/sun\.svg hochladen/);
  const picture = ui.q('img.help-upload', card);
  assert.equal(picture.getAttribute('alt'), 'A sun');
  assert.match(decodeURIComponent(picture.getAttribute('src')), /^data:image\/svg\+xml;charset=utf-8,<svg .*<circle/);
  assert.match(ui.text(card), /Alternativtext: A sun/);
  assert.equal(server.exists('sites/blog/media/sun.svg'), false, 'nothing is uploaded before the editor allows it');

  ui.click(ui.q('[data-act=wait-allow]', card));
  await ui.waitFor(() => server.exists('sites/blog/media/sun.svg'), 'uploaded');
  assert.match(server.read('sites/blog/media/sun.svg'), /^<svg xmlns="http:\/\/www\.w3\.org\/2000\/svg".*<\/svg>$/);
  await ui.waitFor(() => /The tool said/.test(ui.text(panel)), 'the answer goes on');
});

test('The help assistant changes an SVG of the site: the editor sees it before and after', async (t) => {
  const sun = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="12" cy="12" r="5"/></svg>';
  const { server, ui } = await open(t, '#/edit/' + POST, '.schema-field[data-field=teaser]', {
    files: { 'site-store/blog.yaml': BLOG.replace('describe]', 'describe, tools]'), 'sites/blog/media/sun.svg': sun },
  });
  ui.click(ui.q('#help'));
  const panel = ui.q('.help-panel');
  ui.set(ui.q('.help-ask textarea', panel), 'Make the sun orange.');
  ui.click(ui.byText('.help-ask button', 'Fragen', panel));
  await ui.waitFor(() => ui.qa('.help-wait', panel).length === 1, 'the upload waits, after the drawing was read');
  const figures = ui.qa('.help-wait .help-replace figure', panel);
  assert.deepEqual(
    figures.map((figure) => ui.text(figure.querySelector('figcaption'))),
    ['Vorher', 'Nachher'],
  );
  assert.equal(figures[0].querySelector('img').getAttribute('src'), '/_camus/preview/blog/media/sun.svg');
  assert.match(decodeURIComponent(figures[1].querySelector('img').getAttribute('src')), /<circle fill="orange"/);
  assert.equal(server.read('sites/blog/media/sun.svg'), sun, 'nothing changes before the editor allows it');

  ui.click(ui.q('[data-act=wait-allow]', panel));
  await ui.waitFor(() => /fill="orange"/.test(server.read('sites/blog/media/sun.svg')), 'changed');
  assert.equal(server.read('sites/blog/media/sun.svg'), sun.replace('<circle', '<circle fill="orange"'));
});

test('An answer from in front of Camus, as a web application firewall gives one, is named as such', async (t) => {
  const { server, ui } = await open(t, '#/edit/' + POST, '.schema-field[data-field=teaser]', {
    files: { 'site-store/blog.yaml': BLOG.replace('describe]', 'describe, tools]') },
  });
  ui.click(ui.q('#help'));
  const panel = ui.q('.help-panel');
  ui.set(ui.q('.help-ask textarea', panel), 'Draw a picture of a sun.');
  ui.click(ui.byText('.help-ask button', 'Fragen', panel));
  await ui.waitFor(() => ui.qa('.help-wait', panel).length === 1, 'the upload waits');

  // a firewall that takes the SVG in the decision for an attack refuses it with a page of its own
  const through = ui.window.fetch;
  ui.window.fetch = async (url, init) =>
    String(url).includes('/_camus/api/ai/help')
      ? new Response('<html><body><h1>403 Forbidden</h1></body></html>', {
          status: 403,
          headers: { 'Content-Type': 'text/html' },
        })
      : through(url, init);
  ui.click(ui.q('[data-act=wait-allow]', ui.q('.help-wait', panel)));
  await ui.waitFor(() => /Dienst vor Camus/.test(ui.text(panel)), 'the refusal');
  assert.match(
    ui.text(panel),
    /Ein Dienst vor Camus, etwa ein Proxy oder eine Web-Firewall, hat die Anfrage abgewiesen \(403\): Camus hat sie nicht bekommen\./,
  );
  assert.doesNotMatch(ui.text(panel), /Fehler 403/);
  assert.equal(server.exists('sites/blog/media/sun.svg'), false);

  // a proxy that finds Camus gone answers with a page as well
  ui.window.fetch = async (url, init) =>
    String(url).includes('/_camus/api/ai/help')
      ? new Response('<html><body>502 Bad Gateway</body></html>', {
          status: 502,
          headers: { 'Content-Type': 'text/html' },
        })
      : through(url, init);
  ui.set(ui.q('.help-ask textarea', panel), 'Thanks.');
  ui.click(ui.byText('.help-ask button', 'Fragen', panel));
  await ui.waitFor(() => /mit dem Fehler 502 geantwortet/.test(ui.text(panel)), 'the error of the proxy');

  // Camus's own refusal keeps its words
  ui.window.fetch = async (url, init) =>
    String(url).includes('/_camus/api/ai/help')
      ? new Response(JSON.stringify({ error: 'The help assistant is switched off.' }), {
          status: 403,
          headers: { 'Content-Type': 'application/json' },
        })
      : through(url, init);
  ui.set(ui.q('.help-ask textarea', panel), 'And now?');
  ui.click(ui.byText('.help-ask button', 'Fragen', panel));
  await ui.waitFor(() => /The help assistant is switched off\./.test(ui.text(panel)), 'the error of Camus');
  ui.window.fetch = through;
});

test('Administrators ask the help assistant about running Camus, from all of its documents', async (t) => {
  const { server, ui } = await open(t, '#/changes', '#help');
  ui.click(ui.q('#help'));
  const panel = ui.q('.help-panel');
  const scope = (id) => ui.q('.help-scope [data-scope=' + id + ']', panel);
  assert.equal(scope('editing').getAttribute('aria-pressed'), 'true', 'editing to begin with');
  ui.click(scope('operations'));
  assert.equal(scope('operations').getAttribute('aria-pressed'), 'true');
  assert.match(ui.text(panel), /Einrichtung, Betrieb und Erweiterung von Camus/);
  ui.click(ui.byText('.help-examples .chip', 'Wie richte ich die Anmeldung über Google ein?', panel));
  await ui.waitFor(() => /Quellen:/.test(ui.text(ui.q('.help-turn.assistant', panel))), 'the answer');
  assert.match(ui.text(ui.q('.help-sources', panel)), /SETUP › Anmeldung und Benutzer/);
  const code = ui.q('.help-turn.assistant .help-code pre code', panel);
  assert.equal(code.textContent, 'approval:\n  required: true', 'a code block keeps its lines and their indentation');
  assert.doesNotMatch(ui.text(ui.q('.help-turn.assistant', panel)), /```/);
  const asked = server.ai.requests.at(-1).messages[0].content;
  assert.match(asked, /for its administrators/);
  assert.match(asked, /client_secret_env/);

  ui.click(scope('editing'));
  assert.equal(ui.qa('.help-turn', panel).length, 0, 'another scope, another conversation');
});
