'use strict';
// Who else works on a page (presence.js): the editor names who else has the page open or is changing it; when somebody
// saves meanwhile, an editor without changes shows the page as saved now, and one with changes keeps them, says who
// saved, shows what they changed and merges the two.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, waitFor } = require('./harness');

const ROSA = { user: 'rosa', password: 'ein langes Passwort' }; // administrator
const EMIL = { user: 'emil', password: 'Emils neues Passwort 1' }; // editor
const PAGE = 'sites/blog/guide/a.yaml';
const FILES = {
  'sites/blog/guide/index.yaml': 'type: page\ntitle: Guide\n',
  [PAGE]: 'type: page\ntitle: Erste\nfields:\n  teaser: Vorher\n',
};

// Adds the account with roles, its password changed after the first sign-in; server.api() is rosa afterwards.
async function addAccount(server, account, roles) {
  await server.login(ROSA.user, ROSA.password);
  const first = account.password + ' erst';
  assert.equal((await server.api('POST', '/users', { username: account.user, roles, password: first })).status, 201);
  const cookie = await server.login(account.user, first);
  const res = await fetch(server.base + '/_camus/auth/password', {
    method: 'POST',
    headers: { Cookie: cookie, 'Content-Type': 'application/json' },
    body: JSON.stringify({ current: first, new: account.password }),
  });
  assert.equal(res.status, 204);
  await server.login(ROSA.user, ROSA.password);
}

// The editor of the page as one of the accounts; the test cleans up at the end.
async function openEditor(t, server, account) {
  const ui = await openUI(server, '#/edit/' + PAGE, { jar: await server.jarFor(account.user, account.password) });
  await server.login(ROSA.user, ROSA.password); // jarFor signed the test client in as the account
  ui.closeAfter(t, { junk: true });
  await ui.waitFor(() => ui.q('[data-view=edit] .editor-main'), 'the editor');
  return ui;
}

// The heartbeat at once instead of after its pause: as when the window comes to the front again.
const beatNow = (ui) => ui.doc.dispatchEvent(new ui.window.Event('visibilitychange'));
const presence = (ui) => ui.text(ui.q('[data-view=edit] .presence'));
const status = (ui) => ui.text(ui.q('[data-view=edit] .page-head .chip'));

// Saves the page as Emil through the API, as his editor would: from the version he read.
async function saveAsEmil(server, yaml) {
  await server.login(EMIL.user, EMIL.password);
  const now = (await server.api('GET', '/models/' + PAGE)).json;
  const saved = await server.api('PUT', '/models/' + PAGE, { yaml, version: now.version });
  await server.login(ROSA.user, ROSA.password);
  assert.equal(saved.status, 200, saved.text);
}

test('Who else works on the page: the names in the head of the editor, and who is changing it right now', async (t) => {
  const server = await startServer({ auth: ROSA, files: FILES });
  t.after(() => server.stop());
  await addAccount(server, EMIL, ['editor']);
  const rosa = await openEditor(t, server, ROSA);
  assert.equal(rosa.q('[data-view=edit] .presence').hidden, true, 'alone: no line');
  const emil = await openEditor(t, server, EMIL);
  await emil.waitFor(() => /rosa hat diese Seite offen/.test(presence(emil)), 'Emil sieht Rosa');
  beatNow(rosa);
  await rosa.waitFor(() => /emil hat diese Seite offen/.test(presence(rosa)), 'Rosa sieht Emil');

  // Emil changes the title: his draft begins, and Rosa sees that he is changing the page
  emil.set(emil.q('input[aria-label=Titel]'), 'Emils Titel');
  await emil.waitFor(() => status(emil) === 'Entwurf, noch nicht gespeichert', "Emil's draft");
  await waitFor(
    async () => {
      beatNow(rosa);
      return /emil ändert diese Seite gerade/.test(presence(rosa));
    },
    { what: 'Rosa sees that Emil is changing it' },
  );
  assert.ok(rosa.q('.presence-person.changing[data-user=emil]'));

  // Emil leaves the editor and keeps his draft: Rosa sees his unsaved changes, though he is gone
  await emil.go('#/content/blog/guide');
  await emil.waitFor(() => emil.dialog() && /Entwurf behalten\?/.test(emil.text(emil.dialog())), 'the question');
  emil.click(emil.byText('.dialog footer button', 'Entwurf behalten'));
  await waitFor(
    async () => {
      beatNow(rosa);
      return /emil hat ungespeicherte Änderungen an dieser Seite vom/.test(presence(rosa));
    },
    { what: "Rosa sees Emil's draft" },
  );
});

test('Saved while the editor is open: without changes the new version, with changes a note', async (t) => {
  const server = await startServer({ auth: ROSA, files: FILES });
  t.after(() => server.stop());
  await addAccount(server, EMIL, ['editor']);
  const rosa = await openEditor(t, server, ROSA);

  // Rosa changed nothing: her editor shows the page as Emil saved it, and says so
  await saveAsEmil(server, 'type: page\ntitle: Von Emil\nfields:\n  teaser: Vorher\n');
  beatNow(rosa);
  await rosa.waitFor(() => rosa.q('input[aria-label=Titel]').value === 'Von Emil', 'Rosa sieht Emils Fassung');
  assert.ok(
    rosa
      .toasts()
      .some((x) => /emil hat diese Seite gespeichert .*Du siehst die Seite jetzt so, wie sie gespeichert ist/.test(x)),
    rosa.toasts().join(' | '),
  );
  assert.equal(status(rosa), 'Gespeichert');

  // Rosa changes the title; meanwhile Emil saves the teaser: her changes stay, a note says who saved
  rosa.set(rosa.q('input[aria-label=Titel]'), 'Von Rosa');
  await waitFor(async () => (await server.api('GET', '/models/' + PAGE + '?draft=1')).json.draft, {
    what: "Rosa's draft",
  });
  await saveAsEmil(server, 'type: page\ntitle: Von Emil\nfields:\n  teaser: Nachher\n');
  beatNow(rosa);
  const note = await rosa.waitFor(() => rosa.q('[data-info=saved-meanwhile]'), 'the note');
  assert.match(rosa.text(note), /emil hat diese Seite gespeichert .*Deine Änderungen bleiben/);
  assert.equal(status(rosa), 'Entwurf – die Seite wurde inzwischen gespeichert');
  assert.equal(rosa.q('input[aria-label=Titel]').value, 'Von Rosa', "Rosa's change stays in the form");

  // what Emil changed: the teaser, field by field
  rosa.click(rosa.q('[data-act=their-changes]', note));
  const shown = await rosa.waitFor(() => rosa.q('.dialog .their-changes .history-change'), 'what has changed');
  assert.match(rosa.text(shown), /Vorher/);
  assert.match(rosa.text(shown), /Nachher/);
  assert.doesNotMatch(rosa.text(rosa.dialog()), /Von Rosa/, "only Emil's change, not Rosa's");
  rosa.click(rosa.byText('.dialog footer button', 'Schließen'));
  await rosa.waitFor(() => !rosa.dialog(), 'zu');

  // merging: Rosa's title and Emil's teaser, without a question
  rosa.click(rosa.q('[data-act=merge]', note));
  await rosa.waitFor(
    () => rosa.dialog() && /ohne Rückfrage zusammenführen/.test(rosa.text(rosa.dialog())),
    'the dialog of the merge',
  );
  rosa.click(rosa.byText('.dialog footer button', 'Zusammenführen'));
  await waitFor(() => /title: Von Rosa/.test(server.read(PAGE)) && /teaser: Nachher/.test(server.read(PAGE)), {
    what: 'saved merged',
  });
  await rosa.waitFor(() => status(rosa) === 'Gespeichert' && !rosa.q('[data-info=saved-meanwhile]'), 'saved');
});

test('Saving although somebody saved in between: the question names who saved, and shows what', async (t) => {
  const server = await startServer({ auth: ROSA, files: FILES });
  t.after(() => server.stop());
  await addAccount(server, EMIL, ['editor']);
  const rosa = await openEditor(t, server, ROSA);
  rosa.set(rosa.q('input[aria-label=Titel]'), 'Von Rosa');
  await waitFor(async () => (await server.api('GET', '/models/' + PAGE + '?draft=1')).json.draft, {
    what: "Rosa's draft",
  });
  await saveAsEmil(server, 'type: page\ntitle: Erste\nfields:\n  teaser: Nachher\n');
  // Rosa saves before her editor heard of it
  rosa.click(rosa.byText('button', 'Speichern'));
  const asked = await rosa.waitFor(
    () => rosa.dialog() && /Die Seite hat sich geändert/.test(rosa.text(rosa.dialog())) && rosa.dialog(),
    'the question',
  );
  assert.match(rosa.text(asked), /emil hat diese Seite gespeichert/);
  rosa.click(rosa.q('.their-changes-box > summary', asked));
  await rosa.waitFor(() => /Nachher/.test(rosa.text(rosa.q('.their-changes', asked))), "Emil's change");
  rosa.click(rosa.byText('.dialog footer button', 'Abbrechen'));
  await rosa.waitFor(() => !rosa.dialog(), 'zu');
});

test('In the page: the bar names who else is there; without changes the page loads again, with changes a note', async (t) => {
  const server = await startServer({ auth: ROSA, files: FILES });
  t.after(() => server.stop());
  await addAccount(server, EMIL, ['editor']);
  const emil = await openEditor(t, server, EMIL);
  // the page in its real view as Rosa, as it loads (session: what the page before left in the session storage)
  const openPage = async (session) => {
    const ui = await openUI(server, '', {
      url: '/guide/a',
      ready: '.camus-bar',
      jar: await server.jarFor(ROSA.user, ROSA.password),
      session,
    });
    ui.closeAfter(t);
    return ui;
  };
  const people = (ui) => ui.q('.camus-bar .camus-people');
  const toasts = (ui) => ui.qa('.camus-toast').map((x) => ui.text(x));
  let rosa = await openPage();
  await rosa.waitFor(() => people(rosa) && !people(rosa).hidden, 'who else is there');
  assert.equal(rosa.text(people(rosa)), 'emil hat diese Seite offen');
  beatNow(emil);
  await emil.waitFor(() => /rosa hat diese Seite offen/.test(presence(emil)), 'Emil sees Rosa in the page');

  // Emil saves; Rosa changed nothing: the page loads again as saved, and says so once it is there
  await saveAsEmil(server, 'type: page\ntitle: Von Emil\nfields:\n  teaser: Vorher\n');
  beatNow(rosa);
  await rosa.waitFor(() => rosa.state.navigations.length > 0, 'the page loads again');
  const notice = rosa.window.sessionStorage.getItem('camus.inline.saved');
  assert.match(notice, /^emil hat diese Seite gespeichert/);
  rosa = await openPage({ 'camus.inline.saved': notice });
  await rosa.waitFor(
    () => toasts(rosa).some((x) => x === notice + ' Du siehst die Seite jetzt so, wie sie gespeichert ist.'),
    'the note after loading again',
  );
  assert.equal(rosa.window.sessionStorage.getItem('camus.inline.saved'), null, 'only once');

  // with a change of Rosa's, the page stays, and a note says who saved
  rosa.type(rosa.q('[data-camus-field=title]'), 'Von Rosa');
  await waitFor(async () => (await server.api('GET', '/models/' + PAGE + '?draft=1')).json.draft, {
    what: "Rosa's draft",
  });
  await saveAsEmil(server, 'type: page\ntitle: Von Emil\nfields:\n  teaser: Nachher\n');
  beatNow(rosa);
  await rosa.waitFor(
    () => toasts(rosa).some((x) => /^emil hat diese Seite gespeichert .*Deine Änderungen bleiben/.test(x)),
    'the note',
  );
  assert.equal(
    rosa.text(rosa.q('.camus-bar .camus-status .camus-long')),
    'Entwurf – die Seite wurde inzwischen gespeichert',
  );
  assert.equal(rosa.state.navigations.length, 0, 'the page stays');
});

test('Overwritten: whoever loses changes learns it in the editor and on the dashboard, until it is seen', async (t) => {
  const server = await startServer({ auth: ROSA, files: FILES });
  t.after(() => server.stop());
  await addAccount(server, EMIL, ['editor']);
  const rosa = await openEditor(t, server, ROSA);
  rosa.set(rosa.q('input[aria-label=Titel]'), 'Von Rosa');
  await waitFor(async () => (await server.api('GET', '/models/' + PAGE + '?draft=1')).json.draft, {
    what: "Rosa's draft",
  });
  await saveAsEmil(server, 'type: page\ntitle: Von Emil\nfields:\n  teaser: Vorher\n');

  // Rosa saves her draft anyway: the question says that Emil hears of it
  rosa.click(rosa.byText('button', 'Speichern'));
  const asked = await rosa.waitFor(
    () => rosa.dialog() && /Die Seite hat sich geändert/.test(rosa.text(rosa.dialog())) && rosa.dialog(),
    'the question',
  );
  assert.match(rosa.text(asked), /emil erfährt, welche Änderungen verloren gehen\./);
  rosa.click(rosa.byText('.dialog footer button', 'Entwurf trotzdem speichern'));
  await waitFor(() => /title: Von Rosa/.test(server.read(PAGE)), { what: "Rosa's version is saved" });

  // Emil's dashboard says so
  const dashboard = await openUI(server, '#/dashboard', { jar: await server.jarFor(EMIL.user, EMIL.password) });
  dashboard.closeAfter(t);
  const entry = await dashboard.waitFor(() => dashboard.q('[data-card=overwritten] [data-notice]'), 'the card');
  assert.match(
    dashboard.text(entry),
    /^Von Emil.*rosa hat diese Seite gespeichert, ohne deine Änderungen gesehen zu haben \(.*\)\. Von deinen Änderungen sind diese verloren: title\./,
  );

  // the page edited in place: its bar says so, and a click tells what
  const inPage = await openUI(server, '', {
    url: '/guide/a',
    ready: '.camus-bar',
    jar: await server.jarFor(EMIL.user, EMIL.password),
  });
  inPage.closeAfter(t);
  const chip = await inPage.waitFor(() => {
    const found = inPage.q('.camus-bar .camus-told');
    return found && !found.hidden && found;
  }, 'the note in the bar');
  assert.equal(inPage.text(chip), 'Deine Änderungen überschrieben');
  inPage.click(chip);
  const said = await inPage.waitFor(() => inPage.q('.camus-dialog'), 'what was overwritten');
  assert.match(
    inPage.text(said),
    /rosa hat diese Seite gespeichert, ohne deine Änderungen gesehen zu haben .*: title\./,
  );
  inPage.click(inPage.byText('.camus-dialog button', 'Später'));
  await inPage.waitFor(() => !inPage.q('.camus-dialog'), 'zu');

  // and so does Emil's editor of the page, until Emil has seen it
  const emil = await openEditor(t, server, EMIL);
  const told = await emil.waitFor(() => emil.q('[data-info=overwritten]'), 'the note in the editor');
  assert.match(emil.text(told), /rosa hat diese Seite gespeichert, ohne deine Änderungen gesehen zu haben/);
  emil.click(emil.q('[data-act=notice-seen]', told));
  await emil.waitFor(() => !emil.q('[data-info=overwritten]'), 'gesehen');
  assert.deepEqual((await server.api('GET', '/notices')).json, [], 'Rosa wurde nichts gesagt');
  await server.login(EMIL.user, EMIL.password);
  const left = (await server.api('GET', '/notices')).json;
  await server.login(ROSA.user, ROSA.password);
  assert.deepEqual(left, [], 'Emil has seen it');
});
