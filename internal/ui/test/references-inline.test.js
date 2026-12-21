'use strict';
// A list of references edited directly in the real page: the related pages Aurora shows as cards below an article. As
// with the content elements, every card gets a toolbar (drag it elsewhere, earlier, later, take it out), and at the end
// of the list buttons add a page and open the whole list in a small form. Every change goes into the draft at once and
// the page reloads to show the cards.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, stagedFile } = require('./harness');

async function editPage(t, url, files = {}, opts = {}) {
  const server = await startServer({ files, ...opts });
  const ui = await openUI(server, '', { url, ready: '.camus-bar' });
  ui.closeAfter(t, { server });
  return { server, ui };
}

const LIST = 'fields.related';
const list = (ui, p = LIST) => ui.q('[data-camus-field="' + p + '"]');
const item = (ui, i, p = LIST) => ui.q('[data-camus-item="' + p + '.' + i + '"]');
const tool = (ui, i, act, p = LIST) => ui.q(':scope > .camus-eltools [data-act=' + act + ']', item(ui, i, p));
const adder = (ui, act, p = LIST) => ui.q('.camus-refadd [data-act=' + act + ']', list(ui, p));
const decorated = (ui, p = LIST) => ui.waitFor(() => list(ui, p) && adder(ui, 'edit-list', p), 'the tools of the list');
const reloaded = (ui) => ui.waitFor(() => ui.state.navigations.length > 0, 'the page reloads to show the list');
const form = (ui) => ui.q('.camus-overlay form.camus-settings');
const rows = (ui) => ui.qa('.camus-ref strong', form(ui)).map((s) => ui.text(s));
const apply = (ui) => ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
const toasts = (ui) => ui.qa('.camus-toast').map((x) => ui.text(x));
// the dialog that chooses a page, and the page with this address in it, found with the search: the blog has more pages
// than the list shows at once
async function pickPage(ui, url) {
  const picker = await ui.waitFor(
    () => ui.qa('.camus-overlay .camus-dialog').find((d) => ui.q('.camus-pagelist', d)),
    'the page picker',
  );
  ui.set(ui.q('input[type=search]', picker), url);
  const item = () => ui.qa('.camus-pageitem', picker).find((b) => ui.text(ui.q('small', b)) === url);
  ui.click(await ui.waitFor(item, 'the page found'));
}
async function draftOf(server, file) {
  const res = await server.api('GET', '/models/sites/blog/' + file + '?draft=1');
  assert.equal(res.json.draft, true, 'there is a draft');
  return res.json.yaml;
}

const THREE =
  'type: article\ntitle: Drei\nfields:\n  related: [ref:/posts/hello-camus, ref:/about, ref:/posts/themes-without-fear]   # drei\n  body: Text   # bleibt\n';
const DREI = 'sites/blog/posts/drei.yaml';

test('Every card of the related pages gets the toolbar of an element; a card does not lead away', async (t) => {
  const { ui } = await editPage(t, '/posts/drei', { [DREI]: THREE });
  await decorated(ui);
  assert.equal(list(ui).dataset.camusKind, 'references');
  assert.equal(ui.qa('[data-camus-item]', list(ui)).length, 3);
  assert.deepEqual(
    ui.qa('.camus-eltools', list(ui)).map((bar) => bar.getAttribute('aria-label')),
    ['Hello Camus', 'About this journal', 'Themes without fear'],
    'each named by the title of its page',
  );
  assert.deepEqual(
    ui.qa('[data-act]', ui.q('.camus-eltools', item(ui, 1))).map((b) => [b.dataset.act, b.getAttribute('aria-label')]),
    [
      ['drag', '„About this journal“ verschieben (Pfeiltasten)'],
      ['earlier', '„About this journal“ weiter nach vorn'],
      ['later', '„About this journal“ weiter nach hinten'],
      ['remove', '„About this journal“ entfernen'],
    ],
  );
  assert.equal(tool(ui, 0, 'earlier').disabled, true, 'the first cannot go earlier');
  assert.equal(tool(ui, 2, 'later').disabled, true, 'the last cannot go later');
  assert.deepEqual(
    ui.qa('.camus-refadd button', list(ui)).map((b) => ui.text(b)),
    ['Seite hinzufügen', 'Liste bearbeiten'],
    'only pages: no file to add',
  );
  const click = new ui.window.MouseEvent('click', { bubbles: true, cancelable: true });
  ui.q('a', item(ui, 0)).dispatchEvent(click);
  assert.ok(click.defaultPrevented, 'a card does not lead away while editing');
  assert.equal(ui.state.navigations.length, 0);
});

test('Earlier, later, take out: each goes into the draft at once, only the lines of the list change', async (t) => {
  const { server, ui } = await editPage(t, '/posts/drei', { [DREI]: THREE });
  await decorated(ui);
  ui.click(tool(ui, 0, 'later'));
  await reloaded(ui);
  assert.equal(
    await draftOf(server, 'posts/drei.yaml'),
    THREE.replace(
      '  related: [ref:/posts/hello-camus, ref:/about, ref:/posts/themes-without-fear]   # drei\n',
      '  related:\n    - ref:/about\n    - ref:/posts/hello-camus\n    - ref:/posts/themes-without-fear\n',
    ),
    'the comment of the body stays',
  );
  assert.equal(server.read(DREI), THREE, 'the page itself waits for "Save"');
});

test('Taking out the last page leaves the field out', async (t) => {
  const one = 'type: article\ntitle: Eins\nfields:\n  body: Text\n  related: [ref:/about]\n';
  const { server, ui } = await editPage(t, '/posts/eins', { 'sites/blog/posts/eins.yaml': one });
  await decorated(ui);
  ui.click(tool(ui, 0, 'remove'));
  await reloaded(ui);
  assert.equal(await draftOf(server, 'posts/eins.yaml'), 'type: article\ntitle: Eins\nfields:\n  body: Text\n');
});

test('Adding a page at the end, also to an empty list', async (t) => {
  const page = 'type: article\ntitle: Leer\nfields:\n  body: Text   # bleibt\n';
  const { server, ui } = await editPage(t, '/posts/leer', { 'sites/blog/posts/leer.yaml': page });
  await decorated(ui);
  assert.equal(ui.qa('[data-camus-item]', list(ui)).length, 0);
  assert.match(ui.text(ui.q('.camus-refadd', list(ui))), /^Weiterlesen/, 'an empty list says what it is');
  ui.click(adder(ui, 'add-page'));
  await pickPage(ui, '/posts/hello-camus');
  await reloaded(ui);
  assert.equal(
    await draftOf(server, 'posts/leer.yaml'),
    page + '  related:\n    - ref:/posts/hello-camus\n',
    'added below the other fields',
  );
});

test('A page that is in the list already is not added again', async (t) => {
  const { ui } = await editPage(t, '/posts/drei', { [DREI]: THREE });
  await decorated(ui);
  ui.click(adder(ui, 'add-page'));
  await pickPage(ui, '/about');
  await ui.waitFor(() => toasts(ui).some((x) => /„About this journal“ steht schon in der Liste/.test(x)), 'refused');
  await ui.settle();
  assert.equal(ui.state.navigations.length, 0, 'nothing was sent');
});

test('A related page that is not there: its place says so, and it can be taken out', async (t) => {
  const gone = 'type: article\ntitle: Weg\nfields:\n  related: [ref:/posts/gibt-es-nicht, ref:/about]\n';
  const { server, ui } = await editPage(t, '/posts/weg', { 'sites/blog/posts/weg.yaml': gone });
  await decorated(ui);
  const missing = ui.q('.camus-refmissing', item(ui, 0));
  assert.ok(missing, 'the place of the missing page');
  assert.match(ui.text(missing), /\/posts\/gibt-es-nicht.*Unter dieser Adresse gibt es keine Seite/);
  assert.equal(ui.q('.camus-refmissing', item(ui, 1)), null, 'a card that is there shows itself');
  ui.click(tool(ui, 0, 'remove'));
  await reloaded(ui);
  assert.match(await draftOf(server, 'posts/weg.yaml'), /related:\n {4}- ref:\/about\n/);
});

test('A related page in a part of the site hidden from the user: its place says so, without its title', async (t) => {
  const page = 'type: article\ntitle: Related\nfields:\n  related: [ref:/posts/secret/a, ref:/about]\n';
  const { ui } = await editPage(
    t,
    '/posts/related',
    {
      'sites/blog/posts/related.yaml': page,
      'sites/blog/posts/secret/a.yaml': 'type: article\ntitle: Salaries\n',
      'site-store/blog.yaml':
        'hosts: [blog.localtest.me, 127.0.0.1]\nlanguages: [en, de]\n' +
        'parts:\n  /posts/secret: {editors: {users: [berta]}, hidden: true}\n',
    },
    { roles: ['editor'] },
  );
  await decorated(ui);
  const unseen = await ui.waitFor(() => ui.q('.camus-refunseen', item(ui, 0)), 'the place of the hidden page');
  assert.match(ui.text(unseen), /Eine Seite, die du nicht siehst/);
  assert.doesNotMatch(ui.text(ui.window.document.body), /Salaries/);
  assert.equal(ui.q('.camus-refmissing', item(ui, 1)), null, 'a card that is there shows itself');
});

test('No more pages than the field allows: the end of the list says so', async (t) => {
  const posts = ['a', 'b', 'c', 'd', 'e'].map((x) => 'ref:/posts/' + x);
  const page = 'type: article\ntitle: Viele\nfields:\n  related: [' + [...posts, 'ref:/about'].join(', ') + ']\n';
  const { ui } = await editPage(t, '/posts/viele', { 'sites/blog/posts/viele.yaml': page });
  await decorated(ui);
  const add = adder(ui, 'add-page');
  assert.equal(add.disabled, true, 'six is as many as Aurora allows');
  assert.equal(add.getAttribute('title'), 'Mehr sind nicht vorgesehen (6).');
});

// The layout of the cards for dragging: three side by side (jsdom has no layout).
function layOut(ui) {
  const boxes = {
    [LIST]: [0, 400, 0, 1200],
    [LIST + '.0']: [100, 400, 0, 380],
    [LIST + '.1']: [100, 400, 410, 790],
    [LIST + '.2']: [100, 400, 820, 1200],
  };
  for (const [p, [top, bottom, left, right]] of Object.entries(boxes)) {
    const el = p === LIST ? list(ui) : ui.q('[data-camus-item="' + p + '"]');
    el.getBoundingClientRect = () => ({ top, bottom, left, right, height: bottom - top, width: right - left });
  }
}
// Drags the card at index by its handle to the point over target and lets go there (drop), or puts it back with Escape:
// where the line shows that it lands ("fields.related @gap", null for nowhere), and whether it stands upright.
function dragOver(ui, index, target, { clientX, clientY, drop = false }) {
  const win = ui.window;
  const handle = tool(ui, index, 'drag');
  // jsdom knows neither PointerEvent nor elementFromPoint: mouse events of the pointer types, and the element under the
  // point is the target
  const pointer = (type, el, x, y) =>
    el.dispatchEvent(new win.MouseEvent(type, { bubbles: true, cancelable: true, button: 0, clientX: x, clientY: y }));
  ui.doc.elementFromPoint = () => target;
  pointer('pointerdown', handle, clientX - 20, clientY - 20);
  pointer('pointermove', target, clientX, clientY);
  const line = ui.q('.camus-dropline');
  const result = {
    shown: line && !line.hidden ? line.dataset.spot : null,
    upright: !!line && line.classList.contains('upright'),
  };
  if (drop) pointer('pointerup', target, clientX, clientY);
  else ui.key(handle, 'Escape');
  return result;
}

test('Dragging a card: before or after another by its halves, never where it is', async (t) => {
  const { server, ui } = await editPage(t, '/posts/drei', { [DREI]: THREE });
  await decorated(ui);
  layOut(ui);
  const card = (i) => ui.q('a', item(ui, i)) || item(ui, i);
  for (const [index, target, across, want] of [
    [0, card(1), 500, null], // the left half of the next one: where it is
    [0, card(1), 700, LIST + ' @2'], // its right half: behind it
    [2, card(0), 100, LIST + ' @0'], // the last before the first
    [0, card(0), 300, null], // onto itself
  ]) {
    const { shown, upright } = dragOver(ui, index, target, { clientX: across, clientY: 250 });
    assert.equal(shown, want, 'card ' + index + ' at x ' + across);
    if (want) assert.ok(upright, 'between cards side by side the line stands upright');
  }
  assert.equal(ui.state.navigations.length, 0, 'Escape puts it back');
  dragOver(ui, 2, card(0), { clientX: 100, clientY: 250, drop: true });
  await reloaded(ui);
  assert.match(
    await draftOf(server, 'posts/drei.yaml'),
    /related:\n {4}- ref:\/posts\/themes-without-fear\n {4}- ref:\/posts\/hello-camus\n {4}- ref:\/about\n/,
  );
});

test('The arrow keys on the handle move the card, whose handle has the focus again after the reload', async (t) => {
  const { server, ui } = await editPage(t, '/posts/drei', { [DREI]: THREE });
  await decorated(ui);
  // the toolbar of a card shows while the pointer is over it (inline.css), which jsdom has no pointer for: shown, as
  // under the pointer, its handle can take the focus
  ui.style('.camus-el > .camus-eltools { display: flex; }');
  const handle = tool(ui, 1, 'drag');
  handle.focus();
  assert.ok(item(ui, 1).classList.contains('camus-current'), 'the card belongs to the keys');
  ui.key(handle, 'ArrowLeft');
  await reloaded(ui);
  assert.match(
    await draftOf(server, 'posts/drei.yaml'),
    /related:\n {4}- ref:\/about\n {4}- ref:\/posts\/hello-camus\n {4}- ref:\/posts\/themes-without-fear\n/,
  );
  assert.equal(ui.window.sessionStorage.getItem('camus-focus-item'), LIST + '.0');
});

test('“Edit the list” opens the whole list in a small form: move, take out, add, apply at once', async (t) => {
  const file = 'sites/blog/posts/hello-camus.yaml';
  const { server, ui } = await editPage(t, '/posts/hello-camus');
  const before = server.read(file);
  await decorated(ui);
  ui.click(adder(ui, 'edit-list'));
  await ui.waitFor(() => form(ui) && rows(ui)[0] === 'Releases like in Git', 'the form with the titles of the pages');
  assert.deepEqual(rows(ui), ['Releases like in Git', 'Themes without fear']);
  assert.match(ui.text(form(ui)), /Andere Seiten der Site, als Karten unter dem Artikel gezeigt/, 'the help of Aurora');
  assert.match(ui.text(form(ui)), /Bis zu 6\./);
  ui.click(ui.q('[aria-label="„Releases like in Git“ nach unten"]', form(ui)));
  ui.click(ui.q('[aria-label="„Themes without fear“ entfernen"]', form(ui)));
  ui.click(ui.q('[data-act=add-page]', form(ui)));
  await pickPage(ui, '/about');
  await ui.waitFor(() => rows(ui).length === 2, 'the page added');
  assert.deepEqual(rows(ui), ['Releases like in Git', 'About this journal']);
  apply(ui);
  await reloaded(ui);
  assert.equal(
    await draftOf(server, 'posts/hello-camus.yaml'),
    before.replace(
      '  related:\n    - ref:/posts/releases-like-in-git\n    - ref:/posts/themes-without-fear\n',
      '  related:\n    - ref:/posts/releases-like-in-git\n    - ref:/about\n',
    ),
    'only the lines of the list',
  );
});

test('Cancelling the form changes nothing', async (t) => {
  const { ui } = await editPage(t, '/posts/hello-camus');
  await decorated(ui);
  ui.click(adder(ui, 'edit-list'));
  await ui.waitFor(() => form(ui), 'the form');
  ui.click(ui.q('[data-act=remove]', form(ui)));
  ui.key(form(ui), 'Escape');
  assert.equal(form(ui), null);
  await ui.settle();
  assert.equal(ui.state.navigations.length, 0, 'nothing was sent');
});

// An extension of its own: a type "mappe" whose list takes pages and files alike, shown as a plain list.
const MAPPE = {
  '../extensions/mappe/extension.yaml':
    'title: Mappe\nversion: 1.0.0\ndescription: Eine Mappe aus Seiten und Dateien.\n',
  '../extensions/mappe/types.yaml':
    'types:\n  mappe:\n    title: Mappe\n    fields:\n      - {name: items, label: Inhalt, type: references, max: 3}\n',
  '../extensions/mappe/templates/mappe.full.gohtml':
    '<h1{{.Env.Field "title" "text"}}>{{.Model.Title}}</h1>\n' +
    '{{with .Model.Fields.items}}<ul{{$.Env.Field "fields.items" "references"}}>' +
    '{{range $i, $ref := .}}<li{{$.Env.ListItem "fields.items" $i}}>{{$ref}}</li>{{end}}</ul>' +
    '{{else}}{{with .Env.Field "fields.items" "references"}}<ul{{.}}></ul>{{end}}{{end}}\n',
  'sites/blog/mappe.yaml': 'type: mappe\ntitle: Mappe\nfields:\n  items: [ref:/about]\n',
};

test('A list of pages and files from an extension: a file of the library is added with the media picker', async (t) => {
  const site = stagedFile('content/sites/blog/_site.yaml');
  const { server, ui } = await editPage(t, '/mappe', {
    ...MAPPE,
    'sites/blog/_site.yaml': site.replace('  theme: aurora\n', '  theme: aurora\n  extensions: [aurora, mappe]\n'),
  });
  await decorated(ui, 'fields.items');
  assert.deepEqual(
    ui.qa('.camus-refadd button', list(ui, 'fields.items')).map((b) => ui.text(b)),
    ['Seite hinzufügen', 'Datei hinzufügen', 'Liste bearbeiten'],
    'a page or a file',
  );
  ui.click(adder(ui, 'add-file', 'fields.items'));
  const picker = await ui.waitFor(
    () => ui.qa('.camus-overlay .camus-dialog').find((d) => /Datei wählen/.test(ui.text(d))),
    'the picker of every file',
  );
  ui.click(ui.q('[data-source=library]', picker));
  ui.click(ui.qa('.camus-pick', picker).find((b) => /camus-zeichen\.svg/.test(ui.text(b))));
  await reloaded(ui);
  assert.match(
    await draftOf(server, 'mappe.yaml'),
    /items:\n {4}- ref:\/about\n {4}- lib:\/media\/camus-zeichen\.svg\n/,
  );
});
