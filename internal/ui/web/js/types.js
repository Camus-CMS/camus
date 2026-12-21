// Types: the page types of the installation, source by source (Camus itself, then every extension), with their fields
// and how many pages have each. Administrators make an extension for types of their own and define its types here: a
// title, the fields (of the kinds a page shows by itself, see render.Env.Fields), the translations of their texts, and
// fields added to the types of other sources. The server keeps them in the types.yaml of the extension (types_api.go);
// they go live with the next publish, as every change to an extension does.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, i18n, icon, slug, state, t, tn, ui } = C;

  // The kinds of field the editor offers, each with what a page makes of it; depth counts the lists of entries and the
  // groups of fields (objects) the field is in, which go at most MAX_NESTING deep (as schema.MaxNesting). Content
  // elements are a field of their own in an entry or a group only: a page has them in its field "elements", which a
  // box of the type gives it.
  const MAX_NESTING = 3;
  function kinds(depth = 0) {
    return [
      ['text', t('Short text'), t('One line: a place, a name, a price. Shown with its label among the facts.')],
      [
        'textarea',
        t('Text of several lines'),
        t('Without formatting, shown as a paragraph. Named “teaser”, it is the short description on cards too.'),
      ],
      ['blocks', t('Running text'), t('Paragraphs, headings, lists and tables, written in the text editor.')],
      ['date', t('Date'), t('Shown written out, in the language of the page.')],
      ['datetime', t('Date and time'), t('Shown written out, in the language of the page.')],
      ['time', t('Time of day'), t('Hours and minutes, such as the opening hour. Shown as the language writes it.')],
      ['number', t('Number'), t('With a smallest and a largest value, if you like.')],
      ['range', t('Range'), t('A number chosen on a slider between a smallest and a largest value. Shown with a bar.')],
      ['boolean', t('Yes or no'), t('Shown as yes or no.')],
      ['select', t('Choice'), t('One of the options you name, one per line, or several of them.')],
      ['tags', t('Tags'), t('Short words, separated by commas.')],
      [
        'url',
        t('Link'),
        t('A web address, an e-mail address (mailto:…) or a page of the site. Shown as a button with the label.'),
      ],
      ['email', t('E-mail address'), t('Checked for its form. Shown as a link that writes to it.')],
      ['phone', t('Phone number'), t('Digits, spaces and + ( ) - / . Shown as a link that calls it.')],
      ['color', t('Color'), t('Chosen or typed as #1d5fa8. Shown with a swatch, and for the theme to use.')],
      ['image', t('Image'), t('An image of the media, shown with its description.')],
      ['references', t('References'), t('Pages or files of the site, shown as cards below the label.')],
      [
        'referring',
        t('Pages that name it'),
        t(
          'The pages of another type that name a page of this type in a field of references, such as the sessions of a speaker: shown as cards, and added or removed here as well as in those pages.',
        ),
      ],
      [
        'list',
        t('List of entries'),
        t('Entries with fields of their own, such as the members of a board: shown as cards, or as a table.'),
      ],
      [
        'object',
        t('Group of fields'),
        t('Fields that belong together, such as an address: kept together in the page and shown below the label.'),
      ],
      [
        'elements',
        t('Content elements'),
        t('Texts, images, buttons and more, added and arranged in the page as those of the page itself.'),
      ],
    ].filter(
      ([id]) =>
        (!NESTING.has(id) || depth < MAX_NESTING) &&
        (id !== 'elements' || depth > 0) &&
        // the other end of references belongs to a page, not to an entry or a group (see schema/referring.go)
        (id !== 'referring' || depth === 0),
    );
  }
  const NESTING = new Set(['list', 'object']); // the kinds that hold fields of their own
  // The kinds a translation has values of its own for, unless the field is the same in every language (see
  // schema.FieldDef.Translated); a group of fields, as a whole, where one of its fields is translated.
  const TRANSLATED = new Set(['text', 'textarea', 'blocks', 'tags', 'list', 'object', 'elements']);
  // kindLabel names a kind the editor offers; the others (a folder, a focal point …) are left unnamed.
  const kindLabel = (kind) => (kinds(1).find(([id]) => id === kind) || [])[1];

  // A name for a field from its label: letters, digits and _, beginning with a letter (schema.fieldNameRe).
  function fieldName(label, taken) {
    let name = slug(label)
      .replace(/[^a-z0-9]+/g, '_')
      .replace(/^_+|_+$/g, '');
    if (!/^[a-z]/.test(name)) name = 'field_' + name;
    name = name.slice(0, 60);
    let unique = name;
    for (let i = 2; taken.includes(unique); i++) unique = name + '_' + i;
    return unique;
  }
  // A name for a type or an extension from its title: small letters, digits and -, beginning with a letter.
  function typeName(title) {
    const name = slug(title)
      .replace(/[^a-z0-9-]+/g, '-')
      .replace(/^-+|-+$/g, '');
    return (/^[a-z]/.test(name) ? name : 't-' + name).slice(0, 32).replace(/-+$/, '');
  }

  // ---- the view --------------------------------------------------------------------------------------------------

  // view shows the types of every source with the number of their pages, drawn anew after every change.
  async function view(content) {
    const me = state.me;
    async function draw() {
      clear(content).append(h('p', { class: 'muted' }, t('Loading …')));
      let listing, sites;
      try {
        [listing, sites] = await Promise.all([api.types(), api.sites()]);
      } catch (e) {
        clear(content);
        ui.reportError(e, t('Loading the types'));
        return;
      }
      clear(content);
      coreTexts = (listing.sources.find((source) => source.name === 'core') || {}).translations || {};
      const all = allTypes(listing.sources);
      if (me.admin)
        content.append(
          h(
            'div',
            { class: 'row wrap types-head' },
            h(
              'p',
              { class: 'muted small grow' },
              t(
                'Types of your own live in an extension made here. Their pages show their fields by their kind, in every theme; a view of their own is not needed. Like every change to an extension, they go live with the next publish.',
              ),
            ),
            h(
              'button',
              {
                type: 'button',
                class: 'btn',
                'data-act': 'new-extension',
                onclick: async () => {
                  if (await extensionDialog(sites)) draw();
                },
              },
              icon('add'),
              t('New extension …'),
            ),
          ),
        );
      for (const source of listing.sources) content.append(sourceCard(source, listing.pages || {}, all, draw));
    }
    await draw();
  }

  // allTypes: every type of the installation by its name, with the source that defines it.
  function allTypes(sources) {
    const out = {};
    for (const source of sources)
      for (const [name, def] of Object.entries(source.types || {})) out[name] = { def, source };
    return out;
  }

  // coreTexts are the translations of the core and the language packs, which translate the texts of every source the
  // extension leaves untranslated, as the form of a page does (schema.Registry.Translations).
  let coreTexts = {};
  function textOf(source, text) {
    const own = i18n.themeText(source.translations, text);
    return own !== text ? own : i18n.themeText(coreTexts, text);
  }

  // sourceCard is the card of a source: its types and the types of others it adds fields to, with the buttons of an
  // administrator where the source is an extension made in the editorial UI.
  function sourceCard(source, pages, all, redraw) {
    const editable = state.me.admin && source.editable;
    const typeNames = Object.keys(source.types || {}).sort();
    const extended = Object.keys(source.extend || {}).sort();
    const card = { source, all, redraw };
    const rows = typeNames.map((name) => typeRow(card, name, pages[name] || 0));
    for (const name of extended) rows.push(extendRow(card, name));
    return h(
      'section',
      { class: 'card', 'data-source': source.name },
      h(
        'header',
        { class: 'card-head' },
        h('h3', {}, textOf(source, source.title), source.name !== 'core' ? [' ', h('code', {}, source.name)] : null),
        source.editable ? h('span', { class: 'chip', 'data-mark': 'own' }, t('Made here')) : null,
      ),
      h(
        'p',
        { class: 'muted small card-pad' },
        source.name === 'core'
          ? t('The types of Camus itself: every site has them.')
          : (source.used_by || []).length
            ? t('Used by {sites}', { sites: source.used_by.join(', ') })
            : t('No site uses it yet: choose it in the settings of a site.'),
      ),
      source.error ? h('div', { class: 'error-msg small card-pad' }, source.error) : null,
      rows.length
        ? h(
            'table',
            { class: 'table' },
            h(
              'thead',
              {},
              h(
                'tr',
                {},
                [t('Type'), t('Fields'), t('Pages'), ''].map((label) => h('th', {}, label)),
              ),
            ),
            h('tbody', {}, rows),
          )
        : h('p', { class: 'muted card-pad' }, t('No types yet.')),
      editable
        ? h(
            'footer',
            {},
            h(
              'div',
              { class: 'row wrap' },
              h(
                'button',
                {
                  type: 'button',
                  class: 'btn',
                  'data-act': 'new-type',
                  onclick: async () => {
                    if (await typeDialog(source, null)) redraw();
                  },
                },
                icon('add'),
                t('New type …'),
              ),
              h(
                'button',
                {
                  type: 'button',
                  class: 'btn',
                  'data-act': 'extend-type',
                  onclick: async () => {
                    if (await extendDialog(source, null, all)) redraw();
                  },
                },
                t('Add fields to a type …'),
              ),
            ),
          )
        : null,
    );
  }

  // fieldList names the fields of a type with their kinds, in the language of the UI, but not its content elements;
  // a dash where it has no other field.
  function fieldList(source, fields) {
    const shown = (fields || []).filter((field) => field.type !== 'elements');
    return shown.length
      ? shown
          .map((field) => {
            const label = textOf(source, field.label || field.name);
            return kindLabel(field.type) ? label + ' (' + kindLabel(field.type) + ')' : label;
          })
          .join(', ')
      : '–';
  }

  // typeRow is a type of the source of card ({source, all, redraw}), with the number of pages that have it.
  function typeRow(card, name, count) {
    const { source, redraw } = card;
    const def = source.types[name];
    const editable = state.me.admin && source.editable;
    return h(
      'tr',
      { 'data-type': name },
      h(
        'td',
        {},
        h('strong', {}, textOf(source, def.title || name)),
        ' ',
        h('code', {}, name),
        def.description ? h('div', { class: 'muted small' }, textOf(source, def.description)) : null,
      ),
      h('td', { class: 'small' }, fieldList(source, def.fields)),
      h('td', { class: 'type-count' }, count ? tn(count, '{n} page', '{n} pages') : '–'),
      h(
        'td',
        { class: 'actions' },
        editable
          ? [
              h(
                'button',
                {
                  type: 'button',
                  class: 'btn small',
                  'data-act': 'edit-type',
                  onclick: async () => {
                    if (await typeDialog(source, name)) redraw();
                  },
                },
                t('Edit …'),
              ),
              h(
                'button',
                {
                  type: 'button',
                  class: 'btn small danger-text',
                  'data-act': 'delete-type',
                  disabled: count > 0,
                  title: count ? t('Pages have this type.') : t('Delete'),
                  onclick: async () => {
                    if (await deleteType(source, name)) redraw();
                  },
                },
                icon('delete'),
                t('Delete'),
              ),
            ]
          : null,
      ),
    );
  }

  // extendRow is what the source of card adds to the type name of another one.
  function extendRow(card, name) {
    const { source, all, redraw } = card;
    const base = all[name];
    const title = base ? textOf(base.source, base.def.title || name) : name;
    const editable = state.me.admin && source.editable;
    return h(
      'tr',
      { 'data-extends': name },
      h('td', {}, t('Adds to {type}', { type: title }), ' ', h('code', {}, name)),
      h('td', { class: 'small' }, fieldList(source, source.extend[name].fields)),
      h('td', {}, ''),
      h(
        'td',
        { class: 'actions' },
        editable
          ? h(
              'button',
              {
                type: 'button',
                class: 'btn small',
                'data-act': 'edit-extend',
                onclick: async () => {
                  if (await extendDialog(source, name, all)) redraw();
                },
              },
              t('Edit …'),
            )
          : null,
      ),
    );
  }

  // ---- saving -----------------------------------------------------------------------------------------------------

  // save sends the whole types.yaml of the extension: its types, what it adds to others, its translations. A change
  // that would make pages fail at publishing is shown with them and saved only once confirmed. True once saved;
  // otherwise the message goes into msg.
  async function save(source, changed, msg) {
    const body = {
      types: changed.types || source.types,
      extend: changed.extend || source.extend,
      translations: changed.translations || source.translations || {},
      version: source.version || '',
    };
    msg.hidden = true;
    try {
      await api.saveTypes(source.name, body);
    } catch (e) {
      if (e.status !== 409 || e.data.code !== 'failing') return showError(msg, e);
      if (!(await confirmFailing(e.data))) return false;
      try {
        await api.saveTypes(source.name, { ...body, force: true });
      } catch (again) {
        return showError(msg, again);
      }
    }
    await C.reloadSites();
    ui.toast(t('Saved. The types go live with the next publish.'), 'success');
    return true;
  }

  // showError puts what the server answered into msg, with the problems it names.
  function showError(msg, e) {
    const problems = (e.data && e.data.problems) || [];
    const stale = e.data && e.data.code === 'stale';
    clear(msg).append(
      h(
        'div',
        {},
        stale ? t('The types were changed in the meantime. Open them again.') : e.message,
        problems.length
          ? h(
              'ul',
              {},
              problems.map((problem) => h('li', {}, problem)),
            )
          : null,
      ),
    );
    msg.hidden = false;
    return false;
  }

  // confirmFailing asks whether to save types that would make pages fail at publishing (a field made required that
  // they leave empty), and names those pages and why.
  function confirmFailing(data) {
    return ui.confirmDialog({
      title: t('Pages would fail at publishing'),
      message: tn(
        data.count,
        'One page would fail at publishing until it is changed. Save all the same?',
        '{n} pages would fail at publishing until they are changed. Save all the same?',
      ),
      content: h(
        'ul',
        { 'data-info': 'failing' },
        (data.pages || []).map((page) => h('li', {}, h('code', {}, page.path), ' – ' + page.problems.join('; '))),
      ),
      confirmLabel: t('Save all the same'),
    });
  }

  // deleteType deletes a type no page has, once confirmed; true once saved.
  async function deleteType(source, name) {
    const def = source.types[name];
    const sure = await ui.confirmDialog({
      title: t('Delete the type'),
      message: t('Delete the type “{title}”? No page has it.', { title: textOf(source, def.title || name) }),
      confirmLabel: t('Delete'),
      danger: true,
    });
    if (!sure) return false;
    const types = { ...source.types };
    delete types[name];
    const msg = h('div', {});
    if (await save(source, { types }, msg)) return true;
    ui.toast(msg.textContent, 'error');
    return false;
  }

  // ---- the dialogs ------------------------------------------------------------------------------------------------

  // typeDialog defines a new type of the extension (name null) or changes one: its title, name and description, its
  // fields, whether its pages have content elements, and the translations of its texts. True once saved.
  async function typeDialog(source, name) {
    const def = name ? source.types[name] : null;
    const isNew = !def;
    const title = h('input', { type: 'text', value: def ? def.title : '', 'data-input': 'type-title' });
    const nameInput = h('input', {
      type: 'text',
      value: name || '',
      disabled: !isNew,
      'data-input': 'type-name',
      pattern: '[a-z][a-z0-9\\-]{0,31}',
    });
    let nameTouched = !isNew;
    nameInput.addEventListener('input', () => (nameTouched = true));
    title.addEventListener('input', () => {
      if (!nameTouched) nameInput.value = typeName(title.value);
    });
    const description = h('input', { type: 'text', value: def ? def.description || '' : '' });
    const starting = def
      ? def.fields
      : [
          { name: 'teaser', label: t('Short description'), type: 'textarea' },
          { name: 'image', label: t('Image'), type: 'image' },
          { name: 'body', label: t('Text'), type: 'blocks' },
        ];
    // the fields offer the tabs, which are made first
    let fields = null;
    const groups = groupsEditor((def && def.groups) || [], () => fields && fields.refresh());
    fields = fieldsEditor(starting || [], { required: true, isNew, groups: () => groups.value() });
    const elementsBox = h('input', {
      type: 'checkbox',
      checked: !!(def && def.fields.some((field) => field.type === 'elements')),
      'data-input': 'elements',
    });
    const translations = translationsEditor(source, () => [
      title.value,
      description.value,
      ...groups.texts(),
      ...fields.texts(),
    ]);
    const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
    const dialog = ui.modal({
      title: isNew ? t('New type') : t('Type {name}', { name }),
      wide: true,
      content: [
        h(
          'div',
          { 'data-section': 'type' },
          h('label', { class: 'stack' }, t('Title'), title),
          h(
            'label',
            { class: 'stack' },
            t('Name'),
            nameInput,
            h('span', { class: 'muted small' }, t('The type of its pages, in their files. It cannot change later.')),
          ),
          h('label', { class: 'stack' }, t('Description'), description),
          h('h3', {}, t('Tabs')),
          groups.el,
          h('h3', {}, t('Fields')),
          fields.el,
          h('label', { class: 'check' }, elementsBox, ' ', t('Its pages have content elements below the fields')),
          translations.el,
        ),
        msg,
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(false) },
        {
          label: t('Save'),
          kind: 'primary',
          onClick: async (close) => {
            const typeId = nameInput.value.trim();
            const own = fields.value().filter((field) => field.type !== 'elements');
            if (elementsBox.checked) own.push({ name: 'elements', label: 'Content elements', type: 'elements' });
            const types = { ...source.types };
            if (isNew && types[typeId]) return showError(msg, new Error(t('There is a type of the name already.')));
            const tabs = groups.value();
            types[typeId] = {
              title: title.value.trim(),
              description: description.value.trim(),
              groups: tabs.length ? tabs : undefined,
              fields: own,
            };
            if (await save(source, { types, translations: translations.value() }, msg)) close(true);
          },
        },
      ],
    });
    translations.watch(dialog.body);
    return (await dialog.closed) === true;
  }

  // extendDialog adds fields to a type of another source (name null: one chosen in the dialog), or changes or removes
  // those the extension adds to it. They cannot be required: the pages written without them would fail.
  async function extendDialog(source, name, all) {
    const choice = h(
      'select',
      { 'data-input': 'extend-type', disabled: !!name },
      Object.keys(all)
        // a type it adds to already is changed from its line in the list
        .filter(
          (typeId) => all[typeId].source.name !== source.name && (typeId === name || !(source.extend || {})[typeId]),
        )
        .sort()
        .map((typeId) =>
          h(
            'option',
            { value: typeId, selected: typeId === name },
            textOf(all[typeId].source, all[typeId].def.title || typeId) + ' (' + typeId + ')',
          ),
        ),
    );
    const base = () => (all[choice.value] || {}).def || { fields: [] };
    // a text of the type, in the language of the editor
    const inBase = (text) => (all[choice.value] && text ? textOf(all[choice.value].source, text) : text);
    const fields = fieldsEditor(name ? source.extend[name].fields : [], {
      required: false,
      isNew: !name,
      // the fields of the type itself, which the added ones can stand after, and its tabs
      reserved: () => base().fields.map((field) => field.name),
      places: () =>
        base().fields.map((field) => ({ name: field.name, label: inBase(field.label), group: field.group })),
      groups: () => (base().groups || []).map((group) => ({ ...group, label: inBase(group.label) })),
    });
    choice.addEventListener('change', () => fields.refresh());
    const translations = translationsEditor(source, () => fields.texts());
    const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
    const dialog = ui.modal({
      title: t('Add fields to a type'),
      wide: true,
      content: [
        h(
          'div',
          { 'data-section': 'extend' },
          h('label', { class: 'stack' }, t('Type'), choice),
          h(
            'p',
            { class: 'muted small' },
            t(
              'Its pages show the fields by their kind, after what the view of the type shows. Added fields cannot be required: the pages written without them would fail.',
            ),
          ),
          fields.el,
          translations.el,
        ),
        msg,
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(false) },
        {
          label: t('Save'),
          kind: 'primary',
          onClick: async (close) => {
            const extend = { ...source.extend };
            const added = fields.value();
            if (added.length) extend[choice.value] = { fields: added };
            else delete extend[choice.value];
            if (await save(source, { extend, translations: translations.value() }, msg)) close(true);
          },
        },
      ],
    });
    translations.watch(dialog.body);
    return (await dialog.closed) === true;
  }

  // extensionDialog makes an extension for types of one's own, and chooses it for the sites ticked. True once made.
  async function extensionDialog(sites) {
    const title = h('input', { type: 'text', 'data-input': 'extension-title' });
    const nameInput = h('input', { type: 'text', 'data-input': 'extension-name' });
    let nameTouched = false;
    nameInput.addEventListener('input', () => (nameTouched = true));
    title.addEventListener('input', () => {
      if (!nameTouched) nameInput.value = typeName(title.value);
    });
    const description = h('input', { type: 'text' });
    const boxes = sites.map((site) => [site, h('input', { type: 'checkbox', 'data-site': site.name })]);
    const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
    const dialog = ui.modal({
      title: t('New extension'),
      content: [
        h(
          'div',
          { 'data-section': 'new-extension' },
          h(
            'p',
            { class: 'muted small' },
            t('An extension holds types of your own. A site has them once it uses the extension.'),
          ),
          h('label', { class: 'stack' }, t('Title'), title),
          h('label', { class: 'stack' }, t('Name'), nameInput),
          h('label', { class: 'stack' }, t('Description'), description),
          boxes.length
            ? h(
                'fieldset',
                {},
                h('legend', {}, t('Used by')),
                h(
                  'div',
                  { class: 'type-sites' },
                  boxes.map(([site, box]) => h('label', { class: 'check' }, box, ' ', site.title || site.name)),
                ),
              )
            : null,
        ),
        msg,
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(false) },
        {
          label: t('Make'),
          kind: 'primary',
          onClick: async (close) => {
            msg.hidden = true;
            const name = nameInput.value.trim();
            try {
              await api.makeExtension({
                name,
                title: title.value.trim(),
                description: description.value.trim(),
                sites: boxes.filter(([, box]) => box.checked).map(([site]) => site.name),
              });
            } catch (e) {
              return showError(msg, e);
            }
            await C.reloadSites();
            ui.toast(t('Extension “{title}” made.', { title: title.value.trim() }), 'success');
            close(true);
          },
        },
      ],
    });
    return (await dialog.closed) === true;
  }

  // ---- the tabs of a type ----------------------------------------------------------------------------------------

  // groupsEditor edits the groups of a type, the tabs of its form (schema.TypeDef.Groups): a label and a help text on a
  // line each. A new tab gets its name from its label once the label is entered, and keeps it, as the fields in it
  // name it. value() is the list, texts() the texts in it to translate; changed is called when a tab is added,
  // removed, moved or named, so that the fields offer the tabs as they are.
  function groupsEditor(groups, changed) {
    const list = h('div', { class: 'type-groups', 'data-list': 'groups' });
    const rows = [];
    function redraw() {
      clear(list).append(...rows.map((row) => row.el));
      rows.forEach((row, i) => row.place(i, rows.length));
      changed();
    }
    const move = (row, by) => {
      const to = rows.indexOf(row) + by;
      if (to < 0 || to >= rows.length) return;
      rows.splice(rows.indexOf(row), 1);
      rows.splice(to, 0, row);
      redraw();
    };
    function add(group) {
      const row = groupRow(group, {
        taken: () => rows.map((other) => other.name()),
        move: (by) => move(row, by),
        remove: () => {
          rows.splice(rows.indexOf(row), 1);
          redraw();
        },
        named: changed,
      });
      rows.push(row);
      redraw();
      return row;
    }
    for (const group of groups) add(group);
    const addButton = h(
      'button',
      { type: 'button', class: 'btn small', 'data-act': 'add-group', onclick: () => add({}).focus() },
      icon('add'),
      t('Add a tab'),
    );
    return {
      el: h(
        'div',
        {},
        h(
          'p',
          { class: 'muted small' },
          t('With two tabs or more, the form shows the fields in tabs. A field without a tab is in the first.'),
        ),
        list,
        h('div', { class: 'row' }, addButton),
      ),
      value: () => rows.map((row) => row.value()).filter((group) => group.name && group.label),
      texts: () => rows.flatMap((row) => row.texts()),
    };
  }

  // groupRow is one tab of groupsEditor; actions has taken (the names of all tabs), move, remove and named (the tab
  // got its name).
  function groupRow(group, actions) {
    let name = group.name || '';
    const label = h('input', { type: 'text', value: group.label || '', 'data-input': 'group-label' });
    label.setAttribute('aria-label', t('Label of the tab'));
    label.placeholder = t('Label, e.g. Applying');
    const help = h('input', { type: 'text', value: group.help || '', 'data-input': 'group-help' });
    help.setAttribute('aria-label', t('Help text of the tab'));
    help.placeholder = t('Help text (optional)');
    const nameOf = () => {
      if (!name && label.value.trim()) {
        name = fieldName(label.value, actions.taken());
        actions.named();
      }
      return name;
    };
    label.addEventListener('change', nameOf);
    const up = h('button', { type: 'button', class: 'icon', title: t('Move up'), onclick: () => actions.move(-1) });
    up.append(icon('arrow-up'));
    const down = h('button', { type: 'button', class: 'icon', title: t('Move down'), onclick: () => actions.move(1) });
    down.append(icon('arrow-down'));
    const remove = h(
      'button',
      { type: 'button', class: 'icon', title: t('Remove'), 'data-act': 'remove-group', onclick: actions.remove },
      icon('delete'),
    );
    return {
      el: h('div', { class: 'type-group row wrap', 'data-group': name }, label, help, up, down, remove),
      name: () => name,
      focus: () => label.focus(),
      place(i, count) {
        up.disabled = i === 0;
        down.disabled = i === count - 1;
      },
      value: () => ({ name: nameOf(), label: label.value.trim(), help: help.value.trim() || undefined }),
      texts: () => [label.value, help.value],
    };
  }

  // ---- the fields of a type ---------------------------------------------------------------------------------------

  // fieldsEditor edits a list of fields: label, kind and (opts.required) whether it is required on a line, whether it
  // is the same in every language, the fields of the entries of a list, the rest behind "More": its name (only while
  // it is new: the pages hold their values under it), a help text, the options of a choice, the bounds of a number,
  // what references name, the property of schema.org. value() is the list, texts() the texts in it to translate.
  // opts.reserved gives the names the fields cannot have besides those of the others; opts.depth the lists of entries
  // the fields are in (0: the fields of a type).
  function fieldsEditor(fields, opts) {
    const list = h('div', { class: 'type-fields', 'data-list': opts.depth ? 'entry-fields' : 'fields' });
    const rows = [];
    // refresh offers each field the tabs and the fields beside it as they are now
    const refresh = () => rows.forEach((row) => row.refresh());
    function redraw() {
      clear(list).append(...rows.map((row) => row.el));
      rows.forEach((row, i) => row.place(i, rows.length));
      refresh();
    }
    list.addEventListener('change', refresh);
    function add(field, isNew) {
      const row = fieldRow(field, isNew, opts, {
        taken: () => [...rows.map((other) => other.name()), ...(opts.reserved ? opts.reserved() : [])],
        siblings: () => rows.filter((other) => other !== row).map((other) => other.peek()),
        move: (by) => {
          const from = rows.indexOf(row);
          const to = from + by;
          if (to < 0 || to >= rows.length) return;
          rows.splice(from, 1);
          rows.splice(to, 0, row);
          redraw();
        },
        remove: () => {
          rows.splice(rows.indexOf(row), 1);
          redraw();
        },
      });
      rows.push(row);
      redraw();
      return row;
    }
    // the content elements of the pages of a type are a box of the type; those of an entry or a group are fields
    for (const field of fields.filter((field) => field.type !== 'elements' || opts.depth)) add(field, opts.isNew);
    const addButton = h(
      'button',
      {
        type: 'button',
        class: 'btn small',
        'data-act': 'add-field',
        onclick: () => add({ label: '', type: 'text' }, true).focus(),
      },
      icon('add'),
      t('Add a field'),
    );
    return {
      el: h('div', {}, list, h('div', { class: 'row' }, addButton)),
      value: () => rows.map((row) => row.value()).filter((field) => field.label || field.name),
      texts: () => rows.flatMap((row) => row.texts()),
      refresh,
    };
  }

  // fieldRow is one field of fieldsEditor; actions has taken (the names of all fields), siblings (the other fields as
  // peek gives them), move and remove.
  function fieldRow(field, isNew, opts, actions) {
    const label = h('input', { type: 'text', value: field.label || '', 'data-input': 'label' });
    label.setAttribute('aria-label', t('Label'));
    label.placeholder = t('Label, e.g. Place');
    const kind = h(
      'select',
      { 'data-input': 'kind', 'aria-label': t('Kind') },
      kinds(opts.depth).map(([id, text]) => h('option', { value: id, selected: id === field.type }, text)),
    );
    const hint = h('div', { class: 'muted small' });
    // checked: a translation shows the value of the original (translate: false)
    const same = h('input', { type: 'checkbox', checked: field.translate === false, 'data-input': 'same' });
    const sameLabel = h('label', { class: 'check' }, same, ' ', t('Same in every language'));
    const required = h('input', { type: 'checkbox', checked: !!field.required, 'data-input': 'required' });
    const requiredLabel = opts.required ? h('label', { class: 'check' }, required, ' ', t('Required')) : null;
    const nameInput = h('input', { type: 'text', value: field.name || '', disabled: !isNew, 'data-input': 'name' });
    let nameTouched = !isNew || !!field.name;
    nameInput.addEventListener('input', () => (nameTouched = true));
    const others = () => actions.taken().filter((taken) => taken !== nameInput.value);
    label.addEventListener('input', () => {
      if (!nameTouched) nameInput.value = fieldName(label.value, others());
    });
    const help = h('input', { type: 'text', value: field.help || '', 'data-input': 'help' });
    const extra = kindExtras(field, { isNew, depth: opts.depth || 0 });
    const layout = formExtras(field, opts, actions.siblings);
    const up = h('button', { type: 'button', class: 'icon', title: t('Move up'), onclick: () => actions.move(-1) });
    up.append(icon('arrow-up'));
    const down = h('button', { type: 'button', class: 'icon', title: t('Move down'), onclick: () => actions.move(1) });
    down.append(icon('arrow-down'));
    const remove = h(
      'button',
      { type: 'button', class: 'icon', title: t('Remove'), 'data-act': 'remove-field', onclick: actions.remove },
      icon('delete'),
    );
    const showKind = () => {
      hint.textContent = (kinds(opts.depth).find(([id]) => id === kind.value) || ['', '', ''])[2];
      sameLabel.hidden = !TRANSLATED.has(kind.value);
      // the other end of references holds no value of its own that could be required
      if (requiredLabel) requiredLabel.hidden = kind.value === 'referring';
      extra.show(kind.value);
      layout.show(kind.value);
    };
    kind.addEventListener('change', showKind);
    showKind();
    const el = h(
      'div',
      { class: 'type-field card-pad', 'data-field': field.name || '' },
      h('div', { class: 'row wrap' }, label, kind, requiredLabel, sameLabel, up, down, remove),
      hint,
      extra.entries,
      h(
        'details',
        {},
        h('summary', {}, t('More')),
        h(
          'div',
          { class: 'type-more' },
          h(
            'label',
            { class: 'stack' },
            t('Name'),
            nameInput,
            h('span', { class: 'muted small' }, t('The pages hold the value under it. It cannot change once saved.')),
          ),
          h('label', { class: 'stack' }, t('Help text'), help),
          extra.el,
          layout.el,
        ),
      ),
    );
    return {
      el,
      name: () => nameInput.value.trim(),
      focus: () => label.focus(),
      place(i, count) {
        up.disabled = i === 0;
        down.disabled = i === count - 1;
      },
      refresh: () => layout.refresh(),
      // peek is what a condition of another field can name of this one: its name (made from the label while it has
      // none), label and kind, and the options of a choice
      peek: () => ({
        name: nameInput.value.trim() || (label.value.trim() ? fieldName(label.value, others()) : ''),
        label: label.value.trim(),
        type: kind.value,
        ...(kind.value === 'select' ? extra.value('select') : {}),
      }),
      value() {
        if (!nameInput.value.trim() && label.value.trim()) nameInput.value = fieldName(label.value, others());
        return {
          name: nameInput.value.trim(),
          label: label.value.trim(),
          type: kind.value,
          required: opts.required && required.checked && kind.value !== 'referring',
          translate: TRANSLATED.has(kind.value) && same.checked ? false : undefined,
          help: help.value.trim(),
          ...extra.value(kind.value),
          ...layout.value(kind.value),
        };
      },
      texts: () => [label.value, help.value, ...extra.texts(kind.value), ...layout.texts(kind.value)],
    };
  }

  // kindExtras are the settings of a field that belong to its kind: the options of a choice (one per line, by their
  // labels: a new one gets a value made from its label, an old one keeps its own), the bounds of a number, what a list
  // of references names, and for every kind the property of schema.org it gives; el holds them. A list of entries has
  // the tabs and the fields of an entry and how many entries there may be, in entries, shown beneath the field (not
  // behind "More").
  // isNew: whether the field is new (the names of its entries' fields can be chosen); depth: as fieldsEditor has it.
  // The fields of an entry are made once the field is a list, so that no other field carries a hidden editor of them.
  function kindExtras(field, { isNew, depth }) {
    const options = (field.options || []).map((value) => ({ value, label: (field.labels || {})[value] || value }));
    const optionsInput = h('textarea', {
      rows: 4,
      'data-input': 'options',
      value: options.map((option) => option.label).join('\n'),
    });
    const multiple = h('input', { type: 'checkbox', checked: !!field.multiple, 'data-input': 'multiple' });
    const min = h('input', { type: 'number', value: field.min ?? '', 'data-input': 'min' });
    const max = h('input', { type: 'number', value: field.max ?? '', 'data-input': 'max' });
    const step = h('input', { type: 'number', min: '0', step: 'any', value: field.step ?? '', 'data-input': 'step' });
    const only = h(
      'select',
      { 'data-input': 'only' },
      [
        ['', t('Pages and files')],
        ['page', t('Pages only')],
        ['media', t('Files only')],
      ].map(([value, text]) => h('option', { value, selected: value === (field.only || '') }, text)),
    );
    const refTypes = h('input', { type: 'text', value: (field.types || []).join(', '), 'data-input': 'types' });
    const of = h('input', { type: 'text', value: field.of || '', placeholder: 'session.speakers', 'data-input': 'of' });
    const schemaInput = h('input', { type: 'text', value: field.schema || '', placeholder: 'offers.url' });
    let entryFields = null;
    let entryGroups = null;
    let shownKind = field.type;
    const fewest = h('input', { type: 'number', min: '0', value: field.min ?? '', 'data-input': 'list-min' });
    const most = h('input', { type: 'number', min: '1', max: '100', value: field.max ?? '', 'data-input': 'list-max' });
    // the fields of the entries of a list, with their tabs, or those of a group of fields
    const entriesTitle = h('strong', {}, t('Fields of an entry'));
    const entries = h('div', { class: 'type-entries' }, entriesTitle);
    const parts = {
      select: h(
        'div',
        {},
        h('label', { class: 'stack' }, t('Options, one per line'), optionsInput),
        h('label', { class: 'check' }, multiple, ' ', t('Several can be chosen (boxes to tick)')),
      ),
      number: h(
        'div',
        { class: 'row wrap' },
        h('label', { class: 'stack' }, t('Smallest value'), min),
        h('label', { class: 'stack' }, t('Largest value'), max),
        h('label', { class: 'stack' }, t('Steps of'), step),
      ),
      list: h(
        'div',
        { class: 'row wrap' },
        h('label', { class: 'stack' }, t('Fewest entries'), fewest),
        h('label', { class: 'stack' }, t('Most entries (up to 100)'), most),
      ),
      references: h(
        'div',
        { class: 'row wrap' },
        h('label', { class: 'stack' }, t('What it names'), only),
        h('label', { class: 'stack' }, t('Only pages of these types (names, with commas)'), refTypes),
      ),
      referring: h(
        'div',
        {},
        h(
          'label',
          { class: 'stack' },
          t('The field of references it is the other end of: the type, a dot, the field'),
          of,
        ),
      ),
    };
    // what a field of references names, and the field of references a field "referring" is the other end of
    const linked = (kind) => {
      if (kind === 'referring') return { of: of.value.trim() || undefined };
      if (kind !== 'references') return {};
      const named = refTypes.value
        .split(',')
        .map((name) => name.trim())
        .filter(Boolean);
      return { only: only.value || undefined, types: named.length ? named : undefined };
    };
    const lines = () =>
      optionsInput.value
        .split('\n')
        .map((line) => line.trim())
        .filter(Boolean);
    return {
      el: h(
        'div',
        {},
        Object.values(parts),
        h('label', { class: 'stack' }, t('Property of schema.org (optional)'), schemaInput),
      ),
      entries,
      show(kind) {
        // a range has the bounds and the step of a number
        for (const [id, part] of Object.entries(parts)) part.hidden = id !== (kind === 'range' ? 'number' : kind);
        shownKind = kind;
        entries.hidden = !NESTING.has(kind);
        if (NESTING.has(kind) && !entryFields) {
          // the fields offer the tabs of an entry, which are made first; a group of fields has none
          entryGroups = groupsEditor(field.groups || [], () => entryFields && entryFields.refresh());
          entryFields = fieldsEditor(field.fields || [], {
            required: true,
            isNew,
            depth: depth + 1,
            groups: () => (shownKind === 'list' ? entryGroups.value() : []),
          });
          entries.append(
            h('div', { class: 'type-entry-tabs' }, h('span', {}, t('Tabs of an entry')), entryGroups.el),
            entryFields.el,
          );
        }
        if (entryFields) {
          entriesTitle.textContent = kind === 'object' ? t('Fields of the group') : t('Fields of an entry');
          entries.querySelector('.type-entry-tabs').hidden = kind !== 'list';
          entryFields.refresh();
        }
      },
      value(kind) {
        const out = { schema: schemaInput.value.trim() || undefined };
        if (kind === 'select') {
          const values = [];
          out.labels = {};
          for (const line of lines()) {
            const known = options.find((option) => option.label === line || option.value === line);
            const value = known ? known.value : slug(line) || line;
            if (values.includes(value)) continue;
            values.push(value);
            out.labels[value] = line;
          }
          out.options = values;
          out.multiple = multiple.checked || undefined;
          // the colors of the options, which a file written by hand may give them, stay with those still there
          const colors = Object.entries(field.colors || {}).filter(([value]) => values.includes(value));
          if (colors.length && !out.multiple) out.colors = Object.fromEntries(colors);
        }
        if (kind === 'number' || kind === 'range')
          Object.assign(out, { min: numberOf(min), max: numberOf(max), step: numberOf(step) });
        if (kind === 'object') out.fields = entryFields.value();
        // the elements a list of elements holds, which a file written by hand may name, stay as they are
        if (kind === 'elements' && field.types && field.types.length) out.types = field.types;
        if (kind === 'list') {
          const tabs = entryGroups.value();
          Object.assign(out, {
            min: numberOf(fewest),
            max: numberOf(most),
            groups: tabs.length ? tabs : undefined,
            fields: entryFields.value(),
          });
        }
        return Object.assign(out, linked(kind));
      },
      texts: (kind) => {
        if (kind === 'select') return lines();
        if (kind === 'list') return [...entryGroups.texts(), ...entryFields.texts()];
        return kind === 'object' ? entryFields.texts() : [];
      },
    };
  }

  // ---- the field in the form --------------------------------------------------------------------------------------

  // The widths a field can have beside the others in the form (schema.Widths), with their names.
  function widths() {
    return [
      ['', t('Full width')],
      ['1/2', t('Half')],
      ['1/3', t('A third')],
      ['2/3', t('Two thirds')],
      ['1/4', t('A quarter')],
      ['3/4', t('Three quarters')],
    ];
  }
  // The kinds that have a placeholder, a length, and those a condition can name (see schema/layout.go).
  const PLACEHOLDER_KINDS = new Set(['text', 'textarea', 'url', 'number', 'email', 'phone']);
  const LENGTH_KINDS = new Set(['text', 'textarea']);
  const CONDITION_KINDS = new Set(['text', 'select', 'boolean', 'number', 'range']);
  const numberOf = (input) => (input.value === '' ? undefined : Number(input.value));

  // formExtras are the settings of a field for the form of a page (schema/layout.go): the tab it is in (opts.groups()
  // gives the tabs of the type, or of an entry for the fields of an entry), where it stands among the fields of a type
  // of another source it is added to (opts.places()), its width, the placeholder of its input, the length and the
  // pattern of a text, and when it shows (conditionEditor, siblings() gives the fields beside it).
  function formExtras(field, opts, siblings) {
    const { groups, places } = opts;
    let group = field.group || '';
    const tab = h('select', { 'data-input': 'group' });
    tab.addEventListener('change', () => {
      group = tab.value;
      drawPlaces();
    });
    const tabLabel = h('label', { class: 'stack' }, t('Tab'), tab);
    // where a field added to a type of another source stands in its tab (schema.FieldDef.After, Before): at the end,
    // or right after a field of the type there (places() gives them); a place before one, as types.yaml may say it,
    // is kept
    let spot = field.after ? 'after:' + field.after : field.before ? 'before:' + field.before : '';
    const place = h('select', { 'data-input': 'place' });
    place.addEventListener('change', () => (spot = place.value));
    const placeLabel = h('label', { class: 'stack', hidden: !places }, t('Stands'), place);
    function drawPlaces() {
      if (!places) return;
      const offered = tabs();
      const current = offered.some((other) => other.name === group) ? group : (offered[0] || {}).name;
      const choices = [['', t('At the end')]];
      for (const other of places())
        if (!offered.length || (other.group || offered[0].name) === current)
          choices.push(['after:' + other.name, t('After “{field}”', { field: other.label || other.name })]);
      if (spot && !choices.some(([value]) => value === spot)) choices.push([spot, spot.replace(':', ' ')]);
      clear(place).append(...choices.map(([value, text]) => h('option', { value, selected: value === spot }, text)));
    }
    const own = field.width === '1/1' ? '' : field.width || '';
    const width = h(
      'select',
      { 'data-input': 'width' },
      widths().map(([value, text]) => h('option', { value, selected: value === own }, text)),
    );
    const placeholder = h('input', { type: 'text', value: field.placeholder || '', 'data-input': 'placeholder' });
    const placeholderLabel = h('label', { class: 'stack' }, t('Placeholder'), placeholder);
    const minLength = h('input', {
      type: 'number',
      min: '0',
      value: field.min_length ?? '',
      'data-input': 'min-length',
    });
    const maxLength = h('input', {
      type: 'number',
      min: '1',
      value: field.max_length ?? '',
      'data-input': 'max-length',
    });
    const lengths = h(
      'div',
      { class: 'row wrap' },
      h('label', { class: 'stack' }, t('Fewest characters'), minLength),
      h('label', { class: 'stack' }, t('Most characters'), maxLength),
    );
    const pattern = h('input', { type: 'text', value: field.pattern || '', 'data-input': 'pattern' });
    const patternLabel = h(
      'label',
      { class: 'stack' },
      t('Pattern'),
      pattern,
      h('span', { class: 'muted small' }, t('A regular expression the whole text matches, such as [A-Z]{2}-[0-9]{4}.')),
    );
    const condition = conditionEditor(field, siblings);
    const tabs = () => (groups ? groups() : []);
    return {
      el: h(
        'fieldset',
        { class: 'type-layout' },
        h('legend', {}, t('In the form')),
        h(
          'div',
          { class: 'row wrap' },
          tabLabel,
          placeLabel,
          h('label', { class: 'stack' }, t('Width'), width),
          placeholderLabel,
        ),
        lengths,
        patternLabel,
        condition.el,
      ),
      show(kind) {
        placeholderLabel.hidden = !PLACEHOLDER_KINDS.has(kind);
        lengths.hidden = !LENGTH_KINDS.has(kind);
        patternLabel.hidden = kind !== 'text';
      },
      refresh() {
        const offered = tabs();
        tabLabel.hidden = !offered.length;
        // a field without a tab, or in one no longer there, is in the first
        const current = offered.some((other) => other.name === group) ? group : (offered[0] || {}).name;
        clear(tab).append(
          ...offered.map((other) => h('option', { value: other.name, selected: other.name === current }, other.label)),
        );
        drawPlaces();
        condition.refresh();
      },
      value(kind) {
        const text = (input, kinds) => (kinds.has(kind) ? input.value.trim() || undefined : undefined);
        return {
          group: tabs().length ? tab.value || undefined : undefined,
          width: width.value || undefined,
          placeholder: text(placeholder, PLACEHOLDER_KINDS),
          min_length: LENGTH_KINDS.has(kind) ? numberOf(minLength) : undefined,
          max_length: LENGTH_KINDS.has(kind) ? numberOf(maxLength) : undefined,
          pattern: kind === 'text' ? pattern.value.trim() || undefined : undefined,
          when: condition.value(),
          after: spot.startsWith('after:') ? spot.slice('after:'.length) : undefined,
          before: spot.startsWith('before:') ? spot.slice('before:'.length) : undefined,
        };
      },
      texts: (kind) => (PLACEHOLDER_KINDS.has(kind) ? [placeholder.value] : []),
    };
  }

  // The comparisons a condition makes on a field by its kind (schema.Condition): one of the values, none of them,
  // more or less than a number, filled in, empty. A yes or no is only yes or no, a field of a kind whose value it does
  // not compare, an image or a list say, only filled in or empty.
  function comparisons(kind) {
    const all = [
      ['one-of', t('one of')],
      ['none-of', t('none of')],
      ['more', t('more than')],
      ['less', t('less than')],
      ['filled', t('filled in')],
      ['empty', t('empty')],
    ];
    if (kind === 'boolean') return [];
    if (!CONDITION_KINDS.has(kind)) return all.filter(([is]) => is === 'filled' || is === 'empty');
    return kind === 'number' || kind === 'range' ? all : all.filter(([is]) => is !== 'more' && is !== 'less');
  }

  // conditionRows are the conditions of a field (schema.FieldDef.When) as the editor shows them, one comparison a line:
  // {name, is, values}. A field named with one of and more than, say, makes two lines; a yes or no is "is".
  function conditionRows(when) {
    const rows = [];
    for (const [name, condition] of Object.entries(when || {})) {
      const is = (condition.is || []).map(String);
      const not = (condition.not || []).map(String);
      if (is.length === 1 && is[0] === '') rows.push({ name, is: 'empty', values: [] });
      else if (is.length) rows.push({ name, is: 'one-of', values: is });
      if (not.length === 1 && not[0] === '') rows.push({ name, is: 'filled', values: [] });
      else if (not.length) rows.push({ name, is: 'none-of', values: not });
      if (condition.more !== undefined && condition.more !== '')
        rows.push({ name, is: 'more', values: [String(condition.more)] });
      if (condition.less !== undefined && condition.less !== '')
        rows.push({ name, is: 'less', values: [String(condition.less)] });
    }
    return rows;
  }

  // conditionEditor sets when a field shows (schema.FieldDef.When): lines, each a field beside it of a kind a condition
  // can name (siblings() gives them as they are now), how its value is compared and with what; the field shows while
  // all of them hold. Lines on the same field make one condition of it.
  function conditionEditor(field, siblings) {
    const lines = [];
    const list = h('div', { class: 'type-when-rows' });
    const addButton = h(
      'button',
      {
        type: 'button',
        class: 'btn small',
        'data-act': 'add-condition',
        onclick: () => {
          const line = add({});
          line.refresh();
          line.focus();
        },
      },
      icon('add'),
      t('Add a condition'),
    );
    function add(row) {
      const line = conditionLine(row, siblings, () => {
        lines.splice(lines.indexOf(line), 1);
        line.el.remove();
        relabel();
      });
      lines.push(line);
      list.append(line.el);
      relabel();
      return line;
    }
    // the first line says "Show only when", the others "and when"; only these can be removed
    function relabel() {
      lines.forEach((line, i) => line.first(i === 0));
    }
    const rows = conditionRows(field.when);
    (rows.length ? rows : [{}]).forEach(add);
    return {
      el: h('div', { class: 'type-when' }, list, addButton),
      refresh() {
        for (const line of lines) line.refresh();
      },
      value() {
        const out = {};
        for (const line of lines) {
          const row = line.value();
          if (!row) continue;
          const condition = (out[row.name] = out[row.name] || {});
          const join = (key, values) => (condition[key] = [...new Set([...(condition[key] || []), ...values])]);
          if (row.is === 'one-of') join('is', row.values);
          else if (row.is === 'none-of') join('not', row.values);
          else if (row.is === 'empty') join('is', ['']);
          else if (row.is === 'filled') join('not', ['']);
          else condition[row.is] = row.values[0];
        }
        return Object.keys(out).length ? out : undefined;
      },
    };
  }

  // conditionLine is a line of the conditions of a field: the field it names, the comparison, and the values.
  // removed() takes the line away.
  function conditionLine(row, siblings, removed) {
    let chosen = row.name || '';
    let is = row.is || 'one-of';
    let wanted = row.values || [];
    const which = h('select', { 'data-input': 'when-field' });
    const whichLabel = h('span', {}, t('Show only when'));
    const comparison = h('select', { 'data-input': 'when-is' });
    const comparisonLabel = h('label', { class: 'stack' }, t('is'), comparison);
    const values = h('div', { class: 'type-when-values' });
    const remove = h(
      'button',
      { type: 'button', class: 'icon', title: t('Remove the condition'), 'data-act': 'remove-condition' },
      icon('delete'),
    );
    remove.addEventListener('click', removed);
    let drawn = null;
    let first = true;
    const other = () => siblings().find((sibling) => sibling.name === chosen);
    function draw() {
      const named = other();
      if (named && named.type === 'boolean') {
        // a yes or no is yes or no: "not yes" is no
        if (is === 'none-of' && wanted.length) wanted = [wanted[0] === 'true' ? 'false' : 'true'];
        is = 'one-of';
      }
      const offered = named ? comparisons(named.type) : [];
      if (offered.length && !offered.some(([value]) => value === is)) is = offered[0][0];
      comparisonLabel.hidden = !offered.length;
      clear(comparison).append(...offered.map(([value, text]) => h('option', { value, selected: value === is }, text)));
      const shape = named
        ? is + named.type + JSON.stringify(named.options || []) + JSON.stringify(named.labels || {})
        : '';
      // the values are drawn anew only when the field or the comparison changed, so that the focus stays where it is
      if (shape === drawn) return;
      drawn = shape;
      clear(values);
      if (named) values.append(valuesInput(named, is, wanted, (now) => (wanted = now)) || '');
    }
    which.addEventListener('change', () => {
      chosen = which.value;
      wanted = [];
      draw();
    });
    comparison.addEventListener('change', () => {
      is = comparison.value;
      if (is !== 'one-of' && is !== 'none-of') wanted = [];
      draw();
    });
    const el = h(
      'div',
      { class: 'type-when-row row wrap' },
      h('label', { class: 'stack' }, whichLabel, which),
      comparisonLabel,
      values,
      remove,
    );
    return {
      el,
      focus: () => which.focus(),
      first(isFirst) {
        first = isFirst;
        whichLabel.textContent = isFirst ? t('Show only when') : t('and when');
        remove.hidden = isFirst;
        if (which.options[0]) which.options[0].textContent = isFirst ? t('Always') : '–';
      },
      refresh() {
        const offered = siblings().filter((sibling) => sibling.name);
        // a field named that is no longer there stays visible, so that saving names it
        if (chosen && !offered.some((sibling) => sibling.name === chosen))
          offered.push({ name: chosen, label: chosen });
        clear(which).append(
          h('option', { value: '', selected: !chosen }, first ? t('Always') : '–'),
          ...offered.map((sibling) =>
            h('option', { value: sibling.name, selected: sibling.name === chosen }, sibling.label || sibling.name),
          ),
        );
        draw();
      },
      // the line as {name, is, values}, null where it names no field or lacks the values its comparison needs
      value() {
        const named = other();
        if (!chosen) return null;
        if (named && named.type === 'boolean')
          return wanted.length ? { name: chosen, is: 'one-of', values: wanted.slice(0, 1) } : null;
        if (is === 'filled' || is === 'empty') return { name: chosen, is, values: [] };
        return wanted.length ? { name: chosen, is, values: wanted } : null;
      },
    };
  }

  // valuesInput asks for the values a condition compares the field other (as peek gives it) with: yes or no, the
  // options of a choice ticked, texts separated by commas, or a number for more and less; none for filled in and
  // empty. set gets them as they change.
  function valuesInput(other, is, wanted, set) {
    if (other.type === 'boolean') {
      const yesNo = h(
        'select',
        { 'data-input': 'when-value' },
        [
          ['true', t('Yes')],
          ['false', t('No')],
        ].map(([value, text]) => h('option', { value, selected: wanted[0] === value }, text)),
      );
      yesNo.addEventListener('change', () => set([yesNo.value]));
      set([yesNo.value]);
      return h('label', { class: 'stack' }, t('is'), yesNo);
    }
    if (is === 'filled' || is === 'empty') return null;
    if (is === 'more' || is === 'less') {
      const bound = h('input', { type: 'number', step: 'any', value: wanted[0] || '', 'data-input': 'when-number' });
      bound.addEventListener('input', () => set(bound.value.trim() === '' ? [] : [bound.value.trim()]));
      return h('label', { class: 'stack' }, t('Number'), bound);
    }
    if (other.type === 'select') {
      const boxes = (other.options || []).map((value) => [
        value,
        h('input', { type: 'checkbox', value, checked: wanted.includes(value), 'data-input': 'when-option' }),
      ]);
      const changed = () => set(boxes.filter(([, box]) => box.checked).map(([value]) => value));
      boxes.forEach(([, box]) => box.addEventListener('change', changed));
      return h(
        'fieldset',
        { class: 'type-when-options' },
        h('legend', {}, t('Options')),
        boxes.map(([value, box]) => h('label', { class: 'check' }, box, ' ', (other.labels || {})[value] || value)),
      );
    }
    const typed = h('input', { type: 'text', value: wanted.join(', '), 'data-input': 'when-text' });
    typed.addEventListener('input', () =>
      set(
        typed.value
          .split(',')
          .map((value) => value.trim())
          .filter(Boolean),
      ),
    );
    return h('label', { class: 'stack' }, t('Values (separated by commas)'), typed);
  }

  // ---- translations -----------------------------------------------------------------------------------------------

  // translationsEditor offers the texts of a type (texts() gives them as they are now) in the other languages of the
  // editorial UI, each beside its text. value() is the translations of the extension with those entered here.
  function translationsEditor(source, texts) {
    const working = JSON.parse(JSON.stringify(source.translations || {}));
    const others = Object.keys(i18n.languages).filter((code) => code !== i18n.lang);
    const table = h('div', {});
    const details = h(
      'details',
      { 'data-section': 'translations' },
      h('summary', {}, t('Translations')),
      h(
        'p',
        { class: 'muted small' },
        t(
          'The texts as you write them, in the other languages of the editorial UI and of the pages. Empty: as written.',
        ),
      ),
      table,
    );
    function draw() {
      const current = [
        ...new Set(
          texts()
            .map((text) => text.trim())
            .filter(Boolean),
        ),
      ];
      clear(table).append(
        current.length && others.length
          ? h(
              'table',
              { class: 'table' },
              h(
                'thead',
                {},
                h(
                  'tr',
                  {},
                  h('th', {}, t('Text')),
                  others.map((code) => h('th', {}, i18n.languages[code] || code)),
                ),
              ),
              h(
                'tbody',
                {},
                current.map((text) =>
                  h(
                    'tr',
                    {},
                    h('td', {}, text),
                    others.map((code) => {
                      const input = h('input', {
                        type: 'text',
                        value: (working[code] || {})[text] || '',
                        'data-translation': code,
                      });
                      input.addEventListener('input', () => {
                        working[code] = working[code] || {};
                        working[code][text] = input.value;
                      });
                      return h('td', {}, input);
                    }),
                  ),
                ),
              ),
            )
          : h('p', { class: 'muted small' }, t('Nothing to translate.')),
      );
    }
    details.addEventListener('toggle', () => details.open && draw());
    return {
      el: others.length ? details : h('div', {}),
      // watch redraws the open table when a text changes in root, the dialog
      watch(root) {
        root.addEventListener('change', (e) => details.open && !table.contains(e.target) && draw());
      },
      value() {
        const out = {};
        for (const [code, entries] of Object.entries(working))
          for (const [text, translated] of Object.entries(entries))
            if (translated.trim()) (out[code] = out[code] || {})[text] = translated.trim();
        return out;
      },
    };
  }

  C.types = { view };
})();
