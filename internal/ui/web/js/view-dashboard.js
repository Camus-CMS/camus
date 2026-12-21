// Dashboard: where the UI starts, unless the user's settings name another area. What waits for the user, at a glance,
// in cards that each load on their own and lead to their area: the requests the user may decide about, the pages
// somebody saved over their changes, the tasks for them, their drafts, the comments of visitors that wait for them,
// their own requests, what is not published yet, their preview links, what goes live or off the net at a time next
// (see calendar.js) and what went live last, what Camus finds lacking, the visits of the last week, and what the views
// a program adds count for them (see C.addView), and the cards of the plugins (see plugin-views.js);
// above them, where there is no site yet, that an administrator creates one. A card with nothing to say that is not
// always of interest (what was saved over the user's changes, the comments that wait, their requests, their preview
// links, what comes next, the counts of the added views) is left out.
(function () {
  'use strict';
  const C = window.Camus;
  const {
    addedViews,
    api,
    baseName,
    clear,
    countChips,
    draftChip,
    fmtDate,
    fmtDay,
    h,
    i18n,
    icon,
    put,
    siteByName,
    siteLabel,
    state,
    t,
    tn,
    workspace,
  } = C;
  C.views = C.views || {};

  const SHOWN = 5; // the entries a card lists at most; its area has them all
  const RECENT = 14 * 24 * 3600 * 1000; // how long a decision about one of the user's requests stays here
  // the states of a decided request the user learns of here: what others decided, or the time brought (not what they
  // withdrew or published directly themselves, nor one replaced by their next request)
  const DECIDED = ['approved', 'rejected', 'confirmed', 'live', 'missed'];
  const number = (n) => Number(n || 0).toLocaleString(i18n.locale);

  // A card: its title (a link to its area, where it has one) with its icon, the number of what it holds, its body and
  // its foot. load() fills it, again whenever it is given the card's refill (also el.refill, which answers whether the
  // card is shown): it answers {count, alert (the number asks for something to be done), content, foot} or null, which
  // takes the card away. A card that lists nothing and says so is "quiet": a slim one at the end of the grid (see
  // arrange), and every fill tells the grid.
  function card({ id, title, symbol, href, load }) {
    const count = h('span', { class: 'dash-count', 'data-count': '', hidden: true });
    const body = h('div', { class: 'dash-body' }, h('p', { class: 'muted' }, t('Loading …')));
    const foot = h('footer', { hidden: true });
    const el = h(
      'section',
      { class: 'card dash-card', 'data-card': id, 'aria-busy': 'true' },
      h(
        'header',
        { class: 'card-head' },
        h(
          'h2',
          { class: 'dash-title' },
          h(href ? 'a' : 'span', { href }, h('span', { class: 'dash-icon' }, icon(symbol)), title),
        ),
        count,
      ),
      body,
      foot,
    );
    async function fill() {
      el.setAttribute('aria-busy', 'true');
      let shown;
      try {
        shown = await load(fill);
      } catch (e) {
        el.removeAttribute('aria-busy');
        put(
          clear(body),
          h('p', { class: 'banner error' }, t('This could not be loaded: {error}', { error: e.message })),
        );
        return true;
      }
      el.removeAttribute('aria-busy');
      if (!shown) {
        el.remove();
        return false;
      }
      count.textContent = number(shown.count);
      count.hidden = !shown.count;
      count.classList.toggle('alert', !!shown.alert);
      put(clear(body), shown.content);
      put(clear(foot), shown.foot);
      foot.hidden = !shown.foot;
      el.classList.toggle('quiet', !shown.count && !!body.querySelector('.dash-empty') && !body.querySelector('li'));
      el.dispatchEvent(new CustomEvent('camus-card-filled', { bubbles: true }));
      return true;
    }
    fill();
    el.refill = fill;
    return el;
  }

  // The entries of a card: each with its main line (a link, mostly), a line below it, and chips at its end.
  const list = (items) => h('ul', { class: 'dash-list' }, items);
  const item = (attrs, main, below, chips) =>
    h(
      'li',
      attrs,
      h('div', { class: 'dash-main' }, main, below ? h('small', { class: 'muted' }, below) : null),
      chips ? h('div', { class: 'dash-chips' }, chips) : null,
    );
  // What a card says when it holds nothing: done ("✓"), or only a note.
  const nothing = (text, done) => h('p', { class: ['dash-empty', done && 'done'] }, done ? icon('check') : null, text);
  // Below the entries listed: how many more there are in the area.
  const more = (n) => (n > 0 ? h('p', { class: 'muted small dash-more' }, t('… and {n} more.', { n })) : null);
  const link = (href, label) => h('a', { class: 'btn text', href }, label, icon('arrow-forward'));

  // The approvals: open and decided requests (the last decided of every one, enough to find the user's own of the last
  // days among them), loaded once for the cards that need them.
  const approvals = () => api.approvals({ limit: 50 });

  // The requests the user may decide about: an emergency first, then what is overdue, then the one waiting longest.
  async function decide(list$) {
    const { open } = await list$;
    const rank = (request) =>
      request.state === 'emergency' ? 0 : (request.required || []).some((required) => required.overdue) ? 1 : 2;
    const mine = open
      .filter((request) => request.may_approve)
      .sort((a, b) => rank(a) - rank(b) || String(a.at).localeCompare(String(b.at)));
    return {
      count: mine.length,
      alert: mine.length > 0,
      content: mine.length
        ? [
            list(
              mine
                .slice(0, SHOWN)
                .map((request) =>
                  item(
                    { 'data-request': request.id },
                    h('a', { href: C.approvals.reviewHref(request.id) }, request.message || t('(no note)')),
                    C.approvals.metaOf(request),
                    C.approvals.stateChip(request),
                  ),
                ),
            ),
            more(mine.length - SHOWN),
          ]
        : nothing(t('Nothing waits for your decision.'), true),
      foot: link('#/approvals', t('All approvals')),
    };
  }

  // The open tasks for the user: what is overdue first, then by the day it is due (those without one last).
  async function tasks(refill) {
    const found = (await api.tasks({ state: 'open', mine: 'true' })).tasks;
    const day = (task) => task.due || '9999';
    found.sort((a, b) => Number(C.tasks.overdue(b)) - Number(C.tasks.overdue(a)) || day(a).localeCompare(day(b)));
    const overdue = found.filter(C.tasks.overdue).length;
    const changed = async (done) => {
      if (await done) {
        refill();
        C.updateBadge();
      }
    };
    return {
      count: found.length,
      alert: overdue > 0,
      content: found.length
        ? [
            overdue
              ? h(
                  'p',
                  { class: 'dash-note', 'data-info': 'overdue' },
                  h('span', { class: 'chip overdue' }, tn(overdue, 'one overdue', '{n} overdue')),
                )
              : null,
            list(
              found
                .slice(0, SHOWN)
                .map((task) =>
                  item(
                    { 'data-task': task.id, class: C.tasks.overdue(task) && 'overdue' },
                    h(
                      'button',
                      { type: 'button', class: 'task-title', onclick: () => changed(C.tasks.open(task)) },
                      task.title,
                    ),
                    C.tasks.subjectLink(task, true),
                    [C.tasks.stateChip(task), C.tasks.dueChip(task)],
                  ),
                ),
            ),
            more(found.length - SHOWN),
          ]
        : nothing(t('There is nothing for you to do.'), true),
      foot: [
        link('#/tasks?show=mine', t('All my tasks')),
        h(
          'button',
          { type: 'button', class: 'btn text', 'data-act': 'new-task', onclick: () => changed(C.tasks.create('')) },
          icon('add'),
          t('New task'),
        ),
      ],
    };
  }

  // The user's drafts, the last changed first; one whose page was saved since it began, or is gone, says so.
  async function drafts() {
    const found = (await api.drafts()).sort((a, b) => String(b.updated).localeCompare(String(a.updated)));
    return {
      count: found.length,
      content: found.length
        ? [
            list(
              found.slice(0, SHOWN).map((draft) => {
                const name = draft.title || baseName(draft.path);
                const site = siteByName(draft.site);
                return item(
                  { 'data-path': draft.path },
                  draft.gone ? h('span', {}, name) : h('a', { href: '#/edit' + draft.path }, name),
                  t('{site} · {time}', { site: site ? siteLabel(site) : draft.site, time: fmtDate(draft.updated) }),
                  draft.stale || draft.gone ? draftChip(draft) : null,
                );
              }),
            ),
            more(found.length - SHOWN),
          ]
        : nothing(t('You have no drafts.')),
      foot: link('#/drafts', t('All drafts')),
    };
  }

  // Pages somebody saved over changes of the user without having seen them (see overwritten.go): what of them is lost,
  // the way to the user's version and "OK", which says it was seen. None: no card.
  async function overwritten(refill) {
    const told = (await api.notices()).filter((notice) => notice.kind === 'overwritten');
    if (!told.length) return null;
    const seen = async (button, notice) => {
      try {
        await C.ui.busy(button, () => api.dismissNotices([notice.id]));
      } catch (e) {
        return void C.ui.reportError(e, t('Saved over your changes'));
      }
      refill();
    };
    return {
      count: told.length,
      alert: true,
      content: [
        list(
          told.slice(0, SHOWN).map((notice) => {
            const ok = h(
              'button',
              { type: 'button', class: 'btn small', 'data-act': 'notice-seen', onclick: () => seen(ok, notice) },
              t('OK'),
            );
            return item(
              { 'data-notice': notice.id, 'data-path': notice.path },
              h('a', { href: '#/edit' + notice.path }, notice.title || baseName(notice.path)),
              [C.presence.overwritten(notice), ' ', C.presence.lostFields(notice)],
              [
                notice.state ? h('a', { class: 'btn small', href: C.presence.noticeHref(notice) }, t('Compare')) : null,
                ok,
              ],
            );
          }),
        ),
        more(told.length - SHOWN),
      ],
    };
  }

  // The user's own requests: those that wait, and those decided in the last days (see DECIDED; a rejection with its
  // reason). None: no card.
  async function requests(list$) {
    const { open, decided } = await list$;
    const me = state.me.user;
    const since = Date.now() - RECENT;
    const when = (request) => new Date(request.went_live || (request.decision || {}).at || request.at).getTime();
    const waiting = open.filter((request) => request.by === me);
    const news = decided.filter(
      (request) => request.by === me && DECIDED.includes(request.state) && when(request) >= since,
    );
    const mine = [...waiting, ...news];
    if (!mine.length) return null;
    return {
      count: waiting.length,
      content: [
        list(
          mine.slice(0, SHOWN).map((request) => {
            const decision = request.decision || {};
            return item(
              { 'data-request': request.id },
              h('a', { href: C.approvals.reviewHref(request.id) }, request.message || t('(no note)')),
              request.state === 'rejected' && decision.note
                ? t('{user}: {note}', { user: decision.by || t('unknown'), note: decision.note })
                : request.live_at && (request.state === 'pending' || request.state === 'scheduled')
                  ? t('Goes live on {time}.', { time: fmtDate(request.live_at) })
                  : fmtDate(request.at),
              C.approvals.stateChip(request),
            );
          }),
        ),
        more(mine.length - SHOWN),
      ],
      foot: link('#/approvals', t('All approvals')),
    };
  }

  // The comments of visitors that wait for a decision, on the sites the user moderates that take comments (see
  // view-comments.js): the oldest first, each with its writer, its page and the beginning of its text.
  async function comments() {
    const sites = state.sites.filter((s) => s.moderates && s.comments);
    if (!state.me.visitors || !sites.length) return null;
    const answers = await Promise.all(sites.map((s) => api.comments(s.name, 'waiting')));
    const waiting = answers
      .flatMap((answer, i) => answer.comments.map((comment) => ({ ...comment, siteName: sites[i].name })))
      .sort((one, other) => (one.at < other.at ? -1 : 1));
    if (!waiting.length) return null;
    const href = (siteName) => '#/comments/' + encodeURIComponent(siteName) + '?show=waiting';
    return {
      count: waiting.length,
      alert: true,
      content: [
        list(
          waiting.slice(0, SHOWN).map((comment) =>
            item(
              { 'data-comment': comment.id },
              h(
                'a',
                { href: href(comment.siteName) },
                comment.text.length > 80 ? comment.text.slice(0, 80) + '…' : comment.text,
              ),
              t('{name} on “{page}”, {date}', {
                name: comment.name,
                page: comment.page_title || comment.page,
                date: fmtDate(comment.at),
              }),
              sites.length > 1 ? h('span', { class: 'chip' }, siteLabel(siteByName(comment.siteName))) : null,
            ),
          ),
        ),
        more(waiting.length - SHOWN),
      ],
      foot: link(href(waiting[0].siteName), t('All comments')),
    };
  }

  // What is not published yet: the counts, and the sites (themes, extensions) with the most changes.
  async function changes() {
    const diff = await api.changes({ limit: 1 });
    const total = diff.total.added + diff.total.modified + diff.total.deleted;
    const sum = (group) => group.added + group.modified + group.deleted;
    const groups = diff.groups.filter((group) => sum(group) > 0).sort((a, b) => sum(b) - sum(a));
    // a site by its title; a theme, an extension or the library by its kind, too, as a bare name may be either
    const label = (group) => {
      const site = group.scope.startsWith('site:') && siteByName(group.scope.slice(5));
      return site ? siteLabel(site) : C.scopeLabel(group);
    };
    return {
      count: total,
      content: total
        ? [
            groups.length > 1 || diff.unseen
              ? h('p', { class: 'dash-note' }, countChips(diff.total, diff.unseen))
              : null,
            list(
              groups
                .slice(0, SHOWN)
                .map((group) => item({ 'data-scope': group.scope }, label(group), null, countChips(group))),
            ),
            more(groups.length - SHOWN),
          ]
        : nothing(t('Everything is published.'), true),
      // the user's own, to publish them together (see view-changes.js)
      foot: total
        ? [link('#/changes', t('Go to the changes')), link('#/changes?mine=1', t('Only mine'))]
        : link('#/changes', t('Go to the changes')),
    };
  }

  // What went live last (what goes live at a time, the card of the calendar lists).
  async function live() {
    const [releases, activations] = await Promise.all([api.releases(), api.activations()]);
    const messages = new Map(releases.map((release) => [release.id, release.message]));
    const last = activations.slice(-3).reverse();
    return {
      content: [
        h('h3', { class: 'dash-sub' }, t('Went live last')),
        last.length
          ? list(
              last.map((activation) =>
                item(
                  { 'data-release': activation.release_id },
                  fmtDate(activation.at),
                  [activation.by || t('unknown'), messages.get(activation.release_id)].filter(Boolean).join(' · '),
                  activation.emergency ? h('span', { class: 'chip deleted' }, t('emergency')) : null,
                ),
              ),
            )
          : nothing(t('Nothing went live yet.')),
      ],
      foot: link('#/releases', t('All releases')),
    };
  }

  // What Camus finds lacking, by kind.
  async function hints() {
    const found = (await api.hints()).hints;
    const counts = {};
    for (const x of found) counts[x.kind] = (counts[x.kind] || 0) + 1;
    const kinds = C.hints.KINDS.filter((kind) => counts[kind]);
    return {
      count: found.length,
      content: found.length
        ? list(
            kinds.map((kind) =>
              item(
                { 'data-kind': kind },
                C.hints.kindLabel(kind),
                null,
                h('span', { class: 'chip' }, number(counts[kind])),
              ),
            ),
          )
        : nothing(t('Camus finds nothing lacking.'), true),
      foot: link('#/tasks?show=hints', t('All hints')),
    };
  }

  // The visits of the live sites in the last 7 days.
  async function statistics() {
    const report = await api.analytics({ days: 7 });
    const tile = (value, label, info) =>
      h('div', { class: 'stats-tile', 'data-info': info }, h('strong', {}, number(value)), h('span', {}, label));
    return {
      content: [
        h(
          'div',
          { class: 'stats-tiles' },
          tile(report.views, t('Page views'), 'views'),
          tile(report.visits, t('Visits'), 'visits'),
          tile(report.visitors, t('Visitors'), 'visitors'),
        ),
        h(
          'p',
          { class: 'muted small' },
          t('From {from} to {to}.', { from: fmtDay(report.from), to: fmtDay(report.to) }),
        ),
      ],
      foot: link('#/statistics?days=7', t('Go to the statistics')),
    };
  }

  // What the views a program adds count for the user (their number in the rail), and for an administrator the news of
  // the catalogs. Nothing counted: no card.
  async function others() {
    const me = state.me;
    const counted = addedViews.filter(({ nav }) => nav && nav.count && (!nav.visible || nav.visible(me)));
    const entries = await Promise.all([
      // a count that fails counts nothing, as in the rail
      ...counted.map(async ({ id, nav }) => ({
        id,
        href: nav.href,
        label: nav.label,
        n: await nav.count().catch(() => 0),
      })),
      me.catalog
        ? api.catalogNews().then((news) => ({
            id: 'extensions',
            href: '#/extensions/catalog',
            label: t('Extensions'),
            n: news.news.length,
          }))
        : null,
    ]);
    const shown = entries.filter((entry) => entry && entry.n > 0);
    if (!shown.length) return null;
    return {
      content: list(
        shown.map((entry) =>
          item(
            { 'data-other': entry.id },
            h('a', { href: entry.href }, entry.label),
            null,
            h('span', { class: 'chip' }, number(entry.n)),
          ),
        ),
      ),
    };
  }

  // The cards that hold something come first, those with nothing to show (slim, app.css) at the end, each group in the
  // order the cards were made in. A card does not move while the focus is in the grid, where it would lose it.
  function arrange(grid, natural) {
    const shown = natural.filter((el) => el.parentNode === grid);
    const wanted = [
      ...shown.filter((el) => !el.classList.contains('quiet')),
      ...shown.filter((el) => el.classList.contains('quiet')),
    ];
    const now = [...grid.children];
    if (wanted.every((el, i) => now[i] === el) || grid.contains(document.activeElement)) return;
    grid.append(...wanted);
  }

  // The cards are as high as what they hold, and the grid places each in the column where the cards above it end, with
  // no gap below a short one: every card spans as many of the grid's small rows as its height needs (the rows and the
  // room between cards, app.css). Where the browser cannot watch the heights, the cards stand in plain rows.
  const ROW = 4;
  const GAP = 16;
  const RETURN_AFTER = 5000; // milliseconds
  function stack(grid) {
    if (!window.ResizeObserver) return null;
    grid.classList.add('stacked');
    const span = (el) => (el.style.gridRowEnd = 'span ' + Math.ceil((el.offsetHeight + GAP) / ROW));
    const heights = new ResizeObserver((entries) => entries.forEach((entry) => span(entry.target)));
    const watch = (el) => el.nodeType === Node.ELEMENT_NODE && heights.observe(el);
    const added = new MutationObserver((records) => records.forEach((record) => record.addedNodes.forEach(watch)));
    [...grid.children].forEach(watch);
    added.observe(grid, { childList: true });
    return () => {
      heights.disconnect();
      added.disconnect();
    };
  }

  async function dashboardView(root) {
    const grid = h('div', { class: 'dash-grid' });
    const current = workspace();
    let rounds = 0;
    let natural = []; // the cards in the order they were made in
    let list$ = null; // the approvals, for the cards that need them
    grid.addEventListener('camus-card-filled', () => arrange(grid, natural));
    const unstack = stack(grid);
    function draw() {
      const me = state.me;
      const othersCard = card({ id: 'others', title: t('More for you'), symbol: 'extension', load: others });
      list$ = approvals();
      list$.catch(() => {}); // each card that needs the approvals says when they fail
      put(
        clear(grid),
        me.decides
          ? card({
              id: 'decide',
              title: t('For your decision'),
              symbol: 'approval',
              href: '#/approvals',
              load: () => decide(list$),
            })
          : null,
        card({ id: 'overwritten', title: t('Saved over your changes'), symbol: 'warning', load: overwritten }),
        card({ id: 'tasks', title: t('My tasks'), symbol: 'task', href: '#/tasks?show=mine', load: tasks }),
        card({ id: 'drafts', title: t('My drafts'), symbol: 'drafts', href: '#/drafts', load: drafts }),
        card({ id: 'comments', title: t('Comments that wait'), symbol: 'comment', href: '#/comments', load: comments }),
        card({
          id: 'requests',
          title: t('My requests'),
          symbol: 'approval',
          href: '#/approvals',
          load: () => requests(list$),
        }),
        card({ id: 'changes', title: t('Not published yet'), symbol: 'changes', href: '#/changes', load: changes }),
        card({
          id: 'preview-links',
          title: t('My preview links'),
          symbol: 'link',
          load: (refill) => C.previewLinks.card(refill, SHOWN),
        }),
        card({
          id: 'calendar',
          title: t('Coming up'),
          symbol: 'event',
          href: '#/changes?show=calendar',
          load: () => C.calendar.card(SHOWN),
        }),
        card({ id: 'live', title: t('Live'), symbol: 'history', href: '#/releases', load: live }),
        card({ id: 'hints', title: t('Hints'), symbol: 'warning', href: '#/tasks?show=hints', load: hints }),
        me.analytics
          ? card({
              id: 'statistics',
              title: t('Visits in the last 7 days'),
              symbol: 'chart',
              href: '#/statistics?days=7',
              load: statistics,
            })
          : null,
        othersCard,
      );
      natural = [...grid.children];
      // the cards of the plugins, before the last one, as soon as it is known which there are (not those of a round
      // the user drew anew meanwhile)
      const round = ++rounds;
      C.pluginViews
        .cards()
        .then((specs) => {
          if (round !== rounds) return;
          const shown = specs.map(card);
          if (othersCard.isConnected) othersCard.before(...shown);
          else grid.append(...shown);
          const at = natural.indexOf(othersCard);
          natural.splice(at < 0 ? natural.length : at, 0, ...shown);
        })
        .catch(() => {}); // the plugins could not be listed: no cards of theirs
    }
    // The cards fill anew in place, without a flash of "Loading …": with the button, and when the user comes back to
    // the dashboard from another tab or program, where they may have published, decided or done a task (not more often
    // than every few seconds: coming back fires two events). A card that went away for want of something to show
    // comes back when it has some; one with the focus in it stays as it is.
    let loaded = Date.now();
    function refresh() {
      loaded = Date.now();
      list$ = approvals();
      list$.catch(() => {});
      for (const el of natural) {
        if (el.contains(document.activeElement)) continue;
        el.refill().then((shown) => {
          if (!shown || el.isConnected) return;
          grid.append(el);
          arrange(grid, natural);
        });
      }
      C.updateBadge();
    }
    const onReturn = () => {
      if (document.visibilityState === 'visible' && Date.now() - loaded > RETURN_AFTER) refresh();
    };
    document.addEventListener('visibilitychange', onReturn);
    window.addEventListener('focus', onReturn);
    put(
      root,
      h(
        'div',
        { class: 'page-head' },
        h('div', {}, h('h1', {}, t('Dashboard')), h('p', { class: 'muted' }, t('What waits for you, at a glance.'))),
        h(
          'button',
          {
            type: 'button',
            class: 'btn',
            onclick: refresh,
          },
          t('Reload'),
        ),
      ),
      current
        ? h(
            'div',
            { class: 'banner', 'data-info': 'workspace' },
            icon('workspaces'),
            ' ',
            t('You work in the workspace “{workspace}”: your changes stay in it until they are published.', {
              workspace: current.title,
            }),
            ' ',
            h('a', { href: '#/workspaces' }, t('Workspaces')),
          )
        : null,
      // a new installation: nothing to edit before the first site
      (state.sites || []).length ? null : C.noSite(),
      grid,
    );
    draw();
    return () => {
      document.removeEventListener('visibilitychange', onReturn);
      window.removeEventListener('focus', onReturn);
      if (unstack) unstack();
    };
  }

  C.views.dashboard = dashboardView;
})();
