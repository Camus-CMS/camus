'use strict';
// A text a translation lacks, shown in the page as the version in the language it falls back to has it (see
// render.Env.Field and site/fallbacks.go): a dotted frame and a title say so, and what is typed there is the
// translation's own text.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

// The blog in English and German, German falling back to English; a German post without its teaser.
const SITE = 'hosts: [blog.localtest.me, 127.0.0.1]\nlanguages: [en, de]\nfallbacks: {de: [en]}\n';
const ORIGINAL =
  'type: article\ntitle: Fallbacks\nmeta: {date: "2026-12-08"}\nfields:\n  teaser: The English teaser.\n';
const FILE = 'sites/blog/de/posts/ersatzsprachen.yaml';
const TRANSLATION = 'type: article\ntitle: Ersatzsprachen\nmeta:\n  translation_of: ref:/posts/fallbacks\n';

test('A text from the language a translation falls back to is marked, and what is typed there translates it', async (t) => {
  const server = await startServer({
    files: { 'site-store/blog.yaml': SITE, 'sites/blog/posts/fallbacks.yaml': ORIGINAL, [FILE]: TRANSLATION },
  });
  const ui = await openUI(server, '', { url: '/de/posts/ersatzsprachen', ready: '.camus-bar' });
  ui.closeAfter(t, { server });
  const teaser = ui.q('[data-camus-field="fields.teaser"]');
  assert.equal(ui.text(teaser), 'The English teaser.');
  assert.equal(teaser.getAttribute('data-camus-fallback'), 'en');
  assert.equal(
    teaser.title,
    'Noch nicht übersetzt: gezeigt wie auf Englisch. Was du hier tippst, ist die Übersetzung.',
  );
  assert.equal(ui.q('[data-camus-field="title"]').getAttribute('data-camus-fallback'), null, 'its own title');

  ui.type(teaser, 'Der deutsche Teaser.');
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(() => /^Gespeichert/.test(ui.text(ui.q('.camus-bar .camus-status'))), 'saved');
  const saved = await server.api('GET', '/models/' + FILE + '?draft=1');
  assert.match(saved.json.yaml, /teaser: Der deutsche Teaser\./, 'the translation has a teaser of its own');
  assert.doesNotMatch(saved.json.yaml, /English/);
});
