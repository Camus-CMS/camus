// The navigation of a site in the form editor: the hidden model _navigation.yaml (type "navigation") holds the menu, a
// list of entries with a label and a link, and under an entry its own entries ("children"), which a theme opens as a
// submenu (Aurora as a dropdown):
//
//   type: navigation
//   fields:
//     items:
//       - {label: Start, url: "ref:/"}
//       - label: Veranstaltungen
//         url: "ref:/events"
//         children:
//           - {label: Archiv, url: "ref:/events/archiv"}
//
// The general form editor shows this as nested groups with field names and kinds of entries; this editor shows one row
// per entry instead. "+ Page …" takes the title of the chosen page as the label, a row is moved with its arrows, by
// dragging its handle, or with the arrow keys on the handle, and a row says when its link leads nowhere. Keys of an
// entry other than label, url and children stay as they are.
(function () {
  'use strict';
  const C = window.Camus;
  const { baseName, clear, h, icon, pickers, t, tn, ui } = C;

  // How deep entries may be nested: the entries and one level below them (what the shipped theme shows). Deeper entries
  // in a file are shown and can be moved up, but the editor makes none.
  const MAX_LEVELS = 2;

  const isPlain = (v) => v !== null && typeof v === 'object' && !Array.isArray(v);
  const childrenOf = (item) => (Array.isArray(item.children) ? item.children : []);
  // The levels an entry takes up with its sub-entries (1 for an entry without any).
  const height = (item) => 1 + Math.max(0, ...childrenOf(item).map(height));
  // Is b one of a's sub-entries (at any depth)?
  const contains = (a, b) => childrenOf(a).some((child) => child === b || contains(child, b));

  // Can this editor show the list? Every entry must be an object whose label and url are texts (or missing) and whose
  // children are such a list again. Anything else stays with the general editor, which shows everything as it is.
  function fits(items) {
    if (items === undefined) return true;
    return (
      Array.isArray(items) &&
      items.every(
        (item) =>
          isPlain(item) &&
          ['label', 'url'].every((k) => item[k] === undefined || item[k] === null || typeof item[k] === 'string') &&
          (item.children === undefined || item.children === null || fits(item.children)),
      )
    );
  }

  let editors = 0; // tells the suggestion lists of several editors apart

  /**
   * editor(holder, key, ctx): the editor for the list holder[key] (the "items" in the fields of the navigation).
   *   ctx must have: site (the name of the site), onChange().
   */
  function editor(holder, key, ctx) {
    const box = h('div', { class: 'nav-editor' });
    const listId = 'nav-pages-' + ++editors;
    const suggestions = h('datalist', { id: listId });
    const tree = h('div', { class: 'nav-tree' });
    // Reading never creates the list; adding an entry does.
    const top = () => (Array.isArray(holder[key]) ? holder[key] : []);
    const ensureTop = () => (Array.isArray(holder[key]) ? holder[key] : (holder[key] = []));
    const ensureChildren = (item) => (Array.isArray(item.children) ? item.children : (item.children = []));

    // The pages and media of the site, for the hints and the suggestions; until they are there, no row claims that a
    // link leads nowhere.
    let known = null;
    let hidden = new Set(); // the links into hidden parts of the site the user does not see
    const hints = []; // functions that bring the hint of a row up to date
    const urls = (list) => list.flatMap((item) => [item.url, ...urls(item.children || [])]);
    const ready = !ctx.site
      ? Promise.resolve()
      : pickers
          .load(ctx.site)
          .then(async (data) => {
            known = data;
            for (const p of data.pages.filter((pg) => !pg.record))
              suggestions.append(h('option', { value: 'ref:' + p.url }, p.title ? p.title + ' · ' + p.url : p.url));
            hidden = await pickers.unseen(
              ctx.site,
              urls(top()).filter((url) => target(url) === false),
            );
            hints.forEach((update) => update());
          })
          .catch(() => {
            /* no hints and suggestions; editing still works */
          });
    // What a link leads to: {title} for a page or medium of the site, false for a reference that leads nowhere, null
    // for anything else (an address outside the site, nothing, or not known yet).
    function target(url) {
      const m = /^ref:(\/[^\s#?]*)/.exec(url || '');
      if (!m || !known) return null;
      if (hidden.has(url)) return { title: t('A page you do not see'), page: true, unseen: true };
      const path = m[1].replace(/(.)\/+$/, '$1');
      const page = known.pages.find((p) => p.url === path);
      if (page) return { title: page.title || page.url, page: true };
      const medium = known.media.find((md) => md.path === path);
      return medium ? { title: baseName(medium.path), page: false } : false;
    }

    let dragged = null; // while an entry is dragged: {item, list, parent}
    const rows = new Map(); // entry → its controls, to put the focus back after drawing again
    const changed = () => ctx.onChange();

    // Remove an entry from its list; a submenu that becomes empty goes with it, so the file says no more than the menu
    // does.
    function take(item, list, parent) {
      list.splice(list.indexOf(item), 1);
      if (parent && !list.length && parent.item.children === list) delete parent.item.children;
    }

    // Change the structure, draw again and put the focus back on the entry (on what had it before, its handle or a
    // button).
    function act(change, item, focusOn) {
      change();
      changed();
      render();
      const r = rows.get(item);
      if (r && r[focusOn]) r[focusOn].focus();
    }

    async function choosePage() {
      const ref = await pickers.pick(ctx.site, { only: 'page' });
      if (!ref) return null;
      await ready;
      const found = target(ref);
      return { label: found ? found.title : '', url: ref };
    }

    // Add an entry: to the end of the menu, or to the end of the submenu of an entry. The label is focused (and
    // selected), ready to change.
    async function add(kind, parentItem) {
      const item = kind === 'page' ? await choosePage() : { label: '', url: '' };
      if (!item) return;
      (parentItem ? ensureChildren(parentItem) : ensureTop()).push(item);
      changed();
      render();
      const r = rows.get(item);
      if (r) {
        r.label.focus();
        r.label.select();
      }
    }

    // The row of an entry: where it stands (in list at index, on level, below parent) decides how it can move.
    function entry(item, { list, index, level, parent }) {
      const kids = childrenOf(item);
      const canIndent = index > 0 && level + height(item) <= MAX_LEVELS;
      const canOutdent = !!parent;
      const name = () => item.label || t('(no label)');

      const up = () =>
        act(
          () => {
            [list[index - 1], list[index]] = [list[index], list[index - 1]];
          },
          item,
          'handle',
        );
      const down = () =>
        act(
          () => {
            [list[index + 1], list[index]] = [list[index], list[index + 1]];
          },
          item,
          'handle',
        );
      // → makes it the last entry below the entry above it; ← puts it right after the entry it belonged to.
      const indent = () =>
        act(
          () => {
            const above = list[index - 1];
            take(item, list, parent);
            ensureChildren(above).push(item);
          },
          item,
          'handle',
        );
      const outdent = () =>
        act(
          () => {
            take(item, list, parent);
            parent.list.splice(parent.list.indexOf(parent.item) + 1, 0, item);
          },
          item,
          'handle',
        );
      const remove = async () => {
        if (
          kids.length &&
          !(await ui.confirmDialog({
            title: t('Remove entry'),
            confirmLabel: t('Remove'),
            danger: true,
            message: tn(
              kids.length,
              'The entry “{name}” and its submenu ({n} entry) will be removed from the menu.',
              'The entry “{name}” and its submenu ({n} entries) will be removed from the menu.',
              { name: name() },
            ),
          }))
        )
          return;
        take(item, list, parent);
        changed();
        render();
        const next = list[Math.min(index, list.length - 1)] || (parent && parent.item);
        const r = next && rows.get(next);
        if (r) r.handle.focus();
      };

      const hint = h('p', { class: 'nav-hint small', hidden: true });
      const label = h('input', {
        type: 'text',
        class: 'nav-label',
        value: item.label || '',
        placeholder: t('Label'),
        'aria-label': t('Label'),
      });
      const url = h('input', {
        type: 'text',
        class: 'nav-url',
        value: item.url || '',
        placeholder: t('Page or address'),
        'aria-label': t('Link of “{name}”', { name: name() }),
        list: listId,
        spellcheck: 'false',
        autocapitalize: 'none',
        autocomplete: 'off',
      });
      function updateHint() {
        const found = target(item.url);
        const text = (item.url || '').trim();
        let msg = '',
          warn = false;
        if (text && !(item.label || '').trim()) {
          msg = t('The entry needs a label: without one the link has no text.');
          warn = true;
        } else if (found === false) {
          msg = t('There is no page at this address. Publishing is refused until the link is fixed.');
          warn = true;
        } else if (found && found.unseen) msg = t('A page you do not see');
        else if (!text)
          msg = kids.length
            ? t('Without a link the entry only opens its submenu.')
            : t('Without a link the entry is not shown.');
        else if (found && found.title !== item.label)
          msg = found.page ? t('Page: {title}', { title: found.title }) : t('File: {name}', { name: found.title });
        hint.textContent = msg;
        hint.hidden = !msg;
        hint.classList.toggle('warn', warn);
        url.classList.toggle('broken', found === false);
      }
      hints.push(updateHint);
      // The buttons and the address field name the entry for a screen reader, also after its label changed.
      const relabel = () => {
        url.setAttribute('aria-label', t('Link of “{name}”', { name: name() }));
        pick.setAttribute('aria-label', t('Choose a page for “{name}”', { name: name() }));
        handle.setAttribute('aria-label', t('Move “{name}” (arrow keys)', { name: name() }));
      };
      label.addEventListener('input', () => {
        item.label = label.value;
        relabel();
        updateHint();
        changed();
      });
      // A label that is empty, the title of the old page or one this row filled in itself follows the new page; one the
      // editor wrote stays. (Typing an address passes other pages on the way: "ref:/posts" on the way to
      // "ref:/posts/hello-camus".)
      let filled = null;
      const follow = (before, after) => {
        const old = target(before);
        const found = target(after);
        const own = !(item.label || '').trim() || item.label === filled || (old && item.label === old.title);
        if (found && own) {
          item.label = label.value = filled = found.title;
          relabel();
        }
      };
      url.addEventListener('input', () => {
        const before = item.url;
        item.url = url.value.trim();
        follow(before, item.url);
        updateHint();
        changed();
      });
      const pick = h(
        'button',
        {
          type: 'button',
          class: 'btn small',
          'data-act': 'pick',
          title: t('Choose a page'),
          'aria-label': t('Choose a page for “{name}”', { name: name() }),
          onclick: async () => {
            const ref = await pickers.pick(ctx.site, { only: 'page' });
            if (!ref) return;
            await ready;
            const before = item.url;
            item.url = url.value = ref;
            follow(before, ref);
            updateHint();
            changed();
            url.focus();
          },
        },
        icon('link'),
      );

      const handle = h(
        'button',
        {
          type: 'button',
          class: 'icon nav-handle',
          draggable: 'true',
          'data-act': 'drag',
          title: t('Drag to move, or use the arrow keys'),
          'aria-label': t('Move “{name}” (arrow keys)', { name: name() }),
        },
        icon('drag'),
      );
      const moves = {
        ArrowUp: index > 0 && up,
        ArrowDown: index < list.length - 1 && down,
        [C.i18n.forward]: canIndent && indent,
        [C.i18n.backward]: canOutdent && outdent,
      };
      handle.addEventListener('keydown', (e) => {
        if (!(e.key in moves)) return;
        e.preventDefault(); // the arrow keys never scroll the page from here, even where the entry cannot move
        if (moves[e.key]) moves[e.key]();
      });
      const button = (act, symbol, title, { disabled, onclick }) =>
        h(
          'button',
          {
            type: 'button',
            class: ['icon', act === 'remove' && 'danger-text'],
            'data-act': act,
            title,
            'aria-label': title,
            disabled,
            onclick,
          },
          icon(symbol),
        );
      const actions = h(
        'span',
        { class: 'nav-actions' },
        button('up', 'arrow-up', t('Move up'), { disabled: index === 0, onclick: up }),
        button('down', 'arrow-down', t('Move down'), { disabled: index === list.length - 1, onclick: down }),
        button('outdent', 'arrow-back', t('Move out of the submenu'), { disabled: !canOutdent, onclick: outdent }),
        button(
          'indent',
          'arrow-forward',
          level + height(item) > MAX_LEVELS
            ? t('Entries cannot be nested deeper')
            : t('Put it in the submenu of the entry above'),
          { disabled: !canIndent, onclick: indent },
        ),
        button('remove', 'close', t('Remove entry'), { disabled: false, onclick: remove }),
      );
      const row = h(
        'div',
        { class: 'nav-row' },
        handle,
        label,
        h('span', { class: 'nav-target' }, url, ctx.site ? pick : null),
        actions,
      );
      rows.set(item, { handle, label, row });
      updateHint();

      // Dragging: the upper part of a row puts the entry before it, the lower part after it, the middle into its
      // submenu. An entry that has a submenu shown below it takes the dragged one as the first entry of that submenu in
      // its lower half.
      const zoneAt = (e) => {
        if (!dragged || dragged.item === item || contains(dragged.item, item)) return null;
        const box = row.getBoundingClientRect();
        const y = box.height ? (e.clientY - box.top) / box.height : 0.5;
        const beside = level + height(dragged.item) - 1 <= MAX_LEVELS;
        const inside = level + height(dragged.item) <= MAX_LEVELS;
        let zone = kids.length ? (y < 0.5 ? 'before' : 'inside') : y < 0.3 ? 'before' : y > 0.7 ? 'after' : 'inside';
        if (zone === 'inside' && !inside) zone = y < 0.5 ? 'before' : kids.length ? null : 'after';
        if (zone !== 'inside' && !beside) zone = inside ? 'inside' : null;
        return zone;
      };
      const unmark = () => row.classList.remove('drop-before', 'drop-after', 'drop-inside');
      handle.addEventListener('dragstart', (e) => {
        dragged = { item, list, parent };
        box.classList.add('dragging');
        li.classList.add('dragged');
        if (e.dataTransfer) {
          e.dataTransfer.effectAllowed = 'move';
          e.dataTransfer.setData('text/plain', item.label || item.url || ''); // Firefox starts a drag only with data
          if (e.dataTransfer.setDragImage) e.dataTransfer.setDragImage(row, 16, 16);
        }
      });
      handle.addEventListener('dragend', () => {
        dragged = null;
        box.classList.remove('dragging');
        li.classList.remove('dragged');
        box
          .querySelectorAll('.drop-before, .drop-after, .drop-inside, .drop-end')
          .forEach((el) => el.classList.remove('drop-before', 'drop-after', 'drop-inside', 'drop-end'));
      });
      row.addEventListener('dragover', (e) => {
        const zone = zoneAt(e);
        unmark();
        if (!zone) return;
        e.preventDefault();
        if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
        row.classList.add('drop-' + zone);
      });
      row.addEventListener('dragleave', (e) => {
        if (!row.contains(e.relatedTarget)) unmark();
      });
      row.addEventListener('drop', (e) => {
        const zone = zoneAt(e);
        unmark();
        if (!zone) return;
        e.preventDefault();
        const moving = dragged;
        act(
          () => {
            take(moving.item, moving.list, moving.parent);
            if (zone === 'inside') ensureChildren(item).unshift(moving.item);
            else list.splice(list.indexOf(item) + (zone === 'after' ? 1 : 0), 0, moving.item);
          },
          moving.item,
          'handle',
        );
      });

      const li = h(
        'li',
        { class: 'nav-item', 'data-level': String(level) },
        row,
        hint,
        kids.length ? drawList(kids, level + 1, { item, list }) : null,
        kids.length && level < MAX_LEVELS
          ? h(
              'div',
              { class: 'nav-sub-add' },
              ui.menu(
                t('+ Submenu entry'),
                [
                  { id: 'page', label: t('Page …'), onClick: () => add('page', item) },
                  { id: 'link', label: t('Link to another address'), onClick: () => add('link', item) },
                ],
                { id: 'add-sub' },
              ),
            )
          : null,
      );
      return li;
    }

    function drawList(list, level, parent) {
      return h(
        'ol',
        { class: 'nav-list', 'data-level': String(level) },
        list.map((item, index) => entry(item, { list, index, level, parent })),
      );
    }

    // Below the last entry: dropping there puts the dragged entry at the end of the menu (otherwise unreachable when
    // the last entry has a submenu).
    const end = h(
      'div',
      { class: 'nav-add row' },
      h(
        'button',
        {
          type: 'button',
          class: 'btn small primary',
          'data-act': 'add-page',
          disabled: !ctx.site,
          onclick: () => add('page'),
        },
        t('+ Page …'),
      ),
      h(
        'button',
        { type: 'button', class: 'btn small', 'data-act': 'add-link', onclick: () => add('link') },
        t('+ Link'),
      ),
    );
    end.addEventListener('dragover', (e) => {
      if (!dragged || height(dragged.item) > MAX_LEVELS) return;
      e.preventDefault();
      end.classList.add('drop-end');
    });
    end.addEventListener('dragleave', (e) => {
      if (!end.contains(e.relatedTarget)) end.classList.remove('drop-end');
    });
    end.addEventListener('drop', (e) => {
      end.classList.remove('drop-end');
      if (!dragged || height(dragged.item) > MAX_LEVELS) return;
      e.preventDefault();
      const moving = dragged;
      act(
        () => {
          take(moving.item, moving.list, moving.parent);
          ensureTop().push(moving.item);
        },
        moving.item,
        'handle',
      );
    });

    function render() {
      rows.clear();
      hints.length = 0;
      dragged = null;
      box.classList.remove('dragging');
      clear(tree);
      const list = top();
      if (!list.length)
        tree.append(h('p', { class: 'muted nav-empty' }, t('The menu is empty. Add the pages it should lead to.')));
      else tree.append(drawList(list, 1, null));
    }
    render();
    box.append(tree, end, suggestions);
    return box;
  }

  C.navigation = { editor, fits, MAX_LEVELS };
})();
