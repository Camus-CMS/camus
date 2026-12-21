'use strict';
// Built-in login in the UI: login page, setup, user management, password change, roles.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, waitFor } = require('./harness');

const ADMIN = { user: 'rosa', password: 'ein langes Passwort' };
const TEMP = /^[A-Za-z2-9]{5}(-[A-Za-z2-9]{5}){3}$/;

async function local(t, auth = ADMIN) {
  const server = await startServer({ auth });
  t.after(() => server.stop());
  return server;
}

// One session of the UI; the test cleans up at the end.
async function open(t, server, hash, opts = {}) {
  const ui = await openUI(server, hash || '', opts);
  ui.closeAfter(t);
  return ui;
}

// Creates an account and changes its one-time password at once (as the user would). Afterwards server.api() is the
// administrator again.
async function makeUser(server, name, roles, pw) {
  await server.login(ADMIN.user, ADMIN.password);
  const first = pw + ' erst';
  assert.equal((await server.api('POST', '/users', { username: name, roles, password: first })).status, 201);
  const c = await server.login(name, first);
  const res = await fetch(server.base + '/_camus/auth/password', {
    method: 'POST',
    headers: { Cookie: c, 'Content-Type': 'application/json' },
    body: JSON.stringify({ current: first, new: pw }),
  });
  assert.equal(res.status, 204);
  await server.login(ADMIN.user, ADMIN.password);
}

const forbidden = (ui) => ui.toasts().some((x) => /Berechtigung/i.test(x));

// The login page calls /_camus/auth/info at start: after that its script is attached to the form.
const scriptReady = (ui) =>
  ui.waitFor(() => ui.state.responses.some((r) => r.path === '/_camus/auth/info'), 'the script of the page');

const submit = (ui, sel = '#form') =>
  ui.q(sel).dispatchEvent(new ui.window.Event('submit', { bubbles: true, cancelable: true }));
const hasSession = (ui, server) => /camus_session=/.test(ui.jar.getCookieStringSync(server.base));

test('Sign-in page: a wrong password shows a message, the right one sets the session and leads on', async (t) => {
  const server = await local(t);
  const ui = await open(t, server, '', {
    url: '/_camus/login?next=' + encodeURIComponent('/_camus/ui/#/media'),
    ready: '#form',
  });
  await scriptReady(ui);
  assert.equal(ui.q('#setup').hidden, true, 'there is an account already: no note on the setup');
  assert.equal(ui.q('#providers').hidden, true, 'without a provider only name and password');
  assert.equal(ui.q('#or').hidden, true);
  assert.equal(ui.q('#forgot-link').hidden, true, 'without e-mail no link for a forgotten password');
  assert.equal(ui.q('#username').getAttribute('autocomplete'), 'username');
  assert.equal(ui.q('#password').getAttribute('autocomplete'), 'current-password');
  // empty
  submit(ui);
  assert.match(ui.text(ui.q('#error')), /Bitte Name und Passwort/);
  // wrong: the same message for every reason, the password field is cleared
  ui.set(ui.q('#username'), 'rosa');
  ui.set(ui.q('#password'), 'falsch');
  submit(ui);
  await ui.waitFor(
    () => !ui.q('#error').hidden && /Name oder Passwort stimmt nicht/.test(ui.text(ui.q('#error'))),
    'Fehlermeldung',
  );
  assert.equal(ui.q('#password').value, '');
  assert.equal(ui.q('#submit').disabled, false);
  assert.equal(hasSession(ui, server), false);
  // richtig
  ui.set(ui.q('#username'), ' Rosa ');
  ui.set(ui.q('#password'), ADMIN.password);
  submit(ui);
  await ui.waitFor(
    () => ui.state.responses.some((r) => r.path === '/_camus/auth/login' && r.status === 200),
    'Anmeldung',
  );
  const ok = ui.state.responses.find((r) => r.status === 200 && r.path === '/_camus/auth/login');
  assert.equal(ok.json.redirect, '/_camus/ui/#/media', 'back to where one came from');
  assert.ok(hasSession(ui, server), 'the session cookie is set');
  await ui.waitFor(() => ui.state.navigations.length > 0, 'Weiterleitung');
});

test('Forgot your password: the link of the e-mail sets a new password, with which the account then signs in', async (t) => {
  const server = await startServer({
    auth: ADMIN,
    config: 'mail: {from: noreply@example.org}\neditorial: {url: "https://redaktion.example"}\n',
  });
  t.after(() => server.stop());
  await server.login(ADMIN.user, ADMIN.password);
  assert.equal((await server.api('PATCH', '/users/rosa', { email: 'rosa@example.org' })).status, 200);

  const start = await open(t, server, '', { url: '/_camus/login', ready: '#form' });
  await scriptReady(start);
  await start.waitFor(() => !start.q('#forgot-link').hidden, 'Link "Passwort vergessen?"');
  assert.equal(start.text(start.q('#forgot-link')), 'Passwort vergessen?');

  const ask = await open(t, server, '', { url: '/_camus/login?forgot', ready: '#forgot-form' });
  await scriptReady(ask);
  assert.equal(ask.q('#form').hidden, true, 'no sign-in when asking for it');
  assert.equal(ask.q('#forgot-form').hidden, false);
  submit(ask, '#forgot-form');
  assert.match(ask.text(ask.q('#forgot-error')), /Bitte Name oder E-Mail-Adresse/);
  ask.set(ask.q('#forgot-name'), 'Rosa@Example.org');
  submit(ask, '#forgot-form');
  await ask.waitFor(() => !ask.q('#forgot-sent').hidden, 'Antwort');
  assert.match(ask.text(ask.q('#forgot-sent')), /ist der Link unterwegs/);
  const token = await waitFor(
    () => (/https:\/\/redaktion\.example\/_camus\/login\?reset=([A-Za-z0-9_%-]+)/.exec(server.log()) || [])[1],
    { what: 'the e-mail with the link' },
  );
  assert.match(server.log(), /Ein neues Passwort für redaktion\.example/, 'the e-mail in the language of the page');

  const reset = await open(t, server, '', { url: '/_camus/login?reset=' + token, ready: '#reset-form' });
  await reset.waitFor(() => !reset.q('#reset-form').hidden, 'the form for the new password');
  assert.match(reset.text(reset.q('#reset-intro')), /neue Passwort für rosa/);
  assert.equal(reset.q('#reset-username').value, 'rosa', 'the name for the password manager');
  assert.equal(reset.q('#new-password').getAttribute('autocomplete'), 'new-password');
  reset.set(reset.q('#new-password'), 'ein neues langes Passwort');
  reset.set(reset.q('#repeat-password'), 'ein anderes langes Passwort');
  submit(reset, '#reset-form');
  assert.match(reset.text(reset.q('#reset-error')), /nicht gleich/);
  reset.set(reset.q('#repeat-password'), 'ein neues langes Passwort');
  submit(reset, '#reset-form');
  await reset.waitFor(() => !reset.q('#reset-done').hidden, 'the confirmation');
  assert.equal(reset.q('#form').hidden, false, 'then the sign-in');
  assert.equal(reset.q('#username').value, 'rosa');
  assert.equal(hasSession(reset, server), false, 'the new password does not sign in');
  await assert.rejects(server.login(ADMIN.user, ADMIN.password), 'das alte Passwort gilt nicht mehr');
  await server.login(ADMIN.user, 'ein neues langes Passwort');

  const again = await open(t, server, '', { url: '/_camus/login?reset=' + token, ready: '#reset-form' });
  await again.waitFor(() => !again.q('#refused').hidden, 'Meldung');
  assert.match(again.text(again.q('#refused')), /Der Link gilt nicht mehr/);
  assert.equal(again.q('#again').hidden, false, 'a new link can be asked for');
});

// Google as a provider: the server starts without reaching Google (it is only asked when somebody signs in).
const GOOGLE = {
  providers:
    '[{name: google, type: google, client_id: camus, client_secret_env: CAMUS_UI_TEST_SECRET, domains: [kultur.example]}]',
  env: { CAMUS_UI_TEST_SECRET: 'geheim' },
};

test('Sign-in page: a button per provider, a refused sign-in says why', async (t) => {
  const server = await startServer({ auth: ADMIN, ...GOOGLE });
  t.after(() => server.stop());
  const next = '/_camus/ui/#/media';
  const ui = await open(t, server, '', {
    url: '/_camus/login?next=' + encodeURIComponent(next) + '&error=not_allowed&provider=google',
    ready: '#form',
  });
  await scriptReady(ui);
  await ui.waitFor(() => !ui.q('#providers').hidden, 'the buttons');
  const buttons = ui.qa('#providers a.provider');
  assert.equal(buttons.length, 1);
  assert.equal(ui.text(buttons[0]), 'Mit Google anmelden');
  assert.equal(buttons[0].getAttribute('href'), '/_camus/auth/google/start?next=' + encodeURIComponent(next));
  assert.equal(ui.q('#or').hidden, false, 'name and password below');
  assert.equal(ui.text(ui.q('#intro')), 'Melde dich mit Google oder mit deinem Namen und Passwort an.');
  assert.equal(ui.q('#refused').hidden, false);
  assert.match(ui.text(ui.q('#refused')), /Dieses Google-Konto darf sich hier nicht anmelden/);
  // the start leads to the service (here only the address: the test does not go to Google)
  const res = await fetch(server.base + buttons[0].getAttribute('href'), { redirect: 'manual' });
  // Google is not reachable from every test machine: then the server sends back to the login page with the reason
  const location = res.headers.get('location') || '';
  assert.ok(
    location.startsWith('https://accounts.google.com/') || location.startsWith('/_camus/login?error=failed'),
    location,
  );
});

test('Sign-in page: too many failed attempts are slowed down', async (t) => {
  const server = await local(t);
  const ui = await open(t, server, '', { url: '/_camus/login', ready: '#form' });
  await scriptReady(ui);
  for (let i = 0; i < 5; i++) {
    ui.set(ui.q('#username'), 'rosa');
    ui.set(ui.q('#password'), 'falsch' + i);
    submit(ui);
    await ui.waitFor(
      () => ui.state.responses.filter((r) => r.path === '/_camus/auth/login').length === i + 1,
      'Versuch ' + (i + 1),
    );
  }
  ui.set(ui.q('#username'), 'rosa');
  ui.set(ui.q('#password'), ADMIN.password);
  submit(ui);
  await ui.waitFor(() => /Zu viele Versuche/.test(ui.text(ui.q('#error'))), 'Sperre');
  assert.equal(hasSession(ui, server), false, 'now even the right password is not taken');
});

test('Without a sign-in the UI leads to the sign-in page and remembers where it was going', async (t) => {
  const server = await local(t);
  const ui = await open(t, server, '', { url: '/_camus/ui/', ready: '#form' });
  assert.equal(ui.window.location.pathname, '/_camus/login');
  assert.equal(new URLSearchParams(ui.window.location.search).get('next'), '/_camus/ui/');
  await ui.waitFor(
    () => /Anmelden/.test(ui.text(ui.q('h1'))),
    'the page in German (the page is English until its script translates it)',
  );
  // the login page cannot be embedded and loads only its own files
  const res = await fetch(server.base + '/_camus/login');
  assert.equal(res.headers.get('x-frame-options'), 'DENY');
  assert.match(res.headers.get('content-security-policy'), /frame-ancestors 'none'/);
});

test('Setup: the link from the log of the server creates the first administrator', async (t) => {
  const server = await local(t, {}); // no account, no environment variables
  const token = await waitFor(() => (/_camus\/setup\?token=([A-Za-z0-9_-]+)/.exec(server.log()) || [])[1], {
    what: 'the setup key in the log',
  });
  const login = await open(t, server, '', { url: '/_camus/login', ready: '#form' });
  await scriptReady(login);
  await login.waitFor(() => !login.q('#setup').hidden, 'the note on the setup');
  assert.match(login.text(login.q('#setup')), /\/_camus\/setup\?token=/);

  const ui = await open(t, server, '', { url: '/_camus/setup?token=' + token, ready: '#form' });
  await ui.waitFor(() => ui.q('#token').value === token, 'the key comes from the link (the script is loaded)');
  const fill = (pw, pw2, name = 'Rosa') => {
    ui.set(ui.q('#username'), name);
    ui.set(ui.q('#display_name'), 'Rosa Root');
    ui.set(ui.q('#password'), pw);
    ui.set(ui.q('#password2'), pw2);
    submit(ui);
  };
  fill('ein langes Passwort', 'etwas anderes');
  assert.match(ui.text(ui.q('#error')), /nicht gleich/);
  fill('kurz', 'kurz');
  await ui.waitFor(() => /mindestens 10 Zeichen/.test(ui.text(ui.q('#error'))), 'Regel');
  ui.set(ui.q('#token'), 'falsch');
  fill('ein langes Passwort', 'ein langes Passwort');
  await ui.waitFor(() => /Log des Servers/.test(ui.text(ui.q('#error'))), 'a wrong key');
  ui.set(ui.q('#token'), token);
  fill('ein langes Passwort', 'ein langes Passwort');
  await ui.waitFor(
    () => ui.state.responses.some((r) => r.path === '/_camus/auth/setup' && r.status === 200),
    'angelegt',
  );
  assert.ok(hasSession(ui, server), 'the new administrator is signed in at once');

  const app = await open(t, server, '', { jar: ui.jar });
  assert.equal(app.text(app.q('#user .user')), 'Rosa Root');
  assert.ok(
    app.byText('#nav a', 'Benutzer') && app.byText('#nav a', 'Wartung'),
    'an administrator sees users and maintenance',
  );
  // after that the setup is over
  const again = await open(t, server, '', { url: '/_camus/setup?token=' + token, ready: '#form' });
  await again.waitFor(() => again.q('#token').value === token, 'Skript');
  again.set(again.q('#username'), 'zweit');
  again.set(again.q('#password'), 'ein langes Passwort');
  again.set(again.q('#password2'), 'ein langes Passwort');
  submit(again);
  await again.waitFor(() => /bereits abgeschlossen/.test(again.text(again.q('#error'))), 'setup only once');
});

test('User management: create with a one-time password, change roles, lock, reset, delete', async (t) => {
  const server = await local(t);
  const ui = await open(t, server, '#/users', { jar: await server.jarFor(ADMIN.user, ADMIN.password) });
  await ui.waitFor(() => ui.q('tr[data-user="rosa"]'), 'Liste');
  const me = ui.q('tr[data-user="rosa"]');
  assert.match(ui.text(me), /du/);
  assert.ok(
    ui.byText('button', 'Sperren', me).disabled && ui.byText('button', 'Löschen', me).disabled,
    "one's own account is protected",
  );

  // anlegen
  ui.click(ui.byText('button', 'Neues Konto'));
  await ui.waitFor(() => ui.dialog(), 'Dialog');
  assert.equal(ui.q('.dialog input[data-role=editor]').checked, true, 'editor is chosen to begin with');
  ui.set(ui.q('.dialog input[aria-label=Anmeldename]'), 'a b');
  ui.click(ui.byText('.dialog button', 'Anlegen'));
  await ui.waitFor(() => !ui.q('.dialog .banner.error').hidden, 'Namensregel');
  assert.match(ui.text(ui.q('.dialog .banner.error')), /3 to 40|3 bis 40/);
  ui.set(ui.q('.dialog input[aria-label=Anmeldename]'), 'rosa');
  ui.click(ui.byText('.dialog button', 'Anlegen'));
  await ui.waitFor(() => /schon/.test(ui.text(ui.q('.dialog .banner.error'))), 'doppelt');
  ui.set(ui.q('.dialog input[aria-label=Anmeldename]'), 'emil');
  ui.set(ui.q('.dialog input[aria-label=Anzeigename]'), 'Emil E.');
  ui.click(ui.byText('.dialog button', 'Anlegen'));
  await ui.waitFor(() => ui.q('.temp-password'), 'Einmalpasswort');
  const temp = ui.text(ui.q('.temp-password'));
  assert.match(temp, TEMP);
  assert.match(ui.text(ui.dialog()), /nur jetzt angezeigt/);
  ui.click(ui.byText('.dialog button', 'Fertig'));
  await ui.waitFor(() => ui.q('tr[data-user="emil"]'), 'a new row');
  assert.match(ui.text(ui.q('tr[data-user="emil"]')), /Emil E\..*editor.*Passwortwechsel nötig/);
  // the one-time password works exactly once as such
  assert.equal(
    (
      await fetch(server.base + '/_camus/auth/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username: 'emil', password: temp }),
      })
    ).status,
    200,
  );

  // Change roles
  const row = () => ui.q('tr[data-user="emil"]');
  ui.click(ui.byText('button', 'Bearbeiten', row()));
  await ui.waitFor(() => ui.dialog(), 'Dialog');
  ui.check(ui.q('.dialog input[data-role=publisher]'), true);
  ui.set(ui.q('.dialog input[aria-label="Weitere Rollen"]'), 'mitarbeiter, extern');
  ui.click(ui.byText('.dialog button', 'Speichern'));
  await ui.waitFor(() => /publisher/.test(ui.text(row())), 'roles saved');
  await server.login(ADMIN.user, ADMIN.password);
  const users = (await server.api('GET', '/users')).json;
  assert.deepEqual(users.find((u) => u.username === 'emil').roles, ['editor', 'publisher', 'mitarbeiter', 'extern']);

  // sperren / entsperren
  ui.click(ui.byText('button', 'Sperren', row()));
  await ui.waitFor(() => /gesperrt/.test(ui.text(row())), 'gesperrt');
  assert.equal(
    (
      await fetch(server.base + '/_camus/auth/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username: 'emil', password: temp }),
      })
    ).status,
    401,
    'a locked account does not get in',
  );
  ui.click(ui.byText('button', 'Entsperren', row()));
  await ui.waitFor(() => row() && !/gesperrt/.test(ui.text(row())), 'entsperrt');

  // Reset the password (with a confirmation), the new one-time password is shown
  ui.click(ui.byText('button', 'Passwort zurücksetzen', row()));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog button', 'Zurücksetzen'), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Zurücksetzen'));
  await ui.waitFor(() => ui.q('.temp-password'), 'neues Einmalpasswort');
  assert.match(ui.text(ui.q('.temp-password')), TEMP);
  assert.notEqual(ui.text(ui.q('.temp-password')), temp);
  ui.click(ui.byText('.dialog button', 'Fertig'));

  // delete (the list is drawn again after the reset)
  await ui.waitFor(() => row() && ui.byText('button', 'Löschen', row()), 'Liste neu gezeichnet');
  ui.click(ui.byText('button', 'Löschen', row()));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog button', 'Löschen'), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => !row(), 'the row is gone');
  assert.equal((await server.api('GET', '/users')).json.length, 1);
});

test('User management: invite through Google, see and change the ways of signing in', async (t) => {
  const server = await startServer({ auth: ADMIN, ...GOOGLE });
  t.after(() => server.stop());
  const ui = await open(t, server, '#/users', { jar: await server.jarFor(ADMIN.user, ADMIN.password) });
  await ui.waitFor(() => ui.q('tr[data-user="rosa"]'), 'Liste');
  assert.match(ui.text(ui.q('tr[data-user="rosa"]')), /Passwort/);

  ui.click(ui.byText('button', 'Neues Konto'));
  await ui.waitFor(() => ui.dialog(), 'Dialog');
  const password = ui.q('.dialog input[aria-label="Passwort (optional)"]');
  const username = ui.q('.dialog input[aria-label=Anmeldename]');
  assert.equal(ui.q('.dialog input[data-provider=""]').checked, true, 'password is chosen to begin with');
  assert.equal(username.closest('[hidden]'), null, 'with a password there is a user name');
  ui.check(ui.q('.dialog input[data-provider=google]'), true);
  assert.ok(password.closest('[hidden]'), 'through Google there is no password');
  assert.ok(username.closest('[hidden]'), 'and no user name: it comes from the address');
  assert.match(
    ui.text(ui.dialog()),
    /Nötig: Die erste Anmeldung über Google mit dieser Adresse verknüpft das Konto, und der Anmeldename entsteht aus ihr/,
  );
  assert.match(ui.text(ui.dialog()), /Leer: der Name, den Google bei der ersten Anmeldung mitteilt/);
  // a name typed before choosing Google does not count
  ui.set(username, 'egal');
  ui.click(ui.byText('.dialog button', 'Anlegen'));
  await ui.waitFor(() => !ui.q('.dialog .banner.error').hidden, 'Adresse fehlt');
  assert.match(ui.text(ui.q('.dialog .banner.error')), /braucht eine E-Mail-Adresse/);
  ui.set(ui.q('.dialog input[aria-label=E-Mail-Adresse]'), 'Anna.Berg@kultur.example');
  ui.click(ui.byText('.dialog button', 'Anlegen'));
  await ui.waitFor(() => ui.q('tr[data-user="anna.berg"]'), 'a new row');
  assert.ok(!ui.q('.temp-password'), 'no one-time password');
  const row = () => ui.q('tr[data-user="anna.berg"]');
  assert.match(ui.text(row()), /anna\.berg@kultur\.example/);
  assert.match(ui.text(row()), /Google \(eingeladen\)/);
  assert.ok(!ui.byText('button', 'Passwort zurücksetzen', row()), 'no password to reset');
  await server.login(ADMIN.user, ADMIN.password);
  const anna = (await server.api('GET', '/users')).json.find((u) => u.username === 'anna.berg');
  assert.deepEqual(anna.providers, [{ name: 'google', title: 'Google', linked: false, configured: true }]);
  assert.deepEqual(anna.roles, ['editor']);
  assert.equal(anna.password, false);

  // the administrator's own account may sign in through Google as well: an invitation by the address
  ui.click(ui.byText('button', 'Bearbeiten', ui.q('tr[data-user="rosa"]')));
  await ui.waitFor(() => ui.dialog(), 'Dialog');
  assert.equal(ui.q('.dialog input[data-provider=google]').checked, false);
  ui.check(ui.q('.dialog input[data-provider=google]'), true);
  ui.click(ui.byText('.dialog button', 'Speichern'));
  await ui.waitFor(() => !ui.q('.dialog .banner.error').hidden, 'Adresse fehlt');
  ui.set(ui.q('.dialog input[aria-label=E-Mail-Adresse]'), 'rosa@kultur.example');
  ui.click(ui.byText('.dialog button', 'Speichern'));
  await ui.waitFor(() => /Passwort.*Google \(eingeladen\)/.test(ui.text(ui.q('tr[data-user="rosa"]'))), 'Google dazu');

  // taking Google away again
  ui.click(ui.byText('button', 'Bearbeiten', row()));
  await ui.waitFor(() => ui.dialog(), 'Dialog');
  assert.match(ui.text(ui.dialog()), /wartet auf die erste Anmeldung mit der E-Mail-Adresse/);
  ui.check(ui.q('.dialog input[data-provider=google]'), false);
  ui.click(ui.byText('.dialog button', 'Speichern'));
  await ui.waitFor(() => row() && !/Google/.test(ui.text(row())), 'Google is gone'); // the row, drawn again
  assert.match(ui.text(row()), /keine/);
});

test('One-time password: until the password is changed there is only "My account"', async (t) => {
  const server = await local(t);
  await server.login(ADMIN.user, ADMIN.password);
  const temp = (await server.api('POST', '/users', { username: 'neu', roles: ['editor'] })).json.temp_password;
  const ui = await open(t, server, '', { jar: await server.jarFor('neu', temp), ready: '[data-view=account]' });
  assert.match(ui.text(ui.q('.banner.warn')), /Passwort muss geändert werden/);
  assert.deepEqual(
    ui.qa('#nav a').map((a) => ui.text(a)),
    ['Mein Konto'],
    'sonst nichts',
  );
  await ui.go('#/changes');
  assert.equal(ui.window.location.hash, '#/account', 'every other address leads back');
  assert.equal(ui.q('.card[data-scope]'), null);

  const fields = () => ui.qa('[data-view=account] input[type=password]');
  const set3 = (a, b, c) => {
    const f = fields();
    ui.set(f[0], a);
    ui.set(f[1], b);
    ui.set(f[2], c);
  };
  const save = () => ui.click(ui.byText('button', 'Passwort ändern'));
  set3(temp, 'ein neues langes Passwort', 'anders');
  save();
  assert.match(ui.text(ui.q('[data-view=account] .banner.error')), /nicht gleich/);
  set3(temp, 'kurz', 'kurz');
  save();
  await ui.waitFor(() => /mindestens 10 Zeichen/.test(ui.text(ui.q('[data-view=account] .banner.error'))), 'Regel');
  set3('falsch', 'ein neues langes Passwort', 'ein neues langes Passwort');
  save();
  await ui.waitFor(
    () => /aktuelle Passwort stimmt nicht/.test(ui.text(ui.q('[data-view=account] .banner.error'))),
    'altes Passwort',
  );
  set3(temp, 'ein neues langes Passwort', 'ein neues langes Passwort');
  save();
  await ui.waitFor(() => ui.toasts().some((x) => /Passwort geändert/.test(x)), 'changed');
  await ui.waitFor(() => ui.state.navigations.length > 0, 'the UI starts again (now with full rights)');
  // with the new session cookie the API works
  const cookie = ui.jar.getCookieStringSync(server.base);
  assert.equal((await fetch(server.base + '/_camus/api/sites', { headers: { Cookie: cookie } })).status, 200);
  const me = await (await fetch(server.base + '/_camus/api/me', { headers: { Cookie: cookie } })).json();
  assert.equal(me.must_change_password, false);
});

test('Roles: whoever is not admin or publisher does not see these areas, without a role there is only the note', async (t) => {
  const server = await local(t);
  await makeUser(server, 'pia', ['editor'], 'Pias neues Passwort 1');
  await makeUser(server, 'leer', [], 'Leers neues Passwort 1');
  const pia = await open(t, server, '', { jar: await server.jarFor('pia', 'Pias neues Passwort 1') });
  assert.deepEqual(
    pia.qa('#nav a').map((a) => pia.text(a).replace(/\d+$/, '')),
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
    'no users, no maintenance',
  );
  await pia.go('#/changes');
  await pia.waitFor(() => pia.q('[data-view=changes] .card'), 'changes');
  assert.ok(!pia.byText('button', 'Alles veröffentlichen'), 'without publisher: no publishing oneself');
  assert.ok(pia.byText('button', 'Alles zur Freigabe einreichen'), 'but submitting for approval');
  await pia.go('#/users');
  await pia.waitFor(() => forbidden(pia), 'refused (the address can be called, the server refuses)');
  await pia.go('#/account');
  await pia.waitFor(() => pia.q('[data-view=account] dd .chip'), 'Konto');
  assert.deepEqual(
    pia.qa('[data-view=account] dd .chip').map((c) => pia.text(c)),
    ['editor'],
  );

  const leer = await open(t, server, '', {
    jar: await server.jarFor('leer', 'Leers neues Passwort 1'),
    ready: '#main .empty',
  });
  assert.match(leer.text(leer.q('#main')), /noch keine Rolle für die Redaktion/);
  assert.ok(leer.byText('button', 'Abmelden'));
});

test('Signing out ends the session', async (t) => {
  const server = await local(t);
  const ui = await open(t, server, '', { jar: await server.jarFor(ADMIN.user, ADMIN.password) });
  assert.ok(hasSession(ui, server));
  const copied = ui.jar.getCookieStringSync(server.base); // this is what an attacker's copy would look like
  ui.click(ui.q('#logout'));
  await ui.waitFor(
    () => ui.state.responses.some((r) => r.path === '/_camus/auth/logout' && r.status === 204),
    'abgemeldet',
  );
  assert.equal(hasSession(ui, server), false, 'the cookie is deleted');
  assert.equal(
    (await fetch(server.base + '/_camus/api/me', { headers: { Cookie: copied } })).status,
    401,
    'a copy of the cookie is worthless too',
  );
  await ui.waitFor(() => ui.state.navigations.length > 0, 'to the sign-in page');
});

test('The drawer of a narrow window signs out too, as the top bar has no room for it there', async (t) => {
  const server = await local(t);
  const ui = await open(t, server, '', { jar: await server.jarFor(ADMIN.user, ADMIN.password) });
  const button = ui.q('#nav [data-act=rail-logout]');
  assert.equal(ui.text(button), 'Abmelden');
  ui.click(button);
  await ui.waitFor(
    () => ui.state.responses.some((r) => r.path === '/_camus/auth/logout' && r.status === 204),
    'abgemeldet',
  );
  assert.equal(hasSession(ui, server), false, 'the cookie is deleted');
  await ui.waitFor(() => ui.state.navigations.length > 0, 'to the sign-in page');
});

test('An expired session leads to the sign-in page at the next action', async (t) => {
  const server = await local(t);
  await makeUser(server, 'pia', ['editor'], 'Pias neues Passwort 1');
  const ui = await open(t, server, '', { jar: await server.jarFor('pia', 'Pias neues Passwort 1') });
  await server.login(ADMIN.user, ADMIN.password); // jarFor changed the cookie of the test client
  await ui.go('#/releases');
  await ui.waitFor(() => ui.q('[data-view=releases]'), 'Releases');
  assert.equal(ui.state.navigations.length, 0, 'as long as the session holds, one stays in the UI');
  // the administrator locks the account: the session ends at once, even though the cookie does not expire
  assert.equal((await server.api('PATCH', '/users/pia', { disabled: true })).status, 200);
  await ui.go('#/media');
  await ui.waitFor(() => ui.state.navigations.length > 0, 'redirect to the sign-in');
});

test('Display names with HTML stay text', async (t) => {
  const server = await local(t);
  await server.login(ADMIN.user, ADMIN.password);
  const evil = '<img src=x onerror="window.hacked=1">';
  assert.equal(
    (
      await server.api('POST', '/users', {
        username: 'boese',
        display_name: evil,
        roles: ['editor'],
        password: 'Böses langes Passwort',
      })
    ).status,
    201,
  );
  const ui = await open(t, server, '#/users', { jar: await server.jarFor(ADMIN.user, ADMIN.password) });
  await ui.waitFor(() => ui.q('tr[data-user="boese"]'), 'Liste');
  assert.ok(ui.text(ui.q('tr[data-user="boese"]')).includes(evil), 'visible as text');
  assert.equal(ui.q('img[src="x"]'), null);
  assert.equal(ui.window.hacked, undefined);
});

test('Sessions: under "My account" every other one ends, in the user management every one of an account', async (t) => {
  const server = await local(t);
  await makeUser(server, 'pia', ['editor'], 'Pias neues Passwort 1');
  const phone = await server.login('pia', 'Pias neues Passwort 1');
  const pia = await open(t, server, '#/account', { jar: await server.jarFor('pia', 'Pias neues Passwort 1') });
  const items = () => pia.qa('[data-card=sessions] li[data-session]');
  // the one the change of the password began, the phone, and this one
  await pia.waitFor(() => items().length === 3, 'drei Sitzungen');
  const [newest, other] = items();
  assert.match(pia.text(newest), /Diese Sitzung/, 'the session of the UI is the newest');
  assert.equal(newest.querySelector('button'), null, 'it ends with signing out');
  assert.match(pia.text(other), /Passwort/);
  assert.match(pia.text(other), /Angemeldet am .* von 127\.0\.0\.1\./);
  assert.match(pia.text(pia.q('[data-card=sessions] .card-pad > p')), /nach 1 Stunde ohne Anfrage/);
  pia.click(pia.q('[data-card=sessions] [data-act=end-others]'));
  await pia.waitFor(() => pia.toasts().some((x) => /anderen Sitzungen sind beendet/.test(x)), 'beendet');
  await pia.waitFor(() => items().length === 1, 'only this one is left');
  assert.equal(pia.q('[data-card=sessions] [data-act=end-others]'), null);
  assert.equal((await fetch(server.base + '/_camus/api/me', { headers: { Cookie: phone } })).status, 401);

  const admin = await open(t, server, '#/users', { jar: await server.jarFor(ADMIN.user, ADMIN.password) });
  await admin.waitFor(() => admin.q('tr[data-user=pia] [data-act=sessions]'), 'Zeile von pia');
  admin.click(admin.q('tr[data-user=pia] [data-act=sessions]'));
  const dialog = () => admin.q('.dialog');
  await admin.waitFor(
    () => dialog() && dialog().querySelectorAll('li[data-session]').length === 1,
    'the session of pia',
  );
  assert.match(admin.text(dialog().querySelector('h2')), /Sitzungen von „pia“/);
  admin.click(admin.byText('li[data-session] button', 'Beenden', dialog()));
  await admin.waitFor(() => /nirgends angemeldet/.test(admin.text(dialog())), 'none left');
  const cookie = pia.jar.getCookieStringSync(server.base);
  assert.equal((await fetch(server.base + '/_camus/api/me', { headers: { Cookie: cookie } })).status, 401);
});

test('API tokens: under "My account" an account creates one, in the user management somebody revokes it', async (t) => {
  const server = await local(t);
  await makeUser(server, 'pia', ['editor', 'publisher'], 'Pias neues Passwort 1');
  const pia = await open(t, server, '#/account', { jar: await server.jarFor('pia', 'Pias neues Passwort 1') });
  await pia.waitFor(() => pia.q('[data-card=tokens] [data-act=new-token]'), 'the card of the tokens');
  assert.match(pia.text(pia.q('[data-card=tokens] .card-pad > p')), /in deinem Namen/);
  pia.click(pia.q('[data-card=tokens] [data-act=new-token]'));
  const dialog = () => pia.q('.dialog');
  await pia.waitFor(() => dialog() && dialog().querySelector('input[data-role]'), 'the dialog');
  const boxes = [...dialog().querySelectorAll('input[data-role]')];
  assert.deepEqual(
    boxes.map((box) => box.dataset.role),
    ['editor', 'publisher'],
    'the roles of the account',
  );
  assert.deepEqual(
    boxes.map((box) => box.checked),
    [true, false],
    'editor is chosen to begin with',
  );
  assert.equal(dialog().querySelector('select').value, '90');
  const sites = [...dialog().querySelectorAll('input[data-site]')];
  assert.ok(sites.length > 1, 'the sites a token can be limited to');
  const site = sites[0].dataset.site;
  pia.click(dialog().querySelector('input[data-read-only]'));
  pia.click(sites[0]);
  pia.set(dialog().querySelector('input[type=text]'), 'Backup');
  pia.set(dialog().querySelector('input[type=password]'), 'falsch');
  pia.click(pia.byText('button', 'Token anlegen', dialog()));
  await pia.waitFor(() => /Passwort stimmt nicht/.test(pia.text(dialog())), 'falsches Passwort');
  pia.set(dialog().querySelector('input[type=password]'), 'Pias neues Passwort 1');
  pia.click(pia.byText('button', 'Token anlegen', dialog()));
  await pia.waitFor(() => dialog().querySelector('[data-token-value]'), 'the token');
  const token = pia.text(dialog().querySelector('[data-token-value]'));
  assert.match(token, /^camus_[0-9a-f]{16}_/);
  assert.match(pia.text(dialog()), /nur jetzt angezeigt/);
  pia.click(pia.byText('button', 'Fertig', dialog()));
  await pia.waitFor(() => pia.qa('[data-card=tokens] li[data-token]').length === 1, 'in the list');
  assert.match(
    pia.text(pia.q('[data-card=tokens] li[data-token]')),
    new RegExp('Backup.*editor.*liest nur.*nur in ' + site + '.*Noch nicht benutzt'),
  );

  const me = await fetch(server.base + '/_camus/api/me', { headers: { Authorization: 'Bearer ' + token } });
  assert.equal(me.status, 200);
  assert.deepEqual((await me.json()).roles, ['editor'], 'the script has the roles of the token');
  const write = await fetch(server.base + '/_camus/api/me/settings', {
    method: 'PATCH',
    headers: { Authorization: 'Bearer ' + token, 'Content-Type': 'application/json' },
    body: JSON.stringify({ start_site: site }),
  });
  assert.equal(write.status, 403, 'the token only reads');

  const admin = await open(t, server, '#/users', { jar: await server.jarFor(ADMIN.user, ADMIN.password) });
  await admin.waitFor(() => admin.q('tr[data-user=pia] [data-act=tokens]'), 'Zeile von pia');
  assert.equal(admin.q('tr[data-user=' + ADMIN.user + '] [data-act=tokens]'), null, 'only one account with tokens');
  admin.click(admin.q('tr[data-user=pia] [data-act=tokens]'));
  const dialogs = () => admin.qa('.dialog');
  await admin.waitFor(() => dialogs().length && dialogs()[0].querySelector('li[data-token]'), 'the token of pia');
  assert.match(admin.text(dialogs()[0].querySelector('h2')), /API-Tokens von „pia“/);
  assert.match(admin.text(dialogs()[0]), /Zuletzt benutzt am .* von 127\.0\.0\.1\./);
  admin.click(admin.byText('li[data-token] button', 'Widerrufen', dialogs()[0]));
  await admin.waitFor(() => dialogs().length === 2, 'the question');
  assert.match(admin.text(dialogs()[1]), /„Backup“ benutzen, erreichen die API nicht mehr/);
  admin.click(admin.byText('button', 'Widerrufen', dialogs()[1]));
  await admin.waitFor(() => /kein API-Token/.test(admin.text(dialogs()[0])), 'widerrufen');
  const after = await fetch(server.base + '/_camus/api/me', { headers: { Authorization: 'Bearer ' + token } });
  assert.equal(after.status, 401);
});
