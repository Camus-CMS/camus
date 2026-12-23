'use strict';
// Images edited in the real page: an image and its description belong together, so a click on the image opens a small
// form with both (inline/image.js); an image without a description of its own is chosen at once, and in a translation,
// which shows the image of its original, a click changes the description alone. The form offers what there is to
// describe the image with (inline/describe.js): the description in the media, a suggestion of the AI service and, in
// another language, a translation. The service is a fake (see fakeAI in harness.js).
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI, stagedFile } = require('./harness');

const POST = stagedFile('content/sites/blog/posts/hello-camus.yaml');
const COVER = '  image: ref:/media/cover-hello.svg\n';
const ALT = '  image_alt: Three overlapping circles on a violet gradient\n';
const page = (elements) => 'type: page\ntitle: Pictures\nfields:\n  elements:\n' + elements;

async function editPage(t, url, files = {}, opts = {}) {
  const server = await startServer({ files, ...opts });
  const ui = await openUI(server, '', { url, ready: '.camus-bar' });
  ui.closeAfter(t, { server });
  return { server, ui };
}

const field = (ui, p) => ui.q('[data-camus-field="' + p + '"]');
const form = (ui) => ui.q('.camus-overlay form.camus-settings');
const picker = (ui) => ui.q('.camus-overlay .camus-dialog.wide');
const description = (ui) => ui.q('.camus-setrow input[type=text]', form(ui));
const file = (ui) => ui.text(ui.q('.camus-imagefield small', form(ui)));
const note = (ui) => ui.q('.camus-note', form(ui));
const apply = (ui) => ui.click(ui.byText('.camus-overlay button', 'Übernehmen'));
const reloaded = (ui) => ui.waitFor(() => ui.state.navigations.length > 0, 'the page reloads');
const patches = (ui) => ui.state.responses.filter((r) => r.json && 'comments_preserved' in r.json);
const draftOf = async (server, path) => (await server.api('GET', '/models/sites/blog/' + path + '?draft=1')).json;

async function open(ui, p) {
  ui.click(await ui.waitFor(() => field(ui, p), p));
  return ui.waitFor(() => form(ui), 'the form of ' + p);
}
async function choose(ui, path) {
  await ui.waitFor(() => picker(ui) && ui.q('.camus-pick', picker(ui)), 'the media picker');
  ui.click(ui.q('.camus-pick[title="' + path + '"]', picker(ui)));
  await ui.waitFor(() => !picker(ui), 'chosen');
}

test('A click on the cover image opens one form with the image and its description', async (t) => {
  const { server, ui } = await editPage(t, '/posts/hello-camus');
  const cover = await ui.waitFor(() => field(ui, 'fields.image'), 'the cover image');
  assert.equal(cover.getAttribute('aria-haspopup'), 'dialog');
  await open(ui, 'fields.image');
  assert.equal(form(ui).getAttribute('aria-label'), '„Titelbild“ ändern');
  assert.deepEqual(
    ui.qa('.camus-setrow > label', form(ui)).map((l) => ui.text(l)),
    ['Titelbild', 'Bildbeschreibung'],
  );
  assert.match(ui.q('.camus-imagefield img', form(ui)).getAttribute('src'), /\/blog\/media\/cover-hello\.svg\?w=640$/);
  assert.equal(file(ui), 'cover-hello.svg');
  assert.equal(description(ui).value, 'Three overlapping circles on a violet gradient');
  assert.equal(description(ui).hasAttribute('spellcheck'), false, 'the browser checks the spelling');
  const button = ui.q('[data-act=pick-image]', form(ui));
  assert.equal(ui.text(button), 'Anderes Bild wählen');
  assert.equal(ui.doc.activeElement, button, 'the keyboard starts with the image');

  // the description alone: the image stays as it is written
  ui.set(description(ui), 'Three circles');
  assert.equal(note(ui).hidden, true, 'the image is the one it was');
  apply(ui);
  await reloaded(ui);
  assert.equal(
    (await draftOf(server, 'posts/hello-camus.yaml')).yaml,
    POST.replace(ALT, '  image_alt: Three circles\n'),
  );
});

test('Another image is chosen in the form, which asks whether the description still fits; both go into the draft at once', async (t) => {
  const { server, ui } = await editPage(t, '/posts/hello-camus');
  await open(ui, 'fields.image');
  ui.click(ui.q('[data-act=pick-image]', form(ui)));
  await choose(ui, '/media/cover-media.svg');
  assert.equal(file(ui), 'cover-media.svg', 'the form shows the image chosen');
  assert.match(ui.q('.camus-imagefield img', form(ui)).getAttribute('src'), /cover-media\.svg/);
  assert.equal(patches(ui).length, 0, 'nothing is sent before “Übernehmen”');
  assert.equal(note(ui).hidden, false);
  assert.match(ui.text(note(ui)), /gehört zum bisherigen Bild/);
  ui.set(description(ui), 'A player');
  assert.equal(note(ui).hidden, true, 'a new description was written for it');
  apply(ui);
  await reloaded(ui);
  assert.deepEqual(
    patches(ui).map((r) => r.status),
    [200],
    'one step, undone as one',
  );
  assert.equal(
    (await draftOf(server, 'posts/hello-camus.yaml')).yaml,
    POST.replace(COVER, '  image: ref:/media/cover-media.svg\n').replace(ALT, '  image_alt: A player\n'),
  );
});

test('An emptied description is left out, so that the one of the media holds; cancelling changes nothing', async (t) => {
  const { server, ui } = await editPage(t, '/posts/hello-camus');
  await open(ui, 'fields.image');
  ui.click(ui.q('[data-act=pick-image]', form(ui)));
  await choose(ui, '/media/cover-media.svg');
  ui.click(ui.byText('button', 'Abbrechen', form(ui)));
  assert.equal(form(ui), null);
  await ui.settle();
  assert.equal(patches(ui).length, 0);
  assert.match(ui.text(ui.q('.camus-bar')), /Keine Änderungen/);

  await open(ui, 'fields.image');
  assert.equal(file(ui), 'cover-hello.svg', 'the image of the page again');
  ui.set(description(ui), '');
  apply(ui);
  await reloaded(ui);
  assert.equal((await draftOf(server, 'posts/hello-camus.yaml')).yaml, POST.replace(ALT, ''));
});

test('An image element without an image asks for one first, then for its description', async (t) => {
  const { server, ui } = await editPage(t, '/pictures', { 'sites/blog/pictures.yaml': page('    - {type: image}\n') });
  const place = await ui.waitFor(() => field(ui, 'fields.elements.0.image'), 'the empty place');
  ui.click(place);
  await ui.waitFor(() => picker(ui), 'the media picker at once');
  ui.click(ui.byText('button', 'Abbrechen', picker(ui)));
  await ui.settle();
  assert.equal(form(ui), null, 'no image, nothing to describe');

  ui.click(place);
  await choose(ui, '/media/cover-hello.svg');
  await ui.waitFor(() => form(ui), 'the form with the image chosen');
  assert.equal(file(ui), 'cover-hello.svg');
  assert.equal(ui.doc.activeElement, description(ui), 'its description comes next');
  assert.equal(note(ui).hidden, true, 'there was none before');
  ui.set(description(ui), 'Circles');
  apply(ui);
  await reloaded(ui);
  const [element] = (await draftOf(server, 'pictures.yaml')).data.fields.elements;
  assert.deepEqual([element.image, element.alt], ['ref:/media/cover-hello.svg', 'Circles']);
});

test('An image without a description of its own is chosen at once; one put into an empty place shows after a reload', async (t) => {
  const { server, ui } = await editPage(t, '/pictures', {
    'sites/blog/pictures.yaml': page(
      '    - {type: hero, title: Full, image: "ref:/media/cover-hello.svg"}\n    - {type: hero, title: Empty}\n',
    ),
  });
  const full = await ui.waitFor(() => field(ui, 'fields.elements.0.image'), 'the image of the stage');
  ui.click(full);
  await choose(ui, '/media/cover-media.svg');
  await ui.waitFor(() => patches(ui).length === 1, 'in the draft');
  assert.equal(form(ui), null, 'nothing to describe');
  assert.equal(ui.q('img', full).getAttribute('src'), '/media/cover-media.svg', 'shown in place');
  assert.equal(ui.state.navigations.length, 0);

  ui.click(field(ui, 'fields.elements.1.image'));
  await choose(ui, '/media/cover-hello.svg');
  await reloaded(ui);
  assert.deepEqual(
    (await draftOf(server, 'pictures.yaml')).data.fields.elements.map((element) => element.image),
    ['ref:/media/cover-media.svg', 'ref:/media/cover-hello.svg'],
  );
});

test('In a translation a click on the image changes its description there; the image is that of the original', async (t) => {
  const { server, ui } = await editPage(t, '/de/posts/hello-camus');
  const original = server.read('sites/blog/posts/hello-camus.yaml');
  const place = await ui.waitFor(() => field(ui, 'fields.image_alt'), 'the image');
  assert.equal(field(ui, 'fields.image'), null);
  await ui.waitFor(() => place.getAttribute('aria-label'), 'the definition');
  assert.equal(
    place.getAttribute('aria-label'),
    '„Bildbeschreibung“ ändern: Drei überlappende Kreise auf violettem Verlauf',
  );
  await open(ui, 'fields.image_alt');
  assert.match(ui.text(form(ui)), /Das Bild selbst änderst du im Original dieser Übersetzung/);
  assert.equal(ui.q('[data-act=pick-image]', form(ui)), null);
  ui.set(description(ui), 'Drei Kreise');
  apply(ui);
  await reloaded(ui);
  const draft = (await draftOf(server, 'de/posts/hello-camus.yaml')).data;
  assert.equal(draft.fields.image_alt, 'Drei Kreise');
  assert.equal(draft.fields.image, undefined, 'the translation gets no image of its own');
  assert.equal(server.read('sites/blog/posts/hello-camus.yaml'), original);
});

// ---- What there is to describe an image with ------------------------------------------------------------------------

const site = (uses) => ({
  'site-store/blog.yaml': `hosts: [blog.localtest.me, 127.0.0.1]\nlanguages: [en, de]\nai: [${uses}]\n`,
});
const act = (ui, name) => ui.q('[data-act=' + name + ']', form(ui));
const texts = (ui) => ui.qa('.camus-offer small', form(ui)).map((el) => ui.text(el));
const offered = (ui) => ui.qa('.camus-offers button', form(ui)).map((el) => el.dataset.act);
const status = (ui) => ui.text(ui.qa('.camus-note', form(ui)).at(-1));

test('The description an image has in the media is taken over with a click, also of an image just chosen', async (t) => {
  const { server, ui } = await editPage(t, '/posts/hello-camus');
  await open(ui, 'fields.image');
  await ui.settle();
  assert.deepEqual(offered(ui), [], 'this image has none, and the site uses no AI service');
  ui.click(act(ui, 'pick-image'));
  await choose(ui, '/media/about.png');
  await ui.waitFor(() => act(ui, 'take-description'), 'the offer');
  const inMedia = 'A colored card with a soft shadow on a transparent ground';
  assert.deepEqual(texts(ui), ['In den Medien: ' + inMedia]);
  assert.equal(ui.text(act(ui, 'take-description')), 'Aus den Medien übernehmen');
  ui.click(act(ui, 'take-description'));
  assert.equal(description(ui).value, inMedia);
  assert.equal(ui.doc.activeElement, description(ui), 'to be read and changed there');
  assert.equal(note(ui).hidden, true, 'the description fits the new image');
  assert.deepEqual(offered(ui), [], 'nothing left to take over');
  ui.set(description(ui), 'A colored card');
  assert.deepEqual(offered(ui), ['take-description'], 'until it is changed');
  apply(ui);
  await reloaded(ui);
  const { fields } = (await draftOf(server, 'posts/hello-camus.yaml')).data;
  assert.deepEqual([fields.image, fields.image_alt], ['ref:/media/about.png', 'A colored card']);
});

test('The AI service suggests a description in the language of the page; waiting for it can be given up', async (t) => {
  const { server, ui } = await editPage(t, '/posts/hello-camus', site('describe'), { ai: true });
  await open(ui, 'fields.image');
  await ui.waitFor(() => act(ui, 'describe'), 'the offer');
  const before = description(ui).value;
  server.ai.hold();
  ui.click(act(ui, 'describe'));
  assert.deepEqual(offered(ui), ['stop-waiting']);
  assert.equal(status(ui), 'Der KI-Dienst arbeitet daran …');
  await ui.waitFor(() => server.ai.requests.length === 1, 'asked');
  ui.click(act(ui, 'stop-waiting'));
  await ui.waitFor(() => act(ui, 'describe'), 'the offer again');
  assert.equal(ui.doc.activeElement, act(ui, 'describe'), 'the keyboard stays where it was');
  server.ai.release();
  await ui.settle();
  assert.equal(description(ui).value, before, 'nothing changed');
  assert.equal(status(ui), '');

  ui.click(act(ui, 'describe'));
  await ui.waitFor(() => description(ui).value === 'An empty stage', 'the suggestion');
  assert.match(status(ui), /Vom KI-Dienst geschrieben/);
  assert.equal(patches(ui).length, 0, 'nothing is sent before “Übernehmen”');
  ui.set(description(ui), 'An empty stage at night');
  assert.equal(status(ui), '', 'somebody looked at it');
  apply(ui);
  await reloaded(ui);
  assert.equal((await draftOf(server, 'posts/hello-camus.yaml')).data.fields.image_alt, 'An empty stage at night');
});

test('An answer that comes after another image was chosen, or the form was closed, is dropped', async (t) => {
  const { server, ui } = await editPage(t, '/posts/hello-camus', site('describe'), { ai: true });
  await open(ui, 'fields.image');
  await ui.waitFor(() => act(ui, 'describe'), 'the offer');
  const before = description(ui).value;
  server.ai.hold();
  ui.click(act(ui, 'describe'));
  await ui.waitFor(() => server.ai.requests.length === 1, 'asked');
  ui.click(act(ui, 'pick-image'));
  await choose(ui, '/media/about.png');
  await ui.waitFor(() => act(ui, 'take-description') && act(ui, 'describe'), 'the offers for the other image');
  server.ai.release();
  await ui.settle();
  assert.equal(description(ui).value, before);
  assert.deepEqual(offered(ui), ['take-description', 'describe']);

  server.ai.hold();
  ui.click(act(ui, 'describe'));
  await ui.waitFor(() => server.ai.requests.length === 2, 'asked again');
  ui.click(ui.byText('button', 'Abbrechen', form(ui)));
  server.ai.release();
  await ui.settle();
  assert.equal(form(ui), null);
  assert.equal(ui.q('.camus-toast.error'), null, 'and nothing went wrong');
});

test('A translation offers the description of its original, translated by the AI service', async (t) => {
  const { server, ui } = await editPage(t, '/de/posts/hello-camus', site('translate, describe'), { ai: true });
  await open(ui, 'fields.image_alt');
  await ui.waitFor(() => act(ui, 'translate-description'), 'the offers');
  assert.deepEqual(offered(ui), ['translate-description', 'describe']);
  assert.deepEqual(texts(ui), ['Im Original: Three overlapping circles on a violet gradient']);
  assert.equal(ui.q('.camus-offer q', form(ui)).getAttribute('lang'), 'en');
  ui.click(act(ui, 'translate-description'));
  await ui.waitFor(() => description(ui).value.startsWith('EN '), 'the translation');
  assert.equal(description(ui).value, 'EN Three overlapping circles on a violet gradient');
  assert.match(server.ai.requests[0].messages[0].content, /from English into German/);
  apply(ui);
  await reloaded(ui);
  const { fields } = (await draftOf(server, 'de/posts/hello-camus.yaml')).data;
  assert.equal(fields.image_alt, 'EN Three overlapping circles on a violet gradient');
});

test('An image of the library is described with what the library says and with the AI service it uses', async (t) => {
  const elements = page('    - {type: image, image: "lib:/media/camus-zeichen.svg"}\n');
  const files = { ...site(''), 'sites/blog/pictures.yaml': elements };
  const { server, ui } = await editPage(t, '/pictures', files, { ai: { library: ['describe'] } });
  await open(ui, 'fields.elements.0.image');
  await ui.waitFor(() => act(ui, 'describe'), 'the offers');
  assert.deepEqual(offered(ui), ['take-description', 'describe']);
  assert.match(texts(ui)[0], /^In den Medien: A terracotta ball/);
  ui.click(act(ui, 'describe'));
  await ui.waitFor(() => description(ui).value === 'An empty stage', 'the suggestion');
  const asked = JSON.stringify(server.ai.requests[0].messages[1].content);
  assert.match(asked, /camus-zeichen\.svg; caption: The mark of Camus, from the library; credit: Graphic: Camus/);
});

test('In another language the media offer their description in it, or else the one there is to translate', async (t) => {
  const { ui } = await editPage(
    t,
    '/de/bilder',
    {
      ...site('translate'),
      'sites/blog/de/bilder.yaml': page(
        '    - {type: image, image: "ref:/media/about.png"}\n    - {type: image, image: "ref:/media/cover-hello.svg"}\n',
      ),
      'sites/blog/media/_meta/cover-hello.svg.yaml': 'alt: Three circles\n',
    },
    { ai: true },
  );
  await open(ui, 'fields.elements.0.image');
  await ui.waitFor(() => act(ui, 'take-description'), 'the description in German');
  assert.deepEqual(offered(ui), ['take-description']);
  assert.deepEqual(texts(ui), ['In den Medien: Farbige Karte mit weichem Schatten auf transparentem Grund']);
  ui.click(ui.byText('button', 'Abbrechen', form(ui)));

  await open(ui, 'fields.elements.1.image');
  await ui.waitFor(() => act(ui, 'translate-description'), 'the description in English');
  assert.deepEqual(offered(ui), ['translate-description']);
  assert.deepEqual(texts(ui), ['In den Medien: Three circles']);
  ui.click(act(ui, 'translate-description'));
  await ui.waitFor(() => description(ui).value === 'EN Three circles', 'the translation');
});
