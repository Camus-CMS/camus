'use strict';
// Tasks: created in their own area, from the menu of a page or a folder, in the editor and in the details of a file;
// for a person or a role, with a due day and comments. The rail counts the user's open ones.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==',
  'base64',
);
const FILES = {
  'sites/demo/guide/index.yaml': 'type: page\ntitle: Guide\n',
  'sites/demo/guide/konzert.yaml': 'type: page\ntitle: Konzert im Park\n',
  'sites/demo/guide/bild.png': PNG,
};

async function session(t, hash, files = FILES) {
  const server = await startServer({ files });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t, { junk: true });
  return { server, ui };
}
const row = (ui, name) => ui.q('tr[data-name="' + name + '"]');
const count = (ui) => ui.q('#tasks-count');
const field = (ui, name) => ui.q('[data-field=' + name + ']', ui.dialog());
const footer = (ui, label) => ui.byText('.dialog footer button', label);

test('A task about nothing in particular, for the user, overdue: in the list and on the rail', async (t) => {
  const { server, ui } = await session(t, '#/tasks');
  await ui.waitFor(() => ui.q('.view[data-view=tasks] .empty'), 'the empty list');
  assert.match(ui.text(ui.q('.empty')), /Es gibt keine offenen Aufgaben/);
  assert.equal(ui.text(ui.q('[data-nav=tasks] .rail-label')), 'Aufgaben');

  ui.click(ui.q('[data-act=new-task]'));
  await ui.waitFor(() => ui.dialog() && field(ui, 'title'), 'the dialog');
  assert.equal(ui.text(ui.q('header h2', ui.dialog())), 'Neue Aufgabe');
  ui.click(footer(ui, 'Anlegen'));
  await ui.waitFor(() => ui.toasts().some((x) => /braucht einen Titel/.test(x)), 'a title is needed');
  ui.set(field(ui, 'title'), 'Impressum prüfen lassen');
  ui.set(field(ui, 'text'), 'vom Anwalt');
  ui.set(field(ui, 'for'), 'user:tester');
  ui.set(field(ui, 'due'), '2020-01-31');
  ui.click(footer(ui, 'Anlegen'));
  await ui.waitFor(() => ui.q('tr[data-task]'), 'the task in the list');
  const tasks = (await server.api('GET', '/tasks')).json.tasks;
  assert.equal(tasks.length, 1);
  assert.deepEqual(
    [tasks[0].title, tasks[0].text, tasks[0].assignee, tasks[0].due, tasks[0].subject, tasks[0].creator],
    ['Impressum prüfen lassen', 'vom Anwalt', 'tester', '2020-01-31', '', 'tester'],
  );
  const line = ui.q('tr[data-task]');
  assert.ok(line.classList.contains('overdue'), 'past its due day');
  assert.match(ui.text(line), /Nichts Bestimmtes/);
  assert.ok(ui.q('.chip.overdue', line), 'the due day in red');
  await ui.waitFor(() => count(ui) && !count(ui).hidden && count(ui).textContent === '1', 'the rail counts it');

  // Marked as done: it leaves the open ones and the count.
  ui.click(ui.q('[data-act=toggle]', line));
  await ui.waitFor(() => !ui.q('tr[data-task]'), 'gone from the open ones');
  await ui.waitFor(() => count(ui).hidden, 'no longer counted');
  ui.click(ui.q('[data-show=done]'));
  await ui.waitFor(() => ui.q('tr[data-task]'), 'among the done ones');
  assert.match(ui.text(ui.q('tr[data-task] [data-state=done]')), /Erledigt/);
  assert.equal(ui.window.localStorage.getItem('camus.tasksShow'), 'done', 'the list chosen is remembered');
});

test('A page chosen in the dialog: the task is about the file of the page, not its address', async (t) => {
  const { server, ui } = await session(t, '#/tasks');
  await ui.waitFor(() => ui.q('.view[data-view=tasks] .empty'), 'the empty list');
  ui.click(ui.q('[data-act=new-task]'));
  await ui.waitFor(() => ui.dialog() && field(ui, 'where'), 'the dialog');
  ui.set(field(ui, 'title'), 'Fotos sichten');
  ui.set(field(ui, 'where'), '/sites/demo');
  ui.click(ui.q('[data-act=pick-subject]', ui.dialog()));
  const pick = (title) => ui.qa('.dialog .picker-item').find((b) => ui.text(b.querySelector('strong')) === title);
  await ui.waitFor(() => pick('Guide'), 'the picker');
  ui.click(pick('Guide'));
  await ui.waitFor(() => ui.q('[data-chosen]', ui.dialog()), 'the page chosen');
  assert.equal(ui.q('[data-chosen]', ui.dialog()).dataset.chosen, '/sites/demo/guide/index.yaml');
  assert.match(ui.text(ui.q('[data-chosen]', ui.dialog())), /Guide/);
  ui.click(footer(ui, 'Anlegen'));
  await ui.waitFor(() => ui.q('tr[data-task]'), 'the task in the list');
  const [task] = (await server.api('GET', '/tasks')).json.tasks;
  assert.deepEqual([task.subject, task.subject_info.kind], ['/sites/demo/guide/index.yaml', 'page']);
  assert.equal(ui.q('tr[data-task] .task-subject a').getAttribute('href'), '#/edit/sites/demo/guide/index.yaml');
});

test('The dialog of a task opens what it is about: a page in its editor, a file in its details', async (t) => {
  const { server, ui } = await session(t, '#/tasks');
  for (const [title, subject] of [
    ['Konzert prüfen', '/sites/demo/guide/konzert.yaml'],
    ['Bild ersetzen', '/sites/demo/guide/bild.png'],
  ])
    assert.equal((await server.api('POST', '/tasks', { title, subject, assignee: 'dev' })).status, 201);
  ui.click(ui.byText('.segment', 'Alle offenen'));
  await ui.waitFor(() => ui.qa('tr[data-task]').length === 2, 'the two tasks');
  // in the list what a task is about is a link that looks like one
  const openTask = async (title) => {
    ui.click(ui.qa('tr[data-task] [data-act=open]').find((b) => ui.text(b) === title));
    await ui.waitFor(() => ui.dialog() && ui.q('[data-act=open-subject]', ui.dialog()), 'the dialog of ' + title);
    return ui.q('[data-act=open-subject]', ui.dialog());
  };
  let link = await openTask('Bild ersetzen');
  assert.equal(link.getAttribute('href'), '#/media/demo?file=' + encodeURIComponent('/guide/bild.png'));
  assert.equal(ui.text(link), 'Datei öffnen');
  ui.click(footer(ui, 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'the dialog closed');

  link = await openTask('Konzert prüfen');
  assert.equal(link.getAttribute('href'), '#/edit/sites/demo/guide/konzert.yaml');
  assert.equal(ui.text(link), 'Im Editor öffnen');
  assert.match(
    ui.text(ui.q('[data-chosen]', ui.dialog())),
    /Konzert im Park/,
    'the title of the page, as the server says it',
  );
  // another page chosen, not yet saved: no link, which would leave the choice behind
  ui.click(ui.q('[data-act=pick-subject]', ui.dialog()));
  const pick = (title) => ui.qa('.dialog .picker-item').find((b) => ui.text(b.querySelector('strong')) === title);
  await ui.waitFor(() => pick('Guide'), 'the picker');
  ui.click(pick('Guide'));
  await ui.waitFor(() => ui.q('[data-chosen="/sites/demo/guide/index.yaml"]', ui.dialog()), 'the other page chosen');
  assert.equal(ui.q('[data-act=open-subject]', ui.dialog()), null);
  ui.click(footer(ui, 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'the dialog closed');

  link = await openTask('Konzert prüfen');
  ui.click(link);
  await ui.waitFor(() => !ui.dialog(), 'the dialog closes');
  await ui.waitFor(() => ui.window.location.hash === '#/edit/sites/demo/guide/konzert.yaml', 'the editor of the page');
  await ui.waitFor(() => ui.q('[data-view=edit]'), 'the editor');
  // a new task has no such link
  await ui.go('#/tasks');
  await ui.waitFor(() => ui.q('[data-act=new-task]'), 'the list');
  ui.click(ui.q('.page-head [data-act=new-task]'));
  await ui.waitFor(() => ui.dialog() && field(ui, 'where'), 'the dialog of a new task');
  ui.set(field(ui, 'where'), '/sites/demo');
  ui.click(ui.q('[data-act=pick-subject]', ui.dialog()));
  await ui.waitFor(() => pick('Guide'), 'the picker');
  ui.click(pick('Guide'));
  await ui.waitFor(() => ui.q('[data-chosen]', ui.dialog()), 'the page chosen');
  assert.equal(ui.q('[data-act=open-subject]', ui.dialog()), null);
  ui.click(footer(ui, 'Abbrechen'));
});

test('Tasks about a page and a file: from the menu, in the content, in the editor and in the details of the file', async (t) => {
  const { server, ui } = await session(t, '#/content/demo/guide');
  await ui.waitFor(() => row(ui, 'konzert.yaml'), 'the folder');
  ui.click(ui.q('[data-menu=more]', row(ui, 'konzert.yaml')));
  ui.click(ui.q('[data-action=task]', row(ui, 'konzert.yaml')));
  await ui.waitFor(() => ui.dialog() && field(ui, 'title'), 'the dialog');
  assert.equal(
    ui.q('[data-chosen]', ui.dialog()).dataset.chosen,
    '/sites/demo/guide/konzert.yaml',
    'it is about the page',
  );
  assert.match(ui.text(ui.q('[data-chosen]', ui.dialog())), /Konzert im Park/);
  ui.set(field(ui, 'title'), 'Bild ergänzen');
  ui.set(field(ui, 'for'), 'role:editor');
  ui.click(footer(ui, 'Anlegen'));
  await ui.waitFor(() => ui.q('.chip.task', row(ui, 'konzert.yaml')), 'the row counts it');
  assert.equal(ui.text(ui.q('.chip.task', row(ui, 'konzert.yaml'))), '1 Aufgabe');
  assert.ok(ui.q('.chip.task', row(ui, 'konzert.yaml')).getAttribute('href').startsWith('#/tasks?subject='));
  await ui.waitFor(() => count(ui).textContent === '1', 'for a role of the user: counted as theirs');

  // In the editor: the strip shows it; the dialog has its history, a comment goes in.
  await ui.go('#/edit/sites/demo/guide/konzert.yaml');
  await ui.waitFor(() => ui.q('.task-strip [data-task]'), 'the strip of the editor');
  ui.click(ui.q('.task-strip [data-task]'));
  await ui.waitFor(() => ui.dialog() && ui.q('.task-log', ui.dialog()), 'the task');
  assert.match(ui.text(ui.q('.task-log', ui.dialog())), /hat die Aufgabe angelegt/);
  assert.equal(field(ui, 'for').value, 'role:editor');
  ui.set(field(ui, 'comment'), 'Foto ist angefragt');
  ui.click(ui.q('[data-act=comment]', ui.dialog()));
  await ui.waitFor(() => ui.q('.task-entry.comment', ui.dialog()), 'the comment');
  assert.match(ui.text(ui.q('.task-entry.comment', ui.dialog())), /Foto ist angefragt/);
  ui.click(ui.q('[data-act=take]', ui.dialog()));
  ui.set(field(ui, 'state'), 'doing');
  ui.click(footer(ui, 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  let task = (await server.api('GET', '/tasks')).json.tasks[0];
  assert.deepEqual([task.assignee, task.role, task.state], ['tester', '', 'doing'], 'taken on, in progress');
  assert.deepEqual(
    task.log.map((e) => e.kind),
    ['created', 'comment', 'state', 'role', 'assignee'],
  );

  // A file: its details have the strip as well; an address names it.
  await ui.go('#/media/demo?file=' + encodeURIComponent('/guide/bild.png'));
  await ui.waitFor(
    () => ui.dialog() && ui.q('.task-strip [data-act=new-task]', ui.dialog()),
    'the details of the file',
  );
  ui.click(ui.q('.task-strip [data-act=new-task]', ui.dialog()));
  await ui.waitFor(
    () => ui.qa('.dialog').length === 2 && ui.qa('.dialog')[1].querySelector('[data-field=title]'),
    'a new task',
  );
  const second = ui.qa('.dialog')[1];
  assert.equal(ui.q('[data-chosen]', second).dataset.chosen, '/sites/demo/guide/bild.png');
  ui.set(ui.q('[data-field=title]', second), 'Bildbeschreibung ergänzen');
  ui.click(ui.byText('footer button', 'Anlegen', second));
  await ui.waitFor(() => ui.q('.task-strip [data-task]', ui.dialog()), 'the strip shows it');
  task = (await server.api('GET', '/tasks?subject=/sites/demo/guide/bild.png')).json.tasks[0];
  assert.equal(task.subject_info.kind, 'file');

  // The list: what each task is about, as a link.
  await ui.go('#/tasks?show=open');
  await ui.waitFor(() => ui.qa('tr[data-task]').length === 2, 'both');
  const links = ui.qa('tr[data-task] .task-subject a').map((a) => a.getAttribute('href'));
  assert.deepEqual(links.sort(), ['#/edit/sites/demo/guide/konzert.yaml', '#/media/demo?file=%2Fguide%2Fbild.png']);
});

test('Hints: what Camus finds lacking, set aside as not needed, taken over as a task that is done by itself', async (t) => {
  const { server, ui } = await session(t, '#/sites', {
    ...FILES,
    'sites/demo/guide/konzert.yaml': 'type: article\ntitle: Konzert im Park\nfields:\n  image: ref:/guide/bild.png\n',
  });
  // The site gets a second language, and expects its guide in it.
  await ui.waitFor(() => ui.q('[data-view=sites] tr[data-site=demo]'), 'the sites');
  ui.click(ui.byText('button', 'Bearbeiten', ui.q('tr[data-site=demo]')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog [data-field=expect_translations]'), 'the form');
  ui.set(ui.q('.dialog [data-field=languages]'), 'de, en');
  ui.set(ui.q('.dialog [data-field=expect_translations]'), '/guide/');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(server.read('site-store/demo.yaml'), /languages: \[de, en\]\nexpect_translations: \[\/guide\]\n/);

  // The hints about the guide: an image without a description, two pages without their English version.
  const hintRow = (key, subject) => ui.q('tr[data-key="' + key + '"][data-subject="' + subject + '"]');
  await ui.go('#/tasks?show=hints&subject=' + encodeURIComponent('/sites/demo/guide'));
  await ui.waitFor(() => ui.qa('tr[data-hint]').length === 3, 'the hints about the guide');
  assert.deepEqual(
    ui.qa('tr[data-hint]').map((row) => row.dataset.key + ' ' + row.dataset.subject),
    [
      'undescribed /sites/demo/guide/bild.png',
      'untranslated:en /sites/demo/guide/index.yaml',
      'untranslated:en /sites/demo/guide/konzert.yaml',
    ],
  );
  assert.match(ui.text(hintRow('untranslated:en', '/sites/demo/guide/konzert.yaml')), /Keine Fassung in EN/);
  assert.match(ui.text(hintRow('undescribed', '/sites/demo/guide/bild.png')), /1 Seite zeigt es ohne Beschreibung/);
  assert.equal(
    ui.q('[data-act=fix]', hintRow('undescribed', '/sites/demo/guide/bild.png')).getAttribute('href'),
    '#/media/demo?file=%2Fguide%2Fbild.png',
    'fixed in the details of the file',
  );
  assert.equal(ui.text(ui.q('[data-show=hints] [data-hints-count]')), '3');

  // The home page of the guide needs no English version: set aside, and brought back.
  ui.click(ui.q('[data-act=dismiss]', hintRow('untranslated:en', '/sites/demo/guide/index.yaml')));
  await ui.waitFor(() => ui.q('.hints-dismissed'), 'set aside');
  assert.equal(ui.qa('table.hints:not([data-dismissed]) tr[data-hint]').length, 2);
  assert.match(ui.text(ui.q('.hints-dismissed summary')), /1 Hinweis als nicht nötig ausgeblendet/);
  ui.click(ui.q('.hints-dismissed [data-act=restore]'));
  await ui.waitFor(() => !ui.q('.hints-dismissed') && ui.qa('tr[data-hint]').length === 3, 'back');

  // The image becomes a task, about the image and named after the hint.
  ui.click(ui.q('[data-act=take-over]', hintRow('undescribed', '/sites/demo/guide/bild.png')));
  await ui.waitFor(() => ui.dialog() && field(ui, 'title'), 'the dialog');
  assert.equal(field(ui, 'title').value, 'Bildbeschreibung für bild.png ergänzen');
  assert.ok(ui.q('[data-info=hint]', ui.dialog()), 'it says that it is made of a hint');
  assert.ok(
    field(ui, 'where').disabled && !ui.q('[data-act=pick-subject]', ui.dialog()),
    'about what the hint is about',
  );
  ui.click(footer(ui, 'Anlegen'));
  await ui.waitFor(
    () => ui.q('.chip.task', hintRow('undescribed', '/sites/demo/guide/bild.png')),
    'the hint names its task',
  );
  let [task] = (await server.api('GET', '/tasks')).json.tasks;
  assert.deepEqual([task.hint, task.subject], ['undescribed', '/sites/demo/guide/bild.png']);

  // Described: the hint is gone, the task done by itself.
  const described = await server.api('PUT', '/sites/demo/meta/guide/bild.png', {
    meta: { alt: 'Die Bühne im Park' },
    version: '',
  });
  assert.equal(described.status, 200, described.text);
  ui.click(ui.q('[data-show=done]'));
  await ui.waitFor(() => ui.q('tr[data-task]'), 'done by itself');
  [task] = (await server.api('GET', '/tasks?state=done')).json.tasks;
  assert.equal(task.log.at(-1).kind, 'resolved');
  ui.click(ui.q('tr[data-task] .task-title'));
  await ui.waitFor(() => ui.dialog() && ui.q('.task-log', ui.dialog()), 'its history');
  assert.match(ui.text(ui.q('.task-log', ui.dialog())), /Camus hat sie erledigt/);
  ui.click(footer(ui, 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
  ui.click(ui.q('[data-show=hints]'));
  await ui.waitFor(() => ui.qa('tr[data-hint]').length === 2, 'the image needs nothing any more');
});

test('Hints: a language without a language pack, named under Sites, among the hints and when publishing', async (t) => {
  const { server, ui } = await session(t, '#/sites', {
    ...FILES,
    'site-store/demo.yaml': 'hosts: [demo.localtest.me]\ndefault: true\nlanguages: [en, de, fr]\n',
  });
  const line = await ui.waitFor(() => ui.q('[data-view=sites] tr[data-site=demo] [data-info=packs]'), 'the sites');
  assert.match(
    ui.text(line),
    /Kein Sprachpaket für Französisch: Besucher sehen die Texte von Camus dort auf Englisch\. Zu den Sprachen/,
  );
  assert.equal(ui.q('a', line).getAttribute('href'), '#/extensions');
  assert.ok(!ui.q('tr[data-site=blog] [data-info=packs]'), 'English and German are built in');

  await ui.go('#/tasks?show=hints');
  const row = await ui.waitFor(() => ui.q('tr[data-key="pack:fr"]'), 'the hint');
  assert.equal(row.dataset.subject, '/sites/demo');
  assert.match(
    ui.text(row),
    /Kein Sprachpaket für Französisch.*Die Site hat Inhalte auf Französisch \(fr\), aber Camus hat kein Sprachpaket dafür/,
  );
  assert.equal(ui.q('[data-act=fix]', row).getAttribute('href'), '#/extensions');
  ui.click(ui.q('[data-act=dismiss]', row));
  await ui.waitFor(() => ui.q('.hints-dismissed tr[data-key="pack:fr"]'), 'set aside');
  assert.ok(ui.toasts().some((x) => /Ausgeblendet: Die Site kommt ohne Paket für Französisch aus\./.test(x)));

  // a change of the demo after a first release
  const first = await server.api('POST', '/publish', { message: 'Erster Stand' });
  assert.equal(first.status, 201, first.text);
  server.write('sites/demo/guide/neu.yaml', 'type: page\ntitle: Neu\n');
  await ui.go('#/changes');
  const button = () => ui.q('.card[data-scope="site:demo"] footer button');
  await ui.waitFor(button, 'the changes of the demo');
  ui.click(button());
  const banner = await ui.waitFor(() => ui.q('.dialog [data-info=packs]'), 'the note');
  assert.match(
    ui.text(banner),
    /Camus hat kein Sprachpaket für Französisch: Besucher von .+ sehen die Texte von Camus dort auf Englisch/,
  );
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
});

test('The address of a task, as an e-mail links to it, opens the task', async (t) => {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  const created = await server.api('POST', '/tasks', { title: 'Impressum prüfen', assignee: 'dev' });
  assert.equal(created.status, 201);
  const ui = await openUI(server, '#/tasks?task=' + created.json.id);
  ui.closeAfter(t, { junk: true });
  await ui.waitFor(() => ui.dialog() && field(ui, 'title'), 'the dialog of the task');
  assert.equal(field(ui, 'title').value, 'Impressum prüfen');
  assert.ok(ui.q('[data-view=tasks]') || ui.q('.tasks-filter'), 'over the list of the tasks');
});

// The page of the comments below; commentWithReply writes a comment on its words and a reply to it, as another window
// or an agent would.
const CONCERT = {
  ...FILES,
  'sites/demo/guide/concert.yaml':
    'type: page\ntitle: Concert in the park\nfields:\n  body: Doors open at seven. Tickets at the door from six.\n',
};
async function commentWithReply(server) {
  const made = await server.api('POST', '/tasks', {
    text: 'Is it not half past six?',
    subject: '/sites/demo/guide/concert.yaml',
    anchor: { field: 'fields.body', label: 'Text', quote: 'Tickets at the door' },
  });
  assert.equal(made.status, 201);
  const replied = await server.api('POST', '/tasks/' + made.json.id + '/comments', { text: 'The poster says seven.' });
  assert.equal(replied.status, 200);
  return made.json.id;
}

test('Comments: on the text chosen in a field, with a mention; shown at the field, replied to, resolved', async (t) => {
  const { server, ui } = await session(t, '#/edit/sites/demo/guide/concert.yaml', CONCERT);
  // ben is known once a task names him
  assert.equal((await server.api('POST', '/tasks', { title: 'Order chairs', assignee: 'ben' })).status, 201);
  const bodyField = () => ui.q('.schema-field[data-field=body]');
  const editable = () => bodyField() && ui.q('[contenteditable]', bodyField());
  await ui.waitFor(() => editable() && /Tickets/.test(editable().textContent), 'the text in the form');

  // every field has its button, which takes no room in the form; with text chosen in the field, its dialog quotes the
  // passage
  const button = () => ui.q(':scope > [data-act=comment-field]', bodyField());
  await ui.waitFor(button, 'the button of the field');
  assert.equal(button().getAttribute('aria-label'), 'Kommentieren: „Text“');
  assert.equal(ui.text(button()), '', 'an icon alone');
  const others = ui.qa('[data-act=comment-field]').map((other) => other.getAttribute('aria-label'));
  assert.ok(others.includes('Kommentieren: „Titel“'), others.join(', '));
  ui.select(editable(), 21, 40);
  ui.click(button());
  await ui.waitFor(() => ui.dialog() && field(ui, 'comment-text'), 'the dialog of a new comment');
  assert.equal(ui.text(ui.q('header h2', ui.dialog())), 'Neuer Kommentar');
  assert.equal(ui.text(ui.q('.comment-quote', ui.dialog())), 'Tickets at the door');
  assert.match(ui.text(ui.q('[data-info=comment-field]', ui.dialog())), /Am Feld „Text“/);
  ui.click(footer(ui, 'Kommentieren'));
  await ui.waitFor(() => ui.toasts().some((x) => /braucht einen Text/.test(x)), 'a comment needs its text');

  // @ offers the people
  ui.set(field(ui, 'comment-text'), 'Is it not half past six? @b');
  await ui.waitFor(() => ui.q('[data-mention=ben]', ui.dialog()), 'ben is offered');
  ui.click(ui.q('[data-mention=ben]', ui.dialog()));
  assert.equal(field(ui, 'comment-text').value, 'Is it not half past six? @ben ');
  ui.click(footer(ui, 'Kommentieren'));
  await ui.waitFor(
    () => !ui.dialog() && ui.q('.field-comments [data-comment]', bodyField()),
    'the comment at its field',
  );
  const [comment] = (await server.api('GET', '/tasks?subject=/sites/demo/guide/concert.yaml')).json.tasks;
  assert.equal(comment.title, 'Is it not half past six? @ben');
  assert.deepEqual(comment.anchor, {
    field: 'fields.body',
    label: 'Text',
    quote: 'Tickets at the door',
    before: 'Doors open at seven. ',
    after: ' from six.',
  });
  assert.match(ui.text(ui.q('.field-comments [data-comment]', bodyField())), /Is it not half past six/);
  await ui.waitFor(() => ui.q('.task-strip [data-comment]'), 'among the tasks of the page');

  // its dialog: the comment, a reply, resolved
  ui.click(ui.q('.field-comments [data-comment]', bodyField()));
  await ui.waitFor(() => ui.dialog() && ui.q('.comment-thread', ui.dialog()), 'the dialog of the comment');
  assert.equal(ui.qa('.comment-thread li', ui.dialog()).length, 1);
  ui.set(field(ui, 'reply'), 'The poster says seven.');
  ui.click(footer(ui, 'Antworten'));
  await ui.waitFor(() => ui.qa('.comment-thread li', ui.dialog()).length === 2, 'the reply');
  ui.click(footer(ui, 'Erledigen'));
  await ui.waitFor(() => !ui.dialog() && !ui.q('.field-comments [data-comment]'), 'resolved, it leaves the field');
  const resolved = (await server.api('GET', '/tasks/' + comment.id)).json;
  assert.equal(resolved.state, 'done');
  assert.deepEqual(
    resolved.log.filter((e) => e.kind === 'comment').map((e) => e.text),
    ['The poster says seven.'],
  );

  // in the list: where it is; the link of an e-mail opens it at its place
  await ui.go('#/tasks?show=done');
  await ui.waitFor(() => ui.q('tr[data-task] [data-info=comment-field]'), 'the comment among the done tasks');
  assert.equal(ui.text(ui.q('tr[data-task] [data-info=comment-field]')), 'Kommentar zu „Text“: „Tickets at the door“');
  assert.equal(
    ui.q('tr[data-task] .task-subject a').getAttribute('href'),
    '#/edit/sites/demo/guide/concert.yaml?comment=' + comment.id,
  );
  await ui.go('#/edit/sites/demo/guide/concert.yaml?comment=' + comment.id);
  await ui.waitFor(() => ui.dialog() && ui.q('.comment-thread', ui.dialog()), 'the comment opened');
  assert.ok(ui.q('[data-state=done]', ui.dialog()), 'it says that it is resolved');
});

test('Comments: changed and deleted by who wrote them, moved to other words', async (t) => {
  const server = await startServer({ files: CONCERT });
  t.after(() => server.stop());
  // written before the editor opens, which loads the comments of the page then
  const id = await commentWithReply(server);
  const ui = await openUI(server, '#/edit/sites/demo/guide/concert.yaml');
  ui.closeAfter(t, { junk: true });
  const bodyField = () => ui.q('.schema-field[data-field=body]');
  const editable = () => bodyField() && ui.q('[contenteditable]', bodyField());
  const button = () => ui.q(':scope > [data-act=comment-field]', bodyField());
  const open = async () => {
    await ui.waitFor(() => ui.q('.field-comments [data-comment]', bodyField()), 'the comment at its field');
    ui.click(ui.q('.field-comments [data-comment]', bodyField()));
    await ui.waitFor(() => ui.dialog() && ui.qa('.comment-thread li', ui.dialog()).length === 2, 'its dialog');
  };
  const entries = () => ui.qa('.comment-thread li', ui.dialog());
  await open();

  // the reply changed in its place
  ui.click(ui.q('[data-act=edit-comment]', entries()[1]));
  await ui.waitFor(() => ui.q('[data-field=edit-comment]', entries()[1]), 'the reply in a field');
  ui.set(ui.q('[data-field=edit-comment]', entries()[1]), 'The poster says seven, the website six.');
  ui.click(ui.q('[data-act=save-comment]', entries()[1]));
  await ui.waitFor(() => ui.q('[data-info=edited]', entries()[1]), 'the reply says it was changed');
  assert.equal(ui.text(ui.q('.task-comment', entries()[1])), 'The poster says seven, the website six.');
  assert.equal(ui.text(ui.q('[data-info=edited]', entries()[1])), '(bearbeitet)');

  // the comment itself changed: its title follows its text
  ui.click(ui.q('[data-act=edit-comment]', entries()[0]));
  ui.set(ui.q('[data-field=edit-comment]', entries()[0]), 'Six or seven?');
  ui.click(ui.q('[data-act=save-comment]', entries()[0]));
  await ui.waitFor(() => ui.text(ui.q('.task-comment', entries()[0])) === 'Six or seven?', 'the comment changed');
  assert.equal((await server.api('GET', '/tasks/' + id)).json.title, 'Six or seven?');

  // the reply deleted: its place stays
  ui.click(ui.q('[data-act=delete-comment]', entries()[1]));
  await ui.waitFor(() => ui.qa('.dialog').length === 2, 'asked first');
  ui.click(ui.byText('footer button', 'Löschen', ui.qa('.dialog')[1]));
  await ui.waitFor(() => ui.q('[data-info=deleted]', entries()[1]), 'the reply is deleted');
  assert.equal(ui.text(ui.q('[data-info=deleted]', entries()[1])), 'Kommentar gelöscht');
  assert.ok(!ui.q('[data-act=edit-comment]', entries()[1]), 'a deleted reply is not changed');

  // moved to other words: Move, the words chosen, Move here
  ui.click(footer(ui, 'Verschieben'));
  await ui.waitFor(() => !ui.dialog() && ui.q('.comment-moving'), 'the bar of the move');
  assert.match(ui.text(ui.q('.comment-moving')), /„Six or seven\?“/);
  ui.select(editable(), 0, 20);
  await ui.waitFor(
    () => button().getAttribute('aria-label') === 'Hierhin verschieben: „Text“',
    'the button moves the comment',
  );
  ui.click(button());
  await ui.waitFor(() => !ui.q('.comment-moving'), 'moved');
  const moved = (await server.api('GET', '/tasks/' + id)).json;
  assert.equal(moved.anchor.quote, 'Doors open at seven.');
  assert.equal(moved.log.at(-1).kind, 'anchor');
  assert.equal(button().getAttribute('aria-label'), 'Kommentieren: „Text“');

  // a move called off
  await open();
  ui.click(footer(ui, 'Verschieben'));
  await ui.waitFor(() => ui.q('.comment-moving'), 'the bar of the move');
  ui.click(ui.q('[data-act=cancel-move]'));
  await ui.waitFor(() => !ui.q('.comment-moving'), 'called off');
  assert.equal((await server.api('GET', '/tasks/' + id)).json.anchor.quote, 'Doors open at seven.');
});

test('Comments: the dialog shows a comment as it is now, replied to or deleted since it was shown', async (t) => {
  const server = await startServer({ files: CONCERT });
  t.after(() => server.stop());
  const id = await commentWithReply(server);
  const ui = await openUI(server, '#/edit/sites/demo/guide/concert.yaml');
  ui.closeAfter(t, { junk: true });
  const chip = () => ui.q('.schema-field[data-field=body] .field-comments [data-comment]');
  await ui.waitFor(chip, 'the comment at its field');

  // replied to in another window: the dialog shows the reply, though the editor loaded the comment before it
  const replied = await server.api('POST', '/tasks/' + id + '/comments', { text: 'The website says six.' });
  assert.equal(replied.status, 200);
  ui.click(chip());
  const entries = () => ui.qa('.comment-thread li', ui.dialog());
  await ui.waitFor(() => ui.dialog() && entries().length === 3, 'the dialog with both replies');
  assert.equal(ui.text(ui.q('.task-comment', entries()[2])), 'The website says six.');
  ui.click(footer(ui, 'Schließen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');

  // deleted in another window: no dialog of what is gone, the chip goes
  assert.equal((await server.api('DELETE', '/tasks/' + id)).status, 204);
  ui.click(chip());
  await ui.waitFor(() => ui.toasts().some((x) => /^Aufgabe laden: /.test(x)), 'it says that it is gone');
  await ui.waitFor(() => !chip(), 'the chip goes');
  assert.ok(!ui.dialog(), 'no dialog');
});
