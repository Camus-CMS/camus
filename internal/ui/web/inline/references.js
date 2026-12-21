// Direct editing: the lists of references in the page (a field "references": the theme marks the list with Env.Field
// and every entry with Env.ListItem), edited as the content elements are (see inline/elements.js). Every entry gets a
// toolbar: a handle to drag it elsewhere in the list (or, clicked, to move it with the arrow keys), earlier, later,
// take it out. At the end of the list buttons add a page or a file (as the field allows, until there are as many as it
// allows) and open the whole list in the small form of the values (see inline/values.js). Every change goes into the
// editor's draft at once, and the page reloads to show what the theme renders from it.
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const { LANG, definitionOf, flush, h, icon, openValue, pickMedia, pickPage, sitePages, t, toast, unseenRefs } = E;
  const C = window.Camus;
  const FOCUS_KEY = 'camus-focus-item'; // after a move with the keys the handle of the entry has the focus again

  let listCount = 0;
  const countReferences = () => listCount; // how many lists the page has

  // the list as the page has it: Env.Field writes it into the mark (data-camus-value), so no request is needed
  function listOf(node) {
    try {
      const list = JSON.parse(node.dataset.camusValue || '[]');
      return Array.isArray(list) ? list.filter((x) => typeof x === 'string') : [];
    } catch {
      return [];
    }
  }
  const indexOf = (item) => Number(item.getAttribute('data-camus-item').split('.').pop());

  // The new list goes into the draft (an emptied optional one is left out, as the form does), and the page reloads to
  // show it. focus: the entry whose handle has the focus after the reload.
  async function send(field, path, refs, focus) {
    try {
      if (focus) sessionStorage.setItem(FOCUS_KEY, focus);
      else sessionStorage.removeItem(FOCUS_KEY);
    } catch {
      /* the focus stays where the reload puts it */
    }
    const set = [refs.length || field.required ? { path, list: refs } : { path, remove: true }];
    const reload = () => location.reload();
    if (await flush(false, reload, set)) reload();
  }

  function setupReferences(node, path) {
    listCount++;
    node.classList.add('camus-reflist');
    Promise.all([definitionOf(node, path), sitePages(), unseenRefs(listOf(node))])
      .then(([def, pages, unseen]) => {
        if (def) decorate(node, path, { field: def.fields[0], refs: listOf(node), pages, unseen });
        else listCount--; // without a definition there is nothing to offer: the list stays as it is
      })
      .catch(() => toast(t('No connection to the server.'), true));
  }

  // entryTag: what holds the buttons at the end of a list of the page: an entry of it in a list (<ul>, <ol>), which
  // holds nothing else, else a box.
  const entryTag = (node) => (/^(UL|OL)$/.test(node.tagName) ? 'li' : 'div');

  function decorate(node, path, { field, refs, pages, unseen }) {
    const items = [...node.querySelectorAll('[data-camus-item]')].filter(
      (item) =>
        item.getAttribute('data-camus-item') === path + '.' + indexOf(item) && refs[indexOf(item)] !== undefined,
    );
    const most = Math.min(Number.isInteger(field.max) ? field.max : 100, 100);
    const addressOf = (ref) => ref.replace(/^(ref|lib):/, '').replace(/#.*$/, '');
    const pageOf = (ref) => ref.startsWith('ref:') && pages.find((p) => p.url === addressOf(ref));
    const nameOf = (ref) => {
      const page = pageOf(ref);
      if (page) return page.title || page.url;
      return /\.[A-Za-z0-9]+$/.test(addressOf(ref)) ? addressOf(ref).split('/').pop() : addressOf(ref);
    };
    // the list without the entry at from, with it at to (its position afterwards)
    const moved = (from, to) => {
      const list = [...refs];
      list.splice(to, 0, list.splice(from, 1)[0]);
      return list;
    };
    const moveTo = (from, to, focus) => send(field, path, moved(from, to), focus ? path + '.' + to : null);
    // Side by side (cards in a row) or one above the other: what the arrows show, and where a line shows while
    // dragging.
    const sideBySide = () => {
      const [a, b] = items.map((item) => item.getBoundingClientRect());
      return !!b && Math.abs(a.top - b.top) < a.height / 2 && b.left > a.left;
    };

    for (const item of items) {
      const index = indexOf(item);
      const ref = refs[index];
      const name = nameOf(ref);
      item.classList.add('camus-el', 'camus-ref-item');
      // a reference that leads nowhere shows nothing of its own: the editor says what is missing in its place, or that
      // it leads into a hidden part of the site the user does not see
      if (!item.textContent.trim() && !item.querySelector('img'))
        item.append(
          h(
            'div',
            { class: 'camus-refmissing' + (unseen.has(ref) ? ' camus-refunseen' : ''), lang: LANG },
            h('strong', {}, addressOf(ref)),
            h(
              'span',
              {},
              unseen.has(ref)
                ? t('A page you do not see')
                : ref.startsWith('ref:') && !/\.[A-Za-z0-9]+$/.test(addressOf(ref))
                  ? t('There is no page at this address. Publishing is refused until the link is fixed.')
                  : t('There is no file at this address. Publishing is refused until the link is fixed.'),
            ),
          ),
        );
      const across = sideBySide();
      const btn = ({ glyph, label, act, run, disabled }) =>
        h(
          'button',
          {
            type: 'button',
            class: 'camus-iconbtn' + (act === 'remove' ? ' danger' : ''),
            'aria-label': label,
            title: label,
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
      item.append(
        h(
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
            disabled: index === refs.length - 1,
          }),
          btn({
            glyph: 'delete',
            label: t('Remove “{name}”', { name }),
            act: 'remove',
            run: () =>
              send(
                field,
                path,
                refs.filter((_, i) => i !== index),
                null,
              ),
          }),
        ),
      );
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
        if (to >= 0 && to < refs.length) moveTo(index, to, true);
      });
      return handle;
    }

    // Where the dragged entry lands when it is let go at point: the gap (the position between the entries as they are
    // now, 0 before the first) before or after the entry nearest to the point, by its halves; null outside the list
    // and where it is.
    function spotAt(under, point) {
      if (dragged === null || !under || !under.closest || under.closest('.camus-reflist') !== node) return null;
      let gap, line;
      if (sideBySide()) {
        const boxes = items.map((item) => item.getBoundingClientRect());
        const center = (b) => [b.left + b.width / 2, b.top + b.height / 2];
        const near = boxes.reduce(
          (best, b, i) =>
            Math.hypot(point.x - center(b)[0], point.y - center(b)[1]) <
            Math.hypot(point.x - center(boxes[best])[0], point.y - center(boxes[best])[1])
              ? i
              : best,
          0,
        );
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

    // ---- The end of the list: add a page or a file, or open the whole list in the form
    const full = refs.length >= most;
    const adder = (act, label, pick) =>
      h(
        'button',
        {
          type: 'button',
          class: 'camus-btn tonal',
          'data-act': act,
          disabled: full || null,
          title: full ? t('That is as many as there may be ({n}).', { n: most }) : null,
          onclick: async (e) => {
            e.preventDefault();
            e.stopPropagation();
            const ref = await pick();
            if (!ref) return;
            if (refs.includes(ref)) toast(t('“{name}” is in the list already.', { name: nameOf(ref) }), true);
            else send(field, path, [...refs, ref], null);
          },
        },
        icon('add'),
        label,
      );
    node.append(
      h(
        entryTag(node),
        { class: 'camus-refadd', lang: LANG },
        refs.length ? null : h('span', { class: 'camus-eltype' }, field.label || field.name),
        field.only === 'media' ? null : adder('add-page', t('Add a page'), () => pickPage(field.types)),
        field.only === 'page' ? null : adder('add-file', t('Add a file'), () => pickMedia(true)),
        h(
          'button',
          {
            type: 'button',
            class: 'camus-btn',
            'data-act': 'edit-list',
            onclick: (e) => {
              e.preventDefault();
              e.stopPropagation();
              openValue(node, path);
            },
          },
          icon('edit'),
          t('Edit the list'),
        ),
      ),
    );

    // after a move with the keys: the handle of the entry has the focus again
    let focus = null;
    try {
      focus = sessionStorage.getItem(FOCUS_KEY);
      if (focus && focus.startsWith(path + '.')) sessionStorage.removeItem(FOCUS_KEY);
    } catch {
      /* ignore */
    }
    // (its toolbar shows at once: a hidden handle cannot take the focus)
    const again = focus && items.find((item) => item.getAttribute('data-camus-item') === focus);
    if (again) {
      again.classList.add('camus-current');
      again.querySelector('.camus-eltools [data-act=drag]').focus();
    }
  }

  Object.assign(E, { countReferences, setupReferences });
})();
