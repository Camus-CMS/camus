// Search: the pages of every site (or of one) that a query finds in the working tree, also those the search of a site
// leaves out (a redirect, a search page, a page with meta.noindex), each with the way to the editor, and the files it
// finds by their text (a PDF, say), each with the way to the media view; what visitors searched for on the live sites,
// counted without anything about them (search_api.go, package search); and the words the search of a site takes for
// one another (synonyms_api.go). Above them, what the search of the live sites is, and for a publisher the way to read
// it again from every page.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, fmtDate, fmtDay, h, icon, openURL, put, siteLabel, state, t, tn, ui } = C;
  C.views = C.views || {};

  const PER_PAGE = 20;
  const DAYS = [7, 30, 90];

  // A text as the server marked it: the words the query found in <mark>.
  const marked = (parts) => (parts || []).map((part) => (part.hit ? h('mark', {}, part.text) : part.text));

  // The address of the view: what it shows, the query, the site, the days of the statistics ("" leaves one out).
  function address(o) {
    const q = new URLSearchParams();
    for (const [key, value] of Object.entries(o)) if (value) q.set(key, value);
    const s = q.toString();
    return '#/search' + (s ? '?' + s : '');
  }

  // every: the choice of every site at once
  function siteSelect(value, label, onchange, every = true) {
    const sel = h(
      'select',
      { 'data-act': 'site', 'aria-label': label, onchange: () => onchange(sel.value) },
      every ? h('option', { value: '' }, t('Every site')) : null,
      state.sites.map((s) => h('option', { value: s.name }, siteLabel(s))),
    );
    sel.value = value || '';
    return sel;
  }

  async function searchView(root, params) {
    const show = ['statistics', 'synonyms'].includes(params.show) ? params.show : 'pages';
    const segments = [
      ['pages', t('Pages')],
      ['statistics', t('What visitors search for')],
      ['synonyms', t('Synonyms')],
    ].map(([id, label]) =>
      h(
        'button',
        {
          type: 'button',
          class: 'segment',
          'data-show': id,
          'aria-pressed': String(id === show),
          onclick: () => {
            if (id !== show) location.hash = address({ show: id === 'pages' ? '' : id, site: params.site });
          },
        },
        label,
      ),
    );
    const body = h('div', {});
    const live = h('div', { class: 'row wrap search-live', 'data-info': 'live-search', hidden: true });
    put(
      root,
      h('div', { class: 'page-head' }, h('h1', {}, t('Search'))),
      h(
        'p',
        { class: 'muted' },
        t(
          'Finds the pages of every site as they are saved, also those the search of a site leaves out. What visitors searched for on the live sites is counted, but nothing about them.',
        ),
      ),
      live,
      C.preparations.banner(),
      h(
        'div',
        { class: 'row wrap search-tabs' },
        h('div', { class: 'segmented', role: 'group', 'aria-label': t('Show') }, segments),
      ),
      body,
    );
    const prepared = () => liveSearch(live);
    document.addEventListener('camus-prepared', prepared);
    liveSearch(live);
    if (show === 'statistics') await statistics(body, params);
    else if (show === 'synonyms') await synonyms(body, params);
    else await pages(body, params);
    return () => document.removeEventListener('camus-prepared', prepared);
  }

  // What the search of the live sites is: the release it belongs to, or that it is missing or was read by another
  // version of Camus; a publisher can read it again from every page, as a release of what is live.
  async function liveSearch(el) {
    let live;
    try {
      live = await api.liveSearch();
    } catch {
      return; // only a note
    }
    clear(el);
    el.hidden = !live.release;
    if (!live.release) return;
    el.dataset.state = live.state;
    el.append(
      h(
        'p',
        { class: live.state === 'current' ? 'muted grow' : 'grow' },
        live.state === 'missing'
          ? t('The release that is live has no search yet: visitors find nothing until it is rebuilt.')
          : live.state === 'outdated'
            ? t('Another version of Camus read the search of the live sites: the next publish reads it again.')
            : t('The search of the live sites knows the pages of the release of {time}.', { time: fmtDate(live.at) }),
      ),
    );
    if (!(state.me && state.me.publisher)) return;
    const button = h(
      'button',
      {
        type: 'button',
        class: live.state === 'current' ? 'btn small' : 'btn small primary',
        'data-act': 'rebuild-search',
        title: t('A release of what is live goes live, its search read again from every page.'),
        onclick: async () => {
          button.disabled = true;
          let res;
          try {
            res = await api.rebuildSearch({ message: t('Search rebuilt') });
          } catch (e) {
            button.disabled = false;
            ui.reportError(e, t('Rebuild the search'));
            return;
          }
          if (res.preparing) C.preparations.watch(res.id);
          else {
            ui.toast(t('The search is rebuilt: the release is live.'), 'success');
            liveSearch(el);
          }
        },
      },
      icon('search'),
      t('Rebuild the search'),
    );
    el.append(button);
  }

  // The pages a query finds, PER_PAGE at a time.
  async function pages(body, params) {
    const query = params.q || '';
    const input = h('input', {
      type: 'search',
      name: 'q',
      value: query,
      placeholder: t('Words, beginnings of words …'),
      'aria-label': t('Search the pages'),
      autocomplete: 'off',
    });
    let site = params.site || '';
    const form = h(
      'form',
      {
        class: 'row wrap search-form',
        role: 'search',
        onsubmit: (e) => {
          e.preventDefault();
          location.hash = address({ q: input.value.trim(), site });
        },
      },
      input,
      siteSelect(site, t('Site'), (value) => {
        site = value;
        if (input.value.trim()) location.hash = address({ q: input.value.trim(), site });
      }),
      h('button', { type: 'submit', class: 'btn primary' }, icon('search'), t('Search')),
    );
    const summary = h('p', { class: 'muted search-summary', role: 'status' });
    const list = h('ol', { class: 'search-hits' });
    const more = h('div', { class: 'row' });
    put(body, form, summary, list, more);
    input.focus();
    if (!query) {
      summary.textContent = t('Search for words in the title, the text, the description and the tags of the pages.');
      return;
    }

    async function load(offset) {
      let found;
      try {
        found = await api.search({ q: query, site, offset, limit: PER_PAGE });
      } catch (e) {
        ui.reportError(e, t('Search'));
        return;
      }
      if (offset === 0) {
        summary.textContent = found.total
          ? tn(found.total, 'One page found.', '{n} pages found.') +
            (found.partial ? ' ' + t('No page holds all the words; these hold some of them.') : '')
          : t('Nothing found for “{q}”.', { q: found.query });
      }
      list.append(...found.hits.map((hit) => item(hit, !site)));
      const shown = offset + found.hits.length;
      clear(more);
      if (shown < found.total)
        more.append(
          h(
            'button',
            { type: 'button', class: 'btn', 'data-act': 'more', onclick: () => load(shown) },
            t('More ({n} of {total} shown)', { n: shown, total: found.total }),
          ),
        );
    }
    await load(0);
  }

  // A page found: its title (to the editor), where it is, the passage that holds the words, the way to its real view.
  // A file found: its title (to the media view, which shows it), its format.
  function item(hit, withSite) {
    const opens = hit.format
      ? '#/media/' + encodeURIComponent(hit.site) + '?file=' + encodeURIComponent(hit.url)
      : '#/edit' + hit.path;
    return h(
      'li',
      { 'data-path': hit.path },
      h(
        'div',
        { class: 'search-hit-head' },
        h('a', { href: opens, class: 'search-hit-title' }, icon(hit.format ? 'file' : 'page'), marked(hit.title)),
        hit.format ? h('span', { class: 'chip', 'data-info': 'format' }, hit.format.toUpperCase()) : null,
        withSite ? h('span', { class: 'chip' }, hit.site) : null,
        hit.lang ? h('span', { class: 'chip', lang: hit.lang }, hit.lang.toUpperCase()) : null,
        hit.unlisted
          ? h(
              'span',
              {
                class: 'chip',
                'data-info': 'unlisted',
                title: t(
                  'A redirect, a search page or a page hidden from search engines: the search of the site does not show it.',
                ),
              },
              icon('visibility-off'),
              t('Not in the search of the site'),
            )
          : null,
      ),
      h('p', { class: 'search-hit-snippet' }, marked(hit.snippet)),
      h(
        'p',
        { class: 'muted search-hit-where' },
        h('code', {}, hit.url),
        hit.date ? ' · ' + (/^\d{4}-\d{2}-\d{2}$/.test(hit.date) ? fmtDay(hit.date) : fmtDate(hit.date)) : '',
        ' · ',
        h(
          'a',
          { href: openURL(hit.site, hit.url), target: '_blank', rel: 'noopener' },
          icon('open-in-new'),
          hit.format ? t('Open the file') : t('In page'),
        ),
      ),
    );
  }

  // What visitors searched for in the last days: the queries searched most, those that found nothing.
  async function statistics(body, params) {
    const days = DAYS.includes(Number(params.days)) ? Number(params.days) : 30;
    const daySel = h(
      'select',
      {
        'data-act': 'days',
        'aria-label': t('Time'),
        onchange: () => (location.hash = address({ show: 'statistics', site: params.site, days: daySel.value })),
      },
      DAYS.map((n) => h('option', { value: String(n) }, t('The last {n} days', { n }))),
    );
    daySel.value = String(days);
    const filter = h(
      'div',
      { class: 'row wrap' },
      siteSelect(params.site, t('Site'), (value) => {
        location.hash = address({ show: 'statistics', site: value, days: daySel.value });
      }),
      daySel,
    );
    const out = h('div', {});
    put(body, filter, out);
    let report;
    try {
      report = await api.searchStatistics({ days, site: params.site || '' });
    } catch (e) {
      ui.reportError(e, t('Loading the search statistics'));
      return;
    }
    if (!report.enabled) {
      out.append(
        h(
          'div',
          { class: 'banner', 'data-info': 'statistics-off' },
          t(
            'The statistics are off. The live servers count the searches once search.statistics.dir names a directory in the configuration that they and this server share.',
          ),
        ),
      );
      return;
    }
    if (report.days < days) daySel.value = String(report.days);
    const period = { from: fmtDay(report.from), to: fmtDay(report.to) };
    if (!report.searches) {
      out.append(h('div', { class: 'empty' }, h('p', {}, t('Nobody searched from {from} to {to}.', period))));
      return;
    }
    out.append(
      h(
        'p',
        { 'data-info': 'statistics-summary' },
        tn(report.searches, 'One search from {from} to {to}', '{n} searches from {from} to {to}', period),
        ', ',
        tn(report.empty, 'one found nothing.', '{n} found nothing.'),
      ),
    );
    if (report.withheld)
      out.append(
        h(
          'p',
          { class: 'muted' },
          tn(
            report.withheld,
            'One search is counted without its words: they looked like an e-mail address or a number.',
            '{n} searches are counted without their words: they looked like an e-mail address or a number.',
          ),
        ),
      );
    if (report.beyond)
      out.append(
        h(
          'p',
          { class: 'muted' },
          tn(
            report.beyond,
            'One search is counted without its words: its day had more different searches than the statistics keep.',
            '{n} searches are counted without their words: their days had more different searches than the statistics keep.',
          ),
        ),
      );
    const queryLink = (query) => h('a', { href: address({ q: query, site: params.site }) }, query);
    // a query that found nothing becomes the first word of a rule of the synonyms, for who publishes a site
    const asSynonym = (query) =>
      state.sites.some((s) => s.publishes)
        ? h(
            'a',
            {
              href: address({ show: 'synonyms', site: params.site, add: query }),
              'data-act': 'as-synonym',
              title: t('Let the search of the site find other words for it'),
            },
            t('Synonyms …'),
          )
        : '';
    const table = (rows, kind, heads, cells) =>
      rows.length
        ? h(
            'table',
            { class: 'table search-queries', 'data-list': kind },
            h(
              'thead',
              {},
              h(
                'tr',
                {},
                heads.map((head) => h('th', {}, head)),
              ),
            ),
            h(
              'tbody',
              {},
              rows.map((row) =>
                h(
                  'tr',
                  {},
                  cells(row).map((cell) => h('td', {}, cell)),
                ),
              ),
            ),
          )
        : h('p', { class: 'muted' }, t('None.'));
    out.append(
      h('h2', {}, t('Searched most')),
      table(report.top, 'top', [t('Query'), t('Searches'), t('Found nothing')], (row) => [
        queryLink(row.query),
        String(row.searches),
        row.empty ? String(row.empty) : '',
      ]),
      h('h2', {}, t('Found nothing')),
      h(
        'p',
        { class: 'muted' },
        t('What visitors looked for in vain: perhaps a page is missing, or a word that its text does not use.'),
      ),
      table(report.missing, 'missing', [t('Query'), t('Times'), ''], (row) => [
        queryLink(row.query),
        String(row.empty),
        asSynonym(row.query),
      ]),
    );
    const sites = Object.entries(report.sites || {}).sort((a, b) => b[1] - a[1]);
    if (!params.site && sites.length > 1)
      out.append(
        h('h2', {}, t('Searches per site')),
        table(sites, 'sites', [t('Site'), t('Searches')], ([name, n]) => [name, String(n)]),
      );
  }

  // problemText says what is wrong with a line of the synonyms, by the code the server gives it (search.Problem…).
  function problemText(problem) {
    const texts = {
      'one-word': t('A rule names two words or more, apart by commas, or words => words.'),
      arrows: t('A rule has one => at most.'),
      empty: t('A word is missing between the commas, or on a side of =>.'),
      words: t('Words taken together, as New York, are five at most.'),
      long: t('A line has 1000 letters at most.'),
      rules: t('A language has 1000 rules at most.'),
      language: t('The site has no language {lang}.', { lang: problem.lang }),
    };
    return texts[problem.code] || problem.message;
  }

  // The words the search of a site takes for one another: a list of rules per language of the site, which who
  // publishes the site changes. Like every change of the settings of a site they count on the live site once they are
  // published. params.add is a query that found nothing, to begin a rule with.
  async function synonyms(body, params) {
    const site = state.sites.find((s) => s.name === params.site) || state.sites[0];
    if (!site) {
      put(body, h('div', { class: 'empty' }, h('p', {}, t('There is no site yet.'))));
      return;
    }
    const filter = h(
      'div',
      { class: 'row wrap' },
      siteSelect(
        site.name,
        t('Site'),
        (value) => (location.hash = address({ show: 'synonyms', site: value, add: params.add })),
        false,
      ),
    );
    const out = h('div', { class: 'synonyms' });
    put(body, filter, out);
    let loaded;
    try {
      loaded = await api.synonyms(site.name);
    } catch (e) {
      ui.reportError(e, t('Loading the synonyms'));
      return;
    }
    let version = loaded.version;
    out.append(
      h(
        'p',
        { class: 'muted' },
        t(
          'One rule per line. Words apart by commas find one another: car, automobile, auto. The words left of => also find those right of it, not the other way round: fruit => apple, pear. A word may be several, as New York. A line that begins with # is a note.',
        ),
      ),
      h(
        'p',
        { class: 'muted' },
        t(
          'A page with the word itself comes a little before one with a synonym. The rules are part of the settings of the site: the live site uses them once those are published, the preview of its search page at once.',
        ),
      ),
    );
    if (!loaded.changes)
      out.append(
        h('p', { class: 'banner', 'data-info': 'read-only' }, t('Only who publishes the site changes its synonyms.')),
      );
    const fields = {};
    const problemLists = {};
    for (const lang of loaded.languages) {
      const id = 'synonyms-' + lang;
      const area = h('textarea', {
        id,
        name: lang,
        rows: 8,
        lang,
        spellcheck: 'false',
        'data-lang': lang,
        readonly: !loaded.changes,
      });
      area.value = (loaded.synonyms[lang] || []).join('\n');
      fields[lang] = area;
      problemLists[lang] = h('ul', { class: 'synonym-problems', 'data-lang': lang });
      out.append(
        h(
          'div',
          { class: 'field' },
          h(
            'label',
            { for: id },
            loaded.languages.length > 1
              ? t('Rules in {lang}', { lang: lang.toUpperCase() })
              : t('Rules of the site {site}', { site: siteLabel(site) }),
          ),
          area,
          problemLists[lang],
        ),
      );
    }
    const showProblems = (problems) => {
      for (const list of Object.values(problemLists)) clear(list);
      for (const problem of problems || []) {
        const list = problemLists[problem.lang] || problemLists[loaded.languages[0]];
        list.append(
          h(
            'li',
            { class: 'error' },
            problem.line
              ? t('Line {n}: {problem}', { n: problem.line, problem: problemText(problem) })
              : problemText(problem),
          ),
        );
      }
    };
    showProblems(loaded.problems);
    if (!loaded.changes) return;
    const first = fields[loaded.languages[0]];
    if (params.add) {
      const before = first.value.replace(/\s+$/, '');
      first.value = (before ? before + '\n' : '') + params.add + ', ';
      first.focus();
      first.setSelectionRange(first.value.length, first.value.length);
      history.replaceState(history.state, '', address({ show: 'synonyms', site: site.name })); // not again on a reload
    }
    const save = h(
      'button',
      {
        type: 'button',
        class: 'btn primary',
        'data-act': 'save-synonyms',
        onclick: async () => {
          const lists = {};
          for (const [lang, area] of Object.entries(fields)) lists[lang] = area.value.split('\n');
          save.disabled = true;
          try {
            const saved = await api.setSynonyms(site.name, { synonyms: lists, version });
            version = saved.version;
            for (const [lang, area] of Object.entries(fields)) area.value = (saved.synonyms[lang] || []).join('\n');
            showProblems([]);
            ui.toast(
              t('Saved. The live site uses the synonyms once the settings of the site are published.'),
              'success',
            );
          } catch (e) {
            if (e instanceof api.ApiError && e.status === 422 && e.data.problems) showProblems(e.data.problems);
            else if (e instanceof api.ApiError && e.status === 409)
              ui.toast(
                t('The settings of the site changed meanwhile: load the synonyms again and add yours.'),
                'error',
              );
            else ui.reportError(e, t('Saving the synonyms'));
          } finally {
            save.disabled = false;
          }
        },
      },
      t('Save'),
    );
    out.append(h('div', { class: 'row' }, save));
  }

  C.views.search = searchView;
})();
