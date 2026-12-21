// If the theme describes the fields of a page type (theme.yaml → types), every field gets a fitting
// input: date/time, link, choice, number, yes/no, image. Fields outside the schema stay reachable
// in the general editor.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, baseName, clear, elements, fieldRules, h, icon, pickers, t, tags, tn, ui } = C;
  const { lengthOf, shownWith, valueProblem } = fieldRules;

  const LOCAL = /^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2})(?::00)?$/; // representable in the field "datetime-local"
  const DATE = /^\d{4}-\d{2}-\d{2}$/;
  const CLOCK = /^([01][0-9]|2[0-3]):[0-5][0-9]$/; // a time of day the field "time" can show

  const isMapping = (v) => !!v && typeof v === 'object' && !Array.isArray(v);
  // empty: no value, a blank text, an empty list, an object none of whose fields has a value
  const isEmpty = (v) =>
    v === undefined ||
    v === null ||
    (typeof v === 'string' && v.trim() === '') ||
    (Array.isArray(v) && !v.length) ||
    (isMapping(v) && Object.values(v).every(isEmpty));
  const toDate = (s) => (isEmpty(s) ? null : DATE.test(s) ? new Date(s + 'T23:59:59') : new Date(s));

  // The input of a field of obj, by the type of the field. A change goes into obj, then ctx.onChange() and refresh()
  // (the problems of the fields) run.
  // hooks: refresh checks the form again after a change; watch calls a function whenever a field of the form changed.
  // C.fieldInput is the same, for the cells of a table of entries (js/entries.js).
  function widget(obj, field, ctx, { refresh, watch }) {
    const props = {
      field,
      ctx,
      obj,
      watch,
      refresh,
      id: (ctx.idPrefix || '') + 'sf-' + field.name, // unique even when several elements show the same field names
      cur: obj[field.name],
      set: (v) => {
        if ((v === '' || v === undefined) && !field.required)
          delete obj[field.name]; // an empty optional field = leave the field out
        else obj[field.name] = v;
        ctx.onChange();
        refresh();
      },
    };
    const el = (WIDGETS[field.type] || textInput)(props);
    // what the empty input shows (schema.FieldDef.Placeholder): the input itself, or the one of the id in it
    const input =
      field.placeholder && (el.matches('input, textarea') ? el : el.querySelector('[id="' + props.id + '"]'));
    if (input) input.placeholder = field.placeholder;
    return el;
  }

  const asText = (cur) => (cur === undefined ? '' : String(cur));

  const WIDGETS = {
    text: (props) => (props.field.suggest ? suggestedInput(props) : textInput(props)),
    boolean: ({ field, ctx, obj, id, cur, refresh }) => {
      // a yes or no can be the condition of other fields (schema.FieldDef.When): the form follows it
      const onchange = (e) => {
        obj[field.name] = e.target.checked;
        ctx.onChange();
        refresh();
      };
      return h(
        'label',
        { class: 'check' },
        h('input', { id, type: 'checkbox', checked: cur === true, onchange }),
        ' ',
        t('Yes'),
      );
    },
    number: ({ id, cur, set }) =>
      h('input', {
        id,
        type: 'number',
        step: 'any',
        value: asText(cur),
        oninput: (e) => set(e.target.value === '' ? '' : Number(e.target.value)),
      }),
    range: rangeInput,
    select: (props) => (props.field.multiple ? choicesInput(props) : selectInput(props)),
    // an e-mail address and a phone number, in inputs of their kind (a phone shows the keyboard that fits)
    email: ({ id, cur, set }) =>
      h('input', {
        id,
        type: 'email',
        value: asText(cur),
        spellcheck: 'false',
        autocapitalize: 'none',
        oninput: (e) => set(e.target.value.trim()),
      }),
    phone: ({ id, cur, set }) =>
      h('input', { id, type: 'tel', value: asText(cur), oninput: (e) => set(e.target.value.trim()) }),
    // a time of day (19:30); a value the input cannot show stays visible as text and can be put right
    time: ({ id, cur, set }) =>
      h('input', {
        id,
        type: cur === undefined || CLOCK.test(String(cur)) ? 'time' : 'text',
        value: asText(cur),
        oninput: (e) => set(e.target.value.trim()),
      }),
    color: colorInput,
    textarea: textArea,
    // running text, edited as it looks (js/blockfield.js)
    blocks: blocksInput,
    date: dateInput,
    datetime: dateInput,
    // the rule of a recurring event, which repeats the field not_before (the start): see js/repeat-rule.js
    repeat: ({ field, obj, id, cur, set, watch }) =>
      C.repeatRule({ id, value: cur, startText: () => String(obj[field.not_before || 'start'] || ''), set, watch }),
    'date-notes': dateNotesInput,
    // Tags: short texts, typed separated by commas, with the tags of the site's pages, files and folders as
    // suggestions; stored as a list.
    tags: ({ field, ctx, id, cur, set }) =>
      tags.input({
        id,
        site: ctx.site,
        value: Array.isArray(cur) ? cur.filter((x) => typeof x === 'string') : [],
        placeholder: t('e.g. getting started, newsroom'),
        onChange: (list) => set(list.length ? list : field.required ? [] : ''),
      }),
    directory: directoryInput,
    elements: ({ field, ctx, obj }) =>
      field.inherit
        ? inheritedArea(field, ctx, obj)
        : elements.editor(obj, field.name, { ...ctx, elementTypes: field.types }, 0),
    image: referenceInput,
    url: referenceInput,
    references: referencesInput,
    referring: referringInput,
    // a list of entries, each with fields of its own (js/entries.js), and an object of fields that belong together
    list: (props) => C.entries.editor(props),
    object: objectInput,
    focus: focusInput,
    ratio: ratioInput,
  };

  // One of the options of a choice; a required one begins with its default, or its first option. A choice of colors
  // (FieldDef.Colors) shows the color of the option chosen beside it, that of its default while none is.
  function selectInput({ field, obj, id, cur, set }) {
    const preset = field.required ? field.default || field.options[0] : '';
    if (field.required && cur === undefined) obj[field.name] = preset;
    const select = h(
      'select',
      { id, value: cur === undefined ? preset : String(cur), onchange: (e) => set(e.target.value) },
      field.required ? null : h('option', { value: '' }, '–'),
      (field.options || []).map((o) => h('option', { value: o }, (field.labels && field.labels[o]) || o)),
    );
    if (!field.colors) return select;
    const swatch = h('span', { class: 'color-swatch', 'aria-hidden': 'true' });
    const paint = () => {
      const color = field.colors[select.value || field.default];
      swatch.hidden = !/^#[0-9a-f]{3}(?:[0-9a-f]{3})?$/i.test(color || '');
      if (!swatch.hidden) swatch.style.setProperty('--mark', color);
    };
    select.addEventListener('change', paint);
    paint();
    return h('div', { class: 'select-color' }, select, swatch);
  }

  // A range (schema/numbers.go): a slider between its bounds, in its steps, with its number beside it. A range not set
  // yet shows "–" and its slider faded at the smallest value; Clear takes the number away again.
  function rangeInput({ field, id, cur, set }) {
    const { least, most, step } = fieldRules.numberRules(field);
    const isSet = typeof cur === 'number';
    const slider = h('input', {
      id,
      type: 'range',
      min: String(least),
      max: String(most),
      step: String(step),
      value: String(isSet ? cur : least),
    });
    const shown = h('output', { for: id }, isSet ? String(cur) : '–');
    const clearButton = h('button', { type: 'button', class: 'btn small text', 'data-act': 'clear-range' }, t('Clear'));
    const mark = (now) => {
      slider.classList.toggle('unset', !now);
      clearButton.hidden = !now;
    };
    slider.addEventListener('input', () => {
      set(Number(slider.value));
      shown.textContent = slider.value;
      mark(true);
    });
    clearButton.addEventListener('click', () => {
      set('');
      slider.value = String(least);
      shown.textContent = '–';
      mark(false);
    });
    mark(isSet);
    return h('div', { class: 'range-input' }, slider, shown, clearButton);
  }

  // An object (schema/object.go): its fields in a group named by the label of the object, edited as those of a page are
  // (schemaEditor) in a mapping of their own, which is in the page while one of them has a value. In a translation the
  // original's texts of its fields stand beneath their inputs.
  function objectInput({ field, ctx, id, cur, set }) {
    const values = isMapping(cur) ? cur : {};
    const original = ctx.original && {
      ...ctx.original,
      values: isMapping(ctx.original.values[field.name]) ? ctx.original.values[field.name] : {},
      before:
        ctx.original.before && isMapping(ctx.original.before[field.name]) ? ctx.original.before[field.name] : null,
    };
    const inner = schemaEditor(
      values,
      { fields: field.fields || [] },
      {
        ...ctx,
        idPrefix: id + '-',
        shared: null,
        original,
        ai: null,
        // while none of the fields has a value, the object is empty, and its required fields are not asked for
        emptyObject: () => isEmpty(values),
        onChange: () => set(isEmpty(values) ? '' : values),
      },
    );
    return h(
      'div',
      { class: 'object-fields', 'data-object': field.name, role: 'group', 'aria-labelledby': id + '-label' },
      inner,
    );
  }

  // Some of the options of a choice of several (schema.FieldDef.Multiple): a box to tick for each, named by the label
  // of the field (id + "-label", see fieldBox); the options ticked go into the page as a list in their order.
  function choicesInput({ field, id, cur, set }) {
    const options = field.options || [];
    const chosen = new Set(Array.isArray(cur) ? cur.map(String) : []);
    const tick = (option, on) => {
      if (on) chosen.add(option);
      else chosen.delete(option);
      const list = options.filter((o) => chosen.has(o));
      set(list.length ? list : field.required ? [] : '');
    };
    return h(
      'div',
      { id, class: 'choice-boxes', role: 'group', 'aria-labelledby': id + '-label' },
      options.map((option) =>
        h(
          'label',
          { class: 'check' },
          h('input', {
            type: 'checkbox',
            value: option,
            checked: chosen.has(option),
            onchange: (e) => tick(option, e.target.checked),
          }),
          ' ',
          (field.labels && field.labels[option]) || option,
        ),
      ),
    );
  }

  // A color: its code (#1d5fa8), typed, or chosen with the color picker of the browser beside it, which follows the
  // code; empty is no color.
  const COLOR = /^#[0-9a-fA-F]{6}$/;
  function colorInput({ field, id, cur, set }) {
    const code = h('input', {
      id,
      type: 'text',
      class: 'color-code',
      value: asText(cur),
      maxlength: 7,
      spellcheck: 'false',
      autocapitalize: 'none',
      oninput: (e) => {
        set(e.target.value.trim());
        follow();
      },
    });
    const picker = h('input', {
      type: 'color',
      'aria-label': t('Choose the color of “{field}”', { field: field.label || field.name }),
      oninput: (e) => {
        code.value = e.target.value;
        set(e.target.value);
      },
    });
    const follow = () => {
      if (COLOR.test(code.value.trim())) picker.value = code.value.trim().toLowerCase();
    };
    follow();
    return h('span', { class: 'row color-input' }, code, picker);
  }

  // Running text in blocks (js/blockfield.js). A field that suggests "barriers" (see schema.FieldDef.Suggest) has a
  // button below it that adds what the check of accessibility finds on the site, as a list (see
  // C.accessibility.barriers), for the statement on accessibility.
  function blocksInput({ field, ctx, id, cur, set }) {
    const box = C.blockField({
      id,
      value: asText(cur),
      site: ctx.site,
      label: field.label || field.name,
      onInput: set,
    });
    if (field.suggest !== 'barriers' || !C.accessibility) return box;
    const note = h('span', { class: 'muted small', role: 'status' });
    const take = async () => {
      note.textContent = t('The check reads every page of the site …');
      try {
        const text = C.accessibility.barriers(await api.accessibilityReport(ctx.site));
        if (!text) return void (note.textContent = t('The check finds no barriers on the site.'));
        box.value = box.value.trim() ? box.value.trim() + '\n\n' + text : text;
        note.textContent = t('Taken in: say for each why, what to use instead and until when it is to be fixed.');
      } catch (err) {
        note.textContent = (err && err.message) || String(err);
      }
    };
    const button = h(
      'button',
      { type: 'button', class: 'camus-btn text', 'data-act': 'take-barriers', onclick: take },
      icon('accessibility'),
      t('Take in what the check finds'),
    );
    return h('div', { class: 'blocks-with-barriers' }, box, h('div', { class: 'barriers-row' }, button, note));
  }

  function textInput({ id, cur, set }) {
    return h('input', { id, type: 'text', value: asText(cur), oninput: (e) => set(e.target.value) });
  }

  // A name with suggestions (a field with "suggest", see schema.FieldDef.Suggest), read again whenever the input gets
  // the focus, so that they follow the type chosen meanwhile.
  function suggestedInput({ field, ctx, obj, id, cur, set }) {
    const listId = id + '-suggestions';
    const datalist = h('datalist', { id: listId });
    const input = h('input', {
      id,
      type: 'text',
      list: listId,
      value: asText(cur),
      spellcheck: 'false',
      autocapitalize: 'none',
      oninput: (e) => set(e.target.value.trim()),
    });
    const info = ctx.site && C.siteByName ? C.siteByName(ctx.site) : null;
    input.addEventListener('focus', () => {
      const names =
        field.suggest === 'form-fields'
          ? fieldLabels(ctx.elementSiblings ? ctx.elementSiblings() : [])
          : suggestedNames(info, field.suggest, (name) => obj[name]);
      clear(datalist).append(...names.map(([value, label]) => h('option', { value }, label)));
    });
    return h('span', { class: 'row' }, input, datalist);
  }

  // fieldLabels are the labels of the inputs and choices among the elements of a form (suggest "form-fields", see
  // schema.FormConditions), as [label, label]; inline/elements.js suggests them as well.
  const FORM_TARGETS = ['form-input', 'form-choice'];
  const fieldLabels = (elements) =>
    [
      ...new Set(
        elements
          .filter((other) => other && FORM_TARGETS.includes(other.type) && String(other.label || '').trim())
          .map((other) => String(other.label).trim()),
      ),
    ].map((label) => [label, label]);

  // suggestedNames are the names a field suggests, as [name, label]: "types" the page types of the site, "fields" the
  // fields of the type the field after the colon holds (valueOf gives its value; without one: of every type),
  // "date-fields" those with a date. inline/elements.js suggests them as well.
  function suggestedNames(info, suggest, valueOf) {
    const schemas = (info && info.schemas) || {};
    const [kind, typeField] = String(suggest).split(':');
    if (kind === 'types')
      return ((info && info.types) || [])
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

  // A text over several lines.
  function textArea({ id, cur, set }) {
    return h('textarea', { id, rows: 3, value: asText(cur), spellcheck: 'true', oninput: (e) => set(e.target.value) });
  }

  // A date, or a date and time (with "all day" to switch between them). If the value does not fit the input (seconds,
  // a time zone offset), it stays visible as text and can be edited unchanged.
  function dateInput({ field, cur, id, set }) {
    const raw = asText(cur);
    const asLocal = LOCAL.exec(raw);
    const odd = raw && !DATE.test(raw) && !asLocal;
    let dayOnly = field.type === 'date' || DATE.test(raw);
    const input = h('input', {
      id,
      type: odd ? 'text' : dayOnly ? 'date' : 'datetime-local',
      value: odd ? raw : asLocal ? asLocal[1] + 'T' + asLocal[2] : raw,
      oninput: (e) => set(e.target.value),
    });
    const wrapped = C.dateField(input, { className: 'grow' });
    const control = h('span', { class: 'row' }, wrapped);
    if (field.type === 'datetime' && !odd) {
      const onchange = (e) => {
        dayOnly = e.target.checked;
        const v = input.value;
        input.type = dayOnly ? 'date' : 'datetime-local';
        input.value = dayOnly ? v.slice(0, 10) : v ? v.slice(0, 10) + 'T00:00' : '';
        wrapped.sync();
        set(input.value);
      };
      const all = h('input', { type: 'checkbox', checked: dayOnly, 'aria-label': t('All day'), onchange });
      control.append(h('label', { class: 'check' }, all, ' ', t('all day')));
    }
    return control;
  }

  // Notes on single dates of a recurring event (a field "date-notes", see model.ParseDateNotes on the server): a line
  // for each date its rule changes (the field "repeat" beside it; in a translation that of the original) and for each
  // date that has a note, with what the change makes of it, and a text; "Add a note to a date" takes another date of
  // the series. A translation shows the note of the original below each text. Empty texts are no notes.
  const RULE_FIELD = 'repeat';
  function dateNotesInput({ field, obj, ctx, id, cur, set, watch }) {
    const notes = new Map(
      Object.entries(cur && typeof cur === 'object' && !Array.isArray(cur) ? cur : {}).map(([day, text]) => [
        String(day).slice(0, 10),
        String(text ?? ''),
      ]),
    );
    const added = []; // the new lines: { day } as typed so far
    const box = h('div', { class: 'date-notes', id: id + '-notes' });
    const ruleOf = () => {
      const rule = ctx.shared && ctx.shared.names.has(RULE_FIELD) ? ctx.shared.values[RULE_FIELD] : obj[RULE_FIELD];
      return rule && typeof rule === 'object' ? rule : {};
    };
    const original = ctx.original && ctx.original.values[field.name];
    const store = () => {
      const out = {};
      for (const [day, text] of [...notes].sort(([a], [b]) => a.localeCompare(b)))
        if (DATE.test(day) && text.trim()) out[day] = text.trim();
      set(Object.keys(out).length ? out : '');
    };
    // what a change of the rule makes of a date: "is cancelled", "moves to …"
    const changeOf = (day) => {
      const change = (ruleOf().changes || []).find((c) => String(c.date || '').slice(0, 10) === day);
      if (!change) return '';
      if (change.cancelled) return t('is cancelled');
      const to = String(change.to || '');
      return t('moves to') + ' ' + (DATE.test(to) ? C.fmtDay(to) : C.fmtDate(to));
    };
    const changedDays = () =>
      (ruleOf().changes || []).map((c) => String(c.date || '').slice(0, 10)).filter((d) => DATE.test(d));
    // the line of a date; entry.fresh: a new one, whose date is typed
    function line(entry) {
      const text = h('input', {
        type: 'text',
        class: 'grow',
        'data-note': entry.fresh ? 'new' : entry.day,
        maxlength: 300,
        'aria-label': entry.fresh ? t('Text of the note') : t('Note on {date}', { date: C.fmtDay(entry.day) }),
        value: notes.get(entry.day) || '',
        oninput: (e) => {
          notes.set(entry.day, e.target.value);
          store();
        },
      });
      const dateInput = entry.fresh
        ? h('input', {
            type: 'date',
            'data-note-date': '',
            'aria-label': t('Date of the series'),
            value: entry.day,
            oninput: (e) => {
              notes.delete(entry.day);
              entry.day = e.target.value;
              if (text.value) notes.set(entry.day, text.value);
              store();
            },
          })
        : null;
      const change = !entry.fresh && changeOf(entry.day);
      const theirs = original && entry.day && original[entry.day];
      return h(
        'div',
        { class: 'date-note-line' },
        h(
          'div',
          { class: 'row wrap' },
          dateInput || h('strong', {}, C.fmtDay(entry.day)),
          change ? h('span', { class: 'muted' }, change) : null,
        ),
        text,
        theirs
          ? h('p', { class: 'muted small' }, t('Original ({lang})', { lang: ctx.original.lang }), ': ', theirs)
          : null,
      );
    }
    function draw() {
      box.replaceChildren();
      const typed = new Set(added.map((entry) => entry.day));
      const days = [...new Set([...changedDays(), ...notes.keys()])].filter((d) => DATE.test(d) && !typed.has(d));
      days.sort();
      for (const day of days) box.append(line({ day }));
      for (const entry of added) box.append(line(entry));
      box.append(
        h(
          'button',
          {
            type: 'button',
            class: 'btn small',
            'data-act': 'add-note',
            onclick: () => {
              added.push({ day: '', fresh: true });
              draw();
              const inputs = box.querySelectorAll('[data-note-date]');
              if (inputs.length) inputs[inputs.length - 1].focus();
            },
          },
          t('Add a note to a date'),
        ),
      );
    }
    draw();
    // the changes of the rule beside it: their dates get lines
    let drawnFor = JSON.stringify(changedDays());
    if (watch)
      watch(() => {
        const now = JSON.stringify(changedDays());
        if (now === drawnFor) return;
        drawnFor = now;
        draw();
      });
    return box;
  }

  // A folder of the site: free text with suggestions from the folders that really hold pages.
  function directoryInput({ ctx, id, cur, set }) {
    const listId = id + '-folders';
    const datalist = h('datalist', { id: listId });
    const input = h('input', {
      id,
      type: 'text',
      class: 'grow',
      list: listId,
      value: asText(cur),
      placeholder: '/posts',
      spellcheck: 'false',
      autocapitalize: 'none',
      oninput: (e) => set(e.target.value.trim()),
    });
    if (ctx.site) {
      Promise.resolve(api.folders(ctx.site))
        .then((folders) => {
          for (const folder of folders.filter((x) => x.pages))
            datalist.append(h('option', { value: folder.path }, tn(folder.pages, '{n} page', '{n} pages')));
        })
        .catch(() => {
          /* no suggestions, the field still works */
        });
    }
    return h('span', { class: 'row' }, input, datalist);
  }

  // A focal point, stored as "40% 30%" (from the left, from the top): a click into the image puts it there (dragging
  // moves it), the arrow keys move it (with Shift in steps of ten), and both numbers can be typed. Beside the image the
  // crops in the aspect ratios of the site (ctx.ratios) show what a theme makes of it, cut as the server cuts them (as
  // CSS object-position does), or whole on a blurred copy of itself while "Show whole" (the field whole) is ticked (see
  // app.css), and so are those that lie across of an upright image without a focal point (class whole, as
  // media.WholeIn decides). Without an image to show (ctx.image) it is a plain text field.
  const FOCUS = /^\s*(\d{1,3})\s*%\s+(\d{1,3})\s*%\s*$/;
  function focusInput({ ctx, id, cur, set }) {
    if (!ctx.image) return textInput({ id, cur, set });
    const found = FOCUS.exec(asText(cur));
    let point = found && +found[1] <= 100 && +found[2] <= 100 ? [+found[1], +found[2]] : null;
    const clamp = (v) => Math.min(100, Math.max(0, Math.round(v)));
    const image = h('img', { src: ctx.image, alt: '', draggable: 'false' });
    // whether the image stands upright, known once it has loaded (a drawing is never cut, see ctx.imageRatio)
    let upright = false;
    image.addEventListener('load', () => {
      upright = !ctx.imageRatio && image.naturalHeight > image.naturalWidth;
      draw();
    });
    const marker = h('span', { class: 'focus-marker', 'aria-hidden': 'true' });
    // what is suggested, shown dashed and taken over with a click: by Camus (ctx.suggestedFocus, see
    // media.SuggestFocus) or by the AI service (ctx.suggestedBy "ai", with what is there: ctx.suggestedSubject).
    // ctx.focusSuggestion, a promise of {focus, subject}, brings that of the AI service later, in its place.
    let proposal = null;
    const ghost = h('span', { class: 'focus-marker suggested', 'aria-hidden': 'true', hidden: true });
    const pad = h(
      'div',
      {
        class: 'focus-pad',
        tabindex: '0',
        role: 'group',
        'aria-label': t('Focal point: click into the image, or move it with the arrow keys'),
      },
      image,
      ghost,
      marker,
    );
    // an SVG with only a viewBox has no size the pad could take from it: it takes the width from its ratio instead
    if (ctx.imageRatio) {
      pad.classList.add('drawing');
      pad.style.setProperty('--ratio', String(ctx.imageRatio));
    }
    const numbers = [t('From the left, in percent'), t('From the top, in percent')].map((label, axis) =>
      h('input', {
        type: 'number',
        min: '0',
        max: '100',
        step: '1',
        id: axis ? id + '-y' : id,
        placeholder: '50',
        'aria-label': label,
        oninput: () => {
          const typed = numbers.map((n) => (n.value === '' ? null : clamp(+n.value)));
          put(typed[0] === null && typed[1] === null ? null : typed.map((v) => (v === null ? 50 : v)));
        },
      }),
    );
    const middle = h('button', { type: 'button', class: 'btn small', onclick: () => put(null) }, t('Middle'));
    const takeIt = h('button', {
      type: 'button',
      class: 'btn small',
      'data-act': 'take-focus',
      hidden: true,
      onclick: () => proposal && put(proposal),
    });
    const waiting = ctx.focusSuggestion
      ? h(
          'span',
          { class: 'muted small', 'data-info': 'focus-ai', role: 'status' },
          t('The AI service is looking at the image …'),
        )
      : null;
    const offer = (text, by, subject) => {
      const offered = FOCUS.exec(asText(text));
      if (!offered || +offered[1] > 100 || +offered[2] > 100) return;
      proposal = [+offered[1], +offered[2]];
      const where = proposal[0] + '% ' + proposal[1] + '%';
      const ai = by === 'ai';
      takeIt.dataset.by = ai ? 'ai' : 'camus';
      takeIt.title = ai
        ? t('What the AI service sees in the image')
        : t('Where the image draws the eye, as Camus sees it');
      takeIt.textContent =
        ai && subject
          ? t('Take the suggestion ({point}): {subject}', { point: where, subject })
          : t('Take the suggestion ({point})', { point: where });
      ghost.style.left = proposal[0] + '%';
      ghost.style.top = proposal[1] + '%';
      draw();
    };
    const crops = (ctx.ratios || []).map((ratio) => {
      const [across, down] = ratio.split(':');
      const box = h(
        'div',
        { class: 'focus-crop-box' },
        h('img', { src: ctx.image, alt: '' }),
        h('img', { src: ctx.image, alt: '', class: 'focus-crop-backdrop' }),
      );
      box.style.aspectRatio = across + ' / ' + down; // through the CSSOM: the CSP of the UI allows no style attributes
      return h(
        'figure',
        { class: 'focus-crop', 'data-ratio': ratio },
        box,
        h('figcaption', { class: 'muted small' }, ratio),
      );
    });
    const draw = () => {
      const [left, top] = point || [50, 50];
      marker.style.left = left + '%';
      marker.style.top = top + '%';
      marker.classList.toggle('unset', !point);
      numbers.forEach((n, axis) => {
        if (n !== document.activeElement) n.value = point ? String(point[axis]) : '';
      });
      for (const crop of crops) {
        crop.querySelector('img').style.objectPosition = left + '% ' + top + '%';
        const [across, down] = crop.dataset.ratio.split(':');
        crop.classList.toggle('whole', upright && !point && +across > +down);
      }
      middle.disabled = !point;
      takeIt.hidden = !proposal || (!!point && point[0] === proposal[0] && point[1] === proposal[1]);
      ghost.hidden = takeIt.hidden;
    };
    const put = (p) => {
      point = p;
      set(p ? p[0] + '% ' + p[1] + '%' : '');
      draw();
    };
    const at = (e) => {
      const box = image.getBoundingClientRect();
      if (!box.width || !box.height) return;
      put([clamp(((e.clientX - box.left) / box.width) * 100), clamp(((e.clientY - box.top) / box.height) * 100)]);
    };
    pad.addEventListener('pointerdown', (e) => {
      e.preventDefault();
      pad.focus({ preventScroll: true }); // scrolling would move the image away under the pointer
      if (pad.setPointerCapture) pad.setPointerCapture(e.pointerId);
      at(e);
    });
    pad.addEventListener('pointermove', (e) => {
      if (e.buttons & 1) at(e);
    });
    const STEPS = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] };
    pad.addEventListener('keydown', (e) => {
      const step = STEPS[e.key];
      if (!step) return;
      e.preventDefault();
      const by = e.shiftKey ? 10 : 1;
      const [x, y] = point || [50, 50];
      put([clamp(x + step[0] * by), clamp(y + step[1] * by)]);
    });
    offer(ctx.suggestedFocus, ctx.suggestedBy, ctx.suggestedSubject);
    draw();
    if (ctx.focusSuggestion) {
      ctx.focusSuggestion.then(
        (found) => {
          waiting.remove();
          if (found) offer(found.focus, 'ai', found.subject);
        },
        () => waiting.remove(), // the suggestion of Camus stays
      );
    }
    return h(
      'div',
      { class: 'focus-field' },
      h('div', { class: 'focus-main' }, pad, crops.length ? h('div', { class: 'focus-crops' }, crops) : null),
      h(
        'div',
        { class: 'row wrap' },
        h('label', { class: 'row' }, t('From the left'), numbers[0], '%'),
        h('label', { class: 'row' }, t('From the top'), numbers[1], '%'),
        middle,
        takeIt,
        waiting,
      ),
    );
  }

  // An aspect ratio of an image ("16:9"): one of those the server cuts (the site's ratios), or none, the image as it
  // is. A ratio the server no longer offers stays chosen, so that nothing is lost unseen.
  function ratioInput({ ctx, id, cur, set }) {
    const info = ctx.site && C.siteByName ? C.siteByName(ctx.site) : null;
    const offered = (info && info.ratios) || [];
    const ratios = !cur || offered.includes(cur) ? offered : [asText(cur), ...offered];
    return h(
      'select',
      { id, value: asText(cur), onchange: (e) => set(e.target.value) },
      h('option', { value: '' }, t('As the image is')),
      ratios.map((r) => h('option', { value: r }, r)),
    );
  }

  // A reference to a media file (image) or a link (url), typed or chosen from the site.
  function referenceInput({ field, ctx, id, cur, set }) {
    const image = field.type === 'image';
    const input = h('input', {
      id,
      type: 'text',
      class: 'grow',
      value: asText(cur),
      placeholder: image ? 'ref:/media/…' : t('Link, e.g. https://… or ref:/page'),
      oninput: (e) => set(e.target.value),
    });
    const choose = async () => {
      const ref = await pickers.pick(ctx.site, image ? { only: 'media' } : undefined);
      if (ref) {
        input.value = ref;
        set(ref);
      }
    };
    const pick = h(
      'button',
      { type: 'button', class: 'btn small', onclick: choose },
      image ? t('Choose a media file') : [icon('link'), t('Reference')],
    );
    const row = h('span', { class: ['row', image && 'file-drop'] }, input, ctx.site ? pick : null);
    // an image dropped on the field is uploaded and chosen
    if (image && ctx.site)
      pickers.dropFile(row, ctx.site, (ref) => {
        input.value = ref;
        set(ref);
      });
    return row;
  }

  // A list of references (a field "references"): pages of the site (ref:/posts/a) and files of the site
  // (ref:/media/a.jpg) or of the library (lib:/media/a.jpg), or only pages or only files (field.only: "page", "media"),
  // its pages of some types alone where it says so (field.types), in the order the page shows them. Each entry shows
  // what it leads to (a page by its title, a file by a thumbnail and its name), to move up and down and to take out;
  // the button chooses one more, until there are as many as the field allows (field.max). A reference that leads
  // nowhere is marked: the link check refuses it at publish.
  const REF = /^(ref|lib):(\/[^\s#?]*)/;
  function referencesInput({ field, ctx, id, cur, set, obj }) {
    const refs = Array.isArray(cur) ? cur.filter((x) => typeof x === 'string') : [];
    const only = field.only === 'page' || field.only === 'media' ? field.only : undefined;
    let site = null; // the pages and files of the site, once loaded
    let library = null; // the files of the library, once loaded (where there is one)
    let hidden = new Set(); // the references into hidden parts of the site the user does not see
    const list = h('ol', { class: 'refs-list', 'aria-label': field.label || field.name });
    const hint = h('p', { class: 'muted small', hidden: true });
    // What a reference leads to: {page} or {file, library}, {unseen} where it leads into a hidden part of the site the
    // user does not see, false where it leads nowhere, null while that is not known.
    const targetOf = (ref) => {
      if (hidden.has(ref)) return { unseen: true };
      const parts = REF.exec(ref);
      if (!parts) return false;
      const [, scheme, address] = parts;
      const at = address.replace(/(.)\/+$/, '$1');
      if (scheme === 'ref' && site) {
        const page = site.pages.find((p) => p.url === at);
        if (page) return { page };
      }
      const files = scheme === 'lib' ? library : site && site.media;
      if (!files) return null;
      const file = files.find((f) => f.path === at);
      return file ? { file, library: scheme === 'lib' } : false;
    };
    const nameOf = (ref) => {
      const target = targetOf(ref);
      if (target && target.page) return target.page.title || target.page.url;
      if (target && target.file) return baseName(target.file.path);
      return ref.replace(/^ref:/, '');
    };
    // field.fill names a text field that takes the title of the first page chosen while it is empty (the venue page of
    // an event gives it the name of its venue): through its input, so that the form takes it as typed.
    const fill = () => {
      if (!field.fill || !refs.length || String(obj[field.fill] || '').trim()) return;
      const target = targetOf(refs[0]);
      const input = target && target.page && document.getElementById((ctx.idPrefix || '') + 'sf-' + field.fill);
      if (!input || !target.page.title) return;
      input.value = target.page.title;
      input.dispatchEvent(new Event('input', { bubbles: true }));
    };
    const most = Math.min(Number.isInteger(field.max) ? field.max : 100, 100);
    // After a change the focus stays where it was: on a button of the entry (the first of acts that is enabled), or on
    // the button that adds one where the entry is gone.
    const changed = (ref, ...acts) => {
      set(refs.length ? [...refs] : field.required ? [] : '');
      fill();
      draw();
      const item = [...list.children].find((li) => li.dataset.ref === ref);
      const buttons = acts.map((act) => item && item.querySelector('[data-act="' + act + '"]'));
      const target = buttons.find((b) => b && !b.disabled) || (add.disabled ? null : add);
      if (target && document.activeElement !== target) target.focus();
    };
    const move = (i, by) => {
      const ref = refs[i];
      [refs[i], refs[i + by]] = [refs[i + by], refs[i]];
      changed(ref, by < 0 ? 'up' : 'down', by < 0 ? 'down' : 'up');
    };
    const button = ({ act, glyph, label, disabled = false, onclick }) =>
      h(
        'button',
        { type: 'button', class: 'icon', 'data-act': act, title: label, 'aria-label': label, disabled, onclick },
        icon(glyph),
      );
    // what an entry shows of its target: a page by its title and address, a file by a thumbnail, its name and path
    function shown(ref, target, name) {
      if (target && target.page)
        return [null, h('span', { class: 'refs-what' }, h('strong', {}, name), h('small', {}, target.page.url))];
      if (target && target.file) {
        const where = target.library ? t('(library)') : null;
        return [
          pickers.thumb(target.library ? C.LIBRARY : ctx.site, target.file),
          h(
            'span',
            { class: 'refs-what' },
            h('strong', {}, name),
            h('small', {}, target.file.path, where && ' ' + where),
          ),
        ];
      }
      if (target && target.unseen)
        return [
          null,
          h('span', { class: 'refs-what' }, h('strong', {}, name), h('small', {}, t('A page you do not see'))),
        ];
      const missing =
        target === false
          ? h(
              'small',
              { class: 'refs-warn' },
              /\.[A-Za-z0-9]+$/.test(ref.replace(/#.*$/, ''))
                ? t('There is no file at this address. Publishing is refused until the link is fixed.')
                : t('There is no page at this address. Publishing is refused until the link is fixed.'),
            )
          : null;
      return [null, h('span', { class: 'refs-what' }, h('strong', {}, name), missing)];
    }
    // the files of the library, loaded once a reference names one
    let libraryAsked = false;
    function needLibrary() {
      if (libraryAsked || !refs.some((ref) => ref.startsWith('lib:'))) return;
      libraryAsked = true;
      Promise.resolve(pickers.loadLibrary())
        .then((data) => {
          library = data ? data.media : [];
          draw();
        })
        .catch(() => {
          /* the addresses stay */
        });
    }
    function draw() {
      needLibrary();
      clear(list);
      refs.forEach((ref, i) => {
        const target = targetOf(ref);
        const name = nameOf(ref);
        list.append(
          h(
            'li',
            { class: ['refs-item', target === false && 'broken'], 'data-ref': ref },
            ...shown(ref, target, name),
            h(
              'span',
              { class: 'refs-actions' },
              button({
                act: 'up',
                glyph: 'arrow-up',
                label: t('Move “{name}” up', { name }),
                disabled: i === 0,
                onclick: () => move(i, -1),
              }),
              button({
                act: 'down',
                glyph: 'arrow-down',
                label: t('Move “{name}” down', { name }),
                disabled: i === refs.length - 1,
                onclick: () => move(i, 1),
              }),
              button({
                act: 'remove',
                glyph: 'delete',
                label: t('Remove “{name}”', { name }),
                onclick: () => {
                  refs.splice(i, 1);
                  changed(refs[Math.min(i, refs.length - 1)], 'remove');
                },
              }),
            ),
          ),
        );
      });
      list.hidden = !refs.length;
      add.disabled = refs.length >= most;
      const few = Number.isInteger(field.min) && refs.length > 0 && refs.length < field.min;
      hint.textContent =
        Number.isInteger(field.max) && refs.length >= most
          ? t('That is as many as there may be ({n}).', { n: most })
          : [
              few ? t('At least {n}.', { n: field.min }) : '',
              Number.isInteger(field.max) ? t('Up to {n}.', { n: most }) : '',
            ]
              .filter(Boolean)
              .join(' ');
      hint.hidden = !hint.textContent;
    }
    const addLabel = only === 'page' ? t('Add a page') : only === 'media' ? t('Add a file') : t('Add a page or a file');
    const add = h(
      'button',
      {
        id,
        type: 'button',
        class: 'btn small',
        'data-act': 'add-ref',
        'aria-label': addLabel,
        onclick: async () => {
          const ref = await pickers.pick(ctx.site, { only, types: field.types, records: true });
          if (!ref) return;
          // The picker may have had the pages of the site before this list: the page chosen needs them now, for its
          // title and for field.fill.
          if (!site) site = await pickers.load(ctx.site).catch(() => null);
          if (refs.includes(ref)) {
            ui.toast(t('“{name}” is in the list already.', { name: nameOf(ref) }));
            return;
          }
          refs.push(ref);
          changed(null);
        },
      },
      icon(only === 'media' ? 'media' : only === 'page' ? 'page' : 'link'),
      addLabel,
    );
    if (ctx.site) {
      pickers
        .load(ctx.site)
        .then(async (data) => {
          site = data;
          draw();
          hidden = await pickers.unseen(
            ctx.site,
            refs.filter((ref) => targetOf(ref) === false),
          );
          if (hidden.size) draw();
        })
        .catch(() => {
          /* the addresses stay, without titles */
        });
    }
    draw();
    return h('div', { class: 'refs-field' }, list, ctx.site ? h('div', { class: 'row' }, add, hint) : null);
  }

  // The other end of references (a field "referring", see admin/referring_api.go): the pages of another type that name
  // this page in a field of theirs, such as the sessions of a speaker. They are no value of this page: adding a page
  // here, or removing one, changes that page and saves it at once, apart from the draft of this one, as the note says.
  // A translation shows the pages that name its original, and changes them there. ctx.pagePath is the file of the page.
  function referringInput({ field, ctx, id }) {
    const [ofType, ofName] = String(field.of || '').split('.');
    // the label of their field, as the form of those pages shows it (in the language of the UI)
    const ofDef = ctx.siteInfo && ctx.siteInfo.schemas && ctx.siteInfo.schemas[ofType];
    const ofField = ofDef && (ofDef.fields || []).find((f) => f.name === ofName);
    let answer = null;
    let busy = false;
    const ofLabel = () => (ofField && ofField.label) || (answer && answer.of.label) || ofName;
    const readOnly = () => !answer || !!answer.original;
    const list = h('ul', { class: 'refs-list' });
    const none = h('p', { class: 'muted small', hidden: true }, t('No page names it yet.'));
    const note = h('p', { class: 'muted small' });
    const failed = h('p', { class: 'field-problem', role: 'status', hidden: true });
    // what the server refused, in the words of the UI
    const refusal = (e) => {
      const { refused, page, count } = e.data || {};
      const values = { page, field: ofLabel(), n: count };
      if (refused === 'full') return t('“{page}” names as many pages in “{field}” as it may.', values);
      if (refused === 'needed') return t('“{page}” needs a page in “{field}”: it cannot lose its last one.', values);
      if (refused === 'fewer') return t('“{page}” needs {n} pages in “{field}” at least.', values);
      if (refused === 'type') return t('“{page}” is not a page of the type that “{field}” belongs to.', values);
      return e.message;
    };
    // change adds a page or removes one (body), named so in its messages (the original where a translation was chosen,
    // as the answer says); then the focus goes where focusAfter says
    const change = async (body, name, focusAfter) => {
      busy = true;
      draw();
      try {
        answer = await api.changeReferring({ path: ctx.pagePath, field: field.name, ...body });
        const page = (answer.page && answer.page.title) || name;
        if (answer.replaced)
          ui.toast(
            t('“{page}” named “{other}” before: it names this page now, and is saved.', {
              page,
              other: answer.replaced.title || answer.replaced.url,
            }),
          );
        else if (answer.changed) ui.toast(t('“{page}” is saved.', { page }));
        else if (body.add) ui.toast(t('“{name}” is in the list already.', { name: page }));
      } catch (e) {
        ui.toast(refusal(e), 'error');
      }
      busy = false;
      draw();
      focusAfter();
    };
    const add = h(
      'button',
      {
        id,
        type: 'button',
        class: 'btn small',
        'data-act': 'add-referring',
        onclick: async () => {
          const ref = await pickers.pick(ctx.site, { only: 'page', types: [ofType], records: true });
          if (!ref) return;
          change({ add: ref }, ref.replace(/^ref:/, ''), () => add.focus());
        },
      },
      icon('page'),
      t('Add a page'),
    );
    function draw() {
      clear(list);
      const pages = answer ? answer.pages : [];
      pages.forEach((page, i) => {
        const name = page.title || page.url;
        const remove = () =>
          change({ remove: page.path }, name, () => {
            const left = [...list.querySelectorAll('[data-act="remove"]')];
            (left[Math.min(i, left.length - 1)] || add).focus();
          });
        list.append(
          h(
            'li',
            { class: 'refs-item', 'data-path': page.path },
            h(
              'span',
              { class: 'refs-what' },
              h('a', { href: '#/edit' + page.path }, h('strong', {}, name)),
              h('small', {}, page.url),
            ),
            readOnly()
              ? null
              : h(
                  'span',
                  { class: 'refs-actions' },
                  h(
                    'button',
                    {
                      type: 'button',
                      class: 'icon',
                      'data-act': 'remove',
                      title: t('Remove “{name}”', { name }),
                      'aria-label': t('Remove “{name}”', { name }),
                      disabled: busy,
                      onclick: remove,
                    },
                    icon('delete'),
                  ),
                ),
          ),
        );
      });
      list.hidden = !pages.length;
      none.hidden = !answer || pages.length > 0;
      add.hidden = readOnly();
      add.disabled = busy;
      clear(note);
      if (answer && answer.original)
        note.append(
          t('The same in every language: it comes from the original ({lang}).', {
            lang: (ctx.shared && ctx.shared.lang) || '',
          }),
          ' ',
          h('a', { href: '#/edit' + answer.original }, t('Edit the original')),
        );
      else if (answer)
        note.append(
          t(
            'Adding or removing a page here changes its field “{field}” and saves that page at once, apart from this one.',
            {
              field: ofLabel(),
            },
          ),
          answer.of.max === 1
            ? ' ' + t('It names one page only: adding it here replaces the page it named before.')
            : '',
        );
    }
    if (ctx.pagePath)
      api
        .referring(ctx.pagePath, field.name)
        .then((data) => {
          answer = data;
          draw();
        })
        .catch((e) => {
          failed.textContent = e.message;
          failed.hidden = false;
        });
    draw();
    return h(
      'div',
      { class: 'refs-field', role: 'group', 'aria-labelledby': id + '-label', 'data-referring': field.of || '' },
      list,
      none,
      h('div', { class: 'row' }, add),
      note,
      failed,
    );
  }

  // An area the page inherits (field.inherit, see render/area.go): above, what the pages above pass on, each to show
  // here or not (the metadata "inherit": {area: {hide: [ids]}}), or nothing of it (inherit: {area: false}); below, the
  // page's own elements, each with an id (by which the pages below name what they hide). ctx.pageMeta is the metadata
  // of the page, ctx.pagePath its file.
  function inheritedArea(field, ctx, obj) {
    const meta = ctx.pageMeta || {};
    const defs = (ctx.siteInfo && ctx.siteInfo.elements) || {};
    const setting = () => meta.inherit && meta.inherit[field.name];
    const nothing = () => setting() === false;
    const hiddenIDs = () => new Set(setting() && Array.isArray(setting().hide) ? setting().hide : []);
    // next: undefined (everything), false (nothing) or {hide: [ids]}; an empty "inherit" is left out
    const write = (next) => {
      const all = { ...(meta.inherit || {}) };
      if (next === undefined) delete all[field.name];
      else all[field.name] = next;
      if (Object.keys(all).length) meta.inherit = all;
      else delete meta.inherit;
      ctx.onChange();
      draw();
    };
    let entries = null; // what the pages above pass on, once loaded
    const list = h('div', { class: 'inherited-list' });
    const none = h('input', {
      type: 'checkbox',
      checked: nothing(),
      'data-act': 'inherit-nothing',
      onchange: (e) => write(e.target.checked ? false : undefined),
    });
    const note = (text) => list.append(h('p', { class: 'muted small' }, text));
    function draw() {
      clear(list);
      none.checked = nothing();
      if (nothing()) return note(t('This page takes nothing of it from the pages above.'));
      if (!entries) return note(t('Loading …'));
      if (!entries.length) return note(t('The pages above pass nothing on.'));
      const hidden = hiddenIDs();
      for (const entry of entries) {
        const shown = !hidden.has(entry.id);
        const name = (defs[entry.element.type] && defs[entry.element.type].title) || entry.element.type;
        list.append(
          h(
            'div',
            { class: ['inherited-item', !shown && 'hidden'], 'data-id': entry.id },
            h('input', {
              type: 'checkbox',
              checked: shown,
              'aria-label': t('Show “{name}” here', { name }),
              onchange: (e) => {
                const ids = [...hiddenIDs()].filter((id) => id !== entry.id);
                if (!e.target.checked) ids.push(entry.id);
                write(ids.length ? { hide: ids } : undefined);
              },
            }),
            h(
              'span',
              { class: 'grow' },
              h('strong', {}, name),
              ' ',
              h('span', { class: 'muted' }, elements.summaryOf(entry.element)),
            ),
            h(
              'a',
              { class: 'small', href: '#/edit' + entry.from.path },
              t('from “{page}”', { page: entry.from.title || entry.from.url }),
            ),
          ),
        );
      }
      return null;
    }
    if (ctx.pagePath)
      api
        .area(ctx.pagePath, field.name)
        .then((data) => {
          entries = data.entries || [];
          draw();
        })
        .catch(() => {
          entries = [];
          draw();
        });
    draw();
    return h(
      'div',
      { class: 'inherited-area' },
      h(
        'div',
        { class: 'row wrap inherited-head' },
        h('strong', { class: 'grow' }, t('From the pages above')),
        h('label', { class: 'check' }, none, ' ', t('Inherit nothing')),
      ),
      list,
      h('strong', { class: 'inherited-own' }, t('Elements of this page, below those')),
      elements.editor(obj, field.name, { ...ctx, elementIDs: true, elementTypes: field.types }, 0),
    );
  }

  // The value of a field as the form shows one it does not edit: a field a translation shows as its original has it.
  function shownValue(field, value) {
    if (isEmpty(value)) return '–';
    switch (field.type) {
      case 'date':
        return C.fmtDay(value);
      case 'datetime':
        return DATE.test(String(value)) ? C.fmtDay(value) : C.fmtDate(String(value));
      case 'boolean':
        return value === true ? t('Yes') : t('No');
      case 'select':
        return (Array.isArray(value) ? value : [value])
          .map((option) => (field.labels && field.labels[option]) || String(option))
          .join(', ');
      case 'tags':
        return Array.isArray(value) ? value.join(', ') : String(value);
      case 'references':
        return Array.isArray(value) ? value.map((ref) => String(ref).replace(/^ref:/, '')).join(', ') : String(value);
      case 'list':
        return Array.isArray(value) ? tn(value.length, '{n} entry', '{n} entries') : String(value);
      case 'elements':
        return Array.isArray(value) ? tn(value.length, '{n} element', '{n} elements') : String(value);
      case 'object': // its fields with a value, each with its label
        return (field.fields || [])
          .filter((inner) => isMapping(value) && !isEmpty(value[inner.name]))
          .map((inner) => (inner.label || inner.name) + ': ' + shownValue(inner, value[inner.name]))
          .join(' · ');
    }
    return typeof value === 'object' ? JSON.stringify(value) : String(value);
  }

  // A field of a translation that is the same in every language (ctx.shared: its names, the values of the original,
  // its language and the address of its editor): the value of the original, without an input.
  function sharedField(field, shared) {
    return h(
      'div',
      { class: 'schema-field shared', 'data-field': field.name, 'data-shared': '' },
      h('span', { class: 'schema-label' }, field.label || field.name),
      field.type === 'list'
        ? C.entries.shown(field, shared.values[field.name])
        : h('p', { class: 'shared-value' }, shownValue(field, shared.values[field.name])),
      h(
        'p',
        { class: 'muted small' },
        t('The same in every language: it comes from the original ({lang}).', { lang: shared.lang }),
        shared.link ? [' ', h('a', { href: shared.link }, t('Edit the original'))] : null,
      ),
    );
  }

  const TEXT_TYPES = new Set(['text', 'textarea', 'blocks']);

  // The text of a field in the original of a translation (ctx.original: its values, its language, and what they were
  // when the translation last followed them), folded beneath the input; null where the original has none.
  function originalText(field, original) {
    if (!original || !TEXT_TYPES.has(field.type)) return null;
    const now = original.values[field.name];
    const then = original.before ? original.before[field.name] : now;
    if ((typeof now !== 'string' || isEmpty(now)) && (typeof then !== 'string' || isEmpty(then))) return null;
    return originalNote(now, original.lang, then);
  }

  // The text of the original, folded; when it changed since the translation followed it (then), open, with what
  // changed marked.
  function originalNote(now, lang, then = now) {
    const before = typeof then === 'string' ? then : '';
    const after = typeof now === 'string' ? now : '';
    if (before === after) {
      return h(
        'details',
        { class: 'original-text' },
        h('summary', {}, t('Original ({lang})', { lang })),
        h('div', { class: 'original-body' }, after),
      );
    }
    return h(
      'details',
      { class: 'original-text changed', open: true },
      h('summary', {}, t('Changed in the original ({lang})', { lang })),
      h(
        'div',
        { class: 'original-body' },
        C.diffWords(before, after).map((run) =>
          run.op === 'same' ? run.text : h(run.op === 'add' ? 'ins' : 'del', {}, run.text),
        ),
      ),
    );
  }

  // ---- the layout of the form and the rules of a text (see schema/layout.go) ----------------------------------------

  // The counter of the characters of a text with a length (min_length, max_length), below its input, which names it;
  // update() follows the text. null for a field without a length.
  function lengthCounter(field, id) {
    if (field.min_length == null && field.max_length == null) return null;
    const el = h('p', { class: 'muted small field-count', id: id + '-count' });
    return {
      el,
      update(value) {
        const count = lengthOf(value || '');
        el.textContent =
          field.max_length != null
            ? t('{count} of at most {n} characters', { count, n: field.max_length })
            : t('{count} characters, at least {n}', { count, n: field.min_length });
        el.classList.toggle('over', field.max_length != null && count > field.max_length);
      },
    };
  }

  // The groups of a type as tabs (schema.TypeDef.Groups): a tab list above a panel for each, the panel of the tab
  // chosen shown, the choice kept for the type while the browser tab is open. panelOf(field) is the panel a field goes
  // in (that of the first group for one without a group or with one the type does not have); mark(counts) shows on
  // each tab how many problems its fields have; reveal(panel) chooses the tab of a panel. null for fewer than two.
  const TAB_KEY = 'camus.form.tab';
  function formTabs(td, idPrefix) {
    const groups = (td.groups || []).filter((group) => group && group.name);
    if (groups.length < 2) return null;
    const key = (td.title || '') + ':' + groups.map((group) => group.name).join(',');
    const stored = () => {
      try {
        return JSON.parse(sessionStorage.getItem(TAB_KEY) || '{}');
      } catch {
        return {};
      }
    };
    const list = h('div', { class: 'schema-tabs', role: 'tablist', 'aria-label': td.title || t('Fields') });
    const tabs = [];
    const panels = new Map();
    function choose(index, focus) {
      tabs.forEach(({ tab, panel }, i) => {
        tab.setAttribute('aria-selected', String(i === index));
        tab.tabIndex = i === index ? 0 : -1;
        panel.hidden = i !== index;
      });
      if (focus) tabs[index].tab.focus();
      try {
        sessionStorage.setItem(TAB_KEY, JSON.stringify({ ...stored(), [key]: groups[index].name }));
      } catch {
        /* storage blocked: the choice lasts as long as the form */
      }
    }
    groups.forEach((group, index) => {
      const tabId = idPrefix + 'tab-' + group.name;
      const panelId = idPrefix + 'panel-' + group.name;
      const badge = h('span', { class: 'tab-problems', hidden: true });
      const tab = h(
        'button',
        { type: 'button', role: 'tab', id: tabId, 'aria-controls': panelId, onclick: () => choose(index, false) },
        group.label || group.name,
        badge,
      );
      tab.addEventListener('keydown', (e) => {
        const to = {
          [C.i18n.forward]: index + 1,
          [C.i18n.backward]: index - 1,
          Home: 0,
          End: groups.length - 1,
        }[e.key];
        if (to === undefined) return;
        e.preventDefault();
        choose((to + groups.length) % groups.length, true);
      });
      const panel = h(
        'div',
        { class: 'schema-panel', role: 'tabpanel', id: panelId, 'aria-labelledby': tabId, 'data-group': group.name },
        group.help ? h('p', { class: 'muted small schema-group-help' }, group.help) : null,
      );
      list.append(tab);
      tabs.push({ tab, panel, badge });
      panels.set(group.name, panel);
    });
    const kept = groups.findIndex((group) => group.name === stored()[key]);
    choose(Math.max(kept, 0), false);
    return {
      list,
      panels: tabs.map(({ panel }) => panel),
      panelOf: (field) => panels.get(field.group) || tabs[0].panel,
      mark(counts) {
        tabs.forEach(({ badge }, i) => {
          const count = counts.get(groups[i].name) || 0;
          badge.hidden = !count;
          badge.textContent = count ? ' ' + tn(count, '{n} problem', '{n} problems') : '';
        });
      },
      reveal(panel) {
        const index = tabs.findIndex((tab) => tab.panel === panel);
        if (index >= 0 && panel.hidden) choose(index, false);
      },
    };
  }

  // revealField makes a place in the form visible: it chooses the tabs it lies in and opens the folds around it.
  function revealField(place) {
    for (
      let panel = place.closest('[role="tabpanel"]');
      panel;
      panel = panel.parentElement.closest('[role="tabpanel"]')
    )
      if (panel.hidden) {
        const tab = document.getElementById(panel.getAttribute('aria-labelledby'));
        if (tab) tab.click();
      }
    for (let fold = place.closest('details'); fold; fold = fold.parentElement && fold.parentElement.closest('details'))
      fold.open = true;
  }

  // fieldProblem: what is wrong with the value of a field that shows: empty where it is required (in an object, once
  // the object has a value: ctx.emptyObject), before the field it must not be before, a value against the form of its
  // kind, a text against its length and its pattern; '' where nothing is.
  function fieldProblem(field, obj, td, ctx) {
    const value = obj[field.name];
    if (field.required && isEmpty(value)) return ctx && ctx.emptyObject && ctx.emptyObject() ? '' : t('Required field');
    const condition = ctx && ctx.elementSiblings ? formConditionProblem(field, obj, ctx.elementSiblings()) : '';
    if (condition) return condition;
    const startValue = obj[field.not_before];
    if (field.not_before && !isEmpty(value) && !isEmpty(startValue)) {
      const a = toDate(startValue);
      const b = toDate(value);
      const start = a && !DATE.test(startValue) ? a : a && new Date(String(startValue) + 'T00:00:00');
      if (b && start && b < start) {
        const other = td.fields.find((g) => g.name === field.not_before);
        return t('Is earlier than “{field}”.', { field: (other && other.label) || field.not_before });
      }
    }
    return valueProblem(field, value);
  }

  // formConditionProblem is what keeps the condition of a field of a form from working, as publishing names it
  // (schema.FormConditionProblems), while it is typed: a field it names that the form does not have, an option the
  // choice it names does not offer; '' where nothing is. siblings are the other elements of the form.
  function formConditionProblem(field, obj, siblings) {
    const label = String(obj.when_field || '').trim();
    if (!label || !['when_field', 'when_values'].includes(field.name)) return '';
    const target = siblings.find(
      (other) => other && FORM_TARGETS.includes(other.type) && String(other.label || '').trim() === label,
    );
    if (field.name === 'when_field') return target ? '' : t('The form has no other field called so.');
    if (!target || target.type !== 'form-choice' || ['filled', 'empty', 'more', 'less'].includes(obj.when_is))
      return '';
    const options = String(target.options || '')
      .split('\n')
      .map((option) => option.trim().toLowerCase());
    const missing = String(obj[field.name] || '')
      .split('\n')
      .map((value) => value.trim())
      .find((value) => value && !options.includes(value.toLowerCase()));
    return missing ? t('“{field}” has no option “{option}”.', { field: label, option: missing }) : '';
  }

  // fieldBox is the box of a field of the form: its label, its input, the counter of its characters, the original's
  // text in a translation, its help and the place of its problem.
  function fieldBox(obj, field, ctx, hooks) {
    const problem = h('p', { class: 'field-problem', role: 'status', hidden: true });
    const id = (ctx.idPrefix || '') + 'sf-' + field.name;
    // a list has inputs of its own for every entry, an object for each of its fields, a choice of several a box for
    // every option, the other end of references the pages that name the page: its label names the group of them (see
    // js/entries.js, objectInput, choicesInput and referringInput)
    const grouped = ['list', 'object', 'referring'].includes(field.type) || (field.type === 'select' && field.multiple);
    const label = h(
      grouped ? 'span' : 'label',
      { class: 'schema-label', for: grouped ? null : id, id: grouped ? id + '-label' : null },
      field.label || field.name,
      field.required ? h('span', { class: 'req', title: t('Required field') }, ' *') : null,
    );
    // a text the AI service can write and revise (see ai.js)
    const writable = ctx.ai && ['text', 'textarea', 'blocks'].includes(field.type);
    const counter = lengthCounter(field, id);
    const input = widget(obj, field, ctx, hooks);
    const control = input.matches('input, textarea') ? input : input.querySelector('[id="' + id + '"]');
    if (counter && control) control.setAttribute('aria-describedby', counter.el.id);
    const wrapper = h(
      'div',
      { class: 'schema-field', 'data-field': field.name, 'data-width': field.width || null },
      writable
        ? h(
            'div',
            { class: 'schema-label-row' },
            label,
            C.ai.writeMenu(field, () => wrapper.querySelector('[id="' + id + '"]'), ctx.ai),
          )
        : label,
      input,
      counter ? counter.el : null,
      originalText(field, ctx.original),
      field.type === 'blocks'
        ? h(
            'p',
            { class: 'muted small' },
            t(
              'Enter begins a new paragraph; “## ”, “### ”, “> ”, “- ” or “1. ” at its start make it a heading, a subheading, a quote or a list. The bar above the paragraph has the marks, links, anchors, styles and tables.',
            ),
          )
        : null,
      field.help ? h('p', { class: 'muted small' }, field.help) : null,
      problem,
    );
    return { wrapper, problem, counter };
  }

  // schemaEditor(obj, typeDef, ctx): obj is the "fields" object of the model. In a translation ctx.shared names the
  // fields it shows as its original has them, and ctx.original holds the texts of the original. The fields stand in
  // the tabs of the groups of the type (formTabs), as wide as they say (schema.FieldDef.Width), each shown while its
  // condition holds (shownWith: with the values of the original the translation shares).
  function schemaEditor(obj, td, ctx) {
    // the metadata say so: a field of them has its path below "meta" (see js/formpreview.js, pathOf)
    const box = h('div', { class: 'schema', 'data-section': ctx.section || null });
    const tabs = formTabs(td, ctx.idPrefix || '');
    const wide = td.fields.some((field) => field.width && field.width !== '1/1');
    const holders = tabs ? tabs.panels : [box];
    for (const holder of holders) holder.classList.toggle('schema-grid', wide);
    if (wide) box.classList.add('schema-sized');
    if (tabs) box.append(tabs.list, ...tabs.panels);
    else if (td.groups && td.groups.length === 1 && td.groups[0].help)
      box.append(h('p', { class: 'muted small schema-group-help' }, td.groups[0].help));
    const holderOf = (field) => (tabs ? tabs.panelOf(field) : box);
    const problems = new Map();
    const wrappers = new Map();
    const counters = new Map();
    const watchers = [];
    const valuesNow = () => (ctx.shared ? { ...ctx.shared.values, ...obj } : obj);
    const refresh = () => {
      for (const watcher of watchers) watcher();
      const values = valuesNow();
      const counts = new Map();
      for (const field of td.fields) {
        const wrapper = wrappers.get(field.name);
        const visible = shownWith(field, values);
        if (wrapper) wrapper.hidden = !visible;
        const counter = counters.get(field.name);
        if (counter) counter.update(obj[field.name]);
        const el = problems.get(field.name);
        if (!el) continue; // a shared field: the original checks it
        const msg = visible ? fieldProblem(field, obj, td, ctx) : '';
        el.textContent = msg;
        el.hidden = !msg;
        if (msg && tabs) {
          const group = tabs.panelOf(field).dataset.group;
          counts.set(group, (counts.get(group) || 0) + 1);
        }
      }
      if (tabs) tabs.mark(counts);
    };
    for (const field of td.fields) {
      // the other end of references shows the pages that name the original itself, by the page (referringInput)
      if (ctx.shared && ctx.shared.names.has(field.name) && field.type !== 'referring') {
        const shared = sharedField(field, ctx.shared);
        if (field.width) shared.dataset.width = field.width;
        wrappers.set(field.name, shared);
        holderOf(field).append(shared);
        continue;
      }
      const { wrapper, problem, counter } = fieldBox(obj, field, ctx, {
        refresh,
        watch: (fn) => watchers.push(fn),
      });
      problems.set(field.name, problem);
      if (counter) counters.set(field.name, counter);
      wrappers.set(field.name, wrapper);
      holderOf(field).append(wrapper);
    }
    refresh();
    box.refresh = refresh; // for what changes the values beside the form (the cells of a row of entries)
    return box;
  }

  Object.assign(C, { schemaEditor, originalNote, fieldInput: widget, shownValue, revealField });
})();
