'use strict';
// The marks of running text (bold, italic, struck through, code): in the block editor in the page and above the text
// field of the form. The page shows what the server renders (Go: the template function inline), the editor writes it
// back in the block syntax.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const POST = `type: article
title: Marken
fields:
  body: |
    Ein **fetter** Satz mit _kursivem_ Wort, ~~alt~~ und \`code\`, von Künstler*innen.

    ## Titel mit _Werk_

    - **eins:** erstes
    - zwei
`;

const PLAIN = `type: article
title: Schlicht
fields:
  body: |
    Erster Absatz mit etwas Text.

    Zweiter Absatz.
`;

async function editPage(t, files, url) {
  const server = await startServer({ files });
  const ui = await openUI(server, '', { url, ready: '.camus-bar' });
  ui.doc.addEventListener('camus:saved', (e) => e.preventDefault()); // jsdom cannot reload the page
  ui.closeAfter(t, { server });
  return { server, ui };
}

// The text of an element with its marks: "Ein [b:fetter] Satz" (b, i, s, code, mark, sup, sub, link=…, style=…,
// lang=…; nested ones joined: [b+i:…]); a line break is "\n".
function marked(el) {
  const TAG = { STRONG: 'b', EM: 'i', S: 's', CODE: 'code', MARK: 'mark', SUP: 'sup', SUB: 'sub' };
  const styled = (node) => {
    const m = /(?:^|\s)style-([\w-]+)/.exec(node.getAttribute('class') || '');
    const lang = node.getAttribute('lang');
    return (m ? ['style=' + m[1]] : []).concat(lang ? ['lang=' + lang] : []);
  };
  const parts = [];
  const add = (text, marks) => {
    const key = marks.join('+');
    const last = parts[parts.length - 1];
    if (last && last.key === key) last.text += text;
    else parts.push({ key, text });
  };
  (function walk(node, marks) {
    for (const child of node.childNodes) {
      if (child.nodeType === 3) add(child.nodeValue, marks);
      else if (child.nodeName === 'BR') {
        if (!child.hasAttribute('data-camus-filler')) add('\n', marks);
      } else if (child.nodeType === 1 && child.nodeName === 'A' && child.dataset.camusHref)
        walk(
          child,
          [
            ...marks,
            'link=' + child.dataset.camusHref + (child.target === '_blank' ? '!' : ''),
            ...styled(child),
          ].sort(),
        );
      // (an emphasis inside another, _a *b* c_, is one: the runs of the editor have no other)
      else if (child.nodeType === 1)
        walk(
          child,
          [...new Set([...marks, ...(TAG[child.nodeName] ? [TAG[child.nodeName]] : []), ...styled(child)])].sort(),
        );
    }
  })(el, []);
  return parts
    .filter((p) => p.text)
    .map((p) => (p.key ? '[' + p.key + ':' + p.text + ']' : p.text))
    .join('');
}
const blocksOf = (ui) =>
  ui
    .qa('.camus-blocks > [data-camus-block]')
    .map((b) => (b.querySelector('[data-camus-item]') ? ui.qa('[data-camus-item]', b).map(marked) : marked(b)));
// as the server renders the page, independent of the editor
async function rendered(server, path) {
  const html = await (await fetch(server.base + '/_camus/preview/blog' + path)).text();
  const { JSDOM } = require('jsdom');
  return [...new JSDOM(html).window.document.querySelectorAll('.prose > *')].map((b) =>
    b.tagName === 'UL' || b.tagName === 'OL' ? [...b.querySelectorAll('li')].map(marked) : marked(b),
  );
}
const tool = (ui, title) => ui.qa('.camus-tools button').find((b) => b.getAttribute('aria-label') === title);
const save = async (ui) => {
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(() => /^Gespeichert/.test(ui.text(ui.q('.camus-bar .camus-status'))), 'saved');
};

test('In the page the blocks show the marks the server renders, and reading them back changes nothing', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/marken.yaml': POST }, '/posts/marken');
  const expected = [
    'Ein [b:fetter] Satz mit [i:kursivem] Wort, [s:alt] und [code:code], von Künstler*innen.',
    'Titel mit [i:Werk]',
    ['[b:eins:] erstes', 'zwei'],
  ];
  assert.deepEqual(blocksOf(ui), expected);
  assert.deepEqual(await rendered(server, '/posts/marken'), expected, 'the server renders the same');
  assert.match(ui.text(ui.q('.camus-bar')), /Keine Änderungen/, 'the editor writes the text back as it was');
  // the toolbar of a block has the marks, pressed where the caret is
  const p = ui.q('.camus-blocks > p');
  p.focus();
  ui.select(p, 6, 6); // in "fetter"
  assert.equal(tool(ui, 'Fett').getAttribute('aria-pressed'), 'true');
  assert.equal(tool(ui, 'Kursiv').getAttribute('aria-pressed'), 'false');
  assert.match(tool(ui, 'Fett').title, /^Fett \((Strg\+B|⌘B)\)$/);
  assert.match(tool(ui, 'Durchgestrichen').title, /^Durchgestrichen \((Strg\+Umschalt\+X|⌘⇧X)\)$/);
});

test('In the page: the buttons and the keys mark a selection or the word at the caret; the marks stay through Enter, Backspace and converting', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/schlicht.yaml': PLAIN }, '/posts/schlicht');
  const first = () => ui.q('.camus-blocks > p');
  first().focus();
  // a selection: "Absatz"
  ui.select(first(), 7, 13);
  ui.click(tool(ui, 'Fett'));
  assert.equal(marked(first()), 'Erster [b:Absatz] mit etwas Text.');
  assert.equal(tool(ui, 'Fett').getAttribute('aria-pressed'), 'true');
  // a caret inside a word: the word (Ctrl+I)
  ui.select(first(), 20, 20);
  ui.key(first(), 'i', { ctrlKey: true });
  assert.equal(marked(first()), 'Erster [b:Absatz] mit [i:etwas] Text.');
  // a selection inside a word takes the whole word (Ctrl+Shift+X); code too (Ctrl+E)
  ui.select(first(), 24, 26);
  ui.key(first(), 'X', { ctrlKey: true, shiftKey: true });
  ui.select(first(), 0, 3);
  ui.key(first(), 'e', { metaKey: true });
  assert.equal(marked(first()), '[code:Erster] [b:Absatz] mit [i:etwas] [s:Text].');
  // the same again takes the mark away
  ui.select(first(), 0, 6);
  ui.click(tool(ui, 'Code'));
  assert.equal(marked(first()), 'Erster [b:Absatz] mit [i:etwas] [s:Text].');

  // Enter splits with the marks, Backspace joins with them
  ui.select(first(), 14, 14); // after "Absatz "
  ui.key(first(), 'Enter');
  assert.deepEqual(blocksOf(ui).slice(0, 2), ['Erster [b:Absatz] ', 'mit [i:etwas] [s:Text].']);
  const second = ui.qa('.camus-blocks > p')[1];
  ui.select(second, 0, 0);
  ui.key(second, 'Backspace');
  assert.deepEqual(blocksOf(ui).slice(0, 2), ['Erster [b:Absatz] mit [i:etwas] [s:Text].', 'Zweiter Absatz.']);
  // converting keeps them
  first().focus();
  ui.click(ui.qa('.camus-tools button').find((b) => b.title === 'Überschrift'));
  assert.equal(
    ui.q('.camus-blocks > h2') && marked(ui.q('.camus-blocks > h2')),
    'Erster [b:Absatz] mit [i:etwas] [s:Text].',
  );

  // a caret outside a word: the mark waits for what is typed there
  const last = ui.qa('.camus-blocks > p').at(-1);
  last.focus();
  ui.select(last, 0, 0);
  ui.key(last, 'b', { ctrlKey: true });
  assert.equal(tool(ui, 'Fett').getAttribute('aria-pressed'), 'true', 'the button shows the waiting mark');
  const typing = new ui.window.InputEvent('beforeinput', {
    inputType: 'insertText',
    data: 'Neu: ',
    bubbles: true,
    cancelable: true,
  });
  last.dispatchEvent(typing);
  assert.ok(typing.defaultPrevented);
  assert.equal(marked(last), '[b:Neu: ]Zweiter Absatz.');

  await save(ui);
  const body = server.read('sites/blog/posts/schlicht.yaml');
  assert.match(
    body,
    /\n {4}## Erster \*\*Absatz\*\* mit _etwas_ ~~Text~~\.\n\n {4}\*\*Neu:\*\* Zweiter Absatz\.\n/,
    body,
  );
  assert.deepEqual(
    await rendered(server, '/posts/schlicht'),
    ['Erster [b:Absatz] mit [i:etwas] [s:Text].', '[b:Neu:] Zweiter Absatz.'],
    'the server renders what the editor showed',
  );
});

test('In the page: a mark cannot end inside a word, so it takes the word; literal stars stay text', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/schlicht.yaml': PLAIN }, '/posts/schlicht');
  const first = () => ui.q('.camus-blocks > p');
  first().focus();
  // typed: a star in a word, one alone, a backslash; a bold word followed by letters (as a browser leaves it after
  // typing at its end)
  first().textContent = '';
  first().append(
    'Künstler*innen, 5 * 3 und ',
    Object.assign(ui.doc.createElement('strong'), { textContent: 'fett' }),
    'er \\ Ende*',
  );
  first().dispatchEvent(new ui.window.Event('input', { bubbles: true }));
  first().dispatchEvent(new ui.window.Event('blur'));
  assert.equal(
    marked(first()),
    'Künstler*innen, 5 * 3 und [b:fetter] \\ Ende*',
    'leaving the text shows the mark as it is saved',
  );
  await save(ui);
  assert.match(
    server.read('sites/blog/posts/schlicht.yaml'),
    /\n {4}Künstler\*innen, 5 \* 3 und \*\*fetter\*\* \\ Ende\\\*\n/,
  );
  assert.deepEqual((await rendered(server, '/posts/schlicht'))[0], 'Künstler*innen, 5 * 3 und [b:fetter] \\ Ende*');
});

test('In the page: a no-break space typed on purpose stays one, one a browser put there for a typed space does not; a zero-width space and a soft hyphen stay', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/schlicht.yaml': PLAIN }, '/posts/schlicht');
  const NB = '\u00a0';
  const title = ui.q('[data-camus-field="title"]');
  title.focus();
  ui.type(title, 'Bis 10' + NB + 'km, ' + NB + 'nicht' + NB);
  // a block: one between two words, one before a bold word, and those a browser leaves (next to a space, at the end)
  const first = () => ui.q('.camus-blocks > p');
  first().focus();
  first().textContent = '';
  first().append(
    'Seite' + NB + '5 und S.' + NB,
    Object.assign(ui.doc.createElement('strong'), { textContent: 'fett' }),
    ', a ' + NB + 'b Donau\u00adschiff x\u200by' + NB,
  );
  first().dispatchEvent(new ui.window.Event('input', { bubbles: true }));
  first().dispatchEvent(new ui.window.Event('blur'));
  await save(ui);
  const file = server.read('sites/blog/posts/schlicht.yaml');
  assert.match(file, new RegExp('\\ntitle: Bis 10' + NB + 'km, nicht\\n'));
  assert.match(
    file,
    new RegExp('\\n {4}Seite' + NB + '5 und S\\.' + NB + '\\*\\*fett\\*\\*, a b Donau\u00adschiff x\u200by\\n'),
  );
  assert.deepEqual(
    (await rendered(server, '/posts/schlicht'))[0],
    'Seite' + NB + '5 und S.' + NB + '[b:fett], a b Donau\u00adschiff x\u200by',
  );
});

test('In the page: pasted text in the block syntax keeps its marks, and stays text', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/schlicht.yaml': PLAIN }, '/posts/schlicht');
  const p = ui.qa('.camus-blocks > p')[1];
  p.focus();
  ui.select(p, 0, 7); // "Zweiter", replaced
  ui.paste(p, 'Ein **neuer** <b>Text</b>:');
  assert.equal(marked(p), 'Ein [b:neuer] <b>Text</b>: Absatz.');
  assert.equal(ui.q('.camus-blocks b'), null, 'no HTML');
  const last = ui.qa('.camus-blocks > p')[1];
  ui.select(last, last.textContent.length, last.textContent.length);
  ui.paste(last, '_eins_\n\n## Mit `code`');
  assert.deepEqual(blocksOf(ui).slice(1), ['Ein [b:neuer] <b>Text</b>: Absatz.', '[i:eins]', 'Mit [code:code]']);
  await save(ui);
  assert.deepEqual((await rendered(server, '/posts/schlicht')).slice(1), [
    'Ein [b:neuer] <b>Text</b>: Absatz.',
    '[i:eins]',
    'Mit [code:code]',
  ]);
});

// Random texts with random marks and links, as the editor writes them (js/markup.js), rendered by the server (Go): both
// read the notation alike, and it gives back what the editor had (only the marks of a space may differ, which nobody
// sees).
test('The notation of the marks: what the editor writes, the server renders as the editor had it', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/schlicht.yaml': PLAIN }, '/posts/schlicht');
  const markup = ui.window.Camus.markup;
  let seed = 42;
  const rnd = () => {
    seed = (seed * 1103515245 + 12345) & 0x7fffffff;
    return seed / 0x7fffffff;
  };
  const pick = (a) => a[Math.floor(rnd() * a.length)];
  const ALPHA = [
    'a',
    'b',
    'ä',
    'Z',
    '1',
    ' ',
    ' ',
    '.',
    ',',
    '*',
    '_',
    '~',
    '`',
    '^',
    '=',
    '\n',
    '\\',
    '\u00a0',
    '#',
    '(',
    ')',
    '[',
    ']',
    '{',
    '<',
    '&',
    '𝔄',
  ];
  const LINKS = [
    null,
    null,
    null,
    { href: '#a', blank: false },
    { href: 'https://x.example/a_(b)', blank: true },
    { href: 'ref:/posts/hello-camus', blank: false },
  ];
  const STYLES = ['', '', '', '', 'accent', 'large'];
  const LANGS = ['', '', '', '', '', 'fr', 'pt-BR'];
  const BITS = {
    b: markup.STRONG,
    i: markup.EM,
    s: markup.STRIKE,
    code: markup.CODE,
    mark: markup.HIGHLIGHT,
    sup: markup.SUP,
    sub: markup.SUB,
  };
  const show = (runs) =>
    runs
      .map((run) => {
        const key = Object.keys(BITS)
          .filter((k) => run.m & BITS[k])
          .concat(run.a ? ['link=' + run.a.href + (run.a.blank ? '!' : '')] : [])
          .concat(run.s ? ['style=' + run.s] : [])
          .concat(run.l ? ['lang=' + run.l] : [])
          .sort()
          .join('+');
        return key ? '[' + key + ':' + run.t + ']' : run.t;
      })
      .join('');
  const noSpaces = (runs) =>
    markup.concat(
      runs.flatMap((r) =>
        r.t.split(/(\s+)/).map((t) => (/^\s+$/.test(t) ? { t, m: 0 } : markup.run(t, r.m, r.a, r.s, r.l))),
      ),
    );
  const MARKS = [0, 0, 1, 2, 4, 8, 3, 5, 9, 10, 15, 16, 32, 64, 17, 33, 66, 96, 40, 127];
  const cases = [];
  for (let i = 0; i < 600; i++) {
    const runs = [];
    for (let k = 1 + Math.floor(rnd() * 5); k > 0; k--) {
      let text = '';
      for (let j = 1 + Math.floor(rnd() * 6); j > 0; j--) text += pick(ALPHA);
      runs.push(markup.run(text, pick(MARKS), pick(LINKS), pick(STYLES), pick(LANGS)));
    }
    const written = markup.toMarkup(runs);
    assert.equal(
      show(noSpaces(markup.parse(markup.toMarkup(markup.parse(written))))),
      show(noSpaces(markup.parse(written))),
      'written again it means the same: ' + written,
    );
    const md = ('x ' + written).trim(); // never begins like a heading, a quote or a list
    const back = markup.parse(md);
    assert.equal(
      show(noSpaces(back)).trim(),
      show(noSpaces(markup.concat([{ t: 'x ', m: 0 }], markup.normalize(runs)))).trim(),
      'the marks the editor had: ' + md,
    );
    cases.push({ md, want: show(back) });
  }
  // Marks inside each other, deeper than either looks for them (64 searches): both stop alike. Much deeper, the search
  // went as deep as the text was long, until the stack ran out (in Go at a megabyte, in the browser far sooner).
  for (const n of [30, 33, 60, 70, 100]) {
    const md = 'x ' + '*_'.repeat(n) + 'y' + '_*'.repeat(n) + ' **~~'.repeat(n) + 'z' + '~~**'.repeat(n);
    cases.push({ md, want: show(markup.parse(md)) });
  }
  assert.ok(markup.parse('*_'.repeat(100_000)).length > 0, 'a text of 200,000 marks that open');
  // (the lines after a line break indented as the first)
  const body = cases.map((c) => '    ' + c.md.replace(/\n/g, '\n    ')).join('\n\n');
  server.write('sites/blog/posts/zufall.yaml', 'type: article\ntitle: Zufall\nfields:\n  body: |\n' + body + '\n');
  const got = await rendered(server, '/posts/zufall');
  assert.equal(got.length, cases.length);
  cases.forEach((c, i) => assert.equal(got[i], c.want, c.md));
});

// ---- The form -------------------------------------------------------------------------------------------------------
// Running text in the form is edited with the block editor of the page (js/blockfield.js): its blocks as they look, the
// bar above the block, and the text in the block syntax as the value of the field, which goes into the draft.

async function openForm(t, path) {
  const server = await startServer();
  const ui = await openUI(server, '#/edit' + path);
  ui.closeAfter(t, { server });
  await ui.waitFor(() => ui.q('[data-view=edit] .editor-main .block-field#sf-body > [data-camus-block]'), 'the form');
  return { server, ui };
}
const draftOf = async (server, path) =>
  ((await server.api('GET', '/models' + path + '?draft=1')).json || {}).yaml || '';

test('In the form running text is edited as in the page: its blocks with their marks, the bar above the block, the text in the draft', async (t) => {
  const path = '/sites/blog/posts/hello-camus.yaml';
  const { server, ui } = await openForm(t, path);
  const kinds = () => ui.qa('#sf-body > [data-camus-block]').map((b) => b.dataset.camusBlock);
  assert.deepEqual(kinds(), ['p', 'h2', 'p', 'quote', 'h2', 'ul']);
  assert.match(ui.text(ui.q('[data-field=body]')), /Enter beginnt einen neuen Absatz; „## “/);
  const first = () => ui.q('#sf-body > p');
  const at = (text, offset = 0) => first().textContent.indexOf(text) + offset;
  first().focus();
  assert.ok(ui.q('.camus-tools') && !ui.q('.camus-tools').hidden, 'the bar above the block');
  // a selection gets a mark from its button, the word at the caret one from its key
  ui.select(first(), at('simple'), at('simple', 6));
  ui.click(tool(ui, 'Fett'));
  ui.select(first(), at('idea', 1), at('idea', 1));
  ui.key(first(), 'i', { ctrlKey: true });
  assert.match(marked(first()), /^Camus starts with a \[b:simple\] \[i:idea\]: every page/);
  // Enter splits the paragraph; the bar makes the second part a subheading
  ui.select(first(), at('every page'), at('every page'));
  ui.key(first(), 'Enter');
  ui.qa('#sf-body > p')[1].focus();
  ui.click(tool(ui, 'Unterüberschrift'));
  assert.deepEqual(kinds(), ['p', 'h3', 'h2', 'p', 'quote', 'h2', 'ul']);
  await ui.waitFor(
    async () =>
      /\n {4}Camus starts with a \*\*simple\*\* _idea_:\s*\n\n {4}### every page is a YAML file\./.test(
        await draftOf(server, path),
      ),
    'the text in the draft, in the block syntax',
  );
  assert.equal(ui.text(ui.q('[data-view=edit] .page-head .chip')), 'Entwurf, noch nicht gespeichert');
  // the YAML shows the same text, and the form draws it again
  ui.click(ui.byText('.tabs button', 'YAML'));
  await ui.waitFor(() => ui.q('.editor-body textarea.yaml'), 'the YAML');
  assert.match(ui.q('.editor-body textarea.yaml').value, /\n {4}### every page is a YAML file\./);
  ui.click(ui.byText('.tabs button', 'Formular'));
  await ui.waitFor(() => ui.q('#sf-body > h3'), 'the form again');
  assert.deepEqual(kinds(), ['p', 'h3', 'h2', 'p', 'quote', 'h2', 'ul']);
  assert.equal(ui.qa('.camus-tools').filter((x) => x.isConnected).length <= 1, true, 'no bar of a text that is gone');
});

test('In the form a word changed in running text changes its line of the file and no other', async (t) => {
  const path = '/sites/blog/posts/hello-camus.yaml';
  const { server, ui } = await openForm(t, path);
  const saved = server.read(path.slice(1));
  assert.match(saved, /\n {2}body: \|\n/, 'a text that ends with a line break');
  const second = ui.q('#sf-body > p:nth-of-type(2)');
  const old = second.textContent;
  assert.ok(saved.includes('    ' + old + '\n'), 'a paragraph without marks');
  ui.type(second, 'Another text.');
  await ui.waitFor(async () => /Another text\./.test(await draftOf(server, path)), 'the text in the draft');
  assert.equal(await draftOf(server, path), saved.replace(old, 'Another text.'));
});

test('In the form: the styles of the theme for a paragraph and a span, a table from the bar, and the AI service writes the whole text', async (t) => {
  const path = '/sites/blog/posts/hello-camus.yaml';
  const { server, ui } = await openForm(t, path);
  const menuItems = () => ui.qa('.camus-stylemenu [role=menuitemradio]');
  const choose = async (label) => {
    await ui.waitFor(() => menuItems().length, 'the menu');
    ui.click(menuItems().find((b) => b.textContent === label));
  };
  const second = () => ui.q('#sf-body > p:nth-of-type(2)');
  second().focus();
  ui.select(second(), 4, 4);
  ui.click(tool(ui, 'Absatzstil'));
  await ui.waitFor(() => menuItems().length, 'the menu');
  assert.deepEqual(
    menuItems().map((b) => b.textContent),
    ['Kein Stil', 'Einleitung', 'Hinweis', 'Warnung', 'Kleingedrucktes', 'Zentriert'],
    'the styles of the theme of the site',
  );
  await choose('Hinweis');
  ui.select(second(), 4, 8);
  ui.click(tool(ui, 'Textstil'));
  await choose('Akzentfarbe');
  assert.ok(second().classList.contains('style-note'));
  // a table at the end, from "Add block"; the caret in its first cell
  ui.addBlock('Tabelle', ui.q('#sf-body'));
  const cell = ui.q('#sf-body > .text-table [data-camus-cell]');
  assert.ok(cell, 'a table');
  ui.type(cell, 'Eins');
  await ui.waitFor(async () => {
    const draft = await draftOf(server, path);
    return /\n {4}The \[same\]\{\.accent\} post appears .* \{\.note\}\n/.test(draft) && /\n {4}\| Eins \|/.test(draft);
  }, 'the styles and the table in the draft');
  // the AI service writes the text as a whole: the field draws its blocks anew (js/ai.js)
  const field = ui.q('#sf-body');
  field.value = '## Neu\n\nGanz **neu**.';
  assert.deepEqual(
    ui.qa('#sf-body > [data-camus-block]').map((b) => b.dataset.camusBlock + ': ' + marked(b)),
    ['h2: Neu', 'p: Ganz [b:neu].'],
  );
  await ui.waitFor(
    async () => /\n {4}## Neu\n\n {4}Ganz \*\*neu\*\*\.\n/.test(await draftOf(server, path)),
    'in the draft',
  );
});
