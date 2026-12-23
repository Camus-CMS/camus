// The passages of text that comments are on (see task.Anchor): a passage is kept as its words with some of what stands
// before and after them, and found again by them. The form of the editorial UI (js/comments.js) and the page that is
// edited directly (inline/comments.js) both read what is chosen in a text, and mark the words, with these.
(function () {
  'use strict';
  const C = window.Camus;

  const CONTEXT = 40; // characters kept before and after a passage
  const MAX_QUOTE = 1000; // characters of a passage, as the server takes it (task.MaxQuote)

  // The text of the nodes in root that keep (all where keep is not given) as one string, and where each begins in it.
  function textIn(root, keep) {
    const nodes = [];
    const walker = root.ownerDocument.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let node = walker.nextNode(); node; node = walker.nextNode()) if (!keep || keep(node)) nodes.push(node);
    const starts = [];
    let text = '';
    for (const node of nodes) {
      starts.push(text.length);
      text += node.data;
    }
    return { text, nodes, starts, doc: root.ownerDocument };
  }

  // Where a point of a range (container, offset) lies in a running text: the place in its string.
  function offsetIn(running, container, offset) {
    const at = running.nodes.indexOf(container);
    if (at >= 0) return running.starts[at] + offset;
    const point = document.createRange();
    point.setStart(container, offset);
    const next = running.nodes.findIndex((node) => point.comparePoint(node, 0) >= 0);
    return next < 0 ? running.text.length : running.starts[next];
  }

  // A range over the characters from … to of a running text.
  function rangeIn(running, from, to) {
    const { nodes, starts } = running;
    const point = (offset, end) => {
      for (let i = 0; i < nodes.length; i++) {
        const length = nodes[i].data.length;
        if (offset < starts[i] + length || (end && offset === starts[i] + length))
          return [nodes[i], offset - starts[i]];
      }
      return null;
    };
    const [start, end] = [point(from, false), point(to, true)];
    if (!start || !end) return null;
    const range = running.doc.createRange();
    range.setStart(start[0], start[1]);
    range.setEnd(end[0], end[1]);
    return range;
  }

  // The passage of text from … to, without the spaces at its ends, with what stands before and after it; null for
  // one without words.
  function cut(text, from, to) {
    to = Math.min(to, from + MAX_QUOTE);
    while (from < to && /\s/.test(text[from])) from++;
    while (to > from && /\s/.test(text[to - 1])) to--;
    if (from >= to) return null;
    return {
      quote: text.slice(from, to),
      before: text.slice(Math.max(0, from - CONTEXT), from),
      after: text.slice(to, to + CONTEXT),
    };
  }

  // text without its spaces and line breaks, and where each character it keeps stands in text
  function squeeze(text) {
    let kept = '';
    const at = [];
    for (let i = 0; i < text.length; i++)
      if (!/\s/.test(text[i])) {
        kept += text[i];
        at.push(i);
      }
    return { kept, at };
  }
  const commonPrefix = (x, y) => {
    let n = 0;
    while (n < x.length && n < y.length && x[n] === y[n]) n++;
    return n;
  };
  const commonSuffix = (x, y) => {
    let n = 0;
    while (n < x.length && n < y.length && x[x.length - 1 - n] === y[y.length - 1 - n]) n++;
    return n;
  };

  // Where the passage of an anchor stands in text, as the server finds it (task.Anchor.Locate): its words, spaces not
  // counting, at the place with the most of what stood around them. [from, to), or null where its words are not.
  function find(text, anchor) {
    const quote = squeeze(anchor.quote || '').kept;
    if (!quote) return null;
    const { kept, at } = squeeze(text);
    const before = squeeze(anchor.before || '').kept;
    const after = squeeze(anchor.after || '').kept;
    let best = -1;
    let bestScore = -1;
    for (let i = kept.indexOf(quote); i >= 0; i = kept.indexOf(quote, i + 1)) {
      const score = commonSuffix(before, kept.slice(0, i)) + commonPrefix(after, kept.slice(i + quote.length));
      if (score > bestScore) [best, bestScore] = [i, score];
    }
    return best < 0 ? null : [at[best], at[best + quote.length - 1] + 1];
  }

  // What a page (doc) shows of a field: the mark of its path (see render.Env.Field), or of the nearest path above it
  // that the page marks; null where it shows nothing of it. usable, where given, says which marks count.
  function markOf(doc, fieldPath, usable = () => true) {
    for (let at = fieldPath; at; at = at.includes('.') ? at.slice(0, at.lastIndexOf('.')) : '') {
      const marks = doc.querySelectorAll('[data-camus-field="' + at + '"], [data-camus-element="' + at + '"]');
      const mark = [...marks].find(usable);
      if (mark) return mark;
    }
    return null;
  }

  C.passages = { cut, find, markOf, offsetIn, rangeIn, textIn };
})();
