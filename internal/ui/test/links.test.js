'use strict';
// Links with a text of their own and anchors in running text: in the block editor in the page and above the text field
// of the form. The page shows what the server renders (Go: inline and render.resolveTextLinks), the editor writes it
// back in the block syntax.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const POST = `type: article
title: Verweise
fields:
  body: |
    ## Oben {#oben}

    Lies [Hallo Camus](ref:/posts/hello-camus), die [Tickets](https://tickets.example/t){target=_blank}, [weg](ref:/posts/fehlt) und [nach oben](#oben).

    Ein Absatz zum Verlinken.
`;

async function editPage(t, files, url) {
  const server = await startServer({ files });
  const ui = await openUI(server, '', { url, ready: '.camus-bar' });
  ui.doc.addEventListener('camus:saved', (e) => e.preventDefault()); // jsdom cannot reload the page
  ui.closeAfter(t, { server });
  return { server, ui };
}
// The text of an element with its links and anchors: "Lies [Hallo Camus → ref:/posts/hello-camus] …", "{#oben}" for an
// anchor.
function linked(el) {
  let out = '';
  for (const child of el.childNodes) {
    if (child.nodeType === 3) out += child.nodeValue;
    else if (child.nodeName === 'A' && child.dataset.camusHref)
      out +=
        '[' +
        child.textContent +
        ' → ' +
        child.dataset.camusHref +
        (child.target === '_blank' ? ' ↗' : '') +
        (child.hasAttribute('data-camus-broken') ? ' ✗' : '') +
        ']';
    else out += linked(child);
  }
  return out + (el.dataset && el.dataset.camusAnchor ? ' {#' + el.dataset.camusAnchor + '}' : '');
}
const blocks = (ui) => ui.qa('.camus-blocks > [data-camus-block]').map(linked);
const tool = (ui, act) => ui.q('.camus-tools button[data-act="' + act + '"]');
const dialog = (ui) => ui.q('.camus-overlay form');
const save = async (ui) => {
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(() => /^Gespeichert/.test(ui.text(ui.q('.camus-bar .camus-status'))), 'saved');
};
const body = (server) => server.read('sites/blog/posts/verweise.yaml').split(/body: \|-?\n/)[1];

test('In the page the links and anchors read back as written: a page, a new tab, a page that is gone, an anchor', async (t) => {
  const { ui } = await editPage(t, { 'sites/blog/posts/verweise.yaml': POST }, '/posts/verweise');
  assert.deepEqual(blocks(ui), [
    'Oben {#oben}',
    'Lies [Hallo Camus → ref:/posts/hello-camus], die [Tickets → https://tickets.example/t ↗], [weg → ref:/posts/fehlt ✗] und [nach oben → #oben].',
    'Ein Absatz zum Verlinken.',
  ]);
  assert.equal(
    ui.q('.camus-blocks a[data-camus-href="ref:/posts/hello-camus"]').getAttribute('href'),
    '/posts/hello-camus',
    'the address the page made of the reference',
  );
  assert.match(ui.text(ui.q('.camus-bar')), /Keine Änderungen/, 'the editor writes the text back as it was');
});

test('In the page: an anchor the theme made from the text of a heading (data-camus-auto-id) is none of the text, and saving does not write it', async (t) => {
  const DOC =
    'type: doc\ntitle: Doku\nfields:\n  body: |\n    ## Erster Teil\n\n    Text.\n\n    ## Zweiter Teil {#zwei}\n\n    Mehr.\n';
  const { server, ui } = await editPage(
    t,
    {
      'sites/blog/_site.yaml': 'type: site\ntitle: blog\nfields:\n  theme: manual\n  extensions: [docs]\n',
      'sites/blog/doku.yaml': DOC,
    },
    '/doku',
  );
  assert.deepEqual(blocks(ui), ['Erster Teil', 'Text.', 'Zweiter Teil {#zwei}', 'Mehr.']);
  ui.type(ui.qa('.camus-blocks > p').at(-1), 'Mehr Text.');
  await save(ui);
  assert.equal(
    server.read('sites/blog/doku.yaml').split(/body: \|-?\n/)[1],
    '    ## Erster Teil\n\n    Text.\n\n    ## Zweiter Teil {#zwei}\n\n    Mehr Text.\n',
  );
});

test('In the page: Link makes the selection a link, changes the link at the caret or takes it away; # gives a block an anchor', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/verweise.yaml': POST }, '/posts/verweise');
  const last = () => ui.qa('.camus-blocks > p').at(-1);
  last().focus();
  ui.select(last(), 4, 10); // "Absatz"
  ui.click(tool(ui, 'link'));
  assert.equal(ui.text(dialog(ui).querySelector('strong')), 'Link einfügen');
  // not a target: the dialog says so and stays
  ui.set(dialog(ui).querySelector('#camus-link-target'), 'javascript:alert(1)');
  dialog(ui).dispatchEvent(new ui.window.Event('submit', { cancelable: true }));
  await ui.waitFor(() => !dialog(ui).querySelector('.camus-problem').hidden, 'the problem');
  assert.match(ui.text(dialog(ui).querySelector('.camus-problem')), /kein Linkziel/);
  // a page of the site, typed as its address, in a new tab
  ui.set(dialog(ui).querySelector('#camus-link-target'), '/posts/hello-camus');
  ui.check(dialog(ui).querySelector('input[type=checkbox]'), true);
  dialog(ui).dispatchEvent(new ui.window.Event('submit', { cancelable: true }));
  await ui.waitFor(() => !dialog(ui), 'the dialog closes');
  assert.equal(linked(last()), 'Ein [Absatz → ref:/posts/hello-camus ↗] zum Verlinken.');
  assert.equal(tool(ui, 'link').getAttribute('aria-pressed'), 'true');

  // the caret in a link: Ctrl+K changes it (no new tab now), then takes it away
  ui.select(last(), 6, 6);
  ui.key(last(), 'k', { ctrlKey: true });
  assert.equal(ui.text(dialog(ui).querySelector('strong')), 'Link ändern');
  assert.equal(dialog(ui).querySelector('#camus-link-target').value, 'ref:/posts/hello-camus');
  // "Seite wählen" chooses the page as a reference of the page does; the dialog of the link waits behind it
  ui.set(dialog(ui).querySelector('#camus-link-target'), '');
  ui.click(dialog(ui).querySelector('button[data-act=choose-page]'));
  await ui.waitFor(() => ui.q('.camus-pageitem'), 'the choice of a page');
  assert.equal(dialog(ui).closest('.camus-overlay').hidden, true);
  ui.set(ui.q('.camus-overlay:not([hidden]) input[type=search]'), 'Hello Camus');
  const hello = () => ui.qa('.camus-pageitem').find((b) => ui.text(b.querySelector('small')) === '/posts/hello-camus');
  await ui.waitFor(hello, 'the page found');
  ui.click(hello());
  await ui.waitFor(() => !dialog(ui).closest('.camus-overlay').hidden, 'the dialog of the link again');
  assert.equal(dialog(ui).querySelector('#camus-link-target').value, 'ref:/posts/hello-camus');
  ui.check(dialog(ui).querySelector('input[type=checkbox]'), false);
  dialog(ui).dispatchEvent(new ui.window.Event('submit', { cancelable: true }));
  await ui.waitFor(() => !dialog(ui), 'the dialog closes');
  assert.equal(linked(last()), 'Ein [Absatz → ref:/posts/hello-camus] zum Verlinken.');
  ui.select(last(), 5, 5);
  ui.click(tool(ui, 'link'));
  ui.click(dialog(ui).querySelector('button[data-act=unlink]'));
  assert.equal(linked(last()), 'Ein Absatz zum Verlinken.');

  // an anchor for the paragraph, named after its text; one the page has already is refused
  ui.click(tool(ui, 'anchor'));
  assert.equal(dialog(ui).querySelector('#camus-anchor-name').value, 'ein-absatz-zum-verlinken');
  ui.set(dialog(ui).querySelector('#camus-anchor-name'), 'oben');
  dialog(ui).dispatchEvent(new ui.window.Event('submit', { cancelable: true }));
  assert.match(ui.text(dialog(ui).querySelector('.camus-problem')), /schon eine Sprungmarke „oben“/);
  ui.set(dialog(ui).querySelector('#camus-anchor-name'), 'unten');
  dialog(ui).dispatchEvent(new ui.window.Event('submit', { cancelable: true }));
  assert.equal(linked(last()), 'Ein Absatz zum Verlinken. {#unten}');

  // a caret with nothing selected: a link to an anchor of the page, with the text of its block
  ui.select(last(), 0, 0);
  ui.key(last(), 'k', { metaKey: true });
  ui.set(dialog(ui).querySelector('#camus-link-target'), 'oben'); // the name of an anchor of this page
  dialog(ui).dispatchEvent(new ui.window.Event('submit', { cancelable: true }));
  await ui.waitFor(() => !dialog(ui), 'the dialog closes');
  assert.equal(linked(last()), '[Oben → #oben]Ein Absatz zum Verlinken. {#unten}');

  // Enter keeps the anchor at the first part, the marks of a link stay through a split
  await save(ui);
  assert.match(body(server), /\n {4}\[Oben\]\(#oben\)Ein Absatz zum Verlinken\. \{#unten\}\n/, body(server));
  const html = await (await fetch(server.base + '/_camus/preview/blog/posts/verweise?camus-view=plain')).text();
  assert.match(html, /<p id="unten"><a href="#oben">Oben<\/a>Ein Absatz zum Verlinken\.<\/p>/);
  assert.match(html, /<h2 id="oben">Oben<\/h2>/);
});

test('In the page an anchor stays with its block through converting and splitting, and pasted text keeps links and anchors', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/verweise.yaml': POST }, '/posts/verweise');
  const h2 = ui.q('.camus-blocks > h2');
  h2.focus();
  ui.click(ui.qa('.camus-tools button').find((b) => b.title === 'Unterüberschrift'));
  assert.equal(linked(ui.q('.camus-blocks > h3')), 'Oben {#oben}');
  const h3 = ui.q('.camus-blocks > h3');
  ui.select(h3, 2, 2);
  ui.key(h3, 'Enter');
  assert.deepEqual(blocks(ui).slice(0, 2), ['Ob {#oben}', 'en']);
  const p = ui.qa('.camus-blocks > p').at(-1);
  ui.select(p, p.textContent.length, p.textContent.length);
  ui.paste(p, 'Mehr bei [Camus](ref:/posts/hello-camus){target=_blank}\n\n## Ende {#ende}');
  assert.deepEqual(blocks(ui).slice(-2), ['Mehr bei [Camus → ref:/posts/hello-camus ↗]', 'Ende {#ende}']);
  await save(ui);
  assert.match(body(server), /### Ob \{#oben\}\n\n {4}en\n/);
  assert.match(
    body(server),
    /Mehr bei \[Camus\]\(ref:\/posts\/hello-camus\)\{target=_blank\}\n\n {4}## Ende \{#ende\}\n/,
  );
});

// ---- The form -------------------------------------------------------------------------------------------------------

test('In the form running text has the links and anchors of the page: a target typed or a page chosen by folder, a new tab, an anchor', async (t) => {
  const server = await startServer();
  const ui = await openUI(server, '#/edit/sites/blog/posts/hello-camus.yaml');
  ui.closeAfter(t, { server });
  await ui.waitFor(() => ui.q('[data-view=edit] .block-field#sf-body > p'), 'the form');
  const first = () => ui.q('#sf-body > p');
  const second = () => ui.qa('#sf-body > p')[1];
  const at = (el, text, offset = 0) => el.textContent.indexOf(text) + offset;
  const submit = () => dialog(ui).dispatchEvent(new ui.window.Event('submit', { cancelable: true }));
  const draft = async () =>
    ((await server.api('GET', '/models/sites/blog/posts/hello-camus.yaml?draft=1')).json || {}).yaml || '';

  // a web address typed, in a new tab
  first().focus();
  ui.select(first(), at(first(), 'simple'), at(first(), 'simple', 6));
  ui.click(tool(ui, 'link'));
  assert.equal(ui.text(dialog(ui).querySelector('strong')), 'Link einfügen');
  ui.set(dialog(ui).querySelector('#camus-link-target'), 'www.example.org');
  ui.check(dialog(ui).querySelector('input[type=checkbox]'), true);
  submit();
  await ui.waitFor(() => !dialog(ui), 'the dialog closes');
  assert.match(linked(first()), /a \[simple → https:\/\/www\.example\.org ↗\] idea/);

  // the caret in the link: a page chosen by folder and with the search, no new tab
  ui.select(first(), at(first(), 'simple', 3), at(first(), 'simple', 3));
  ui.key(first(), 'k', { ctrlKey: true });
  assert.equal(ui.text(dialog(ui).querySelector('strong')), 'Link ändern');
  ui.click(dialog(ui).querySelector('button[data-act=choose-page]'));
  await ui.waitFor(() => ui.qa('.dialog .picker-item').length > 0, 'the choice of a page');
  assert.ok(ui.q('.camus-overlay').hidden, 'the dialog of the link waits behind it');
  // the blog has more pages than the list shows at once: the search finds the post
  ui.set(ui.q('.dialog input[type=search]'), 'Themes without fear');
  await ui.waitFor(() => ui.qa('.picker-item').some((b) => /Themes without fear/.test(ui.text(b))), 'the post found');
  ui.click(ui.qa('.picker-item').find((b) => /Themes without fear/.test(ui.text(b))));
  await ui.waitFor(
    () => dialog(ui) && dialog(ui).querySelector('#camus-link-target').value === 'ref:/posts/themes-without-fear',
    'the page chosen',
  );
  assert.equal(ui.q('.camus-overlay').hidden, false);
  ui.check(dialog(ui).querySelector('input[type=checkbox]'), false);
  submit();
  await ui.waitFor(() => !dialog(ui), 'the dialog closes');

  // an anchor for the second paragraph, and a link to it from the first
  second().focus();
  ui.click(tool(ui, 'anchor'));
  ui.set(dialog(ui).querySelector('#camus-anchor-name'), 'views');
  submit();
  assert.equal(second().dataset.camusAnchor, 'views');
  first().focus();
  ui.select(first(), 0, 5);
  ui.click(tool(ui, 'link'));
  ui.set(dialog(ui).querySelector('#camus-link-target'), 'views'); // the name of an anchor of the page
  submit();
  await ui.waitFor(() => !dialog(ui), 'the dialog closes');
  await ui.waitFor(async () => {
    const yaml = await draft();
    return (
      /\n {4}\[Camus\]\(#views\) starts with a \[simple\]\(ref:\/posts\/themes-without-fear\) idea/.test(yaml) &&
      /it only delivers content\. \{#views\}\n/.test(yaml)
    );
  }, 'the links and the anchor in the draft');
});
