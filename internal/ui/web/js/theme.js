// The color scheme of the UI: the system setting, or always light or dark, as the user chose in their settings. The
// choice is kept on the server with the user (GET /_camus/api/me → settings.theme, PATCH /_camus/api/me/settings), so
// it follows them to every browser.
//
// This file is loaded in the head, without defer: before the page is drawn it applies what this browser remembers from
// the last visit, so the UI does not flash in the other scheme. app.js then applies what the server says, and the
// browser remembers that for next time. The CSS reads html[data-theme] (app.css); without the attribute the system
// setting decides.
//
// The same holds for the menu of a wide window (C.rail): open or closed is drawn as this browser remembers it.
(function () {
  'use strict';
  const C = (window.Camus = window.Camus || {});
  const KEY = 'camus.theme';
  const THEMES = ['system', 'light', 'dark'];
  const root = document.documentElement;

  // data-camus-theme as well: the block editor of the form has the look of direct editing (inline.css)
  function set(theme) {
    for (const name of ['data-theme', 'data-camus-theme']) {
      if (theme === 'light' || theme === 'dark') root.setAttribute(name, theme);
      else root.removeAttribute(name);
    }
  }
  let remembered = null;
  try {
    remembered = localStorage.getItem(KEY);
  } catch {
    /* storage blocked: the system setting until the server answers */
  }
  set(remembered);

  const current = () => root.getAttribute('data-theme') || 'system';

  // apply shows a scheme and remembers it in this browser; the views that show the choice hear of it ("camus-theme").
  function apply(theme) {
    const chosen = THEMES.includes(theme) ? theme : 'system';
    set(chosen);
    try {
      localStorage.setItem(KEY, chosen);
    } catch {
      /* the server keeps it anyway */
    }
    document.dispatchEvent(new CustomEvent('camus-theme', { detail: chosen }));
    return chosen;
  }

  // choose is the user's choice: shown at once and saved in their settings on the server.
  async function choose(theme) {
    const before = current();
    const chosen = apply(theme);
    if (chosen === before) return;
    try {
      const settings = await C.api.saveSettings({ theme: chosen });
      if (C.state && C.state.me) C.state.me.settings = settings;
    } catch (e) {
      C.ui.reportError(e, C.t('Saving the color scheme'));
    }
  }

  const label = (theme) => ({ system: C.t('System'), light: C.t('Light'), dark: C.t('Dark') })[theme];
  const iconOf = (theme) => ({ system: 'brightness-auto', light: 'light-mode', dark: 'dark-mode' })[theme];

  // The choice as a segmented button (the account page): one button per scheme, the chosen one pressed.
  function control() {
    const { h } = C;
    const buttons = THEMES.map((theme) =>
      h(
        'button',
        { type: 'button', class: 'segment', 'data-theme-choice': theme, onclick: () => choose(theme) },
        C.icon(iconOf(theme)),
        label(theme),
      ),
    );
    const group = h('div', { class: 'segmented', role: 'group', 'aria-label': C.t('Color scheme') }, buttons);
    const show = () => {
      for (const b of buttons) b.setAttribute('aria-pressed', String(b.dataset.themeChoice === current()));
    };
    // gone with its view
    const onTheme = () => (group.isConnected ? show() : document.removeEventListener('camus-theme', onTheme));
    document.addEventListener('camus-theme', onTheme);
    show();
    return group;
  }

  C.theme = { THEMES, current, apply, choose, label, iconOf, control };

  // The rail of a wide window is open, its entries with their icons and names, or closed, the icons alone
  // (html.rail-closed, app.css): as the menu button left it in this browser (app.js), else open in a window of 1200
  // pixels and more, where the content keeps room beside it. A narrow window shows it as a drawer instead.
  const RAIL = 'camus.rail';
  let railChosen = null; // the choice, also where the browser keeps nothing
  try {
    railChosen = localStorage.getItem(RAIL);
  } catch {
    /* storage blocked: the width decides */
  }
  const rail = {
    open: () => (railChosen ? railChosen === 'open' : window.innerWidth >= 1200),
    apply: () => root.classList.toggle('rail-closed', !rail.open()),
    choose(open) {
      railChosen = open ? 'open' : 'closed';
      try {
        localStorage.setItem(RAIL, railChosen);
      } catch {
        /* kept until the page is left */
      }
      rail.apply();
    },
  };
  rail.apply();
  C.rail = rail;
})();
