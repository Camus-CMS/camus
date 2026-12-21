'use strict';
// The core types article and page have a schema (defined once in the built-in theme): the editor builds their inputs
// from it.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

async function open(t, hash, files = {}, options = { ready: '.section' }) {
  const server = await startServer({ files });
  t.after(() => server.stop());
  const ui = await openUI(server, hash, options);
  ui.closeAfter(t);
  return { server, ui };
}
const section = (ui, title) =>
  ui.qa('details.section').find((d) => ui.text(d.querySelector('summary')).startsWith(title));
const row = (ui, scope, field) => ui.q('.schema-field[data-field=' + field + ']', scope);

test('An article gets typed inputs from the schema, and everything it does not describe stays reachable', async (t) => {
  const { server, ui } = await open(t, '#/edit/sites/blog/posts/hello-camus.yaml');
  const box = section(ui, 'Artikel');
  assert.ok(
    box,
    'a section for the type, named after the schema: ' + ui.qa('details.section summary').map((s) => ui.text(s)),
  );
  const labels = ui.qa('.schema-label', box).map((l) => ui.text(l));
  // the fields of the core type, then the one Aurora adds: the pages shown below the article
  assert.deepEqual(labels, [
    'Kurzbeschreibung',
    'Titelbild',
    'Bildbeschreibung',
    'Text',
    'Inhaltselemente',
    'Weiterlesen',
  ]);
  assert.equal(row(ui, box, 'teaser').querySelector('textarea').tagName, 'TEXTAREA');
  assert.ok(ui.byText('button', 'Medium wählen', row(ui, box, 'image')), 'the image has a picker');
  assert.equal(row(ui, box, 'image').querySelector('input').value, 'ref:/media/cover-hello.svg');
  assert.ok(row(ui, box, 'body').querySelector('.block-field > p'), 'the text is edited as it looks');
  assert.match(ui.text(row(ui, box, 'body')), /Enter beginnt einen neuen Absatz/, 'the text field explains its keys');
  // metadata stays its own section; the related pages are a field of the type, not one more under "Weitere Felder"
  assert.ok(section(ui, 'Metadaten'));
  const more = ui.qa('details.nested-section').find((d) => /Weitere Felder/.test(ui.text(d.querySelector('summary'))));
  assert.ok(!more || !ui.q('[aria-label="Feld related entfernen"]', more), 'related is not shown a second time');
  assert.ok(row(ui, box, 'elements').querySelector('.elements-editor'), 'the content elements below the text');

  ui.set(row(ui, box, 'teaser').querySelector('textarea'), 'Ein neuer Teaser');
  ui.set(row(ui, box, 'image_alt').querySelector('input'), 'Drei Kreise');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /Ein neuer Teaser/.test(server.read('sites/blog/posts/hello-camus.yaml')), 'saved');
  const saved = server.read('sites/blog/posts/hello-camus.yaml');
  assert.match(saved, /image_alt: Drei Kreise/);
  for (const keep of [
    'ref:/posts/releases-like-in-git',
    'date: "2026-10-09"',
    'tags: [Getting started, Architecture]', // the form writes only what changed: the list keeps its brackets
    'image: ref:/media/cover-hello.svg',
  ])
    assert.ok(saved.includes(keep), 'kept: ' + keep);
});

// The related pages: a field "references" that Aurora adds to the article (label, help text, only pages, up to six);
// the core has the kind of field only.
test('The related pages of an article: with their titles, to move, take out and add, saved as references', async (t) => {
  const { server, ui } = await open(t, '#/edit/sites/blog/posts/hello-camus.yaml');
  const file = 'sites/blog/posts/hello-camus.yaml';
  const field = row(ui, section(ui, 'Artikel'), 'related');
  const names = () => ui.qa('.refs-item strong', field).map((s) => ui.text(s));
  const add = ui.q('[data-act=add-ref]', field);
  const pick = async (url) => {
    ui.click(add);
    await ui.waitFor(() => ui.dialog() && ui.q('.picker-item', ui.dialog()), 'the page picker');
    assert.equal(ui.qa('[role=tab]', ui.dialog()).length, 0, 'pages only, no media');
    ui.click(ui.qa('.picker-item', ui.dialog()).find((b) => ui.text(ui.q('small', b)) === url));
    await ui.waitFor(() => !ui.dialog(), 'picker closed');
  };
  const save = async (what) => {
    ui.click(ui.byText('button', 'Speichern'));
    await ui.waitFor(() => ui.text(ui.q('.page-head .chip')) === 'Gespeichert', what);
    return server.read(file);
  };

  assert.match(ui.text(field), /Andere Seiten der Site, als Karten unter dem Artikel gezeigt/, 'the help of Aurora');
  assert.equal(ui.text(add), 'Seite hinzufügen');
  await ui.waitFor(() => names()[0] === 'Releases like in Git', 'the titles of the pages');
  assert.deepEqual(names(), ['Releases like in Git', 'Themes without fear']);
  assert.deepEqual(
    ui.qa('.refs-item small', field).map((s) => ui.text(s)),
    ['/posts/releases-like-in-git', '/posts/themes-without-fear'],
  );
  assert.equal(ui.text(ui.q('.refs-field .muted', field)), 'Bis zu 6.', 'how many there may be');
  assert.ok(ui.q('[data-act=up]', field).disabled, 'the first one cannot move up');

  ui.click(ui.q('[aria-label="„Releases like in Git“ nach unten"]', field));
  assert.deepEqual(names(), ['Themes without fear', 'Releases like in Git']);
  ui.click(ui.q('[aria-label="„Themes without fear“ entfernen"]', field));
  assert.deepEqual(names(), ['Releases like in Git']);
  await pick('/about');
  assert.deepEqual(names(), ['Releases like in Git', 'About this journal']);
  await pick('/about');
  await ui.waitFor(() => ui.toasts().some((x) => /„About this journal“ steht schon in der Liste/.test(x)), 'refused');
  assert.equal(names().length, 2, 'a page is in the list once');
  assert.match(await save('saved'), /related:\n {4}- ref:\/posts\/releases-like-in-git\n {4}- ref:\/about\n/);

  // taking out every page takes out the field
  ui.click(ui.q('[aria-label="„Releases like in Git“ entfernen"]', field));
  ui.click(ui.q('[aria-label="„About this journal“ entfernen"]', field));
  assert.ok(ui.q('.refs-list', field).hidden, 'no empty list');
  assert.doesNotMatch(await save('saved without'), /related/);
});

test('Related pages: one that is not there is marked, and no more than the field allows can be added', async (t) => {
  const posts = ['a', 'b', 'c', 'd', 'e'].map((x) => 'ref:/posts/' + x);
  const { ui } = await open(t, '#/edit/sites/blog/posts/viele.yaml', {
    'sites/blog/posts/viele.yaml':
      'type: article\ntitle: Viele\nfields:\n  related: [' + [...posts, 'ref:/posts/hello-camus'].join(', ') + ']\n',
  });
  const field = row(ui, section(ui, 'Artikel'), 'related');
  await ui.waitFor(() => ui.qa('.refs-item.broken', field).length === 5, 'marked');
  assert.equal(ui.text(ui.q('.refs-item strong', field)), '/posts/a');
  assert.match(ui.text(ui.q('.refs-warn', field)), /Unter dieser Adresse gibt es keine Seite/);
  assert.ok(!ui.q('.refs-item:last-child', field).classList.contains('broken'), 'the one that is there is not');
  assert.ok(ui.q('[data-act=add-ref]', field).disabled, 'six is as many as Aurora allows');
  assert.equal(ui.text(ui.q('.refs-field .muted', field)), 'Mehr sind nicht vorgesehen (6).');
  ui.click(ui.q('[aria-label="„/posts/a“ entfernen"]', field));
  assert.ok(!ui.q('[data-act=add-ref]', field).disabled, 'one more can be added again');
});

// An extension can make a list of files just as well: a gallery of images of the site and of the library.
test('A list of files from an extension: thumbnails, the site and the library, saved as references', async (t) => {
  const { server, ui } = await open(t, '#/edit/sites/blog/posts/hello-camus.yaml', {
    '../extensions/galerie/extension.yaml': 'title: Galerie\nversion: 1.0.0\ndescription: Eine Galerie für Artikel.\n',
    '../extensions/galerie/types.yaml':
      'extend:\n  article:\n    fields:\n      - {name: gallery, label: Gallery, type: references, only: media, min: 2}\n' +
      'translations:\n  de:\n    "Gallery": "Galerie"\n',
    'sites/blog/_site.yaml': 'type: site\ntitle: blog\nfields:\n  theme: aurora\n  extensions: [aurora, galerie]\n',
  });
  const field = row(ui, section(ui, 'Artikel'), 'gallery');
  assert.equal(
    ui.text(ui.q('.schema-label', field)),
    'Galerie',
    'the label and its translation come from the extension',
  );
  const add = ui.q('[data-act=add-ref]', field);
  assert.equal(ui.text(add), 'Datei hinzufügen');
  const pick = async (library, name) => {
    ui.click(add);
    await ui.waitFor(() => ui.dialog() && ui.q('.dialog .picker-sources [data-source=library]'), 'the media picker');
    assert.equal(ui.qa('[role=tab]', ui.dialog()).length, 0, 'files only, no pages');
    if (library) ui.click(ui.q('.dialog .picker-sources [data-source=library]'));
    await ui.waitFor(() => ui.qa('.dialog .picker-item').some((b) => ui.text(b).includes(name)), name);
    ui.click(ui.qa('.dialog .picker-item').find((b) => ui.text(b).includes(name)));
    await ui.waitFor(() => !ui.dialog(), 'picker closed');
  };
  await pick(false, 'cover-hello.svg');
  assert.equal(ui.text(ui.q('.refs-field .muted', field)), 'Mindestens 2.');
  await pick(true, 'camus-zeichen.svg');
  await ui.waitFor(() => ui.qa('.refs-item img.thumb', field).length === 2, 'thumbnails');
  assert.deepEqual(
    ui.qa('.refs-item small', field).map((s) => ui.text(s)),
    ['/media/cover-hello.svg', '/media/camus-zeichen.svg (Bibliothek)'],
  );
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /gallery:/.test(server.read('sites/blog/posts/hello-camus.yaml')), 'saved');
  assert.match(
    server.read('sites/blog/posts/hello-camus.yaml'),
    /gallery:\n {4}- ref:\/media\/cover-hello\.svg\n {4}- lib:\/media\/camus-zeichen\.svg\n/,
  );
});

test('A page shows its content elements once, in the form of the schema', async (t) => {
  const { ui } = await open(t, '#/edit/sites/blog/about.yaml');
  const box = section(ui, 'Seite');
  assert.ok(box, 'a section for the type: ' + ui.qa('details.section summary').map((s) => ui.text(s)));
  assert.deepEqual(
    ui.qa('.schema-label', box).map((l) => ui.text(l).replace(/ \*$/, '')),
    // the fields of the page, then those of its one element (an image of the library) and the settings of its display
    [
      'Kurzbeschreibung',
      'Titelbild',
      'Bildbeschreibung',
      'Text',
      'Inhaltselemente',
      'Bild',
      'Bildbeschreibung',
      'Bildunterschrift',
      'Format',
      'Format auf schmalen Bildschirmen',
      'Sprungmarke',
      'Hintergrund',
      'Sichtbar ab',
      'Sichtbar bis',
      'Siehe auch',
    ],
  );
  assert.equal(
    ui.qa('.elements-editor[data-depth="0"][data-list=elements]').length,
    1,
    'once, not a second time in another section',
  );
  assert.equal(ui.qa('.elements-section').length, 0);
  assert.ok(ui.byText('button', '+ Element', row(ui, box, 'elements')));
});

test('An article that already has elements shows their editor as well', async (t) => {
  const { ui } = await open(t, '#/edit/sites/blog/posts/mit.yaml', {
    'sites/blog/posts/mit.yaml': 'type: article\ntitle: Mit\nfields:\n  elements:\n    - {type: text, body: x}\n',
  });
  await ui.waitFor(() => ui.q('.elements-editor'), 'the elements editor');
  assert.equal(ui.qa('.el-card').length, 1);
  const more = ui.qa('details.nested-section').find((d) => /Weitere Felder/.test(ui.text(d.querySelector('summary'))));
  assert.ok(
    !more || !ui.q('[aria-label="Feld elements entfernen"]', more),
    'the elements are not shown a second time under "Weitere Felder"',
  );
});

test('New pages get the skeleton of their type: an article its date and time (now, from the schema), a page just what is required', async (t) => {
  const { server, ui } = await open(t, '#/content/blog', {}, {});
  for (const [type, title, check] of [
    ['page', 'Eine neue Seite', /^type: page\ntitle: Eine neue Seite\nfields: \{\}\n$/],
    [
      'article',
      'Ein neuer Beitrag',
      /^type: article\ntitle: Ein neuer Beitrag\nmeta:\n  date: "\d{4}-\d\d-\d\dT\d\d:\d\d"\nfields: \{\}\n$/,
    ],
  ]) {
    await ui.go('#/content/blog');
    await ui.waitFor(() => ui.byText('button', 'Neue Seite'), 'list');
    ui.click(ui.byText('button', 'Neue Seite'));
    await ui.waitFor(() => ui.dialog(), 'dialog');
    ui.set(ui.q('.dialog input[aria-label=Titel]'), title);
    ui.set(ui.q('.dialog select[aria-label=Typ]'), type);
    ui.click(ui.byText('.dialog button', 'Anlegen'));
    const slug = title.toLowerCase().replace(/ /g, '-');
    await ui.waitFor(
      () =>
        ui.window.location.hash.startsWith('#/edit/sites/blog/') && ui.window.location.hash.endsWith(slug + '.yaml'),
      'editor for ' + type,
    );
    assert.match(server.read('sites/blog/' + slug + '.yaml'), check);
  }
});

test('Metadata: typed inputs where the type has metadata fields, tags as a comma-separated list, and nothing lost', async (t) => {
  const { server, ui } = await open(t, '#/edit/sites/blog/posts/hello-camus.yaml');
  const meta = section(ui, 'Metadaten');
  assert.ok(meta, 'an article has metadata');
  assert.match(
    ui.text(meta.querySelector('summary')),
    /Datum, Beschreibung für Suchmaschinen, Vor Suchmaschinen verbergen, Offline ab, Autor oder Autorin, Schlagwörter, Kommentare/,
    'the summary names the fields',
  );
  assert.deepEqual(
    ui.qa('.schema-label', meta).map((l) => ui.text(l)),
    [
      'Datum',
      'Beschreibung für Suchmaschinen',
      'Vor Suchmaschinen verbergen',
      'Offline ab',
      'Autor oder Autorin',
      'Schlagwörter',
      'Kommentare',
    ],
  );
  // whether the page takes comments: empty follows the site, the three choices say more
  const comments = row(ui, meta, 'comments').querySelector('select');
  assert.deepEqual(
    [...comments.options].map((option) => option.value),
    ['', 'open', 'closed', 'off'],
  );
  assert.equal(comments.value, '', 'a page that says nothing follows the site');
  assert.equal(row(ui, meta, 'date').querySelector('input').type, 'date');
  assert.equal(row(ui, meta, 'date').querySelector('input').value, '2026-10-09');
  assert.match(ui.text(row(ui, meta, 'date')), /Sortiert Listen/, 'the help text says what the date does');
  assert.equal(row(ui, meta, 'author').querySelector('input').value, 'Editorial team');
  assert.equal(row(ui, meta, 'tags').querySelector('input').value, 'Getting started, Architecture', 'the list as text');
  assert.equal(ui.byText('button', 'Verweis', meta), undefined, 'no link button anywhere in the metadata');
  // what search engines read: a description of its own, and a page they leave out
  const noindex = row(ui, meta, 'noindex').querySelector('input');
  assert.equal(noindex.type, 'checkbox');
  assert.equal(noindex.checked, false);
  assert.match(ui.text(row(ui, meta, 'noindex')), /Sitemap/, 'the help text says what it does');
  ui.set(row(ui, meta, 'description').querySelector('textarea'), 'Was Camus kann');
  ui.click(noindex);

  const tags = row(ui, meta, 'tags').querySelector('input');
  ui.set(tags, ' Architecture ,New,, Editorial ');
  ui.set(row(ui, meta, 'author').querySelector('input'), '');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(() => /New/.test(server.read('sites/blog/posts/hello-camus.yaml')), 'saved');
  const saved = server.read('sites/blog/posts/hello-camus.yaml');
  assert.match(
    saved,
    /tags: \[Architecture, New, Editorial\]/,
    'trimmed, empty entries dropped, in brackets as before:\n' + saved,
  );
  assert.doesNotMatch(saved, /author:/, 'an emptied optional field is left out');
  assert.match(saved, /description: Was Camus kann\n/);
  assert.match(saved, /noindex: true\n/);
  assert.match(saved, /date: "2026-10-09"/, 'the date is kept as text');
});

test('Metadata: an event has none; a type without a schema has the shared fields, and unknown meta keys stay reachable', async (t) => {
  const files = {
    'sites/blog/events/x.yaml': 'type: event\ntitle: X\nfields:\n  start: "2026-12-01T19:00"\n  location: Halle\n',
    'sites/blog/notiz.yaml': 'type: notiz\ntitle: N\nmeta:\n  date: "2026-01-02"\n  mood: heiter\n',
    'sites/blog/eventmeta.yaml':
      'type: event\ntitle: E\nmeta:\n  legacy: bleibt\nfields:\n  start: "2026-12-01T19:00"\n  location: Halle\n',
  };
  const { ui } = await open(t, '#/edit/sites/blog/events/x.yaml', files);
  assert.equal(section(ui, 'Metadaten'), undefined, 'an event has no metadata section');
  await ui.go('#/edit/sites/blog/notiz.yaml');
  await ui.waitFor(() => section(ui, 'Metadaten'), 'the section for a type without a schema');
  const meta = section(ui, 'Metadaten');
  assert.deepEqual(
    ui.qa('.schema-label', meta).map((l) => ui.text(l)),
    ['Datum', 'Beschreibung für Suchmaschinen', 'Vor Suchmaschinen verbergen', 'Offline ab'],
    'only the shared fields are typed',
  );
  assert.ok(
    ui.q('[aria-label="Feld mood entfernen"]', meta),
    'an unknown meta key is kept, in the general editor under "Weitere Felder"',
  );
  // an event that already has something in meta keeps it reachable
  await ui.go('#/edit/sites/blog/eventmeta.yaml');
  await ui.waitFor(() => section(ui, 'Metadaten'), 'meta that is already there is shown');
  assert.ok(ui.q('[aria-label="Feld legacy entfernen"]', section(ui, 'Metadaten')));
});
