// Direct editing: the content elements of the page.
// Every element of the page (the theme marks them with data-camus-element) gets a small toolbar: a handle to drag it
// elsewhere (also into another column, out of the columns, or into another area of the page, say its sidebar), insert
// another element after it, change its settings, move it up or down, delete it. At the end of every list of elements
// (an area, or one column) a button adds an element. In an area the page inherits (render/area.go) the elements that
// come from a page above are that page's: their toolbar hides them here (or shows them again) and leads to where they
// belong, and the end of the area can take nothing from above (or everything again). Text inside elements is edited in
// place like any other text (see inline/core.js); this module only changes the structure, through POST
// /_camus/api/elements in the editor's draft of the page, and then reloads the page so it shows exactly what the theme
// renders from the draft. The dialog that adds an element offers the patterns of the site as well, and a toolbar saves
// its element as one, or opens the pattern the element "pattern" shows and detaches it (see js/elements.js for the
// form).
(function () {
  'use strict';
  // the editor of the page (inline/core.js and the others): the version of the page or its draft, flush (the typed
  // text goes into the draft before the structure changes, so the reload loses nothing), and the shared helpers
  const api = window.Camus.inline;
  if (!api || api.info.active === false || api.info.saved || api.info.locked) return;
  const { h, icon, toast, dialog } = api;
  const C = window.Camus;
  const { t, tn, i18n } = C;
  const LANG = i18n.lang;
  const lists = [...document.querySelectorAll('[data-camus-elements]')];
  if (!lists.length) return;

  const OPEN_KEY = 'camus-open-settings'; // after inserting an element its settings open (set before the reload)
  const FOCUS_KEY = 'camus-focus-handle'; // after a move with the keys the handle of the element has the focus again
  const MAX_NESTING = 2; // lists of columns around a list: the page 0, a column 1, a column of nested columns 2
  const { siteInfo } = api;
  const pageUrl = () => '/_camus/api/models' + api.info.path.split('/').map(encodeURIComponent).join('/');
  const weightsOf = (layout) =>
    String(layout || '1:1')
      .split(':')
      .map(Number);

  // "fields.elements.2.columns.0.elements.1" → the list "fields.elements.2.columns.0.elements" and the index 1
  const split = (path) => {
    const i = path.lastIndexOf('.');
    return { list: path.slice(0, i), index: Number(path.slice(i + 1)) };
  };
  const wrappersOf = (list) => [...list.children].filter((c) => c.hasAttribute('data-camus-element'));
  const listOf = (wrapper) => wrapper.parentElement.closest('[data-camus-elements]') || wrapper.parentElement;
  const listEl = (path) => document.querySelector('[data-camus-elements="' + path + '"]');
  // the elements of a list, by their paths (a theme may wrap them in more markup)
  const elementsIn = (path) =>
    [...document.querySelectorAll('[data-camus-element]')].filter(
      (w) => split(w.getAttribute('data-camus-element')).list === path,
    );

  // ---- Talking to the server ---------------------------------------------------------------------
  async function change(body, opts) {
    // typed text first, so the reload loses nothing (flush says itself what went wrong); the change in turn with it
    if (!(await api.flush())) return false;
    return api.inTurn(() => sendChange(body, opts));
  }
  async function sendChange(body, { reopen, focus } = {}) {
    let res, data;
    try {
      res = await fetch('/_camus/api/elements', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ path: api.info.path, version: api.getVersion(), draft: true, ...body }),
      });
      data = await res.json().catch(() => ({}));
    } catch {
      toast(t('No connection to the server.'), true);
      return false;
    }
    if (res.status === 409) {
      dialog(
        t('Someone was faster'),
        data.conflict === 'draft'
          ? t('Your draft of this page was changed in another window. Reload it and make the change again.')
          : t('This page was saved since you opened it. Reload it and make the change again.'),
        [{ label: t('Reload'), primary: true, run: () => location.reload() }],
      );
      return false;
    }
    if (!res.ok) {
      toast(
        t('That does not work: {error}', {
          error:
            (data.problems && data.problems.join(' ')) || data.error || t('Error {status}', { status: res.status }),
        }),
        true,
      );
      return false;
    }
    api.setVersion(data.version);
    if (data.comments_preserved === false)
      toast(t('Note: comments in the YAML file were lost (the file is written in an unusual way).'), true);
    try {
      if (reopen) sessionStorage.setItem(OPEN_KEY, reopen);
      if (focus) sessionStorage.setItem(FOCUS_KEY, focus);
    } catch {
      /* storage may be blocked */
    }
    location.reload();
    return true;
  }

  // A new element with the defaults of its definition (and, for columns, the matching number of empty columns).
  function newElement(typ, defs) {
    const el = { type: typ };
    for (const f of (defs[typ] && defs[typ].fields) || []) if (f.default !== undefined) el[f.name] = f.default;
    if (defs[typ] && defs[typ].container) el.columns = weightsOf(el.layout).map(() => ({ elements: [] }));
    return el;
  }

  // ---- Patterns ----------------------------------------------------------------------------------------------------
  // Content elements saved to be used again (the type "pattern", in the folder _patterns of the site). They are offered
  // where the theme has the element that shows one, in a list that takes any element or names it, but not in a pattern.
  const PATTERN = 'pattern';
  const PATTERN_FOLDER = '/_patterns/';
  const offersPatterns = (defs, only) =>
    !!defs[PATTERN] && api.info.type !== PATTERN && (!only || only.includes(PATTERN));
  const patternsOf = async () =>
    (await api.sitePages())
      .filter((page) => page.type === PATTERN && String(page.rel).startsWith(PATTERN_FOLDER))
      .sort((a, b) => String(a.title).localeCompare(String(b.title)));
  const modelUrl = (path) => '/_camus/api/models' + path.split('/').map(encodeURIComponent).join('/');

  // The elements of the pattern in the file path, as copies without the ids of the elements, and whether it is synced;
  // null, after a message, where it cannot be read.
  async function readPattern(path) {
    try {
      const res = await fetch(modelUrl(path), { credentials: 'same-origin' });
      if (!res.ok) throw new Error(String(res.status));
      const fields = ((await res.json()).data || {}).fields || {};
      const copies = (Array.isArray(fields.elements) ? fields.elements : []).map((el) => {
        const copy = JSON.parse(JSON.stringify(el));
        delete copy.id;
        return copy;
      });
      return { synced: fields.synced !== false, copies };
    } catch {
      toast(t('The pattern could not be read.'), true);
      return null;
    }
  }

  // Inserts a pattern from the menu: a synced one as the element that shows it, any other as a copy of its elements.
  async function insertPattern(pattern, list, index) {
    const read = await readPattern(pattern.path);
    if (!read) return;
    if (read.synced)
      await change({ list, op: 'insert', index, element: { type: PATTERN, pattern: ['ref:' + pattern.url] } });
    else if (read.copies.length) await change({ list, op: 'insert', index, elements: read.copies });
  }

  // Replaces the element "pattern" at path by a copy of the elements of its pattern (in the file of patternPath), which
  // the page then changes alone; the first copy keeps the id of the element.
  async function detachPattern(path, patternPath) {
    const read = await readPattern(patternPath);
    if (!read || !read.copies.length) return;
    const own = await currentValues(path);
    if (own.id) read.copies[0].id = own.id;
    const { list, index } = split(path);
    await change({ list, op: 'replace', index, elements: read.copies }, { focus: path });
  }

  // The name of the file of a pattern, from its title: small letters, digits and "-", umlauts written out (as slug in
  // js/util.js, which the page does not load).
  const fileName = (title) =>
    title
      .toLowerCase()
      .replace(/ä/g, 'ae')
      .replace(/ö/g, 'oe')
      .replace(/ü/g, 'ue')
      .replace(/ß/g, 'ss')
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '') || 'pattern';

  // The name the dialog that saves an element as a pattern suggests: its title or name, else the beginning of its text,
  // else the name of its kind.
  const suggestedName = (element, kind) => {
    const text = [element.title, element.name, element.text, element.body].find(
      (value) => typeof value === 'string' && value.trim(),
    );
    return text
      ? text
          .replace(/[#*_>`[\]]/g, '')
          .replace(/\s+/g, ' ')
          .trim()
          .slice(0, 40)
      : kind;
  };

  // Saves the element at path as a new pattern, with a name and whether it is synced; a synced one then takes its place
  // in the page, so that the page shows the pattern as it will be changed. kind names the kind of the element.
  async function saveAsPattern(path, kind) {
    if (!(await api.flush())) return;
    const site = await siteInfo();
    const element = JSON.parse(JSON.stringify(await currentValues(path)));
    const id = element.id;
    delete element.id;
    const title = h('input', {
      id: 'camus-pattern-title',
      type: 'text',
      required: true,
      value: suggestedName(element, kind),
    });
    const synced = h('input', { id: 'camus-pattern-synced', type: 'checkbox', checked: true });
    const overlay = h('div', { class: 'camus-overlay', lang: LANG });
    const close = () => {
      overlay.remove();
      C.dialogs.refresh();
    };
    const save = async () => {
      const named = title.value.trim();
      if (!named) return;
      const rel = PATTERN_FOLDER + fileName(named);
      const data = { type: PATTERN, title: named, fields: { synced: synced.checked, elements: [element] } };
      let res;
      try {
        res = await fetch(modelUrl(site.root + rel + '.yaml'), {
          method: 'PUT',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ create: true, data }),
        });
      } catch {
        toast(t('No connection to the server.'), true);
        return;
      }
      if (!res.ok) {
        const answer = await res.json().catch(() => ({}));
        toast(
          t('That does not work: {error}', { error: answer.error || t('Error {status}', { status: res.status }) }),
          true,
        );
        return;
      }
      close();
      toast(t('Saved as the pattern “{title}”.', { title: named }));
      if (!synced.checked) return;
      const { list, index } = split(path);
      const shown = { ...(id ? { id } : {}), type: PATTERN, pattern: ['ref:' + rel] };
      await change({ list, op: 'replace', index, elements: [shown] }, { focus: path });
    };
    overlay.append(
      h(
        'form',
        {
          class: 'camus-dialog camus-settings',
          role: 'dialog',
          'aria-modal': 'true',
          'aria-label': t('Save as pattern'),
          onsubmit: (e) => {
            e.preventDefault();
            save();
          },
        },
        h('strong', {}, t('Save as pattern')),
        h(
          'p',
          {},
          t('The pattern is kept in the folder _patterns of the site; the dialog that adds an element offers it.'),
        ),
        h('div', { class: 'camus-setrow' }, h('label', { for: title.id }, t('Name of the pattern'), ' *'), title),
        h(
          'div',
          { class: 'camus-setrow camus-check' },
          synced,
          h('label', { for: synced.id }, t('Synced: a change to the pattern shows on every page that shows it')),
        ),
        h(
          'div',
          { class: 'camus-row' },
          h('button', { type: 'button', class: 'camus-btn', onclick: close }, t('Cancel')),
          h('button', { type: 'submit', class: 'camus-btn primary' }, t('Save')),
        ),
      ),
    );
    document.body.append(overlay);
    title.focus();
    title.select();
  }

  // ---- The dialog that adds an element (js/elementpicker.js) -------------------------------------------------------
  // It offers the elements the list at listPath takes and the patterns of the site; the one chosen goes in at index,
  // and its settings open after the page has loaded again.
  async function pickElement(listPath, index, depthOfList, title) {
    const site = await siteInfo();
    const defs = site.elements || {};
    // the elements the list holds (the "types" of its field in the schema of the page), else every one but those only
    // an area naming them holds (named_only, the fields of a form), and none that is retired; columns inside columns
    // once, not further
    const area = listField((site.schemas || {})[api.info.type], listPath);
    const only = area && area.types && area.types.length ? area.types : null;
    // the element "pattern" itself is not among them: the patterns below bring it along
    const names = Object.keys(defs).filter(
      (n) =>
        n !== PATTERN &&
        !defs[n].retired &&
        (only ? only.includes(n) : !defs[n].named_only) &&
        !(defs[n].container && depthOfList >= MAX_NESTING),
    );
    const patterns = offersPatterns(defs, only) ? await patternsOf() : [];
    C.elementPicker.open({
      h,
      title,
      defs,
      categories: site.element_categories,
      names,
      patterns,
      pick: async (choice) => {
        if (choice.pattern) return insertPattern(choice.pattern, listPath, index);
        await change(
          { list: listPath, op: 'insert', index, element: newElement(choice.type, defs) },
          { reopen: listPath + '.' + index },
        );
      },
    });
  }

  // The field of type elements that holds the list at path, in the fields of the schema of the page: an area
  // ("fields.sidebar", and its columns "fields.sidebar.0.columns.1.elements"), or content elements in an entry of a
  // list or in an object ("fields.committees.2.more", "fields.office.notes"); null where there is none.
  function listField(schema, path) {
    const steps = path.split('.').slice(1);
    let fields = schema ? schema.fields : [];
    for (let i = 0; i < steps.length;) {
      const field = (fields || []).find((f) => f.name === steps[i]);
      if (!field) return null;
      if (field.type === 'elements') return field;
      if (field.type === 'object') i += 1;
      else if (field.type === 'list' && /^\d+$/.test(steps[i + 1] || '')) i += 2;
      else return null;
      fields = field.fields;
    }
    return null;
  }

  // How many lists of columns enclose a list: 0 for the page, 1 inside a column.
  const depthOf = (list) => {
    let n = 0;
    for (let el = list.parentElement; el; el = el.parentElement)
      if (el.matches && el.matches('[data-camus-elements]')) n++;
    return n;
  };
  // the same, from the path of the list ("fields.elements.2.columns.0.elements": 1)
  const depthOfPath = (path) => path.split('.columns.').length - 1;

  // ---- Moving -----------------------------------------------------------------------------------------
  // An element moves to a place in a list (its own or another one): to is the position it has there afterwards. Both
  // lists are named as they are now (see POST /_camus/api/elements).
  const moveTo = (from, toList, to, options) =>
    change({ list: from.list, op: 'move', index: from.index, to_list: toList, to }, options);

  // Dragging (with the handle in the toolbar, see js/drag.js): an element goes before or after the element it is
  // dropped on (by the upper or lower half), into the gap between two elements, at the end of a list (onto its "add"
  // button), or into a column below its last element (a column is only as high as what it holds). Where it cannot go
  // (into itself, where it is, columns nested too deep) no line shows.
  let dragged = null; // {wrapper, path, list, index, height}

  // How many levels of columns an element brings along: 0, 1 for columns, 2 for columns that hold columns.
  function heightOf(wrapper, defs) {
    const container = (w) => !!(defs[w.getAttribute('data-camus-element-type')] || {}).container;
    if (!container(wrapper)) return 0;
    return [...wrapper.querySelectorAll('[data-camus-element]')].some(container) ? 2 : 1;
  }

  // The column of the columns element wrapper below whose end the point lies, if any.
  function columnBelow(wrapper, x, y) {
    const path = wrapper.getAttribute('data-camus-element');
    for (const column of wrapper.querySelectorAll('[data-camus-elements]')) {
      if (!/^\.columns\.\d+\.elements$/.test(column.getAttribute('data-camus-elements').slice(path.length))) continue;
      const box = column.getBoundingClientRect();
      if (x >= box.left && x <= box.right && y > box.bottom) return column.getAttribute('data-camus-elements');
    }
    return null;
  }

  // Where the dragged element lands when it is let go at point ({x, y}) over the element under (see C.drag): the list
  // and the gap (the position between its elements as they are now, 0 before the first), or null.
  function spotAt(under, point) {
    const hit = under && under.closest && under.closest('[data-camus-element], [data-camus-elements]');
    if (!hit || !dragged) return null;
    let list, gap;
    if (hit.hasAttribute('data-camus-elements')) {
      list = hit.getAttribute('data-camus-elements');
      gap = C.drag.gapAt(elementsIn(list), point.y);
    } else {
      list = columnBelow(hit, point.x, point.y);
      if (list !== null) gap = elementsIn(list).length;
      else {
        const box = hit.getBoundingClientRect();
        const at = split(hit.getAttribute('data-camus-element'));
        list = at.list;
        gap = at.index + (point.y > box.top + box.height / 2 ? 1 : 0);
      }
    }
    const { path, index, height } = dragged;
    if (list === path || list.startsWith(path + '.')) return null; // into itself
    if (list === dragged.list && (gap === index || gap === index + 1)) return null; // where it is
    if (depthOfPath(list) + height > MAX_NESTING) return null;
    const own = listEl(list);
    return { list, gap, label: list + ' @' + gap, line: C.drag.lineAt(elementsIn(list), gap, own || hit) };
  }

  // The pointer went down on the handle of an element: C.drag takes over.
  function pressHandle(e, handle, owner) {
    const { wrapper, name, defs } = owner;
    C.drag.press(e, handle, {
      name,
      icon: icon('drag'),
      classes: { chip: 'camus-dragchip', line: 'camus-dropline', dragging: 'camus-dragging' },
      begin: () => {
        const path = wrapper.getAttribute('data-camus-element');
        dragged = { wrapper, path, ...split(path), height: heightOf(wrapper, defs) };
        wrapper.classList.add('camus-dragged');
      },
      spotAt,
      drop: (spot) =>
        moveTo(dragged, spot.list, spot.list === dragged.list && spot.gap > dragged.index ? spot.gap - 1 : spot.gap),
      end: () => {
        wrapper.classList.remove('camus-dragged');
        dragged = null;
      },
      // the bar of the editor at the bottom covers the page
      edges: () => {
        const bar = document.querySelector('.camus-bar');
        return { top: 0, bottom: bar && bar.offsetHeight ? bar.getBoundingClientRect().top : window.innerHeight };
      },
    });
  }

  // The keys on the handle: up and down in the list, left and right into the column beside it (at the same position,
  // or at its end). After the reload the handle has the focus again, so the keys can go on.
  function keyMoves(wrapper) {
    const from = split(wrapper.getAttribute('data-camus-element'));
    const count = elementsIn(from.list).length;
    const go = (toList, to) => () => moveTo(from, toList, to, { focus: toList + '.' + to });
    const column = from.list.match(/^(.*\.columns\.)(\d+)(\.elements)$/);
    const beside = (step) => {
      if (!column) return false;
      const toList = column[1] + (Number(column[2]) + step) + column[3];
      return listEl(toList) ? go(toList, Math.min(from.index, elementsIn(toList).length)) : false;
    };
    return {
      ArrowUp: from.index > 0 && go(from.list, from.index - 1),
      ArrowDown: from.index < count - 1 && go(from.list, from.index + 1),
      ArrowLeft: beside(-1),
      ArrowRight: beside(1),
    };
  }

  // The handle of an element: dragged, it moves the element; clicked (or reached with Tab), it gives the element to the
  // arrow keys, and the element shows it with a solid frame until the focus leaves the handle or Escape lets it go.
  function dragHandle(wrapper, name, defs) {
    const handle = h(
      'button',
      {
        type: 'button',
        class: 'camus-iconbtn camus-handle',
        'data-act': 'drag',
        title: t('Drag to move, or click and use the arrow keys'),
        'aria-label': t('Move “{name}” (arrow keys)', { name }),
      },
      icon('drag'),
    );
    handle.addEventListener('pointerdown', (e) => pressHandle(e, handle, { wrapper, name, defs }));
    handle.addEventListener('focus', () => wrapper.classList.add('camus-current'));
    handle.addEventListener('blur', () => wrapper.classList.remove('camus-current'));
    handle.addEventListener('keydown', (e) => {
      if (dragged) return;
      if (e.key === 'Escape') {
        handle.blur();
        return;
      }
      const moves = keyMoves(wrapper);
      if (!(e.key in moves)) return;
      e.preventDefault(); // the arrow keys never scroll the page from here, even where the element cannot move
      if (moves[e.key]) moves[e.key]();
    });
    return handle;
  }

  // ---- Settings dialog ------------------------------------------------------------------------------
  // listFor is the list of suggestions of a field of the settings dialog (its input's list): the folders of the site
  // that hold pages for a folder, the names a field with "suggest" suggests (read when the input gets the focus, so
  // they follow the type chosen meanwhile in the dialog, whose controls give it), else none.
  function listFor(field, id, input, { site, controls, siblings }) {
    if (field.type !== 'directory' && !field.suggest) return null;
    const list = h('datalist', { id: id + '-list' });
    if (field.suggest)
      input.addEventListener('focus', () => {
        const valueOf = (name) =>
          (controls.find((control) => control.field.name === name) || { input: {} }).input.value;
        const names =
          field.suggest === 'form-fields' ? fieldLabels(siblings) : suggestedNames(site, field.suggest, valueOf);
        list.replaceChildren(...names.map(([value, label]) => h('option', { value }, label)));
      });
    else
      fetch('/_camus/api/sites/' + encodeURIComponent(api.info.site) + '/folders', { credentials: 'same-origin' })
        .then((r) => r.json())
        .then((folders) =>
          folders
            .filter((x) => x.pages)
            .forEach((x) => list.append(h('option', { value: x.path }, tn(x.pages, '{n} page', '{n} pages')))),
        )
        .catch(() => {});
    return list;
  }

  // fieldLabels are the labels of the inputs and choices among the other elements of a form (suggest "form-fields",
  // see schema.FormConditions), as [label, label], as the form editor (js/schema-form.js) suggests them.
  const FORM_TARGETS = ['form-input', 'form-choice'];
  const fieldLabels = (elements) =>
    [
      ...new Set(
        elements
          .filter((other) => other && FORM_TARGETS.includes(other.type) && String(other.label || '').trim())
          .map((other) => String(other.label).trim()),
      ),
    ].map((label) => [label, label]);

  // suggestedNames are the names a field suggests (schema.FieldDef.Suggest), as [name, label], as the form editor
  // (js/schema-form.js) suggests them: the page types of the site, or the fields (date-fields: those with a date) of
  // the type the field after the colon holds, else of every type.
  function suggestedNames(info, suggest, valueOf) {
    const schemas = info.schemas || {};
    const [kind, typeField] = String(suggest).split(':');
    if (kind === 'types')
      return (info.types || [])
        .filter((name) => name !== 'redirect')
        .map((name) => [name, (schemas[name] && schemas[name].title) || name]);
    const chosen = typeField ? String(valueOf(typeField) || '').trim() : '';
    const named = new Map();
    for (const def of chosen && schemas[chosen] ? [schemas[chosen]] : Object.values(schemas))
      for (const field of def.fields || []) {
        const fits = kind === 'date-fields' ? ['date', 'datetime'].includes(field.type) : field.type !== 'elements';
        if (fits && !named.has(field.name)) named.set(field.name, field.label || field.name);
      }
    return [...named];
  }

  async function currentValues(path) {
    try {
      // what the page shows: the draft, if there is one
      const res = await fetch(pageUrl() + '?draft=1', { credentials: 'same-origin' });
      let node = (await res.json()).data;
      for (const seg of path.split('.')) node = node == null ? node : node[seg];
      return node || {};
    } catch {
      return {};
    }
  }

  // rangeSetting is the slider of a range in its steps, with the value it has (cur); one not set yet is marked so
  // (data-unset) until it is moved.
  function rangeSetting(field, id, cur) {
    const { least, most, step } = window.Camus.fieldRules.numberRules(field);
    const isSet = typeof cur === 'number';
    const slider = h('input', {
      id,
      type: 'range',
      min: String(least),
      max: String(most),
      step: String(step),
      value: String(isSet ? cur : least),
    });
    if (!isSet) slider.setAttribute('data-unset', '');
    slider.addEventListener('input', () => slider.removeAttribute('data-unset'));
    return slider;
  }

  // rangeRow is the slider of a range (input) with its number beside it, "–" while it is not set.
  function rangeRow(input) {
    const shown = h('output', { for: input.id }, input.hasAttribute('data-unset') ? '–' : input.value);
    input.addEventListener('input', () => (shown.textContent = input.value));
    return h('div', { class: 'camus-pickrow camus-range' }, input, shown);
  }

  // colorRow is the input of a color (its code, input) with the color picker of the browser beside it, which follows
  // the code and sets it.
  function colorRow(field, input) {
    const COLOR = /^#[0-9a-fA-F]{6}$/;
    const picker = h('input', {
      type: 'color',
      'aria-label': t('Choose the color of “{field}”', { field: field.label || field.name }),
    });
    const follow = () => {
      if (COLOR.test(input.value.trim())) picker.value = input.value.trim().toLowerCase();
    };
    input.maxLength = 7;
    input.addEventListener('input', follow);
    picker.addEventListener('input', () => {
      input.value = picker.value;
    });
    follow();
    return h('div', { class: 'camus-pickrow' }, input, picker);
  }

  // settingInput is the input of a setting of an element in its settings dialog, by the kind of the setting, with the
  // value it has (cur).
  function settingInput(field, id, cur, site) {
    const text = cur === undefined ? '' : String(cur);
    switch (field.type) {
      case 'boolean':
        return h('input', { id, type: 'checkbox', checked: cur === true });
      case 'number':
        return h('input', {
          id,
          type: 'number',
          step: 'any',
          min: field.min,
          max: field.max,
          value: text,
        });
      case 'range':
        return rangeSetting(field, id, cur);
      case 'ratio':
        return h(
          'select',
          { id },
          h('option', { value: '' }, t('As the image is')),
          [...new Set([...(cur ? [String(cur)] : []), ...(site.ratios || [])])].map((r) =>
            h('option', { value: r, selected: r === cur }, r),
          ),
        );
      case 'email':
      case 'phone':
      case 'time':
      case 'date':
      case 'datetime':
        // inputs of their kind: a phone shows the keyboard that fits, a time of day the hours and minutes, a date and a
        // moment a calendar
        return h('input', {
          id,
          type: { email: 'email', phone: 'tel', time: 'time', date: 'date', datetime: 'datetime-local' }[field.type],
          value: text,
        });
      case 'select':
        return field.multiple ? choiceBoxes(field, id, cur) : choiceSelect(field, id, cur);
      default:
        return h('input', {
          id,
          type: 'text',
          value: text,
          list: field.type === 'directory' || field.suggest ? id + '-list' : null,
          spellcheck: 'false',
          placeholder: field.type === 'image' ? 'ref:/media/…' : field.type === 'directory' ? '/posts' : null,
        });
    }
  }

  // choiceSelect is the list of a choice of one in the settings dialog; one that is not required, and has no default,
  // can be left empty.
  function choiceSelect(field, id, cur) {
    const chosen = String(cur === undefined ? field.default : cur);
    return h(
      'select',
      { id },
      field.required || field.default !== undefined ? null : h('option', { value: '' }, '–'),
      (field.options || []).map((o) =>
        h('option', { value: o, selected: chosen === o }, (field.labels && field.labels[o]) || o),
      ),
    );
  }

  // choiceBoxes are the boxes of a choice of several in the settings dialog, one to tick for each option.
  function choiceBoxes(field, id, cur) {
    const chosen = Array.isArray(cur) ? cur.map(String) : [];
    return h(
      'div',
      { id, class: 'camus-choices', role: 'group', 'aria-label': field.label || field.name },
      (field.options || []).map((option) =>
        h(
          'label',
          { class: 'camus-check' },
          h('input', { type: 'checkbox', value: option, checked: chosen.includes(option) || null }),
          ' ',
          (field.labels && field.labels[option]) || option,
        ),
      ),
    );
  }

  // settingValue is what the input of a setting holds now (see settingInput): yes or no, a number (none for a range not
  // set), the options ticked of a choice of several (a list in their order), else its text.
  function settingValue(field, input) {
    if (field.type === 'boolean') return input.checked;
    if (field.type === 'range') return input.hasAttribute('data-unset') ? '' : Number(input.value);
    if (field.type === 'select' && field.multiple)
      return [...input.querySelectorAll('input:checked')].map((box) => box.value);
    const text = input.value.trim();
    return field.type === 'number' && text !== '' ? Number(text) : text;
  }

  async function openSettings(wrapper) {
    const path = wrapper.getAttribute('data-camus-element');
    const typ = wrapper.getAttribute('data-camus-element-type');
    const site = await siteInfo();
    const def = (site.elements || {})[typ];
    // text is edited in the page itself, and so are the entries of a list (the cards of "cards"); tags, references
    // and an object have no input here and stay with the form
    const fields = ((def && def.fields) || []).filter(
      (f) => !['blocks', 'tags', 'references', 'list', 'object'].includes(f.type),
    );
    if (!fields.length) return;
    const { list: areaPath, index: own } = split(path);
    const area = await currentValues(areaPath);
    const values = (Array.isArray(area) && area[own]) || (await currentValues(path));
    // the other elements of its list: a field of a form names a choice among them
    const siblings = Array.isArray(area) ? area.filter((other, i) => i !== own) : [];
    const controls = [];
    // the settings of a tab other than the first (those of its display, see schema.ElementDisplay) below its name
    const groups = (def && def.groups) || [];
    const groupOf = (field) => groups.find((group) => group.name === field.group && group !== groups[0]);
    const rows = fields.map((field, i) => {
      const id = 'camus-set-' + i;
      const cur = values[field.name];
      const input = settingInput(field, id, cur, site);
      controls.push({ field, input, cur });
      // An image is chosen from the media of the site (the same dialog as for the images in the page), not typed as a
      // path; a color typed as its code or chosen with the color picker beside it.
      const control =
        field.type === 'color'
          ? colorRow(field, input)
          : field.type === 'range'
            ? rangeRow(input)
            : /^(date|datetime|time)$/.test(field.type)
              ? C.dateField(input, { prefix: 'camus-', iconClass: 'camus-ic' })
              : field.type !== 'image'
                ? input
                : h(
                    'div',
                    { class: 'camus-pickrow' },
                    input,
                    h(
                      'button',
                      {
                        type: 'button',
                        class: 'camus-btn',
                        'data-act': 'pick-image',
                        onclick: async () => {
                          const ref = await api.pickMedia();
                          if (ref) {
                            input.value = ref;
                            input.dispatchEvent(new Event('input', { bubbles: true }));
                          }
                        },
                      },
                      icon('media'),
                      t('Choose an image'),
                    ),
                  );
      const extra = listFor(field, id, input, { site, controls, siblings });
      const group = groupOf(field);
      const heading =
        group && (i === 0 || groupOf(fields[i - 1]) !== group)
          ? h('p', { class: 'camus-setgroup' }, group.label || group.name)
          : null;
      return h(
        'div',
        { class: 'camus-setrow' + (heading ? ' camus-setfirst' : '') },
        heading,
        h('label', { for: id }, field.label || field.name, field.required ? ' *' : ''),
        control,
        extra,
        field.help ? h('small', {}, field.help) : null,
      );
    });
    const overlay = h('div', { class: 'camus-overlay', lang: LANG });
    const close = () => {
      overlay.remove();
      C.dialogs.refresh(); // the page is no longer inert
    };
    const apply = async () => {
      const values = {};
      for (const { field, input, cur } of controls) {
        const value = settingValue(field, input);
        if (Array.isArray(value)) {
          // the options ticked, in their order; none leaves the field out
          const before = Array.isArray(cur) ? cur : [];
          if (JSON.stringify(value) !== JSON.stringify(before)) values[field.name] = value.length ? value : null;
          continue;
        }
        const same =
          (cur === undefined && (value === '' || value === false)) ||
          cur === value ||
          (cur !== undefined && String(cur) === String(value));
        if (same) continue;
        values[field.name] =
          value === '' || (field.type === 'boolean' && value === false && !field.required && cur === undefined)
            ? null
            : value;
      }
      if (!Object.keys(values).length) {
        close();
        return;
      }
      const { list, index } = split(path);
      close();
      await change({ list, op: 'set', index, values });
    };
    overlay.append(
      h(
        'form',
        {
          class: 'camus-dialog camus-settings',
          role: 'dialog',
          'aria-modal': 'true',
          'aria-label': t('Settings: {name}', { name: def.title || typ }),
          onsubmit: (e) => {
            e.preventDefault();
            apply();
          },
        },
        h('strong', {}, t('{name} – settings', { name: def.title || typ })),
        def.description ? h('p', {}, def.description) : null,
        rows,
        h(
          'div',
          { class: 'camus-row' },
          h('button', { type: 'button', class: 'camus-btn', onclick: close }, t('Cancel')),
          h('button', { type: 'submit', class: 'camus-btn primary' }, t('Apply')),
        ),
      ),
    );
    document.body.append(overlay);
    const first = overlay.querySelector('input, select');
    if (first) first.focus();
  }

  // The buttons of a toolbar for patterns: the element "pattern" opens its pattern and detaches it, any other element
  // is saved as one where the list offers patterns. btn makes a button of the toolbar (see decorate).
  function patternTools(wrapper, defs, site, btn) {
    const typ = wrapper.getAttribute('data-camus-element-type');
    const path = wrapper.getAttribute('data-camus-element');
    if (typ !== PATTERN) {
      const area = listField((site.schemas || {})[api.info.type], split(path).list);
      if (!offersPatterns(defs, area && area.types && area.types.length ? area.types : null)) return [];
      return [
        btn('copy', t('Save as pattern'), 'save-pattern', {
          run: () => saveAsPattern(path, defs[typ] ? defs[typ].title : typ),
        }),
      ];
    }
    // the file of the pattern it shows; none where that is not there any more
    const patternPath = wrapper.getAttribute('data-camus-pattern');
    if (!patternPath) return [];
    return [
      h(
        'a',
        {
          class: 'camus-iconbtn',
          href: '/_camus/ui/#/edit' + patternPath,
          target: api.framed ? '_top' : null,
          title: t('Edit the pattern'),
          'aria-label': t('Edit the pattern'),
          'data-act': 'edit-pattern',
        },
        icon('open-in-new'),
      ),
      btn('copy', t('Detach from the pattern: its elements as a copy, changed on this page alone'), 'detach-pattern', {
        run: () => detachPattern(path, patternPath),
      }),
    ];
  }

  // The line above the elements of a pattern (see element-pattern.gohtml): they are changed in the pattern, for every
  // page that shows it; or that the pattern is not there any more.
  const patternMark = (wrapper) =>
    h(
      'p',
      { class: 'camus-patternmark', lang: LANG },
      wrapper.hasAttribute('data-camus-pattern')
        ? t('Pattern “{title}”: changed in the pattern, for every page that shows it', {
            title: wrapper.getAttribute('data-camus-pattern-title'),
          })
        : t('The pattern is not there any more.'),
    );

  // ---- Toolbars -------------------------------------------------------------------------------------
  async function decorate() {
    const site = await siteInfo();
    const defs = site.elements || {};
    for (const wrapper of document.querySelectorAll('[data-camus-element]')) {
      const typ = wrapper.getAttribute('data-camus-element-type');
      const path = wrapper.getAttribute('data-camus-element');
      const { list, index } = split(path);
      const container = listOf(wrapper);
      const siblings = wrappersOf(container);
      const def = defs[typ];
      wrapper.classList.add('camus-el');
      if (typ === PATTERN) wrapper.prepend(patternMark(wrapper));
      const hasSettings = !!(def && def.fields.some((f) => f.type !== 'blocks'));
      // a button of the toolbar; run(button) acts, disabled: it cannot now
      const btn = (symbol, title, act, { run, disabled }) =>
        h(
          'button',
          {
            type: 'button',
            class: 'camus-iconbtn' + (act === 'delete' ? ' danger' : ''),
            'aria-label': title,
            title,
            'data-act': act,
            disabled: disabled || null,
            onclick: (e) => {
              e.stopPropagation();
              run(e.currentTarget);
            },
          },
          icon(symbol),
        );
      wrapper.append(
        h(
          'div',
          {
            class: 'camus-eltools',
            role: 'toolbar',
            'aria-label': t('{name} (element)', { name: def ? def.title : typ }),
            lang: LANG,
          },
          dragHandle(wrapper, def ? def.title : typ, defs),
          h('span', { class: 'camus-eltype' }, def ? def.title : typ),
          btn('add', t('Insert an element after it'), 'insert', {
            run: () => pickElement(list, index + 1, depthOf(container), t('Insert an element after it')),
          }),
          hasSettings ? btn('settings', t('Settings'), 'settings', { run: () => openSettings(wrapper) }) : null,
          ...patternTools(wrapper, defs, site, btn),
          btn('arrow-up', t('Move up'), 'up', {
            run: () => change({ list, op: 'move', index, to: index - 1 }),
            disabled: index === 0,
          }),
          btn('arrow-down', t('Move down'), 'down', {
            run: () => change({ list, op: 'move', index, to: index + 1 }),
            disabled: index >= siblings.length - 1,
          }),
          btn('delete', t('Delete element'), 'delete', {
            run: () =>
              dialog(
                t('Delete element'),
                t('The element “{name}” and everything in it will be removed.', { name: def ? def.title : typ }),
                [
                  { label: t('Cancel') },
                  { label: t('Delete'), danger: true, run: () => change({ list, op: 'remove', index }) },
                ],
              ),
          }),
        ),
      );
    }
    for (const slot of document.querySelectorAll('[data-camus-inherited]')) decorateInherited(slot);
    // the fields of type elements of the schema, for the names of the lists besides the page's own: its other areas,
    // and the elements in its entries and objects
    const schema = (site.schemas || {})[api.info.type];
    const areaLabel = (path) => {
      const field = !/\.columns\.\d+\.elements$/.test(path) && listField(schema, path);
      return field && path !== 'fields.elements' ? field.label || field.name : '';
    };
    for (const container of lists) {
      const path = container.getAttribute('data-camus-elements');
      const count = wrappersOf(container).length;
      const label = areaLabel(path);
      container.classList.add('camus-ellist');
      container.append(
        h(
          'div',
          { class: 'camus-eladd', lang: LANG },
          label ? h('span', { class: 'camus-eltype' }, label) : null,
          h(
            'button',
            {
              type: 'button',
              class: 'camus-btn tonal',
              'aria-haspopup': 'dialog',
              'data-act': 'add',
              onclick: () => pickElement(path, count, depthOf(container), t('Add element')),
            },
            icon('add'),
            count ? t('Element') : t('Add element'),
          ),
          container.hasAttribute('data-camus-inherits') ? inheritSwitch(container) : null,
        ),
      );
    }
    // after an insert: open the settings of the new element; after a move with the keys: the focus on its handle
    let reopen = null;
    let focus = null;
    try {
      reopen = sessionStorage.getItem(OPEN_KEY);
      focus = sessionStorage.getItem(FOCUS_KEY);
      sessionStorage.removeItem(OPEN_KEY);
      sessionStorage.removeItem(FOCUS_KEY);
    } catch {
      /* ignore */
    }
    if (reopen) {
      const wrapper = document.querySelector('[data-camus-element="' + reopen + '"]');
      if (wrapper) {
        wrapper.scrollIntoView && wrapper.scrollIntoView({ block: 'center' });
        openSettings(wrapper);
      }
    }
    if (focus) refocus(document.querySelector('[data-camus-element="' + focus + '"]'));
  }

  // ---- Inherited elements (render/area.go) -------------------------------------------------------------------------
  // A button of a toolbar: run() acts.
  const toolButton = (symbol, title, act, run) =>
    h(
      'button',
      {
        type: 'button',
        class: 'camus-iconbtn',
        'aria-label': title,
        title,
        'data-act': act,
        onclick: (e) => {
          e.preventDefault();
          e.stopPropagation();
          run();
        },
      },
      icon(symbol),
    );

  // An element the page inherits: where it comes from, hide it here (or show it again), and edit it where it belongs
  // (in the form of that page: the page above need not show the area itself).
  function decorateInherited(slot) {
    const { camusInherited: id, camusList: list, camusFromTitle: title, camusFromPath: from } = slot.dataset;
    const hidden = slot.hasAttribute('data-camus-hidden');
    const page = title || slot.dataset.camusFrom;
    slot.classList.add('camus-el', 'camus-inherited-el');
    slot.classList.toggle('camus-hidden-el', hidden);
    const origin = h(
      'a',
      {
        class: 'camus-iconbtn',
        href: '/_camus/ui/#/edit' + from,
        target: api.framed ? '_top' : null, // from the frame of the device view in the window around it
        title: t('Edit on “{page}”', { page }),
        'aria-label': t('Edit on “{page}”', { page }),
        'data-act': 'origin',
      },
      icon('open-in-new'),
    );
    slot.append(
      h(
        'div',
        {
          class: 'camus-eltools',
          role: 'toolbar',
          'aria-label': t('Inherited from “{page}”', { page }),
          lang: LANG,
        },
        h('span', { class: 'camus-eltype' }, hidden ? t('Hidden here') : t('From “{page}”', { page })),
        hidden
          ? toolButton('visibility', t('Show here again'), 'show', () => change({ list, op: 'show', id }))
          : toolButton('visibility-off', t('Hide here'), 'hide', () => change({ list, op: 'hide', id })),
        origin,
      ),
    );
  }

  // The end of an area the page inherits: take nothing from the pages above, or everything again.
  function inheritSwitch(container) {
    const path = container.getAttribute('data-camus-elements');
    const on = container.getAttribute('data-camus-inherits') === 'on';
    return h(
      'button',
      {
        type: 'button',
        class: 'camus-btn',
        'data-act': on ? 'inherit-off' : 'inherit-on',
        title: on
          ? t('Show only the elements of this page here, none from the pages above')
          : t('Show the elements of the pages above here again'),
        onclick: () => change({ list: path, op: 'inherit', inherit: !on }),
      },
      icon(on ? 'link-off' : 'link'),
      on ? t('Inherit nothing') : t('Inherit again'),
    );
  }

  // The toolbar shows while the pointer or the focus is in the element: shown at once here, so that its handle can take
  // the focus (and with it the element, see dragHandle).
  function refocus(wrapper) {
    const handle = wrapper && wrapper.querySelector(':scope > .camus-eltools [data-act=drag]');
    if (!handle) return;
    wrapper.classList.add('camus-current');
    handle.focus();
  }
  decorate();
})();
