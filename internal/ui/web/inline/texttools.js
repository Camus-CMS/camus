// Direct editing: what a text of the page has beside typing and its marks: a comment on it (inline/comments.js) and
// the AI service, which writes and revises it (inline/write.js). Each such tool is a button: in running text in the
// toolbar of the block (js/blockeditor.js), at a line of text, which has no toolbar of its own, in a small one above
// or beside it while it is edited. Alt+F10 goes from the text into its toolbar, and Escape back, for those who work
// with the keyboard alone.
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const { EDITOR, LANG, h, icon, t } = E;
  const { passages, placeAbove } = window.Camus;

  // The tools: {act, icon, label, key (its keys, for its title), menu (it opens a menu), shown() (whether there is
  // something it can do), run(place, button)}. place is the text: the element of its field (node), the path of it, and
  // in running text the block one is in ({get(), set(text), focus()}, see textOfBlock in js/blockeditor.js).
  const tools = [];
  const add = (tool) => tools.push(tool);

  // The buttons of the tools; placeNow() is the text they are for when one is clicked. What is chosen in the text stays
  // chosen.
  const buttons = (placeNow) =>
    tools.map((tool) =>
      h(
        'button',
        {
          type: 'button',
          class: 'camus-iconbtn',
          title: tool.label + (tool.key ? ' (' + tool.key + ')' : ''),
          'aria-label': tool.label,
          'aria-haspopup': tool.menu ? 'menu' : 'dialog',
          'data-act': tool.act,
          'data-texttool': true,
          onmousedown: (e) => e.preventDefault(),
          onclick: (e) => tool.run(placeNow(), e.currentTarget),
        },
        icon(tool.icon),
      ),
    );
  // Shows in a toolbar the tools that can do something now; whether there are any.
  function refresh(toolbar) {
    let some = false;
    for (const button of toolbar.querySelectorAll('[data-texttool]')) {
      const shown = tools.find((tool) => tool.act === button.dataset.act).shown();
      button.hidden = !shown;
      some = some || shown;
    }
    return some;
  }

  // ---- Where the toolbar of a line of text goes --------------------------------------------------
  // What stands right above a line is mostly text as well, and shorter than the line: the date above a title, the title
  // above a teaser. The toolbar is small, so it goes where it covers the least of it: above the start of the line, else
  // above its end or beside it. It never goes onto the buttons the editor has in the page.
  const BUTTONS = '.camus-bar, .camus-corner, .camus-eltools, .camus-add, .camus-pin';
  const GAP = 8; // px between the line and the toolbar beside it
  const meeting = (one, other) =>
    Math.max(0, Math.min(one.right, other.right) - Math.max(one.left, other.left)) *
    Math.max(0, Math.min(one.bottom, other.bottom) - Math.max(one.top, other.top));
  const isVisible = (el) => !el.checkVisibility || el.checkVisibility({ visibilityProperty: true });
  // The boxes of the lines of text that lie in one of the spots.
  function textsIn(spots) {
    const range = document.createRange();
    if (!range.getClientRects) return [];
    return passages
      .textIn(document.body, (text) => text.data.trim())
      .nodes.flatMap((text) => {
        range.selectNodeContents(text);
        const lines = [...range.getClientRects()].filter((line) => spots.some((spot) => meeting(line, spot)));
        return lines.length && !text.parentElement.closest(EDITOR) && isVisible(text.parentElement) ? lines : [];
      });
  }
  function placeClear(node) {
    placeAbove(toolbar, node);
    const { left, top, width, height } = toolbar.getBoundingClientRect();
    const line = node.getBoundingClientRect();
    const spotAt = (x, y) => ({ left: x, top: y, right: x + width, bottom: y + height });
    const rtl = getComputedStyle(toolbar).direction === 'rtl';
    const spots = [
      spotAt(left, top),
      spotAt(rtl ? line.left : line.right - width, top),
      spotAt(rtl ? line.left - width - GAP : line.right + GAP, line.top + Math.min(0, (line.height - height) / 2)),
    ].filter((spot, i) => !i || (spot.left >= 4 && spot.right <= document.documentElement.clientWidth - 4));
    const texts = textsIn(spots);
    const buttonsThere = [...document.querySelectorAll(BUTTONS)].map((el) => el.getBoundingClientRect());
    const covered = spots.map((spot) =>
      buttonsThere.some((button) => meeting(button, spot))
        ? Infinity
        : texts.reduce((sum, text) => sum + meeting(text, spot), 0),
    );
    const best = spots[covered.indexOf(Math.min(...covered))];
    toolbar.style.left = parseFloat(toolbar.style.left) + best.left - left + 'px';
    toolbar.style.top = parseFloat(toolbar.style.top) + best.top - top + 'px';
  }

  // ---- The toolbar of a line of text -------------------------------------------------------------
  let toolbar = null;
  let current = null; // the text it is for
  function showFor(place) {
    current = place;
    if (!toolbar) {
      toolbar = h(
        'div',
        { class: 'camus-tools', role: 'toolbar', 'aria-label': t('Edit text'), lang: LANG, hidden: true },
        buttons(() => current),
      );
      document.body.append(toolbar);
    }
    toolbar.hidden = !refresh(toolbar);
    if (!toolbar.hidden) placeClear(place.node);
  }
  document.addEventListener('focusin', (e) => {
    if (!toolbar || toolbar.contains(e.target) || current.node.contains(e.target)) return;
    if (!e.target.closest('.camus-typemenu')) toolbar.hidden = true; // else it is the menu of one of its buttons
  });

  // A tool can do something now that could not when the text got the focus (the comments were still on their way): the
  // toolbar of the text that has the focus shows it.
  function update() {
    const focused = document.activeElement;
    if (current && current.node.contains(focused)) return showFor(current);
    const block = focused && focused.closest('[data-camus-block]');
    const shown = block && document.querySelector('.camus-tools:not([hidden])');
    if (shown && refresh(shown)) placeAbove(shown, block);
  }

  // ---- The way into the toolbar and back ---------------------------------------------------------
  let from = null; // the text the keyboard came from
  document.addEventListener('keydown', (e) => {
    const inTools = e.target.closest && e.target.closest('.camus-tools');
    if (e.key === 'F10' && e.altKey && !inTools) {
      const shown = document.querySelector('.camus-tools:not([hidden])');
      const first = shown && [...shown.querySelectorAll('button')].find((button) => !button.hidden && !button.disabled);
      if (!first) return;
      e.preventDefault();
      from = document.activeElement;
      first.focus();
    } else if (e.key === 'Escape' && inTools && from && from.isConnected) {
      e.preventDefault();
      from.focus();
    }
  });

  Object.assign(E, { textTools: { add, buttons, refresh, showFor, update } });
})();
