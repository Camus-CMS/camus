'use strict';
// The four-eyes approval: changes are submitted, and somebody who neither submitted them nor wrote any of them approves
// them; an emergency goes live at once and is confirmed afterwards.
const test = require('node:test');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { startServer, openUI } = require('./harness');

const ADMIN = { user: 'rosa', password: 'ein langes Passwort' };
const EMIL = { user: 'emil', password: 'Emils neues Passwort 1' }; // editor
const BERT = { user: 'bert', password: 'Berts neues Passwort 1' }; // editor and publisher
const PIA = { user: 'pia', password: 'Pias neues Passwort 1' }; // publisher, without the role editor

// A server with the built-in login, a required approval (unless required is false) and the accounts of emil and bert.
// Everything is live once: rosa published it in an emergency, and bert confirmed it (without an approval, rosa simply
// published it). Afterwards server.api() is rosa.
async function approvalServer(t, required = true) {
  const server = await startServer({ auth: ADMIN, config: required ? 'approval: {required: true}' : '' });
  t.after(() => server.stop());
  await addAccount(server, EMIL, ['editor']);
  await addAccount(server, BERT, ['editor', 'publisher']);
  if (!required) {
    assert.equal((await server.api('POST', '/publish', {})).status, 201);
    return server;
  }
  assert.equal((await server.api('POST', '/publish', {})).status, 403, 'without an approval nothing goes live');
  const start = await server.api('POST', '/publish', { emergency: 'the first state' });
  assert.equal(start.status, 201);
  await server.login(BERT.user, BERT.password);
  assert.equal((await server.api('POST', '/approvals/' + start.json.id + '/confirm', {})).status, 200);
  await server.login(ADMIN.user, ADMIN.password);
  return server;
}

// Adds the account with roles, its password changed after the first sign-in; server.api() is rosa afterwards.
async function addAccount(server, account, roles) {
  await server.login(ADMIN.user, ADMIN.password);
  const first = account.password + ' erst';
  assert.equal((await server.api('POST', '/users', { username: account.user, roles, password: first })).status, 201);
  const cookie = await server.login(account.user, first);
  const res = await fetch(server.base + '/_camus/auth/password', {
    method: 'POST',
    headers: { Cookie: cookie, 'Content-Type': 'application/json' },
    body: JSON.stringify({ current: first, new: account.password }),
  });
  assert.equal(res.status, 204);
  await server.login(ADMIN.user, ADMIN.password);
}

// A session of the UI as one of the accounts; the test cleans up at the end.
async function open(t, server, account, hash) {
  const ui = await openUI(server, hash, { jar: await server.jarFor(account.user, account.password) });
  await server.login(ADMIN.user, ADMIN.password); // jarFor signed the test client in as the account
  ui.closeAfter(t, { junk: true });
  return ui;
}

// a picture of one pixel
const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);

const dialogButton = (ui, label) => ui.qa('.dialog footer button').find((b) => ui.text(b) === label);
const lastDialog = (ui) => ui.qa('.dialog').pop();

test('Four eyes: Emil submits but does not approve; Bert approves, and it is live', async (t) => {
  const server = await approvalServer(t);
  const emil = await open(t, server, EMIL, '#/approvals');
  await emil.waitFor(() => emil.text(emil.q('[data-view=approvals]')).includes('Nichts wartet'), 'nothing yet');
  // Emil changes the page in his name, as the editor saves it
  const cookie = emil.jar.getCookieStringSync(server.base);
  const address = server.base + '/_camus/api/resources/sites/blog/index.yaml';
  const page = await (await fetch(address, { headers: { Cookie: cookie } })).text();
  const saved = await fetch(address, {
    method: 'PUT',
    headers: { Cookie: cookie, Origin: server.base },
    body: page.replace(/^title: .*$/m, 'title: Neuer Blog-Titel'),
  });
  assert.equal(saved.status, 204);

  await emil.go('#/changes');
  await emil.waitFor(() => emil.q('.card[data-scope="site:blog"] footer button'), 'the group of the blog');
  const button = emil.q('.card[data-scope="site:blog"] footer button');
  assert.equal(emil.text(button), 'Prüfen & einreichen');
  emil.click(button);
  await emil.waitFor(() => dialogButton(emil, 'Zur Freigabe einreichen'), 'the dialog');
  assert.ok(!dialogButton(emil, 'Notfall: sofort veröffentlichen …'), 'an editor has no emergency');
  emil.set(emil.q('.dialog input[type=text]'), 'Neuer Titel');
  emil.click(dialogButton(emil, 'Zur Freigabe einreichen'));
  await emil.waitFor(() => emil.toasts().some((x) => /Zur Freigabe eingereicht/.test(x)), 'eingereicht');
  await emil.waitFor(() => emil.q('[data-info=approvals]'), 'the note on the request');
  assert.equal(emil.text(emil.q('[data-info=approvals]')), '1 Antrag wartet auf Freigabe');

  await emil.go('#/approvals');
  await emil.waitFor(() => emil.q('[data-view=approvals] .card[data-request]'), 'the request');
  const mine = emil.q('[data-view=approvals] .card[data-request]');
  assert.equal(emil.text(mine.querySelector('h3')), 'Neuer Titel');
  assert.ok(mine.querySelector('[data-act=approve]').disabled, 'Emil does not approve what he submitted');
  assert.match(emil.text(mine.querySelector('[data-info=refusal]')), /selbst eingereicht/);
  assert.ok(mine.querySelector('[data-act=withdraw]'), 'he can withdraw it');
  assert.ok(!mine.querySelector('[data-act=reject]'), 'rejecting only with the role publisher');

  const bert = await open(t, server, BERT, '#/approvals');
  await bert.waitFor(() => bert.q('[data-view=approvals] .card[data-request]'), "the request at Bert's");
  const card = bert.q('[data-view=approvals] .card[data-request]');
  assert.match(bert.text(card.querySelector('[data-info=authors]')), /Änderungen von: emil/);
  // the counter in the menu comes with a request of its own
  await bert.waitFor(() => bert.text(bert.q('#approvals-count')) === '1', 'Bert has something to decide');
  // the changes of the release, each leading to the review of the request at that change
  bert.click(card.querySelector('details summary'));
  card.querySelector('details').open = true;
  card.querySelector('details').dispatchEvent(new bert.window.Event('toggle'));
  const review = '#/approvals/' + card.dataset.request;
  await bert.waitFor(
    () => card.querySelector('li.change a[href="' + review + '?path=%2Fsites%2Fblog%2Findex.yaml"]'),
    'the changes',
  );
  assert.equal(card.querySelector('footer [data-act=review]').getAttribute('href'), review);

  bert.click(card.querySelector('[data-act=approve]'));
  await bert.waitFor(() => dialogButton(bert, 'Freigeben'), 'the dialog');
  bert.set(bert.q('.dialog textarea'), 'passt');
  bert.click(dialogButton(bert, 'Freigeben'));
  await bert.waitFor(() => bert.toasts().some((x) => /Freigegeben: Das Release ist live/.test(x)), 'freigegeben');
  await bert.waitFor(() => bert.q('table.approvals tr[data-request]'), 'under "Decided"');
  assert.match(bert.text(bert.q('table.approvals tbody tr')), /Neuer Titel.*emil.*freigegeben.*bert.*passt/);

  const activations = (await server.api('GET', '/activations')).json;
  const last = activations[activations.length - 1];
  assert.equal(last.by, 'bert');
  assert.equal(last.release_id, card.dataset.request);
  assert.equal(last.approval, card.dataset.request);
});

test('Review: Bert looks at every change, the page in its fields and side by side, the image before and after, the metadata line by line, and approves there', async (t) => {
  const server = await approvalServer(t);
  const emil = await open(t, server, EMIL, '#/approvals');
  await emil.waitFor(() => emil.text(emil.q('[data-view=approvals]')).includes('Nichts wartet'), 'nothing yet');
  await saveTitle(emil, server, 'Geprüfter Titel');
  server.write('sites/blog/media/punkt.png', PNG); // a picture and its metadata, put there outside of Camus
  server.write('sites/blog/media/_meta/punkt.png.yaml', 'alt: Ein Punkt\n');
  const cookie = emil.jar.getCookieStringSync(server.base);
  const res = await fetch(server.base + '/_camus/api/approvals', {
    method: 'POST',
    headers: { Cookie: cookie, Origin: server.base, 'Content-Type': 'application/json' },
    body: JSON.stringify({ sites: ['blog'], message: 'Zum Prüfen' }),
  });
  assert.equal(res.status, 201);
  const { id } = await res.json();
  const base = (await server.api('GET', '/approvals/' + id)).json;
  assert.equal(base.state, 'pending');

  // Emil sees his request in its review as well, but does not approve it there either.
  await emil.go('#/approvals/' + id);
  await emil.waitFor(() => emil.q('[data-view=review] .review-changes .history-version'), "Emil's review page");
  assert.ok(emil.q('[data-view=review] [data-act=approve]').disabled, 'not what he submitted');
  assert.match(emil.text(emil.q('[data-view=review] [data-info=refusal]')), /selbst eingereicht/);

  const bert = await open(t, server, BERT, '#/approvals/' + id);
  const view = () => bert.q('[data-view=review]');
  const rows = () => bert.qa('.review-changes .history-version');
  await bert.waitFor(() => rows().length >= 3, 'the changes of the request');
  assert.equal(bert.text(view().querySelector('h1')), 'Zum Prüfen');
  assert.match(bert.text(view().querySelector('[data-info=authors]')), /Änderungen von: emil/);
  assert.ok(view().querySelector('[data-info=external]'), 'the image and the metadata came from outside');
  const paths = rows().map((row) => row.dataset.path);
  for (const path of [
    '/sites/blog/index.yaml',
    '/sites/blog/media/punkt.png',
    '/sites/blog/media/_meta/punkt.png.yaml',
  ])
    assert.ok(paths.includes(path), path + ' unter ' + paths.join(', '));
  const live = view().querySelector('[data-act=live-view]');
  assert.equal(bert.text(live), 'Ansehen wie live');
  assert.equal(live.getAttribute('href'), '/_camus/preview-release/' + id + '/blog/');
  assert.equal(live.getAttribute('target'), '_blank');

  // The page: its title as it was and as it was submitted, then the two side by side, each from its release.
  const row = (path) => bert.q('.review-changes .history-version[data-path="' + path + '"]');
  bert.click(row('/sites/blog/index.yaml'));
  await bert.waitFor(() => bert.q('.history-change'), 'the fields of the page');
  assert.match(bert.text(bert.q('.history-change')), /Titel.*Geprüfter Titel/);
  assert.equal(bert.window.location.hash, '#/approvals/' + id + '?path=%2Fsites%2Fblog%2Findex.yaml');
  assert.equal(row('/sites/blog/index.yaml').getAttribute('aria-pressed'), 'true');
  bert.click(bert.byText('.history-compare-head button', 'Nebeneinander'));
  await bert.waitFor(() => bert.qa('.history-pane iframe').length === 2, 'the two pages');
  const frames = bert.qa('.history-pane iframe').map((frame) => frame.getAttribute('src'));
  const activations = (await server.api('GET', '/activations')).json;
  assert.deepEqual(frames, [
    '/_camus/preview-release/' + activations[activations.length - 1].release_id + '/blog/',
    '/_camus/preview-release/' + id + '/blog/',
  ]);
  bert.click(bert.byText('.history-compare-head button', 'Felder'));
  await bert.waitFor(() => bert.q('.history-change'), 'the fields again');

  // The picture is new: nothing before, the picture of the release after.
  bert.click(row('/sites/blog/media/punkt.png'));
  await bert.waitFor(() => bert.q('.history-pane img'), 'the image');
  assert.match(bert.text(bert.q('.history-pane[data-state=before]')), /Die Datei ist neu/);
  assert.equal(
    bert.q('.history-pane[data-state=submitted] img').getAttribute('src'),
    '/_camus/api/releases/' + id + '/files/sites/blog/media/punkt.png',
  );

  // Its metadata line by line, read from the release.
  bert.click(row('/sites/blog/media/_meta/punkt.png.yaml'));
  await bert.waitFor(() => bert.q('.diff-line.add'), 'the lines of the metadata');
  assert.equal(bert.text(bert.q('.diff-line.add')), '+ alt: Ein Punkt');

  // Through all of them with "Next", each marked once it was looked at.
  bert.click(rows()[0]);
  for (let i = 1; i < rows().length; i++) {
    await bert.waitFor(() => !bert.q('[data-act=next]').disabled, 'weiter');
    bert.click(bert.q('[data-act=next]'));
  }
  await bert.waitFor(() => bert.q('[data-act=next]').disabled, 'the last change');
  assert.equal(bert.qa('.review-changes [data-info=seen]').length, rows().length, 'all looked at');
  assert.equal(
    bert.text(view().querySelector('.review-side [data-info=seen]')),
    'Angesehen: ' + rows().length + ' von ' + rows().length,
  );

  // Approved from here: the review says so, and it offers nothing to decide any more.
  bert.click(view().querySelector('[data-act=approve]'));
  await bert.waitFor(() => dialogButton(bert, 'Freigeben'), 'the dialog');
  bert.click(dialogButton(bert, 'Freigeben'));
  await bert.waitFor(() => bert.toasts().some((x) => /Freigegeben: Das Release ist live/.test(x)), 'freigegeben');
  await bert.waitFor(() => bert.text(view().querySelector('.review-head .chip')) === 'freigegeben', 'entschieden');
  assert.ok(!view().querySelector('[data-act=approve]'), 'nichts mehr zu entscheiden');
  assert.equal(bert.text(view().querySelector('[data-act=live-view]')), 'Ansehen wie eingereicht');
  assert.equal(bert.window.location.hash.split('?')[0], '#/approvals/' + id);

  // A request that is not there says so.
  await bert.go('#/approvals/20200101T000000Z-deadbeef');
  await bert.waitFor(() => view() && view().querySelector('.banner.error'), 'no request');
});

test('Without write access: Pia, publisher only, sees only the approvals, reviews the request and approves it', async (t) => {
  const server = await approvalServer(t);
  await addAccount(server, PIA, ['publisher']);
  const emil = await open(t, server, EMIL, '#/approvals');
  await emil.waitFor(() => emil.text(emil.q('[data-view=approvals]')).includes('Nichts wartet'), 'nothing yet');
  await saveTitle(emil, server, 'Von Pia geprüft');
  const res = await fetch(server.base + '/_camus/api/approvals', {
    method: 'POST',
    headers: {
      Cookie: emil.jar.getCookieStringSync(server.base),
      Origin: server.base,
      'Content-Type': 'application/json',
    },
    body: JSON.stringify({ sites: ['blog'], message: 'Für Pia' }),
  });
  assert.equal(res.status, 201);
  const { id } = await res.json();

  // Whatever she opens, she gets the approvals, and they alone in the navigation; no sites to choose, no help.
  const pia = await open(t, server, PIA, '#/content/blog');
  const card = () => pia.q('[data-view=approvals] .card');
  await pia.waitFor(() => card() && card().querySelector('[data-act=approve]'), 'the approvals');
  assert.equal(pia.window.location.hash, '#/approvals');
  assert.deepEqual(
    pia.qa('#nav [data-nav]').map((item) => item.dataset.nav),
    ['approvals'],
  );
  assert.ok(pia.q('#site-select').closest('label').hidden, 'no site to choose');
  assert.ok(!pia.q('#help'), 'no help she may not use');
  assert.ok(!card().querySelector('[data-act=approve]').disabled, 'she may approve');

  // The review shows her the page as it was and as it was submitted.
  pia.click(card().querySelector('[data-act=review]'));
  const view = () => pia.q('[data-view=review]');
  await pia.waitFor(() => view() && view().querySelector('.review-changes .history-version'), 'the review page');
  pia.click(pia.q('.review-changes .history-version[data-path="/sites/blog/index.yaml"]'));
  await pia.waitFor(() => pia.q('.history-change'), 'the fields of the page');
  assert.match(pia.text(pia.q('.history-change')), /Titel.*Von Pia geprüft/);
  const live = await fetch(server.base + view().querySelector('[data-act=live-view]').getAttribute('href'), {
    headers: { Cookie: pia.jar.getCookieStringSync(server.base) },
  });
  assert.equal(live.status, 200);
  assert.match(await live.text(), /Von Pia geprüft/);

  // She approves, and it is live.
  pia.click(view().querySelector('[data-act=approve]'));
  await pia.waitFor(() => dialogButton(pia, 'Freigeben'), 'the dialog');
  pia.click(dialogButton(pia, 'Freigeben'));
  await pia.waitFor(() => pia.toasts().some((x) => /Freigegeben: Das Release ist live/.test(x)), 'freigegeben');
  assert.equal((await server.api('GET', '/approvals/' + id)).json.state, 'approved');

  // Another view leads back to the approvals; nothing she asked for was refused.
  await pia.go('#/changes');
  await pia.waitFor(() => pia.q('[data-view=approvals]'), 'back to the approvals');
  assert.equal(pia.window.location.hash, '#/approvals');
  await pia.settle();
  assert.deepEqual(
    pia.state.responses.filter((r) => r.status === 403).map((r) => r.path),
    [],
  );
});

// Saves a new title of the blog's home page in the name of who is signed in to ui, as the editor saves it.
async function saveTitle(ui, server, title) {
  const cookie = ui.jar.getCookieStringSync(server.base);
  const address = server.base + '/_camus/api/resources/sites/blog/index.yaml';
  const page = await (await fetch(address, { headers: { Cookie: cookie } })).text();
  const saved = await fetch(address, {
    method: 'PUT',
    headers: { Cookie: cookie, Origin: server.base },
    body: page.replace(/^title: .*$/m, 'title: ' + title),
  });
  assert.equal(saved.status, 204);
}

test('What is submitted waits: no second submission; after a change, submitting again replaces the request', async (t) => {
  const server = await approvalServer(t);
  const emil = await open(t, server, EMIL, '#/approvals');
  await emil.waitFor(() => emil.text(emil.q('[data-view=approvals]')).includes('Nichts wartet'), 'nothing yet');
  await saveTitle(emil, server, 'Erster Titel');
  await emil.go('#/changes');
  const blog = () => emil.q('.card[data-scope="site:blog"]');
  await emil.waitFor(() => blog() && blog().querySelector('footer button'), 'the group of the blog');
  emil.click(blog().querySelector('footer button'));
  await emil.waitFor(() => dialogButton(emil, 'Zur Freigabe einreichen'), 'the dialog');
  emil.set(emil.q('.dialog input[type=text]'), 'Erster Versuch');
  emil.click(dialogButton(emil, 'Zur Freigabe einreichen'));
  await emil.waitFor(() => emil.toasts().some((x) => /Zur Freigabe eingereicht/.test(x)), 'eingereicht');

  // The blog waits: no button to submit it again, but the way to the request.
  await emil.waitFor(() => blog() && blog().querySelector('[data-info=waits]'), 'the group waits');
  assert.equal(emil.text(blog().querySelector('[data-info=waits]')), 'wartet auf Freigabe');
  assert.ok(!blog().querySelector('footer button'), 'nichts mehr einzureichen');
  assert.equal(emil.text(blog().querySelector('footer [data-act=to-approvals]')), 'Zum Antrag');
  assert.ok(blog().querySelector('li.change [data-info=pending]'), 'the page waits');
  assert.ok(emil.byText('button', 'Alles zur Freigabe einreichen').disabled, 'everything waits already');

  // In the history of the page the working state is compared with the live one, and the request waits above it.
  await emil.go('#/history/sites/blog/index.yaml');
  await emil.waitFor(() => emil.qa('.history-version').length === 3, 'Arbeitsstand, Antrag, Live-Stand');
  const states = emil.qa('.history-version').map((b) => emil.text(b));
  assert.match(states[0], /Arbeitsstand.*Geändert.*eingereicht/);
  assert.match(states[1], /Erster Versuch.*wartet auf Freigabe/);
  assert.match(states[2], /live/);
  await emil.waitFor(() => emil.q('.history-change'), 'the difference from what is live');
  assert.match(emil.text(emil.q('.history-change')), /Erster Titel/);
  const against = emil.q('.history-compare-head select');
  assert.match(emil.text(against.options[against.selectedIndex]), /\(live\)/, 'compared with what is live');
  emil.click(emil.qa('.history-version')[1]);
  await emil.waitFor(() => /wartet auf Freigabe/.test(emil.text(emil.q('.history-compare h2'))), 'the request');
  await emil.waitFor(() => emil.q('.history-change'), 'it too against what is live');
  await emil.go('#/changes');
  await emil.waitFor(() => blog() && blog().querySelector('[data-info=waits]'), 'the changes again');

  // Emil changes the page again: it can be submitted anew, which replaces the request.
  await saveTitle(emil, server, 'Zweiter Titel');
  emil.click(emil.byText('button', 'Neu laden'));
  await emil.waitFor(() => blog() && blog().querySelector('[data-info=partly]'), 'changed since');
  assert.ok(blog().querySelector('li.change [data-info=pending-changed]'), 'the page has changed since');
  emil.click(blog().querySelector('footer button'));
  await emil.waitFor(() => dialogButton(emil, 'Neu einreichen'), 'the dialog to submit again');
  assert.match(
    emil.text(emil.q('.dialog [data-info=replaces]')),
    /ersetzt den wartenden Antrag „Erster Versuch“ von emil/,
  );
  emil.set(emil.q('.dialog input[type=text]'), 'Zweiter Versuch');
  // a message of its own: that of the first submission may be gone by now (a message stays four seconds)
  const earlier = new Set(emil.qa('.toast'));
  emil.click(dialogButton(emil, 'Neu einreichen'));
  await emil.waitFor(
    () => emil.qa('.toast').some((x) => !earlier.has(x) && /Zur Freigabe eingereicht/.test(emil.text(x))),
    'neu eingereicht',
  );

  await emil.go('#/approvals');
  await emil.waitFor(() => emil.q('table.approvals tr[data-request]'), 'the replaced request');
  assert.deepEqual(
    emil.qa('[data-view=approvals] .card[data-request] h3').map((x) => emil.text(x)),
    ['Zweiter Versuch'],
    'only the new request waits',
  );
  assert.match(emil.text(emil.q('table.approvals tbody tr')), /Erster Versuch.*emil.*ersetzt/);
});

test('Emergency: Rosa publishes at once with a reason, Bert confirms afterwards', async (t) => {
  const server = await approvalServer(t);
  server.write(
    'sites/blog/index.yaml',
    server.read('sites/blog/index.yaml').replace(/^title: .*$/m, 'title: Korrigiert'),
  );
  const rosa = await open(t, server, ADMIN, '#/changes');
  await rosa.waitFor(() => rosa.q('.card[data-scope="site:blog"] footer button'), 'the group of the blog');
  rosa.click(rosa.q('.card[data-scope="site:blog"] footer button'));
  await rosa.waitFor(() => dialogButton(rosa, 'Notfall: sofort veröffentlichen …'), 'the dialog with the emergency');
  rosa.click(dialogButton(rosa, 'Notfall: sofort veröffentlichen …'));
  await rosa.waitFor(() => rosa.qa('.dialog').length === 2, 'the dialog of the emergency');
  rosa.click(
    [...lastDialog(rosa).querySelectorAll('footer button')].find((b) => rosa.text(b) === 'Jetzt veröffentlichen'),
  );
  await rosa.waitFor(() => rosa.toasts().some((x) => /Sag, warum/.test(x)), 'not without a reason');
  rosa.set(lastDialog(rosa).querySelector('textarea'), 'falscher Zinssatz');
  rosa.click(
    [...lastDialog(rosa).querySelectorAll('footer button')].find((b) => rosa.text(b) === 'Jetzt veröffentlichen'),
  );
  await rosa.waitFor(() => rosa.toasts().some((x) => /Im Notfall veröffentlicht/.test(x)), 'published');
  await rosa.waitFor(() => !rosa.q('.dialog'), 'beide Dialoge zu');

  await rosa.go('#/releases');
  await rosa.waitFor(() => rosa.q('.timeline li .chip'), 'the activations');
  assert.match(rosa.text(rosa.q('.timeline li')), /Notfall.*falscher Zinssatz/);

  const bert = await open(t, server, BERT, '#/approvals');
  await bert.waitFor(() => bert.q('[data-view=approvals] .card[data-request]'), 'the emergency');
  const card = bert.q('[data-view=approvals] .card[data-request]');
  assert.match(bert.text(card), /Notfall, zu bestätigen/);
  assert.match(bert.text(card), /Grund: falscher Zinssatz/);
  bert.click(card.querySelector('[data-act=confirm]'));
  await bert.waitFor(() => dialogButton(bert, 'Bestätigen'), 'the dialog');
  bert.click(dialogButton(bert, 'Bestätigen'));
  await bert.waitFor(() => bert.toasts().some((x) => /Bestätigt/.test(x)), 'confirmed');
  await bert.waitFor(
    () => bert.text(bert.q('[data-view=approvals]')).includes('Nichts wartet auf Freigabe'),
    'erledigt',
  );
});

test('Reverting a submitted change: the dialog names the request, the request the reverted page; withdrawing it comes along', async (t) => {
  const server = await approvalServer(t);
  const emil = await open(t, server, EMIL, '#/approvals');
  await emil.waitFor(() => emil.text(emil.q('[data-view=approvals]')).includes('Nichts wartet'), 'nothing yet');
  await saveTitle(emil, server, 'Eingereichter Titel');
  const cookie = emil.jar.getCookieStringSync(server.base);
  const submitted = await fetch(server.base + '/_camus/api/approvals', {
    method: 'POST',
    headers: { Cookie: cookie, Origin: server.base, 'Content-Type': 'application/json' },
    body: JSON.stringify({ sites: ['blog'], message: 'Erster' }),
  });
  assert.equal(submitted.status, 201);

  // Taking it back: the dialog says that the request stays as it is.
  const undo = async (withdraw) => {
    await emil.go('#/approvals');
    await emil.go('#/changes');
    await emil.waitFor(() => emil.q('.card[data-scope="site:blog"] [data-act=revert]'), 'the page to revert');
    emil.click(emil.q('.card[data-scope="site:blog"] [data-act=revert]'));
    await emil.waitFor(() => emil.q('.dialog [data-info=pending]'), 'the note on the request');
    assert.match(emil.text(emil.q('.dialog [data-info=pending]')), /wartet auch im Antrag „Erster“ von emil/);
    if (withdraw) emil.check(emil.q('.dialog [data-info=pending] input[type=checkbox]'), true);
    emil.click(emil.qa('.dialog footer button').find((b) => /^Zurücknehmen/.test(emil.text(b))));
    await emil.waitFor(() => !emil.q('.dialog'), 'reverted');
  };
  await undo(false);

  const bert = await open(t, server, BERT, '#/approvals');
  await bert.waitFor(() => bert.q('[data-view=approvals] .card [data-info=diverged]'), 'the note in the request');
  assert.match(
    bert.text(bert.q('[data-info=diverged]')),
    /1 Datei dieses Antrags im Arbeitsstand erneut geändert oder zurückgenommen/,
  );

  // Changed and taken back once more, and this time the request goes with it.
  await saveTitle(emil, server, 'Noch einmal');
  await undo(true);
  await emil.waitFor(() => emil.toasts().some((x) => /Der Antrag „Erster“ ist zurückgezogen/.test(x)), 'withdrawn');
  await emil.go('#/approvals');
  await emil.waitFor(() => emil.text(emil.q('[data-view=approvals]')).includes('Nichts wartet'), 'nichts wartet mehr');
});

// A time hours ahead, as an <input type="datetime-local"> takes it: in the time zone of the browser, which is that of
// the test.
function ahead(hours) {
  const at = new Date(Date.now() + hours * 3600e3);
  const two = (n) => String(n).padStart(2, '0');
  const day = at.getFullYear() + '-' + two(at.getMonth() + 1) + '-' + two(at.getDate());
  return day + 'T' + two(at.getHours()) + ':' + two(at.getMinutes());
}

test('With a time: Emil submits for later, Bert approves for that time, moves it and then puts it live at once', async (t) => {
  const server = await approvalServer(t);
  const emil = await open(t, server, EMIL, '#/changes');
  await saveTitle(emil, server, 'Messe-Titel');
  await emil.go('#/approvals');
  await emil.go('#/changes');
  await emil.waitFor(() => emil.q('.card[data-scope="site:blog"] footer button'), 'the group of the blog');
  emil.click(emil.q('.card[data-scope="site:blog"] footer button'));
  await emil.waitFor(() => dialogButton(emil, 'Zur Freigabe einreichen'), 'the dialog');
  const when = emil.q('.dialog [data-info=when]');
  assert.match(emil.text(when), /Sobald es freigegeben ist/);
  emil.set(emil.q('.dialog input[type=text]'), 'Zur Messe');
  const later = ahead(1);
  emil.set(emil.q('input[type=datetime-local]', when), later);
  await emil.waitFor(() => /wenn es bis dahin jemand freigegeben hat/.test(emil.text(emil.q('.dialog'))), 'the note');
  emil.click(dialogButton(emil, 'Zur Freigabe einreichen'));
  await emil.waitFor(() => emil.toasts().some((x) => /Zur Freigabe eingereicht, live am/.test(x)), 'eingereicht');
  const note = () => emil.text(emil.q('[data-info=approvals]'));
  await emil.waitFor(() => note() === '1 Antrag wartet auf Freigabe', 'with a time as well, it waits for an approval');

  const bert = await open(t, server, BERT, '#/approvals');
  const card = () => bert.q('[data-view=approvals] .card[data-request]');
  await bert.waitFor(() => card() && card().querySelector('[data-info=live-at]'), 'the request with its time');
  assert.match(bert.text(card().querySelector('[data-info=live-at]')), /Soll am .* live gehen, sobald freigegeben/);
  bert.click(card().querySelector('[data-act=approve]'));
  await bert.waitFor(() => dialogButton(bert, 'Freigeben'), 'the dialog');
  assert.ok(bert.q('.dialog input[value=keep]').checked, 'at its time, unless something else is chosen');
  assert.match(bert.text(bert.q('.dialog [data-info=when]')), /Zum geplanten Zeitpunkt/);
  bert.click(dialogButton(bert, 'Freigeben'));
  await bert.waitFor(() => bert.toasts().some((x) => /Freigegeben: Es geht am .* live/.test(x)), 'approved for later');
  await bert.waitFor(
    () => card() && /Freigegeben von bert; geht am/.test(bert.text(card().querySelector('[data-info=live-at]'))),
    'it waits for its time',
  );
  assert.equal(bert.text(card().querySelector('.chip')), 'geplant');
  assert.ok(!card().querySelector('[data-act=approve]'), 'it is approved already');

  // now it waits for nobody, only for its time
  await emil.go('#/approvals');
  await emil.go('#/changes');
  await emil.waitFor(() => note() === '1 Antrag wartet auf seinen Zeitpunkt', 'approved, it waits for its time');

  // the time of an approved request is no longer emil's to change
  await emil.go('#/approvals');
  await emil.waitFor(() => emil.q('[data-view=approvals] .card[data-request] [data-info=live-at]'), 'Emils Sicht');
  assert.ok(!emil.q('[data-view=approvals] .card [data-act=reschedule]'), 'Emil does not move it');

  // bert moves it
  bert.click(card().querySelector('[data-act=reschedule]'));
  await bert.waitFor(() => dialogButton(bert, 'Speichern'), 'the dialog to move it');
  assert.equal(bert.q('.dialog input[type=datetime-local]').value, later, 'it starts with the time it has');
  const moved = ahead(2);
  bert.set(bert.q('.dialog input[type=datetime-local]'), moved);
  bert.click(dialogButton(bert, 'Speichern'));
  await bert.waitFor(() => bert.toasts().some((x) => /^Es geht am .* live\.$/.test(x)), 'verschoben');
  const { open: waiting } = (await server.api('GET', '/approvals')).json;
  assert.equal(new Date(waiting[0].live_at).getTime(), new Date(moved).getTime());

  // and makes it live now
  await bert.waitFor(() => card() && card().querySelector('[data-act=now]'), 'neu gezeichnet');
  bert.click(card().querySelector('[data-act=now]'));
  await bert.waitFor(() => dialogButton(bert, 'Jetzt veröffentlichen'), 'the question');
  bert.click(dialogButton(bert, 'Jetzt veröffentlichen'));
  await bert.waitFor(() => bert.toasts().some((x) => /Es ist jetzt live/.test(x)), 'live');
  await bert.waitFor(() => bert.q('table.approvals tr[data-request]'), 'under "Decided"');
  assert.match(bert.text(bert.q('table.approvals tbody tr')), /Zur Messe.*emil.*live gegangen.*bert/);
  const activations = (await server.api('GET', '/activations')).json;
  const last = activations[activations.length - 1];
  assert.equal(last.by, 'bert');
  assert.equal(last.approval, waiting[0].id, 'it went live through its approval');
});

test('Reviewer: Emil reviews the workspace of the blog team and approves it without being a publisher; the administrator does not', async (t) => {
  const server = await approvalServer(t);
  const defined = await server.api('POST', '/workspaces', {
    name: 'blog-team',
    title: 'Blog-Team',
    site: 'blog',
    paths: ['/'],
    users: ['bert'],
    reviewers: { users: ['emil'] },
  });
  assert.equal(defined.status, 201, defined.text);
  // Bert changes the blog in the workspace and submits it
  await server.login(BERT.user, BERT.password);
  assert.equal((await server.api('PUT', '/workspace', { name: 'blog-team' })).status, 200);
  const page = (await server.api('GET', '/resources/sites/blog/index.yaml')).text;
  const saved = await server.api(
    'PUT',
    '/resources/sites/blog/index.yaml',
    page.replace(/^title: .*$/m, 'title: Vom Team'),
  );
  assert.equal(saved.status, 204);
  const submitted = await server.api('POST', '/approvals', { sites: ['blog'], message: 'Aus dem Team' });
  assert.equal(submitted.status, 201, submitted.text);
  await server.login(ADMIN.user, ADMIN.password);

  const rosa = await open(t, server, ADMIN, '#/approvals');
  const hers = await rosa.waitFor(() => rosa.q('[data-view=approvals] .card[data-request]'), "the request at Rosa's");
  assert.ok(hers.querySelector('[data-act=approve]').disabled, 'Rosa is no reviewer');
  assert.ok(!hers.querySelector('[data-act=reject]'));
  assert.equal(
    rosa.text(hers.querySelector('[data-info=refusal]')),
    'Darüber entscheiden die Reviewer des Workspace „Blog-Team“.',
  );

  const emil = await open(t, server, EMIL, '#/approvals');
  const card = await emil.waitFor(() => emil.q('[data-view=approvals] .card[data-request]'), "the request at Emil's");
  assert.match(emil.text(card.querySelector('[data-info=workspace]')), /Blog-Team.*Seine Reviewer entscheiden/);
  assert.ok(card.querySelector('[data-act=reject]'), 'a reviewer rejects too');
  await emil.waitFor(() => emil.text(emil.q('#approvals-count')) === '1', 'Emil has something to decide');
  emil.click(card.querySelector('[data-act=approve]'));
  await emil.waitFor(() => dialogButton(emil, 'Freigeben'), 'the dialog');
  emil.click(dialogButton(emil, 'Freigeben'));
  await emil.waitFor(() => emil.toasts().some((x) => /Freigegeben: Das Release ist live/.test(x)), 'freigegeben');
  const activations = (await server.api('GET', '/activations')).json;
  assert.equal(activations[activations.length - 1].by, 'emil');
});

test('Manager: Emil manages the workspace of the blog team, changes its members and publishes it without being a publisher', async (t) => {
  const server = await approvalServer(t, false);
  const defined = await server.api('POST', '/workspaces', {
    name: 'blog-team',
    title: 'Blog-Team',
    site: 'blog',
    paths: ['/'],
    users: ['bert'],
    managers: { users: ['emil'] },
  });
  assert.equal(defined.status, 201, defined.text);
  await server.login(EMIL.user, EMIL.password);
  assert.equal((await server.api('PUT', '/workspace', { name: 'blog-team' })).status, 200);
  const page = (await server.api('GET', '/resources/sites/blog/index.yaml')).text;
  const saved = await server.api(
    'PUT',
    '/resources/sites/blog/index.yaml',
    page.replace(/^title: .*$/m, 'title: Vom Manager'),
  );
  assert.equal(saved.status, 204);
  await server.login(ADMIN.user, ADMIN.password);

  const emil = await open(t, server, EMIL, '#/workspaces');
  const card = await emil.waitFor(() => emil.q('section[data-workspace="blog-team"]'), 'the card');
  assert.equal(emil.text(card.querySelector('[data-info=manager]')), 'Du verwaltest ihn');
  assert.equal(emil.text(card.querySelector('[data-info=managers]')), 'emil');
  const row = await emil.waitFor(() => card.querySelector('li.change'), 'the change');
  assert.ok(row.querySelector('[data-act=take]'), 'a manager takes it into the working tree');
  assert.ok(row.querySelector('[data-act=discard]'));

  // he changes who works in it, not what it covers
  emil.click(emil.q('[data-menu="workspace-blog-team"]'));
  assert.ok(!emil.q('section[data-workspace="blog-team"] [data-action=delete]'), 'deleting only as a publisher');
  emil.click(emil.q('section[data-workspace="blog-team"] [data-action=edit]'));
  const members = await emil.waitFor(() => emil.q('.dialog [data-people=members]'), 'the dialog');
  assert.ok(!emil.q('.dialog [data-paths]') && !emil.q('.dialog [data-people=manager]'));
  for (const chip of emil.qa('[data-who^="user:"] .chip-remove', members)) emil.click(chip);
  await emil.choosePeople(members, { users: ['bert', 'otto'] });
  emil.click(dialogButton(emil, 'Speichern'));
  await emil.waitFor(() => emil.toasts().some((x) => /Gespeichert/.test(x)), 'saved');
  const listed = (await server.api('GET', '/workspaces')).json.workspaces.find((w) => w.name === 'blog-team');
  assert.deepEqual([listed.users, listed.paths, listed.managers.users], [['bert', 'otto'], ['/'], ['emil']]);

  // and publishes it directly
  await emil.go('#/changes');
  const button = await emil.waitFor(() => emil.q('.card[data-scope="site:blog"] footer button'), 'the group');
  assert.equal(emil.text(button), 'Prüfen & veröffentlichen');
  emil.click(button);
  await emil.waitFor(() => dialogButton(emil, 'Veröffentlichen'), 'the dialog');
  emil.click(dialogButton(emil, 'Veröffentlichen'));
  await emil.waitFor(() => emil.toasts().some((x) => /Veröffentlicht: Das Release ist live/.test(x)), 'live');
  const activations = (await server.api('GET', '/activations')).json;
  assert.equal(activations[activations.length - 1].by, 'emil');
});

test('Newsletter: whoever approves a request sees which articles it sends to how many subscribers, and says yes first', async (t) => {
  // an article overview that sends its articles whole, with one subscriber (as visitor/subscriptions_store.go keeps it)
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-newsletter-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const hash = (text, n) => crypto.createHash('sha256').update(text).digest('hex').slice(0, n);
  const list = path.join(dir, 'sites', 'blog', 'lists', hash('/neues', 16));
  fs.mkdirSync(path.join(list, 'subscribers'), { recursive: true });
  fs.writeFileSync(path.join(list, 'list.json'), JSON.stringify({ path: '/neues', title: 'Neues' }));
  fs.writeFileSync(
    path.join(list, 'subscribers', hash('ada@example.org', 32) + '.json'),
    JSON.stringify({ email: 'ada@example.org', confirmed_at: '2026-11-01T09:00:00Z' }),
  );
  const server = await startServer({
    auth: ADMIN,
    config: `visitors: {dir: ${dir}}\nmail: {from: noreply@example.org}\n`,
    files: {
      'site-store/blog.yaml':
        'hosts: [blog.localtest.me, 127.0.0.1]\nlanguages: [en, de]\nbase_url: https://blog.localtest.me\n',
      'sites/blog/neues.yaml':
        'type: article-list\ntitle: Neues\nfields: {source: /neues, subscribe: true, newsletter: true}\n',
      'sites/blog/neues/alt.yaml': 'type: article\ntitle: Alt\nfields: {date: "2026-11-01T10:00"}\n',
    },
  });
  t.after(() => server.stop());
  await addAccount(server, BERT, ['editor', 'publisher']);
  assert.equal((await server.api('POST', '/publish', {})).status, 201);
  const state = async (page) =>
    (await server.api('GET', '/sites/blog/subscriptions/issue?page=' + encodeURIComponent(page))).json.newsletters;
  for (let i = 0; i < 100 && (await state('/sites/blog/neues/alt.yaml'))[0].state !== 'known'; i++)
    await new Promise((r) => setTimeout(r, 100));
  server.write(
    'sites/blog/neues/brief.yaml',
    'type: article\ntitle: Ein Brief\nfields: {date: "2026-11-19T10:00", teaser: Kurz gesagt}\n',
  );
  // emil, an editor, submits it: the dialog names the e-mail and leaves the yes to the one who approves
  await addAccount(server, EMIL, ['editor']);
  const emil = await open(t, server, EMIL, '#/changes');
  const blog = () => emil.q('.card[data-scope="site:blog"] footer button');
  await emil.waitFor(blog, 'the changes of the blog');
  emil.click(blog());
  const told = await emil.waitFor(() => emil.q('.dialog [data-info=mailings]'), 'the e-mails when submitting');
  assert.match(emil.text(told), /Verschickt „Ein Brief“.*Wer die Anfrage freigibt, bestätigt die E-Mails\./);
  assert.ok(!emil.q('.dialog [data-act=confirm-mailings]'), 'no yes when submitting');
  assert.ok(!dialogButton(emil, 'Zur Freigabe einreichen').disabled, 'submitting without a yes');
  emil.click(dialogButton(emil, 'Zur Freigabe einreichen'));
  await emil.waitFor(() => emil.toasts().some((x) => /^Zur Freigabe eingereicht/.test(x)), 'eingereicht');
  // after that the working tree changes again, but the request sends what it holds
  const { open: waiting } = (await server.api('GET', '/approvals')).json;
  assert.equal(waiting.length, 1);
  server.write('sites/blog/neues/brief.yaml', 'type: article\ntitle: Ein anderer Brief\n');
  const submitted = { json: waiting[0] };
  const { mailings } = (await server.api('GET', '/approvals/' + submitted.json.id + '/mailings')).json;
  assert.deepEqual(
    mailings.map((m) => [m.page, m.title, m.list_title, m.subscribers]),
    [['/sites/blog/neues/brief.yaml', 'Ein Brief', 'Neues', 1]],
  );

  const bert = await open(t, server, BERT, '#/approvals');
  const card = await bert.waitFor(() => bert.q('[data-view=approvals] .card[data-request]'), 'the request');
  bert.click(card.querySelector('[data-act=approve]'));
  const banner = await bert.waitFor(() => bert.q('.dialog [data-info=mailings]'), 'the e-mails of the request');
  assert.match(
    bert.text(banner),
    /Verschickt „Ein Brief“ als E-Mail an den Abonnenten von „Neues“, 15 Minuten, nachdem der Artikel live gegangen ist\..*Ja, verschicken/,
  );
  assert.ok(dialogButton(bert, 'Freigeben').disabled, 'not before the yes');
  bert.click(bert.q('.dialog [data-act=confirm-mailings]'));
  await bert.waitFor(() => !dialogButton(bert, 'Freigeben').disabled, 'the yes');
  bert.click(dialogButton(bert, 'Freigeben'));
  await bert.waitFor(() => bert.toasts().some((x) => /Freigegeben: Das Release ist live/.test(x)), 'freigegeben');
  assert.deepEqual(
    (await server.api('GET', '/approvals/' + submitted.json.id + '/mailings')).json.mailings,
    [],
    'live',
  );
});
