'use strict';
// The image editor (js/image-editor.js): a part of an image, cut out with an aspect ratio and shrunk, saved as a new
// image beside it. jsdom lays nothing out, so the part is set through its numbers here; the mouse works on the same
// state.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

// The image has its focal point in the middle, so that the parts below lie where the numbers say; without it the
// editor would start from the focal point Camus suggests.
const CENTERED = { 'sites/blog/media/_meta/about.png.yaml': 'focus: 50% 50%\n' };

async function open(t, files = CENTERED) {
  const server = await startServer({ files });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/media/blog');
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q('.media-card[data-path="/media/about.png"]'), 'the media of the blog');
  return { server, ui };
}

const field = (ui, name) => ui.q(`.dialog [data-field="${name}"]`);
// A choice of the editor is a row of buttons, not a <select> (see choiceChips): pressing one chooses it.
const choose = (ui, name, value) => ui.click(ui.q(`[data-value="${value}"]`, field(ui, name)));
const values = (ui, names) => names.map((n) => field(ui, n).value);

async function edit(ui) {
  ui.click(ui.menuItem(ui.q('.media-card[data-path="/media/about.png"] [data-menu=more]'), 'edit-image'));
  await ui.waitFor(() => ui.q('.dialog .image-editor') && field(ui, 'crop-w').value !== '', 'the editor');
}

test('Image editor: a part in a ratio, shrunk, becomes a new image', async (t) => {
  const { server, ui } = await open(t);
  assert.equal(ui.q('.media-card[data-path="/media/about.pdf"] [data-action=edit-image]'), null);
  await edit(ui);
  assert.match(ui.text(ui.q('.dialog h2')), /„about\.png“ bearbeiten/);
  assert.deepEqual(values(ui, ['crop-x', 'crop-y', 'crop-w', 'crop-h', 'width', 'height']), [
    '0',
    '0',
    '1200',
    '675',
    '1200',
    '675',
  ]);
  assert.equal(field(ui, 'name').value, 'about-1200x675.png', 'a free name with the size');
  assert.deepEqual(
    ui.qa('[data-value]', field(ui, 'ratio')).map((b) => b.dataset.value),
    ['free', 'original', '16:9', '16:10', '3:2', '4:3', '1:1', 'custom'],
    'the ratios of the server',
  );

  // A square from the middle (no focal point), shrunk to 300 px, as WebP.
  choose(ui, 'ratio', '1:1');
  assert.deepEqual(values(ui, ['crop-x', 'crop-w', 'crop-h']), ['263', '675', '675']);
  ui.set(field(ui, 'width'), '300');
  assert.equal(field(ui, 'height').value, '300', 'the height follows the width');
  choose(ui, 'format', 'webp');
  assert.equal(field(ui, 'name').value, 'about-300x300.webp');
  assert.match(ui.text(ui.q('.dialog [data-info=result]')), /300 × 300 px, WEBP/);
  // Typed sizes keep the ratio, and the part stays in the image.
  ui.set(field(ui, 'crop-w'), '5000');
  assert.deepEqual(
    values(ui, ['crop-x', 'crop-w', 'crop-h']),
    ['263', '675', '675'],
    'never larger than the image, and where it was',
  );
  ui.set(field(ui, 'crop-x'), '900');
  assert.equal(field(ui, 'crop-x').value, '525', 'moved back into the image');
  ui.click(ui.byText('.dialog footer button', 'Als neues Bild speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.ok(server.exists('sites/blog/media/about-300x300.webp'), 'the new image');
  await ui.waitFor(() => ui.toasts().some((x) => /Als neues Bild gespeichert: about-300x300\.webp/.test(x)), 'said');
  await ui.waitFor(() => ui.q('.media-card[data-path="/media/about-300x300.webp"]'), 'listed');

  // The name it suggests is a free one; a name that is taken is refused, and a free one suggested.
  await edit(ui);
  choose(ui, 'ratio', '1:1');
  ui.set(field(ui, 'width'), '300');
  choose(ui, 'format', 'webp');
  assert.equal(field(ui, 'name').value, 'about-300x300-2.webp');
  ui.set(field(ui, 'name'), 'about.png');
  choose(ui, 'format', 'png');
  ui.click(ui.byText('.dialog footer button', 'Als neues Bild speichern'));
  await ui.waitFor(() => !ui.q('.dialog .banner.warn').hidden, 'the conflict');
  assert.match(ui.text(ui.q('.dialog .banner.warn')), /gibt es schon/);
  assert.equal(field(ui, 'name').value, 'about-300x300.png', 'a free name again');
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
});

test('Image editor: the ratios of the server upright, and one of its own', async (t) => {
  const { ui } = await open(t);
  await edit(ui);
  assert.ok(field(ui, 'upright').disabled, 'a free part has no upright');
  choose(ui, 'ratio', '16:9');
  ui.check(field(ui, 'upright'), true);
  assert.deepEqual(values(ui, ['crop-x', 'crop-w', 'crop-h']), ['410', '380', '675'], '9:16 from the middle');
  choose(ui, 'ratio', 'custom');
  assert.ok(field(ui, 'upright').disabled, 'an own ratio is typed as it is meant');
  const [width, height] = ui.qa('.dialog .image-editor-controls input[aria-label^="Verhältnis"]');
  assert.deepEqual(values(ui, ['crop-w', 'crop-h']), ['1200', '630'], '1200:630 to start with, for a shared link');
  ui.set(width, '2');
  ui.set(height, '3');
  assert.deepEqual(values(ui, ['crop-w', 'crop-h']), ['450', '675']);
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
});

// The size of a PNG, from its header.
const pngSize = (bytes) => [bytes.readUInt32BE(16), bytes.readUInt32BE(20)];

test('Image editor: turned a quarter, the image stands upright', async (t) => {
  const { server, ui } = await open(t);
  await edit(ui);
  ui.click(ui.q('.dialog [data-act=turn-right]'));
  assert.deepEqual(values(ui, ['crop-w', 'crop-h', 'width', 'height']), ['675', '1200', '675', '1200'], 'turned');
  assert.match(ui.text(ui.q('.dialog [data-field=ratio] [data-value=original]')), /675 × 1200/);
  choose(ui, 'ratio', '1:1');
  assert.deepEqual(values(ui, ['crop-y', 'crop-w', 'crop-h']), ['263', '675', '675'], 'a square from the middle');
  choose(ui, 'ratio', 'free');
  ui.click(ui.q('.dialog [data-act=mirror]'));
  ui.click(ui.q('.dialog [data-act=turn-left]'));
  assert.deepEqual(values(ui, ['crop-w', 'crop-h']), ['1200', '675'], 'back across');
  ui.click(ui.q('.dialog [data-act=turn-right]'));
  ui.click(ui.byText('.dialog footer button', 'Als neues Bild speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.deepEqual(pngSize(server.readBytes('sites/blog/media/about-675x1200.png')), [675, 1200]);
});

test('Image editor: over the original, after asking', async (t) => {
  const { server, ui } = await open(t);
  await edit(ui);
  ui.click(field(ui, 'save-replace'));
  assert.ok(
    ui.qa('button', field(ui, 'format')).every((b) => b.disabled),
    'it keeps its format',
  );
  assert.ok(ui.q('.dialog [data-field=name]').closest('[hidden]'), 'and its name');
  assert.match(ui.text(ui.q('.dialog [data-info=result]')), /ersetzt das Original/);
  choose(ui, 'ratio', '1:1');
  ui.set(field(ui, 'width'), '400');
  ui.click(ui.byText('.dialog footer button', 'Original ersetzen'));
  await ui.waitFor(() => ui.qa('.dialog').length === 2, 'asked');
  assert.match(ui.text(ui.qa('.dialog')[1]), /Die Releases behalten das alte/);
  ui.click(ui.byText('.dialog footer button', 'Ersetzen', ui.qa('.dialog')[1]));
  await ui.waitFor(() => !ui.dialog(), 'replaced');
  assert.deepEqual(pngSize(server.readBytes('sites/blog/media/about.png')), [400, 400]);
  await ui.waitFor(() => ui.toasts().some((x) => /Ersetzt: about\.png/.test(x)), 'said');
});

test('Image editor: what is cut out remembers its source, and takes over the rights when they change', async (t) => {
  const { server, ui } = await open(t);
  await edit(ui);
  ui.set(field(ui, 'width'), '600');
  ui.click(ui.byText('.dialog footer button', 'Als neues Bild speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(server.read('sites/blog/media/_meta/about-600x338.png.yaml'), /source: ref:\/media\/about\.png/);

  await ui.waitFor(() => ui.q('.media-card[data-path="/media/about-600x338.png"]'), 'listed');
  ui.click(ui.q('.media-card[data-path="/media/about.png"] [data-act=meta]'));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog [data-info=derived]'), 'the details of the original');
  assert.match(ui.text(ui.q('.dialog [data-info=derived]')), /Daraus ausgeschnitten.*\/media\/about-600x338\.png/);
  ui.set(ui.q('.dialog #file-meta-sf-license'), 'CC BY 4.0');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => ui.dialog() && /Rechte übertragen\?/.test(ui.text(ui.dialog())), 'asked');
  assert.match(ui.text(ui.dialog()), /about-600x338\.png/);
  ui.click(ui.byText('.dialog footer button', 'Übertragen'));
  await ui.waitFor(() => ui.toasts().some((x) => /Auf 1 Bild übertragen/.test(x)), 'carried over');
  assert.match(server.read('sites/blog/media/_meta/about-600x338.png.yaml'), /license: CC BY 4\.0/);
});

test('Image editor: a template gives the shape and the size at once', async (t) => {
  const { ui } = await open(t);
  await edit(ui);
  choose(ui, 'template', '0');
  assert.deepEqual(
    values(ui, ['ratio', 'crop-x', 'crop-y', 'crop-w', 'crop-h', 'width', 'height']),
    ['custom', '0', '23', '1200', '630', '1200', '630'],
    'a shared link: 1200 × 630',
  );
  assert.equal(field(ui, 'name').value, 'about-1200x630.png');
  assert.ok(ui.q('.dialog [data-info=small]').hidden);
  choose(ui, 'template', '3');
  assert.deepEqual(values(ui, ['crop-w', 'crop-h', 'width', 'height']), ['380', '675', '380', '675']);
  assert.match(ui.text(ui.q('.dialog [data-info=small]')), /kleiner als die Vorlage: Das neue Bild wird 380 × 675/);
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
});

test('The details of an image offer the focal point Camus suggests', async (t) => {
  const { server, ui } = await open(t, {});
  ui.click(ui.q('.media-card[data-path="/media/about.png"] [data-act=meta]'));
  await ui.waitFor(() => ui.dialog() && ui.q('.dialog .focus-pad'), 'the details');
  const take = ui.q('.dialog [data-act=take-focus]');
  assert.ok(take && !take.hidden, 'a suggestion to take over');
  const [, left, top] = /\((\d+)% (\d+)%\)/.exec(ui.text(take));
  assert.ok(!ui.q('.dialog .focus-marker.suggested').hidden, 'shown in the image');
  assert.equal(ui.q('.dialog #file-meta-sf-focus').value, '', 'not taken over by itself');
  ui.click(take);
  assert.deepEqual(
    [ui.q('.dialog #file-meta-sf-focus').value, ui.q('.dialog #file-meta-sf-focus-y').value],
    [left, top],
  );
  assert.ok(take.hidden, 'taken over');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => !ui.dialog(), 'saved');
  assert.match(server.read('sites/blog/media/_meta/about.png.yaml'), new RegExp(`focus: "?${left}% ${top}%"?`));
});

test('Image editor: the mouse grabs the part the first time, without scrolling the dialog away', async (t) => {
  const { ui } = await open(t);
  await edit(ui);
  // jsdom lays nothing out: the image is 600 × 337.5 on the screen, half the size of the original
  const canvas = ui.q('.dialog .image-editor-canvas');
  canvas.getBoundingClientRect = () => ({ left: 0, top: 0, right: 600, bottom: 337.5, width: 600, height: 337.5 });
  const stage = ui.q('.dialog .image-editor-stage');
  const box = ui.q('.dialog .crop-box');
  const focused = [];
  const focus = box.focus.bind(box);
  box.focus = (options) => {
    focused.push(options);
    focus(options);
  };
  // the events of a mouse, which is the pointer 1 (the editor captures it: jsdom refuses any other)
  const pointer = (type, target, left, top) =>
    target.dispatchEvent(
      new ui.window.PointerEvent(type, {
        pointerId: 1,
        pointerType: 'mouse',
        bubbles: true,
        cancelable: true,
        clientX: left,
        clientY: top,
        buttons: type === 'pointerup' ? 0 : 1,
      }),
    );

  // the lower right handle, pulled in
  pointer('pointerdown', ui.q('.dialog .crop-handle[data-handle=se]'), 600, 337.5);
  pointer('pointermove', stage, 300, 200);
  pointer('pointerup', stage, 300, 200);
  assert.deepEqual(values(ui, ['crop-x', 'crop-y', 'crop-w', 'crop-h']), ['0', '0', '600', '400'], 'the first grab');
  assert.deepEqual(
    focused.map((options) => options && options.preventScroll),
    [true],
    'focused for the arrow keys, without scrolling',
  );

  // the part, moved by dragging it
  pointer('pointerdown', box, 100, 100);
  pointer('pointermove', stage, 150, 120);
  pointer('pointerup', stage, 150, 120);
  assert.deepEqual(values(ui, ['crop-x', 'crop-y', 'crop-w', 'crop-h']), ['100', '40', '600', '400'], 'moved');
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
});

test('Image editor: a template stays chosen while the new image is what it says', async (t) => {
  const { ui } = await open(t);
  await edit(ui);
  const pressed = (name) => ui.q('[aria-pressed=true]', field(ui, name)).dataset.value;

  // a template, then another ratio: the template lets go
  choose(ui, 'template', '0');
  assert.equal(pressed('template'), '0');
  choose(ui, 'ratio', '1:1');
  assert.equal(pressed('template'), '', 'another ratio is no template');

  // a ratio, then a template: the template's own ratio
  choose(ui, 'template', '0');
  assert.deepEqual([pressed('template'), pressed('ratio')], ['0', 'custom']);
  // moving the part keeps the template, another size does not
  ui.set(field(ui, 'crop-y'), '10');
  assert.equal(pressed('template'), '0', 'moved: still a shared link');
  ui.set(field(ui, 'width'), '600');
  assert.equal(pressed('template'), '', 'smaller: no shared link any more');
  ui.set(field(ui, 'width'), '1200');
  assert.equal(pressed('template'), '', 'let go is let go, until it is chosen again');
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
});

test('Image editor: the part says its aspect ratio', async (t) => {
  const { ui } = await open(t);
  await edit(ui);
  const said = () => [
    ui.text(ui.q('.dialog [data-info=ratio-badge]')),
    ui.text(ui.q('.dialog [data-info=part-ratio]')),
  ];
  assert.deepEqual(said(), ['16:9', 'Seitenverhältnis des Ausschnitts: 16:9'], 'the whole image, 1200 × 675');
  choose(ui, 'ratio', '4:3');
  assert.equal(said()[0], '4:3');
  choose(ui, 'template', '0');
  assert.equal(said()[0], '40:21', 'a shared link');
  choose(ui, 'ratio', 'free');
  ui.set(field(ui, 'crop-w'), '1000');
  ui.set(field(ui, 'crop-h'), '675');
  assert.equal(said()[0], '1,48:1', 'no known ratio: the number');
  ui.set(field(ui, 'crop-w'), '998');
  ui.set(field(ui, 'crop-h'), '666');
  assert.equal(said()[0], '≈ 3:2', 'nearly one');
  ui.set(field(ui, 'crop-w'), '400');
  ui.set(field(ui, 'crop-h'), '608');
  assert.equal(said()[0], '1:1,52', 'upright');
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));
  await ui.waitFor(() => !ui.dialog(), 'closed');
});
