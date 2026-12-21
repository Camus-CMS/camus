// What differs between two states of a page or a file: field by field with the names the form gives them, line by
// line, or the two side by side as the page shows them. The history of a page (view-history.js) and the review of a
// request (view-review.js) show it.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, compareData, diffLines, diffSeq, diffWords, h, icon, t, tn } = C;

  // Unchanged lines shown around a change; longer runs of unchanged lines fold.
  const CONTEXT = 3;

  // How a page can be compared: its fields, its YAML, or as it shows.
  const MODES = [
    ['fields', t('Fields')],
    ['yaml', 'YAML'],
    ['visual', t('Side by side')],
  ];

  // What a page differs in between two states (before and after as GET /models gives them, null where it is missing),
  // shown the chosen way (mode, see MODES): sides are the two sides of the pages side by side (see sideBySide), and
  // ignoreFormat compares the YAML as the form writes it.
  async function page({ before, after, site, mode, ignoreFormat, sides }) {
    if (mode === 'visual') return [sideBySide(sides)];
    if ((after && after.parse_error) || (before && before.parse_error))
      return [
        h('p', { class: 'banner warn' }, t('The YAML does not parse: only the lines are compared.')),
        lines(before ? before.yaml : '', after ? after.yaml : ''),
      ];
    if (mode === 'fields') return [fields(before && before.data, after && after.data, site)];
    if (!ignoreFormat) return [lines(before ? before.yaml : '', after ? after.yaml : '')];
    return [lines(...(await Promise.all([formYAML(before), formYAML(after)])))];
  }

  // The YAML of a page as the form writes it (the same serializer for every state): only the content counts, not
  // quotes, line breaks or the form of lists. A page saved from the form is written anew as a whole, so without this a
  // small change can look like a change of every line.
  const written = new WeakMap(); // a page → its YAML as the form writes it
  function formYAML(doc) {
    if (!doc) return Promise.resolve('');
    if (!written.has(doc))
      written.set(
        doc,
        api.convert({ data: doc.data }).then((res) => res.yaml),
      );
    return written.get(doc);
  }

  // The choice of how a page is compared (see MODES; modes: the ids of those offered, all by default), and in the YAML
  // whether its form counts: onMode(mode) and onIgnoreFormat(ignore) hear of a change.
  function controls({ mode, ignoreFormat, onMode, onIgnoreFormat, modes }) {
    return [
      h(
        'div',
        { class: 'row', role: 'group', 'aria-label': t('Show') },
        MODES.filter(([id]) => !modes || modes.includes(id)).map(([id, label]) =>
          h(
            'button',
            {
              type: 'button',
              class: 'btn small toggle',
              'aria-pressed': String(mode === id),
              onclick: () => onMode(id),
            },
            label,
          ),
        ),
      ),
      mode === 'yaml'
        ? h(
            'label',
            {
              class: 'check',
              title: t(
                'Compares the YAML as the form writes it: quotes, line breaks and the form of lists do not count.',
              ),
            },
            h('input', {
              type: 'checkbox',
              checked: ignoreFormat,
              onchange: (e) => onIgnoreFormat(e.target.checked),
            }),
            ' ',
            t('Ignore formatting'),
          )
        : null,
    ];
  }

  // ---- Field by field ----------------------------------------------------------------------------------------------

  // What differs between two values of a page (its data), field by field with the names the form gives them.
  function fields(before, after, site) {
    const changes = compareData(before || {}, after || {});
    if (!changes.length) return h('p', { class: 'muted history-same' }, t('No differences.'));
    const page = after || before || {};
    return h(
      'ul',
      { class: 'history-changes' },
      changes.map((change) => {
        const { label, def } = describePath(change.path, page, before || {}, site);
        return h(
          'li',
          { class: ['history-change', change.kind] },
          h('div', { class: 'history-field' }, h('strong', {}, label), ' ', kindChip(change)),
          changeBody(change, def),
        );
      }),
    );
  }

  function kindChip(change) {
    const [cls, label] = {
      added: ['added', t('Added')],
      removed: ['deleted', t('Removed')],
      changed: ['modified', t('Changed')],
      moved: ['modified', t('Moved')],
    }[change.kind];
    return h('span', { class: ['chip', cls] }, label);
  }

  function changeBody(change, def) {
    switch (change.kind) {
      case 'added':
        return h('div', { class: 'history-value' }, h('ins', {}, valueText(change.after, def)));
      case 'removed':
        return h('div', { class: 'history-value' }, h('del', {}, valueText(change.before, def)));
      case 'moved':
        return h(
          'div',
          { class: 'history-value muted' },
          t('from place {from} to place {to}', { from: change.from + 1, to: change.to + 1 }),
        );
    }
    const { before, after } = change;
    const long = (value) => typeof value === 'string' && (value.length > 60 || value.includes('\n'));
    if (typeof before === 'string' && typeof after === 'string' && (long(before) || long(after)))
      return h(
        'div',
        { class: 'history-value history-text' },
        diffWords(before, after).map((run) =>
          run.op === 'same' ? run.text : h(run.op === 'add' ? 'ins' : 'del', {}, run.text),
        ),
      );
    return h(
      'div',
      { class: 'history-value' },
      h('del', {}, valueText(before, def)),
      ' → ',
      h('ins', {}, valueText(after, def)),
    );
  }

  // A value as the form shows it: the label of a choice, yes or no, a list of words as a list, everything else as
  // lines like those of YAML.
  function valueText(value, def) {
    if (value === undefined || value === null || value === '') return t('(empty)');
    if (typeof value === 'boolean') return value ? t('yes') : t('no');
    if (def && def.labels && typeof value === 'string' && def.labels[value]) return def.labels[value];
    if (Array.isArray(value) && value.every((item) => item === null || typeof item !== 'object'))
      return value.join(', ');
    if (typeof value === 'object') return yamlLines(value, '').join('\n');
    return String(value);
  }

  // Structured data as lines like YAML: "key: value", a list item behind "- ", what is inside indented.
  function yamlLines(value, indent) {
    if (Array.isArray(value) && value.length)
      return value.flatMap((item) => {
        const [first, ...rest] = yamlLines(item, indent + '  ');
        return [indent + '- ' + first.slice(indent.length + 2), ...rest];
      });
    if (isFilled(value))
      return Object.entries(value).flatMap(([key, inner]) =>
        isFilled(inner) || (Array.isArray(inner) && inner.length)
          ? [indent + key + ':', ...yamlLines(inner, indent + '  ')]
          : [indent + key + ': ' + scalar(inner)],
      );
    return [indent + scalar(value)];
  }
  const isFilled = (value) =>
    value !== null && typeof value === 'object' && !Array.isArray(value) && Object.keys(value).length > 0;
  const scalar = (value) =>
    value === null || value === undefined
      ? ''
      : Array.isArray(value)
        ? '[]'
        : typeof value === 'object'
          ? '{}'
          : String(value);

  // The name of the place path leads to, in the words of the form: "Metadata › Date", "Content › 2. Text › Text",
  // "Members › Anna Berg · Chair › Role".
  // def: the definition of the field there (for the labels of a choice). page is the data the path is read in
  // (the newer state; for what was removed, the older one).
  function describePath(path, page, older, site) {
    const parts = [];
    const schema = (site && site.schemas && site.schemas[page.type]) || null;
    let defs = null; // the field definitions of the object the path is in
    let def = null;
    let value = page;
    let fallback = older;
    for (let i = 0; i < path.length; i++) {
      const key = path[i];
      const inPage = value && typeof value === 'object' ? value[key] : undefined;
      const inOlder = fallback && typeof fallback === 'object' ? fallback[key] : undefined;
      if (i === 0) {
        const top = topLevel(key, schema, site);
        parts.push(top.part);
        defs = top.defs;
      } else if (typeof key === 'number') {
        const item = itemStep(key, inPage === undefined ? inOlder : inPage, def, site);
        parts.push(item.part);
        defs = item.defs;
        def = null;
      } else {
        def = defs ? defs.find((field) => field.name === key) || null : null;
        parts.push(fieldName(key, def, path.slice(0, i)));
      }
      value = inPage;
      fallback = inOlder;
    }
    return { label: parts.filter(Boolean).join(' › '), def };
  }

  // The name of a field: its label; the columns of a column element and the list of elements in a column go without
  // one (the element and the column already say it).
  function fieldName(key, def, before) {
    if (def) return def.label || def.name;
    if (key === 'columns' || (key === 'elements' && before[before.length - 2] === 'columns')) return '';
    return key === 'elements' ? t('Content elements') : key;
  }

  // The first step of a path: title and type, the metadata, or the fields (named by their own labels only).
  function topLevel(key, schema, site) {
    if (key === 'title') return { part: t('Title'), defs: null };
    if (key === 'type') return { part: t('Type'), defs: null };
    if (key === 'meta') return { part: t('Metadata'), defs: schema ? schema.meta || [] : (site && site.meta) || [] };
    if (key === 'fields') return { part: '', defs: schema ? schema.fields : [] };
    return { part: key, defs: null };
  }

  // The fields a change of a page names (Change.fields of GET /changes: "title", "meta.date", "fields.body" …) by the
  // names the form gives them, in its order: the page's own first (title, type), then the metadata and the fields, each
  // as the type of the page (pageType) lists them in site.
  function fieldNames(keys, pageType, site) {
    const schema = (site && site.schemas && site.schemas[pageType]) || null;
    const named = keys.map((key) => {
      const dot = key.indexOf('.');
      if (dot < 0) return { label: topLevel(key, schema, site).part, rank: 0, at: 0 };
      const [top, name] = [key.slice(0, dot), key.slice(dot + 1)];
      const defs = topLevel(top, schema, site).defs || [];
      const at = defs.findIndex((field) => field.name === name);
      return {
        label: fieldName(name, at < 0 ? null : defs[at], [top]),
        rank: top === 'meta' ? 1 : 2,
        at: at < 0 ? defs.length : at,
      };
    });
    return named
      .sort((a, b) => a.rank - b.rank || a.at - b.at)
      .map((field) => field.label)
      .filter(Boolean);
  }

  // An item of a list (at index) as a step of a path, with the definitions of its fields: an entry of a list of entries
  // (list: the definition of that field) by its first texts (see js/entries.js), else as itemName names it.
  function itemStep(index, item, list, site) {
    if (list && list.type === 'list') {
      const entry = item && typeof item === 'object' ? item : {};
      return { part: C.entries.summaryOf(entry, list.fields || [], index), defs: list.fields || [] };
    }
    return { part: itemName(index, item, site), defs: elementDefs(item, site) };
  }

  // An item of a list: a content element by its place and kind ("2. Text"), a column by its number.
  function itemName(index, item, site) {
    const type = item && typeof item === 'object' ? item.type : null;
    if (type) {
      const def = site && site.elements && site.elements[type];
      return t('{n}. {element}', { n: index + 1, element: (def && def.title) || type });
    }
    if (item && typeof item === 'object' && Array.isArray(item.elements)) return t('Column {n}', { n: index + 1 });
    return String(index + 1) + '.';
  }
  const elementDefs = (item, site) =>
    item && typeof item === 'object' && item.type && site && site.elements && site.elements[item.type]
      ? site.elements[item.type].fields
      : null;

  // ---- Side by side ------------------------------------------------------------------------------------------------

  // Two states as the page shows them, the older one first, each with the theme of its time: sides are {caption, url,
  // reason, state}, url the page in that state, or reason why there is nothing to show. They scroll together (at the
  // same share of their height) unless that is switched off; where both show a page, a button marks what changed (see
  // changeMarks).
  function sideBySide(sides) {
    const together = h('input', { type: 'checkbox', checked: true });
    const panes = sides.map(pane);
    const frames = panes.map((el) => el.querySelector('iframe')).filter(Boolean);
    // where a scroll that following started in a frame lands: the scroll event it causes there is its echo, not the
    // reader, and must not move the other page back
    const expected = new Map();
    // A jump to a change (see changeMarks) takes each page to its own place of it: the other page does not follow.
    const jump = (frame, y) => {
      const view = frame.contentWindow;
      const room = Math.max(0, view.document.documentElement.scrollHeight - view.innerHeight);
      const target = Math.round(Math.min(Math.max(0, y), room));
      if (Math.abs(view.scrollY - target) < 1) return;
      expected.set(frame, target);
      view.scrollTo(0, target);
    };
    const marks = frames.length === 2 ? changeMarks(frames, jump) : null;
    const follow = (frame) => {
      const view = frame.contentWindow;
      const echo = expected.get(frame);
      expected.delete(frame);
      if ((echo !== undefined && Math.abs(view.scrollY - echo) <= 2) || !together.checked) return;
      const share = scrollShare(view);
      for (const other of frames) {
        const otherView = other.contentWindow;
        if (other === frame || !otherView || !otherView.document) continue;
        const target = scrollTarget(otherView, share);
        if (Math.abs(otherView.scrollY - target) < 1) continue;
        expected.set(other, target);
        otherView.scrollTo(0, target);
      }
    };
    for (const frame of frames)
      frame.addEventListener('load', () => {
        const view = frame.contentWindow;
        if (!view || !view.document) return;
        // A theme may scroll smoothly (scroll-behavior: smooth). The page that follows has to jump at once: gliding,
        // it would report every step on its way and pull the page being read back.
        view.document.documentElement.style.scrollBehavior = 'auto';
        view.addEventListener('scroll', () => follow(frame));
        if (marks) marks.draw();
      });
    return h(
      'div',
      { class: ['history-visual', marks && marking ? 'marking' : null] },
      h(
        'div',
        { class: 'row history-visual-bar' },
        h('label', { class: 'check' }, together, ' ', t('Scroll together')),
        marks ? marks.controls : null,
      ),
      h('div', { class: 'history-panes' }, panes),
    );
  }

  // ---- What changed, marked in the pages side by side ---------------------------------------------------------------

  // Whether the changes are marked: the choice holds for the next comparison, and the browser remembers it.
  const MARKS_KEY = 'camus.compare.marks';
  let marking = localStorage.getItem(MARKS_KEY) === 'on';

  // The kinds of marks: what went, in the older page, and what came, in the newer one; and the change jumped to, in
  // either page (the kind and "-current"). A highlight of the CSS Custom Highlight API carries the name, an image the
  // attribute; neither changes how the page is laid out.
  const MARK = { del: 'camus-removed', add: 'camus-added' };
  const CURRENT = '-current';
  const MARK_ATTR = 'data-camus-change';
  const CURRENT_ATTR = 'data-camus-current';
  const MARK_CSS = `
::highlight(camus-removed) { background-color: rgba(220, 38, 38, 0.35); text-decoration: line-through rgba(185, 28, 28, 0.9); }
::highlight(camus-added) { background-color: rgba(22, 163, 74, 0.35); }
::highlight(camus-removed-current) { background-color: rgba(220, 38, 38, 0.6); }
::highlight(camus-added-current) { background-color: rgba(22, 163, 74, 0.6); }
[${MARK_ATTR}] { outline: 4px solid; outline-offset: 2px; }
[${MARK_ATTR}="camus-removed"] { outline-color: rgb(220, 38, 38); }
[${MARK_ATTR}="camus-added"] { outline-color: rgb(22, 163, 74); }
[${CURRENT_ATTR}] { outline-width: 8px; }`;

  // The button that marks in the two pages (older and newer: their frames) what changed between them, word by word,
  // and an image that came or went; beside it, at how many places, and arrows that lead from one change to the next:
  // jump(frame, y) scrolls a page to y. controls go beside "Scroll together"; draw() marks anew once a page has loaded
  // (also another one a link led to).
  function changeMarks([older, newer], jump) {
    let changes = null; // the changes between the pages (see changesBetween), while they are marked
    let current = -1; // the change jumped to last
    const note = h('span', { class: 'muted history-marks-note', 'aria-live': 'polite' });
    const arrow = (by, label, name) =>
      h(
        'button',
        { type: 'button', class: 'icon', title: label, 'aria-label': label, onclick: () => go(by) },
        icon(name),
      );
    const steps = h(
      'span',
      { class: 'history-marks-steps', hidden: true },
      arrow(-1, t('Previous change'), 'arrow-up'),
      arrow(1, t('Next change'), 'arrow-down'),
    );
    const button = h(
      'button',
      {
        type: 'button',
        class: 'btn small toggle',
        'aria-pressed': String(marking),
        title: t('Marks what went in the older page (red) and what came in the newer one (green), word by word.'),
        onclick: () => {
          marking = !marking;
          localStorage.setItem(MARKS_KEY, marking ? 'on' : 'off');
          button.setAttribute('aria-pressed', String(marking));
          button.closest('.history-visual').classList.toggle('marking', marking);
          draw();
        },
      },
      t('Highlight changes'),
    );
    const pages = () => [older, newer].map(loadedPage);
    function draw() {
      const docs = pages();
      for (const doc of docs) if (doc) unmark(doc);
      changes = null;
      current = -1;
      if (marking && !docs.includes(null)) {
        changes = changesBetween(docs[0], docs[1]);
        mark(
          docs[0],
          MARK.del,
          changes.flatMap((change) => change.older),
        );
        mark(
          docs[1],
          MARK.add,
          changes.flatMap((change) => change.newer),
        );
      }
      tell();
    }
    // To the change by places on (1) or back (-1), round from the last to the first and back.
    function go(by) {
      const docs = pages();
      if (!changes || !changes.length || docs.includes(null)) return;
      const count = changes.length;
      current = current < 0 ? (by > 0 ? 0 : count - 1) : (current + by + count) % count;
      const change = changes[current];
      mark(docs[0], MARK.del + CURRENT, change.older, CURRENT_ATTR);
      mark(docs[1], MARK.add + CURRENT, change.newer, CURRENT_ATTR);
      for (const [frame, doc, piece] of [
        [older, docs[0], change.olderAt],
        [newer, docs[1], change.newerAt],
      ])
        if (piece) jump(frame, scrollPlace(doc, piece));
      tell();
    }
    function tell() {
      const count = changes ? changes.length : 0;
      if (!changes) note.textContent = '';
      else if (!count) note.textContent = t('No visible differences.');
      else if (current < 0) note.textContent = tn(count, '{n} change', '{n} changes');
      else note.textContent = t('Change {n} of {count}', { n: current + 1, count });
      steps.hidden = !count;
    }
    return { controls: [button, note, steps], draw };
  }

  // The page a frame shows once it has loaded (not the empty one before), or null.
  function loadedPage(frame) {
    const doc = frame.contentDocument;
    return doc && doc.body && doc.readyState === 'complete' && doc.URL !== 'about:blank' ? doc : null;
  }

  // What differs between two pages as they show: their words (also signs) and images in the order they come, compared
  // as two sequences. The changes in the order of the pages, neighboring words that went and came as one: each with
  // the pieces of the older page that went (older) and of the newer one that came (newer), and where it lies in either
  // page (olderAt, newerAt): its first piece, or where nothing went or came there, the piece it stands before.
  function changesBetween(older, newer) {
    const before = pieces(older);
    const after = pieces(newer);
    const went = before.map(() => -1); // the change a piece of the older page is part of
    const came = after.map(() => -1);
    const changes = [];
    let within = false; // the step before also changed
    let i = 0;
    let j = 0;
    for (const step of diffSeq(before, after, (a, b) => a.text === b.text)) {
      if (step.op === 'same') {
        i++;
        j++;
        within = false;
        continue;
      }
      if (!within) changes.push({ older: [], newer: [], olderAt: i, newerAt: j });
      within = true;
      if (step.op === 'del') went[i++] = changes.length - 1;
      else came[j++] = changes.length - 1;
    }
    slid(before, went).forEach((change, at) => {
      if (change >= 0) changes[change].older.push(before[at]);
    });
    slid(after, came).forEach((change, at) => {
      if (change >= 0) changes[change].newer.push(after[at]);
    });
    for (const change of changes) {
      change.olderAt = change.older[0] || before[Math.min(change.olderAt, before.length - 1)] || null;
      change.newerAt = change.newer[0] || after[Math.min(change.newerAt, after.length - 1)] || null;
    }
    return changes;
  }

  // Which change each piece of a page is part of (changes[at], -1 for none), each run of a change moved to where it
  // reads best. A run can move by a piece where the one it leaves is the same as the one it takes: a sentence that came
  // after another reads as "This came." and not as ". This came" (with the full stop of the sentence before). Of the
  // places it can take, the run goes where it lies in the fewest texts and begins and ends between words.
  function slid(list, changes) {
    const out = [...changes];
    const owner = (piece) => piece.node || piece.image;
    const score = (first, last) => {
      let texts = 1;
      for (let at = first + 1; at <= last; at++) if (owner(list[at]) !== owner(list[at - 1])) texts++;
      return texts * 3 - (gapBefore(list[first]) ? 1 : 0) - (gapAfter(list[last]) ? 1 : 0);
    };
    for (let first = 0; first < out.length; first++) {
      const change = out[first];
      if (change < 0) continue;
      let last = first;
      while (last + 1 < out.length && out[last + 1] === change) last++;
      for (let at = first; at <= last; at++) out[at] = -1;
      const length = last - first;
      // as far back as the run can go, then forward place by place
      let from = first;
      while (from > 0 && out[from - 1] < 0 && list[from - 1].text === list[from + length].text) from--;
      let best = from;
      let bestScore = score(from, from + length);
      for (
        let start = from + 1;
        start + length < out.length && out[start + length] < 0 && list[start - 1].text === list[start + length].text;
        start++
      ) {
        const here = score(start, start + length);
        if (here < bestScore) [best, bestScore] = [start, here];
      }
      for (let at = best; at <= best + length; at++) out[at] = change;
      first = Math.max(last, best + length);
    }
    return out;
  }
  // Whether a piece begins or ends between words: at the edge of its text or beside a space (an image always does).
  const gapBefore = (piece) => !piece.node || piece.start === 0 || /\s/.test(piece.node.data[piece.start - 1]);
  const gapAfter = (piece) =>
    !piece.node || piece.end === piece.node.data.length || /\s/.test(piece.node.data[piece.end]);

  // What a page shows, piece by piece: each word and sign of a text {text, node, start, end} and each image {text,
  // image} (named by its file), in the order of the page; what is not shown (display: none, scripts, styles) left out.
  const WORD = /[\p{L}\p{N}_]+|[^\s\p{L}\p{N}_]/gu;
  const UNSEEN = new Set(['script', 'style', 'noscript', 'template', 'iframe', 'object', 'title', 'desc']);
  function pieces(doc) {
    const out = [];
    const walk = (parent) => {
      for (let node = parent.firstChild; node; node = node.nextSibling) {
        if (node.nodeType === Node.TEXT_NODE)
          for (const word of node.data.matchAll(WORD))
            out.push({ text: word[0], node, start: word.index, end: word.index + word[0].length, at: out.length });
        else if (node.nodeType === Node.ELEMENT_NODE && !UNSEEN.has(node.localName) && seen(node))
          if (node.localName === 'img') out.push({ text: '\u0000' + imageName(node), image: node, at: out.length });
          else walk(node);
      }
    };
    walk(doc.body);
    return out;
  }
  // Whether an element is laid out: one with display: contents has no box of its own, but what is in it shows.
  const seen = (el) =>
    !el.checkVisibility ||
    el.checkVisibility() ||
    el.ownerDocument.defaultView.getComputedStyle(el).display === 'contents';
  // An image by the name of its file and how it is shown (its crop, width, format: the parameters of its address).
  // Each side has addresses of its own (the release, the preview) and names its state and the version of the file in
  // them; those do not count.
  const OF_THE_STATE = ['v', 'release', 'at', 'camus-state', 'camus-view'];
  function imageName(img) {
    const [address, query = ''] = (img.getAttribute('src') || '').split('#')[0].split('?');
    const params = new URLSearchParams(query);
    for (const name of OF_THE_STATE) params.delete(name);
    params.sort();
    return address.split('/').pop() + '?' + params;
  }

  // Pieces that follow each other in one text, joined to one place {node, start, end}; an image stays one {image}.
  function joined(list) {
    const places = [];
    for (const piece of list) {
      const last = places[places.length - 1];
      if (piece.node && last && last.node === piece.node && last.at === piece.at - 1) {
        last.end = piece.end;
        last.at = piece.at;
      } else places.push({ ...piece });
    }
    return places;
  }

  // Marks pieces of a page under a name (MARK, or with CURRENT the change jumped to): the words as a highlight of that
  // name, an image by the attribute (attr) with the name; what the name marked before goes.
  function mark(doc, name, list, attr = MARK_ATTR) {
    const view = doc.defaultView;
    const style = markStyle(doc);
    if (style && !doc.adoptedStyleSheets.includes(style)) doc.adoptedStyleSheets = [...doc.adoptedStyleSheets, style];
    for (const el of doc.querySelectorAll('[' + attr + '="' + name + '"]')) el.removeAttribute(attr);
    const highlight = highlightOf(view, name);
    if (highlight) {
      highlight.clear();
      if (attr === CURRENT_ATTR) highlight.priority = 1; // over the marks of the other changes
    }
    for (const place of joined(list)) {
      if (place.image) {
        place.image.setAttribute(attr, name);
        continue;
      }
      if (!highlight) continue;
      const range = doc.createRange();
      range.setStart(place.node, place.start);
      range.setEnd(place.node, place.end);
      highlight.add(range);
    }
  }

  // The highlight of a name in a page, registered once and from then on emptied and filled in place; null where the
  // browser has no CSS Custom Highlight API. Safari before WebKit 306396 and 321567 (2026) leaves painted what the
  // registry drops or replaces, but repaints the words a highlight gains or loses.
  function highlightOf(view, name) {
    if (!view.Highlight || !view.CSS || !view.CSS.highlights) return null;
    let highlight = view.CSS.highlights.get(name);
    if (!highlight) {
      highlight = new view.Highlight();
      view.CSS.highlights.set(name, highlight);
    }
    return highlight;
  }

  // Takes the marks out of a page: the highlights are emptied first (see highlightOf), then dropped.
  function unmark(doc) {
    const view = doc.defaultView;
    if (view.CSS && view.CSS.highlights)
      for (const kind of Object.values(MARK))
        for (const name of [kind, kind + CURRENT]) {
          const highlight = view.CSS.highlights.get(name);
          if (highlight) highlight.clear();
          view.CSS.highlights.delete(name);
        }
    for (const attr of [MARK_ATTR, CURRENT_ATTR])
      for (const el of doc.querySelectorAll('[' + attr + ']')) el.removeAttribute(attr);
    const style = styles.get(doc);
    if (style) doc.adoptedStyleSheets = doc.adoptedStyleSheets.filter((sheet) => sheet !== style);
  }

  // Where to scroll a page so that a piece of it shows: a third of the window below the top, so what leads to it shows
  // as well.
  function scrollPlace(doc, piece) {
    const view = doc.defaultView;
    let box;
    if (piece.image) box = piece.image.getBoundingClientRect();
    else {
      const range = doc.createRange();
      range.setStart(piece.node, piece.start);
      range.setEnd(piece.node, piece.end);
      box = range.getBoundingClientRect
        ? range.getBoundingClientRect()
        : piece.node.parentElement.getBoundingClientRect();
    }
    return view.scrollY + box.top - view.innerHeight / 3;
  }

  // The look of the marks in a page, as a style sheet of its own (no element in the page, and whatever the page's
  // Content-Security-Policy says of inline styles); null where the browser cannot add one.
  const styles = new WeakMap(); // a page → its style sheet of the marks
  function markStyle(doc) {
    const view = doc.defaultView;
    if (!('adoptedStyleSheets' in doc) || !view.CSSStyleSheet) return null;
    if (!styles.has(doc)) {
      const sheet = new view.CSSStyleSheet();
      sheet.replaceSync(MARK_CSS);
      styles.set(doc, sheet);
    }
    return styles.get(doc);
  }

  // How far a page is scrolled, as a share of how far it can be (0 … 1), and where another page is at the same share.
  function scrollShare(view) {
    const room = view.document.documentElement.scrollHeight - view.innerHeight;
    return room > 0 ? view.scrollY / room : 0;
  }
  const scrollTarget = (view, share) =>
    Math.round(share * Math.max(0, view.document.documentElement.scrollHeight - view.innerHeight));

  // One side: the page in its state, or why there is nothing to show.
  function pane({ caption, url, reason, state }) {
    return h(
      'figure',
      { class: 'history-pane', 'data-state': state },
      h('figcaption', {}, caption),
      url
        ? h('iframe', { class: 'history-frame', src: url, title: caption })
        : h('div', { class: 'history-missing muted' }, reason),
    );
  }

  // ---- Line by line ------------------------------------------------------------------------------------------------

  // What differs between two texts, line by line; longer runs of unchanged lines fold.
  function lines(before, after) {
    const steps = diffLines(before, after);
    if (!steps.some((step) => step.op !== 'same')) return h('p', { class: 'muted history-same' }, t('No differences.'));
    const near = steps.map((step, i) =>
      steps.slice(Math.max(0, i - CONTEXT), i + CONTEXT + 1).some((other) => other.op !== 'same'),
    );
    const rows = [];
    let folded = 0;
    const fold = () => {
      if (folded) rows.push(h('div', { class: 'diff-line fold' }, t('… {n} unchanged lines', { n: folded })));
      folded = 0;
    };
    steps.forEach((step, i) => {
      if (step.op === 'same' && !near[i]) {
        folded++;
        return;
      }
      fold();
      const sign = { same: ' ', add: '+', del: '−' }[step.op];
      rows.push(h('div', { class: ['diff-line', step.op] }, sign + ' ' + step.value));
    });
    fold();
    return h('pre', { class: 'diff-lines' }, rows);
  }

  C.compare = { controls, fieldNames, fields, lines, page, sideBySide };
})();
