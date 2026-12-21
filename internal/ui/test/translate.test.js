'use strict';
// Translating Camus (view-translate.js): a volunteer with the role translator-<code> sees the translation alone, begins
// the pack of the language, translates text by text and sees how far it is; a text that loses a placeholder is refused
// with the reason, one somebody else changed meanwhile shows their translation. An administrator reaches the
// translation from the languages among the extensions, where a bar shows how far each language is.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { startServer, openUI } = require('./harness');

const packFile = (server, file) => {
  const where = path.join(server.dir, 'languages', 'fr', file);
  return fs.existsSync(where) ? fs.readFileSync(where, 'utf8') : '';
};

// The entry of a text in the list, found through the search.
async function findText(ui, key) {
  ui.set(ui.q('.translate-filters select'), 'all');
  ui.set(ui.q('.translate-filters input[type=search]'), key);
  return ui.waitFor(() => ui.q(`.translate-entry[data-key="${key}"]`), key);
}

test('A volunteer translates Camus into a language: the translation alone, the pack begun, text by text', async (t) => {
  const server = await startServer({ roles: ['translator-fr'] });
  const ui = await openUI(server, '#/changes');
  ui.closeAfter(t, { junk: true, server });

  await ui.waitFor(() => ui.q('.translate-languages'), 'the languages to translate');
  assert.equal(ui.window.location.hash, '#/translate', 'whoever only translates sees nothing else');
  assert.deepEqual(
    ui.qa('#nav a').map((a) => ui.text(a)),
    ['Übersetzen'],
  );
  const french = ui.q('.translate-languages li[data-language="fr"]');
  assert.match(ui.text(french), /Noch nicht begonnen/);

  ui.click(ui.q('a', french));
  await ui.waitFor(() => ui.q('.translate-start'), 'the pack to begin');
  const name = ui.q('.translate-start input');
  assert.equal(name.value, 'Français', 'the name of the language in itself');
  ui.q('.translate-start').requestSubmit();
  await ui.waitFor(() => ui.q('.translate-entry'), 'the texts');
  assert.match(packFile(server, 'language.yaml'), /name: "Français"/);
  assert.equal(ui.q('.translate-parts [aria-current=page]').dataset.part, 'editorial');
  const progress = ui.q('.translate-overall progress');
  assert.equal(progress.value, 0);

  // the texts are typed in the language and the direction of the pack, beside the English and the German
  let entry = await findText(ui, 'Changes');
  let field = ui.q('textarea', entry);
  assert.equal(field.lang, 'fr');
  assert.equal(field.dir, 'ltr');
  assert.match(ui.text(ui.q('.translate-source', entry)), /Changes.*Änderungen/);
  ui.set(field, 'Modifications');
  await ui.waitFor(() => /Gespeichert/.test(ui.text(ui.q('.translate-message', entry))), 'saved');
  assert.match(packFile(server, 'editorial.yaml'), /^"Changes": "Modifications"$/m);
  assert.equal(ui.q('.translate-overall progress').value, 1, 'how far the language is');

  // a placeholder lost is refused, with the reason
  entry = await findText(ui, '“{name}” already exists.');
  assert.match(ui.text(ui.q('.translate-source', entry)), /Beibehalten: \{name\}/);
  ui.set(ui.q('textarea', entry), 'Existe déjà.');
  await ui.waitFor(() => ui.q('.translate-message.error-msg', entry), 'the refusal');
  assert.match(ui.text(ui.q('.translate-message', entry)), /Platzhalter müssen bleiben wie im Text: \{name\}/);
  assert.equal(ui.q('textarea', entry).getAttribute('aria-invalid'), 'true');

  // a text with a number takes a form for each plural category of the language
  entry = await findText(ui, '{n} files');
  const forms = ui.qa('textarea', entry).map((form) => form.dataset.form);
  assert.ok(forms.includes('one') && forms.includes('other'), forms.join(', '));
  ui.set(ui.q('textarea[data-form=one]', entry), '{n} fichier');
  await ui.waitFor(() => ui.q('.translate-message.error-msg', entry), 'no form for the other numbers');
  ui.set(ui.q('textarea[data-form=other]', entry), '{n} fichiers');
  await ui.waitFor(() => /Gespeichert/.test(ui.text(ui.q('.translate-message', entry))), 'the forms saved');
  assert.match(
    packFile(server, 'editorial.yaml'),
    /"\{n\} files": \{"one": "\{n\} fichier", "other": "\{n\} fichiers"\}/,
  );

  // somebody else changed the text meanwhile: theirs is shown, nothing is overwritten
  const other = await server.api('PUT', '/languages/fr/texts/editorial', {
    key: 'Changes',
    text: 'Changements',
    was: 'Modifications',
  });
  assert.equal(other.status, 200);
  entry = await findText(ui, 'Changes');
  field = ui.q('textarea', entry);
  ui.set(field, 'Les modifications');
  await ui.waitFor(() => /Jemand anderes/.test(ui.text(ui.q('.translate-message', entry))), 'the conflict');
  assert.equal(field.value, 'Changements');
  assert.match(packFile(server, 'editorial.yaml'), /^"Changes": "Changements"$/m);
});

test('An administrator reaches the translation from the languages, where a bar shows how far each is', async (t) => {
  const server = await startServer();
  const ui = await openUI(server, '#/extensions');
  ui.closeAfter(t, { junk: true, server });
  const german = await ui.waitFor(() => ui.q('[data-card=languages] tr[data-language="de"]'), 'the languages');
  const bar = ui.q('[data-coverage] progress', german);
  assert.ok(bar && bar.value > 0 && bar.value === bar.max, 'German is complete');
  assert.equal(ui.q('[data-card=languages] tr[data-language="en"] [data-translate]'), null, 'English is the source');
  assert.ok(!ui.qa('#nav a').some((a) => ui.text(a) === 'Übersetzen'), 'administrators go through the extensions');

  ui.click(ui.q('[data-translate]', german));
  await ui.waitFor(() => ui.q('.translate-parts'), 'the translation of German');
  assert.equal(ui.text(ui.q('h1')), 'Camus übersetzen: Deutsch');
  assert.match(ui.text(ui.q('.translate-list')), /Jeder Text dieses Teils ist übersetzt/);
  ui.click(ui.q('.translate-parts [data-part=formats]'));
  const formats = await ui.waitFor(() => ui.q('textarea.translate-formats'), 'the formats');
  assert.match(formats.value, /Januar/);
});
