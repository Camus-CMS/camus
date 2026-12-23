'use strict';
// Choosing a file: the picker of the form and that of the page show the files as a list or by folder (a tree of the
// folders beside the files of the one chosen), in the order a person expects ("Bild 2" before "Bild 10"). The choice of
// the view and of the folder stays in the browser. A list shows at most 200 entries and says how many there are.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, sleep } = require('./harness');

const SVG = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"/>';
// a folder with a few files whose names sort in a way of their own, and one with a subfolder
const FILES = {
  'sites/blog/media/team/Bild 10.svg': SVG,
  'sites/blog/media/team/bild 2.svg': SVG,
  'sites/blog/media/team/Äpfel.svg': SVG,
  'sites/blog/media/team/anna.svg': SVG,
  'sites/blog/media/team/vorstand/ben.svg': SVG,
};

async function open(t, hash, files, opts) {
  const server = await startServer({ files });
  t.after(() => server.stop());
  const ui = await openUI(server, hash, opts);
  ui.closeAfter(t);
  return { server, ui };
}
// the picker of the cover image in the form
async function openPicker(ui) {
  await ui.waitFor(() => ui.q('[data-field=image] button'), 'the form');
  ui.click(ui.q('[data-field=image] button'));
  return ui.waitFor(() => ui.q('.dialog .picker-list'), 'the picker');
}
const names = (ui) => ui.qa('.dialog .picker-item strong').map((s) => ui.text(s));
const tree = (ui) =>
  ui.qa('.dialog .picker-folder').map((b) => b.dataset.folder + ' ' + ui.text(b.querySelector('small')));
const current = (ui) => ui.q('.dialog .picker-folder[aria-current=true]');
const more = (ui) => {
  const el = ui.q('.dialog .picker-more');
  return el && !el.hidden ? ui.text(el) : '';
};
const typeSearch = async (ui, text) => {
  ui.set(ui.q('.dialog input[type=search]'), text);
  await ui.waitFor(() => true, 'typed');
  await new Promise((resolve) => setTimeout(resolve, 150)); // the search waits until the typing pauses
};

test('The form: files by folder, in the order a person expects, and the choice stays in the browser', async (t) => {
  const { ui } = await open(t, '#/edit/sites/blog/posts/hello-camus.yaml', FILES);
  await openPicker(ui);
  const team = ['anna.svg', 'Äpfel.svg', 'bild 2.svg', 'Bild 10.svg'];
  const all = names(ui);
  assert.deepEqual(
    all.filter((n) => [...team, 'ben.svg'].includes(n)),
    ['ben.svg', ...team],
    'as a list: a folder before the files beside it, then by name ("2" before "10", "Ä" with the "A")',
  );
  assert.equal(ui.q('.dialog .picker-tree').hidden, true, 'the list by default');

  ui.click(ui.q('.dialog [data-view=folders]'));
  assert.equal(ui.window.localStorage.getItem('camus.pickerView'), '"folders"');
  assert.deepEqual(
    tree(ui),
    ['/ ' + all.length, '/media ' + all.length, '/media/team 5'],
    'at first the way to the chosen folder and what lies directly in it',
  );
  assert.equal(current(ui).dataset.folder, '/media', 'the first folder that holds files');
  const twisty = (path) => ui.q('.dialog .picker-twisty[data-toggle="' + path + '"]');
  assert.equal(twisty('/media').getAttribute('aria-expanded'), 'true');
  assert.equal(twisty('/media/team').getAttribute('aria-expanded'), 'false');
  ui.click(twisty('/media/team'));
  assert.ok(tree(ui).includes('/media/team/vorstand 1'), 'the arrow opens it');
  assert.equal(current(ui).dataset.folder, '/media', 'without choosing it');
  ui.click(twisty('/media/team'));
  assert.ok(!tree(ui).includes('/media/team/vorstand 1'), 'and closes it');
  ui.click(ui.q('.dialog .picker-folder[data-folder="/media/team"]'));
  assert.deepEqual(names(ui), team, 'only the files of the folder');
  assert.ok(tree(ui).includes('/media/team/vorstand 1'), 'a folder that is chosen opens');
  ui.click(ui.q('.dialog .picker-folder[data-folder="/media/team"]'));
  assert.ok(!tree(ui).includes('/media/team/vorstand 1'), 'chosen once more, it closes');
  ui.click(twisty('/media/team'));
  assert.equal(ui.text(ui.q('.dialog .picker-crumbs')), 'blog / media / team');
  ui.click(ui.q('.dialog .picker-crumbs button[data-folder="/media"]'));
  assert.equal(current(ui).dataset.folder, '/media', 'the way back up');
  ui.click(ui.q('.dialog .picker-folder[data-folder="/media/team/vorstand"]'));
  assert.deepEqual(names(ui), ['ben.svg']);

  // the search finds files in every folder
  await typeSearch(ui, 'bild');
  assert.deepEqual(names(ui), ['bild 2.svg', 'Bild 10.svg']);
  assert.equal(ui.text(ui.q('.dialog .picker-crumbs')), 'Gefunden in allen Ordnern');
  assert.equal(current(ui), null, 'no folder while searching');
  ui.click(ui.qa('.dialog .picker-item').find((b) => /Bild 10/.test(ui.text(b))));
  await ui.waitFor(() => !ui.q('.dialog'), 'chosen');
  assert.equal(ui.q('[data-field=image] input').value, 'ref:/media/team/Bild 10.svg');

  // opened again: by folder, at the folder chosen last
  await openPicker(ui);
  assert.equal(ui.q('.dialog [data-view=folders]').getAttribute('aria-pressed'), 'true');
  assert.equal(current(ui).dataset.folder, '/media/team/vorstand');
});

test('The form: the folders of the library, its files as lib:/…', async (t) => {
  const { ui } = await open(t, '#/edit/sites/blog/posts/hello-camus.yaml', {});
  await openPicker(ui);
  ui.click(ui.q('.dialog [data-view=folders]'));
  ui.click(ui.q('.dialog [data-source=library]'));
  await ui.waitFor(() => current(ui) && /Bibliothek/.test(ui.text(ui.q('.dialog .picker-tree'))), 'the library');
  assert.equal(ui.text(ui.q('.dialog .picker-folder[data-folder="/"] span')), 'Bibliothek', 'the root is named');
  ui.click(ui.qa('.dialog .picker-item').find((b) => /camus-zeichen\.svg/.test(ui.text(b))));
  await ui.waitFor(() => !ui.q('.dialog'), 'chosen');
  assert.equal(ui.q('[data-field=image] input').value, 'lib:/media/camus-zeichen.svg');
});

test('The form: a long list says how many there are, and a folder or the search narrows it down', async (t) => {
  const many = {};
  for (let i = 1; i <= 230; i++) many['sites/blog/media/archiv/bild-' + i + '.svg'] = SVG;
  const { ui } = await open(t, '#/edit/sites/blog/posts/hello-camus.yaml', many);
  await openPicker(ui);
  const total = ui.qa('.dialog .picker-item').length;
  assert.equal(total, 200, 'at most 200 at once');
  // the 230 and the files the blog has itself
  assert.match(more(ui), /^200 von \d{3} werden angezeigt: Die Suche oder ein Ordner grenzt sie ein\.$/);
  assert.equal(names(ui)[1], 'bild-2.svg', 'in the order a person expects');
  await typeSearch(ui, 'bild-1');
  assert.equal(more(ui), '', 'the search found fewer');
  ui.click(ui.q('.dialog [data-view=folders]'));
  ui.click(ui.q('.dialog .picker-folder[data-folder="/media/archiv"]'));
  assert.match(more(ui), /^200 von 230 werden angezeigt: Die Suche grenzt sie ein\.$/, 'a folder of 230');
});

test('The form: a long list of pages says how many there are, also by folder', async (t) => {
  const pages = {};
  for (let i = 1; i <= 205; i++)
    pages['sites/blog/viele/seite-' + i + '.yaml'] = 'type: page\ntitle: Seite ' + i + '\n';
  const { ui } = await open(t, '#/edit/sites/blog/posts/hello-camus.yaml', pages);
  await ui.waitFor(() => ui.q('[data-field=image] button'), 'the form');
  const { pickers } = ui.window.Camus;
  const chosen = pickers.pick('blog', { only: 'page' });
  await ui.waitFor(() => ui.q('.dialog .picker-list'), 'the page picker');
  assert.equal(ui.qa('.dialog .picker-item').length, 200);
  assert.match(more(ui), /^200 von \d{3} werden angezeigt: Die Suche oder ein Ordner grenzt sie ein\.$/);
  ui.click(ui.q('.dialog [data-view=folders]'));
  ui.click(ui.q('.dialog .picker-folder[data-folder="/viele"]'));
  assert.match(more(ui), /^200 von 205 werden angezeigt: Die Suche grenzt sie ein\.$/, 'a folder of 205');
  ui.click(ui.byText('.dialog button', 'Abbrechen'));
  assert.equal(await chosen, null);
});

// A title is a name: the slash in "Before/after" makes no folder of it, which would come before the pages beside it.
test('The form: a title with a slash is sorted by its whole name', async (t) => {
  const titled = {
    'sites/blog/notes/zebra.yaml': 'type: page\ntitle: Zebra\n',
    'sites/blog/notes/before-after.yaml': 'type: page\ntitle: Before/after\n',
    'sites/blog/notes/apple.yaml': 'type: page\ntitle: Apple\n',
  };
  const { ui } = await open(t, '#/edit/sites/blog/posts/hello-camus.yaml', titled);
  await ui.waitFor(() => ui.q('[data-field=image] button'), 'the form');
  const chosen = ui.window.Camus.pickers.pick('blog', { only: 'page' });
  await ui.waitFor(() => ui.q('.dialog .picker-list'), 'the page picker');
  ui.click(ui.q('.dialog [data-view=folders]'));
  ui.click(ui.q('.dialog .picker-folder[data-folder="/notes"]'));
  assert.deepEqual(names(ui), ['Apple', 'Before/after', 'Zebra']);
  ui.click(ui.byText('.dialog button', 'Abbrechen'));
  assert.equal(await chosen, null);
});

// The pages by folder: where they lie in the site, the page of a folder first in it, the others by title.
test('The form: pages by folder, the page of a folder first', async (t) => {
  const { ui } = await open(t, '#/edit/sites/blog/posts/hello-camus.yaml', {});
  await ui.waitFor(() => ui.q('[data-field=related] [data-act=add-ref]'), 'the related pages');
  ui.click(ui.q('[data-field=related] [data-act=add-ref]'));
  await ui.waitFor(() => ui.q('.dialog .picker-list'), 'the page picker');
  ui.click(ui.q('.dialog [data-view=folders]'));
  assert.deepEqual(
    ui.qa('.dialog .picker-folder').map((b) => b.dataset.folder),
    ['/', '/de', '/events', '/posts'],
    'the folders of the root; those of /de once it is open',
  );
  assert.deepEqual(
    names(ui),
    ['Camus Journal', 'About this journal', 'Building blocks', 'Search'],
    'the home page first',
  );
  ui.click(ui.q('.dialog .picker-folder[data-folder="/posts"]'));
  const posts = names(ui);
  assert.equal(posts[0], 'Posts', 'the page of the folder first');
  assert.deepEqual(
    posts.slice(1),
    [...posts.slice(1)].sort((a, b) => a.localeCompare(b, 'de')),
    'then by title',
  );
  assert.equal(ui.text(ui.q('.dialog .picker-crumbs')), 'blog / posts');
  ui.click(ui.qa('.dialog .picker-item').find((b) => /Themes without fear/.test(ui.text(b))));
  await ui.waitFor(() => !ui.q('.dialog'), 'chosen');
  assert.equal(ui.window.localStorage.getItem('camus.pickerFolder'), '{"pages:blog":"/posts"}');
});

test('The page: the related pages are chosen by folder as well', async (t) => {
  const { ui } = await open(t, '', {}, { url: '/posts/hello-camus', ready: '.camus-bar' });
  await ui.waitFor(() => ui.q('.camus-refadd [data-act=add-page]'), 'the related pages');
  ui.click(ui.q('.camus-refadd [data-act=add-page]'));
  const dialog = () => ui.qa('.camus-overlay .camus-dialog').find((d) => ui.q('.camus-pagelist', d));
  await ui.waitFor(() => dialog() && ui.q('.camus-pageitem', dialog()), 'the page picker');
  ui.click(ui.q('[data-view=folders]', dialog()));
  const folders = () => ui.qa('.camus-folder', dialog()).map((b) => b.dataset.folder);
  assert.deepEqual(folders(), ['/', '/de', '/events', '/posts'], 'the folders of the root');
  ui.click(ui.q('.camus-folder[data-folder="/de"]', dialog()));
  assert.deepEqual(folders(), ['/', '/de', '/de/events', '/de/posts', '/events', '/posts'], 'a click opens /de');
  ui.click(ui.q('.camus-twisty[data-toggle="/de"]', dialog()));
  assert.deepEqual(folders(), ['/', '/de', '/events', '/posts'], 'the arrow closes it');
  ui.click(ui.q('.camus-twisty[data-toggle="/de"]', dialog()));
  ui.click(ui.q('.camus-folder[data-folder="/de/posts"]', dialog()));
  const pages = ui.qa('.camus-pageitem strong', dialog()).map((s) => ui.text(s));
  assert.equal(pages[0], 'Beiträge', 'the index page first');
  assert.equal(pages.length, 138, 'and the German posts');
  assert.ok(pages.includes('Hallo Camus') && pages.includes('Workspaces: ein eigener Stand für jedes Vorhaben'));
  assert.equal(ui.text(ui.q('.camus-crumbs', dialog())), 'blog / de / posts');
  ui.key(dialog(), 'Escape');
});

test('The page: the image picker shows the files by folder as well', async (t) => {
  const { ui } = await open(t, '', FILES, { url: '/posts/hello-camus', ready: '.camus-bar' });
  await ui.waitFor(() => ui.q('.camus-image'), 'the cover image can be changed');
  ui.click(ui.q('.camus-image'));
  ui.click(await ui.waitFor(() => ui.q('[data-act=pick-image]'), 'the form of the image'));
  const dialog = () => ui.q('.camus-overlay .camus-dialog.wide');
  await ui.waitFor(() => dialog() && ui.q('.camus-pick', dialog()), 'the picker');
  const tiles = () => ui.qa('.camus-pick span', dialog()).map((s) => ui.text(s));
  assert.deepEqual(
    tiles().filter((n) => ['anna.svg', 'Äpfel.svg', 'bild 2.svg', 'Bild 10.svg'].includes(n)),
    ['anna.svg', 'Äpfel.svg', 'bild 2.svg', 'Bild 10.svg'],
  );
  ui.click(ui.q('[data-view=folders]', dialog()));
  assert.equal(ui.q('[data-view=folders]', dialog()).getAttribute('aria-pressed'), 'true');
  assert.equal(ui.q('.camus-tree', dialog()).hidden, false);
  assert.equal(ui.q('.camus-folder[data-folder="/media/team/vorstand"]', dialog()), null, 'closed at first');
  ui.click(ui.q('.camus-folder[data-folder="/media/team"]', dialog()));
  ui.click(ui.q('.camus-folder[data-folder="/media/team/vorstand"]', dialog()));
  assert.deepEqual(tiles(), ['ben.svg']);
  assert.equal(ui.text(ui.q('.camus-crumbs', dialog())), 'blog / media / team / vorstand');
  ui.click(ui.q('.camus-crumbs button[data-folder="/media/team"]', dialog()));
  assert.deepEqual(tiles(), ['anna.svg', 'Äpfel.svg', 'bild 2.svg', 'Bild 10.svg']);
  assert.equal(ui.window.localStorage.getItem('camus.pickerFolder'), '{"blog":"/media/team"}');
  ui.key(dialog(), 'Escape');
});

// Uploading where a file is chosen: the picker of the form and that of the page take files with a button or dropped on
// them, into the folder they show (else where the media view uploads); one file is chosen at once. A file dropped on
// the image field of the form, or on an image of the page, is uploaded and takes its place.
const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==',
  'base64',
);
// a picture with something of its own behind its end, so that it is no twin of another (unless the same is given)
const picture = (ui, name, own = name) => new ui.window.File([PNG, own], name, { type: 'image/png' });
const dropOf = (ui, files) => {
  const e = new ui.window.Event('drop', { bubbles: true, cancelable: true });
  e.dataTransfer = { types: ['Files'], files };
  return e;
};
const chooseFiles = (ui, input, files) => {
  Object.defineProperty(input, 'files', { value: files, configurable: true });
  input.dispatchEvent(new ui.window.Event('change', { bubbles: true }));
};

test('The form: the picker uploads into the folder it shows and chooses the file; a file dropped on the field too', async (t) => {
  const { server, ui } = await open(t, '#/edit/sites/blog/posts/hello-camus.yaml', FILES);
  await openPicker(ui);
  const note = () => ui.text(ui.q('.dialog [data-info=upload-folder]'));
  assert.equal(ui.text(ui.q('.dialog [data-act=picker-upload]')), 'Hochladen');
  assert.equal(note(), 'nach /media', 'as a list: where the media view uploads');
  ui.click(ui.q('.dialog [data-view=folders]'));
  ui.click(ui.q('.dialog .picker-folder[data-folder="/media/team"]'));
  assert.equal(note(), 'nach /media/team', 'by folder: the folder shown');
  chooseFiles(ui, ui.q('.dialog input[type=file]'), [picture(ui, 'Group Photo.png')]);
  await ui.waitFor(() => !ui.q('.dialog'), 'chosen at once');
  assert.equal(ui.q('[data-field=image] input').value, 'ref:/media/team/group-photo.png');
  assert.ok(server.exists('sites/blog/media/team/group-photo.png'));

  // several dropped on the picker: it shows them, to choose one
  await openPicker(ui);
  ui.q('.dialog .picker-browse').dispatchEvent(dropOf(ui, [picture(ui, 'one.png'), picture(ui, 'two.png')]));
  await ui.waitFor(() => names(ui).includes('one.png') && names(ui).includes('two.png'), 'both shown');
  assert.ok(server.exists('sites/blog/media/team/one.png') && server.exists('sites/blog/media/team/two.png'));
  ui.click(ui.qa('.dialog .picker-item').find((b) => /two\.png/.test(ui.text(b))));
  await ui.waitFor(() => !ui.q('.dialog'), 'chosen');
  assert.equal(ui.q('[data-field=image] input').value, 'ref:/media/team/two.png');

  // a file dropped on the field goes where the media view uploads
  ui.q('[data-field=image] .file-drop').dispatchEvent(dropOf(ui, [picture(ui, 'Cover.png')]));
  await ui.waitFor(() => ui.q('[data-field=image] input').value === 'ref:/media/cover.png', 'uploaded and chosen');
  assert.ok(server.exists('sites/blog/media/cover.png'));
});

test('The page: the image picker uploads and chooses the file; so does an image dropped on the page', async (t) => {
  const { server, ui } = await open(t, '', FILES, { url: '/posts/hello-camus', ready: '.camus-bar' });
  const image = await ui.waitFor(() => ui.q('.camus-image'), 'the cover image can be changed');
  // the form of the image shows the one chosen, beside its description
  const shown = () => ui.text(ui.q('.camus-imagefield small'));
  ui.click(image);
  ui.click(await ui.waitFor(() => ui.q('[data-act=pick-image]'), 'the form of the image'));
  const dialog = () => ui.q('.camus-overlay .camus-dialog.wide');
  await ui.waitFor(() => dialog() && ui.q('.camus-pick', dialog()), 'the picker');
  assert.equal(ui.text(ui.q('.camus-upload-note', dialog())), 'nach /media');
  chooseFiles(ui, ui.q('.camus-upload input[type=file]', dialog()), [picture(ui, 'Stage Photo.png', 'stage')]);
  await ui.waitFor(() => !dialog(), 'chosen at once');
  assert.ok(server.exists('sites/blog/media/stage-photo.png'));
  assert.equal(shown(), 'stage-photo.png');
  ui.click(ui.byText('.camus-overlay button', 'Abbrechen'));

  // dropped on the image of the page
  image.dispatchEvent(dropOf(ui, [picture(ui, 'Poster.png')]));
  await ui.waitFor(() => shown() === 'poster.png', 'the form with the dropped image');
  assert.ok(server.exists('sites/blog/media/poster.png'));
  ui.click(ui.byText('.camus-overlay button', 'Abbrechen'));
  // a file that is there already is not uploaded again: the one there is used
  image.dispatchEvent(dropOf(ui, [picture(ui, 'Stage copy.png', 'stage')]));
  await ui.waitFor(() => shown() === 'stage-photo.png', 'the one there');
  assert.equal(server.exists('sites/blog/media/stage-copy.png'), false);
  assert.match(ui.text(ui.q('.camus-toast')), /„Stage copy\.png“ gibt es schon als ref:\/media\/stage-photo\.png/);
  ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
  await ui.waitFor(() => ui.state.navigations.length > 0, 'the page reloads');
  const draft = await server.api('GET', '/models/sites/blog/posts/hello-camus.yaml?draft=1');
  assert.equal(draft.json.data.fields.image, 'ref:/media/stage-photo.png');
});

// A list of references that fills a field (fill, see schema.go): the venue page of an event puts the name of the venue
// into the venue of the event while that is empty, and leaves a venue already there alone.
test('The form: the venue page of an event fills in its venue while that is empty', async (t) => {
  const { ui } = await open(t, '#/edit/sites/demo/events/advent-market.yaml', {});
  const location = await ui.waitFor(() => ui.q('#sf-location'), 'the form');
  const pick = async () => {
    ui.click(ui.q('[data-field=venue] [data-act=add-ref]'));
    await ui.waitFor(() => ui.q('.dialog .picker-item'), 'the page picker');
    ui.click(ui.qa('.dialog .picker-item').find((b) => /Town hall/.test(ui.text(b))));
    await ui.waitFor(() => !ui.q('.dialog'), 'chosen');
  };
  await pick();
  assert.equal(location.value, 'Castle square', 'a venue already there stays');
  ui.click(ui.q('[data-field=venue] [data-act=remove]'));
  ui.set(location, '');
  await pick();
  assert.equal(location.value, 'Town hall', 'the name of the venue page');
  assert.match(ui.text(ui.q('[data-field=venue] .refs-list')), /Town hall/);
});

// A page in a folder whose name starts with "_" is data without a page of its own (a record): a reference field offers
// it, a link to a page does not, since it would lead nowhere on the live site.
test('The form: a venue in a folder starting with "_" is offered to the venue of an event, not to a link', async (t) => {
  const { ui } = await open(t, '#/edit/sites/demo/events/advent-market.yaml', {
    'sites/demo/_venues/old-barn.yaml': 'type: venue\ntitle: Old barn\nfields: {locality: Lindenhain}\n',
  });
  const location = await ui.waitFor(() => ui.q('#sf-location'), 'the form');
  const offered = () => ui.qa('.dialog .picker-item').map((b) => ui.text(b.querySelector('strong')));
  ui.click(ui.q('[data-field=venue] [data-act=add-ref]'));
  await ui.waitFor(() => offered().includes('Old barn'), 'the record among the venues');
  assert.ok(offered().includes('Town hall'), 'beside the venue pages');
  ui.set(location, '');
  ui.click(ui.qa('.dialog .picker-item').find((b) => /Old barn/.test(ui.text(b))));
  await ui.waitFor(() => !ui.q('.dialog'), 'chosen');
  await ui.waitFor(() => location.value === 'Old barn', 'it fills in the venue as a venue page does');
  assert.match(ui.text(ui.q('[data-field=venue] .refs-list')), /Old barn/);

  // a link in the text: the dialog of the link, "Seite wählen"
  const text = ui.q('#sf-body > [data-camus-block]');
  await ui.openTabOf(text);
  text.focus();
  ui.select(text, 0, 3);
  ui.click(ui.q('.camus-tools button[data-act=link]'));
  await ui.waitFor(() => ui.q('.camus-overlay button[data-act=choose-page]'), 'the dialog of the link');
  ui.click(ui.q('.camus-overlay button[data-act=choose-page]'));
  await ui.waitFor(() => offered().includes('Town hall'), 'the pages a link may point to');
  assert.ok(!offered().includes('Old barn'), 'not the record');
  ui.key(ui.q('.dialog'), 'Escape');
  await ui.waitFor(() => !ui.q('.dialog') && !ui.q('.camus-overlay').hidden, 'the picker closed, the link dialog back');
  ui.key(ui.q('.camus-overlay'), 'Escape');
});

// The list of references and the picker each load the pages of the site. Where the picker has them first, the page
// chosen still shows by its title and fills in the venue, without waiting for the pages of the list.
test('The form: a venue chosen before the list of references has the pages still fills in the venue', async (t) => {
  const { ui } = await open(t, '#/content', {
    'sites/demo/_venues/old-barn.yaml': 'type: venue\ntitle: Old barn\nfields: {locality: Lindenhain}\n',
  });
  // the pages asked for before the picker opens arrive late
  const fetch = ui.window.fetch;
  let slow = true;
  ui.window.fetch = async (url, init) => {
    if (slow && /\/sites\/demo\/pages$/.test(new URL(url, ui.window.location.href).pathname)) await sleep(1500);
    return fetch(url, init);
  };
  ui.window.location.hash = '#/edit/sites/demo/events/advent-market.yaml';
  const location = await ui.waitFor(() => ui.q('#sf-location'), 'the form');
  ui.set(location, '');
  slow = false;
  ui.click(ui.q('[data-field=venue] [data-act=add-ref]'));
  await ui.waitFor(() => ui.qa('.dialog .picker-item').find((b) => /Old barn/.test(ui.text(b))), 'the picker');
  ui.click(ui.qa('.dialog .picker-item').find((b) => /Old barn/.test(ui.text(b))));
  await ui.waitFor(() => location.value === 'Old barn', 'the venue filled in');
  assert.match(ui.text(ui.q('[data-field=venue] .refs-list')), /Old barn/);
});
