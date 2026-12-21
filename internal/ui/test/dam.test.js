'use strict';
// The media as a small DAM (docs/DAM.md, stage 1): what a file lacks shows on its card, "Show" narrows the view to it,
// the details of a file take over what the file says about itself and name the pages that use it, and the overview of
// changes sums up what the media lack.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const XMP = `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/"
 xmlns:Iptc4xmpCore="http://iptc.org/std/Iptc4xmpCore/1.0/xmlns/" photoshop:Credit="Foto: Anna Berg">
<Iptc4xmpCore:AltTextAccessibility><rdf:Alt><rdf:li xml:lang="x-default">Fünf Musiker auf einer Bühne</rdf:li></rdf:Alt></Iptc4xmpCore:AltTextAccessibility>
<dc:subject><rdf:Bag><rdf:li>Sommerfest</rdf:li></rdf:Bag></dc:subject>
</rdf:Description></rdf:RDF></x:xmpmeta>`;

// A JPEG that carries an XMP packet (its image data are none: only the metadata are of interest here).
function jpegWithXMP(xmp) {
  const payload = Buffer.concat([Buffer.from('http://ns.adobe.com/xap/1.0/\0', 'latin1'), Buffer.from(xmp, 'utf8')]);
  const length = Buffer.alloc(2);
  length.writeUInt16BE(payload.length + 2);
  return Buffer.concat([
    Buffer.from([0xff, 0xd8, 0xff, 0xe1]),
    length,
    payload,
    Buffer.from([0xff, 0xda, 0, 4, 1, 2, 0xff, 0xd9]),
  ]);
}

const FILES = {
  'sites/blog/media/dam/foto.jpg': jpegWithXMP(XMP),
  'sites/blog/media/dam/zwei.jpg': jpegWithXMP(XMP),
  'sites/blog/media/dam/plan.pdf': '%PDF-1.4\n',
  'sites/blog/media/dam/alt.svg':
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>',
  'sites/blog/media/dam/_meta/alt.svg.yaml': 'alt: Ein Quadrat\nexpires: 2020-01-31\n',
  'sites/blog/dam-seite.yaml':
    'type: page\ntitle: DAM\nfields:\n  image: ref:/media/dam/foto.jpg\n  more: ref:/media/dam/alt.svg\n',
};

async function open(t, hash, ready) {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  const ui = await openUI(server, hash);
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q(ready), 'ready');
  return { server, ui };
}
const card = (ui, p) => ui.q(`.media-card[data-path="${p}"]`);
const shown = (ui) => ui.qa('.media-card').map((c) => c.dataset.path);
const states = (ui, p) => ui.qa('.media-state [data-state]', card(ui, p)).map((c) => c.dataset.state);

test('Media: what a file lacks shows on its card, and "Show" narrows the view to it', async (t) => {
  const { ui } = await open(t, '#/media/blog?show=attention', '.media-card');
  assert.deepEqual(shown(ui).sort(), ['/media/dam/alt.svg', '/media/dam/foto.jpg'], 'what needs attention');
  assert.equal(ui.q('[data-act=show]').value, 'attention');
  assert.deepEqual(states(ui, '/media/dam/foto.jpg'), ['undescribed', 'twins', 'used'], 'zwei.jpg is the same picture');
  assert.equal(ui.text(ui.q('.use-chip', card(ui, '/media/dam/foto.jpg'))), 'Auf 1 Seite');
  assert.deepEqual(states(ui, '/media/dam/alt.svg'), ['expired', 'used']);
  assert.match(
    ui.text(ui.q('[data-state=expired]', card(ui, '/media/dam/alt.svg'))),
    /^Abgelaufen \(nutzbar bis 31\.01\.2020\)$/,
  );

  const show = ui.q('[data-act=show]');
  show.value = 'unused';
  show.dispatchEvent(new ui.window.Event('change'));
  assert.ok(shown(ui).includes('/media/dam/plan.pdf') && !shown(ui).includes('/media/dam/foto.jpg'), 'unused');
  assert.deepEqual(states(ui, '/media/dam/plan.pdf'), ['unused']);
  show.value = 'expiring';
  show.dispatchEvent(new ui.window.Event('change'));
  assert.deepEqual(shown(ui), ['/media/dam/alt.svg']);
});

// A card fits half a phone: it has two buttons, the details and "More", which holds the rest and ends with deleting.
test('Media: a card has the buttons "Details" and "More", which edits an image, copies the reference, deletes last', async (t) => {
  const { ui } = await open(t, '#/media/blog', '.media-card');
  const copied = [];
  Object.defineProperty(ui.window.navigator, 'clipboard', {
    configurable: true,
    value: { writeText: async (value) => copied.push(value) },
  });
  const buttons = (p) => ui.qa('.media-actions button:not(.menu-item)', card(ui, p)).map((b) => ui.text(b));
  const items = (p) => {
    const more = ui.q('[data-menu=more]', card(ui, p));
    ui.click(more);
    const found = ui.qa('.menu-item', card(ui, p)).map((item) => item.dataset.action);
    ui.key(ui.doc.activeElement, 'Escape');
    return found;
  };
  assert.deepEqual(buttons('/media/dam/foto.jpg'), ['Angaben', 'Mehr']);
  assert.deepEqual(items('/media/dam/foto.jpg'), ['edit-image', 'reference', 'duplicate', 'copy', 'move', 'delete']);
  assert.deepEqual(
    items('/media/dam/plan.pdf'),
    ['reference', 'duplicate', 'copy', 'move', 'delete'],
    'no image editor',
  );
  assert.ok(ui.q('[data-action=delete]', card(ui, '/media/dam/plan.pdf')).classList.contains('danger'));
  assert.equal(
    ui.q('[data-act=meta]', card(ui, '/media/dam/plan.pdf')).getAttribute('aria-label'),
    'Angaben zu plan.pdf',
  );

  ui.click(ui.menuItem(ui.q('[data-menu=more]', card(ui, '/media/dam/plan.pdf')), 'reference'));
  await ui.waitFor(() => copied.length, 'the reference copied');
  assert.deepEqual(copied, ['ref:/media/dam/plan.pdf']);
  await ui.waitFor(() => ui.toasts().some((text) => text.includes('ref:/media/dam/plan.pdf')), 'the toast');
});

test('Media: the details of a file take over what it says about itself and name the pages that use it', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card');
  ui.click(ui.q('[data-act=meta]', card(ui, '/media/dam/foto.jpg')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog #file-meta-sf-alt'), 'dialog');
  const offer = ui.q('.dialog [data-info=embedded]');
  assert.ok(!offer.hidden, 'the file says more than is filled in');
  assert.match(ui.text(offer), /Bildbeschreibung, Urhebervermerk, Schlagwörter/);
  assert.equal(ui.q('.dialog #file-meta-sf-alt').value, '', 'nothing is filled in without asking');
  const link = ui.q('.dialog [data-info=uses] a');
  assert.equal(ui.text(link), '/dam-seite');
  assert.equal(link.getAttribute('href'), '#/edit/sites/blog/dam-seite.yaml');

  ui.click(ui.q('.dialog [data-act=take-embedded]'));
  assert.equal(ui.q('.dialog #file-meta-sf-alt').value, 'Fünf Musiker auf einer Bühne');
  assert.equal(ui.q('.dialog #file-meta-sf-credit').value, 'Foto: Anna Berg');
  assert.ok(ui.q('.dialog [data-info=embedded]').hidden, 'nothing left to take over');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.equal(
    server.read('sites/blog/media/dam/_meta/foto.jpg.yaml'),
    'alt: Fünf Musiker auf einer Bühne\ncredit: "Foto: Anna Berg"\ntags:\n- Sommerfest\n',
  );
  await ui.waitFor(() => !states(ui, '/media/dam/foto.jpg').includes('undescribed'), 'described now');

  // A PDF is asked for no image description, an expired file says so.
  ui.click(ui.q('[data-act=meta]', card(ui, '/media/dam/plan.pdf')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog #file-meta-sf-credit'), 'the dialog of the PDF');
  assert.ok(!ui.q('.dialog #file-meta-sf-alt') && !ui.q('.dialog #file-meta-sf-decorative'), 'no image fields');
  assert.match(ui.text(ui.q('.dialog [data-info=uses]')), /Keine Seite verwendet diese Datei/);
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
  ui.click(ui.q('[data-act=meta]', card(ui, '/media/dam/alt.svg')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog [data-info=expiry]'), 'the dialog of the expired file');
  assert.match(ui.text(ui.q('.dialog [data-info=expiry]')), /zeigt diese Datei nicht mehr/);
});

test('Media: the focal point of an image is set in its details, and its crops show what it makes of them', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card');
  ui.click(ui.q('[data-act=meta]', card(ui, '/media/dam/foto.jpg')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog .focus-pad'), 'dialog');
  assert.match(ui.q('.dialog .focus-pad img').getAttribute('src'), /\/media\/dam\/foto\.jpg\?w=640$/);
  assert.deepEqual(
    ui.qa('.dialog .focus-crop').map((c) => c.dataset.ratio),
    ['16:9', '16:10', '3:2', '4:3', '1:1'],
    'a crop for every aspect ratio of the server',
  );
  assert.equal(ui.q('.dialog #file-meta-sf-focus').value, '', 'no focal point yet: the middle');
  const pad = ui.q('.dialog .focus-pad');
  ui.key(pad, 'ArrowRight', { shiftKey: true });
  ui.key(pad, 'ArrowUp');
  assert.equal(ui.q('.dialog #file-meta-sf-focus').value, '60');
  assert.equal(ui.q('.dialog #file-meta-sf-focus-y').value, '49');
  assert.equal(ui.q('.dialog .focus-crop img').style.objectPosition, '60% 49%', 'the crops follow');
  ui.set(ui.q('.dialog #file-meta-sf-focus-y'), '30');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(server.read('sites/blog/media/dam/_meta/foto.jpg.yaml'), /^focus: "?60% 30%"?\n$/);

  // "Middle" takes it away again; a PDF has no focal point.
  ui.click(ui.q('[data-act=meta]', card(ui, '/media/dam/foto.jpg')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog .focus-pad'), 'the dialog again');
  assert.equal(ui.q('.dialog #file-meta-sf-focus-y').value, '30');
  ui.click(ui.byText('.dialog .focus-field button', 'Mitte'));
  assert.equal(ui.q('.dialog #file-meta-sf-focus').value, '');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved again');
  assert.ok(!server.exists('sites/blog/media/dam/_meta/foto.jpg.yaml'), 'no focal point: the middle, nothing to keep');
  ui.click(ui.q('[data-act=meta]', card(ui, '/media/dam/plan.pdf')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog #file-meta-sf-credit'), 'the dialog of the PDF');
  assert.ok(!ui.q('.dialog .focus-field'), 'no focal point for a PDF');
});

test('Media: a drawing with only a viewBox shows at the focal point in its ratio, one with a size as it is', async (t) => {
  const circle = '<circle cx="600" cy="400" r="300"/></svg>';
  const server = await startServer({
    files: {
      ...FILES,
      'sites/blog/media/drawings/wide.svg': '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1200 800">' + circle,
      'sites/blog/media/drawings/sized.svg':
        '<svg xmlns="http://www.w3.org/2000/svg" width="120" height="80" viewBox="0 0 1200 800">' + circle,
    },
  });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/media/blog');
  ui.closeAfter(t);
  await ui.waitFor(() => card(ui, '/media/drawings/wide.svg'), 'ready');
  ui.click(ui.q('[data-act=meta]', card(ui, '/media/drawings/wide.svg')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog .focus-pad'), 'the details of the drawing');
  const pad = ui.q('.dialog .focus-pad');
  assert.ok(pad.classList.contains('drawing'), 'without a size of its own, the pad takes its width from the ratio');
  assert.match(pad.getAttribute('style') || '', /--ratio:\s*1\.5/);
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
  ui.click(ui.q('[data-act=meta]', card(ui, '/media/drawings/sized.svg')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog .focus-pad'), 'the details of the drawing with a size');
  assert.ok(!ui.q('.dialog .focus-pad').classList.contains('drawing'), 'with a size, the pad takes it from the image');
});

test('Media: a poster is shown whole, and its crops show it on a blurred copy of itself', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card');
  ui.click(ui.q('[data-act=meta]', card(ui, '/media/dam/zwei.jpg')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog #file-meta-sf-whole'), 'dialog');
  assert.equal(ui.text(ui.q('.dialog [data-field=whole] .schema-label')), 'Ganz zeigen');
  assert.equal(
    ui.qa('.dialog .focus-crop .focus-crop-backdrop').length,
    ui.qa('.dialog .focus-crop').length,
    'every crop has the blurred copy, shown while the box is ticked (app.css)',
  );
  ui.check(ui.q('.dialog #file-meta-sf-whole'), true);
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(server.read('sites/blog/media/dam/_meta/zwei.jpg.yaml'), /(^|\n)whole: true\n/);
});

test('Media: an upright image shows whole in the crops that lie across, until a focal point says where to cut', async (t) => {
  const { ui } = await open(t, '#/media/blog', '.media-card');
  ui.click(ui.q('[data-act=meta]', card(ui, '/media/dam/foto.jpg')));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog .focus-pad'), 'dialog');
  const whole = () => ui.qa('.dialog .focus-crop.whole').map((c) => c.dataset.ratio);
  assert.deepEqual(whole(), [], 'nothing whole before the image has loaded');
  // jsdom loads no images: the image tells its size as a browser would once it has loaded
  const image = ui.q('.dialog .focus-pad img');
  Object.defineProperty(image, 'naturalWidth', { value: 600 });
  Object.defineProperty(image, 'naturalHeight', { value: 800 });
  image.dispatchEvent(new ui.window.Event('load'));
  assert.deepEqual(whole(), ['16:9', '16:10', '3:2', '4:3'], 'whole across, cut in the square');
  ui.key(ui.q('.dialog .focus-pad'), 'ArrowUp');
  assert.deepEqual(whole(), [], 'a focal point: cut around it');
  ui.click(ui.byText('.dialog .focus-field button', 'Mitte'));
  assert.deepEqual(whole(), ['16:9', '16:10', '3:2', '4:3'], 'without it whole again');
});

test('Media: several chosen files take over what they say at once', async (t) => {
  const { server, ui } = await open(t, '#/media/blog', '.media-card');
  for (const p of ['/media/dam/foto.jpg', '/media/dam/zwei.jpg', '/media/dam/plan.pdf'])
    ui.check(ui.q('.media-check input', card(ui, p)), true);
  ui.click(ui.q('.selection-bar [data-act=take-embedded]'));
  await ui.waitFor(() => ui.toasts().some((x) => /Bei 2 Dateien übernommen/.test(x)), 'taken over');
  assert.match(server.read('sites/blog/media/dam/_meta/zwei.jpg.yaml'), /^alt: Fünf Musiker auf einer Bühne\n/);
  assert.ok(!server.exists('sites/blog/media/dam/_meta/plan.pdf.yaml'), 'a PDF that says nothing');
});

test('Changes: before publishing, the overview says what the media of a site lack', async (t) => {
  const { ui } = await open(t, '#/changes', '.summary');
  const banner = await ui.waitFor(() => ui.q('[data-info=media-notices] [data-site=blog]'), 'the notice');
  assert.match(
    ui.text(banner),
    /^Medien von „blog“: 1 Bild ohne Beschreibung · 1 Datei abgelaufen · In den Medien ansehen$/,
  );
  assert.equal(ui.q('a', banner).getAttribute('href'), '#/media/blog?show=attention');
});
