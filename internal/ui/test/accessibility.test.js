'use strict';
// The check of accessibility (accessibility.js): the editor counts what keeps people out of the draft, lists it and
// leads to the field, in the form as in the page; the hints name the page, and so does the dialog of a publish.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, sleep } = require('./harness');

const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==',
  'base64',
);
// a heading that skips a level, a link that says "here", and an image element without a description
const CLUB = `type: page
title: Our club
fields:
  body: |
    ### Members

    Sign up [here](ref:/join).
  elements:
    - {type: image, image: ref:/media/stage.png}
`;
const filesOf = (site) => ({
  ['sites/' + site + '/club.yaml']: CLUB,
  ['sites/' + site + '/join.yaml']: 'type: page\ntitle: Join\n',
  ['sites/' + site + '/media/stage.png']: PNG,
});

async function session(t, hash, opts = {}, site = 'demo') {
  const server = await startServer({ files: filesOf(site) });
  t.after(() => server.stop());
  const ui = await openUI(server, hash, opts);
  ui.closeAfter(t);
  return { server, ui };
}
const contentRules = (root) =>
  [...root.querySelectorAll('.camus-a11y-item:not([data-theme])')].map((item) => item.dataset.rule);
// The answers of the check held back, as storage on a slow share gives them, until release(); asked counts the checks
// the page asked for since.
function holdChecks(ui) {
  const through = ui.window.fetch;
  let release = null;
  const answered = new Promise((resolve) => (release = resolve));
  const held = { asked: 0, release: () => release() };
  ui.window.fetch = async (url, init) => {
    if (new URL(url, ui.window.location.href).pathname.startsWith('/_camus/api/accessibility/')) {
      held.asked++;
      await answered;
    }
    return through(url, init);
  };
  return held;
}

test('The editor counts what keeps people out of the draft, lists it and leads to the field', async (t) => {
  const { ui } = await session(t, '#/edit/sites/demo/club.yaml');
  const count = () => ui.q('[data-view=edit] [data-act=accessibility] .a11y-count');
  await ui.waitFor(() => count() && !count().hidden, 'the count');
  assert.equal(count().textContent, '3');
  assert.equal(count().dataset.level, 'error');
  assert.equal(
    ui.q('[data-act=accessibility]').title,
    'Barrierefreiheit: 1 Fehler, 2 Warnungen',
    'the button says what the number is',
  );

  ui.click(ui.q('[data-act=accessibility]'));
  const dialog = await ui.waitFor(() => ui.dialog() && ui.q('.camus-a11y-list', ui.dialog()) && ui.dialog(), 'list');
  assert.match(ui.text(dialog), /Im Inhalt der Seite, wie dein Entwurf sie hat: 1 Fehler, 2 Warnungen\./);
  assert.deepEqual(contentRules(dialog), ['image-description', 'heading-order', 'link-text'], 'errors first');
  const heading = ui.q('.camus-a11y-item[data-rule=heading-order]', dialog);
  assert.match(ui.text(heading), /Warnung Eine Überschrift überspringt eine Ebene\s*„Members“ ist eine Überschrift/);
  assert.match(ui.text(heading), /WCAG 1\.3\.1/);
  // the heading lies in the text of the page: the form shows its field
  ui.click(ui.q('.camus-a11y-pick', heading));
  await ui.waitFor(() => !ui.dialog(), 'the dialog closes');
  assert.ok(ui.q('.schema-field[data-field=body]').classList.contains('place-flash'), 'the field of the text');

  // the text fixed in the YAML: the count follows the draft
  ui.click(ui.byText('.tabs button', 'YAML'));
  const yaml = await ui.waitFor(() => ui.q('.editor-body textarea.yaml'), 'the YAML');
  ui.set(
    yaml,
    yaml.value.replace('### Members', '## Members').replace('[here](ref:/join)', '[for the summer course](ref:/join)'),
  );
  await ui.waitFor(() => count().textContent === '1', 'one finding left');
  assert.equal(count().dataset.level, 'error');

  // the image leads to the field of its element, back in the form
  ui.click(ui.q('[data-act=accessibility]'));
  const again = await ui.waitFor(() => ui.dialog() && ui.q('.camus-a11y-list', ui.dialog()) && ui.dialog(), 'list');
  assert.deepEqual(contentRules(again), ['image-description']);
  ui.click(ui.q('.camus-a11y-item[data-rule=image-description] .camus-a11y-pick', again));
  await ui.waitFor(() => ui.q('.el-card .schema-field[data-field=image].place-flash'), 'the image of the element');
  assert.ok(ui.q('.el-card[data-type=image] .place-flash'), 'in the card of the image');
});

test('Clicked again while the check is on its way, the button waits and opens the list once', async (t) => {
  const { ui } = await session(t, '#/edit/sites/demo/club.yaml');
  const button = () => ui.q('[data-view=edit] [data-act=accessibility]');
  await ui.waitFor(() => button() && !ui.q('.a11y-count', button()).hidden, 'the count');
  const checks = holdChecks(ui);
  for (let i = 0; i < 3; i++) ui.click(button());
  await ui.waitFor(() => checks.asked === 1, 'the check');
  assert.equal(button().getAttribute('aria-busy'), 'true', 'the button says that it waits');
  assert.equal(button().getAttribute('aria-disabled'), 'true', 'and refuses clicks, keeping the focus');
  assert.ok(ui.q('.btn-spinner', button()) && !ui.q('[data-icon=accessibility]', button()), 'a spinner for its icon');
  checks.release();
  await ui.waitFor(() => ui.q('.dialog .camus-a11y-list'), 'the list');
  await sleep(200);
  assert.equal(ui.qa('.dialog').length, 1, 'one list for three clicks');
  assert.equal(checks.asked, 1, 'from one check');
  assert.ok(!button().hasAttribute('aria-busy') && !button().hasAttribute('aria-disabled'), 'the button as before');
  assert.ok(ui.q('[data-icon=accessibility]', button()) && !ui.q('.btn-spinner', button()), 'with its icon');
});

test('Changes made while a check is on its way bring one check after it, and the list shows them', async (t) => {
  const { ui } = await session(t, '#/edit/sites/demo/club.yaml');
  const button = () => ui.q('[data-view=edit] [data-act=accessibility]');
  const count = () => ui.q('.a11y-count', button());
  await ui.waitFor(() => button() && !count().hidden, 'the count');
  ui.click(ui.byText('.tabs button', 'YAML'));
  const yaml = await ui.waitFor(() => ui.q('.editor-body textarea.yaml'), 'the YAML');
  const checks = holdChecks(ui);
  // the pause after the first change asks for a check, which takes its time
  ui.set(yaml, yaml.value.replace('### Members', '## Members'));
  await ui.waitFor(() => checks.asked === 1, 'the check of the first change');
  // the second change goes into the draft with the click, and its check waits for the first
  ui.set(yaml, yaml.value.replace('[here](ref:/join)', '[for the summer course](ref:/join)'));
  ui.click(button());
  await sleep(300);
  assert.equal(checks.asked, 1, 'no second check while the first runs');
  checks.release();
  const dialog = await ui.waitFor(() => ui.q('.dialog .camus-a11y-list') && ui.dialog(), 'the list');
  assert.deepEqual(contentRules(dialog), ['image-description'], 'of the draft with both changes');
  assert.equal(count().textContent, '1', 'the button too');
  assert.equal(checks.asked, 2, 'from the check that followed the first');
});

test('Direct editing: the bar counts the findings, the list leads to the place in the page', async (t) => {
  // the blog answers at the address of the server
  const { ui } = await session(t, '', { url: '/club', ready: '.camus-bar' }, 'blog');
  // the number shows on the menu "More", closed as it is, and beside "Accessibility" in it
  const more = ui.q('.camus-bar [data-act=more]');
  const count = ui.q('.camus-count', more);
  await ui.waitFor(() => !count.hidden, 'the count');
  assert.equal(count.textContent, '3');
  assert.equal(count.dataset.level, 'error', 'red: one of them is an error');
  assert.equal(more.title, 'Barrierefreiheit: 1 Fehler, 2 Warnungen');
  assert.equal(
    more.getAttribute('aria-label'),
    'Mehr 3 – Barrierefreiheit: 1 Fehler, 2 Warnungen',
    'its name begins with the word and the number it shows',
  );
  const item = () => ui.barItem('accessibility');
  assert.equal(ui.text(item()), 'Barrierefreiheit 3');
  assert.equal(ui.q('.camus-count', item()).dataset.level, 'error');
  ui.click(item());
  const dialog = await ui.waitFor(() => ui.q('.camus-overlay .camus-a11y-list') && ui.q('.camus-overlay'), 'list');
  assert.match(ui.text(dialog), /Barrierefreiheit\s*Im Inhalt der Seite, wie dein Entwurf sie hat: 1 Fehler/);
  assert.deepEqual(contentRules(dialog), ['image-description', 'heading-order', 'link-text']);
  await ui.waitFor(() => ui.q('.camus-bar').closest('[inert]'), 'the page behind the dialog inert');
  ui.click(ui.q('.camus-a11y-item[data-rule=link-text] .camus-a11y-pick', dialog));
  assert.ok(!ui.q('.camus-overlay'), 'the dialog closes');
  assert.ok(!ui.q('[inert]'), 'and the page is usable again at once');
  assert.ok(ui.q('[data-camus-field="fields.body"]').classList.contains('camus-a11y-flash'), 'the text of the page');
  // the image to its element
  ui.click(item());
  await ui.waitFor(() => ui.q('.camus-overlay .camus-a11y-list'), 'the list again');
  ui.click(ui.q('.camus-overlay .camus-a11y-item[data-rule=image-description] .camus-a11y-pick'));
  const image = ui.q('.camus-a11y-flash');
  assert.ok(image && image.closest('[data-camus-element="fields.elements.0"]'), 'the element of the image');
});

test('Direct editing: clicked again while the check is on its way, the button waits and lists once', async (t) => {
  const { ui } = await session(t, '', { url: '/club', ready: '.camus-bar' }, 'blog');
  const more = ui.q('.camus-bar [data-act=more]');
  await ui.waitFor(() => !ui.q('.camus-count', more).hidden, 'the count');
  const checks = holdChecks(ui);
  for (let i = 0; i < 3; i++) ui.click(ui.barItem('accessibility'));
  await ui.waitFor(() => checks.asked === 1, 'the check');
  assert.equal(more.getAttribute('aria-busy'), 'true', 'the button of the menu says that it waits');
  assert.ok(ui.q('.camus-spinner', more), 'with a spinner');
  checks.release();
  await ui.waitFor(() => ui.q('.camus-overlay .camus-a11y-list'), 'the list');
  await sleep(200);
  assert.equal(ui.qa('.camus-overlay').length, 1, 'one list for three clicks');
  assert.equal(checks.asked, 1, 'from one check');
  assert.ok(!more.hasAttribute('aria-busy') && !ui.q('.camus-spinner', more), 'the button as before');
});

test('The hints name the page, and so does the dialog of a publish that changes it', async (t) => {
  const { server, ui } = await session(t, '#/tasks?show=hints&subject=' + encodeURIComponent('/sites/demo/club.yaml'));
  const row = await ui.waitFor(() => ui.q('tr[data-key=accessibility]'), 'the hint');
  assert.equal(row.dataset.subject, '/sites/demo/club.yaml');
  assert.match(
    ui.text(row),
    /Barrieren auf der Seite\s*2 Warnungen: Eine Überschrift überspringt eine Ebene, Linktext, der nichts sagt/,
  );
  assert.equal(ui.q('[data-act=fix]', row).getAttribute('href'), '#/edit/sites/demo/club.yaml');
  assert.ok(ui.byText('select option', 'Barrieren auf Seiten'), 'a kind of hints of its own');

  const first = await server.api('POST', '/publish', { message: 'First release' });
  assert.equal(first.status, 201, first.text);
  server.write('sites/demo/club.yaml', CLUB.replace('title: Our club', 'title: Our sports club'));
  await ui.go('#/changes');
  const publish = () => ui.q('.card[data-scope="site:demo"] footer button');
  await ui.waitFor(publish, 'the changes of the demo');
  ui.click(publish());
  const banner = await ui.waitFor(() => ui.q('.dialog [data-info=accessibility]'), 'the barriers');
  assert.match(ui.text(banner), /Die Prüfung der Barrierefreiheit findet Barrieren in einer dieser Seiten:/);
  const page = ui.q('li[data-path="/sites/demo/club.yaml"]', banner);
  assert.match(ui.text(page), /\/sites\/demo\/club\.yaml 1 Fehler, 2 Warnungen/);
  assert.deepEqual(contentRules(page), ['image-description', 'heading-order', 'link-text']);
  // the link leads to the editor and closes the dialog
  ui.click(ui.q('summary a', page));
  await ui.waitFor(() => !ui.dialog(), 'closed');
});

test('The hints of a site offer the report of every finding in its pages, as CSV', async (t) => {
  const { server, ui } = await session(t, '#/tasks?show=hints');
  const report = await ui.waitFor(() => ui.q('[data-act=accessibility-report]'), 'the link');
  assert.ok(report.hidden, 'not for every site at once');
  ui.set(ui.q('[data-act=where]'), 'demo');
  await ui.waitFor(() => !report.hidden, 'the link of the demo');
  assert.equal(ui.text(report), 'Bericht zur Barrierefreiheit');
  assert.equal(report.getAttribute('href'), '/_camus/api/sites/demo/accessibility?format=csv');
  const csv = await server.api('GET', '/sites/demo/accessibility?format=csv');
  assert.equal(csv.status, 200);
  assert.match(csv.text, /\/sites\/demo\/club\.yaml,\/club,Our club,error,image-description,1\.1\.1,content/);
});

test('A site that requires accessibility refuses a change with an error, and the dialog names the page', async (t) => {
  const { server, ui } = await session(t, '#/changes');
  const first = await server.api('POST', '/publish', { message: 'First release' });
  assert.equal(first.status, 201, first.text);
  const required = await server.api('PUT', '/site-store/demo', {
    hosts: ['demo.localtest.me'],
    timezone: 'Europe/Berlin',
    languages: ['en', 'de'],
    accessibility: 'required',
  });
  assert.equal(required.status, 200, required.text);
  server.write('sites/demo/club.yaml', CLUB.replace('title: Our club', 'title: Our sports club'));
  await ui.go('#/changes');
  const publish = () => ui.q('.card[data-scope="site:demo"] footer button');
  await ui.waitFor(publish, 'the changes of the demo');
  ui.click(publish());
  const dialog = await ui.waitFor(() => ui.dialog() && ui.q('.a11y-pages', ui.dialog()) && ui.dialog(), 'refused');
  assert.match(
    ui.text(dialog),
    /Das Veröffentlichen wird abgelehnt: Eine Seite hat Fehler, die Menschen mit Behinderungen ausschließen\./,
  );
  assert.match(ui.text(dialog), /Barrieren für Menschen mit Behinderungen/);
  const page = ui.q('li[data-path="/sites/demo/club.yaml"]', dialog);
  assert.deepEqual(contentRules(page), ['image-description'], 'the errors only');
  assert.ok(ui.q('a[href="#/edit/sites/demo/club.yaml"]', page), 'a link to the editor');
});

test('The block editor marks a passage in another language, which the page then names', async (t) => {
  const page = 'type: page\ntitle: Greetings\nfields:\n  body: We say bonjour to our guests.\n';
  const server = await startServer({ files: { 'sites/demo/greetings.yaml': page } });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/edit/sites/demo/greetings.yaml');
  ui.closeAfter(t);
  const text = await ui.waitFor(() => ui.q('#sf-body > p'), 'the text');
  text.focus();
  ui.select(text, 8, 8); // the caret in "bonjour": the word
  const button = ui.qa('.camus-tools button').find((b) => b.getAttribute('aria-label') === 'Sprache der Passage');
  ui.click(button);
  const items = () => ui.qa('.camus-langmenu [role=menuitemradio]');
  await ui.waitFor(() => items().length, 'the menu');
  assert.deepEqual(
    items()
      .slice(0, 4)
      .map((item) => item.textContent),
    ['Die Sprache der Seite', 'Englisch (en)', 'Deutsch (de)', 'Französisch (fr)'],
    'the languages of the site first',
  );
  ui.click(items().find((item) => item.dataset.lang === 'fr'));
  assert.equal(ui.q('#sf-body span[lang=fr]').textContent, 'bonjour');
  const draft = async () =>
    ((await server.api('GET', '/models/sites/demo/greetings.yaml?draft=1')).json || {}).yaml || '';
  await ui.waitFor(async () => /We say \[bonjour\]\{lang=fr\} to our guests\./.test(await draft()), 'in the draft');
  // the button shows the language at the caret; the language of the page takes it away
  assert.equal(button.getAttribute('aria-pressed'), 'true');
  ui.click(button);
  await ui.waitFor(() => items().length, 'the menu again');
  assert.equal(ui.q('.camus-langmenu [aria-checked=true]').dataset.lang, 'fr');
  ui.click(items()[0]);
  await ui.waitFor(async () => /We say bonjour to our guests\./.test(await draft()), 'taken away');
});

test('The statement on accessibility takes in what the check finds on the site, with links to the pages', async (t) => {
  const statement = 'type: accessibility-statement\ntitle: Accessibility\nfields:\n  scope: demo.example.org\n';
  // seven pages more whose heading skips a level: more than the statement names
  const meetings = Object.fromEntries(
    [1, 2, 3, 4, 5, 6, 7].map((i) => [
      `sites/demo/meetings/meeting-${i}.yaml`,
      `type: page\ntitle: Meeting ${i}\nfields:\n  body: "### Present\\n\\nThe board."\n`,
    ]),
  );
  const files = { ...filesOf('demo'), ...meetings, 'sites/demo/accessibility.yaml': statement };
  const server = await startServer({ files });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/edit/sites/demo/accessibility.yaml');
  ui.closeAfter(t);
  const button = await ui.waitFor(() => ui.q('[data-act=take-barriers]'), 'the button below the field');
  assert.match(ui.text(button), /Übernehmen, was die Prüfung findet/);
  ui.click(button);
  const draft = async () =>
    ((await server.api('GET', '/models/sites/demo/accessibility.yaml?draft=1')).json || {}).yaml || '';
  await ui.waitFor(async () => /Die Prüfung der Barrierefreiheit fand am/.test(await draft()), 'in the draft');
  const yaml = await draft();
  assert.match(yaml, /\n *- Bild ohne Beschreibung \(WCAG 1\.1\.1\): .*\[Our club\]\(ref:\/club\)/, yaml);
  assert.match(yaml, /\n *- Linktext, der nichts sagt \(WCAG 2\.4\.4\): \[Our club\]\(ref:\/club\)/, yaml);
  const page = String.raw`\[[^\]]+\]\(ref:[^)]+\)`;
  const skips = String.raw`\n *- Eine Überschrift überspringt eine Ebene \(WCAG 1\.3\.1\): `;
  const fivePages = new RegExp(`${skips}(${page}, ){4}${page} und 3 weitere Seiten\n`);
  assert.match(yaml, fivePages, 'the first five pages of a rule, then how many more: ' + yaml);
  assert.ok(
    yaml.indexOf('Bild ohne Beschreibung') < yaml.indexOf('Linktext, der nichts sagt'),
    'the errors first: ' + yaml,
  );
  assert.ok(ui.q('#sf-issues li a'), 'the list shows in the field, with the links');
  assert.match(ui.text(ui.q('[data-act=take-barriers]').parentElement), /Übernommen: Sag zu jedem, warum/);
});

test('A dialog keeps the keyboard in it while it is open and gives the focus back when it closes', async (t) => {
  const { ui } = await session(t, '#/edit/sites/demo/club.yaml');
  const button = await ui.waitFor(() => ui.q('[data-view=edit] [data-act=accessibility]'), 'the button');
  button.focus();
  ui.click(button);
  const dialog = await ui.waitFor(() => ui.dialog(), 'the dialog');
  await ui.waitFor(() => ui.q('#main').hasAttribute('inert'), 'the page behind it inert');
  assert.ok(ui.q('header.topbar').hasAttribute('inert') && ui.q('#nav').hasAttribute('inert'), 'all of it');
  assert.ok(!ui.q('#toasts').hasAttribute('inert'), 'what goes wrong is still read out');

  const stops = ui
    .qa('a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select, textarea', dialog)
    .filter((el) => !el.closest('[hidden]'));
  const [first, last] = [stops[0], stops[stops.length - 1]];
  assert.ok(stops.length > 1, 'the dialog has several stops');
  last.focus();
  ui.key(last, 'Tab');
  assert.equal(ui.doc.activeElement, first, 'Tab on the last stop goes to the first');
  ui.key(first, 'Tab', { shiftKey: true });
  assert.equal(ui.doc.activeElement, last, 'Shift+Tab on the first goes to the last');
  ui.q('#lang-select').focus();
  assert.ok(dialog.contains(ui.doc.activeElement), 'the focus cannot leave it');

  ui.key(ui.doc.activeElement, 'Escape');
  await ui.waitFor(() => !ui.dialog(), 'the dialog closed');
  assert.ok(!ui.q('#main').hasAttribute('inert') && !ui.q('#nav').hasAttribute('inert'), 'the page is usable again');
  assert.equal(ui.doc.activeElement, button, 'the focus is back on the button that opened it');
});
