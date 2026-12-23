// Direct editing: the settings of the page ("Page settings …" in the menu of the bar, inline/bar.js): the fields of
// its metadata that the page does not show, such as its description for search engines or the time from which it is
// offline, in one small form (see smallForm in inline/values.js). What the theme shows and marks, say the date or the
// tags, is changed where it stands and left out here. A field that needs more than a small form is named, and is
// changed in the form of the editorial UI; so are who may see the page and where it is sent, which are no fields of the
// type.
//
// In a translation, what it shares with its original is named with the way there. Whatever changes goes into the draft
// of the page, as every value does.
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const {
    apiPath,
    bar,
    fieldRow,
    follow,
    h,
    icon,
    imageInput,
    info,
    isShown,
    leave,
    readControls,
    siteInfo,
    smallForm,
    t,
    tn,
    toast,
    typeInto,
    valueInput,
  } = E;
  const { lengthOf } = window.Camus.fieldRules;

  // the kinds of field that have an editor of their own in the form
  const IN_FORM = new Set(['blocks', 'date-notes', 'elements', 'list', 'referring']);

  let defs = []; // the fields of the metadata of the type of the page, once the site is loaded
  siteInfo().then((site) => {
    const schema = (site.schemas || {})[info.type];
    defs = (schema ? schema.meta : site.meta) || [];
  });

  // Whether the page shows the field at a place where it is changed.
  const onPage = (field) =>
    [...document.querySelectorAll('[data-camus-field="meta.' + field.name + '"]')].some(isShown);
  const settings = () => defs.filter((field) => !onPage(field));
  const hasSettings = () => settings().length > 0;

  const nameOf = (field) => field.label || field.name;
  const mapping = (value) => (value && typeof value === 'object' && !Array.isArray(value) ? value : {});

  // How long the text of a control is, below its input, which needs no more than a few lines: a search engine shows
  // only the beginning of a description.
  function countLength(control, id) {
    control.el.rows = 3;
    const count = h('small', { class: 'camus-textcount', id: id + '-count' });
    const update = () => {
      count.textContent = tn(lengthOf(control.get()), '{n} character', '{n} characters');
    };
    control.el.setAttribute('aria-describedby', count.id);
    control.el.addEventListener('input', update);
    control.el.after(count);
    update();
  }

  // The description for search engines, written by the AI service from the texts of the page (inline/write.js, loaded
  // after this one): a button below the input, which gets the text the editor took.
  function offerDescription(control) {
    const field = { type: control.field.type, name: control.field.name };
    const write = async () => {
      const text = await E.writeText('description', field, control.get() || '');
      if (text !== null) typeInto(control.el, text);
    };
    control.row.append(
      h(
        'div',
        { class: 'camus-offers' },
        h(
          'button',
          { type: 'button', class: 'camus-btn', 'data-act': 'write-description', onclick: write },
          icon('ai'),
          t('Write a description from the page'),
        ),
      ),
    );
  }

  // What the original of a translation says for it too, with the way there; null where it shares nothing.
  function sharedNote(fields, original, close) {
    if (!fields.length) return null;
    const names = fields.map(nameOf).join(', ');
    const url = '/_camus/ui/#/edit' + original.path;
    const open = (e) => {
      e.preventDefault();
      close();
      leave(url);
    };
    return h(
      'p',
      { class: 'camus-hint', 'data-info': 'shared' },
      t('The same in every language, from the original ({lang}): {fields}.', {
        lang: original.lang.toUpperCase(),
        fields: names,
      }),
      original.path ? [' ', h('a', { href: url, onclick: open }, t('Edit the original'))] : null,
    );
  }

  async function openSettings() {
    let page;
    try {
      const res = await fetch(apiPath() + '?draft=1', { credentials: 'same-origin' });
      if (!res.ok) throw new Error('HTTP ' + res.status);
      page = await res.json();
    } catch {
      toast(t('No connection to the server.'), true);
      return;
    }
    const original = page.translation && page.translation.original;
    const sharedNames = (original && original.shared.meta) || [];
    const isShared = (field) => sharedNames.includes(field.name);
    const own = settings().filter((field) => !isShared(field));
    const elsewhere = own.filter((field) => IN_FORM.has(field.type));
    // the values a condition may ask for: those of the page, and what it shares with its original
    const values = mapping(page.data && page.data.meta);
    const others = { ...mapping(original && original.data && original.data.meta), ...values };

    const controls = own
      .filter((field) => !IN_FORM.has(field.type))
      .map((field, i) => {
        const id = 'camus-setting-' + i;
        const kind = field.type === 'image' ? imageInput : valueInput;
        const input = kind(field, values[field.name], id, others);
        const row = fieldRow(field, input, id);
        row.dataset.setting = field.name;
        if (field.type === 'textarea') countLength(input, id);
        const control = { field, path: 'meta.' + field.name, row, ...input };
        if (field.name === 'description' && E.canWrite()) offerDescription(control);
        return control;
      });
    const { form, close, show } = smallForm({
      title: t('Page settings'),
      rows: [
        h('p', {}, t('What the page itself does not show')),
        controls.map((control) => control.row),
        sharedNote(settings().filter(isShared), original, () => close()),
        elsewhere.length
          ? h(
              'p',
              { class: 'camus-hint' },
              t('Changed in the form: {fields}.', { fields: elsewhere.map(nameOf).join(', ') }),
            )
          : null,
      ],
      read: () => readControls(controls),
      opener: bar.more,
    });
    follow(form, controls, others);
    show();
  }

  Object.assign(E, { hasSettings, openSettings });
})();
