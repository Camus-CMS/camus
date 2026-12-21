'use strict';
// Workspaces: a publisher defines one, editors work in it; its changes stay apart from the working tree until they are
// published from it, outside its paths nothing can be changed, an exclusive one holds its paths in the working tree,
// a change that went live in another state since is a conflict to keep, merge field by field (a text line by line) or
// give up, and changes can be taken into the working tree without publishing them.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const POST = 'sites/blog/posts/hello-camus.yaml';
const ABOUT = 'sites/blog/about.yaml';

// A server whose content is live: a workspace stands on the live state.
async function open(t, hash, opts = {}) {
  const server = await startServer(opts);
  t.after(() => server.stop());
  const published = await server.api('POST', '/publish', { message: 'Start' });
  assert.equal(published.status, 201, published.text);
  for (const step of opts.before || []) await step(server);
  const ui = await openUI(server, hash);
  ui.closeAfter(t, { junk: true });
  return { server, ui };
}

const retitle = (data, title) => data.replace(/^title: .*$/m, 'title: ' + title);
const putFile = (server, rel, data) => server.api('PUT', '/resources/' + rel, data);
const card = (ui, name) => ui.q('section[data-workspace="' + name + '"]');
const define = (server, body) => server.api('POST', '/workspaces', { site: 'blog', paths: ['/posts'], ...body });
const enter = (server, name) => server.api('PUT', '/workspace', { name });
// a file as the user sees it: in the workspace they work in, or in the working tree
const seen = async (server, rel) => (await server.api('GET', '/resources/' + rel)).text;

test('A publisher defines a workspace and works in it: its change stays apart until it is published from it', async (t) => {
  const { server, ui } = await open(t, '#/workspaces');
  await ui.waitFor(() => ui.byText('.empty p', 'Es gibt noch keinen Workspace.'), 'no workspace yet');
  assert.equal(ui.q('#workspace-select'), null, 'nothing to switch to');

  ui.click(ui.q('[data-act=new-workspace]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  ui.set(ui.q('.dialog [data-field=title]'), 'Redaktion Blog');
  assert.equal(ui.q('.dialog [data-field=name]'), null, 'the name is made of the title');
  ui.set(ui.q('.dialog [data-field=site]'), 'blog');
  // the folders and pages: ticked in the tree of the site
  ui.click(ui.q('.dialog [data-act=pick-paths]'));
  const picker = await ui.waitFor(() => ui.qa('.dialog').find((d) => d.querySelector('.path-list')), 'the folders');
  assert.match(ui.text(picker), /Die ganze Site.*posts/);
  ui.check(ui.q('input[data-pick-path="/posts"]', picker), true);
  assert.match(ui.text(ui.q('[role=status]', picker)), /Eins ausgewählt: \/posts/);
  ui.click(ui.q('[data-toggle="/posts"]', picker));
  const page = await ui.waitFor(
    () => ui.q('input[data-pick-path="/' + POST.slice('sites/blog'.length + 1) + '"]', picker),
    'its pages',
  );
  assert.ok(page.checked && page.disabled, 'a page of a chosen folder is chosen with it');
  ui.click(ui.byText('footer button', 'Übernehmen', picker));
  await ui.waitFor(() => ui.q('.dialog [data-paths] [data-path="/posts"]'), 'the folder chosen');
  // with a gateway, its groups are names: typed in the dialog
  await ui.choosePeople(ui.q('.dialog [data-people=members]'), { roles: ['redaktion'], groups: ['team-blog'] });
  assert.ok(ui.q('.dialog [data-people=members] [data-who="role:redaktion"]'));
  ui.click(ui.byText('.dialog footer button', 'Anlegen'));
  await ui.waitFor(() => card(ui, 'redaktion-blog'), 'the card');
  assert.ok(ui.toasts().some((x) => x.includes('Workspace „Redaktion Blog“ angelegt.')));
  assert.match(ui.text(card(ui, 'redaktion-blog')), /blog.*\/posts.*Gruppe „team-blog“.*Rolle „redaktion“/);
  assert.deepEqual(
    ui.qa('#workspace-select option').map((o) => [o.value, ui.text(o)]),
    [
      ['', 'Arbeitsstand'],
      ['redaktion-blog', 'Redaktion Blog'],
    ],
  );
  assert.ok(ui.byText('#nav a', 'Workspaces'), 'the rail has the workspaces');

  ui.click(ui.q('section[data-workspace="redaktion-blog"] [data-act=enter]'));
  await ui.waitFor(() => ui.doc.body.classList.contains('in-workspace'), 'inside the workspace');
  await ui.waitFor(() => ui.q('section[data-workspace="redaktion-blog"] [data-info=current]'), 'marked as current');
  assert.equal(ui.q('#workspace-select').value, 'redaktion-blog');

  // the change goes into the workspace; the working tree keeps its state
  const before = server.read(POST);
  assert.equal((await putFile(server, POST, retitle(before, 'Hallo aus dem Workspace'))).status, 204);
  assert.equal(server.read(POST), before, 'the working tree is untouched');
  assert.match(await seen(server, POST), /Hallo aus dem Workspace/, 'the workspace shows it');

  // the workspace lists it, and so do the changes
  await ui.go('#/changes');
  await ui.waitFor(() => ui.q('[data-info=workspace]'), 'the note of the workspace');
  assert.match(ui.text(ui.q('[data-info=workspace]')), /Redaktion Blog/);
  await ui.go('#/workspaces');
  const row = await ui.waitFor(() => ui.q('li.change[data-path="/' + POST + '"]'), 'the change');
  assert.match(ui.text(row), /Hallo aus dem Workspace/);
  assert.equal(ui.text(ui.q('.badge', row)), '~');
  assert.ok(ui.q('a[href="#/edit/' + POST + '"]', row), 'the page opens in the editor');

  // published from the workspace, it is live, and the working tree follows: it held what was live
  const published = await server.api('POST', '/publish', { message: 'Aus dem Workspace' });
  assert.equal(published.status, 201, published.text);
  assert.match(server.read(POST), /Hallo aus dem Workspace/);
  const releases = (await server.api('GET', '/releases')).json;
  assert.equal(releases.find((r) => r.message === 'Aus dem Workspace').workspace, 'redaktion-blog');

  // back to the working tree with the switch
  const select = ui.q('#workspace-select');
  ui.set(select, '');
  await ui.waitFor(() => !ui.doc.body.classList.contains('in-workspace'), 'back in the working tree');
  await ui.waitFor(() => ui.q('[data-info=working-tree]'), 'the note of the working tree');
  assert.match(ui.text(card(ui, 'redaktion-blog')), /0 Änderungen/);
});

test('Outside its paths a page can be read, not changed; an exclusive workspace holds its paths in the working tree', async (t) => {
  const { server, ui } = await open(t, '#/edit/' + ABOUT, {
    before: [
      async (server) => {
        const created = await define(server, { name: 'beitraege', title: 'Beiträge', exclusive: true });
        assert.equal(created.status, 201, created.text);
        assert.equal((await enter(server, 'beitraege')).status, 200);
      },
    ],
  });
  const note = await ui.waitFor(() => ui.q('[data-info=outside-workspace]'), 'the note in the editor');
  assert.match(ui.text(note), /außerhalb des Workspace „Beiträge“/);
  const refused = await putFile(server, ABOUT, retitle(server.read(ABOUT), 'Nein'));
  assert.equal(refused.status, 403);
  assert.equal(refused.json.code, 'outside_workspace');
  assert.equal(
    ui.window.Camus.api.message(refused.json.error),
    'Das liegt außerhalb der Pfade des Workspace: Du kannst es hier lesen, nicht ändern.',
  );

  // a page inside it has no note
  await ui.go('#/edit/' + POST);
  await ui.waitFor(() => ui.q('.editor-body'), 'the editor');
  assert.equal(ui.q('[data-info=outside-workspace]'), null);

  // in the working tree, the exclusive workspace holds its paths
  ui.set(ui.q('#workspace-select'), '');
  await ui.waitFor(() => !ui.doc.body.classList.contains('in-workspace'), 'back in the working tree');
  const held = await putFile(server, POST, retitle(server.read(POST), 'Nein'));
  assert.equal(held.status, 409);
  assert.equal(held.json.code, 'workspace_locked');
  assert.match(ui.window.Camus.api.message(held.json.error), /^Der Workspace „Beiträge“ hält \/sites\/blog\/posts/);
  assert.equal((await putFile(server, ABOUT, retitle(server.read(ABOUT), 'Ja'))).status, 204, 'beside it');
});

test('A change that went live in another state since is a conflict: kept, it can be published; discarded, it is gone', async (t) => {
  const { server, ui } = await open(t, '#/workspaces', {
    before: [
      async (server) => {
        assert.equal((await define(server, { name: 'beitraege', title: 'Beiträge' })).status, 201);
        assert.equal((await enter(server, 'beitraege')).status, 200);
        const post = server.read(POST);
        assert.equal((await putFile(server, POST, retitle(post, 'Im Workspace'))).status, 204);
        const other = 'sites/blog/posts/models-as-yaml.yaml';
        assert.equal((await putFile(server, other, retitle(server.read(other), 'Verworfen'))).status, 204);
        // meanwhile the working tree publishes the post in another state
        assert.equal((await enter(server, '')).status, 200);
        server.write(POST, retitle(post, 'Im Arbeitsstand'));
        assert.equal((await server.api('POST', '/publish', { message: 'Dazwischen' })).status, 201);
        assert.equal((await enter(server, 'beitraege')).status, 200);
      },
    ],
  });
  const conflict = await ui.waitFor(
    () => ui.q('li.change[data-path="/' + POST + '"] [data-info=conflict]'),
    'the conflict',
  );
  assert.ok(conflict);
  assert.match(ui.text(card(ui, 'beitraege')), /1 Konflikt/);
  assert.ok(ui.q('[data-info=conflicts].banner'), 'the conflicts are explained');

  // while it is in conflict, it is not published
  const refused = await server.api('POST', '/publish', { message: 'Zu früh' });
  assert.equal(refused.status, 409);
  assert.equal(refused.json.code, 'workspace_conflicts');
  assert.match(ui.window.Camus.api.message(refused.json.error), /^Eine Änderung des Workspace ist inzwischen/);

  // kept, it is published over what went live
  ui.click(ui.q('li.change[data-path="/' + POST + '"] [data-act=keep]'));
  // the list of the changes is drawn again: until it is there, there is no conflict either, nor anything to click
  await ui.waitFor(
    () => ui.q('li.change[data-path="/' + POST + '"]') && !ui.q('[data-info=conflict]'),
    'the conflict is settled',
  );
  assert.ok(ui.toasts().some((x) => x.startsWith('Behalten')));

  // discarded, the other change is gone
  ui.click(ui.q('li.change[data-path="/sites/blog/posts/models-as-yaml.yaml"] [data-act=discard]'));
  await ui.waitFor(() => ui.dialog(), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Verwerfen'));
  await ui.waitFor(() => !ui.q('li.change[data-path="/sites/blog/posts/models-as-yaml.yaml"]'), 'discarded');

  const published = await server.api('POST', '/publish', { message: 'Behalten' });
  assert.equal(published.status, 201, published.text);
  assert.match(await seen(server, POST), /Im Workspace/);
  assert.doesNotMatch(await seen(server, 'sites/blog/posts/models-as-yaml.yaml'), /Verworfen/);
});

test('A conflict is merged field by field: what only live changed comes from it, a field both changed is chosen', async (t) => {
  const field = (data, name, value) =>
    data.replace(new RegExp('^  ' + name + ': .*$', 'm'), '  ' + name + ': ' + value);
  const { server, ui } = await open(t, '#/workspaces', {
    before: [
      async (server) => {
        assert.equal((await define(server, { name: 'beitraege', title: 'Beiträge' })).status, 201);
        assert.equal((await enter(server, 'beitraege')).status, 200);
        const post = server.read(POST);
        const ours = field(retitle(post, 'Im Workspace'), 'teaser', 'Teaser im Workspace');
        assert.equal((await putFile(server, POST, ours)).status, 204);
        // meanwhile the working tree publishes the post with the teaser and the alt text changed
        assert.equal((await enter(server, '')).status, 200);
        server.write(POST, field(field(post, 'teaser', 'Teaser live'), 'image_alt', 'Alt live'));
        assert.equal((await server.api('POST', '/publish', { message: 'Dazwischen' })).status, 201);
        assert.equal((await enter(server, 'beitraege')).status, 200);
      },
    ],
  });
  const merge = await ui.waitFor(() => ui.q('li.change[data-path="/' + POST + '"] [data-act=merge]'), 'the conflict');
  ui.click(merge);
  const choice = await ui.waitFor(() => ui.q('.merge-field[data-path="/fields/teaser"]'), 'the field to choose');
  assert.match(ui.text(ui.dialog()), /Aus der Live-Fassung: image_alt/);
  assert.match(ui.text(choice), /Teaser im Workspace.*Teaser live/);
  assert.ok(ui.byText('.dialog footer button', 'Zusammenführen').disabled, 'nothing chosen yet');
  ui.click(ui.q('[data-choice=theirs] input', choice));
  await ui.waitFor(() => !ui.byText('.dialog footer button', 'Zusammenführen').disabled, 'chosen');
  ui.click(ui.byText('.dialog footer button', 'Zusammenführen'));
  await ui.waitFor(() => !ui.q('[data-info=conflict]'), 'the conflict is settled');
  assert.ok(ui.toasts().some((x) => x.startsWith('Zusammengeführt')));
  const merged = await seen(server, POST);
  assert.match(merged, /title: Im Workspace/);
  assert.match(merged, /teaser: Teaser live/);
  assert.match(merged, /image_alt: Alt live/);
});

test('A text both changed is merged line by line: only the lines both changed are chosen', async (t) => {
  const HEADING = '## One file, many views';
  const { server, ui } = await open(t, '#/workspaces', {
    before: [
      async (server) => {
        assert.equal((await define(server, { name: 'beitraege', title: 'Beiträge' })).status, 201);
        assert.equal((await enter(server, 'beitraege')).status, 200);
        const post = server.read(POST);
        const ours = post
          .replace(HEADING, HEADING + ' (Workspace)')
          .replace('a theme of its own.', 'a theme of its own (Workspace).');
        assert.equal((await putFile(server, POST, ours)).status, 204);
        // meanwhile the heading and another line go live otherwise
        assert.equal((await enter(server, '')).status, 200);
        server.write(
          POST,
          post.replace(HEADING, HEADING + ' (live)').replace('separate servers', 'separate servers (live)'),
        );
        assert.equal((await server.api('POST', '/publish', { message: 'Dazwischen' })).status, 201);
        assert.equal((await enter(server, 'beitraege')).status, 200);
      },
    ],
  });
  ui.click(await ui.waitFor(() => ui.q('li.change[data-path="/' + POST + '"] [data-act=merge]'), 'the conflict'));
  const passage = await ui.waitFor(() => ui.q('.merge-field[data-path="/fields/body"] .merge-passage'), 'the passage');
  assert.match(ui.text(ui.dialog()), /eine Stelle verschieden geändert/);
  assert.match(ui.text(passage), /views \(Workspace\).*views \(live\).*erst Workspace, dann Live/);
  assert.ok(ui.qa('.merge-field[data-path="/fields/body"] .merge-context').length >= 2, 'the lines around it');
  ui.click(ui.q('[data-choice=both] input', passage));
  await ui.waitFor(() => !ui.byText('.dialog footer button', 'Zusammenführen').disabled, 'chosen');
  ui.click(ui.byText('.dialog footer button', 'Zusammenführen'));
  await ui.waitFor(() => !ui.q('[data-info=conflict]'), 'the conflict is settled');
  const merged = await seen(server, POST);
  assert.match(merged, /views \(Workspace\)\n    ## One file, many views \(live\)\n/);
  assert.match(merged, /separate servers \(live\)/);
  assert.match(merged, /a theme of its own \(Workspace\)/);
  assert.match(merged, /  body: \|\n/, 'still a block');
});

test('Changes are taken into the working tree; where that changed a file too, it asks first', async (t) => {
  const other = 'sites/blog/posts/models-as-yaml.yaml';
  const { server, ui } = await open(t, '#/workspaces', {
    before: [
      async (server) => {
        assert.equal((await define(server, { name: 'beitraege', title: 'Beiträge' })).status, 201);
        assert.equal((await enter(server, 'beitraege')).status, 200);
        const post = server.read(POST);
        assert.equal((await putFile(server, POST, retitle(post, 'Im Workspace'))).status, 204);
        assert.equal((await putFile(server, other, retitle(server.read(other), 'Auch im Workspace'))).status, 204);
        server.write(POST, retitle(post, 'Im Arbeitsstand')); // meanwhile the working tree changes the post
      },
    ],
  });
  await ui.waitFor(() => ui.q('li.change[data-path="/' + POST + '"]'), 'the changes');

  // all of them: the post changed in the working tree too, so only the other one goes
  ui.click(ui.q('section[data-workspace="beitraege"] [data-act=take-all]'));
  await ui.waitFor(() => ui.dialog(), 'the question');
  assert.match(ui.text(ui.dialog()), /nicht live: Veröffentlicht werden sie von dort/);
  ui.click(ui.byText('.dialog footer button', 'Alle übernehmen'));
  const changed = await ui.waitFor(() => ui.q('[data-info=tree-changed]'), 'what the working tree changed');
  assert.match(ui.text(changed), new RegExp(POST));
  ui.click(ui.byText('.dialog footer button', 'Nur die anderen'));
  // the list drawn again: the other one gone, the post still there
  await ui.waitFor(
    () =>
      !ui.q('li.change[data-path="/' + other + '"]') && ui.q('li.change[data-path="/' + POST + '"] [data-act=take]'),
    'the other one taken',
  );
  assert.ok(ui.toasts().some((x) => x === 'In den Arbeitsstand übernommen.'));
  assert.match(server.read(other), /Auch im Workspace/);
  assert.match(server.read(POST), /Im Arbeitsstand/);

  // the post alone, overwriting what the working tree has
  ui.click(ui.q('li.change[data-path="/' + POST + '"] [data-act=take]'));
  await ui.waitFor(() => ui.q('[data-info=tree-changed]'), 'the question');
  assert.ok(!ui.byText('.dialog footer button', 'Nur die anderen'), 'there are no others');
  ui.click(ui.byText('.dialog footer button', 'Überschreiben'));
  await ui.waitFor(
    () => ui.byText('.workspace-changes p', 'Keine Änderungen: Der Workspace zeigt den Live-Stand.'),
    'all taken',
  );
  assert.match(server.read(POST), /Im Workspace/);
  assert.doesNotMatch(await seen(server, POST), /Im Workspace/, 'the workspace shows what is live again');
});

test('A change the working tree changed too is merged into it field by field', async (t) => {
  const { server, ui } = await open(t, '#/workspaces', {
    before: [
      async (server) => {
        assert.equal((await define(server, { name: 'beitraege', title: 'Beiträge' })).status, 201);
        assert.equal((await enter(server, 'beitraege')).status, 200);
        const post = server.read(POST);
        assert.equal((await putFile(server, POST, retitle(post, 'Im Workspace'))).status, 204);
        // meanwhile the working tree changes the teaser
        server.write(POST, post.replace(/^  teaser: .*$/m, '  teaser: Teaser im Arbeitsstand'));
      },
    ],
  });
  ui.click(await ui.waitFor(() => ui.q('li.change[data-path="/' + POST + '"] [data-act=take]'), 'the change'));
  await ui.waitFor(() => ui.q('[data-info=tree-changed]'), 'the question');
  assert.match(ui.text(ui.dialog()), /Zusammenführen behält beide/);
  ui.click(ui.q('[data-info=tree-changed] li[data-path="/' + POST + '"] [data-act=merge-tree]'));
  const taken = await ui.waitFor(() => ui.q('.dialog [data-info=taken]'), 'the merge');
  assert.match(ui.text(ui.dialog()), /mit dem Arbeitsstand zusammenführen/);
  assert.match(ui.text(taken), /Aus dem Arbeitsstand: teaser/);
  ui.click(ui.byText('.dialog footer button', 'Zusammenführen'));
  await ui.waitFor(
    () => ui.byText('.workspace-changes p', 'Keine Änderungen: Der Workspace zeigt den Live-Stand.'),
    'the change went into the working tree',
  );
  assert.ok(ui.toasts().some((x) => x === 'Im Arbeitsstand zusammengeführt.'));
  const merged = server.read(POST);
  assert.match(merged, /title: Im Workspace/);
  assert.match(merged, /teaser: Teaser im Arbeitsstand/);
});

test('A publisher deletes a workspace with its changes; the one worked in gives way to the working tree', async (t) => {
  const { server, ui } = await open(t, '#/workspaces', {
    before: [
      async (server) => {
        assert.equal((await define(server, { name: 'beitraege', title: 'Beiträge' })).status, 201);
        assert.equal((await enter(server, 'beitraege')).status, 200);
        assert.equal((await putFile(server, POST, retitle(server.read(POST), 'Weg'))).status, 204);
      },
    ],
  });
  await ui.waitFor(() => card(ui, 'beitraege'), 'the card');
  assert.ok(ui.doc.body.classList.contains('in-workspace'));
  ui.click(ui.q('[data-menu="workspace-beitraege"]'));
  ui.click(ui.q('section[data-workspace="beitraege"] [data-action=delete]'));
  await ui.waitFor(() => ui.dialog(), 'the question');
  assert.match(ui.text(ui.dialog()), /Seine Änderung, die nicht live ist, geht verloren/);
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => ui.byText('.empty p', 'Es gibt noch keinen Workspace.'), 'gone');
  assert.ok(!ui.doc.body.classList.contains('in-workspace'), 'back in the working tree');
  assert.equal(ui.q('#workspace-select'), null);
  assert.doesNotMatch(await seen(server, POST), /Weg/);
});

test('Reviewers and managers of a workspace: set in its dialog and shown on its card; its changes are submitted for the reviewers, and only they take them', async (t) => {
  const { server, ui } = await open(t, '#/workspaces', {
    before: [
      async (server) => {
        const reviewed = await define(server, { name: 'geprueft', title: 'Geprüft', reviewers: { users: ['rita'] } });
        assert.equal(reviewed.status, 201, reviewed.text);
        const own = await define(server, {
          name: 'selbst',
          title: 'Selbst geprüft',
          paths: ['/about.yaml'],
          reviewers: { roles: ['admin'] },
        });
        assert.equal(own.status, 201, own.text);
        assert.equal((await enter(server, 'geprueft')).status, 200);
        assert.equal((await putFile(server, POST, retitle(server.read(POST), 'Zu prüfen'))).status, 204);
      },
    ],
  });
  const row = await ui.waitFor(() => ui.q('li.change[data-path="/' + POST + '"]'), 'the change');
  assert.equal(ui.text(ui.q('[data-info=reviewers]', card(ui, 'geprueft'))), 'rita');
  assert.ok(!ui.q('[data-info=reviewer]', card(ui, 'geprueft')), 'the tester reviews it not');
  assert.ok(!ui.q('[data-act=take]', row), 'only a reviewer takes a change into the working tree');
  assert.ok(!ui.q('[data-act=take-all]', card(ui, 'geprueft')));
  assert.match(ui.text(ui.q('[data-info=reviewer]', card(ui, 'selbst'))), /Du prüfst ihn/);
  assert.match(ui.text(ui.q('[data-info=reviewers]', card(ui, 'selbst'))), /Rolle „admin“/);

  // its dialog changes them
  ui.click(ui.q('[data-menu="workspace-geprueft"]'));
  ui.click(ui.q('section[data-workspace="geprueft"] [data-action=edit]'));
  const section = await ui.waitFor(() => ui.q('.dialog [data-people=reviewer]'), 'the dialog');
  assert.ok(ui.q('[data-who="user:rita"]', section), 'rita reviews it');
  assert.match(ui.text(section), /nur sie übernehmen Änderungen in den Arbeitsstand/);
  await ui.choosePeople(section, { roles: ['recht'], groups: ['pruefung'] });
  // and its managers, beside them
  const managers = ui.q('.dialog [data-people=manager]');
  assert.match(ui.text(managers), /Mitglieder verwerfen dann nur die Änderungen, die sie allein geschrieben haben/);
  await ui.choosePeople(managers, { users: ['karin'] });
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(
    () => /Gruppe „pruefung“/.test(ui.text(ui.q('[data-info=reviewers]', card(ui, 'geprueft')))),
    'the reviewers saved',
  );
  assert.equal(ui.text(ui.q('[data-info=managers]', card(ui, 'geprueft'))), 'karin');
  const listed = (await server.api('GET', '/workspaces')).json.workspaces.find((w) => w.name === 'geprueft');
  assert.deepEqual(listed.reviewers, { users: ['rita'], groups: ['pruefung'], roles: ['recht'] });
  assert.deepEqual(listed.managers, { users: ['karin'], groups: [], roles: [] });

  // publishing from it is submitting it, for its reviewers
  await ui.go('#/changes');
  const button = await ui.waitFor(() => ui.q('.card[data-scope="site:blog"] footer button'), 'the group of the blog');
  assert.equal(ui.text(button), 'Prüfen & einreichen');
  ui.click(button);
  const note = await ui.waitFor(() => ui.q('.dialog [data-info=reviewed]'), 'the dialog');
  assert.equal(ui.text(note), 'Einer der Reviewer dieses Workspace gibt es frei.');
  ui.click(ui.byText('.dialog footer button', 'Zur Freigabe einreichen'));
  await ui.waitFor(() => ui.toasts().some((x) => /Zur Freigabe eingereicht/.test(x)), 'submitted');
  await ui.go('#/approvals');
  const request = await ui.waitFor(() => ui.q('[data-view=approvals] .card[data-request]'), 'the request');
  assert.equal(
    ui.text(ui.q('[data-info=workspace]', request)),
    'Aus dem Workspace „Geprüft“: Seine Reviewer entscheiden.',
  );
  assert.ok(!ui.q('[data-act=reject]', request), 'the tester is none of its reviewers');
  assert.match(ui.text(ui.q('[data-view=approvals] > p, [data-view=approvals] p.muted')), /Workspace mit Reviewern/);
});

test('A change in a hidden part the user does not see is counted, not shown, and nothing takes in all of them', async (t) => {
  const { ui } = await open(t, '#/workspaces', {
    roles: ['editor', 'publisher'],
    before: [
      async (server) => {
        assert.equal((await define(server, { name: 'alles', title: 'Alles', paths: ['/'] })).status, 201);
        assert.equal((await enter(server, 'alles')).status, 200);
        assert.equal((await putFile(server, POST, retitle(server.read(POST), 'Secret'))).status, 204);
        assert.equal((await putFile(server, ABOUT, retitle(server.read(ABOUT), 'Visible'))).status, 204);
        // then the posts become a part hidden from the user: the site store is read again within two seconds
        const store = 'site-store/blog.yaml';
        server.write(store, server.read(store) + 'parts:\n  /posts: {editors: {users: [berta]}, hidden: true}\n');
        for (let tries = 0; (await server.api('GET', '/resources/' + POST)).status !== 404; tries++) {
          assert.ok(tries < 100, 'the posts are hidden');
          await new Promise((resolve) => setTimeout(resolve, 100));
        }
      },
    ],
  });
  await ui.waitFor(() => ui.q('li.change[data-path="/' + ABOUT + '"]'), 'the changes');
  assert.equal(ui.q('li.change[data-path="/' + POST + '"]'), null, 'the hidden change is not shown');
  const section = card(ui, 'alles');
  assert.match(ui.text(ui.q('[data-info=unseen]', section)), /eine Änderung in einem Teil, den du nicht siehst/);
  assert.equal(ui.q('[data-act=take-all]', section), null, 'nothing takes all of them');
  assert.equal(ui.q('[data-act=discard-all]', section), null, 'nothing discards all of them');
  assert.ok(ui.q('li.change[data-path="/' + ABOUT + '"] [data-act=discard]'), 'the visible change can be discarded');
});
