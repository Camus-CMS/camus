// Running text in the form: a field "blocks" is edited as it looks, with the block editor of direct editing
// (js/blockeditor.js): paragraphs, headings, quotes, lists and tables, the marks, links, anchors and styles in them.
// The value of the field stays its text in the block syntax (js/textblocks.js), which the YAML shows.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, i18n, runs, t, textblocks } = C;

  // the spaces collapsed to one and the ends trimmed, a no-break space between two characters kept (as inline/core.js)
  const norm = (text) =>
    String(text)
      .replace(/\s+/g, (s) => (s === ' ' ? s : ' '))
      .trim();

  // The pages of a site (loaded once per site, when a link first needs them): what a link can lead to.
  const pagesOf = new Map();
  function sitePages(site) {
    if (!pagesOf.has(site)) pagesOf.set(site, site ? api.pages(site).catch(() => []) : Promise.resolve([]));
    return pagesOf.get(site);
  }

  // The field: a box with the blocks of value, the text of a page of the site site. onInput hears every change, with
  // the text as it is now. The box has the field's id and its text as value: setting it draws the blocks anew (the AI
  // service writes the text so, see js/ai.js). A text that ended with a line break keeps it, which the blocks do not
  // show: the block in the YAML stays as it is written ("body: |").
  function blockField({ id, value, site, label, onInput }) {
    const box = h('div', { id, class: 'block-field', role: 'group', 'aria-label': label });
    const fields = new Map();
    let text = String(value || '');
    const end = text.endsWith('\n') ? '\n' : '';
    const ended = (next) => (next && !next.endsWith('\n') ? next + end : next);
    const E = {
      ...runs,
      LANG: i18n.lang,
      h,
      icon: (name) => C.icon(name, 'camus-ic'),
      t,
      norm,
      siteInfo: async () => (C.siteByName && C.siteByName(site)) || {},
      sitePages: () => sitePages(site),
      fields,
      changed: () => {
        const now = ended(fields.get('text').get());
        if (now === text) return;
        text = now;
        onInput(text);
      },
      leaveField: () => {},
      // the anchors are those of the texts of the form (js/blockeditor.js finds them), not the ids of the editorial UI
      idTaken: () => null,
      boxedTools: true,
      choosePage: () => C.pickers.pick(site, { only: 'page' }),
    };
    const setupBlocks = C.blockEditor(E);
    const draw = () => {
      clear(box);
      setupBlocks(box, 'text', textblocks.parse(text));
    };
    draw();
    Object.defineProperty(box, 'value', {
      get: () => text,
      set: (next) => {
        text = ended(String(next));
        draw();
        onInput(text);
      },
    });
    return box;
  }

  Object.assign(C, { blockField });
})();
