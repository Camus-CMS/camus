// Lists of entries in the form: a field of the kind "list" (see schema/list.go), whose entries each have the fields the
// type names for them (field.fields) and an id of their own, by which a translation finds them.
//
// Each entry is a card that opens to its fields (a form of its own, built by C.schemaEditor), with a handle to drag it
// (or to move it with the arrow keys; js/drag.js), buttons to move it up and down and to delete it; "Add an entry"
// puts a new one at the end, with an id the editor makes (a letter and four letters or digits, as the server makes
// them). Where the entries have short fields (a text, a number, a date, a time, a choice of one, a link, an e-mail
// address, a phone number, a color), the list can also be shown as a table, one row an entry and one column a short
// field; the other fields open beneath the row. The view chosen is
// remembered in the browser.
//
// In a translation the list shows the entries of the original, in its order, and nothing is added, moved or deleted
// there: each entry has inputs for the texts that are translated (ctx.shared.lists names them) and shows the other
// values as the original has them; an entry none of whose texts is translated yet says so. What is typed goes into
// the entry of the translation with the same id, which is made with the first text.
(function () {
  'use strict';
  const C = window.Camus;
  const { clear, drag, h, icon, t, ui } = C;

  const MAX_ENTRIES = 100; // as schema.MaxEntries
  const SHORT_KINDS = new Set([
    'text',
    'number',
    'range',
    'date',
    'datetime',
    'time',
    'select',
    'boolean',
    'url',
    'email',
    'phone',
    'color',
  ]);
  // a short field fits in a cell of a table; a choice of several, with a box for each option, does not
  const isShort = (f) => SHORT_KINDS.has(f.type) && !(f.type === 'select' && f.multiple);
  const TEXTS = new Set([
    'text',
    'textarea',
    'blocks',
    'select',
    'date',
    'datetime',
    'number',
    'url',
    'email',
    'phone',
  ]);
  const VIEW_KEY = 'camus.entries.view';

  const isEntry = (value) => !!value && typeof value === 'object' && !Array.isArray(value);
  const entriesIn = (value) => (Array.isArray(value) ? value.filter(isEntry) : []);
  const blank = (v) =>
    v === undefined || v === null || (typeof v === 'string' && !v.trim()) || (Array.isArray(v) && !v.length);

  // A new id for an entry (see schema.NewEntryID): a small letter, then four small letters or digits, none of those
  // the list has.
  function newEntryID(items) {
    const taken = new Set(items.map((entry) => entry.id));
    const letters = 'abcdefghijklmnopqrstuvwxyz';
    const alphanumerics = letters + '0123456789';
    for (;;) {
      const random = crypto.getRandomValues(new Uint8Array(5));
      let id = letters[random[0] % letters.length];
      for (const b of random.slice(1)) id += alphanumerics[b % alphanumerics.length];
      if (!taken.has(id)) return id;
    }
  }

  // A short text that tells the entries apart: the values of its first two text fields that have one; "Entry 3"
  // where none has.
  function summaryOf(entry, fields, index) {
    const clip = (s, n = 60) => {
      const text = String(s).replace(/\s+/g, ' ').trim();
      return text.length > n ? text.slice(0, n - 1) + '…' : text;
    };
    const parts = [];
    for (const field of fields) {
      const value = entry[field.name];
      if (parts.length >= 2 || !TEXTS.has(field.type) || blank(value)) continue;
      const labelOf = (option) => (field.type === 'select' && field.labels && field.labels[option]) || option;
      parts.push(Array.isArray(value) ? value.map(labelOf).join(', ') : labelOf(value));
    }
    return parts.length ? clip(parts.join(' · ')) : t('Entry {n}', { n: index + 1 });
  }

  // The view of the list this field had last (cards or table), as remembered in the browser.
  function viewOf(field) {
    try {
      const views = JSON.parse(localStorage.getItem(VIEW_KEY) || '{}');
      return views[field.name] === 'table' ? 'table' : 'cards';
    } catch {
      return 'cards';
    }
  }
  function keepView(field, view) {
    try {
      const views = JSON.parse(localStorage.getItem(VIEW_KEY) || '{}');
      if (view === 'table') views[field.name] = 'table';
      else delete views[field.name];
      localStorage.setItem(VIEW_KEY, JSON.stringify(views));
    } catch {
      /* not remembered: the browser keeps nothing */
    }
  }

  // The top of the part of the window that shows the form, below the sticky heads (as in elements.js).
  const formTop = () =>
    Math.max(
      0,
      ...[...document.querySelectorAll('.topbar, .editor-head, .editor-pane > .tabs')].map(
        (el) => el.getBoundingClientRect().bottom,
      ),
    );

  // Gives the first input of a cell its name, which the table says only by the column: the field and the entry.
  function named(control, label) {
    const input = control.matches('input, select, textarea')
      ? control
      : control.querySelector('input, select, textarea');
    if (input) input.setAttribute('aria-label', label);
    return control;
  }

  /**
   * listEditor(props): the input of a field "list" (props as schema-form.js gives them to every input: field, ctx, obj,
   * id, cur, set, refresh, watch); the label of the field has the id id + "-label". The entries are the list
   * obj[field.name], changed in place; an empty list is left out of the page. In a translation
   * (ctx.shared.lists[field.name]) it shows the entries of the original.
   */
  function listEditor(props) {
    const { field, ctx } = props;
    const own = ctx.shared && ctx.shared.lists && ctx.shared.lists[field.name];
    return own ? translatedList(props, own) : entriesList(props);
  }

  // The list of an original (or a page that is no translation): cards or a table, to add, move and delete entries.
  function entriesList({ field, ctx, obj, id, refresh }) {
    const fields = field.fields || [];
    const short = fields.filter(isShort);
    const long = fields.filter((f) => !isShort(f));
    const most = Math.min(Number.isInteger(field.max) ? field.max : MAX_ENTRIES, MAX_ENTRIES);
    let view = short.length ? viewOf(field) : 'cards';
    const opened = new Set(); // the ids of the entries whose fields are open
    // the entries, a copy: a change is written back into obj
    const items = () => entriesIn(obj[field.name]);
    // after a change of the entries: an empty list leaves the page, and the form checks the field again
    const changed = () => {
      const list = items();
      if (list.length) obj[field.name] = list;
      else delete obj[field.name];
      ctx.onChange();
      if (refresh) refresh();
    };
    const box = h('div', {
      class: 'entries-field',
      'data-entries': field.name,
      role: 'group',
      'aria-labelledby': id + '-label',
    });
    const hint = h('p', { class: 'muted small', hidden: true });
    const add = h(
      'button',
      { type: 'button', class: 'btn small', 'data-act': 'add-entry', onclick: () => addEntry() },
      icon('add'),
      t('Add an entry'),
    );
    const toggle = short.length
      ? h(
          'button',
          {
            type: 'button',
            class: 'btn small text',
            'data-act': 'entries-view',
            'aria-pressed': String(view === 'table'),
            onclick: () => {
              view = view === 'table' ? 'cards' : 'table';
              keepView(field, view);
              toggle.setAttribute('aria-pressed', String(view === 'table'));
              draw();
            },
          },
          icon('table'),
          t('Table view'),
        )
      : null;
    const holder = h('div', { class: 'entries-holder' });

    function addEntry() {
      const list = items();
      if (list.length >= most) return;
      const entry = { id: newEntryID(list) };
      for (const sub of fields) if (sub.default !== undefined) entry[sub.name] = sub.default;
      list.push(entry);
      obj[field.name] = list;
      opened.add(entry.id);
      changed();
      draw();
      const shown = holder.querySelector('[data-entry="' + entry.id + '"]');
      const first =
        shown && shown.querySelector('.entry-body input, .entry-body textarea, .entry-body select, td input');
      if (first) first.focus();
    }

    // Moves the entry at index to the position to (as it counts afterwards); the focus goes to the control of the
    // moved entry named by act (or, where it is disabled, to the first of the others that is not).
    function move(index, to, ...acts) {
      const list = items();
      const [moved] = list.splice(index, 1);
      list.splice(to, 0, moved);
      obj[field.name] = list;
      changed();
      draw();
      const shown = holder.querySelector('[data-entry="' + moved.id + '"]');
      const buttons = acts.map((act) => shown && shown.querySelector('[data-act="' + act + '"]'));
      const target = buttons.find((b) => b && !b.disabled);
      if (target) target.focus();
    }

    async function remove(index, name) {
      const confirmed = await ui.confirmDialog({
        title: t('Delete entry'),
        message: t('The entry “{name}” and everything in it will be removed.', { name }),
        confirmLabel: t('Delete'),
        danger: true,
      });
      if (!confirmed) return;
      const list = items();
      const [gone] = list.splice(index, 1);
      opened.delete(gone.id);
      obj[field.name] = list;
      changed();
      draw();
      const next = list[Math.min(index, list.length - 1)];
      const shown = next && holder.querySelector('[data-entry="' + next.id + '"] [data-act="remove-entry"]');
      (shown || (add.disabled ? null : add) || box).focus();
    }

    // The handle of an entry: dragged, it moves the entry within the list; with the focus, the arrow keys move it.
    function handleOf(index, name) {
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
      const own = () => handle.closest('[data-entry]');
      handle.addEventListener('pointerdown', (e) =>
        drag.press(e, handle, {
          name,
          icon: icon('drag'),
          classes: { chip: 'drag-chip', line: 'drop-line', dragging: 'element-dragging' },
          begin: () => own().classList.add('dragged'),
          spotAt: (under, point) => spotAt(under, point, index),
          drop: (spot) => move(index, spot.gap > index ? spot.gap - 1 : spot.gap, 'drag'),
          end: () => own() && own().classList.remove('dragged'),
          edges: () => ({ top: formTop(), bottom: window.innerHeight }),
        }),
      );
      handle.addEventListener('keydown', (e) => {
        const to = { ArrowUp: index - 1, ArrowDown: index + 1 }[e.key];
        if (to === undefined) return;
        e.preventDefault(); // the arrow keys never scroll the page from here
        if (to >= 0 && to < items().length) move(index, to, 'drag');
      });
      return handle;
    }

    // Where an entry dragged from index lands when let go at point over under: between two entries of this list (not
    // of a list in one of them), not where it is.
    function spotAt(under, point, index) {
      let list = under && under.closest && under.closest('.entries-list');
      while (list && list.closest('.entries-field') !== box)
        list = list.parentElement && list.parentElement.closest('.entries-list');
      if (!list) return null;
      const shown = [...list.children].filter((c) => c.matches('[data-entry]'));
      const gap = drag.gapAt(shown, point.y);
      if (gap === index || gap === index + 1) return null;
      return { gap, label: field.name + ' @' + gap, line: drag.lineAt(shown, gap, list) };
    }

    // the buttons of an entry: up, down, delete
    const actions = (index, name, count) =>
      h(
        'span',
        { class: 'el-actions' },
        h(
          'button',
          {
            type: 'button',
            class: 'btn small',
            'aria-label': t('Move “{name}” up', { name }),
            title: t('Move up'),
            disabled: index === 0,
            'data-act': 'up',
            onclick: () => move(index, index - 1, 'up', 'down'),
          },
          icon('arrow-up'),
        ),
        h(
          'button',
          {
            type: 'button',
            class: 'btn small',
            'aria-label': t('Move “{name}” down', { name }),
            title: t('Move down'),
            disabled: index === count - 1,
            'data-act': 'down',
            onclick: () => move(index, index + 1, 'down', 'up'),
          },
          icon('arrow-down'),
        ),
        h(
          'button',
          {
            type: 'button',
            class: 'btn small danger-text',
            'aria-label': t('Delete “{name}”', { name }),
            title: t('Delete entry'),
            'data-act': 'remove-entry',
            onclick: () => remove(index, name),
          },
          icon('delete'),
        ),
      );

    // the context of the fields of an entry: inputs of their own, and nothing of a translation of the page
    const entryContext = (entry, onChange) => ({
      ...ctx,
      idPrefix: id + '-' + entry.id + '-',
      shared: null,
      original: null,
      ai: null,
      onChange,
    });

    function card(entry, index, count) {
      const name = summaryOf(entry, fields, index);
      const open = opened.has(entry.id);
      const bodyID = id + '-' + entry.id + '-body';
      const label = h('span', { class: 'entry-summary' }, name);
      const opener = h(
        'button',
        {
          type: 'button',
          class: 'entry-toggle',
          'data-act': 'toggle-entry',
          'aria-expanded': String(open),
          'aria-controls': bodyID,
          onclick: () => {
            if (opened.has(entry.id)) opened.delete(entry.id);
            else opened.add(entry.id);
            const now = opened.has(entry.id);
            opener.setAttribute('aria-expanded', String(now));
            body.hidden = !now;
          },
        },
        icon('caret-down'),
        label,
      );
      const body = h(
        'div',
        { class: 'entry-body', id: bodyID, hidden: !open },
        C.schemaEditor(
          entry,
          { fields, groups: field.groups, title: field.label || field.name },
          entryContext(entry, () => {
            label.textContent = summaryOf(entry, fields, index);
            ctx.onChange();
          }),
        ),
      );
      return h(
        'li',
        { class: 'entry-card', 'data-entry': entry.id, 'data-index': String(index) },
        h('div', { class: 'entry-head' }, handleOf(index, name), opener, actions(index, name, count)),
        body,
      );
    }

    function row(entry, index, count) {
      const name = summaryOf(entry, fields, index);
      const inner = entryContext(entry, () => ctx.onChange());
      const cells = short.map((sub) => {
        const control = C.fieldInput(entry, sub, inner, { refresh: () => mark(), watch: null });
        return h(
          'td',
          { 'data-field': sub.name },
          h('div', { class: 'entry-cell' }, named(control, (sub.label || sub.name) + ' – ' + name)),
        );
      });
      // A field whose condition the entry does not meet leaves its cell empty (schema.FieldDef.When); a required one
      // that is empty, and a text against its length and pattern, are marked. The other fields below the row follow.
      const mark = () => {
        short.forEach((sub, i) => {
          const shown = C.fieldRules.shownWith(sub, entry);
          cells[i].firstElementChild.hidden = !shown;
          const input = cells[i].querySelector('input, select, textarea');
          const wrong = (sub.required && blank(entry[sub.name])) || !!C.fieldRules.valueProblem(sub, entry[sub.name]);
          if (input) input.setAttribute('aria-invalid', String(shown && wrong));
        });
        if (below && below.refresh) below.refresh();
      };
      const open = opened.has(entry.id);
      const moreID = id + '-' + entry.id + '-more';
      const more = long.length
        ? h(
            'button',
            {
              type: 'button',
              class: 'btn small',
              'data-act': 'toggle-entry',
              'aria-expanded': String(open),
              'aria-controls': moreID,
              'aria-label': t('More fields of “{name}”', { name }),
              title: t('More fields'),
              onclick: () => {
                if (opened.has(entry.id)) opened.delete(entry.id);
                else opened.add(entry.id);
                more.setAttribute('aria-expanded', String(opened.has(entry.id)));
                detail.hidden = !opened.has(entry.id);
              },
            },
            icon('caret-down'),
          )
        : null;
      const below = long.length ? C.schemaEditor(entry, { fields: long }, inner) : null;
      const detail = long.length
        ? h(
            'tr',
            { class: 'entry-more', id: moreID, hidden: !open },
            h('td', { colspan: String(short.length + 2) }, below),
          )
        : null;
      mark();
      const main = h(
        'tr',
        { class: 'entry-row', 'data-entry': entry.id, 'data-index': String(index) },
        h('td', { class: 'entry-grip' }, handleOf(index, name)),
        cells,
        h('td', { class: 'entry-acts' }, more, actions(index, name, count)),
      );
      return detail ? [main, detail] : [main];
    }

    function draw() {
      const list = items();
      clear(holder);
      if (!list.length) holder.append(h('p', { class: 'muted entries-empty' }, t('No entries yet.')));
      else if (view === 'table') {
        holder.append(
          h(
            'div',
            { class: 'entries-scroll' },
            h(
              'table',
              { class: 'entries-table' },
              h(
                'thead',
                {},
                h(
                  'tr',
                  {},
                  h('th', { scope: 'col' }, h('span', { class: 'visually-hidden' }, t('Move'))),
                  short.map((sub) =>
                    h(
                      'th',
                      { scope: 'col' },
                      sub.label || sub.name,
                      sub.required ? h('span', { class: 'req', title: t('Required field') }, ' *') : null,
                    ),
                  ),
                  h('th', { scope: 'col' }, h('span', { class: 'visually-hidden' }, t('Actions'))),
                ),
              ),
              h(
                'tbody',
                { class: 'entries-list' },
                list.flatMap((entry, i) => row(entry, i, list.length)),
              ),
            ),
          ),
        );
      } else
        holder.append(
          h(
            'ol',
            { class: 'entries-list', 'aria-label': field.label || field.name },
            list.map((entry, i) => card(entry, i, list.length)),
          ),
        );
      add.disabled = list.length >= most;
      const few = Number.isInteger(field.min) && list.length > 0 && list.length < field.min;
      hint.textContent =
        list.length >= most
          ? t('That is as many as there may be ({n}).', { n: most })
          : [
              few ? t('At least {n}.', { n: field.min }) : '',
              Number.isInteger(field.max) ? t('Up to {n}.', { n: most }) : '',
            ]
              .filter(Boolean)
              .join(' ');
      hint.hidden = !hint.textContent;
    }
    draw();
    box.append(holder, h('div', { class: 'row wrap entries-foot' }, add, toggle, hint));
    return box;
  }

  // The list of a translation: the entries of the original (ctx.shared.values), each with inputs for its texts (own:
  // the fields the translation has of its own, and the lists in it that it translates) and the other values as the
  // original has them.
  function translatedList({ field, ctx, obj, id }, own) {
    const fields = (field.fields || []).map((sub) => ({ ...sub, required: false })); // the original has them all
    const ownNames = new Set([...(own.own || []), ...Object.keys(own.lists || {})]);
    const originals = entriesIn(ctx.shared.values[field.name]);
    const before = ctx.original && ctx.original.before ? entriesIn(ctx.original.before[field.name]) : null;
    const lang = ctx.shared.lang;
    const theirs = () => entriesIn(obj[field.name]);
    const box = h('div', {
      class: 'entries-field translated',
      'data-entries': field.name,
      role: 'group',
      'aria-labelledby': id + '-label',
    });
    if (!originals.length) {
      box.append(h('p', { class: 'muted entries-empty' }, t('The original has no entries.')));
      return box;
    }
    // Whether the translation has a text of its own in an entry where the original has one to translate.
    const translated = (mine, original) =>
      !fields.some((sub) => (own.own || []).includes(sub.name) && !blank(original[sub.name])) ||
      (own.own || []).some((name) => !blank(mine[name]));
    const list = h('ol', { class: 'entries-list', 'aria-label': field.label || field.name });
    originals.forEach((original, index) => {
      const found = theirs().find((entry) => entry.id === original.id);
      const mine = found || { id: original.id };
      // the entry of the translation, in the order of the original; one without a text of its own leaves it
      const keep = () => {
        const kept = new Map(theirs().map((entry) => [entry.id, entry]));
        kept.set(mine.id, mine);
        const order = originals.map((entry) => entry.id);
        const next = [
          ...order.map((entryID) => kept.get(entryID)).filter(Boolean),
          ...[...kept.values()].filter((entry) => !order.includes(entry.id)), // of entries the original no longer has
        ].filter((entry) => Object.keys(entry).some((key) => key !== 'id' && !blank(entry[key])));
        if (next.length) obj[field.name] = next;
        else delete obj[field.name];
      };
      const name = summaryOf({ ...original, ...mine }, fields, index);
      const badge = h('span', { class: 'entry-badge', 'data-untranslated': '' }, t('Not translated yet'));
      const update = () => (badge.hidden = translated(mine, original));
      const then = before && before.find((entry) => entry.id === original.id);
      const shared = fields.filter((sub) => !ownNames.has(sub.name)).map((sub) => sub.name);
      const editor = C.schemaEditor(
        mine,
        { fields, groups: field.groups, title: field.label || field.name },
        {
          ...ctx,
          idPrefix: id + '-' + original.id + '-',
          ai: null,
          shared: { names: new Set(shared), values: original, lang, link: ctx.shared.link, lists: own.lists || {} },
          original: { values: original, lang, before: before ? then || {} : null },
          onChange: () => {
            keep();
            update();
            ctx.onChange();
          },
        },
      );
      update();
      list.append(
        h(
          'li',
          { class: 'entry-card', 'data-entry': original.id, 'data-index': String(index) },
          h('div', { class: 'entry-head' }, h('strong', { class: 'entry-summary' }, name), badge),
          h('div', { class: 'entry-body' }, editor),
        ),
      );
    });
    box.append(
      list,
      h(
        'p',
        { class: 'muted small' },
        t('Which entries there are, and their order, come from the original ({lang}).', {
          lang,
        }),
      ),
    );
    return box;
  }

  // The entries of a list as a form shows them without inputs (a list a translation shares with its original).
  function shownList(field, value) {
    const list = entriesIn(value);
    if (!list.length) return h('p', { class: 'shared-value' }, '–');
    return h(
      'ol',
      { class: 'shared-value entries-shown' },
      list.map((entry, i) => h('li', {}, summaryOf(entry, field.fields || [], i))),
    );
  }

  C.entries = { editor: listEditor, shown: shownList, summaryOf, newEntryID };
})();
