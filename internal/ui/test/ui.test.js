'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, sleep, eventsOfToday, zipOf, everySite } = require('./harness');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');

// The media of the demo blog as the editor lists them ("/media/<name>", subfolders included), read from the content
// directory so that the tests do not need updating whenever a picture is added. Folders are not media, and an empty one
// does not count; hidden ones (".x", "_meta" with the metadata of the files) are never listed.
const CONTENT = path.join(__dirname, '..', '..', '..', 'content');
function blogMediaPaths() {
  const walk = (dir, rel) =>
    fs
      .readdirSync(dir, { withFileTypes: true })
      .filter((e) => !e.name.startsWith('.') && !e.name.startsWith('_'))
      .flatMap((e) => (e.isDirectory() ? walk(path.join(dir, e.name), rel + '/' + e.name) : [rel + '/' + e.name]));
  return walk(path.join(CONTENT, 'sites', 'blog', 'media'), '/media').sort();
}

// One session = a server of its own with fresh demo content, the UI at the changes unless hash names another address
// ('' the start of the UI).
async function session(t, opts, hash = '#/changes') {
  const server = await startServer(opts);
  const ui = await openUI(server, hash, opts);
  ui.closeAfter(t, { junk: true, server });
  return { server, ui };
}

test('Start: navigation, user, sites; without a release everything is new', async (t) => {
  const { ui } = await session(t, { sites: everySite }, '');
  assert.equal(ui.text(ui.q('#user .user')), 'tester');
  const nav = ui.qa('#nav a').map((a) => ui.text(a).replace(/\d+$/, ''));
  assert.deepEqual(nav, [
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
  assert.deepEqual(
    ui.qa('#site-select option').map((o) => o.value),
    ['demo', 'blog', 'fachtag', 'handbook', 'hoerweite', 'kulturkreis', 'lindenhain', 'rundschau'],
  );
  assert.equal(ui.window.location.hash, '#/dashboard', 'the UI starts at the dashboard');
  await ui.go('#/changes');
  await ui.waitFor(() => ui.q('[data-view=changes] .card'), 'the groups of changes');
  const scopes = ui.qa('[data-view=changes] .card').map((c) => c.dataset.scope);
  assert.deepEqual(scopes, [
    'extension:aurora',
    'extension:civic',
    'extension:club',
    'extension:conference',
    'extension:culture',
    'extension:demo',
    'extension:docs',
    'extension:newspaper',
    'extension:podcast',
    'library',
    'site:blog',
    'site:demo',
    'site:fachtag',
    'site:handbook',
    'site:hoerweite',
    'site:kulturkreis',
    'site:lindenhain',
    'site:rundschau',
    'theme:paper',
  ]);
  assert.match(ui.text(ui.q('.live-info')), /noch nichts live/);
  assert.deepEqual(ui.state.errors, []);
});

test('Publishing: dry run, confirmation with a note, a release is made', async (t) => {
  const { server, ui } = await session(t);
  await ui.waitFor(() => ui.byText('button', 'Alles veröffentlichen'), 'Button');
  ui.click(ui.byText('button', 'Alles veröffentlichen'));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog button', 'Veröffentlichen'), 'the confirmation dialog');
  assert.match(ui.text(ui.dialog()), /Die Prüfung war erfolgreich/);
  // what it suggests as the note: the first few by their names, the files counted
  assert.match(
    ui.q('.dialog input[type=text]').value,
    /^Neu: Erweiterung aurora, Erweiterung civic, Erweiterung club und \d+ weitere, \d+ Dateien$/,
  );
  ui.set(ui.q('.dialog input[type=text]'), 'Erste Version');
  ui.click(ui.qa('.dialog footer button').find((b) => ui.text(b) === 'Veröffentlichen'));
  await ui.waitFor(async () => (await server.api('GET', '/releases')).json.length === 1, 'Release');
  const rel = (await server.api('GET', '/releases')).json[0];
  assert.equal(rel.message, 'Erste Version');
  assert.equal(rel.author, 'tester');
  await ui.waitFor(() => ui.q('[data-view=changes] .empty'), 'the view without changes');
  assert.match(ui.text(ui.q('[data-view=changes] .empty')), /Keine Änderungen/);
  assert.match(ui.text(ui.q('.live-info')), /Live: .*Erste Version/);
  assert.deepEqual(ui.state.errors, []);
});

test('Publishing again: without changes the view offers it, with the note on an update', async (t) => {
  const { server, ui } = await session(t);
  await ui.waitFor(() => ui.byText('button', 'Alles veröffentlichen'), 'Button');
  assert.ok(!ui.q('[data-info=republish]'), 'with changes there is no such thing');
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  ui.click(ui.byText('button', 'Neu laden'));
  const hint = await ui.waitFor(() => ui.q('[data-view=changes] .empty [data-info=republish]'), 'Hinweis');
  assert.match(ui.text(hint), /Nach einem Update von Camus ist es manchmal sinnvoll/);
  ui.click(ui.byText('[data-info=republish] button', 'Neu veröffentlichen …'));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog [data-info=unchanged]'), 'the confirmation dialog');
  assert.match(ui.text(ui.dialog()), /Am Inhalt ändert sich nichts/);
  ui.set(ui.q('.dialog input[type=text]'), 'Nach dem Update');
  ui.click(ui.qa('.dialog footer button').find((b) => ui.text(b) === 'Veröffentlichen'));
  await ui.waitFor(async () => (await server.api('GET', '/releases')).json.length === 2, 'zweites Release');
  const [newest, first] = (await server.api('GET', '/releases')).json;
  assert.equal(newest.message, 'Nach dem Update');
  assert.equal(newest.files, first.files, 'derselbe Inhalt');
  await ui.waitFor(() => /Live: .*Nach dem Update/.test(ui.text(ui.q('.live-info'))), 'live');
});

test('Publishing: while the submission runs, the dialog stands still; a second click does not publish', async (t) => {
  const { server, ui } = await session(t);
  await ui.waitFor(() => ui.byText('button', 'Alles veröffentlichen'), 'Button');
  ui.click(ui.byText('button', 'Alles veröffentlichen'));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog button', 'Veröffentlichen'), 'the confirmation dialog');
  ui.set(ui.q('.dialog input[type=text]'), 'Zur Freigabe');
  const buttons = ui.qa('.dialog footer button');
  const submit = buttons.find((b) => ui.text(b) === 'Stattdessen zur Freigabe einreichen');
  ui.click(submit);
  assert.deepEqual(
    buttons.map((b) => b.disabled || b.getAttribute('aria-disabled') === 'true'),
    buttons.map(() => true),
    'all buttons wait',
  );
  // the dialog stands still: what it would send is sent already
  assert.equal(ui.dialog().getAttribute('aria-busy'), 'true');
  assert.ok(ui.q('.dialog .dialog-body').hasAttribute('inert'), 'nothing in it can be changed');
  assert.ok(submit.classList.contains('busy') && submit.querySelector('.btn-spinner'), 'the button turns');
  ui.click(submit);
  ui.click(buttons.find((b) => ui.text(b) === 'Veröffentlichen'));
  await ui.waitFor(() => ui.toasts().some((text) => /Zur Freigabe eingereicht/.test(text)), 'Meldung');
  await ui.waitFor(() => !ui.dialog(), 'Dialog zu');
  const approvals = (await server.api('GET', '/approvals')).json;
  assert.equal(approvals.open.length, 1, 'a request');
  assert.equal(approvals.open[0].message, 'Zur Freigabe');
  assert.equal((await server.api('GET', '/releases')).json.length, 1, 'only the release of the request');
  assert.equal((await server.api('GET', '/activations')).json.length, 0, 'nichts ging live');
});

test('A dialog stands still while its action runs and is usable again where the action leaves it open', async (t) => {
  const { ui } = await session(t);
  const { h, ui: dialogs } = ui.window.Camus;
  const name = h('input', { type: 'text', 'aria-label': 'Name' });
  let calls = 0;
  let finish;
  const dlg = dialogs.modal({
    title: 'Rename',
    content: [name],
    actions: [
      { label: 'Cancel', onClick: (close) => close(false) },
      {
        label: 'Rename',
        kind: 'primary',
        onClick: () => {
          calls++;
          return new ui.window.Promise((resolve) => {
            finish = resolve;
          }).then(() => dlg.focus(name)); // refused, say, with the name to be changed
        },
      },
    ],
  });
  const [cancel, rename] = ui.qa('.dialog footer button');
  ui.click(rename);
  assert.equal(dlg.el.getAttribute('aria-busy'), 'true');
  assert.ok(dlg.body.hasAttribute('inert'), 'its content is inert');
  assert.ok(cancel.disabled, 'the other actions wait');
  assert.ok(!rename.disabled, 'the busy button keeps the focus');
  assert.equal(rename.getAttribute('aria-disabled'), 'true');
  assert.equal(ui.doc.activeElement, rename);
  assert.equal(rename.querySelector('.btn-spinner').getAttribute('aria-hidden'), 'true', 'it turns');
  assert.equal(ui.text(rename), 'Rename', 'and is named by its text still');
  assert.ok(!ui.q('.dialog header button').disabled, 'closing stays possible');
  ui.click(rename);
  assert.equal(calls, 1, 'a second click starts nothing');

  finish();
  await ui.waitFor(() => !dlg.el.hasAttribute('aria-busy'), 'the action done');
  assert.ok(!dlg.body.hasAttribute('inert'), 'the content usable again');
  assert.ok(!cancel.disabled);
  assert.equal(rename.getAttribute('aria-disabled'), null);
  assert.equal(rename.querySelector('.btn-spinner'), null);
  assert.equal(ui.doc.activeElement, name, 'the focus where the action put it meanwhile');
  ui.click(cancel);
  assert.equal(await dlg.closed, false);
});

test('Publishing in the background: while the image variants are made, a note says how far it is', async (t) => {
  const { server, ui } = await session(t, { prepare: true });
  await ui.waitFor(() => ui.byText('button', 'Alles veröffentlichen'), 'Button');
  ui.click(ui.byText('button', 'Alles veröffentlichen'));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog button', 'Veröffentlichen'), 'the confirmation dialog');
  ui.set(ui.q('.dialog input[type=text]'), 'Mit Bildern');
  ui.click(ui.qa('.dialog footer button').find((b) => ui.text(b) === 'Veröffentlichen'));
  await ui.waitFor(
    () => ui.toasts().some((text) => /Das Release wird vorbereitet: Es geht live, sobald/.test(text)),
    'Meldung',
  );
  const banner = await ui.waitFor(() => {
    const el = ui.q('[data-view=changes] [data-info=preparing]');
    return el && !el.hidden && /„Mit Bildern“ wird vorbereitet/.test(ui.text(el)) ? el : null;
  }, 'Hinweis');
  assert.ok(banner);
  const preparations = (await server.api('GET', '/preparations')).json;
  assert.equal(preparations.length, 1);
  assert.equal(preparations[0].state, 'preparing');
  assert.equal(preparations[0].message, 'Mit Bildern');
  assert.equal((await server.api('GET', '/activations')).json.length, 0, 'nothing is live yet');

  // What it takes live stays in the list until it is live, marked; nothing offers to publish it a second time.
  const cards = await ui.waitFor(() => {
    const all = ui.qa('[data-view=changes] section.card[data-scope]');
    return all.length && all.every((card) => card.querySelector('.card-head [data-info=going-live]')) ? all : null;
  }, 'Markierung');
  for (const card of cards) {
    assert.equal(ui.text(card.querySelector('.card-head [data-info=going-live]')), 'wird veröffentlicht');
    assert.equal(card.querySelectorAll('footer button').length, 0, 'no button to publish');
    assert.match(ui.text(card.querySelector('footer [data-info=published]')), /Veröffentlicht: Es geht live, sobald/);
    assert.ok(card.querySelector('.group-pick input').disabled, 'not for publishing together');
    const rows = [...card.querySelectorAll('li.change')];
    assert.ok(rows.length, 'the changes');
    for (const row of rows) {
      assert.equal(ui.text(row.querySelector('[data-info=going-live]')), 'wird veröffentlicht', ui.text(row));
      assert.equal(row.querySelectorAll('[data-act=revert]').length, 0, 'nothing to reset');
    }
  }
  const everything = ui.byText('button', 'Alles veröffentlichen');
  assert.ok(everything.disabled);
  assert.equal(everything.title, 'Alles wird schon veröffentlicht.');
  const again = await server.api('POST', '/publish', {});
  assert.equal(again.status, 409, 'publishing the same a second time is refused');
  assert.match(again.json.error, /being prepared/);
});

test('Publishing in the background: a release that is ready before the first look at it is live in the view too', async (t) => {
  // the answer to the first look comes once nothing is being prepared any more: the UI never sees the release run
  const setup = (window) => {
    const { fetch } = window;
    window.fetch = async (url, init) => {
      for (;;) {
        const answer = await fetch(url, init);
        if (!String(url).endsWith('/_camus/api/preparations')) return answer;
        const list = await answer.clone().json();
        if (!list.some((p) => p.state === 'waiting' || p.state === 'preparing')) return answer;
        await sleep(20);
      }
    };
  };
  const files = {
    'site-store/small.yaml': 'title: Small\nhosts: [small.localtest.me]\n',
    'sites/small/index.yaml': 'type: page\ntitle: Start\nfields:\n  body: Hello\n',
  };
  const { server, ui } = await session(t, { prepare: true, sites: [], files, setup });
  await ui.waitFor(() => ui.byText('button', 'Alles veröffentlichen'), 'Button');
  ui.click(ui.byText('button', 'Alles veröffentlichen'));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog button', 'Veröffentlichen'), 'the confirmation dialog');
  ui.click(ui.qa('.dialog footer button').find((b) => ui.text(b) === 'Veröffentlichen'));
  await ui.waitFor(() => ui.toasts().some((text) => /Das Release wird vorbereitet/.test(text)), 'being prepared');
  await ui.waitFor(() => ui.toasts().some((text) => /Veröffentlicht: Das Release ist live/.test(text)), 'live');
  await ui.waitFor(() => /Keine Änderungen/.test(ui.text(ui.q('[data-view=changes] .empty'))), 'no changes left');
  assert.equal((await server.api('GET', '/activations')).json.length, 1);
});

test('Changes: what the view shows as being published is looked at until it is live, also when it is already', async (t) => {
  // the first answer is from the moment before the release went live, the look after it from the moment after (it waits
  // until the test saw what the view shows)
  let release = '';
  let answers = 0;
  let look;
  const mayLook = new Promise((resolve) => {
    look = resolve;
  });
  const setup = (window) => {
    const { fetch } = window;
    window.fetch = async (url, init) => {
      if (String(url).endsWith('/_camus/api/preparations')) await mayLook;
      const answer = await fetch(url, init);
      if (!/\/_camus\/api\/changes\?.*limit=5000/.test(String(url)) || answers++) return answer;
      const data = await answer.json();
      for (const change of [...data.changes, ...data.groups.flatMap((group) => group.changes || [])])
        change.preparing = release;
      return new Response(JSON.stringify(data), { headers: { 'Content-Type': 'application/json' } });
    };
  };
  const server = await startServer({ sites: ['blog'] });
  release = (await server.api('POST', '/publish', {})).json.id;
  const page = 'sites/blog/posts/hello-camus.yaml';
  server.write(page, server.read(page).replace('Hello Camus', 'Hello again'));
  const ui = await openUI(server, '#/changes', { setup });
  ui.closeAfter(t, { junk: true, server });
  await ui.waitFor(() => ui.q('li.change [data-info=going-live]'), 'being published');
  look();
  await ui.waitFor(() => ui.q('li.change') && !ui.q('[data-info=going-live]'), 'the list as it is now');
  assert.equal(answers, 2, 'and it is not asked for again and again');
  assert.deepEqual(
    ui.toasts().filter((text) => /live/.test(text)),
    [],
    'nobody here asked for that release: no toast',
  );
});

// ---- Content ---------------------------------------------------------------------------------

test('Content: folders with titles and states; a new page leads into the editor', async (t) => {
  const { server, ui } = await session(t);
  await server.api('POST', '/publish', {}); // after that everything is "unchanged"
  server.write(
    'sites/blog/posts/hello-camus.yaml',
    server.read('sites/blog/posts/hello-camus.yaml').replace('Hello Camus', 'Hello Camus (neu)'),
  );
  await ui.go('#/content/blog/posts');
  await ui.waitFor(() => ui.q('tr[data-name="hello-camus.yaml"]'), 'Zeile');
  ui.click(ui.q('[data-sort=file]'));
  const names = ui.qa('tbody tr').map((r) => r.dataset.name);
  const files = fs.readdirSync(path.join(CONTENT, 'sites', 'blog', 'posts')).filter((name) => name !== 'index.yaml');
  assert.deepEqual(
    names,
    ['index.yaml', ...files.sort()],
    'every post of the blog, sorted by the file, the page of the folder first',
  );
  const row = ui.q('tr[data-name="hello-camus.yaml"]');
  assert.match(ui.text(row), /Hello Camus \(neu\)/, 'a title instead of just a file name');
  assert.equal(ui.text(row.querySelector('.badge')), '~', 'changed');
  assert.equal(ui.qa('.badge', ui.q('tr[data-name="index.yaml"]')).length, 0, 'unchanged: no state');

  ui.click(ui.byText('button', 'Neue Seite'));
  await ui.waitFor(() => ui.dialog(), 'Dialog');
  ui.set(ui.q('.dialog input[aria-label=Titel]'), 'Ein neuer Beitrag über Äpfel');
  assert.match(ui.text(ui.dialog()), /Datei: \/posts\/ein-neuer-beitrag-ueber-aepfel\.yaml/);
  ui.set(ui.q('.dialog select[aria-label=Typ]'), 'article');
  ui.click(ui.byText('.dialog button', 'Anlegen'));
  await ui.waitFor(
    () => ui.window.location.hash === '#/edit/sites/blog/posts/ein-neuer-beitrag-ueber-aepfel.yaml',
    'Editor',
  );
  const yaml = server.read('sites/blog/posts/ein-neuer-beitrag-ueber-aepfel.yaml');
  assert.match(yaml, /^type: article\ntitle: Ein neuer Beitrag über Äpfel\nmeta:\n  date: "\d{4}-\d\d-\d\dT\d\d:\d\d"/);
  await ui.waitFor(() => ui.q('[data-view=edit] .editor-main'), 'Editor geladen');
  assert.equal(ui.q('input[aria-label=Titel]').value, 'Ein neuer Beitrag über Äpfel');
  // Creating twice fails without overwriting anything.
  const before = server.read('sites/blog/posts/ein-neuer-beitrag-ueber-aepfel.yaml');
  await ui.go('#/content/blog/posts');
  await ui.waitFor(() => ui.byText('button', 'Neue Seite'), 'Liste');
  ui.click(ui.byText('button', 'Neue Seite'));
  await ui.waitFor(() => ui.dialog(), 'Dialog');
  ui.set(ui.q('.dialog input[aria-label=Titel]'), 'Ein neuer Beitrag über Äpfel');
  ui.click(ui.byText('.dialog button', 'Anlegen'));
  await ui.waitFor(() => ui.toasts().some((x) => /gibt es schon/.test(x)), 'Fehlermeldung');
  assert.equal(server.read('sites/blog/posts/ein-neuer-beitrag-ueber-aepfel.yaml'), before);
  assert.deepEqual(ui.state.errors, []);
});

// ---- Editor ----------------------------------------------------------------------------------

async function openEditor(ui, path) {
  // Coming from another editor, its view stands until the new one is made (on a slow computer long enough for a test
  // to read it): unless the editor is already open, a view of its own is waited for.
  const before = ui.window.location.hash === '#/edit' + path ? null : ui.q('#main .view');
  await ui.go('#/edit' + path);
  await ui.waitFor(() => {
    const view = ui.q('#main .view');
    return view && view !== before && view.dataset.view === 'edit' && view.querySelector('.editor-main');
  }, 'Editor');
}
// The state in the head of the editor: "Gespeichert", "Entwurf, noch nicht gespeichert" …
const status = (ui) => ui.text(ui.q('[data-view=edit] .page-head .chip'));
// Leaving an editor with a draft asks what becomes of it; choice is the button ("Entwurf behalten", "Entwurf
// verwerfen", "Bleiben").
async function answerLeave(ui, choice) {
  await ui.waitFor(() => ui.dialog() && /Entwurf behalten\?/.test(ui.text(ui.dialog())), 'the question when leaving');
  ui.click(ui.byText('.dialog footer button', choice));
  await ui.waitFor(() => !ui.dialog(), 'the question closed');
  await sleep(30); // the answer goes on to the navigation
}
// Goes to another view from an editor with a draft, answering the question.
async function leaveTo(ui, hash, choice) {
  const before = ui.q('#main .view');
  await ui.go(hash);
  await answerLeave(ui, choice);
  await ui.waitFor(() => ui.q('#main .view') !== before, 'the new view');
}
// What the preview shows once it has loaded (the next state loads behind it).
const previewText = (ui) => {
  const f = ui.q('iframe.preview-frame:not(.loading)');
  return (f && f.contentDocument && f.contentDocument.body && f.contentDocument.body.textContent) || '';
};

test('Editor (form): change, save; the order and unknown fields stay', async (t) => {
  const { server, ui } = await session(t);
  const file = 'sites/blog/posts/hello-camus.yaml';
  // The general editor is what a type without a schema gets (article and page have one now), so the page is given such
  // a type.
  server.write(file, server.read(file).replace('type: article', 'type: notiz'));
  const original = server.read(file);
  await openEditor(ui, '/sites/blog/posts/hello-camus.yaml');
  assert.equal(ui.q('input[aria-label=Titel]').value, 'Hello Camus');
  assert.equal(ui.q('select[aria-label=Typ]').value, 'notiz', 'a type the theme does not know stays selectable');
  assert.equal(
    ui.q('iframe.preview-frame').getAttribute('src'),
    '/_camus/preview/blog/posts/hello-camus?camus-view=plain&camus-draft=on&camus-marks=on',
    'the UI preview is a preview only, with the drafts',
  );
  assert.equal(status(ui), 'Gespeichert');

  ui.set(ui.q('input[aria-label=Titel]'), 'Hallo Welt');
  assert.equal(status(ui), 'Entwurf, noch nicht gespeichert');
  // new field in the "Inhalte" section (fields)
  const fieldsSection = ui.qa('details.section').find((d) => /Inhalte/.test(ui.text(d.querySelector('summary'))));
  ui.set(fieldsSection.querySelector('input[aria-label="Name des neuen Feldes"]'), 'autorin');
  ui.click(ui.byText('button', '+ Feld', fieldsSection));
  await ui.waitFor(() => fieldsSection.querySelector('input[aria-label=autorin]'), 'neues Feld');
  ui.set(fieldsSection.querySelector('input[aria-label=autorin]'), 'Ada');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /title: Hallo Welt/.test(server.read(file)), 'saved');
  const saved = server.read(file);
  assert.match(saved, /^type: notiz\ntitle: Hallo Welt\nmeta:/, 'the order of the keys stays');
  assert.match(saved, /autorin: Ada/);
  for (const keep of [
    'ref:/posts/releases-like-in-git',
    'ref:/posts/themes-without-fear',
    'image: ref:/media/cover-hello.svg',
    'date: "2026-10-09"',
    'tags: [Getting started, Architecture]', // only what changed is written: the list keeps its brackets
    'Editorial team',
  ]) {
    assert.ok(saved.includes(keep), 'bleibt erhalten: ' + keep);
  }
  assert.doesNotMatch(saved, /__attached|undefined|\[object/);
  await ui.waitFor(() => status(ui) === 'Gespeichert', 'Status');
  assert.ok(ui.toasts().some((x) => /Gespeichert/.test(x)));
  // Version sequence: changing and saving once more works without a conflict.
  ui.set(ui.q('input[aria-label=Titel]'), 'Hallo nochmal');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /title: Hallo nochmal/.test(server.read(file)), 'zweites Speichern');
  assert.notEqual(saved, original);
  assert.deepEqual(ui.state.errors, []);
});

test('Editor (form): every change goes into the draft without saving, the preview shows it; Discard leads back to the page', async (t) => {
  const { server, ui } = await session(t);
  const file = 'sites/blog/posts/hello-camus.yaml';
  const original = server.read(file);
  const draft = async () => (await server.api('GET', '/models/' + file + '?draft=1')).json;
  await openEditor(ui, '/' + file);
  assert.equal(ui.byText('button', 'Verwerfen').hidden, true, 'without a draft nothing to discard');
  assert.ok(ui.byText('button', 'Speichern').disabled, 'nichts zu speichern');
  assert.match(ui.text(ui.q('.preview-bar')), /Vorschau des gespeicherten Stands/);
  await ui.waitFor(() => /Hello Camus/.test(previewText(ui)), 'the preview');

  ui.set(ui.q('input[aria-label=Titel]'), 'Hallo Entwurf');
  await ui.waitFor(async () => /\ntitle: Hallo Entwurf\n/.test((await draft()).yaml || ''), 'the change in the draft');
  assert.equal(server.read(file), original, 'the page itself stays as it is');
  await ui.waitFor(() => /Hallo Entwurf/.test(previewText(ui)), 'the preview shows the draft');
  assert.equal(ui.qa('iframe.preview-frame').length, 1, 'the old preview is replaced');
  assert.match(ui.text(ui.q('.preview-bar')), /Vorschau deines Entwurfs/);
  assert.equal(ui.byText('button', 'Verwerfen').hidden, false);

  // opened again, the editor shows the draft
  await leaveTo(ui, '#/content/blog', 'Entwurf behalten');
  await openEditor(ui, '/' + file);
  assert.equal(ui.q('input[aria-label=Titel]').value, 'Hallo Entwurf');
  assert.equal(status(ui), 'Entwurf, noch nicht gespeichert');
  // "Discard" asks, then throws the draft away: the form shows the saved page again
  ui.click(ui.byText('button', 'Verwerfen'));
  await ui.waitFor(() => ui.dialog() && /Entwurf verwerfen\?/.test(ui.text(ui.dialog())), 'the question');
  ui.click(ui.byText('.dialog button', 'Verwerfen'));
  await ui.waitFor(
    () =>
      ui.q('input[aria-label=Titel]') &&
      ui.q('input[aria-label=Titel]').value === 'Hello Camus' &&
      status(ui) === 'Gespeichert',
    'the saved page',
  );
  assert.equal((await draft()).draft, undefined, 'no draft any more');
  assert.equal(server.read(file), original);

  // a change undone ends the draft: there is nothing left to save
  ui.set(ui.q('input[aria-label=Titel]'), 'Kurz anders');
  await ui.waitFor(async () => (await draft()).draft === true, 'a draft');
  ui.set(ui.q('input[aria-label=Titel]'), 'Hello Camus');
  await ui.waitFor(
    async () => (await draft()).draft === undefined && status(ui) === 'Gespeichert',
    'no draft any more',
  );
});

test('Editor: the type is a choice; a change asks first and draws the fields of the new type', async (t) => {
  const { server, ui } = await session(t);
  const file = 'sites/blog/posts/hello-camus.yaml';
  await openEditor(ui, '/sites/blog/posts/hello-camus.yaml');
  const type = () => ui.q('select[aria-label=Typ]');
  assert.equal(type().value, 'article');
  assert.ok(
    ui.qa('option', type()).some((o) => o.value === 'page'),
    'the types of the theme are there to choose',
  );
  // Cancelled: nothing changes.
  ui.set(type(), 'page');
  await ui.waitFor(() => ui.dialog() && /Typ ändern/.test(ui.text(ui.dialog())), 'the question');
  ui.click(ui.byText('.dialog button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'Dialog zu');
  assert.equal(type().value, 'article');
  assert.match(ui.text(ui.q('.page-head')), /Gespeichert/);
  // Confirmed: the form shows the fields of the new type, the old values stay.
  ui.set(type(), 'page');
  await ui.waitFor(() => ui.dialog(), 'the question');
  ui.click(ui.byText('.dialog button', 'Typ ändern'));
  await ui.waitFor(() => type().value === 'page', 'the new type');
  assert.equal(status(ui), 'Entwurf, noch nicht gespeichert');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /^type: page\n/.test(server.read(file)), 'saved');
  assert.match(server.read(file), /teaser: A CMS in which every page is a file/);
  assert.deepEqual(ui.state.errors, []);
});

test('Editor: Ctrl+S saves, a list and a group can be edited', async (t) => {
  const { server, ui } = await session(t);
  await openEditor(ui, '/sites/blog/index.yaml');
  const cta = ui.qa('details.section').find((d) => /Inhalte/.test(ui.text(d.querySelector('summary'))));
  // the group cta: change the label
  const label = ui.qa('input', cta).find((i) => i.value === 'Read the posts');
  assert.ok(label, 'verschachteltes Feld sichtbar');
  ui.set(label, 'Mehr lesen');
  ui.key(ui.window, 's', { ctrlKey: true });
  await ui.waitFor(() => /label: Mehr lesen/.test(server.read('sites/blog/index.yaml')), 'Strg+S');
  assert.match(server.read('sites/blog/index.yaml'), /url: ref:\/posts/);
  // List: remove and add a tag (in the general editor, which a type without a schema gets; an article has the typed
  // tags input instead)
  server.write(
    'sites/blog/posts/hello-camus.yaml',
    server.read('sites/blog/posts/hello-camus.yaml').replace('type: article', 'type: notiz'),
  );
  await openEditor(ui, '/sites/blog/posts/hello-camus.yaml');
  const meta = ui.qa('details.section').find((d) => /Metadaten/.test(ui.text(d.querySelector('summary'))));
  const tags = ui.qa('.list', meta)[0];
  assert.equal(ui.qa('.list-item', tags).length, 2);
  ui.click(ui.qa('button[aria-label^="Eintrag 1 entfernen"]', tags)[0]);
  ui.click(ui.byText('button', '+ Eintrag', tags));
  const items = ui.qa('.list-item input[type=text]', tags);
  ui.set(items[items.length - 1], 'Neu');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /Neu/.test(server.read('sites/blog/posts/hello-camus.yaml')), 'list saved');
  const y = server.read('sites/blog/posts/hello-camus.yaml');
  assert.doesNotMatch(y, /Getting started/);
  assert.match(y, /tags: \[Architecture, Neu\]/, 'in brackets as before');
});

test('Editor: a conflict is noticed; "Keep my version" overwrites on purpose', async (t) => {
  const { server, ui } = await session(t);
  const file = 'sites/demo/news/hello-camus.yaml';
  await openEditor(ui, '/sites/demo/news/hello-camus.yaml');
  server.write(file, server.read(file).replace('Hello Camus', 'Von jemand anderem'));
  ui.set(ui.q('input[aria-label=Titel]'), 'Meine Fassung');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => ui.dialog() && /Jemand war schneller/.test(ui.text(ui.dialog())), 'Konfliktdialog');
  assert.match(server.read(file), /Von jemand anderem/, 'nothing overwritten yet');
  ui.click(ui.byText('.dialog button', 'Meine Fassung behalten'));
  await ui.waitFor(() => /title: Meine Fassung/.test(server.read(file)), 'overwritten (into the draft, and saved on)');
  assert.doesNotMatch(server.read(file), /Von jemand anderem/);
});

test('Editor: a conflict, then "Reload" discards one\'s own changes', async (t) => {
  const { server, ui } = await session(t);
  const file = 'sites/demo/news/hello-camus.yaml';
  await openEditor(ui, '/sites/demo/news/hello-camus.yaml');
  server.write(file, server.read(file).replace('Hello Camus', 'Fremde Änderung'));
  ui.set(ui.q('input[aria-label=Titel]'), 'Meine Fassung');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => ui.dialog() && /schneller/.test(ui.text(ui.dialog())), 'Konfliktdialog');
  ui.click(ui.byText('.dialog button', 'Neu laden'));
  await ui.waitFor(
    () => ui.q('input[aria-label=Titel]') && ui.q('input[aria-label=Titel]').value === 'Fremde Änderung',
    'neu geladen',
  );
  assert.match(server.read(file), /Fremde Änderung/);
});

test('Editor: comments stay in the form as in the YAML mode, invalid YAML is not saved', async (t) => {
  const { server, ui } = await session(t, {
    files: {
      'sites/blog/kommentiert.yaml':
        '# Wichtiger Kommentar\ntype: page\ntitle: Kommentiert\nfields:\n  body: Text # Randnotiz\n',
    },
  });
  const file = 'sites/blog/kommentiert.yaml';
  await openEditor(ui, '/sites/blog/kommentiert.yaml');
  assert.equal(ui.q('.banner.warn'), null, 'the form keeps the comments: no warning');
  // the form writes only what changed: the title, nothing else
  ui.set(ui.q('input[aria-label=Titel]'), 'Im Formular');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /title: Im Formular/.test(server.read(file)), 'saved from the form');
  await ui.waitFor(() => status(ui) === 'Gespeichert', 'Status "Gespeichert"');
  assert.equal(
    server.read(file),
    '# Wichtiger Kommentar\ntype: page\ntitle: Im Formular\nfields:\n  body: Text # Randnotiz\n',
    'only the title is different',
  );
  ui.click(ui.byText('.tab', 'YAML'));
  await ui.waitFor(() => ui.q('textarea.yaml'), 'YAML-Modus');
  assert.match(ui.q('textarea.yaml').value, /# Wichtiger Kommentar/, 'unchanged: the original with comments');
  ui.set(ui.q('textarea.yaml'), ui.q('textarea.yaml').value.replace('Im Formular', 'Geändert'));
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /title: Geändert/.test(server.read(file)), 'YAML saved');
  await ui.waitFor(() => status(ui) === 'Gespeichert', 'Status "Gespeichert" (Antwort verarbeitet)');
  assert.match(server.read(file), /# Wichtiger Kommentar/);
  assert.match(server.read(file), /# Randnotiz/);
  // invalid: the server rejects it, the file stays, a message in the editor
  const before = server.read(file);
  ui.set(ui.q('textarea.yaml'), 'title: ohne type\n');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => ui.q('.banner.error'), 'Fehlerbanner');
  assert.match(ui.text(ui.q('.banner.error')), /Speichern nicht möglich/);
  assert.equal(server.read(file), before);
  // The Tab key indents instead of leaving the focus
  const ta = ui.q('textarea.yaml');
  ta.value = 'a';
  ta.selectionStart = ta.selectionEnd = 1;
  ui.key(ta, 'Tab');
  assert.equal(ta.value, 'a  ');
});

test('Editor: a page that cannot be changed in place is written anew, and that is said', async (t) => {
  const { server, ui } = await session(t, { files: { 'sites/blog/klammern.yaml': '{type: page, title: Klammern}\n' } });
  const file = 'sites/blog/klammern.yaml';
  await openEditor(ui, '/sites/blog/klammern.yaml');
  ui.set(ui.q('input[aria-label=Titel]'), 'Neu');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /title: Neu/.test(server.read(file)), 'saved');
  assert.equal(server.read(file), 'type: page\ntitle: Neu\n');
  await ui.waitFor(
    () => ui.qa('#toasts .toast').some((x) => /neu geschrieben/.test(x.textContent)),
    'the note that the page was written anew',
  );
});

test('Editor: switching form ↔ YAML takes changes over in both directions', async (t) => {
  const { ui } = await session(t);
  await openEditor(ui, '/sites/blog/about.yaml');
  ui.set(ui.q('input[aria-label=Titel]'), 'Über uns (neu)');
  ui.click(ui.byText('.tab', 'YAML'));
  await ui.waitFor(() => ui.q('textarea.yaml'), 'YAML');
  assert.match(ui.q('textarea.yaml').value, /title: Über uns \(neu\)/);
  ui.set(ui.q('textarea.yaml'), ui.q('textarea.yaml').value.replace('Über uns (neu)', 'Aus dem YAML'));
  ui.click(ui.byText('.tab', 'Formular'));
  await ui.waitFor(() => ui.q('input[aria-label=Titel]'), 'Formular');
  assert.equal(ui.q('input[aria-label=Titel]').value, 'Aus dem YAML');
  // broken YAML blocks the switch to the form and says why
  ui.click(ui.byText('.tab', 'YAML'));
  await ui.waitFor(() => ui.q('textarea.yaml'), 'YAML');
  ui.set(ui.q('textarea.yaml'), 'type: [offen\n');
  ui.click(ui.byText('.tab', 'Formular'));
  await ui.waitFor(() => ui.toasts().some((x) => /noch ungültig/.test(x)), 'Hinweis');
  assert.ok(ui.q('textarea.yaml'), 'stays in the YAML mode');
});

test('Leaving while the page is being saved waits for the save and asks nothing', async (t) => {
  const { server, ui } = await session(t, { confirm: false });
  // the answer to the save comes when the test lets it, as from a busy server
  const through = ui.window.fetch;
  let held = null;
  ui.window.fetch = async (url, init) => {
    const res = await through(url, init);
    if (String(url).endsWith('/drafts/save')) await new Promise((resolve) => (held = resolve));
    return res;
  };
  const changeTitle = async (title) => {
    held = null;
    await openEditor(ui, '/sites/blog/about.yaml');
    ui.set(ui.q('input[aria-label=Titel]'), title);
    ui.click(ui.byText('[data-view=edit] button', 'Speichern'));
    await ui.waitFor(() => held, 'the save on its way');
  };
  await changeTitle('Saved on the way out');
  await ui.go('#/changes');
  await sleep(200); // time enough for the question to come
  assert.equal(ui.dialog(), null, 'nothing is asked about a draft that is being saved');
  assert.ok(ui.q('[data-view=edit]'), 'the editor waits for the answer');
  held();
  await ui.waitFor(() => ui.q('[data-view=changes]'), 'the view that was asked for');
  assert.equal(ui.dialog(), null);
  assert.deepEqual(ui.state.confirms, [], 'and the browser asks nothing either');
  assert.match(server.read('sites/blog/about.yaml'), /title: Saved on the way out/);

  // a change made while the page is being saved is in a draft: that one is asked about, once the save is done
  await changeTitle('Saved first');
  ui.set(ui.q('input[aria-label=Titel]'), 'Typed meanwhile');
  await ui.go('#/changes');
  await sleep(200);
  assert.equal(ui.dialog(), null, 'not before the save is done');
  held();
  await answerLeave(ui, 'Entwurf behalten');
  await ui.waitFor(() => ui.q('[data-view=changes]'), 'the view that was asked for');
  assert.match(server.read('sites/blog/about.yaml'), /title: Saved first/);
  const draft = (await server.api('GET', '/models/sites/blog/about.yaml?draft=1')).json;
  assert.match(draft.yaml, /\ntitle: Typed meanwhile\n/, 'the draft has what was typed');
});

test('Leaving: the editor asks whether the draft stays or goes; the setting "always keep" asks no more', async (t) => {
  const { server, ui } = await session(t, { confirm: false });
  const draft = async () => (await server.api('GET', '/models/sites/blog/about.yaml?draft=1')).json;
  await openEditor(ui, '/sites/blog/about.yaml');
  // without a draft nothing is asked
  await ui.go('#/changes');
  await ui.waitFor(() => ui.q('[data-view=changes]'), 'switching without a question');
  assert.equal(ui.dialog(), null);

  // "Stay": the editor stays, with its draft (the change went into it on the way out, before the pause after typing was
  // over)
  await openEditor(ui, '/sites/blog/about.yaml');
  ui.set(ui.q('input[aria-label=Titel]'), 'Geändert');
  await ui.go('#/changes');
  await answerLeave(ui, 'Bleiben');
  assert.equal(ui.window.location.hash, '#/edit/sites/blog/about.yaml', 'stays in the editor');
  assert.ok(ui.q('[data-view=edit]'));
  assert.match((await draft()).yaml, /\ntitle: Geändert\n/, 'the change is in the draft');
  // "Discard draft": gone, the page as it was
  await leaveTo(ui, '#/changes', 'Entwurf verwerfen');
  assert.ok(ui.q('[data-view=changes]'));
  assert.equal((await draft()).draft, undefined, 'no draft any more');
  assert.doesNotMatch(server.read('sites/blog/about.yaml'), /Geändert/);
  // "Keep draft" with "always": kept, and from now on nobody asks
  await openEditor(ui, '/sites/blog/about.yaml');
  ui.set(ui.q('input[aria-label=Titel]'), 'Behalten');
  await ui.go('#/changes');
  await ui.waitFor(() => ui.q('.dialog [data-field=keep-always]'), 'the question');
  ui.check(ui.q('.dialog [data-field=keep-always]'), true);
  ui.click(ui.byText('.dialog footer button', 'Entwurf behalten'));
  await ui.waitFor(() => ui.q('[data-view=changes]'), 'Wechsel');
  await ui.waitFor(async () => (await server.api('GET', '/me')).json.settings.keep_drafts === true, 'the setting');
  assert.match((await draft()).yaml, /\ntitle: Behalten\n/);
  await openEditor(ui, '/sites/blog/about.yaml');
  ui.set(ui.q('input[aria-label=Titel]'), 'Ohne Frage');
  await ui.go('#/changes');
  await ui.waitFor(() => ui.q('[data-view=changes]'), 'switching without a question');
  assert.equal(ui.dialog(), null);
  await ui.waitFor(async () => /\ntitle: Ohne Frage\n/.test((await draft()).yaml), 'kept in the draft');

  // YAML that is no page cannot go into the draft: leaving asks, and a "no" stays
  await openEditor(ui, '/sites/blog/about.yaml');
  ui.click(ui.byText('.tab', 'YAML'));
  await ui.waitFor(() => ui.q('textarea.yaml'), 'YAML-Modus');
  ui.set(ui.q('textarea.yaml'), 'title: ohne type\n');
  await ui.waitFor(() => status(ui) === 'Noch nicht im Entwurf', 'not in the draft');
  assert.match(ui.text(ui.q('.banner.warn')), /Noch nicht im Entwurf: /);
  await ui.go('#/changes');
  await ui.waitFor(() => ui.state.confirms.length === 1, 'the question');
  assert.match(ui.state.confirms[0], /ungespeicherte/i);
  assert.equal(ui.window.location.hash, '#/edit/sites/blog/about.yaml', 'stays in the editor');
  assert.ok(ui.q('[data-view=edit]'));
  ui.state.confirmAnswer = true;
  await ui.go('#/changes');
  await ui.waitFor(() => ui.q('[data-view=changes]'), 'switching after a yes');
  assert.match((await draft()).yaml, /\ntitle: Ohne Frage\n/, 'the draft stays as it was');
});

// ---- Security: content is never inserted as markup ------------------------------------------

test('XSS: titles and fields with HTML stay text everywhere', async (t) => {
  const evil = '<img src=x onerror="window.hacked=1">';
  const { ui } = await session(t, {
    files: {
      'sites/blog/boese.yaml': `type: page\ntitle: '${evil}'\nfields:\n  body: '<script>window.hacked=2</script>'\n  link: '"><b id=pwned>x</b>'\n`,
    },
  });
  const clean = () => {
    assert.equal(ui.q('img[src="x"]'), null, 'no smuggled-in <img>');
    assert.equal(ui.q('#pwned'), null);
    assert.equal(ui.qa('script').filter((s) => !s.src).length, 0, 'no inline script');
    assert.equal(ui.window.hacked, undefined);
  };
  await ui.waitFor(() => ui.q('[data-view=changes] .card'), 'changes');
  ui.click(ui.byText('details summary', 'Änderungen anzeigen'));
  assert.ok(ui.text(ui.q('[data-view=changes]')).includes(evil), 'visible as text');
  clean();
  await ui.go('#/content/blog');
  await ui.waitFor(() => ui.q('tr[data-name="boese.yaml"]'), 'Liste');
  assert.ok(ui.text(ui.q('tr[data-name="boese.yaml"]')).includes(evil));
  clean();
  await openEditor(ui, '/sites/blog/boese.yaml');
  assert.equal(ui.q('input[aria-label=Titel]').value, evil);
  clean();
  ui.click(ui.byText('button', 'Verweis'));
  await ui.waitFor(() => ui.dialog() && ui.q('.picker-item'), 'Auswahl');
  clean();
  assert.ok(ui.qa('.picker-item').some((i) => ui.text(i).includes(evil)));
  assert.deepEqual(ui.state.errors, []);
});

// ---- Publishing: errors and partial selection -------------------------------------------------------

test('Publishing: a broken reference is reported with where it is, nothing is published', async (t) => {
  const { server, ui } = await session(t, {
    files: { 'sites/blog/kaputt.yaml': 'type: page\ntitle: Kaputt\nfields:\n  body: siehe ref:/gibt-es-nicht\n' },
  });
  await ui.waitFor(() => ui.byText('button', 'Alles veröffentlichen'), 'Button');
  ui.click(ui.byText('button', 'Alles veröffentlichen'));
  await ui.waitFor(() => ui.dialog() && /Kaputte Verweise/.test(ui.text(ui.dialog())), 'Fehlerdialog');
  assert.match(ui.text(ui.dialog()), /\/sites\/blog\/kaputt\.yaml.*ref:\/gibt-es-nicht/);
  const link = ui.q('.dialog a[href^="#/edit"]');
  assert.equal(link.getAttribute('href'), '#/edit/sites/blog/kaputt.yaml', 'a direct way to where it is');
  assert.equal((await server.api('GET', '/releases')).json.length, 0, 'nothing was published');
  ui.key(ui.doc, 'Escape');
  assert.equal(ui.dialog(), null, 'Esc closes the dialog');
});

test('Partial publish: only the chosen parts of a site go live', async (t) => {
  const { server, ui } = await session(t);
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  server.write(
    'sites/blog/posts/hello-camus.yaml',
    server.read('sites/blog/posts/hello-camus.yaml').replace('Hello Camus', 'Hello Camus 2'),
  );
  server.write(
    'sites/blog/index.yaml',
    server.read('sites/blog/index.yaml').replace('Camus Journal', 'Camus Journal 2'),
  );
  server.write(
    'sites/demo/news/hello-camus.yaml',
    server.read('sites/demo/news/hello-camus.yaml').replace('Hello Camus', 'Demo geändert'),
  );
  await ui.go('#/releases');
  await ui.go('#/changes');
  await ui.waitFor(() => ui.qa('[data-view=changes] .card').length === 2, 'zwei Gruppen');
  const blog = ui.q('.card[data-scope="site:blog"]');
  const parts = ui.qa('.parts li', blog);
  assert.equal(parts.length, 2);
  // deselect the area "/sites/blog/index.yaml", publish only "posts"
  ui.check(ui.q('.parts input[data-path="/sites/blog/index.yaml"]', blog), false);
  ui.click(ui.byText('button', 'Auswahl prüfen', blog));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog button', 'Veröffentlichen'), 'Dialog');
  assert.match(ui.text(ui.dialog()), /posts\/hello-camus\.yaml|Hello Camus 2/);
  ui.set(ui.q('.dialog input[type=text]'), 'Nur Posts');
  ui.click(ui.qa('.dialog footer button').find((b) => ui.text(b) === 'Veröffentlichen'));
  await ui.waitFor(async () => (await server.api('GET', '/releases')).json.length === 2, 'zweites Release');
  const rel = (await server.api('GET', '/releases')).json[0];
  assert.deepEqual(rel.paths, ['/sites/blog/posts']);
  // What remains: blog/index.yaml and the demo site
  await ui.waitFor(
    () =>
      ui.qa('[data-view=changes] .card').length === 2 &&
      !ui.text(ui.q('.card[data-scope="site:blog"]')).includes('/posts/hello-camus'),
    'Ansicht aktualisiert',
  );
  const left = ui.text(ui.q('[data-view=changes]'));
  assert.match(left, /Camus Journal 2/, 'the home page of the blog, by its title');
  assert.match(left, /Site „demo“/);
});

test('Partial publish: choose single changes, a part follows them, choose all and none', async (t) => {
  const { server, ui } = await session(t, { sites: ['blog', 'demo', 'kulturkreis'] });
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  const edit = (rel) => server.write(rel, server.read(rel) + '\n# geändert\n');
  edit('sites/blog/posts/hello-camus.yaml');
  edit('sites/blog/posts/themes-without-fear.yaml');
  edit('sites/blog/index.yaml');
  edit('sites/kulturkreis/programm/bildende-kunst/2024/offene-ateliers.yaml');
  edit('sites/kulturkreis/programm/bildende-kunst/2025/gesichter.yaml');
  await ui.go('#/releases');
  await ui.go('#/changes');
  await ui.waitFor(() => ui.q('.card[data-scope="site:blog"] .changes input[type=checkbox]'), 'ticks at the changes');
  const blog = ui.q('.card[data-scope="site:blog"]');
  const part = (path) => ui.q(`.parts input[data-path="${path}"]`, blog);
  const change = (path) => ui.q(`.changes input[data-path="${path}"]`, blog);
  const note = () => ui.text(ui.q('summary', blog));
  assert.equal(ui.qa('.changes input[type=checkbox]', blog).length, 3);
  assert.ok(
    ui.qa('.changes input[type=checkbox]', blog).every((b) => b.checked),
    'everything is chosen like the parts',
  );
  assert.equal(note(), '3 Änderungen anzeigen');

  // a change unticked leaves its part half ticked
  ui.check(change('/sites/blog/posts/hello-camus.yaml'), false);
  assert.equal(part('/sites/blog/posts').checked, false);
  assert.equal(part('/sites/blog/posts').indeterminate, true);
  assert.equal(note(), '3 Änderungen anzeigen · 2 von 3 ausgewählt');
  // the part ticks all of its changes again
  ui.check(part('/sites/blog/posts'), true);
  assert.equal(part('/sites/blog/posts').indeterminate, false);
  assert.equal(change('/sites/blog/posts/hello-camus.yaml').checked, true);

  // deselect everything (the list opens), then tick a single change
  ui.click(ui.byText('button', 'Alle abwählen', blog));
  assert.ok(
    ui.qa('input[type=checkbox]', ui.q('.group-body', blog)).every((b) => !b.checked && !b.indeterminate),
    'nothing is chosen any more',
  );
  assert.equal(ui.q('details', blog).open, true, 'the list opens');
  ui.click(ui.byText('button', 'Auswahl prüfen', blog));
  assert.ok(
    ui.toasts().some((x) => /Wähle mindestens eine Änderung aus/.test(x)),
    ui.toasts().join(' | '),
  );
  assert.equal(ui.dialog(), null);
  ui.click(ui.byText('button', 'Alle auswählen', blog));
  assert.ok(ui.qa('input[type=checkbox]', ui.q('.group-body', blog)).every((b) => b.checked));
  ui.click(ui.byText('button', 'Alle abwählen', blog));
  ui.check(change('/sites/blog/posts/themes-without-fear.yaml'), true);
  assert.equal(part('/sites/blog/posts').indeterminate, true);

  ui.click(ui.byText('button', 'Auswahl prüfen', blog));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog button', 'Veröffentlichen'), 'Dialog');
  assert.match(ui.text(ui.dialog()), /\/posts\/themes-without-fear/);
  assert.doesNotMatch(ui.text(ui.dialog()), /\/posts\/hello-camus|Camus Journal/);
  ui.click(ui.qa('.dialog footer button').find((b) => ui.text(b) === 'Veröffentlichen'));
  await ui.waitFor(async () => (await server.api('GET', '/releases')).json.length === 2, 'zweites Release');
  assert.deepEqual((await server.api('GET', '/releases')).json[0].paths, [
    '/sites/blog/posts/themes-without-fear.yaml',
  ]);

  // a site whose changes lie in one part: no list of parts, the changes are chosen in their list
  await ui.waitFor(() => ui.q('.card[data-scope="site:kulturkreis"]'), 'Kulturkreis');
  const kk = ui.q('.card[data-scope="site:kulturkreis"]');
  assert.equal(ui.q('.parts', kk), null);
  assert.match(ui.text(ui.q('.choose-line', kk)), /Wähle in der Liste darunter die Änderungen/);
  assert.equal(ui.qa('.changes input[type=checkbox]', kk).length, 2);
});

test('Publishing several groups together: the ticked groups go live in one release, with the parts chosen in them', async (t) => {
  const { server, ui } = await session(t);
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  server.write(
    'sites/blog/posts/hello-camus.yaml',
    server.read('sites/blog/posts/hello-camus.yaml').replace('Hello Camus', 'Hello Camus 2'),
  );
  server.write(
    'sites/blog/index.yaml',
    server.read('sites/blog/index.yaml').replace('Camus Journal', 'Camus Journal 2'),
  );
  server.write(
    'sites/demo/news/hello-camus.yaml',
    server.read('sites/demo/news/hello-camus.yaml').replace('Hello Camus', 'Demo geändert'),
  );
  server.write(
    '../themes/paper/assets/css/paper.css',
    server.read('../themes/paper/assets/css/paper.css') + '\n/* neu */\n',
  );
  await ui.go('#/releases');
  await ui.go('#/changes');
  await ui.waitFor(() => ui.qa('[data-view=changes] .card').length === 3, 'drei Gruppen');
  assert.match(ui.text(ui.q('.pick-hint')), /mehrere Gruppen zusammen/);
  const picked = ui.q('.summary button.primary');
  assert.equal(picked.hidden, true, 'without a choice no button');
  const pick = (scope) => ui.q(`.card[data-scope="${scope}"] .card-head input[type=checkbox]`);
  assert.equal(
    pick('theme:paper').getAttribute('aria-label'),
    'Theme „paper“ zum gemeinsamen Veröffentlichen auswählen',
  );

  // the blog without its home page, and the theme; a chosen group with no part ticked says so first, and nothing is
  // checked
  const blog = ui.q('.card[data-scope="site:blog"]');
  const partBoxes = ui.qa('.parts input[type=checkbox]', blog);
  assert.equal(partBoxes.length, 2);
  ui.check(pick('site:blog'), true);
  for (const box of partBoxes) ui.check(box, false);
  ui.click(picked);
  assert.ok(
    ui.toasts().some((x) => /Wähle in „Site „Camus Journal““ mindestens eine Änderung aus/.test(x)),
    ui.toasts().join(' | '),
  );
  assert.equal(ui.dialog(), null);
  ui.check(ui.q('.parts input[data-path="/sites/blog/posts"]', blog), true);
  assert.equal(ui.text(picked), 'Gewählte Gruppe prüfen & veröffentlichen …');
  assert.ok(ui.q('.summary').classList.contains('picking'), 'the bar stays in view');
  ui.check(pick('theme:paper'), true);
  assert.equal(picked.hidden, false);
  assert.equal(ui.text(picked), '2 Gruppen zusammen prüfen & veröffentlichen …');
  ui.click(picked);
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog button', 'Veröffentlichen'), 'Dialog');
  const dialog = ui.text(ui.dialog());
  assert.match(dialog, /paper\.css/);
  assert.match(dialog, /hello-camus\.yaml|Hello Camus 2/);
  assert.doesNotMatch(dialog, /Demo geändert|sites\/demo/);
  ui.set(ui.q('.dialog input[type=text]'), 'Posts und Theme');
  ui.click(ui.qa('.dialog footer button').find((b) => ui.text(b) === 'Veröffentlichen'));
  await ui.waitFor(async () => (await server.api('GET', '/releases')).json.length === 2, 'zweites Release');
  const rel = (await server.api('GET', '/releases')).json[0];
  assert.deepEqual(rel.paths, ['/sites/blog/posts', '/themes/paper']);
  // What remains: blog/index.yaml and the demo site; nothing is chosen any more
  await ui.waitFor(
    () => ui.qa('[data-view=changes] .card').length === 2 && !ui.q('.card[data-scope="theme:paper"]'),
    'Ansicht aktualisiert',
  );
  assert.equal(ui.q('.summary button.primary').hidden, true);
});

test('Permissions: without publisher or admin a change is submitted instead of published, the theme and the settings are locked', async (t) => {
  const { server, ui } = await session(t, { roles: ['editor'] });
  assert.deepEqual(
    ui.qa('#nav a').map((a) => ui.text(a).replace(/\d+$/, '')),
    [
      'Dashboard',
      'Inhalte',
      'Medien',
      'Entwürfe',
      'Aufgaben',
      'Suchen',
      'Papierkorb',
      'Änderungen',
      'Freigaben',
      'Releases',
      'Erweiterungen',
    ],
    'maintenance only for admin',
  );
  await ui.waitFor(() => ui.q('[data-view=changes] .card'), 'Gruppen');
  assert.ok(!ui.byText('button', 'Alles veröffentlichen'), 'an editor does not publish themself');
  assert.ok(!ui.byText('button', 'Alles zur Freigabe einreichen').disabled, 'he submits for approval');
  assert.ok(
    ui.qa('.card footer button').every((b) => !b.disabled && /^(Auswahl )?[pP]rüfen & einreichen$/.test(ui.text(b))),
  );
  await ui.go('#/edit/sites/blog/_site.yaml');
  await ui.waitFor(() => ui.q('.site-settings .setting[data-setting=accent] input'), 'the settings of the site');
  assert.ok(
    ui.qa('.site-settings input, .site-settings select').every((x) => x.disabled),
    'theme, extensions and settings are locked',
  );
  assert.equal((await server.api('PUT', '/sites/blog/config', { settings: {}, version: '' })).status, 403);
  assert.equal(
    (await server.api('POST', '/publish', {})).status,
    403,
    'the API refuses it too: the lock is more than looks',
  );
  assert.equal((await server.api('POST', '/gc', {})).status, 403);
});

// ---- Media -----------------------------------------------------------------------------------------

const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);

test('Media: upload, filter, protected from deletion while referenced', async (t) => {
  const { server, ui } = await session(t);
  await ui.go('#/media/blog');
  const blogMedia = blogMediaPaths();
  await ui.waitFor(() => ui.qa('.media-card').length === blogMedia.length, 'all media of the blog');
  assert.deepEqual(
    ui
      .qa('.media-card')
      .map((c) => c.dataset.path)
      .sort(),
    blogMedia,
  );
  assert.match(
    ui.q('.media-card img').getAttribute('src'),
    /^\/_camus\/preview\/blog\/media\//,
    'thumbnails come through the preview of the site',
  );

  // Upload through the file field; the name is made URL-safe.
  const input = ui.q('input[type=file]');
  Object.defineProperty(input, 'files', {
    value: [new ui.window.File([PNG], 'Mein Bild.PNG', { type: 'image/png' })],
    configurable: true,
  });
  input.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
  await ui.waitFor(() => ui.q('.media-card[data-path="/media/mein-bild.png"]'), 'the uploaded file');
  assert.ok(server.exists('sites/blog/media/mein-bild.png'));
  assert.ok(ui.toasts().some((x) => /hochgeladen/.test(x)));

  // Filter
  ui.set(ui.q('input[type=search]'), 'hero');
  await ui.waitFor(() => ui.qa('.media-card').length === 1, 'Filter (entprellt)');
  assert.deepEqual(
    ui.qa('.media-card').map((c) => c.dataset.path),
    ['/media/hero.jpg'],
  );
  ui.set(ui.q('input[type=search]'), '');
  await ui.waitFor(
    () => ui.qa('.media-card').length === blogMediaPaths().length + 1,
    'filter reset (all media plus the uploaded one)',
  );

  // hero.jpg is used by the site configuration: deleting it is forbidden and says who needs it.
  ui.click(ui.byText('button', 'Löschen', ui.q('.media-card[data-path="/media/hero.jpg"]')));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog button', 'Löschen'), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => ui.dialog() && /wird noch verwendet/.test(ui.text(ui.dialog())), 'Verweis-Schutz');
  assert.match(ui.text(ui.dialog()), /_site\.yaml/);
  assert.ok(server.exists('sites/blog/media/hero.jpg'));
  ui.click(ui.byText('.dialog button', 'Schließen'));

  // The new image is unreferenced and can be deleted.
  ui.click(ui.byText('button', 'Löschen', ui.q('.media-card[data-path="/media/mein-bild.png"]')));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog button', 'Löschen'), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => !ui.q('.media-card[data-path="/media/mein-bild.png"]'), 'verschwunden');
  assert.ok(!server.exists('sites/blog/media/mein-bild.png'));
});

// The tree of the folders beside the media: the folder chosen in it is shown, with the folders in it, and takes the
// uploads; a search looks through every folder.
test('Media: a tree of the folders with files chooses what is shown and where uploads go; dropping on one uploads there', async (t) => {
  const { server, ui } = await session(t);
  server.write('sites/blog/posts/beside.png', PNG); // a file beside the posts: their folder holds files, too
  await ui.go('#/media/blog');
  await ui.waitFor(() => ui.qa('.media-card').length === blogMediaPaths().length, 'all media of /media');
  const node = (folder) => ui.q(`.media-tree [data-folder="${folder}"]`);
  const chosen = (folder) => !!node(folder) && node(folder).getAttribute('aria-current') === 'true';
  const treeFolders = ui.qa('.media-tree [data-folder]').map((b) => b.dataset.folder);
  assert.ok(
    ['/', '/media', '/posts'].every((p) => treeFolders.includes(p)),
    'the folders that hold files: ' + treeFolders,
  );
  assert.ok(!treeFolders.includes('/events'), 'not one that holds only pages: ' + treeFolders);
  assert.ok(!treeFolders.some((p) => p.includes('_')), 'no hidden folders: ' + treeFolders);
  assert.ok(chosen('/media'), 'the default');
  assert.equal(ui.text(ui.q('.grow', node('/'))), 'blog', 'the root is named after the site');
  const section = (folder) => ui.q(`.media-folder[data-folder="${folder}"]`);
  assert.match(ui.text(section('/media')), /Upload-Ziel/);
  // every file different (behind the end of the picture), so that none is a twin of another (see uploads.test.js)
  const file = (name) => new ui.window.File([PNG, name], name, { type: 'image/png' });
  const upload = (name) => {
    const input = ui.q('input[type=file]');
    Object.defineProperty(input, 'files', { value: [file(name)], configurable: true });
    input.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
  };
  const drop = (el, name) => {
    const e = new ui.window.Event('drop', { bubbles: true, cancelable: true });
    e.dataTransfer = { files: [file(name)] };
    el.dispatchEvent(e);
  };
  const shownFolders = () => ui.qa('.media-folder').map((s) => s.dataset.folder);

  // A new folder inside the chosen one is chosen; it is shown while still empty, alone.
  ui.click(ui.q('[data-act=new-folder]'));
  await ui.waitFor(() => ui.dialog(), 'Dialog');
  assert.match(ui.text(ui.dialog()), /Neuer Ordner in \/media/);
  ui.set(ui.q('.dialog input[aria-label=Ordnername]'), 'Plakate');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => chosen('/media/plakate'), 'the new folder is chosen');
  assert.deepEqual(server.listDir('sites/blog/media/plakate'), []);
  assert.match(ui.text(section('/media/plakate')), /Upload-Ziel.*Hier liegen noch keine Medien/);
  assert.deepEqual(shownFolders(), ['/media/plakate']);
  upload('Poster.png');
  await ui.waitFor(
    () => ui.q('.media-card[data-path="/media/plakate/poster.png"]', section('/media/plakate')),
    'in the subfolder',
  );
  assert.ok(server.exists('sites/blog/media/plakate/poster.png'));
  assert.equal(ui.text(ui.q('small', node('/media/plakate'))), '1', 'the tree counts it');

  // Another folder: only it is shown, and it takes what is dropped beside the folders; a folder of the tree takes what
  // is dropped on it, and is chosen; a folder in the chosen one what is dropped on it.
  ui.click(node('/posts'));
  await ui.waitFor(() => /Upload-Ziel/.test(ui.text(section('/posts'))), 'the target changes');
  assert.equal(section('/media'), null, 'the other folder is not shown');
  drop(ui.q('.media-folders'), 'neben.png');
  await ui.waitFor(() => server.exists('sites/blog/posts/neben.png'), 'into the chosen folder');
  drop(node('/media'), 'drauf.png');
  await ui.waitFor(() => server.exists('sites/blog/media/drauf.png'), 'into the folder it was dropped on');
  await ui.waitFor(() => ui.q('.media-card[data-path="/media/drauf.png"]'), 'shown, as that folder is chosen now');
  assert.ok(chosen('/media'));
  drop(ui.q('.media-card', section('/media/plakate')), 'darin.png');
  await ui.waitFor(() => server.exists('sites/blog/media/plakate/darin.png'), 'into the folder in the chosen one');

  // The root shows everything, by folder: the chosen one first, then by path.
  ui.click(node('/'));
  await ui.waitFor(() => section('/posts') && section('/media'), 'every folder');
  const order = shownFolders();
  assert.equal(order[0], '/', 'the chosen one first');
  assert.deepEqual(order.slice(1), [...order.slice(1)].sort(), 'then by path');

  // A search looks through every folder; a folder chosen in the tree ends it.
  ui.click(node('/posts'));
  await ui.waitFor(() => shownFolders().join() === '/posts', 'the folder');
  const search = ui.q('.media-tools input[type=search]');
  ui.set(search, 'poster');
  await ui.waitFor(() => shownFolders().join() === '/media/plakate', 'found in another folder');
  ui.click(node('/media'));
  await ui.waitFor(() => shownFolders()[0] === '/media', 'the folder again');
  assert.equal(search.value, '');

  // The browser remembers the choice for the site.
  ui.click(node('/posts'));
  await ui.go('#/content/blog');
  await ui.go('#/media/blog');
  await ui.waitFor(() => chosen('/posts'), 'gemerkt');
});

test('Every table of the UI stands in a box that scrolls sideways, once, also when its view draws it anew', async (t) => {
  const { ui } = await session(t);
  const boxed = () => {
    const tables = ui.qa('table.table');
    assert.ok(tables.length > 0, 'a table');
    for (const table of tables) assert.ok(table.parentElement.classList.contains('table-scroll'), 'in its box');
    assert.equal(ui.qa('.table-scroll .table-scroll').length, 0, 'one box each');
  };
  await ui.go('#/content/demo');
  const first = await ui.waitFor(() => ui.q('.content-table'), 'the list of the pages');
  await ui.waitFor(() => first.parentElement.classList.contains('table-scroll'), 'the box');
  boxed();

  // Another folder: the view draws its list anew, and the new one gets its box as well.
  await ui.go('#/content/demo/news');
  const second = await ui.waitFor(() => ui.q('.content-table') !== first && ui.q('.content-table'), 'the folder');
  await ui.waitFor(() => second.parentElement.classList.contains('table-scroll'), 'the box');
  boxed();

  await ui.go('#/sites');
  const sites = await ui.waitFor(() => ui.q('[data-view=sites] table.table'), 'the sites');
  await ui.waitFor(() => sites.parentElement.classList.contains('table-scroll'), 'the box');
  boxed();
});

test('A table too wide for its box wraps the buttons of its rows, and folds where that is not enough', async (t) => {
  const { ui } = await session(t);
  // jsdom measures nothing: the observer of sizes is called by hand, the widths of the box are made up below
  const observers = [];
  ui.window.ResizeObserver = class {
    constructor(callback) {
      this.callback = callback;
      this.targets = [];
      observers.push(this);
    }
    observe(target) {
      this.targets.push(target);
    }
  };
  await ui.go('#/sites');
  const table = await ui.waitFor(() => ui.q('[data-view=sites] table.table'), 'the sites');
  await ui.waitFor(() => table.parentElement.classList.contains('table-scroll'), 'the box');
  const box = table.parentElement;

  // Every cell but the first of a row carries the head of its column, which a folded table shows in front of it; the
  // buttons, whose column has no head, carry none.
  const heads = [...table.tHead.rows[0].cells].map((th) => th.textContent.trim());
  const row = table.tBodies[0].rows[0];
  assert.equal(row.cells[0].getAttribute('data-label'), null, 'the first cell is the title of its row');
  assert.equal(row.cells[1].getAttribute('data-label'), heads[1]);
  assert.equal(row.querySelector('td.actions').getAttribute('data-label'), null, 'the buttons');

  // The box and the table are watched: a row filled in where it stood widens the table, not the box.
  const watcher = observers.find((observer) => observer.targets.includes(box));
  assert.ok(watcher, 'the box is watched');
  assert.ok(watcher.targets.includes(table), 'the table is watched');
  const widths = { box: 600, plain: 900, squeezed: 580 };
  Object.defineProperty(box, 'clientWidth', { configurable: true, get: () => widths.box });
  Object.defineProperty(box, 'scrollWidth', {
    configurable: true,
    get: () =>
      Math.max(
        widths.box,
        table.classList.contains('folded') ? 0 : table.classList.contains('squeezed') ? widths.squeezed : widths.plain,
      ),
  });
  const shape = () => ['squeezed', 'folded'].filter((name) => table.classList.contains(name)).join() || 'plain';

  // A little too wide: the buttons wrap, and the table stays a table.
  watcher.callback();
  assert.equal(shape(), 'squeezed');
  // Too wide even so: it folds.
  widths.squeezed = 650;
  watcher.callback();
  assert.equal(shape(), 'folded');
  // Room enough again (the window turned): a plain table.
  widths.box = 1000;
  watcher.callback();
  assert.equal(shape(), 'plain');

  // A row the view adds later gets its heads as well.
  const added = row.cloneNode(true);
  for (const cell of added.cells) cell.removeAttribute('data-label');
  table.tBodies[0].append(added);
  await ui.waitFor(() => added.cells[1].getAttribute('data-label') === heads[1], 'the heads of the added row');
});

test('Media: on a phone the bar names the folder, opens the tree as a drawer and uploads; choosing closes it', async (t) => {
  const { ui } = await session(t);
  // the bar and the head of the drawer as on a phone (app.css shows them below a width of 720 pixels)
  ui.style('#main :is(.media-bar, .media-drawer-head) { display: flex !important; }');
  await ui.go('#/media/demo');
  const toggle = await ui.waitFor(() => ui.q('.media-bar [data-act=tree]'), 'the bar');
  const browse = ui.q('.media-browse');
  const node = (folder) => ui.q(`.media-tree [data-folder="${folder}"]`);
  await ui.waitFor(() => node('/media/photos'), 'the tree');
  assert.equal(ui.text(ui.q('.media-bar-folder')), 'media', 'the folder chosen');
  assert.equal(toggle.getAttribute('aria-label'), 'Ordner: media');
  assert.equal(toggle.getAttribute('aria-expanded'), 'false');

  // It opens with the chosen folder in focus; Escape closes it and gives the focus back.
  ui.click(toggle);
  assert.ok(browse.classList.contains('drawer-open'));
  assert.equal(toggle.getAttribute('aria-expanded'), 'true');
  assert.equal(ui.q('.media-scrim').hidden, false);
  assert.equal(ui.window.document.activeElement, node('/media'));
  node('/media').dispatchEvent(new ui.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  assert.ok(!browse.classList.contains('drawer-open'), 'closed by Escape');
  assert.equal(ui.window.document.activeElement, toggle);

  // The scrim and the close button close it as well; opening a folder in it does not.
  ui.click(toggle);
  ui.click(ui.q('.media-scrim'));
  assert.ok(!browse.classList.contains('drawer-open'), 'closed by the scrim');
  ui.click(toggle);
  ui.click(ui.q('.media-tree [data-toggle="/media"]'));
  await ui.waitFor(() => !node('/media/photos'), 'the folder closed');
  assert.ok(browse.classList.contains('drawer-open'), 'still open');
  ui.click(ui.q('.media-tree [data-toggle="/media"]'));
  await ui.waitFor(() => node('/media/photos'), 'the folder open again');
  ui.click(ui.q('[data-act=close-drawer]'));
  assert.ok(!browse.classList.contains('drawer-open'), 'closed by its button');

  // Choosing a folder closes it, and the bar names that one.
  ui.click(toggle);
  ui.click(node('/media/photos'));
  await ui.waitFor(() => ui.text(ui.q('.media-bar-folder')) === 'photos', 'the bar names it');
  assert.ok(!browse.classList.contains('drawer-open'), 'closed by the choice');
  assert.equal(toggle.getAttribute('aria-label'), 'Ordner: photos');

  // The bar uploads through the same input as the head; the drawer makes a folder in the chosen one.
  const input = ui.q('.view input[type=file]');
  let opened = 0;
  input.click = () => opened++;
  ui.click(ui.q('.media-bar [data-act=bar-upload]'));
  assert.equal(opened, 1);
  ui.click(toggle);
  ui.click(ui.q('[data-act=drawer-new-folder]'));
  assert.ok(!browse.classList.contains('drawer-open'), 'closed, as it lies above the dialogs');
  await ui.waitFor(() => ui.dialog(), 'Dialog');
  assert.match(ui.text(ui.dialog()), /Neuer Ordner in \/media\/photos/);
});

test('Media: the tree scrolls to the chosen folder where it is too low to show it, and only then', async (t) => {
  const { ui } = await session(t);
  // jsdom lays nothing out: a tree 90 pixels high with lines of 30 stands in for the tree of a phone
  const LINE = 30;
  const HEIGHT = 90;
  const frame = (top, height) => ({ top, bottom: top + height, height, left: 0, right: 300, width: 300, x: 0, y: top });
  const proto = ui.window.HTMLElement.prototype;
  Object.defineProperty(proto, 'clientHeight', {
    configurable: true,
    get() {
      return this.classList.contains('media-tree') ? HEIGHT : 0;
    },
  });
  proto.getBoundingClientRect = function () {
    const tree = this.closest('.media-tree');
    if (!tree || this === tree) return frame(0, tree ? HEIGHT : 0);
    const line = [...tree.querySelectorAll('.picker-folder')].indexOf(this.closest('.picker-folder'));
    return frame(line * LINE - tree.scrollTop, LINE);
  };
  const node = (folder) => ui.q(`.media-tree [data-folder="${folder}"]`);
  await ui.go('#/media/demo');
  await ui.waitFor(() => node('/media/photos'), 'the tree');
  const tree = ui.q('.media-tree');
  assert.equal(tree.scrollTop, 0, 'the default folder is in view');
  assert.equal(node('/events'), null, 'no folder of pages alone');

  // A folder chosen last, low in the tree, is brought into view when the view opens again.
  ui.click(node('/media/photos'));
  await ui.go('#/content/demo');
  await ui.go('#/media/demo');
  await ui.waitFor(() => node('/media/photos') && node('/media/photos').getAttribute('aria-current') === 'true', 'it');
  const scrolled = ui.q('.media-tree').scrollTop;
  assert.ok(scrolled > 0, 'scrolled to it');
  const box = node('/media/photos').getBoundingClientRect();
  assert.ok(box.top >= 0 && box.bottom <= HEIGHT, 'in view: ' + JSON.stringify(box));

  // Where the person scrolls away and opens or closes a folder, the tree stays there.
  ui.q('.media-tree').scrollTop = 0;
  ui.click(ui.q('.media-tree [data-toggle="/media"]'));
  await ui.waitFor(() => !node('/media/photos'), 'closed');
  ui.click(ui.q('.media-tree [data-toggle="/media"]'));
  await ui.waitFor(() => node('/media/photos'), 'open');
  assert.equal(ui.q('.media-tree').scrollTop, 0);
});

test('Media: files that are not allowed are refused with a reason', async (t) => {
  const { server, ui } = await session(t);
  await ui.go('#/media/blog');
  await ui.waitFor(() => ui.qa('.media-card').length > 0, 'Medien');
  const input = ui.q('input[type=file]');
  Object.defineProperty(input, 'files', {
    value: [
      new ui.window.File(['<html><script>alert(1)</script></html>'], 'harmlos.png', { type: 'image/png' }),
      new ui.window.File(['alert(1)'], 'skript.js', { type: 'text/javascript' }),
    ],
    configurable: true,
  });
  input.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
  await ui.waitFor(() => ui.toasts().length >= 2, 'zwei Meldungen');
  assert.ok(
    ui.toasts().some((x) => /harmlos\.png: Die Datei sieht aus wie eine Webseite/.test(x)),
    'getarntes HTML',
  );
  assert.ok(
    ui.toasts().some((x) => /skript\.js: Dieser Dateityp ist nicht erlaubt: \.js/.test(x)),
    'Dateityp',
  );
  assert.ok(!server.exists('sites/blog/media/harmlos.png') && !server.exists('sites/blog/media/skript.js'));
});

// ---- Link-Dialog -----------------------------------------------------------------------------------

test('Reference dialog: choosing a page sets ref:, images show a preview', async (t) => {
  const { server, ui } = await session(t);
  server.write(
    'sites/blog/posts/hello-camus.yaml',
    server.read('sites/blog/posts/hello-camus.yaml').replace('type: article', 'type: notiz'),
  ); // a type without a schema: the general editor
  await openEditor(ui, '/sites/blog/posts/hello-camus.yaml');
  const preview = ui.q('.ref-preview img');
  assert.ok(preview, 'ref:/media/cover-hello.svg shows a thumbnail');
  assert.equal(preview.getAttribute('src'), '/_camus/preview/blog/media/cover-hello.svg');
  const imageField = () => ui.qa('.string-field').find((f) => f.querySelector('input[aria-label=image]'));
  ui.click(ui.byText('button', 'Verweis', imageField()));
  await ui.waitFor(() => ui.qa('.picker-item').length > 3, 'Seitenliste');
  ui.set(ui.q('.dialog input[type=search]'), 'fear');
  await ui.waitFor(() => ui.qa('.picker-item').length === 1, 'Suche (entprellt)');
  ui.click(ui.q('.picker-item'));
  await ui.waitFor(() => !ui.dialog(), 'Dialog zu');
  assert.equal(ui.q('input[aria-label=image]').value, 'ref:/posts/themes-without-fear');
  assert.equal(status(ui), 'Entwurf, noch nicht gespeichert');
  // Medien-Reiter
  ui.click(ui.byText('button', 'Verweis', imageField()));
  await ui.waitFor(() => ui.byText('.tab', 'Medien'), 'Reiter');
  ui.click(ui.byText('.tab', 'Medien'));
  // the tab chosen says so to a screen reader, the other one that it is not
  assert.deepEqual(
    ui.qa('.dialog [role=tab]').map((tab) => tab.getAttribute('aria-selected')),
    ['false', 'true'],
  );
  await ui.waitFor(() => ui.qa('.picker-item img.thumb').length >= 3, 'the media list with a preview');
  ui.click(ui.qa('.picker-item').find((i) => /hero\.jpg/.test(ui.text(i))));
  await ui.waitFor(() => ui.q('input[aria-label=image]').value === 'ref:/media/hero.jpg', 'Bild-Verweis');
});

test('General editor: text fields get the input that fits them; only references get the reference button', async (t) => {
  const { server, ui } = await session(t);
  server.write(
    'sites/blog/notiz.yaml',
    [
      'type: notiz',
      'title: Notiz',
      'meta:',
      '  date: "2026-09-20"',
      'fields:',
      '  label: Ein Etikett',
      '  start: "2026-10-24T19:00"',
      '  image: ref:/media/cover-hello.svg',
      '  url: ref:/about',
      '  link: ""',
      '  homepage: https://example.org',
      '  teaser: Ein Satz',
      '  body: |',
      '    Erster Absatz.',
      '',
      '    Zweiter Absatz.',
      '  tags: [Einstieg, Redaktion]',
      '  related: ["ref:/posts/hello-camus"]',
      '',
    ].join('\n'),
  );
  await openEditor(ui, '/sites/blog/notiz.yaml');
  const wrap = (label) => ui.qa('.string-field').find((f) => f.querySelector('[aria-label="' + label + '"]'));
  const kind = (label) => wrap(label).dataset.kind;
  const hasLink = (label) => !!ui.byText('button', 'Verweis', wrap(label));

  // text: a plain field, nothing next to it
  assert.equal(kind('label'), 'text');
  assert.equal(wrap('label').querySelector('input').type, 'text');
  assert.equal(hasLink('label'), false, 'a label is not a link');
  assert.equal(kind('homepage'), 'text', 'an address typed out is text, not a reference to a page of the site');
  assert.equal(hasLink('homepage'), false);
  // paragraphs: a text area, nothing next to it
  assert.equal(kind('body'), 'long');
  assert.equal(wrap('body').querySelector('textarea').value, 'Erster Absatz.\n\nZweiter Absatz.\n');
  assert.equal(hasLink('body'), false, 'the text has no links in it, so no link button');
  assert.equal(hasLink('teaser'), false);
  // dates and times of day: the picker of the browser. The date in meta is the shared metadata field of every type
  // (typed through the schema), a time of day in fields is recognized by its look.
  const metaDate = ui.q('.schema-field[data-field=date] input');
  assert.equal(metaDate.type, 'date', 'the shared meta date has the date picker');
  assert.equal(metaDate.value, '2026-09-20');
  assert.equal(
    ui.byText('button', 'Verweis', ui.q('.schema-field[data-field=date]')),
    undefined,
    'a date is not a link (this was the report)',
  );
  assert.equal(kind('start'), 'datetime');
  assert.equal(wrap('start').querySelector('input').type, 'datetime-local');
  assert.equal(wrap('start').querySelector('input').value, '2026-10-24T19:00');
  assert.equal(hasLink('start'), false);
  // references: with the picker (and a thumbnail for an image)
  for (const key of ['image', 'url', 'link']) {
    assert.equal(kind(key), 'reference', key);
    assert.equal(hasLink(key), true, key + ' has the picker');
  }
  assert.ok(wrap('image').querySelector('.ref-preview img'), 'a thumbnail for the image');
  const items = ui.qa('.string-field').filter((f) => f.querySelector('input[aria-label="0"]') || false);
  void items;
  // list entries follow the same rule: tags are text, a related page is a reference
  const listField = (word) => ui.qa('.string-field').find((f) => (f.querySelector('input') || {}).value === word);
  assert.equal(listField('Einstieg').dataset.kind, 'text');
  assert.equal(ui.byText('button', 'Verweis', listField('Einstieg')), undefined);
  assert.equal(listField('ref:/posts/hello-camus').dataset.kind, 'reference');
  assert.ok(ui.byText('button', 'Verweis', listField('ref:/posts/hello-camus')));

  // the date picker changes the value, and the file keeps it as text
  ui.set(metaDate, '2026-09-21');
  ui.set(wrap('start').querySelector('input'), '2026-10-25T20:30');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /2026-09-21/.test(server.read('sites/blog/notiz.yaml')), 'saved');
  const saved = server.read('sites/blog/notiz.yaml');
  assert.match(saved, /date: "2026-09-21"/);
  assert.match(saved, /start: "2026-10-25T20:30"/);
  assert.match(saved, /label: Ein Etikett/);
});

test('Editor: pages that are not public have no preview', async (t) => {
  const { ui } = await session(t);
  // the navigation is hidden too, but its preview is the home page (navigation.test.js)
  await openEditor(ui, '/sites/demo/_shared/note.yaml');
  assert.match(ui.text(ui.q('.preview-pane')), /nicht öffentlich/);
  assert.equal(ui.q('iframe.preview-frame'), null);
});

// ---- Settings of a site, themes and extensions ------------------------------------------------------

// The settings of a site are edited in the form editor of its _site.yaml: the theme, the extensions and the theme's
// settings, next to the preview of the home page. Saving goes through PUT /sites/{site}/config.
const saveSite = async (ui) => {
  await ui.waitFor(() => /Ungespeicherte/.test(ui.text(ui.q('.page-head'))), 'etwas zu speichern');
  ui.click(ui.byText('.page-head button', 'Speichern'));
  await ui.waitFor(() => /Gespeichert/.test(ui.text(ui.q('.page-head'))) || ui.q('.banners .banner.error'), 'saved');
  // after saving the form draws the settings of the theme again, once it has read them
  await ui.waitFor(() => ui.q('.setting[data-setting]'), 'the settings drawn again');
};

test('Settings of the site: in the form by the schema of the theme, with the home page as the preview; errors are shown', async (t) => {
  const { server, ui } = await session(t);
  await ui.go('#/edit/sites/blog/_site.yaml');
  await ui.waitFor(() => ui.q('.setting[data-setting=accent]'), 'Einstellungen');
  assert.match(ui.text(ui.q('.page-head h1')), /Einstellungen der Site „blog“/);
  assert.equal(ui.q('.site-settings select[aria-label=Theme]').value, 'aurora');
  assert.equal(ui.qa('.setting').length, 12, 'all settings of the theme');
  assert.equal(ui.q('input[aria-label=site_title]').value, 'Camus Journal');
  assert.equal(
    ui.q('iframe.preview-frame').getAttribute('src'),
    '/_camus/preview/blog/?camus-view=plain',
    'the preview is the home page',
  );
  const chip = (name) => ui.q('[data-setting=' + name + '] .chip');
  assert.equal(chip('accent').hidden, true, 'a default value: not marked as changed');

  // the contrast of the color with what the theme says it stands with; too little for text is marked
  const contrast = () =>
    ui
      .qa('[data-setting=accent] .contrast-note li')
      .map((li) => ui.text(li) + (li.hasAttribute('data-low') ? ' !' : ''));
  assert.deepEqual(contrast(), [
    'Links und Text in der Akzentfarbe auf der Seite: Kontrast 7,1:1',
    'Weißer Text auf der Akzentfarbe: Kontrast 5,4:1',
  ]);
  ui.set(ui.q('input[aria-label="accent (Hex)"]'), '#ff0000');
  assert.equal(chip('accent').hidden, false);
  assert.deepEqual(contrast(), [
    'Links und Text in der Akzentfarbe auf der Seite: Kontrast 5,6:1',
    'Weißer Text auf der Akzentfarbe: Kontrast 4:1 – weniger als die 4,5:1, die Text braucht: für viele schwer zu ' +
      'lesen, auf dem Handy in der Sonne für alle !',
  ]);
  ui.check(ui.q('input[aria-label=show_hero]'), false);
  ui.set(ui.q('select[aria-label=font_pairing]'), 'modern');
  ui.set(ui.q('input[aria-label=measure]'), '60');
  assert.equal(ui.q('input[type=color]').value, '#ff0000', 'the color picker follows the text');
  await saveSite(ui);
  const info = (await server.api('GET', '/sites/blog/theme')).json;
  assert.equal(info.overrides.accent, '#ff0000');
  assert.equal(info.overrides.font_pairing, 'modern');
  assert.equal(info.overrides.show_hero, false);
  assert.equal(info.overrides.measure, 60);
  assert.equal(info.overrides.site_title, 'Camus Journal', 'existing values stay');
  assert.equal(info.overrides.columns, '3', 'what the file holds stays, even when it equals the default');
  assert.match(server.read('sites/blog/_site.yaml'), /accent: "?'?#ff0000"?'?/);
  assert.match(server.read('sites/blog/_site.yaml'), /theme: aurora/);
  // a value set back to its default leaves the file
  ui.set(ui.q('input[aria-label=measure]'), '68');
  assert.equal(chip('measure').hidden, true);
  await saveSite(ui);
  assert.equal(
    (await server.api('GET', '/sites/blog/theme')).json.overrides.measure,
    undefined,
    'default values are not saved as overrides',
  );

  // invalid color: the server rejects it, the editor shows the reason, nothing changes
  ui.set(ui.q('input[aria-label="accent (Hex)"]'), 'rot');
  await saveSite(ui);
  assert.match(ui.text(ui.q('.banners .banner.error')), /accent.*color/);
  assert.equal((await server.api('GET', '/sites/blog/theme')).json.overrides.accent, '#ff0000');
});

test('Extensions: upload an extension as a ZIP; its name comes from the file, its license and homepage stand with it', async (t) => {
  const { ui } = await session(t);
  await ui.go('#/extensions');
  await ui.waitFor(() => ui.q('[data-card=extensions] tr[data-extension=club]'), 'Erweiterungen');
  const card = ui.q('[data-card=extensions]');
  const file = ui.q('input[type=file]', card);
  const archive = zipOf({
    'tickets/extension.yaml':
      'title: Tickets\nversion: 1.0.0\nlicense: MIT\nhomepage: https://example.org/tickets\ncamus: ">=1.0"\n',
    'tickets/templates/ticket.full.gohtml': '<p>{{ .Model.Title }}</p>',
  });
  Object.defineProperty(file, 'files', {
    value: [new ui.window.File([archive], 'tickets-1.0.0.zip', { type: 'application/zip' })],
    configurable: true,
  });
  file.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
  assert.equal(ui.q('input[type=text]', card).value, 'tickets', 'the name without the version');
  ui.click(ui.byText('[data-card=extensions] button', 'Hochladen'));
  await ui.waitFor(
    () => ui.toasts().some((x) => /Erweiterung „Tickets“ 1\.0\.0 hochgeladen \(2 Dateien\)/.test(x)),
    'Meldung',
  );
  await ui.waitFor(() => ui.q('[data-card=extensions] tr[data-extension=tickets]'), 'the new extension');
  const row = ui.q('[data-card=extensions] tr[data-extension=tickets]');
  assert.equal(ui.text(ui.q('[data-package]', row)), 'Lizenz: MIT · Für Camus >=1.0 · Homepage');
  assert.equal(ui.q('[data-package] a', row).getAttribute('href'), 'https://example.org/tickets');
});

test('Languages: upload a language pack as a ZIP; it stands in the list with its coverage and its problems and can be removed again', async (t) => {
  const { server, ui } = await session(t);
  await ui.go('#/extensions');
  await ui.waitFor(() => ui.q('[data-card=languages] tr[data-language=de]'), 'Sprachen');
  const card = ui.q('[data-card=languages]');
  assert.deepEqual(
    ui.qa('tr[data-language]', card).map((row) => row.dataset.language),
    ['en', 'de'],
  );
  assert.match(ui.text(ui.q('tr[data-language=en]', card)), /English en \(eingebaut\).*Die Quelle aller Texte/);
  assert.match(ui.text(ui.q('tr[data-language=de]', card)), /Deutsch de \(eingebaut\).*\d+ von \d+/);

  const file = ui.q('input[type=file]', card);
  const archive = zipOf({
    'fr/language.yaml': 'code: fr\nname: Français\nversion: 1.0.0\nlicense: CC-BY-4.0\n',
    'fr/editorial.yaml': '"Changes": "Modifications"\n"Delete “{name}”?": "Supprimer ?"\n',
    'fr/site.yaml': '"Page not found": "Page introuvable"\n',
  });
  Object.defineProperty(file, 'files', {
    value: [new ui.window.File([archive], 'fr-1.0.0.zip', { type: 'application/zip' })],
    configurable: true,
  });
  file.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
  assert.equal(ui.q('input[aria-label="Sprachkürzel"]', card).value, 'fr', 'the code without the version');
  ui.click(ui.byText('[data-card=languages] button', 'Hochladen'));
  await ui.waitFor(
    () =>
      ui
        .toasts()
        .some((x) =>
          /Sprachpaket „Français“ hochgeladen: 2 von \d+ Texten; ein Eintrag bleibt draußen, siehe die Liste\./.test(x),
        ),
    'Meldung',
  );
  await ui.waitFor(() => ui.q('[data-card=languages] tr[data-language=fr]'), 'the new package');
  const row = ui.q('[data-card=languages] tr[data-language=fr]');
  assert.match(
    ui.text(row),
    /Français fr.*Lizenz: CC-BY-4\.0.*Ein Eintrag bleibt draußen.*2 von \d+.*Datumsangaben wie im Englischen.*1\.0\.0/,
  );
  assert.match(
    ui.q('[data-coverage]', row).getAttribute('title'),
    /^editorial\.yaml: 1 von \d+\n.*site\.yaml: 1 von \d+/s,
  );
  assert.equal(ui.q('a[download]', row).getAttribute('href'), '/_camus/api/languages/fr/template');
  assert.match(ui.text(ui.q('[data-language=de]', ui.q('[data-card=languages]'))), /Deutsch de \(eingebaut\)/);

  ui.click(ui.q('[data-remove=fr]', row));
  await ui.waitFor(() => ui.byText('.dialog footer button', 'Entfernen'), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Entfernen'));
  await ui.waitFor(() => !ui.q('[data-card=languages] tr[data-language=fr]'), 'entfernt');
  const languages = (await server.api('GET', '/languages')).json;
  assert.deepEqual(
    languages.map((language) => language.code),
    ['en', 'de'],
  );
});

test('Settings of the site: choose extensions, that of the theme comes along; Extensions shows the sites and the installed extensions', async (t) => {
  const { server, ui } = await session(t);
  await ui.go('#/extensions');
  await ui.waitFor(() => ui.q('[data-card=sites] tr[data-site=demo]'), 'Sites');
  assert.equal(ui.text(ui.q('.page-head h1')), 'Erweiterungen');
  assert.equal(ui.q('#nav a[aria-current=page]').getAttribute('href'), '#/extensions');
  assert.match(ui.text(ui.q('[data-card=sites] tr[data-site=demo]')), /Camus Default.*Club/);
  assert.match(ui.text(ui.q('[data-card=sites] tr[data-site=blog]')), /Aurora aurora.*Aurora/);
  assert.equal(ui.q('[data-card=sites] tr[data-site=blog] a').getAttribute('href'), '#/edit/sites/blog/_site.yaml');
  const installed = ui.q('[data-card=extensions]');
  assert.match(
    ui.text(ui.q('tr[data-extension=club]', installed)),
    /Club club.*Typen: job, team-member.*Elemente: job-list, team-list.*1\.0\.0.*demo/,
  );
  // Demo gives article and page a sidebar and the related pages (its gallery is the core's now)
  assert.match(
    ui.text(ui.q('tr[data-extension=demo]', installed)),
    /Demo demo.*Ergänzt die Typen: article, page.*1\.0\.0.*demo/,
  );
  // Aurora adds the related pages to article and page, and has a type of its own
  assert.match(
    ui.text(ui.q('tr[data-extension=aurora]', installed)),
    /Typen: home.*Ergänzt die Typen: article, page.*Themes: aurora.*blog/,
  );

  await ui.go('#/edit/sites/demo/_site.yaml');
  await ui.waitFor(() => ui.q('input[data-extension=club]'), 'Erweiterungen');
  const box = (name) => ui.q('input[data-extension=' + name + ']');
  assert.equal(box('club').checked, true);
  assert.equal(box('demo').checked, true);
  assert.equal(box('aurora').checked, false);
  // Untick Club: _site.yaml lists only Demo, and the types of Club are gone from the site.
  ui.check(box('club'), false);
  await saveSite(ui);
  assert.doesNotMatch(server.read('sites/demo/_site.yaml'), /club/);
  const demo = (await server.api('GET', '/sites')).json.find((x) => x.name === 'demo');
  assert.ok(!demo.types.includes('job') && demo.extensions.join(',') === 'demo', demo.types.join(','));
  ui.check(box('club'), true);
  await saveSite(ui);
  assert.match(server.read('sites/demo/_site.yaml'), /extensions:\n\s+- demo\n\s+- club\n/, 'ticked again: at the end');

  // The extension of the theme comes with it: ticked and fixed.
  await ui.go('#/edit/sites/blog/_site.yaml');
  await ui.waitFor(() => ui.q('input[data-extension=aurora]'), 'Erweiterungen');
  assert.equal(box('aurora').checked, true);
  assert.equal(box('aurora').disabled, true);
  assert.match(ui.text(box('aurora').closest('label')), /Aurora \(mit dem Theme\)/);
});

test('Settings of the site: change the theme (settings it does not know are dropped), also without _site.yaml; upload a theme as a ZIP', async (t) => {
  const { server, ui } = await session(t);
  // A site without _site.yaml uses the defaults; its settings open all the same, and saving creates the file.
  server.remove('sites/demo/_site.yaml');
  await ui.go('#/edit/sites/demo/_site.yaml');
  await ui.waitFor(() => ui.q('.setting[data-setting=accent_color]'), 'Einstellungen');
  const sel = ui.q('.site-settings select[aria-label=Theme]');
  assert.equal(sel.value, 'camus-default');
  ui.set(ui.q('input[aria-label="accent_color (Hex)"]'), '#0a6e4f');
  ui.set(sel, 'paper');
  await ui.waitFor(() => ui.q('.setting[data-setting=tagline]'), 'the settings of the new theme');
  assert.equal(
    ui.q('[data-unknown]').dataset.unknown,
    'accent_color',
    'what the new theme does not know is named before saving',
  );
  await saveSite(ui);
  assert.ok(
    ui.toasts().some((x) => /kennt diese Einstellungen nicht: accent_color/.test(x)),
    ui.toasts().join(' | '),
  );
  assert.match(server.read('sites/demo/_site.yaml'), /theme: paper/);
  assert.ok(!/accent_color/.test(server.read('sites/demo/_site.yaml')));
  assert.equal(ui.q('[data-unknown]'), null, 'the form shows what was saved');
  assert.equal((await server.api('GET', '/sites/demo/theme')).json.theme, 'paper');

  // Upload
  await ui.go('#/extensions');
  await ui.waitFor(() => ui.q('input[type=file][accept*=zip]'), 'Erweiterungen');
  const zip = require('node:path').join(server.dir, 'mini.zip');
  const src = require('node:path').join(server.dir, 'mini');
  require('node:fs').mkdirSync(src + '/templates', { recursive: true });
  require('node:fs').writeFileSync(src + '/theme.yaml', 'title: Mini\nversion: 1.2.3\n');
  require('node:fs').writeFileSync(src + '/templates/default.full.gohtml', '<h1>{{.Model.Title}}</h1>');
  try {
    require('node:child_process').execFileSync('python3', ['-m', 'zipfile', '-c', zip, 'theme.yaml', 'templates'], {
      cwd: src,
    });
  } catch {
    return t.skip('python3 nicht verfügbar, um das ZIP zu bauen');
  }
  const fileInput = ui.q('input[type=file][accept*=zip]');
  Object.defineProperty(fileInput, 'files', {
    value: [new ui.window.File([require('node:fs').readFileSync(zip)], 'Mein Mini.zip')],
    configurable: true,
  });
  fileInput.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
  assert.equal(ui.q('input[aria-label="Name des Themes"]').value, 'mein-mini', 'the name is suggested from the file');
  ui.click(ui.byText('button', 'Hochladen'));
  await ui.waitFor(() => ui.toasts().some((x) => /Mini.*1\.2\.3/.test(x)), 'Upload');
  await ui.waitFor(() => ui.byText('td code', 'mein-mini'), 'the theme in the list');
  assert.ok(server.exists('../themes/mein-mini/theme.yaml'));
  // broken theme: rejected with the reason
  require('node:fs').writeFileSync(src + '/templates/default.full.gohtml', '{{ if }}');
  require('node:fs').rmSync(zip);
  require('node:child_process').execFileSync('python3', ['-m', 'zipfile', '-c', zip, 'theme.yaml', 'templates'], {
    cwd: src,
  });
  const fileInput2 = ui.q('input[type=file][accept*=zip]'); // the view was drawn again: new field
  assert.notEqual(fileInput2, fileInput);
  Object.defineProperty(fileInput2, 'files', {
    value: [new ui.window.File([require('node:fs').readFileSync(zip)], 'kaputt.zip')],
    configurable: true,
  });
  ui.set(ui.q('input[aria-label="Name des Themes"]'), 'kaputt');
  ui.click(ui.byText('button', 'Hochladen'));
  await ui.waitFor(
    () =>
      ui.toasts().some((x) => /Theme hochladen: .*invalid theme/i.test(x)) ||
      (ui.dialog() && /theme/i.test(ui.text(ui.dialog()))),
    'Ablehnung',
  );
  assert.ok(!server.exists('../themes/kaputt/theme.yaml'));
});

// ---- Releases and maintenance --------------------------------------------------------------------------

test('Releases: history, changes, put live (rollback) and restore', async (t) => {
  const { server, ui } = await session(t);
  const file = 'sites/demo/news/hello-camus.yaml';
  const v1 = server.read(file);
  const r1 = (await server.api('POST', '/publish', { message: 'Eins' })).json.id;
  server.write(file, v1.replace('Hello Camus', 'Zweite Fassung'));
  const r2 = (await server.api('POST', '/publish', { message: 'Zwei' })).json.id;
  await ui.go('#/releases');
  await ui.waitFor(() => ui.qa('table.releases tbody tr').length === 2, 'zwei Releases');
  const row = (id) => ui.q('tr[data-id="' + id + '"]');
  assert.match(ui.text(row(r2)), /live/);
  assert.match(ui.text(row(r1)), /war live/);
  assert.match(ui.text(row(r2)), /Zwei/);
  // the state first, the id below it, as the one that names the release (the time beside it says when)
  const cell = row(r1).children[1];
  assert.equal(ui.text(cell.firstElementChild), 'war live');
  assert.equal(ui.text(ui.q('.release-id', cell)), r1.slice(0, 22));
  assert.equal(ui.q('.release-id', cell).title, r1);
  assert.equal(ui.qa('.timeline li').length, 2);

  ui.click(ui.byText('button', 'Änderungen', row(r2)));
  await ui.waitFor(() => ui.dialog() && /hello-camus/.test(ui.text(ui.dialog())), 'the changes of release 2');
  assert.match(ui.text(ui.dialog()), /1 geändert/);
  assert.match(ui.text(ui.dialog()), /Zweite Fassung/);
  ui.key(ui.doc, 'Escape');

  // Rollback to release 1
  assert.equal(ui.byText('button', 'Live schalten', row(r2)), undefined, 'the active release has no switch');
  ui.click(ui.byText('button', 'Live schalten', row(r1)));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog button', 'Live schalten'), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Live schalten'));
  await ui.waitFor(async () => {
    const a = (await server.api('GET', '/activations')).json;
    return a[a.length - 1].release_id === r1;
  }, 'Rollback');
  await ui.waitFor(
    () => row(r1) && row(r1).classList.contains('live') && !row(r2).classList.contains('live'),
    'shown: r1 is live now',
  );
  assert.equal(ui.qa('.timeline li').length, 3);
  assert.match(ui.text(ui.q('.timeline li')), /Aus der Oberfläche/, 'the newest entry first, with its reason');

  // Restore: overwrites files in the working tree with the state of release 1
  assert.match(server.read(file), /Zweite Fassung/);
  ui.click(ui.byText('button', 'Wiederherstellen', row(r1)));
  await ui.waitFor(() => ui.dialog() && /überschrieben/.test(ui.text(ui.dialog())), 'Warnung');
  ui.click(ui.byText('.dialog footer button', 'Wiederherstellen'));
  await ui.waitFor(() => server.read(file) === v1, 'wiederhergestellt');
  await ui.waitFor(() => ui.toasts().some((x) => /wiederhergestellt/.test(x)), 'Meldung');
});

// A live server as the editorial server tells it of a release (live.notify): it answers that it serves what it was
// told of, or, while it lags, the release it served before.
async function fakeLiveServer(t, replica) {
  const live = { lagging: false, serving: 'r0-before' };
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (d) => (body += d));
    req.on('end', () => {
      if (req.headers.authorization !== 'Bearer n0tice') {
        res.statusCode = 401;
        res.end();
        return;
      }
      if (req.method === 'POST' && !live.lagging) live.serving = JSON.parse(body).release;
      res.setHeader('Content-Type', 'application/json');
      res.end(JSON.stringify({ release: live.serving, replica }));
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  t.after(() => server.close());
  live.url = `http://127.0.0.1:${server.address().port}`;
  return live;
}

test('Releases: how many live servers serve the release that went live', async (t) => {
  const first = await fakeLiveServer(t, 'live-a');
  const second = await fakeLiveServer(t, 'live-b');
  second.lagging = true;
  const { server, ui } = await session(t, {
    env: { CAMUS_UI_NOTIFY: 'n0tice' },
    config: `live:\n  notify: {servers: ["${first.url}", "${second.url}"], token_env: CAMUS_UI_NOTIFY, timeout: 500ms}\n`,
  });
  const told = async (release) => {
    let answer;
    await ui.waitFor(async () => {
      answer = (await server.api('GET', '/live-servers')).json;
      return answer && answer.release === release && answer.servers.every((s) => s.release);
    }, 'the live servers are notified');
    return answer;
  };
  const r1 = (await server.api('POST', '/publish', { message: 'Eins' })).json.id;
  assert.equal((await told(r1)).served, false);
  await ui.go('#/releases');
  const banner = () => ui.q('[data-live-servers]');
  await ui.waitFor(() => banner(), 'the box of the live servers');
  assert.equal(banner().dataset.liveServers, 'behind');
  assert.ok(banner().classList.contains('warn'), 'one lags behind: a warning');
  assert.match(ui.text(banner()), new RegExp('1 von 2 Live-Servern liefern ' + r1.slice(0, 22) + ' aus'));
  assert.match(ui.text(banner()), /\(live-b\): liefert r0-before aus/);
  assert.doesNotMatch(ui.text(banner()), /live-a/, 'only the one that lags behind');

  second.lagging = false;
  const file = 'sites/demo/news/hello-camus.yaml';
  server.write(file, server.read(file).replace('Hello Camus', 'Zweite Fassung'));
  const r2 = (await server.api('POST', '/publish', { message: 'Zwei' })).json.id;
  assert.equal((await told(r2)).served, true);
  await ui.go('#/changes');
  await ui.go('#/releases');
  await ui.waitFor(() => banner() && banner().dataset.liveServers === 'served', 'beide liefern es aus');
  assert.ok(!banner().classList.contains('warn'));
  assert.match(ui.text(banner()), new RegExp('2 von 2 Live-Servern liefern ' + r2.slice(0, 22) + ' aus'));
  assert.equal(ui.qa('li', banner()).length, 0);
});

test('Maintenance: dry run of the garbage collection (administrators only)', async (t) => {
  const { server, ui } = await session(t);
  await server.api('POST', '/publish', {});
  await ui.go('#/maintenance');
  await ui.waitFor(() => ui.byText('button', 'Prüfen'), 'Wartung');
  ui.click(ui.byText('button', 'Prüfen'));
  await ui.waitFor(
    () =>
      /Trockenlauf/.test(ui.text(ui.q('[data-view=maintenance]'))) &&
      /Releases bleiben/.test(ui.text(ui.q('[data-view=maintenance]'))),
    'Ergebnis',
  );
  assert.match(ui.text(ui.q('[data-view=maintenance]')), /1 Releases bleiben/);
  assert.equal(ui.byText('button', 'Jetzt ausführen'), undefined, 'nothing to delete: no button to run it');
});

test('Maintenance: without admin there is only a note', async (t) => {
  const { ui } = await session(t, { roles: ['editor', 'publisher'] });
  await ui.go('#/maintenance');
  await ui.waitFor(() => ui.q('[data-view=maintenance] .empty'), 'Hinweis');
  assert.match(ui.text(ui.q('[data-view=maintenance]')), /Rolle „admin“/);
});

test('Navigation: an unknown address shows help, the site choice changes the view', async (t) => {
  const { ui } = await session(t);
  await ui.go('#/gibt-es-nicht');
  await ui.waitFor(() => ui.q('[data-view=unknown]'), 'Hinweis');
  assert.match(ui.text(ui.q('[data-view=unknown]')), /gibt es nicht/);
  await ui.go('#/content/demo');
  await ui.waitFor(() => ui.q('[data-view=content]'), 'Inhalte');
  ui.set(ui.q('#site-select'), 'blog');
  await ui.waitFor(() => ui.window.location.hash === '#/content/blog', 'Site gewechselt');
  await ui.waitFor(
    () => /^Camus Journal/.test(ui.text(ui.q('.breadcrumbs'))),
    'the path shows the title of the new site',
  );
  assert.equal(ui.window.sessionStorage.getItem('camus.site'), 'blog');
});

test('Navigation: the site choice follows the editor, a change there leads to the content of the new site', async (t) => {
  const { ui } = await session(t, { confirm: false });
  await ui.go('#/content/demo');
  await ui.waitFor(() => ui.q('[data-view=content]'), 'Inhalte');
  // a page of another site (as opened from the changes): the selector names its site, the way back leads there
  await openEditor(ui, '/sites/blog/about.yaml');
  assert.equal(ui.q('#site-select').value, 'blog');
  assert.equal(ui.window.sessionStorage.getItem('camus.site'), 'blog');
  assert.equal(ui.q('.editor-head .breadcrumbs a').getAttribute('href'), '#/content/blog');
  // changes that cannot go into the draft (YAML that is no page): a "no" keeps the editor and the site
  ui.click(ui.byText('.tab', 'YAML'));
  await ui.waitFor(() => ui.q('textarea.yaml'), 'YAML-Modus');
  ui.set(ui.q('textarea.yaml'), 'title: ohne type\n');
  await ui.waitFor(() => status(ui) === 'Noch nicht im Entwurf', 'not in the draft');
  ui.set(ui.q('#site-select'), 'demo');
  assert.equal(ui.state.confirms.length, 1);
  assert.match(ui.state.confirms[0], /ungespeicherte/i);
  await ui.go(ui.window.location.hash);
  assert.equal(ui.window.location.hash, '#/edit/sites/blog/about.yaml', 'stays in the editor');
  assert.equal(ui.q('#site-select').value, 'blog');
  assert.equal(ui.window.sessionStorage.getItem('camus.site'), 'blog');
  // a "yes" leaves the page for the content of the chosen site, asked only once
  ui.state.confirmAnswer = true;
  ui.set(ui.q('#site-select'), 'demo');
  await ui.waitFor(() => ui.window.location.hash === '#/content/demo', 'the content of the new site');
  await ui.waitFor(() => /demo/.test(ui.text(ui.q('[data-view=content] .breadcrumbs'))), 'the path shows the new site');
  assert.equal(ui.state.confirms.length, 2);
  assert.equal(ui.window.sessionStorage.getItem('camus.site'), 'demo');
  // back in the history: the selector follows the address again
  await ui.go('#/content/blog');
  await ui.waitFor(
    () => /^Camus Journal/.test(ui.text(ui.q('[data-view=content] .breadcrumbs'))),
    'the content of the blog',
  );
  assert.equal(ui.q('#site-select').value, 'blog');
});

// ---- Direct editing in the page ---------------------------------------------------------------

const FIXTURE = `# Redaktionshinweis: nicht löschen
type: article   # Typ
title: Direkt bearbeiten    # Titel
meta:
  date: "2026-10-09"
fields:
  teaser: Ein kurzer Teaser
  # Der eigentliche Text:
  body: |
    Erster Absatz mit etwas Text.

    ## Eine Überschrift

    > Ein Zitat

    - Punkt eins
    - Punkt zwei

    \\- kein Listenpunkt, nur Text
  image: ref:/media/hero.jpg
`;

// Opens the page the way an editor calls it on the editorial server: at its normal address,
// without a switch, without a cookie, without the editorial UI.
async function editPage(t, files, publicPath) {
  const server = await startServer({ files });
  const ui = await openUI(server, '', { url: publicPath || '/posts/direkt', ready: '.camus-bar' });
  ui.doc.addEventListener('camus:saved', (e) => e.preventDefault()); // jsdom cannot reload the page
  ui.closeAfter(t, { server });
  return { server, ui };
}
const blocksOf = (ui) =>
  ui
    .qa('.camus-blocks > [data-camus-block]')
    .map((b) => [
      b.dataset.camusBlock,
      b.dataset.camusBlock === 'ul' || b.dataset.camusBlock === 'ol'
        ? ui.qa('[data-camus-item]', b).map((l) => l.textContent)
        : b.textContent,
    ]);
// Freshly rendered by the server (Go parser + theme), independent of the editor:
async function renderedBlocks(server, publicPath) {
  const html = await (await fetch(server.base + '/_camus/preview/blog' + (publicPath || '/posts/direkt'))).text();
  const { JSDOM } = require('jsdom');
  const doc = new JSDOM(html).window.document;
  return [...doc.querySelectorAll('.prose > *')].map((b) => {
    const k = { P: 'p', H2: 'h2', H3: 'h3', BLOCKQUOTE: 'quote', UL: 'ul', OL: 'ol' }[b.tagName];
    return [k, k === 'ul' || k === 'ol' ? [...b.querySelectorAll('li')].map((l) => l.textContent) : b.textContent];
  });
}

test('Editing in the page: marked fields become editable, the bar shows the state', async (t) => {
  const { ui } = await editPage(t, { 'sites/blog/posts/direkt.yaml': FIXTURE });
  assert.equal(ui.q('h1').getAttribute('contenteditable') !== null, true);
  assert.deepEqual(
    [...ui.qa('[data-camus-field]')].map((e) => e.dataset.camusField + ':' + e.dataset.camusKind),
    // the tags, the author and the related pages the article does not have: each empty, a place to add them
    [
      'meta.tags:value',
      'title:text',
      'fields.teaser:text',
      'meta.author:value',
      'meta.date:datetime',
      'fields.image:image',
      'fields.body:blocks',
      'fields.related:references',
    ],
  );
  assert.deepEqual(blocksOf(ui), [
    ['p', 'Erster Absatz mit etwas Text.'],
    ['h2', 'Eine Überschrift'],
    ['quote', 'Ein Zitat'],
    ['ul', ['Punkt eins', 'Punkt zwei']],
    ['p', '- kein Listenpunkt, nur Text'],
  ]);
  assert.match(ui.text(ui.q('.camus-bar')), /Keine Änderungen/);
  assert.ok(ui.q('.camus-bar [data-act=save]').disabled, 'nichts zu speichern');
  assert.ok(ui.q('.camus-add [data-act=add-block]'), '"Add block"');
  assert.equal(ui.q('figure').getAttribute('role'), 'button');
});

test('Editing in the page: saving a text changes only that line, comments stay', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/direkt.yaml': FIXTURE });
  const h1 = ui.q('h1');
  ui.type(h1, 'Neuer Titel: mit Doppelpunkt');
  assert.match(ui.text(ui.q('.camus-bar')), /1 ungespeicherte Änderung/);
  const enter = new ui.window.KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true });
  h1.dispatchEvent(enter);
  assert.ok(enter.defaultPrevented, 'Enter puts no line break into a heading');
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(() => /^Gespeichert/.test(ui.text(ui.q('.camus-bar .camus-status'))), 'saved');
  assert.equal(
    server.read('sites/blog/posts/direkt.yaml'),
    FIXTURE.replace('title: Direkt bearbeiten    # Titel', 'title: "Neuer Titel: mit Doppelpunkt"    # Titel'),
    'exactly one line is different, comments and indentation stay',
  );
  assert.ok(ui.q('.camus-bar [data-act=save]').disabled);
  // the second save on the new version goes through without a conflict
  ui.type(ui.q('[data-camus-field="fields.teaser"]'), 'Neuer Teaser');
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(() => /teaser: Neuer Teaser/.test(server.read('sites/blog/posts/direkt.yaml')), 'zweites Speichern');
  assert.match(server.read('sites/blog/posts/direkt.yaml'), /# Der eigentliche Text:\n  body: \|/);
});

test('Block editor: Enter splits, shortcuts convert, the toolbar moves and deletes', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/direkt.yaml': FIXTURE });
  const first = () => ui.q('.camus-blocks > p');
  // Enter splits the paragraph at the caret
  first().focus();
  ui.caret(first(), 7);
  ui.key(first(), 'Enter');
  assert.deepEqual(blocksOf(ui).slice(0, 3), [
    ['p', 'Erster '],
    ['p', 'Absatz mit etwas Text.'],
    ['h2', 'Eine Überschrift'],
  ]);
  // Shortcut: "## " at the start of a paragraph turns it into a heading
  const second = ui.qa('.camus-blocks > p')[1];
  second.focus();
  ui.type(second, '### Neue Unterüberschrift');
  assert.deepEqual(blocksOf(ui)[1], ['h3', 'Neue Unterüberschrift']);
  // toolbar: convert into a quote, move down
  const h3 = ui.q('.camus-blocks > h3');
  h3.focus();
  ui.click(ui.qa('.camus-tools button').find((b) => b.title === 'Zitat'));
  assert.deepEqual(blocksOf(ui)[1], ['quote', 'Neue Unterüberschrift']);
  ui.click(ui.qa('.camus-tools button').find((b) => b.title === 'Nach unten'));
  assert.deepEqual(blocksOf(ui).slice(1, 3), [
    ['h2', 'Eine Überschrift'],
    ['quote', 'Neue Unterüberschrift'],
  ]);
  ui.click(ui.qa('.camus-tools button').find((b) => b.title === 'Block löschen'));
  assert.deepEqual(blocksOf(ui).slice(0, 3), [
    ['p', 'Erster '],
    ['h2', 'Eine Überschrift'],
    ['quote', 'Ein Zitat'],
  ]);
  // List: Enter in an item, an empty item ends the list
  const li = ui.qa('.camus-blocks [data-camus-item]')[1];
  li.focus();
  ui.caret(li, li.textContent.length);
  ui.key(li, 'Enter');
  assert.equal(ui.qa('.camus-blocks ul > li').length, 3);
  const empty = ui.qa('.camus-blocks ul > li > [data-camus-item]')[2];
  empty.focus();
  ui.key(empty, 'Enter');
  assert.deepEqual(blocksOf(ui).slice(3, 5), [
    ['ul', ['Punkt eins', 'Punkt zwei']],
    ['p', ''],
  ]);
  // Backspace at the start: the heading first becomes a paragraph, then is joined with its predecessor
  const h2 = ui.q('.camus-blocks > h2');
  h2.focus();
  ui.caret(h2, 0);
  ui.key(h2, 'Backspace');
  assert.deepEqual(blocksOf(ui)[1], ['p', 'Eine Überschrift']);
  const p2 = ui.qa('.camus-blocks > p')[1];
  p2.focus();
  ui.caret(p2, 0);
  ui.key(p2, 'Backspace');
  assert.deepEqual(blocksOf(ui)[0], ['p', 'Erster Eine Überschrift']);

  // Save and cross-check: the server (Go parser + theme) renders exactly these blocks
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(() => /^Gespeichert/.test(ui.text(ui.q('.camus-bar .camus-status'))), 'saved');
  const expected = [
    ['p', 'Erster Eine Überschrift'],
    ['quote', 'Ein Zitat'],
    ['ul', ['Punkt eins', 'Punkt zwei']],
    ['p', '- kein Listenpunkt, nur Text'],
  ];
  assert.deepEqual(
    blocksOf(ui).filter(([, v]) => v !== ''),
    expected,
  );
  assert.deepEqual(await renderedBlocks(server), expected, 'the editor and the Go parser agree');
  assert.match(
    server.read('sites/blog/posts/direkt.yaml'),
    /\n    \\- kein Listenpunkt, nur Text\n/,
    'the protecting backslash is kept',
  );
  assert.match(server.read('sites/blog/posts/direkt.yaml'), /# Der eigentliche Text:/);
});

test('Block editor: pasting several paragraphs makes several blocks, text stays text', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/direkt.yaml': FIXTURE });
  const last = ui.qa('.camus-blocks > p').at(-1);
  last.focus();
  ui.caret(last, last.textContent.length);
  const e = ui.paste(last, 'Neu eins\n\n## Neu zwei\n\n- a\n- b\n\n<img src=x onerror=window.hacked=1>');
  assert.ok(e.defaultPrevented, 'the clipboard is never pasted as HTML');
  assert.deepEqual(blocksOf(ui).slice(5), [
    ['p', 'Neu eins'],
    ['h2', 'Neu zwei'],
    ['ul', ['a', 'b']],
    ['p', '<img src=x onerror=window.hacked=1>'],
  ]);
  assert.equal(ui.q('img[src="x"]'), null);
  assert.equal(ui.window.hacked, undefined);
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(() => /^Gespeichert/.test(ui.text(ui.q('.camus-bar .camus-status'))), 'saved');
  assert.deepEqual((await renderedBlocks(server)).slice(5), [
    ['p', 'Neu eins'],
    ['h2', 'Neu zwei'],
    ['ul', ['a', 'b']],
    ['p', '<img src=x onerror=window.hacked=1>'],
  ]);
  const html = await (await fetch(server.base + '/_camus/preview/blog/posts/direkt')).text();
  assert.ok(!html.includes('<img src=x'), 'in the HTML served it stays escaped text as well');
});

test('Block editor: "Add block" stands in the element of the text, after the last block, and opens a menu of the kinds', async (t) => {
  // Beside the text (as a sibling) it would not have its width and indent: in Aurora (".wrap.narrow") it began at the
  // edge of the window.
  const { ui } = await editPage(t, { 'sites/blog/posts/direkt.yaml': FIXTURE });
  const text = ui.q('[data-camus-field="fields.body"]');
  const add = ui.q('.camus-add');
  assert.equal(add.parentElement, text, 'in the element of the text');
  assert.equal(text.lastElementChild, add, 'after the last block');
  assert.ok(
    text.classList.contains('wrap') && text.classList.contains('narrow'),
    'whose classes set the width and the indent (Aurora)',
  );
  // One button, as "Add element": its menu has the kinds, the arrow keys go through them, Escape closes it
  const button = ui.q('button[data-act=add-block]', add);
  assert.deepEqual(
    ui.qa('button', add).map((b) => ui.text(b)),
    ['Block hinzufügen'],
  );
  assert.equal(button.getAttribute('aria-expanded'), 'false');
  assert.equal(ui.q('.camus-blockmenu'), null, 'no menu before the click');
  ui.click(button);
  const kinds = () => ui.qa('.camus-blockmenu [role=menuitem]');
  assert.deepEqual(
    kinds().map((b) => b.lastChild.textContent),
    ['Absatz', 'Überschrift', 'Unterüberschrift', 'Zitat', 'Liste', 'Nummerierte Liste', 'Tabelle'],
  );
  assert.equal(button.getAttribute('aria-expanded'), 'true');
  assert.equal(ui.doc.activeElement, kinds()[0]);
  ui.key(kinds()[0], 'ArrowUp');
  assert.equal(ui.doc.activeElement, kinds().at(-1), 'from the first to the last');
  ui.key(ui.doc.activeElement, 'Escape');
  assert.equal(ui.q('.camus-blockmenu'), null);
  assert.equal(ui.doc.activeElement, button);
  assert.equal(button.getAttribute('aria-expanded'), 'false');
  // a second click closes it again
  ui.click(button);
  ui.click(button);
  assert.equal(ui.q('.camus-blockmenu'), null);
  // New blocks come before the bar; the bar itself is no block.
  ui.addBlock('Zitat');
  assert.equal(ui.q('.camus-blockmenu'), null, 'the menu closes with the choice');
  assert.equal(text.lastElementChild, add);
  assert.equal(add.previousElementSibling.dataset.camusBlock, 'quote');
  // The last block cannot be moved behind the bar, and deleting does not jump into the bar.
  const quote = add.previousElementSibling;
  quote.focus();
  ui.click(ui.q('.camus-tools button[title="Nach unten"]'));
  assert.equal(text.lastElementChild, add, 'the bar stays at the end');
  ui.click(ui.q('.camus-tools button[title="Block löschen"]'));
  assert.equal(text.lastElementChild, add);
  assert.ok(
    ui.window.document.activeElement !== add && !add.contains(ui.window.document.activeElement),
    'the focus goes into a block',
  );
  assert.ok(!blocksOf(ui).some(([kind]) => kind === undefined), 'only blocks count');
});

test('Block editor: "+ Block" adds blocks, an empty text gets a paragraph', async (t) => {
  const { server, ui } = await editPage(
    t,
    { 'sites/blog/posts/leer.yaml': 'type: page\ntitle: Leer\n' },
    '/posts/leer',
  );
  assert.deepEqual(blocksOf(ui), [['p', '']], 'an empty paragraph to begin with');
  await ui.waitFor(
    () => ui.q('.camus-blocks > p').dataset.camusPlaceholder === 'Text schreiben …',
    'the placeholder, translated by the theme',
  );
  assert.ok(ui.q('.camus-bar [data-act=save]').disabled, 'an empty paragraph does not count as a change');
  ui.addBlock('Überschrift');
  ui.type(ui.q('.camus-blocks > h2'), 'Titel');
  ui.addBlock('Liste');
  ui.type(ui.q('.camus-blocks [data-camus-item]'), 'eins');
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(() => /^Gespeichert/.test(ui.text(ui.q('.camus-bar .camus-status'))), 'saved');
  assert.equal(
    server.read('sites/blog/posts/leer.yaml'),
    'type: page\ntitle: Leer\nfields:\n  body: |-\n    ## Titel\n\n    - eins\n',
    'the missing section "fields" is created',
  );
  assert.deepEqual(await renderedBlocks(server, '/posts/leer'), [
    ['h2', 'Titel'],
    ['ul', ['eins']],
  ]);
});

test('Editing in the page: empty fields show a placeholder and are created when saved', async (t) => {
  const { server, ui } = await editPage(
    t,
    { 'sites/blog/posts/ohne.yaml': 'type: article   # ohne Teaser\ntitle: Ohne\nfields:\n  body: Text\n' },
    '/posts/ohne',
  );
  const teaser = ui.q('[data-camus-field="fields.teaser"]');
  assert.ok(teaser, 'the placeholder of the theme is there');
  await ui.waitFor(
    () => teaser.dataset.camusPlaceholder === 'Kurzbeschreibung hinzufügen …',
    'the placeholder, translated by the theme',
  );
  ui.type(teaser, 'Neu dazu');
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(() => /^Gespeichert/.test(ui.text(ui.q('.camus-bar .camus-status'))), 'saved');
  assert.equal(
    server.read('sites/blog/posts/ohne.yaml'),
    'type: article   # ohne Teaser\ntitle: Ohne\nfields:\n  body: Text\n  teaser: Neu dazu\n',
  );
});

test('Editing in the page: choosing another image (in a picker of its own in the page) shows it in the form of the image and saves the reference', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/direkt.yaml': FIXTURE });
  assert.ok(ui.q('figure img'));
  ui.click(ui.q('figure'));
  const form = await ui.waitFor(() => ui.q('.camus-overlay form.camus-settings'), 'the form of the image');
  const before = ui.q('.camus-imagefield img', form).getAttribute('src');
  ui.click(ui.q('[data-act=pick-image]', form));
  await ui.waitFor(() => ui.qa('.camus-pick').length > 0, 'Medienauswahl');
  const names = ui
    .qa('.camus-pick')
    .map((b) => b.title)
    .sort();
  assert.deepEqual(names, blogMediaPaths(), 'only images of the site');
  assert.match(
    ui.q('.camus-pick img').getAttribute('src'),
    /^\/_camus\/preview\/blog\/media\//,
    'thumbnails come from the editorial server',
  );
  // Search, then cancel: nothing changes
  ui.set(ui.q('.camus-search'), 'hero');
  await ui.waitFor(() => ui.qa('.camus-pick').length === 1, 'the search (once the typing pauses)');
  assert.deepEqual(
    ui.qa('.camus-pick').map((b) => b.title),
    ['/media/hero.jpg'],
  );
  ui.key(ui.q('.camus-search'), 'Escape');
  assert.equal(ui.q('.camus-search'), null);
  assert.equal(ui.q('.camus-imagefield img', form).getAttribute('src'), before, 'the form as it was');
  // choose
  ui.click(ui.q('[data-act=pick-image]', form));
  await ui.waitFor(() => ui.qa('.camus-pick').length > 0, 'Medienauswahl');
  ui.click(ui.qa('.camus-pick').find((b) => b.title === '/media/cover-hello.svg'));
  await ui.waitFor(() => /cover-hello\.svg/.test(ui.q('.camus-imagefield img', form).getAttribute('src')), 'shown');
  assert.match(ui.text(ui.q('.camus-bar')), /Keine Änderungen/, 'nothing in the draft before “Übernehmen”');
  ui.click(ui.byText('.camus-row button', 'Übernehmen', form));
  await ui.waitFor(() => ui.state.navigations.length > 0, 'in the draft, and the page shows it');
  const { json } = await server.api('GET', '/models/sites/blog/posts/direkt.yaml?draft=1');
  assert.match(json.yaml, /image: ref:\/media\/cover-hello\.svg/);
  assert.equal(server.read('sites/blog/posts/direkt.yaml'), FIXTURE, 'the page itself stays until it is saved');
});

test('Editing in the page: a conflict is noticed; the change of the other person to another field is kept', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/direkt.yaml': FIXTURE });
  const file = 'sites/blog/posts/direkt.yaml';
  server.write(file, server.read(file).replace('teaser: Ein kurzer Teaser', 'teaser: Von jemand anderem'));
  ui.type(ui.q('h1'), 'Mein Titel');
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(() => ui.q('.camus-dialog') && /schneller/.test(ui.text(ui.q('.camus-dialog'))), 'Konfliktdialog');
  assert.doesNotMatch(server.read(file), /Mein Titel/, 'nothing overwritten yet');
  ui.click(ui.byText('.camus-dialog button', 'Meine Änderungen behalten'));
  await ui.waitFor(() => /title: Mein Titel/.test(server.read(file)), 'saved');
  assert.match(server.read(file), /teaser: Von jemand anderem/, 'only the edited field is written, not the whole file');
});

test('Editing in the page: flow notation is written anew, and that is said openly', async (t) => {
  const { server, ui } = await editPage(
    t,
    { 'sites/blog/posts/flow.yaml': '# Kommentar\ntype: page\ntitle: Flow\nfields: {body: "Text"}\n' },
    '/posts/flow',
  );
  ui.type(ui.q('[data-camus-field="title"]'), 'Neu');
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(() => /title: Neu/.test(server.read('sites/blog/posts/flow.yaml')), 'saved');
  assert.match(
    server.read('sites/blog/posts/flow.yaml'),
    /# Kommentar/,
    'the title stands in the block part: the comment stays',
  );
  ui.type(ui.q('[data-camus-field="fields.body"] > p'), 'Neuer Text'); // type in the paragraph of the block editor
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(
    () => ui.qa('.camus-toast.error').some((x) => /Kommentare/.test(x.textContent)),
    'the note on lost comments',
  );
  // the note may come before the save is written, on a slow computer
  await ui.waitFor(() => /Neuer Text/.test(server.read('sites/blog/posts/flow.yaml')), 'the new text saved');
});

test('Editing in the page: what is typed while it saves goes into a new draft after the save, without a conflict', async (t) => {
  const file = 'sites/blog/posts/direkt.yaml';
  const server = await startServer({ files: { [file]: FIXTURE } });
  const ui = await openUI(server, '', { url: '/posts/direkt', ready: '.camus-bar' });
  ui.closeAfter(t, { server });
  // the answer to the save comes late, as from a busy server
  const through = ui.window.fetch;
  let saving = false;
  let release;
  const answered = new Promise((resolve) => {
    release = resolve;
  });
  ui.window.fetch = async (url, init) => {
    const res = await through(url, init);
    if (String(url).endsWith('/drafts/save')) {
      saving = true;
      await answered;
    }
    return res;
  };
  ui.type(ui.q('h1'), 'Saved title');
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(() => saving, 'the save on its way');
  const teaser = ui.q('[data-camus-field="fields.teaser"]');
  ui.type(teaser, 'Typed while saving');
  teaser.dispatchEvent(new ui.window.FocusEvent('blur')); // leaving the field sends its text into the draft at once
  await sleep(300); // time enough for it to go on the version the save replaces
  release();
  await ui.waitFor(() => ui.state.navigations.length > 0, 'the page shown anew');
  assert.equal(ui.q('.camus-overlay'), null, 'no conflict with oneself');
  assert.match(server.read(file), /\ntitle: Saved title    # Titel\n/, 'the page saved');
  const draft = (await server.api('GET', '/models/' + file + '?draft=1')).json;
  assert.equal(draft.draft, true, 'a new draft');
  assert.match(
    draft.yaml,
    /teaser: Typed while saving/,
    'with what was typed meanwhile, before the page is shown anew',
  );
});

test('Editing in the page: Discard asks first; whoever leaves the page keeps the typed text in the draft', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/direkt.yaml': FIXTURE });
  assert.equal(ui.barItem('discard').disabled, true, 'without changes nothing to discard');
  ui.type(ui.q('h1'), 'Geändert');
  assert.equal(ui.barItem('discard').disabled, false);
  ui.click(ui.barItem('discard'));
  await ui.waitFor(
    () => ui.q('.camus-dialog') && /Änderungen verwerfen\?/.test(ui.text(ui.q('.camus-dialog'))),
    'the question',
  );
  ui.click(ui.byText('.camus-dialog button', 'Abbrechen'));
  assert.equal(ui.q('.camus-dialog'), null);
  assert.match(ui.text(ui.q('.camus-bar')), /1 ungespeicherte/);

  // a jump inside the page (the skip link) leaves nothing behind: no draft for that
  const skip = ui.q('a.skip[href^="#"]');
  const jump = new ui.window.MouseEvent('click', { bubbles: true, cancelable: true });
  skip.dispatchEvent(jump);
  assert.ok(!jump.defaultPrevented, 'the jump in the page stays what it is');

  // following a link: the text goes into the draft first, then the question what becomes of it; "Stay" stays
  const link = ui.q('header a[href^="/"], nav a[href^="/"]');
  const follow = () => {
    const ev = new ui.window.MouseEvent('click', { bubbles: true, cancelable: true });
    link.dispatchEvent(ev);
    return ev;
  };
  assert.ok(follow().defaultPrevented, 'the link waits until the text is in the draft');
  const question = () => ui.q('.camus-dialog') && /Entwurf behalten\?/.test(ui.text(ui.q('.camus-dialog')));
  await ui.waitFor(question, 'the question');
  assert.equal(server.read('sites/blog/posts/direkt.yaml'), FIXTURE, 'the page itself stays as it is');
  const draft = await server.api('GET', '/models/sites/blog/posts/direkt.yaml?draft=1');
  assert.equal(draft.json.draft, true);
  assert.match(draft.json.yaml, /\ntitle: Geändert    # Titel\n/, 'the text is in the draft, comments stay');
  ui.click(ui.byText('.camus-dialog button', 'Bleiben'));
  assert.equal(ui.state.navigations.length, 0, 'geblieben');
  // "Keep draft": on to the link, the draft waits
  follow();
  await ui.waitFor(question, 'the question');
  ui.click(ui.byText('.camus-dialog button', 'Entwurf behalten'));
  await ui.waitFor(() => ui.state.navigations.length > 0, 'then it goes on');
  assert.equal(
    (await server.api('GET', '/models/sites/blog/posts/direkt.yaml?draft=1')).json.draft,
    true,
    'the draft waits',
  );
});

test('Editing in the page: whoever leaves the page with "Discard draft" leaves it as it was', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/direkt.yaml': FIXTURE });
  ui.type(ui.q('h1'), 'Weg damit');
  ui.q('header a[href^="/"], nav a[href^="/"]').dispatchEvent(
    new ui.window.MouseEvent('click', { bubbles: true, cancelable: true }),
  );
  await ui.waitFor(
    () => ui.q('.camus-dialog') && /Entwurf behalten\?/.test(ui.text(ui.q('.camus-dialog'))),
    'the question',
  );
  ui.click(ui.byText('.camus-dialog button', 'Entwurf verwerfen'));
  await ui.waitFor(() => ui.state.navigations.length > 0, 'then it goes on');
  assert.equal(
    (await server.api('GET', '/models/sites/blog/posts/direkt.yaml?draft=1')).json.draft,
    undefined,
    'no draft',
  );
  assert.equal(server.read('sites/blog/posts/direkt.yaml'), FIXTURE);
});

test('Editing in the page: Undo and Redo go back and forth through the changes of the draft', async (t) => {
  const file = 'sites/blog/posts/direkt.yaml';
  const { server, ui } = await editPage(t, { [file]: FIXTURE });
  const draft = async () => (await server.api('GET', '/models/' + file + '?draft=1')).json;
  const button = (page, label) => page.q('.camus-bar button[aria-label="' + label + '"]');
  assert.equal(button(ui, 'Rückgängig').disabled, true, 'nothing to undo');
  assert.equal(button(ui, 'Wiederholen').disabled, true, 'nothing to do again');
  ui.type(ui.q('h1'), 'Geändert');
  assert.equal(button(ui, 'Rückgängig').disabled, false, 'the typed text can be undone');
  // Ctrl+Z in a field of the page: the text goes into the draft as a change, which is undone at once
  const key = new ui.window.KeyboardEvent('keydown', { key: 'z', ctrlKey: true, bubbles: true, cancelable: true });
  ui.q('h1').dispatchEvent(key);
  assert.ok(key.defaultPrevented, 'the editor undoes, not the browser');
  await ui.waitFor(() => ui.state.navigations.length > 0, 'the page shown anew');
  assert.equal((await draft()).draft, undefined, 'the only change undone: no draft any more');
  assert.equal(server.read(file), FIXTURE);

  // the page shown anew can do the change again, and undo it once more
  const again = await openUI(server, '', { url: '/posts/direkt', ready: '.camus-bar' });
  t.after(() => again.close());
  assert.equal(button(again, 'Rückgängig').disabled, true);
  assert.equal(button(again, 'Wiederholen').disabled, false);
  again.click(button(again, 'Wiederholen'));
  await again.waitFor(() => again.state.navigations.length > 0, 'the page shown anew');
  const done = await draft();
  assert.equal(done.draft, true, 'the draft begins again');
  assert.match(done.yaml, /\ntitle: Geändert    # Titel\n/, 'with the change, comments and all');
  const third = await openUI(server, '', { url: '/posts/direkt', ready: '.camus-bar' });
  t.after(() => third.close());
  assert.equal(button(third, 'Rückgängig').disabled, false);
  assert.equal(button(third, 'Wiederholen').disabled, true);
  // the steps end with the draft: whoever discards it has nothing left to undo
  assert.equal((await server.api('POST', '/drafts/discard', { path: '/' + file })).status, 200);
  assert.equal(
    (await server.api('POST', '/drafts/redo', { path: '/' + file, version: '' })).json.nothing,
    true,
    'nothing to do again',
  );
});

test('Form editor: it goes on with the draft from the page; if the page was saved meanwhile, Save asks first', async (t) => {
  const { server, ui } = await session(t);
  const page = '/sites/blog/posts/hello-camus.yaml';
  const file = 'sites/blog/posts/hello-camus.yaml';
  const res = await server.api('PATCH', '/models' + page, {
    draft: true,
    set: [{ path: 'title', value: 'Im Entwurf' }],
  });
  assert.equal(res.status, 200, res.text);
  await openEditor(ui, page);
  assert.equal(ui.q('input[aria-label=Titel]').value, 'Im Entwurf', 'the form shows the draft');
  assert.equal(status(ui), 'Entwurf, noch nicht gespeichert');
  assert.match(ui.text(ui.q('.preview-bar')), /Vorschau deines Entwurfs/);
  // somebody saves the page meanwhile: the editor says so, and saving asks before the draft replaces it
  server.write(file, server.read(file).replace('Hello Camus', 'Von jemand anderem'));
  await leaveTo(ui, '#/content/blog', 'Entwurf behalten');
  await openEditor(ui, page);
  assert.equal(status(ui), 'Entwurf – die Seite wurde inzwischen gespeichert');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => ui.dialog() && /Die Seite hat sich geändert/.test(ui.text(ui.dialog())), 'the question');
  assert.match(server.read(file), /Von jemand anderem/, 'nothing replaced yet');
  ui.click(ui.byText('.dialog button', 'Entwurf trotzdem speichern'));
  await ui.waitFor(() => /title: Im Entwurf/.test(server.read(file)), 'saved');
  await ui.waitFor(() => status(ui) === 'Gespeichert', 'Status');
});

test('Form editor: if the page was saved meanwhile, Save merges the draft with it', async (t) => {
  const { server, ui } = await session(t);
  const page = '/sites/blog/posts/hello-camus.yaml';
  const file = 'sites/blog/posts/hello-camus.yaml';
  const res = await server.api('PATCH', '/models' + page, {
    draft: true,
    set: [{ path: 'title', value: 'Im Entwurf' }],
  });
  assert.equal(res.status, 200, res.text);
  // somebody saves the teaser meanwhile
  server.write(file, server.read(file).replace(/^  teaser: .*$/m, '  teaser: Teaser von jemand anderem'));
  await openEditor(ui, page);
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => ui.dialog() && /Die Seite hat sich geändert/.test(ui.text(ui.dialog())), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Zusammenführen …'));
  const taken = await ui.waitFor(() => ui.q('.dialog [data-info=taken]'), 'the suggestion');
  assert.match(ui.text(taken), /Aus der gespeicherten Fassung: teaser/);
  ui.click(ui.byText('footer button', 'Zusammenführen', taken.closest('.dialog')));
  await ui.waitFor(() => /title: Im Entwurf/.test(server.read(file)), 'saved');
  assert.match(server.read(file), /teaser: Teaser von jemand anderem/);
  // the page is written before its answer arrives, slower while other tests run
  await ui.waitFor(() => ui.toasts().some((x) => x.startsWith('Zusammengeführt und gespeichert')), 'the message');
  await ui.waitFor(() => status(ui) === 'Keine Änderungen' || status(ui) === 'Gespeichert', 'no draft any more');
});

test("Form editor: Undo and Redo go back and forth through the changes of the draft; in a field Ctrl+Z stays the browser's", async (t) => {
  const { server, ui } = await session(t);
  const page = '/sites/blog/posts/hello-camus.yaml';
  const draft = async () => (await server.api('GET', '/models' + page + '?draft=1')).json;
  const title = () => ui.q('input[aria-label=Titel]');
  const undo = () => ui.q('.editor-head button[aria-label="Rückgängig"]');
  const redo = () => ui.q('.editor-head button[aria-label="Wiederholen"]');
  await openEditor(ui, page);
  assert.ok(undo().disabled && redo().disabled, 'nothing to undo or do again');
  // the buttons of the head wrap where the window is narrow, rather than make it scroll sideways
  assert.ok(undo().closest('.editor-head > .row').classList.contains('wrap'), 'the row of buttons wraps');
  for (const value of ['Eins', 'Zwei']) {
    ui.set(title(), value);
    await ui.waitFor(async () => new RegExp('\\ntitle: ' + value + '\\n').test((await draft()).yaml || ''), value);
  }
  await ui.waitFor(() => !undo().disabled, 'something to undo');
  ui.click(undo());
  await ui.waitFor(() => title().value === 'Eins', 'one change undone');
  assert.match((await draft()).yaml, /\ntitle: Eins\n/);
  // Ctrl+Z outside a field undoes a step too, here the first change: the draft ends
  ui.key(ui.doc.body, 'z', { ctrlKey: true });
  await ui.waitFor(() => title().value === 'Hello Camus' && status(ui) === 'Gespeichert', 'the saved page');
  assert.equal((await draft()).draft, undefined, 'no draft any more');
  assert.ok(undo().disabled, 'nothing more to undo');
  assert.ok(!redo().disabled, 'two changes to do again');
  ui.click(redo());
  await ui.waitFor(() => title().value === 'Eins' && /Entwurf/.test(status(ui)), 'the draft again');
  ui.key(ui.doc.body, 'y', { ctrlKey: true });
  await ui.waitFor(() => title().value === 'Zwei', 'both changes again');
  assert.ok(redo().disabled, 'nothing more to do again');
  // in a field, Ctrl+Z is the browser's own
  const key = new ui.window.KeyboardEvent('keydown', { key: 'z', ctrlKey: true, bubbles: true, cancelable: true });
  title().dispatchEvent(key);
  assert.ok(!key.defaultPrevented, 'the browser undoes the typing');
  // a new change after an undo cannot be followed by the change undone
  ui.click(undo());
  await ui.waitFor(() => title().value === 'Eins', 'undone');
  ui.set(title(), 'Drei');
  await ui.waitFor(async () => /\ntitle: Drei\n/.test((await draft()).yaml || ''), 'the new change');
  assert.ok(redo().disabled, 'the change undone is gone');
  // the YAML shows a step as well
  ui.click(ui.byText('.tabs button', 'YAML'));
  await ui.waitFor(() => ui.q('.editor-body textarea'), 'the YAML');
  ui.click(undo());
  await ui.waitFor(() => /\ntitle: Eins\n/.test(ui.q('.editor-body textarea').value), 'undone in the YAML');
  assert.equal(ui.q('.tabs .active').textContent, 'YAML', 'the YAML stays');
  // saving ends the steps
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => status(ui) === 'Gespeichert', 'saved');
  assert.ok(undo().disabled && redo().disabled, 'nothing to undo after saving');
  await ui.go('#/content/blog');
  await openEditor(ui, page);
  assert.ok(undo().disabled && redo().disabled, 'nor when the editor opens again');
});

test('Editor: the head names the folder, keeps what is known of the page below the buttons, and deletes from "More"', async (t) => {
  const { server, ui } = await session(t);
  // a page of its own, without translations, so that deleting it asks only once
  server.write('sites/blog/posts/short-note.yaml', 'title: Short note\ntype: page\n');
  await openEditor(ui, '/sites/blog/posts/short-note.yaml');
  // the way back names the site and the folder by the title of its page, not a bare path
  assert.equal(ui.text(ui.q('.editor-head .breadcrumbs a')), 'Camus Journal › Posts');
  // the file, the state, the languages and the tasks stand in one line below the title and the buttons, not beside
  // the buttons in the column of the title
  const meta = ui.q('.editor-head > .editor-info > .editor-meta');
  assert.ok(meta, 'the line of the page');
  assert.ok(!ui.q('.editor-head .editor-title .editor-meta'), 'not in the column of the title');
  assert.equal(ui.text(meta.querySelector('code')), '/sites/blog/posts/short-note.yaml');
  assert.equal(ui.text(meta.querySelector('.chip')), 'Gespeichert');
  assert.ok(meta.querySelector('.editor-langs'), 'the languages of the site');
  await ui.waitFor(() => meta.querySelector('[data-act=new-task]'), 'the tasks of the page');
  // the buttons that save stand together, the bar that a phone shows at the foot of the window
  const bar = ui.q('.editor-head .editor-tools > .save-bar');
  assert.ok(
    bar.querySelector('button[aria-label="Rückgängig"]') && bar.querySelector('button[aria-label="Wiederholen"]'),
  );
  assert.ok(ui.byText('button', 'Speichern', bar));
  // deleting is no button of the head any more but the last item of "More", marked as one that removes
  assert.ok(
    !ui.qa('.editor-tools button:not(.menu-item)').some((button) => ui.text(button) === 'Löschen'),
    'no delete button',
  );
  const items = ui.qa('[data-menu=more] + .menu .menu-item');
  assert.equal(items[items.length - 1].dataset.action, 'delete');
  assert.ok(items[items.length - 1].classList.contains('danger'));
  ui.click(ui.menuItem('[data-menu=more]', 'delete'));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog footer button', 'Löschen'), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => ui.window.location.hash === '#/content/blog/posts', 'back in the folder');
  assert.ok(!server.exists('sites/blog/posts/short-note.yaml'));
});

test("Drafts: the view lists one's own drafts with conflicts, saves and discards them; the content list shows them", async (t) => {
  const { server, ui } = await session(t);
  const about = '/sites/blog/about.yaml';
  const hello = '/sites/blog/posts/hello-camus.yaml';
  for (const [page, title] of [
    [about, 'Über im Entwurf'],
    [hello, 'Hallo im Entwurf'],
  ]) {
    const res = await server.api('PATCH', '/models' + page, { draft: true, set: [{ path: 'title', value: title }] });
    assert.equal(res.status, 200, res.text);
  }
  // saved since the draft began
  server.write(hello.slice(1), server.read(hello.slice(1)).replace('Hello Camus', 'Von jemand anderem'));
  await ui.go('#/drafts');
  const row = (path) => ui.q('table.drafts tr[data-path="' + path + '"]');
  await ui.waitFor(() => row(about) && row(hello), 'the drafts');
  await ui.waitFor(() => ui.text(ui.q('#drafts-count')) === '2', 'the number at the navigation');
  assert.match(ui.text(row(about)), /Über im Entwurf/);
  assert.equal(ui.q('[data-draft]', row(about)).dataset.draft, 'draft');
  assert.equal(ui.text(ui.q('[data-draft]', row(hello))), 'Entwurf · Konflikt');
  assert.equal(ui.q('a', row(hello)).getAttribute('href'), '#/edit' + hello);

  // the content list: the page, and a folder that holds pages with drafts
  await ui.go('#/content/blog');
  await ui.waitFor(() => ui.q('tr[data-name="about.yaml"] .status .chip[data-draft]'), 'the draft in the content list');
  assert.equal(ui.text(ui.q('tr[data-name="about.yaml"] .status .chip[data-draft]')), 'Entwurf');
  assert.equal(ui.text(ui.q('tr[data-name="posts"] .status .chip[data-draft]')), '1 Entwurf');
  assert.equal(ui.q('tr[data-name="posts"] .status .chip[data-draft]').dataset.draft, 'conflict');
  await ui.go('#/content/blog/posts');
  await ui.waitFor(
    () => ui.q('tr[data-name="hello-camus.yaml"] .status .chip[data-draft]'),
    'the conflict in the content list',
  );
  assert.equal(ui.text(ui.q('tr[data-name="hello-camus.yaml"] .status .chip[data-draft]')), 'Entwurf · Konflikt');
  assert.equal(ui.q('tr[data-name="index.yaml"] .status .chip[data-draft]'), null, 'a page without a draft has none');

  // saving from the list: the conflict is asked about first
  await ui.go('#/drafts');
  await ui.waitFor(() => row(hello), 'the drafts');
  ui.click(ui.q('[data-act=save]', row(hello)));
  await ui.waitFor(() => ui.dialog() && /Die Seite hat sich geändert/.test(ui.text(ui.dialog())), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Entwurf trotzdem speichern'));
  await ui.waitFor(() => /title: Hallo im Entwurf/.test(server.read(hello.slice(1))), 'saved');
  await ui.waitFor(() => !row(hello), 'out of the list');
  // discarding: asked, then gone, the page as it was
  const before = server.read(about.slice(1));
  ui.click(ui.q('[data-act=discard]', row(about)));
  await ui.waitFor(() => ui.dialog() && /Entwurf verwerfen\?/.test(ui.text(ui.dialog())), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Verwerfen'));
  await ui.waitFor(() => /Du hast keine Entwürfe/.test(ui.text(ui.q('[data-view=drafts]'))), 'no drafts any more');
  assert.equal(server.read(about.slice(1)), before);
  await ui.waitFor(() => ui.q('#drafts-count').hidden, 'no number any more');
});

// ---- Direct editing: interlocking with the UI -------------------------------------------

test('Editor UI: the preview is a preview only, a button opens the real view', async (t) => {
  const { ui } = await session(t);
  await openEditor(ui, '/sites/blog/posts/hello-camus.yaml');
  assert.equal(
    ui.q('iframe.preview-frame').getAttribute('src'),
    '/_camus/preview/blog/posts/hello-camus?camus-view=plain&camus-draft=on&camus-marks=on',
  );
  const open = ui.byText('a', 'In der Seite bearbeiten');
  assert.equal(
    open.getAttribute('href'),
    '/_camus/open/blog/posts/hello-camus#camus-lang=de',
    'the real address of the page, not the preview (the language of the UI travels along)',
  );
  assert.equal(open.getAttribute('target'), '_blank');
  assert.equal(
    ui.byText('button', 'Direkt bearbeiten'),
    undefined,
    'there is no switch in the UI any more: editing happens in the page',
  );
  await openEditor(ui, '/sites/blog/_navigation.yaml');
  assert.equal(ui.byText('a', 'In der Seite bearbeiten').hidden, true, 'pages that are not public have no real view');
});

test('Content: public pages have a link into the real view, internal ones do not', async (t) => {
  const { ui } = await session(t);
  await ui.go('#/content/blog');
  await ui.waitFor(() => ui.q('tr[data-name="about.yaml"]'), 'Liste');
  const link = ui.byText('a', 'In Seite', ui.q('tr[data-name="about.yaml"]'));
  assert.equal(link.getAttribute('href'), '/_camus/open/blog/about#camus-lang=de');
  assert.equal(link.getAttribute('target'), '_blank');
  assert.equal(ui.byText('a', 'In Seite', ui.q('tr[data-name="_navigation.yaml"]')), undefined);
});

// ---- The real view on the editorial server ---------------------------------------------------------

test('Real view: editable under the usual address, without a switch, a cookie or a redirect', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/direkt.yaml': FIXTURE }, '/posts/direkt');
  assert.equal(ui.window.location.pathname, '/posts/direkt', 'it is the address of the page, not /_camus/…');
  assert.equal(ui.doc.cookie, '', 'nothing was switched on: editing is the default');
  assert.ok(ui.q('.camus-bar'));
  ui.type(ui.q('h1'), 'Direkt in der echten Ansicht');
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(
    () => /title: Direkt in der echten Ansicht/.test(server.read('sites/blog/posts/direkt.yaml')),
    'saved',
  );
  const exit = ui.q('.camus-bar [data-act=view]');
  // the eye, always in the bar: its name is its title
  assert.equal(exit.title, 'Ansicht ohne Bearbeiten');
  assert.equal(exit.getAttribute('aria-label'), 'Ansicht ohne Bearbeiten');
  assert.equal(exit.querySelector('svg').dataset.icon, 'visibility');
  // narrow screens (inline.css): undo, redo, "Save" and "Publish" make a row of their own, on a phone the menu and the
  // eye stay in the first one
  assert.deepEqual(
    ui.qa('.camus-bar .camus-actions button').map((b) => b.getAttribute('aria-label') || ui.text(b)),
    ['Rückgängig', 'Wiederholen', 'Speichern', 'Veröffentlichen …'],
  );
  assert.deepEqual(
    ui.qa('.camus-bar .camus-tail button').map((b) => b.dataset.act),
    ['more', 'view'],
  );
  assert.deepEqual(
    ui.qa('.camus-bar button.primary').map((b) => b.dataset.act),
    ['publish-page'],
    'one button stands out',
  );
  assert.equal(ui.text(ui.q('.camus-bar .camus-title')), 'Direkt bearbeiten');
  assert.equal(ui.q('.camus-bar .camus-head > svg.camus-ic').dataset.icon, 'edit', 'the pencil is a Material icon');
});

test('Real view: switched off, the page stays unchanged, a small button switches back', async (t) => {
  const server = await startServer({ files: { 'sites/blog/posts/direkt.yaml': FIXTURE } });
  const ui = await openUI(server, '', { url: '/_camus/edit?mode=off&to=%2Fposts%2Fdirekt', ready: '.camus-pill' });
  ui.closeAfter(t, { server });
  assert.equal(ui.window.location.pathname, '/posts/direkt');
  assert.equal(ui.q('.camus-bar'), null);
  assert.equal(ui.qa('[data-camus-field]').length, 0, 'no field markers');
  assert.equal(ui.qa('[contenteditable]').length, 0, 'nothing is editable');
  assert.equal(ui.q('.camus-pill').getAttribute('href'), '/_camus/edit?mode=on&to=%2Fposts%2Fdirekt');
  assert.equal(ui.text(ui.q('.camus-pill')), 'Bearbeiten');
  assert.equal(ui.q('.camus-pill svg.camus-ic').dataset.icon, 'edit');
  assert.match(ui.doc.cookie, /^$/, 'HttpOnly: the script does not see the cookie');
});

test('Editorial UI: pages in the preview iframe stay silent (there is no editing bar there)', async (t) => {
  const { ui } = await session(t);
  const frame = ui.doc.createElement('iframe');
  frame.src = '/posts/hello-camus'; // the real page, injected in editing mode …
  ui.doc.body.append(frame);
  await ui.waitFor(
    () => frame.contentDocument && frame.contentDocument.querySelector('meta[name=camus-edit]'),
    'the page loaded',
  );
  await sleep(300);
  assert.equal(
    frame.contentDocument.querySelector('.camus-bar'),
    null,
    '… but the script recognizes the editorial UI and stays silent',
  );
  assert.equal(frame.contentDocument.querySelector('.camus-pill'), null);
  assert.equal(frame.contentDocument.querySelectorAll('[contenteditable]').length, 0);
});

// ---- Restoring from a release ------------------------------------------------------------

test('Restore: a page deleted by mistake comes back from what is live', async (t) => {
  const file = 'sites/blog/posts/lose.yaml';
  const { server, ui } = await session(t, {
    files: { [file]: 'type: page\ntitle: Lose Seite\nfields:\n  body: Wichtiger Text\n' },
  });
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  const original = server.read(file);
  assert.equal((await server.api('DELETE', '/resources/sites/blog/posts/lose.yaml')).status, 200);
  await ui.go('#/releases');
  await ui.go('#/changes');
  await ui.waitFor(() => ui.q('.card[data-scope="site:blog"]'), 'changes');
  const row = ui.qa('.card[data-scope="site:blog"] li.change').find((r) => /Lose Seite/.test(ui.text(r)));
  assert.ok(row, 'the deleted page stands in the changes');
  assert.equal(ui.text(row.querySelector('.badge')), '−');
  ui.click(ui.byText('button', 'Wiederherstellen', row));
  await ui.waitFor(() => ui.dialog() && /fehlt im Arbeitsstand/.test(ui.text(ui.dialog())), 'Vorschau');
  assert.match(ui.text(ui.dialog()), /1 Datei fehlt im Arbeitsstand und wird wiederhergestellt/);
  assert.match(ui.text(ui.dialog()), /\/sites\/blog\/posts\/lose\.yaml/);
  assert.equal(ui.q('.dialog input[type=checkbox]'), null, 'nothing differs: no question about overwriting');
  assert.ok(!server.exists(file), 'the preview writes nothing');
  ui.click(ui.byText('.dialog footer button', 'Wiederherstellen (1)'));
  await ui.waitFor(() => server.exists(file), 'wiederhergestellt');
  assert.equal(server.read(file), original, 'byte-identisch');
  await ui.waitFor(() => ui.q('[data-view=changes] .empty'), 'no changes any more');
  assert.match(ui.text(ui.q('[data-view=changes] .empty')), /Keine Änderungen/);
  assert.ok(ui.toasts().some((x) => /1 Datei wiederhergestellt/.test(x)));
});

test('Restore: theme files only for administrators, otherwise nothing is written', async (t) => {
  const { server, ui } = await session(t, { roles: ['editor', 'publisher'] });
  assert.equal((await server.api('POST', '/publish', {})).status, 201);
  server.remove('../themes/paper/theme.yaml');
  await ui.go('#/releases');
  await ui.go('#/changes');
  await ui.waitFor(() => ui.q('.card[data-scope="theme:paper"]'), 'Theme-Gruppe');
  ui.click(ui.byText('button', 'Wiederherstellen', ui.q('.card[data-scope="theme:paper"]')));
  // The permission is already checked in the dry run: no confirmation dialog for something that would be rejected
  // anyway.
  await ui.waitFor(() => ui.toasts().some((x) => /nur ein Administrator/.test(x)), 'Ablehnung');
  assert.equal(ui.dialog(), null);
  assert.ok(!server.exists('../themes/paper/theme.yaml'));
});

test('Restore: in the content list for deleted pages and deleted folders', async (t) => {
  const { server, ui } = await session(t, {
    files: {
      'sites/blog/lose/eins.yaml': 'type: page\ntitle: Eins\n',
      'sites/blog/lose/zwei.yaml': 'type: page\ntitle: Zwei\n',
      'sites/blog/weg/a.yaml': 'type: page\ntitle: A\n',
      'sites/blog/weg/tief/b.yaml': 'type: page\ntitle: B\n',
    },
  });
  assert.equal((await server.api('POST', '/publish', {})).status, 201);
  assert.equal((await server.api('DELETE', '/resources/sites/blog/lose/eins.yaml')).status, 200);
  server.remove('sites/blog/weg');

  await ui.go('#/content/blog/lose');
  await ui.waitFor(() => ui.q('tr.deleted-row'), 'the deleted row');
  ui.click(ui.byText('button', 'Wiederherstellen', ui.q('tr.deleted-row[data-name="eins.yaml"]')));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog footer button', 'Wiederherstellen (1)'), 'Vorschau');
  ui.click(ui.byText('.dialog footer button', 'Wiederherstellen (1)'));
  await ui.waitFor(() => server.exists('sites/blog/lose/eins.yaml'), 'the page is back');
  await ui.waitFor(
    () => !ui.q('tr.deleted-row') && ui.q('tr[data-name="eins.yaml"]'),
    'the list updated: a normal row again',
  );

  await ui.go('#/content/blog');
  await ui.waitFor(() => ui.q('tr[data-removed-dir]'), 'the deleted folder');
  assert.match(ui.text(ui.q('tr[data-removed-dir]')), /weg.*Ordner gelöscht \(2 Dateien\)/);
  ui.click(ui.byText('button', 'Wiederherstellen', ui.q('tr[data-removed-dir]')));
  await ui.waitFor(() => ui.dialog() && /2 Dateien fehlen/.test(ui.text(ui.dialog())), 'the preview of the folder');
  ui.click(ui.byText('.dialog footer button', 'Wiederherstellen (2)'));
  await ui.waitFor(
    () => server.exists('sites/blog/weg/a.yaml') && server.exists('sites/blog/weg/tief/b.yaml'),
    'the folder is back, with its subfolder',
  );
  await ui.waitFor(() => !ui.q('tr[data-removed-dir]') && ui.q('tr[data-name="weg"]'), 'the folder is there again');
});

test('Releases: look through the files, bring back what is missing or different', async (t) => {
  const { server, ui } = await session(t);
  const edited = 'sites/blog/posts/hello-camus.yaml';
  const gone = 'sites/blog/posts/themes-without-fear.yaml';
  const releaseVersion = server.read(edited);
  const id = (await server.api('POST', '/publish', { message: 'Eins' })).json.id;
  server.write(edited, releaseVersion.replace('Hello Camus', 'Im Arbeitsstand geändert'));
  server.remove(gone);

  await ui.go('#/releases');
  await ui.waitFor(() => ui.q('tr[data-id="' + id + '"]'), 'Release');
  ui.click(ui.byText('button', 'Dateien', ui.q('tr[data-id="' + id + '"]')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog tr[data-name="sites"]'), 'the root of the release');
  assert.deepEqual(
    ui.qa('.dialog tbody tr').map((r) => r.dataset.name),
    ['extensions', 'library', 'site-store', 'sites', 'themes'],
  );
  assert.match(ui.text(ui.q('.dialog tr[data-name="sites"]')), /1 fehlt.*1 weicht ab/);
  assert.match(ui.text(ui.q('.dialog tr[data-name="themes"]')), /✓ vollständig/);

  // hinein navigieren
  ui.click(ui.byText('.dialog a', 'sites'));
  await ui.waitFor(() => ui.q('.dialog tr[data-name="blog"]'), 'sites');
  ui.click(ui.byText('.dialog tbody a', 'blog'));
  await ui.waitFor(() => ui.q('.dialog tr[data-name="posts"]'), 'blog');
  ui.click(ui.byText('.dialog tbody a', 'posts'));
  await ui.waitFor(() => ui.q('.dialog tr[data-name="hello-camus.yaml"]'), 'posts');
  assert.match(ui.text(ui.q('.dialog tr[data-name="hello-camus.yaml"]')), /weicht ab/);
  assert.match(ui.text(ui.q('.dialog tr[data-name="themes-without-fear.yaml"]')), /fehlt/);
  assert.match(ui.text(ui.q('.dialog tr[data-name="index.yaml"]')), /✓ gleich/);
  assert.equal(
    ui.byText('button', 'Wiederherstellen', ui.q('.dialog tr[data-name="index.yaml"]')),
    undefined,
    'what is the same needs no button',
  );
  ui.click(ui.q('.dialog .restore-bar input[type=checkbox]'));
  await ui.waitFor(() => ui.qa('.dialog tbody tr').length === 2, 'differences only');

  // bring back the missing file
  ui.click(ui.byText('button', 'Wiederherstellen', ui.q('.dialog tr[data-name="themes-without-fear.yaml"]')));
  await ui.waitFor(
    () => ui.qa('.dialog').length === 2 && ui.byText('.dialog footer button', 'Wiederherstellen (1)'),
    'Vorschau',
  );
  ui.click(ui.byText('.dialog footer button', 'Wiederherstellen (1)'));
  await ui.waitFor(() => server.exists(gone), 'back');
  await ui.waitFor(() => ui.qa('.dialog tbody tr').length === 1, 'the view in the release dialog updates itself');

  // the differing file: only after explicit consent
  ui.click(ui.byText('button', 'Wiederherstellen', ui.q('.dialog tr[data-name="hello-camus.yaml"]')));
  await ui.waitFor(
    () => ui.qa('.dialog').length === 2 && /weicht im Arbeitsstand vom Release ab/.test(ui.text(ui.qa('.dialog')[1])),
    'the question about overwriting',
  );
  const dlg = ui.qa('.dialog')[1];
  const go = () => ui.qa('footer button', dlg).find((b) => /^Wiederherstellen \(/.test(ui.text(b)));
  assert.equal(ui.text(go()), 'Wiederherstellen (0)');
  assert.ok(go().disabled, 'without a yes there is nothing to do');
  ui.check(ui.q('input[type=checkbox]', dlg), true);
  assert.equal(ui.text(go()), 'Wiederherstellen (1)');
  assert.ok(go().classList.contains('danger'), 'something is discarded: a red button');
  assert.match(ui.text(dlg), /gehen dabei verloren/);
  assert.match(server.read(edited), /Im Arbeitsstand geändert/, 'nothing overwritten up to here');
  ui.click(go());
  await ui.waitFor(() => server.read(edited) === releaseVersion, 'reset to the state of the release');
});

test('Restore: without a difference the UI says "Nothing to do"', async (t) => {
  const { server, ui } = await session(t);
  const id = (await server.api('POST', '/publish', {})).json.id;
  const done = ui.window.Camus.restore.flow({ release: id, path: '/sites/blog/index.yaml', label: 'Start' });
  await ui.waitFor(() => ui.dialog() && /Nichts zu tun/.test(ui.text(ui.dialog())), 'Hinweis');
  ui.click(ui.byText('.dialog button', 'Schließen'));
  assert.equal(await done, false);
  // unknown path: an understandable message instead of an error page
  const missing = ui.window.Camus.restore.flow({
    release: id,
    path: '/sites/blog/gibt-es-nicht.yaml',
    label: 'gibt-es-nicht',
  });
  await ui.waitFor(() => ui.toasts().some((x) => /gibt es in diesem Release nicht/.test(x)), 'Hinweis');
  assert.equal(await missing, false);
});

// ---- Events: type from the schema of the theme ---------------------------------------------------------------

const sf = (ui, name) => ui.q('.schema-field[data-field="' + name + '"]');

test('Events: a new page of the type "event" comes from the schema and leads into the editor', async (t) => {
  const { server, ui } = await session(t);
  await ui.go('#/content/blog/events');
  await ui.waitFor(() => ui.byText('button', 'Neue Seite'), 'Liste');
  ui.click(ui.byText('button', 'Neue Seite'));
  await ui.waitFor(() => ui.dialog(), 'Dialog');
  const labels = ui.qa('.dialog select[aria-label=Typ] option').map((o) => ui.text(o));
  // the types by their titles alone, which differ, so that no name stands beside them
  assert.ok(
    labels.includes('Veranstaltung') && labels.includes('Event-Übersicht'),
    'Typnamen aus dem Schema: ' + labels,
  );
  assert.ok(
    labels.includes('Artikel') && labels.includes('Seite'),
    'article und page haben jetzt ein Schema: ' + labels,
  );
  assert.ok(
    labels.includes('Artikel-Übersicht') && labels.includes('Weiterleitung'),
    'article-list und redirect sind Kern-Typen mit Schema: ' + labels,
  );
  assert.equal(
    ui.text(ui.q('.dialog select[aria-label=Typ] option[value=home]')),
    'Startseite',
    'Aurora bringt seinen eigenen Typ mit',
  );
  ui.set(ui.q('.dialog input[aria-label=Titel]'), 'Neues Konzert');
  ui.set(ui.q('.dialog select[aria-label=Typ]'), 'event');
  ui.click(ui.byText('.dialog button', 'Anlegen'));
  await ui.waitFor(() => ui.window.location.hash === '#/edit/sites/blog/events/neues-konzert.yaml', 'Editor');
  // Required fields are created (empty), optional ones are still missing: this keeps the file lean
  assert.equal(
    server.read('sites/blog/events/neues-konzert.yaml'),
    'type: event\ntitle: Neues Konzert\nfields:\n  start: ""\n  location: ""\n',
  );
  await ui.waitFor(() => ui.q('.schema'), 'Schema-Felder');
  assert.equal(
    ui.qa('details.section > summary').some((x) => ui.text(x).startsWith('Metadaten')),
    false,
    'an event has no metadata: its times are in the fields',
  );
  assert.ok(ui.byText('summary', 'Veranstaltung'), 'a section with the name of the type');
  assert.deepEqual(
    ui.qa('.schema-field').map((e) => e.dataset.field),
    [
      'start',
      'end',
      'repeat',
      'date_notes',
      'status',
      'moved_from',
      'date_note',
      'venue',
      'location',
      'address',
      'teaser',
      'image',
      'image_alt',
      'images',
      'body',
    ],
  );
  assert.match(ui.text(sf(ui, 'start')), /Beginn \*/, 'a required field is marked');
  assert.match(ui.text(sf(ui, 'start').querySelector('.field-problem')), /Pflichtfeld/);
  assert.match(ui.text(sf(ui, 'location').querySelector('.field-problem')), /Pflichtfeld/);
  assert.equal(sf(ui, 'end').querySelector('.field-problem').hidden, true, 'an optional one is never a problem');
});

// A new article overview shows the folder it is created in ("default: here" in its schema), a new redirect leads to the
// home page for now.
test('New page: an article overview shows its folder, a redirect has its target and status from the schema', async (t) => {
  const { server, ui } = await session(t);
  const create = async (folder, title, type) => {
    await ui.go('#/content/blog' + folder);
    await ui.waitFor(() => ui.byText('button', 'Neue Seite'), 'Liste');
    ui.click(ui.byText('button', 'Neue Seite'));
    await ui.waitFor(() => ui.dialog(), 'Dialog');
    ui.set(ui.q('.dialog input[aria-label=Titel]'), title);
    ui.set(ui.q('.dialog select[aria-label=Typ]'), type);
    ui.click(ui.byText('.dialog button', 'Anlegen'));
    await ui.waitFor(() => /^#\/edit\//.test(ui.window.location.hash), 'Editor');
  };
  await create('/posts', 'Alle Beiträge', 'article-list');
  assert.equal(
    server.read('sites/blog/posts/alle-beitraege.yaml'),
    'type: article-list\ntitle: Alle Beiträge\nfields:\n  source: /posts\n  per_page: 10\n',
  );
  await ui.waitFor(() => sf(ui, 'source'), 'Schema-Felder');
  assert.deepEqual(
    ui.qa('.schema-field').map((e) => e.dataset.field),
    [
      'date',
      'description',
      'noindex',
      'offline_at',
      'intro',
      'source',
      'per_page',
      'layout',
      'subscribe',
      'newsletter',
      'mail_footer',
    ],
    'the shared metadata, then the fields of an article overview',
  );
  await create('', 'Alte Adresse', 'redirect');
  assert.equal(
    server.read('sites/blog/alte-adresse.yaml'),
    'type: redirect\ntitle: Alte Adresse\nfields:\n  target: ref:/\n  status: 302\n',
  );
  await ui.waitFor(() => sf(ui, 'target'), 'Schema-Felder');
  assert.equal(
    ui.qa('details.section > summary').some((x) => ui.text(x).startsWith('Metadaten')),
    false,
    'a redirect has no date',
  );
});

test('Events: fitting input fields, an optional one left empty = no field, an end before the start is reported', async (t) => {
  const { server, ui } = await session(t);
  const file = 'sites/blog/events/meetup-search-without-a-search-server.yaml';
  await openEditor(ui, '/' + file);
  await ui.waitFor(() => ui.q('.schema'), 'Schema');
  const start = sf(ui, 'start').querySelector('input[type=datetime-local]');
  const end = sf(ui, 'end').querySelector('input[type=datetime-local]');
  assert.equal(start.value, '2026-12-03T19:00', 'the saved value appears in the date field');
  assert.equal(end.value, '2026-12-03T21:30');
  assert.equal(sf(ui, 'teaser').querySelector('textarea').tagName, 'TEXTAREA');
  assert.equal(sf(ui, 'location').querySelector('input').value, 'Tech Hub Lindenhain');
  assert.ok(sf(ui, 'image').querySelector('button'), 'an image field with the media choice');
  assert.ok(sf(ui, 'body').querySelector('.block-field > [data-camus-block]'), 'the text is edited as it looks');
  assert.match(ui.text(sf(ui, 'body')), /Enter beginnt einen neuen Absatz/, 'the note on the keys of the text');
  assert.equal(sf(ui, 'start').querySelector('.field-problem').hidden, true);

  // End before start: a hint, before saving
  ui.set(end, '2026-12-03T18:00');
  assert.match(ui.text(sf(ui, 'end').querySelector('.field-problem')), /Liegt vor „Beginn“/);
  ui.set(end, '2026-12-04T01:00');
  assert.equal(sf(ui, 'end').querySelector('.field-problem').hidden, true, 'over midnight is fine');

  // Clearing an optional field removes it; clearing a required field keeps it visibly empty
  ui.set(sf(ui, 'address').querySelector('input'), '');
  ui.set(start, '2026-12-04T19:45'); // a time the text of the page does not mention
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /19:45/.test(server.read(file)), 'saved');
  const y = server.read(file);
  assert.match(y, /start: "2026-12-04T19:45"/);
  assert.match(y, /end: "2026-12-04T01:00"/);
  assert.doesNotMatch(y, /address:/, 'an empty optional one is not saved as an empty value');
  assert.match(y, /location: "Tech Hub Lindenhain"/, 'unchanged, as it stood in the file');
});

test('Events: "all day" switches to a date alone, unusual values stay editable unchanged', async (t) => {
  const { server, ui } = await session(t, {
    files: {
      'sites/blog/events/mit-offset.yaml':
        'type: event\ntitle: Mit Offset\nfields:\n  start: "2026-11-07T20:00:00+01:00"\n  location: Halle\n  zusatz: bleibt erhalten\n',
    },
  });
  await openEditor(ui, '/sites/blog/events/meetup-search-without-a-search-server.yaml');
  await ui.waitFor(() => ui.q('.schema'), 'Schema');
  const box = sf(ui, 'start').querySelector('input[type=checkbox]');
  ui.check(box, true);
  const start = sf(ui, 'start').querySelector('input[type=date]');
  assert.ok(start, 'the input field becomes a date field');
  assert.equal(start.value, '2026-12-03', 'the time of day is dropped');
  ui.check(box, false);
  assert.equal(sf(ui, 'start').querySelector('input[type=datetime-local]').value, '2026-12-03T00:00');

  // A value with a time zone offset: does not fit the date field, stays as text and is not rewritten
  await leaveTo(ui, '#/edit/sites/blog/events/mit-offset.yaml', 'Entwurf verwerfen');
  await openEditor(ui, '/sites/blog/events/mit-offset.yaml');
  await ui.waitFor(() => ui.q('.schema'), 'Schema');
  const raw = sf(ui, 'start').querySelector('input');
  assert.equal(raw.type, 'text');
  assert.equal(raw.value, '2026-11-07T20:00:00+01:00');
  assert.equal(sf(ui, 'start').querySelector('input[type=checkbox]'), null, 'no "all day" for a text field');
  // Fields outside the schema stay reachable and are not lost
  assert.ok(ui.byText('details summary', 'Weitere Felder'));
  assert.equal(ui.q('input[aria-label=zusatz]').value, 'bleibt erhalten');
  ui.set(sf(ui, 'location').querySelector('input'), 'Andere Halle');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /Andere Halle/.test(server.read('sites/blog/events/mit-offset.yaml')), 'saved');
  assert.match(server.read('sites/blog/events/mit-offset.yaml'), /start: "2026-11-07T20:00:00\+01:00"/);
  assert.match(server.read('sites/blog/events/mit-offset.yaml'), /zusatz: bleibt erhalten/);
});

test('Events: a choice with display texts, and a number on the overview page', async (t) => {
  const { server, ui } = await session(t);
  await openEditor(ui, '/sites/blog/events/index.yaml');
  await ui.waitFor(() => ui.q('.schema'), 'Schema');
  const select = sf(ui, 'phase').querySelector('select');
  assert.deepEqual(
    ui.qa('option', select).map((o) => [o.value, ui.text(o)]),
    [
      ['upcoming', 'Kommende Events'],
      ['past', 'Archiv'],
    ],
    'a required field: no empty option, the texts from the schema',
  );
  assert.equal(select.value, 'upcoming');
  assert.equal(sf(ui, 'per_page').querySelector('input[type=number]').value, '4');
  ui.set(select, 'past');
  ui.set(sf(ui, 'per_page').querySelector('input'), '6');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /phase: past/.test(server.read('sites/blog/events/index.yaml')), 'saved');
  assert.match(server.read('sites/blog/events/index.yaml'), /per_page: 6\n/, 'a number stays a number');
});

test('Events: invalid events are reported with where they are when publishing', async (t) => {
  const { server, ui } = await session(t, {
    files: {
      'sites/blog/events/ohne-ort.yaml': 'type: event\ntitle: Ohne Ort\nfields:\n  start: "2026-12-01T20:00"\n',
      'sites/blog/events/rueckwaerts.yaml':
        'type: event\ntitle: Rückwärts\nfields:\n  start: "2026-12-01T20:00"\n  end: "2026-12-01T18:00"\n  location: Halle\n',
    },
  });
  await ui.waitFor(() => ui.byText('button', 'Alles veröffentlichen'), 'Button');
  ui.click(ui.byText('button', 'Alles veröffentlichen'));
  await ui.waitFor(() => ui.dialog() && /Theme-Probleme/.test(ui.text(ui.dialog())), 'Fehlerdialog');
  const items = ui.qa('.dialog .problems li').map((li) => ui.text(li));
  assert.equal(items.length, 2);
  // the checks of the server name the fields by the labels of the theme as written in theme.yaml (English)
  assert.ok(items.some((x) => /ohne-ort\.yaml.*"Venue" is required/.test(x)));
  assert.ok(items.some((x) => /rueckwaerts\.yaml.*"End" must not be before "Start"/.test(x)));
  assert.equal(
    ui.q('.dialog a[href="#/edit/sites/blog/events/ohne-ort.yaml"]').textContent,
    'Bearbeiten',
    'a direct way to the page',
  );
  assert.equal((await server.api('GET', '/releases')).json.length, 0, 'nothing was published');
  ui.key(ui.doc, 'Escape');
  // Repair in the editor, then it works
  server.write(
    'sites/blog/events/ohne-ort.yaml',
    'type: event\ntitle: Ohne Ort\nfields:\n  start: "2026-12-01T20:00"\n  location: Dort\n',
  );
  server.write(
    'sites/blog/events/rueckwaerts.yaml',
    'type: event\ntitle: Rückwärts\nfields:\n  start: "2026-12-01T20:00"\n  end: "2026-12-01T22:00"\n  location: Halle\n',
  );
  ui.click(ui.byText('button', 'Alles veröffentlichen'));
  await ui.waitFor(() => ui.dialog() && /Die Prüfung war erfolgreich/.test(ui.text(ui.dialog())), 'the confirmation');
});

test('Events: the overview shows upcoming events and the archive the past ones, in the theme of the page', async (t) => {
  // the events as the demo shows them on the day it was written for, whenever the test runs
  const server = await startServer({ files: eventsOfToday('blog') });
  const { JSDOM } = require('jsdom');
  t.after(() => server.stop());
  const page = async (p) => {
    const res = await fetch(server.base + p);
    return new JSDOM(await res.text()).window.document;
  };
  const up = await page('/events');
  const titles = (doc) => [...doc.querySelectorAll('.event-card .card-title')].map((e) => e.textContent.trim());
  const first = titles(up);
  const levels = [...up.querySelectorAll('.event-card .card-title')].map((e) => e.tagName);
  assert.ok(levels.length && levels.every((tag) => tag === 'H2'), 'headed h2, below the title of the page: ' + levels);
  assert.ok(
    first.length === 4 && !first.includes('Go Meetup Lindenhain: ten thousand requests a second'),
    'vier kommende Events pro Seite, nichts Vergangenes: ' + first,
  );
  assert.match(up.querySelector('.pager').textContent, /Page 1 of 3/);
  assert.equal(up.querySelector('.pager a[rel=next]').getAttribute('href'), '/events?page=2');
  const arch = await page('/events/archive');
  assert.ok(
    titles(arch).includes('Go Meetup Lindenhain: ten thousand requests a second') &&
      !titles(arch).includes('Community call: workspaces in practice'),
  );
  const days = [...arch.querySelectorAll('.event-card time')].map((e) => e.getAttribute('datetime'));
  assert.deepEqual([...days].sort().reverse(), days, 'Archiv: neuestes zuerst');
  const older = arch.querySelector('.pager a[rel=next]');
  assert.equal(older.textContent, '← Older', 'to the left it goes back in time');
  assert.equal(older.getAttribute('href'), '/events/archive?page=2', 'the older ones are on the next page');
  assert.equal(
    arch.querySelector('.nav-sub a[aria-current=page]').textContent,
    'Archive',
    'the archive is a subitem of events',
  );
  const home = await page('/');
  assert.match(home.body.textContent, /Next events/);
  assert.ok(home.querySelectorAll('.events-list .event-card').length >= 1, 'the home page embeds the next events');
});

test('404 page: the built-in one stands in the root of the site, "Customize" creates one\'s own, the preview shows it', async (t) => {
  const { server, ui } = await session(t, undefined, '#/content/blog');
  await ui.waitFor(() => ui.q('tr[data-name="_404.yaml"]'), 'the row of the built-in one');
  const row = ui.q('tr[data-name="_404.yaml"]');
  assert.equal(ui.text(ui.q('.entry-title > div > span', row.cells[0])), '404-Seite');
  assert.equal(ui.text(ui.q('.file-col', row)), 'eingebaut');
  assert.equal(server.exists('sites/blog/_404.yaml'), false, 'no file yet');
  ui.click(ui.byText('button', 'Anpassen', row));
  await ui.waitFor(() => ui.q('[data-view=edit] .editor-main'), 'the editor');
  assert.match(server.read('sites/blog/_404.yaml'), /title: Page not found\n/, 'the built-in one to begin with');
  assert.equal(ui.q('input[aria-label=Titel]').value, 'Page not found');
  // The preview shows an address the site does not have. jsdom loads no frame that answers 404 (a browser does), so
  // the page of the preview is fetched here.
  await ui.waitFor(() => ui.q('iframe.preview-frame'), 'the preview');
  const src = new URL(ui.q('iframe.preview-frame').src);
  assert.equal(src.pathname, '/_camus/preview/blog/_404');
  const preview = async () => {
    const res = await fetch(server.base + src.pathname + src.search, { headers: { Accept: 'text/html' } });
    return { status: res.status, text: await res.text() };
  };
  const first = await preview();
  assert.equal(first.status, 404);
  assert.match(first.text, /There is no page at this address/);
  ui.set(ui.q('input[aria-label=Titel]'), 'Hier ist nichts');
  await ui.waitFor(async () => /Hier ist nichts/.test((await preview()).text), 'the preview shows the draft');
  await leaveTo(ui, '#/content/blog', 'Entwurf behalten');
  await ui.waitFor(() => ui.q('tr[data-name="_404.yaml"] a'), "one's own in the list");
  const own = ui.q('tr[data-name="_404.yaml"]');
  assert.equal(ui.text(ui.q('a', own.cells[0])), '404-Seite');
  assert.equal(ui.text(ui.q('.file-col', own)), '_404.yaml');
});
