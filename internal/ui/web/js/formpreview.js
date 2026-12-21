// The form of the page editor and its preview side by side (view-editor.js): the preview follows the form as it
// scrolls, where the editor wants it to, and a click in the preview leads to what was clicked, in the form. The preview
// asks for the marks of the fields and content elements of the page (camus-marks=on, see render.Env.MarkFields): each
// carries its path ("title", "fields.body", "fields.elements.2.image"), and the form shows the same paths in its own
// way: a content element is a card in the list whose data-list names where the list lies ("elements",
// "elements.3.columns.0.elements", "sidebar"), a field a .schema-field with its name.
//
// The preview follows by those marks, not by the share of the height: the form and the page are laid out each in its
// own way (a text of three lines may be a card with ten fields). Every place that both show is a pair of heights, one
// in each; between two pairs the preview moves in step with the form, as the rendered preview of a text editor does.
// Where the page marks nothing, the two meet only at the top and at the bottom.
(function () {
  'use strict';
  const C = (window.Camus = window.Camus || {});

  const MARKS = '[data-camus-element], [data-camus-field]';
  const STALE = 400; // ms the pairs of heights are used before they are measured again, while the form scrolls
  // what points at a place of the preview that a click shows in the form (a style sheet of its own, which the
  // Content-Security-Policy of the page cannot refuse; see compare.js)
  const POINTED_CSS = `[data-camus-pointed] {
  outline: 2px dashed #d9622b !important;
  outline-offset: 2px !important;
  cursor: pointer !important;
}`;

  const number = /^\d+$/;
  // the lists of content elements of the page in the form; those inside an entry of a list are the entry's
  const listsOf = (body) =>
    [...body.querySelectorAll('.elements-editor[data-list]')].filter((list) => !list.closest('.entries-field'));
  const cardsOf = (list) => [...list.children].filter((child) => child.classList.contains('el-card'));
  // a field of the page or of a content element, not one of an entry of a list in it
  const ownField = (field, card) => field.closest('.el-card') === card && !field.closest('.entries-field');

  // placeOf is the place of the form that shows the path: the title, a field of the page ("fields.body", "meta.date"),
  // a content element ("fields.elements.2"; in a column "fields.elements.3.columns.0.elements.1"; in another area
  // "fields.sidebar.0") or a field of one, an entry of a list of entries and a field of it ("fields.members.2.role").
  // Where the path leads further than the form, the place it ends in: the card of the element, the field of the list;
  // null where the form shows none of it.
  function placeOf(body, fieldPath) {
    const segments = String(fieldPath || '').split('.');
    if (segments[0] === 'title') return body.querySelector('.title-input');
    if (segments[0] !== 'fields' && segments[0] !== 'meta') return null;
    const lists = listsOf(body);
    let card = null;
    let walked = []; // the part of the path down to the card
    let rest = segments.slice(1);
    // down through the lists of content elements, as far as the path leads into them
    for (let deeper = true; deeper;) {
      deeper = false;
      for (let at = 1; at < rest.length && !deeper; at++) {
        if (!number.test(rest[at])) continue;
        const list = lists.find((l) => l.dataset.list === [...walked, ...rest.slice(0, at)].join('.'));
        const next = list && cardsOf(list)[Number(rest[at])];
        if (!next) continue;
        card = next;
        walked = [...walked, ...rest.slice(0, at + 1)];
        rest = rest.slice(at + 1);
        deeper = true;
      }
    }
    const name = rest[0];
    if (name && /^[\w-]+$/.test(name)) {
      const fields = [...(card || body).querySelectorAll('.schema-field[data-field="' + name + '"]')];
      const field = fields.find((f) => ownField(f, card));
      if (field) return placeInEntries(field, rest.slice(1));
    }
    return card;
  }

  // Where the rest of a path lies in a list of entries (see js/entries.js): "2.role" is the field role of the third
  // entry, which opens, "2.links.0.url" a field of an entry of a list in it; the entry itself where the field is not
  // found, the list where the entry is not.
  function placeInEntries(field, rest) {
    let place = field;
    while (number.test(rest[0] || '') && rest[1]) {
      const list = place.querySelector('.entries-field');
      const own = (el) => el.closest('.entries-field') === list;
      const entry = list && [...list.querySelectorAll('[data-index="' + Number(rest[0]) + '"]')].find(own);
      if (!entry) break;
      const opener = entry.querySelector('[data-act="toggle-entry"][aria-expanded="false"]');
      if (opener) opener.click();
      // in a table, the fields that are not short lie in the row below the entry's
      const more =
        entry.nextElementSibling && entry.nextElementSibling.matches('.entry-more') ? [entry.nextElementSibling] : [];
      const inner = [entry, ...more]
        .flatMap((holder) => [...holder.querySelectorAll('[data-field="' + rest[1] + '"]')])
        .find((el) => el.closest('[data-index]') === entry || more.includes(el.closest('.entry-more')));
      if (!inner) return entry;
      place = inner;
      rest = rest.slice(2);
    }
    return place;
  }

  // pathOf is the path of a field of the form (a .schema-field), the other way round from placeOf: a field of the page
  // ("fields.body", in the metadata "meta.summary") or of a content element ("fields.elements.2.text"); null for a
  // field of an entry of a list of entries, and for one of an element whose list the form does not name.
  function pathOf(field) {
    if (field.closest('.entries-field')) return null;
    const name = field.dataset.field;
    const card = field.closest('.el-card');
    if (!card) return (field.closest('[data-section="meta"]') ? 'meta.' : 'fields.') + name;
    const list = card.parentElement;
    if (!list || !list.matches('.elements-editor[data-list]')) return null;
    return 'fields.' + list.dataset.list + '.' + cardsOf(list).indexOf(card) + '.' + name;
  }

  // The places of the form that the preview may show, each with the paths it may show them under: the title, the
  // fields of the page, every content element of its lists and the fields of each.
  function placesOf(body) {
    const places = [];
    const title = body.querySelector('.title-input');
    if (title) places.push({ node: title, paths: ['title'] });
    const cards = new Map(); // a card → its path
    for (const list of listsOf(body))
      cardsOf(list).forEach((card, i) => {
        const at = 'fields.' + list.dataset.list + '.' + i;
        cards.set(card, at);
        places.push({ node: card, paths: [at] });
      });
    for (const field of body.querySelectorAll('.schema-field[data-field]')) {
      const card = field.closest('.el-card');
      if (field.closest('.entries-field') || (card && !cards.has(card))) continue;
      const name = field.dataset.field;
      places.push({ node: field, paths: card ? [cards.get(card) + '.' + name] : ['fields.' + name, 'meta.' + name] });
    }
    return places;
  }

  const shows = (node) => node.getClientRects().length > 0;
  // the path a mark of the preview carries
  const pathOfMark = (mark) => mark.getAttribute('data-camus-field') || mark.getAttribute('data-camus-element');

  // The pairs of heights where the form (pane, the part of it that scrolls, with body, the form) and the page in the
  // preview (view, its window) show the same place, from the top to the bottom of both: a height of the form is how far
  // it scrolls to have the place at the top of what it shows, just below the covered pixels at its top (the tabs, which
  // stick there), one of the page how far the page scrolls to have it at its top. Only pairs in the same order on both
  // sides count, as many as can (a place the page shows higher up than the form, such as a title on a stage above a
  // text, would pull the preview back).
  function pairsOf(pane, body, view, covered) {
    const doc = view.document;
    const marks = new Map(); // a path → where the page shows it first
    for (const mark of doc.querySelectorAll(MARKS))
      for (const name of ['data-camus-element', 'data-camus-field']) {
        const markPath = mark.getAttribute(name);
        if (markPath && !marks.has(markPath)) marks.set(markPath, mark);
      }
    const formRoom = Math.max(0, pane.scrollHeight - pane.clientHeight);
    const pageRoom = Math.max(0, doc.documentElement.scrollHeight - view.innerHeight);
    const paneTop = pane.getBoundingClientRect().top - pane.scrollTop;
    const pairs = [];
    for (const place of placesOf(body)) {
      const shownPath = place.paths.find((candidate) => marks.has(candidate));
      if (!shownPath || !shows(place.node) || !shows(marks.get(shownPath))) continue;
      const form = place.node.getBoundingClientRect().top - paneTop - covered;
      const page = marks.get(shownPath).getBoundingClientRect().top + view.scrollY;
      if (form > 0 && form < formRoom && page > 0 && page < pageRoom) pairs.push({ form, page });
    }
    pairs.sort((a, b) => a.form - b.form);
    return [{ form: 0, page: 0 }, ...inStep(pairs), { form: Math.max(formRoom, 1), page: pageRoom }];
  }

  // inStep keeps the longest run of pairs whose heights grow on both sides (they come sorted by the form).
  function inStep(pairs) {
    const longest = pairs.map(() => 1);
    const before = pairs.map(() => -1);
    let end = -1;
    for (let i = 0; i < pairs.length; i++) {
      for (let j = 0; j < i; j++)
        if (pairs[j].form < pairs[i].form && pairs[j].page < pairs[i].page && longest[j] + 1 > longest[i]) {
          longest[i] = longest[j] + 1;
          before[i] = j;
        }
      if (end < 0 || longest[i] > longest[end]) end = i;
    }
    const kept = [];
    for (let i = end; i >= 0; i = before[i]) kept.unshift(pairs[i]);
    return kept;
  }

  // How far the page scrolls while the form is scrolled to formTop: in step between the two pairs around it.
  function pageTopOf(pairs, formTop) {
    let i = 0;
    while (i < pairs.length - 2 && pairs[i + 1].form <= formTop) i++;
    const [above, below] = [pairs[i], pairs[i + 1]];
    const share = below.form > above.form ? (formTop - above.form) / (below.form - above.form) : 0;
    return above.page + Math.min(1, Math.max(0, share)) * (below.page - above.page);
  }

  // link joins a form and its preview. opts: pane (the part that scrolls with the form), body (the form), frame() (the
  // frame of the preview shown now), covered() (how much of the top of the pane what sticks there covers; none if not
  // given), follows() (whether the preview follows the form now) and pick(path) (shows the place of the form of a path
  // clicked in the preview; true where the form has it). It returns follow(), which takes the preview to where the
  // form is, wire(frame), which a frame of the preview needs once it has loaded, and stop().
  function link(opts) {
    let pairs = null;
    let measured = 0;
    let frameAsked = 0;
    const follow = (fresh) => {
      const frame = opts.frame();
      const view = frame && frame.contentWindow;
      if (!opts.follows() || !view || !view.document || !view.document.documentElement) return;
      const now = Date.now();
      if (fresh || !pairs || now - measured > STALE) {
        pairs = pairsOf(opts.pane, opts.body, view, opts.covered ? opts.covered() : 0);
        measured = now;
      }
      const target = Math.round(pageTopOf(pairs, opts.pane.scrollTop));
      if (Math.abs(view.scrollY - target) >= 1) view.scrollTo(0, target);
    };
    // once a frame, however often the form reports that it scrolled
    const onScroll = () => {
      if (frameAsked) return;
      frameAsked = requestAnimationFrame(() => {
        frameAsked = 0;
        follow(false);
      });
    };
    opts.pane.addEventListener('scroll', onScroll, { passive: true });
    return {
      follow: () => follow(true),
      wire: (frame) => wire(frame, opts.pick),
      stop: () => {
        opts.pane.removeEventListener('scroll', onScroll);
        if (frameAsked) cancelAnimationFrame(frameAsked);
      },
    };
  }

  // wire readies the page a frame of the preview has loaded: it scrolls at once where it is told to (a theme may glide,
  // scroll-behavior: smooth, and the page would trail the form), the place under the pointer is marked, and a click on
  // a marked place shows it in the form. A link clicked there keeps the page in the preview; with a key held, or on a
  // place without a mark (the navigation of the site), a click does what it always does.
  function wire(frame, pick) {
    const doc = frame.contentDocument;
    if (!doc || !doc.documentElement) return;
    doc.documentElement.style.scrollBehavior = 'auto';
    if (!doc.querySelector(MARKS)) return; // another page, which a link led to
    const view = doc.defaultView;
    if ('adoptedStyleSheets' in doc && view.CSSStyleSheet) {
      const sheet = new view.CSSStyleSheet();
      sheet.replaceSync(POINTED_CSS);
      doc.adoptedStyleSheets = [...doc.adoptedStyleSheets, sheet];
    }
    const markOf = (target) => (target && target.closest ? target.closest(MARKS) : null);
    let pointed = null;
    const point = (mark) => {
      if (mark === pointed) return;
      if (pointed) pointed.removeAttribute('data-camus-pointed');
      pointed = mark;
      if (mark) mark.setAttribute('data-camus-pointed', '');
    };
    doc.addEventListener('mouseover', (e) => point(markOf(e.target)));
    doc.documentElement.addEventListener('mouseleave', () => point(null));
    doc.addEventListener(
      'click',
      (e) => {
        if (e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || e.defaultPrevented) return;
        const mark = markOf(e.target);
        if (!mark || !pick(pathOfMark(mark))) return;
        if (e.target.closest('a[href]')) e.preventDefault();
      },
      true,
    );
  }

  C.formPreview = { placeOf, pathOf, link };
})();
