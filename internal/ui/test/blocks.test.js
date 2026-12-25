'use strict';
// The shape of running text in the block editor of the page: lists in lists and numbered ones (Tab, Shift+Tab, the
// buttons, "1. "), line breaks (Shift+Enter), highlighting, superscript and subscript, tables edited as a grid, and
// text pasted from a word processor, Google Docs or a web page. What the editor writes, the server renders as the
// editor showed it.
const test = require('node:test');
const assert = require('node:assert/strict');
const { JSDOM } = require('jsdom');
const { startServer, openUI } = require('./harness');

const LISTS = `type: article
title: Listen
fields:
  body: |
    Vorher.

    - eins
    - zwei
    - drei

    Nachher.

    \\- kein Punkt
`;

const PLAIN = `type: article
title: Schlicht
fields:
  body: |
    Erster Absatz mit etwas Text.

    Zweiter Absatz.
`;

async function open(t, server, url) {
  const ui = await openUI(server, '', { url, ready: '.camus-bar' });
  ui.doc.addEventListener('camus:saved', (e) => e.preventDefault()); // jsdom cannot reload the page
  ui.closeAfter(t);
  return ui;
}
async function editPage(t, files, url) {
  const server = await startServer({ files });
  t.after(() => server.stop());
  return { server, ui: await open(t, server, url) };
}

// the style of an element (its class style-<name>) as a mark
const styled = (node) => {
  const m = /(?:^|\s)style-([\w-]+)/.exec(node.getAttribute('class') || '');
  return m ? ['style=' + m[1]] : [];
};
// The text of an element with its marks: "Ein [b:fetter] Satz" (nested ones joined: [b+i:…]); a line break is "\n".
function marked(el) {
  const TAG = { STRONG: 'b', EM: 'i', S: 's', CODE: 'code', MARK: 'mark', SUP: 'sup', SUB: 'sub' };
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
      } else if (child.nodeName === 'UL' || child.nodeName === 'OL')
        continue; // a list in an item has its own lines
      else if (child.nodeName === 'A' && child.dataset.camusHref)
        walk(child, [...marks, 'link=' + child.dataset.camusHref, ...styled(child)].sort());
      else if (child.nodeType === 1)
        walk(child, [...marks, ...(TAG[child.nodeName] ? [TAG[child.nodeName]] : []), ...styled(child)].sort());
    }
  })(el, []);
  return parts.map((p) => (p.key ? '[' + p.key + ':' + p.text + ']' : p.text)).join('');
}

// The blocks of a text as lines: "p: text", "h2: …", "quote: …"; the items of a list "- text" or "3. text", indented
// two spaces per level; a table "table with head:" and a line per row, "| a | <right>b |", a cell that heads its row
// "<row>a", the caption before it "caption: text". In the editor (its blocks) and as the server renders it (the
// children of .prose).
const KIND = { P: 'p', H2: 'h2', H3: 'h3', BLOCKQUOTE: 'quote' };
function shape(blocks) {
  return blocks.flatMap((block) => {
    if (block.querySelector('table')) {
      const caption = block.querySelector('caption');
      const cellText = (c) =>
        (c.getAttribute('scope') === 'row' ? '<row>' : '') +
        (c.style.textAlign ? '<' + c.style.textAlign + '>' : '') +
        marked(c);
      return [
        ...(caption ? ['caption: ' + marked(caption)] : []),
        'table' + (block.querySelector('thead') ? ' with head' : '') + ':',
        ...[...block.querySelectorAll('tr')].map((tr) => '| ' + [...tr.cells].map(cellText).join(' | ') + ' |'),
      ];
    }
    if (block.nodeName !== 'UL' && block.nodeName !== 'OL')
      return [(block.dataset.camusBlock || KIND[block.nodeName]) + styled(block).join('') + ': ' + marked(block)];
    return [...block.querySelectorAll('li')].map((li) => {
      const list = li.parentElement;
      let depth = 0;
      for (let n = list; n !== block; n = n.parentElement) if (n.nodeName === 'UL' || n.nodeName === 'OL') depth++;
      const number = (Number(list.getAttribute('start')) || 1) + [...list.children].indexOf(li);
      const text = li.querySelector(':scope > [data-camus-item]') || li;
      return '  '.repeat(depth) + (list.nodeName === 'OL' ? number + '.' : '-') + ' ' + marked(text);
    });
  });
}
const inEditor = (ui) => shape(ui.qa('.camus-blocks > [data-camus-block]'));
async function rendered(server, path) {
  const html = await (await fetch(server.base + '/_camus/preview/blog' + path)).text();
  return shape([...new JSDOM(html).window.document.querySelectorAll('.prose > *')]);
}
const filled = (lines) => lines.filter((l) => !/^p: $/.test(l));

const tool = (ui, label) => ui.qa('.camus-tools button').find((b) => b.getAttribute('aria-label') === label);
const item = (ui, text) => ui.qa('.camus-blocks [data-camus-item]').find((e) => e.textContent === text);
const active = (ui) => ui.window.document.activeElement;
const save = async (ui) => {
  ui.click(ui.q('.camus-bar [data-act=save]'));
  await ui.waitFor(() => /^Gespeichert/.test(ui.text(ui.q('.camus-bar .camus-status'))), 'saved');
};

test('In the page: Tab and Shift+Tab move an item in and out, a list becomes numbered, "3. " begins one', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/listen.yaml': LISTS }, '/posts/listen');
  assert.deepEqual(inEditor(ui), ['p: Vorher.', '- eins', '- zwei', '- drei', 'p: Nachher.', 'p: - kein Punkt']);
  assert.deepEqual(await rendered(server, '/posts/listen'), inEditor(ui));

  // Tab: into the list of the item before it; the caret stays in the item
  item(ui, 'zwei').focus();
  ui.key(item(ui, 'zwei'), 'Tab');
  assert.deepEqual(inEditor(ui).slice(1, 4), ['- eins', '  - zwei', '- drei']);
  assert.equal(active(ui), item(ui, 'zwei'));
  item(ui, 'drei').focus();
  ui.key(item(ui, 'drei'), 'Tab');
  assert.deepEqual(inEditor(ui).slice(1, 4), ['- eins', '  - zwei', '  - drei']);
  // the toolbar shows what can be done: the first item cannot go in, nor out
  item(ui, 'eins').focus();
  assert.equal(tool(ui, 'Einzug vergrößern').disabled, true);
  assert.equal(tool(ui, 'Einzug verkleinern').disabled, true);
  item(ui, 'drei').focus();
  assert.equal(tool(ui, 'Einzug verkleinern').disabled, false);
  assert.equal(tool(ui, 'Einzug vergrößern').hidden, false);

  // the button for a numbered list: the list the caret is in
  ui.click(tool(ui, 'Nummerierte Liste'));
  assert.deepEqual(inEditor(ui).slice(1, 4), ['- eins', '  1. zwei', '  2. drei']);
  assert.equal(tool(ui, 'Nummerierte Liste').getAttribute('aria-pressed'), 'true');
  assert.equal(tool(ui, 'Liste').getAttribute('aria-pressed'), 'false');

  // Shift+Tab: back out; the items after it in its list go along inside it
  item(ui, 'zwei').focus();
  ui.key(item(ui, 'zwei'), 'Tab', { shiftKey: true });
  assert.deepEqual(inEditor(ui).slice(1, 4), ['- eins', '- zwei', '  1. drei']);

  // Enter at the end of an item: a new one; an empty one goes out a level with Enter, then out of the list
  item(ui, 'drei').focus();
  ui.caret(item(ui, 'drei'), 4);
  ui.key(item(ui, 'drei'), 'Enter');
  assert.deepEqual(inEditor(ui).slice(1, 5), ['- eins', '- zwei', '  1. drei', '  2. ']);
  ui.key(active(ui), 'Enter');
  assert.deepEqual(inEditor(ui).slice(1, 5), ['- eins', '- zwei', '  1. drei', '- ']);
  ui.key(active(ui), 'Enter');
  assert.deepEqual(inEditor(ui).slice(1, 6), ['- eins', '- zwei', '  1. drei', 'p: ', 'p: Nachher.']);

  // "3. " typed at the start of a paragraph: a numbered list from 3
  ui.type(active(ui), '3. Dritter');
  assert.deepEqual(inEditor(ui).slice(4, 6), ['3. Dritter', 'p: Nachher.']);
  ui.caret(item(ui, 'Dritter'), 7);
  ui.key(item(ui, 'Dritter'), 'Enter');
  ui.type(active(ui), 'Vierter');
  assert.deepEqual(inEditor(ui).slice(4, 7), ['3. Dritter', '4. Vierter', 'p: Nachher.']);
  // a paragraph that began like a list stays one when it is changed: only what is typed now is a shortcut
  const last = ui.qa('.camus-blocks > p').at(-1);
  ui.type(last, '- kein Punkt, nur Text');
  assert.equal(inEditor(ui).at(-1), 'p: - kein Punkt, nur Text');

  await save(ui);
  const body = server.read('sites/blog/posts/listen.yaml');
  assert.match(body, /\n {4}- eins\n {4}- zwei\n {6}1\. drei\n\n {4}3\. Dritter\n {4}4\. Vierter\n/, body);
  assert.match(body, /\n {4}\\- kein Punkt, nur Text\n/, body);
  assert.deepEqual(await rendered(server, '/posts/listen'), filled(inEditor(ui)), 'the server renders the same lists');
  // opened again, the editor reads them as they were and writes them back unchanged
  const again = await open(t, server, '/posts/listen');
  assert.deepEqual(filled(inEditor(again)), filled(inEditor(ui)));
  assert.match(again.text(again.q('.camus-bar')), /Keine Änderungen/);

  // Backspace at the start of the first item: it becomes a paragraph before the list
  item(ui, 'Dritter').focus();
  ui.caret(item(ui, 'Dritter'), 0);
  ui.key(item(ui, 'Dritter'), 'Backspace');
  assert.deepEqual(inEditor(ui).slice(4, 7), ['p: Dritter', '1. Vierter', 'p: Nachher.']);
  assert.equal(active(ui), ui.qa('.camus-blocks > p')[1]);
});

test('In the page: a word changed in the text changes its line of the file and no other', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/schlicht.yaml': PLAIN }, '/posts/schlicht');
  ui.type(ui.qa('.camus-blocks > p')[0], 'Erster Absatz mit mehr Text.');
  await save(ui);
  assert.equal(server.read('sites/blog/posts/schlicht.yaml'), PLAIN.replace('etwas Text', 'mehr Text'));
});

test('In the page: Shift+Enter breaks the line of a paragraph and a quote, not of a heading', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/schlicht.yaml': PLAIN }, '/posts/schlicht');
  const paragraphs = () => ui.qa('.camus-blocks > p');
  const first = paragraphs()[0];
  first.focus();
  ui.caret(first, 'Erster Absatz'.length);
  const shiftEnter = new ui.window.KeyboardEvent('keydown', {
    key: 'Enter',
    shiftKey: true,
    bubbles: true,
    cancelable: true,
  });
  first.dispatchEvent(shiftEnter);
  assert.ok(shiftEnter.defaultPrevented);
  assert.deepEqual(inEditor(ui), ['p: Erster Absatz\n mit etwas Text.', 'p: Zweiter Absatz.']);
  // the second paragraph: a break, then a quote (the break stays)
  const second = paragraphs()[1];
  second.focus();
  ui.caret(second, 'Zweiter'.length);
  ui.key(second, 'Enter', { shiftKey: true });
  ui.click(tool(ui, 'Zitat'));
  assert.deepEqual(inEditor(ui).slice(1), ['quote: Zweiter\n Absatz.']);
  // a heading has one line
  ui.addBlock('Überschrift');
  const h2 = ui.q('.camus-blocks > h2');
  ui.type(h2, 'Titel');
  ui.caret(h2, 2);
  ui.key(h2, 'Enter', { shiftKey: true });
  assert.equal(h2.querySelector('br'), null);
  assert.deepEqual(inEditor(ui).slice(2), ['h2: Titel']);

  await save(ui);
  const body = server.read('sites/blog/posts/schlicht.yaml');
  assert.match(
    body,
    /\n {4}Erster Absatz\\\n {4}mit etwas Text\.\n\n {4}> Zweiter\\\n {4}> Absatz\.\n\n {4}## Titel\n/,
    body,
  );
  const expected = ['p: Erster Absatz\nmit etwas Text.', 'quote: Zweiter\nAbsatz.', 'h2: Titel'];
  assert.deepEqual(await rendered(server, '/posts/schlicht'), expected, 'the server renders the breaks');
  const again = await open(t, server, '/posts/schlicht');
  assert.deepEqual(inEditor(again), expected);
  assert.match(again.text(again.q('.camus-bar')), /Keine Änderungen/);
});

test('In the page: highlighting takes the word, superscript and subscript what is selected, and exclude each other', async (t) => {
  const { server, ui } = await editPage(
    t,
    {
      'sites/blog/posts/einheiten.yaml':
        'type: article\ntitle: Einheiten\nfields:\n  body: Die Fläche ist 10 m2, CO2 ein Gas.\n',
    },
    '/posts/einheiten',
  );
  const para = () => ui.q('.camus-blocks > p');
  const at = (text, offset) => para().textContent.indexOf(text) + offset;
  para().focus();
  ui.select(para(), at('m2', 1), at('m2', 2));
  ui.click(tool(ui, 'Hochgestellt'));
  assert.equal(marked(para()), 'Die Fläche ist 10 m[sup:2], CO2 ein Gas.');
  ui.select(para(), at('CO2', 2), at('CO2', 3));
  ui.key(para(), ',', { ctrlKey: true });
  assert.equal(marked(para()), 'Die Fläche ist 10 m[sup:2], CO[sub:2] ein Gas.');
  assert.equal(tool(ui, 'Tiefgestellt').getAttribute('aria-pressed'), 'true');
  // subscript where superscript is: it takes its place
  ui.select(para(), at('m2', 1), at('m2', 2));
  ui.click(tool(ui, 'Tiefgestellt'));
  assert.equal(marked(para()), 'Die Fläche ist 10 m[sub:2], CO[sub:2] ein Gas.');
  ui.key(para(), '.', { ctrlKey: true });
  assert.equal(marked(para()), 'Die Fläche ist 10 m[sup:2], CO[sub:2] ein Gas.');
  // highlighting: the word at the caret, with the key too
  ui.select(para(), at('Fläche', 2), at('Fläche', 2));
  ui.click(tool(ui, 'Hervorheben'));
  ui.select(para(), at('Gas', 1), at('Gas', 1));
  ui.key(para(), 'H', { ctrlKey: true, shiftKey: true });
  assert.equal(marked(para()), 'Die [mark:Fläche] ist 10 m[sup:2], CO[sub:2] ein [mark:Gas].');

  await save(ui);
  assert.match(
    server.read('sites/blog/posts/einheiten.yaml'),
    /body: Die ==Fläche== ist 10 m\^2\^, CO~2~ ein ==Gas==\.\n/,
  );
  assert.deepEqual(await rendered(server, '/posts/einheiten'), [
    'p: Die [mark:Fläche] ist 10 m[sup:2], CO[sub:2] ein [mark:Gas].',
  ]);
});

// What Word puts on the clipboard: list paragraphs with "mso-list" (the number in a span "mso-list:Ignore", between
// conditional comments), the highlighter as "mso-highlight", <o:p> at the ends.
const WORD = `<html xmlns:o="urn:schemas-microsoft-com:office:office"><head><style>p.MsoNormal{margin:0}</style></head><body lang=DE>
<p class=MsoNormal><b>Fett</b> und <i>kursiv</i> und <span style='background:yellow;mso-highlight:yellow'>markiert</span>, m<sup>2</sup><o:p></o:p></p>
<p class=MsoListParagraphCxSpFirst style='text-indent:-18.0pt;mso-list:l0 level1 lfo1'><![if !supportLists]><span style='mso-list:Ignore'>1.<span style='font:7.0pt "Times New Roman"'>&nbsp;&nbsp;&nbsp; </span></span><![endif]>Erster Punkt<o:p></o:p></p>
<p class=MsoListParagraphCxSpMiddle style='margin-left:72.0pt;mso-list:l0 level2 lfo1'><![if !supportLists]><span style='mso-list:Ignore'>a.<span style='font:7.0pt "Times New Roman"'>&nbsp;&nbsp; </span></span><![endif]>Unterpunkt<o:p></o:p></p>
<p class=MsoListParagraphCxSpLast style='text-indent:-18.0pt;mso-list:l0 level1 lfo1'><![if !supportLists]><span style='mso-list:Ignore'>2.<span style='font:7.0pt "Times New Roman"'>&nbsp;&nbsp;&nbsp; </span></span><![endif]>Zweiter Punkt<o:p></o:p></p>
</body></html>`;
// Google Docs: everything in <b style="font-weight:normal">, the marks as styles of spans, the depth of an item in
// aria-level, a list in a list beside the items
const DOCS = `<meta charset="utf-8"><b style="font-weight:normal;" id="docs-internal-guid-1"><h2 dir="ltr"><span style="font-size:16pt;font-weight:400;">Aus Google Docs</span></h2><p dir="ltr"><span style="font-weight:700;">fett</span><span style="font-weight:400;"> und </span><span style="font-style:italic;font-weight:400;">schräg</span><span style="font-weight:400;"> mit </span><a href="https://example.org/docs" style="text-decoration:none;"><span style="color:#1155cc;text-decoration:underline;">Link</span></a></p><ul><li dir="ltr" aria-level="1"><p dir="ltr" role="presentation"><span>Punkt A</span></p></li><ul><li dir="ltr" aria-level="2"><p dir="ltr" role="presentation"><span>Punkt B</span></p></li></ul></ul></b><br>`;
// a web page: what runs, loads or leads elsewhere does not come along
const WEB = `<h3>Kapitel</h3><p>Text mit <code>code</code> und <img src="x" onerror="window.hacked=1"><script>window.hacked=2</script> Ende.</p><blockquote><p>Zitat<br>zweite Zeile</p></blockquote><ol start="3"><li>drei</li><li>vier</li></ol><p><a href="javascript:window.hacked=3">kein Link</a> und <a href="#oben">auch keiner</a></p>`;
// a code editor (VS Code): styles of its own but no marks; its text is the block syntax
const EDITOR = `<meta charset='utf-8'><div style="color: #cccccc;background-color: #1f1f1f;font-family: Menlo, Monaco, 'Courier New', monospace;font-weight: normal;font-size: 12px;line-height: 18px;white-space: pre;"><div><span style="color: #cccccc;">Aus dem **Editor** mit _Marken_</span></div></div>`;

test('In the page: text from Word, Google Docs and the web keeps its headings, lists, marks and links', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/schlicht.yaml': PLAIN }, '/posts/schlicht');
  const pasteIntoNewParagraph = (text, html) => {
    ui.addBlock('Absatz');
    const e = ui.paste(active(ui), text, html);
    assert.ok(e.defaultPrevented, 'pasted by the editor');
  };
  pasteIntoNewParagraph('Fett und kursiv …', WORD);
  assert.deepEqual(inEditor(ui).slice(2), [
    'p: [b:Fett] und [i:kursiv] und [mark:markiert], m[sup:2]',
    '1. Erster Punkt',
    '  1. Unterpunkt',
    '2. Zweiter Punkt',
  ]);
  pasteIntoNewParagraph('Aus Google Docs …', DOCS);
  assert.deepEqual(inEditor(ui).slice(6), [
    'h2: Aus Google Docs',
    'p: [b:fett] und [i:schräg] mit [link=https://example.org/docs:Link]',
    '- Punkt A',
    '  - Punkt B',
  ]);
  pasteIntoNewParagraph('Kapitel …', WEB);
  assert.deepEqual(inEditor(ui).slice(10), [
    'h3: Kapitel',
    'p: Text mit [code:code] und Ende.',
    'quote: Zitat\nzweite Zeile',
    '3. drei',
    '4. vier',
    'p: kein Link und auch keiner',
  ]);
  assert.equal(ui.q('.camus-blocks img, .camus-blocks script'), null);
  assert.equal(ui.window.hacked, undefined);
  pasteIntoNewParagraph('Aus dem **Editor** mit _Marken_', EDITOR);
  assert.deepEqual(inEditor(ui).slice(16), ['p: Aus dem [b:Editor] mit [i:Marken]']);
  // a list pasted into an item joins the list there
  const target = item(ui, 'Punkt A');
  target.focus();
  ui.caret(target, 'Punkt A'.length);
  ui.paste(target, '', '<ul><li>A1</li><li><i>A2</i></li></ul>');
  assert.deepEqual(inEditor(ui).slice(8, 12), ['- Punkt A', '- A1', '- [i:A2]', '  - Punkt B']);

  await save(ui);
  const body = server.read('sites/blog/posts/schlicht.yaml');
  assert.match(body, /\n {4}1\. Erster Punkt\n {7}1\. Unterpunkt\n {4}2\. Zweiter Punkt\n/, body);
  assert.match(body, /\n {4}> Zitat\\\n {4}> zweite Zeile\n/, body);
  assert.deepEqual(await rendered(server, '/posts/schlicht'), filled(inEditor(ui)), 'the server renders the same');
});

test('In the page: a paragraph gets a style of the theme from its menu, a span of text one of its own', async (t) => {
  const { server, ui } = await editPage(
    t,
    {
      'sites/blog/posts/stile.yaml':
        'type: article\ntitle: Stile\nfields:\n  body: |\n    Zur Einleitung. {.lead}\n\n    Zweiter Absatz mit Farbe.\n',
    },
    '/posts/stile',
  );
  const paras = () => ui.qa('.camus-blocks > p');
  const menuItems = () => ui.qa('.camus-stylemenu [role=menuitemradio]');
  const choose = async (label) => {
    await ui.waitFor(() => menuItems().length, 'the menu');
    ui.click(menuItems().find((b) => b.textContent === label));
    assert.equal(ui.q('.camus-stylemenu'), null, 'the menu closes');
  };
  assert.deepEqual(inEditor(ui), ['pstyle=lead: Zur Einleitung.', 'p: Zweiter Absatz mit Farbe.']);
  assert.match(
    ui
      .qa('style')
      .map((x) => x.textContent)
      .join(''),
    /:where\(\.style-lead\)\{/,
    'the look of the styles of the core',
  );
  paras()[0].focus();
  assert.equal(tool(ui, 'Absatzstil').getAttribute('aria-pressed'), 'true');

  // the paragraph style: the menu offers the styles of the core (the theme names none), the one in use checked
  paras()[1].focus();
  ui.select(paras()[1], 3, 3);
  assert.equal(tool(ui, 'Absatzstil').getAttribute('aria-pressed'), 'false');
  ui.click(tool(ui, 'Absatzstil'));
  await ui.waitFor(() => menuItems().length, 'the menu');
  assert.deepEqual(
    menuItems().map((b) => b.textContent + (b.getAttribute('aria-checked') === 'true' ? ' ✓' : '')),
    ['Kein Stil ✓', 'Einleitung', 'Hinweis', 'Warnung', 'Kleingedrucktes', 'Zentriert'],
  );
  await choose('Hinweis');
  assert.ok(paras()[1].classList.contains('style-note'));
  assert.equal(active(ui), paras()[1], 'the caret goes back');

  // the text style: the selection, part of a word too; with a caret the word, or the span it is in
  const at = (text, offset) => paras()[1].textContent.indexOf(text) + offset;
  ui.select(paras()[1], at('Farbe', 0), at('Farbe', 5));
  ui.click(tool(ui, 'Textstil'));
  await ui.waitFor(() => menuItems().length, 'the menu');
  assert.deepEqual(
    menuItems().map((b) => b.textContent),
    ['Kein Stil', 'Akzentfarbe', 'Groß', 'Klein'],
  );
  await choose('Akzentfarbe');
  ui.select(paras()[1], at('Absatz', 2), at('Absatz', 6));
  ui.click(tool(ui, 'Textstil'));
  await choose('Groß');
  assert.equal(marked(paras()[1]), 'Zweiter Ab[style=large:satz] mit [style=accent:Farbe].');
  ui.select(paras()[1], at('Absatz', 4), at('Absatz', 4));
  assert.equal(tool(ui, 'Textstil').getAttribute('aria-pressed'), 'true');
  ui.select(paras()[1], at('Zweiter', 2), at('Zweiter', 2));
  ui.click(tool(ui, 'Textstil'));
  await choose('Klein');
  assert.equal(marked(paras()[1]), '[style=small:Zweiter] Ab[style=large:satz] mit [style=accent:Farbe].');
  ui.select(paras()[1], at('Zweiter', 3), at('Zweiter', 3));
  ui.click(tool(ui, 'Textstil'));
  await ui.waitFor(() => menuItems().length, 'the menu');
  assert.equal(menuItems().find((b) => b.getAttribute('aria-checked') === 'true').textContent, 'Klein');
  await choose('Kein Stil');
  assert.equal(marked(paras()[1]), 'Zweiter Ab[style=large:satz] mit [style=accent:Farbe].');

  // Enter at the end: a paragraph without the style; in the middle both parts keep it
  ui.select(paras()[0], paras()[0].textContent.length, paras()[0].textContent.length);
  ui.key(paras()[0], 'Enter');
  ui.select(paras()[0], 4, 4);
  ui.key(paras()[0], 'Enter');
  assert.deepEqual(filled(inEditor(ui)).slice(0, 2), ['pstyle=lead: Zur ', 'pstyle=lead: Einleitung.']);
  assert.equal(paras()[2].className, '', 'a new paragraph after the end has no style');

  await save(ui);
  assert.match(
    server.read('sites/blog/posts/stile.yaml'),
    /Zur \{\.lead\}\n\n {4}Einleitung\. \{\.lead\}\n\n {4}Zweiter Ab\[satz\]\{\.large\} mit \[Farbe\]\{\.accent\}\. \{\.note\}\n/,
  );
  assert.deepEqual(await rendered(server, '/posts/stile'), [
    'pstyle=lead: Zur',
    'pstyle=lead: Einleitung.',
    'pstyle=note: Zweiter Ab[style=large:satz] mit [style=accent:Farbe].',
  ]);
});

const TABLE = `type: article
title: Tabelle
fields:
  body: |
    Vorher.

    | Tag | Zeit |
    |---|--:|
    | Montag | 18 **Uhr** |

    Nachher.
`;

test('In the page: a table is edited as a grid; Tab, Enter and the buttons add rows and columns, set the head and align a column', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/tabelle.yaml': TABLE }, '/posts/tabelle');
  assert.deepEqual(inEditor(ui), [
    'p: Vorher.',
    'table with head:',
    '| Tag | <right>Zeit |',
    '| Montag | <right>18 [b:Uhr] |',
    'p: Nachher.',
  ]);
  const cells = () => ui.qa('.camus-blocks [data-camus-cell]');
  const cell = (text) => cells().find((c) => c.textContent === text);

  // Tab after the last cell: a new row; Shift+Tab back
  cells()[3].focus();
  ui.key(cells()[3], 'Tab');
  assert.equal(cells().length, 6);
  assert.equal(active(ui), cells()[4]);
  ui.type(cells()[4], 'Dienstag');
  ui.key(cells()[4], 'Tab');
  assert.equal(active(ui), cells()[5]);
  ui.type(cells()[5], '19 Uhr');
  ui.key(cells()[5], 'Tab', { shiftKey: true });
  assert.equal(active(ui), cells()[4]);
  // Enter in the last row: a new one; in an empty last row: a paragraph after the table
  ui.key(cells()[4], 'Enter');
  assert.equal(cells().length, 8);
  assert.equal(active(ui), cells()[6]);
  ui.key(cells()[6], 'Enter');
  assert.equal(cells().length, 6);
  assert.equal(active(ui).dataset.camusBlock, 'p');
  assert.deepEqual(inEditor(ui).slice(4, 7), ['| Dienstag | <right>19 Uhr |', 'p: ', 'p: Nachher.']);

  // the buttons: a column after the one with the caret, centered; the head off and on again; a row deleted
  cell('Zeit').focus();
  assert.equal(tool(ui, 'Zeile einfügen').hidden, false, 'the buttons of a table show');
  assert.equal(tool(ui, 'Absatzstil').disabled, true, 'a table has no style');
  ui.click(tool(ui, 'Spalte einfügen'));
  assert.equal(active(ui), cells()[2]);
  ui.type(cells()[2], 'Ort');
  ui.click(tool(ui, 'Spalte ausrichten'));
  assert.equal(cell('Ort').style.textAlign, 'center');
  ui.click(tool(ui, 'Kopfzeile'));
  assert.equal(inEditor(ui)[1], 'table:');
  assert.equal(tool(ui, 'Kopfzeile').getAttribute('aria-pressed'), 'false');
  ui.click(tool(ui, 'Kopfzeile'));
  assert.equal(inEditor(ui)[1], 'table with head:');
  cell('Dienstag').focus();
  ui.click(tool(ui, 'Zeile löschen'));
  assert.deepEqual(inEditor(ui).slice(1, 4), [
    'table with head:',
    '| Tag | <right>Zeit | <center>Ort |',
    '| Montag | <right>18 [b:Uhr] | <center> |',
  ]);

  // "Add block": a new table; Backspace in it while it is empty makes it a paragraph, into which an HTML table is
  // pasted
  ui.addBlock('Tabelle');
  assert.equal(active(ui), cells()[6]);
  assert.equal(cells().length, 10);
  ui.caret(active(ui), 0);
  ui.key(active(ui), 'Backspace');
  assert.equal(cells().length, 6);
  const e = ui.paste(
    active(ui),
    'A B',
    '<table><thead><tr><th>A</th><th style="text-align:center">B</th></tr></thead>' +
      '<tbody><tr><td><b>1</b></td><td><p>2</p><p>und 3</p></td></tr></tbody></table>',
  );
  assert.ok(e.defaultPrevented);
  assert.deepEqual(filled(inEditor(ui)).slice(-3), [
    'table with head:',
    '| A | <center>B |',
    '| [b:1] | <center>2 und 3 |',
  ]);

  await save(ui);
  const body = server.read('sites/blog/posts/tabelle.yaml');
  assert.match(
    body,
    /\n {4}\| Tag \| Zeit \| Ort \|\n {4}\|---\|--:\|:-:\|\n {4}\| Montag \| 18 \*\*Uhr\*\* \| \|\n/,
    body,
  );
  assert.match(body, /\n {4}\| A \| B \|\n {4}\|---\|:-:\|\n {4}\| \*\*1\*\* \| 2 und 3 \|\n/, body);
  assert.deepEqual(await rendered(server, '/posts/tabelle'), filled(inEditor(ui)), 'the server renders the same');
});

const HOURS = `type: article
title: Hours
fields:
  body: |
    | Day | Hours |
    |---|--:|
    | Monday | 9 to **5** |
    | Tuesday | closed |
`;

test('In the page: a table gets a column of heads and a caption; Enter leaves the caption, Backspace takes it away', async (t) => {
  const { server, ui } = await editPage(t, { 'sites/blog/posts/hours.yaml': HOURS }, '/posts/hours');
  const cells = () => ui.qa('.camus-blocks [data-camus-cell]');
  const caption = () => ui.q('.camus-blocks [data-camus-caption]');

  // the first column heads the rows: its cells in the body become <th scope="row">, and back
  cells()[2].focus();
  assert.equal(tool(ui, 'Kopfspalte').hidden, false, 'the button shows in a table');
  assert.equal(tool(ui, 'Kopfspalte').getAttribute('aria-pressed'), 'false');
  ui.click(tool(ui, 'Kopfspalte'));
  assert.equal(tool(ui, 'Kopfspalte').getAttribute('aria-pressed'), 'true');
  assert.deepEqual(inEditor(ui), [
    'table with head:',
    '| Day | <right>Hours |',
    '| <row>Monday | <right>9 to [b:5] |',
    '| <row>Tuesday | <right>closed |',
  ]);
  assert.equal(active(ui), cells()[2], 'the caret stays in its cell');

  // a caption: written into its own line above the table; Enter goes on to the first cell, the arrow up back
  ui.click(tool(ui, 'Beschriftung der Tabelle'));
  assert.equal(active(ui), caption());
  assert.equal(tool(ui, 'Beschriftung der Tabelle').getAttribute('aria-pressed'), 'true');
  ui.type(caption(), 'Opening hours');
  ui.key(caption(), 'Enter');
  assert.equal(active(ui), cells()[0]);
  ui.caret(cells()[0], 0);
  ui.key(cells()[0], 'ArrowUp');
  assert.equal(active(ui), caption());

  await save(ui);
  const body = server.read('sites/blog/posts/hours.yaml');
  assert.match(body, /\n {4}: Opening hours\n {4}\| Day \| Hours \|\n {4}\|===\|--:\|\n {4}\| Monday \|/, body);
  assert.deepEqual(await rendered(server, '/posts/hours'), inEditor(ui), 'the server renders the same');
  assert.equal(inEditor(ui)[0], 'caption: Opening hours');

  // Backspace in an empty caption takes it away, the caret in the first cell
  ui.type(caption(), '');
  ui.caret(caption(), 0);
  ui.key(caption(), 'Backspace');
  assert.equal(caption(), null);
  assert.equal(active(ui), cells()[0]);
  assert.equal(tool(ui, 'Beschriftung der Tabelle').getAttribute('aria-pressed'), 'false');

  // a table pasted with a caption and a column of heads keeps both
  ui.addBlock('Absatz');
  ui.paste(
    active(ui),
    'Prices Adults 12 Children 6',
    '<table><caption>Prices</caption><tr><th>Adults</th><td>12</td></tr><tr><th>Children</th><td>6</td></tr></table>',
  );
  assert.deepEqual(filled(inEditor(ui)).slice(-4), [
    'caption: Prices',
    'table:',
    '| <row>Adults | 12 |',
    '| <row>Children | 6 |',
  ]);
  await save(ui);
  assert.match(server.read('sites/blog/posts/hours.yaml'), /\n {4}: Prices\n {4}\|===\|---\|\n {4}\| Adults \| 12 \|/);
});
