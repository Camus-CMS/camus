// Direct editing: the comments on the page, those the form shows at its fields (js/comments.js): each is a task with
// its place in the page (task.Anchor), a field or words of its text. The words are marked, and at the end of their line
// stands a speech bubble, which opens the comment in the dialog of the editorial UI (inline/ui-dialog.js), to answer
// and to resolve it. A new one is written on the words chosen in a text, or on the whole field: with the speech bubble
// in the toolbar of a text (inline/texttools.js), the one in the small form of a value (inline/values.js), or
// Ctrl+Alt+M. "Comments" in the menu of the bar lists them all, also those on fields the page does not show.
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const {
    LANG,
    comparing,
    definitionOf,
    dialog,
    flush,
    h,
    icon,
    info,
    isShown,
    sayMessages,
    showPlace,
    siteInfo,
    t,
    textTools,
    tn,
    uiDialog,
    uiDialogOpen,
  } = E;
  const { cut, find, markOf, offsetIn, rangeIn, textIn } = window.Camus.passages;

  const HIGHLIGHT = 'camus-comment'; // the name of the highlight of the words (inline.css, ::highlight)
  const TEXTS = new Set(['text', 'plain', 'blocks']); // the kinds of field whose words a comment can be on
  // what the editor and the theme have in an element beside the text of its field
  const NO_TEXT = '.camus-add, .camus-eltools, .camus-eladd, .camus-refadd, script, style, template';
  const PIN = 32; // px a speech bubble takes

  let comments = null; // the open ones; null until the server said them, and where it keeps no tasks
  let people = new Map(); // the names of those who wrote them, by their user names
  const nameOf = (user) => people.get(user) || user;

  const getJSON = async (url) => {
    const res = await fetch('/_camus/api' + url, { credentials: 'same-origin' });
    if (!res.ok) throw new Error('HTTP ' + res.status);
    return res.json();
  };
  async function load() {
    try {
      const { tasks } = await getJSON('/tasks?state=open&subject=' + encodeURIComponent(info.path));
      const first = !comments;
      comments = tasks.filter((task) => task.anchor);
      if (first) textTools.update();
      if (comments.some((comment) => !people.has(comment.creator))) {
        const known = (await getJSON('/people')).people;
        people = new Map(known.map((person) => [person.name, person.display || person.name]));
      }
    } catch {
      /* the comments are optional: those shown stay */
    }
    draw();
  }

  // ---- Where they are ----------------------------------------------------------------------------
  // the place of a comment in the page: its field, or the nearest around it; null for a field the page does not show
  const placeOf = (comment) =>
    markOf(document, (comment.anchor_info && comment.anchor_info.field) || comment.anchor.field, isShown);
  const textOf = (node) => textIn(node, (text) => !text.parentElement.closest(NO_TEXT));
  // the words of a comment in its place, as a range; null for one on the whole field, or whose words are gone
  function wordsOf(comment, place) {
    if (!comment.anchor.quote || (comment.anchor_info && comment.anchor_info.lost)) return null;
    const text = textOf(place);
    const at = find(text.text, comment.anchor);
    return at && rangeIn(text, at[0], at[1]);
  }

  // The speech bubbles lie over the page, in a layer of their own: at the end of the line where the words begin, or at
  // the top of the field; one below the other where two would meet.
  const layer = h('div', { class: 'camus-pins', lang: LANG });
  const pins = new Map(); // the id of a comment → its button
  function draw() {
    const ranges = [];
    const shown = [];
    for (const comment of comments || []) {
      const place = placeOf(comment);
      if (!place) continue;
      const words = wordsOf(comment, place);
      if (words) ranges.push(words);
      shown.push({ comment, place, words });
    }
    if (window.CSS && CSS.highlights && window.Highlight)
      CSS.highlights.set(HIGHLIGHT, new window.Highlight(...ranges));
    for (const [id, pin] of pins)
      if (!shown.some(({ comment }) => comment.id === id)) {
        pin.remove();
        pins.delete(id);
      }
    if (!shown.length) return;
    if (!layer.isConnected) document.body.append(layer);
    const origin = layer.getBoundingClientRect();
    const right = document.documentElement.clientWidth - origin.left - PIN - 2;
    const taken = [];
    for (const { comment, place, words } of shown) {
      const pin = pinOf(comment);
      const field = place.getBoundingClientRect();
      const line = (words && words.getClientRects && words.getClientRects()[0]) || field;
      // beside the field, at the edge of the window at the latest
      const besideIt = getComputedStyle(place).direction === 'rtl' ? field.left - PIN : field.right + 4;
      const left = Math.max(2 - origin.left, Math.min(besideIt - origin.left, right));
      let top = line.top - origin.top - 4;
      while (taken.some((other) => Math.abs(other.left - left) < PIN && Math.abs(other.top - top) < PIN)) top += PIN;
      taken.push({ left, top });
      pin.style.left = left + 'px';
      pin.style.top = top + 'px';
    }
  }
  function pinOf(comment) {
    let pin = pins.get(comment.id);
    if (!pin) {
      pin = h('button', { type: 'button', class: 'camus-pin', 'data-comment': comment.id }, icon('comment'));
      pin.addEventListener('click', () => open(comment.id));
      pins.set(comment.id, pin);
      layer.append(pin);
    }
    const label = t('Comment of {name}: {text}', { name: nameOf(comment.creator), text: comment.title });
    pin.title = label;
    pin.setAttribute('aria-label', label);
    return pin;
  }

  // The page moves under them: a text typed, an image loaded, a window made smaller.
  let timer = null;
  function later(ms, fn) {
    clearTimeout(timer);
    timer = setTimeout(fn, ms);
  }
  const drawSoon = () => {
    if (comments && comments.length) later(200, draw);
  };

  // ---- Reading and writing -----------------------------------------------------------------------
  // Opens a comment, as the server has it now.
  async function open(id) {
    const { messages } = await uiDialog('comment', t('Comment'), { comment: id });
    sayMessages(messages);
    await load();
  }

  // The words chosen in the text of a field, with what stands around them; null where none are, or where the page shows
  // the value otherwise than it is stored (a date).
  function chosenIn(node) {
    const selection = document.getSelection();
    if (!TEXTS.has(node.dataset.camusKind) || !selection || !selection.rangeCount) return null;
    const range = selection.getRangeAt(0);
    if (range.collapsed || !node.contains(range.commonAncestorContainer)) return null;
    const text = textOf(node);
    return cut(
      text.text,
      offsetIn(text, range.startContainer, range.startOffset),
      offsetIn(text, range.endContainer, range.endOffset),
    );
  }

  // How the comment names the field of a place, as the form does: its label, after the content element and the entry of
  // a list it lies in ("Text block › Text").
  async function labelOf(node, path) {
    if (path === 'title') return t('Title');
    const nameAt = async (at) => {
      const def = await definitionOf(node, at);
      return def ? def.fields[0].label || def.fields[0].name : at.slice(at.lastIndexOf('.') + 1);
    };
    const names = [await nameAt(path)];
    const element = node.closest('[data-camus-element]');
    const elementPath =
      element && path.startsWith(element.dataset.camusElement + '.') ? element.dataset.camusElement : '';
    const ENTRY = /^(.+)\.(\d+)\..+$/;
    for (let at = ENTRY.exec(path); at && at[1].length > elementPath.length; at = ENTRY.exec(at[1]))
      names.unshift(await nameAt(at[1]), t('Entry {n}', { n: Number(at[2]) + 1 }));
    if (elementPath) {
      const type = element.dataset.camusElementType;
      const def = ((await siteInfo()).elements || {})[type];
      names.unshift((def && def.label) || type);
    }
    return names.join(' › ');
  }

  // Writes a comment on what is chosen in the field node (at path), or on the whole field. The server looks for the
  // words in the draft: what is typed goes there first.
  async function write({ node, path }) {
    if (!comments || uiDialogOpen()) return;
    const chosen = chosenIn(node);
    const anchor = { field: path, label: await labelOf(node, path), ...chosen };
    if (!(await flush())) return;
    const { done, messages } = await uiDialog('new-comment', t('New comment'), { anchor });
    sayMessages(messages);
    if (done) await load();
  }

  const KEY = 'Ctrl+Alt+M';
  const LABEL = t('Comment on the words chosen, or on the field');
  textTools.add({ act: 'comment', icon: 'comment', label: LABEL, key: KEY, shown: () => !!comments, run: write });
  // The button that comments on the field a small form changes, for its head; null where nothing can be commented on.
  const commentButton = (node, path) =>
    comments
      ? h(
          'button',
          {
            type: 'button',
            class: 'camus-iconbtn',
            title: t('Comment on the field'),
            'aria-label': t('Comment on the field'),
            'aria-haspopup': 'dialog',
            'data-act': 'comment',
            onclick: () => write({ node, path }),
          },
          icon('comment'),
        )
      : null;

  // ---- The list of them --------------------------------------------------------------------------
  // How many there are, for the menu of the bar: into count, which the item shows behind its name; its title.
  function showCommentCount(count) {
    const open = (comments || []).length;
    count.hidden = !open;
    count.textContent = String(open);
    return open ? tn(open, '{n} open comment', '{n} open comments') : '';
  }

  // All open comments of the page; a click leads to the place of one, and opens it.
  function commentsDialog() {
    const go = (comment, place) => {
      close();
      if (place) showPlace(place);
      open(comment.id);
    };
    const entry = (comment) => {
      const place = placeOf(comment);
      const { anchor } = comment;
      return h(
        'li',
        {},
        h(
          'button',
          { type: 'button', 'data-comment': comment.id, onclick: () => go(comment, place) },
          h('strong', {}, nameOf(comment.creator) + ': ' + comment.title),
          h('small', {}, t('On “{field}”', { field: anchor.label || anchor.field })),
          place ? null : h('small', {}, t('The page does not show this field')),
        ),
      );
    };
    const close = dialog(
      t('Comments'),
      comments.length
        ? t('What is open on this page, as in its form and among the tasks.')
        : t(
            'Nothing is open on this page. Choose words in a text and click the speech bubble above it to comment on them.',
          ),
      [{ label: t('Close'), primary: true }],
      comments.length ? h('ul', { class: 'camus-commentlist' }, comments.map(entry)) : null,
    );
  }

  // Starts showing them, once the page is set up. The saved page beside a draft is only there to look at.
  function watchComments() {
    if (comparing) return;
    load();
    document.addEventListener('keydown', (e) => {
      if (!(e.ctrlKey && e.altKey && (e.key.toLowerCase() === 'm' || e.code === 'KeyM'))) return;
      const node = e.target.closest && e.target.closest('[data-camus-field]');
      if (!node) return;
      e.preventDefault();
      write({ node, path: node.dataset.camusField });
    });
    document.addEventListener('input', drawSoon);
    window.addEventListener('load', drawSoon);
    if (window.ResizeObserver) new ResizeObserver(drawSoon).observe(document.body);
    // a change may have moved the field of a comment, or taken its words away: the server says where they are
    document.addEventListener('camus:draft', () => {
      if (comments && comments.length) later(1500, load);
    });
    // others comment too: a window that comes back to the front looks anew
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible') load();
    });
  }

  Object.assign(E, {
    commentButton,
    commentsDialog,
    hasComments: () => !!comments,
    showCommentCount,
    watchComments,
  });
})();
