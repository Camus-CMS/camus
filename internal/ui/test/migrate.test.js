'use strict';
// A newer version of an extension that renames a field of its type (its "changes", see internal/schema/changes.go):
// the upload asks first, naming the pages, and then brings them into the new shape; a version copied in by hand leaves
// them in the older shape, a hint whose button migrates the page.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { startServer, openUI, zipOf } = require('./harness');

// clubFiles are the files of the extension Club of the server, as a newer version whose team member has a position
// instead of a role.
function clubFiles(server) {
  const folder = path.join(server.dir, 'extensions', 'club');
  const files = {};
  for (const rel of fs.readdirSync(folder, { recursive: true })) {
    const file = path.join(folder, rel);
    if (fs.statSync(file).isDirectory()) continue;
    let text = fs.readFileSync(file, 'utf8');
    if (rel === 'extension.yaml') text = text.replace(/^version: .*$/m, 'version: 2.0.0');
    if (rel === 'types.yaml')
      text = text
        .replace(
          '      - {name: role, label: Role, type: text, required: true}\n',
          '      - {name: position, label: Position, type: text, required: true}\n',
        )
        .replace('\nelements:\n', '    changes:\n      - {since: 2.0.0, rename: {role: position}}\n\nelements:\n');
    if (rel.startsWith('templates/team-member.')) text = text.replace(/\brole\b/g, 'position');
    files[rel] = text;
  }
  return files;
}

// open starts a server of the site Demo and opens the UI at hash; before may change the server's files first.
async function open(t, hash, before = () => {}) {
  const server = await startServer({ sites: ['demo'] });
  t.after(() => server.stop());
  before(server);
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  return { server, ui };
}

test('An upload that renames a field of a type asks first, then brings the pages into the new shape', async (t) => {
  const { server, ui } = await open(t, '#/extensions');
  await ui.waitFor(() => ui.q('[data-card=extensions] tr[data-extension=club]'), 'Erweiterungen');
  const card = ui.q('[data-card=extensions]');
  const file = ui.q('input[type=file]', card);
  const archive = zipOf(
    Object.fromEntries(Object.entries(clubFiles(server)).map(([rel, text]) => ['club/' + rel, text])),
  );
  Object.defineProperty(file, 'files', {
    value: [new ui.window.File([archive], 'club-2.0.0.zip', { type: 'application/zip' })],
    configurable: true,
  });
  file.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
  ui.click(ui.byText('[data-card=extensions] button', 'Hochladen'));

  await ui.waitFor(() => ui.dialog(), 'the question before the upload');
  assert.equal(ui.text(ui.q('.dialog h2')), 'Trotzdem hochladen?');
  const reasons = ui.qa('.dialog .catalog-reasons li').map((li) => ui.text(li));
  assert.deepEqual(reasons, [
    '6 Seiten bekommen die Form dieser Version, wie deren Änderungen es sagen: /sites/demo/de/team/anna-berger.yaml, ' +
      '/sites/demo/de/team/david-okafor.yaml, /sites/demo/de/team/lea-hoffmann.yaml, ' +
      '/sites/demo/team/anna-berger.yaml, /sites/demo/team/david-okafor.yaml und 1 weitere Seite',
  ]);
  assert.match(server.read('sites/demo/team/lea-hoffmann.yaml'), /^ {2}role: Secretary$/m, 'nothing changed yet');

  ui.click(ui.byText('.dialog button', 'Hochladen'));
  await ui.waitFor(
    () =>
      ui
        .toasts()
        .some((x) =>
          /^Erweiterung „Club“ 2\.0\.0 hochgeladen \(\d+ Dateien\)\. 6 Seiten in die neue Form migriert\.$/.test(x),
        ),
    'the message',
  );
  const page = server.read('sites/demo/team/lea-hoffmann.yaml');
  assert.match(page, /^ {2}position: Secretary$/m);
  assert.doesNotMatch(page, /role/);
});

test('A page left in an older shape is a hint; Migrate brings it into the new shape', async (t) => {
  const { server, ui } = await open(t, '#/dashboard');
  for (const [rel, text] of Object.entries(clubFiles(server)))
    fs.writeFileSync(path.join(server.dir, 'extensions', 'club', rel), text);

  const subject = '/sites/demo/team/lea-hoffmann.yaml';
  await ui.go('#/tasks?show=hints&subject=' + encodeURIComponent(subject));
  await ui.waitFor(() => ui.q('tr[data-hint=older]'), 'the hint');
  const hint = ui.q('tr[data-hint=older]');
  assert.equal(ui.text(hint.querySelector('.hint-label')), 'Seite in einer älteren Form');
  assert.equal(
    ui.text(hint.querySelector('.hint-detail')),
    'Ihr Typ oder ihre Elemente haben sich geändert, seit sie geschrieben wurde. Migrieren bringt sie in deren Form: ' +
      '„role“ wird zu „position“.',
  );

  ui.click(ui.byText('tr[data-hint=older] button', 'Migrieren'));
  await ui.waitFor(
    () => ui.toasts().some((x) => x === 'Die Seite „Lea Hoffmann“ hat jetzt die Form ihres Typs.'),
    'the message',
  );
  await ui.waitFor(() => !ui.q('tr[data-hint=older]'), 'the hint is gone');
  assert.match(server.read('sites/demo/team/lea-hoffmann.yaml'), /^ {2}position: Secretary$/m);
  assert.match(server.read('sites/demo/team/anna-berger.yaml'), /^ {2}role: /m, 'the others wait for their own');
});

test('A retired type and a retired element are offered for nothing new; a page keeps the element it has', async (t) => {
  const { ui } = await open(t, '#/edit/sites/demo/building-blocks.yaml', (server) => {
    const types = path.join(server.dir, 'extensions', 'club', 'types.yaml');
    fs.writeFileSync(
      types,
      fs
        .readFileSync(types, 'utf8')
        .replace(
          '  team-member:\n    title: Team member\n',
          '  team-member:\n    title: Team member\n    retired: true\n',
        )
        .replace('  team-list:\n    title: Team\n', '  team-list:\n    title: Team\n    retired: true\n'),
    );
  });
  const card = await ui.waitFor(() => ui.q('.el-card[data-type=team-list]'), 'the element the page has');
  assert.equal(ui.text(ui.q('.el-head .chip', card)), 'Ausgemustert');
  const offered = await ui.offeredElements(ui.q(':scope > .el-add [data-act=add-element]', ui.q('.elements-editor')));
  assert.ok(offered.includes('job-list') && !offered.includes('team-list'), offered.join(' '));

  await ui.go('#/content/demo');
  await ui.waitFor(() => ui.byText('button', 'Neue Seite'), 'the content');
  ui.click(ui.byText('button', 'Neue Seite'));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  const types = ui.qa('.dialog select[aria-label=Typ] option').map((option) => option.value);
  assert.ok(types.includes('job') && !types.includes('team-member'), types.join(' '));
});
