// Extensions: which site uses which theme and extensions (their settings are edited in the form editor, in the site's
// _site.yaml), the available themes, the installed extensions and the languages of Camus (language packs), each with
// the upload of one as a ZIP, where it came from and its removal. A second tab has the page types and their fields,
// where administrators define types of their own (types.js); where the server has catalogs, administrators find a
// third: the catalog (catalog.js).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, fmtDate, h, i18n, icon, slug, state, t, tn, ui } = C;
  C.views = C.views || {};

  async function extensionsView(root, params) {
    const content = h('div', {});
    const me = state.me;
    const tabs = [
      ['installed', '#/extensions', t('Installed')],
      ['types', '#/extensions/types', t('Types')],
    ];
    if (me.catalog) tabs.push(['catalog', '#/extensions/catalog', t('Catalog')]);
    const tab = tabs.some(([id]) => id === params.tab) ? params.tab : 'installed';
    root.append(h('div', { class: 'page-head' }, h('h1', {}, t('Extensions'))));
    root.append(
      h(
        'nav',
        { class: 'tabs extension-tabs', 'aria-label': t('Extensions') },
        tabs.map(([id, href, label]) =>
          h(
            'a',
            {
              href,
              class: ['tab', tab === id && 'active'],
              'aria-current': tab === id ? 'page' : null,
              'data-tab': id,
            },
            label,
          ),
        ),
      ),
    );
    root.append(content);
    if (tab === 'catalog') {
      await C.catalog.view(content);
      return;
    }
    if (tab === 'types') {
      await C.types.view(content);
      return;
    }

    async function draw() {
      clear(content).append(h('p', { class: 'muted' }, t('Loading …')));
      let themes, sites, extensions, languages;
      try {
        [themes, sites, extensions, languages] = await Promise.all([
          api.themes(),
          api.sites(),
          api.extensions(),
          api.languages(),
        ]);
      } catch (e) {
        clear(content);
        ui.reportError(e, t('Loading the extensions'));
        return;
      }
      state.sites = sites;
      clear(content);

      // The sites: theme and extensions at a glance; changing them (and the theme's settings) happens in the form
      // editor of _site.yaml, next to the preview of the home page.
      const extensionTitle = (n) => {
        const x = extensions.find((e) => e.name === n);
        return x ? i18n.themeText(x.translations, x.title || n) : n;
      };
      const themeTitle = (n) => {
        const th = themes.find((x) => x.name === n);
        return th && th.title ? th.title : n;
      };
      content.append(
        h(
          'section',
          { class: 'card', 'data-card': 'sites' },
          h('header', { class: 'card-head' }, h('h3', {}, t('Sites'))),
          h(
            'table',
            { class: 'table' },
            h(
              'thead',
              {},
              h(
                'tr',
                {},
                [t('Site'), t('Theme'), t('Extensions'), ''].map((label) => h('th', {}, label)),
              ),
            ),
            h(
              'tbody',
              {},
              sites.map((site) =>
                h(
                  'tr',
                  { 'data-site': site.name },
                  h(
                    'td',
                    {},
                    h('strong', {}, site.name),
                    site.theme_error ? h('div', { class: 'error-msg small' }, site.theme_error) : null,
                    (site.problems || []).map((p) => h('div', { class: 'error-msg small' }, p)),
                  ),
                  h('td', {}, themeTitle(site.theme), ' ', h('small', { class: 'muted' }, site.theme)),
                  h('td', {}, (site.extensions || []).map(extensionTitle).join(', ') || '–'),
                  h(
                    'td',
                    { class: 'actions' },
                    h(
                      'a',
                      { class: 'btn small', href: '#/edit' + site.root + '/_site.yaml' },
                      icon('settings'),
                      t('Settings'),
                    ),
                  ),
                ),
              ),
            ),
          ),
          h(
            'footer',
            {},
            h(
              'p',
              { class: 'muted small' },
              t(
                'Theme, extensions and the settings of the theme are edited like a page, with the home page as the preview. They go live with the next publish.',
              ),
            ),
          ),
        ),
      );

      const themeUpload = uploader({
        placeholder: t('Name, e.g. paper-dark'),
        nameLabel: t('Name of the theme'),
        fileLabel: t('Theme as ZIP'),
        what: t('Upload theme'),
        send: api.uploadTheme,
        done: (r, files) =>
          t('Theme “{title}” {version} uploaded ({files}).', { title: r.title, version: r.version, files }),
      });
      content.append(
        h(
          'section',
          { class: 'card' },
          h('header', { class: 'card-head' }, h('h3', {}, t('Available themes'))),
          h(
            'table',
            { class: 'table' },
            h(
              'thead',
              {},
              h(
                'tr',
                {},
                [t('Name'), t('Title'), t('Version'), t('Used by'), ''].map((label) => h('th', {}, label)),
              ),
            ),
            h(
              'tbody',
              {},
              themes.map((th) =>
                h(
                  'tr',
                  {},
                  h(
                    'td',
                    {},
                    h('code', {}, th.name),
                    th.builtin ? ' ' + t('(built-in)') : '',
                    th.extension
                      ? h('small', { class: 'muted' }, ' ', t('from the extension {name}', { name: th.extension }))
                      : null,
                  ),
                  h('td', {}, th.title || '', packageLine(th), originLine(th)),
                  h('td', {}, th.version || ''),
                  h('td', {}, (th.used_by || []).join(', ') || '–'),
                  h('td', { class: 'actions' }, th.builtin || th.extension ? null : removeButton(th, 'theme')),
                ),
              ),
            ),
          ),
          h(
            'footer',
            {},
            h('div', { class: 'row wrap' }, h('strong', {}, t('Upload a theme:')), themeUpload),
            h(
              'p',
              { class: 'muted small' },
              t('Uploaded themes are in the working tree and go live with the next publish (e.g. under “Changes”).'),
            ),
          ),
        ),
      );
      // The installed extensions: what they bring and who uses them. They are directories under /extensions, uploaded
      // as a ZIP or written like the content.
      const extensionUpload = uploader({
        placeholder: t('Name, e.g. club'),
        nameLabel: t('Name of the extension'),
        fileLabel: t('Extension as ZIP'),
        what: t('Upload extension'),
        send: api.uploadExtension,
        done: (r, files) =>
          t('Extension “{title}” {version} uploaded ({files}).', { title: r.title, version: r.version, files }),
      });
      content.append(
        h(
          'section',
          { class: 'card', 'data-card': 'extensions' },
          h('header', { class: 'card-head' }, h('h3', {}, t('Installed extensions'))),
          extensions.length
            ? h(
                'table',
                { class: 'table' },
                h(
                  'thead',
                  {},
                  h(
                    'tr',
                    {},
                    [t('Name'), t('Brings'), t('Version'), t('Used by'), ''].map((label) => h('th', {}, label)),
                  ),
                ),
                h(
                  'tbody',
                  {},
                  extensions.map((extension) =>
                    h(
                      'tr',
                      { 'data-extension': extension.name },
                      h(
                        'td',
                        {},
                        h('strong', {}, i18n.themeText(extension.translations, extension.title || extension.name)),
                        ' ',
                        h('code', {}, extension.name),
                        extension.description
                          ? h(
                              'div',
                              { class: 'muted small' },
                              i18n.themeText(extension.translations, extension.description),
                            )
                          : null,
                        packageLine(extension),
                        originLine(extension),
                        extension.error ? h('div', { class: 'error-msg small' }, extension.error) : null,
                      ),
                      h(
                        'td',
                        {},
                        [
                          extension.types.length ? t('Types: {names}', { names: extension.types.join(', ') }) : null,
                          extension.elements.length
                            ? t('Elements: {names}', { names: extension.elements.join(', ') })
                            : null,
                          extension.extends.length
                            ? t('Adds to the types: {names}', { names: extension.extends.join(', ') })
                            : null,
                          extension.extends_elements.length
                            ? t('Adds to the elements: {names}', { names: extension.extends_elements.join(', ') })
                            : null,
                          extension.themes.length ? t('Themes: {names}', { names: extension.themes.join(', ') }) : null,
                        ]
                          .filter(Boolean)
                          .map((line) => h('div', {}, line)),
                      ),
                      h('td', {}, extension.version || ''),
                      h('td', {}, extension.used_by.join(', ') || '–'),
                      h('td', { class: 'actions' }, removeButton(extension, 'extension')),
                    ),
                  ),
                ),
              )
            : h('p', { class: 'muted card-pad' }, t('No extension is installed.')),
          h(
            'footer',
            {},
            h('div', { class: 'row wrap' }, h('strong', {}, t('Upload an extension:')), extensionUpload),
            h(
              'p',
              { class: 'muted small' },
              t(
                'An extension is a folder under /extensions with types, their views and themes. A site uses the ones chosen in its settings. Uploaded extensions are in the working tree and go live with the next publish.',
              ),
            ),
          ),
        ),
      );
      content.append(languagesCard(languages));
    }

    // languagesCard lists the languages of Camus: English and German built in, the language packs of /languages
    // (uploaded, or from a catalog) with how much of Camus each translates, and offers the upload of a pack and the
    // template to translate Camus into a language.
    function languagesCard(languages) {
      const languageUpload = uploader({
        placeholder: t('Code, e.g. fr'),
        nameLabel: t('Language code'),
        fileLabel: t('Language pack as ZIP'),
        what: t('Upload language pack'),
        send: api.uploadLanguage,
        // fr.zip, pt-BR-1.0.0.zip: the code keeps its case
        nameOf: (base) => base.replace(/-\d+\.\d+\.\d+([-+].*)?$/, ''),
        done: (uploaded) =>
          (uploaded.problems || []).length
            ? tn(
                uploaded.problems.length,
                'Language pack “{name}” uploaded: {translated} of {total} texts; one entry is left out, see the list.',
                'Language pack “{name}” uploaded: {translated} of {total} texts; {n} entries are left out, see the list.',
                { name: uploaded.name, translated: uploaded.translated, total: uploaded.total },
              )
            : t('Language pack “{name}” uploaded: {translated} of {total} texts.', {
                name: uploaded.name,
                translated: uploaded.translated,
                total: uploaded.total,
              }),
      });
      const code = h('input', {
        type: 'text',
        placeholder: t('Code, e.g. fr'),
        'aria-label': t('Language code of the template'),
        size: 8,
      });
      const template = h(
        'button',
        {
          type: 'button',
          class: 'btn',
          'data-template': '',
          onclick: () => {
            const value = code.value.trim();
            if (!/^[a-z]{2,3}(-[A-Z]{2})?$/.test(value)) {
              ui.toast(t('That is no language code (like fr or pt-BR).'), 'error');
              return;
            }
            const link = h('a', { href: api.languageTemplateURL(value), download: value + '.zip' });
            document.body.append(link);
            link.click();
            link.remove();
          },
        },
        icon('download'),
        t('Download template'),
      );
      return h(
        'section',
        { class: 'card', 'data-card': 'languages' },
        h('header', { class: 'card-head' }, h('h3', {}, t('Languages'))),
        h(
          'table',
          { class: 'table' },
          h(
            'thead',
            {},
            h(
              'tr',
              {},
              [t('Language'), t('Translated'), t('Version'), ''].map((label) => h('th', {}, label)),
            ),
          ),
          h(
            'tbody',
            {},
            languages.map((language) =>
              h(
                'tr',
                { 'data-language': language.code },
                h(
                  'td',
                  {},
                  h('strong', {}, language.name || language.code),
                  ' ',
                  h('code', {}, language.code),
                  language.builtin
                    ? h(
                        'small',
                        { class: 'muted' },
                        ' ',
                        language.installed ? t('(built-in, with a pack over it)') : t('(built-in)'),
                      )
                    : null,
                  language.description ? h('div', { class: 'muted small' }, language.description) : null,
                  language.author
                    ? h('div', { class: 'muted small' }, t('By {author}', { author: language.author }))
                    : null,
                  packageLine(language),
                  originLine(language),
                  language.error ? h('div', { class: 'error-msg small' }, language.error) : null,
                  problemsOf(language),
                ),
                h(
                  'td',
                  {
                    'data-coverage': '',
                    // per file of a pack: "editorial.yaml: 120 of 1,830"
                    title: Object.entries(language.parts || {})
                      .sort(([one], [other]) => one.localeCompare(other))
                      .map(
                        ([part, [translated, total]]) =>
                          part + '.yaml: ' + t('{translated} of {total}', { translated, total }),
                      )
                      .join('\n'),
                  },
                  language.source
                    ? t('The source of every text')
                    : [
                        h('progress', {
                          max: language.total || 1,
                          value: language.translated,
                          'aria-label': t('How far {language} is', { language: language.name || language.code }),
                        }),
                        h(
                          'div',
                          {},
                          t('{translated} of {total}', { translated: language.translated, total: language.total }),
                        ),
                        language.formats ? null : h('div', { class: 'muted small' }, t('Dates as in English')),
                      ],
                ),
                h('td', {}, language.version || ''),
                h(
                  'td',
                  { class: 'actions' },
                  !language.source && C.mayTranslate(language.code)
                    ? h(
                        'a',
                        {
                          class: 'btn small',
                          href: '#/translate/' + encodeURIComponent(language.code),
                          'data-translate': '',
                        },
                        icon('translate'),
                        t('Translate'),
                      )
                    : null,
                  language.source
                    ? null
                    : h(
                        'a',
                        {
                          class: 'btn small',
                          href: api.languageTemplateURL(language.code),
                          download: language.code + '.zip',
                          title: t('The template with the translations of this language, to complete'),
                        },
                        icon('download'),
                        t('Template'),
                      ),
                  language.installed
                    ? removeButton({ name: language.code, title: language.name || language.code }, 'language')
                    : null,
                ),
              ),
            ),
          ),
        ),
        h(
          'footer',
          {},
          h('div', { class: 'row wrap' }, h('strong', {}, t('Upload a language pack:')), languageUpload),
          h(
            'div',
            { class: 'row wrap' },
            h('strong', {}, t('Translate Camus into a language:')),
            code,
            template,
            // whoever translates every language begins one here
            state.me.translates && state.me.translates.all
              ? h(
                  'button',
                  {
                    type: 'button',
                    class: 'btn',
                    onclick: () => {
                      const value = code.value.trim();
                      if (!/^[a-z]{2,3}(-[A-Z]{2})?$/.test(value) || value === 'en') {
                        ui.toast(t('That is no language code (like fr or pt-BR).'), 'error');
                        return;
                      }
                      location.hash = '#/translate/' + encodeURIComponent(value);
                    },
                  },
                  icon('translate'),
                  t('Translate here'),
                )
              : null,
          ),
          h(
            'p',
            { class: 'muted small' },
            t(
              'A language pack translates Camus: the editorial UI, the sign-in pages, the e-mails and what the sites show visitors. What it lacks shows in English. The editorial server takes it at once, the live sites with the next publish.',
            ),
          ),
        ),
      );
    }

    // problemsOf lists what of a language pack was left out (a text that loses a placeholder, a key Camus does not
    // know), folded.
    function problemsOf(language) {
      const problems = language.problems || [];
      if (!problems.length) return null;
      return h(
        'details',
        { class: 'small', 'data-problems': '' },
        h(
          'summary',
          { class: 'warning-msg' },
          tn(problems.length, 'One entry is left out', '{n} entries are left out'),
        ),
        h(
          'ul',
          {},
          problems.map((problem) => h('li', {}, problem)),
        ),
      );
    }
    // uploader is the row that uploads a package as a ZIP (administrators only): the file, its name (taken from the
    // file), the button. texts are the translated texts of the kind of package, send(name, file) uploads, and done
    // says what was uploaded.
    function uploader(texts) {
      const name = h('input', {
        type: 'text',
        placeholder: texts.placeholder,
        'aria-label': texts.nameLabel,
        disabled: !me.admin,
      });
      const file = h('input', {
        type: 'file',
        accept: '.zip,application/zip',
        'aria-label': texts.fileLabel,
        disabled: !me.admin,
        onchange: (e) => {
          // club-1.2.0.zip, as camus package pack names it, is the extension club
          const base = e.target.files[0] ? e.target.files[0].name.replace(/\.zip$/i, '') : '';
          if (base && !name.value)
            name.value = texts.nameOf ? texts.nameOf(base) : slug(base.replace(/-\d+\.\d+\.\d+([-+].*)?$/, ''));
        },
      });
      const upload = h(
        'button',
        {
          type: 'button',
          class: 'btn',
          disabled: !me.admin,
          onclick: async () => {
            if (!file.files[0] || !name.value.trim()) {
              ui.toast(t('Choose a ZIP file and a name.'), 'error');
              return;
            }
            // an upload that changes pages, or leaves pages failing at publishing, asks first (409)
            const send = async (confirm) => {
              try {
                return await ui.busy(upload, () => texts.send(name.value.trim(), file.files[0], confirm));
              } catch (e) {
                if (!confirm && e.status === 409 && e.data.code === 'confirm') return e;
                ui.reportError(e, texts.what);
                return null;
              }
            };
            let answer = await send(false);
            if (answer instanceof Error) {
              const ok = await ui.confirmDialog({
                title: t('Upload it anyway?'),
                message: t('Before it is uploaded:'),
                content: h(
                  'ul',
                  { class: 'catalog-reasons' },
                  (answer.data.reasons || []).map((reason) => h('li', {}, C.serverMessage(reason))),
                ),
                confirmLabel: t('Upload'),
              });
              answer = ok ? await send(true) : null;
            }
            if (!answer) return;
            const done = texts.done(answer, tn(answer.files, '{n} file', '{n} files'));
            ui.toast([done, C.catalog.migratedText(answer)].filter(Boolean).join(' '), 'success');
            draw();
          },
        },
        t('Upload'),
      );
      return [file, name, upload, me.admin ? null : h('span', { class: 'muted' }, t('Administrators only.'))];
    }

    // packageLine says what a theme or an extension says of itself as a package: its license, the versions of Camus
    // it is for, and a link to its homepage.
    function packageLine(pkg) {
      const parts = [
        pkg.license ? t('License: {license}', { license: pkg.license }) : null,
        pkg.camus ? t('For Camus {versions}', { versions: pkg.camus }) : null,
        /^https?:\/\//i.test(pkg.homepage || '')
          ? h('a', { href: pkg.homepage, target: '_blank', rel: 'noopener' }, t('Homepage'))
          : null,
      ].filter(Boolean);
      if (!parts.length) return null;
      return h(
        'div',
        { class: 'muted small', 'data-package': '' },
        parts.flatMap((part, i) => (i ? [' · ', part] : [part])),
      );
    }

    // originLine says where a package of the working tree came from: a catalog and where the version was built, what
    // was changed since, and what its catalog says of it now (a newer version, the version installed withdrawn);
    // nothing for one installed by hand.
    function originLine(pkg) {
      const origin = pkg.origin;
      if (!origin) return null;
      if (origin.error) return h('div', { class: 'error-msg small' }, origin.error);
      return h(
        'div',
        { class: 'muted small', 'data-origin': origin.catalog },
        t('From the catalog {catalog}, on {date} by {user}.', {
          catalog: origin.catalog,
          date: fmtDate(origin.installed),
          user: origin.by || '?',
        }),
        origin.unsigned ? ' ' + t('Unsigned.') : '',
        C.catalog.buildPart(origin.build),
        origin.switched_off && !origin.switched_off.on
          ? h(
              'div',
              { class: 'error-msg', 'data-switched-off': '' },
              t('Switched off: {reason}', { reason: origin.switched_off.reason }),
              ' ',
              t('The sites that use it are served without it.'),
            )
          : origin.withdrawn
            ? h(
                'div',
                { class: 'error-msg', 'data-withdrawn': '' },
                t('Withdrawn: {reason}', { reason: origin.withdrawn }),
              )
            : null,
        origin.switched_off && origin.switched_off.on
          ? h('div', { class: 'warning-msg', 'data-switched-off': 'on' }, t('Switched on again against its catalog'))
          : null,
        origin.update
          ? h(
              'div',
              { 'data-update': origin.update },
              h(
                me.catalog ? 'a' : 'span',
                { href: me.catalog ? '#/extensions/catalog' : null },
                t('Update to {version}', { version: origin.update }),
              ),
            )
          : null,
        origin.changed && origin.changed.length
          ? h(
              'div',
              { class: 'warning-msg' },
              t('Changed by hand since: {files}', { files: origin.changed.join(', ') }),
            )
          : null,
      );
    }

    // removeButton removes the extension, theme or language pack (administrators; not while a site uses it).
    function removeButton(pkg, kind) {
      if (!me.admin) return null;
      const usedBy = pkg.used_by || [];
      return h(
        'button',
        {
          type: 'button',
          class: 'btn small danger-text',
          disabled: usedBy.length > 0,
          title: usedBy.length ? t('Used by {sites}', { sites: usedBy.join(', ') }) : t('Remove'),
          'data-remove': pkg.name,
          onclick: async () => {
            if (await C.catalog.remove({ ...pkg, kind })) draw();
          },
        },
        icon('delete'),
        t('Remove'),
      );
    }

    draw();
  }

  C.views.extensions = extensionsView;
})();
