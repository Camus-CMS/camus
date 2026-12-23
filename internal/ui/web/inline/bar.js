// Direct editing: the bar at the bottom of the page. From its start to its end: the state of the page, whether it is
// live as saved (inline/publish.js), the switch Draft | Saved while there is a draft, the devices (inline/devices.js),
// undo and redo, "Save", "Publish …", the menu "More", and the eye, which shows the page without editing. What is
// needed less often is in the menu; what the check of accessibility found (inline/accessibility.js) shows as a number
// on its button too. On a phone the state, the eye and the menu (three dots there) make the first row, the other
// buttons the second (inline.css).
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const {
    LANG,
    accessibilityDialog,
    bar,
    comparing,
    deviceSwitch,
    discard,
    flush,
    h,
    hasChanges,
    hasDraft,
    icon,
    info,
    leave,
    liveChip,
    me,
    publishButton,
    save,
    showBar,
    showCount,
    showVersion,
    step,
    stepKey,
    t,
    toUI,
    uiDialog,
    versionSwitch,
  } = E;
  const mac = /Mac|iPhone|iPad/.test(navigator.platform);

  // A button that is an icon: its name (label) is its title too, unless attrs has another.
  const iconButton = (name, label, attrs) =>
    h('button', { type: 'button', class: 'camus-iconbtn', title: label, 'aria-label': label, ...attrs }, icon(name));

  // An icon that shows only on a phone (camus-short), or only elsewhere (camus-long).
  function iconFor(className, name) {
    const el = icon(name);
    el.classList.add(className);
    return el;
  }

  // ---- The menu "More" ---------------------------------------------------------------------------
  let account = null; // what the server says of the user, once it answered: whether it makes preview links
  let closeMenu = null; // while the menu is open

  // The form has the draft too, so there is nothing to ask before going there.
  async function openForm() {
    const go = () => toUI('/_camus/ui/#/edit' + info.path);
    if (await flush(false, go)) go();
  }

  // The items of the menu as the page is now; "-" is a line between two groups.
  function menuItems() {
    // a page whose name begins with "_" is none a visitor opens (the not-found page, say): no link shows it
    const linked = account && account.preview_link_days > 0 && !/^_/.test(info.path.split('/').pop());
    return [
      { act: 'open-form', icon: 'article', label: t('Open in the form'), run: openForm },
      // what the page does not show; the types without metadata have none (inline/settings.js, loaded after this one)
      !comparing && E.hasSettings()
        ? { act: 'page-settings', icon: 'tune', label: t('Page settings …'), run: E.openSettings }
        : null,
      // where the bar has no room for the switch Draft | Saved (inline.css)
      !comparing && hasDraft()
        ? {
            act: 'look-saved',
            icon: 'page',
            label: t('Look at the saved page'),
            run: () => showVersion(true),
            className: 'camus-noswitch',
          }
        : null,
      linked
        ? {
            act: 'preview-link',
            icon: 'link',
            label: t('Preview link …'),
            run: () => uiDialog('preview-link', t('Preview link')),
          }
        : null,
      { act: 'history', icon: 'history', label: t('History'), run: () => leave('/_camus/ui/#/history' + info.path) },
      '-',
      // inline/comments.js, loaded after this one
      E.hasComments()
        ? {
            act: 'comments',
            icon: 'comment',
            label: t('Comments'),
            count: E.showCommentCount,
            run: E.commentsDialog,
          }
        : null,
      comparing
        ? null
        : {
            act: 'accessibility',
            icon: 'accessibility',
            label: t('Accessibility'),
            count: showCount,
            run: accessibilityDialog,
          },
      { act: 'discard', icon: 'delete', label: t('Discard draft'), run: discard, disabled: !hasChanges() },
    ].filter(Boolean);
  }

  // An item as an entry of the menu. Its count puts a number behind its name and says what it counts (the title).
  function menuEntry(item) {
    if (item === '-') return h('li', { class: 'camus-menuline', role: 'separator' });
    let count = null;
    let title = null;
    if (item.count) {
      count = h('span', { class: 'camus-count', hidden: true });
      title = item.count(count);
    }
    return h(
      'li',
      { role: 'none', class: item.className },
      h(
        'button',
        {
          type: 'button',
          class: 'camus-menuitem',
          role: 'menuitem',
          'data-act': item.act,
          title,
          disabled: item.disabled,
          onclick: () => {
            closeMenu();
            bar.more.focus(); // where the focus comes back to, once a dialog of the item closed
            item.run();
          },
        },
        h('span', { class: 'camus-menuicon' }, icon(item.icon)),
        h('span', { class: 'camus-menulabel' }, item.label),
        count ? [' ', count] : null, // the word and the number are two, in the name of the item too
      ),
    );
  }

  // Opens the menu above its button: the arrow keys go through it, Escape and Tab close it, and so does a click
  // elsewhere, in the page or, below the frame of the device view, in the document around it.
  function openMenu() {
    const menu = h('ul', { class: 'camus-menu', role: 'menu', 'aria-label': t('More') }, menuItems().map(menuEntry));
    const places = new Set([document, bar.el.ownerDocument]);
    const outside = (e) => {
      if (!menu.contains(e.target) && !bar.more.contains(e.target)) closeMenu();
    };
    menu.addEventListener('keydown', (e) => {
      const items = [...menu.querySelectorAll('.camus-menuitem:not([disabled])')].filter(
        (item) => getComputedStyle(item.parentElement).display !== 'none',
      );
      const at = items.indexOf(menu.ownerDocument.activeElement);
      const to = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: items.length - 1 }[e.key];
      if (to !== undefined) {
        e.preventDefault();
        items[(to + items.length) % items.length].focus();
      } else if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation(); // it closes the menu, not the device view around it
        closeMenu();
        bar.more.focus();
      } else if (e.key === 'Tab') closeMenu();
    });
    closeMenu = () => {
      closeMenu = null;
      menu.remove();
      bar.more.setAttribute('aria-expanded', 'false');
      for (const place of places) place.removeEventListener('mousedown', outside, true);
    };
    for (const place of places) place.addEventListener('mousedown', outside, true);
    bar.more.setAttribute('aria-expanded', 'true');
    bar.more.after(menu);
    menu.querySelector('.camus-menuitem').focus();
  }

  function moreButton() {
    bar.count = h('span', { class: 'camus-count', hidden: true });
    bar.more = h(
      'button',
      {
        type: 'button',
        class: 'camus-btn camus-morebtn',
        'data-act': 'more',
        'aria-haspopup': 'menu',
        'aria-expanded': 'false',
        'aria-label': t('More'),
        title: t('More'),
        onclick: () => (closeMenu ? closeMenu() : openMenu()),
      },
      iconFor('camus-short', 'more-vert'),
      h('span', { class: 'camus-long' }, t('More')),
      ' ', // the word and the number are two; the bar lays them out with a gap
      bar.count,
      iconFor('camus-long', 'caret-down'),
    );
    return h('div', { class: 'camus-morewrap' }, bar.more);
  }

  // ---- The bar -----------------------------------------------------------------------------------
  function buildBar() {
    me().then((answer) => {
      account = answer;
    });
    bar.status = h(
      'span',
      { class: 'camus-status', role: 'status' },
      comparing ? t('The saved page – your draft is unchanged') : t('No changes'),
    );
    if (!comparing) {
      const undo = t('Undo a step');
      const redo = t('Redo a step');
      bar.undo = iconButton('undo', undo, {
        title: undo + (mac ? ' (⌘Z)' : ' (Ctrl+Z)'),
        disabled: true,
        onclick: () => step(true),
      });
      bar.redo = iconButton('redo', redo, {
        title: redo + (mac ? ' (⇧⌘Z)' : ' (Ctrl+Y)'),
        disabled: true,
        onclick: () => step(false),
      });
      bar.save = h(
        'button',
        { type: 'button', class: 'camus-btn', 'data-act': 'save', disabled: true, onclick: () => save(false) },
        t('Save'),
      );
      document.addEventListener('keydown', stepKey, true);
    }
    bar.switcher = hasDraft() ? versionSwitch(comparing, showVersion) : null;
    // The state stands below the title, so that one row holds the switches and the buttons as well; where the window is
    // narrower, they give way to each other (inline.css). In the frame of the device view the bar stands below the
    // frame (inline/devices.js).
    bar.el = h(
      'div',
      {
        class: 'camus-bar' + (comparing ? ' comparing' : ''),
        role: 'region',
        'aria-label': t('Direct editing'),
        lang: LANG,
      },
      h(
        'div',
        { class: 'camus-head' },
        icon('edit'),
        h(
          'div',
          { class: 'camus-heading' },
          h('strong', { class: 'camus-title camus-long' }, t('Direct editing')),
          bar.status,
        ),
      ),
      liveChip(),
      bar.switcher,
      deviceSwitch(),
      h('span', { class: 'camus-grow' }),
      comparing ? null : h('div', { class: 'camus-actions' }, bar.undo, bar.redo, bar.save, publishButton()),
      h(
        'div',
        { class: 'camus-tail' },
        moreButton(),
        iconButton('visibility', t('View without editing'), {
          'data-act': 'view',
          onclick: () =>
            leave('/_camus/edit?mode=off&to=' + encodeURIComponent(location.pathname + location.search), true),
        }),
      ),
    );
    showBar(bar.el);
    document.body.classList.add('camus-editing');
  }

  Object.assign(E, { buildBar });
})();
