// Form editor for models: edits arbitrarily nested fields (text, number, yes/no,
// list, group). It changes the object it is given directly; ctx.onChange() reports every change.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, icon, pickers, t, ui } = C;

  const LONG_KEYS = new Set([
    'body',
    'text',
    'content',
    'intro',
    'description',
    'teaser',
    'summary',
    'excerpt',
    'caption',
    'subtitle',
  ]);
  const KINDS = [
    ['text', t('Text')],
    ['number', t('Number')],
    ['bool', t('Yes/No')],
    ['list', t('List')],
    ['group', t('Group')],
  ];
  const IMG_REF = /^ref:(\/\S+\.(?:png|jpe?g|gif|webp|svg))$/i;

  function kindOf(v) {
    if (v === null || v === undefined) return 'null';
    if (Array.isArray(v)) return 'list';
    const type = typeof v;
    return type === 'object' ? 'group' : type === 'boolean' ? 'bool' : type === 'number' ? 'number' : 'text';
  }
  const fresh = (kind) => ({ text: '', number: 0, bool: false, list: [], group: {} })[kind];

  function autosize(ta) {
    const lines = ta.value.split('\n').length;
    ta.rows = Math.max(3, Math.min(20, lines + 1));
  }

  // Rename keys without changing the order.
  function renameKey(obj, from, to) {
    const entries = Object.entries(obj);
    for (const k of Object.keys(obj)) delete obj[k];
    for (const [k, v] of entries) obj[k === from ? to : k] = v;
  }

  function kindSelect(extra) {
    return h(
      'select',
      { 'aria-label': t('Kind of entry') },
      KINDS.map(([v, l]) => h('option', { value: v }, l)),
      extra,
    );
  }

  // What kind of text a value is, judged by what it looks like and what its key says. The general editor has no schema
  // to ask, and a button to insert a link next to every text (a label, a date, a paragraph) is noise: only values that
  // are references get the picker.
  const ISO_DAY = /^\d{4}-\d{2}-\d{2}$/;
  const ISO_LOCAL = /^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2})(?::00)?$/;
  const REF_KEYS =
    /^(image|img|cover|logo|icon|photo|picture|thumbnail|poster|file|url|href|link|src|target|ref|media|.+_(image|img|url|link|ref|href))$/i;
  function textKind(key, value) {
    if (ISO_DAY.test(value)) return 'date';
    if (ISO_LOCAL.test(value)) return 'datetime';
    const multi = /\n/.test(value);
    if (!multi && /^ref:\//.test(value)) return 'reference';
    if (multi || value.length > 90 || LONG_KEYS.has(String(key))) return 'long';
    if (REF_KEYS.test(String(key))) return 'reference';
    if (value === '' && /^(date|day)$/i.test(String(key))) return 'date';
    return 'text';
  }

  function stringField(parent, key, ctx) {
    const value = parent[key];
    const kind = textKind(key, value);
    const aria = { 'aria-label': String(key) };
    if (kind === 'date' || kind === 'datetime') {
      // A date or a time of day: the browser's own picker. The value stays the text YAML holds (2026-10-24,
      // 2026-10-24T19:00).
      const local = kind === 'datetime' ? ISO_LOCAL.exec(value) : null;
      const input = h('input', {
        class: 'grow',
        type: kind === 'date' ? 'date' : 'datetime-local',
        value: local ? local[1] + 'T' + local[2] : value,
        ...aria,
        oninput: (e) => {
          parent[key] = e.target.value;
          ctx.onChange();
        },
      });
      return h(
        'div',
        { class: 'string-field', 'data-kind': kind },
        h('div', { class: 'row' }, C.dateField(input, { className: 'grow' })),
      );
    }
    if (kind === 'long') {
      const area = h('textarea', { class: 'grow', value: value, spellcheck: 'true', ...aria });
      area.addEventListener('input', () => {
        parent[key] = area.value;
        autosize(area);
        ctx.onChange();
      });
      autosize(area);
      return h('div', { class: 'string-field', 'data-kind': 'long' }, h('div', { class: 'row' }, area));
    }
    const control = h('input', { class: 'grow', type: 'text', value: value, ...aria });
    if (kind === 'text') {
      control.addEventListener('input', () => {
        parent[key] = control.value;
        ctx.onChange();
      });
      return h('div', { class: 'string-field', 'data-kind': 'text' }, h('div', { class: 'row' }, control));
    }
    // a reference to a page or a medium: with the picker, and a thumbnail for images
    const preview = h('div', { class: 'ref-preview' });
    const showPreview = () => {
      clear(preview);
      const match = IMG_REF.exec(parent[key] || '');
      if (match && ctx.site)
        preview.append(
          h('img', {
            class: 'thumb',
            alt: '',
            src: api.previewURL(ctx.site, match[1], /svg$/i.test(match[1]) ? '' : 'w=160'),
          }),
        );
    };
    control.addEventListener('input', () => {
      parent[key] = control.value;
      showPreview();
      ctx.onChange();
    });
    showPreview();
    const link = h(
      'button',
      {
        type: 'button',
        class: 'btn small',
        title: t('Insert a reference to a page or a media file'),
        onclick: async () => {
          const ref = await pickers.pick(ctx.site);
          if (!ref) return;
          control.value = ref;
          control.dispatchEvent(new Event('input', { bubbles: true }));
          control.focus();
        },
      },
      icon('link'),
      t('Reference'),
    );
    return h(
      'div',
      { class: 'string-field', 'data-kind': 'reference' },
      h('div', { class: 'row' }, control, ctx.site ? link : null),
      preview,
    );
  }

  function valueEditor(parent, key, ctx) {
    const value = parent[key];
    switch (kindOf(value)) {
      case 'text':
        return stringField(parent, key, ctx);
      case 'number':
        return h('input', {
          type: 'number',
          step: 'any',
          value: String(value),
          'aria-label': String(key),
          oninput: (e) => {
            const n = e.target.value === '' ? 0 : Number(e.target.value);
            parent[key] = isNaN(n) ? 0 : n;
            ctx.onChange();
          },
        });
      case 'bool':
        return h(
          'label',
          { class: 'check' },
          h('input', {
            type: 'checkbox',
            checked: value,
            'aria-label': String(key),
            onchange: (e) => {
              parent[key] = e.target.checked;
              ctx.onChange();
            },
          }),
          ' ',
          t('Yes'),
        );
      case 'list':
        return listEditor(value, ctx);
      case 'group':
        return groupEditor(value, ctx);
      default:
        return h(
          'span',
          { class: 'muted' },
          t('(empty)'),
          ' ',
          h(
            'button',
            {
              type: 'button',
              class: 'btn small',
              onclick: () => {
                parent[key] = '';
                ctx.rerender();
                ctx.onChange();
              },
            },
            t('Edit as text'),
          ),
        );
    }
  }

  function addControl(label, onAdd, withName) {
    const name = withName
      ? h('input', { type: 'text', placeholder: t('Name of the field'), 'aria-label': t('Name of the new field') })
      : null;
    const kind = kindSelect();
    const add = () => {
      if (withName && !name.value.trim()) {
        name.focus();
        return;
      }
      onAdd(name ? name.value.trim() : null, kind.value);
    };
    if (name)
      name.addEventListener('keydown', (e) => {
        if (e.key === 'Enter') {
          e.preventDefault();
          add();
        }
      });
    return h(
      'div',
      { class: 'row add-row' },
      name,
      kind,
      h('button', { type: 'button', class: 'btn small', onclick: add }, label),
    );
  }

  function groupEditor(obj, ctx) {
    const box = h('div', { class: 'group' });
    const rows = h('div', {});
    function draw() {
      clear(rows);
      for (const key of Object.keys(obj)) {
        if (ctx.exclude && ctx.exclude.has(key)) continue; // top level only: fields that were already edited elsewhere
        const kind = kindOf(obj[key]);
        const keyInput = h('input', {
          class: 'key',
          type: 'text',
          value: key,
          'aria-label': t('Field name'),
          onchange: (e) => {
            const nk = e.target.value.trim();
            if (!nk || nk === key || nk in obj) {
              e.target.value = key;
              return;
            }
            renameKey(obj, key, nk);
            ctx.onChange();
            draw();
          },
        });
        rows.append(
          h(
            'div',
            { class: ['field', kind === 'list' || kind === 'group' ? 'nested' : ''] },
            h(
              'div',
              { class: 'field-head' },
              keyInput,
              h(
                'button',
                {
                  type: 'button',
                  class: 'icon',
                  title: t('Remove field'),
                  'aria-label': t('Remove field {name}', { name: key }),
                  onclick: () => {
                    delete obj[key];
                    ctx.onChange();
                    draw();
                  },
                },
                icon('delete'),
              ),
            ),
            h('div', { class: 'field-body' }, valueEditor(obj, key, { ...ctx, exclude: undefined, rerender: draw })),
          ),
        );
      }
    }
    draw();
    box.append(
      rows,
      addControl(
        t('+ Field'),
        (name, kind) => {
          if (name in obj) {
            ui.toast(t('A field “{name}” exists already.', { name }), 'error');
            return;
          }
          obj[name] = fresh(kind);
          ctx.onChange();
          draw();
        },
        true,
      ),
    );
    return box;
  }

  function listEditor(arr, ctx) {
    const box = h('div', { class: 'list' });
    const rows = h('div', {});
    function summary(item, i) {
      if (item && typeof item === 'object') {
        const first = Object.values(item).find((x) => typeof x === 'string' && x);
        return first
          ? t('Entry {n}: {text}', { n: i + 1, text: String(first).slice(0, 40) })
          : t('Entry {n}', { n: i + 1 });
      }
      return '';
    }
    function draw() {
      clear(rows);
      arr.forEach((item, i) => {
        const kind = kindOf(item);
        const holder = { v: item }; // single values need a parent object to write back to
        const proxy = new Proxy(holder, {
          set(target, k, val) {
            target[k] = val;
            arr[i] = val;
            return true;
          },
        });
        rows.append(
          h(
            'div',
            { class: ['list-item', kind === 'group' || kind === 'list' ? 'nested' : ''] },
            h(
              'div',
              { class: 'field-head' },
              h('span', { class: 'muted' }, summary(item, i) || '#' + (i + 1)),
              h(
                'span',
                { class: 'row' },
                h(
                  'button',
                  {
                    type: 'button',
                    class: 'icon',
                    title: t('Move up'),
                    'aria-label': t('Move up'),
                    disabled: i === 0,
                    onclick: () => {
                      [arr[i - 1], arr[i]] = [arr[i], arr[i - 1]];
                      ctx.onChange();
                      draw();
                    },
                  },
                  icon('arrow-up'),
                ),
                h(
                  'button',
                  {
                    type: 'button',
                    class: 'icon',
                    title: t('Move down'),
                    'aria-label': t('Move down'),
                    disabled: i === arr.length - 1,
                    onclick: () => {
                      [arr[i + 1], arr[i]] = [arr[i], arr[i + 1]];
                      ctx.onChange();
                      draw();
                    },
                  },
                  icon('arrow-down'),
                ),
                h(
                  'button',
                  {
                    type: 'button',
                    class: 'icon',
                    title: t('Remove entry'),
                    'aria-label': t('Remove entry {n}', { n: i + 1 }),
                    onclick: () => {
                      arr.splice(i, 1);
                      ctx.onChange();
                      draw();
                    },
                  },
                  icon('delete'),
                ),
              ),
            ),
            h('div', { class: 'field-body' }, valueEditor(proxy, 'v', { ...ctx, exclude: undefined, rerender: draw })),
          ),
        );
      });
    }
    draw();
    box.append(
      rows,
      addControl(
        t('+ Entry'),
        (_, kind) => {
          arr.push(fresh(kind));
          ctx.onChange();
          draw();
        },
        false,
      ),
    );
    return box;
  }

  C.form = { groupEditor, listEditor, valueEditor, kindOf };
})();
