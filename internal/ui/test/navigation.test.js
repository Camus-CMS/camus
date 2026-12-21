'use strict';
// The navigation of a site (_navigation.yaml, type "navigation") in the form editor: one row per entry instead of
// nested groups, pages added by choosing them, entries moved with arrows, keys and dragging, hints for links that lead
// nowhere, and a file that holds exactly the menu shown.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const NAV = '/sites/blog/_navigation.yaml';

async function session(t, files) {
  const server = await startServer({ files });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/edit' + NAV, { ready: '.section' });
  ui.closeAfter(t, { junk: true });
  await ui.waitFor(() => ui.q('.nav-editor'), 'the menu editor');
  return { server, ui };
}

const entries = (ui) => ui.qa('.nav-item');
const outline = (ui) => entries(ui).map((li) => li.dataset.level + ':' + ui.q('.nav-label', li).value);
const entry = (ui, label) => entries(ui).find((li) => ui.q('.nav-label', li).value === label);
const control = (ui, label, act) => ui.q(':scope > .nav-row [data-act=' + act + ']', entry(ui, label));
const hint = (ui, label) => {
  const p = ui.q(':scope > .nav-hint', entry(ui, label));
  return p.hidden ? '' : ui.text(p);
};
const status = (ui) => ui.text(ui.q('.page-head .chip'));
const save = async (ui) => {
  await ui.waitFor(() => status(ui) === 'Entwurf, noch nicht gespeichert', 'something to save');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => status(ui) === 'Gespeichert', 'saved');
};
const savedItems = async (server) => (await server.api('GET', '/models' + NAV)).json.data.fields.items;
// Choose a page in the picker by its address (the small text of an item), found with the search: the blog has more
// pages than the list shows at once.
const pickPage = async (ui, url) => {
  await ui.waitFor(() => ui.dialog() && ui.q('.picker-item', ui.dialog()), 'the page picker');
  ui.set(ui.q('input[type=search]', ui.dialog()), url);
  const item = () => ui.qa('.picker-item', ui.dialog()).find((b) => ui.text(ui.q('small', b)) === url);
  ui.click(await ui.waitFor(item, 'the page found'));
  await ui.waitFor(() => !ui.dialog(), 'picker closed');
};

test('The navigation opens as a menu: a row per entry, the submenu indented, no type to choose and no date; the preview is the home page', async (t) => {
  const { server, ui } = await session(t);
  assert.deepEqual(outline(ui), ['1:Home', '1:Posts', '1:Events', '2:Archive', '1:Building blocks', '1:About']);
  assert.equal(ui.q('.nav-url', entry(ui, 'Archive')).value, 'ref:/events/archive');
  // the type is no choice among the page types of the theme, and the shared metadata (a date) is not offered
  assert.equal(ui.q('select[aria-label=Typ]'), null);
  assert.match(ui.text(ui.q('.type-fixed')), /^Navigation/);
  assert.equal(ui.q('[data-field=date]'), null);
  assert.ok(!ui.qa('.section > summary').some((s) => /Metadaten/.test(ui.text(s))));
  // nothing of the general editor: no field names, no kinds of entries
  assert.equal(ui.q('.nav-editor input.key'), null);
  assert.equal(ui.q('.nav-editor select'), null);
  // the navigation appears on every page: the preview shows the home page, with the user's drafts
  assert.equal(
    ui.q('iframe.preview-frame').getAttribute('src'),
    '/_camus/preview/blog/?camus-view=plain&camus-draft=on',
  );
  assert.match(ui.text(ui.q('.preview-bar')), /Startseite mit der gespeicherten Navigation/);
  // once the pages are known, a label that differs from the page's title names the page
  await ui.waitFor(() => hint(ui, 'Home'), 'the hints');
  assert.equal(hint(ui, 'Home'), 'Seite: Camus Journal');
  assert.equal(hint(ui, 'Posts'), '');
  // the arrows that make no sense where an entry is are off
  assert.equal(control(ui, 'Home', 'up').disabled, true);
  assert.equal(control(ui, 'Home', 'indent').disabled, true, 'the first entry has nothing above it');
  assert.equal(control(ui, 'Home', 'outdent').disabled, true);
  assert.equal(control(ui, 'Archive', 'outdent').disabled, false);
  assert.equal(control(ui, 'Archive', 'indent').disabled, true, 'no deeper than one submenu');
  assert.equal(control(ui, 'Building blocks', 'indent').disabled, false);
  assert.equal(control(ui, 'Events', 'indent').disabled, true, 'an entry with a submenu cannot go into another one');
  // a change goes into the draft, not into the file, and the preview shows the home page with it
  ui.set(ui.q('.nav-label', entry(ui, 'About')), 'About us');
  await ui.waitFor(
    () => /Startseite mit deinem Entwurf der Navigation/.test(ui.text(ui.q('.preview-bar'))),
    'the note above the preview',
  );
  await ui.waitFor(() => {
    const f = ui.q('iframe.preview-frame:not(.loading)');
    return f && f.contentDocument && /About us/.test(f.contentDocument.body.textContent);
  }, 'the preview with the draft');
  assert.equal(ui.qa('iframe.preview-frame').length, 1, 'the frame it replaced is gone');
  assert.ok(
    (await savedItems(server)).some((i) => i.label === 'About'),
    'the file is as it was',
  );
});

test('A page added from the picker brings its title; arrows and keys move and nest entries; the file holds exactly the menu', async (t) => {
  const { server, ui } = await session(t);
  ui.click(ui.q('[data-act=add-page]'));
  await pickPage(ui, '/posts/hello-camus');
  await ui.waitFor(() => entry(ui, 'Hello Camus'), 'the entry, once the titles of the pages are there');
  assert.deepEqual(outline(ui).slice(-1), ['1:Hello Camus']);
  const added = ui.q('.nav-label', entry(ui, 'Hello Camus'));
  assert.equal(ui.doc.activeElement, added, 'the label of the new entry is ready to change');
  ui.set(added, 'First steps');

  // → puts Building blocks at the end of the submenu above it; ← takes Archive out, right after its entry
  ui.click(control(ui, 'Building blocks', 'indent'));
  assert.deepEqual(outline(ui), [
    '1:Home',
    '1:Posts',
    '1:Events',
    '2:Archive',
    '2:Building blocks',
    '1:About',
    '1:First steps',
  ]);
  assert.equal(ui.doc.activeElement, control(ui, 'Building blocks', 'drag'), 'the focus stays with the entry');
  ui.click(control(ui, 'Archive', 'outdent'));
  assert.deepEqual(outline(ui), [
    '1:Home',
    '1:Posts',
    '1:Events',
    '2:Building blocks',
    '1:Archive',
    '1:About',
    '1:First steps',
  ]);

  // the arrow keys on the handle do the same as the buttons, and the focus moves along
  const handle = control(ui, 'First steps', 'drag');
  handle.focus();
  ui.key(ui.doc.activeElement, 'ArrowUp');
  ui.key(ui.doc.activeElement, 'ArrowUp');
  ui.key(ui.doc.activeElement, 'ArrowRight');
  assert.deepEqual(outline(ui), [
    '1:Home',
    '1:Posts',
    '1:Events',
    '2:Building blocks',
    '2:First steps',
    '1:Archive',
    '1:About',
  ]);
  ui.key(ui.doc.activeElement, 'ArrowLeft');
  ui.key(ui.doc.activeElement, 'ArrowUp');
  ui.key(ui.doc.activeElement, 'ArrowUp');
  assert.deepEqual(outline(ui), [
    '1:Home',
    '1:First steps',
    '1:Posts',
    '1:Events',
    '2:Building blocks',
    '1:Archive',
    '1:About',
  ]);
  // an entry whose submenu runs empty loses the empty list
  ui.click(control(ui, 'Building blocks', 'outdent'));

  await save(ui);
  assert.deepEqual(await savedItems(server), [
    { label: 'Home', url: 'ref:/' },
    { label: 'First steps', url: 'ref:/posts/hello-camus' },
    { label: 'Posts', url: 'ref:/posts' },
    { label: 'Events', url: 'ref:/events' },
    { label: 'Building blocks', url: 'ref:/building-blocks' },
    { label: 'Archive', url: 'ref:/events/archive' },
    { label: 'About', url: 'ref:/about' },
  ]);
  assert.match(server.read('sites/blog/_navigation.yaml'), /^type: navigation\ntitle: Navigation\n/);
});

test('Links that lead nowhere, a missing label and a missing link are named; the label follows a newly chosen page unless it was written by hand', async (t) => {
  const { server, ui } = await session(t);
  await ui.waitFor(() => hint(ui, 'Home'), 'the hints');
  ui.click(ui.q('[data-act=add-link]'));
  const row = entries(ui).pop();
  const label = ui.q('.nav-label', row);
  const url = ui.q('.nav-url', row);
  assert.equal(ui.doc.activeElement, label);
  assert.equal(ui.text(ui.q('.nav-hint', row)), 'Ohne Link wird der Eintrag nicht angezeigt.');
  ui.set(url, 'ref:/does-not-exist');
  assert.match(ui.text(ui.q('.nav-hint', row)), /braucht eine Bezeichnung/);
  ui.set(label, 'Broken');
  assert.match(ui.text(ui.q('.nav-hint', row)), /Unter dieser Adresse gibt es keine Seite/);
  assert.ok(ui.q('.nav-hint', row).classList.contains('warn'));
  assert.ok(url.classList.contains('broken'));
  // a page chosen by its address: the label written by hand stays, the hint names the page
  ui.set(url, 'ref:/events/new-year-meetup-2027');
  assert.equal(label.value, 'Broken');
  assert.equal(ui.text(ui.q('.nav-hint', row)), 'Seite: New Year meetup: what 2027 brings');
  assert.ok(!url.classList.contains('broken'));
  // an empty label takes the title of the page, and then follows the next page chosen; typing an address passes pages
  // on the way
  ui.set(label, '');
  ui.set(url, 'ref:/posts');
  assert.equal(label.value, 'Posts');
  ui.set(url, 'ref:/posts/hello-camu');
  ui.set(url, 'ref:/posts/hello-camus');
  assert.equal(label.value, 'Hello Camus');
  ui.set(url, 'ref:/about');
  assert.equal(label.value, 'About this journal');
  ui.click(ui.q('[data-act=pick]', row));
  await pickPage(ui, '/building-blocks');
  await ui.waitFor(() => url.value === 'ref:/building-blocks', 'the page picked');
  assert.equal(label.value, 'Building blocks');
  // an address outside the site needs no page
  ui.set(url, 'https://example.org/');
  assert.equal(ui.q('.nav-hint', row).hidden, true);
  // the suggestions of the address field are the pages of the site
  const suggestions = ui.qa('#' + url.getAttribute('list') + ' option').map((o) => o.value);
  assert.ok(suggestions.includes('ref:/events/archive') && suggestions.includes('ref:/'), suggestions.join(', '));
  await save(ui);
  assert.deepEqual((await savedItems(server)).pop(), { label: 'Building blocks', url: 'https://example.org/' });
});

test('Removing an entry with a submenu asks first; keys of an entry the editor does not know survive', async (t) => {
  const { server, ui } = await session(t, {
    'sites/blog/_navigation.yaml':
      'type: navigation\ntitle: Menü\nfields:\n  items:\n' +
      '    - {label: Start, url: "ref:/", icon: home}\n' +
      '    - label: Mehr\n      children:\n        - {label: Über, url: "ref:/about", target: _blank}\n        - {label: Archiv, url: "ref:/events/archive"}\n' +
      '  footer: true\n',
  });
  assert.deepEqual(outline(ui), ['1:Start', '1:Mehr', '2:Über', '2:Archiv']);
  // an entry without a link can still hold a submenu
  assert.equal(hint(ui, 'Mehr'), 'Ohne Link öffnet der Eintrag nur sein Untermenü.');
  // fields beside the items stay reachable
  assert.ok(ui.qa('.nav-section details > summary').some((s) => ui.text(s) === 'Weitere Felder'));

  ui.click(control(ui, 'Mehr', 'remove'));
  await ui.waitFor(() => ui.dialog(), 'the question');
  assert.match(ui.text(ui.dialog()), /„Mehr“ und sein Untermenü \(2 Einträge\) werden aus dem Menü entfernt/);
  ui.click(ui.byText('.dialog button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
  assert.equal(entries(ui).length, 4, 'nothing removed');

  // an entry without a submenu goes at once
  ui.click(control(ui, 'Archiv', 'remove'));
  assert.deepEqual(outline(ui), ['1:Start', '1:Mehr', '2:Über']);
  ui.click(control(ui, 'Über', 'outdent'));
  ui.click(control(ui, 'Über', 'up'));
  await save(ui);
  const doc = (await server.api('GET', '/models' + NAV)).json.data;
  assert.deepEqual(doc.fields, {
    items: [
      { label: 'Start', url: 'ref:/', icon: 'home' },
      { label: 'Über', url: 'ref:/about', target: '_blank' },
      { label: 'Mehr' },
    ],
    footer: true,
  });
});

test('Dragging an entry puts it before, after or into the entry it is dropped on, or at the end; never into itself or deeper than allowed', async (t) => {
  const { ui } = await session(t);
  const uiWindow = ui.window;
  // jsdom lays nothing out: every row is 40 pixels high, starting at 0
  for (const row of ui.qa('.nav-row'))
    row.getBoundingClientRect = () => ({ top: 0, bottom: 40, height: 40, left: 0, right: 400, width: 400 });
  const drag = (from, onto, offsetY) => {
    const handle = control(ui, from, 'drag');
    handle.dispatchEvent(new uiWindow.MouseEvent('dragstart', { bubbles: true }));
    const target = onto === 'end' ? ui.q('.nav-add') : ui.q(':scope > .nav-row', entry(ui, onto));
    const over = new uiWindow.MouseEvent('dragover', { bubbles: true, cancelable: true, clientY: offsetY });
    target.dispatchEvent(over);
    const shown = ['before', 'after', 'inside', 'end'].find((z) => target.classList.contains('drop-' + z)) || null;
    target.dispatchEvent(new uiWindow.MouseEvent('drop', { bubbles: true, cancelable: true, clientY: offsetY }));
    if (handle.isConnected) handle.dispatchEvent(new uiWindow.MouseEvent('dragend', { bubbles: true }));
    for (const row of ui.qa('.nav-row'))
      row.getBoundingClientRect = () => ({ top: 0, bottom: 40, height: 40, left: 0, right: 400, width: 400 });
    return { accepted: over.defaultPrevented, shown };
  };
  assert.deepEqual(drag('About', 'Posts', 5), { accepted: true, shown: 'before' });
  assert.deepEqual(outline(ui), ['1:Home', '1:About', '1:Posts', '1:Events', '2:Archive', '1:Building blocks']);
  assert.deepEqual(drag('Home', 'Posts', 20), { accepted: true, shown: 'inside' });
  assert.deepEqual(outline(ui), ['1:About', '1:Posts', '2:Home', '1:Events', '2:Archive', '1:Building blocks']);
  assert.deepEqual(drag('About', 'Building blocks', 38), { accepted: true, shown: 'after' });
  assert.deepEqual(outline(ui), ['1:Posts', '2:Home', '1:Events', '2:Archive', '1:Building blocks', '1:About']);
  // the lower half of an entry with a submenu: first in that submenu
  assert.deepEqual(drag('Building blocks', 'Events', 30), { accepted: true, shown: 'inside' });
  assert.deepEqual(outline(ui), ['1:Posts', '2:Home', '1:Events', '2:Building blocks', '2:Archive', '1:About']);
  // the end of the menu, below everything
  assert.deepEqual(drag('Home', 'end', 10), { accepted: true, shown: 'end' });
  assert.deepEqual(outline(ui), ['1:Posts', '1:Events', '2:Building blocks', '2:Archive', '1:About', '1:Home']);
  // not into itself or its own submenu, and an entry with a submenu not into another submenu
  assert.equal(drag('Events', 'Events', 20).accepted, false);
  assert.equal(drag('Events', 'Archive', 20).accepted, false);
  assert.deepEqual(
    drag('Events', 'About', 25),
    { accepted: true, shown: 'after' },
    'the middle of a row cannot take it, so it lands beside',
  );
  assert.deepEqual(outline(ui), ['1:Posts', '1:About', '1:Events', '2:Building blocks', '2:Archive', '1:Home']);
  assert.equal(status(ui), 'Entwurf, noch nicht gespeichert');
});

test('A navigation the menu editor cannot show stays with the general editor, with a note', async (t) => {
  const server = await startServer({
    files: {
      'sites/blog/_navigation.yaml':
        'type: navigation\ntitle: Navigation\nfields:\n  items:\n    - Start\n    - Über\n',
    },
  });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/edit' + NAV, { ready: '.section' });
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q('.list'), 'the general editor');
  assert.equal(ui.q('.nav-editor'), null);
  assert.match(ui.text(ui.q('.banner.warn')), /Der Menü-Editor kann diese Navigation nicht darstellen/);
});

test('The content list names the navigation and the settings of the site and does not dim them', async (t) => {
  const server = await startServer();
  t.after(() => server.stop());
  const ui = await openUI(server, '#/content/blog');
  t.after(() => ui.close());
  const row = await ui.waitFor(() => ui.q('tr[data-name="_navigation.yaml"]'), 'the row');
  assert.equal(ui.text(ui.q('a', row.cells[0])), 'Navigation');
  assert.equal(ui.text(ui.q('.file-col', row)), '_navigation.yaml');
  assert.equal(ui.text(ui.q('.kind-col', row)), 'Menü der Site');
  assert.ok(!row.classList.contains('dim'));
  assert.equal(ui.q('a', row.cells[0]).getAttribute('href'), '#/edit' + NAV);
  // the settings of the site likewise
  const settings = ui.q('tr[data-name="_site.yaml"]');
  assert.equal(ui.text(ui.q('a', settings.cells[0])), 'Einstellungen der Site');
  assert.equal(ui.text(ui.q('.file-col', settings)), '_site.yaml');
  assert.equal(ui.text(ui.q('.kind-col', settings)), 'Theme, Erweiterungen, Einstellungen');
  assert.ok(!settings.classList.contains('dim'));
});
