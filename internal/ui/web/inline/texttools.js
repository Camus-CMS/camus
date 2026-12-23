// Direct editing: what a text of the page has beside typing and its marks: a comment on it (inline/comments.js) and
// the AI service, which writes and revises it (inline/write.js). Each such tool is a button: in running text in the
// toolbar of the block (js/blockeditor.js), at a line of text, which has no toolbar of its own, in a small one above it
// while it is edited. Alt+F10 goes from the text into its toolbar, and Escape back, for those who work with the
// keyboard alone.
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const { LANG, h, icon, t } = E;
  const { placeAbove } = window.Camus;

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
    if (!toolbar.hidden) placeAbove(toolbar, place.node);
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
