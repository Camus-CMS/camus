// Inline markup of running text: **strong**, _emphasis_ (also *emphasis*), ~~struck through~~, ==highlighted==, `code`,
// ^superscript^, ~subscript~, links with a text of their own, [text](target) and [text](target){target=_blank}, and
// spans with a style, [text]{.name} (a link with one [text](target){.name}), or in another language, [text]{lang=fr}
// (both: [text]{.name lang=fr}), in the text of a block, by the rules of the template function inline
// (internal/theme/inline.go), which renders it. A mark begins only in front of a word and ends only after one, never
// inside a word ("Künstler*innen" stays as it is); superscript and subscript stand anywhere, inside a word too, and
// hold no space, and so do the brackets of a link or a span. A backslash makes the next of \ * _ ~ ` [ ] { ^ = plain
// text, and a backslash before a newline is a line break (in the runs a "\n"). Emphasis is written with "_": then two
// marks next to each other never share a character, and "***" cannot mean two things.
//
// Direct editing in the page (inline.js) keeps formatted text as runs: [{t: 'text', m: marks, a: link, s: style, l:
// language}], marks a sum of the bits below, link {href, blank} or none, style the name of one or none, language a code
// (fr, pt-BR) or none. parse() reads the markup into runs, toMarkup() writes runs as markup, so that inline renders
// exactly what the editor showed (after normalize(): marks begin and end at the edges of words, as the markup can say
// it). Below, a "link" is a link or a span with a style or a language: the markup writes them in brackets. No HTML is
// involved anywhere.
(function () {
  'use strict';
  const C = (window.Camus = window.Camus || {});

  const STRONG = 1,
    EM = 2,
    STRIKE = 4,
    CODE = 8,
    HIGHLIGHT = 16,
    SUP = 32,
    SUB = 64;
  const TIGHT = SUP | SUB; // marks that stand inside a word too and hold no space
  const ALL = STRONG | EM | STRIKE | CODE | HIGHLIGHT | SUP | SUB;
  // the kinds in the order inline tries them at a place ("**" before "*", "~~" before "~"); a link is a span of a kind
  // of its own
  const KINDS = [
    { d: '`', m: CODE },
    { d: '**', m: STRONG },
    { d: '~~', m: STRIKE },
    { d: '==', m: HIGHLIGHT },
    { d: '_', m: EM },
    { d: '*', m: EM },
    { d: '^', m: SUP, tight: true },
    { d: '~', m: SUB, tight: true },
  ];
  const LINK = KINDS.length;
  // how many searches for a closing mark go on inside each other at most, as in inline.go (maxMarkDepth): in "*_*_…" a
  // mark may open at every character, and a search inside each went as deep as the text was long
  const MAX_MARK_DEPTH = 64;
  const DELIM = {
    [STRONG]: '**',
    [EM]: '_',
    [STRIKE]: '~~',
    [CODE]: '`',
    [HIGHLIGHT]: '==',
    [SUP]: '^',
    [SUB]: '~',
  };
  const ESCAPABLE = '\\*_~`[]{^=';
  const NAME = /^[A-Za-z0-9_-]+$/; // of a style, of an anchor
  const LANG = /^[a-z]{2,3}(?:-[A-Za-z0-9]{2,8})*$/; // of a language (langTag in funcs.go)
  // what a link may lead to (LinkTarget in inline.go): a web or e-mail address, a telephone number, a page or a file of
  // the site, a file of the library, an anchor
  /* eslint-disable no-control-regex -- control characters end a target, as in inline.go */
  const TARGET =
    /^(?:https?:\/\/[^\x00-\x20<>"[\]]+|mailto:[^\x00-\x20<>"[\]]+|tel:\+?[0-9][0-9./-]*|ref:\/[A-Za-z0-9_\-./~%]*(?:#[A-Za-z0-9_-]+)?|lib:\/[A-Za-z0-9_\-./~%]*|#[A-Za-z0-9_-]+)$/;
  /* eslint-enable no-control-regex */
  // as Go's unicode.IsLetter/IsDigit and unicode.IsSpace
  const WORD = /^[\p{L}\p{Nd}]$/u;
  const SPACE = /^[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]$/;
  const isWord = (ch) => !!ch && WORD.test(ch);
  const isSpace = (ch) => !!ch && SPACE.test(ch);
  const NBSP = '\u00a0';
  // what tells a link and a span with a style or a language from the others: the link, the style and the language
  // ('' for none of them)
  const keyOf = (a, s, l) => (a ? a.href + (a.blank ? ' _blank' : '') : '') + (s ? ' .' + s : '') + (l ? ' ' + l : '');
  const spanKey = (r) => keyOf(r.a, r.s, r.l);
  // a run: its text and marks, its link, style and language only where it has them
  // eslint-disable-next-line max-params -- a run has these five parts, and every caller names them in this order
  function run(t, m, a, s, l) {
    const r = { t, m };
    if (a) r.a = a;
    if (s) r.s = s;
    if (l) r.l = l;
    return r;
  }
  // The attributes in braces of a link, a span or a block: "#name", ".name", "lang=fr" and "target=_blank", each at
  // most once, separated by spaces (as readAttrs in funcs.go); null for anything else, and for nothing at all.
  function readAttrs(text) {
    const out = { id: '', style: '', lang: '', blank: false };
    const fields = text.split(/[\t\n\v\f\r ]+/).filter(Boolean);
    for (const f of fields) {
      if (f === 'target=_blank' && !out.blank) out.blank = true;
      else if (f[0] === '#' && !out.id && NAME.test(f.slice(1))) out.id = f.slice(1);
      else if (f[0] === '.' && !out.style && NAME.test(f.slice(1))) out.style = f.slice(1);
      else if (f.startsWith('lang=') && !out.lang && LANG.test(f.slice(5))) out.lang = f.slice(5);
      else return null;
    }
    return fields.length ? out : null;
  }
  // the attributes of a link or a span as the markup writes them
  const attrsText = (blank, s, l) => {
    const attrs = [s ? '.' + s : '', l ? 'lang=' + l : '', blank ? 'target=_blank' : ''].filter(Boolean);
    return attrs.length ? '{' + attrs.join(' ') + '}' : '';
  };

  // ---- Reading markup -----------------------------------------------------------------------------------------------
  function parse(src) {
    src = String(src);
    const memo = new Map(); // place * 16 + kind → end of the span, -1 if none
    let depth = 0; // the searches for marks inside each other going on (see MAX_MARK_DEPTH)
    const links = new Map(); // place → the link beginning there, null if none
    // per place, a bit per kind: a search for a closing mark that gets here finds none
    const dead = new Uint16Array(src.length + 1);
    const escaped = (i) =>
      src[i] === '\\' && i + 1 < src.length && ESCAPABLE.includes(src[i + 1]) ? src[i + 1] : null;
    const lineBreak = (i) => src[i] === '\\' && src[i + 1] === '\n';
    const spaceAt = (i) => i < src.length && isSpace(String.fromCodePoint(src.codePointAt(i)));
    // the characters around a mark of n at i, beyond the stars or tildes next to it (as around in inline.go)
    function around(i, n) {
      let h = i,
        t = i + n;
      const c = src[i];
      if (c !== '`') {
        while (h > 0 && src[h - 1] === c) h--;
        while (t < src.length && src[t] === c) t++;
      }
      // the second half of a character outside the BMP
      const low = h > 1 && src.charCodeAt(h - 1) >= 0xdc00 && src.charCodeAt(h - 1) <= 0xdfff;
      const before = h > 0 ? String.fromCodePoint(src.codePointAt(low ? h - 2 : h - 1)) : '';
      const after = t < src.length ? String.fromCodePoint(src.codePointAt(t)) : '';
      return [before, after];
    }
    const opens = (i, n) => {
      const [b, a] = around(i, n);
      return !!a && !isSpace(a) && !isWord(b);
    };
    const closes = (i, n) => {
      const [b, a] = around(i, n);
      return !!b && !isSpace(b) && !isWord(a);
    };
    function span(i) {
      if (src[i] === '[') {
        const l = link(i);
        return l ? { k: LINK, e: l.end } : null;
      }
      for (let k = 0; k < KINDS.length; k++) {
        if (src.startsWith(KINDS[k].d, i)) {
          const e = find(i, k);
          if (e >= 0) return { k, e };
        }
      }
      return null;
    }
    // the attributes of a link or a span in braces at i, and where they end (as attrsAt in inline.go)
    function attrsAt(i) {
      if (src[i] !== '{') return null;
      let j = i + 1;
      while (j < src.length && !'{}\n'.includes(src[j])) j++;
      if (src[j] !== '}') return null;
      const a = readAttrs(src.slice(i + 1, j));
      return a && { ...a, end: j + 1 };
    }
    // [text](target){target=_blank .name lang=fr} or [text]{.name lang=fr}: the text ends at the first "]" outside code
    // (a "[" before it: no link), the target may hold parentheses in pairs (as link in inline.go)
    function link(i) {
      if (links.has(i)) return links.get(i);
      links.set(i, null);
      let j = i + 1;
      while (j < src.length && src[j] !== ']') {
        if (escaped(j) !== null) {
          j += 2;
          continue;
        }
        if (src[j] === '[') return null;
        if (src[j] === '`') {
          const e = find(j, 0);
          if (e >= 0) {
            j = e;
            continue;
          }
        }
        j++;
      }
      if (j === i + 1 || j + 1 >= src.length) return null;
      const found = src[j + 1] === '{' ? styled(i, j) : target(i, j);
      if (found) links.set(i, found);
      return found;
    }
    // the span [text]{.name} or [text]{lang=fr}, its text from i to j
    function styled(i, j) {
      const at = attrsAt(j + 1);
      return at && !at.blank && (at.style || at.lang)
        ? { from: i + 1, to: j, end: at.end, a: null, s: at.style, l: at.lang }
        : null;
    }
    // the link [text](target) with its attributes, its text from i to j
    function target(i, j) {
      if (src[j + 1] !== '(') return null;
      let k = j + 2,
        depth = 0;
      for (; k < src.length && !' \t\n\r<>"[]'.includes(src[k]); k++) {
        if (src[k] === '(') depth++;
        else if (src[k] === ')') {
          if (depth === 0) break;
          depth--;
        }
      }
      if (k >= src.length || src[k] !== ')' || !TARGET.test(src.slice(j + 2, k))) return null;
      const found = { from: i + 1, to: j, end: k + 1, a: { href: src.slice(j + 2, k), blank: false }, s: '', l: '' };
      const at = attrsAt(found.end);
      if (at && !at.id) {
        found.a.blank = at.blank;
        found.s = at.style;
        found.l = at.lang;
        found.end = at.end;
      }
      return found;
    }
    // a tight mark (superscript, subscript): up to the next space, over escaped characters, not over other spans; none
    // next to another of its character, and at least one character in it (as findTight in inline.go)
    function findTight(i, k) {
      const delim = KINDS[k].d;
      if ((i > 0 && src[i - 1] === delim) || i + 1 >= src.length || src[i + 1] === delim || spaceAt(i + 1)) return -1;
      for (let j = i + 1; j < src.length;) {
        if (escaped(j) !== null) {
          j += 2;
          continue;
        }
        if (spaceAt(j)) return -1;
        if (src[j] === delim) {
          if (src[j + 1] === delim) return -1;
          memo.set(i * 16 + k, j + 1);
          return j + 1;
        }
        j++;
      }
      return -1;
    }
    function find(i, k) {
      const key = i * 16 + k;
      if (memo.has(key)) return memo.get(key);
      if (depth >= MAX_MARK_DEPTH) return -1;
      depth++;
      try {
        return search(i, k, key);
      } finally {
        depth--;
      }
    }
    function search(i, k, key) {
      memo.set(key, -1);
      const { d: delim } = KINDS[k];
      const size = delim.length;
      if (KINDS[k].tight) return findTight(i, k);
      if (!opens(i, size)) return -1;
      const path = [];
      for (let j = i + size; j < src.length;) {
        if (j > i + size) {
          if (dead[j] & (1 << k)) break;
          path.push(j);
        }
        if (escaped(j) !== null) {
          j += 2;
          continue;
        }
        if (j > i + size && src.startsWith(delim, j) && closes(j, size)) {
          memo.set(key, j + size);
          return j + size;
        }
        if (k !== 0) {
          const sp = span(j);
          if (sp) {
            j = sp.e;
            continue;
          }
        } // code holds no other marks
        j++;
      }
      for (const j of path) dead[j] |= 1 << k;
      return -1;
    }
    // the text of code from…to, with its escapes resolved
    const unescape = (from, to) => {
      let code = '';
      for (let j = from; j < to; j++) {
        const x = escaped(j);
        if (x !== null && j + 1 < to) {
          code += x;
          j++;
        } else code += src[j];
      }
      return code;
    };
    const runs = [];
    // the text of a link or span with its link, style and language (span, null outside them)
    const push = (text, marks, span) => {
      if (!text) return;
      const last = runs[runs.length - 1];
      const link = span && span.a,
        style = span && span.s,
        lang = span && span.l;
      if (last && last.m === marks && spanKey(last) === keyOf(link, style, lang)) last.t += text;
      else runs.push(run(text, marks, link, style, lang));
    };
    (function render(from, to, marks, currentLink) {
      let text = '';
      for (let i = from; i < to;) {
        const e = escaped(i);
        if (e !== null) {
          text += e;
          i += 2;
          continue;
        }
        if (lineBreak(i)) {
          text += '\n';
          i += 2;
          continue;
        }
        const sp = span(i);
        if (sp && sp.e <= to) {
          push(text, marks, currentLink);
          text = '';
          if (sp.k === LINK) {
            const l = links.get(i);
            render(l.from, l.to, marks, l);
          } else {
            const { d, m: mark } = KINDS[sp.k];
            if (mark === CODE) push(unescape(i + d.length, sp.e - d.length), marks | CODE, currentLink);
            else render(i + d.length, sp.e - d.length, marks | mark, currentLink);
          }
          i = sp.e;
          continue;
        }
        text += src[i];
        i++;
      }
      push(text, marks, currentLink);
    })(0, src.length, 0, null);
    return runs;
  }

  // ---- Runs ---------------------------------------------------------------------------------------------------------
  const textOf = (runs) => runs.map((r) => r.t).join('');
  function merge(runs) {
    const out = [];
    for (const r of runs) {
      if (!r.t) continue;
      const last = out[out.length - 1];
      if (last && last.m === r.m && spanKey(last) === spanKey(r)) last.t += r.t;
      else out.push(run(r.t, r.m, r.a, r.s, r.l));
    }
    return out;
  }
  // the runs between two places of the text (UTF-16 offsets, as the selection counts them)
  function slice(runs, from, to) {
    const out = [];
    let at = 0;
    for (const r of runs) {
      const a = Math.max(from, at),
        b = Math.min(to === undefined ? Infinity : to, at + r.t.length);
      if (a < b) out.push(run(r.t.slice(a - at, b - at), r.m, r.a, r.s, r.l));
      at += r.t.length;
    }
    return merge(out);
  }
  const concat = (...lists) => merge(lists.flat());
  // every UTF-16 unit with its marks, link, style and language, and back
  function units(runs) {
    const out = [];
    for (const r of runs) for (let i = 0; i < r.t.length; i++) out.push(run(r.t[i], r.m, r.a, r.s, r.l));
    return out;
  }
  // the marks between two places changed by fn, the links, styles and languages kept
  const setMarks = (runs, from, to, fn) =>
    merge(units(runs).map((u, i) => (i >= from && i < to ? run(u.t, fn(u.m), u.a, u.s, u.l) : u)));
  // the link between two places set (a = {href, blank}) or taken away (a = null), the rest kept
  const setLink = (runs, from, to, a) =>
    merge(units(runs).map((u, i) => (i >= from && i < to ? run(u.t, u.m, a, u.s, u.l) : u)));
  // the style between two places set (s, the name of one) or taken away (s = ''), the rest kept
  const setStyle = (runs, from, to, s) =>
    merge(units(runs).map((u, i) => (i >= from && i < to ? run(u.t, u.m, u.a, s, u.l) : u)));
  // the language between two places set (l, a code such as fr) or taken away (l = ''), the rest kept
  const setLang = (runs, from, to, l) =>
    merge(units(runs).map((u, i) => (i >= from && i < to ? run(u.t, u.m, u.a, u.s, l) : u)));
  // The link or the style at a place or of a selection (keyOf of a unit: what it has of them, '' for none), with where
  // it begins and ends: the one every non-space character between the places has, or for a caret the one of the
  // character after it (before it at the end); null for none.
  function spanAt(runs, from, to, keyFn) {
    const us = units(runs);
    let key = '';
    if (from === to) key = keyFn(us[from] || us[from - 1] || {});
    else {
      for (let i = from; i < to && i < us.length; i++) {
        if (isSpace(us[i].t)) continue;
        const ki = keyFn(us[i]);
        if (!ki || (key && ki !== key)) return null;
        key = ki;
      }
    }
    if (!key) return null;
    let at = Math.min(from, us.length - 1);
    while (at > 0 && keyFn(us[at]) !== key) at--;
    while (at < us.length && keyFn(us[at]) !== key) at++;
    let start = at,
      end = at;
    while (start > 0 && keyFn(us[start - 1]) === key) start--;
    while (end < us.length && keyFn(us[end]) === key) end++;
    return { unit: us[at], start, end };
  }
  // the link at a place or of a selection: {a, start, end}
  function linkAt(runs, from, to) {
    const found = spanAt(runs, from, to, (u) => keyOf(u.a));
    return found && { a: found.unit.a, start: found.start, end: found.end };
  }
  // the style at a place or of a selection: {s, start, end}
  function styleAt(runs, from, to) {
    const found = spanAt(runs, from, to, (u) => u.s || '');
    return found && { s: found.unit.s, start: found.start, end: found.end };
  }
  // the language at a place or of a selection: {l, start, end}
  function langAt(runs, from, to) {
    const found = spanAt(runs, from, to, (u) => u.l || '');
    return found && { l: found.unit.l, start: found.start, end: found.end };
  }

  // ---- Normalizing: what the markup can say -------------------------------------------------------------------------
  // Spaces are collapsed (as the blocks of the themes do), and so are the spaces around a line break; a mark neither
  // begins nor ends at a space, nor does a link; a mark that would begin or end inside a word takes the whole word (as
  // a word processor does when it formats at the caret), unless another one ends or begins at the same place (their
  // marks stand between the letters then), or the brackets of a link stand there; superscript and subscript stand
  // anywhere but hold no space; a mark that goes into a link from outside, or out of it, covers the whole link
  // (superscript and subscript leave it); code holds no other marks, so a space in code next to a change of the other
  // marks, or of a link, leaves the code, and a line break is never code. Works on characters (code points), so that a
  // letter outside the BMP counts.
  function chars(runs) {
    const cs = [],
      ms = [],
      ks = [],
      links = new Map();
    for (const r of runs) {
      const k = spanKey(r);
      if (k) links.set(k, { a: r.a, s: r.s, l: r.l });
      for (const ch of r.t) {
        cs.push(ch);
        ms.push(r.m);
        ks.push(k);
      }
    }
    return { cs, ms, ks, links };
  }
  function representable(runs) {
    const src = chars(runs);
    const t = collapseSpaces(src);
    unlinkEdgeSpaces(t);
    fitMarksToLinks(t);
    // a space has the marks of the characters on both sides of it, but no superscript or subscript, and a line break no
    // code
    const { cs, ms, size } = t;
    for (let i = 0; i < size; i++)
      if (isSpace(cs[i]))
        ms[i] &= (i > 0 ? ms[i - 1] : 0) & (i < size - 1 ? ms[i + 1] : 0) & ~TIGHT & (cs[i] === '\n' ? ~CODE : ALL);
    widenToWords(t);
    return { cs: t.cs, ms: t.ms, ks: t.ks, links: src.links };
  }

  // The characters with the spaces collapsed to one and the ends trimmed: the space that stays keeps only the marks it
  // shares with those that go. A no-break space alone between two characters stays one (it keeps "10 km" together);
  // next to another space, or at an end, it is what a browser put there for a typed space, and counts as one. A line
  // break ("\n") stays, without the spaces around it; one at the start, at the end or after another one goes (as
  // joinLines in funcs.go).
  function collapseSpaces(src) {
    const cs = [],
      ms = [],
      ks = [],
      size = src.cs.length;
    const pop = () => {
      cs.pop();
      ms.pop();
      ks.pop();
    };
    for (let i = 0; i < size; i++) {
      const last = cs[cs.length - 1];
      if (src.cs[i] === '\n') {
        while (cs[cs.length - 1] === ' ') pop();
        if (!cs.length || cs[cs.length - 1] === '\n') continue;
        cs.push('\n');
      } else if (src.cs[i] === NBSP && i > 0 && !isSpace(src.cs[i - 1]) && i < size - 1 && !isSpace(src.cs[i + 1]))
        cs.push(NBSP);
      else if (isSpace(src.cs[i])) {
        if (!cs.length || last === ' ' || last === '\n') {
          if (last === ' ') ms[ms.length - 1] &= src.ms[i];
          continue;
        }
        cs.push(' ');
      } else cs.push(src.cs[i]);
      ms.push(src.ms[i]);
      ks.push(src.ks[i]);
    }
    while (cs.length && (cs[cs.length - 1] === ' ' || cs[cs.length - 1] === '\n')) pop();
    return { cs, ms, ks, size: cs.length };
  }

  // A link neither begins nor ends with a space.
  function unlinkEdgeSpaces({ cs, ks, size }) {
    for (let i = 0; i < size; i++)
      if (isSpace(cs[i]) && ks[i] && (i === 0 || ks[i - 1] !== ks[i] || i === size - 1 || ks[i + 1] !== ks[i]))
        ks[i] = '';
  }

  // where the link at i begins, and where it ends
  function linkStartIn(ks, i) {
    while (i > 0 && ks[i - 1] === ks[i]) i--;
    return i;
  }
  function linkEndIn(ks, i) {
    const k = ks[i];
    while (i < ks.length && ks[i] === k) i++;
    return i;
  }

  // A mark that goes into a link from outside, or out of it, covers the whole link (superscript and subscript do not:
  // they close at the edge of the link and go on on its other side, see tokensOf); code does not reach over a space
  // next to a link.
  function fitMarksToLinks({ cs, ms, ks, size }) {
    for (let place = 0; place < size;) {
      if (!ks[place]) {
        place++;
        continue;
      }
      const end = linkEndIn(ks, place);
      for (const bit of [STRONG, EM, STRIKE, HIGHLIGHT])
        if (crossesLink(ms, place, end, bit)) for (let i = place; i < end; i++) ms[i] |= bit;
      if (place > 0 && isSpace(cs[place - 1]) && ms[place - 1] & ms[place] & CODE) ms[place - 1] &= ~CODE;
      if (end < size && isSpace(cs[end]) && ms[end - 1] & ms[end] & CODE) ms[end] &= ~CODE;
      place = end;
    }
  }

  // whether the mark covers part of the link from…to and goes on outside it
  function crossesLink(ms, from, to, bit) {
    let some = false,
      all = true;
    for (let i = from; i < to; i++) {
      if (ms[i] & bit) some = true;
      else all = false;
    }
    return (
      some && !all && ((from > 0 && ms[from - 1] & ms[from] & bit) || (to < ms.length && ms[to - 1] & ms[to] & bit))
    );
  }

  // A mark that would begin or end inside a word takes the whole word, unless another one ends or begins at the same
  // place, or the brackets of a link stand there; code holds no other marks, so a space in code next to a change of
  // the other marks leaves the code. Repeated until nothing changes.
  function widenToWords({ cs, ms, ks, size }) {
    const runStart = (bit, i) => {
      while (i > 0 && ms[i - 1] & bit) i--;
      return i;
    };
    const runEnd = (bit, i) => {
      while (i < size && ms[i] & bit) i++;
      return i;
    };
    // a mark that closes at place may do so if a link begins there ("[" follows) or if it is inside the link that ends
    // there ("]" follows); one that opens at place, if a link ends there or if it stays inside the link that begins
    // there
    const closesAtLink = (bit, p) =>
      (!!ks[p] && ks[p] !== ks[p - 1]) ||
      (!!ks[p - 1] && ks[p - 1] !== ks[p] && runStart(bit, p - 1) >= linkStartIn(ks, p - 1));
    const opensAtLink = (bit, p) =>
      (!!ks[p - 1] && ks[p - 1] !== ks[p]) || (!!ks[p] && ks[p] !== ks[p - 1] && runEnd(bit, p) <= linkEndIn(ks, p));
    // widens the marks at place (between place-1 and place); whether it changed something
    const widenAt = (place) => {
      let changed = false;
      const close = ms[place - 1] & ~ms[place],
        open = ms[place] & ~ms[place - 1];
      for (const bit of [STRONG, EM, STRIKE, HIGHLIGHT, CODE]) {
        if (close & bit && !open && isWord(cs[place]) && !closesAtLink(bit, place)) {
          for (let q = place; q < size && isWord(cs[q]) && ks[q] === ks[place]; q++) ms[q] |= bit;
          changed = true;
        }
        if (open & bit && !close && isWord(cs[place - 1]) && !opensAtLink(bit, place)) {
          for (let q = place - 1; q >= 0 && isWord(cs[q]) && ks[q] === ks[place - 1]; q--) ms[q] |= bit;
          changed = true;
        }
      }
      if (ms[place - 1] & ms[place] & CODE && (ms[place - 1] ^ ms[place]) & ~CODE && isSpace(cs[place - 1])) {
        ms[place - 1] &= ~CODE;
        changed = true;
      }
      return changed;
    };
    for (let changed = true; changed;) {
      changed = false;
      for (let p = 1; p < size; p++) if (widenAt(p)) changed = true;
    }
  }

  // ---- Writing markup -----------------------------------------------------------------------------------------------
  // A target with parentheses that are not in pairs, or with a space, would end the link early: those are written as
  // %28, %29, %20.
  function safeHref(href) {
    let depth = 0,
      paired = true;
    for (const ch of href) {
      if (ch === '(') depth++;
      else if (ch === ')' && --depth < 0) paired = false;
    }
    const out = href.replace(/ /g, '%20');
    return paired && depth === 0 ? out : out.replace(/\(/g, '%28').replace(/\)/g, '%29');
  }
  // Opens the marks in the order of their ends (the one that lasts longest outside, code always inside), closes them
  // from the inside; a link stands outside the marks inside its text and inside those that cover it. A mark that has to
  // close for another one opens again right after, or after the next space if it may not open there. Then every
  // character that could be read as markup is escaped.
  function toMarkup(runs) {
    return escapeTokens(tokensOf(representable(runs)));
  }

  const ORDER = [STRIKE, HIGHLIGHT, STRONG, EM]; // marks that end at the same place open in this order
  const isLinkKey = (e) => typeof e === 'string';

  // The tokens of the markup: {d: '**'} for a mark, a "[" or the end of a link (end: true), {c: 'x', code, link} for a
  // character (inside code, inside a link).
  function tokensOf({ cs, ms, ks, links }) {
    const size = cs.length;
    const tokens = [];
    const stack = []; // bits of the open marks, the key of an open link
    const marksOpen = () => stack.reduce((acc, e) => acc | (isLinkKey(e) ? 0 : e), 0);
    // where a mark ends, looking past spaces (whether a space has it decides nothing about the order)
    const endOf = (bit, p) => {
      let end = p;
      for (let q = p; q < size && (ms[q] & bit || isSpace(cs[q])); q++) if (ms[q] & bit) end = q + 1;
      return end;
    };
    // the first place in the stack that has to close for what place wants (-1: nothing); code closes when another mark
    // or a link has to open, superscript and subscript where a link begins or ends (they hold none, and go on inside it
    // or after it)
    const cutFor = (want, wantLink) => {
      let cut = stack.findIndex((e) => (isLinkKey(e) ? e !== wantLink : !(want & e)));
      const needLink = !!wantLink && !stack.includes(wantLink);
      const min = (i) => (i >= 0 && (cut < 0 || i < cut) ? i : cut);
      if (needLink) cut = min(stack.findIndex((e) => !isLinkKey(e) && e & TIGHT));
      const ci = stack.indexOf(CODE);
      if (ci >= 0 && (want & ~CODE & ~marksOpen() || needLink)) cut = min(ci);
      return cut;
    };
    const closeFrom = (cut) => {
      for (let i = stack.length - 1; i >= cut; i--) {
        const e = stack[i];
        if (isLinkKey(e)) {
          const { a, s, l } = links.get(e);
          const end = a ? '](' + safeHref(a.href) + ')' + attrsText(a.blank, s, l) : ']' + attrsText(false, s, l);
          tokens.push({ d: end, end: true });
        } else tokens.push({ d: DELIM[e] });
      }
      stack.length = cut;
    };
    const open = (e, d) => {
      tokens.push({ d });
      stack.push(e);
    };
    // opens the marks and the link that place wants and that are not open yet; here is where its tokens begin.
    // Superscript and subscript open inside the others, and inside a word too; code innermost.
    const openAt = (place, want, wantLink, here) => {
      const missing = want & ~marksOpen();
      const linkHere = !!wantLink && !stack.includes(wantLink);
      const lend = linkHere ? linkEndIn(ks, place) : -1;
      const byEnd = (bits) => bits.filter((b) => missing & b).sort((a, b) => endOf(b, place) - endOf(a, place));
      const order = byEnd(ORDER).concat(byEnd([SUP, SUB]));
      const outer = linkHere ? order.filter((b) => !(b & TIGHT) && endOf(b, place) > lend) : order;
      const inner = linkHere ? order.filter((b) => b & TIGHT || endOf(b, place) <= lend) : [];
      if (missing & CODE) (linkHere ? inner : outer).push(CODE);
      // in front of a word, after something other than a letter or digit: what is written here counts as that
      const free = place === 0 || !isWord(cs[place - 1]) || tokens.length > here;
      for (const b of outer) if (free || b & TIGHT) open(b, DELIM[b]);
      if (linkHere) open(wantLink, '[');
      for (const b of inner) if (free || linkHere || b & TIGHT) open(b, DELIM[b]);
    };
    for (let place = 0; place <= size; place++) {
      const want = place < size ? ms[place] : 0,
        wantLink = place < size ? ks[place] : '';
      const here = tokens.length;
      const cut = cutFor(want, wantLink);
      if (cut >= 0) closeFrom(cut);
      if (place < size && !isSpace(cs[place])) openAt(place, want, wantLink, here);
      if (place < size && cs[place] === '\n') tokens.push({ d: '\\\n', br: true });
      else if (place < size) tokens.push({ c: cs[place], code: stack.includes(CODE), link: stack.some(isLinkKey) });
    }
    return tokens;
  }

  // The tokens written out, with every character escaped that could be read as markup: by the characters around it,
  // as they are written (an escaped character counts as the backslash in front of it).
  function escapeTokens(tokens) {
    let out = '',
      prev = '';
    for (let i = 0; i < tokens.length; i++) {
      const tk = tokens[i];
      if (tk.d) {
        out += tk.d;
        prev = tk.d[tk.d.length - 1];
        continue;
      }
      const after = tokens[i + 1];
      const next = after ? (after.d ? after.d[0] : after.c) : '';
      const before = i > 0 && tokens[i - 1].c !== undefined ? tokens[i - 1].c : prev;
      const esc = mustEscape({ tokens, i, prev, next, before });
      out += (esc ? '\\' : '') + tk.c;
      prev = esc ? '\\' : tk.c;
    }
    return out;
  }

  const classOf = (ch) => (!ch || isSpace(ch) ? 'space' : isWord(ch) ? 'word' : 'other');

  // Per character that may have to be escaped: whether it has to, between prev and next as they are written (before:
  // the character itself before it, escaped or not).
  const emphasisLike = ({ ch, prev, next }) =>
    prev === ch || next === ch || classOf(prev) !== classOf(next) || classOf(prev) === 'other';
  // superscript and subscript begin and end next to anything but a space
  const tightLike = ({ before, next }) => !isSpace(before || ' ') || !isSpace(next || ' ');
  const ESCAPE_IF = {
    '*': emphasisLike,
    _: emphasisLike,
    '`': emphasisLike,
    '=': ({ prev, next, before }) => prev === '=' || next === '=' || before === '=',
    '^': tightLike,
    '~': tightLike,
    '[': ({ tk }) => tk.link,
    ']': ({ tk, next }) => tk.link || next === '(' || next === '{',
    '{': ({ tokens, i }) => (i > 0 && !!tokens[i - 1].end) || anchorTail(tokens, i),
  };
  // whether the character of tokens[i] has to be escaped (at: {tokens, i, prev, next, before}, see ESCAPE_IF)
  function mustEscape(at) {
    const tk = at.tokens[at.i],
      ch = tk.c;
    if (ch === '\\') return !!at.next && (ESCAPABLE.includes(at.next) || at.next === '\n');
    if (tk.code) return ch === '`';
    const rule = ESCAPE_IF[ch];
    return !!rule && !!rule({ ...at, tk, ch });
  }

  // "{#name}" or "{.name}" at the very end would be read as the anchor or the style of the block (any braces there are
  // escaped)
  function anchorTail(tokens, i) {
    const rest = tokens.slice(i);
    return rest.every((tk) => tk.c !== undefined) && /^\{[^{}]*\}$/.test(rest.map((tk) => tk.c).join(''));
  }

  // The runs as the markup keeps them: what the page shows once it is saved (a mark the markup cannot say is gone, or
  // covers the word).
  const normalize = (runs) => parse(toMarkup(runs));
  // The same marks and links on the text as it is, spaces and all (for the text being edited): a space has the marks of
  // the characters on both sides of it, and their link if they share it.
  function keep(runs) {
    const us = units(runs),
      ks = units(normalize(runs));
    for (let i = 0, j = 0; i < us.length; i++) {
      if (isSpace(us[i].t)) continue;
      while (j < ks.length && isSpace(ks[j].t)) j++;
      const k = ks[j++] || { m: 0 };
      us[i] = run(us[i].t, k.m, k.a, k.s, k.l);
    }
    for (let i = 0; i < us.length; i++) {
      if (!isSpace(us[i].t)) continue;
      let from = i,
        to = i;
      while (from >= 0 && isSpace(us[from].t)) from--;
      while (to < us.length && isSpace(us[to].t)) to++;
      const both = from >= 0 && to < us.length;
      us[i] = run(
        us[i].t,
        both ? us[from].m & us[to].m : 0,
        both && keyOf(us[from].a) === keyOf(us[to].a) ? us[from].a : null,
        both && us[from].s === us[to].s ? us[from].s : '',
        both && us[from].l === us[to].l ? us[from].l : '',
      );
    }
    return merge(us);
  }

  // The marks every non-space character between two places has (all of them for a collapsed caret: the marks of the
  // character before it, or after it at the start).
  function marksIn(runs, from, to) {
    const us = units(runs);
    if (from === to) return from > 0 ? us[from - 1].m : us.length ? us[0].m : 0;
    let all = ALL,
      any = false;
    for (let i = from; i < to && i < us.length; i++)
      if (!/\s/.test(us[i].t)) {
        all &= us[i].m;
        any = true;
      }
    return any ? all : 0;
  }

  // ---- What a link leads to -----------------------------------------------------------------------------------------
  // What was typed as the target of a link, as the target it means: "www.…" a web address, "/page" a page of the site,
  // an e-mail address, a number to call, the name of one of the anchors given; anything else as it is (TARGET says
  // whether it is one).
  const HTTPS = 'https:' + '//'; // the scheme of "www.…": the link the editor writes (nothing is loaded from it)
  function targetOf(raw, anchors) {
    const target = String(raw).trim();
    if (/^www\./i.test(target)) return HTTPS + target;
    if (/^\/(?!\/)/.test(target)) return 'ref:' + target;
    if (/^[^\s@/:]+@[^\s@/]+\.[a-z]{2,}$/i.test(target)) return 'mailto:' + target;
    if (/^\+?[0-9][0-9 ()./-]{4,}$/.test(target)) return 'tel:' + target.replace(/[\s()]/g, '');
    if ((anchors || []).includes(target)) return '#' + target;
    return target;
  }
  // a name for an anchor from a text: "Über uns" → "ueber-uns"
  const slug = (text) =>
    String(text)
      .replace(/\s+/g, ' ')
      .trim()
      .toLowerCase()
      .replace(/ä/g, 'ae')
      .replace(/ö/g, 'oe')
      .replace(/ü/g, 'ue')
      .replace(/ß/g, 'ss')
      .normalize('NFD')
      .replace(/\p{M}/gu, '')
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+/, '')
      .slice(0, 40)
      .replace(/-+$/, '') || 'anchor';

  C.markup = {
    STRONG,
    EM,
    STRIKE,
    CODE,
    HIGHLIGHT,
    SUP,
    SUB,
    TARGET,
    NAME,
    LANG,
    run,
    readAttrs,
    parse,
    toMarkup,
    normalize,
    keep,
    textOf,
    slice,
    concat,
    setMarks,
    setLink,
    setStyle,
    styleAt,
    setLang,
    langAt,
    linkAt,
    marksIn,
    isWord,
    targetOf,
    slug,
  };
})();
