// Comments on a page (see comments.go), written in its editor: on a field of the form, or on a passage of the text of
// one. A comment is a task with an anchor: the path of the field, its label, and the passage as its words with some of
// what stands before and after them, which find it again after changes (in the form, in the YAML, by an agent). The
// editor shows every open comment at its field, the passage marked in a running text (a highlight of the browser, which
// leaves the text and its markup as they are), a comment whose passage is gone at the field it was on. The replies are
// the comments of the task; resolving a comment marks the task done. Whom a comment names with an @ hears of it (see
// tasks.js, mentions). Who wrote a comment or a reply changes it, and deletes it (an administrator any); a comment
// moves to other words: "Move" in its dialog, then the arrow ("Move here") of the field it goes to.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, icon, put, t, ui } = C;

  const CONTEXT = 40; // characters kept before and after a passage
  const MAX_QUOTE = 1000; // characters of a passage, as the server takes it (task.MaxQuote)
  const HIGHLIGHT = 'camus-comment'; // the name of the highlight of the passages (app.css, ::highlight)
  const KEY = 'Ctrl+Alt+M'; // writes a comment on the field that has the focus, as in other editors
  const EDITABLE = '[contenteditable]:not([contenteditable="false"])';

  // ---- The places of the form -----------------------------------------------------------------------------------

  // What can hold a comment in the form: the title, a field of the page, of a content element or of an entry of a list
  // of entries (a field below the entry, or a cell of its row in the table view).
  const FIELD = '.title-field, .schema-field[data-field], .entries-table td[data-field]';
  const ENTRY = '.entry-card[data-entry], .entry-row[data-entry], .entry-more';

  // The field of the form (body) a node lies in that a comment can be on. A field the form names no path for (one of
  // a content element inside an entry) gives its comments to the field around it; a field a translation shares with
  // its original has none.
  function fieldOf(node, body) {
    const el = node && (node.nodeType === 1 ? node : node.parentElement);
    let field = el && el.closest(FIELD);
    while (field && !pathOfField(field)) field = field.parentElement && field.parentElement.closest(FIELD);
    return field && !field.classList.contains('shared') && body.contains(field) ? field : null;
  }

  // The entry of a list of entries a field lies in (its card, or its row in the table view), and the list's field;
  // null for a field of no entry.
  function entryOf(field) {
    const holder = field.closest(ENTRY);
    const list = holder && holder.closest('.entries-field');
    const listField = list && list.closest('.schema-field[data-field]');
    if (!listField) return null;
    const entry = holder.matches('.entry-more') ? holder.previousElementSibling : holder;
    return entry && entry.dataset.index !== undefined ? { entry, holder, listField } : null;
  }

  // The name of a field in what holds it (scope: its entry, its content element, null for the page): with the groups
  // of fields it lies in (an object, see schema-form.js), "address.street".
  function nameOf(field, scope) {
    const names = [field.dataset.field];
    const groupAround = (el) => el.parentElement && el.parentElement.closest('.object-fields[data-object]');
    for (let group = groupAround(field); group && (!scope || scope.contains(group)); group = groupAround(group))
      names.unshift(group.dataset.object);
    return names.join('.');
  }

  // The path of a field as the page names it: "title", "fields.body", "fields.elements.2.text", a field of an entry
  // "fields.team.1.role" (by the place of the entry now: the server keeps its id); null for one of a content element
  // inside an entry.
  function pathOfField(field) {
    if (field.matches('.title-field')) return 'title';
    const card = field.closest('.el-card');
    const inEntry = entryOf(field);
    if (!inEntry) {
      // the path of the field or of its content element, as the preview knows it, its last name with its groups
      const known = C.formPreview.pathOf(field);
      return known && known.slice(0, known.length - field.dataset.field.length) + nameOf(field, card);
    }
    if (card && inEntry.holder.contains(card)) return null;
    const listPath = pathOfField(inEntry.listField);
    return listPath ? listPath + '.' + inEntry.entry.dataset.index + '.' + nameOf(field, inEntry.holder) : null;
  }

  // The fields of the form a comment can be on, by their paths ("fields.body", "fields.elements.2.text").
  function fieldsOf(body) {
    const fields = new Map();
    for (const field of body.querySelectorAll(FIELD)) {
      if (fieldOf(field, body) !== field) continue;
      const fieldPath = pathOfField(field);
      if (fieldPath && !fields.has(fieldPath)) fields.set(fieldPath, field);
    }
    return fields;
  }

  // How the server names an entry of a list (task.EntryKey): the path of its list, the places in lists on the way to it
  // as *, # and its id.
  const entryKey = (listPath, id) =>
    listPath
      .split('.')
      .map((segment) => (/^\d+$/.test(segment) ? '*' : segment))
      .join('.') +
    '#' +
    id;

  // The entries of the lists of the form (body), by their keys: the path of each as it lies now.
  function entriesOf(body) {
    const entries = new Map();
    for (const entry of body.querySelectorAll('.entry-card[data-entry], .entry-row[data-entry]')) {
      const list = entry.closest('.entries-field');
      const listField = list && list.closest('.schema-field[data-field]');
      const listPath = listField && pathOfField(listField);
      if (listPath) entries.set(entryKey(listPath, entry.dataset.entry), listPath + '.' + entry.dataset.index);
    }
    return entries;
  }

  // The path of the field of a comment in the form as it is now: where the server found it, and for a field of an
  // entry where the entry lies since (as the server follows it, task.Anchor.FollowEntry), so that the comment goes
  // along when the entries are moved, before the page is saved.
  function fieldPathOf(comment, entries) {
    const fieldPath = (comment.anchor_info && comment.anchor_info.field) || comment.anchor.field;
    const id = comment.anchor.entry;
    if (!id) return fieldPath;
    const segments = fieldPath.split('.');
    for (let k = segments.length - 1; k > 0; k--) {
      const at = /^\d+$/.test(segments[k]) && entries.get(entryKey(segments.slice(0, k).join('.'), id));
      if (at) return [at, ...segments.slice(k + 1)].join('.');
    }
    return fieldPath;
  }

  // The field of a path, or of the nearest path above it that the form shows ("fields.team.1.role" of an entry that
  // is gone: the list team).
  function fieldAt(fields, fieldPath) {
    for (let at = fieldPath; at; at = at.includes('.') ? at.slice(0, at.lastIndexOf('.')) : '')
      if (fields.has(at)) return fields.get(at);
    return null;
  }

  // How the form names a field: its label, after the name of the content element and of the entry it belongs to.
  function labelOf(field) {
    if (field.matches('.title-field')) return t('Title');
    const label = field.querySelector('.schema-label');
    let own = label
      ? [...label.childNodes]
          .filter((node) => !(node.classList && node.classList.contains('req')))
          .map((node) => node.textContent)
          .join('')
          .trim()
      : field.dataset.field;
    // a cell of the table view: the head of its column
    const table = !label && field.matches('td') && field.closest('table');
    const head = table && table.tHead && table.tHead.rows[0] && table.tHead.rows[0].cells[field.cellIndex];
    if (head && head.textContent.trim()) own = head.textContent.trim();
    const inEntry = entryOf(field);
    if (inEntry) {
      const summary = inEntry.entry.querySelector('.entry-summary');
      const name = summary
        ? summary.textContent.trim()
        : t('Entry {n}', { n: Number(inEntry.entry.dataset.index) + 1 });
      return labelOf(inEntry.listField) + ' › ' + name + ' › ' + own;
    }
    const card = field.closest('.el-card');
    const title = card && card.querySelector('.el-head .el-title');
    return title ? title.textContent.trim() + ' › ' + own : own;
  }

  // Where the comments of a field show: at the field; for one of an entry that is closed, below the head of the entry
  // (of the outermost one closed), in a table at the buttons of its row.
  function shownAt(field) {
    const CLOSED = '.entry-body[hidden], .entry-more[hidden]';
    let place = field;
    for (let closed = place.closest(CLOSED); closed; closed = place.closest(CLOSED)) {
      place = closed.matches('.entry-more')
        ? closed.previousElementSibling && closed.previousElementSibling.querySelector(':scope > td.entry-acts')
        : closed.parentElement;
      if (!place) return null;
    }
    return place;
  }

  // opens the entries a field lies in, from the outside in
  function openEntriesAround(field) {
    const closed = [];
    for (let at = field.closest('.entry-body[hidden], .entry-more[hidden]'); at;) {
      closed.unshift(at);
      at = at.parentElement && at.parentElement.closest('.entry-body[hidden], .entry-more[hidden]');
    }
    for (const fold of closed) {
      const holder = fold.matches('.entry-more') ? fold.previousElementSibling : fold.parentElement;
      const toggle = holder && holder.querySelector('[data-act="toggle-entry"]');
      if (toggle && fold.hidden) toggle.click();
    }
  }

  // ---- Passages -------------------------------------------------------------------------------------------------

  // The running text of a field (js/blockfield.js) as one string: its text nodes in editable elements (plaintext-only
  // where the browser has it, see runs.js), and where each begins in it.
  const runningText = (field) =>
    textIn(field, (node) => !!(node.parentElement && node.parentElement.closest(EDITABLE)));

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

  // The passage chosen in a field: what is selected in the input or text area that had the focus last, or in its
  // running text (range); null where nothing is.
  function passageIn(field, input, range) {
    if (input && field.contains(input) && typeof input.value === 'string' && input.selectionEnd > input.selectionStart)
      return cut(input.value, input.selectionStart, input.selectionEnd);
    if (range && !range.collapsed && field.contains(range.commonAncestorContainer)) {
      const running = runningText(field);
      const from = offsetIn(running, range.startContainer, range.startOffset);
      const to = offsetIn(running, range.endContainer, range.endOffset);
      if (to > from) return cut(running.text, from, to);
    }
    return null;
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

  // ---- Marks in inputs and in the preview ------------------------------------------------------------------------

  // The inputs whose words a comment can be on: a line of text, a text area.
  const INPUTS =
    'textarea, input:not([type]), input[type=text], input[type=url], input[type=email], input[type=search]';
  // what of the style of an input its copy takes, so that the words stand where they stand in the input
  const MIRRORED = [
    'direction',
    'font-family',
    'font-size',
    'font-stretch',
    'font-style',
    'font-variant',
    'font-weight',
    'letter-spacing',
    'line-height',
    'padding-top',
    'padding-left',
    'padding-bottom',
    'tab-size',
    'text-align',
    'text-indent',
    'text-transform',
    'word-spacing',
  ];

  // The words of comments in inputs and text areas, which the highlights of the browser cannot reach: a layer at the
  // top of the form (body) holds a copy of each such input, laid over it with the same box, font and scroll, its text
  // invisible but for the words, which are marked; it lets every click and every key through to the input.
  function inputMarks(body) {
    const layer = h('div', { class: 'comment-marks', 'aria-hidden': 'true' });
    let wanted = []; // [input, anchor] of the comments on words of an input
    let frame = 0;
    function draw() {
      frame = 0;
      if (!wanted.length) {
        layer.remove();
        return;
      }
      if (layer.parentElement !== body) body.prepend(layer);
      clear(layer);
      const origin = layer.getBoundingClientRect();
      for (const [input, anchor] of wanted) {
        if (!input.isConnected || input.closest('[hidden]')) continue; // in a closed entry, another tab
        const at = find(input.value, anchor);
        if (at) layer.append(copyOf(input, at, origin));
      }
    }
    // the copy of an input, the words from … to marked
    function copyOf(input, [from, to], origin) {
      const style = getComputedStyle(input);
      const box = input.getBoundingClientRect();
      const copy = h(
        'div',
        { class: ['comment-copy', input.matches('textarea') && 'lines'] },
        input.value.slice(0, from),
        h('span', { class: 'comment-mark' }, input.value.slice(from, to)),
        input.value.slice(to),
      );
      for (const name of MIRRORED) copy.style.setProperty(name, style.getPropertyValue(name));
      const [left, top] = [parseFloat(style.borderLeftWidth) || 0, parseFloat(style.borderTopWidth) || 0];
      // the box of the text: inside the border, and left of a scroll bar
      Object.assign(copy.style, {
        left: box.left - origin.left + left + 'px',
        top: box.top - origin.top + top + 'px',
        width: input.clientWidth + 'px',
        height: input.clientHeight + 'px',
        paddingRight: style.paddingRight,
      });
      // a line of an input stands in the middle of its box, whatever its line height
      if (!input.matches('textarea')) {
        const inner = input.clientHeight - parseFloat(style.paddingTop) - parseFloat(style.paddingBottom);
        copy.style.lineHeight = Math.max(inner, 0) + 'px';
      }
      requestAnimationFrame(() => {
        copy.scrollLeft = input.scrollLeft;
        copy.scrollTop = input.scrollTop;
      });
      return copy;
    }
    const later = () => {
      if (!frame) frame = requestAnimationFrame(draw);
    };
    // typing, scrolling an input, and a form that changes its size move the words
    const onInput = (e) => {
      if (wanted.some(([input]) => input === e.target)) later();
    };
    body.addEventListener('input', onInput);
    body.addEventListener('scroll', later, true);
    const sizes = window.ResizeObserver ? new ResizeObserver(later) : null;
    if (sizes) sizes.observe(body);
    return {
      // the inputs with words of comments on them
      set(marked) {
        wanted = marked;
        later();
      },
      stop() {
        body.removeEventListener('input', onInput);
        body.removeEventListener('scroll', later, true);
        if (sizes) sizes.disconnect();
        if (frame) cancelAnimationFrame(frame);
        layer.remove();
      },
    };
  }

  // the input of a field that holds the words of an anchor: the first whose value has them
  function inputWith(field, anchor) {
    const inputs = field.matches(INPUTS) ? [field] : [...field.querySelectorAll(INPUTS)];
    return inputs.find((input) => find(input.value, anchor)) || null;
  }

  // What the preview shows of a field (see formpreview.js): the mark of its path in the page, or of the nearest path
  // above it that the page marks.
  function markOf(doc, fieldPath) {
    for (let at = fieldPath; at; at = at.includes('.') ? at.slice(0, at.lastIndexOf('.')) : '') {
      const mark = doc.querySelector('[data-camus-field="' + at + '"], [data-camus-element="' + at + '"]');
      if (mark) return mark;
    }
    return null;
  }

  // the color of the words in the preview: a sheet of its own, which the Content-Security-Policy of the page cannot
  // refuse, in a color that reads on a light theme and on a dark one
  const PREVIEW_CSS = '::highlight(' + HIGHLIGHT + ') { background-color: rgba(255, 193, 7, 0.45); }';

  // The page in the preview (frame) where the browser can mark words in it, its sheet for them adopted; null for none.
  function previewPage(frame) {
    let doc;
    try {
      doc = frame && frame.contentDocument;
    } catch {
      return null; // another origin, which a link led to
    }
    const view = doc && doc.defaultView;
    if (!view || !doc.documentElement || !(view.CSS && view.CSS.highlights && view.Highlight)) return null;
    if (!doc.camusCommentMarks && 'adoptedStyleSheets' in doc && view.CSSStyleSheet) {
      const sheet = new view.CSSStyleSheet();
      sheet.replaceSync(PREVIEW_CSS);
      doc.adoptedStyleSheets = [...doc.adoptedStyleSheets, sheet];
      doc.camusCommentMarks = true;
    }
    return doc;
  }

  // the range of the words of a comment in the page of the preview (doc), its field at fieldPath; null where the page
  // does not show them
  function previewRange(doc, comment, fieldPath) {
    if (!comment.anchor.quote || (comment.anchor_info && comment.anchor_info.lost)) return null;
    const mark = markOf(doc, fieldPath);
    const shown = mark && textIn(mark, (node) => !node.parentElement.closest('script, style, template'));
    const at = shown && find(shown.text, comment.anchor);
    return at ? rangeIn(shown, at[0], at[1]) : null;
  }

  // marks the words of the comments in the page of the preview (frame), where the browser can; the preview shows the
  // page as the form has it, with its entries where they lie in the form (entries, see entriesOf)
  function markPreview(frame, comments, entries) {
    const doc = previewPage(frame);
    if (!doc) return;
    const ranges = comments.map((comment) => previewRange(doc, comment, fieldPathOf(comment, entries))).filter(Boolean);
    doc.defaultView.CSS.highlights.set(HIGHLIGHT, new doc.defaultView.Highlight(...ranges));
  }

  // ---- Dialogs --------------------------------------------------------------------------------------------------

  // Where a comment is: on which field, the passage quoted, and that it is gone where it is.
  function placeOfComment(anchor, lost) {
    return [
      h(
        'p',
        { class: 'muted small', 'data-info': 'comment-field' },
        t('On “{field}”', { field: anchor.label || anchor.field }),
        lost
          ? h('span', { class: 'chip conflict', 'data-info': 'lost' }, t('The passage it was on has changed'))
          : null,
      ),
      anchor.quote ? h('blockquote', { class: 'comment-quote' }, anchor.quote) : null,
    ];
  }

  // The dialog of a new comment on a place in the page at path (anchor: its field, label and passage). before() is
  // called first (the editor writes its draft, where the passage is looked for). Resolves to the comment, or null.
  async function write(path, anchor, before) {
    const area = h('textarea', { rows: 4, 'data-field': 'comment-text', 'aria-label': t('Your comment') });
    const dlg = ui.modal({
      title: t('New comment'),
      content: [
        ...placeOfComment(anchor, false),
        h('label', { class: 'stack' }, t('Your comment'), area),
        C.tasks.mentions(area),
        h('p', { class: 'muted small' }, t('Whom you name with @ (@anna) hears of it.')),
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(null) },
        {
          label: t('Add comment'),
          kind: 'primary',
          onClick: async (close) => {
            const text = area.value.trim();
            if (!text) {
              area.focus();
              ui.toast(t('A comment needs its text.'), 'error');
              return;
            }
            try {
              if (before) await before();
              close(await api.createTask({ text, subject: path, anchor }));
            } catch (e) {
              ui.reportError(e, t('Writing the comment'));
            }
          },
        },
      ],
    });
    area.focus();
    const created = await dlg.closed;
    if (created) ui.toast(t('Comment written.'), 'success');
    return created;
  }

  // The dialog of a comment: where it is, what was written (the comment and the replies, each changed and deleted by
  // who wrote it), a field for a reply. Resolve marks it done, Reopen opens it again, "Open as a task" shows it in the
  // dialog of a task, and where onMove is given, "Move" closes the dialog and hands the comment to it. Deleting the
  // comment itself deletes the task with its replies. Resolves to true where something changed.
  async function thread(comment, onMove) {
    await C.tasks.loadPeople();
    let current = comment;
    let changed = false;
    const me = C.state.me ? C.state.me.user : '';
    const list = h('ol', { class: 'comment-thread' });
    const reply = h('textarea', { rows: 3, 'data-field': 'reply', 'aria-label': t('Your reply') });
    const after = (updated) => {
      current = updated;
      changed = true;
      drawList();
    };
    function drawList() {
      // the comment is the text of the task, changed when the log says so last
      const changes = (current.log || []).filter((entry) => entry.kind === 'text');
      const first = C.tasks.commentEntry(
        {
          user: current.creator,
          at: current.created,
          text: current.text,
          edited: changes.length ? changes[changes.length - 1].at : '',
        },
        {
          mayEdit: current.creator === me,
          mayDelete: !!current.may_delete,
          edit: async (words) => after(await api.updateTask(current.id, { text: words })),
          remove: async () => {
            await api.deleteTask(current.id);
            changed = true;
            dlg.close(null);
          },
          question: t('Delete the comment and its replies?'),
          warning: t('The comment and its replies are gone for good.'),
        },
      );
      const replies = (current.log || [])
        .filter((entry) => entry.kind === 'comment')
        .map((entry) =>
          C.tasks.commentEntry(entry, {
            mayEdit: !!entry.id && entry.user === me,
            mayDelete: !!entry.id && (entry.user === me || !!current.may_delete_comments),
            edit: async (words) => after(await api.editComment(current.id, entry.id, words)),
            remove: async () => after(await api.deleteComment(current.id, entry.id)),
          }),
        );
      put(clear(list), first, replies);
    }
    // the reply written goes along before anything else is done
    async function send() {
      const words = reply.value.trim();
      if (!words) return true;
      try {
        current = await api.commentTask(current.id, words);
      } catch (e) {
        ui.reportError(e, t('Adding the reply'));
        return false;
      }
      reply.value = '';
      changed = true;
      drawList();
      return true;
    }
    const done = current.state === 'done';
    const lost = !!(current.anchor_info && current.anchor_info.lost);
    const dlg = ui.modal({
      title: t('Comment'),
      content: [
        ...placeOfComment(current.anchor, lost),
        done ? h('p', { class: 'chip ok', 'data-state': 'done' }, t('Resolved')) : null,
        list,
        h('label', { class: 'stack' }, t('Your reply'), reply),
        C.tasks.mentions(reply),
      ],
      actions: [
        {
          label: t('Open as a task'),
          kind: 'text',
          onClick: async (close) => {
            if (await send()) close('details');
          },
        },
        onMove && !done
          ? {
              label: t('Move'),
              kind: 'text',
              onClick: async (close) => {
                if (await send()) close('move');
              },
            }
          : null,
        {
          label: done ? t('Reopen') : t('Resolve'),
          onClick: async (close) => {
            if (!(await send())) return;
            try {
              current = await api.updateTask(current.id, { state: done ? 'open' : 'done' });
            } catch (e) {
              ui.reportError(e, t('Saving the task'));
              return;
            }
            changed = true;
            close(null);
          },
        },
        { label: t('Close'), onClick: (close) => close(null) },
        {
          label: t('Reply'),
          kind: 'primary',
          onClick: async () => {
            if (!reply.value.trim()) {
              reply.focus();
              return;
            }
            if (await send()) reply.focus();
          },
        },
      ].filter(Boolean),
    });
    dlg.el.classList.add('comment-dialog');
    drawList();
    reply.focus();
    const result = await dlg.closed;
    if (result === 'details' && (await C.tasks.open(current))) changed = true;
    if (result === 'move') onMove(current);
    if (changed && C.updateBadge) C.updateBadge();
    return changed;
  }

  // ---- In the editor --------------------------------------------------------------------------------------------

  // attach shows the comments of the page at path in its form (body), and offers to write one on the field that has
  // the focus, or on the text chosen in it, with a button of each field and with Ctrl+Alt+M. opts.flush() writes the
  // draft before a comment is written, opts.onChange() hears that a comment was written, replied to or resolved, and
  // opts.open is the id of a comment to show at once (a link of an e-mail). It returns refresh() (loads the comments
  // anew), open(comment) (shows its place and its dialog) and stop().
  function attach(body, opts) {
    let comments = []; // the open comments of the page
    let input = null; // the input or text area of a field that had the focus last
    let range = null; // the text chosen last in a running text of the form
    let focused = null; // the field that had the focus last (Ctrl+Alt+M writes on it)
    let moving = null; // the comment that goes to the place chosen next, instead of a new one
    let preview = null; // the frame of the preview, whose page shows the words of the comments too
    let timer = 0;
    const marks = inputMarks(body);
    // Every field has a button of its own that writes a comment on it, an icon at the end of its label line (app.css,
    // .comment-add): it takes no room in the form, so that nothing moves when it shows (as the field is pointed at or
    // has the focus), and needs no focus in the field (a choice would open its list).
    function buttonOf(field) {
      const button = h('button', {
        type: 'button',
        class: 'icon comment-add',
        'data-act': 'comment-field',
        // the text chosen stays chosen
        onmousedown: (e) => e.preventDefault(),
        onclick: () => writeOn(field),
      });
      labelButton(button, field);
      return button;
    }
    // what a button says: to comment on its field, or to move the comment there (only what changed is written: the
    // label of a field follows what its entry is called)
    function labelButton(button, field) {
      const label = labelOf(field);
      const said = moving
        ? t('Move here: “{field}”', { field: label })
        : t('Add comment on “{field}”', { field: label });
      if (button.getAttribute('aria-label') === said) return;
      put(clear(button), icon(moving ? 'arrow-forward' : 'comment'));
      button.title = moving
        ? t('Move the comment to the field, or to the text chosen in it ({key})', { key: KEY })
        : t('Comment on the field, or on the text chosen in it ({key})', { key: KEY });
      button.setAttribute('aria-label', said);
    }
    const relabel = () => {
      for (const button of body.querySelectorAll('.comment-add')) labelButton(button, button.parentElement);
    };
    // gives every field that can hold a comment its button (the form draws fields anew, and adds them), and keeps
    // what the buttons say
    function placeButtons(fields) {
      for (const field of fields.values()) {
        const own = [...field.children].find((child) => child.classList.contains('comment-add'));
        if (own) labelButton(own, field);
        else field.insertBefore(buttonOf(field), boxOf(field, false));
      }
    }

    // while a comment moves, a bar at the foot of the window says so, with the way back (in the page itself: the form
    // may lie in a pane that clips what is fixed in it)
    const movingBar = h('div', { class: 'comment-moving', role: 'status' });
    function startMoving(comment) {
      moving = comment;
      put(
        clear(movingBar),
        icon('comment'),
        h(
          'span',
          {},
          t('Choose the field or the words the comment “{title}” goes to, then the arrow at the field (“Move here”).', {
            title: comment.title,
          }),
        ),
        h(
          'button',
          { type: 'button', class: 'toast-action', 'data-act': 'cancel-move', onclick: () => stopMoving() },
          t('Cancel'),
        ),
      );
      document.body.append(movingBar);
      relabel();
      const own = focused && [...focused.children].find((child) => child.classList.contains('comment-add'));
      if (own) own.focus();
    }
    function stopMoving() {
      moving = null;
      movingBar.remove();
      relabel();
    }

    // the box of the comments of a field, at its end; made where make says so
    function boxOf(field, make) {
      let box = [...field.children].find((child) => child.classList.contains('field-comments'));
      if (!box && make) {
        box = h('div', { class: 'field-comments' });
        field.append(box);
      }
      return box || null;
    }

    // a new comment on the field, or on the text chosen in it; or the comment that moves goes there
    async function writeOn(field) {
      const fieldPath = field && pathOfField(field);
      if (!fieldPath) return;
      const passage = passageIn(field, input, range);
      const anchor = { field: fieldPath, label: labelOf(field), ...(passage || {}) };
      if (moving) {
        try {
          if (opts.flush) await opts.flush();
          await api.updateTask(moving.id, { anchor });
        } catch (e) {
          ui.reportError(e, t('Moving the comment'));
          return;
        }
        stopMoving();
        ui.toast(t('Comment moved.'), 'success');
      } else if (!(await write(opts.path, anchor, opts.flush))) return;
      await refresh();
      if (opts.onChange) opts.onChange();
    }

    const onFocus = (e) => {
      if (e.target.matches('textarea, input:not([type]), input[type=text], input[type=url], input[type=email]'))
        input = e.target;
      focused = fieldOf(e.target, body) || focused;
    };
    const onSelection = () => {
      const selection = document.getSelection();
      if (!selection || !selection.rangeCount) return;
      const now = selection.getRangeAt(0);
      if (!body.contains(now.commonAncestorContainer)) return;
      range = now.collapsed ? null : now.cloneRange();
      if (range) focused = fieldOf(now.commonAncestorContainer, body) || focused;
    };
    const onKey = (e) => {
      if (moving && e.key === 'Escape') {
        e.preventDefault();
        stopMoving();
        return;
      }
      if (!(e.ctrlKey && e.altKey && (e.key === 'm' || e.key === 'M' || e.code === 'KeyM'))) return;
      const field = fieldOf(document.activeElement, body) || focused;
      if (!field) return;
      e.preventDefault();
      writeOn(field);
    };
    body.addEventListener('focusin', onFocus);
    body.addEventListener('keydown', onKey);
    document.addEventListener('selectionchange', onSelection);

    // Puts the comments where they belong: a chip in the box of their field, the passage marked in a running text.
    // Only what changed is touched, so that a chip keeps the focus.
    function draw() {
      const fields = fieldsOf(body);
      placeButtons(fields);
      const entries = entriesOf(body);
      const wanted = new Map(); // a box → the keys of its chips, in their order
      const chips = new Map(); // a key → the comment
      for (const comment of comments) {
        const field = fieldAt(fields, fieldPathOf(comment, entries));
        if (!field) continue;
        const lost = !!(comment.anchor_info && comment.anchor_info.lost);
        const key = comment.id + (lost ? ':lost' : '') + ':' + comment.title;
        const place = shownAt(field);
        if (!place) continue;
        const box = boxOf(place, true);
        if (!wanted.has(box)) wanted.set(box, []);
        wanted.get(box).push(key);
        chips.set(key, { comment, lost, field });
      }
      for (const chip of body.querySelectorAll('.field-comments [data-comment]'))
        if (!(wanted.get(chip.parentElement) || []).includes(chip.dataset.key)) chip.remove();
      for (const [box, keys] of wanted)
        for (const key of keys) {
          if ([...box.children].some((child) => child.dataset.key === key)) continue;
          const { comment, lost } = chips.get(key);
          box.append(
            h(
              'button',
              {
                type: 'button',
                class: ['chip', 'comment', lost && 'lost'],
                'data-comment': comment.id,
                'data-key': key,
                title: lost ? t('The passage it was on has changed') : comment.anchor.quote || '',
                onclick: () => openThread(comment),
              },
              icon('comment'),
              C.tasks.nameOf(comment.creator) + ': ' + comment.title,
            ),
          );
        }
      for (const box of body.querySelectorAll('.field-comments')) if (!box.children.length) box.remove();
      highlight(chips, entries);
    }

    // marks the passages of the comments: in the running texts where the browser can (CSS Custom Highlight API), in
    // inputs and text areas by their copies (see inputMarks), and in the preview
    function highlight(chips, entries) {
      const ranges = [];
      const inputs = [];
      for (const { comment, lost, field } of chips.values()) {
        if (lost || !comment.anchor.quote) continue;
        const running = runningText(field);
        if (!running.nodes.length) {
          const input = inputWith(field, comment.anchor);
          if (input) inputs.push([input, comment.anchor]);
          continue;
        }
        const at = find(running.text, comment.anchor);
        const marked = at && rangeIn(running, at[0], at[1]);
        if (marked) ranges.push(marked);
      }
      marks.set(inputs);
      if (window.CSS && CSS.highlights && window.Highlight)
        CSS.highlights.set(HIGHLIGHT, new window.Highlight(...ranges));
      markPreview(preview, comments, entries);
    }

    // The form changes (drawn anew, an element moved, a text typed): the comments follow, once it rests. What only
    // the comments changed is left out.
    const OWN = '.field-comments, .comment-add, .comment-moving, .comment-marks';
    const own = (record) => {
      const target = record.target.nodeType === 1 ? record.target : record.target.parentElement;
      if (target && target.closest(OWN)) return true;
      if (record.type !== 'childList') return false;
      const nodes = [...record.addedNodes, ...record.removedNodes];
      return nodes.length > 0 && nodes.every((node) => node.nodeType === 1 && node.matches(OWN));
    };
    const observer = new MutationObserver((records) => {
      if (records.every(own)) return;
      clearTimeout(timer);
      timer = setTimeout(draw, 250);
    });
    // opening and closing an entry moves the chips of its fields between them and its head
    observer.observe(body, {
      childList: true,
      subtree: true,
      characterData: true,
      attributes: true,
      attributeFilter: ['hidden'],
    });

    async function refresh() {
      try {
        comments = (await api.tasks({ subject: opts.path, state: 'open' })).tasks.filter((task) => task.anchor);
      } catch {
        comments = []; // the comments are optional
      }
      await C.tasks.loadPeople();
      draw();
    }

    // shows the place of a comment in the form, and its dialog. The comment chosen (at its field, in the strip of
    // tasks) is as the editor loaded it, which may be before replies, changes or a move made since, in another window
    // or by an agent: its dialog shows it as the server has it now. One deleted since is said so, and its chip goes.
    async function openThread(chosen) {
      let comment;
      try {
        comment = await api.task(chosen.id);
      } catch (e) {
        ui.reportError(e, t('Loading the task'));
        await refresh();
        if (opts.onChange) opts.onChange();
        return;
      }
      const field = fieldAt(fieldsOf(body), fieldPathOf(comment, entriesOf(body)));
      if (field) {
        openEntriesAround(field);
        C.revealField(field);
        if (field.scrollIntoView) field.scrollIntoView({ block: 'center' });
      }
      if (await thread(comment, startMoving)) {
        await refresh();
        if (opts.onChange) opts.onChange();
      }
      if (field && !moving && comments.some((open) => open.id === comment.id)) selectWords(field, comment);
    }

    // chooses the words of a comment in the input of its field, so that the keyboard goes on from them (a running
    // text shows them marked)
    function selectWords(field, comment) {
      if (!comment.anchor.quote || (comment.anchor_info && comment.anchor_info.lost)) return;
      if (runningText(field).nodes.length) return;
      const input = inputWith(field, comment.anchor);
      const at = input && find(input.value, comment.anchor);
      if (!at) return;
      input.focus({ preventScroll: true });
      input.setSelectionRange(at[0], at[1]);
    }

    (async () => {
      await refresh();
      if (!opts.open) return;
      const asked =
        comments.find((comment) => comment.id === opts.open) || (await api.task(opts.open).catch(() => null));
      if (asked && asked.anchor) openThread(asked);
    })();

    return {
      refresh,
      open: openThread,
      // the preview loaded a page: the words of the comments are marked in it
      preview(frame) {
        preview = frame;
        markPreview(frame, comments, entriesOf(body));
      },
      stop() {
        marks.stop();
        movingBar.remove();
        observer.disconnect();
        clearTimeout(timer);
        body.removeEventListener('focusin', onFocus);
        body.removeEventListener('keydown', onKey);
        document.removeEventListener('selectionchange', onSelection);
        if (window.CSS && CSS.highlights) CSS.highlights.delete(HIGHLIGHT);
      },
    };
  }

  C.comments = { attach, thread, find, placeOfComment };
})();
