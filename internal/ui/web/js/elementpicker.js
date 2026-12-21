// The dialog that adds a content element, in the form (js/elements.js) and in the page (inline/elements.js), both of
// which load this file: the elements a list takes, as tiles with their names and descriptions, under the categories of
// the site (schema.Source.ElementCategories: Text, Media and files, …; those of its extensions after those of the
// core), the elements without a known one after them, and the patterns of the site last. With 30 elements and more a
// menu ran past the window; the dialog shows them all, and its list scrolls on its own.
//
// A search above them filters them as it is typed, by name, description and category, each word of it on its own and
// without regard to case and accents. The arrow keys go from tile to tile (up and down to the row above or below),
// ArrowDown and Enter in the search to the first tile shown or add it, Escape closes the dialog. It is a modal dialog,
// so the page behind it is inert while it is open, and the focus goes back where it was when it closes (js/dialogs.js).
// Its look is that of the dialogs of the page (inline.css), which the editorial UI loads as well.
(function () {
  'use strict';
  const C = (window.Camus = window.Camus || {});

  // The order of the core elements within their categories; the elements of extensions follow by their names.
  const CORE_ORDER = [
    'text',
    'quote',
    'note',
    'tabs',
    'faq',
    'divider',
    'image',
    'media-text',
    'gallery',
    'video',
    'audio',
    'embed',
    'map',
    'downloads',
    'hero',
    'cards',
    'person',
    'stats',
    'button',
    'article-list',
    'event-list',
    'page-list',
    'form',
    'subscribe',
    'form-input',
    'form-choice',
    'form-file',
    'form-consent',
    'form-step',
    'columns',
  ];
  // The icons of the core elements (js/icons.js); any other element has a general one.
  const ICONS = {
    text: 'paragraph',
    quote: 'quote',
    note: 'note',
    tabs: 'tabs',
    faq: 'help',
    divider: 'divider',
    image: 'image',
    'media-text': 'image-text',
    gallery: 'media',
    video: 'video',
    audio: 'audio',
    embed: 'video-embed',
    map: 'map',
    downloads: 'download',
    hero: 'hero',
    cards: 'cards',
    person: 'person',
    stats: 'chart',
    button: 'button',
    'article-list': 'article',
    'event-list': 'event',
    'page-list': 'page',
    form: 'form',
    subscribe: 'mail',
    'form-input': 'text-field',
    'form-choice': 'choice',
    'form-file': 'file',
    'form-consent': 'checkbox',
    'form-step': 'steps',
    columns: 'columns',
  };
  const OTHER = '\u0000other'; // the key of the elements without a known category, which no name of one can be

  // The names in the order of the dialog: the core elements in their order, then the others by name.
  const ordered = (names) => [
    ...CORE_ORDER.filter((name) => names.includes(name)),
    ...names.filter((name) => !CORE_ORDER.includes(name)).sort(),
  ];

  // A text as the search compares it: small letters, without accents ("Überschrift" is found by "uberschrift").
  const folded = (text) =>
    String(text || '')
      .normalize('NFD')
      .replace(/\p{M}/gu, '')
      .toLowerCase();

  let opened = 0; // dialogs opened so far, for ids of their own

  // open shows the dialog. opts: h (the helper that makes elements, of the editor that opens it), title, defs (the
  // definitions of the elements, translated), categories ([{name, label}] of the site), names (the elements the list
  // takes here), patterns ([{url, title}], offered after them) and pick, which gets {type} or {pattern} of the tile
  // chosen once the dialog has closed.
  function open(opts) {
    const { h, defs } = opts;
    const t = C.t;
    const id = 'camus-elpick-' + ++opened;
    const known = new Set((opts.categories || []).map((category) => category.name));

    // the tiles by their categories, each with the words the search looks for
    const groups = new Map();
    for (const category of opts.categories || []) groups.set(category.name, { label: category.label, tiles: [] });
    groups.set(OTHER, { label: t('More elements'), tiles: [] });
    // a tile: choice is what it adds ({type} or {pattern}), shown its title, description, icon and category. Its name
    // is the text it shows, the title and then the description (WCAG 2.1, 2.5.3); its title holds the description
    // whole, which it cuts after two lines.
    const tile = (choice, { title, description, icon, category }) => {
      const button = h(
        'button',
        {
          type: 'button',
          class: 'camus-elpick',
          'data-type': choice.type || null,
          'data-pattern': choice.pattern ? choice.pattern.url : null,
          title: description || null,
          onclick: () => {
            close();
            opts.pick(choice);
          },
        },
        C.icon(icon, 'camus-ic'),
        h(
          'span',
          { class: 'camus-elpick-words' },
          h('span', { class: 'camus-elpick-name' }, title),
          // a space between the two, which the grid does not show, so that the name reads "Video A video file …"
          description ? ' ' : null,
          description ? h('span', { class: 'camus-elpick-text' }, description) : null,
        ),
      );
      button.dataset.words = folded([title, description, choice.type, category].join(' '));
      return button;
    };
    for (const name of ordered(opts.names)) {
      const def = defs[name] || {};
      const where = known.has(def.category) ? def.category : OTHER;
      const group = groups.get(where);
      group.tiles.push(
        tile(
          { type: name },
          {
            title: def.title || name,
            description: def.description,
            icon: ICONS[name] || 'widgets',
            category: group.label,
          },
        ),
      );
    }
    const patterns = { label: t('Patterns'), tiles: [] };
    for (const pattern of opts.patterns || [])
      patterns.tiles.push(
        tile(
          { pattern },
          {
            title: pattern.title || pattern.url,
            description: t('Content elements saved to be used again, in the folder _patterns of the site'),
            icon: 'copy',
            category: patterns.label,
          },
        ),
      );
    groups.set('\u0000patterns', patterns);

    const sections = [];
    for (const [name, group] of groups) {
      if (!group.tiles.length) continue;
      const headingID = id + '-group-' + sections.length;
      sections.push(
        h(
          'section',
          { class: 'camus-elpick-group', 'data-category': name.startsWith('\u0000') ? null : name },
          h('h3', { id: headingID }, group.label),
          h(
            'ul',
            { 'aria-labelledby': headingID },
            group.tiles.map((button) => h('li', {}, button)),
          ),
        ),
      );
    }
    const tiles = () => [...list.querySelectorAll('.camus-elpick')].filter((button) => !button.closest('[hidden]'));

    const search = h('input', {
      type: 'search',
      class: 'camus-elpick-search',
      placeholder: t('Search elements'),
      'aria-label': t('Search elements'),
      'aria-controls': id + '-list',
      autocomplete: 'off',
      oninput: filter,
      onkeydown: (e) => {
        const first = tiles()[0];
        if (e.key === 'ArrowDown' && first) {
          e.preventDefault();
          first.focus();
        } else if (e.key === 'Enter' && first) {
          e.preventDefault();
          first.click();
        }
      },
    });
    const status = h('p', { class: 'camus-elpick-status', role: 'status' });
    const none = h('p', { class: 'camus-elpick-none', hidden: true }, t('No element matches the search.'));
    const list = h('div', { class: 'camus-elpick-list', id: id + '-list', onkeydown: move }, sections, none);

    // filter shows the tiles that hold every word of the search, and the categories that keep one.
    function filter() {
      const words = folded(search.value).split(/\s+/).filter(Boolean);
      let shown = 0;
      for (const section of list.querySelectorAll('.camus-elpick-group')) {
        let kept = 0;
        for (const button of section.querySelectorAll('.camus-elpick')) {
          const match = words.every((word) => button.dataset.words.includes(word));
          button.parentElement.hidden = !match;
          if (match) kept++;
        }
        section.hidden = !kept;
        shown += kept;
      }
      none.hidden = shown > 0;
      status.textContent = words.length ? C.tn(shown, '{n} element', '{n} elements') : '';
    }

    // move goes from tile to tile with the arrow keys: left and right in their order, up and down to the nearest one
    // in the row above or below (in a layout without rows, as in a test, to the one before or after), Home and End to
    // the first and the last. Up from the first row goes back to the search.
    function move(e) {
      const all = tiles();
      const at = all.indexOf(document.activeElement);
      if (at < 0 || e.altKey || e.ctrlKey || e.metaKey) return;
      let to;
      if (e.key === C.i18n.forward) to = all[at + 1];
      else if (e.key === C.i18n.backward) to = all[at - 1] || search;
      else if (e.key === 'Home') to = all[0];
      else if (e.key === 'End') to = all[all.length - 1];
      else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        const down = e.key === 'ArrowDown';
        to = beside(all, all[at], down) || (down ? all[at + 1] : all[at - 1] || search);
      } else return;
      e.preventDefault();
      if (to) to.focus();
    }
    // beside is the tile of the next row below (or above) whose middle is nearest to that of the tile; null where the
    // tiles lie in no rows.
    function beside(all, from, down) {
      const box = from.getBoundingClientRect();
      if (!box.height) return null;
      const middle = box.left + box.width / 2;
      const rows = all
        .map((button) => ({ button, box: button.getBoundingClientRect() }))
        .filter((other) => (down ? other.box.top >= box.bottom - 1 : other.box.bottom <= box.top + 1));
      if (!rows.length) return null;
      const edge = down ? Math.min(...rows.map((r) => r.box.top)) : Math.max(...rows.map((r) => r.box.top));
      const row = rows.filter((other) => Math.abs(other.box.top - edge) < 2);
      const distance = (other) => Math.abs(other.box.left + other.box.width / 2 - middle);
      return row.reduce((best, other) => (distance(other) < distance(best) ? other : best)).button;
    }

    const overlay = h('div', { class: 'camus-overlay', lang: C.i18n.lang });
    function close() {
      overlay.remove();
      if (C.dialogs) C.dialogs.refresh();
    }
    overlay.addEventListener('mousedown', (e) => {
      if (e.target === overlay) close();
    });
    overlay.addEventListener('keydown', (e) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      e.stopPropagation();
      close();
    });
    overlay.append(
      h(
        'div',
        {
          class: 'camus-dialog wide camus-elpicker',
          role: 'dialog',
          'aria-modal': 'true',
          'aria-labelledby': id + '-title',
        },
        h(
          'div',
          { class: 'camus-elpick-head' },
          h('h2', { id: id + '-title' }, opts.title || t('Add element')),
          h(
            'button',
            { type: 'button', class: 'camus-iconbtn', 'aria-label': t('Close'), title: t('Close'), onclick: close },
            C.icon('close', 'camus-ic'),
          ),
        ),
        search,
        status,
        list,
      ),
    );
    document.body.append(overlay);
    search.focus();
  }

  C.elementPicker = { open };
})();
