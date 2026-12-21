// Content elements in the form editor: the list of building blocks of a page (text, image, post list, event list,
// columns).
//
// Each element is a card with its settings (a form built from the element definition of the theme), a handle to drag it
// (also into another column, or out of the columns; js/drag.js), buttons to move and delete it, and, for the container
// "columns", one nested list per column. New elements come from the dialog that "+ Element" opens
// (js/elementpicker.js), at the end or, from a "+" between two cards, there. The editor changes the page's own object
// (holder[key], a list of plain objects) directly and reports every change through ctx.onChange(), like the other
// editors.
//
// Patterns are content elements saved to be used again (the type "pattern", in the folder _patterns of the site): the
// dialog offers them below the elements, a card saves its element as one. A synced pattern goes into the page as the
// element "pattern", which shows the pattern as it is now (changed there, for every page); one that is not synced as a
// copy of its elements, which the page then changes alone. "Detach" turns the element "pattern" into such a copy.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, drag, elementPicker, h, icon, t, ui } = C;

  // Columns may be nested at most this deep (the server enforces the same limit when publishing).
  const MAX_DEPTH = 3;

  // The folder of the patterns in a site, and the type of the element that shows one (see schema.PatternFolder).
  const PATTERN_FOLDER = '/_patterns/';
  const PATTERN = 'pattern';

  const weightsOf = (layout) =>
    String(layout || '1:1')
      .split(':')
      .map(Number);

  // An id for an element of an area that is inherited (see schema.ElementIDPattern): the pages below name the elements
  // they hide by it. Six small letters and digits, none of those the list has.
  function newID(list) {
    const taken = new Set(list.map((el) => el && el.id));
    const letters = 'abcdefghijklmnopqrstuvwxyz0123456789';
    for (;;) {
      const id = [...crypto.getRandomValues(new Uint8Array(6))].map((b) => letters[b % letters.length]).join('');
      if (!taken.has(id)) return id;
    }
  }
  // In such an area (ctx.elementIDs) every element at the top of the list has an id.
  const giveID = (el, list, ctx, depth) => {
    if (ctx.elementIDs && depth === 0 && el && !el.id) el.id = newID(list);
    return el;
  };

  // A fresh element of a type: its defaults, and for columns the matching number of empty columns.
  function newElement(typ, defs) {
    const el = { type: typ };
    for (const f of (defs[typ] && defs[typ].fields) || []) {
      if (f.default !== undefined) el[f.name] = f.default;
    }
    if (defs[typ] && defs[typ].container) el.columns = weightsOf(el.layout).map(() => ({ elements: [] }));
    return el;
  }

  // Make the stored columns match the layout: add empty ones; if there are fewer, the surplus elements move into the
  // last one (nothing is lost).
  function syncColumns(el) {
    const want = weightsOf(el.layout).length;
    const columns = Array.isArray(el.columns)
      ? el.columns.map((c) => ({ ...c, elements: Array.isArray(c && c.elements) ? c.elements : [] }))
      : [];
    while (columns.length < want) columns.push({ elements: [] });
    while (columns.length > want) {
      const removed = columns.pop();
      columns[want - 1].elements.push(...removed.elements);
    }
    el.columns = columns;
  }

  // How many levels of columns an element brings along: 0, 1 for columns, 2 for columns that hold columns.
  function heightOf(el, defs) {
    const container = (e) => !!(e && defs[e.type] && defs[e.type].container);
    if (!container(el)) return 0;
    return (el.columns || []).some((c) => ((c && c.elements) || []).some(container)) ? 2 : 1;
  }

  // The top of the part of the window that shows the form: below the top bar, the head of the editor and the tabs of
  // the form while they stick.
  const formTop = () =>
    Math.max(
      0,
      ...[...document.querySelectorAll('.topbar, .editor-head, .editor-pane > .tabs')].map(
        (el) => el.getBoundingClientRect().bottom,
      ),
    );

  // A short text that tells the cards apart when they are collapsed.
  function summaryOf(el) {
    const clip = (s, n = 60) => {
      const text = String(s || '')
        .replace(/\s+/g, ' ')
        .trim();
      return text.length > n ? text.slice(0, n - 1) + '…' : text;
    };
    switch (el.type) {
      case 'text':
        return clip(el.body);
      case 'image':
        return clip(el.alt || el.image);
      case 'article-list':
      case 'event-list':
      case 'page-list':
        return [el.title, el.source, el.page_type, el.limit ? '× ' + el.limit : ''].filter(Boolean).join(' · ');
      case 'columns':
        return el.layout || '1:1';
      case 'quote':
        return [clip(el.text, 48), el.author].filter(Boolean).join(' · ');
      case 'media-text':
        return clip(el.body);
      case 'person':
        return [el.name, el.role].filter(Boolean).join(' · ');
      case 'cards':
      case 'stats': {
        const entries = (Array.isArray(el.cards) ? el.cards : Array.isArray(el.figures) ? el.figures : [])
          .map((entry) => (entry && (entry.title || [entry.value, entry.label].filter(Boolean).join(' '))) || '')
          .filter(Boolean);
        return clip([el.title, entries.join(', ')].filter(Boolean).join(': '));
      }
      case 'audio':
        return clip(el.title || el.audio);
      default:
        return clip(el.title || '');
    }
  }

  /**
   * elementsEditor(holder, key, ctx, depth): the editor for the list holder[key].
   *   ctx must have: site (the site name), siteInfo (the site object, whose .elements are the element definitions),
   *   onChange(); it may have elementTypes, the elements the area holds (the "types" of its field): without them, every
   *   element but those only an area naming them holds (named_only, the fields of a form).
   *   depth counts the enclosing columns (0 on the page itself).
   * The lists of the columns are editors of their own; ctx brings them what the lists of a page share (elementsRoot),
   * where they are (elementsPath: "elements.2.columns.0.elements") and their column (elementsColumn: {columns, index}).
   */
  function elementsEditor(holder, key, ctx, depth = 0) {
    const defs = (ctx.siteInfo && ctx.siteInfo.elements) || {}; // the element definitions of the site's theme
    // What the lists of a page share, so that an element can be dragged from any of them into any other: every list by
    // its box, the handle of every element, and the list of the page itself, which draws them all again.
    const root = ctx.elementsRoot || { lists: new WeakMap(), handles: new WeakMap() };
    const path = ctx.elementsPath || key;
    const box = h('div', { class: 'elements-editor', 'data-depth': String(depth), 'data-list': path });
    // Reading never creates the list (an empty list on the page would end up in the file); adding an element does.
    const list = () => (Array.isArray(holder[key]) ? holder[key] : []);
    const ensureList = () => (Array.isArray(holder[key]) ? holder[key] : (holder[key] = []));
    // an empty list at the top is left out of the file, so a page without elements stays lean
    const changed = () => {
      if (depth === 0 && Array.isArray(holder[key]) && !holder[key].length) delete holder[key];
      ctx.onChange();
    };
    root.lists.set(box, { items: ensureList, depth, path, column: ctx.elementsColumn || null });
    if (!ctx.elementsRoot) Object.assign(root, { render: () => render(), changed });
    // Patterns are offered where the theme has the element that shows one, in every area that takes any element or
    // names it, but not in a pattern itself.
    const only = ctx.elementTypes && ctx.elementTypes.length ? ctx.elementTypes : null;
    const offersPatterns = !!defs[PATTERN] && ctx.pageType !== PATTERN && (!only || only.includes(PATTERN));
    // The patterns are loaded once for the lists of the page (patternsLoaded settles when they are, or could not be);
    // the dialog waits for them, the cards of the element "pattern" show their titles then.
    if (!ctx.elementsRoot) {
      root.patterns = [];
      root.patternsLoaded = Promise.resolve();
      if (offersPatterns && ctx.site)
        root.patternsLoaded = api
          .pages(ctx.site)
          .then((pages) => {
            root.patterns = (pages || [])
              .filter((page) => page.type === PATTERN && String(page.rel).startsWith(PATTERN_FOLDER))
              .sort((a, b) => String(a.title).localeCompare(String(b.title)));
            if (root.patterns.length && box.isConnected) render();
          })
          .catch(() => {});
    }

    // Moves the element at index of this list to the position to in the list target (an entry of root.lists, this one
    // or another; to counts as it is afterwards) and draws all lists again. After a move with the keys its handle has
    // the focus again, so the keys can go on.
    function moveTo(index, target, to, { keys } = {}) {
      const [moved] = list().splice(index, 1);
      target.items().splice(to, 0, giveID(moved, target.items(), ctx, target.depth));
      root.changed();
      root.render();
      if (keys && root.handles.get(moved)) root.handles.get(moved).focus();
    }

    // Where the element dragged (its card section, el, at index of this list) lands when it is let go at point
    // ({x, y}) over the element under (see C.drag): before or after a card by its upper or lower half, into a column
    // (also onto its head, or into an empty one), at the end of a list; null into itself, where it is, or where the
    // columns would be nested too deep.
    function spotAt(under, point, dragged) {
      const hit = under && under.closest && under.closest('.elements-editor, .el-column');
      const into = hit && (hit.classList.contains('el-column') ? hit.querySelector(':scope > .elements-editor') : hit);
      const target = into && root.lists.get(into);
      if (!target || dragged.section.contains(into)) return null;
      const cards = [...into.children].filter((c) => c.classList.contains('el-card'));
      const gap = drag.gapAt(cards, point.y);
      if (into === box && (gap === dragged.index || gap === dragged.index + 1)) return null;
      if (target.depth + heightOf(dragged.el, defs) >= MAX_DEPTH) return null;
      return { target, same: into === box, gap, label: target.path + ' @' + gap, line: drag.lineAt(cards, gap, into) };
    }

    // The keys on the handle of the element at index: up and down in the list, left and right into the column beside
    // it (at the same position, or at its end).
    function keyMoves(index) {
      const count = list().length;
      const own = root.lists.get(box);
      const beside = (step) => {
        const column = own.column;
        const next = column && column.columns[column.index + step];
        if (!next) return false;
        if (!Array.isArray(next.elements)) next.elements = [];
        const target = { items: () => next.elements };
        return () => moveTo(index, target, Math.min(index, next.elements.length), { keys: true });
      };
      return {
        ArrowUp: index > 0 && (() => moveTo(index, own, index - 1, { keys: true })),
        ArrowDown: index < count - 1 && (() => moveTo(index, own, index + 1, { keys: true })),
        [C.i18n.backward]: beside(-1),
        [C.i18n.forward]: beside(1),
      };
    }

    // The handle of a card: dragged, it moves the element; clicked (or reached with Tab), it gives the element to the
    // arrow keys, and the card shows it with a frame until the focus leaves the handle or Escape lets it go.
    function handleOf(el, index, name) {
      const handle = h(
        'button',
        {
          type: 'button',
          class: 'btn small el-handle',
          'data-act': 'drag',
          title: t('Drag to move, or click and use the arrow keys'),
          'aria-label': t('Move “{name}” (arrow keys)', { name }),
        },
        icon('drag'),
      );
      root.handles.set(el, handle);
      const section = () => handle.closest('.el-card');
      let dragging = false;
      handle.addEventListener('pointerdown', (e) =>
        drag.press(e, handle, {
          name,
          icon: icon('drag'),
          classes: { chip: 'drag-chip', line: 'drop-line', dragging: 'element-dragging' },
          begin: () => {
            dragging = true;
            section().classList.add('dragged');
          },
          spotAt: (under, point) => spotAt(under, point, { section: section(), el, index }),
          drop: (spot) => moveTo(index, spot.target, spot.same && spot.gap > index ? spot.gap - 1 : spot.gap),
          end: () => {
            dragging = false;
            if (section()) section().classList.remove('dragged');
          },
          edges: () => ({ top: formTop(), bottom: window.innerHeight }),
        }),
      );
      handle.addEventListener('focus', () => section() && section().classList.add('current'));
      handle.addEventListener('blur', () => section() && section().classList.remove('current'));
      handle.addEventListener('keydown', (e) => {
        if (dragging) return;
        if (e.key === 'Escape') {
          handle.blur();
          return;
        }
        const moves = keyMoves(index);
        if (!(e.key in moves)) return;
        e.preventDefault(); // the arrow keys never scroll the page from here, even where the element cannot move
        if (moves[e.key]) moves[e.key]();
      });
      return handle;
    }

    // The elements this list takes: those the area names, else every one but those only an area naming them holds, and
    // no columns beyond the allowed nesting; none that is retired (the lists that have one keep it). The element
    // "pattern" itself is not among them: the patterns the dialog offers bring it along.
    const offered = () =>
      Object.keys(defs).filter(
        (n) =>
          n !== PATTERN &&
          !defs[n].retired &&
          (only ? only.includes(n) : !defs[n].named_only) &&
          !(defs[n].container && depth + 1 >= MAX_DEPTH),
      );

    // The dialog that adds an element; "at" is where the new element goes (a position in the list, or the end).
    async function pickElement(at, title) {
      if (offersPatterns) await root.patternsLoaded;
      elementPicker.open({
        h,
        title,
        defs,
        categories: ctx.siteInfo && ctx.siteInfo.element_categories,
        names: offered(),
        patterns: offersPatterns ? root.patterns : [],
        pick: (choice) => {
          if (choice.pattern) return insertPattern(choice.pattern, at);
          const items = ensureList();
          items.splice(
            at === undefined ? items.length : at,
            0,
            giveID(newElement(choice.type, defs), items, ctx, depth),
          );
          changed();
          render();
        },
      });
    }

    // The elements of the pattern (an entry of api.pages), as copies without the ids of the elements, which the list
    // gives them anew where it needs them; null, after a message, where it cannot be read.
    async function copiesOf(pattern) {
      try {
        const doc = await api.model(pattern.path);
        const fields = (doc.data && doc.data.fields) || {};
        const copies = (Array.isArray(fields.elements) ? fields.elements : []).map((el) => {
          const copy = JSON.parse(JSON.stringify(el));
          delete copy.id;
          return copy;
        });
        return { synced: fields.synced !== false, copies };
      } catch (e) {
        ui.reportError(e, t('Pattern: {title}', { title: pattern.title || pattern.url }));
        return null;
      }
    }

    // Puts the elements added in at the position "at" of this list (the end where it is undefined) and draws it again,
    // unless they would nest the columns too deep.
    function insertAt(at, added) {
      if (added.some((el) => depth + heightOf(el, defs) >= MAX_DEPTH)) {
        ui.toast(t('The columns would be nested too deep here.'), 'error');
        return false;
      }
      const items = ensureList();
      let where = at === undefined ? items.length : at;
      for (const el of added) items.splice(where++, 0, giveID(el, items, ctx, depth));
      changed();
      render();
      return true;
    }

    // Inserts a pattern from the dialog: a synced one as the element that shows it, any other as a copy of its
    // elements.
    async function insertPattern(pattern, at) {
      const read = await copiesOf(pattern);
      if (!read) return;
      insertAt(at, read.synced ? [{ type: PATTERN, pattern: ['ref:' + pattern.url] }] : read.copies);
    }

    // The pattern the element "pattern" shows: its entry of api.pages, or, before they are loaded or where it is not
    // among them, what its reference says.
    function patternOf(el) {
      const ref = String((Array.isArray(el.pattern) ? el.pattern[0] : el.pattern) || '').replace(/^ref:/, '');
      const known = root.patterns.find((pattern) => pattern.url === ref);
      if (known) return known;
      const siteRoot = (ctx.siteInfo && ctx.siteInfo.root) || '';
      return ref
        ? { path: siteRoot + ref + '.yaml', rel: ref, url: ref, title: ref.slice(PATTERN_FOLDER.length) }
        : null;
    }

    // Saves the element at index as a new pattern, with a name and whether it is synced; a synced one then takes its
    // place in the list, so that the page shows the pattern as it will be changed.
    function saveAsPattern(el, index) {
      const def = defs[el.type];
      const name = h('input', { type: 'text', required: true, value: summaryOf(el) || (def && def.title) || '' });
      const synced = h('input', { type: 'checkbox', checked: true });
      const save = async (close) => {
        const title = name.value.trim();
        if (!title) {
          ui.toast(t('Give the pattern a name.'), 'error');
          name.focus();
          return;
        }
        const rel =
          PATTERN_FOLDER +
          (C.slug(title)
            .replace(/[^a-z0-9]+/g, '-')
            .replace(/^-+|-+$/g, '') || 'pattern');
        const copy = JSON.parse(JSON.stringify(el));
        delete copy.id;
        const data = { type: PATTERN, title, fields: { synced: synced.checked, elements: [copy] } };
        const file = ctx.siteInfo.root + rel + '.yaml';
        try {
          await api.saveModel(file, { create: true, data });
        } catch (e) {
          ui.reportError(e, t('Save as pattern'));
          return;
        }
        root.patterns.push({ path: file, rel: rel + '.yaml', url: rel, title, type: PATTERN });
        if (synced.checked) {
          const shown = { ...(el.id ? { id: el.id } : {}), type: PATTERN, pattern: ['ref:' + rel] };
          list().splice(index, 1, shown);
          changed();
        }
        root.render();
        ui.toast(t('Saved as the pattern “{title}”.', { title }));
        close(true);
      };
      ui.modal({
        title: t('Save as pattern'),
        content: [
          h(
            'p',
            { class: 'muted' },
            t('The pattern is kept in the folder _patterns of the site; the dialog that adds an element offers it.'),
          ),
          h('label', { class: 'stack' }, t('Name of the pattern'), name),
          h(
            'label',
            { class: 'check' },
            synced,
            ' ',
            t('Synced: a change to the pattern shows on every page that shows it'),
          ),
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close(false) },
          { label: t('Save'), kind: 'primary', onClick: save },
        ],
      });
    }

    // Replaces the element "pattern" at index by a copy of the elements of its pattern, which the page then changes
    // alone; the first copy keeps its id (the pages below an inherited area hide it by that).
    async function detach(el, index) {
      const pattern = patternOf(el);
      const read = pattern && (await copiesOf(pattern));
      if (!read) return;
      if (el.id && read.copies.length) read.copies[0].id = el.id;
      // the copies go in behind it first: where they cannot (columns nested too deep), it stays as it is
      if (!insertAt(index + 1, read.copies)) return;
      list().splice(index, 1);
      changed();
      render();
    }

    // The buttons of a card for patterns: those of the element "pattern" open the pattern and detach it, any other
    // saves its element as one.
    function patternActions(el, index) {
      if (!offersPatterns && el.type !== PATTERN) return [];
      if (el.type !== PATTERN)
        return [
          h(
            'button',
            {
              type: 'button',
              class: 'btn small',
              'aria-label': t('Save as pattern'),
              title: t('Save as pattern'),
              'data-act': 'save-pattern',
              onclick: () => saveAsPattern(el, index),
            },
            icon('copy'),
          ),
        ];
      const pattern = patternOf(el);
      return [
        pattern
          ? h(
              'a',
              {
                class: 'btn small',
                href: '#/edit' + pattern.path,
                'aria-label': t('Edit the pattern'),
                title: t('Edit the pattern'),
                'data-act': 'edit-pattern',
              },
              icon('edit'),
            )
          : null,
        h(
          'button',
          {
            type: 'button',
            class: 'btn small',
            'aria-label': t('Detach from the pattern'),
            title: t('Detach from the pattern: its elements as a copy, changed on this page alone'),
            'data-act': 'detach-pattern',
            disabled: !pattern,
            onclick: () => detach(el, index),
          },
          icon('copy'),
        ),
      ];
    }

    // A discreet insertion point in front of an element, so a new one can also go in between (the button at the end
    // only appends).
    function between(index) {
      const label =
        index === 0
          ? t('Insert an element at the beginning')
          : t('Insert an element before element {n}', { n: index + 1 });
      const button = h(
        'button',
        {
          type: 'button',
          class: 'btn small',
          'aria-haspopup': 'dialog',
          'aria-label': label,
          title: t('Insert an element here'),
          'data-act': 'insert-element',
          onclick: () => pickElement(index, label),
        },
        '+',
      );
      return h('div', { class: 'el-between', 'data-index': String(index) }, button);
    }

    function card(el, index) {
      const def = defs[el.type];
      const arr = list();
      const shownPattern = el.type === PATTERN && patternOf(el);
      const summary = h('span', { class: 'el-summary muted' }, shownPattern ? shownPattern.title : summaryOf(el));
      const head = h(
        'div',
        { class: 'el-head' },
        handleOf(el, index, (def && def.title) || el.type),
        h('strong', { class: 'el-title' }, (def && def.title) || el.type),
        ' ',
        // a retired element stays where it is, but no new ones are added
        def && def.retired
          ? h('span', { class: 'chip', title: t('No new ones are added; this one stays.') }, t('Retired'))
          : null,
        def && def.retired ? ' ' : null,
        summary,
        h(
          'span',
          { class: 'el-actions' },
          ...patternActions(el, index),
          h(
            'button',
            {
              type: 'button',
              class: 'btn small',
              'aria-label': t('Move up'),
              title: t('Move up'),
              disabled: index === 0,
              'data-act': 'up',
              onclick: () => {
                arr.splice(index - 1, 0, arr.splice(index, 1)[0]);
                changed();
                render();
              },
            },
            icon('arrow-up'),
          ),
          h(
            'button',
            {
              type: 'button',
              class: 'btn small',
              'aria-label': t('Move down'),
              title: t('Move down'),
              disabled: index === arr.length - 1,
              'data-act': 'down',
              onclick: () => {
                arr.splice(index + 1, 0, arr.splice(index, 1)[0]);
                changed();
                render();
              },
            },
            icon('arrow-down'),
          ),
          h(
            'button',
            {
              type: 'button',
              class: 'btn small danger-text',
              'aria-label': t('Delete element'),
              title: t('Delete element'),
              'data-act': 'delete',
              onclick: async () => {
                if (
                  !(await ui.confirmDialog({
                    title: t('Delete element'),
                    message: t('The element “{name}” and everything in it will be removed.', {
                      name: (def && def.title) || el.type,
                    }),
                    confirmLabel: t('Delete'),
                    danger: true,
                  }))
                )
                  return;
                arr.splice(index, 1);
                changed();
                render();
              },
            },
            icon('delete'),
          ),
        ),
      );
      if (!def) {
        // a type this theme does not know: kept as it is, never dropped
        return h(
          'section',
          { class: 'el-card unknown', 'data-type': el.type },
          head,
          h(
            'p',
            { class: 'muted small' },
            t('This theme does not know the element “{type}”. It is kept unchanged.', { type: el.type }),
          ),
        );
      }
      // The settings form: for the container only its own fields (the layout); its columns follow below. What a
      // translation shares with its original, and the texts of the original, are those of the fields of the page: an
      // element's field of the same name is none of them.
      const inner = {
        ...ctx,
        shared: null,
        original: null,
        // the other elements of its list, as they are now: a field of a form names a choice among them
        elementSiblings: () => list().filter((other) => other !== el),
        idPrefix: (ctx.idPrefix || '') + 'el' + depth + '-' + index + '-',
        onChange: () => {
          ctx.onChange();
          summary.textContent = el.type === PATTERN ? (patternOf(el) || {}).title || '' : summaryOf(el);
          if (def.container && columnsOutOfSync(el)) {
            syncColumns(el);
            renderColumns();
          }
        },
      };
      const body = h('div', { class: 'el-body' }, C.schemaEditor(el, def, inner));
      let columnsBox = null;
      const renderColumns = () => {
        if (!columnsBox) return;
        clear(columnsBox);
        weightsOf(el.layout).forEach((weight, i) => {
          columnsBox.append(
            h(
              'div',
              { class: 'el-column', 'data-column': String(i) },
              h(
                'div',
                { class: 'el-column-head muted small' },
                t('Column {n} of {count} (share {weight})', { n: i + 1, count: weightsOf(el.layout).length, weight }),
              ),
              elementsEditor(
                el.columns[i],
                'elements',
                {
                  ...inner,
                  elementsRoot: root,
                  elementsPath: path + '.' + index + '.columns.' + i + '.elements',
                  elementsColumn: { columns: el.columns, index: i },
                },
                depth + 1,
              ),
            ),
          );
        });
      };
      if (def.container) {
        syncColumns(el);
        columnsBox = h('div', { class: 'el-columns-editor' });
        body.append(columnsBox);
        renderColumns();
      }
      return h('section', { class: 'el-card', 'data-type': el.type }, head, body);
    }

    const columnsOutOfSync = (el) => !Array.isArray(el.columns) || el.columns.length !== weightsOf(el.layout).length;

    function render() {
      clear(box);
      const arr = list();
      if (!arr.length)
        box.append(
          h(
            'p',
            { class: 'muted el-empty' },
            depth === 0 ? t('No elements yet. Add text, images, lists or columns.') : t('This column is empty.'),
          ),
        );
      arr.forEach((el, index) => {
        box.append(between(index));
        box.append(card(el, index));
      });
      const add = h(
        'button',
        {
          type: 'button',
          class: 'btn small primary',
          'aria-haspopup': 'dialog',
          'data-act': 'add-element',
          onclick: () => pickElement(undefined, t('Add element')),
        },
        t('+ Element'),
      );
      box.append(h('div', { class: 'el-add' }, add));
    }
    render();
    return box;
  }

  C.elements = { editor: elementsEditor, newElement, syncColumns, weightsOf, summaryOf };
})();
