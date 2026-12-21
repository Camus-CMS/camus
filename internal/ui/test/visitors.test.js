'use strict';
// Visitors (publishers, where visitors.dir is set): invite, change the roles, lock and delete the accounts of a site's
// visitors, approve or reject those who registered.
const test = require('node:test');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { startServer, openUI, waitFor } = require('./harness');

async function start(t, opts = {}) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-visitors-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const server = await startServer({
    config: `visitors: {dir: ${dir}}\nmail: {from: noreply@example.org}\n`,
    files: {
      'site-store/blog.yaml':
        'hosts: [blog.localtest.me, 127.0.0.1]\nlanguages: [de, en]\nbase_url: https://blog.localtest.me\n',
      'sites/blog/intern/_meta/_folder.yaml': 'access: [mitglied]\n',
    },
    ...opts,
  });
  t.after(() => server.stop());
  return server;
}

async function open(t, server, hash) {
  const ui = await openUI(server, hash);
  ui.closeAfter(t, { junk: true });
  return ui;
}

test('A publisher invites a visitor with a role of the site, changes, locks and deletes the account', async (t) => {
  const server = await start(t);
  const ui = await open(t, server, '#/visitors/blog');
  await ui.waitFor(() => /noch keine Besucher/.test(ui.text(ui.q('#main'))), 'the empty list');
  assert.ok(ui.q('[data-nav=visitors][aria-current=page]'), 'the entry of the rail');
  assert.match(ui.text(ui.q('#main h1')), /Besucher von „blog“/);
  assert.ok(!ui.q('#main .banner.warn'), 'the site has a public address');

  ui.click(ui.q('[data-act=invite]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  assert.ok(ui.q('.dialog input[data-role=mitglied]'), 'the role the access of the site names');
  ui.set(ui.q('.dialog [data-field=email]'), 'Ada@Example.org');
  ui.set(ui.q('.dialog [data-field=name]'), 'Ada');
  ui.check(ui.q('.dialog input[data-role=mitglied]'), true);
  ui.set(ui.q('.dialog [data-field=more-roles]'), 'admin');
  ui.click(ui.byText('.dialog footer button', 'Einladung senden'));
  await ui.waitFor(() => !ui.q('.dialog .banner.error').hidden, 'an editorial role');
  assert.match(ui.text(ui.q('.dialog .banner.error')), /keine Rollen des Redaktionsservers/);
  ui.set(ui.q('.dialog [data-field=more-roles]'), '');
  ui.click(ui.byText('.dialog footer button', 'Einladung senden'));
  const row = () => ui.q('tr[data-visitor="ada@example.org"]');
  await ui.waitFor(row, 'the new row');
  assert.ok(ui.toasts().some((x) => /Eine Einladung ging an ada@example\.org/.test(x)));
  assert.match(ui.text(row()), /Ada.*ada@example\.org.*eingeladen von tester.*mitglied.*eingeladen.*nie/);
  // without a mail server the e-mail goes to the log, its link to the public address of the site
  assert.match(server.log(), /https:\/\/blog\.localtest\.me\/-\/account\/\?welcome=/);

  ui.click(ui.byText('button', 'Erneut einladen', row()));
  await ui.waitFor(() => ui.toasts().some((x) => /Eine neue Einladung ging an/.test(x)), 'invited again');

  // the list is drawn anew after the invitation
  await ui.waitFor(() => row() && ui.byText('button', 'Bearbeiten', row()), 'the row again');
  ui.click(ui.byText('button', 'Bearbeiten', row()));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  assert.equal(ui.q('.dialog input[data-role=mitglied]').checked, true);
  ui.set(ui.q('.dialog [data-field=more-roles]'), 'vorstand');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => /vorstand/.test(ui.text(row())), 'the new role');

  ui.click(ui.byText('button', 'Sperren', row()));
  await ui.waitFor(() => /gesperrt/.test(ui.text(row())), 'locked');
  ui.click(ui.byText('button', 'Entsperren', row()));
  await ui.waitFor(() => row() && !/gesperrt/.test(ui.text(row())), 'unlocked');

  ui.click(ui.byText('button', 'Löschen', row()));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog footer button', 'Löschen'), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => !row(), 'the row gone');
  assert.deepEqual((await server.api('GET', '/sites/blog/visitors')).json.visitors, []);

  // another site in the selector: its visitors; without a public address the invitations have no link
  ui.set(ui.q('#site-select'), 'demo');
  await ui.waitFor(() => /Besucher von „demo“/.test(ui.text(ui.q('#main h1'))), 'the visitors of demo');
  assert.equal(ui.window.location.hash, '#/visitors/demo');
  await ui.waitFor(() => ui.q('#main .banner.warn'), 'the warning');
  assert.match(ui.text(ui.q('#main .banner.warn')), /keine öffentliche Adresse/);
});

// accounts as the live server keeps them when visitors registered and wait for approval
function waiting(dir, site, accounts) {
  const root = path.join(dir, 'sites', site);
  fs.mkdirSync(path.join(root, 'accounts'), { recursive: true });
  fs.mkdirSync(path.join(root, 'emails'), { recursive: true });
  accounts.forEach(([id, email, name]) => {
    const account = { id, email, name, roles: [], password_hash: 'x', pending: true, epoch: 0 };
    account.created_at = account.updated_at = '2026-10-30T09:00:00Z';
    fs.writeFileSync(path.join(root, 'accounts', id + '.json'), JSON.stringify(account));
    fs.writeFileSync(path.join(root, 'emails', crypto.createHash('sha256').update(email).digest('hex')), id);
  });
}

test('A publisher approves a registration with a role, and rejects another', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-visitors-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  waiting(dir, 'blog', [
    ['a'.repeat(32), 'ada@example.org', 'Ada'],
    ['b'.repeat(32), 'bob@example.org', ''],
  ]);
  const server = await start(t, {
    config: `visitors: {dir: ${dir}}\nmail: {from: noreply@example.org}\n`,
    files: {
      'site-store/blog.yaml':
        'hosts: [blog.localtest.me, 127.0.0.1]\nlanguages: [de, en]\nbase_url: https://blog.localtest.me\nregistration: approval\n',
      'sites/blog/intern/_meta/_folder.yaml': 'access: [mitglied]\n',
    },
  });
  const ui = await open(t, server, '#/visitors/blog');
  const row = (email) => ui.q('tr[data-visitor="' + email + '"]');
  await ui.waitFor(() => row('ada@example.org'), 'the registrations');
  assert.match(ui.text(ui.q('#main [data-registration=approval]')), /wartet hier, bis sie freigegeben ist/);
  assert.match(ui.text(ui.q('#main')), /2 Registrierungen warten auf Freigabe/);
  assert.match(ui.text(row('ada@example.org')), /Ada.*ada@example\.org.*registriert am.*wartet/);

  ui.click(ui.byText('button', 'Freigeben', row('ada@example.org')));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  assert.match(ui.text(ui.dialog()), /Ada <ada@example\.org> hat sich am .* registriert/);
  ui.check(ui.q('.dialog input[data-role=mitglied]'), true);
  ui.click(ui.byText('.dialog footer button', 'Freigeben'));
  // the list is drawn anew: a row that is gone for a moment is not yet approved
  await ui.waitFor(() => row('ada@example.org') && !/wartet/.test(ui.text(row('ada@example.org'))), 'approved');
  assert.ok(ui.toasts().some((x) => /Freigegeben\. ada@example\.org kann sich jetzt anmelden/.test(x)));
  assert.match(ui.text(row('ada@example.org')), /mitglied.*aktiv/);
  assert.match(ui.text(ui.q('#main')), /Eine Registrierung wartet auf Freigabe/);
  assert.match(server.log(), /Ihr Konto bei .* ist freigegeben/);

  ui.click(ui.byText('button', 'Ablehnen', row('bob@example.org')));
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog footer button', 'Ablehnen'), 'the question');
  assert.match(ui.text(ui.dialog()), /es geht keine Nachricht hinaus/);
  ui.click(ui.byText('.dialog footer button', 'Ablehnen'));
  await ui.waitFor(() => !row('bob@example.org'), 'rejected');
  assert.ok(!/Freigabe/.test(ui.text(ui.q('#main'))), 'nobody waits');
  const { visitors } = (await server.api('GET', '/sites/blog/visitors')).json;
  assert.deepEqual(
    visitors.map((v) => [v.email, v.state, v.roles]),
    [['ada@example.org', 'active', ['mitglied']]],
  );
});

// an overview with subscribers as the servers keep it (visitor/subscriptions_store.go)
function subscribed(dir, site, list, subscribers) {
  const hash = (text, n) => crypto.createHash('sha256').update(text).digest('hex').slice(0, n);
  const root = path.join(dir, 'sites', site, 'lists', hash(list.path, 16));
  fs.mkdirSync(path.join(root, 'subscribers'), { recursive: true });
  fs.writeFileSync(path.join(root, 'list.json'), JSON.stringify(list));
  subscribers.forEach(([email, name, weekly]) => {
    fs.writeFileSync(
      path.join(root, 'subscribers', hash(email, 32) + '.json'),
      JSON.stringify({ email, name, confirmed_at: '2026-10-30T09:00:00Z', weekly }),
    );
  });
}

test('The list names the services a visitor signs in through', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-visitors-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const root = path.join(dir, 'sites', 'blog');
  fs.mkdirSync(path.join(root, 'accounts'), { recursive: true });
  const account = (id, email, more) =>
    fs.writeFileSync(
      path.join(root, 'accounts', id + '.json'),
      JSON.stringify({ id, email, name: '', roles: [], epoch: 0, created_at: '2026-11-19T09:00:00Z', ...more }),
    );
  const google = [{ provider: 'google', subject: 'g-1', since: '2026-11-19T09:00:00Z' }];
  account('a'.repeat(32), 'ada@example.org', { identities: google });
  account('b'.repeat(32), 'bob@example.org', { identities: google, password_hash: 'x' });
  account('c'.repeat(32), 'cleo@example.org', {});
  const server = await start(t, {
    config:
      `visitors: {dir: ${dir}, providers: [{name: google, type: google, client_id: abc, client_secret_env: CAMUS_UNSET}]}\n` +
      'mail: {from: noreply@example.org}\n',
  });
  const ui = await open(t, server, '#/visitors/blog');
  const row = (email) => ui.q('tr[data-visitor="' + email + '"]');
  await ui.waitFor(() => row('cleo@example.org'), 'the visitors');
  assert.match(ui.text(row('ada@example.org')), /meldet sich mit Google an, ohne Passwort.*aktiv/);
  assert.match(ui.text(row('bob@example.org')), /meldet sich auch mit Google an.*aktiv/);
  assert.match(ui.text(row('cleo@example.org')), /eingeladen/);
  assert.ok(!ui.q('[data-sign-in]', row('cleo@example.org')), 'no service');
});

test('A publisher takes a passkey and a service away from a visitor, the last way as well', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-visitors-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const root = path.join(dir, 'sites', 'blog');
  fs.mkdirSync(path.join(root, 'accounts'), { recursive: true });
  const account = (id, email, more) =>
    fs.writeFileSync(
      path.join(root, 'accounts', id + '.json'),
      JSON.stringify({ id, email, name: '', roles: [], epoch: 0, created_at: '2026-11-19T09:00:00Z', ...more }),
    );
  const google = [{ provider: 'google', subject: 'g-1', since: '2026-11-19T09:00:00Z' }];
  const key = (id, name, more) => ({ id, name, public_key: 'pk-' + id, rp_id: 'blog.localtest.me', ...more });
  account('d'.repeat(32), 'dora@example.org', {
    password_hash: 'x',
    identities: google,
    passkeys: [
      key('k1', 'iPhone', { synced: true, created: '2026-11-19T09:00:00Z', last_used: '2026-11-20T09:00:00Z' }),
      key('k2', 'YubiKey', { created: '2026-11-19T09:00:00Z' }),
    ],
  });
  account('e'.repeat(32), 'emil@example.org', { identities: [{ ...google[0], subject: 'g-2' }] });
  account('f'.repeat(32), 'fritz@example.org', { password_hash: 'x' });
  const server = await start(t, {
    config:
      `visitors: {dir: ${dir}, providers: [{name: google, type: google, client_id: abc, client_secret_env: CAMUS_UNSET}]}\n` +
      'mail: {from: noreply@example.org}\n',
  });
  const ui = await open(t, server, '#/visitors/blog');
  const row = (email) => ui.q('tr[data-visitor="' + email + '"]');
  const top = () => ui.qa('.dialog').at(-1);
  await ui.waitFor(() => row('fritz@example.org'), 'the visitors');
  assert.ok(!ui.q('[data-act=sign-in]', row('fritz@example.org')), 'only a password: nothing to take');
  assert.match(ui.text(row('dora@example.org')), /meldet sich mit 2 Passkeys an/);

  ui.click(ui.q('[data-act=sign-in]', row('dora@example.org')));
  await ui.waitFor(() => ui.q('.dialog [data-ways]'), 'the dialog');
  assert.match(ui.text(ui.dialog()), /Wie sich „dora@example\.org“ anmeldet/);
  assert.match(ui.text(ui.q('.dialog [data-way=password]')), /Passwort.*Passwort vergessen\?/);
  assert.match(ui.text(ui.q('.dialog [data-passkey=k1]')), /iPhone.*Synchronisiert.*zuletzt benutzt am/);
  assert.match(ui.text(ui.q('.dialog [data-passkey=k2]')), /YubiKey.*Auf einem Gerät.*noch nicht benutzt/);
  assert.match(ui.text(ui.q('.dialog [data-service=google]')), /Google.*Verbunden am/);

  ui.click(ui.byText('button', 'Entfernen', ui.q('.dialog [data-passkey=k1]')));
  await ui.waitFor(() => ui.qa('.dialog').length === 2, 'the question');
  assert.match(ui.text(top()), /Passkey „iPhone“ entfernen.*jede Sitzung des Kontos endet/);
  assert.ok(!ui.q('.banner.warn', top()), 'not the last way');
  ui.click(ui.byText('footer button', 'Entfernen', top()));
  await ui.waitFor(() => !ui.q('.dialog [data-passkey=k1]'), 'the passkey gone');
  assert.ok(ui.toasts().some((x) => /Entfernt\. Laufende Sitzungen enden/.test(x)));
  ui.click(ui.byText('button', 'Trennen', ui.q('.dialog [data-service=google]')));
  await ui.waitFor(() => ui.qa('.dialog').length === 2, 'the question');
  assert.match(ui.text(top()), /Google trennen.*nicht mehr mit Google an/);
  ui.click(ui.byText('footer button', 'Trennen', top()));
  await ui.waitFor(() => !ui.q('.dialog [data-service=google]'), 'the service gone');
  ui.click(ui.byText('.dialog footer button', 'Schließen'));
  await ui.waitFor(
    () => !ui.dialog() && row('dora@example.org') && !ui.q('[data-sign-in]', row('dora@example.org')),
    'the list anew',
  );
  const dora = JSON.parse(fs.readFileSync(path.join(root, 'accounts', 'd'.repeat(32) + '.json'), 'utf8'));
  assert.deepEqual(
    [dora.passkeys.map((k) => k.id), dora.identities || [], dora.epoch],
    [['k2'], [], 2],
    'the account: one passkey left, no service, every session ended twice',
  );

  // the last way: the dialog warns, and the account waits for a new invitation
  ui.click(ui.q('[data-act=sign-in]', row('emil@example.org')));
  await ui.waitFor(() => ui.q('.dialog [data-service=google]'), 'the dialog');
  ui.click(ui.byText('button', 'Trennen', ui.q('.dialog [data-service=google]')));
  await ui.waitFor(() => ui.qa('.dialog').length === 2, 'the question');
  assert.match(ui.text(ui.q('.banner.warn', top())), /einzige Weg/);
  ui.click(ui.byText('footer button', 'Trennen', top()));
  await ui.waitFor(() => ui.q('.dialog [data-way=none]'), 'no way left');
  ui.click(ui.byText('.dialog footer button', 'Schließen'));
  await ui.waitFor(
    () => !ui.dialog() && row('emil@example.org') && /eingeladen/.test(ui.text(row('emil@example.org'))),
    'invited again',
  );
  assert.ok(ui.byText('button', 'Erneut einladen', row('emil@example.org')), 'a new invitation is offered');

  // a way gone meanwhile
  const gone = await server.api('DELETE', '/sites/blog/visitors/' + 'e'.repeat(32) + '/services/google');
  assert.equal(gone.status, 404);
});

test('A publisher sees the e-mail subscriptions of the overviews and removes a subscriber', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-visitors-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  subscribed(
    dir,
    'blog',
    {
      path: '/programm',
      title: 'Programm',
      offered: true,
      started: true,
      soon: {
        waiting: [{ id: 'x', title: 'Lesung', link: 'https://blog.localtest.me/x', seen: '2026-10-31T09:00:00Z' }],
      },
      weekly: {
        waiting: [
          { id: 'w', title: 'Konzert', link: 'https://blog.localtest.me/w', seen: '2026-10-30T12:00:00Z' },
          { id: 'x', title: 'Lesung', link: 'https://blog.localtest.me/x', seen: '2026-10-31T09:00:00Z' },
        ],
      },
      sent: [{ at: '2026-10-30T10:00:00Z', entries: 3, recipients: 2, weekly: true }],
    },
    [
      ['ada@example.org', 'Ada', true],
      ['bob@example.org', '', false],
    ],
  );
  // an e-mail of new entries the mail server did not take, tried again much later (the editorial server leaves it)
  fs.mkdirSync(path.join(dir, 'outbox'));
  fs.writeFileSync(
    path.join(dir, 'outbox', '20261031T090000.000000000-0a1b2c3d.json'),
    JSON.stringify({
      site: 'blog',
      list: '/programm',
      entries: [{ id: 'x', title: 'Lesung', link: 'https://blog.localtest.me/x' }],
      to: [{ email: 'bob@example.org' }],
      next: 0,
      failures: 3,
      error:
        'the e-mail could not be sent: mail server email-smtp.example:587: sign-in: 535 Authentication Credentials Invalid',
      retry: '2099-01-01T00:00:00Z',
      created: '2026-10-31T09:00:00Z',
    }),
  );
  const server = await start(t, { config: `visitors: {dir: ${dir}}\nmail: {from: noreply@example.org}\n` });
  const ui = await open(t, server, '#/visitors/blog');
  const row = () => ui.q('#main tr[data-list="/programm"]');
  await ui.waitFor(row, 'the overview with subscribers');
  assert.match(ui.text(ui.q('#main .subscriptions h2')), /E-Mail-Abos/);
  assert.match(
    ui.text(ui.q('#main .subscriptions [data-info=outbox]')),
    /Die Abo-Mails lassen sich gerade nicht verschicken\..*535 Authentication Credentials Invalid.*Sie warten seit .*31.*nächster Versuch: .*2099.*Mail-Einstellungen/,
  );
  assert.match(
    ui.text(row()),
    /Programm.*\/programm.*2.*davon 1 wöchentlich.*Ein neuer Eintrag wartet auf den Versand.*2 neue Einträge warten auf die Wochen-E-Mail.*die wöchentliche, 3 Einträge an 2 Abonnenten/,
  );

  ui.click(ui.byText('button', 'Abonnenten', row()));
  const subscriber = (email) => ui.q('.dialog tr[data-subscriber="' + email + '"]');
  await ui.waitFor(() => subscriber('bob@example.org'), 'the subscribers');
  assert.match(ui.text(ui.dialog()), /Abonnenten von „Programm“/);
  assert.match(ui.text(subscriber('ada@example.org')), /Ada.*ada@example\.org.*wöchentlich.*seit/);
  assert.ok(!/wöchentlich/.test(ui.text(subscriber('bob@example.org'))), 'soon after');
  ui.click(ui.byText('button', 'Entfernen', subscriber('bob@example.org')));
  await ui.waitFor(() => ui.byText('.dialog footer button', 'Entfernen'), 'the question');
  const question = ui.qa('.dialog').at(-1); // above the dialog of the subscribers
  assert.match(ui.text(question), /„bob@example\.org“ bekommt keine E-Mails mehr zu „Programm“/);
  ui.click(ui.byText('.dialog footer button', 'Entfernen'));
  await ui.waitFor(() => !subscriber('bob@example.org'), 'removed');
  assert.ok(ui.toasts().some((x) => /Entfernt\./.test(x)));
  ui.click(ui.byText('.dialog footer button', 'Schließen'));
  await ui.waitFor(
    () => /^Programm\S*\s*\/programm\s*1\s*davon 1 wöchentlich\s*2 neue Einträge warten/.test(ui.text(row()).trim()),
    'one subscriber left, who gets them once a week',
  );
  const { subscribers } = (await server.api('GET', '/sites/blog/subscriptions/subscribers?list=%2Fprogramm')).json;
  assert.deepEqual(
    subscribers.map((s) => s.email),
    ['ada@example.org'],
  );
});

test('A publisher looks at the next e-mail of an overview, as HTML and as text, before anybody subscribed', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-visitors-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const server = await start(t, {
    config: `visitors: {dir: ${dir}}\nmail: {from: noreply@example.org}\n`,
    files: {
      'site-store/blog.yaml':
        'hosts: [blog.localtest.me, 127.0.0.1]\nlanguages: [en, de]\nbase_url: https://blog.localtest.me\n',
      'sites/blog/programm.yaml':
        'type: event-list\ntitle: Programm\nfields: {phase: upcoming, subscribe: true, source: /termine}\n',
      'sites/blog/termine/konzert.yaml':
        'type: event\ntitle: Konzert\nfields: {start: "2099-05-01T20:00", location: Stadthalle, teaser: Mit Chor}\n',
    },
  });
  assert.equal((await server.api('POST', '/publish', {})).status, 201);
  const sample = () => server.api('GET', '/sites/blog/subscriptions/sample?list=%2Fprogramm');
  for (let i = 0; i < 100 && (await sample()).status !== 200; i++) await new Promise((r) => setTimeout(r, 100));
  const ui = await open(t, server, '#/visitors/blog');
  await ui.waitFor(() => ui.q('#main [data-act=sample]'), 'the overviews that offer the subscription');
  assert.match(ui.text(ui.q('#main .sample-row')), /So sehen die E-Mails aus:\s*Programm/);
  ui.click(ui.q('#main [data-act=sample]'));
  const frame = await ui.waitFor(() => ui.q('.dialog iframe.mail-frame'), 'the e-mail');
  assert.match(ui.text(ui.dialog()), /E-Mail zu „Programm“.*Betreff:\s*New: Konzert – Camus Journal/);
  assert.equal(frame.getAttribute('sandbox'), '', 'no scripts');
  // the HTML is a page of its own (srcdoc would have the policy of the UI, without the styles of the e-mail)
  assert.equal(frame.getAttribute('src'), '/_camus/api/sites/blog/subscriptions/sample?list=%2Fprogramm&as=html');
  assert.match(
    (await server.api('GET', '/sites/blog/subscriptions/sample?list=%2Fprogramm&as=html')).text,
    /<a href="https:\/\/blog\.localtest\.me\/termine\/konzert"[^>]*>Konzert<\/a><\/h2>/,
  );
  assert.ok(ui.q('.dialog pre.mail-text').hidden, 'the HTML first');
  ui.click(ui.byText('.dialog .segment', 'Text'));
  assert.ok(frame.hidden);
  assert.match(ui.q('.dialog pre.mail-text').textContent, /Konzert\n[\s\S]*Mit Chor[\s\S]*\/termine\/konzert\n/);
  // the test goes to the address of the account: this one has none
  ui.click(ui.byText('.dialog footer button', 'Testmail an mich'));
  await ui.waitFor(() => ui.toasts().length, 'the answer');
  assert.ok(
    ui.toasts().some((x) => /Dein Konto hat keine E-Mail-Adresse/.test(x)),
    ui.toasts().join(' | '),
  );
  ui.click(ui.byText('.dialog footer button', 'Schließen'));
});

test('A new article of a newsletter: its editor shows it as an e-mail, and publishing asks before it sends it', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-visitors-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  subscribed(dir, 'blog', { path: '/neues', title: 'Neues' }, [['ada@example.org', 'Ada', false]]);
  const server = await start(t, {
    config: `visitors: {dir: ${dir}}\nmail: {from: noreply@example.org}\n`,
    files: {
      'site-store/blog.yaml':
        'hosts: [blog.localtest.me, 127.0.0.1]\nlanguages: [en, de]\nbase_url: https://blog.localtest.me\n',
      'sites/blog/neues.yaml':
        'type: article-list\ntitle: Neues\nfields: {source: /neues, subscribe: true, newsletter: true, mail_footer: Verein Blog}\n',
      'sites/blog/neues/alt.yaml': 'type: article\ntitle: Alt\nfields: {date: "2026-11-01T10:00"}\n',
    },
  });
  const published = await server.api('POST', '/publish', {});
  assert.equal(published.status, 201, JSON.stringify(published.json));
  // the editorial server looks at the overview: what it shows now goes to nobody
  const state = async (page) =>
    (await server.api('GET', '/sites/blog/subscriptions/issue?page=' + encodeURIComponent(page))).json.newsletters;
  await waitFor(async () => (await state('/sites/blog/neues/alt.yaml'))[0].state === 'known', {
    timeout: 30000, // the overview is looked at in the background once it is live, slower while other tests run
    what: 'the article known',
  });
  server.write(
    'sites/blog/neues/brief.yaml',
    'type: article\ntitle: Ein Brief\nfields: {date: "2026-11-19T10:00", teaser: Kurz gesagt}\n',
  );

  const ui = await open(t, server, '#/edit/sites/blog/neues/brief.yaml');
  const line = await ui.waitFor(() => ui.q('#main [data-info=newsletter]:not([hidden])'), 'the newsletter of the page');
  assert.match(
    ui.text(line),
    /Newsletter „Neues“: Der Artikel geht 15 Minuten, nachdem er live gegangen ist, an den Abonnenten\./,
  );
  ui.click(ui.q('[data-act=issue-sample]', line));
  const frame = await ui.waitFor(() => ui.q('.dialog iframe.mail-frame'), 'the e-mail');
  assert.match(
    ui.text(ui.dialog()),
    /„Ein Brief“ als E-Mail.*So bekommen ihn die Abonnenten von „Neues“.*Betreff:\s*Ein Brief – /,
  );
  const address =
    '/sites/blog/subscriptions/issue/sample?page=%2Fsites%2Fblog%2Fneues%2Fbrief.yaml&list=%2Fneues&as=html';
  assert.equal(frame.getAttribute('src'), '/_camus/api' + address);
  assert.match((await server.api('GET', address)).text, />Ein Brief<\/h1>[\s\S]*Kurz gesagt[\s\S]*Verein Blog/);
  ui.click(ui.byText('.dialog footer button', 'Schließen'));

  await ui.go('#/changes');
  const button = () => ui.q('.card[data-scope="site:blog"] footer button');
  await ui.waitFor(button, 'the changes of the blog');
  ui.click(button());
  const mailings = await ui.waitFor(() => ui.q('.dialog [data-info=mailings]'), 'the e-mails it sends');
  assert.match(
    ui.text(mailings),
    /Verschickt „Ein Brief“ als E-Mail an den Abonnenten von „Neues“, 15 Minuten, nachdem der Artikel live gegangen ist\..*Ja, verschicken/,
  );
  const publish = () => ui.qa('.dialog footer button').find((b) => ui.text(b) === 'Veröffentlichen');
  assert.ok(publish().disabled, 'not before the yes');
  ui.click(ui.q('.dialog [data-act=confirm-mailings]'));
  await ui.waitFor(() => !publish().disabled, 'the yes');
  ui.click(publish());
  await ui.waitFor(() => ui.toasts().some((x) => /Das Release ist live/.test(x)), 'published');
  for (let i = 0; i < 100 && (await state('/sites/blog/neues/brief.yaml'))[0].state !== 'waiting'; i++)
    await new Promise((r) => setTimeout(r, 100));
  assert.equal(
    (await state('/sites/blog/neues/brief.yaml'))[0].state,
    'waiting',
    'it goes out in a quarter of an hour',
  );
});

// entered writes entries of a form page of a site into the store of the visitors, as the live servers keep them (see
// visitor/entries_store.go): form is {site, page, title}, each entry [id, at, fields, files], kept until 2099, files
// the content of each file sent with it by its number.
function entered(dir, { site, page, title }, entries) {
  const form = path.join(
    dir,
    'sites',
    site,
    'forms',
    crypto.createHash('sha256').update(page).digest('hex').slice(0, 16),
  );
  fs.mkdirSync(path.join(form, 'entries'), { recursive: true });
  fs.writeFileSync(path.join(form, 'form.json'), JSON.stringify({ page, title, entries: 0 }));
  for (const [id, at, fields, files] of entries) {
    fs.writeFileSync(
      path.join(form, 'entries', id + '.json'),
      JSON.stringify({ id, at, until: '2099-01-01T00:00:00Z', page, lang: 'de', fields }),
    );
    for (const [n, content] of Object.entries(files || {})) {
      fs.mkdirSync(path.join(form, 'files', id), { recursive: true });
      fs.writeFileSync(path.join(form, 'files', id, n), content);
    }
  }
}

test('A publisher reads the entries of a form, downloads them and their files, and deletes them', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-visitors-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  entered(dir, { site: 'blog', page: '/contact', title: 'Contact' }, [
    [
      '20261130T090000Z-0a1b2c3d',
      '2026-11-30T09:00:00Z',
      [
        { label: 'Name', value: 'Ada' },
        { label: 'Message', value: 'Two tickets,\nplease.' },
      ],
    ],
    [
      '20261201T100000Z-1a2b3c4d',
      '2026-12-01T10:00:00Z',
      [
        { label: 'Name', value: 'Bob' },
        { label: 'CV', value: 'cv.pdf', files: [{ n: 0, name: 'cv.pdf', type: 'application/pdf', size: 2048 }] },
      ],
      { 0: '%PDF-1.7 Bob' },
    ],
  ]);
  const server = await start(t, { config: `visitors: {dir: ${dir}}\nmail: {from: noreply@example.org}\n` });
  const ui = await open(t, server, '#/visitors/blog');
  const row = () => ui.q('#main tr[data-form="/contact"]');
  await ui.waitFor(row, 'the form with entries');
  assert.match(ui.text(ui.q('#main .forms h2')), /Formulare/);
  assert.match(ui.text(row()), /Contact\s*\/contact\s*2\s*\S/);
  const csv = ui.q('a[data-act=csv]', row());
  assert.equal(
    new URL(csv.getAttribute('href'), 'http://x').search,
    '?page=%2Fcontact&format=csv',
    'the CSV of the entries',
  );

  ui.click(ui.byText('button', 'Einträge', row()));
  const entry = (id) => ui.q('.dialog article[data-entry="' + id + '"]');
  await ui.waitFor(() => entry('20261130T090000Z-0a1b2c3d'), 'the entries');
  assert.match(ui.text(ui.dialog()), /Einträge von „Contact“/);
  const order = ui.qa('.dialog article[data-entry]').map((a) => a.getAttribute('data-entry'));
  assert.deepEqual(order, ['20261201T100000Z-1a2b3c4d', '20261130T090000Z-0a1b2c3d'], 'the newest first');
  assert.match(
    ui.text(entry('20261130T090000Z-0a1b2c3d')),
    /aufbewahrt bis.*Name\s*Ada\s*Message\s*Two tickets,\s*please\./,
  );
  const file = ui.q('a[download="cv.pdf"]', entry('20261201T100000Z-1a2b3c4d'));
  assert.ok(file, 'the file of the entry is a link');
  assert.match(ui.text(file.parentNode), /cv\.pdf\s*2\.0 KB/);
  const href = new URL(file.getAttribute('href'), 'http://x');
  assert.equal(href.search, '?page=%2Fcontact&id=20261201T100000Z-1a2b3c4d&n=0', 'the address of the file');
  const download = await server.api('GET', href.pathname.replace('/_camus/api', '') + href.search);
  assert.equal(download.status, 200);
  assert.equal(download.text, '%PDF-1.7 Bob');
  ui.click(ui.byText('button', 'Löschen', entry('20261130T090000Z-0a1b2c3d')));
  await ui.waitFor(() => ui.byText('.dialog footer button', 'Löschen'), 'the question');
  assert.match(
    ui.text(ui.qa('.dialog').at(-1)),
    /Der Eintrag vom .* wird gelöscht; das lässt sich nicht rückgängig machen\./,
  );
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => !entry('20261130T090000Z-0a1b2c3d'), 'deleted');
  assert.ok(ui.toasts().some((x) => /Gelöscht\./.test(x)));

  ui.click(ui.byText('.dialog footer button', 'Alle löschen'));
  await ui.waitFor(
    () => /Jeder Eintrag von „Contact“ wird gelöscht/.test(ui.text(ui.qa('.dialog').at(-1))),
    'the question',
  );
  ui.click(ui.byText('.dialog footer button', 'Alle löschen', ui.qa('.dialog').at(-1)));
  await ui.waitFor(
    () => !row() && /Kein Formular der Site hat Einträge\./.test(ui.text(ui.q('#main .forms'))),
    'none left',
  );
  const { forms } = (await server.api('GET', '/sites/blog/forms')).json;
  assert.deepEqual(forms, []);
});

test('An editor sees no visitors', async (t) => {
  const server = await start(t, { roles: ['editor'] });
  const ui = await open(t, server, '#/changes');
  assert.ok(!ui.q('[data-nav=visitors]'), 'no entry in the rail');
  assert.equal((await server.api('GET', '/sites/blog/visitors')).status, 403);
  assert.equal((await server.api('GET', '/sites/blog/subscriptions')).status, 403);
});
