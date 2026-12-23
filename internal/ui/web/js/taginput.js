// The input for tags, in the forms of the editorial UI (js/tags.js) and in the small form of a value in the page
// (inline/values.js), both of which load this file: the tags in one line, separated by commas, with suggestions for the
// one being typed. A tag is a short text; tags that differ only in case are the same tag.
(function () {
  'use strict';
  const C = (window.Camus = window.Camus || {});

  const key = (tag) => String(tag).toLocaleLowerCase();
  const has = (tags, tag) => tags.some((x) => key(x) === key(tag));

  // "a, b ,, A" → ["a", "b"]: trimmed, without empty entries and without repeats that differ only in case.
  function parse(text) {
    const out = [];
    for (const raw of String(text).split(',')) {
      const tag = raw.trim();
      if (tag && !has(out, tag)) out.push(tag);
    }
    return out;
  }

  // input({h, id, value, suggestions, placeholder, label, prefix, onChange}): tags typed separated by commas, with
  // suggestions for the one being typed: those that contain it (those that begin with it first). ArrowDown/ArrowUp
  // choose one, Enter or a click takes it, Escape closes the list. ArrowDown in an empty place shows the most used
  // ones. h is the helper that makes elements, of the editor that shows the input; suggestions the tags of the site
  // with how often each is used ([{tag, pages, files, folders}]), or a promise of them; prefix goes in front of the
  // classes ("camus-" in the page, whose classes no theme style meets). onChange gets the list. The element it gives
  // has the input as field.
  let counter = 0;
  function input(opts) {
    const { h } = opts;
    const prefix = opts.prefix || '';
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
      class: prefix + 'tag-suggestions',
      role: 'listbox',
      'aria-label': C.t('Suggestions'),
      hidden: true,
    });
    let all = [];
    let shown = [];
    let active = -1;
    Promise.resolve(opts.suggestions).then((list) => {
      all = list || [];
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
      box.replaceChildren();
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
              class: prefix + 'tag-suggestion',
              'aria-selected': 'false',
              onmousedown: (e) => {
                e.preventDefault();
                take(i);
              },
            },
            suggestion.tag,
            h('small', { class: prefix + 'muted' }, ' ', used(suggestion)),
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
    const el = h('span', { class: prefix + 'tag-input' }, field, box);
    el.field = field;
    return el;
  }

  C.tagInput = { has, input, key, parse };
})();
