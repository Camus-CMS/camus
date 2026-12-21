// The calendar: what goes live at a time (the requests with one) and what goes off the net at a time (the pages,
// folders and sites with an offline time), as GET /_camus/api/calendar gives it. Changes shows it a month at a time
// (view-changes.js), the dashboard the next things to come; each entry stands at its day and time in the time zone
// of its site, which the server works out.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, encPath, h, i18n, icon, put, siteLabel, siteByName, state, t, ui } = C;

  const MONTH = /^\d{4}-\d{2}$/;

  // the month of a day in the browser, 2026-12
  const monthOf = (date) => date.getFullYear() + '-' + String(date.getMonth() + 1).padStart(2, '0');
  // the month before or after one (by steps)
  const shiftMonth = (month, steps) => {
    const [year, number] = month.split('-').map(Number);
    return monthOf(new Date(year, number - 1 + steps, 1));
  };
  // a month and a day as words in the language of the UI (written in UTC, as the server gives them already in the
  // time zone of their sites)
  const monthTitle = (month) =>
    new Date(month + '-15T12:00:00Z').toLocaleDateString(i18n.locale, {
      month: 'long',
      year: 'numeric',
      timeZone: 'UTC',
    });
  const dayTitle = (day) =>
    new Date(day + 'T12:00:00Z').toLocaleDateString(i18n.locale, {
      weekday: 'long',
      day: 'numeric',
      month: 'long',
      timeZone: 'UTC',
    });
  const shortDay = (day) =>
    new Date(day + 'T12:00:00Z').toLocaleDateString(i18n.locale, {
      weekday: 'short',
      day: 'numeric',
      month: 'short',
      timeZone: 'UTC',
    });

  const sitesOf = (entry) => (entry.sites || []).map((name) => siteLabel(siteByName(name) || { name })).join(', ');

  // What an entry says: a link to what it is about, a line about it and its chips.
  function describe(entry) {
    if (entry.kind === 'live') {
      const request = entry.request;
      return {
        main: h('a', { href: '#/approvals/' + encodeURIComponent(request.id) }, request.message || t('(no note)')),
        below: [sitesOf(entry) || t('all sites'), request.by].filter(Boolean).join(' · '),
        chips: [h('span', { class: 'chip ok' }, t('goes live')), ' ', C.approvals.stateChip(request)],
      };
    }
    const site = encodeURIComponent((entry.sites || [])[0] || '');
    const href =
      entry.what === 'page'
        ? '#/edit' + encPath(entry.file)
        : '#/content/' + site + (entry.address === '/' ? '' : encPath(entry.address));
    const what = { page: null, folder: t('folder'), site: t('whole site') }[entry.what];
    return {
      main: h('a', { href }, entry.title || entry.address),
      below: [sitesOf(entry), entry.what === 'site' ? null : entry.address].filter(Boolean).join(' · '),
      chips: [
        h('span', { class: 'chip deleted' }, entry.past ? t('went offline') : t('goes offline')),
        what ? [' ', h('span', { class: 'chip' }, what)] : null,
        entry.published ? null : [' ', h('span', { class: 'chip draft' }, t('not published yet'))],
      ],
    };
  }

  // An entry as a line of a list: its time, what it is about and its chips.
  function line(entry, day) {
    const { main, below, chips } = describe(entry);
    return h(
      'li',
      { class: ['calendar-entry', entry.past && 'past'], 'data-kind': entry.kind },
      h(
        'span',
        { class: 'calendar-time' },
        day ? h('span', { class: 'calendar-day' }, shortDay(entry.day)) : null,
        h('time', { datetime: entry.at }, entry.time),
        h('small', { class: 'muted' }, entry.zone),
      ),
      h('div', { class: 'dash-main' }, main, below ? h('small', { class: 'muted' }, below) : null),
      h('div', { class: 'dash-chips' }, chips),
    );
  }

  // The calendar of a month in a container: the month with buttons to the one before and after, a choice of the site,
  // and what happens, by the day. params: month (2026-12) and site, which the address of the view keeps.
  async function view(container, params) {
    let month = MONTH.test(params.month || '') ? params.month : monthOf(new Date());
    let site = params.site || '';
    const title = h('h2', { class: 'calendar-month', 'aria-live': 'polite' });
    const body = h('div', { class: 'calendar-body' });
    const where = h(
      'select',
      { 'aria-label': t('Site'), onchange: () => go(month, where.value) },
      h('option', { value: '' }, t('Every site')),
      state.sites.map((s) => h('option', { value: s.name }, siteLabel(s))),
    );
    where.value = site;
    const step = (steps, label, symbol) =>
      h(
        'button',
        {
          type: 'button',
          class: 'btn',
          'aria-label': label,
          title: label,
          onclick: () => go(shiftMonth(month, steps)),
        },
        icon(symbol),
      );
    put(
      clear(container),
      h(
        'p',
        { class: 'muted' },
        t(
          'What goes live at a time and what goes off the net at a time, by the day and the time in the time zone of its site.',
        ),
      ),
      h(
        'div',
        { class: 'row wrap calendar-head' },
        step(-1, t('The month before'), 'arrow-back'),
        title,
        step(1, t('The month after'), 'arrow-forward'),
        h('button', { type: 'button', class: 'btn', onclick: () => go(monthOf(new Date())) }, t('This month')),
        where,
      ),
      body,
    );

    // Shows another month or site, and keeps it in the address of the view.
    function go(next, nextSite = site) {
      month = next;
      site = nextSite;
      const query = new URLSearchParams({ show: 'calendar', month });
      if (site) query.set('site', site);
      history.replaceState(null, '', '#/changes?' + query);
      draw();
    }

    async function draw() {
      title.textContent = monthTitle(month);
      put(clear(body), h('p', { class: 'muted' }, t('Loading …')));
      let entries;
      try {
        ({ entries } = await api.calendar({ month, site }));
      } catch (e) {
        clear(body);
        ui.reportError(e, t('Loading the calendar'));
        return;
      }
      if (!entries.length) {
        put(clear(body), h('p', { class: 'empty' }, t('Nothing goes live or off the net at a time in this month.')));
        return;
      }
      const days = new Map();
      for (const entry of entries) {
        if (!days.has(entry.day)) days.set(entry.day, []);
        days.get(entry.day).push(entry);
      }
      put(
        clear(body),
        [...days].map(([day, listed]) =>
          h(
            'section',
            { class: 'calendar-date', 'data-day': day },
            h('h3', {}, dayTitle(day)),
            h(
              'ul',
              { class: 'dash-list calendar-list' },
              listed.map((entry) => line(entry, false)),
            ),
          ),
        ),
      );
    }
    draw();
  }

  // The next things to come, for a card of the dashboard: at most shown of them, with their days; null where nothing
  // is ahead, which leaves the card out.
  async function card(shown) {
    const { entries } = await api.calendar({ ahead: shown });
    if (!entries.length) return null;
    return {
      content: h(
        'ul',
        { class: 'dash-list calendar-list' },
        entries.map((entry) => line(entry, true)),
      ),
      foot: h(
        'a',
        { class: 'btn text', href: '#/changes?show=calendar' },
        t('Go to the calendar'),
        icon('arrow-forward'),
      ),
    };
  }

  C.calendar = { view, card };
})();
