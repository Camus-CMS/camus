// The import into a site (see siteimport_api.go and siteexport_api.go, and "Export and import", "Coming from WordPress"
// and "Coming from TYPO3" in docs/EDITORIAL.md): one dialog that takes the file of an export of Camus, of WordPress or
// of TYPO3, recognizes which it is by its content (from WordPress also the address of a site that is online), says how
// far the import got while it runs, and at its end what it did and what it could not take. A check first plans the
// import without writing anything. The three share the dialog and its report; each brings its fields and its words.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, put, t, tn, ui } = C;

  // ITEMS are the names the server gives the items of a note ("post “Hello”"; a translation with the code of its
  // language: "page “Über uns” (de)"), in the wording of the interface.
  const ITEMS = [
    [/^post “(.*)”$/s, (m) => t('Post “{title}”', { title: m[1] })],
    [/^page “(.*)”$/s, (m) => t('Page “{title}”', { title: m[1] })],
    [/^news “(.*)”$/s, (m) => t('News “{title}”', { title: m[1] })],
    [/^reusable block “(.*)”$/s, (m) => t('Reusable block “{title}”', { title: m[1] })],
    [/^the overview of the news$/, () => t('The overview of the news')],
    [/^the export$/, () => t('The export')],
  ];

  // SUBJECTS are what became of an image, a video or a frame of another site (see converter.external).
  const SUBJECTS = [
    [/^a frame of (.+)$/, (m) => t('A frame of {host}', { host: m[1] })],
    [/^an audio of (.+)$/, (m) => t('An audio of {host}', { host: m[1] })],
    [
      /^an image that could not be fetched \((.+)\)$/,
      (m) => t('An image that could not be fetched ({address})', { address: m[1] }),
    ],
    [/^an image of (.+)$/, (m) => t('An image of {host}', { host: m[1] })],
    [/^a video of (.+)$/, (m) => t('A video of {host}', { host: m[1] })],
    [/^an embedded post of (.+)$/, (m) => t('An embedded post of {host}', { host: m[1] })],
    [/^a file of (.+)$/, (m) => t('A file of {host}', { host: m[1] })],
    // without a host, where the address was empty or broken
    [/^a frame$/, () => t('A frame')],
    [/^an audio$/, () => t('An audio')],
    [/^an image$/, () => t('An image')],
    [/^a video$/, () => t('A video')],
    [/^an embedded post$/, () => t('An embedded post')],
    [/^a file$/, () => t('A file')],
  ];
  const OUTCOMES = [
    [' became a link to its old address', (what) => t('{what} became a link to its old address.', { what })],
    [' became a link to it', (what) => t('{what} became a link to it.', { what })],
    [' was not taken', (what) => t('{what} was not taken.', { what })],
  ];

  // OFFLINE are why a page or a news of TYPO3 stays offline (see typo3.planner.unseen).
  const OFFLINE = [
    [
      /^it was hidden in TYPO3$/,
      () => t('It was hidden in TYPO3: it stays offline until its time “Offline from” is removed.'),
    ],
    [
      /^its time had not come yet in TYPO3$/,
      () => t('Its time had not come yet in TYPO3: it stays offline until its time “Offline from” is removed.'),
    ],
    [
      /^its time was over in TYPO3$/,
      () => t('Its time was over in TYPO3: it stays offline until its time “Offline from” is removed.'),
    ],
    [
      /^only signed-in visitors saw it in TYPO3$/,
      () => t('Only signed-in visitors saw it in TYPO3: it stays offline until its time “Offline from” is removed.'),
    ],
  ];

  // REASONS are the notes of the conversion (packages wordpress and typo3) in the wording of the interface.
  const REASONS = [
    [/^a link to what was not taken became its text$/, () => t('A link to what was not taken became its text.')],
    [
      /^it led to what was not taken: it leads to the home page now$/,
      () => t('It led to what was not taken: it leads to the home page now.'),
    ],
    [
      /^the content of its other columns follows its main content$/,
      () => t('The content of its other columns follows its main content.'),
    ],
    [
      /^a content element of the type (\S+) was taken as far as its heading, text and images go$/,
      (m) =>
        t('A content element of the type {type} was taken as far as its heading, text and images go.', { type: m[1] }),
    ],
    [
      /^a content element of the type (\S+) was not taken$/,
      (m) => t('A content element of the type {type} was not taken.', { type: m[1] }),
    ],
    [/^a file that is not in the export was not taken$/, () => t('A file that is not in the export was not taken.')],
    [
      /^a video on YouTube or Vimeo whose file is not in the export was not taken$/,
      () => t('A video on YouTube or Vimeo whose file is not in the export was not taken.'),
    ],
    [
      /^a collection of the files of a folder was not taken$/,
      () => t('A collection of the files of a folder was not taken.'),
    ],
    [
      /^content elements inserted into each other too deeply were not taken$/,
      () => t('Content elements inserted into each other too deeply were not taken.'),
    ],
    [
      /^an inserted content element that is not in the export was not taken$/,
      () => t('An inserted content element that is not in the export was not taken.'),
    ],
    [
      /^a menu of pages that were not taken was not taken$/,
      () => t('A menu of pages that were not taken was not taken.'),
    ],
    [
      /^the menu (\S+) was not taken: Camus makes such lists in other ways$/,
      (m) => t('The menu {type} was not taken: Camus makes such lists in other ways.', { type: m[1] }),
    ],
    [
      /^a list of news was not taken: the export holds no news$/,
      () => t('A list of news was not taken: the export holds no news.'),
    ],
    [
      /^the plugin (\S+) of the extension news was not taken$/,
      (m) => t('The plugin {name} of the extension news was not taken.', { name: m[1] }),
    ],
    [
      /^the sign-in of TYPO3 was not taken: Camus has visitor accounts of its own$/,
      () => t('The sign-in of TYPO3 was not taken: Camus has visitor accounts of its own.'),
    ],
    [
      /^the search of TYPO3 was not taken: make a search page in Camus$/,
      () => t('The search of TYPO3 was not taken: make a search page in Camus.'),
    ],
    [/^the plugin (\S+) was not taken$/, (m) => t('The plugin {name} was not taken.', { name: m[1] })],
    [/^a block of code lost its indentation$/, () => t('A block of code lost its indentation.')],
    [
      /^a form was not taken: build it again as a page of the type Form$/,
      () => t('A form was not taken: build it again as a page of the type Form.'),
    ],
    [
      /^a gallery of (\d+) images keeps its first 100$/,
      (m) => t('A gallery of {n} images keeps its first 100.', { n: m[1] }),
    ],
    [
      /^a link to a place in another page leads to that page: there is no anchor there$/,
      () => t('A link to a place in another page leads to that page: there is no anchor there.'),
    ],
    [
      /^a link to a place in the page became its text: there is no anchor there$/,
      () => t('A link to a place in the page became its text: there is no anchor there.'),
    ],
    [/^a playlist \(\[playlist\]\) was not taken$/, () => t('A playlist ([playlist]) was not taken.')],
    [
      /^a reusable block that is not in the export was not taken$/,
      () => t('A reusable block that is not in the export was not taken.'),
    ],
    [/^a script was not taken$/, () => t('A script was not taken.')],
    [
      /^an audio became a link to its file: Camus plays audio in episodes of a podcast only$/,
      () => t('An audio became a link to its file: Camus plays audio in episodes of a podcast only.'),
    ],
    [
      /^an embedded object \((.+)\) was not taken$/,
      (m) => t('An embedded object ({tag}) was not taken.', { tag: m[1] }),
    ],
    [
      /^an image or element in the answer to a question was not taken$/,
      () => t('An image or element in the answer to a question was not taken.'),
    ],
    [/^an image or video in a heading was not taken$/, () => t('An image or video in a heading was not taken.')],
    [/^an image or video in a list was not taken$/, () => t('An image or video in a list was not taken.')],
    [/^an image or video in a quote was not taken$/, () => t('An image or video in a quote was not taken.')],
    [
      /^an image written into the page \(data:\) was not taken$/,
      () => t('An image written into the page (data:) was not taken.'),
    ],
    [/^custom HTML was taken as text: check it$/, () => t('Custom HTML was taken as text: check it.')],
    [/^its content cannot be read$/, () => t('Its content cannot be read.')],
    [/^its pages \(<!--nextpage-->\) are one page here$/, () => t('Its pages (<!--nextpage-->) are one page here.')],
    [
      /^the block (\S+) of a plugin was taken as far as its HTML goes$/,
      (m) => t('The block {block} of a plugin was taken as far as its HTML goes.', { block: m[1] }),
    ],
    [
      /^the block (\S+), which WordPress makes when it shows the page, was not taken$/,
      (m) => t('The block {block}, which WordPress makes when it shows the page, was not taken.', { block: m[1] }),
    ],
    [
      /^the link of an image was not taken \((.+)\)$/,
      (m) => t('The link of an image was not taken ({link}).', { link: m[1] }),
    ],
    [
      /^the shortcode \[(.+)\] of a plugin was not taken$/,
      (m) => t('The shortcode [{name}] of a plugin was not taken.', { name: m[1] }),
    ],
    [
      /^the shortcodes of a page builder were taken away, their text kept$/,
      () => t('The shortcodes of a page builder were taken away, their text kept.'),
    ],
    [
      /^it is protected by a password in WordPress and was not taken$/,
      () => t('It is protected by a password in WordPress and was not taken.'),
    ],
    [
      /^it was a draft in WordPress: /,
      () => t('It was a draft in WordPress: it stays offline until its time “Offline from” is removed.'),
    ],
    [
      /^it was waiting for review in WordPress: /,
      () => t('It was waiting for review in WordPress: it stays offline until its time “Offline from” is removed.'),
    ],
    [
      /^it was private in WordPress: /,
      () => t('It was private in WordPress: it stays offline until its time “Offline from” is removed.'),
    ],
    [
      /^it was scheduled in WordPress: /,
      () => t('It was scheduled in WordPress: it stays offline until its time “Offline from” is removed.'),
    ],
  ];

  // SKIPPED says in the wording of the interface what an import did not take at all, and how often.
  const SKIPPED = [
    [/^pages outside the site$/, (n) => tn(n, '{n} page outside the site', '{n} pages outside the site')],
    [
      /^pages in the trash of TYPO3$/,
      (n) => tn(n, '{n} page in the trash of TYPO3', '{n} pages in the trash of TYPO3'),
    ],
    [
      /^folders of records/,
      (n) => tn(n, '{n} folder of records: it is no page', '{n} folders of records: they are no pages'),
    ],
    [/^spacers of menus$/, (n) => tn(n, '{n} spacer of a menu', '{n} spacers of menus')],
    [/^mount points$/, (n) => tn(n, '{n} mount point', '{n} mount points')],
    [/^sections for the editors$/, (n) => tn(n, '{n} section for the editors', '{n} sections for the editors')],
    [/^hidden pages$/, (n) => tn(n, '{n} hidden page', '{n} hidden pages')],
    [/^hidden news$/, (n) => tn(n, '{n} hidden news', '{n} hidden news')],
    [/^hidden content elements$/, (n) => tn(n, '{n} hidden content element', '{n} hidden content elements')],
    [
      /^pages whose time had not come yet$/,
      (n) => tn(n, '{n} page whose time had not come yet', '{n} pages whose time had not come yet'),
    ],
    [
      /^news whose time had not come yet$/,
      (n) => tn(n, '{n} news whose time had not come yet', '{n} news whose time had not come yet'),
    ],
    [
      /^content elements whose time had not come yet$/,
      (n) =>
        tn(n, '{n} content element whose time had not come yet', '{n} content elements whose time had not come yet'),
    ],
    [/^pages whose time was over$/, (n) => tn(n, '{n} page whose time was over', '{n} pages whose time was over')],
    [/^news whose time was over$/, (n) => tn(n, '{n} news whose time was over', '{n} news whose time was over')],
    [
      /^content elements whose time was over$/,
      (n) => tn(n, '{n} content element whose time was over', '{n} content elements whose time was over'),
    ],
    [
      /^pages for signed-in visitors only$/,
      (n) => tn(n, '{n} page for signed-in visitors only', '{n} pages for signed-in visitors only'),
    ],
    [
      /^news for signed-in visitors only$/,
      (n) => tn(n, '{n} news for signed-in visitors only', '{n} news for signed-in visitors only'),
    ],
    [
      /^content elements for signed-in visitors only$/,
      (n) =>
        tn(n, '{n} content element for signed-in visitors only', '{n} content elements for signed-in visitors only'),
    ],
    [
      /^news that are links to a page or an address$/,
      (n) =>
        tn(n, '{n} news that is a link to a page or an address', '{n} news that are links to a page or an address'),
    ],
    [/^redirects by a pattern$/, (n) => tn(n, '{n} redirect by a pattern', '{n} redirects by a pattern')],
    [
      /^redirects from addresses a page has, or to what was not taken$/,
      (n) =>
        tn(
          n,
          '{n} redirect from an address a page has, or to what was not taken',
          '{n} redirects from addresses a page has, or to what was not taken',
        ),
    ],
    [
      /^comments of the REST API$/,
      (n) =>
        tn(
          n,
          '{n} comment: the REST API of WordPress does not tell the addresses of the writers, an export file does',
          '{n} comments: the REST API of WordPress does not tell the addresses of the writers, an export file does',
        ),
    ],
    [
      /^comments where the site takes none$/,
      (n) =>
        tn(
          n,
          '{n} comment on a page whose type takes no comments on this site (Sites → Edit …)',
          '{n} comments on pages whose type takes no comments on this site (Sites → Edit …)',
        ),
    ],
    [
      /^comments of the page of the posts$/,
      (n) =>
        tn(
          n,
          '{n} comment on the page of the posts, which became their overview',
          '{n} comments on the page of the posts, which became their overview',
        ),
    ],
    [/^pingbacks and trackbacks$/, (n) => tn(n, '{n} pingback or trackback', '{n} pingbacks and trackbacks')],
    [
      /^not published \((.+)\)$/,
      (n, m) =>
        tn(n, '{n} item not published in WordPress ({status})', '{n} items not published in WordPress ({status})', {
          status: m[1],
        }),
    ],
    [
      /^post type (.+)$/,
      (n, m) => tn(n, '{n} item of the post type {type}', '{n} items of the post type {type}', { type: m[1] }),
    ],
    [
      /^redirects to addresses Camus cannot have$/,
      (n) => tn(n, '{n} old address that Camus cannot have', '{n} old addresses that Camus cannot have'),
    ],
    [
      /^redirects from addresses with a number/,
      (n) => tn(n, '{n} old address with a number (?p=…)', '{n} old addresses with a number (?p=…)'),
    ],
    [
      /^menus besides the navigation$/,
      (n) => tn(n, '{n} menu besides the navigation', '{n} menus besides the navigation'),
    ],
    [
      /^menu entries leading to what was not taken$/,
      (n) => tn(n, '{n} menu entry leading to what was not taken', '{n} menu entries leading to what was not taken'),
    ],
    [/^further notes$/, (n) => tn(n, '{n} further note', '{n} further notes')],
  ];

  // MISSING says why a file could not be taken (see fileImporter.take).
  const MISSING = [
    [
      /no address on the internet/,
      () => t('Its address is not on the internet, and the server fetches from the internet only.'),
    ],
    [/^its old address answers (\d+)/, (m) => t('Its old address answers {status}.', { status: m[1] })],
    [/^it cannot be fetched: (.+)$/s, (m) => t('It cannot be fetched: {problem}', { problem: m[1] })],
    [
      /^it is not in the archive, and it has no address to fetch it from$/,
      () => t('It is not in the archive, and it has no address to fetch it from.'),
    ],
    [/^it would lie in another site$/, () => t('It would lie in another site.')],
    [
      /^its type (\S+) is not allowed here \(media\.extensions\)$/,
      (m) =>
        t('Files of the type {ext} are not allowed here; an administrator allows them with media.extensions.', {
          ext: m[1],
        }),
    ],
  ];

  function translated(text, patterns, fallback) {
    for (const [pattern, make] of patterns) {
      const match = pattern.exec(text);
      if (match) return make(match);
    }
    return fallback(text);
  }

  function noteReason(reason) {
    const offline = /^(.+): it stays offline until its time “Offline from” is removed$/s.exec(reason);
    if (offline) {
      const made = translated(offline[1], OFFLINE, () => null);
      if (made) return made;
    }
    for (const [ending, make] of OUTCOMES) {
      if (reason.endsWith(ending)) {
        const subject = reason.slice(0, -ending.length);
        const what = translated(subject, SUBJECTS, () => null);
        if (what) return make(what);
      }
    }
    return translated(reason, REASONS, (text) => text);
  }

  function skippedText(reason, count) {
    for (const [pattern, make] of SKIPPED) {
      const match = pattern.exec(reason);
      if (match) return make(count, match);
    }
    return reason + ': ' + count;
  }

  // itemText is the item of a note in the wording of the interface, with the code of its language where it is a
  // translation.
  function itemText(item) {
    const lang = /^(.*”) \(([^()]+)\)$/s.exec(item);
    if (lang) return translated(lang[1], ITEMS, (x) => x) + ' (' + lang[2] + ')';
    return translated(item, ITEMS, (x) => x);
  }

  // details is a part of the report that opens: its summary and the list of what it is about.
  function details(summary, items, open) {
    if (!items.length) return null;
    return h('details', { open: !!open }, h('summary', {}, summary), h('ul', { class: 'import-list' }, items));
  }

  // report draws what the import did (or with a check would do); words are those of the system it came from.
  function report(out, words) {
    const there = out.there || [];
    const missing = out.missing || [];
    const refused = out.refused || [];
    const notes = out.notes || [];
    const skipped = Object.entries(out.skipped || {}).sort(([a], [b]) => a.localeCompare(b));
    const languagesMissing = out.languages_missing || [];
    const languagesTaken = out.languages_taken || [];
    const done = [
      words.pages(out.pages),
      tn(out.redirects, '{n} redirect from an old address', '{n} redirects from old addresses'),
      tn(out.files, '{n} file', '{n} files'),
      out.comments ? tn(out.comments, '{n} comment of the visitors', '{n} comments of the visitors') : null,
      // the comments of an import by somebody who does not moderate them (see importComments)
      out.comments_waiting
        ? tn(
            out.comments_waiting,
            '{n} of them waits for the people who moderate the comments',
            '{n} of them wait for the people who moderate the comments',
          )
        : null,
      out.navigation ? words.navigation : null,
      out.home ? t('The newest posts on the home page') : null,
      languagesTaken.length
        ? tn(
            languagesTaken.length,
            'The language of this site, taken from the old one: {languages}',
            'The languages of this site, taken from the old one: {languages}',
            { languages: languagesTaken.map(C.i18n.languageName).join(', ') },
          )
        : null,
      out.language && !languagesTaken.length ? words.language(out.language) : null,
      out.languages && out.languages.length
        ? t('Translations in: {languages}', { languages: out.languages.join(', ') })
        : null,
    ].filter(Boolean);
    return h(
      'div',
      { class: 'import-report', 'data-report': out.dry_run ? 'check' : 'import' },
      h('h3', {}, out.dry_run ? t('What the import would do') : t('What the import did')),
      h(
        'ul',
        {},
        done.map((line) => h('li', {}, line)),
      ),
      // the pages come in another language than the site counts as (see takeLanguages)
      out.site_language
        ? h(
            'p',
            { class: 'banner warn', 'data-site-language': '' },
            t(
              'The pages come in {language}, but the first language of this site is {own}: it names their language wrongly to browsers and screen readers, and writes dates in {own}. Set its languages under Sites → Edit ….',
              { language: C.i18n.languageName(out.language), own: C.i18n.languageName(out.site_language) },
            ),
          )
        : null,
      languagesMissing.length
        ? h(
            'p',
            { class: 'banner warn', 'data-languages-missing': '' },
            t(
              'The translations in {languages} were not taken: the site does not have these languages. Add them to its languages (Sites → Edit …), then import again; what is there already stays as it is.',
              { languages: languagesMissing.join(', ') },
            ),
          )
        : null,
      details(
        tn(missing.length, '{n} file could not be taken', '{n} files could not be taken'),
        missing.map((file) =>
          h(
            'li',
            {},
            h('code', {}, file.path),
            ': ',
            translated(file.reason, MISSING, (text) => C.serverMessage(text)),
          ),
        ),
        true,
      ),
      details(
        tn(refused.length, '{n} page may not be written here', '{n} pages may not be written here'),
        refused.map((page) => h('li', {}, h('code', {}, page.path), ': ', C.serverMessage(page.reason))),
      ),
      details(
        tn(
          there.length,
          '{n} page or file was there already and stays as it is',
          '{n} pages and files were there already and stay as they are',
        ),
        there.map((where) => h('li', {}, h('code', {}, where))),
      ),
      details(
        t('What was not taken'),
        skipped.map(([reason, count]) => h('li', {}, skippedText(reason, count))),
      ),
      details(
        tn(notes.length, '{n} note on what was not taken as it was', '{n} notes on what was not taken as it was'),
        notes.map((note) =>
          h(
            'li',
            {},
            note.link
              ? h('a', { href: note.link, target: '_blank', rel: 'noopener' }, itemText(note.item))
              : itemText(note.item),
            ': ',
            noteReason(note.reason),
          ),
        ),
      ),
      out.dry_run
        ? null
        : h('p', { class: 'muted small' }, t('Check the pages, then publish the site under “Changes”.')),
    );
  }

  // progressText says how far an import got, from a line of its answer.
  function progressText(line) {
    switch (line.step) {
      case 'read':
        if (line.kind === 'posts') return tn(line.count, '{n} post read', '{n} posts read');
        if (line.kind === 'pages') return tn(line.count, '{n} page read', '{n} pages read');
        return tn(line.count, '{n} medium read', '{n} media read');
      case 'planned':
        return t('Planned: {pages} pages, {files} files.', { pages: line.pages, files: line.files });
      case 'files':
        return t('Files: {done} of {total}', { done: line.done, total: line.total });
      case 'pages':
        return t('Pages: {done} of {total}', { done: line.done, total: line.total });
    }
    return '';
  }

  // importDialog opens the dialog of an import into a site. form holds its fields; source() is what is sent (a file,
  // or what names a site that is online), or a string that says what is missing; kind() the kind of export chosen,
  // with query() its options, send(site, source, query, onLine) its request (api.js) and words those of its system.
  // changed is called after an import that wrote.
  function importDialog({ site, changed, title, form, source, kind }) {
    const bar = h('progress', { 'aria-label': t('Progress of the import'), hidden: true });
    const status = h('p', {});
    const progress = h('div', { class: 'import-progress', role: 'status' }, status, bar);
    const result = h('div', {});
    const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
    const dlg = ui.modal({ title, wide: true, persistent: true, content: [form, progress, result, msg], actions: [] });

    const fail = (text) => {
      msg.textContent = text;
      msg.hidden = false;
    };
    // run imports, or with dryRun checks; it says whether it got to the end.
    const run = async (dryRun) => {
      msg.hidden = true;
      clear(result);
      const sent = source();
      if (typeof sent === 'string') return fail(sent);
      const { query, send, words } = kind();
      const options = query();
      if (dryRun) options.set('dry_run', 'true');
      form.inert = true;
      status.textContent = dryRun ? t('Checking …') : t('Importing … The import goes on when you close this dialog.');
      bar.hidden = false;
      bar.removeAttribute('value');
      // the body of the dialog scrolls: what happens now is below the form
      if (progress.scrollIntoView) progress.scrollIntoView({ block: 'nearest' });
      let finished = null;
      try {
        await send(site.name, sent, options.toString(), (line) => {
          if (line.error) {
            fail(C.serverMessage(line.error));
          } else if (line.report) {
            finished = line.report;
          } else if (line.step) {
            status.textContent = progressText(line);
            if (line.total) {
              bar.max = line.total;
              bar.value = line.done;
            } else {
              bar.removeAttribute('value');
            }
          }
        });
      } catch (e) {
        fail(e.message);
      } finally {
        form.inert = false;
        bar.hidden = true;
      }
      status.textContent = '';
      if (!finished) return false;
      put(result, report(finished, words));
      if (result.scrollIntoView) result.scrollIntoView({ block: 'start', behavior: 'smooth' });
      if (!dryRun && changed) await changed();
      return !dryRun;
    };
    const setActions = (imported) =>
      dlg.setActions(
        imported
          ? [
              { label: t('Close'), onClick: (close) => close() },
              {
                label: t('To the content'),
                kind: 'primary',
                onClick: (close) => {
                  close();
                  location.hash = '#/content/' + encodeURIComponent(site.name);
                },
              },
            ]
          : [
              { label: t('Cancel'), onClick: (close) => close() },
              { label: t('Check'), onClick: () => run(true) },
              {
                label: t('Import'),
                kind: 'primary',
                onClick: async () => {
                  if (await run(false)) setActions(true);
                },
              },
            ],
      );
    setActions(false);
  }

  // bytesOf reads a part of a file (a Blob) as bytes.
  function bytesOf(blob) {
    if (blob.arrayBuffer) return blob.arrayBuffer().then((buffer) => new Uint8Array(buffer));
    return new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(new Uint8Array(reader.result));
      reader.onerror = () => reject(reader.error);
      reader.readAsArrayBuffer(blob);
    });
  }

  // zipNames are the names of the entries of a ZIP archive, from its central directory at its end, without reading the
  // rest of it; null where the file is no ZIP archive that can be read so.
  async function zipNames(file) {
    const tail = await bytesOf(file.slice(Math.max(0, file.size - 65557)));
    const view = new DataView(tail.buffer, tail.byteOffset, tail.byteLength);
    let end = -1; // the record at the end of the central directory
    for (let i = tail.length - 22; i >= 0 && end < 0; i--) if (view.getUint32(i, true) === 0x06054b50) end = i;
    if (end < 0) return null;
    const size = view.getUint32(end + 12, true);
    const offset = view.getUint32(end + 16, true);
    const directory = await bytesOf(file.slice(offset, offset + size));
    const entries = new DataView(directory.buffer, directory.byteOffset, directory.byteLength);
    const names = [];
    const decoder = new TextDecoder();
    for (let at = 0; at + 46 <= directory.length && entries.getUint32(at, true) === 0x02014b50;) {
      const nameLength = entries.getUint16(at + 28, true);
      names.push(decoder.decode(directory.subarray(at + 46, at + 46 + nameLength)));
      at += 46 + nameLength + entries.getUint16(at + 30, true) + entries.getUint16(at + 32, true);
    }
    return names;
  }

  // exportKind says which kind of export a file is: 'camus', 'wordpress' or 'typo3', or '' where its content does not
  // tell. An archive of Camus begins with camus-export.yaml; one of WordPress holds wp-content/uploads, one of TYPO3
  // the folder of the files of its export (….xml.files) or the configuration of the site; the file of an export of
  // WordPress is an RSS feed of its own, that of TYPO3 a T3RecordDocument.
  async function exportKind(file) {
    const start = await bytesOf(file.slice(0, 65536));
    if (start[0] === 0x50 && start[1] === 0x4b) {
      const names = (await zipNames(file)) || [];
      if (names.includes('camus-export.yaml')) return 'camus';
      if (names.some((name) => /(^|\/)wp-content\//.test(name))) return 'wordpress';
      if (names.some((name) => /\.xml\.files\/|(^|\/)config\.ya?ml$/.test(name))) return 'typo3';
      return '';
    }
    const text = new TextDecoder().decode(start);
    if (text.includes('<T3RecordDocument')) return 'typo3';
    if (/wordpress\.org\/export/.test(text)) return 'wordpress';
    return '';
  }

  // C.siteImport opens the dialog of an import into a site: of an export of Camus, of WordPress or of TYPO3, which it
  // recognizes by the file chosen, or of a site of WordPress that is online. changed is called after an import that
  // wrote.
  C.siteImport = function (site, changed) {
    const fromFile = h('input', { type: 'radio', name: 'import-source', value: 'file', checked: true });
    const fromSite = h('input', { type: 'radio', name: 'import-source', value: 'site' });
    const file = h('input', { type: 'file', accept: '.zip,.xml,application/zip,text/xml', 'data-field': 'file' });
    const kindChoice = h(
      'select',
      { 'data-field': 'kind' },
      h('option', { value: '' }, t('Choose …')),
      h('option', { value: 'camus' }, t('An export of Camus')),
      h('option', { value: 'wordpress' }, t('An export of WordPress')),
      h('option', { value: 'typo3' }, t('An export of TYPO3')),
    );
    const recognized = h('p', { class: 'muted small', 'data-info': 'recognized', role: 'status' });
    const text = (field, attrs) =>
      h('input', { type: 'text', 'data-field': field, spellcheck: 'false', autocomplete: 'off', ...attrs });
    const address = (field) =>
      h('input', {
        type: 'url',
        'data-field': field,
        placeholder: t('e.g. https://example.com'),
        autocomplete: 'off',
        spellcheck: 'false',
      });

    // the fields of a site of WordPress that is online
    const wpAddress = address('wp-address');
    const wpUser = text('user');
    const wpPassword = h('input', { type: 'password', 'data-field': 'password', autocomplete: 'off' });
    const siteFields = h(
      'div',
      { class: 'import-source', hidden: true },
      h('label', { class: 'stack' }, t('Address of the site'), wpAddress),
      h('label', { class: 'stack' }, t('User (optional)'), wpUser),
      h('label', { class: 'stack' }, t('Application password (optional)'), wpPassword),
      h(
        'p',
        { class: 'muted small' },
        t(
          'With an application password of WordPress (Users → Profile) the import takes drafts, menus and the content as it was written as well. It is used for this import alone.',
        ),
      ),
    );
    const fileFields = h(
      'div',
      { class: 'import-source' },
      h('label', { class: 'stack' }, t('File of the export'), file),
      recognized,
      h('label', { class: 'stack' }, t('Kind of the export'), kindChoice),
    );

    // what each kind adds
    const posts = text('posts', { value: 'posts' });
    const wpMedia = text('media', { value: 'media' });
    const drafts = h('input', { type: 'checkbox', 'data-field': 'drafts' });
    const t3Address = address('address');
    const languages = text('languages', { placeholder: '1:de, 2:fr', autocapitalize: 'none' });
    const news = text('news', { placeholder: 'news' });
    const t3Media = text('media', { value: 'media' });
    const hiddenPages = h('input', { type: 'checkbox', 'data-field': 'hidden' });
    const KINDS = {
      camus: {
        fields: h(
          'div',
          { 'data-kind': 'camus' },
          h(
            'p',
            {},
            t(
              'The pages, files, settings, patterns and the navigation of the exported site come into this one, the files with their descriptions and translations. A site that was just made takes its home page and its settings.',
            ),
          ),
          h(
            'p',
            { class: 'muted small' },
            t(
              'Made with Export in the menu of a site. Drafts, tasks, the history, the addresses and the people of the site are not in it.',
            ),
          ),
        ),
        query: () => new URLSearchParams(),
        send: api.importCamus,
        words: {
          pages: (n) => tn(n, '{n} page', '{n} pages'),
          navigation: t('The navigation of the exported site'),
          language: (lang) => t('The language of the exported site: {lang}', { lang }),
        },
      },
      wordpress: {
        fields: h(
          'div',
          { 'data-kind': 'wordpress' },
          h(
            'p',
            {},
            t(
              'Posts become articles, pages keep their places, media come with their descriptions, the menu becomes the navigation, and the old addresses lead to the new pages. What is there already stays as it is; nothing goes live before you publish.',
            ),
          ),
          h(
            'p',
            { class: 'muted small' },
            t(
              'In WordPress under Tools → Export, all content. A ZIP archive may hold the folder wp-content/uploads as well: the files come from it then.',
            ),
          ),
          h('label', { class: 'stack' }, t('Folder of the posts'), posts),
          h('label', { class: 'stack' }, t('Folder of the files'), wpMedia),
          h('label', { class: 'check' }, drafts, ' ', t('Drafts and what waits for review as well: they stay offline')),
        ),
        query: () => {
          const options = new URLSearchParams({ posts: posts.value.trim(), media: wpMedia.value.trim() });
          if (drafts.checked) options.set('drafts', 'true');
          return options;
        },
        send: api.importWordPress,
        words: {
          pages: (n) => tn(n, '{n} page or post', '{n} pages and posts'),
          navigation: t('The menu of WordPress as the navigation of the site'),
          language: (lang) => t('The language of the site in WordPress: {lang}', { lang }),
        },
      },
      typo3: {
        fields: h(
          'div',
          { 'data-kind': 'typo3' },
          h(
            'p',
            {},
            t(
              'Pages keep their places, content elements become text and elements, news become articles, translations go into the folders of their languages, files come with their descriptions, and the old addresses lead to the new pages. What is there already stays as it is; nothing goes live before you publish.',
            ),
          ),
          h(
            'p',
            { class: 'muted small' },
            t(
              'In TYPO3 with the module Import/Export: the tree of pages from the home page of the site, with its content elements, files and news, as XML. A ZIP archive may hold the folder of its files (….xml.files) and the configuration of the site (config.yaml) as well, which names its address and its languages.',
            ),
          ),
          h('label', { class: 'stack' }, t('Address of the old site (optional)'), t3Address),
          h('label', { class: 'stack' }, t('Languages (optional)'), languages),
          h(
            'p',
            { class: 'muted small' },
            t(
              'Where no configuration of the site names them (TYPO3 11 and before): the address, from which the files the export does not hold are fetched, and the languages by their numbers in TYPO3 and their codes.',
            ),
          ),
          h('label', { class: 'stack' }, t('Folder of the news (optional)'), news),
          h('label', { class: 'stack' }, t('Folder of the files'), t3Media),
          h('label', { class: 'check' }, hiddenPages, ' ', t('Hidden pages and news as well: they stay offline')),
        ),
        query: () => {
          const options = new URLSearchParams({ media: t3Media.value.trim() });
          for (const [name, input] of [
            ['news', news],
            ['address', t3Address],
            ['languages', languages],
          ]) {
            if (input.value.trim()) options.set(name, input.value.trim());
          }
          if (hiddenPages.checked) options.set('hidden', 'true');
          return options;
        },
        send: api.importTYPO3,
        words: {
          pages: (n) => tn(n, '{n} page or news', '{n} pages and news'),
          navigation: t('The tree of pages of TYPO3 as the navigation of the site'),
          language: (lang) => t('The language of the site in TYPO3: {lang}', { lang }),
        },
      },
    };
    // the kind whose fields show: that chosen for a file, WordPress for a site that is online
    const current = () => (fromSite.checked ? 'wordpress' : kindChoice.value);
    const show = () => {
      fileFields.hidden = fromSite.checked;
      siteFields.hidden = !fromSite.checked;
      for (const [name, kind] of Object.entries(KINDS)) kind.fields.hidden = current() !== name;
    };
    fromFile.addEventListener('change', show);
    fromSite.addEventListener('change', show);
    kindChoice.addEventListener('change', show);
    const SYSTEMS = { camus: 'Camus', wordpress: 'WordPress', typo3: 'TYPO3' };
    file.addEventListener('change', async () => {
      const chosen = file.files[0];
      recognized.textContent = '';
      if (!chosen) return;
      let kind = '';
      try {
        kind = await exportKind(chosen);
      } catch {
        /* not recognized: the editor chooses */
      }
      if (file.files[0] !== chosen) return; // another file was chosen meanwhile
      kindChoice.value = kind;
      recognized.textContent = kind
        ? t('Recognized: an export of {system}.', { system: SYSTEMS[kind] })
        : t('Which system the export comes from cannot be told from the file: choose it.');
      show();
    });
    const form = h(
      'div',
      { class: 'import-form' },
      h(
        'p',
        {},
        t(
          'An export of Camus, of WordPress or of TYPO3: the import recognizes it by its file. What is there already stays as it is; nothing goes live before you publish.',
        ),
      ),
      h(
        'fieldset',
        {},
        h('legend', {}, t('Source')),
        h('label', { class: 'check' }, fromFile, ' ', t('The file of an export')),
        h('label', { class: 'check' }, fromSite, ' ', t('A site of WordPress that is online, through its REST API')),
      ),
      fileFields,
      siteFields,
      ...Object.values(KINDS).map((kind) => kind.fields),
    );
    show();
    importDialog({
      site,
      changed,
      title: t('Import into “{name}”', { name: site.name }),
      form,
      source: () => {
        if (fromSite.checked) {
          if (!wpAddress.value.trim()) return t('Enter the address of the site.');
          return { address: wpAddress.value.trim(), user: wpUser.value.trim(), password: wpPassword.value };
        }
        if (!file.files[0]) return t('Choose the file of an export.');
        return kindChoice.value ? file.files[0] : t('Choose the kind of the export.');
      },
      kind: () => KINDS[current()],
    });
  };

  // C.siteExport downloads the export of a site (see siteexport_api.go): a ZIP archive of its pages, files and
  // settings, which an import takes into another site.
  C.siteExport = function (site) {
    const link = h('a', { href: api.exportURL(site.name), download: '', hidden: true });
    document.body.append(link);
    link.click();
    link.remove();
  };
})();
