// Tags: the input with suggestions, the chips that show them, and the filter by them. A tag is a short text; tags that
// differ only in case are the same tag. The suggestions are the tags of the pages, files and folders of a site together
// (GET /sites/{site}/tags), so that everything gets tagged with the same words.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, icon, t } = C;

  const cache = new Map(); // site → {at, promise}
  function suggestions(site) {
    if (!site) return Promise.resolve([]);
    const hit = cache.get(site);
    if (hit && Date.now() - hit.at < 20000) return hit.promise;
    const promise = api.tags(site).catch(() => []);
    cache.set(site, { at: Date.now(), promise });
    return promise;
  }
  function forget(site) {
    cache.delete(site);
  }

  const key = (tag) => String(tag).toLocaleLowerCase();
  const has = (tags, tag) => tags.some((x) => key(x) === key(tag));
  // The tags in metadata (a page's meta, the metadata of a file or folder): the texts in "tags".
  const of = (meta) =>
    meta && Array.isArray(meta.tags) ? meta.tags.filter((x) => typeof x === 'string' && x.trim()) : [];

  // "a, b ,, A" → ["a", "b"]: trimmed, without empty entries and without repeats that differ only in case.
  function parse(text) {
    const out = [];
    for (const raw of String(text).split(',')) {
      const tag = raw.trim();
      if (tag && !has(out, tag)) out.push(tag);
    }
    return out;
  }

  // input({id, value, site, placeholder, label, onChange}): tags typed separated by commas, as before, with suggestions
  // for the one being typed: the tags of the site that contain it (those that begin with it first). ArrowDown/ArrowUp
  // choose one, Enter or a click takes it, Escape closes the list. ArrowDown in an empty place shows the most used
  // ones. onChange gets the list.
  let counter = 0;
  function input(opts) {
    const listId = (opts.id || 'tags-' + ++counter) + '-suggestions';
    const field = h('input', {
      id: opts.id,
      type: 'text',
      value: (opts.value || []).join(', '),
      placeholder: opts.placeholder,
      autocomplete: 'off',
      spellcheck: 'false',
      'aria-label': opts.label,
      role: 'combobox',
      'aria-autocomplete': 'list',
      'aria-expanded': 'false',
      'aria-controls': listId,
    });
    const box = h('ul', {
      id: listId,
      class: 'tag-suggestions',
      role: 'listbox',
      'aria-label': t('Suggestions'),
      hidden: true,
    });
    let all = [];
    let shown = [];
    let active = -1;
    suggestions(opts.site).then((list) => {
      all = list;
    });

    // the tag at the caret: from the comma before it to the comma after it
    function token() {
      const v = field.value;
      const caret = field.selectionStart == null ? v.length : field.selectionStart;
      const start = v.lastIndexOf(',', caret - 1) + 1;
      const next = v.indexOf(',', caret);
      return { start, end: next < 0 ? v.length : next, text: v.slice(start, caret).trim() };
    }
    function close() {
      box.hidden = true;
      field.setAttribute('aria-expanded', 'false');
      field.removeAttribute('aria-activedescendant');
      active = -1;
    }
    function open(evenEmpty) {
      const { text, start, end } = token();
      const v = field.value;
      const others = parse(v.slice(0, start) + ',' + v.slice(end));
      const wanted = key(text);
      if (!wanted && !evenEmpty) {
        close();
        return;
      }
      const candidates = all.filter(
        (x) => !has(others, x.tag) && key(x.tag) !== wanted && (!wanted || key(x.tag).includes(wanted)),
      );
      const used = (x) => x.pages + x.files + x.folders;
      candidates.sort(
        (a, b) =>
          (wanted ? key(b.tag).startsWith(wanted) - key(a.tag).startsWith(wanted) : 0) ||
          used(b) - used(a) ||
          (key(a.tag) < key(b.tag) ? -1 : 1),
      );
      shown = candidates.slice(0, 8);
      clear(box);
      if (!shown.length) {
        close();
        return;
      }
      shown.forEach((suggestion, i) =>
        box.append(
          h(
            'li',
            {
              id: listId + '-' + i,
              role: 'option',
              class: 'tag-suggestion',
              'aria-selected': 'false',
              onmousedown: (e) => {
                e.preventDefault();
                take(i);
              },
            },
            suggestion.tag,
            h('small', { class: 'muted' }, ' ', used(suggestion)),
          ),
        ),
      );
      box.hidden = false;
      field.setAttribute('aria-expanded', 'true');
      mark(-1);
    }
    function mark(i) {
      active = i;
      [...box.children].forEach((li, j) => li.setAttribute('aria-selected', String(j === i)));
      if (i >= 0) field.setAttribute('aria-activedescendant', listId + '-' + i);
      else field.removeAttribute('aria-activedescendant');
    }
    function take(i) {
      const { start, end } = token();
      const v = field.value;
      const before = v.slice(0, start).replace(/\s*$/, '');
      const after = v.slice(end).replace(/^,?\s*/, '');
      const text = (before ? before + ' ' : '') + shown[i].tag + ', ';
      field.value = text + after;
      field.setSelectionRange(text.length, text.length);
      close();
      changed();
    }
    function changed() {
      if (opts.onChange) opts.onChange(parse(field.value));
    }

    field.addEventListener('input', () => {
      changed();
      open(false);
    });
    field.addEventListener('blur', close);
    field.addEventListener('keydown', (e) => {
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        if (box.hidden) open(true);
        else mark(Math.min(active + 1, shown.length - 1));
      } else if (e.key === 'ArrowUp' && !box.hidden) {
        e.preventDefault();
        mark(Math.max(active - 1, 0));
      } else if (e.key === 'Enter' && !box.hidden && active >= 0) {
        e.preventDefault();
        take(active);
      } else if (e.key === 'Escape' && !box.hidden) {
        e.preventDefault();
        e.stopPropagation(); // the list closes, not the dialog around it
        close();
      }
    });
    const el = h('span', { class: 'tag-input' }, field, box);
    el.field = field;
    return el;
  }

  // chips(tags): the tags as small chips (nothing for none).
  function chips(tags) {
    return tags.length
      ? h(
          'span',
          { class: 'tags' },
          tags.map((tag) => h('span', { class: 'chip tag' }, icon('tag'), tag)),
        )
      : null;
  }

  // The filter shows the MOST tags used most often and the others after a click: a library with dozens of tags would
  // otherwise put lines of chips above its first file. Up to two more are shown at once, a button for them is no help.
  const MOST = 10;
  const FOLD_FROM = MOST + 3;

  // filter(onChange): the chips above a list that narrow it by tags. update(counts) shows the tags that occur, with how
  // often ([{tag, count}]); choosing one narrows the list, choosing several narrows it to what has all of them, and
  // “Without tags” shows what has none. test(tags) says whether something with these tags is shown. Of many tags it
  // shows the most used and every chosen one, in the order of the names, and “All n tags” shows the rest.
  function filter(onChange) {
    const el = h('div', { class: 'tag-filter', role: 'group', 'aria-label': t('Filter by tags'), hidden: true });
    const chosen = new Map(); // key → tag
    let untagged = false;
    let counts = [];
    let all = false; // every tag shown, not only the most used
    const changed = () => {
      draw();
      onChange();
    };
    // The keys of the tags shown while the filter is folded: the MOST used, of equal use the first by name.
    const mostUsed = () =>
      new Set(
        [...counts]
          .sort((a, b) => b.count - a.count || (key(a.tag) < key(b.tag) ? -1 : key(a.tag) > key(b.tag) ? 1 : 0))
          .slice(0, MOST)
          .map((x) => key(x.tag)),
      );
    // which button of the filter has the focus, to give it back to the same button drawn anew
    const focusOf = (node) =>
      node && el.contains(node) && node.tagName === 'BUTTON'
        ? { tag: node.dataset.tag, act: node.dataset.act, untagged: node.hasAttribute('data-untagged') }
        : null;
    const same = (focus) => (button) =>
      focus.tag !== undefined
        ? button.dataset.tag === focus.tag
        : focus.untagged
          ? button.hasAttribute('data-untagged')
          : !!focus.act && button.dataset.act === focus.act;
    // the chip of a tag, pressed while it is chosen
    function tagChip(tagCount) {
      const on = chosen.has(key(tagCount.tag));
      return h(
        'button',
        {
          type: 'button',
          class: ['chip', 'filter-chip', on && 'on'],
          'aria-pressed': String(on),
          'data-tag': tagCount.tag,
          onclick: () => {
            if (on) chosen.delete(key(tagCount.tag));
            else chosen.set(key(tagCount.tag), tagCount.tag);
            untagged = false;
            changed();
          },
        },
        on ? icon('check') : null,
        tagCount.tag,
        h('small', {}, ' ', tagCount.count),
      );
    }
    // the button that shows every tag, or only the most used again
    const allButton = () =>
      h(
        'button',
        {
          type: 'button',
          class: 'btn small text',
          'data-act': 'all-tags',
          'aria-expanded': String(all),
          onclick: () => {
            all = !all;
            draw();
          },
        },
        icon(all ? 'expand-less' : 'expand-more'),
        all ? t('Fewer tags') : t('All {n} tags', { n: counts.length }),
      );
    function draw() {
      const focus = focusOf(document.activeElement);
      clear(el);
      el.hidden = !counts.length && !chosen.size && !untagged;
      if (el.hidden) return;
      el.append(h('span', { class: 'tag-filter-label' }, icon('tag'), t('Tags')));
      const folds = counts.length >= FOLD_FROM;
      const shown = folds && !all ? mostUsed() : null;
      for (const tagCount of counts)
        if (!shown || shown.has(key(tagCount.tag)) || chosen.has(key(tagCount.tag))) el.append(tagChip(tagCount));
      if (folds) el.append(allButton());
      el.append(
        h(
          'button',
          {
            type: 'button',
            class: ['chip', 'filter-chip', untagged && 'on'],
            'aria-pressed': String(untagged),
            'data-untagged': '',
            onclick: () => {
              untagged = !untagged;
              chosen.clear();
              changed();
            },
          },
          untagged ? icon('check') : null,
          t('Without tags'),
        ),
      );
      if (chosen.size || untagged)
        el.append(
          h(
            'button',
            {
              type: 'button',
              class: 'btn small text',
              onclick: () => {
                chosen.clear();
                untagged = false;
                changed();
              },
            },
            t('Show all'),
          ),
        );
      if (focus) {
        const again = [...el.querySelectorAll('button')].find(same(focus));
        if (again) again.focus();
      }
    }
    return {
      el,
      update(list) {
        counts = list;
        // a tag that is gone is no longer chosen
        for (const k of [...chosen.keys()]) if (!list.some((x) => key(x.tag) === k)) chosen.delete(k);
        draw();
      },
      // no tag chosen any more, without telling the view (which draws itself)
      clear() {
        chosen.clear();
        untagged = false;
        draw();
      },
      active: () => untagged || chosen.size > 0,
      chosen: () => [...chosen.values()],
      untagged: () => untagged,
      test(tags) {
        if (untagged) return !tags.length;
        for (const k of chosen.keys()) if (!tags.some((x) => key(x) === k)) return false;
        return true;
      },
    };
  }

  // count(lists): how often each tag occurs in the given lists of tags, sorted by name ([{tag, count}]).
  function count(lists) {
    const byKey = new Map();
    for (const tags of lists) {
      for (const tag of tags) {
        const entry = byKey.get(key(tag)) || { tag, count: 0 };
        entry.count++;
        byKey.set(key(tag), entry);
      }
    }
    return [...byKey.values()].sort((a, b) => (key(a.tag) < key(b.tag) ? -1 : key(a.tag) > key(b.tag) ? 1 : 0));
  }

  C.tags = { suggestions, forget, parse, of, has, input, chips, filter, count };
})();
