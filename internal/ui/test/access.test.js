'use strict';
// Who may see the pages and files on the live site (access.js, access_api.go): a publisher sets it for a folder, a page
// or a file in their metadata; everybody else sees it; the changes name what becomes visible to more people.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

async function open(t, hash, ready, options) {
  const server = await startServer(options || {});
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}

const FOLDER_META = 'sites/demo/team/_meta/_folder.yaml';
const optionTexts = (ui, select) => [...select.options].map((o) => ui.text(o));

test('A publisher protects a folder; the list, its pages and their own settings show it', async (t) => {
  const { server, ui } = await open(t, '#/content/demo/team', 'tr[data-name="anna-berger.yaml"]');
  assert.ok(!ui.q('.access-banner'), 'nothing is protected yet');

  ui.click(ui.menuItem('[data-menu=folder]', 'access'));
  const choice = await ui.waitFor(() => ui.q('.dialog [data-access-choice]'), 'the dialog');
  assert.equal(ui.text(ui.q('.dialog h2')), 'Wer den Ordner /team sehen darf');
  assert.deepEqual(optionTexts(ui, choice), [
    'Wie darüber: alle',
    'Alle, auch ohne Anmeldung',
    'Alle Angemeldeten',
    'Nur bestimmte Rollen …',
  ]);
  assert.match(ui.text(ui.dialog()), /Auf dieser Site ist alles für alle sichtbar\./);
  ui.set(choice, 'authenticated');
  assert.match(ui.text(ui.dialog()), /Auf der Live-Site sichtbar für alle Angemeldeten\./);
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => server.exists(FOLDER_META), 'saved in the metadata of the folder');
  assert.match(server.read(FOLDER_META), /access:\s*(\[authenticated\]|\n- authenticated)/);
  const banner = await ui.waitFor(() => ui.q('.access-banner'), 'the line above the folder');
  assert.equal(
    ui.text(banner),
    'Auf der Live-Site ist dieser Ordner nur für alle Angemeldeten sichtbar (festgelegt im Ordner /team).',
  );

  // The folder above lists it with a lock, and the dialog there lists it among the protected areas.
  await ui.go('#/content/demo');
  const mark = await ui.waitFor(() => ui.q('tr[data-name=team] .chip.access'), 'the lock of the folder');
  assert.equal(ui.text(mark), 'alle Angemeldeten');
  ui.click(ui.menuItem('[data-menu=folder]', 'access'));
  await ui.waitFor(() => ui.q('.dialog .access-areas tr[data-path="/team"]'), 'the protected areas');
  assert.equal(ui.text(ui.q('.dialog h2')), 'Wer die Site demo sehen darf');
  assert.equal(ui.q('.dialog [data-access-choice] option').textContent, 'Keine Einstellung: alle');
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');

  // A page in it says what holds for it, and takes a setting of its own.
  await ui.go('#/edit/sites/demo/team/anna-berger.yaml');
  const own = await ui.waitFor(() => ui.q('.access-section [data-access-choice]'), 'the section of the page');
  assert.equal(own.options[0].textContent, 'Wie darüber: alle Angemeldeten (festgelegt im Ordner /team)');
  assert.equal(own.value, '');
  ui.set(own, 'roles');
  const roles = ui.q('.access-section [data-access-roles]');
  assert.ok(!roles.hidden, 'the roles can be named');
  ui.set(roles, 'vorstand, kasse');
  assert.match(ui.text(ui.q('.access-section summary')), /die Rollen vorstand, kasse/);
  const more = ui.qa('details.nested-section').find((d) => /Weitere Felder/.test(ui.text(d.querySelector('summary'))));
  assert.ok(!more || !/access/.test(ui.text(more)), 'not one more field under "Weitere Felder"');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /vorstand/.test(server.read('sites/demo/team/anna-berger.yaml')), 'saved in the page');
  assert.match(
    server.read('sites/demo/team/anna-berger.yaml'),
    /access:\s*(\[vorstand, kasse\]|\n\s*- vorstand\n\s*- kasse)/,
  );

  // A file takes one in its details.
  await ui.go('#/media/demo');
  const card = await ui.waitFor(() => ui.q('.media-card[data-path="/media/camus.svg"]'), 'the media');
  ui.click(ui.q('[data-act=meta]', card));
  const fileChoice = await ui.waitFor(() => ui.q('.dialog [data-access-choice]'), 'the details');
  ui.set(fileChoice, 'authenticated');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  // The file has metadata already (its description), which keep what they say.
  const fileMeta = 'sites/demo/media/_meta/camus.svg.yaml';
  await ui.waitFor(() => /access/.test(server.read(fileMeta)), 'saved in the metadata of the file');
  assert.match(server.read(fileMeta), /access:\s*(\[authenticated\]|\n- authenticated)/);
  assert.match(server.read(fileMeta), /alt: The logo of Camus/);
  await ui.waitFor(() => ui.q('.media-card[data-path="/media/camus.svg"] .chip.access'), 'the lock of the file');
});

test('Without the role publisher, who may see a page is shown, not changed', async (t) => {
  const { ui } = await open(t, '#/edit/sites/demo/team/anna-berger.yaml', '.access-section [data-access-choice]', {
    roles: ['editor'],
    files: { 'sites/demo/team/_meta/_folder.yaml': 'access: [authenticated]\n' },
  });
  const own = ui.q('.access-section [data-access-choice]');
  assert.ok(own.disabled);
  assert.match(ui.text(ui.q('.access-section')), /Nur wer die Rolle „publisher“ hat, legt fest, wer es sehen darf\./);
  assert.ok(ui.q('.access-section').open, 'a protected page shows it at once');
});

test('The changes name what becomes visible to more people', async (t) => {
  const { server, ui } = await open(t, '#/content/demo', 'tr[data-name]', {
    files: { 'sites/demo/team/_meta/_folder.yaml': 'access: [authenticated]\n' },
  });
  assert.equal((await server.api('POST', '/publish', {})).status, 201, 'the protected state goes live');
  server.remove('sites/demo/team/_meta');
  await ui.go('#/changes');
  const list = await ui.waitFor(() => ui.q('[data-view=changes] [data-access-changes]'), 'what changes');
  const team = ui.q('li[data-path="/team"]', list);
  assert.equal(team.dataset.looser, 'true');
  assert.equal(ui.text(team), 'demo:/team wird sichtbar für alle (jetzt: alle Angemeldeten)');
});
