// The session of the editorial UI: who is signed in and the sites they work on (state), the site the UI works on
// (chosen per browser tab), the workspace the user works in, and the guard that keeps unsaved changes from being left
// by accident. The views and the app use these; the app fills state when it starts.
(function () {
  'use strict';
  const C = window.Camus;
  const { h, t } = C;

  // library: the files every site can use (GET /library, see docs/DAM.md), null while there is none. It is no site: the
  // selector in the top bar never names it, but the media view and the pickers offer it as a source of its own.
  const state = { me: null, sites: [], library: null };
  const LIBRARY = 'library';
  const siteByName = (n) => state.sites.find((s) => s.name === n);
  // What a site is called where the UI offers it: its title (the setting site_title of its theme), else its name.
  const siteLabel = (s) => (s && (s.title || s.name)) || '';
  // What a folder of a site is called where the UI names it (folderPath: in the site, "/program/music"): the title of
  // its page, else its name; the folder of a further language in the root of the site the name of that language.
  const folderLabel = (s, folderPath, title) => {
    const name = folderPath.split('/').filter(Boolean).pop() || '';
    const language = /^\/[^/]+$/.test(folderPath) && ((s && s.languages) || []).slice(1).includes(name);
    return language ? C.i18n.languageName(name) : title || name;
  };
  // What the types of a site are called in a choice among them: their titles, else their names; the name stands beside
  // a title only where another type of the choice has the same title.
  const typeLabels = (s, types) => {
    const titleOf = (typ) => (s && s.schemas && s.schemas[typ] && s.schemas[typ].title) || typ;
    const titles = types.map(titleOf);
    return new Map(
      types.map((typ, i) => [
        typ,
        titles.indexOf(titles[i]) === titles.lastIndexOf(titles[i]) || titles[i] === typ
          ? titles[i]
          : titles[i] + ' (' + typ + ')',
      ]),
    );
  };
  // The site or the library a media view shows (#/media/library).
  const mediaSource = (n) => (n === LIBRARY ? state.library : siteByName(n));
  // the user's settings (empty before the user is known)
  const settings = () => (state.me && state.me.settings) || {};
  // The site the UI works on: the one chosen in this tab (the session of the browser tab, so two tabs can work on two
  // sites), at first the start site of the user's settings, otherwise the default site.
  const SITE_KEY = 'camus.site';
  const tabSite = () => {
    try {
      return sessionStorage.getItem(SITE_KEY);
    } catch {
      return null;
    }
  };
  const keepSite = (name) => {
    try {
      sessionStorage.setItem(SITE_KEY, name);
    } catch {
      /* storage blocked: the start site again next time */
    }
  };
  const startSite = () => siteByName(settings().start_site) || state.sites.find((s) => s.default) || state.sites[0];
  const currentSite = () => siteByName(tabSite()) || startSite();
  // The workspace the user works in (see view-workspaces.js): its definition, null in the working tree. Every request
  // reads and writes it; within it only its paths (relative to the root of its site) can be changed.
  const workspace = () => (state.me && state.me.workspaces && state.me.workspaces.current) || null;
  // Whether the user only decides about requests (see view-approvals.js): without the role editor, they see the
  // approvals, look at what a request changes and decide, and nothing else.
  const decidesOnly = () => !!state.me && !state.me.editor && !!state.me.decides && !state.me.must_change_password;
  // Whether the user translates Camus without the role editor (see view-translate.js): the UI shows them only the
  // translation (and the approvals, where they decide about requests as well).
  const translatesOnly = () =>
    !!state.me && !state.me.editor && !!state.me.translates && !state.me.must_change_password;
  // Whether the user moderates the comments of the visitors without the role editor (see view-comments.js): the UI
  // shows them only the comments (and the approvals or the translation, where they decide or translate as well).
  const moderatesOnly = () => !!state.me && !state.me.editor && !!state.me.moderates && !state.me.must_change_password;
  // Whether the workspace the user works in lets the file change (true in the working tree). Only a hint for the UI:
  // the server decides, and lets the metadata of a file change along with it as well.
  const workspaceCovers = (resourcePath) => {
    const current = workspace();
    if (!current) return true;
    const site = siteByName(current.site);
    if (!site || !resourcePath.startsWith(site.root + '/')) return false;
    const rel = resourcePath.slice(site.root.length);
    return current.paths.some((p) => p === '/' || rel === p || rel.startsWith(p + '/'));
  };
  // The site a file lies in, undefined outside every site.
  const siteOfPath = (resourcePath) =>
    state.sites.find((s) => resourcePath === s.root || resourcePath.startsWith(s.root + '/'));
  // The part with people of its own of a site that is or holds a file or folder (see the parts of a site: a folder, a
  // page or a file; the innermost, compared without regard to case, as the server does), null where none does.
  const partOf = (site, resourcePath) => {
    if (!site) return null;
    const rel = (resourcePath.slice(site.root.length) || '/').toLowerCase();
    let found = null;
    for (const part of site.parts || []) {
      const p = part.path.toLowerCase();
      if ((rel === p || rel.startsWith(p + '/')) && (!found || p.length > found.path.length)) found = part;
    }
    return found;
  };
  // Whether the people of its site and of its parts let the user change a file (true outside every site). Only a hint
  // for the UI: the server decides.
  const peopleLetChange = (resourcePath) => {
    const site = siteOfPath(resourcePath);
    if (!site) return true;
    const part = partOf(site, resourcePath);
    return part ? part.changes : site.changes !== false;
  };
  // A note for a page, file or folder the user can read but not change: it lies outside the workspace they work in, or
  // the people of its part or its site keep them out. null where they may change it.
  const changeNote = (resourcePath) => {
    if (!workspaceCovers(resourcePath)) {
      return h(
        'div',
        { class: 'banner warn', role: 'status', 'data-info': 'outside-workspace' },
        t('This lies outside the workspace “{workspace}”: it can be read here, not changed.', {
          workspace: workspace().title,
        }),
        ' ',
        h('a', { href: '#/workspaces' }, t('Workspaces')),
      );
    }
    if (peopleLetChange(resourcePath)) return null;
    const part = partOf(siteOfPath(resourcePath), resourcePath);
    return h(
      'div',
      { class: 'banner warn', role: 'status', 'data-info': 'part-people' },
      part
        ? t('Only the people of {part} change this: it can be read here, not changed.', { part: part.path })
        : t('You work only in the parts of this site you are named for: this can be read here, not changed.'),
    );
  };

  // Unsaved changes: views report with set(fn) whether they have any. fn gets {unload: true} when the whole page goes
  // away (closing the window, a reload): changes that are still on their way into a draft count then, while another
  // view of the UI leaves them time to arrive. A view may also ask itself before it is left (onLeave, a promise of true
  // to go on): the editor asks what becomes of the draft.
  let guardFn = null;
  let leaveFn = null;
  let asking = null; // the question being asked right now: a second way out (the back button) waits for the same answer
  const guard = {
    set: (fn, onLeave) => {
      guardFn = fn;
      leaveFn = onLeave || null;
    },
    clear: () => {
      guardFn = leaveFn = null;
    },
    dirty: (o) => !!(guardFn && guardFn(o || {})),
    // May the view be left? The view asks (onLeave), or else unsaved changes are asked about.
    leave: () => {
      if (!asking) {
        asking = (async () =>
          leaveFn
            ? leaveFn()
            : !guard.dirty() || window.confirm(t('There are unsaved changes. Leave the page anyway?')))().finally(
          () => {
            asking = null;
          },
        );
      }
      return asking;
    },
  };
  window.addEventListener('beforeunload', (e) => {
    if (guard.dirty({ unload: true })) {
      e.preventDefault();
      e.returnValue = '';
    }
  });

  // What a view of a site shows when there is none: administrators create one under "Sites".
  const noSite = () =>
    h(
      'div',
      { class: 'empty' },
      h('p', {}, t('There is no site yet.')),
      state.me && state.me.admin
        ? h('p', {}, h('a', { class: 'btn primary', href: '#/sites' }, t('Create a site')))
        : h('p', { class: 'muted' }, t('An administrator creates the sites.')),
    );

  Object.assign(C, {
    state,
    settings,
    siteByName,
    siteLabel,
    folderLabel,
    typeLabels,
    mediaSource,
    LIBRARY,
    startSite,
    currentSite,
    keepSite,
    workspace,
    decidesOnly,
    translatesOnly,
    moderatesOnly,
    workspaceCovers,
    partOf,
    peopleLetChange,
    changeNote,
    guard,
    noSite,
  });
})();
