'use strict';
// The form of the page editor beside its preview (js/formpreview.js): the preview carries the marks of the fields and
// content elements of the page, follows the form where the user wants it to, and a click in it leads to the place in
// the form. How far the preview scrolls needs a layout, which jsdom has not; what it is joined by, it has.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const PAGE = `type: page
title: Start
fields:
  body: Hello
  elements:
    - {type: text, body: "A text with [a link](https://example.org/elsewhere)."}
    - type: columns
      layout: "1:1"
      columns:
        - elements:
            - {type: person, name: Lea Hoffmann, role: Secretary}
        - elements: []
`;

async function session(t) {
  const server = await startServer({ files: { 'sites/demo/start.yaml': PAGE } });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/edit/sites/demo/start.yaml', { ready: '[data-view=editor], .section' });
  ui.closeAfter(t);
  await ui.waitFor(() => ui.q('.elements-editor'), 'the elements editor');
  return { server, ui };
}

// the page in the preview with its marks, once the editor has readied it (wire in js/formpreview.js): it does so at the
// load event of the frame, which comes a moment after the page is complete. That the page scrolls at once is the first
// thing it sees to, in one go with the rest.
async function previewOf(ui) {
  let doc = null;
  await ui.waitFor(() => {
    const frame = ui.q('iframe.preview-frame:not(.loading)');
    doc = frame && frame.contentDocument;
    const readied = doc && doc.documentElement && doc.documentElement.style.scrollBehavior === 'auto';
    return readied && doc.querySelector('[data-camus-element]');
  }, 'the preview with its marks');
  return doc;
}
// what the preview shows once it has loaded (the next state loads behind it)
const previewText = (ui) => {
  const frame = ui.q('iframe.preview-frame:not(.loading)');
  return (frame && frame.contentDocument && frame.contentDocument.body && frame.contentDocument.body.textContent) || '';
};
// a click in the preview; false where the page kept it from doing what it would
const clickIn = (doc, node) =>
  node.dispatchEvent(new doc.defaultView.MouseEvent('click', { bubbles: true, cancelable: true, button: 0 }));

test('The preview carries the marks of the page, and a click in it leads to the place in the form', async (t) => {
  const { ui } = await session(t);
  const src = '/_camus/preview/demo/start?camus-view=plain&camus-draft=on';
  assert.equal(ui.q('iframe.preview-frame').getAttribute('src'), src + '&camus-marks=on');
  assert.equal(ui.byText('.preview-bar a', 'in neuem Tab').getAttribute('href'), src, 'a new tab needs no marks');
  const doc = await previewOf(ui);

  // the role of the person in the first column: its field in the card of the person, marked, and its input focused
  const role = doc.querySelector('[data-camus-field="fields.elements.1.columns.0.elements.0.role"]');
  assert.ok(role, 'the role is marked in the preview');
  role.dispatchEvent(new doc.defaultView.MouseEvent('mouseover', { bubbles: true }));
  assert.ok(role.hasAttribute('data-camus-pointed'), 'what a click shows is marked under the pointer');
  assert.equal(clickIn(doc, role), true, 'a click on a text does what it always does');
  const person = ui.q('.el-card[data-type=columns] .el-card[data-type=person]');
  const roleField = person.querySelector('.schema-field[data-field=role]');
  assert.ok(roleField.classList.contains('place-flash'), 'the field of the role is marked');
  assert.equal(ui.doc.activeElement, roleField.querySelector('input'), 'and its input has the focus');

  // a link in the text: the field of the text, and the page stays in the preview
  const link = doc.querySelector('[data-camus-element="fields.elements.0"] a[href]');
  assert.equal(clickIn(doc, link), false, 'the link does not lead the preview away');
  const text = ui.q('.elements-editor > .el-card[data-type=text]');
  assert.ok(
    text.querySelector('.schema-field[data-field=body]').classList.contains('place-flash'),
    'its text is marked',
  );
  assert.ok(!roleField.classList.contains('place-flash'), 'one mark at a time');

  // with a key held, a click does what it always does
  const name = doc.querySelector('[data-camus-field="fields.elements.1.columns.0.elements.0.name"]');
  name.dispatchEvent(new doc.defaultView.MouseEvent('click', { bubbles: true, cancelable: true, ctrlKey: true }));
  assert.ok(!person.querySelector('.schema-field[data-field=name]').classList.contains('place-flash'));

  // while the form shows the YAML, a click leads nowhere
  ui.click(ui.byText('.tab', 'YAML'));
  await ui.waitFor(() => ui.q('textarea.yaml'), 'YAML');
  assert.equal(clickIn(doc, link), true, 'the link is a link again');
  assert.equal(ui.q('.place-flash'), null);
});

test('Whether the preview follows the form is a choice the browser remembers', async (t) => {
  const { ui } = await session(t);
  const box = () => ui.q('.preview-bar .preview-follow input[type=checkbox]');
  assert.equal(ui.text(ui.q('.preview-follow')), 'Mit dem Formular scrollen');
  assert.equal(box().checked, true, 'the preview follows at first');
  ui.check(box(), false);
  assert.equal(ui.window.localStorage.getItem('camus.preview-follow'), 'off');

  await ui.go('#/content/demo');
  await ui.waitFor(() => !ui.q('.preview-follow'), 'the editor is closed');
  await ui.go('#/edit/sites/demo/start.yaml');
  await ui.waitFor(() => box(), 'the editor again');
  assert.equal(box().checked, false, 'it remembers');

  // the settings of a site show the home page: nothing of it is in their form
  await ui.go('#/edit/sites/demo/_site.yaml');
  await ui.waitFor(() => ui.q('.site-settings'), 'the settings of the site');
  assert.equal(ui.q('.preview-follow'), null, 'nothing to follow');
  assert.equal(ui.q('iframe.preview-frame').getAttribute('src'), '/_camus/preview/demo/?camus-view=plain');
});

test('The preview draws the page as wide as a phone, a tablet or a desktop, smaller where it lacks room', async (t) => {
  const { ui } = await session(t);
  const stage = () => ui.q('.preview-stage');
  const button = (device) => ui.q(`.preview-bar .preview-devices [data-device=${device}]`);
  const pressed = () =>
    ui
      .qa('.preview-devices .segment')
      .filter((b) => b.getAttribute('aria-pressed') === 'true')
      .map((b) => b.dataset.device);
  assert.equal(ui.q('.preview-devices').getAttribute('aria-label'), 'Breite der Vorschau');
  assert.deepEqual(
    ui.qa('.preview-devices .segment').map((b) => b.getAttribute('aria-label')),
    ['Passend', 'Handy', 'Tablet', 'Desktop'],
  );
  assert.equal(button('desktop').title, 'Desktop, 1280 Pixel breit');
  assert.deepEqual(pressed(), ['fit'], 'as wide as the preview at first');
  assert.equal(stage().dataset.device, undefined);

  // the preview has room for 640 pixels: a desktop of 1280 is drawn at half its size, a phone as it is
  Object.defineProperty(stage(), 'clientWidth', { value: 640, configurable: true });
  ui.click(button('desktop'));
  assert.deepEqual(pressed(), ['desktop']);
  assert.equal(stage().dataset.device, 'desktop');
  assert.equal(stage().style.getPropertyValue('--device-width'), '1280px');
  assert.equal(stage().style.getPropertyValue('--device-scale'), '0.5');
  assert.equal(ui.window.localStorage.getItem('camus.preview-width'), 'desktop');
  ui.click(button('phone'));
  assert.equal(stage().style.getPropertyValue('--device-width'), '390px');
  assert.equal(stage().style.getPropertyValue('--device-scale'), '1', 'narrower than the room: as it is');

  // the next editor shows the page at the same width
  await ui.go('#/content/demo');
  await ui.waitFor(() => !ui.q('.preview-devices'), 'the editor is closed');
  await ui.go('#/edit/sites/demo/start.yaml');
  await ui.waitFor(() => ui.q('.preview-devices'), 'the editor again');
  assert.deepEqual(pressed(), ['phone']);
  assert.equal(stage().dataset.device, 'phone');
  ui.click(button('fit'));
  assert.equal(stage().dataset.device, undefined);
  assert.equal(stage().style.getPropertyValue('--device-width'), '');
  assert.equal(ui.window.localStorage.getItem('camus.preview-width'), 'fit');
});

test('Where the preview does not fit beside the form, it is a tab of its own beside Form and YAML', async (t) => {
  const { ui } = await session(t);
  // a window narrower than the form and the preview need side by side (app.css); jsdom knows no media queries
  let narrow = true;
  const listeners = new Set();
  ui.window.matchMedia = () => ({
    get matches() {
      return narrow;
    },
    addEventListener: (type, listener) => listeners.add(listener),
    removeEventListener: (type, listener) => listeners.delete(listener),
  });
  await ui.go('#/content/demo');
  await ui.waitFor(() => !ui.q('.elements-editor'), 'the editor is closed');
  await ui.go('#/edit/sites/demo/start.yaml');
  await ui.waitFor(() => ui.q('.elements-editor'), 'the editor again');
  const main = () => ui.q('.editor-main');
  const chosen = () => ui.qa('.editor-pane > .tabs [role=tab][aria-selected=true]').map((tab) => ui.text(tab));
  assert.deepEqual(
    ui.qa('.editor-pane > .tabs [role=tab]').map((tab) => ui.text(tab)),
    ['Formular', 'YAML', 'Vorschau'],
  );
  assert.deepEqual(chosen(), ['Formular']);
  assert.equal(ui.q('iframe.preview-frame'), null, 'the preview below the form is not loaded');

  // the tab shows the preview in place of the form, with what was changed
  ui.set(ui.q('input[aria-label=Titel]'), 'Start again');
  ui.click(ui.byText('.tab', 'Vorschau'));
  assert.deepEqual(chosen(), ['Vorschau']);
  assert.ok(main().classList.contains('on-preview'), 'the preview takes the place of the form');
  await ui.waitFor(() => /Start again/.test(previewText(ui)), 'the change in the preview');
  const doc = await previewOf(ui);

  // a click on a place in the preview leads back to the form, to that place
  const role = doc.querySelector('[data-camus-field="fields.elements.1.columns.0.elements.0.role"]');
  clickIn(doc, role);
  assert.deepEqual(chosen(), ['Formular']);
  assert.ok(!main().classList.contains('on-preview'));
  assert.ok(ui.q('.el-card[data-type=person] .schema-field[data-field=role]').classList.contains('place-flash'));
  assert.equal(ui.q('iframe.preview-frame'), null);

  // the YAML leaves the preview as well
  ui.click(ui.byText('.tab', 'Vorschau'));
  ui.click(ui.byText('.tab', 'YAML'));
  await ui.waitFor(() => ui.q('textarea.yaml'), 'YAML');
  assert.deepEqual(chosen(), ['YAML']);
  assert.ok(!main().classList.contains('on-preview'));

  // a window that grows shows the preview beside the form again
  ui.click(ui.byText('.tab', 'Vorschau'));
  narrow = false;
  for (const listener of [...listeners]) listener();
  assert.deepEqual(chosen(), ['YAML']);
  assert.ok(!main().classList.contains('on-preview'));
  assert.ok(main().classList.contains('with-preview'));
  assert.ok(ui.q('iframe.preview-frame'), 'the preview beside the form');

  // the editor gone, the window no longer tells it of its width
  await ui.go('#/content/demo');
  await ui.waitFor(() => ui.dialog() && ui.byText('.dialog footer button', 'Entwurf behalten'), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Entwurf behalten'));
  await ui.waitFor(() => !ui.q('.editor-main'), 'the editor is closed');
  for (const listener of [...listeners]) listener();
  assert.equal(listeners.size, 0);
});
