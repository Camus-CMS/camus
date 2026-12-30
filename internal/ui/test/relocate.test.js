'use strict';
// Copy, duplicate, rename and move in the interface: the "More" menu, the dialog with its live preview, and what ends
// up on the server.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==',
  'base64',
);

// A small guide in the demo site whose pages point at each other and at a picture.
const GUIDE = {
  'sites/demo/guide/index.yaml': 'type: page\ntitle: Guide\n',
  'sites/demo/guide/intro.yaml': 'type: page\ntitle: Einführung\nfields:\n  next: ref:/guide/setup\n',
  'sites/demo/guide/setup.yaml': 'type: page\ntitle: Einrichtung\nfields:\n  back: ref:/guide/intro\n',
  'sites/demo/guide/shot.png': PNG,
  'sites/demo/links.yaml':
    'type: page\ntitle: Links\nfields:\n  guide: ref:/guide/intro\n  also: ref:/guide/setup\n  image: ref:/guide/shot.png\n',
};

async function guideSession(t, hash = '#/content/demo/guide', ready = 'tr[data-name]') {
  const server = await startServer({ files: GUIDE });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'the page is ready');
  return { server, ui };
}

const row = (ui, name) => ui.q('tr[data-name="' + name + '"]');

// Opens the dialog for a row in the given mode via the menu, the way a person would.
async function openDialog(ui, name, action) {
  ui.click(ui.q('[data-menu=more]', row(ui, name)));
  ui.click(ui.q('[data-action=' + action + ']', row(ui, name)));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
}

const field = (ui, name) => ui.q('.dialog [data-field=' + name + ']');
const previewText = (ui) => ui.text(ui.q('.dialog [data-preview]'));
const confirmButton = (ui, label) => ui.byText('.dialog footer button', label);
const waitForPlan = (ui) =>
  ui.waitFor(() => ui.q('.dialog .relocate-summary') || ui.q('.dialog [data-kind=failure]'), 'the preview');

test('"More" menu: accessible, keyboard operable, and only where it makes sense', async (t) => {
  const { ui } = await guideSession(t);
  const button = ui.q('[data-menu=more]', row(ui, 'intro.yaml'));
  assert.equal(button.getAttribute('aria-haspopup'), 'menu');
  assert.equal(button.getAttribute('aria-expanded'), 'false');
  const menu = ui.q('.menu', row(ui, 'intro.yaml'));
  assert.equal(menu.hidden, true);

  ui.click(button);
  assert.equal(menu.hidden, false);
  assert.equal(button.getAttribute('aria-expanded'), 'true');
  assert.deepEqual(
    ui.qa('[role=menuitem]', menu).map((item) => ui.text(item)),
    [
      'Duplizieren',
      'Kopieren nach …',
      'Umbenennen / Verschieben …',
      'Vorschau-Link …',
      'Leute …',
      'Aufgabe anlegen …',
      'Löschen',
    ],
  );
  assert.equal(ui.doc.activeElement, ui.q('[data-action=duplicate]', menu), 'the first entry has the focus');
  ui.key(ui.doc.activeElement, 'ArrowDown');
  assert.equal(ui.doc.activeElement, ui.q('[data-action=copy]', menu));
  ui.key(ui.doc.activeElement, 'ArrowUp');
  ui.key(ui.doc.activeElement, 'ArrowUp'); // wraps around to deleting, the last entry
  assert.equal(ui.doc.activeElement, ui.q('[data-action=delete]', menu));
  ui.key(ui.doc.activeElement, 'Escape');
  assert.equal(menu.hidden, true);
  assert.equal(button.getAttribute('aria-expanded'), 'false');
  assert.equal(ui.doc.activeElement, button, 'Escape returns the focus to the button');

  ui.click(button);
  ui.doc.body.dispatchEvent(new ui.window.MouseEvent('click', { bubbles: true }));
  assert.equal(menu.hidden, true, 'a click elsewhere closes the menu');

  // The folder page (index.yaml of a folder) is a page like any other and has the whole menu.
  const folderPage = row(ui, 'index.yaml');
  ui.click(ui.q('[data-menu=more]', folderPage));
  assert.deepEqual(
    ui.qa('[role=menuitem]', ui.q('.menu', folderPage)).map((item) => [ui.text(item), item.disabled]),
    [
      ['Duplizieren', false],
      ['Kopieren nach …', false],
      ['Umbenennen / Verschieben …', false],
      ['Vorschau-Link …', false],
      ['Leute …', false],
      ['Aufgabe anlegen …', false],
      ['Löschen', false],
    ],
  );
  ui.key(ui.doc.activeElement, 'Escape');
  await ui.go('#/content/demo');
  await ui.waitFor(() => row(ui, 'guide'), 'the site root');
  assert.ok(ui.q('[data-menu=more]', row(ui, 'guide')), 'folders have the menu');
  // The home page can be copied but not moved, as the server says: the entry is there, greyed out, with the reason.
  const home = row(ui, 'index.yaml');
  assert.ok(ui.q('[data-menu=more]', home), 'the home page has the menu');
  ui.click(ui.q('[data-menu=more]', home));
  const entries = Object.fromEntries(
    ui.qa('[role=menuitem]', ui.q('.menu', home)).map((item) => [item.dataset.action, item]),
  );
  assert.equal(entries.duplicate.disabled, false);
  assert.equal(entries.copy.disabled, false);
  assert.equal(entries.move.disabled, true);
  assert.match(entries.move.title, /Startseite.*nicht verschieben/);
  ui.key(ui.doc.activeElement, 'Escape');
});

test('The home page can be duplicated, and the server agrees', async (t) => {
  const { server, ui } = await guideSession(t, '#/content/demo', 'tr[data-name="index.yaml"]');
  await openDialog(ui, 'index.yaml', 'duplicate');
  assert.equal(field(ui, 'address').value, '/index-kopie');
  await waitForPlan(ui);
  ui.click(confirmButton(ui, 'Duplizieren'));
  await ui.waitFor(() => !ui.dialog(), 'dialog closed');
  assert.match(server.read('sites/demo/index-kopie.yaml'), /^type: /);
  assert.ok(server.read('sites/demo/index.yaml'), 'the home page itself is untouched');
});

test('The menu of the settings files only deletes them: the server refuses to copy or move them', async (t) => {
  const { ui } = await guideSession(t, '#/content/blog', 'tr[data-name]');
  assert.ok(row(ui, '_navigation.yaml') && row(ui, '_site.yaml'), 'the rows exist');
  for (const name of ['_navigation.yaml', '_site.yaml'])
    assert.deepEqual(
      ui.qa('[role=menuitem]', ui.q('.menu', row(ui, name))).map((item) => item.dataset.action),
      ['delete'],
      name,
    );
});

// jsdom lays nothing out, so the geometry is given: the window is 600 high, the list 150 high.
function withGeometry(ui, rect) {
  const win = ui.window;
  Object.defineProperty(win, 'innerHeight', { value: 600, configurable: true });
  Object.defineProperty(win, 'innerWidth', { value: 1000, configurable: true });
  Object.defineProperty(win.HTMLElement.prototype, 'offsetHeight', {
    configurable: true,
    get() {
      return this.classList && this.classList.contains('menu') ? 150 : 0;
    },
  });
  Object.defineProperty(win.HTMLElement.prototype, 'offsetWidth', {
    configurable: true,
    get() {
      return this.classList && this.classList.contains('menu') ? 240 : 0;
    },
  });
  return (button) => {
    button.getBoundingClientRect = () => ({
      top: rect.top,
      bottom: rect.top + 28,
      left: 700,
      right: 760,
      width: 60,
      height: 28,
      x: 700,
      y: rect.top,
    });
  };
}

test('The "More" list is placed relative to the window: it opens upwards near the bottom and is never cut off by the table', async (t) => {
  const { ui } = await guideSession(t);
  const button = ui.q('[data-menu=more]', row(ui, 'setup.yaml'));
  const menu = ui.q('.menu', row(ui, 'setup.yaml'));

  // plenty of room below: it opens below the button, right edges aligned
  withGeometry(ui, { top: 100 })(button);
  ui.click(button);
  assert.equal(
    menu.style.position,
    'fixed',
    'relative to the window, so no container with overflow: hidden can clip it',
  );
  assert.equal(menu.dataset.placement, 'down');
  assert.equal(menu.style.top, '132px', 'right below the button (bottom 128 + 4)');
  assert.equal(menu.style.left, '520px', "its right edge (760) is the button's");
  ui.key(ui.doc.activeElement, 'Escape');
  assert.equal(menu.style.position, '', 'closed: the inline placement is gone again');
  assert.equal(menu.dataset.placement, undefined);

  // the last rows: 600 - 556 is too little for 150, so it opens above the button
  withGeometry(ui, { top: 540 })(button);
  ui.click(button);
  assert.equal(menu.dataset.placement, 'up');
  assert.equal(menu.style.top, '386px', 'above the button: 540 - 150 - 4');
  assert.ok(parseInt(menu.style.top, 10) + 150 <= 540, 'it ends above the button');
  ui.key(ui.doc.activeElement, 'Escape');

  // very little room both above and below: it stays inside the window
  withGeometry(ui, { top: 30 })(button);
  ui.click(button);
  assert.ok(
    parseInt(menu.style.top, 10) >= 8 && parseInt(menu.style.top, 10) + 150 <= 600 - 8,
    'inside the window: ' + menu.style.top,
  );
  // and scrolling closes it, like a native menu
  ui.doc.dispatchEvent(new ui.window.Event('scroll'));
  ui.window.dispatchEvent(new ui.window.Event('scroll'));
  assert.equal(menu.hidden, true, 'a scroll closes the list');
  ui.window.dispatchEvent(new ui.window.Event('resize'));
});

// A right-click on a row opens its "More" menu at the pointer, as the desktop does; near the edge of the window it
// stays inside. Shift keeps the menu of the browser, and so does a field.
test('A right-click on a row or a card opens its "More" menu at the pointer', async (t) => {
  const { ui } = await guideSession(t);
  withGeometry(ui, { top: 100 })(ui.q('[data-menu=more]', row(ui, 'setup.yaml')));
  const rightClick = (target, opts = {}) => {
    const event = new ui.window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, button: 2, ...opts });
    target.dispatchEvent(event);
    return event;
  };
  const menuOf = (name) => ui.q('[data-menu=more] + .menu', row(ui, name));

  const click = rightClick(ui.q('td', row(ui, 'setup.yaml')), { clientX: 120, clientY: 200 });
  assert.equal(click.defaultPrevented, true, 'not the menu of the browser');
  assert.equal(menuOf('setup.yaml').hidden, false);
  assert.equal(menuOf('setup.yaml').style.left, '120px', 'it begins at the pointer');
  assert.equal(menuOf('setup.yaml').style.top, '200px');
  assert.equal(ui.doc.activeElement, ui.q('.menu-item', menuOf('setup.yaml')), 'the keyboard is in it');

  // another row: the first menu closes, the other opens; near the right and the bottom edge it stays inside
  rightClick(ui.q('td', row(ui, 'intro.yaml')), { clientX: 990, clientY: 590 });
  assert.equal(menuOf('setup.yaml').hidden, true);
  assert.equal(menuOf('intro.yaml').hidden, false);
  assert.equal(menuOf('intro.yaml').style.left, 1000 - 240 - 8 + 'px');
  assert.equal(menuOf('intro.yaml').dataset.placement, 'up');
  assert.equal(menuOf('intro.yaml').style.top, 590 - 150 + 'px');
  ui.key(ui.doc.activeElement, 'Escape');
  assert.equal(menuOf('intro.yaml').hidden, true);
  assert.equal(ui.doc.activeElement, ui.q('[data-menu=more]', row(ui, 'intro.yaml')), 'the focus goes to its button');

  // with Shift the browser's menu, for a link to open elsewhere
  assert.equal(rightClick(ui.q('a', row(ui, 'setup.yaml')), { shiftKey: true }).defaultPrevented, false);
  assert.equal(menuOf('setup.yaml').hidden, true);
  // the key of the menu opens it at its button
  rightClick(row(ui, 'setup.yaml'), { button: 0 });
  assert.equal(menuOf('setup.yaml').hidden, false);
  assert.equal(menuOf('setup.yaml').style.left, '520px', 'at its button, as a click on it');
  ui.key(ui.doc.activeElement, 'Escape');

  // a card of the media view likewise
  await ui.go('#/media/demo');
  ui.click(await ui.waitFor(() => ui.q('.media-tree [data-folder="/guide"]'), 'the folder in the tree'));
  const card = await ui.waitFor(() => ui.q('.media-card[data-path="/guide/shot.png"]'), 'the card');
  assert.equal(rightClick(ui.q('figcaption', card), { clientX: 300, clientY: 100 }).defaultPrevented, true);
  assert.equal(ui.q('[data-menu=more] + .menu', card).hidden, false);
  assert.ok(ui.q('[data-action=move]', card), 'with what its "More" holds');
  // but a field keeps the menu of the browser
  assert.equal(rightClick(ui.q('input[type=checkbox]', card)).defaultPrevented, false);
});

test('Duplicate: sensible defaults, a live preview, and a copy next to the original', async (t) => {
  const { server, ui } = await guideSession(t);
  await openDialog(ui, 'intro.yaml', 'duplicate');
  assert.equal(field(ui, 'address').value, '/guide/intro-kopie');
  assert.equal(field(ui, 'title').value, 'Einführung (Kopie)');
  assert.equal(field(ui, 'site').closest('label').hidden, true, 'a duplicate stays in its site');
  assert.equal(field(ui, 'update-references').closest('label').hidden, true, 'only a move updates references');
  await waitForPlan(ui);
  assert.match(previewText(ui), /Die Seite wird kopiert nach \/guide\/intro-kopie\.yaml/);
  assert.ok(!confirmButton(ui, 'Duplizieren').disabled);
  assert.equal(server.exists('sites/demo/guide/intro-kopie.yaml'), false, 'the preview changes nothing');

  ui.set(field(ui, 'title'), 'Einführung, die zweite');
  await ui.waitFor(() => !ui.q('.dialog [data-preview] p.muted'), 'preview refreshed');
  ui.click(confirmButton(ui, 'Duplizieren'));
  await ui.waitFor(() => !ui.dialog(), 'dialog closed');
  await ui.waitFor(() => row(ui, 'intro-kopie.yaml'), 'the copy appears in the list');
  assert.ok(ui.toasts().some((text) => /Dupliziert/.test(text)));
  assert.match(server.read('sites/demo/guide/intro-kopie.yaml'), /title: Einführung, die zweite/);
  assert.match(server.read('sites/demo/guide/intro.yaml'), /title: Einführung\n/, 'the original is untouched');
  assert.match(
    server.read('sites/demo/links.yaml'),
    /guide: ref:\/guide\/intro\n/,
    'others keep pointing at the original',
  );

  // A second duplicate with the same name collides, and the dialog says so before anything happens.
  await openDialog(ui, 'intro.yaml', 'duplicate');
  await waitForPlan(ui);
  assert.match(ui.text(ui.q('.dialog [data-kind=conflicts]')), /gibt es schon/);
  assert.ok(confirmButton(ui, 'Duplizieren').disabled, 'the button is off while there is a conflict');
  ui.set(field(ui, 'address'), '/guide/intro-dritte');
  await ui.waitFor(() => !ui.q('.dialog [data-kind=conflicts]') && ui.q('.dialog .relocate-summary'), 'conflict gone');
  assert.ok(!confirmButton(ui, 'Duplizieren').disabled);
});

test('Move: the preview names the pages that will be updated, and they really are', async (t) => {
  const { server, ui } = await guideSession(t);
  await openDialog(ui, 'intro.yaml', 'move');
  assert.equal(field(ui, 'address').value, '/guide/intro', 'a move starts from the current address');
  assert.ok(confirmButton(ui, 'Verschieben').disabled, 'nothing changes yet');
  assert.match(previewText(ui), /bisherige Ort/);

  ui.set(field(ui, 'address'), '/guide/willkommen');
  await waitForPlan(ui);
  const rewrites = ui.q('.dialog [data-kind=rewrites]');
  assert.match(ui.text(rewrites), /2 andere Seiten werden angepasst/);
  assert.deepEqual(
    ui
      .qa('li', rewrites)
      .map((li) => li.dataset.page)
      .sort(),
    ['/sites/demo/guide/setup.yaml', '/sites/demo/links.yaml'],
  );
  assert.match(ui.text(rewrites), /ref:\/guide\/intro → ref:\/guide\/willkommen/);
  assert.equal(field(ui, 'leave-redirect').closest('label').hidden, false, 'a single page can leave a redirect');

  // Without updating the references, the dialog warns what will break.
  ui.check(field(ui, 'update-references'), false);
  await ui.waitFor(() => ui.q('.dialog [data-kind=warning]'), 'warning');
  assert.match(ui.text(ui.q('.dialog [data-kind=warning]')), /2 Seiten zeigen danach noch auf die alte Adresse/);
  assert.equal(ui.q('.dialog [data-kind=rewrites]'), null);
  ui.check(field(ui, 'update-references'), true);
  await ui.waitFor(() => ui.q('.dialog [data-kind=rewrites]'), 'rewrites again');

  ui.click(confirmButton(ui, 'Verschieben'));
  await ui.waitFor(() => !ui.dialog() && row(ui, 'willkommen.yaml'), 'moved');
  assert.equal(row(ui, 'intro.yaml'), null);
  assert.ok(ui.toasts().some((text) => /Verschoben/.test(text)));
  assert.match(server.read('sites/demo/links.yaml'), /guide: ref:\/guide\/willkommen\n/);
  assert.match(server.read('sites/demo/guide/setup.yaml'), /back: ref:\/guide\/willkommen\n/);
  assert.equal(server.exists('sites/demo/guide/intro.yaml'), false);
});

test('Move can leave a redirect at the old address', async (t) => {
  const { server, ui } = await guideSession(t);
  await openDialog(ui, 'intro.yaml', 'move');
  ui.set(field(ui, 'address'), '/guide/willkommen');
  ui.check(field(ui, 'leave-redirect'), true);
  await ui.waitFor(() => /Weiterleitung/.test(previewText(ui)), 'redirect announced');
  ui.click(confirmButton(ui, 'Verschieben'));
  await ui.waitFor(() => !ui.dialog() && row(ui, 'willkommen.yaml'), 'moved');
  assert.match(
    server.read('sites/demo/guide/intro.yaml'),
    /type: redirect[\s\S]*target: "ref:\/guide\/willkommen"[\s\S]*status: 301/,
  );
  assert.ok(row(ui, 'intro.yaml'), 'the redirect page sits at the old address');
});

test('Rename a folder: everything below moves and everything that pointed at it follows', async (t) => {
  const { server, ui } = await guideSession(t, '#/content/demo');
  await ui.waitFor(() => row(ui, 'guide'), 'site root');
  await openDialog(ui, 'guide', 'move');
  assert.match(ui.text(ui.q('.dialog h2')), /Ordner/);
  const redirect = field(ui, 'leave-redirect').closest('label');
  assert.equal(redirect.hidden, false, 'a folder can leave a redirect too');
  assert.match(ui.text(redirect), /auch für jede Adresse darunter/);
  ui.set(field(ui, 'address'), '/handbuch');
  await waitForPlan(ui);
  assert.match(previewText(ui), /Der Ordner mit 4 Dateien wird verschoben nach \/handbuch/);
  assert.match(ui.text(ui.q('.dialog [data-kind=rewrites]')), /1 andere Seite wird angepasst/);
  ui.click(confirmButton(ui, 'Verschieben'));
  await ui.waitFor(() => !ui.dialog() && row(ui, 'handbuch'), 'renamed');
  assert.equal(row(ui, 'guide'), null);
  for (const moved of ['index.yaml', 'intro.yaml', 'setup.yaml', 'shot.png'])
    assert.ok(server.exists('sites/demo/handbuch/' + moved), moved);
  assert.equal(server.exists('sites/demo/guide'), false, 'the old folder is gone');
  const links = server.read('sites/demo/links.yaml');
  assert.match(links, /guide: ref:\/handbuch\/intro/);
  assert.match(links, /image: ref:\/handbuch\/shot\.png/);
  assert.match(server.read('sites/demo/handbuch/intro.yaml'), /next: ref:\/handbuch\/setup/);
});

test('Copy a folder to another site; a warning about references that point at nothing there does not block it', async (t) => {
  const { server, ui } = await guideSession(t);
  await openDialog(ui, 'intro.yaml', 'copy');
  assert.equal(field(ui, 'site').closest('label').hidden, false, 'a copy may go to another site');
  assert.deepEqual(
    ui.qa('option', field(ui, 'site')).map((o) => o.value),
    ['demo', 'blog'],
  );
  ui.set(field(ui, 'site'), 'blog');
  ui.set(field(ui, 'address'), '/imported/intro');
  await waitForPlan(ui);
  assert.match(previewText(ui), /nach \/imported\/intro\.yaml/);
  assert.match(ui.text(ui.q('.dialog [data-kind=warning]')), /Verweise in der Kopie, die ins Leere zeigen/);
  assert.ok(!confirmButton(ui, 'Kopieren').disabled, 'a warning is not a conflict');
  ui.click(confirmButton(ui, 'Kopieren'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
  assert.ok(server.exists('sites/blog/imported/intro.yaml'));
  assert.ok(server.exists('sites/demo/guide/intro.yaml'));
  // Moving between sites is not offered: the site choice is only there for copies.
  await ui.waitFor(() => row(ui, 'setup.yaml'), 'the list is drawn again');
  await openDialog(ui, 'setup.yaml', 'move');
  assert.equal(field(ui, 'site').closest('label').hidden, true);
});

test('Media: a picture is renamed and the pages that show it follow', async (t) => {
  const { server, ui } = await guideSession(t);
  await openDialog(ui, 'shot.png', 'move');
  ui.set(field(ui, 'address'), '/media/screenshot.png');
  await waitForPlan(ui);
  assert.match(previewText(ui), /Die Datei wird verschoben nach \/media\/screenshot\.png/);
  assert.match(ui.text(ui.q('.dialog [data-kind=rewrites]')), /1 andere Seite/);
  ui.click(confirmButton(ui, 'Verschieben'));
  await ui.waitFor(() => !ui.dialog() && !row(ui, 'shot.png'), 'moved');
  assert.match(server.read('sites/demo/links.yaml'), /image: ref:\/media\/screenshot\.png/);
  // A media file cannot take a page's name or a forbidden type.
  await ui.go('#/content/demo/media');
  await ui.waitFor(() => row(ui, 'screenshot.png'), 'the media folder');
  await openDialog(ui, 'screenshot.png', 'move');
  ui.set(field(ui, 'address'), '/media/screenshot.exe');
  await waitForPlan(ui);
  assert.match(ui.text(ui.q('.dialog [data-kind=failure]')), /nicht erlaubt/);
  assert.ok(confirmButton(ui, 'Verschieben').disabled);
});

test('Media: a file is renamed in the media view, with its details, and the pages that show it follow', async (t) => {
  const files = {
    ...GUIDE,
    'sites/demo/media/poster.png': PNG,
    'sites/demo/media/_meta/poster.png.yaml': 'alt: A poster of the summer festival\n',
    'sites/demo/festival.yaml': 'type: page\ntitle: Festival\nfields:\n  image: ref:/media/poster.png\n',
  };
  const server = await startServer({ files });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/media/demo');
  ui.closeAfter(t);
  const card = () => ui.q('.media-card[data-path="/media/poster.png"]');
  await ui.waitFor(card, 'the media');
  const more = ui.q('[data-menu=more]', card());
  assert.equal(more.getAttribute('title'), 'Mehr zu poster.png');
  ui.click(more);
  ui.click(ui.q('[data-action=move]', card()));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  ui.set(field(ui, 'address'), '/media/summer-festival.png');
  await waitForPlan(ui);
  ui.click(confirmButton(ui, 'Verschieben'));
  await ui.waitFor(() => !ui.dialog() && ui.q('.media-card[data-path="/media/summer-festival.png"]'), 'renamed');
  assert.equal(card(), null);
  assert.throws(() => server.read('sites/demo/media/poster.png'), /ENOENT/);
  assert.equal(
    server.read('sites/demo/media/_meta/summer-festival.png.yaml'),
    'alt: A poster of the summer festival\n',
  );
  assert.match(server.read('sites/demo/festival.yaml'), /image: ref:\/media\/summer-festival\.png/);
});

test('Bad input is explained at once, without asking the server', async (t) => {
  const { ui } = await guideSession(t);
  await openDialog(ui, 'intro.yaml', 'move');
  const asked = () => ui.state.responses.filter((r) => /\/files\//.test(r.path)).length;
  const before = asked();
  for (const [value, message] of [
    ['', /Bitte einen Namen/],
    ['/guide/mit leerzeichen', /Erlaubt sind/],
    ['/guide/ümlaut', /Erlaubt sind/],
    ['/guide/intro', /bisherige Ort/],
  ]) {
    ui.set(field(ui, 'address'), value);
    assert.match(ui.text(ui.q('.dialog [data-kind=failure]')), message, JSON.stringify(value));
    assert.ok(confirmButton(ui, 'Verschieben').disabled);
  }
  assert.equal(asked(), before, 'no request went out for any of them');
  // Server-side refusals arrive in German.
  ui.set(field(ui, 'address'), '/guide/setup');
  await ui.waitFor(() => ui.q('.dialog [data-kind=conflicts]'), 'conflict');
  assert.match(ui.text(ui.q('.dialog [data-kind=conflicts]')), /„\/sites\/demo\/guide\/setup\.yaml“ gibt es schon\./);
  // Typing quickly only asks about the last input (outdated answers are ignored).
  ui.set(field(ui, 'address'), '/guide/a');
  ui.set(field(ui, 'address'), '/guide/ab');
  ui.set(field(ui, 'address'), '/guide/abc');
  await ui.waitFor(() => /\/guide\/abc\.yaml/.test(previewText(ui)), 'last input wins');
  assert.equal(ui.qa('.dialog .relocate-summary').length, 1);
  ui.assertNoJunk();
});

test('Folder into itself is refused with an explanation', async (t) => {
  const { ui } = await guideSession(t, '#/content/demo');
  await ui.waitFor(() => row(ui, 'guide'), 'root');
  await openDialog(ui, 'guide', 'copy');
  ui.set(field(ui, 'address'), '/guide/innen');
  await waitForPlan(ui);
  assert.match(
    ui.text(ui.q('.dialog [data-kind=failure]')),
    /Das Ziel darf nicht die Quelle selbst oder ein Ort darin sein/,
  );
  assert.ok(confirmButton(ui, 'Kopieren').disabled);
});

test('In the editor: move the page being edited, but only once it is saved', async (t) => {
  const { server, ui } = await guideSession(t, '#/edit/sites/demo/guide/intro.yaml', '[data-menu=more]');
  await ui.waitFor(() => ui.q('[data-menu=more]'), 'the editor header');
  assert.equal(ui.window.location.hash, '#/edit/sites/demo/guide/intro.yaml');

  // Unsaved changes are not carried along by a move: the editor asks to save first and does not open the dialog.
  const firstText = ui.q('[data-view=editor] input[type=text], .editor-pane input[type=text]');
  assert.ok(firstText, 'a field to edit');
  ui.set(firstText, firstText.value + ' (geändert)');
  ui.click(ui.q('[data-menu=more]'));
  ui.click(ui.q('[data-action=move]'));
  assert.ok(ui.toasts().some((text) => /speichere die Seite zuerst/.test(text)));
  assert.equal(ui.dialog(), null);

  // Saved: the dialog opens, and after the move the editor shows the page at its new place.
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => ui.toasts().some((text) => /^Gespeichert/.test(text)), 'saved');
  assert.match(server.read('sites/demo/guide/intro.yaml'), /\(geändert\)/, 'the change is on the server now');
  ui.click(ui.q('[data-menu=more]'));
  ui.click(ui.q('[data-action=move]'));
  await ui.waitFor(() => ui.dialog(), 'dialog');
  ui.set(field(ui, 'address'), '/guide/willkommen');
  await waitForPlan(ui);
  ui.click(confirmButton(ui, 'Verschieben'));
  await ui.waitFor(
    () => ui.window.location.hash === '#/edit/sites/demo/guide/willkommen.yaml',
    'the editor follows the page',
  );
  assert.ok(server.exists('sites/demo/guide/willkommen.yaml'));
  assert.equal(server.exists('sites/demo/guide/intro.yaml'), false);
});
