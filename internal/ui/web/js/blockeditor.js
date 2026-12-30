// Running text made of blocks (paragraphs, headings, quotes, lists, tables), with the marks and links in it, edited as
// it looks: in the page (inline/blocks.js) and in the form (js/blockfield.js). blockEditor(E) gives setupBlocks for an
// environment E, which has the runs of js/runs.js and what its editor adds: h, icon, t and LANG for what it shows,
// norm, siteInfo (the site, with the styles of its theme), sitePages (what a link can lead to), fields (the editable
// fields, by path: setupBlocks adds its text there), changed (a change was made), leaveField (the focus left a text),
// idTaken (whether an anchor's name is the id of an element around the text; else the document's ids count), boxedTools
// (the text is in a box of the form: its toolbar is no wider than it), choosePage (the choice of a page for a link) and
// textTools (what else the toolbar of a block has in the page, see inline/texttools.js).
(function () {
  'use strict';
  // Puts a toolbar over the page, above the element el it is for.
  function placeAbove(toolbar, el) {
    const rect = el.getBoundingClientRect(),
      scrollX = window.scrollX,
      scrollY = window.scrollY;
    // measured at the edge of the window: how wide a toolbar of several rows gets depends on the room beside it
    toolbar.style.left = scrollX + 'px';
    const width = toolbar.offsetWidth,
      height = toolbar.offsetHeight;
    // in the window: a block near its right edge (or a narrow window, where the toolbar takes two rows) moves it to
    // the left; in a language written from right to left the toolbar starts at the right of the block
    const start = getComputedStyle(toolbar).direction === 'rtl' ? rect.right - width : rect.left;
    const left = Math.max(
      4,
      Math.min(start + scrollX, scrollX + (document.documentElement.clientWidth || window.innerWidth) - width - 4),
    );
    let top = Math.max(4, rect.top + scrollY - height - 8);
    // Above the block it may lie on the toolbar of an element (top right in the element, or above the edge of
    // columns): in a narrow column or on a phone the two met, and the block's delete button covered the element's.
    // Then it moves up above that toolbar (and the next one, for the first text in columns). Not below the block:
    // near the bottom of the window that is under the editing bar.
    const coveredTools = (at) =>
      [...document.querySelectorAll('.camus-eltools')]
        .map((other) => other.getBoundingClientRect())
        .find(
          (o) =>
            o.width > 0 &&
            left < o.right + scrollX &&
            left + width > o.left + scrollX &&
            at < o.bottom + scrollY &&
            at + height > o.top + scrollY,
        );
    for (let moves = 0, o; moves < 3 && (o = coveredTools(top)); moves++)
      top = Math.max(4, o.top + scrollY - height - 4);
    toolbar.style.top = top + 'px';
    toolbar.style.left = left + 'px';
  }

  // Menus under a button of the editor E (the styles, "Add block", what the AI service can do), one at a time: the
  // arrow keys go through the items, Escape closes it and calls escape, a click outside closes it and calls outside; it
  // closes as well when the keyboard moves on out of it.
  function menusOf({ LANG, h }) {
    let menuClose = null;
    const closeMenus = () => menuClose && menuClose();
    function openMenu(button, { className, label, items, escape, outside, onClose }) {
      closeMenus();
      document.querySelectorAll('.camus-typemenu').forEach((m) => m.remove());
      const close = () => {
        menu.remove();
        document.removeEventListener('mousedown', onOutside, true);
        menuClose = null;
        if (onClose) onClose();
      };
      const onOutside = (e) => {
        if (menu.contains(e.target) || button.contains(e.target)) return;
        close();
        if (outside) outside();
      };
      const onkeydown = (e) => {
        const all = [...menu.querySelectorAll('button')];
        const at = all.indexOf(document.activeElement);
        const to = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: all.length - 1 }[e.key];
        if (to !== undefined) {
          e.preventDefault();
          all[(to + all.length) % all.length].focus();
        } else if (e.key === 'Escape') {
          e.stopPropagation();
          close();
          if (escape) escape();
        }
      };
      const menu = h(
        'div',
        { class: 'camus-typemenu ' + className, role: 'menu', 'aria-label': label, lang: LANG, onkeydown },
        items,
      );
      document.body.append(menu);
      menu.addEventListener('focusout', (e) => {
        const to = e.relatedTarget;
        if (to && menu.isConnected && !menu.contains(to) && !button.contains(to)) close();
      });
      const box = button.getBoundingClientRect();
      // below the button, or above it where the menu would lie under the end of the window or on the bar of the page
      const bar = document.querySelector('.camus-bar');
      const floor = bar ? bar.getBoundingClientRect().top : window.innerHeight;
      const above = box.top - menu.offsetHeight - 4;
      const fits = box.bottom + 4 + menu.offsetHeight <= floor;
      menu.style.top = window.scrollY + (fits || above < 0 ? box.bottom + 4 : above) + 'px';
      // the menu starts where the button starts: at its left, or at its right in a language written from right to
      // left
      const start = getComputedStyle(menu).direction === 'rtl' ? box.right - menu.offsetWidth : box.left;
      const room = (document.documentElement.clientWidth || window.innerWidth) - menu.offsetWidth - 8;
      menu.style.left = window.scrollX + Math.max(8, Math.min(start, room)) + 'px';
      document.addEventListener('mousedown', onOutside, true);
      menuClose = close;
      return menu;
    }
    return { closeMenus, openMenu };
  }

  function blockEditor(E) {
    const {
      LANG,
      MARKUP,
      caretOf,
      changed,
      fields,
      focusAt,
      h,
      icon,
      insertText,
      leaveField,
      lengthOf,
      makeEditable,
      norm,
      readRuns,
      setCaret,
      setSelection,
      siteInfo,
      sitePages,
      t,
      textTools,
      writeRuns,
    } = E;
    // whether an element of the page around the text has the id an anchor is to have
    const idTaken = E.idTaken || ((name) => document.getElementById(name));
    // whether the text stands in a box of its own (the form), not in the page
    const boxedTools = !!E.boxedTools;
    // the choice of a page for a link, by folder and with a search: its target (ref:/…), or null
    const choosePage = E.choosePage;

    const TB = window.Camus.textblocks;
    const KINDS = { p: 'p', h2: 'h2', h3: 'h3', quote: 'blockquote' };
    const LABEL = {
      p: t('Paragraph'),
      h2: t('Heading'),
      h3: t('Subheading'),
      quote: t('Quote'),
      ul: t('List'),
      ol: t('Numbered list'),
      table: t('Table'),
    };
    const PLACEHOLDER = t('Write text …');
    const BREAKS = { p: true, quote: true }; // the blocks whose text can have a line break (Shift+Enter)
    const isListKind = (kind) => kind === 'ul' || kind === 'ol';
    // the languages a passage in another one is written in most often, after those of the site (see openLanguage)
    const COMMON_LANGUAGES = [
      'en',
      'de',
      'fr',
      'es',
      'it',
      'nl',
      'pt',
      'pl',
      'cs',
      'da',
      'sv',
      'tr',
      'uk',
      'ru',
      'ar',
      'la',
    ];

    // ---- Blocks (paragraphs, headings, quotes, lists) ---------------------------------------------------------------
    // The blocks of a text: the children of its element that are blocks. The "Add block" row sits at the end inside the
    // same element (so that it lines up with the text in every theme) and is not one.
    const blocksIn = (container) => [...container.children].filter((n) => n.dataset.camusBlock);
    const isBlock = (node) => !!(node && node.dataset && node.dataset.camusBlock);
    const isList = (block) => !!block && isListKind(block.dataset.camusBlock);
    const isTable = (block) => !!block && block.dataset.camusBlock === 'table';
    // a paragraph, a heading or a quote: a block of one text, which can have an anchor and a style
    const isText = (block) => !!block && !isList(block) && !isTable(block);
    const ALIGNS = ['', 'center', 'right']; // the alignments of a column, in the order a click goes through them

    // ---- Styles: a paragraph, a heading or a quote can have one ("{.name}" at its end), and so can a span of text in
    // it ("[text]{.name}", see js/markup.js); both are the class style-<name> in the page. The menus offer the styles
    // of the site's theme (theme.Styles).
    const STYLE_CLASS = /(?:^|\s)style-([A-Za-z0-9_-]+)(?:\s|$)/;
    const styleOfNode = (node) => {
      const m = STYLE_CLASS.exec(node.getAttribute('class') || '');
      return m ? m[1] : undefined;
    };
    function setBlockStyle(block, name) {
      for (const c of [...block.classList]) if (c.startsWith('style-')) block.classList.remove(c);
      if (name) {
        block.classList.add('style-' + name);
        block.dataset.camusStyle = name;
      } else delete block.dataset.camusStyle;
    }
    // the styles of the theme for blocks or for text (key "blocks" or "text")
    const themeStyles = async (key) => ((await siteInfo()).styles || {})[key] || [];

    // ---- Lists ------------------------------------------------------------------------------------------------------
    // In the page a list inside a list stands in an item of it, as the themes show it; each item has its text in an
    // editable element of its own (data-camus-item). While it is edited, a list is its items in their order, each with
    // its depth (as in js/textblocks.js), and every change of its shape builds it anew from them.

    // The items as they may stand: the first at depth 0, each at most one deeper than the one before; the kind of a
    // list and the number it begins with are those of its first item.
    function tidyDepths(items) {
      const out = [];
      const kinds = [];
      for (const item of items) {
        const prev = out[out.length - 1];
        const depth = Math.max(0, Math.min(item.depth, prev ? prev.depth + 1 : 0, TB.MAX_DEPTH));
        const first = !prev || prev.depth < depth;
        if (first) kinds[depth] = item.kind;
        const next = { depth, kind: first ? item.kind : kinds[depth], runs: item.runs };
        if (first && item.start > 1) next.start = item.start;
        out.push(next);
      }
      return out;
    }
    // the first item of the list item i stands in
    function groupStart(items, i) {
      let j = i;
      while (j > 0 && items[j - 1].depth >= items[i].depth) j--;
      return j;
    }
    // the last of the items inside item i (i itself when there are none)
    function subtreeEnd(items, i) {
      let j = i;
      while (j + 1 < items.length && items[j + 1].depth > items[i].depth) j++;
      return j;
    }
    // an item can go into the list of the item before it at its depth (Tab) …
    const canIndent = (items, i) => i > 0 && items[i - 1].depth >= items[i].depth && items[i].depth < TB.MAX_DEPTH;
    // … and back out of it (Shift+Tab)
    const canOutdent = (items, i) => items[i].depth > 0;

    // the runs split at their line breaks: one per line
    function splitLines(runs) {
      const text = MARKUP.textOf(runs);
      const out = [];
      for (let i = 0, from = 0; i <= text.length; i++)
        if (i === text.length || text[i] === '\n') {
          out.push(MARKUP.slice(runs, from, i));
          from = i + 1;
        }
      return out;
    }

    // a table of the page (<div class="text-table"><table>, see internal/theme/tables.go): its rows with the runs of
    // their cells, whether its first row is its head (in <thead>), whether its first column heads the rows (<th> in
    // <tbody>), the alignment of its columns (on the cells of its first row), its caption
    function tableFromPage(node) {
      const grid = node.nodeName === 'TABLE' ? node : node.querySelector(':scope > table');
      const rows = [...grid.rows];
      const body = rows.filter((tr) => tr.parentElement.nodeName !== 'THEAD');
      return {
        kind: 'table',
        head: !!(rows[0] && rows[0].parentElement.nodeName === 'THEAD'),
        side: body.length > 0 && body.every((tr) => tr.cells[0] && tr.cells[0].nodeName === 'TH'),
        caption: grid.caption ? MARKUP.normalize(readRuns(grid.caption)) : [],
        align: rows.length
          ? [...rows[0].cells].map((td) =>
              ['center', 'right', 'left'].includes(td.style.textAlign) ? td.style.textAlign : '',
            )
          : [],
        rows: rows.map((tr) => [...tr.cells].map((td) => MARKUP.normalize(readRuns(td)))),
      };
    }

    // The items of a list in the page as the server shows it: the text of each item without the lists in it.
    function itemsFromPage(list, depth, out) {
      let first = true;
      for (const li of list.children) {
        if (li.nodeName !== 'LI') continue;
        const text = li.cloneNode(true);
        for (const inner of text.querySelectorAll('ul, ol')) inner.remove();
        const item = { depth, kind: list.nodeName === 'OL' ? 'ol' : 'ul', runs: MARKUP.normalize(readRuns(text)) };
        const start = Number(list.getAttribute('start'));
        if (first && item.kind === 'ol' && start > 1) item.start = start;
        first = false;
        out.push(item);
        for (const inner of li.children)
          if (inner.nodeName === 'UL' || inner.nodeName === 'OL') itemsFromPage(inner, depth + 1, out);
      }
      return out;
    }

    // The anchors of this page (the blocks of all its texts), and the pages of the site (sitePages): what a link can
    // lead to.
    const pageAnchors = () =>
      [...document.querySelectorAll('.camus-blocks > [data-camus-anchor]')].map((b) => ({
        name: b.dataset.camusAnchor,
        text: norm(b.textContent).slice(0, 60),
        block: b,
      }));
    const linkTarget = (raw) =>
      MARKUP.targetOf(
        raw,
        pageAnchors().map((x) => x.name),
      );
    // the text of a new link: the title of the page, the text of the block with the anchor, the address without its
    // scheme
    async function linkLabel(target) {
      if (target.startsWith('ref:')) {
        const page = (await sitePages()).find((pg) => 'ref:' + pg.url === target.split('#')[0]);
        if (page && page.title) return page.title;
      }
      if (target.startsWith('#')) {
        const a = pageAnchors().find((x) => '#' + x.name === target);
        if (a && a.text) return a.text;
      }
      return target.replace(/^(https?:\/\/|mailto:|tel:|ref:|lib:)/, '');
    }
    const slug = MARKUP.slug;

    // The text in container as blocks to edit; path names it in fields. blocks: the blocks it begins with (as
    // js/textblocks.js has them); without them, those the page shows in the container.
    function setupBlocks(container, path, blocks) {
      container.classList.add('camus-field', 'camus-blocks');
      const { closeMenus, openMenu } = menusOf(E);
      // The form draws its text anew now and then (after an undo, in another mode): once the text is gone from the
      // document, its listeners on the document and its toolbar go too.
      const listeners = [];
      const listen = (type, fn) => {
        const each = (e) => (container.isConnected ? fn(e) : dispose());
        document.addEventListener(type, each);
        listeners.push([type, each]);
      };
      function dispose() {
        for (const [type, fn] of listeners) document.removeEventListener(type, fn);
        listeners.length = 0;
        if (tools) tools.remove();
        closeMenus();
      }
      // read when needed: translateTheme() may change it
      const placeholder = () => container.dataset.camusPlaceholder || PLACEHOLDER;
      let current = null; // block that has the focus right now
      let currentEd = null; // and the editable element in it (a list has one per item)
      let tools = null;
      let add = null; // the "Add block" row, the last child of the text once it is built
      // What the text typed next gets, at the place at in the editable ed: the marks m switched at a caret outside a
      // word (Ctrl+B, then typing), and the link it goes into (see "Typing in a link").
      let pending = null; // {ed, at, m, link, over}
      let composing = false; // an input method puts a word together at the caret (an accent, Japanese, most phones)

      // ---- Building a block
      function bindEditable(editEl, block) {
        makeEditable(editEl, LABEL[block.dataset.camusBlock] || t('Block'));
        editEl.addEventListener('blur', () => {
          tidy(editEl);
          leaveField();
        });
        let typed = editEl.textContent; // the text before the last input: a shortcut is one typed just now
        editEl.addEventListener('input', (e) => {
          if (!editEl.textContent.trim() && editEl.children.length) editEl.textContent = '';
          if (/^delete/.test(e.inputType || '')) tookBack(editEl);
          const was = typed;
          typed = editEl.textContent;
          shortcut(editEl, block, was);
          changed();
        });
        editEl.addEventListener('beforeinput', (e) => beforeTyping(e, editEl));
        editEl.addEventListener('compositionstart', () => beforeComposing(editEl));
        editEl.addEventListener('compositionend', () => composed(editEl));
        editEl.addEventListener('mousedown', leaveLink);
        editEl.addEventListener('keydown', (e) => onKey(e, editEl, block));
        editEl.addEventListener('paste', (e) => onPaste(e, editEl, block));
        editEl.addEventListener('focus', () => {
          composing = false; // a word given up without an end
          current = block;
          currentEd = editEl;
          showTools(block);
        });
      }

      function makeBlock(kind, data) {
        if (isListKind(kind)) return makeList((data && data.items) || [{ depth: 0, kind, runs: [] }]);
        if (kind === 'table') return makeTable(data && data.rows ? data : NEW_TABLE());
        const block = h(KINDS[kind] || 'p');
        const runs = (data && data.runs) || [];
        writeRuns(block, BREAKS[kind] ? runs : TB.flat(runs));
        block.dataset.camusBlock = kind;
        bindEditable(block, block);
        if (data && data.anchor) block.dataset.camusAnchor = data.anchor;
        if (data && data.style) setBlockStyle(block, data.style);
        if (kind === 'p') block.setAttribute('data-camus-placeholder', placeholder());
        return block;
      }

      // a list of the items (see tidyDepths), the lists inside it in its items
      function makeList(items) {
        items = tidyDepths(items.length ? items : [{ depth: 0, kind: 'ul', runs: [] }]);
        const tag = (kind) => (kind === 'ol' ? 'ol' : 'ul');
        const root = h(tag(items[0].kind));
        root.dataset.camusBlock = items[0].kind;
        const lists = [root]; // the list each depth adds to now
        const lis = []; // the last item of each depth
        for (const item of items) {
          const depth = item.depth;
          lists.length = Math.min(lists.length, depth + 1);
          if (!lists[depth]) lis[depth - 1].append((lists[depth] = h(tag(item.kind))));
          if (item.start > 1) lists[depth].setAttribute('start', String(item.start));
          const ed = h('span', { 'data-camus-item': '' });
          writeRuns(ed, TB.flat(item.runs));
          bindEditable(ed, root);
          // a click beside the text of an item (on its number, say) puts the caret at its end
          const li = h('li', { onmousedown: (e) => e.target === li && (e.preventDefault(), focusAt(ed)) }, ed);
          lists[depth].append(li);
          lis[depth] = li;
        }
        return root;
      }

      // ---- Tables: a cell is an editable of its own, with the marks and links of a line of text, and so is the
      // caption; the alignment of a column is on its cells (as the page shows it, see internal/theme/tables.go). A
      // caption switched on and left empty is none when the text is written.
      const NEW_TABLE = () => ({
        head: true,
        align: ['', ''],
        rows: [
          [[], []],
          [[], []],
        ],
      });
      function makeTable(table) {
        const captioned = Boolean(table.captioned || (table.caption && table.caption.length));
        table = TB.evenTable({
          rows: table.rows.map((r) => r.slice()),
          head: !!table.head,
          side: !!table.side,
          align: [...(table.align || [])],
          caption: table.caption || [],
        });
        const grid = h('table');
        const root = h('div', { class: 'text-table' }, grid);
        root.dataset.camusBlock = 'table';
        if (captioned) {
          const caption = h('caption', { 'data-camus-caption': '' });
          writeRuns(caption, TB.flat(table.caption));
          bindEditable(caption, root);
          grid.append(caption);
        }
        // a cell: in the head a <th scope="col">, the first one of a row a <th scope="row"> where the first column
        // heads the rows
        const cell = (head, runs, c) => {
          const scope = head ? 'col' : table.side && c === 0 ? 'row' : null;
          const td = h(scope ? 'th' : 'td', { scope, 'data-camus-cell': '' });
          if (table.align[c]) td.style.textAlign = table.align[c];
          writeRuns(td, TB.flat(runs));
          bindEditable(td, root);
          return td;
        };
        const part = (tag, rows, head) =>
          rows.length &&
          grid.append(
            h(
              tag,
              null,
              rows.map((row) =>
                h(
                  'tr',
                  null,
                  row.map((r, c) => cell(head, r, c)),
                ),
              ),
            ),
          );
        part('thead', table.head ? table.rows.slice(0, 1) : [], true);
        part('tbody', table.head ? table.rows.slice(1) : table.rows, false);
        return root;
      }
      // the cells of a table, row by row
      const cellRows = (block) =>
        [...block.querySelectorAll('tr')].map((tr) => [...tr.querySelectorAll('[data-camus-cell]')]);
      const captionOf = (block) => block.querySelector('[data-camus-caption]');
      // the table as js/textblocks.js has it (and whether its caption is switched on)
      function tableOf(block) {
        const rows = cellRows(block);
        const caption = captionOf(block);
        return {
          kind: 'table',
          head: !!block.querySelector('thead'),
          side: !!block.querySelector('tbody th[scope=row]'),
          align: (rows[0] || []).map((td) =>
            ['left', 'center', 'right'].includes(td.style.textAlign) ? td.style.textAlign : '',
          ),
          rows: rows.map((cells) => cells.map((td) => readRuns(td))),
          caption: caption ? readRuns(caption) : [],
          captioned: !!caption,
        };
      }
      // where a cell is: its row and its column
      function cellAt(block, td) {
        const rows = cellRows(block);
        const row = Math.max(
          0,
          rows.findIndex((cells) => cells.includes(td)),
        );
        return { row, col: Math.max(0, rows[row].indexOf(td)) };
      }
      // the table built anew, the caret in the cell at.row, at.col (at at.offset, else at its end)
      function retable(block, table, at) {
        const nb = makeTable(table);
        block.replaceWith(nb);
        if (current === block) current = nb;
        const rows = cellRows(nb);
        const cells = rows[Math.max(0, Math.min(at.row, rows.length - 1))];
        focusAt(cells[Math.max(0, Math.min(at.col, cells.length - 1))], at.offset);
        changed();
        return nb;
      }
      // what a button of the toolbar does to the table at the cell with the caret
      function tableOp(block, td, op) {
        const table = tableOf(block);
        const { row, col } = cellAt(block, td);
        const width = table.align.length;
        if (op === 'row-add') {
          table.rows.splice(
            row + 1,
            0,
            Array.from({ length: width }, () => []),
          );
          return retable(block, table, { row: row + 1, col, offset: 0 });
        }
        if (op === 'column-add') {
          table.rows.forEach((cells) => cells.splice(col + 1, 0, []));
          table.align.splice(col + 1, 0, '');
          return retable(block, table, { row, col: col + 1, offset: 0 });
        }
        if (op === 'row-delete' || op === 'column-delete') {
          const rowOp = op === 'row-delete';
          if ((rowOp ? table.rows.length : width) < 2) return remove(block);
          if (rowOp) table.rows.splice(row, 1);
          else {
            table.rows.forEach((cells) => cells.splice(col, 1));
            table.align.splice(col, 1);
          }
          return retable(block, table, { row, col });
        }
        if (op === 'head') table.head = !table.head;
        if (op === 'side') table.side = !table.side;
        if (op === 'caption') {
          table.captioned = !table.captioned;
          table.caption = [];
          if (table.captioned) {
            const nb = retable(block, table, { row, col });
            focusAt(captionOf(nb), 0);
            return nb;
          }
        }
        if (op === 'align')
          table.align[col] = ALIGNS[(Math.max(0, ALIGNS.indexOf(table.align[col])) + 1) % ALIGNS.length];
        const caret = caretOf(td);
        return retable(block, table, { row, col, offset: caret ? caret.start : undefined });
      }
      // The keys in a cell of a table: Tab goes to the next cell (after the last one into a new row), Shift+Tab to the
      // one before; Enter to the cell below (after the last row into a new one; in an empty last row it leaves the
      // table for a paragraph after it); the arrows up and down at the edge of a cell to the cell above or below, at
      // the edge of the table on into the block there; Backspace at the start of a cell to the cell before (an empty
      // table goes).
      function tableKey(e, td, block, caret) {
        const plain = !e.ctrlKey && !e.metaKey && !e.altKey;
        const collapsed = caret && caret.collapsed;
        if (td.hasAttribute('data-camus-caption')) return captionKey(e, td, block, caret);
        if (e.key === 'Tab' && plain) tableTab(e, td, block);
        else if (e.key === 'Enter') tableEnter(e, td, block);
        else if (plain && collapsed && e.key === 'ArrowUp' && caret.start === 0) tableArrow(e, td, block, -1);
        else if (plain && collapsed && e.key === 'ArrowDown' && caret.start === lengthOf(td))
          tableArrow(e, td, block, 1);
        else if (e.key === 'Backspace' && collapsed && caret.start === 0) tableBackspace(e, td, block);
        else if (e.key === 'Escape') td.blur();
      }
      // The keys in the caption of a table: Enter, Tab and the arrow down at its end to the first cell, the arrow up at
      // its start into the block before; Backspace in an empty caption takes it away.
      function captionKey(e, caption, block, caret) {
        const first = cellRows(block)[0][0];
        const target = captionTarget(e, caption, caret, first);
        if (e.key === 'Enter' || target) e.preventDefault(); // a caption has one line
        if (target) focusAt(target, target === first ? 0 : undefined);
        else if (e.key === 'Backspace' && caret && caret.collapsed && !lengthOf(caption)) {
          e.preventDefault();
          tableOp(block, first, 'caption');
        } else if (e.key === 'Escape') caption.blur();
      }
      // where a key in the caption takes the caret: the first cell, the editable before the table, or nowhere (null)
      function captionTarget(e, caption, caret, first) {
        if (e.ctrlKey || e.metaKey || e.altKey || !caret) return null;
        if (e.key === 'Enter' || e.key === 'Tab') return e.shiftKey ? null : first;
        if (!caret.collapsed) return null;
        if (e.key === 'ArrowDown' && caret.start === lengthOf(caption)) return first;
        if (e.key === 'ArrowUp' && caret.start === 0) return editableBefore(caption);
        return null;
      }
      // the editable element before one in the text, null for none
      const editableBefore = (ed) => {
        const eds = allEditables();
        return eds[eds.indexOf(ed) - 1] || null;
      };
      function tableTab(e, td, block) {
        e.preventDefault();
        const cells = cellRows(block).flat();
        const i = cells.indexOf(td);
        if (e.shiftKey) {
          if (i > 0) focusAt(cells[i - 1]);
        } else if (i < cells.length - 1) focusAt(cells[i + 1]);
        else focusAt(cellRows(tableOp(block, td, 'row-add')).at(-1)[0], 0); // the first cell of the new last row
      }
      function tableEnter(e, td, block) {
        e.preventDefault();
        if (e.shiftKey) return;
        const rows = cellRows(block);
        const { row, col } = cellAt(block, td);
        if (row < rows.length - 1) return focusAt(rows[row + 1][col], 0);
        const empty = rows[row].every((cell) => !lengthOf(cell));
        if (!empty || rows.length < 2) return tableOp(block, td, 'row-add');
        const table = tableOf(block);
        table.rows.pop();
        const nb = retable(block, table, { row, col });
        const p = makeBlock('p');
        insertAfter(nb, p);
        focusAt(p, 0);
        changed();
      }
      // step -1: up, 1: down
      function tableArrow(e, td, block, step) {
        const rows = cellRows(block);
        const { row, col } = cellAt(block, td);
        const next = rows[row + step];
        let target = next && next[Math.min(col, next.length - 1)];
        if (!target) {
          const eds = allEditables();
          const edge = step < 0 ? rows[0][0] : rows.at(-1).at(-1);
          // (the caption is the editable before the first cell)
          target = eds[eds.indexOf(edge) + step];
        }
        if (!target) return;
        e.preventDefault();
        focusAt(target, step < 0 ? undefined : 0);
      }
      function tableBackspace(e, td, block) {
        e.preventDefault();
        const cells = cellRows(block).flat();
        const i = cells.indexOf(td);
        const caption = captionOf(block);
        if (cells.some((cell) => lengthOf(cell)) || (caption && lengthOf(caption)))
          return i > 0 ? focusAt(cells[i - 1]) : caption && focusAt(caption);
        // an empty table goes, a paragraph takes its place
        const p = makeBlock('p');
        block.replaceWith(p);
        if (current === block) current = p;
        focusAt(p, 0);
        changed();
      }

      const itemEditables = (block) => [...block.querySelectorAll('[data-camus-item]')];
      const editablesOf = (block) =>
        isList(block)
          ? itemEditables(block)
          : isTable(block)
            ? [captionOf(block), ...cellRows(block).flat()].filter(Boolean)
            : [block];
      const allEditables = () => blocksIn(container).flatMap(editablesOf);

      // the items of a list in the page, each with its editable element (ed)
      function itemsOf(block) {
        return itemEditables(block).map((ed) => {
          const li = ed.parentElement;
          const list = li.parentElement;
          let depth = 0;
          for (let n = list; n && n !== block; n = n.parentElement)
            if (n.nodeName === 'UL' || n.nodeName === 'OL') depth++;
          const item = { depth, kind: list.nodeName === 'OL' ? 'ol' : 'ul', runs: readRuns(ed), ed };
          const start = Number(list.getAttribute('start'));
          if (li === list.firstElementChild && item.kind === 'ol' && start > 1) item.start = start;
          return item;
        });
      }
      const itemAt = (items, editEl) =>
        Math.max(
          0,
          items.findIndex((x) => x.ed === editEl),
        );

      // the list built anew from its items, the caret in item focus at offset (at its end without one)
      function relist(block, items, focus, offset) {
        const nb = makeList(items);
        block.replaceWith(nb);
        if (current === block) current = nb;
        const eds = itemEditables(nb);
        if (focus !== undefined) focusAt(eds[Math.max(0, Math.min(focus, eds.length - 1))], offset);
        changed();
        return nb;
      }
      // Item i leaves the list and another block takes its place: the items before it stay a list, those after it are
      // one of their own (the items inside it at its outer level).
      function splitList(block, items, i, nb) {
        const end = subtreeEnd(items, i);
        const up = items[i].depth + 1;
        const before = items.slice(0, i);
        const after = items
          .slice(i + 1, end + 1)
          .map((x) => ({ ...x, depth: x.depth - up }))
          .concat(items.slice(end + 1));
        const parts = [];
        if (before.length) parts.push(makeList(before));
        parts.push(nb);
        if (after.length) parts.push(makeList(after));
        block.replaceWith(...parts);
        if (current === block) current = nb;
        changed();
        return nb;
      }
      // Tab (by 1) and Shift+Tab (by -1): the item goes into the list of the item before it, or back out of it, with
      // the items inside it.
      function indent(block, editEl, by) {
        const items = itemsOf(block);
        const i = itemAt(items, editEl);
        if (by > 0 ? !canIndent(items, i) : !canOutdent(items, i)) return;
        const caret = caretOf(editEl);
        for (let j = i, end = subtreeEnd(items, i); j <= end; j++)
          items[j] = { ...items[j], depth: items[j].depth + by };
        relist(block, items, i, caret ? caret.start : undefined);
      }
      // Enter in an item: a new item after it with the text after the caret. An empty item goes out one level, at the
      // outer level it ends the list: a paragraph takes its place.
      function splitItem(block, editEl) {
        const items = itemsOf(block);
        const i = itemAt(items, editEl);
        if (!MARKUP.textOf(items[i].runs).trim()) {
          if (canOutdent(items, i)) indent(block, editEl, -1);
          else focusAt(splitList(block, items, i, makeBlock('p')), 0);
          return;
        }
        const { head, tail } = splitAt(editEl);
        items[i] = { ...items[i], runs: head };
        items.splice(i + 1, 0, { depth: items[i].depth, kind: items[i].kind, runs: tail });
        relist(block, items, i + 1, 0);
      }
      // Backspace at the start of an item: an item inside another goes out one level; else the first item becomes a
      // paragraph before the list, any other joins the one before it.
      function joinItem(block, editEl) {
        const items = itemsOf(block);
        const i = itemAt(items, editEl);
        if (canOutdent(items, i)) return indent(block, editEl, -1);
        if (i === 0) return focusAt(splitList(block, items, 0, makeBlock('p', { runs: items[0].runs })), 0);
        const at = MARKUP.textOf(items[i - 1].runs).length;
        items[i - 1] = { ...items[i - 1], runs: MARKUP.concat(items[i - 1].runs, items[i].runs) };
        items.splice(i, 1);
        relist(block, items, i - 1, at);
      }

      function insertAfter(ref, block) {
        ref.after(block);
        return block;
      }
      // a new last block goes in front of the "Add block" row
      function appendBlock(block) {
        if (add && add.parentNode === container) add.before(block);
        else container.append(block);
      }

      function ensureOne() {
        if (!blocksIn(container).length) appendBlock(makeBlock('p'));
      }

      // ---- Converting: paragraph ↔ heading ↔ quote ↔ list ↔ table (the marks stay). In a list the item with the caret
      // becomes the block (the list goes on after it), or its list the other kind of list; each line of a paragraph
      // becomes an item. A paragraph or a list becomes a table with a row for each line or item, its text in the first
      // cell; a table becomes a block of each row (an item of a list), its cells one after the other. The caret goes to
      // the end, or to at.
      function convert(block, kind, at) {
        if (kind === 'table' || isTable(block)) return convertTable(block, kind);
        if (isList(block)) {
          const items = itemsOf(block);
          const i = itemAt(items, currentEd);
          if (isListKind(kind)) {
            const g = groupStart(items, i);
            if (items[g].kind === kind) return block;
            items[g] = { ...items[g], kind };
            const caret = caretOf(items[i].ed);
            return relist(block, items, i, caret ? caret.start : at);
          }
          const nb = splitList(block, items, i, makeBlock(kind, { runs: items[i].runs }));
          focusAt(nb, at);
          return nb;
        }
        if (block.dataset.camusBlock === kind) return block;
        const runs = readRuns(block);
        const nb = isListKind(kind)
          ? makeList(splitLines(runs).map((r) => ({ depth: 0, kind, runs: r })))
          : makeBlock(kind, { runs, anchor: block.dataset.camusAnchor, style: block.dataset.camusStyle });
        block.replaceWith(nb);
        if (current === block) current = nb;
        const eds = editablesOf(nb);
        focusAt(eds[eds.length - 1], at);
        changed();
        return nb;
      }
      function convertTable(block, kind) {
        if (block.dataset.camusBlock === kind) return block;
        let made;
        if (kind === 'table') {
          const lines = isList(block) ? itemsOf(block).map((x) => x.runs) : splitLines(readRuns(block));
          const rows = lines.filter((r) => MARKUP.textOf(r).trim()).map((r) => [TB.flat(r), []]);
          while (rows.length < 2) rows.push([[], []]);
          made = [makeTable({ head: true, align: ['', ''], rows })];
        } else {
          const space = [{ t: ' ', m: 0 }];
          const table = tableOf(block);
          const lines = [[table.caption], ...table.rows]
            .map((cells) => cells.filter((r) => MARKUP.textOf(r).trim()))
            .filter((cells) => cells.length)
            .map((cells) => cells.reduce((all, r) => (all.length ? MARKUP.concat(all, space, r) : r), []));
          if (!lines.length) lines.push([]);
          made = isListKind(kind)
            ? [makeList(lines.map((runs) => ({ depth: 0, kind, runs })))]
            : lines.map((runs) => makeBlock(kind, { runs }));
        }
        block.replaceWith(...made);
        const last = made[made.length - 1];
        if (current === block) current = last;
        const eds = editablesOf(made[0]);
        focusAt(kind === 'table' ? eds[0] : editablesOf(last).at(-1));
        changed();
        return last;
      }
      function move(block, dir) {
        const sib = dir < 0 ? block.previousElementSibling : block.nextElementSibling;
        if (!isBlock(sib)) return; // the first, or the last block (after it comes the "Add block" row)
        dir < 0 ? sib.before(block) : sib.after(block);
        focusAt(editablesOf(block)[0]);
        showTools(block);
        changed();
      }
      function remove(block) {
        const neighbor = [block.previousElementSibling, block.nextElementSibling].find(isBlock);
        block.remove();
        ensureOne();
        const target = neighbor || blocksIn(container)[0];
        const eds = editablesOf(target);
        focusAt(eds[eds.length - 1]);
        changed();
      }

      // ---- Shortcuts while typing: "## ", "### ", "> ", "- ", "1. " at the start of a paragraph, just typed (a
      // paragraph that began so already stays one)
      function shortcut(editEl, block, was) {
        if (block.dataset.camusBlock !== 'p') return;
        const marker = /^(#{2,3}|>|-|\*|([0-9]{1,9})\.) /.exec(editEl.textContent);
        if (!marker || String(was).startsWith(marker[0])) return;
        const rest = MARKUP.slice(readRuns(editEl), marker[0].length);
        let nb;
        if (marker[1] === '##' || marker[1] === '###' || marker[1] === '>') {
          const kind = marker[1] === '##' ? 'h2' : marker[1] === '###' ? 'h3' : 'quote';
          nb = makeBlock(kind, { runs: rest, anchor: block.dataset.camusAnchor, style: block.dataset.camusStyle });
        } else {
          const kind = marker[2] ? 'ol' : 'ul';
          const start = marker[2] ? Number(marker[2]) : 0;
          nb = makeList(splitLines(rest).map((runs, i) => ({ depth: 0, kind, runs, start: i ? 0 : start })));
        }
        block.replaceWith(nb);
        current = nb;
        focusAt(editablesOf(nb)[0], 0);
      }

      // ---- Marks: bold, italic, struck through, highlighted, code, superscript, subscript
      // A selection gets the mark, or loses it if all of it has it; a selection that begins or ends inside a word takes
      // the whole word, and so does a caret inside a word (as a word processor does: the markup cannot mark part of a
      // word). Superscript and subscript mark what is selected, a part of a word too (m², CO₂), and exclude each other.
      // A caret elsewhere keeps the mark for what is typed there next.
      const MARKS = [
        { bit: MARKUP.STRONG, label: t('Bold'), icon: 'format-bold', key: 'B' },
        { bit: MARKUP.EM, label: t('Italic'), icon: 'format-italic', key: 'I' },
        { bit: MARKUP.STRIKE, label: t('Strikethrough'), icon: 'format-strikethrough', key: 'X', shift: true },
        { bit: MARKUP.HIGHLIGHT, label: t('Highlight'), icon: 'format-highlight', key: 'H', shift: true },
        { bit: MARKUP.CODE, label: t('Code'), icon: 'code', key: 'E' },
        { bit: MARKUP.SUP, label: t('Superscript'), text: 'x²', key: '.' },
        { bit: MARKUP.SUB, label: t('Subscript'), text: 'x₂', key: ',' },
      ];
      const TIGHT = MARKUP.SUP | MARKUP.SUB;
      // the marks m with bit on or off (superscript on takes subscript away, and the other way round)
      const withMark = (m, bit, on) => (on ? (m | bit) & ~(bit & TIGHT ? TIGHT & ~bit : 0) : m & ~bit);
      function toggleMark(editEl, bit) {
        const caret = caretOf(editEl);
        if (!caret) return;
        const runs = readRuns(editEl);
        const text = MARKUP.textOf(runs);
        const word = (i) => i >= 0 && i < text.length && MARKUP.isWord(text[i]);
        const tight = !!(bit & TIGHT);
        let start = caret.start,
          end = Math.min(caret.end, text.length);
        if (start === end && (tight || !(word(start - 1) && word(start)))) {
          const marks = marksAt(editEl, runs, caret);
          pending = {
            link: linkAround(runs, start),
            ...waitingAt(editEl, caret),
            ed: editEl,
            at: start,
            m: withMark(marks, bit, !(marks & bit)),
          };
          showMarks();
          return;
        }
        if (!tight) {
          while (word(start - 1) && word(start)) start--;
          while (word(end - 1) && word(end)) end++;
        }
        const on = !(MARKUP.marksIn(runs, start, end) & bit);
        writeRuns(
          editEl,
          MARKUP.setMarks(runs, start, end, (m) => withMark(m, bit, on)),
        );
        setSelection(editEl, caret.start, Math.min(caret.end, text.length));
        pending = null;
        changed();
        showMarks();
      }
      // what waits for typing at the caret, null for nothing
      const waitingAt = (editEl, c) =>
        pending && pending.ed === editEl && c.collapsed && c.start === pending.at ? pending : null;
      // the marks at the caret or of the selection, a mark waiting for typing included
      function marksAt(editEl, runs, c) {
        const waiting = waitingAt(editEl, c);
        return waiting ? waiting.m : MARKUP.marksIn(runs, c.start, Math.min(c.end, MARKUP.textOf(runs).length));
      }

      // ---- Typing in a link
      // A browser puts what is typed at the end of a link behind it. Typed over the text of a link, one letter stayed
      // in the link that way and the rest stood beside it. So the editor puts it there itself: what is typed over a
      // link, or over a part of it, goes into it, and so does what follows until the caret moves; also what is typed
      // after letters at its end were deleted. Typing right behind a link stays outside, and a link whose whole text
      // was deleted is gone.
      const sameLink = (x, y) => !!(x && y && x.a && y.a) && x.a.href === y.a.href && !x.a.blank === !y.a.blank;
      const charAt = (runs, i) => (i < 0 ? undefined : MARKUP.slice(runs, i, i + 1)[0]);
      // the link all text between two places is in, spaces around it aside: its first run there, null for none
      function linkOver(runs, from, to) {
        const cut = MARKUP.slice(runs, from, to);
        const first = cut.find((r) => r.a);
        return first && cut.every((r) => sameLink(r, first) || !r.t.trim()) ? first : null;
      }
      // the link a place is inside of, with text of it on both sides
      function linkAround(runs, at) {
        const before = charAt(runs, at - 1);
        return before && before.a && sameLink(before, charAt(runs, at)) ? before : null;
      }
      // Before a selection is typed over: in a link the typed text goes into it; where the selection goes on behind the
      // link, none of it does.
      function waitOver(editEl, caret) {
        const runs = readRuns(editEl);
        const first = MARKUP.slice(runs, caret.start, caret.end)[0];
        const link = linkOver(runs, caret.start, caret.end);
        pending =
          link || (first && first.a)
            ? { ed: editEl, at: caret.start, m: (link || first).m, link, over: caret.start }
            : null;
      }
      function beforeTyping(e, editEl) {
        const caret = caretOf(editEl);
        if (!caret || composing) return;
        if (/^delete/.test(e.inputType)) {
          takeBack(editEl, caret, /Forward$/.test(e.inputType));
          return;
        }
        if (e.inputType !== 'insertText' || !e.data) return;
        if (!caret.collapsed) waitOver(editEl, caret);
        if (!pending || pending.ed !== editEl) return;
        if (caret.start !== pending.at) {
          pending = null;
          return;
        }
        e.preventDefault();
        putTyped(editEl, caret.end, e.data);
      }
      // Puts typed text where it is waited for, instead of what stands there up to the place to: it gets the marks and
      // the link, and the caret stays in them, so that what follows has them too.
      function putTyped(editEl, to, text) {
        const { at, m, link } = pending;
        const runs = readRuns(editEl);
        const typed = link ? MARKUP.run(text, m, link.a, link.s, link.l) : MARKUP.run(text, m);
        writeRuns(editEl, MARKUP.concat(MARKUP.slice(runs, 0, at), [typed], MARKUP.slice(runs, to)));
        pending = link ? { ...pending, at: at + text.length } : null;
        setCaret(editEl, at + text.length);
        editEl.dispatchEvent(new Event('input', { bubbles: true }));
      }
      // Before the browser deletes text at the caret or the selection: from a link?
      function takeBack(editEl, caret, forward) {
        const runs = readRuns(editEl);
        const from = caret.collapsed && !forward ? caret.start - 1 : caret.start;
        const link = from < 0 ? null : linkOver(runs, from, caret.collapsed ? from + 1 : caret.end);
        const waiting = waitingAt(editEl, caret);
        pending = link ? { ed: editEl, at: -1, m: link.m, link, over: waiting ? waiting.over : -1 } : null;
      }
      // After it: at the end of what is left of the link, the next text goes into it, and also where all that was typed
      // over the link was taken back.
      function tookBack(editEl) {
        const caret = caretOf(editEl);
        if (!pending || pending.ed !== editEl || pending.at !== -1 || !caret) return;
        const runs = readRuns(editEl);
        const { link, over } = pending;
        const atEnd = sameLink(charAt(runs, caret.start - 1), link) && !sameLink(charAt(runs, caret.start), link);
        pending = atEnd || caret.start === over ? { ...pending, at: caret.start } : null;
      }
      // An input method writes into the text itself, and nothing may change there before it is done: then its word gets
      // the marks and the link.
      function beforeComposing(editEl) {
        const caret = caretOf(editEl);
        if (caret && !caret.collapsed) waitOver(editEl, caret);
        composing = true;
      }
      function composed(editEl) {
        composing = false;
        const caret = caretOf(editEl);
        if (!pending || pending.ed !== editEl || !caret) return;
        if (caret.end > pending.at) {
          const text = MARKUP.textOf(readRuns(editEl)).slice(pending.at, caret.end);
          putTyped(editEl, caret.end, text);
        } else if (caret.end < pending.at) pending = null;
      }
      // A click or an arrow key ends the typing in a link also where the caret has nowhere to go, at the end of the
      // text.
      function leaveLink() {
        if (pending && pending.link) pending = null;
      }

      // When the text is left, it shows the marks as they are saved (a mark that ended inside a word covers it now);
      // the text stays as typed.
      function tidy(editEl) {
        if (pending && pending.ed === editEl) pending = null;
        const runs = readRuns(editEl);
        const kept = MARKUP.keep(runs);
        if (JSON.stringify(kept) !== JSON.stringify(runs) && editEl.isConnected) writeRuns(editEl, kept);
      }
      // the buttons of the marks show the marks at the caret
      function showMarks() {
        if (!tools || tools.hidden || !currentEd || !currentEd.isConnected) return;
        const caret = caretOf(currentEd);
        const runs = readRuns(currentEd);
        const m = caret ? marksAt(currentEd, runs, caret) : 0;
        for (const b of tools.querySelectorAll('button[data-mark]'))
          b.setAttribute('aria-pressed', String(!!(m & Number(b.dataset.mark))));
        const link = tools.querySelector('button[data-act=link]'),
          anchor = tools.querySelector('button[data-act=anchor]');
        const waiting = caret && waitingAt(currentEd, caret);
        const inLink =
          (waiting && waiting.link) ||
          (caret && MARKUP.linkAt(runs, caret.start, Math.min(caret.end, MARKUP.textOf(runs).length)));
        link.setAttribute('aria-pressed', String(!!inLink));
        anchor.setAttribute('aria-pressed', String(!!(current && current.dataset.camusAnchor)));
        anchor.disabled = !isText(current);
        const blockStyle = tools.querySelector('button[data-act=style]'),
          textStyle = tools.querySelector('button[data-act=textstyle]');
        blockStyle.setAttribute('aria-pressed', String(!!(current && current.dataset.camusStyle)));
        blockStyle.disabled = !isText(current);
        textStyle.setAttribute(
          'aria-pressed',
          String(!!(caret && MARKUP.styleAt(runs, caret.start, Math.min(caret.end, MARKUP.textOf(runs).length)))),
        );
        tools
          .querySelector('button[data-act=lang]')
          .setAttribute(
            'aria-pressed',
            String(!!(caret && MARKUP.langAt(runs, caret.start, Math.min(caret.end, MARKUP.textOf(runs).length)))),
          );
      }
      listen('selectionchange', () => {
        if (pending && !composing) {
          const c = caretOf(pending.ed);
          if (!c || !c.collapsed || c.start !== pending.at) pending = null;
        }
        showMarks();
      });
      const markKey = (e) => {
        if (!(e.ctrlKey || e.metaKey) || e.altKey) return 0;
        const k = e.key.toLowerCase();
        if (e.shiftKey) return k === 'x' ? MARKUP.STRIKE : k === 'h' ? MARKUP.HIGHLIGHT : 0;
        if (k === '.') return MARKUP.SUP;
        if (k === ',') return MARKUP.SUB;
        return k === 'b' ? MARKUP.STRONG : k === 'i' ? MARKUP.EM : k === 'e' ? MARKUP.CODE : 0;
      };

      // ---- Links: the selection (or, with nothing selected, a text of its own) becomes a link; a caret in a link
      // changes or removes it. The target is a web or e-mail address, a telephone number, a page of the site or an
      // anchor; the dialog suggests the pages and the anchors of this page, and takes "/page", "www.…", an e-mail
      // address or a number as what they mean.
      function openLink(editEl) {
        const caret = caretOf(editEl);
        if (!caret) return;
        const runs = readRuns(editEl);
        const text = MARKUP.textOf(runs);
        let start = caret.start,
          end = Math.min(caret.end, text.length);
        const found = MARKUP.linkAt(runs, start, end);
        if (found) {
          start = found.start;
          end = found.end;
        } else {
          while (start < end && /\s/.test(text[start])) start++;
          while (end > start && /\s/.test(text[end - 1])) end--;
        }
        const cur = found ? found.a : null;
        const input = h('input', {
          id: 'camus-link-target',
          type: 'text',
          value: cur ? cur.href : '',
          list: 'camus-link-targets',
          spellcheck: 'false',
          autocapitalize: 'none',
          inputmode: 'url',
          placeholder: t('e.g. https://…, a page or #anchor'),
        });
        const suggestions = h('datalist', { id: 'camus-link-targets' });
        for (const a of pageAnchors())
          suggestions.append(h('option', { value: '#' + a.name }, t('Anchor on this page: {text}', { text: a.text })));
        sitePages().then((pages) => {
          for (const pg of pages) suggestions.append(h('option', { value: 'ref:' + pg.url }, pg.title || pg.url));
        });
        const blank = h('input', { type: 'checkbox', checked: !!(cur && cur.blank) });
        const problem = h('p', { class: 'camus-problem', role: 'alert', hidden: true });
        const overlay = h('div', { class: 'camus-overlay', lang: LANG });
        const back = (from, to) => {
          overlay.remove();
          window.Camus.dialogs.refresh();
          editEl.focus();
          setSelection(editEl, from, to);
        };
        const done = (next, from, to) => {
          overlay.remove();
          window.Camus.dialogs.refresh();
          writeRuns(editEl, next);
          editEl.focus();
          setSelection(editEl, from, to);
          pending = null;
          changed();
          showMarks();
        };
        const apply = async () => {
          const target = linkTarget(input.value);
          if (!MARKUP.TARGET.test(target)) {
            problem.textContent = t(
              'That is no link target: https://…, mailto:…, tel:…, a page or a file (ref:/…), a file of the library (lib:/…) or an anchor (#…).',
            );
            problem.hidden = false;
            input.focus();
            return;
          }
          let next = runs,
            to = end;
          if (start === end) {
            // nothing to link yet: the link gets a text of its own
            const label = await linkLabel(target);
            next = MARKUP.concat(MARKUP.slice(runs, 0, start), [{ t: label, m: 0 }], MARKUP.slice(runs, start));
            to = start + label.length;
          }
          done(MARKUP.setLink(next, start, to, { href: target, blank: blank.checked }), start, to);
        };
        const title = cur ? t('Change link') : t('Insert link');
        overlay.append(
          h(
            'form',
            {
              class: 'camus-dialog camus-settings',
              role: 'dialog',
              'aria-modal': 'true',
              'aria-label': title,
              onsubmit: (e) => {
                e.preventDefault();
                apply();
              },
            },
            h('strong', {}, title),
            h(
              'div',
              { class: 'camus-setrow' },
              h('label', { for: 'camus-link-target' }, t('Target')),
              input,
              suggestions,
              choosePage
                ? h(
                    'button',
                    {
                      type: 'button',
                      class: 'camus-btn',
                      'data-act': 'choose-page',
                      onclick: async () => {
                        overlay.hidden = true; // the choice of a page is a dialog of its own
                        const ref = await choosePage();
                        overlay.hidden = false;
                        if (ref) input.value = ref;
                        input.focus();
                      },
                    },
                    t('Choose a page'),
                  )
                : null,
              h(
                'small',
                {},
                t(
                  'A web address, mailto:…, tel:…, a page or a file of this site (ref:/… or /…), a file of the library (lib:/…) or an anchor on this page (#…).',
                ),
              ),
            ),
            h('label', { class: 'camus-check' }, blank, ' ', t('Open in a new tab')),
            problem,
            h(
              'div',
              { class: 'camus-row' },
              cur
                ? h(
                    'button',
                    {
                      type: 'button',
                      class: 'camus-btn',
                      'data-act': 'unlink',
                      onclick: () => done(MARKUP.setLink(runs, start, end, null), start, end),
                    },
                    t('Remove link'),
                  )
                : null,
              h(
                'button',
                { type: 'button', class: 'camus-btn', onclick: () => back(caret.start, caret.end) },
                t('Cancel'),
              ),
              h('button', { type: 'submit', class: 'camus-btn primary' }, t('Apply')),
            ),
          ),
        );
        overlay.addEventListener('mousedown', (e) => {
          if (e.target === overlay) back(caret.start, caret.end);
        });
        overlay.addEventListener('keydown', (e) => {
          if (e.key === 'Escape') {
            e.stopPropagation();
            back(caret.start, caret.end);
          }
        });
        document.body.append(overlay);
        input.focus();
      }

      // ---- Anchors: a paragraph, a heading or a quote gets a name ("{#name}" in the text, the id of the block), and
      // links to "#name" lead to it, from other pages "ref:/page#name". The name is one of this page alone.
      function openAnchor(block) {
        if (!isText(block)) return;
        const cur = block.dataset.camusAnchor || '';
        const ed = editablesOf(block)[0];
        const caret = caretOf(ed);
        const input = h('input', {
          id: 'camus-anchor-name',
          type: 'text',
          value: cur || slug(block.textContent),
          spellcheck: 'false',
          autocapitalize: 'none',
        });
        const problem = h('p', { class: 'camus-problem', role: 'alert', hidden: true });
        const overlay = h('div', { class: 'camus-overlay', lang: LANG });
        const close = (change) => {
          overlay.remove();
          window.Camus.dialogs.refresh();
          if (change) {
            change();
            changed();
          }
          ed.focus();
          if (caret) setSelection(ed, caret.start, caret.end);
          showMarks();
        };
        const apply = () => {
          const name = input.value.trim();
          const other = idTaken(name);
          let msg = '';
          if (!/^[A-Za-z0-9_-]+$/.test(name)) msg = t('A name of letters a–z, digits, “-” and “_”.');
          else if (
            pageAnchors().some((a) => a.name === name && a.block !== block) ||
            (other && !block.contains(other) && other !== block)
          )
            msg = t('This page already has an anchor “{name}”.', { name });
          if (msg) {
            problem.textContent = msg;
            problem.hidden = false;
            input.focus();
            return;
          }
          close(() => {
            block.dataset.camusAnchor = name;
          });
        };
        const title = t('Anchor');
        overlay.append(
          h(
            'form',
            {
              class: 'camus-dialog camus-settings',
              role: 'dialog',
              'aria-modal': 'true',
              'aria-label': title,
              onsubmit: (e) => {
                e.preventDefault();
                apply();
              },
            },
            h('strong', {}, title),
            h(
              'div',
              { class: 'camus-setrow' },
              h('label', { for: 'camus-anchor-name' }, t('Name')),
              input,
              h(
                'small',
                {},
                t('A link to “#name” leads to this block; from another page, a link to “ref:/page#name”.'),
              ),
            ),
            problem,
            h(
              'div',
              { class: 'camus-row' },
              cur
                ? h(
                    'button',
                    {
                      type: 'button',
                      class: 'camus-btn',
                      'data-act': 'unanchor',
                      onclick: () =>
                        close(() => {
                          delete block.dataset.camusAnchor;
                        }),
                    },
                    t('Remove anchor'),
                  )
                : null,
              h('button', { type: 'button', class: 'camus-btn', onclick: () => close() }, t('Cancel')),
              h('button', { type: 'submit', class: 'camus-btn primary' }, t('Apply')),
            ),
          ),
        );
        overlay.addEventListener('mousedown', (e) => {
          if (e.target === overlay) close();
        });
        overlay.addEventListener('keydown', (e) => {
          if (e.key === 'Escape') {
            e.stopPropagation();
            close();
          }
        });
        document.body.append(overlay);
        input.focus();
        input.select();
      }

      // ---- Menus under a button (the styles, "Add block")
      // the styles: "No style" and the styles of the theme, the one in use checked (one the theme does not have, too).
      // Picking one calls pick with its name ('' for none); the caret goes back where it was.
      function styleMenu(button, { styles, cur, pick, back }) {
        const item = (name, label) =>
          h(
            'button',
            {
              type: 'button',
              class: 'camus-menuitem',
              role: 'menuitemradio',
              'aria-checked': String((cur || '') === name),
              'data-style': name,
              onclick: () => {
                closeMenus();
                pick(name);
              },
            },
            label,
          );
        const known = !cur || styles.some((st) => st.name === cur);
        const menu = openMenu(button, {
          className: 'camus-stylemenu',
          label: button.getAttribute('aria-label'),
          items: [
            item('', t('No style')),
            ...styles.map((st) => item(st.name, st.label || st.name)),
            known ? null : item(cur, cur),
          ],
          escape: back,
          outside: back,
        });
        (menu.querySelector('[aria-checked=true]') || menu.querySelector('button')).focus();
      }
      // the caret back in the text it was in
      const restore = (ed, caret) => {
        if (!ed.isConnected) return;
        ed.focus();
        if (caret) setSelection(ed, caret.start, caret.end);
        showMarks();
      };
      // the style of the block (not of a list)
      async function openBlockStyle(block, button) {
        if (!isText(block)) return;
        const ed = editablesOf(block)[0];
        const caret = caretOf(ed);
        styleMenu(button, {
          styles: await themeStyles('blocks'),
          cur: block.dataset.camusStyle,
          pick: (name) => {
            if (name !== (block.dataset.camusStyle || '')) {
              setBlockStyle(block, name);
              changed();
            }
            restore(ed, caret);
          },
          back: () => restore(ed, caret),
        });
      }
      // The style of the selection, or with nothing selected of the span with a style at the caret, else of the word
      // there; a span may begin and end inside a word.
      async function openTextStyle(ed, button) {
        const caret = caretOf(ed);
        if (!caret) return;
        const runs = readRuns(ed);
        const text = MARKUP.textOf(runs);
        let start = caret.start,
          end = Math.min(caret.end, text.length);
        const found = MARKUP.styleAt(runs, start, end);
        if (start === end && found) ({ start, end } = found);
        else if (start === end) {
          while (start > 0 && MARKUP.isWord(text[start - 1])) start--;
          while (end < text.length && MARKUP.isWord(text[end])) end++;
        }
        while (start < end && /\s/.test(text[start])) start++;
        while (end > start && /\s/.test(text[end - 1])) end--;
        styleMenu(button, {
          styles: await themeStyles('text'),
          cur: found ? found.s : '',
          pick: (name) => {
            if (start < end) {
              writeRuns(ed, MARKUP.setStyle(runs, start, end, name));
              pending = null;
              changed();
            }
            restore(ed, caret);
          },
          back: () => restore(ed, caret),
        });
      }

      // The language of the selection, or with nothing selected of the passage in another language at the caret, else
      // of the word there: the screen reader reads it with that pronunciation ([text]{lang=fr}). The menu offers the
      // languages of the site, then those written most often in a text in another; the language of the page takes it
      // away.
      async function openLanguage(ed, button) {
        const caret = caretOf(ed);
        if (!caret) return;
        const runs = readRuns(ed);
        const text = MARKUP.textOf(runs);
        let start = caret.start,
          end = Math.min(caret.end, text.length);
        const found = MARKUP.langAt(runs, start, end);
        if (start === end && found) ({ start, end } = found);
        else if (start === end) {
          while (start > 0 && MARKUP.isWord(text[start - 1])) start--;
          while (end < text.length && MARKUP.isWord(text[end])) end++;
        }
        while (start < end && /\s/.test(text[start])) start++;
        while (end > start && /\s/.test(text[end - 1])) end--;
        const cur = found ? found.l : '';
        const codes = [...new Set([...((await siteInfo()).languages || []), ...COMMON_LANGUAGES, cur].filter(Boolean))];
        const name = (code) => window.Camus.i18n.languageName(code) + ' (' + code + ')';
        const item = (code, label) =>
          h(
            'button',
            {
              type: 'button',
              class: 'camus-menuitem',
              role: 'menuitemradio',
              'aria-checked': String(cur === code),
              'data-lang': code,
              onclick: () => {
                closeMenus();
                if (start < end) {
                  writeRuns(ed, MARKUP.setLang(runs, start, end, code));
                  pending = null;
                  changed();
                }
                restore(ed, caret);
              },
            },
            label,
          );
        const menu = openMenu(button, {
          className: 'camus-stylemenu camus-langmenu',
          label: button.getAttribute('aria-label'),
          items: [item('', t('The language of the page')), ...codes.map((code) => item(code, name(code)))],
          escape: () => restore(ed, caret),
          outside: () => restore(ed, caret),
        });
        (menu.querySelector('[aria-checked=true]') || menu.querySelector('button')).focus();
      }

      // ---- Keyboard
      function splitAt(editEl) {
        const c = caretOf(editEl);
        const runs = readRuns(editEl);
        const at = c ? c.start : MARKUP.textOf(runs).length;
        return { head: MARKUP.slice(runs, 0, at), tail: MARKUP.slice(runs, at) };
      }

      function onKey(e, editEl, block) {
        if (/^(Arrow|Home|End)/.test(e.key)) leaveLink();
        const caret = caretOf(editEl);
        const bit = markKey(e);
        if (bit) {
          e.preventDefault();
          toggleMark(editEl, bit);
          return;
        }
        if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'k') {
          e.preventDefault();
          openLink(editEl);
          return;
        }
        editKey(e, editEl, block, caret);
      }
      // the keys that change the shape of the text: Enter, Shift+Enter, Tab in a list, Backspace at the start, the
      // arrows at the edges
      function editKey(e, editEl, block, caret) {
        if (isTable(block)) return tableKey(e, editEl, block, caret);
        const atStart = caret && caret.collapsed && caret.start === 0;
        const atEnd = caret && caret.collapsed && caret.start === lengthOf(editEl);
        const plain = !e.ctrlKey && !e.metaKey && !e.altKey;
        if (e.key === 'Enter') enterKey(e, editEl, block);
        else if (e.key === 'Tab' && isList(block) && plain) {
          // in a list Tab moves the item in and out (Escape leaves the text, and Tab then goes on)
          e.preventDefault();
          indent(block, editEl, e.shiftKey ? -1 : 1);
        } else if (e.key === 'Backspace' && atStart) joinBackward(e, editEl, block);
        else if (e.key === 'ArrowUp' && atStart) moveFocus(e, editEl, -1);
        else if (e.key === 'ArrowDown' && atEnd) moveFocus(e, editEl, 1);
        else if (e.key === 'Escape') editEl.blur();
      }
      // Enter splits the block or the item; Shift+Enter is a line break in a paragraph or a quote (a heading and an
      // item of a list are one line)
      function enterKey(e, editEl, block) {
        e.preventDefault();
        const list = isList(block);
        if (!e.shiftKey) (list ? splitItem : splitBlock)(block, editEl);
        else if (!list && BREAKS[block.dataset.camusBlock]) lineBreak(editEl);
      }

      // Shift+Enter: a line break at the caret (in the text "\" at the end of the line)
      function lineBreak(editEl) {
        const caret = caretOf(editEl);
        const runs = readRuns(editEl);
        const length = MARKUP.textOf(runs).length;
        const from = caret ? caret.start : length,
          to = caret ? Math.min(caret.end, length) : length;
        writeRuns(editEl, MARKUP.concat(MARKUP.slice(runs, 0, from), [{ t: '\n', m: 0 }], MARKUP.slice(runs, to)));
        setCaret(editEl, from + 1);
        pending = null;
        changed();
      }

      // Enter splits the block at the caret: a paragraph after it gets the text after the caret, and the style of the
      // block unless the caret was at its end (in a list, see splitItem).
      function splitBlock(block, editEl) {
        const { head, tail } = splitAt(editEl);
        writeRuns(editEl, head);
        const style = MARKUP.textOf(tail).trim() ? block.dataset.camusStyle : undefined;
        const p = makeBlock('p', { runs: tail, style });
        insertAfter(block, p);
        focusAt(p, 0);
        changed();
      }

      // Backspace at the start of a block: a heading or a quote becomes a paragraph first, then the block joins the one
      // before it; an empty first block goes. (In a list, see joinItem.)
      function joinBackward(e, editEl, block) {
        const kind = block.dataset.camusBlock;
        if (isList(block)) {
          e.preventDefault();
          joinItem(block, editEl);
          return;
        }
        const eds = allEditables();
        const idx = eds.indexOf(editEl);
        if (kind !== 'p') {
          e.preventDefault();
          convert(block, 'p', 0);
        } else if (isTable(block.previousElementSibling)) {
          // after a table: an empty paragraph goes, the caret goes into the last cell
          e.preventDefault();
          const last = editablesOf(block.previousElementSibling).at(-1);
          if (!lengthOf(editEl)) {
            block.remove();
            changed();
          }
          focusAt(last);
        } else if (idx > 0) {
          e.preventDefault();
          joinInto(eds[idx - 1], editEl, block);
        } else if (idx === 0 && !lengthOf(editEl) && blocksIn(container).length > 1) {
          e.preventDefault();
          remove(block);
        }
      }

      // joins the text of the paragraph editEl to the end of prev (a heading or an item of a list takes its line breaks
      // as spaces), with the caret where they meet
      function joinInto(prev, editEl, block) {
        const joinAt = lengthOf(prev);
        const lines = isBlock(prev) && BREAKS[prev.dataset.camusBlock];
        writeRuns(prev, MARKUP.concat(readRuns(prev), lines ? readRuns(editEl) : TB.flat(readRuns(editEl))));
        if (isBlock(prev) && !prev.dataset.camusAnchor && block.dataset.camusAnchor)
          prev.dataset.camusAnchor = block.dataset.camusAnchor; // the anchor goes along
        block.remove();
        focusAt(prev, joinAt);
        changed();
      }

      // The caret at the edge of a block goes on into the one before (step -1: at its end) or after it (step 1: at its
      // start).
      function moveFocus(e, editEl, step) {
        const eds = allEditables();
        const i = eds.indexOf(editEl);
        const next = i >= 0 ? eds[i + step] : undefined;
        if (!next) return;
        e.preventDefault();
        if (step < 0) focusAt(next);
        else focusAt(next, 0);
      }

      // ---- Pasting: text stays text (its marks in the block syntax become marks); several paragraphs become several
      // blocks. What a word processor, Google Docs or a web page put on the clipboard as HTML comes as the blocks and
      // the marks the syntax has for it (js/textblocks.js); HTML that says no more than its text is pasted as that
      // text.
      function onPaste(e, editEl, block) {
        e.preventDefault();
        const data = e.clipboardData;
        const text = ((data && data.getData('text/plain')) || '').replace(/\r\n?/g, '\n');
        const parsed = TB.fromClipboard(data && data.getData('text/html')) || TB.parse(text);
        // into a cell of a table: the text of it all, one block after the other
        if (isTable(block)) {
          const pieces = parsed.flatMap((b) =>
            b.rows ? b.rows.flat() : b.items ? b.items.map((x) => x.runs) : [b.runs],
          );
          const space = [{ t: ' ', m: 0 }];
          const runs = pieces
            .filter((r) => MARKUP.textOf(r).trim())
            .reduce((all, r) => (all.length ? MARKUP.concat(all, space, r) : r), []);
          return pasteRuns(editEl, block, runs);
        }
        const list = isList(block);
        if (parsed.length === 1 && parsed[0].kind === 'p') return pasteRuns(editEl, block, parsed[0].runs);
        if (!parsed.length) return;
        const { head, tail } = splitAt(editEl);
        if (list) return pasteIntoList(block, editEl, parsed, { head, tail });
        let anchor = block;
        writeRuns(editEl, head);
        const emptyHead = !MARKUP.textOf(head).trim();
        let last = null;
        for (const b of parsed) {
          last = makeBlock(b.kind, b);
          anchor.after(last);
          anchor = last;
        }
        if (MARKUP.textOf(tail).trim()) anchor.after(makeBlock('p', { runs: tail }));
        if (emptyHead) block.remove();
        const eds = editablesOf(last);
        focusAt(eds[eds.length - 1]);
        changed();
      }
      // one paragraph: into the text at the caret, the caret after it (in a heading or an item of a list without its
      // line breaks)
      function pasteRuns(editEl, block, runs) {
        if (isList(block) || !BREAKS[block.dataset.camusBlock]) runs = TB.flat(runs);
        if (runs.length <= 1 && !(runs[0] && (runs[0].m || runs[0].a || runs[0].t.includes('\n'))))
          insertText(editEl, runs.length ? runs[0].t : '');
        else {
          const c = caretOf(editEl);
          const have = readRuns(editEl);
          const from = c ? c.start : MARKUP.textOf(have).length,
            to = c ? Math.min(c.end, MARKUP.textOf(have).length) : from;
          writeRuns(editEl, MARKUP.concat(MARKUP.slice(have, 0, from), runs, MARKUP.slice(have, to)));
          setCaret(editEl, from + MARKUP.textOf(runs).length);
        }
        editEl.dispatchEvent(new Event('input', { bubbles: true }));
      }
      // Lists pasted into an item: their items join the list there, at the depth of that item. Other blocks: the list
      // ends at the caret, and the text after it goes on as a list after them.
      function pasteIntoList(block, editEl, parsed, { head, tail }) {
        const items = itemsOf(block);
        const i = itemAt(items, editEl);
        const keepHead = !!MARKUP.textOf(head).trim();
        const mine = keepHead ? [{ ...items[i], runs: head }] : [];
        if (parsed.every((b) => b.items)) {
          const pasted = parsed.flatMap((b) => b.items).map((x) => ({ ...x, depth: x.depth + items[i].depth }));
          const lastAt = pasted.length - 1;
          const at = MARKUP.textOf(pasted[lastAt].runs).length;
          pasted[lastAt] = { ...pasted[lastAt], runs: MARKUP.concat(pasted[lastAt].runs, tail) };
          items.splice(i, 1, ...mine, ...pasted);
          relist(block, items, i + mine.length + lastAt, at);
          return;
        }
        const before = items.slice(0, i).concat(mine);
        const after = (MARKUP.textOf(tail).trim() ? [{ ...items[i], runs: tail, start: 0 }] : []).concat(
          items.slice(i + 1),
        );
        const made = parsed.map((b) => makeBlock(b.kind, b));
        const parts = [];
        if (before.length) parts.push(makeList(before));
        parts.push(...made);
        if (after.length) parts.push(makeList(after));
        block.replaceWith(...parts);
        const eds = editablesOf(made[made.length - 1]);
        focusAt(eds[eds.length - 1]);
        changed();
      }

      // What a block says, as js/textblocks.js has it.
      function contentOf(block) {
        if (isList(block)) return { kind: block.dataset.camusBlock, items: itemsOf(block) };
        if (isTable(block)) return tableOf(block);
        return {
          kind: block.dataset.camusBlock,
          runs: readRuns(block),
          anchor: block.dataset.camusAnchor,
          style: block.dataset.camusStyle,
        };
      }
      // The text of a block in the block syntax, for a tool that writes it anew (textTools): set puts what a text says
      // in its place, maybe several blocks; focus puts the caret back where it was. Its anchor and its style are no
      // part of the text: the first block keeps them.
      function textOfBlock(block) {
        const { anchor, style, ...content } = contentOf(block);
        const [ed, caret] = [currentEd, currentEd && caretOf(currentEd)];
        return {
          focus: () => ed && restore(ed, caret),
          get: () => TB.write([content]).trim(),
          set(text) {
            const parsed = TB.parse(text);
            if (!block.isConnected || !parsed.length) return;
            if (parsed[0].runs)
              parsed[0] = { ...parsed[0], anchor: parsed[0].anchor || anchor, style: parsed[0].style || style };
            const made = parsed.map((b) => makeBlock(b.kind, b));
            block.replaceWith(...made);
            focusAt(editablesOf(made[made.length - 1]).at(-1));
            changed();
          },
        };
      }

      // ---- Toolbar of the block
      function ensureTools() {
        if (tools) return tools;
        // icon buttons (the headings named by their level); the kinds are toggles that show the kind of the block
        const btn = (label, title, fn, { kind, cls, act, key } = {}) =>
          h(
            'button',
            {
              type: 'button',
              class: 'camus-iconbtn' + (cls ? ' ' + cls : ''),
              title: title + (key ? ' (' + key + ')' : ''),
              'aria-label': title,
              'data-kind': kind,
              'data-act': act,
              'aria-pressed': kind ? 'false' : null,
              onmousedown: (e) => e.preventDefault(),
              onclick: () => current && fn(current),
            },
            label,
          );
        // the marks: toggles for the selection (or the word at the caret), with their keys in the title
        const mac = /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);
        const keys = (key, shift) =>
          mac ? '⌘' + (shift ? '⇧' : '') + key : t('Ctrl') + '+' + (shift ? t('Shift') + '+' : '') + key;
        const markBtn = (mark) =>
          h(
            'button',
            {
              type: 'button',
              class: 'camus-iconbtn',
              title: mark.label + ' (' + keys(mark.key, mark.shift) + ')',
              'aria-label': mark.label,
              'data-mark': mark.bit,
              'aria-pressed': 'false',
              onmousedown: (e) => e.preventDefault(),
              onclick: () => currentEd && currentEd.isConnected && toggleMark(currentEd, mark.bit),
            },
            mark.text || icon(mark.icon),
          );
        const inList = (fn) => (b) => isList(b) && currentEd && currentEd.isConnected && fn(b, currentEd);
        const inTable = (fn) => (b) => isTable(b) && currentEd && b.contains(currentEd) && fn(b, currentEd);
        tools = h(
          'div',
          { class: 'camus-tools', role: 'toolbar', 'aria-label': t('Edit block'), lang: LANG, hidden: true },
          btn(icon('paragraph'), LABEL.p, (b) => convert(b, 'p'), { kind: 'p' }),
          btn('H2', LABEL.h2, (b) => convert(b, 'h2'), { kind: 'h2' }),
          btn('H3', LABEL.h3, (b) => convert(b, 'h3'), { kind: 'h3' }),
          btn(icon('quote'), LABEL.quote, (b) => convert(b, 'quote'), { kind: 'quote' }),
          btn(icon('list'), LABEL.ul, (b) => convert(b, 'ul'), { kind: 'ul' }),
          btn(icon('format-list-numbered'), LABEL.ol, (b) => convert(b, 'ol'), { kind: 'ol' }),
          btn(icon('table'), LABEL.table, (b) => convert(b, 'table'), { kind: 'table' }),
          btn(
            icon('format-indent-decrease'),
            t('Decrease indent'),
            inList((b, ed) => indent(b, ed, -1)),
            { act: 'outdent', key: t('Shift') + '+Tab' },
          ),
          btn(
            icon('format-indent-increase'),
            t('Increase indent'),
            inList((b, ed) => indent(b, ed, 1)),
            {
              act: 'indent',
              key: 'Tab',
            },
          ),
          [
            ['row-add', 'table-row-add', t('Add row')],
            ['column-add', 'table-column-add', t('Add column')],
            ['row-delete', 'table-row-remove', t('Delete row')],
            ['column-delete', 'table-column-remove', t('Delete column')],
            ['head', 'table-head', t('Header row')],
            ['side', 'table-head-column', t('Header column')],
            ['caption', 'table-caption', t('Caption of the table')],
            ['align', 'format-align-left', t('Align column')],
          ].map(([act, name, label]) =>
            btn(
              icon(name),
              label,
              inTable((b, td) => tableOp(b, td, act)),
              { act, cls: 'camus-tablebtn' },
            ),
          ),
          h(
            'button',
            {
              type: 'button',
              class: 'camus-iconbtn',
              title: t('Anchor'),
              'aria-label': t('Anchor'),
              'data-act': 'anchor',
              'aria-pressed': 'false',
              onmousedown: (e) => e.preventDefault(),
              onclick: () => openAnchor(current),
            },
            '#',
          ),
          h(
            'button',
            {
              type: 'button',
              class: 'camus-iconbtn',
              title: t('Paragraph style'),
              'aria-label': t('Paragraph style'),
              'aria-haspopup': 'menu',
              'data-act': 'style',
              'aria-pressed': 'false',
              onmousedown: (e) => e.preventDefault(),
              onclick: (e) => openBlockStyle(current, e.currentTarget),
            },
            icon('format-paint'),
          ),
          h('span', { class: 'camus-sep' }),
          MARKS.map(markBtn),
          h(
            'button',
            {
              type: 'button',
              class: 'camus-iconbtn',
              title: t('Link') + ' (' + keys('K') + ')',
              'aria-label': t('Link'),
              'data-act': 'link',
              'aria-pressed': 'false',
              onmousedown: (e) => e.preventDefault(),
              onclick: () => currentEd && currentEd.isConnected && openLink(currentEd),
            },
            icon('link'),
          ),
          h(
            'button',
            {
              type: 'button',
              class: 'camus-iconbtn',
              title: t('Text style'),
              'aria-label': t('Text style'),
              'aria-haspopup': 'menu',
              'data-act': 'textstyle',
              'aria-pressed': 'false',
              onmousedown: (e) => e.preventDefault(),
              onclick: (e) => currentEd && currentEd.isConnected && openTextStyle(currentEd, e.currentTarget),
            },
            icon('palette'),
          ),
          h(
            'button',
            {
              type: 'button',
              class: 'camus-iconbtn',
              title: t('Language of the passage'),
              'aria-label': t('Language of the passage'),
              'aria-haspopup': 'menu',
              'data-act': 'lang',
              'aria-pressed': 'false',
              onmousedown: (e) => e.preventDefault(),
              onclick: (e) => currentEd && currentEd.isConnected && openLanguage(currentEd, e.currentTarget),
            },
            icon('translate'),
          ),
          h('span', { class: 'camus-sep' }),
          textTools
            ? textTools.buttons(() => ({ node: container, path, block: current && textOfBlock(current) }))
            : null,
          btn(icon('arrow-up'), t('Move up'), (b) => move(b, -1)),
          btn(icon('arrow-down'), t('Move down'), (b) => move(b, 1)),
          btn(icon('delete'), t('Delete block'), (b) => remove(b), { cls: 'danger' }),
        );
        document.body.append(tools);
        return tools;
      }
      // in a table its buttons: whether it has a head, a column of heads and a caption, how the column with the caret
      // is aligned
      function showTableTools(toolbar, block) {
        const table = isTable(block) && currentEd && block.contains(currentEd);
        for (const b of toolbar.querySelectorAll('.camus-tablebtn')) b.hidden = !table;
        if (!table) return;
        const pressed = (act, on) => toolbar.querySelector(`button[data-act=${act}]`).setAttribute('aria-pressed', on);
        pressed('head', String(!!block.querySelector('thead')));
        pressed('side', String(!!block.querySelector('tbody th[scope=row]')));
        pressed('caption', String(!!captionOf(block)));
        const align = ['center', 'right'].includes(currentEd.style.textAlign) ? currentEd.style.textAlign : 'left';
        toolbar.querySelector('button[data-act=align]').replaceChildren(icon('format-align-' + align));
      }
      function showTools(block) {
        const toolbar = ensureTools();
        toolbar.hidden = false;
        // the kind of the block; in a list the kind of the list the caret is in, and whether its item can go in or out
        const list = isList(block) && currentEd && block.contains(currentEd) ? currentEd.closest('ul, ol') : null;
        const kind = list ? (list.nodeName === 'OL' ? 'ol' : 'ul') : block.dataset.camusBlock;
        for (const b of toolbar.querySelectorAll('button[data-kind]'))
          b.setAttribute('aria-pressed', String(b.dataset.kind === kind));
        const items = list ? itemsOf(block) : [];
        const i = list ? itemAt(items, currentEd) : 0;
        for (const [act, can] of [
          ['outdent', canOutdent],
          ['indent', canIndent],
        ]) {
          const b = toolbar.querySelector('button[data-act=' + act + ']');
          b.hidden = !list;
          b.disabled = !list || !can(items, i);
        }
        showTableTools(toolbar, block);
        showMarks();
        if (textTools) textTools.refresh(toolbar);
        // in a box (the form) the toolbar is no wider than the text, in more rows where it must be
        if (boxedTools) toolbar.style.maxWidth = Math.max(280, container.getBoundingClientRect().width) + 'px';
        placeAbove(toolbar, block);
      }
      listen('focusin', (e) => {
        if (e.target.closest && e.target.closest('.camus-typemenu')) return; // a menu of the toolbar
        if (tools && (!container.contains(e.target) || (add && add.contains(e.target))) && !tools.contains(e.target))
          tools.hidden = true;
      });

      // ---- "Add block" at the end of the text: a button whose menu has the kinds, as "Add element" has the types of
      // the elements. It goes inside the text's element, after the last block: there it has the width, the indentation
      // and the margins that the theme gives the text (".wrap.narrow" in Aurora); beside it, it began at the edge of
      // the window.
      const addBlock = (kind) => {
        const last = blocksIn(container).at(-1);
        const nb = makeBlock(kind);
        // an empty final paragraph is reused instead of appending a blank line
        if (last && last.dataset.camusBlock === 'p' && !lengthOf(last)) {
          last.replaceWith(nb);
        } else appendBlock(nb);
        focusAt(editablesOf(nb)[0], 0);
        changed();
      };
      const KIND_MARKS = { h2: 'H2', h3: 'H3' }; // the headings named by their level, as in the bar
      const KIND_ICONS = { p: 'paragraph', quote: 'quote', ul: 'list', ol: 'format-list-numbered', table: 'table' };
      const addButton = h(
        'button',
        {
          type: 'button',
          class: 'camus-btn tonal',
          'data-act': 'add-block',
          'aria-haspopup': 'menu',
          'aria-expanded': 'false',
          onclick: () => {
            if (document.querySelector('.camus-blockmenu')) return closeMenus();
            const menu = openMenu(addButton, {
              className: 'camus-blockmenu',
              label: t('Add block'),
              items: ['p', 'h2', 'h3', 'quote', 'ul', 'ol', 'table'].map((kind) =>
                h(
                  'button',
                  {
                    type: 'button',
                    class: 'camus-menuitem',
                    role: 'menuitem',
                    'data-kind': kind,
                    onclick: () => {
                      closeMenus();
                      addBlock(kind);
                    },
                  },
                  h(
                    'span',
                    { class: 'camus-menuicon', 'aria-hidden': 'true' },
                    KIND_MARKS[kind] || icon(KIND_ICONS[kind]),
                  ),
                  LABEL[kind],
                ),
              ),
              escape: () => addButton.focus(),
              onClose: () => addButton.setAttribute('aria-expanded', 'false'),
            });
            addButton.setAttribute('aria-expanded', 'true');
            menu.querySelector('button').focus();
          },
        },
        icon('add'),
        t('Add block'),
      );
      add = h('div', { class: 'camus-add', lang: LANG }, addButton);

      // ---- Building from the blocks given, or from the existing DOM (with the marks the page shows)
      const start = blocks || [];
      const runs = (n) => MARKUP.normalize(readRuns(n));
      for (const node of blocks ? [] : [...container.childNodes]) {
        if (node.nodeType === 3) {
          if (node.nodeValue.trim()) start.push({ kind: 'p', runs: MARKUP.normalize([{ t: node.nodeValue, m: 0 }]) });
          continue;
        }
        if (node.nodeType !== 1) continue;
        const tag = node.nodeName;
        // "{#name}" at the end of the block (Block.ID); not an id the theme made from the text (data-camus-auto-id)
        const anchor = (!node.hasAttribute('data-camus-auto-id') && node.id) || undefined;
        const style = styleOfNode(node); // "{.name}" at its end (Block.Style)
        if (tag === 'H2') start.push({ kind: 'h2', runs: runs(node), anchor, style });
        else if (tag === 'H3') start.push({ kind: 'h3', runs: runs(node), anchor, style });
        else if (tag === 'BLOCKQUOTE') start.push({ kind: 'quote', runs: runs(node), anchor, style });
        else if (tag === 'UL' || tag === 'OL')
          start.push({ kind: tag === 'OL' ? 'ol' : 'ul', items: itemsFromPage(node, 0, []) });
        else if (tag === 'TABLE' || node.querySelector(':scope > table')) start.push(tableFromPage(node));
        else start.push({ kind: 'p', runs: runs(node), anchor, style });
      }
      while (container.firstChild) container.removeChild(container.firstChild);
      for (const b of start) container.append(makeBlock(b.kind, b));
      container.append(add);
      ensureOne();
      // the text of the blocks in the block syntax, each with its inline marks (js/textblocks.js)
      const serialize = () => TB.write(blocksIn(container).map(contentOf));
      const f = { path, kind: 'blocks', node: container, get: serialize, orig: null };
      f.orig = f.get();
      fields.set(path, f);
    }

    return setupBlocks;
  }

  const C = window.Camus;
  Object.assign(C, { blockEditor, menusOf, placeAbove });
})();
