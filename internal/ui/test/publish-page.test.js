'use strict';
// Publishing from the editor (publish-page.js): the chip that says whether the page is live as saved, and the button
// that takes the page live with the images it shows, or all the changes the user wrote; and "Only mine" under
// "Changes", the same list of one's own changes.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const PAGE_A = 'sites/demo/guide/a.yaml';
const PAGE_B = 'sites/demo/guide/b.yaml';
const PAGE_C = 'sites/demo/guide/c.yaml';
const PAGE_D = 'sites/demo/guide/d.yaml';
const IMAGE = 'sites/demo/media/new.png';
const IMAGE_META = 'sites/demo/media/_meta/new.png.yaml';
const page = (title, body) => `type: page\ntitle: ${title}\nfields:\n  body: ${body}\n`;
const FILES = {
  'sites/demo/guide/index.yaml': 'type: page\ntitle: Guide\n',
  [PAGE_A]: page('First', 'Original A'),
  [PAGE_B]: page('Second', 'Original B'),
  [PAGE_C]: page('Third', 'Original C'),
  [PAGE_D]: page('Fourth', 'Original D'),
};

const dialogButton = (ui, label) => ui.qa('.dialog footer button').find((b) => ui.text(b) === label);
const changed = async (server) => (await server.api('GET', '/changes')).json.changes.map((c) => c.path).sort();

const ADMIN = { user: 'rosa', password: 'a long password of rosa' };
const EDITOR = { user: 'emil', password: 'a long password of emil' };

// After a first release: the user saves A (with a new image it shows) and C, B is changed on the disk, outside Camus,
// and D both (on the disk first, then saved by the user). With editor, the user is Emil, who has the role editor
// alone (an administrator makes the first release and his account); else the tester of the harness, who publishes.
async function session(t, { editor = false } = {}) {
  const server = await startServer({ files: FILES, auth: editor ? ADMIN : null });
  t.after(() => server.stop());
  if (editor) await server.login(ADMIN.user, ADMIN.password);
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  if (editor) {
    // his account, with the password he chose at his first sign-in
    const first = EDITOR.password + ' at first';
    const account = { username: EDITOR.user, roles: ['editor'], password: first };
    assert.equal((await server.api('POST', '/users', account)).status, 201);
    const cookie = await server.login(EDITOR.user, first);
    const changed = await fetch(server.base + '/_camus/auth/password', {
      method: 'POST',
      headers: { Cookie: cookie, 'Content-Type': 'application/json' },
      body: JSON.stringify({ current: first, new: EDITOR.password }),
    });
    assert.equal(changed.status, 204);
    await server.login(EDITOR.user, EDITOR.password);
  }
  server.write(IMAGE, 'a picture');
  server.write(IMAGE_META, 'alt: A new picture\n');
  const save = async (rel, yaml) => {
    const res = await server.api('PUT', '/models/' + rel, { yaml });
    assert.equal(res.status, 200, res.text);
  };
  await save(PAGE_A, page('First', 'Changed A') + '  image: "ref:/media/new.png"\n');
  await save(PAGE_C, page('Third', 'Changed C'));
  server.write(PAGE_B, page('Second', 'Changed B on the disk'));
  server.write(PAGE_D, page('Fourth', 'Changed D on the disk'));
  await save(PAGE_D, page('Fourth', 'Changed D in Camus'));
  return server;
}

async function openEditor(t, server, rel, jar) {
  const ui = await openUI(server, '#/edit/' + rel, jar ? { jar } : {});
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q('[data-info=live-state]:not([hidden])'), 'the live state of the page');
  return ui;
}

test('The editor publishes the page as saved, with the image it shows, and says when it is live', async (t) => {
  const server = await session(t);
  const ui = await openEditor(t, server, PAGE_A);
  assert.equal(ui.text(ui.q('[data-info=live-state]')), 'Änderungen noch nicht live');

  const button = ui.q('[data-act=publish-page]');
  assert.equal(ui.text(button), 'Veröffentlichen …');
  ui.click(button);
  await ui.waitFor(() => ui.q('.dialog [data-choice=page]'), 'the choice');
  const dialog = ui.dialog();
  assert.ok(ui.q('[data-choice=page]', dialog).checked, 'the page, unless the user chooses otherwise');
  assert.match(ui.text(dialog), /„First“ wie gespeichert, mit den Bildern und Dateien, die sie zeigt/);
  assert.match(ui.text(dialog), /Deine 3 Änderungen, die noch nicht live sind/, 'A, C and D: B is no one’s');
  assert.ok(ui.q('.own-list', dialog).hidden, 'the list of one’s own changes shows when it is chosen');

  ui.click(dialogButton(ui, 'Prüfen …'));
  await ui.waitFor(() => dialogButton(ui, 'Veröffentlichen'), 'the check');
  assert.match(ui.text(ui.dialog()), /Die Prüfung war erfolgreich/);
  // the note says what goes live, ready to keep or to type over: the image and its details are one file
  const note = ui.q('.dialog input[type=text]');
  assert.equal(note.value, 'Neu: 1 Datei · Geändert: First');
  assert.deepEqual([note.selectionStart, note.selectionEnd], [0, note.value.length], 'chosen: typing replaces it');
  assert.equal(ui.q('.dialog [data-act=suggest-note]'), null, 'no AI service: nothing to write it with');
  ui.click(dialogButton(ui, 'Veröffentlichen'));
  await ui.waitFor(() => ui.toasts().some((x) => /Das Release ist live/.test(x)), 'published');
  const [release] = (await server.api('GET', '/releases')).json;
  assert.equal(release.message, 'Neu: 1 Datei · Geändert: First', 'the history keeps it');
  await ui.waitFor(() => ui.text(ui.q('[data-info=live-state]')) === 'Live wie gespeichert', 'live as saved');

  assert.deepEqual(
    await changed(server),
    ['/' + PAGE_B, '/' + PAGE_C, '/' + PAGE_D],
    'the page went live with its image, the other changes stay',
  );
  assert.deepEqual(ui.state.errors, []);
});

test('Where the site writes with the AI service, it writes the note of the release on request', async (t) => {
  const server = await session(t);
  const ui = await openEditor(t, server, PAGE_A);
  // the server of the tests has no AI service: the site says it uses one, and its answer is made up here
  ui.window.Camus.state.sites.find((s) => s.name === 'demo').ai = ['write'];
  const through = ui.window.fetch;
  let asked = null;
  ui.window.fetch = async (url, init) => {
    if (new URL(url, ui.window.location.href).pathname !== '/_camus/api/ai/release-note') return through(url, init);
    asked = JSON.parse(init.body);
    const headers = { 'Content-Type': 'application/json' };
    return new Response(JSON.stringify({ text: 'Page First revised, with a new picture' }), { headers });
  };
  ui.click(ui.q('[data-act=publish-page]'));
  await ui.waitFor(() => ui.q('.dialog [data-choice=page]'), 'the choice');
  ui.click(dialogButton(ui, 'Prüfen …'));
  await ui.waitFor(() => ui.q('.dialog [data-act=suggest-note]'), 'the button');
  assert.equal(ui.text(ui.q('.dialog [data-act=suggest-note]')), 'Notiz mit dem KI-Dienst schreiben');
  ui.click(ui.q('.dialog [data-act=suggest-note]'));
  const note = () => ui.q('.dialog input[type=text]');
  await ui.waitFor(() => note() && note().value === 'Page First revised, with a new picture', 'the note it wrote');
  assert.deepEqual(asked, { paths: ['/' + PAGE_A], with_files: true, lang: 'de' }, 'the selection of the dialog');
  ui.click(dialogButton(ui, 'Veröffentlichen'));
  await ui.waitFor(() => ui.toasts().some((x) => /Das Release ist live/.test(x)), 'published');
  const [release] = (await server.api('GET', '/releases')).json;
  assert.equal(release.message, 'Page First revised, with a new picture');
  assert.deepEqual(ui.state.errors, []);
});

test('The editor publishes the changes the user chose of their own; those of others start unticked', async (t) => {
  const server = await session(t);
  const ui = await openEditor(t, server, PAGE_C);
  ui.click(ui.q('[data-act=publish-page]'));
  await ui.waitFor(() => ui.q('.dialog [data-choice=own]'), 'the choice');
  ui.click(ui.q('.dialog [data-choice=own]'));
  await ui.waitFor(() => !ui.q('.dialog .own-list').hidden, 'the list of one’s own changes');

  const rows = ui.qa('.dialog .own-changes li.change');
  const row = (name) => rows.find((li) => ui.text(li).includes(name));
  assert.equal(rows.length, 3, 'A, C and D; B is changed outside Camus alone');
  const box = (li) => ui.q('input[type=checkbox]', li);
  const [rowA, rowC, rowD] = ['First', 'Third', 'Fourth'].map(row);
  assert.ok(box(rowA).checked && box(rowC).checked, 'the user’s own');
  assert.ok(!box(rowD).checked, 'one changed outside Camus as well starts unticked');
  assert.equal(ui.text(ui.q('[data-info=others]', rowD)), 'auch außerhalb von Camus geändert');

  ui.click(box(rowA)); // A stays out
  ui.click(dialogButton(ui, 'Auswahl prüfen …'));
  await ui.waitFor(() => dialogButton(ui, 'Veröffentlichen'), 'the check');
  ui.click(dialogButton(ui, 'Veröffentlichen'));
  await ui.waitFor(() => ui.toasts().some((x) => /Das Release ist live/.test(x)), 'published');
  await ui.waitFor(() => ui.text(ui.q('[data-info=live-state]')) === 'Live wie gespeichert', 'C is live');
  assert.deepEqual(await changed(server), ['/' + PAGE_A, '/' + PAGE_B, '/' + PAGE_D, '/' + IMAGE_META, '/' + IMAGE]);
  assert.deepEqual(ui.state.errors, []);
});

test('"Only mine" under "Changes" lists the user’s changes and publishes those ticked', async (t) => {
  const server = await session(t);
  const ui = await openUI(server, '#/changes?mine=1');
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q('.card[data-scope=own] .own-changes'), 'the user’s own changes');
  assert.ok(ui.q('[data-act=only-mine]').checked);
  const card = ui.q('.card[data-scope=own]');
  assert.equal(ui.qa('li.change', card).length, 3);
  assert.equal(ui.qa('li.change input:checked', card).length, 2, 'A and C');

  ui.click(ui.q('[data-act=publish-own]', card));
  await ui.waitFor(() => dialogButton(ui, 'Veröffentlichen'), 'the check');
  ui.click(dialogButton(ui, 'Veröffentlichen'));
  await ui.waitFor(() => ui.toasts().some((x) => /Das Release ist live/.test(x)), 'published');
  assert.deepEqual(await changed(server), ['/' + PAGE_B, '/' + PAGE_D], 'A with its image, and C');
  await ui.waitFor(() => ui.qa('.card[data-scope=own] li.change').length === 1, 'D is left');

  ui.click(ui.q('[data-act=only-mine]'));
  await ui.waitFor(() => ui.q('.card[data-scope="site:demo"]'), 'all changes again');
  assert.deepEqual(ui.state.errors, []);
});

test('The number beside "Changes" in the rail follows a publish, the way back and restoring a release', async (t) => {
  const server = await session(t);
  const ui = await openUI(server, '#/changes');
  ui.closeAfter(t);
  // the number in the rail, hidden where there is no change, becomes what the server counts
  const count = () => (ui.q('#changes-count').hidden ? 0 : Number(ui.text(ui.q('#changes-count'))));
  const follows = async (want, what) => {
    await ui.waitFor(async () => (await changed(server)).length === want, `${want} on the server: ${what}`);
    await ui.waitFor(() => count() === want, `${want} in the rail: ${what}`);
  };
  await follows(6, 'four pages, the image and its details');

  ui.click(await ui.waitFor(() => ui.q('.card[data-scope="site:demo"] footer button'), 'the changes of the site'));
  await ui.waitFor(() => dialogButton(ui, 'Veröffentlichen'), 'the check');
  ui.click(dialogButton(ui, 'Veröffentlichen'));
  await ui.waitFor(() => ui.toasts().some((x) => /Das Release ist live/.test(x)), 'published');
  await follows(0, 'everything is live');

  await ui.go('#/releases');
  const first = (label) => ui.byText('button', label, ui.qa('table.releases tbody tr').pop());
  await ui.waitFor(() => first('Live schalten'), 'the release before');
  ui.click(first('Live schalten'));
  await ui.waitFor(() => dialogButton(ui, 'Live schalten'), 'the question');
  ui.click(dialogButton(ui, 'Live schalten'));
  await follows(6, 'the release before is live, the working tree stays');

  ui.click(first('Wiederherstellen'));
  await ui.waitFor(() => dialogButton(ui, 'Wiederherstellen'), 'the question');
  ui.click(dialogButton(ui, 'Wiederherstellen'));
  await ui.waitFor(() => ui.toasts().some((x) => /wiederhergestellt/.test(x)), 'restored');
  await follows(2, 'the image and its details, which the release does not have');
  assert.deepEqual(ui.state.errors, []);
});

test('Who may not publish submits the page for approval from the editor', async (t) => {
  const server = await session(t, { editor: true });
  const ui = await openEditor(t, server, PAGE_A, await server.jarFor(EDITOR.user, EDITOR.password));
  const button = ui.q('[data-act=publish-page]');
  assert.equal(ui.text(button), 'Zur Freigabe einreichen …');
  ui.click(button);
  await ui.waitFor(() => dialogButton(ui, 'Prüfen …'), 'the choice');
  ui.click(dialogButton(ui, 'Prüfen …'));
  await ui.waitFor(() => dialogButton(ui, 'Zur Freigabe einreichen'), 'the check');
  ui.click(dialogButton(ui, 'Zur Freigabe einreichen'));
  await ui.waitFor(() => ui.toasts().some((x) => /Zur Freigabe eingereicht/.test(x)), 'submitted');
  await ui.waitFor(() => ui.text(ui.q('[data-info=live-state]')) === 'wartet auf Freigabe', 'it waits');

  const { open } = (await server.api('GET', '/approvals')).json;
  assert.equal(open.length, 1);
  assert.deepEqual(open[0].paths.slice().sort(), ['/' + IMAGE_META, '/' + IMAGE, '/' + PAGE_A].sort());
  assert.deepEqual(ui.state.errors, []);
});
