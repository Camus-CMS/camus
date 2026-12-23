// Start, router and shared frame of the editorial UI.
(function () {
  'use strict';
  const C = window.Camus;
  const {
    addedViews,
    api,
    clear,
    currentSite,
    decidesOnly,
    guard,
    h,
    i18n,
    icon,
    keepSite,
    logout,
    moderatesOnly,
    put,
    settings,
    siteByName,
    siteLabel,
    state,
    t,
    theme,
    translatesOnly,
    ui,
    workspace,
  } = C;

  // Where the UI opens when the address names no view: the start area of the user's settings (the dashboard unless they
  // chose another; content and media of the current site); the approvals for whoever only decides about requests, the
  // translation for whoever only translates Camus, the comments for whoever only moderates them.
  function startHash() {
    if (decidesOnly()) return '#/approvals';
    if (translatesOnly()) return '#/translate';
    if (moderatesOnly()) return '#/comments';
    const view = settings().start_view || 'dashboard';
    const site = currentSite();
    if ((view === 'content' || view === 'media') && site) return '#/' + view + '/' + encodeURIComponent(site.name);
    return '#/' + (['changes', 'tasks', 'extensions', 'releases'].includes(view) ? view : 'dashboard');
  }
  // The site a view works on: the one in its address (content, media), the one whose root holds the page (editor and
  // history; the deepest, should roots be nested), none for the others. It becomes the chosen site, so the selector in
  // the top bar never names another site than the view shows (a page opened from the changes or the extensions may
  // belong to any site).
  function siteOfView(view, params) {
    if (view === 'media' && params.site === C.LIBRARY) return null; // the library is no site: the chosen one stays
    if (view === 'content' || view === 'media' || view === 'visitors' || view === 'plugins')
      return siteByName(params.site) || currentSite();
    if (view === 'edit' || view === 'history')
      return state.sites
        .filter((s) => s.root && params.path.startsWith(s.root + '/'))
        .sort((a, b) => b.root.length - a.root.length)[0];
    return null;
  }
  function chooseSite(site) {
    if (!site) return;
    keepSite(site.name);
    const sel = document.getElementById('site-select');
    if (sel) sel.value = site.name;
  }

  const dec = (s) => {
    try {
      return s === undefined ? '' : decodeURIComponent(s);
    } catch {
      return s;
    }
  };
  // The entry of the navigation a view belongs to, where it has none of its own.
  const NAV_OF = { edit: 'content', history: 'content', review: 'approvals' };
  const routes = [
    [/^#\/dashboard$/, 'dashboard', t('Dashboard'), () => ({})],
    [
      /^#\/changes(?:\?(.*))?$/,
      'changes',
      t('Changes'),
      (m) => {
        const q = new URLSearchParams(m[1] || '');
        return {
          show: q.get('show') || '',
          month: q.get('month') || '',
          site: q.get('site') || '',
          mine: q.get('mine') === '1', // the changes the user wrote alone (see view-changes.js)
        };
      },
    ],
    [/^#\/workspaces$/, 'workspaces', t('Workspaces'), () => ({})],
    [/^#\/approvals$/, 'approvals', t('Approvals'), () => ({})],
    [
      /^#\/approvals\/([^/?]+)(?:\?(.*))?$/,
      'review',
      t('Review'),
      (m) => ({ id: dec(m[1]), path: new URLSearchParams(m[2] || '').get('path') || '' }),
    ],
    [/^#\/content(?:\/([^/]+))?(?:\/(.*))?$/, 'content', t('Content'), (m) => ({ site: dec(m[1]), dir: dec(m[2]) })],
    [
      /^#\/edit(\/[^?]*)(?:\?(.*))?$/,
      'edit',
      t('Content'),
      // comment: a comment to show at once (a link of an e-mail, see comments.js)
      (m) => ({ path: dec(m[1]), comment: new URLSearchParams(m[2] || '').get('comment') || '' }),
    ],
    [
      /^#\/history(\/[^?]*)(?:\?(.*))?$/,
      'history',
      t('History'),
      (m) => ({ path: dec(m[1]), withState: new URLSearchParams(m[2] || '').get('with') || '' }),
    ],
    [
      /^#\/media(?:\/([^/?]+))?(?:\?(.*))?$/,
      'media',
      t('Media'),
      (m) => {
        const q = new URLSearchParams(m[2] || '');
        return { site: dec(m[1]), show: q.get('show') || '', file: q.get('file') || '' };
      },
    ],
    [/^#\/extensions(?:\/(catalog|types))?$/, 'extensions', t('Extensions'), (m) => ({ tab: m[1] || '' })],
    [/^#\/releases$/, 'releases', t('Releases'), () => ({})],
    [/^#\/drafts$/, 'drafts', t('Drafts'), () => ({})],
    [/^#\/trash$/, 'trash', t('Trash'), () => ({})],
    [
      /^#\/search(?:\?(.*))?$/,
      'search',
      t('Search'),
      (m) => {
        const query = new URLSearchParams(m[1] || '');
        return {
          show: query.get('show') || '',
          q: query.get('q') || '',
          site: query.get('site') || '',
          days: query.get('days') || '',
          add: query.get('add') || '', // a word to begin a rule of the synonyms with
        };
      },
    ],
    [
      /^#\/tasks(?:\?(.*))?$/,
      'tasks',
      t('Tasks'),
      (m) => {
        const q = new URLSearchParams(m[1] || '');
        return { show: q.get('show') || '', subject: q.get('subject') || '', task: q.get('task') || '' };
      },
    ],
    [
      /^#\/statistics(?:\?(.*))?$/,
      'statistics',
      t('Statistics'),
      (m) => {
        const q = new URLSearchParams(m[1] || '');
        return { site: q.get('site') || '', days: q.get('days') || '', path: q.get('path') || '' };
      },
    ],
    [/^#\/maintenance$/, 'maintenance', t('Maintenance'), () => ({})],
    [/^#\/account$/, 'account', t('My account'), () => ({})],
    [/^#\/users$/, 'users', t('Users'), () => ({})],
    [/^#\/visitors(?:\/([^/]+))?$/, 'visitors', t('Visitors'), (m) => ({ site: dec(m[1]) })],
    [
      /^#\/comments(?:\/([^/?]+))?(?:\?(.*))?$/,
      'comments',
      t('Comments'),
      (m) => ({ site: dec(m[1]), show: new URLSearchParams(m[2] || '').get('show') || '' }),
    ],
    [/^#\/sites$/, 'sites', t('Sites'), () => ({})],
    [
      // a view of a plugin: #/plugins/<site>/<plugin>/<view>, with the parameters it gets (see plugin-views.js)
      /^#\/plugins(?:\/([^/?]+))?(?:\/([^/?]+)\/([^/?]+))?(?:\?(.*))?$/,
      'plugins',
      t('Plugins'),
      (m) => ({
        site: dec(m[1]),
        plugin: dec(m[2]),
        view: dec(m[3]),
        params: Object.fromEntries(new URLSearchParams(m[4] || '')),
      }),
    ],
    [
      /^#\/translate(?:\/([^/?]+))?(?:\?(.*))?$/,
      'translate',
      t('Translate'),
      (m) => {
        const query = new URLSearchParams(m[2] || '');
        return {
          code: dec(m[1]),
          part: query.get('part') || '',
          show: query.get('show') || '',
          q: query.get('q') || '',
          reference: query.get('reference'), // null: the one the view picks
          page: Number(query.get('page')) || 1,
        };
      },
    ],
    // the views a program built on Core adds (see C.addView)
    ...addedViews.map((view) => [view.route, view.id, view.title, view.params || (() => ({}))]),
  ];
  // The entries of the rail in their groups, from the second on under a heading (a line between two in the closed
  // rail): the dashboard and the work on the content, the way to the live sites (the workspaces, what changed, the
  // requests for approval, what was published, how it is visited), the administration. The fifth field names who alone
  // sees an entry: administrators, administrators of the built-in user management, who publishes a site where there are
  // accounts of visitors (of the comments: who moderates a site that takes comments), everybody where the live servers
  // count the visits (statistics), who publishes a site and members where there are workspaces, administrators and the
  // managers of a site (sites), where the server has plugins administrators and who works in a site that uses one
  // (plugins), and who translates Camus without being an administrator (translate).
  const publishesAny = () => (state.sites || []).some((s) => s.publishes);
  const NAV = [
    [
      ['dashboard', '#/dashboard', t('Dashboard'), 'dashboard'],
      ['content', '#/content', t('Content'), 'article'],
      ['media', '#/media', t('Media'), 'media'],
      ['drafts', '#/drafts', t('Drafts'), 'drafts'],
      ['tasks', '#/tasks', t('Tasks'), 'task'],
      ['comments', '#/comments', t('Comments'), 'comment', 'comments'],
      ['search', '#/search', t('Search'), 'search'],
      ['trash', '#/trash', t('Trash'), 'delete', 'trash'],
    ],
    [
      ['workspaces', '#/workspaces', t('Workspaces'), 'workspaces', 'workspaces'],
      ['changes', '#/changes', t('Changes'), 'changes'],
      ['approvals', '#/approvals', t('Approvals'), 'approval'],
      ['releases', '#/releases', t('Releases'), 'history'],
      ['statistics', '#/statistics', t('Statistics'), 'chart', 'statistics'],
    ],
    [
      ['sites', '#/sites', t('Sites'), 'public', 'sites'],
      ['users', '#/users', t('Users'), 'people', 'users'],
      ['visitors', '#/visitors', t('Visitors'), 'visitor', 'visitors'],
      ['extensions', '#/extensions', t('Extensions'), 'extension'],
      ['translate', '#/translate', t('Translate'), 'translate', 'translate'],
      ['plugins', '#/plugins', t('Plugins'), 'plugin', 'plugins'],
      ['maintenance', '#/maintenance', t('Maintenance'), 'build', 'admin'],
    ],
  ];
  // the entries of the views a program adds, where it says who sees them (a function in the fifth field)
  for (const { id, nav } of addedViews) {
    if (nav) NAV[nav.group].push([id, nav.href, nav.label, nav.icon, nav.visible || (() => true)]);
  }
  const HEADINGS = ['', t('Publishing'), t('Administration')];
  const FOLDS = 2; // the group that folds away
  const counted = (id) =>
    ['changes', 'approvals', 'drafts', 'tasks', 'extensions'].includes(id) ||
    addedViews.some((view) => view.id === id && view.nav && view.nav.count);

  let current = null; // the hash shown right now
  let cleanup = null;
  let seq = 0;
  const main = () => document.getElementById('main');

  // An entry of the navigation rail: the icon in its indicator, the label below it (beside it in the drawer of a narrow
  // window), then the number of changes (of the requests the user may approve, of the user's drafts, of the open tasks
  // for the user, of the news of the catalogs for an administrator), which the rail shows on the icon.
  const railItem = ([id, href, label, symbol], active) =>
    h(
      'a',
      { href, 'data-nav': id, 'aria-current': active ? 'page' : null, class: ['rail-item', active && 'active'] },
      h('span', { class: 'rail-icon' }, icon(symbol)),
      h('span', { class: 'rail-label' }, label),
      counted(id)
        ? h('span', {
            class: ['count', (id === 'drafts' || id === 'extensions') && 'soft'],
            id: id + '-count',
            hidden: true,
          })
        : null,
    );

  // The views of whoever works in the editorial UI without the role editor: the approvals where they decide about
  // requests, the translation where they translate Camus, the comments where they moderate them; null for everybody
  // else.
  function limitedTo() {
    if (!decidesOnly() && !translatesOnly() && !moderatesOnly()) return null;
    return [
      state.me.decides && 'approvals',
      state.me.translates && 'translate',
      state.me.moderates && 'comments',
    ].filter(Boolean);
  }

  function renderNav(active) {
    hideRailTip();
    const nav = clear(document.getElementById('nav'));
    const me = state.me;
    if (me && me.must_change_password) {
      // until the password is changed there is only the account
      nav.append(railItem(['account', '#/account', t('My account'), 'account'], true));
      return;
    }
    const sites = state.sites || [];
    const ONLY = {
      admin: () => me.admin,
      users: () => me.admin && me.users_managed,
      visitors: () => me.visitors && publishesAny(),
      comments: () => me.visitors && sites.some((s) => s.moderates && s.comments),
      statistics: () => me.analytics,
      workspaces: () =>
        me.workspaces && (publishesAny() || me.workspaces.available.length > 0 || !!me.workspaces.current),
      sites: () => me.admin || sites.some((s) => s.may_change_people),
      plugins: () => me.plugins && (me.admin || sites.some((s) => s.plugins.length)),
      trash: () => me.trash_days > 0,
      // administrators reach it from the languages among the extensions
      translate: () => !!me.translates && !me.admin,
    };
    // whoever only decides about requests, translates Camus or moderates comments sees the approvals, the translation
    // and the comments alone
    const limited = limitedTo();
    const visible = ([id, , , , only]) =>
      limited ? limited.includes(id) : !only || (!!me && !!(typeof only === 'function' ? only(me) : ONLY[only]()));
    NAV.forEach((group, index) => {
      const items = group.filter(visible);
      if (items.length) nav.append(railGroup(index, items, active, !nav.firstChild));
    });
    if (me) nav.append(railSettings(me));
  }

  // A group of entries of the rail. The first one shown stands without a heading, every other under its own, and in the
  // closed rail, which has no room for headings, below a line. The administration folds away under its heading, as
  // this browser remembers it, and then shows the entry of the view one is in alone; the closed rail shows every icon.
  const FOLDED = 'camus.rail-folded';
  function railGroup(index, items, active, first) {
    const entries = items.map((item) => railItem(item, active === item[0]));
    if (first || !HEADINGS[index]) return h('div', { class: 'rail-group' }, entries);
    const id = 'rail-group-' + index;
    if (index !== FOLDS)
      return h(
        'div',
        { class: 'rail-group', role: 'group', 'aria-labelledby': id },
        h('hr', { class: 'rail-divider' }),
        h('span', { class: 'rail-heading', id }, HEADINGS[index]),
        entries,
      );
    let folded = false;
    try {
      folded = localStorage.getItem(FOLDED) === 'true';
    } catch {
      /* storage blocked: open */
    }
    const chevron = h('span', { class: 'rail-chevron' });
    const heading = h(
      'button',
      { type: 'button', class: 'rail-heading', id, onclick: () => fold(!folded) },
      h('span', {}, HEADINGS[index]),
      chevron,
    );
    const group = h(
      'div',
      { class: 'rail-group', role: 'group', 'aria-labelledby': id },
      h('hr', { class: 'rail-divider' }),
      heading,
      entries,
    );
    function fold(now) {
      folded = now;
      try {
        localStorage.setItem(FOLDED, String(now));
      } catch {
        /* folded until the next view */
      }
      group.classList.toggle('folded', now);
      heading.setAttribute('aria-expanded', String(!now));
      put(clear(chevron), icon(now ? 'expand-more' : 'expand-less'));
    }
    fold(folded);
    return group;
  }

  // The foot of the drawer of a narrow window: the settings that leave the top bar there for want of room (the
  // language, the color scheme, signing out), which the styles show only there.
  function railSettings(me) {
    const language = h(
      'select',
      { id: 'rail-language', onchange: () => C.chooseLanguage(language.value, language) },
      Object.entries(i18n.languages).map(([code, name]) => h('option', { value: code, lang: code }, name)),
    );
    language.value = i18n.lang;
    return h(
      'div',
      { class: 'rail-settings' },
      h('label', { class: 'rail-setting', for: 'rail-language' }, t('Language')),
      language,
      h('p', { class: 'rail-setting' }, t('Color scheme')),
      theme.control(),
      me.source === 'local'
        ? h(
            'button',
            { type: 'button', class: 'btn', 'data-act': 'rail-logout', onclick: () => logout() },
            icon('logout'),
            t('Sign out'),
          )
        : null,
    );
  }

  // The menu button in the top bar opens and closes the rail: in a wide window the column beside the content, which
  // keeps its state (C.rail, theme.js), in a narrow one a drawer above it, which choosing an entry, the scrim or Escape
  // close. aria-expanded tells which of them is open. As long as the user has not chosen, the width of the window
  // decides whether the column is open.
  // (a browser without media queries, as the tests' jsdom: a wide window, which does not change)
  const media = (query) =>
    window.matchMedia ? window.matchMedia(query) : { matches: false, addEventListener: () => {} };
  const narrow = media('(max-width: 719px), (max-width: 1023px) and (max-height: 500px)');
  function showMenuState() {
    const open = narrow.matches ? document.body.classList.contains('nav-open') : C.rail.open();
    document.getElementById('nav-toggle').setAttribute('aria-expanded', String(open));
  }
  function setDrawer(open) {
    document.body.classList.toggle('nav-open', open);
    document.getElementById('nav-scrim').hidden = !open;
    showMenuState();
  }
  function trackDrawer() {
    const toggle = document.getElementById('nav-toggle');
    toggle.append(icon('menu'));
    showMenuState();
    narrow.addEventListener('change', () => setDrawer(false));
    media('(min-width: 1200px)').addEventListener('change', () => {
      C.rail.apply();
      showMenuState();
    });
    toggle.addEventListener('click', () => {
      if (!narrow.matches) {
        C.rail.choose(!C.rail.open());
        hideRailTip();
        showMenuState();
        return;
      }
      setDrawer(!document.body.classList.contains('nav-open'));
      if (document.body.classList.contains('nav-open')) {
        const first = document.querySelector('#nav .rail-item');
        if (first) first.focus();
      }
    });
    trackRailTip();
    document.getElementById('nav-scrim').addEventListener('click', () => setDrawer(false));
    document.getElementById('nav').addEventListener('click', (e) => {
      if (e.target.closest('a')) setDrawer(false);
    });
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && document.body.classList.contains('nav-open')) {
        setDrawer(false);
        toggle.focus();
      }
    });
  }

  // The closed rail shows the icons alone: the name of the entry under the pointer or with the focus (and its number)
  // stands in a tip beside it, which stays while the pointer moves onto it and goes with Escape. A screen reader reads
  // the name of the link, which keeps it, and not the tip.
  let railTip = null;
  const hideRailTip = () => railTip && (railTip.hidden = true);
  function trackRailTip() {
    const nav = document.getElementById('nav');
    railTip = h('div', { class: 'rail-tip', 'aria-hidden': 'true', hidden: true });
    document.body.append(railTip);
    const show = (item) => {
      if (!item || narrow.matches || C.rail.open()) return hideRailTip();
      const count = item.querySelector('.count:not([hidden])');
      railTip.textContent = item.querySelector('.rail-label').textContent + (count ? ' · ' + count.textContent : '');
      const box = item.getBoundingClientRect();
      const rtl = getComputedStyle(nav).direction === 'rtl';
      railTip.style.top = box.top + box.height / 2 + 'px';
      railTip.style.left = rtl ? '' : box.right + 'px';
      railTip.style.right = rtl ? document.documentElement.clientWidth - box.left + 'px' : '';
      railTip.hidden = false;
    };
    nav.addEventListener('mouseover', (e) => show(e.target.closest('.rail-item')));
    nav.addEventListener('mouseleave', (e) => e.relatedTarget !== railTip && hideRailTip());
    railTip.addEventListener('mouseleave', (e) => !nav.contains(e.relatedTarget) && hideRailTip());
    nav.addEventListener('focusin', (e) => show(e.target.closest('.rail-item')));
    nav.addEventListener('focusout', hideRailTip);
    nav.addEventListener('scroll', hideRailTip);
    document.addEventListener('keydown', (e) => e.key === 'Escape' && hideRailTip());
  }

  async function updateBadge() {
    const show = (id, n) => {
      const el = document.getElementById(id);
      if (el) {
        el.textContent = String(n);
        el.hidden = !n;
      }
    };
    const limited = limitedTo();
    try {
      if (!limited || limited.includes('approvals'))
        show('approvals-count', (await api.approvals({ limit: 1 })).open.filter((r) => r.may_approve).length);
    } catch {
      /* display is optional */
    }
    if (limited) return; // they see nothing else
    try {
      const d = await api.changes({ limit: 1 });
      show('changes-count', d.total.added + d.total.modified + d.total.deleted);
    } catch {
      /* display is optional */
    }
    try {
      show('drafts-count', (await api.drafts()).length);
    } catch {
      /* display is optional */
    }
    try {
      show('tasks-count', (await api.tasks({ state: 'open', mine: 'true' })).tasks.length);
    } catch {
      /* display is optional */
    }
    for (const { id, nav } of addedViews) {
      if (!nav || !nav.count || !document.getElementById(id + '-count')) continue; // not in the rail for this user
      try {
        show(id + '-count', await nav.count());
      } catch {
        /* display is optional */
      }
    }
    if (!state.me || !state.me.catalog) return;
    try {
      show('extensions-count', (await api.catalogNews()).news.length);
    } catch {
      /* display is optional */
    }
  }
  C.updateBadge = updateBadge;

  async function navigate(force) {
    const hash = targetHash();
    if (!force && hash === current) return;
    if (current !== null && !force && !(await guard.leave())) {
      if (location.hash !== current) location.hash = current; // back to the previous view
      return;
    }
    // the address moved on while the view was asked: that navigation goes on
    if (!force && hash !== location.hash) return;
    const my = ++seq;
    endView();
    const from = cameFrom();
    current = hash;
    const route = routes.find(([re]) => re.test(hash));
    const root = h('div', { class: 'view', 'data-view': route ? route[1] : 'unknown' });
    clear(main()).append(root);
    renderNav(route ? NAV_OF[route[1]] || route[1] : null);
    document.title = t('{view} – Camus Editorial', { view: route ? route[2] : t('Not found') });
    if (!route) {
      root.append(
        h(
          'div',
          { class: 'empty' },
          h('p', {}, t('This page does not exist.')),
          h('p', {}, h('a', { href: '#/dashboard' }, t('Go to the dashboard'))),
        ),
      );
      return;
    }
    const params = route[3](route[0].exec(hash));
    chooseSite(siteOfView(route[1], params));
    if (!(await showView(route[1], root, { ...params, from }, my))) return; // navigated elsewhere in the meantime
    updateBadge();
    main().focus({ preventScroll: true });
  }

  // The address to show: without one, the start of the user (written into the address, without a step in the
  // history), as for whoever only decides about requests or translates any address but theirs and the account; while
  // the password has to be changed, only the account.
  function targetHash() {
    let hash = location.hash;
    const limited = limitedTo();
    const view = (/^#\/([^/?]+)/.exec(hash) || [])[1];
    if (!hash || (limited && view !== 'account' && !limited.includes(view))) {
      hash = startHash();
      history.replaceState(history.state, '', location.pathname + location.search + hash);
    }
    if (state.me && state.me.must_change_password && hash !== '#/account') {
      location.hash = '#/account';
      hash = '#/account';
    }
    return hash;
  }

  // The address the view about to be shown was reached from, kept with its entry in the browser's history, so that
  // back, forward and a reload find it again: a new entry (without it yet) was reached from the view shown so far. Null
  // where the address was opened as it is.
  function cameFrom() {
    const saved = history.state;
    if (saved && 'from' in saved) return saved.from;
    history.replaceState({ ...saved, from: current }, '');
    return current;
  }

  // Lets the view that is shown clean up (what it returned when it was drawn) and forgets its guard.
  function endView() {
    if (cleanup) {
      try {
        cleanup();
      } catch {
        /* ignore */
      }
      cleanup = null;
    }
    guard.clear();
  }

  // Draws the view into root; my is the number of this navigation. False when another navigation came in the meantime.
  async function showView(view, root, params, my) {
    try {
      const r = await C.views[view](root, params);
      if (my !== seq) {
        if (typeof r === 'function') r();
        return false;
      }
      if (typeof r === 'function') cleanup = r;
    } catch (e) {
      if (my !== seq) return false;
      clear(root).append(
        h(
          'div',
          { class: 'banner error' },
          t('Something went wrong while showing this view: {error}', { error: e.message }),
        ),
      );
      if (window.console) console.error(e);
    }
    return true;
  }
  C.refresh = () => navigate(true);

  // The sites in the selector of the top bar (a site off the net says so).
  function fillSiteSelect() {
    const sel = document.getElementById('site-select');
    clear(sel).append(
      ...state.sites.map((s) =>
        h('option', { value: s.name }, s.disabled ? siteLabel(s) + ' · ' + t('off the net') : siteLabel(s)),
      ),
    );
    const cur = currentSite();
    if (cur) sel.value = cur.name;
    // nothing to choose (e.g. before the password change), or nothing to choose for (whoever only decides)
    sel.closest('label').hidden = !state.sites.length || !!limitedTo();
  }
  // After a change of the sites (view-sites.js): load them again, for every view and the selector.
  C.reloadSites = async () => {
    try {
      state.sites = await api.sites();
    } catch (e) {
      ui.reportError(e, t('Loading the sites'));
      return;
    }
    fillSiteSelect();
  };
  // The workspace the user works in: a switch before the sites where there is one to choose, beside "Working tree" (see
  // view-workspaces.js). Inside a workspace the frame is marked (app.css), so that nobody forgets where the changes go.
  function renderWorkspaceSwitch() {
    const status = state.me.workspaces;
    const current = workspace();
    document.body.classList.toggle('in-workspace', !!current);
    let box = document.getElementById('workspace-switch');
    if (!status || (!status.available.length && !current)) {
      if (box) box.remove();
      return;
    }
    if (!box) {
      box = h('label', { class: 'inline workspace-switch', id: 'workspace-switch' });
      const right = document.querySelector('.topbar-right');
      right.insertBefore(box, right.firstChild);
    }
    const sel = h(
      'select',
      { id: 'workspace-select', 'aria-label': t('Workspace'), onchange: () => C.chooseWorkspace(sel.value, sel) },
      h('option', { value: '' }, t('Working tree')),
      status.available.map((w) => h('option', { value: w.name }, w.title)),
    );
    sel.value = current ? current.name : '';
    put(clear(box), h('span', { class: 'visually-hidden' }, t('Workspace')), icon('workspaces'), sel);
    box.title = current
      ? t('You work in the workspace “{workspace}”: your changes stay in it until they are published.', {
          workspace: current.title,
        })
      : t('You work in the working tree.');
  }

  // Another workspace to work in ("": the working tree). Every view shows it from then on, so the one shown is drawn
  // again; a view of another site than the workspace's goes to the content of the workspace's site. Unsaved changes are
  // asked about first; a "no" keeps everything as it was. control: the select that asked for it.
  C.chooseWorkspace = async function (name, control) {
    const back = () => {
      const current = workspace();
      if (control) control.value = current ? current.name : '';
    };
    if (!(await guard.leave())) {
      back();
      return false;
    }
    try {
      await api.chooseWorkspace(name);
      state.me = await api.me();
    } catch (e) {
      back();
      ui.reportError(e, t('Choosing the workspace'));
      return false;
    }
    guard.clear();
    renderWorkspaceSwitch();
    const current = workspace();
    const site = current && siteByName(current.site);
    const shown = /^#\/(content|edit|media)(?:\/([^/?]*))?/.exec(location.hash);
    if (
      site &&
      shown &&
      !(shown[1] === 'edit' ? location.hash.startsWith('#/edit' + site.root + '/') : dec(shown[2]) === site.name)
    ) {
      chooseSite(site);
      location.hash = '#/content/' + encodeURIComponent(site.name);
      return true;
    }
    await navigate(true);
    return true;
  };

  // After a change of the workspaces (view-workspaces.js): what the user may work in, for the switch.
  C.reloadWorkspaces = async () => {
    try {
      state.me = await api.me();
    } catch (e) {
      ui.reportError(e, t('Loading the workspaces'));
      return;
    }
    renderWorkspaceSwitch();
  };

  function renderTopbar() {
    const me = state.me;
    const sel = document.getElementById('site-select');
    renderWorkspaceSwitch();
    fillSiteSelect();
    // A view of a site follows the choice; the editor shows a page of the site it leaves, so it gives way to the
    // content of the new site. Unsaved changes are asked about first (a "no" keeps the view and the site).
    sel.addEventListener('change', async () => {
      const hash = location.hash;
      const to = /^#\/(content|edit)/.test(hash)
        ? '#/content/' + encodeURIComponent(sel.value)
        : /^#\/media/.test(hash)
          ? '#/media/' + encodeURIComponent(sel.value)
          : /^#\/visitors/.test(hash)
            ? '#/visitors/' + encodeURIComponent(sel.value)
            : /^#\/plugins/.test(hash)
              ? '#/plugins/' + encodeURIComponent(sel.value)
              : null;
      if (to) {
        const chosen = sel.value;
        if (!(await guard.leave())) {
          sel.value = currentSite().name;
          return;
        }
        guard.clear();
        sel.value = chosen;
      }
      keepSite(sel.value);
      if (to) location.hash = to;
    });
    // the start of the user, as the address the UI opens with
    document.querySelector('.brand').setAttribute('href', startHash());
    renderThemeMenu();
    document.addEventListener('camus-theme', renderThemeMenu);
    // The account: the name beside an avatar with its initial (drawn by the CSS, so the name stays the only text of the
    // link), the roles below it, and signing out as an icon button.
    const name = me.name || me.user;
    put(
      clear(document.getElementById('user')),
      me.ai && me.ai.help && me.editor
        ? h(
            'button',
            {
              type: 'button',
              class: 'icon',
              id: 'help',
              title: t('Help'),
              'aria-label': t('Help'),
              'aria-expanded': 'false',
              onclick: () => C.ai.help.toggle(),
            },
            icon('help'),
          )
        : null,
      h(
        'a',
        {
          class: 'user-chip',
          href: '#/account',
          title: t('My account') + (me.roles.length ? ' · ' + me.roles.join(', ') : ''),
        },
        h('span', {
          class: 'avatar',
          'data-initial': (name || '?').trim().charAt(0).toUpperCase(),
          'aria-hidden': 'true',
        }),
        h(
          'span',
          { class: 'user-text' },
          h('span', { class: 'user' }, name),
          me.roles.length ? h('small', { class: 'user-roles' }, me.roles.join(', ')) : null,
        ),
      ),
      me.source === 'local'
        ? h(
            'button',
            {
              type: 'button',
              class: 'icon',
              id: 'logout',
              title: t('Sign out'),
              'aria-label': t('Sign out'),
              onclick: () => logout(),
            },
            icon('logout'),
          )
        : null,
    );
  }

  // The color scheme in the top bar: an icon button that shows the current one and opens the choice (saved in the
  // user's settings).
  function renderThemeMenu() {
    const box = document.getElementById('theme');
    // a choice made with the keyboard keeps the focus on the (new) button
    const hadFocus = box.contains(document.activeElement);
    const current = theme.current();
    put(
      clear(box),
      ui.menu(
        t('Color scheme'),
        theme.THEMES.map((choice) => ({
          id: 'theme-' + choice,
          label: theme.label(choice),
          icon: theme.iconOf(choice),
          checked: choice === current,
          onClick: () => theme.choose(choice),
        })),
        {
          id: 'theme',
          icon: theme.iconOf(current),
          title: t('Color scheme: {scheme}', { scheme: theme.label(current) }),
        },
      ),
    );
    if (hadFocus) box.querySelector('button').focus();
  }

  // The frame in index.html is written in English: its texts in the chosen language, and the choice of the language. A
  // new choice reloads the page, so that everything is built in the new language (unsaved changes are asked about
  // first, as when leaving a view). A language written from right to left turns the whole UI around (the styles go by
  // start and end, not left and right).
  function renderFrame() {
    document.documentElement.lang = i18n.lang;
    document.documentElement.dir = i18n.dir;
    document.title = t('Camus – Editorial');
    document.querySelector('.skip').textContent = t('Skip to content');
    document.getElementById('nav').setAttribute('aria-label', t('Main navigation'));
    document.getElementById('nav-toggle').setAttribute('aria-label', t('Menu'));
    const sel = document.getElementById('lang-select');
    sel.setAttribute('aria-label', t('Language'));
    sel.previousElementSibling.textContent = t('Language');
    clear(sel).append(
      ...Object.entries(i18n.languages).map(([code, name]) => h('option', { value: code, lang: code }, name)),
    );
    sel.value = i18n.lang;
    sel.addEventListener('change', () => C.chooseLanguage(sel.value, sel));
  }

  // A new language: saved in the user's settings (so it applies in every browser), then the page reloads, so that
  // everything is built in it. Unsaved changes are asked about first, as when leaving a view; if saving fails, nothing
  // changes. Not signed in (the UI could not start), it is only remembered by this browser. control: the select that
  // asked for it, set back when nothing changes.
  C.chooseLanguage = async function (code, control) {
    const back = () => {
      if (control) control.value = i18n.lang;
    };
    if (code === i18n.lang) return;
    if (guard.dirty({ unload: true }) && !window.confirm(t('There are unsaved changes. Leave the page anyway?'))) {
      back();
      return;
    }
    if (state.me) {
      if (control) control.disabled = true;
      try {
        state.me.settings = await api.saveSettings({ language: code });
      } catch (e) {
        if (control) control.disabled = false;
        back();
        ui.reportError(e, t('Saving the language'));
        return;
      }
    }
    i18n.choose(code);
    guard.clear();
    location.reload();
  };

  // The language of the user's settings decides, with one exception: a language chosen on the sign-in page just now (it
  // leaves a mark in the session of the tab) is the user's new choice and goes into the settings. A browser that shows
  // another language than the settings switches once (it remembers the language from then on). true: the page reloads,
  // nothing else is to be done.
  function followLanguage() {
    let chosen = null;
    try {
      chosen = sessionStorage.getItem('camus.lang-chosen');
      sessionStorage.removeItem('camus.lang-chosen');
    } catch {
      /* storage blocked */
    }
    const own = settings().language;
    if (chosen && chosen === i18n.lang) {
      if (chosen !== own)
        api
          .saveSettings({ language: chosen })
          .then((s) => {
            state.me.settings = s;
          })
          .catch((e) => ui.reportError(e, t('Saving the language')));
      return false;
    }
    if (own && own !== i18n.lang && i18n.choose(own)) {
      location.reload();
      return true;
    }
    return false;
  }

  // A table of the UI stands in a box of its own, which scrolls sideways where the table is wider than the room for it
  // (app.css): a table is never narrower than its columns, and with real names, addresses and roles the list of the
  // people outgrew a window of a tablet or a phone across, so that the whole page slid sideways. The views build their
  // tables as they like; each one is put into its box as it reaches the page.
  //
  // Sliding sideways hid what stands at the end of a row, mostly its buttons, on a phone and in the trash or the
  // releases on a tablet: so a table that does not fit its box wraps its buttons and, where that is not enough, folds
  // (see watchFold), each row a block with the head of its column in front of every cell (data-label, kept as the rows
  // change). The list of the content has a narrow form of its own and never folds.
  function boxTables() {
    const box = (table) => {
      if (!table.parentElement || table.parentElement.classList.contains('table-scroll')) return;
      const scroller = h('div', { class: 'table-scroll' });
      table.replaceWith(scroller);
      scroller.append(table);
      labelCells(table);
      watchFold(scroller, table);
    };
    new MutationObserver((records) => {
      for (const record of records)
        for (const node of record.addedNodes) {
          if (node.nodeType !== Node.ELEMENT_NODE) continue;
          if (node.matches('table.table')) box(node);
          else if (node.firstElementChild) node.querySelectorAll('table.table').forEach(box);
          const around = !node.matches('table') && node.closest('table.table');
          if (around) labelCells(around);
        }
    }).observe(document.body, { childList: true, subtree: true });
  }

  // labelCells gives every cell but the first of a row the head of its column (a cell spanning several columns, that of
  // its first), which a folded table shows in front of it; a column without a head (the buttons) gets none.
  function labelCells(table) {
    const heads = [];
    const headRow = table.tHead && table.tHead.rows[table.tHead.rows.length - 1];
    for (const th of headRow ? headRow.cells : []) {
      for (let i = 0; i < th.colSpan; i++) heads.push(i === 0 ? th.textContent.trim() : '');
    }
    for (const body of table.tBodies) {
      for (const row of body.rows) {
        let column = 0;
        for (const cell of row.cells) {
          const label = column > 0 ? heads[column] : '';
          if (label) cell.setAttribute('data-label', label);
          else cell.removeAttribute('data-label');
          column += cell.colSpan;
        }
      }
    }
  }

  // watchFold fits a table that is wider than its box: first the buttons of its rows wrap (class "squeezed"), which
  // keeps the table a table where little is missing, as in the trash or the releases beside the navigation of a
  // desktop; only where that is not enough it folds. Each time the box or the table changes its size (the window
  // turned, rows came or went, a row was filled in where it stood) the table is measured anew as it stands without
  // either.
  function watchFold(scroller, table) {
    if (!window.ResizeObserver || table.classList.contains('content-table')) return;
    const over = () => scroller.scrollWidth > scroller.clientWidth + 1;
    const fit = new ResizeObserver(() => {
      // the classes go and come back within the same frame, so nothing flickers
      table.classList.remove('squeezed', 'folded');
      if (over()) table.classList.add('squeezed');
      if (over()) table.classList.replace('squeezed', 'folded');
    });
    fit.observe(scroller);
    fit.observe(table);
  }

  // The height of the top bar, for what sticks below it (the head of the editor); it grows when the bar wraps.
  function trackTopbar() {
    const bar = document.querySelector('.topbar');
    const set = () => document.documentElement.style.setProperty('--topbar-h', bar.offsetHeight + 'px');
    if (window.ResizeObserver) new ResizeObserver(set).observe(bar);
    set();
  }

  // Session expired (or never existed): with the built-in login to the login page, otherwise a message.
  let leaving = false;
  C.onUnauthorized = () => {
    if (leaving || !state.me || state.me.source !== 'local') return;
    leaving = true;
    location.assign('/_camus/login?next=' + encodeURIComponent(location.pathname + location.search + location.hash));
  };
  C.onPasswordChange = () => {
    if (state.me) state.me.must_change_password = true;
    if (location.hash !== '#/account') location.hash = '#/account';
  };

  async function boot() {
    const asked = C.pageDialog.asked(); // a dialog over a page that is edited directly, not the UI
    if (asked) return C.pageDialog.run(asked, followLanguage);
    renderFrame();
    trackTopbar();
    trackDrawer();
    boxTables();
    try {
      state.me = await api.me();
      if (state.me.settings) theme.apply(state.me.settings.theme); // the user's choice, wherever they chose it
      if (followLanguage()) return;
      // Without the role "editor" (or with an obligation to change the password) there are no sites to load; whoever
      // only decides about requests compares their pages by the types of their sites, whoever only moderates comments
      // chooses among the sites they moderate, and neither needs the library
      const editing = !state.me.must_change_password && state.me.editor;
      [state.sites, state.library] = editing
        ? await Promise.all([api.sites(), api.library()])
        : [decidesOnly() || moderatesOnly() ? await api.sites() : [], null];
    } catch (e) {
      if (e.status === 401) {
        // not signed in: if there is a built-in login, go there
        try {
          const info = await api.authInfo();
          if (info.local) {
            leaving = true;
            location.assign(
              '/_camus/login?next=' + encodeURIComponent(location.pathname + location.search + location.hash),
            );
            return;
          }
        } catch {
          /* no built-in login: the message below */
        }
      }
      clear(main()).append(
        h(
          'div',
          { class: 'empty' },
          h(
            'h1',
            {},
            e.status === 401
              ? t('Not signed in')
              : e.status === 403
                ? t('No access')
                : t('The interface could not start'),
          ),
          h(
            'p',
            {},
            e.status === 401
              ? t('Please sign in and reload the page.')
              : e.status === 403
                ? t('You do not have the role “editor”.')
                : e.message,
          ),
        ),
      );
      return;
    }
    if (!state.me.editor && !limitedTo() && !state.me.must_change_password) {
      clear(main()).append(
        h(
          'div',
          { class: 'empty' },
          h('h1', {}, t('No access')),
          h(
            'p',
            {},
            t('Your account has no role for the editorial UI yet. Ask an administrator to give you the role “editor”.'),
          ),
          state.me.source === 'local'
            ? h('p', {}, h('button', { type: 'button', class: 'btn', onclick: () => logout() }, t('Sign out')))
            : null,
        ),
      );
      return;
    }
    renderTopbar();
    window.addEventListener('hashchange', () => navigate(false));
    navigate(true);
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot);
  else boot();
})();
