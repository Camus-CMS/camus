'use strict';
// Groups of the built-in login: an administrator makes one under Users, with roles and members; a member has its roles
// at once, a provider's memberships are shown as such, and a workspace names groups among its members.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { startServer, openUI } = require('./harness');

const ADMIN = { user: 'rosa', password: 'ein langes Passwort' };

async function open(t, server, hash) {
  const ui = await openUI(server, hash, { jar: await server.jarFor(ADMIN.user, ADMIN.password) });
  ui.closeAfter(t);
  return ui;
}

// An account with its own password (the one-time one changed already); server.api() is the administrator afterwards.
async function makeUser(server, name, roles, pw) {
  await server.login(ADMIN.user, ADMIN.password);
  assert.equal((await server.api('POST', '/users', { username: name, roles, password: pw + ' erst' })).status, 201);
  const cookie = await server.login(name, pw + ' erst');
  const res = await fetch(server.base + '/_camus/auth/password', {
    method: 'POST',
    headers: { Cookie: cookie, 'Content-Type': 'application/json' },
    body: JSON.stringify({ current: pw + ' erst', new: pw }),
  });
  assert.equal(res.status, 204);
  await server.login(ADMIN.user, ADMIN.password);
}

// whether emil may publish now (a dry run)
async function emilPublishes(server) {
  await server.login('emil', 'emils langes Passwort');
  const res = await server.api('POST', '/publish', { dry_run: true });
  await server.login(ADMIN.user, ADMIN.password);
  return res.status === 200;
}

const groupRow = (ui, name) => ui.q('tr[data-group="' + name + '"]');
const userRow = (ui, name) => ui.q('tr[data-user="' + name + '"]');

test('An administrator makes a group with roles and members; a member has its roles at once', async (t) => {
  const server = await startServer({ auth: ADMIN });
  t.after(() => server.stop());
  await makeUser(server, 'emil', ['editor'], 'emils langes Passwort');
  const ui = await open(t, server, '#/users');
  await ui.waitFor(() => ui.q('[data-info=no-groups]'), 'no group yet');
  assert.equal(await emilPublishes(server), false);

  ui.click(ui.q('[data-act=new-group]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  ui.set(ui.q('.dialog [data-field=title]'), 'Redaktion Blog');
  assert.equal(ui.q('.dialog [data-field=name]').value, 'redaktion-blog', 'the name follows the title');
  assert.equal(ui.q('.dialog input[data-role=editor]').checked, false, 'a group starts without roles');
  ui.check(ui.q('.dialog input[data-role=publisher]'), true);
  ui.check(ui.q('.dialog input[data-member=emil]'), true);
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => groupRow(ui, 'redaktion-blog'), 'the row of the group');
  assert.ok(ui.toasts().some((x) => x.includes('Gruppe „Redaktion Blog“ angelegt.')));
  assert.match(ui.text(groupRow(ui, 'redaktion-blog')), /Redaktion Blog.*redaktion-blog.*publisher.*emil/);
  assert.equal(ui.text(ui.q('[data-group="redaktion-blog"]', userRow(ui, 'emil'))), 'Redaktion Blog');
  assert.equal(await emilPublishes(server), true, 'the role of the group counts at once');

  // a provider put emil into the group as well: shown as such, changed by the provider only (here it maps no groups)
  const file = path.join(server.dir, 'auth', 'users.json');
  const data = JSON.parse(fs.readFileSync(file, 'utf8'));
  data.users.find((u) => u.username === 'emil').claimed = [{ group: 'redaktion-blog', provider: 'sso' }];
  fs.writeFileSync(file, JSON.stringify(data, null, 2));
  await ui.go('#/dashboard');
  await ui.go('#/users');
  await ui.waitFor(() => ui.q('.dim[data-group="redaktion-blog"]', userRow(ui, 'emil')), 'the claimed membership');
  assert.match(ui.text(groupRow(ui, 'redaktion-blog')), /emil.*emil \(sso\)/);

  // the account leaves the group by its dialog; the claimed membership stays
  ui.click(ui.byText('button', 'Bearbeiten', userRow(ui, 'emil')));
  await ui.waitFor(() => ui.dialog(), 'the dialog of the account');
  const box = ui.q('.dialog input[data-group="redaktion-blog"]');
  assert.equal(box.checked, true);
  assert.match(ui.text(ui.q('.dialog li[data-claimed="redaktion-blog"]')), /über sso.*ordnet keine Gruppen mehr zu/);
  ui.check(box, false);
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.q('.chip:not(.dim)[data-group="redaktion-blog"]', userRow(ui, 'emil')), 'out of it');
  assert.equal(await emilPublishes(server), false, 'without the group');

  // deleted, the group is gone from the accounts too
  ui.click(ui.byText('button', 'Löschen', groupRow(ui, 'redaktion-blog')));
  await ui.waitFor(() => ui.dialog(), 'the question');
  assert.match(ui.text(ui.dialog()), /verlieren die Rollen, die sie durch sie haben/);
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => ui.q('[data-info=no-groups]'), 'gone');
  assert.equal(ui.q('[data-group]', userRow(ui, 'emil')), null);
});

test('A workspace names groups of the user management among its members', async (t) => {
  const server = await startServer({ auth: ADMIN });
  t.after(() => server.stop());
  await server.login(ADMIN.user, ADMIN.password);
  assert.equal((await server.api('POST', '/publish', { message: 'Start' })).status, 201);
  assert.equal((await server.api('POST', '/groups', { name: 'redaktion', title: 'Redaktion' })).status, 201);
  const ui = await open(t, server, '#/workspaces');
  ui.click(await ui.waitFor(() => ui.q('[data-act=new-workspace]'), 'the button'));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  ui.set(ui.q('.dialog [data-field=title]'), 'Beiträge');
  ui.set(ui.q('.dialog [data-field=site]'), 'blog');
  await ui.choosePaths(ui.q('.dialog [data-paths]'), ['/posts']);
  // the groups are known: the dialog offers them with their titles
  const members = ui.q('.dialog [data-people=members]');
  ui.click(ui.q('[data-act=pick-people]', members));
  const picker = await ui.waitFor(() => ui.qa('.dialog').find((d) => d.querySelector('.people-list')), 'the dialog');
  ui.click(ui.q('[data-tab=groups]', picker));
  const box = await ui.waitFor(() => ui.q('input[data-pick="group:redaktion"]', picker), 'the group');
  assert.match(ui.text(box.closest('label')), /Redaktion.*redaktion/);
  ui.check(box, true);
  ui.click(ui.byText('footer button', 'Übernehmen', picker));
  await ui.waitFor(() => /Redaktion/.test(ui.text(ui.q('[data-who="group:redaktion"]', members))), 'the group chosen');
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  const card = await ui.waitFor(() => ui.q('section[data-workspace="beitraege"]'), 'the card');
  assert.match(ui.text(card), /Gruppe „Redaktion“/);
  const spaces = (await server.api('GET', '/workspaces')).json;
  assert.deepEqual(spaces.workspaces[0].groups, ['redaktion']);
});
