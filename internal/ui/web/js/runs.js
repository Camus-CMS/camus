// Editable text: the caret and the selection in an editable element, and its formatted text as runs (see
// js/markup.js) and back. Running text is edited with them in the page (inline/runs.js hands them to the editor there)
// and in the form (js/blockfield.js), both with the block editor (js/blockeditor.js).
(function () {
  'use strict';
  const C = window.Camus;

  // Text of an element with line breaks (browsers insert <br> or <div> when editing).
  function readPlain(node) {
    let out = '';
    (function walk(n) {
      for (const c of n.childNodes) {
        if (c.nodeType === 3) out += c.nodeValue;
        else if (c.nodeName === 'BR') out += '\n';
        else if (c.nodeType === 1) {
          if (/^(DIV|P)$/.test(c.nodeName) && out && !out.endsWith('\n')) out += '\n';
          walk(c);
        }
      }
    })(node);
    return out.replace(/\r/g, '');
  }

  // A line break in running text is a <br> in the page and a "\n" in the runs (see js/markup.js). The one <br> the
  // editor puts after a line break at the very end of a text, so that the browser shows the empty line (a filler), is
  // none.
  const isFiller = (n) => n.nodeName === 'BR' && n.hasAttribute('data-camus-filler');
  const isBreak = (n) => n.nodeName === 'BR' && !isFiller(n);

  // the text nodes and the <br> of an element, in their order
  function textNodes(el) {
    const out = [];
    (function walk(n) {
      for (const c of n.childNodes) c.nodeType === 3 || c.nodeName === 'BR' ? out.push(c) : c.nodeType === 1 && walk(c);
    })(el);
    return out;
  }
  // the length of the text of a node as the runs count it: a line break is one character
  const lengthOf = (node) =>
    node.nodeType === 3
      ? node.nodeValue.length
      : isBreak(node)
        ? 1
        : node.nodeType === 1 || node.nodeType === 11
          ? [...node.childNodes].reduce((n, c) => n + lengthOf(c), 0)
          : 0;

  function caretOf(el) {
    const selection = window.getSelection && window.getSelection();
    if (!selection || !selection.rangeCount) return null;
    const range = selection.getRangeAt(0);
    if (!el.contains(range.startContainer)) return null;
    const pre = document.createRange();
    pre.selectNodeContents(el);
    pre.setEnd(range.startContainer, range.startOffset);
    const start = lengthOf(pre.cloneContents());
    return { start, end: start + lengthOf(range.cloneContents()), collapsed: range.collapsed };
  }

  // The place in the text of an element as [node, offset]; at the border of two text nodes the end of the first (a
  // caret after a bold word stays in it, as the browser keeps it), next to a line break the place before or after it.
  // null after the end.
  function pointAt(el, offset) {
    let left = offset;
    const before = (n) => [n.parentNode, [...n.parentNode.childNodes].indexOf(n)];
    let last = null;
    for (const t of textNodes(el)) {
      if (t.nodeType === 3) {
        if (left <= t.nodeValue.length) return [t, left];
        left -= t.nodeValue.length;
      } else if (left === 0) return before(t);
      else if (!isFiller(t)) left--;
      last = t;
    }
    if (left === 0 && last && last.nodeType === 1) {
      const [parent, index] = before(last);
      return [parent, index + 1];
    }
    return null;
  }

  function setCaret(el, offset) {
    setSelection(el, offset, offset);
  }

  function setSelection(el, from, to) {
    const selection = window.getSelection && window.getSelection();
    if (!selection) return;
    const range = document.createRange();
    const startPoint = pointAt(el, from),
      endPoint = from === to ? startPoint : pointAt(el, to);
    if (!startPoint) {
      range.selectNodeContents(el);
      range.collapse(false);
    } else {
      range.setStart(startPoint[0], startPoint[1]);
      if (endPoint) range.setEnd(endPoint[0], endPoint[1]);
      else range.collapse(true);
    }
    selection.removeAllRanges();
    selection.addRange(range);
  }

  // ---- Formatted text: the runs of an element (js/markup.js) and back -----------------------------------------------
  // The page shows the marks of a text as <strong>, <em>, <s>, <mark>, <code>, <sup> and <sub> (the template function
  // inline), its line breaks as <br>, its links as <a> with their target in data-camus-href (render.resolveTextLinks),
  // and the style of a span or a link as its class style-<name>, its language as its attribute lang, a span that is no
  // link as <span>; a link it made of an address is text again while editing. Whatever else a browser leaves in an
  // element counts as its text.
  const MARKUP = C.markup;
  const MARK_OF = {
    STRONG: MARKUP.STRONG,
    B: MARKUP.STRONG,
    EM: MARKUP.EM,
    I: MARKUP.EM,
    S: MARKUP.STRIKE,
    DEL: MARKUP.STRIKE,
    STRIKE: MARKUP.STRIKE,
    CODE: MARKUP.CODE,
    MARK: MARKUP.HIGHLIGHT,
    SUP: MARKUP.SUP,
    SUB: MARKUP.SUB,
  };
  const MARK_TAGS = [
    [MARKUP.STRIKE, 's'],
    [MARKUP.HIGHLIGHT, 'mark'],
    [MARKUP.STRONG, 'strong'],
    [MARKUP.EM, 'em'],
    [MARKUP.SUP, 'sup'],
    [MARKUP.SUB, 'sub'],
    [MARKUP.CODE, 'code'],
  ];
  // what the page made of the links it shows: the address of a page (ref:/…), and the links to pages that are gone
  const linkHrefs = new Map(),
    brokenLinks = new Set();
  const spanKey = (r) =>
    (r.a ? r.a.href + (r.a.blank ? ' _blank' : '') : '') + (r.s ? ' .' + r.s : '') + (r.l ? ' ' + r.l : '');
  const STYLE_CLASS = /(?:^|\s)style-([A-Za-z0-9_-]+)(?:\s|$)/;
  const styleOf = (node) => {
    const m = STYLE_CLASS.exec(node.getAttribute('class') || '');
    return m ? m[1] : '';
  };
  // the language of a span or a link (its attribute lang), '' for none
  const langOf = (node) => {
    const lang = (node.nodeName === 'SPAN' || node.nodeName === 'A') && node.getAttribute('lang');
    return lang && MARKUP.LANG.test(lang) ? lang : '';
  };
  function readRuns(el) {
    const runs = [];
    // around: the link, the style and the language of the text
    (function walk(node, marks, around) {
      const { link, style, lang } = around;
      for (const child of node.childNodes) {
        if (child.nodeType === 3) runs.push(MARKUP.run(child.nodeValue, marks, link, style, lang));
        else if (child.nodeName === 'BR') {
          if (isBreak(child)) runs.push(MARKUP.run('\n', marks, link, style, lang));
        } else if (child.nodeType === 1) {
          const inner = { link, style: styleOf(child) || style, lang: langOf(child) || lang };
          if (child.nodeName === 'A' && child.dataset.camusHref) {
            inner.link = { href: child.dataset.camusHref, blank: child.getAttribute('target') === '_blank' };
            if (child.hasAttribute('data-camus-broken')) brokenLinks.add(inner.link.href);
            else if (child.getAttribute('href')) linkHrefs.set(inner.link.href, child.getAttribute('href'));
            walk(child, marks, inner);
          } else walk(child, marks | (MARK_OF[child.nodeName] || 0), inner);
        }
      }
    })(el, 0, { link: null, style: '', lang: '' });
    return MARKUP.concat(runs);
  }
  function linkElement(link) {
    const el = document.createElement('a');
    el.dataset.camusHref = link.href;
    if (brokenLinks.has(link.href)) el.setAttribute('data-camus-broken', '');
    else el.setAttribute('href', linkHrefs.get(link.href) || (link.href.startsWith('ref:') ? '#' : link.href));
    if (link.blank) {
      el.setAttribute('target', '_blank');
      el.setAttribute('rel', 'noopener');
    }
    el.title = link.href + (link.blank ? ' ↗' : '');
    return el;
  }
  // the element of a link or a span with a style (the class style-<name>) or a language (the attribute lang)
  function spanElement(run) {
    const span = run.a ? linkElement(run.a) : document.createElement('span');
    if (run.s) span.className = 'style-' + run.s;
    if (run.l) span.setAttribute('lang', run.l);
    return span;
  }
  function writeRuns(el, runs) {
    while (el.firstChild) el.removeChild(el.firstChild);
    let open = [{ m: 0, node: el }]; // the elements around the next text, from the outside: a link, then the marks
    let link = '';
    for (const run of runs) {
      if (spanKey(run) !== link) {
        // another link or span (or none): everything closes, it opens outside the marks
        open = [{ m: 0, node: el }];
        link = spanKey(run);
        if (link) {
          const a = spanElement(run);
          el.append(a);
          open.push({ m: 0, node: a, link: true });
        }
      }
      let keep = open.length > 1 && open[1].link ? 2 : 1;
      while (keep < open.length && run.m & open[keep].m) keep++;
      open.length = keep;
      for (const [bit, tag] of MARK_TAGS) {
        if (!(run.m & bit) || open.some((o) => o.m === bit)) continue;
        const node = document.createElement(tag);
        open[open.length - 1].node.append(node);
        open.push({ m: bit, node });
      }
      run.t.split('\n').forEach((line, i) => {
        const node = open[open.length - 1].node;
        if (i) node.append(document.createElement('br'));
        if (line) node.append(document.createTextNode(line));
      });
    }
    // a line break at the very end shows only with a <br> after it
    if (runs.length && runs[runs.length - 1].t.endsWith('\n')) {
      const filler = document.createElement('br');
      filler.setAttribute('data-camus-filler', '');
      el.append(filler);
    }
  }

  function focusAt(el, offset) {
    el.focus();
    setCaret(el, offset === undefined ? lengthOf(el) : offset);
  }

  const plaintextOnly = (() => {
    const t = document.createElement('div');
    t.setAttribute('contenteditable', 'plaintext-only');
    return t.contentEditable === 'plaintext-only';
  })();
  // A term or a description of a description list keeps its role: the list holds those only. Being editable, it is
  // announced as such all the same.
  const LIST_PARTS = new Set(['DT', 'DD']);
  function makeEditable(el, label) {
    el.setAttribute('contenteditable', plaintextOnly ? 'plaintext-only' : 'true');
    el.setAttribute('spellcheck', 'true');
    if (!LIST_PARTS.has(el.tagName)) el.setAttribute('role', 'textbox');
    el.setAttribute('aria-label', label);
    if (!el.hasAttribute('tabindex')) el.setAttribute('tabindex', '0');
  }

  // Insert text at the caret (instead of the default behavior, which could bring HTML along).
  function insertText(el, text) {
    if (document.execCommand && document.queryCommandSupported && document.queryCommandSupported('insertText')) {
      if (document.execCommand('insertText', false, text)) return;
    }
    const selection = window.getSelection();
    if (!selection || !selection.rangeCount) {
      el.append(document.createTextNode(text));
      return;
    }
    const range = selection.getRangeAt(0);
    range.deleteContents();
    const t = document.createTextNode(text);
    range.insertNode(t);
    range.setStartAfter(t);
    range.collapse(true);
    selection.removeAllRanges();
    selection.addRange(range);
  }

  C.runs = {
    MARKUP,
    caretOf,
    focusAt,
    insertText,
    lengthOf,
    makeEditable,
    readPlain,
    readRuns,
    setCaret,
    setSelection,
    writeRuns,
  };
})();
