// Direct editing: starts the editor of the page (the scripts in inline/, loaded before this one, see inline/core.js).
// Without editing, the page gets the button that turns it on; with it, every field the theme marks becomes editable.
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const {
    LANG,
    bar,
    buildBar,
    comparing,
    countEntries,
    countReferences,
    countValues,
    deviceSwitch,
    dirtyFields,
    fields,
    framed,
    goKeepingPlace,
    h,
    hasDraft,
    i18n,
    icon,
    info,
    keepPlace,
    keepsDrafts,
    leave,
    me,
    refreshBar,
    restorePlace,
    save,
    say,
    setKeepDrafts,
    setupBlocks,
    setupImage,
    setupEntries,
    setupReferences,
    setupDate,
    setupText,
    setupValue,
    showBar,
    t,
    translatePlaceholders,
    versionSwitch,
    viewUrl,
    watchAccessibility,
    watchComments,
    watchLive,
    watchPresence,
  } = E;

  // The color scheme of what the editor adds follows the user's choice in the settings of the editorial UI (by default
  // the system setting; the page itself keeps its own): at once what this browser remembers on this host, then what the
  // server says. The language of the settings is remembered for the next page: the texts of this one are built already
  // (a page opened from the UI brings it along).
  const SCHEME_KEY = 'camus.theme';
  const showScheme = (theme) => {
    if (theme === 'light' || theme === 'dark') document.documentElement.setAttribute('data-camus-theme', theme);
    else document.documentElement.removeAttribute('data-camus-theme');
  };
  try {
    showScheme(localStorage.getItem(SCHEME_KEY));
  } catch {
    /* storage blocked: the system setting until the server answers */
  }
  me().then((account) => {
    if (!account || !account.settings) return; // the system setting stays
    setKeepDrafts(!!account.settings.keep_drafts);
    showScheme(account.settings.theme);
    try {
      localStorage.setItem(SCHEME_KEY, account.settings.theme);
    } catch {
      /* shown anyway */
    }
    if (account.settings.language) i18n.choose(account.settings.language);
  });

  // A site with hidden parts the user does not see: the lists and links of the page leave them out, and a note in the
  // other corner says so (whatever else the editor shows).
  if (info.partial)
    document.body.append(
      h(
        'div',
        { class: 'camus-pill camus-partial', lang: LANG, role: 'note' },
        icon('visibility-off'),
        t('This preview leaves out parts you do not see'),
      ),
    );

  // A page that is not the user's to change (the people of its part or of its site keep them out): nothing is
  // editable, and a note in the corner says why, beside the switch of the devices.
  if (info.locked) {
    const note = h(
      'span',
      { class: 'camus-pill camus-locked', lang: LANG, role: 'status' },
      icon('lock'),
      t('Only its own people change this page'),
    );
    const devices = deviceSwitch();
    showBar(devices ? h('div', { class: 'camus-corner', lang: LANG }, devices, note) : note);
    restorePlace();
    return;
  }

  // View without editing: nothing is editable, only a small button brings editing back. With a draft the page shows it,
  // and a switch beside the button shows the saved page instead; another one shows the page as on a tablet or a phone
  // (inline/devices.js; in its frame they all stand below the frame).
  if (info.active === false) {
    const here = new URL(location.href);
    here.searchParams.delete('camus-draft'); // editing always works on the draft
    const pill = h(
      'a',
      {
        class: 'camus-pill',
        lang: LANG,
        href: '/_camus/edit?mode=on&to=' + encodeURIComponent(here.pathname + here.search),
        target: framed ? 'camus-device' : null, // below the frame of the device view it opens the page in the frame
        onclick: keepPlace,
        title: info.draft ? t('You have a draft of this page that is not saved yet') : t('Edit this page directly'),
      },
      icon('edit'),
      t('Edit'),
    );
    const devices = deviceSwitch();
    showBar(
      info.draft || devices
        ? h(
            'div',
            { class: 'camus-corner', lang: LANG },
            info.draft ? versionSwitch(!!info.saved, (saved) => goKeepingPlace(viewUrl(saved))) : null,
            devices,
            pill,
          )
        : pill,
    );
    restorePlace();
    return;
  }

  // Makes every field the theme marked editable, by its kind (data-camus-kind).
  function setupFields() {
    for (const node of document.querySelectorAll('[data-camus-field]')) {
      const path = node.dataset.camusField;
      if (fields.has(path)) continue;
      switch (node.dataset.camusKind) {
        case 'text':
          setupText(node, path, false);
          break;
        case 'plain':
          setupText(node, path, true);
          break;
        case 'blocks':
          setupBlocks(node, path);
          break;
        case 'image':
          setupImage(node, path);
          break;
        case 'select':
        case 'date':
        case 'datetime':
        case 'url':
        case 'value':
        case 'image-alt': // the description of an image a translation shows as its original has it
          setupValue(node, path);
          break;
        case 'references':
          setupReferences(node, path);
          break;
        case 'list':
          setupEntries(node, path);
          break;
        case 'series-date':
          setupDate(node);
          break;
        default:
          break;
      }
    }
  }

  // ---- Start -----------------------------------------------------------------------------------
  buildBar();
  if (!comparing) setupFields(); // the saved page beside a draft is only there to look at
  refreshBar();
  watchPresence(); // who else works on the page
  watchAccessibility(); // what the check finds in it
  watchLive(); // whether it is live as saved
  watchComments(); // what others and they themselves noted on it
  if (!comparing && !hasDraft() && !fields.size && !countValues() && !countReferences() && !countEntries())
    say(t('This theme marks no editable fields here. Use the form.'));
  restorePlace(); // after the fields are set up: the block editor rebuilds the text
  if (document.querySelector('[data-camus-placeholder]')) translatePlaceholders();
  markFallbacks();

  // A text the page shows as a version in another language has it until it is translated (see render.Env.Field).
  function markFallbacks() {
    for (const el of document.querySelectorAll('[data-camus-fallback]')) {
      const language = i18n.languageName(el.getAttribute('data-camus-fallback'));
      el.title = t('Not translated yet: shown as in {language}. What you type here is the translation.', { language });
    }
  }

  // Links inside editable fields do not lead away; other links put the typed text into the draft first. A jump inside
  // the page ("#main") leaves nothing behind.
  document.addEventListener('click', (e) => {
    const link = e.target.closest && e.target.closest('a[href]');
    if (!link || bar.el.contains(link)) return;
    if (link.closest('[data-camus-field]')) {
      e.preventDefault();
      return;
    }
    if (
      link.hash &&
      link.origin === location.origin &&
      link.pathname === location.pathname &&
      link.search === location.search
    )
      return;
    if ((dirtyFields().length || (hasDraft() && !keepsDrafts())) && !link.target) {
      e.preventDefault();
      leave(link.href);
    }
  });
  document.addEventListener('keydown', (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
      e.preventDefault();
      save(false);
    }
  });
  // Closing the window or reloading leaves no time to send the text: the browser asks.
  window.addEventListener('beforeunload', (e) => {
    if (dirtyFields().length) {
      e.preventDefault();
      e.returnValue = '';
    }
  });
})();
