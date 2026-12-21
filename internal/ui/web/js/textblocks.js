// Running text as blocks: paragraphs, headings, quotes, lists and tables, each with the runs of its text (see
// js/markup.js). It reads the block syntax by the rules of the template function blocks (internal/theme/funcs.go) and
// writes it back,
// and it reads what a word processor, Google Docs or a web page put on the clipboard as HTML: what the syntax can say
// of it (headings, lists, tables, quotes, line breaks, the marks and the links) stays, everything else becomes text.
// The block editor in the page (inline/blocks.js) and the text field of the form (js/schema-form.js) use it.
//
// A block is {kind: 'p' | 'h2' | 'h3' | 'quote', runs, anchor?, style?} or a list {kind: 'ul' | 'ol', items}, its
// items in their order {depth, kind: 'ul' | 'ol', runs, start?}: depth 0 the items of the list itself, 1 those of a
// list inside an item of it, and so on; kind the kind of the list an item is in (the first item of a list decides it),
// start the number a numbered list begins with, on its first item. A table is {kind: 'table', rows, head, side, align,
// caption}: its rows, each with the runs of its cells, all as many; head whether the first row is its head; side
// whether the first column is the head of each row; align how each column is aligned, 'left', 'center', 'right' or ''
// as the theme has it; caption the runs of its caption, [] for none (see internal/theme/tables.go).
(function () {
  'use strict';
  const C = (window.Camus = window.Camus || {});
  const MARKUP = C.markup;

  const MAX_DEPTH = 4; // a list inside a list inside a list …: five levels at most
  const ESCAPED = /^\\+(#{2,3} |> |- |[0-9]{1,9}\. |\|)/; // a paragraph that starts like a block is protected with "\"
  const MARKER = /^\\*(#{2,3} |> |- |[0-9]{1,9}\. |\|)/; // (so is one that starts with "\" and one of them)
  const LIST_LINE = /^([ \t]*)(-|([0-9]{1,9})\.) (.*)$/;
  const ATTRS_AT_END = /^([\s\S]*[^\s\\])(\s*)\{([^{}]*)\}$/; // as attrsAtEnd in funcs.go

  // the spaces collapsed to one and the ends trimmed; a no-break space alone between two characters stays (as
  // collapseSpaces in funcs.go)
  const norm = (t) =>
    String(t)
      .replace(/\s+/g, (s) => (s === ' ' ? s : ' '))
      .trim();

  // ---- Reading the block syntax -------------------------------------------------------------------------------------
  // The lines of a paragraph or a quote joined to its text: a line that ends in a backslash (not escaped by another
  // one) ends in a line break, any other in a space (as joinLines in funcs.go).
  function joinLines(lines) {
    const segments = [];
    let segment = '';
    lines.forEach((line, i) => {
      const trimmed = line.replace(/[ \t]+$/, '');
      const slashes = /\\*$/.exec(trimmed)[0].length;
      if (i < lines.length - 1 && slashes % 2 === 1) {
        segments.push(norm(segment + trimmed.slice(0, -1)));
        segment = '';
      } else segment += line + ' ';
    });
    segments.push(norm(segment));
    return segments.filter(Boolean).join('\\\n');
  }

  // A block of text: "{#name}" at its end its anchor, "{.name}" its style, both "{#name .name}"; braces right after
  // "]" or ")" that hold no anchor belong to a span or a link, and so do braces with a language (as cutAttrs in
  // funcs.go).
  function textBlock(kind, text) {
    const m = ATTRS_AT_END.exec(text);
    const a = m && MARKUP.readAttrs(m[3]);
    if (!a || a.blank || a.lang || !(a.id || a.style) || (!a.id && !m[2] && /[\])]$/.test(m[1])))
      return { kind, runs: MARKUP.parse(text) };
    const block = { kind, runs: MARKUP.parse(m[1]) };
    if (a.id) block.anchor = a.id;
    if (a.style) block.style = a.style;
    return block;
  }

  // The lines of a list as its items: a line indented further than the one before is an item of a list inside that
  // one, one indented as far as an item further out (or less) goes back to it (as list in funcs.go).
  function listItems(lines) {
    const items = [];
    const stack = []; // the indentation of each level so far
    let groupKind = [];
    for (const line of lines) {
      const parts = LIST_LINE.exec(line);
      const indent = parts[1].replace(/\t/g, '    ').length;
      while (stack.length > 1 && indent < stack[stack.length - 1]) stack.pop();
      if (!stack.length) stack.push(indent);
      else if (indent > stack[stack.length - 1]) stack.push(indent);
      const depth = stack.length - 1;
      const prev = items[items.length - 1];
      const item = { depth, kind: parts[3] ? 'ol' : 'ul', runs: MARKUP.parse(norm(parts[4])) };
      if (!prev || prev.depth < depth) {
        groupKind[depth] = item.kind; // the first item of a list decides its kind
        if (item.kind === 'ol' && Number(parts[3]) !== 1) item.start = Number(parts[3]);
      } else item.kind = groupKind[depth];
      groupKind = groupKind.slice(0, depth + 1);
      items.push(item);
    }
    return items;
  }

  // ---- Tables (as internal/theme/tables.go reads them)
  // the cells of a row, each trimmed: the "|" at its start and its end left out, "\|" a "|" in a cell
  function rowCells(line) {
    let row = line.trim().replace(/^\|/, '');
    if (row.endsWith('|') && !row.endsWith('\\|')) row = row.slice(0, -1);
    const cells = [];
    let cell = '';
    for (let i = 0; i < row.length; i++) {
      if (row[i] === '\\' && row[i + 1] === '|') {
        cell += '|';
        i++;
      } else if (row[i] === '|') {
        cells.push(cell.trim());
        cell = '';
      } else cell += row[i];
    }
    cells.push(cell.trim());
    return cells;
  }
  // a row of dashes and colons: the line below the head ("|---|:-:|"), its first cell perhaps of equals signs (the
  // first column heads the rows: "|===|---|")
  const dashes = (cells) =>
    cells.every((c, i) => (i ? /^[-:]+$/.test(c) && c.includes('-') : /^[-=:]+$/.test(c) && /[-=]/.test(c)));
  // the line of the caption of a table, above its first row (": Opening hours")
  const captionLine = (line) => (line.trim() + ' ').startsWith(': ');
  const ALIGN = (c) =>
    c.startsWith(':') && c.endsWith(':') ? 'center' : c.endsWith(':') ? 'right' : c.startsWith(':') ? 'left' : '';
  // a table of the same width in every row, empty cells added
  function evenTable(table) {
    table.side = Boolean(table.side);
    table.caption = table.caption || [];
    const width = Math.max(table.align.length, ...table.rows.map((r) => r.length), 1);
    table.rows = table.rows.map((r) => r.concat(Array.from({ length: width - r.length }, () => [])));
    table.align = table.align.concat(Array(Math.max(0, width - table.align.length)).fill('')).slice(0, width);
    return table;
  }
  function tableOf(lines) {
    const table = { kind: 'table', rows: [], head: false, side: false, align: [], caption: [] };
    if (!lines[0].trim().startsWith('|')) table.caption = MARKUP.parse(lines.shift().trim().slice(1).trim());
    let aligned = false;
    lines.forEach((line, i) => {
      const cells = rowCells(line);
      if (!dashes(cells)) return void table.rows.push(cells.map((c) => MARKUP.parse(c)));
      if (i > 1 || aligned) return; // a row of dashes elsewhere is none
      aligned = true;
      table.head = i === 1;
      table.side = cells[0].includes('=');
      table.align = cells.map(ALIGN);
    });
    return evenTable(table);
  }
  // the lines of a table: its caption, a row per line, the row of dashes below the head (or above a table without one
  // that aligns its columns or has a column of heads)
  function tableText(table) {
    const cell = (runs) => MARKUP.toMarkup(flat(runs)).replace(/\|/g, '\\|');
    const row = (cells) => ('| ' + cells.map(cell).join(' | ') + ' |').replace(/ {2}\|/g, ' |');
    const dash = (a, i) => {
      const marks = { left: ':--', center: ':-:', right: '--:' }[a] || '---';
      return i === 0 && table.side ? marks.replace(/-/g, '=') : marks;
    };
    const line = '|' + table.align.map(dash).join('|') + '|';
    const rows = table.rows.map(row);
    if (!rows.length) return '';
    if (table.head) rows.splice(1, 0, line);
    else if (table.side || table.align.some(Boolean)) rows.unshift(line);
    const caption = MARKUP.toMarkup(flat(table.caption || []));
    if (caption) rows.unshift(': ' + caption);
    return rows.join('\n');
  }

  // The blocks of a text in the block syntax.
  function parse(text) {
    const out = [];
    for (let para of String(text)
      .replace(/\r\n?/g, '\n')
      .split(/\n[ \t]*\n/)) {
      para = para.trim();
      if (!para) continue;
      const lines = para.split('\n');
      if (ESCAPED.test(para)) out.push(textBlock('p', joinLines(para.slice(1).split('\n'))));
      else if (para.startsWith('### ')) out.push(textBlock('h3', norm(para.slice(4))));
      else if (para.startsWith('## ')) out.push(textBlock('h2', norm(para.slice(3))));
      else if (lines.every((l) => l.startsWith('> ')))
        out.push(textBlock('quote', joinLines(lines.map((l) => l.slice(2)))));
      else if (lines.slice(lines.length > 1 && captionLine(lines[0]) ? 1 : 0).every((l) => l.trim().startsWith('|')))
        out.push(tableOf(lines));
      else if (lines.every((l) => LIST_LINE.test(l))) {
        const items = listItems(lines);
        out.push({ kind: items[0].kind, items });
      } else out.push(textBlock('p', joinLines(lines)));
    }
    return out;
  }

  // ---- Writing it ---------------------------------------------------------------------------------------------------
  // The runs with their line breaks as spaces: a heading and an item of a list have none.
  const flat = (runs) => runs.map((r) => (r.t.includes('\n') ? { ...r, t: r.t.replace(/\n/g, ' ') } : r));

  // The items of a list, each depth at most one more than the one before, the first 0, empty ones left out.
  function tidyItems(items) {
    const out = [];
    for (const item of items) {
      if (!MARKUP.textOf(item.runs).trim()) continue;
      const depth = Math.min(item.depth, out.length ? out[out.length - 1].depth + 1 : 0, MAX_DEPTH);
      out.push({ ...item, depth });
    }
    return out;
  }

  // The lines of a list: an item inside another one indented to where the text of that one begins ("- " two, "1. "
  // three), the numbers counted per list from the one it begins with.
  function listText(items) {
    const lines = [];
    const column = [0],
      number = [],
      kind = [];
    tidyItems(items).forEach((item, i, all) => {
      const depth = item.depth;
      if (i === 0 || all[i - 1].depth < depth) {
        kind[depth] = item.kind;
        number[depth] = item.start || 1;
      } else number[depth]++;
      const marker = kind[depth] === 'ol' ? number[depth] + '.' : '-';
      column[depth + 1] = column[depth] + marker.length + 1;
      lines.push(' '.repeat(column[depth]) + marker + ' ' + MARKUP.toMarkup(flat(item.runs)));
    });
    return lines.join('\n');
  }

  // The blocks in the block syntax, each with its inline marks.
  function write(blocks) {
    const parts = [];
    for (const block of blocks) {
      if (block.kind === 'table') {
        const t = tableText(evenTable({ ...block, align: block.align || [] }));
        if (t) parts.push(t);
        continue;
      }
      if (block.items) {
        const t = listText(block.items);
        if (t) parts.push(t);
        continue;
      }
      const heading = block.kind === 'h2' || block.kind === 'h3';
      let t = MARKUP.toMarkup(heading ? flat(block.runs) : block.runs);
      if (!t) continue;
      const attrs = [block.anchor ? '#' + block.anchor : '', block.style ? '.' + block.style : ''].filter(Boolean);
      if (attrs.length) t += ' {' + attrs.join(' ') + '}';
      if (block.kind === 'h2') t = '## ' + t;
      else if (block.kind === 'h3') t = '### ' + t;
      else if (block.kind === 'quote') t = '> ' + t.replace(/\n/g, '\n> ');
      else if (MARKER.test(t)) t = '\\' + t;
      parts.push(t);
    }
    return parts.join('\n\n');
  }

  // ---- Reading HTML from the clipboard ------------------------------------------------------------------------------
  const BLOCK_TAGS =
    /^(ADDRESS|ARTICLE|ASIDE|BLOCKQUOTE|CENTER|DD|DIV|DL|DT|FIELDSET|FIGCAPTION|FIGURE|FOOTER|FORM|H[1-6]|HEADER|HR|MAIN|NAV|P|PRE|SECTION|TABLE|TBODY|TFOOT|THEAD|TR)$/;
  const SKIP_TAGS =
    /^(AUDIO|BUTTON|CANVAS|EMBED|HEAD|IFRAME|IMG|INPUT|LINK|META|NOSCRIPT|OBJECT|O:P|PICTURE|SCRIPT|SELECT|STYLE|SVG|TEMPLATE|TEXTAREA|TITLE|VIDEO)$/;
  // a background that is none: transparent, white
  const NO_BACKGROUND =
    /^(|none|transparent|initial|inherit|white|#fff|#ffffff|rgba?\(\s*255,\s*255,\s*255\s*(,\s*1\s*)?\)|rgba\(.*,\s*0\s*\))$/i;
  const TIGHT = MARKUP.SUP | MARKUP.SUB;
  // the marks with bit on (superscript takes subscript away, and the other way round)
  const withMark = (marks, bit) => (bit & TIGHT ? (marks & ~TIGHT) | bit : marks | bit);
  // the mark of an element by its name
  const TAG_MARKS = {
    B: MARKUP.STRONG,
    STRONG: MARKUP.STRONG,
    I: MARKUP.EM,
    EM: MARKUP.EM,
    CITE: MARKUP.EM,
    DFN: MARKUP.EM,
    S: MARKUP.STRIKE,
    STRIKE: MARKUP.STRIKE,
    DEL: MARKUP.STRIKE,
    MARK: MARKUP.HIGHLIGHT,
    SUP: MARKUP.SUP,
    SUB: MARKUP.SUB,
    CODE: MARKUP.CODE,
    KBD: MARKUP.CODE,
    SAMP: MARKUP.CODE,
    TT: MARKUP.CODE,
  };
  // the marks of a style: [mark, its value, what turns it on, what turns it off]
  const STYLE_MARKS = [
    // Google Docs: <b style="font-weight:normal">
    [MARKUP.STRONG, (st) => st.fontWeight, /^(bold|bolder|[6-9]00)$/, /^(normal|lighter|[1-5]00)$/],
    [MARKUP.EM, (st) => st.fontStyle, /^(italic|oblique)/, /^normal$/],
    [MARKUP.STRIKE, (st) => st.textDecoration + ' ' + st.textDecorationLine, /line-through/, null],
    [MARKUP.SUP, (st) => st.verticalAlign, /^super/, null],
    [MARKUP.SUB, (st) => st.verticalAlign, /^sub/, null],
  ];
  // highlighted: a background on a piece of the text (one on a block is the design of the page it comes from), the
  // highlighter of Word
  const highlighted = (el) =>
    (el.nodeName === 'SPAN' || el.nodeName === 'FONT') &&
    (!NO_BACKGROUND.test(String(el.style.backgroundColor || '').trim()) ||
      /mso-highlight\s*:\s*(?!none)\w/i.test(el.getAttribute('style') || ''));

  // the marks an element adds to (or takes from) those around it, by its name and its style
  function marksOf(el, marks) {
    marks = withMark(marks, TAG_MARKS[el.nodeName] || 0);
    const st = el.style || {};
    for (const [bit, value, on, off] of STYLE_MARKS) {
      const v = String(value(st) || '');
      if (on.test(v)) marks = withMark(marks, bit);
      else if (off && off.test(v)) marks &= ~bit;
    }
    return highlighted(el) ? marks | MARKUP.HIGHLIGHT : marks;
  }

  // the target of a link, where the text may have it: a link of the page (its data-camus-href, when it comes from the
  // editor itself), a web or e-mail address, a number to call; one within the page it comes from is none
  function linkOf(el) {
    const href = (el.dataset && el.dataset.camusHref) || el.getAttribute('href') || '';
    if (href.startsWith('#') || !MARKUP.TARGET.test(href)) return null;
    return el.getAttribute('target') === '_blank' ? { href, blank: true } : { href };
  }
  // the style an element has (the class style-<name> a page of Camus gives it, see theme.StyleClass), '' for none
  function styleOf(el) {
    const m = /(?:^|\s)style-([A-Za-z0-9_-]+)(?:\s|$)/.exec(el.getAttribute('class') || '');
    return m ? m[1] : '';
  }
  // the language of the text in a span or a link, as its attribute lang says it ('' for none, or one the markup cannot
  // say: Word writes "DE"); that of a whole block or page is the language of the page it comes from
  function langOf(el) {
    const lang = (el.nodeName === 'SPAN' || el.nodeName === 'A') && el.getAttribute('lang');
    return lang && MARKUP.LANG.test(lang) ? lang : '';
  }
  // the link, the style and the language of the text in an element: its own, else those around it (null for none)
  function spanOf(el, around) {
    const a = (el.nodeName === 'A' && linkOf(el)) || (around && around.a) || null;
    const s = styleOf(el) || (around && around.s) || '';
    const l = langOf(el) || (around && around.l) || '';
    return a || s || l ? { a, s, l } : null;
  }

  // A list paragraph of Word ("mso-list: l0 level2 lfo1"): its depth, and whether it is numbered (by what Word puts in
  // front of it, in a span "mso-list: Ignore": a number or a letter, else a bullet).
  function wordListItem(el) {
    const level = /mso-list:\s*l\d+\s+level(\d+)/i.exec(el.getAttribute('style') || '');
    if (!level) return null;
    const bullet = [...el.querySelectorAll('span')].find((s) =>
      /mso-list:\s*ignore/i.test(s.getAttribute('style') || ''),
    );
    const numbered = !!bullet && /^\s*[0-9a-zA-Z]{1,4}[.)]/.test(bullet.textContent);
    return { depth: Number(level[1]) - 1, kind: numbered ? 'ol' : 'ul' };
  }
  // what is no text: scripts, images, form fields, what is hidden, the numbers and bullets of Word
  const skipped = (el) =>
    SKIP_TAGS.test(el.nodeName) ||
    el.hidden ||
    /mso-list:\s*ignore|display\s*:\s*none/i.test(el.getAttribute('style') || '');

  // The blocks of HTML (as DOMParser reads it: nothing in it runs or loads).
  function fromHTML(html) {
    const doc = new DOMParser().parseFromString(String(html), 'text/html');
    const out = [];
    let cur = null; // the block or the item being read: {kind, runs, style?} or {item: true, depth, kind, runs, start?}
    let list = null; // the list being read: {items}
    let quote = 0; // inside a quote
    let pre = 0; // inside preformatted text
    let cell = 0; // inside a cell of a table
    let grid = 0; // inside a cell of a table read as a table (see tableFrom): everything in it is its text

    function endBlock() {
      if (!cur) return;
      const runs = MARKUP.normalize(cur.runs);
      if (MARKUP.textOf(runs).trim()) {
        const { item, depth, kind, start, style } = cur;
        if (!item) out.push(style ? { kind, runs, style } : { kind, runs });
        else list.items.push(start ? { depth, kind, runs, start } : { depth, kind, runs });
      }
      cur = null;
    }
    function endList() {
      endBlock();
      if (list && list.items.length) {
        const items = tidyItems(list.items);
        out.push({ kind: items[0].kind, items });
      }
      list = null;
    }
    function startBlock(kind) {
      endBlock();
      if (list) endList();
      cur = { kind: quote && kind === 'p' ? 'quote' : kind, runs: [] };
    }
    function startItem(depth, kind) {
      endBlock();
      if (!list) list = { items: [] };
      cur = { item: true, depth: Math.max(0, Math.min(depth, MAX_DEPTH)), kind, runs: [] };
    }
    // a space between two pieces of one block (the paragraphs of an item of a list, the cells of a row)
    function gap(t) {
      if (cur && cur.runs.length) cur.runs.push({ t, m: 0 });
    }
    // the text t with the marks and the link, style and language around it (span: {a, s, l} or null, see spanOf)
    function text(t, marks, span) {
      if (!pre) t = t.replace(/[\t\n\r\f ]+/g, ' ');
      if (!t || (!cur && !t.trim())) return;
      if (!cur) startBlock('p');
      const run = (piece, m) => MARKUP.run(piece, m, span && span.a, span && span.s, span && span.l);
      if (!pre) return void cur.runs.push(run(t, marks));
      // preformatted: its lines keep their breaks and are code (a line break is not)
      t.split('\n').forEach((line, i) => {
        if (i) cur.runs.push({ t: '\n', m: 0 });
        if (line) cur.runs.push(run(line, marks | MARKUP.CODE));
      });
    }

    // depth: the depth a list met in node gets
    function walk(node, marks, link, depth) {
      for (const child of node.childNodes)
        if (child.nodeType === 3) text(child.nodeValue, marks, link);
        else if (child.nodeType === 1 && !skipped(child)) element(child, marks, link, depth);
    }
    function element(el, marks, link, depth) {
      const tag = el.nodeName;
      if (tag === 'BR') {
        if (cur) cur.runs.push({ t: cur.item || cell ? ' ' : '\n', m: 0 });
      } else if (tag === 'UL' || tag === 'OL') listOf(el, marks, link, depth);
      else if (wordListItem(el)) wordItem(el, marks, link);
      else if (tag === 'TABLE' && !cell && !(cur && cur.item)) tableFrom(el, marks, link, depth);
      else if (tag === 'TD' || tag === 'TH') cellOf(el, marks, link, depth);
      else if (/^(LI|DT|DD)$/.test(tag)) {
        if (grid) return asText(el, marks, link, depth);
        startBlock('p');
        walk(el, marksOf(el, marks), link, depth);
        endBlock();
      } else if (BLOCK_TAGS.test(tag)) blockOf(el, marks, link, depth);
      else walk(el, marksOf(el, marks), spanOf(el, link), depth);
    }
    // a list (or an item) in a cell of a table: its text, after a space
    function asText(el, marks, link, depth) {
      gap(' ');
      walk(el, marksOf(el, marks), link, depth);
    }
    function listOf(el, marks, link, depth) {
      if (grid) return asText(el, marks, link, depth);
      if (cur && !cur.item) endBlock();
      const kind = el.nodeName === 'OL' ? 'ol' : 'ul';
      const start = Number(el.getAttribute('start'));
      let first = true;
      for (const li of el.children) {
        // Google Docs puts a list in a list beside the items, and the depth of an item in aria-level
        if (li.nodeName === 'UL' || li.nodeName === 'OL') listOf(li, marks, link, depth + 1);
        if (li.nodeName !== 'LI' || skipped(li)) continue;
        const aria = Number(li.getAttribute('aria-level'));
        startItem(aria > 0 ? aria - 1 : depth, kind);
        if (first && kind === 'ol' && start > 1) cur.start = start;
        first = false;
        const self = cur;
        walk(li, marks, link, cur.depth + 1);
        if (cur === self) endBlock();
      }
      if (!depth) endList();
    }
    function wordItem(el, marks, link) {
      if (grid) return asText(el, marks, link, 0);
      const word = wordListItem(el);
      if (cur && !cur.item) endBlock();
      startItem(word.depth, word.kind);
      walk(el, marksOf(el, marks), link, word.depth + 1);
      endBlock();
    }
    // A table: its caption, its rows, each with the text of its cells, the first its head where it is in <thead> or
    // all <th>, the first column the head of the rows where the first cell of every other row is a <th>; the alignment
    // of a column from its first cell. A table of one column (one that lays out a page, say) is its text.
    function tableFrom(el, marks, link, depth) {
      const rows = [...el.rows].filter((tr) => !skipped(tr) && tr.cells.length);
      if (Math.max(0, ...rows.map((tr) => tr.cells.length)) < 2) return blockOf(el, marks, link, depth);
      endBlock();
      if (list) endList();
      // the runs of a cell or of the caption, everything in it its text
      const textOf = (part) => {
        cur = { kind: 'p', runs: [] };
        cell++;
        grid++;
        walk(part, marksOf(part, marks), link, depth);
        grid--;
        cell--;
        const runs = flat(MARKUP.normalize(cur.runs));
        cur = null;
        return runs;
      };
      const caption = el.caption && !skipped(el.caption) ? textOf(el.caption) : [];
      const table = { kind: 'table', rows: [], head: false, side: false, align: [], caption };
      const firsts = []; // whether the first cell of each row is a <th>
      for (const tr of rows) {
        const cells = [...tr.cells].map(textOf);
        if (cells.every((runs) => !MARKUP.textOf(runs).trim())) continue;
        firsts.push(tr.cells[0].nodeName === 'TH');
        if (!table.rows.length) {
          table.head = tr.parentElement.nodeName === 'THEAD' || [...tr.cells].every((td) => td.nodeName === 'TH');
          table.align = [...tr.cells].map((td) => {
            const a = String(td.style.textAlign || td.getAttribute('align') || '').toLowerCase();
            return a === 'center' || a === 'right' ? a : '';
          });
        }
        table.rows.push(cells);
      }
      if (table.head) firsts.shift();
      table.side = firsts.length > 0 && firsts.every(Boolean);
      if (table.rows.length) out.push(evenTable(table));
    }
    // a cell of a table inside a cell (or one without a table): its text, after a space
    function cellOf(el, marks, link, depth) {
      if (!cur) startBlock('p');
      else gap(' ');
      cell++;
      walk(el, marksOf(el, marks), link, depth);
      cell--;
    }
    function blockOf(el, marks, link, depth) {
      const tag = el.nodeName;
      // a paragraph inside an item of a list or a cell of a table is a piece of it
      const inside = cur && (grid || ((cur.item || cell) && !/^(H[1-6]|BLOCKQUOTE|PRE|TABLE|TR)$/.test(tag)));
      if (tag === 'BLOCKQUOTE') quote++;
      if (tag === 'PRE') pre++;
      if (inside) gap(' ');
      else if (/^(TABLE|TBODY|THEAD|TFOOT|TR)$/.test(tag)) endBlock();
      else {
        startBlock(/^H[12]$/.test(tag) ? 'h2' : /^H[3-6]$/.test(tag) ? 'h3' : 'p');
        if (styleOf(el)) cur.style = styleOf(el);
      }
      walk(el, marksOf(el, marks), link, depth);
      if (!inside) endBlock();
      if (tag === 'BLOCKQUOTE') quote--;
      if (tag === 'PRE') pre--;
    }

    if (doc.body) walk(doc.body, 0, null, 0);
    endList();
    endBlock();
    return out;
  }

  // The blocks of HTML from the clipboard, when they say more than its text: a mark, a link, a heading, a list, a
  // quote. Null when they don't, so that what is pasted as plain text (the block syntax from a text editor, say) stays
  // as it is.
  function fromClipboard(html) {
    if (!html) return null;
    const blocks = fromHTML(html);
    const rich = blocks.some(
      (b) => b.items || b.rows || b.kind !== 'p' || b.style || b.runs.some((r) => r.m || r.a || r.s || r.l),
    );
    return rich ? blocks : null;
  }

  C.textblocks = { MAX_DEPTH, parse, write, fromHTML, fromClipboard, tidyItems, flat, evenTable };
})();
