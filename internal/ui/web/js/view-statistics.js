// Statistics: what visitors did on the live sites, counted by the live servers without cookies and without anything
// about the visitors (analytics_api.go, package analytics): the page views, the visits and the visitors of each day,
// the goals of the sites, the pages viewed most and those visits began and ended with, the files opened and the forms
// sent, where the visitors came from, their devices, and the addresses they asked for that do not exist; how long the
// pages were looked at and how many visitors left the page they came to. Each list downloads whole as CSV. With ?path=
// (the file of a page, as the editor links here) the views of that page day by day. Who publishes a site sets its
// goals here.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, encPath, fmtDay, h, i18n, icon, put, siteLabel, state, t, tn, ui } = C;
  C.views = C.views || {};

  const DAYS = [7, 30, 90];

  // What a goal can be reached by (site.Goal): a page, or an event at a path.
  const REACHED_BY = [
    ['page', t('Viewing a page')],
    ['download', t('Opening a file')],
    ['subscribe', t('Subscribing')],
    ['form', t('Sending a form')],
    ['comment', t('Writing a comment')],
    ['register', t('Registering')],
    ['sign-in', t('Signing in')],
    ['outbound', t('Following a link to another site')],
  ];

  // The forms of the visitors (the events but downloads), as the lists name them.
  const FORMS = {
    subscribe: t('Subscription'),
    form: t('Form'),
    comment: t('Comment'),
    register: t('Registration'),
    'sign-in': t('Sign-in'),
  };

  // The address of the view: the site, the days, the page ("" leaves one out).
  function address(o) {
    const q = new URLSearchParams();
    for (const [key, value] of Object.entries(o)) if (value) q.set(key, value);
    const s = q.toString();
    return '#/statistics' + (s ? '?' + s : '');
  }

  const number = (n) => Number(n || 0).toLocaleString(i18n.locale);

  // part of all as a percentage ("" where all is none; a part the report leaves out is none).
  const percent = (part, all) => (all ? Math.round(((part || 0) / all) * 100) + ' %' : '');

  // How long a page was looked at, on average ("" where no view tells it): seconds, or minutes and seconds.
  function duration(seconds, views) {
    if (!views) return '';
    const n = Math.round(seconds || 0);
    if (n < 60) return t('{n} s', { n });
    return t('{m}:{s} min', { m: Math.floor(n / 60), s: String(n % 60).padStart(2, '0') });
  }

  // The time a page was looked at, as a cell: on average, of how many views, and whether the browser measured it.
  const durationCell = (row) =>
    row.stays
      ? h(
          'span',
          {
            title: row.measured
              ? tn(
                  row.stays,
                  'On average, of one view, as the browser measured it',
                  'On average, of {n} views, as the browser measured them',
                )
              : tn(row.stays, 'On average, of one view', 'On average, of {n} views'),
          },
          duration(row.seconds, row.stays),
        )
      : '';

  // The link that downloads a list whole, as CSV (see analytics_csv.go).
  const csvLink = (params, list) =>
    h(
      'a',
      {
        class: 'btn small text',
        href: api.analyticsCSV({ days: params.days, site: params.site, path: params.path }, list),
        download: '',
        'data-act': 'csv',
        'data-csv': list,
        title: t('Download the whole list as CSV'),
      },
      icon('download'),
      'CSV',
    );

  // The head of a list, with the link that downloads it.
  const listHead = (text, params, list, ...more) =>
    h('div', { class: 'row wrap' }, h('h2', { class: 'grow' }, text), ...more, csvLink(params, list));

  // The views and the visitors (and the visits) of a day, as the bar of the day says it.
  const dayText = (day, withVisits) =>
    fmtDay(day.day) +
    ': ' +
    tn(day.views, 'one view', '{n} views') +
    (withVisits ? ', ' + tn(day.visits, 'one visit', '{n} visits') : '') +
    ', ' +
    tn(day.visitors, 'one visitor', '{n} visitors');

  // The views day by day: a bar for each day, its height the views of the day against the most of any day, its text
  // what the day counted; the table below says the same in rows. withVisits: the days of the sites, which count
  // visits as well (a page counts its views and its visitors).
  function dayChart(days, withVisits, params) {
    const most = Math.max(1, ...days.map((day) => day.views));
    const bars = days.map((day) => {
      const bar = h('span', { class: 'stats-bar' });
      bar.style.height = (day.views / most) * 100 + '%';
      return h('span', { class: 'stats-day', title: dayText(day, withVisits) }, bar);
    });
    const first = days.length ? fmtDay(days[0].day) : '';
    const last = days.length ? fmtDay(days[days.length - 1].day) : '';
    return h(
      'figure',
      { class: 'stats-chart' },
      h(
        'div',
        {
          class: 'stats-bars',
          role: 'img',
          'data-info': 'chart',
          'aria-label': t('Page views per day, at most {n} on a day', { n: number(most) }),
        },
        bars,
      ),
      h('figcaption', { class: 'stats-axis muted small' }, h('span', {}, first), h('span', {}, last)),
      h(
        'details',
        { class: 'stats-table' },
        h('summary', {}, t('Day by day')),
        h('div', { class: 'row' }, csvLink(params, 'days')),
        table(
          [...days].reverse(),
          'days',
          withVisits
            ? [t('Day'), num(t('Views')), num(t('Visits')), num(t('Visitors'))]
            : [t('Day'), num(t('Views')), num(t('Visitors'))],
          (day) =>
            withVisits
              ? [fmtDay(day.day), number(day.views), number(day.visits), number(day.visitors)]
              : [fmtDay(day.day), number(day.views), number(day.visitors)],
        ),
      ),
    );
  }

  // The head of a column of numbers, which the table aligns at the end.
  const num = (label) => ({ num: label });

  // A list as a table: the heads (num() for a column of numbers), and the cells of each row.
  function table(rows, kind, heads, cells) {
    if (!rows.length) return h('p', { class: 'muted' }, t('None.'));
    const align = (i) => (heads[i] && heads[i].num !== undefined ? 'num' : null);
    return h(
      'table',
      { class: 'table stats-list', 'data-list': kind },
      h(
        'thead',
        {},
        h(
          'tr',
          {},
          heads.map((head, i) => h('th', { class: align(i) }, align(i) ? head.num : head)),
        ),
      ),
      h(
        'tbody',
        {},
        rows.map((row) =>
          h(
            'tr',
            {},
            cells(row).map((cell, i) => h('td', { class: align(i) }, cell)),
          ),
        ),
      ),
    );
  }

  // A figure of the head: the number (or a text, such as a percentage), and what it counts.
  const tile = (value, label, info) =>
    h(
      'div',
      { class: 'stats-tile', 'data-info': info },
      h('strong', {}, typeof value === 'string' ? value : number(value)),
      h('span', {}, label),
    );

  async function statisticsView(root, params) {
    const days = DAYS.includes(Number(params.days)) ? Number(params.days) : 30;
    if (!params.site && (state.sites || []).length === 1) params = { ...params, site: state.sites[0].name };
    params = { ...params, days: String(days) };
    const daySel = h(
      'select',
      {
        'data-act': 'days',
        'aria-label': t('Time'),
        onchange: () => (location.hash = address({ site: params.site, days: daySel.value, path: params.path })),
      },
      DAYS.map((n) => h('option', { value: String(n) }, t('The last {n} days', { n }))),
    );
    daySel.value = String(days);
    const siteSel = h(
      'select',
      {
        'data-act': 'site',
        'aria-label': t('Site'),
        onchange: () => (location.hash = address({ site: siteSel.value, days: daySel.value })),
      },
      h('option', { value: '' }, t('Every site')),
      (state.sites || []).map((s) => h('option', { value: s.name }, siteLabel(s))),
    );
    siteSel.value = params.site || '';
    const out = h('div', {});
    put(
      root,
      h('div', { class: 'page-head' }, h('h1', {}, t('Statistics'))),
      h(
        'p',
        { class: 'muted' },
        t(
          'What visitors did on the live sites, counted without cookies and without anything about them: the page views, the visits and the visitors of each day, the goals they reached, where they came from, and the addresses that do not exist.',
        ),
      ),
      h('div', { class: 'row wrap' }, siteSel, daySel),
      out,
    );
    let report;
    try {
      report = await api.analytics({ days, site: params.site || '', path: params.path || '' });
    } catch (e) {
      ui.reportError(e, t('Loading the statistics'));
      return;
    }
    if (!report.enabled) {
      out.append(
        h(
          'div',
          { class: 'banner', 'data-info': 'statistics-off' },
          t(
            'The statistics are off. The live servers count the visits once analytics.dir names a directory in the configuration that they and this server share.',
          ),
        ),
      );
      return;
    }
    if (report.days < days) {
      daySel.value = String(report.days);
      params = { ...params, days: String(report.days) };
    }
    const period = { from: fmtDay(report.from), to: fmtDay(report.to) };
    if (report.page) {
      pageReport(out, report, params, period);
      return;
    }
    if (!report.views && !report.not_found.length && !report.events.length) {
      out.append(h('div', { class: 'empty' }, h('p', {}, t('Nobody visited from {from} to {to}.', period))));
      goals(out, report, params);
      scriptSetting(out, report, params);
      return;
    }
    sitesReport(out, report, params, period);
  }

  // A page of a list: a link to its file in the editor where there is one, else its address.
  const pageCell = (row) =>
    row.file ? h('a', { href: '#/edit' + encPath(row.file), title: row.file }, row.path) : h('code', {}, row.path);

  // What an editor of its site does with an address visitors asked for in vain: a redirect to a page of the site, or
  // that what was there is gone for good (410), for the address alone or for every one below it too (a page of the
  // type redirect at the address, see redirects_api.go). Done, the cell names the page it made; it goes live with
  // the next publish. "" where there is a page now, or the user does not change the site.
  function notFoundActions(row) {
    const contentSite = (state.sites || []).find((s) => s.name === row.site);
    if (row.file || !contentSite || !contentSite.changes) return '';
    const cell = h('span', { class: 'row wrap stats-actions' });
    const made = (answer, label) =>
      put(
        clear(cell),
        h('a', { href: '#/edit' + encPath(answer.path) }, label),
        ' ',
        h('span', { class: 'chip draft' }, t('not published yet')),
      );
    const make = async (body, label) => {
      try {
        made(await api.createRedirect(row.site, { address: row.path, ...body }), label);
      } catch (e) {
        ui.reportError(e, t('Making the redirect'));
        return false;
      }
      return true;
    };
    put(
      cell,
      h(
        'button',
        {
          type: 'button',
          class: 'btn text',
          'data-act': 'redirect',
          onclick: () => redirectDialog(row, contentSite, (body) => make(body, t('Redirect'))),
        },
        t('Redirect …'),
      ),
      h(
        'button',
        {
          type: 'button',
          class: 'btn text',
          'data-act': 'gone',
          title: t('Visitors learn that what was at the address is gone for good (410).'),
          onclick: () => make({ status: 410 }, t('Gone (410)')),
        },
        t('Gone (410)'),
      ),
    );
    return cell;
  }

  // The dialog of a redirect for an address not found: its target (a page of the site, chosen, or a web address),
  // whether it is for good, and whether it is for every address below it too; make(body) makes it and says whether
  // that worked.
  function redirectDialog(row, contentSite, make) {
    const target = h('input', {
      type: 'text',
      'data-field': 'target',
      placeholder: '/news',
      'aria-describedby': 'redirect-target-help',
    });
    const status = h(
      'select',
      { 'data-field': 'status' },
      h('option', { value: '301' }, t('Moved for good (301)')),
      h('option', { value: '302' }, t('Moved for now (302)')),
    );
    const below = h('input', { type: 'checkbox', 'data-field': 'below' });
    const choose = h(
      'button',
      {
        type: 'button',
        class: 'btn',
        onclick: async () => {
          const ref = await C.pickers.pick(contentSite.name, { only: 'page' });
          if (ref) target.value = ref;
        },
      },
      t('Choose a page …'),
    );
    ui.modal({
      title: t('Redirect {address}', { address: row.path }),
      content: [
        h('div', { class: 'row wrap' }, h('label', { class: 'stack' }, t('Target'), target), choose),
        h(
          'p',
          { class: 'muted small', id: 'redirect-target-help' },
          t('A page of the site (ref:/… or its address /…) or a web address (https://…).'),
        ),
        h('label', { class: 'stack' }, t('Status code'), status),
        h(
          'label',
          { class: 'check' },
          below,
          ' ',
          t('Every address below it too, with the rest of the address after the target (/old/a → /new/a)'),
        ),
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(null) },
        {
          label: t('Make the redirect'),
          kind: 'primary',
          onClick: async (close) => {
            const body = { target: target.value, status: Number(status.value), below: below.checked };
            if (await make(body)) close(true);
          },
        },
      ],
    });
    target.focus();
  }

  // What the sites counted: the figures, the days, the goals, and the lists.
  function sitesReport(out, report, params, period) {
    const everySite = !params.site && (state.sites || []).length > 1;
    // the heads and the cells of a list of pages: the page, its site where every site is shown, and the numbers
    const pages = (heads, cells) => ({
      heads: everySite ? [t('Page'), t('Site'), ...heads] : [t('Page'), ...heads],
      cells: (row) => (everySite ? [pageCell(row), row.site, ...cells(row)] : [pageCell(row), ...cells(row)]),
    });
    const list = (rows, kind, columns) => table(rows, kind, columns.heads, columns.cells);
    out.append(
      h(
        'div',
        { class: 'stats-tiles' },
        tile(report.views, t('Page views'), 'views'),
        tile(report.visits, t('Visits'), 'visits'),
        tile(report.visitors, t('Visitors'), 'visitors'),
        tile(percent(report.bounced, report.visitors) || '–', t('Bounce rate'), 'bounce-rate'),
        tile(duration(report.seconds, report.stays) || '–', t('Time on a page'), 'time'),
      ),
      h(
        'p',
        { class: 'muted small' },
        t(
          'From {from} to {to}. A visit begins with a page a visitor did not reach from another page of the site. Visitors are counted day by day: whoever comes on two days counts twice. The bounce rate is the share of the visitors who went on from no page to another. What a cache in front of the live servers answers is not counted.',
          period,
        ),
        ' ',
        report.measured
          ? t(
              'The time on a page is how long it was shown in the browser, on average, as the script of the site measured it.',
            )
          : t(
              'The time on a page is how long visitors stayed on it before they went on to the next one, on average; the page a visit ends with tells none.',
            ),
      ),
      dayChart(report.by_day, true, params),
    );
    goals(out, report, params);
    out.append(
      listHead(t('Pages viewed most'), params, 'pages'),
      list(
        report.pages,
        'pages',
        pages([num(t('Views')), num(t('Visitors')), num(t('Time on the page'))], (row) => [
          number(row.views),
          number(row.visitors),
          durationCell(row),
        ]),
      ),
      listHead(t('Where visits began'), params, 'entries'),
      h(
        'p',
        { class: 'muted' },
        t(
          'The pages visitors came to from elsewhere: a search engine, another site, a link in an e-mail. The bounce rate is the share of the visitors who came to the site there and went on to no other page.',
        ),
      ),
      list(
        report.entries,
        'entries',
        pages([num(t('Visits')), num(t('Share')), num(t('Bounce rate'))], (row) => [
          number(row.entries),
          percent(row.entries, report.visits),
          percent(row.bounced, row.entry_visitors),
        ]),
      ),
      listHead(t('Where visits ended'), params, 'exits'),
      h(
        'p',
        { class: 'muted' },
        t('The pages from which visitors went on to no other; the exit rate is the share of the views of the page.'),
      ),
      list(
        report.exits,
        'exits',
        pages([num(t('Visits')), num(t('Exit rate'))], (row) => [number(row.exits), percent(row.exits, row.views)]),
      ),
    );
    events(out, report, everySite, params);
    origins(out, report, params);
    out.append(
      listHead(t('Addresses that do not exist'), params, 'not_found'),
      h(
        'p',
        { class: 'muted' },
        t('What visitors asked for in vain: perhaps a link to correct, or a redirect to set.'),
      ),
      table(
        report.not_found,
        'not-found',
        [
          t('Address'),
          everySite ? t('Site') : null,
          num(t('Times')),
          h('span', { class: 'visually-hidden' }, t('What to do')),
        ].filter(Boolean),
        (row) => {
          const cell = row.file
            ? h('span', {}, pageCell(row), ' ', h('span', { class: 'chip ok' }, t('exists now')))
            : h('code', {}, row.path);
          return [cell, everySite ? row.site : null, number(row.views), notFoundActions(row)].filter(
            (value) => value !== null,
          );
        },
      ),
    );
    const sites = Object.entries(report.sites || {}).sort((a, b) => b[1].views - a[1].views);
    if (everySite && sites.length > 1)
      out.append(
        listHead(t('Per site'), params, 'sites'),
        table(sites, 'sites', [t('Site'), num(t('Views')), num(t('Visits')), num(t('Visitors'))], ([name, totals]) => [
          name,
          number(totals.views),
          number(totals.visits),
          number(totals.visitors),
        ]),
      );
    if (report.beyond)
      out.append(
        h(
          'p',
          { class: 'muted small', 'data-info': 'beyond' },
          t('Some visits are counted without their address or source: a day keeps a limited number of different ones.'),
        ),
      );
    scriptSetting(out, report, params);
  }

  // The files visitors opened, and the forms they sent.
  function events(out, report, everySite, params) {
    const sited = (cells, row) => (everySite ? [cells[0], row.site, ...cells.slice(1)] : cells);
    const siteHead = (heads) => (everySite ? [heads[0], t('Site'), ...heads.slice(1)] : heads);
    const downloads = report.events.filter((e) => e.kind === 'download');
    const links = report.events.filter((e) => e.kind === 'outbound');
    const forms = report.events.filter((e) => e.kind !== 'download' && e.kind !== 'outbound');
    out.append(
      listHead(t('Files opened'), params, 'events'),
      h(
        'p',
        { class: 'muted' },
        t('The files of the sites visitors opened or saved through a link; not the images a page shows.'),
      ),
      table(downloads, 'downloads', siteHead([t('File'), num(t('Times')), num(t('Visitors'))]), (row) =>
        sited([h('code', {}, row.path), number(row.count), number(row.visitors)], row),
      ),
    );
    if (forms.length)
      out.append(
        h('h2', {}, t('Forms sent')),
        table(forms, 'forms', siteHead([t('Form'), t('Page'), num(t('Times')), num(t('Visitors'))]), (row) =>
          sited([FORMS[row.kind] || row.kind, h('code', {}, row.path), number(row.count), number(row.visitors)], row),
        ),
      );
    if (links.length)
      out.append(
        h('h2', {}, t('Links to other sites')),
        h(
          'p',
          { class: 'muted' },
          t('The links to other sites visitors followed, as the script of the site tells them.'),
        ),
        table(links, 'outbound', siteHead([t('Link'), num(t('Times')), num(t('Visitors'))]), (row) =>
          sited([h('code', {}, row.path), number(row.count), number(row.visitors)], row),
        ),
      );
  }

  // The ways a site has the script of the statistics (analytics_script of its definition), as the choice shows them.
  const SCRIPT_MODES = [
    ['', t('Off')],
    ['consent', t('With a yes first, asked at the foot of the page')],
    ['tool', t('With a yes first, from a consent tool of the site')],
    ['always', t('Without asking')],
  ];
  const scriptMode = (mode) => (SCRIPT_MODES.find(([value]) => value === (mode || '')) || [mode, mode])[1];

  // The script of the statistics of the site shown, which measures in the browser: how the site has it, set by who
  // publishes the site, live with the next publish of the site.
  function scriptSetting(out, report, params) {
    if (!params.site || !(report.may_set_goals || report.script || report.script_pending)) return;
    out.append(
      h('h2', {}, t('Measuring in the browser')),
      h(
        'p',
        { class: 'muted' },
        t(
          'With the script of the statistics the pages of the site measure how long they were shown, and tell which links to other sites were followed. It sets no cookie, and browsers with Global Privacy Control send nothing. Whether visitors have to agree to it first is for whoever runs the site to judge: the script asks them itself, or waits for the consent tool of the site.',
        ),
      ),
      h(
        'p',
        { 'data-info': 'script' },
        h('strong', {}, scriptMode(report.script)),
        ' ',
        report.may_set_goals
          ? h(
              'button',
              { type: 'button', 'data-act': 'script', onclick: () => scriptDialog(params.site, report) },
              icon('edit'),
              t('Change'),
            )
          : null,
      ),
    );
    if (report.script_pending)
      out.append(
        h('p', { class: 'muted small', 'data-info': 'script-pending' }, t('Live with the next publish of the site.')),
      );
  }

  // The dialog of the script of a site: the way it has it, and for a question of its own, in each language of the site
  // the page on privacy the question links to and the question in the site's own words.
  function scriptDialog(siteName, report) {
    const languages = report.languages || [];
    const consent = report.consent || {};
    const mode = h(
      'select',
      { 'data-field': 'script', 'aria-label': t('Measuring in the browser') },
      SCRIPT_MODES.map(([value, label]) => h('option', { value }, label)),
    );
    mode.value = report.script || '';
    const rows = languages.map((lang) => {
      const privacy = h('input', {
        type: 'text',
        'data-field': 'privacy',
        value: (consent[lang] || {}).privacy || '',
        placeholder: '/privacy',
        'aria-label': t('Privacy page') + ' (' + i18n.languageName(lang) + ')',
        spellcheck: 'false',
        autocapitalize: 'none',
      });
      const question = h('textarea', {
        'data-field': 'question',
        rows: 3,
        maxlength: 500,
        placeholder: t('The question of the language packs'),
        'aria-label': t('Question') + ' (' + i18n.languageName(lang) + ')',
      });
      question.value = (consent[lang] || {}).question || '';
      const tr = h(
        'tr',
        { 'data-lang': lang },
        h('td', {}, i18n.languageName(lang)),
        h('td', {}, privacy),
        h('td', {}, question),
      );
      tr.value = () => ({ privacy: privacy.value.trim(), question: question.value.trim() });
      return tr;
    });
    const asking = h(
      'div',
      { 'data-info': 'script-question' },
      h(
        'p',
        { class: 'muted small' },
        t(
          'The script asks at the foot of every page until the visitor answers, and keeps the answer in the browser for a year. A link to #camus-consent in a page asks again. Without a privacy page of a language the question links to that of the default language.',
        ),
      ),
      h(
        'table',
        { class: 'table stats-consent' },
        h(
          'thead',
          {},
          h('tr', {}, h('th', {}, t('Language')), h('th', {}, t('Privacy page')), h('th', {}, t('Question'))),
        ),
        h('tbody', {}, rows),
      ),
    );
    const tool = h(
      'p',
      { class: 'muted small', 'data-info': 'script-tool' },
      t(
        'The consent tool tells the script the answer on every page: CamusAnalytics.consent(true) or (false), or before the script runs window.camusAnalyticsConsent = true. Until then it measures nothing.',
      ),
    );
    const shown = () => {
      asking.hidden = mode.value !== 'consent';
      tool.hidden = mode.value !== 'tool';
    };
    mode.onchange = shown;
    shown();
    const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
    ui.modal({
      title: t('Measuring in the browser on “{name}”', {
        name: siteLabel(state.sites.find((s) => s.name === siteName) || { name: siteName }),
      }),
      wide: true,
      content: [h('label', { class: 'field' }, mode), asking, tool, msg],
      actions: [
        { label: t('Cancel'), onClick: (close) => close() },
        {
          label: t('Save'),
          kind: 'primary',
          onClick: async (close) => {
            msg.hidden = true;
            const answers = {};
            for (const tr of rows) {
              const entry = tr.value();
              if (entry.privacy || entry.question) answers[tr.dataset.lang] = entry;
            }
            try {
              await api.setAnalyticsScript(siteName, {
                script: mode.value,
                consent: answers,
                version: report.version,
              });
              close();
              ui.toast(t('Saved.'), 'success');
              C.refresh();
            } catch (e) {
              if (!(e instanceof api.ApiError)) throw e;
              msg.textContent = e.message;
              msg.hidden = false;
            }
          },
        },
      ],
    });
  }

  // Where visitors came from, the campaigns, and their devices.
  function origins(out, report, params) {
    const devices = report.devices || {};
    const deviceRows = [
      ['desktop', t('Desktop')],
      ['mobile', t('Mobile phone')],
      ['tablet', t('Tablet')],
    ].filter(([key]) => devices[key]);
    out.append(
      listHead(t('Where visitors came from'), params, 'sources'),
      h(
        'p',
        { class: 'muted' },
        t(
          'The site whose link they followed (a search engine, another site), or the utm_source of the address they came by; the views of visitors who came straight are not in it.',
        ),
      ),
      table(report.sources, 'sources', [t('Source'), num(t('Views'))], (row) => [row.name, number(row.views)]),
    );
    if (report.campaigns.length)
      out.append(
        listHead(t('Campaigns'), params, 'campaigns'),
        h('p', { class: 'muted' }, t('The utm_campaign of the addresses visitors came by.')),
        table(report.campaigns, 'campaigns', [t('Campaign'), num(t('Views'))], (row) => [row.name, number(row.views)]),
      );
    out.append(
      listHead(t('Devices'), params, 'devices'),
      table(deviceRows, 'devices', [t('Device'), num(t('Views')), num(t('Share'))], ([key, label]) => [
        label,
        number(devices[key]),
        percent(devices[key], report.views),
      ]),
    );
  }

  // What a goal is reached by, as the list of the goals says it.
  function reachedBy(goal) {
    if (goal.page) return h('code', {}, goal.page);
    const known = REACHED_BY.find(([kind]) => kind === goal.event);
    const what = known ? known[1] : goal.event;
    return goal.path ? h('span', {}, what, ' ', h('code', {}, goal.path)) : what;
  }

  // The goals of the sites: how many visitors reached each, and what share of the visitors of its site. Who publishes
  // the site shown sets them.
  function goals(out, report, params) {
    const everySite = !params.site && (state.sites || []).length > 1;
    const may = report.may_set_goals && params.site;
    if (!report.goals.length && !may) return;
    const visitorsOf = (row) => ((report.sites || {})[row.site] || {}).visitors || 0;
    out.append(
      listHead(
        t('Goals'),
        params,
        'goals',
        may
          ? h(
              'button',
              { type: 'button', 'data-act': 'goals', onclick: () => goalsDialog(params.site, report) },
              icon('edit'),
              t('Set goals'),
            )
          : null,
      ),
      report.goals.length
        ? table(
            report.goals,
            'goals',
            everySite
              ? [t('Goal'), t('Site'), t('Reached by'), num(t('Visitors')), num(t('Conversion rate')), num(t('Times'))]
              : [t('Goal'), t('Reached by'), num(t('Visitors')), num(t('Conversion rate')), num(t('Times'))],
            (row) => {
              const cells = [number(row.visitors), percent(row.visitors, visitorsOf(row)), number(row.count)];
              return everySite ? [row.name, row.site, reachedBy(row), ...cells] : [row.name, reachedBy(row), ...cells];
            },
          )
        : h(
            'p',
            { class: 'muted', 'data-info': 'no-goals' },
            t(
              'No goals yet. A goal is what visitors are to do: view a page (the one after a purchase, say), open a file, subscribe, register. It counts the days before it as well.',
            ),
          ),
    );
  }

  // The dialog of the goals of a site: a row for each, with its name, what reaches it, and its page or path.
  function goalsDialog(siteName, report) {
    const rows = h('tbody', {});
    const row = (goal = {}) => {
      const kind = h(
        'select',
        { 'data-field': 'kind', 'aria-label': t('Reached by') },
        REACHED_BY.map(([value, label]) => h('option', { value }, label)),
      );
      kind.value = goal.event || 'page';
      const name = h('input', { type: 'text', 'data-field': 'name', value: goal.name || '', 'aria-label': t('Goal') });
      const at = h('input', {
        type: 'text',
        'data-field': 'path',
        value: goal.page || goal.path || '',
        'aria-label': t('Page or path'),
        spellcheck: 'false',
        autocapitalize: 'none',
      });
      const hint = () => {
        const examples = { page: '/tickets/thanks', download: '/files/*.pdf', outbound: 'shop.example.org' };
        at.placeholder = examples[kind.value] || t('any');
      };
      kind.onchange = hint;
      hint();
      const tr = h(
        'tr',
        { 'data-goal': '' },
        h('td', {}, name),
        h('td', {}, kind),
        h('td', {}, at),
        h(
          'td',
          {},
          h(
            'button',
            {
              class: 'icon',
              type: 'button',
              'data-act': 'remove-goal',
              title: t('Remove'),
              'aria-label': t('Remove'),
              onclick: () => tr.remove(),
            },
            icon('delete'),
          ),
        ),
      );
      tr.value = () => {
        const out = { name: name.value.trim() };
        if (kind.value === 'page') out.page = at.value.trim();
        else {
          out.event = kind.value;
          if (at.value.trim()) out.path = at.value.trim();
        }
        return out;
      };
      rows.append(tr);
      return tr;
    };
    report.goals.filter((goal) => goal.site === siteName).forEach((goal) => row(goal));
    if (!rows.children.length) row();
    const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
    ui.modal({
      title: t('Goals of “{name}”', {
        name: siteLabel(state.sites.find((s) => s.name === siteName) || { name: siteName }),
      }),
      wide: true,
      content: [
        h(
          'p',
          { class: 'muted small' },
          t(
            'A path that ends in * takes every path that begins so: /events/* every page under /events. Without a path an event counts wherever it happens. A link to another site is named by its host (every link to it) or its host and path, and counts only with the script of the site.',
          ),
        ),
        h(
          'table',
          { class: 'table stats-goals' },
          h(
            'thead',
            {},
            h(
              'tr',
              {},
              h('th', {}, t('Goal')),
              h('th', {}, t('Reached by')),
              h('th', {}, t('Page or path')),
              h('th', {}),
            ),
          ),
          rows,
        ),
        h(
          'button',
          { type: 'button', 'data-act': 'add-goal', onclick: () => row().querySelector('input').focus() },
          icon('add'),
          t('Add a goal'),
        ),
        msg,
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close() },
        {
          label: t('Save'),
          kind: 'primary',
          onClick: async (close) => {
            msg.hidden = true;
            const goals = [...rows.children]
              .map((tr) => tr.value())
              .filter((goal) => goal.name || goal.page || goal.path);
            try {
              await api.setGoals(siteName, { goals, version: report.version });
              close();
              ui.toast(t('Saved.'), 'success');
              C.refresh();
            } catch (e) {
              if (!(e instanceof api.ApiError)) throw e;
              msg.textContent = e.message;
              msg.hidden = false;
            }
          },
        },
      ],
    });
  }

  // The views of one page, day by day.
  function pageReport(out, report, params, period) {
    const page = report.page;
    out.append(
      h(
        'p',
        {},
        h('a', { href: address({ site: params.site, days: params.days }), 'data-act': 'all-pages' }, t('Every page')),
      ),
      h('h2', {}, t('Views of {page}', { page: page.path })),
      h(
        'div',
        { class: 'stats-tiles' },
        tile(page.views, t('Page views'), 'page-total'),
        tile(page.visitors || 0, t('Visitors'), 'page-visitors'),
        tile(page.entries || 0, t('Visits began here'), 'page-entries'),
        tile(page.exits || 0, t('Visits ended here'), 'page-exits'),
        tile(percent(page.bounced, page.entry_visitors) || '–', t('Bounce rate'), 'page-bounce-rate'),
        tile(duration(page.seconds, page.stays) || '–', t('Time on the page'), 'page-time'),
        h(
          'a',
          { class: 'stats-tile link', href: '#/edit' + encPath(params.path) },
          h('strong', {}, icon('edit')),
          h('span', {}, t('Open in the editor')),
        ),
      ),
      h('p', { class: 'muted small' }, t('From {from} to {to}.', period)),
      dayChart(page.by_day, false, params),
    );
  }

  C.views.statistics = statisticsView;
})();
