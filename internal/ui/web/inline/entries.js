// Direct editing: the lists of entries in the page (a field "list", see schema/list.go). The theme, or the template of
// lists Camus comes with (field-list.gohtml), marks the list with Env.Field and every entry with Env.ListItem; the
// values of an entry are marked as fields of their own ("fields.members.2.role") and edited where they stand, as the
// other fields of the page are (a text typed in place, a date or a choice in the small form of values).
//
// Every entry gets a toolbar, as the content elements and the references have (see inline/elements.js and
// inline/references.js): a handle to drag it elsewhere in the list (or, clicked, to move it with the arrow keys),
// earlier, later, edit (a small form with all its fields), delete (after a question). At the end of the list "Add an
// entry" opens the same form for a new one, until there are as many as the field allows. Every change goes into the
// editor's draft at once, as the whole list, and the page reloads to show what the theme renders from it; the server
// gives a new entry its id. A list in an entry is a list of its own in the page, with toolbars of its own.
//
// In a translation the list and its entries carry no marks: which entries there are, and their order, are the
// original's; their texts are translated in place, or in the form.
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const { LANG, blank, definitionOf, dialog, flush, follow, h, icon, pickMedia, problemOf, t, toast, valueInput } = E;
  const C = window.Camus;
  const FOCUS_KEY = 'camus-focus-entry'; // after a change, the control of the entry that has the focus again
  const MAX_ENTRIES = 100; // as schema.MaxEntries
  const TEXTS = new Set(['text', 'textarea', 'blocks', 'select', 'date', 'datetime', 'number', 'url']);
  // the kinds of field of an entry the page changes with toolbars of their own, not the small form of the entry
  const IN_PAGE = new Set(['list', 'elements']);

  let listCount = 0;
  const countEntries = () => listCount; // how many lists of entries the page has

  // the entries as the page has them: Env.Field writes them into the mark (data-camus-value), so no request is needed
  function listOf(node) {
    try {
      const list = JSON.parse(node.dataset.camusValue || '[]');
      return Array.isArray(list) ? list.filter((x) => x && typeof x === 'object' && !Array.isArray(x)) : [];
    } catch {
      return [];
    }
  }
  const indexOf = (item) => Number(item.getAttribute('data-camus-item').split('.').pop());

  // A short text that tells the entries apart (as the form has it, js/entries.js): the values of its first two text
  // fields that have one; "Entry 3" where none has.
  function summaryOf(entry, fields, index) {
    const parts = [];
    for (const field of fields) {
      const value = entry[field.name];
      if (parts.length >= 2 || !TEXTS.has(field.type) || value === undefined || value === null) continue;
      const text = String(field.type === 'select' && field.labels && field.labels[value] ? field.labels[value] : value)
        .replace(/\s+/g, ' ')
        .trim();
      if (text) parts.push(text);
    }
    const text = parts.join(' · ');
    if (!text) return t('Entry {n}', { n: index + 1 });
    return text.length > 60 ? text.slice(0, 59) + '…' : text;
  }

  // The new list goes into the draft (an emptied optional one is left out, as the form does), and the page reloads to
  // show it. focus: the control of an entry that has the focus after the reload ("fields.members.2|edit-entry").
  async function send(field, path, entries, focus) {
    try {
      if (focus) sessionStorage.setItem(FOCUS_KEY, focus);
      else sessionStorage.removeItem(FOCUS_KEY);
    } catch {
      /* the focus stays where the reload puts it */
    }
    const set = [entries.length || field.required ? { path, value: entries } : { path, remove: true }];
    const reload = () => location.reload();
    if (await flush(false, reload, set)) reload();
  }

  function setupEntries(node, path) {
    listCount++;
    node.classList.add('camus-entrylist');
    definitionOf(node, path)
      .then((def) => {
        const field = def && def.fields[0];
        if (field && field.type === 'list') decorate(node, path, field, listOf(node));
        else listCount--; // without a definition there is nothing to offer: the list stays as it is
      })
      .catch(() => toast(t('No connection to the server.'), true));
  }

  // The input of a field of an entry in its small form: that of the small form of values (inline/values.js), running
  // text as lines, an image as its address with the picker of the media beside it.
  function entryInput(field, cur, id, entry) {
    if (field.type === 'blocks') return valueInput({ ...field, type: 'textarea' }, cur, id, entry);
    if (field.type !== 'image') return valueInput(field, cur, id, entry);
    const raw = typeof cur === 'string' ? cur : '';
    const input = h('input', { id, type: 'text', value: raw, placeholder: 'ref:/media/…', spellcheck: 'false' });
    const choose = h(
      'button',
      {
        type: 'button',
        class: 'camus-btn',
        onclick: async (e) => {
          e.preventDefault();
          const ref = await pickMedia();
          if (ref) input.value = ref;
          input.focus();
        },
      },
      icon('media'),
      t('Choose a media file'),
    );
    return { el: h('div', { class: 'camus-row' }, input, choose), get: () => input.value.trim(), initial: raw.trim() };
  }

  function decorate(node, path, field, entries) {
    const fields = field.fields || [];
    const label = field.label || field.name;
    const items = [...node.querySelectorAll('[data-camus-item]')].filter(
      (item) =>
        item.getAttribute('data-camus-item') === path + '.' + indexOf(item) && entries[indexOf(item)] !== undefined,
    );
    const most = Math.min(Number.isInteger(field.max) ? field.max : MAX_ENTRIES, MAX_ENTRIES);
    // the list without the entry at from, with it at to (its position afterwards)
    const moved = (from, to) => {
      const list = [...entries];
      list.splice(to, 0, list.splice(from, 1)[0]);
      return list;
    };
    const moveTo = (from, to, focus) => send(field, path, moved(from, to), focus ? path + '.' + to + '|drag' : null);
    // Side by side (cards in a row) or one above the other: what the arrows show, and where a line shows while
    // dragging.
    const sideBySide = () => {
      const [a, b] = items.map((item) => item.getBoundingClientRect());
      return !!b && Math.abs(a.top - b.top) < a.height / 2 && b.left > a.left;
    };
    const btn = ({ glyph, label: name, act, run, disabled }) =>
      h(
        'button',
        {
          type: 'button',
          class: 'camus-iconbtn' + (act === 'remove' ? ' danger' : ''),
          'aria-label': name,
          title: name,
          'data-act': act,
          disabled: disabled || null,
          onclick: (e) => {
            e.preventDefault();
            e.stopPropagation();
            run();
          },
        },
        icon(glyph),
      );

    for (const item of items) {
      const index = indexOf(item);
      const name = summaryOf(entries[index], fields, index);
      item.classList.add('camus-el', 'camus-entry-item');
      const across = sideBySide();
      const tools = h(
        'div',
        { class: 'camus-eltools', role: 'toolbar', 'aria-label': name, lang: LANG },
        handleOf(item, index, name),
        btn({
          glyph: across ? 'arrow-back' : 'arrow-up',
          label: t('Move “{name}” earlier', { name }),
          act: 'earlier',
          run: () => moveTo(index, index - 1),
          disabled: index === 0,
        }),
        btn({
          glyph: across ? 'arrow-forward' : 'arrow-down',
          label: t('Move “{name}” later', { name }),
          act: 'later',
          run: () => moveTo(index, index + 1),
          disabled: index === entries.length - 1,
        }),
        btn({ glyph: 'edit', label: t('Edit “{name}”', { name }), act: 'edit-entry', run: () => openEntry(index) }),
        btn({
          glyph: 'delete',
          label: t('Delete “{name}”', { name }),
          act: 'remove',
          run: () =>
            dialog(t('Delete entry'), t('The entry “{name}” and everything in it will be removed.', { name }), [
              { label: t('Cancel') },
              {
                label: t('Delete'),
                danger: true,
                run: () =>
                  send(
                    field,
                    path,
                    entries.filter((_, i) => i !== index),
                    null,
                  ),
              },
            ]),
        }),
      );
      // a row of a table holds cells only, a group of a description list its terms and descriptions only: the toolbar
      // goes into the last of them
      const holdsOnly = item.tagName === 'TR' || (item.tagName === 'DIV' && item.parentElement.tagName === 'DL');
      if (holdsOnly && item.lastElementChild) {
        item.lastElementChild.classList.add('camus-entry-cell');
        item.lastElementChild.append(tools);
      } else item.append(tools);
    }

    // ---- The handle: dragged, it moves the entry; clicked (or reached with Tab), the arrow keys move it.
    let dragged = null; // the index of the entry being dragged
    function handleOf(item, index, name) {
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
      handle.addEventListener('pointerdown', (e) =>
        C.drag.press(e, handle, {
          name,
          icon: icon('drag'),
          classes: { chip: 'camus-dragchip', line: 'camus-dropline', dragging: 'camus-dragging' },
          begin: () => {
            dragged = index;
            item.classList.add('camus-dragged');
          },
          spotAt,
          drop: (spot) => moveTo(index, spot.gap > index ? spot.gap - 1 : spot.gap),
          end: () => {
            item.classList.remove('camus-dragged');
            dragged = null;
          },
          // the bar of the editor at the bottom covers the page
          edges: () => {
            const bar = document.querySelector('.camus-bar');
            return { top: 0, bottom: bar && bar.offsetHeight ? bar.getBoundingClientRect().top : window.innerHeight };
          },
        }),
      );
      handle.addEventListener('focus', () => item.classList.add('camus-current'));
      handle.addEventListener('blur', () => item.classList.remove('camus-current'));
      handle.addEventListener('keydown', (e) => {
        if (dragged !== null) return;
        if (e.key === 'Escape') {
          handle.blur();
          return;
        }
        const step = { ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1 }[e.key];
        if (!step) return;
        e.preventDefault(); // the arrow keys never scroll the page from here, even where the entry cannot move
        const to = index + step;
        if (to >= 0 && to < entries.length) moveTo(index, to, true);
      });
      return handle;
    }

    // Where the dragged entry lands when it is let go at point: the gap (the position between the entries as they are
    // now, 0 before the first) before or after the entry nearest to the point, by its halves; null outside the list
    // and where it is.
    function spotAt(under, point) {
      if (dragged === null || !under || !under.closest || under.closest('.camus-entrylist') !== node) return null;
      let gap, line;
      if (sideBySide()) {
        const boxes = items.map((item) => item.getBoundingClientRect());
        const center = (b) => [b.left + b.width / 2, b.top + b.height / 2];
        const distance = (b) => Math.hypot(point.x - center(b)[0], point.y - center(b)[1]);
        const near = boxes.reduce((best, b, i) => (distance(b) < distance(boxes[best]) ? i : best), 0);
        const box = boxes[near];
        const after = point.x > center(box)[0];
        gap = near + (after ? 1 : 0);
        line = { top: box.top, left: after ? box.right + 6 : box.left - 6, width: 4, height: box.height };
      } else {
        gap = C.drag.gapAt(items, point.y);
        line = C.drag.lineAt(items, gap, node);
      }
      if (gap === dragged || gap === dragged + 1) return null;
      return { gap, label: path + ' @' + gap, line };
    }

    // ---- The small form of an entry: every field of it but the lists and the content elements in it (which the page
    // shows with toolbars of their own); index null for a new one at the end.
    function openEntry(index) {
      const entry = index === null ? {} : entries[index];
      const title =
        index === null
          ? t('New entry in “{field}”', { field: label })
          : t('Edit “{name}”', { name: summaryOf(entry, fields, index) });
      const controls = fields
        .filter((sub) => !IN_PAGE.has(sub.type))
        .map((sub, i) => {
          const id = 'camus-entry-' + i;
          const input = entryInput(sub, entry[sub.name], id, entry);
          // an object has inputs of its own for its fields: its label names the group of them (see objectInput)
          const name = [sub.label || sub.name, sub.required ? ' *' : ''];
          const row = h(
            'div',
            { class: 'camus-setrow' },
            sub.type === 'object'
              ? h('span', { class: 'camus-grouplabel', id: id + '-label' }, ...name)
              : h('label', { for: id }, ...name),
            input.el,
            sub.help ? h('small', {}, sub.help) : null,
          );
          return { field: sub, row, ...input };
        });
      const lists = fields.filter((sub) => sub.type === 'list').map((sub) => sub.label || sub.name);
      const elementLists = fields.filter((sub) => sub.type === 'elements').map((sub) => sub.label || sub.name);
      const problem = h('p', { class: 'camus-problem', role: 'alert', hidden: true });
      const overlay = h('div', { class: 'camus-overlay', lang: LANG });
      const close = () => {
        overlay.remove();
        C.dialogs.refresh();
      };
      const apply = () => {
        const msg = problemOf(controls);
        if (msg) {
          problem.textContent = msg;
          problem.hidden = false;
          return;
        }
        const changed = controls.filter((c) => JSON.stringify(c.get()) !== JSON.stringify(c.initial));
        close();
        if (!changed.length) return;
        // the entry keeps what the form does not show: its id, the lists in it, values of fields it no longer has
        const next = { ...entry };
        for (const c of changed) {
          if (blank(c.get())) delete next[c.field.name];
          else next[c.field.name] = c.get();
        }
        const at = index === null ? entries.length : index;
        const list = index === null ? [...entries, next] : entries.map((old, i) => (i === index ? next : old));
        send(field, path, list, path + '.' + at + '|edit-entry');
      };
      const form = h(
        'form',
        {
          class: 'camus-dialog camus-settings',
          role: 'dialog',
          'aria-modal': 'true',
          'aria-label': title,
          'data-entry-form': '',
          onsubmit: (e) => {
            e.preventDefault();
            apply();
          },
        },
        h('strong', {}, title),
        controls.map((c) => c.row),
        lists.length
          ? h(
              'p',
              { class: 'camus-hint' },
              t('The entries of “{lists}” are changed in the page, below this entry, or in the form.', {
                lists: lists.join(', '),
              }),
            )
          : null,
        elementLists.length
          ? h(
              'p',
              { class: 'camus-hint' },
              t('The elements of “{lists}” are changed in the page, in this entry, or in the form.', {
                lists: elementLists.join(', '),
              }),
            )
          : null,
        problem,
        h(
          'div',
          { class: 'camus-row' },
          h('button', { type: 'button', class: 'camus-btn', onclick: close }, t('Cancel')),
          h('button', { type: 'submit', class: 'camus-btn primary' }, t('Apply')),
        ),
      );
      overlay.append(form);
      follow(form, controls, entry);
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
      const first = overlay.querySelector('.camus-setrow:not([hidden]) :is(input, select, textarea)');
      if (first) first.focus();
    }

    // ---- The end of the list: add an entry
    const full = entries.length >= most;
    const add = h(
      /^(UL|OL)$/.test(node.tagName) ? 'li' : 'div',
      { class: 'camus-refadd camus-entryadd', lang: LANG },
      entries.length ? null : h('span', { class: 'camus-eltype' }, label),
      h(
        'button',
        {
          type: 'button',
          class: 'camus-btn tonal',
          'data-act': 'add-entry',
          disabled: full || null,
          title: full ? t('That is as many as there may be ({n}).', { n: most }) : null,
          onclick: (e) => {
            e.preventDefault();
            e.stopPropagation();
            openEntry(null);
          },
        },
        icon('add'),
        entries.length ? t('Add an entry') : t('Add an entry to “{field}”', { field: label }),
      ),
    );
    // beside a table or a description list, not in it: a table holds rows only, a description list its groups
    const table = /^(TABLE|TBODY|THEAD|TR)$/.test(node.tagName) ? node.closest('table') : null;
    const beside = table || (node.tagName === 'DL' ? node : null);
    if (beside) beside.after(add);
    else node.append(add);

    focusAgain(path, items);
  }

  // After a change: the control of the entry of the list under path (one of items) that had the focus has it again
  // (its toolbar shows at once: a hidden button cannot take the focus).
  function focusAgain(path, items) {
    let focus = null;
    try {
      focus = sessionStorage.getItem(FOCUS_KEY);
    } catch {
      /* ignore */
    }
    const [where, act] = (focus || '').split('|');
    // an entry of this list, not of a list in one of its entries
    const mine = !!where && where.startsWith(path + '.') && /^\d+$/.test(where.slice(path.length + 1));
    if (mine)
      try {
        sessionStorage.removeItem(FOCUS_KEY);
      } catch {
        /* ignore */
      }
    const again = mine && items.find((item) => item.getAttribute('data-camus-item') === where);
    if (again) {
      again.classList.add('camus-current');
      const control = again.querySelector('.camus-eltools [data-act="' + (act || 'drag') + '"]');
      if (control) control.focus();
    }
  }

  Object.assign(E, { countEntries, setupEntries });
})();
