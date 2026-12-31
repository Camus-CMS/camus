// Direct editing: the values a page does not show as they are stored (a choice, a date, a link, a list of references),
// changed in a small form (see inline/core.js).
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const {
    LANG,
    apiPath,
    flush,
    folderBrowser,
    h,
    icon,
    imageURL,
    info,
    isImage,
    norm,
    offerDescriptions,
    pickMedia,
    siteInfo,
    sitePages,
    siteTags,
    t,
    toast,
  } = E;

  // ---- Values (select, date, datetime, url, value, references) ------------------------------------------------------
  // What the page shows of such a field is not what is stored: "Teilzeit" for part-time, "30. November 2026" for
  // 2026-11-30, a button for a link, a list for a text with one entry per line, a text inside a sentence, "Episode 3"
  // for a number, a mark for yes. So it is not typed in the page: a click opens a small form with the input of the
  // field (from its definition), and the new value goes into the draft together with the typed text. The page then
  // reloads and shows it as the theme renders it.
  const DAY = /^\d{4}-\d{2}-\d{2}$/;
  const C = window.Camus;
  // a date says when it is empty and can be emptied (js/datefield.js), with the classes and the icon of the page
  const INLINE_DATES = { prefix: 'camus-', iconClass: 'camus-ic' };
  const LOCAL = /^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2})(?::00)?$/; // representable in an input "datetime-local"
  const LINK = /^(ref:\/\S*|https?:\/\/[^\s/?#]+\S*|mailto:\S+|tel:\S+)$/;
  let valueCount = 0;
  const countValues = () => valueCount; // how many value fields the page has

  // The definition of the field under path: in the content element around it, in the fields of the type of the page, or
  // in its metadata, also in an entry of a list of entries ("fields.members.2.role", "fields.members.2.links.0.url")
  // and in an object ("fields.office.street", "fields.members.2.address.town"). A date or time comes with the fields
  // that must not be before it (the end of an event), an image with its description: they are edited along with it.
  async function definitionOf(node, path) {
    const site = await siteInfo();
    const cut = path.lastIndexOf('.');
    const parent = path.slice(0, cut),
      name = path.slice(cut + 1);
    const schema = (site.schemas || {})[info.type];
    const el = node.closest('[data-camus-element]');
    const elementPath = el && el.getAttribute('data-camus-element');
    let list, rest;
    if (elementPath && (parent === elementPath || parent.startsWith(elementPath + '.'))) {
      list = ((site.elements || {})[el.getAttribute('data-camus-element-type')] || {}).fields;
      rest = parent.slice(elementPath.length + 1);
    } else if (parent === 'fields' || parent.startsWith('fields.')) {
      list = schema && schema.fields;
      rest = parent.slice('fields.'.length);
    } else if (parent === 'meta' || parent.startsWith('meta.')) {
      list = schema ? schema.meta : site.meta;
      rest = parent.slice('meta.'.length);
    }
    list = entryFields(list, rest);
    const field = (list || []).find((f) => f.name === name);
    if (!field) return null;
    const isTime = (f) => f.type === 'date' || f.type === 'datetime';
    return {
      parent,
      fields: [
        field,
        ...(isTime(field) ? list.filter((f) => f.not_before === name && isTime(f)) : []),
        ...(field.type === 'image' ? descriptionOf(name, list) : []),
      ],
    };
  }

  // The field among those of list that describes the image name, in a list of its own (none: an empty one): named after
  // it with "_alt" (image_alt beside image), or "alt" beside "image", as in the content elements (see altBeside in
  // model/media.go).
  function descriptionOf(name, list) {
    const names = name === 'image' ? ['image_alt', 'alt'] : [name + '_alt'];
    const found = names.map((n) => list.find((f) => f.name === n && f.type === 'text')).find(Boolean);
    return found ? [found] : [];
  }

  // The fields of the entries or the object rest leads into from the fields of list: "members.2" the fields of an entry
  // of the list members, "members.2.links.0" those of a list in it, "office" those of the object office; list itself
  // for an empty rest, null where rest leads nowhere.
  function entryFields(list, rest) {
    if (!rest) return list;
    const steps = rest.split('.');
    for (let i = 0; list && i < steps.length;) {
      const field = list.find((f) => f.name === steps[i]);
      if (field && field.type === 'object') {
        list = field.fields;
        i += 1;
        continue;
      }
      list = field && field.type === 'list' && /^\d+$/.test(steps[i + 1] || '') ? field.fields : null;
      i += 2;
    }
    return list;
  }

  // The input of a field with the stored value: what it holds now (get) and what it held at first (initial). values
  // are the other fields beside it, as the draft has them (the start a rule repeats). A placeholder of the field's own
  // (schema.FieldDef.Placeholder) is what its empty input shows.
  function valueInput(field, cur, id, values) {
    const control = kindInput(field, cur, id, values);
    if (field.placeholder && control.el.matches('input, textarea')) control.el.placeholder = field.placeholder;
    return control;
  }

  // The row of a field in a small form: its label, its input and its help. The label of a yes or no stands behind its
  // box; an object has inputs of its own for its fields, so its label names the group of them (see objectInput).
  function fieldRow(field, input, id) {
    const name = [field.label || field.name, field.required ? ' *' : ''];
    const help = field.help ? h('small', {}, field.help) : null;
    if (field.type === 'boolean')
      return h('div', { class: 'camus-setrow' }, h('label', { for: id, class: 'camus-check' }, input.el, name), help);
    const label =
      field.type === 'object'
        ? h('span', { class: 'camus-grouplabel', id: id + '-label' }, name)
        : h('label', { for: id }, name);
    return h('div', { class: 'camus-setrow' }, label, input.el, help);
  }

  // kindInput is the input of a field by its kind (see valueInput): those that read the value as it is stored, then
  // those that read it as text (RAW_INPUTS), else a line of text.
  function kindInput(field, cur, id, values) {
    if (field.type === 'references') return referencesInput(field, cur, id);
    if (field.type === 'object') return objectInput(field, cur, id);
    if (field.type === 'repeat') return ruleInput(field, cur, id, values || {});
    if (field.type === 'select' && field.multiple) return choicesInput(field, cur, id);
    if (field.type === 'tags') return tagsInput(cur, id);
    if (field.type === 'boolean') return booleanInput(cur, id);
    const raw = cur === undefined || cur === null ? '' : String(cur);
    return (RAW_INPUTS[field.type] || lineInput)(field, raw, id);
  }

  // The image of a page, large enough to describe it, with the name of its file and the button that chooses another one
  // from the media (inline/media.js). take(ref) puts one in its place.
  function imageInput(field, cur, id) {
    const initial = typeof cur === 'string' ? cur.trim() : '';
    let ref = initial;
    const picture = h('img', { alt: '' });
    const name = h('small', {});
    const label = h('span', {});
    const el = h(
      'div',
      { id, class: 'camus-imagefield', role: 'group', 'aria-label': field.label || field.name },
      picture,
      h(
        'div',
        { class: 'camus-pickrow' },
        h(
          'button',
          {
            type: 'button',
            class: 'camus-btn',
            'data-act': 'pick-image',
            onclick: async () => {
              const chosen = await pickMedia();
              if (chosen && isImage(chosen)) take(chosen);
            },
          },
          icon('media'),
          label,
        ),
        name,
      ),
    );
    function draw() {
      picture.hidden = !ref;
      if (ref) picture.setAttribute('src', imageURL(ref, 640));
      name.textContent = ref.split('/').pop() + (ref.startsWith('lib:') ? ' ' + t('(library)') : '');
      label.textContent = ref ? t('Choose another image') : t('Choose an image');
    }
    function take(chosen) {
      ref = chosen;
      draw();
      el.dispatchEvent(new Event('input', { bubbles: true })); // as typing would tell the form
    }
    draw();
    return { el, get: () => ref, initial, take };
  }

  // Below the description of an image: once another image is chosen, whether the one written still fits it.
  function descriptionNote(form, image, description) {
    const note = h(
      'small',
      { class: 'camus-note', role: 'status', hidden: true },
      t('This description was written for the image before. Does it still fit?'),
    );
    description.row.append(note);
    form.addEventListener('input', () => {
      note.hidden = image.get() === image.initial || !description.initial || description.get() !== description.initial;
    });
  }

  // A line of text: a link (with what it may be), an e-mail address or a phone number in inputs of their kind (a phone
  // shows the keyboard that fits), any other value as it is written; the browser checks the spelling of words only.
  function lineInput(field, raw, id) {
    const input = h('input', {
      id,
      type: { email: 'email', phone: 'tel' }[field.type] || 'text',
      value: raw,
      spellcheck: field.type === 'text' ? null : 'false',
      autocapitalize: field.type === 'text' ? null : 'none',
      inputmode: field.type === 'url' ? 'url' : null,
      placeholder: field.type === 'url' ? t('Link, e.g. https://… or ref:/page') : null,
    });
    return { el: input, get: () => input.value.trim(), initial: raw.trim() };
  }

  // A time of day, in the input for one; a value it cannot show stays visible as text and can be put right.
  function clockInput(field, raw, id) {
    if (raw !== '' && !CLOCK.test(raw)) return lineInput(field, raw, id);
    const input = h('input', { id, type: 'time', value: raw });
    return { el: input, get: () => input.value.trim(), initial: raw };
  }

  const CLOCK = /^([01][0-9]|2[0-3]):[0-5][0-9]$/; // a time of day the input "time" can show
  const COLOR = /^#[0-9a-fA-F]{6}$/;

  // Some of the options of a choice of several: a box to tick for each, the options ticked a list in their order.
  function choicesInput(field, cur, id) {
    const options = field.options || [];
    const chosen = Array.isArray(cur) ? cur.map(String) : [];
    const boxes = options.map((option) =>
      h('input', { type: 'checkbox', value: option, checked: chosen.includes(option) || null }),
    );
    const el = h(
      'div',
      { id, class: 'camus-choices', role: 'group', 'aria-label': field.label || field.name },
      options.map((option, i) =>
        h('label', { class: 'camus-check' }, boxes[i], ' ', (field.labels && field.labels[option]) || option),
      ),
    );
    const get = () => options.filter((option, i) => boxes[i].checked);
    return { el, get, initial: get() };
  }

  // A color: its code, typed or chosen with the color picker beside it, which follows the code; empty is none.
  function colorInput(field, raw, id) {
    const code = h('input', {
      id,
      type: 'text',
      value: raw,
      maxlength: 7,
      spellcheck: 'false',
      autocapitalize: 'none',
    });
    const picker = h('input', {
      type: 'color',
      value: COLOR.test(raw) ? raw.toLowerCase() : '#000000',
      'aria-label': t('Choose the color of “{field}”', { field: field.label || field.name }),
    });
    picker.addEventListener('input', () => {
      code.value = picker.value;
    });
    code.addEventListener('input', () => {
      if (COLOR.test(code.value.trim())) picker.value = code.value.trim().toLowerCase();
    });
    return { el: h('div', { class: 'camus-pickrow' }, code, picker), get: () => code.value.trim(), initial: raw };
  }

  // the inputs of the kinds that read the value as text (see kindInput); the functions are hoisted
  const RAW_INPUTS = {
    select: selectInput,
    date: timeInput,
    datetime: timeInput,
    time: clockInput,
    color: colorInput,
    textarea: (field, raw, id) => linesInput(raw, id),
    number: numberInput,
    range: rangeInput,
  };

  // a range: a slider between its bounds, in its steps, with its number beside it; a range not set yet is faded and
  // gives nothing until the slider is moved (as the form has it, js/schema-form.js)
  function rangeInput(field, raw, id) {
    const { least, most, step } = window.Camus.fieldRules.numberRules(field);
    let isSet = raw !== '' && Number.isFinite(Number(raw));
    const slider = h('input', {
      id,
      type: 'range',
      min: String(least),
      max: String(most),
      step: String(step),
      value: isSet ? raw : String(least),
    });
    const shown = h('output', { for: id }, isSet ? raw : '–');
    slider.classList.toggle('camus-unset', !isSet);
    slider.addEventListener('input', () => {
      isSet = true;
      shown.textContent = slider.value;
      slider.classList.remove('camus-unset');
    });
    const get = () => (isSet ? Number(slider.value) : '');
    return { el: h('div', { class: 'camus-pickrow camus-range' }, slider, shown), get, initial: get() };
  }

  // An object (schema/object.go), as a field of an entry in its small form: the inputs of its fields (but its lists
  // and its content elements, changed in the page) in a group, named by the label the form gives it (id + "-label"),
  // each shown while its condition holds among them. Its value is the mapping of those that have one, '' for none;
  // controls are its own, for problemOf to check.
  function objectInput(field, cur, id) {
    const values = cur && typeof cur === 'object' && !Array.isArray(cur) ? cur : {};
    const controls = (field.fields || [])
      .filter((sub) => sub.type !== 'list' && sub.type !== 'elements')
      .map((sub) => {
        const subId = id + '-' + sub.name;
        const input = valueInput(sub, values[sub.name], subId, values);
        return { field: sub, row: fieldRow(sub, input, subId), ...input };
      });
    const get = () => {
      const next = { ...values };
      for (const control of controls) {
        if (blank(control.get())) delete next[control.field.name];
        else next[control.field.name] = control.get();
      }
      return Object.keys(next).length ? next : '';
    };
    const el = h(
      'div',
      { class: 'camus-object', role: 'group', 'aria-labelledby': id + '-label' },
      controls.map((control) => control.row),
    );
    follow(el, controls, values);
    return { el, get, initial: get(), controls };
  }

  // a number, between the smallest and the largest the field allows; empty leaves it out
  function numberInput(field, raw, id) {
    const input = h('input', {
      id,
      type: 'number',
      value: raw,
      step: 'any',
      min: Number.isFinite(field.min) ? field.min : null,
      max: Number.isFinite(field.max) ? field.max : null,
    });
    const get = () => (input.value.trim() === '' ? '' : Number(input.value));
    return { el: input, get, initial: get() };
  }

  // The rule of a recurring event (js/repeat-rule.js, as the form has it), for the start beside it as the draft has it.
  const RULE_CLASSES = {
    box: 'camus-repeat',
    row: 'camus-pickrow',
    wrap: 'camus-pickrow camus-wrap',
    check: 'camus-check',
    btn: 'camus-btn',
    iconBtn: 'camus-iconbtn',
    icon: 'camus-ic',
    dates: INLINE_DATES,
  };
  function ruleInput(field, cur, id, values) {
    let value = cur && typeof cur === 'object' ? cur : '';
    const el = window.Camus.repeatRule({
      id,
      value,
      startText: () => String(values[field.not_before || 'start'] || ''),
      set: (v) => {
        value = v;
      },
      cls: RULE_CLASSES,
    });
    return { el, get: () => value, initial: value };
  }

  // yes or no, a box to tick
  function booleanInput(cur, id) {
    const box = h('input', { id, type: 'checkbox', checked: cur === true || null });
    return { el: box, get: () => box.checked, initial: cur === true };
  }

  // A text of several lines, without the empty lines at its end; one that ends with a line break keeps it (a block in
  // the YAML stays as it is written).
  function linesInput(raw, id) {
    const end = raw.endsWith('\n') ? '\n' : '';
    const area = h('textarea', { id, rows: 6 });
    area.value = raw.replace(/\s+$/, '');
    const get = () => {
      const text = area.value.replace(/\s+$/, '');
      return text && text + end;
    };
    return { el: area, get, initial: get() };
  }

  // Tags, separated by commas, with those of the site as suggestions, as the form has them (js/taginput.js); they go as
  // a list.
  function tagsInput(cur, id) {
    const { tagInput } = window.Camus;
    const value = Array.isArray(cur) ? cur.filter((x) => typeof x === 'string') : [];
    const el = tagInput.input({ h, id, value, suggestions: siteTags(), prefix: 'camus-' });
    const get = () => tagInput.parse(el.field.value);
    return { el, get, initial: get() };
  }

  // one of the options of the field; a value outside the options stays until another one is chosen
  function selectInput(field, raw, id) {
    const options = [...(field.options || [])];
    if (raw && !options.includes(raw)) options.unshift(raw);
    const chosen = raw || (field.required ? field.default || options[0] : '');
    const select = h(
      'select',
      { id },
      field.required ? null : h('option', { value: '' }, '–'),
      options.map((o) => h('option', { value: o, selected: o === chosen }, (field.labels && field.labels[o]) || o)),
    );
    return { el: select, get: () => select.value, initial: raw };
  }

  // A date, or a date and time with "all day" to switch between them. A value the input cannot show (seconds, a time
  // zone) stays visible as text and can be edited unchanged.
  function timeInput(field, raw, id) {
    const local = LOCAL.exec(raw);
    const odd = raw && !DAY.test(raw) && !local;
    let dayOnly = field.type === 'date' || DAY.test(raw);
    const input = h('input', {
      id,
      type: odd ? 'text' : dayOnly ? 'date' : 'datetime-local',
      value: local ? local[1] + 'T' + local[2] : raw,
      spellcheck: 'false',
    });
    const get = () => input.value.trim();
    const wrapped = C.dateField(input, INLINE_DATES);
    if (field.type === 'date' || odd) return { el: wrapped, get, initial: get() };
    const all = h('input', {
      type: 'checkbox',
      checked: dayOnly,
      onchange: () => {
        dayOnly = all.checked;
        const v = input.value;
        input.type = dayOnly ? 'date' : 'datetime-local';
        input.value = dayOnly ? v.slice(0, 10) : v ? v.slice(0, 10) + 'T00:00' : '';
        wrapped.sync();
      },
    });
    return {
      el: h(
        'div',
        { class: 'camus-pickrow camus-wrap' },
        wrapped,
        h('label', { class: 'camus-check' }, all, ' ', t('all day')),
      ),
      get,
      initial: get(),
    };
  }

  // A list of references (a field "references"), the whole of it at once ("Edit the list", see inline/references.js):
  // its pages and files in their order, each by its title or name, to move up and down and to take out; the buttons
  // below add a page (the pages of the site) or a file (of the site or the library), as the field allows (only), and no
  // more than it allows (max).
  function referencesInput(field, cur, id) {
    const refs = Array.isArray(cur) ? cur.filter((x) => typeof x === 'string') : [];
    const initial = [...refs];
    const most = Math.min(Number.isInteger(field.max) ? field.max : 100, 100);
    let pages = [];
    const list = h('ol', { class: 'camus-refs', 'aria-label': field.label || field.name });
    const hint = h('small', { hidden: true });
    const addressOf = (ref) => ref.replace(/^(ref|lib):/, '').replace(/#.*$/, '');
    const nameOf = (ref) => {
      const page = ref.startsWith('ref:') && pages.find((p) => p.url === addressOf(ref));
      if (page) return page.title || page.url;
      return /\.[A-Za-z0-9]+$/.test(addressOf(ref)) ? addressOf(ref).split('/').pop() : addressOf(ref);
    };
    const button = ({ act, glyph, label, disabled = false, onclick }) =>
      h(
        'button',
        {
          type: 'button',
          class: 'camus-iconbtn',
          'data-act': act,
          title: label,
          'aria-label': label,
          disabled,
          onclick,
        },
        icon(glyph),
      );
    // after a change the focus stays on a button of the entry (the first of acts that is enabled), or on the first
    // button that adds one
    function redraw(ref, ...acts) {
      draw();
      const item = [...list.children].find((li) => li.dataset.ref === ref);
      const target =
        acts.map((act) => item && item.querySelector('[data-act="' + act + '"]')).find((b) => b && !b.disabled) ||
        adders.find((b) => !b.disabled);
      if (target) target.focus();
    }
    function draw() {
      list.replaceChildren();
      refs.forEach((ref, i) => {
        const name = nameOf(ref);
        list.append(
          h(
            'li',
            { class: 'camus-ref', 'data-ref': ref },
            h(
              'span',
              { class: 'camus-ref-what' },
              h('strong', {}, name),
              h('small', {}, addressOf(ref), ref.startsWith('lib:') ? ' ' + t('(library)') : ''),
            ),
            button({
              act: 'up',
              glyph: 'arrow-up',
              label: t('Move “{name}” up', { name }),
              disabled: i === 0,
              onclick: () => {
                [refs[i - 1], refs[i]] = [refs[i], refs[i - 1]];
                redraw(ref, 'up', 'down');
              },
            }),
            button({
              act: 'down',
              glyph: 'arrow-down',
              label: t('Move “{name}” down', { name }),
              disabled: i === refs.length - 1,
              onclick: () => {
                [refs[i + 1], refs[i]] = [refs[i], refs[i + 1]];
                redraw(ref, 'down', 'up');
              },
            }),
            button({
              act: 'remove',
              glyph: 'delete',
              label: t('Remove “{name}”', { name }),
              onclick: () => {
                refs.splice(i, 1);
                redraw(refs[Math.min(i, refs.length - 1)], 'remove');
              },
            }),
          ),
        );
      });
      list.hidden = !refs.length;
      for (const adder of adders) adder.disabled = refs.length >= most;
      hint.textContent = Number.isInteger(field.max)
        ? refs.length >= most
          ? t('That is as many as there may be ({n}).', { n: most })
          : t('Up to {n}.', { n: most })
        : '';
      hint.hidden = !hint.textContent;
    }
    const adder = (act, glyph, label, pick) =>
      h(
        'button',
        {
          type: 'button',
          class: 'camus-btn',
          'data-act': act,
          onclick: async (e) => {
            const at = e.currentTarget;
            const ref = await pick();
            if (ref && refs.includes(ref)) toast(t('“{name}” is in the list already.', { name: nameOf(ref) }), true);
            else if (ref) {
              refs.push(ref);
              draw();
            }
            at.focus();
          },
        },
        icon(glyph),
        label,
      );
    const adders = [
      field.only === 'media' ? null : adder('add-page', 'page', t('Add a page'), () => pickPage(field.types)),
      field.only === 'page' ? null : adder('add-file', 'media', t('Add a file'), () => pickMedia(true)),
    ].filter(Boolean);
    adders[0].id = id;
    sitePages().then((loaded) => {
      pages = loaded;
      draw();
    });
    draw();
    return {
      el: h('div', { class: 'camus-refsfield' }, list, h('div', { class: 'camus-pickrow' }, adders, hint)),
      get: () => [...refs],
      initial,
    };
  }

  const LIMIT_PAGES = 200; // pages the choice shows at once: the search narrows a longer list down

  // Pages by folder: where they lie in the site, the page of a folder (index.yaml) first in it, the others by title.
  const isIndex = (page) => /\/index\.ya?ml$/.test(page.rel || '');
  const pageOrder = (a, b) =>
    Number(isIndex(b)) - Number(isIndex(a)) || window.Camus.fileTree.compareNames(a.title || a.url, b.title || b.url);

  // Our own choice of a page: the pages of the site, as a list or by folder (see folderBrowser in inline/core.js),
  // found by their title or address in every folder; with types, only the pages of these types (a field "references"
  // with types). "ref:/…", or null.
  async function pickPage(types) {
    const all = await sitePages();
    const pages = types && types.length ? all.filter((p) => types.includes(p.type)) : all;
    return new Promise((resolve) => {
      const overlay = h('div', { class: 'camus-overlay', lang: LANG });
      const done = (v) => {
        overlay.remove();
        window.Camus.dialogs.refresh();
        resolve(v);
      };
      const list = h('div', { class: 'camus-pagelist' });
      const browser = folderBrowser(list, {
        redraw: () => draw(),
        endSearch: () => {
          search.value = '';
        },
      });
      const more = h('p', { class: 'camus-more', role: 'status', hidden: true });
      let typing = null; // the search waits until the typing pauses
      const search = h('input', {
        type: 'search',
        placeholder: t('Search pages …'),
        'aria-label': t('Search pages'),
        oninput: () => {
          clearTimeout(typing);
          typing = setTimeout(draw, 120);
        },
      });
      function draw() {
        list.replaceChildren();
        const query = search.value.trim().toLowerCase();
        const inFolder = browser.show(pages, {
          key: 'pages:' + info.site,
          rootName: info.site,
          searching: !!query,
          pathOf: (page) => page.rel,
          order: pageOrder,
        });
        const shown =
          inFolder ||
          pages.filter(
            (p) => !query || (p.title || '').toLowerCase().includes(query) || p.url.toLowerCase().includes(query),
          );
        for (const page of shown.slice(0, LIMIT_PAGES))
          list.append(
            h(
              'button',
              { type: 'button', class: 'camus-pageitem', onclick: () => done('ref:' + page.url) },
              h('strong', {}, page.title || page.url),
              h('small', {}, page.url),
            ),
          );
        if (!shown.length) list.append(h('p', {}, t('No page found.')));
        // at most LIMIT_PAGES show at once
        more.hidden = shown.length <= LIMIT_PAGES;
        more.textContent = more.hidden
          ? ''
          : inFolder
            ? t('{shown} of {n} are shown: the search narrows them down.', { shown: LIMIT_PAGES, n: shown.length })
            : t('{shown} of {n} are shown: the search or a folder narrows them down.', {
                shown: LIMIT_PAGES,
                n: shown.length,
              });
      }
      overlay.append(
        h(
          'div',
          { class: 'camus-dialog wide', role: 'dialog', 'aria-modal': 'true', 'aria-label': t('Choose a page') },
          h('strong', {}, t('Choose a page')),
          h('div', { class: 'camus-pickhead' }, h('span'), browser.views),
          search,
          browser.el,
          more,
          h(
            'div',
            { class: 'camus-row' },
            h('button', { type: 'button', class: 'camus-btn', onclick: () => done(null) }, t('Cancel')),
          ),
        ),
      );
      overlay.addEventListener('mousedown', (e) => {
        if (e.target === overlay) done(null);
      });
      overlay.addEventListener('keydown', (e) => {
        if (e.key === 'Escape') done(null);
      });
      document.body.append(overlay);
      draw();
      search.focus();
    });
  }

  const blank = (v) => v === '' || (Array.isArray(v) && !v.length);
  const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);

  // What keeps the values from being written: a required field left empty, a link that is none, an end before the
  // start, a list with fewer entries than it needs.
  function problemOf(controls) {
    const label = (c) => c.field.label || c.field.name;
    const moment = (v, end) => (DAY.test(v) ? new Date(v + (end ? 'T23:59:59' : 'T00:00:00')) : new Date(v));
    // a field whose condition the values do not meet is hidden, and not checked (see follow)
    for (const control of controls.filter((c) => !(c.row && c.row.hidden))) {
      const value = control.get();
      if (blank(value)) {
        if (control.field.required) return t('“{field}” is required.', { field: label(control) });
        continue;
      }
      if (control.controls) {
        // an object: what is wrong with one of its fields
        const inner = problemOf(control.controls);
        if (inner) return t('“{field}”: {problem}', { field: label(control), problem: inner });
        continue;
      }
      if (Array.isArray(value)) {
        if (Number.isInteger(control.field.min) && value.length < control.field.min)
          return t('“{field}” needs at least {n} entries.', { field: label(control), n: control.field.min });
        continue;
      }
      if (control.field.type === 'url' && !LINK.test(value))
        return t('“{field}” must be a link: https://…, mailto:…, tel:… or ref:/…', { field: label(control) });
      const valueProblem = window.Camus.fieldRules.valueProblem(control.field, value);
      if (valueProblem) return t('“{field}”: {problem}', { field: label(control), problem: valueProblem });
      const before = control.field.not_before && controls.find((o) => o.field.name === control.field.not_before);
      if (before && before.get() && moment(value, true) < moment(before.get(), false))
        return t('“{field}” is earlier than “{other}”.', { field: label(control), other: label(before) });
    }
    return '';
  }

  // follow shows the row of each control only while the condition of its field holds (schema.FieldDef.When), with the
  // values of the controls as they are now over those beside them (others), again on every change in the form.
  function follow(form, controls, others) {
    const update = () => {
      const values = { ...others };
      for (const c of controls) values[c.field.name] = c.get();
      for (const c of controls) c.row.hidden = !window.Camus.fieldRules.shownWith(c.field, values);
    };
    form.addEventListener('input', update);
    form.addEventListener('change', update);
    update();
  }

  // Where the image a form describes and its description lie in the original of the page (in an original, in the page
  // itself): beside each other. shared: a translation shows the image of its original, and the form has the description
  // alone (the kind "image-alt", see render.Env.Field, whose mark says where the image is). null for any other form.
  function placeOfImage(node, path, controls) {
    const shared = node.dataset.camusKind === 'image-alt';
    if (!shared && !(controls[0].take && controls.length > 1)) return null;
    const image = shared ? node.dataset.camusImage || '' : path;
    const parent = image.slice(0, image.lastIndexOf('.') + 1);
    return { image, description: parent + controls[controls.length - 1].field.name, shared };
  }

  // The small form of the field under path, with the fields edited along with it (see definitionOf). chosen is an image
  // already chosen for the field, or dropped on it: the form opens with it in place of the one the page has.
  async function openValue(node, path, chosen) {
    let def, data, page;
    try {
      // what the page shows: the draft, if there is one
      const res = await fetch(apiPath() + '?draft=1', { credentials: 'same-origin' });
      if (!res.ok) throw new Error('HTTP ' + res.status);
      [def, page] = await Promise.all([definitionOf(node, path), res.json()]);
      data = page.data;
    } catch {
      toast(t('No connection to the server.'), true);
      return;
    }
    if (!def) return;
    const at = (where, from = data) => where.split('.').reduce((n, seg) => (n == null ? n : n[seg]), from);
    const controls = def.fields.map((field, i) => {
      const id = 'camus-value-' + i;
      const fieldPath = def.parent + '.' + field.name;
      const input =
        field.type === 'image'
          ? imageInput(field, at(fieldPath), id)
          : valueInput(field, at(fieldPath), id, at(def.parent));
      return { field, path: fieldPath, row: fieldRow(field, input, id), ...input };
    });
    let offers = null; // what there is to describe an image with
    const { form, show } = smallForm({
      title: t('Change “{field}”', { field: def.fields[0].label || def.fields[0].name }),
      rows: [
        node.dataset.camusKind === 'image-alt'
          ? h('p', {}, t('The image itself is changed in the original of this translation.'))
          : null,
        controls.map((c) => c.row),
      ],
      read: () => readControls(controls),
      tool: E.commentButton(node, path), // inline/comments.js, loaded after this one
      opener: node,
      stop: () => offers && offers.stop(),
    });
    follow(form, controls, at(def.parent) || {});
    const [image, described] = controls;
    if (image.take && described) descriptionNote(form, image, described);
    if (chosen) image.take(chosen);
    const place = placeOfImage(node, path, controls);
    if (place) {
      const original = page.translation && page.translation.original;
      const shared = place.shared && original ? at(place.image, original.data) : '';
      offers = offerDescriptions({
        form,
        description: controls[controls.length - 1],
        imageOf: () => (place.shared ? shared : image.get()),
        page,
        place,
      });
    }
    // an image is chosen first, and one chosen already is described
    show((!chosen && form.querySelector('[data-act="pick-image"]')) || null);
  }

  // The foot of a small form, which stays in sight while a long one scrolls: what is wrong, and the buttons.
  function formFoot(problem, close) {
    return h(
      'div',
      { class: 'camus-formfoot' },
      problem,
      h(
        'div',
        { class: 'camus-row' },
        h('button', { type: 'button', class: 'camus-btn', onclick: close }, t('Cancel')),
        h('button', { type: 'submit', class: 'camus-btn primary' }, t('Apply')),
      ),
    );
  }

  // A small form over the page: its title with a button (tool) beside it, its rows, what is wrong with them and the
  // buttons. read() is what "Apply" puts into the draft, {set} (see flush), or the {problem} that keeps it from that.
  // The focus goes back to opener; stop is called when the form closes. show(first) opens it, with the focus on first
  // or else on its first input.
  function smallForm({ title, rows, read, tool, opener, stop }) {
    const problem = h('p', { class: 'camus-problem', role: 'alert', hidden: true });
    const overlay = h('div', { class: 'camus-overlay', lang: LANG });
    const close = () => {
      if (stop) stop();
      overlay.remove();
      C.dialogs.refresh();
      opener.focus();
    };
    const apply = () => {
      const answer = read();
      if (answer.problem) {
        problem.textContent = answer.problem;
        problem.hidden = false;
        return;
      }
      close();
      if (answer.set.length) sendValues(answer.set);
    };
    const form = h(
      'form',
      {
        class: 'camus-dialog camus-settings',
        role: 'dialog',
        'aria-modal': 'true',
        'aria-label': title,
        onsubmit: (e) => {
          e.preventDefault();
          apply();
        },
      },
      tool ? h('div', { class: 'camus-formhead' }, h('strong', {}, title), tool) : h('strong', {}, title),
      rows,
      formFoot(problem, close),
    );
    overlay.append(form);
    overlay.addEventListener('mousedown', (e) => {
      if (e.target === overlay) close();
    });
    overlay.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        close();
      }
    });
    const show = (first) => {
      document.body.append(overlay);
      const target =
        first ||
        form.querySelector('.camus-setrow:not([hidden]) :is(input, select, textarea)') ||
        form.querySelector('[data-act^="add-"]:enabled') ||
        form.querySelector('[type="submit"]');
      target.focus();
    };
    return { form, close, show };
  }

  // What the controls of a small form (each with the path of its field) put into the draft: the values that changed. An
  // emptied optional field is left out, as the form does; a list goes as a list.
  function readControls(controls) {
    const problem = problemOf(controls);
    if (problem) return { problem };
    const set = controls
      .filter((c) => !same(c.get(), c.initial))
      .map((c) =>
        blank(c.get()) && !c.field.required
          ? { path: c.path, remove: true }
          : Array.isArray(c.get())
            ? { path: c.path, list: c.get() }
            : { path: c.path, value: c.get() },
      );
    return { set };
  }

  // The values go into the draft together with the typed text; the page then shows them as the theme renders them.
  async function sendValues(set) {
    const reload = () => location.reload();
    if (await flush(false, reload, set)) reload();
  }

  // What the page shows of a value, for the name of its place: its text (the entries of a list, such as tags, divided
  // by commas), or for the description of an image a translation shows as its original has it ("image-alt", see
  // render.Env.Field) the one the image carries.
  function shownText(node) {
    if (node.dataset.camusKind !== 'image-alt') {
      const entries = [...node.querySelectorAll('li')].map((entry) => norm(entry.textContent));
      return entries.length ? entries.join(', ') : norm(node.textContent);
    }
    const image = node.tagName === 'IMG' ? node : node.querySelector('img');
    return norm((image && image.getAttribute('alt')) || '');
  }

  function setupValue(node, path) {
    node.classList.add('camus-field', 'camus-value');
    node.setAttribute('role', 'button');
    node.setAttribute('tabindex', '0');
    node.setAttribute('aria-haspopup', 'dialog');
    valueCount++;
    definitionOf(node, path).then((def) => {
      if (def) {
        const field = def.fields[0].label || def.fields[0].name;
        node.setAttribute(
          'aria-label',
          shownText(node)
            ? t('Change “{field}”: {value}', { field, value: shownText(node) })
            : t('Change “{field}”', { field }),
        );
        return;
      }
      // Without a definition there is nothing to offer (no options, no kind of date): the place stays as it is.
      node.classList.remove('camus-field', 'camus-value');
      for (const a of ['role', 'tabindex', 'aria-haspopup']) node.removeAttribute(a);
      valueCount--;
    });
    const open = (e) => {
      e.preventDefault();
      e.stopPropagation();
      if (node.classList.contains('camus-value')) openValue(node, path);
    };
    node.addEventListener('click', open);
    node.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' || e.key === ' ') open(e);
    });
  }

  // ---- A date of a recurring event (Env.DateField) ------------------------------------------------------------------
  // A click on a date of the series on its page opens a small form: as planned, cancelled, or moved to another time
  // (a change of its rule, where the page has the rule as its own: not in a translation), and its note (the field of
  // the type "date-notes"). Both go into the draft, as the values do.
  const WHEN = /T\d{2}:\d{2}/;
  const dayText = (day) =>
    new Date(day + 'T12:00:00').toLocaleDateString(LANG, {
      weekday: 'short',
      day: 'numeric',
      month: 'long',
      year: 'numeric',
    });

  // What the rule of the series does with the date: as planned, cancelled, moved (with the new time). read() is the
  // rule as it is to be, null where it stays as it is; a problem says what is missing.
  function ruleControls(rule, day, startText) {
    const timed = WHEN.test(startText);
    const change = (rule.changes || []).find((c) => String(c.date || '').slice(0, 10) === day);
    const initial = !change ? 'planned' : change.cancelled ? 'cancelled' : 'moved';
    let written = change && change.to ? String(change.to).slice(0, String(change.to).includes('T') ? 16 : 10) : '';
    // a date alone takes place at the time of the start: shown with it where the start has one
    if (written && timed && DAY.test(written)) written += startText.slice(10, 16);
    else if (written && !timed) written = written.slice(0, 10);
    const to = h('input', {
      id: 'camus-date-to',
      type: timed ? 'datetime-local' : 'date',
      'data-date': 'to',
      value: written,
    });
    const newDate = C.dateField(to, INLINE_DATES);
    const toRow = h(
      'div',
      { class: 'camus-setrow', hidden: initial !== 'moved' },
      h('label', { for: 'camus-date-to' }, t('New date')),
      newDate,
    );
    const choose = (value, label) => h('option', { value, selected: initial === value }, label);
    const state = h(
      'select',
      {
        id: 'camus-date-state',
        'data-date': 'state',
        onchange: () => {
          toRow.hidden = state.value !== 'moved';
          if (state.value !== 'moved' || to.value) return;
          to.value = timed ? day + startText.slice(10, 16) : day;
          newDate.sync(); // it shows the date now, not that it is empty
        },
      },
      choose('planned', t('takes place as planned')),
      choose('cancelled', t('is cancelled')),
      choose('moved', t('moves to')),
    );
    const read = () => {
      const chosen = state.value;
      const target = to.value.trim();
      if (chosen === 'moved' && !target) return { problem: t('Say when it takes place instead.') };
      if (chosen === initial && (chosen !== 'moved' || target === written)) return { rule: null };
      const changes = (rule.changes || []).filter((c) => String(c.date || '').slice(0, 10) !== day);
      if (chosen === 'cancelled') changes.push({ date: day, cancelled: true });
      if (chosen === 'moved') changes.push({ date: day, to: target });
      changes.sort((a, b) => String(a.date).localeCompare(String(b.date)));
      const next = { ...rule };
      if (changes.length) next.changes = changes;
      else delete next.changes;
      return { rule: next };
    };
    return {
      rows: [
        h('div', { class: 'camus-setrow' }, h('label', { for: 'camus-date-state' }, t('This date')), state),
        toRow,
      ],
      read,
    };
  }

  // The note on the date (a field "date-notes"). read() is the change of the field, null where it stays as it is.
  function noteControls(field, notes, day) {
    const initial = String(notes[day] || '').trim();
    const note = h('input', {
      id: 'camus-date-note',
      type: 'text',
      'data-date': 'note',
      maxlength: 300,
      value: initial,
    });
    const read = () => {
      const text = note.value.trim();
      if (text === initial) return null;
      const next = { ...notes };
      if (text) next[day] = text;
      else delete next[day];
      const path = 'fields.' + field.name;
      return Object.keys(next).length ? { path, value: next } : { path, remove: true };
    };
    return {
      rows: [
        h(
          'div',
          { class: 'camus-setrow' },
          h('label', { for: 'camus-date-note' }, field.label || field.name),
          note,
          field.help ? h('small', {}, field.help) : null,
        ),
      ],
      read,
    };
  }

  const objectIn = (values, field) =>
    field && values[field.name] && typeof values[field.name] === 'object' ? values[field.name] : null;

  async function openDate(node) {
    const day = node.dataset.camusDate;
    let site, data;
    try {
      const res = await fetch(apiPath() + '?draft=1', { credentials: 'same-origin' });
      if (!res.ok) throw new Error('HTTP ' + res.status);
      [site, data] = await Promise.all([siteInfo(), res.json().then((r) => r.data)]);
    } catch {
      toast(t('No connection to the server.'), true);
      return;
    }
    const defs = ((site.schemas || {})[info.type] || {}).fields || [];
    const values = (data && data.fields) || {};
    const ruleField = node.hasAttribute('data-camus-rule') ? defs.find((f) => f.type === 'repeat') : null;
    const notesField = defs.find((f) => f.type === 'date-notes');
    const rule = objectIn(values, ruleField);
    const ruleParts = rule && ruleControls(rule, day, String(values[ruleField.not_before || 'start'] || ''));
    const noteParts = notesField && noteControls(notesField, objectIn(values, notesField) || {}, day);
    if (!ruleParts && !noteParts) return;

    const read = () => {
      const set = [];
      if (ruleParts) {
        const { rule: next, problem } = ruleParts.read();
        if (problem) return { problem };
        if (next) set.push({ path: 'fields.' + ruleField.name, value: next });
      }
      const noteChange = noteParts && noteParts.read();
      if (noteChange) set.push(noteChange);
      return { set };
    };
    smallForm({
      title: t('The date of {date}', { date: dayText(day) }),
      rows: [ruleParts ? ruleParts.rows : null, noteParts ? noteParts.rows : null],
      read,
      opener: node,
    }).show();
  }

  function setupDate(node) {
    node.classList.add('camus-field', 'camus-value');
    node.setAttribute('role', 'button');
    node.setAttribute('tabindex', '0');
    node.setAttribute('aria-haspopup', 'dialog');
    node.setAttribute('aria-label', t('Change this date: {value}', { value: norm(node.textContent) }));
    valueCount++;
    const open = (e) => {
      e.preventDefault();
      e.stopPropagation();
      openDate(node);
    };
    node.addEventListener('click', open);
    node.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' || e.key === ' ') open(e);
    });
  }

  Object.assign(E, {
    blank,
    countValues,
    definitionOf,
    fieldRow,
    follow,
    formFoot,
    imageInput,
    openValue,
    pickPage,
    problemOf,
    readControls,
    setupDate,
    setupValue,
    smallForm,
    valueInput,
  });
})();
