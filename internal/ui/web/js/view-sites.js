// Sites (administrators): which sites there are, at which addresses they answer, which is the default site, which are
// off the net, and who works in them. The sites are the files of the site store (/site-store/<name>.yaml); a change
// applies in the editorial server at once and goes live with the next publish, which takes the definition of a site
// along with its content (see sites_api.go). The managers of a site with people of its own see the sites they manage
// here, and name their editors (see sitepeople_api.go).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, icon, put, siteLabel, slug, state, t, tf, tn, ui } = C;
  const { anybody } = C.people;
  C.views = C.views || {};

  // The time zones the browser knows, for the suggestions of the field (an older browser offers none, the field takes
  // any IANA name).
  const ZONES = (() => {
    try {
      return Intl.supportedValuesOf('timeZone');
    } catch {
      return [];
    }
  })();

  const LIVE = {
    new: ['added', t('not live yet')],
    changed: ['modified', t('changed, not live yet')],
    deleted: ['deleted', t('deleted, live until the next publish')],
  };

  // The people of a site, chosen in dialogs (see people.js): its managers (only an administrator names them, so they
  // are left out with managers false) and its editors. While neither names anybody, every editor works in the site.
  function sitePeople(def, managers = true) {
    const managerField = managers
      ? C.people.field('manager', def.managers, {
          label: t('Managers'),
          title: t('Choose the managers'),
          hint: t(
            'Managers publish the site and decide about the requests for it, set its settings and who may see its pages, and name its editors. Only an administrator names them.',
          ),
        })
      : null;
    const editorField = C.people.field('editor', def.editors, {
      label: t('Editors'),
      title: t('Choose the editors'),
      hint: t('Editors work in the site as editors. They and its managers need the role “editor”.'),
    });
    return {
      el: h(
        'div',
        { class: 'stack', 'data-section': 'people' },
        h(
          'p',
          { class: 'muted small' },
          t(
            'While nobody is named here, every editor works in the site. Once somebody is, only they and the administrators see it; for everybody else it is not there.',
          ),
        ),
        managerField ? managerField.el : null,
        editorField.el,
      ),
      value: () => ({
        ...(managerField ? { managers: managerField.value() } : {}),
        editors: editorField.value(),
      }),
    };
  }

  // The plugins a site uses, with its settings for each (see view-plugins.js): a box to tick for each plugin of the
  // server, with the fields of its settings below it. Settings the plugin does not name (any more) stay as they are,
  // and so do the plugins the definition names that the server does not have, until their box is cleared. plugins is
  // null where the server has none: the definition keeps what it names.
  function pluginFields(def, plugins) {
    if (!plugins) return { el: null, value: () => undefined, problem: () => '' };
    const given = def.plugins || {};
    const text = (plug, value) => C.i18n.themeText(plug.translations, value);
    const rows = plugins.map((plug) => {
      const kept = given[plug.name];
      const box = h('input', { type: 'checkbox', 'data-uses-plugin': plug.name, checked: !!kept });
      const fields = plug.settings.map((field) => [field, C.pluginField(plug, field, (kept || {})[field.name])]);
      const settings = h(
        'div',
        { class: 'plugin-settings', hidden: !kept },
        fields.map(([, field]) => field.el),
        plug.ready
          ? null
          : h('p', { class: 'muted small' }, t('The plugin does not answer yet: its settings stay as they are.')),
      );
      box.addEventListener('change', () => {
        settings.hidden = !box.checked;
      });
      return {
        el: [
          h(
            'label',
            { class: 'check' },
            box,
            ' ',
            text(plug, plug.title),
            plug.description ? h('span', { class: 'muted small' }, ' – ', text(plug, plug.description)) : null,
          ),
          settings,
        ],
        value: () => {
          if (!box.checked) return null;
          const out = { ...(kept || {}) };
          for (const [field, input] of fields) {
            const value = input.value().trim();
            // a box that is not ticked is no setting, unless the plugin ticks it by default
            out[field.name] = field.type === 'boolean' && value === 'false' && field.default !== 'true' ? '' : value;
          }
          return out;
        },
        problem: () =>
          box.checked
            ? fields
                .filter(([field, input]) => field.required && !input.value().trim())
                .map(([field]) =>
                  t('The plugin {plugin} needs “{field}”.', {
                    plugin: text(plug, plug.title),
                    field: text(plug, field.label),
                  }),
                )[0] || ''
            : '',
        name: plug.name,
      };
    });
    const known = new Set(plugins.map((plug) => plug.name));
    const unknown = Object.keys(given)
      .filter((name) => !known.has(name))
      .map((name) => {
        const box = h('input', { type: 'checkbox', 'data-uses-plugin': name, checked: true });
        return {
          el: h(
            'label',
            { class: 'check' },
            box,
            ' ',
            h('code', {}, name),
            h(
              'span',
              { class: 'muted small' },
              ' – ',
              t('the server has no such plugin; its settings stay as they are'),
            ),
          ),
          value: () => (box.checked ? { ...given[name] } : null),
          problem: () => '',
          name,
        };
      });
    const all = [...rows, ...unknown];
    return {
      el: h(
        'fieldset',
        { class: 'site-ai site-plugins' },
        h('legend', {}, t('Plugins')),
        all.length
          ? all.map((row) => row.el)
          : h('p', { class: 'muted small' }, t('The configuration of the server names no plugin.')),
      ),
      value: () => {
        const out = {};
        for (const row of all) {
          const value = row.value();
          if (value) out[row.name] = value;
        }
        return out;
      },
      problem: () => all.map((row) => row.problem()).find(Boolean) || '',
    };
  }

  // Words separated by commas or spaces, without empty ones.
  const words = (text) =>
    text
      .split(/[\s,]+/)
      .map((x) => x.trim())
      .filter(Boolean);

  // The addresses of the further languages that have hosts of their own (see site/languagehosts.go): a row per further
  // language of the field languages, made again when it changes; what was typed into a row stays while its language
  // does. A language whose row stays empty is on the hosts of the site, in its folder.
  function languageHostFields(def, languages) {
    const typed = {};
    for (const [lang, address] of Object.entries(def.language_hosts || {})) {
      typed[lang] = { hosts: (address.hosts || []).join(', '), base: address.base_url || '' };
    }
    const box = h('div', { class: 'language-hosts' });
    let rows = [];
    const remember = () => {
      for (const row of rows) typed[row.lang] = { hosts: row.hosts.value, base: row.base.value };
    };
    const show = () => {
      remember();
      rows = words(languages.value)
        .slice(1)
        .map((lang) => ({
          lang,
          hosts: h('input', {
            type: 'text',
            'data-language-hosts': lang,
            value: (typed[lang] && typed[lang].hosts) || '',
            placeholder: 'example.com, www.example.com',
            'aria-label': t('Hosts of {lang}', { lang }),
            autocomplete: 'off',
            spellcheck: 'false',
            autocapitalize: 'none',
          }),
          base: h('input', {
            type: 'url',
            'data-language-base': lang,
            value: (typed[lang] && typed[lang].base) || '',
            placeholder: t('e.g. https://example.com'),
            'aria-label': t('Public address of {lang}', { lang }),
            autocomplete: 'off',
          }),
        }));
      put(
        clear(box),
        rows.length
          ? rows.map((row) => h('div', { class: 'language-host' }, h('code', {}, row.lang), row.hosts, row.base))
          : h('p', { class: 'muted small' }, t('The site has no further language.')),
      );
    };
    languages.addEventListener('input', show);
    show();
    return {
      el: h(
        'fieldset',
        { class: 'site-language-hosts' },
        h('legend', {}, t('Addresses of the languages')),
        h(
          'p',
          { class: 'muted small' },
          t(
            'A further language may have hosts of its own, e.g. example.com beside example.de: its pages stay in its folder and are there without it (example.com/about shows /en/about). It needs its hosts and its public address, and the site its own. Empty: the language is on the hosts of the site, in its folder.',
          ),
        ),
        box,
      ),
      value: () => {
        const out = {};
        for (const row of rows) {
          const hosts = words(row.hosts.value);
          const base = row.base.value.trim();
          if (hosts.length || base) out[row.lang] = { hosts, base_url: base };
        }
        return out;
      },
    };
  }

  // The fallbacks of the languages (see site/fallbacks.go): a row per language of the field languages, made again when
  // it changes, with the languages it falls back to in order; what was typed into a row stays while its language does.
  // A language whose row stays empty shows only what it has.
  function languageFallbackFields(def, languages) {
    const typed = {};
    for (const [lang, chain] of Object.entries(def.fallbacks || {})) typed[lang] = (chain || []).join(', ');
    const box = h('div', { class: 'language-fallbacks' });
    let rows = [];
    const show = () => {
      for (const row of rows) typed[row.lang] = row.input.value;
      const codes = words(languages.value);
      rows = (codes.length > 1 ? codes : []).map((lang) => ({
        lang,
        input: h('input', {
          type: 'text',
          'data-language-fallback': lang,
          value: typed[lang] || '',
          placeholder: codes.filter((code) => code !== lang).join(', '),
          'aria-label': t('Fallbacks of {lang}', { lang }),
          autocomplete: 'off',
          spellcheck: 'false',
          autocapitalize: 'none',
        }),
      }));
      put(
        clear(box),
        rows.length
          ? rows.map((row) => h('div', { class: 'language-fallback' }, h('code', {}, row.lang), row.input))
          : h('p', { class: 'muted small' }, t('The site has no further language.')),
      );
    };
    languages.addEventListener('input', show);
    show();
    return {
      el: h(
        'fieldset',
        { class: 'site-language-fallbacks' },
        h('legend', {}, t('Fallbacks of the languages')),
        h(
          'p',
          { class: 'muted small' },
          t(
            'What a language lacks comes from these languages, in order, codes separated by commas: a page shows a field it has no value of as the next version that has one, and a list shows the pages that have no version in the language in the first of these that has one. Empty: the language shows only what it has.',
          ),
        ),
        box,
      ),
      value: () => {
        const out = {};
        for (const row of rows) {
          const chain = words(row.input.value);
          if (chain.length) out[row.lang] = chain;
        }
        return out;
      },
    };
  }

  // The fields of a site, shared by the dialogs to create and to change one. hosts: one per line. plugins: those of the
  // server (null: it has none).
  function siteFields(def, themes, plugins) {
    const title = h('input', {
      type: 'text',
      'data-field': 'title',
      value: def.title || '',
      'aria-label': t('Title'),
    });
    const hosts = h(
      'textarea',
      {
        rows: 3,
        'data-field': 'hosts',
        'aria-label': t('Addresses (hosts)'),
        spellcheck: 'false',
        autocapitalize: 'none',
      },
      (def.hosts || []).join('\n'),
    );
    const zoneList = h(
      'datalist',
      { id: 'site-zones' },
      ZONES.map((zone) => h('option', { value: zone })),
    );
    const timezone = h('input', {
      type: 'text',
      'data-field': 'timezone',
      list: 'site-zones',
      value: def.timezone || '',
      placeholder: 'Europe/Berlin',
      'aria-label': t('Time zone'),
      autocomplete: 'off',
    });
    const languages = h('input', {
      type: 'text',
      'data-field': 'languages',
      value: (def.languages || []).join(', '),
      placeholder: 'en, de',
      'aria-label': t('Languages'),
      autocomplete: 'off',
      spellcheck: 'false',
      autocapitalize: 'none',
    });
    // the folders whose pages should be in every language: the hints name those that lack a version
    const expected = h('input', {
      type: 'text',
      'data-field': 'expect_translations',
      value: (def.expect_translations || []).join(', '),
      placeholder: '/, /events',
      'aria-label': t('Expected translations'),
      autocomplete: 'off',
      spellcheck: 'false',
      autocapitalize: 'none',
    });
    const baseURL = h('input', {
      type: 'url',
      'data-field': 'base_url',
      value: def.base_url || '',
      'aria-label': t('Public address'),
      autocomplete: 'off',
    });
    const functions = functionsField(def);
    const quota = h('input', {
      type: 'text',
      'data-field': 'quota',
      value: def.quota || '',
      placeholder: t('e.g. 5GB'),
      'aria-label': t('Storage for media'),
      autocomplete: 'off',
    });
    // what the check of accessibility does for the site: it tells, or errors in the content hold up publishing
    const accessibility = h(
      'select',
      { 'data-field': 'accessibility', 'aria-label': t('Accessibility') },
      [
        ['', t('The check tells what it finds')],
        ['required', t('Errors in the content hold up publishing')],
      ].map(([value, label]) => h('option', { value, selected: (def.accessibility || '') === value }, label)),
    );
    // what the texts and images of the site may go to the AI service for (see ai.js)
    const aiFunctions = [
      ['translate', t('Pre-translate'), t('the texts of a page, into a draft of its translation')],
      ['write', t('Write and revise texts'), t('in the fields of the form')],
      ['describe', t('Suggest image descriptions'), t('the service looks at the image')],
      ['focus', t('Suggest focal points'), t('the service looks at the image')],
      [
        'help',
        t('Help assistant knows the site'),
        t('its types, folders and the texts of its pages go along with a question'),
      ],
      [
        'create',
        t('Help assistant creates pages'),
        t('when an editor tells it to: it proposes the page, the editor creates it'),
      ],
      [
        'tools',
        t('Help assistant works with the tools'),
        t('of the MCP server: it reads and changes pages, each change once the editor allows it'),
      ],
      ['channels', t('Help with the channels'), t('suggests values of their fields, writes the texts of their sheets')],
      [
        'comments',
        t('Check the comments'),
        t('of the visitors: whether each fits, breaks the house rules or is spam (see Comments)'),
      ],
    ].map(([name, label, hint]) => [
      name,
      h('input', { type: 'checkbox', 'data-ai': name, checked: (def.ai || []).includes(name) }),
      label,
      hint,
    ]);
    // how visitors get an account of the site (see view-visitors.js)
    const registration = h(
      'select',
      { 'data-field': 'registration', 'aria-label': t('Visitor accounts') },
      [
        ['', t('Only by invitation')],
        ['approval', t('Visitors register, a publisher approves')],
        ['open', t('Visitors register and sign in at once')],
      ].map(([value, label]) => h('option', { value, selected: (def.registration || '') === value }, label)),
    );
    const notify = h('input', {
      type: 'text',
      'data-field': 'registration_notify',
      value: (def.registration_notify || []).join(', '),
      placeholder: 'office@example.org',
      'aria-label': t('Tell of a registration'),
      autocomplete: 'off',
      spellcheck: 'false',
      autocapitalize: 'none',
    });
    const comments = commentFields(def.comments);
    // the services of the configuration visitors may sign in through on the site besides their password, and those
    // its definition names that the configuration no longer has
    const offered = (C.state.me && C.state.me.visitor_services) || [];
    const services = [
      ...offered,
      ...(def.sign_in || []).filter((name) => !offered.some((s) => s.name === name)).map((name) => ({ name })),
    ].map((service) => [
      service.name,
      h('input', {
        type: 'checkbox',
        'data-sign-in': service.name,
        checked: (def.sign_in || []).includes(service.name),
      }),
      service.title || service.name + ' ' + t('(not configured)'),
    ]);
    const people = sitePeople(def);
    const uses = pluginFields(def, plugins);
    const languageHosts = languageHostFields(def, languages);
    const fallbacks = languageFallbackFields(def, languages);
    const isDefault = h('input', { type: 'checkbox', 'data-field': 'default', checked: !!def.default });
    const disabled = h('input', { type: 'checkbox', 'data-field': 'disabled', checked: !!def.disabled });
    const blockAI = h('input', {
      type: 'checkbox',
      'data-field': 'block_ai_crawlers',
      checked: !!def.block_ai_crawlers,
    });
    const theme = themes
      ? h(
          'select',
          { 'data-field': 'theme', 'aria-label': t('Theme') },
          themes.map((th) =>
            h(
              'option',
              { value: th.builtin ? '' : th.name },
              (th.title || th.name) + (th.builtin ? ' ' + t('(built-in)') : ''),
            ),
          ),
        )
      : null;
    return {
      title,
      head: [
        h('label', { class: 'stack' }, t('Title'), title),
        h(
          'p',
          { class: 'muted small' },
          t(
            'What the site is called: in the editorial UI, and at the top of its pages unless the settings of its theme name it otherwise. Empty: its name.',
          ),
        ),
      ],
      el: [
        people.el,
        h('label', { class: 'stack' }, t('Addresses (hosts)'), hosts),
        h(
          'p',
          { class: 'muted small' },
          t(
            'One per line, without a port: e.g. shop.example.org, or *.example.org for all its subdomains. Requests for these hosts show this site.',
          ),
        ),
        h('label', { class: 'stack' }, t('Time zone'), timezone, zoneList),
        h('p', { class: 'muted small' }, t('Times without an offset in the pages are read in it. Empty: UTC.')),
        h('label', { class: 'stack' }, t('Languages'), languages),
        h(
          'p',
          { class: 'muted small' },
          t(
            'Codes separated by commas, e.g. de, en. The pages of the first language lie in the root of the site, those of every further one in a folder named by its code (/en). Empty: en.',
          ),
        ),
        h('label', { class: 'stack' }, t('Expected translations'), expected),
        h(
          'p',
          { class: 'muted small' },
          t(
            'Folders of the first language whose pages should be in every further language, separated by commas; / for every page. The hints in the tasks name the pages there that lack a version. Empty: none.',
          ),
        ),
        fallbacks.el,
        h('label', { class: 'stack' }, t('Public address (optional)'), baseURL),
        h(
          'p',
          { class: 'muted small' },
          t(
            'For example https://example.org. Only with it do calendars and structured data contain absolute addresses.',
          ),
        ),
        languageHosts.el,
        h('label', { class: 'stack' }, t('Path of the functions (optional)'), functions.input),
        h(
          'p',
          { class: 'muted small' },
          t(
            'Where the live server has the accounts, subscriptions, statistics and feeds of the site on its addresses, such as /-/account/. No page can lie there. Empty: /-/.',
          ),
        ),
        theme ? h('label', { class: 'stack' }, t('Theme'), theme) : null,
        h('label', { class: 'stack' }, t('Storage for media (optional)'), quota),
        h(
          'p',
          { class: 'muted small' },
          t('How much its images, PDFs and videos may take together, e.g. 500MB or 5GB. Empty: as configured.'),
        ),
        h('label', { class: 'stack' }, t('Accessibility'), accessibility),
        h(
          'p',
          { class: 'muted small' },
          t(
            'The check shows editors what keeps people with disabilities out of a page. Required: a change of a page with an error in its content, such as an image without a description, is not published; warnings and what the theme writes never hold it up.',
          ),
        ),
        h(
          'fieldset',
          { class: 'site-ai' },
          h('legend', {}, t('AI assistance')),
          h(
            'p',
            { class: 'muted small' },
            C.state.me && C.state.me.ai
              ? t('For what is ticked, texts and images of the site go to the AI service of the server ({model}).', {
                  // the models of the plugins, where a function has a plugin of its own (ai.functions)
                  model: (C.state.me.ai.models || [C.state.me.ai.model]).join(', '),
                })
              : t('The server has no AI service: what is ticked takes effect once its configuration names one.'),
          ),
          aiFunctions.map(([, input, label, hint]) =>
            h('label', { class: 'check' }, input, ' ', label, h('span', { class: 'muted small' }, ' – ', hint)),
          ),
        ),
        h(
          'fieldset',
          { class: 'site-ai' },
          h('legend', {}, t('Visitor accounts')),
          C.state.me && C.state.me.visitors
            ? null
            : h(
                'p',
                { class: 'muted small' },
                t(
                  'The server has no visitor accounts: this takes effect once its configuration names a directory for them.',
                ),
              ),
          h('label', { class: 'stack' }, t('How visitors get an account'), registration),
          h(
            'p',
            { class: 'muted small' },
            t(
              'Registering needs the public address: the e-mail with which visitors confirm their address links to it. An account that registered sees what is open to everybody signed in; roles come from a publisher.',
            ),
          ),
          h('label', { class: 'stack' }, t('Tell of a registration (optional)'), notify),
          h(
            'p',
            { class: 'muted small' },
            t('E-mail addresses, separated by commas: they hear of every new account, or of every one that waits.'),
          ),
          services.length
            ? [
                h('p', { class: 'small' }, t('Visitors also sign in with')),
                services.map(([, input, label]) => h('label', { class: 'check' }, input, ' ', label)),
                h(
                  'p',
                  { class: 'muted small' },
                  t(
                    'A service signs in the account of the address it confirms, and makes a new one where visitors register. Each address of the site has to be known to the service as a redirect URI: https://<host>{prefix}account/auth/<name>/callback.',
                    { prefix: functions.path },
                  ),
                ),
              ]
            : null,
        ),
        comments.el,
        uses.el,
        h(
          'label',
          { class: 'check' },
          isDefault,
          ' ',
          t('Default site'),
          h(
            'span',
            { class: 'muted small' },
            ' – ',
            t('shown for every host that no site has; only one site can be it'),
          ),
        ),
        h(
          'label',
          { class: 'check' },
          disabled,
          ' ',
          t('Off the net'),
          h(
            'span',
            { class: 'muted small' },
            ' – ',
            t('the live server answers its addresses with “not found”; nothing is deleted'),
          ),
        ),
        h(
          'label',
          { class: 'check' },
          blockAI,
          ' ',
          t('Keep the crawlers of AI models out'),
          h(
            'span',
            { class: 'muted small' },
            ' – ',
            t(
              'its robots.txt asks the crawlers that collect texts and images for training AI models to read nothing; search engines read on',
            ),
          ),
        ),
      ],
      value: () => ({
        title: title.value.trim(),
        ...people.value(),
        hosts: words(hosts.value),
        timezone: timezone.value.trim(),
        languages: words(languages.value),
        expect_translations: words(expected.value),
        base_url: baseURL.value.trim(),
        functions_prefix: functions.input.value.trim(),
        language_hosts: languageHosts.value(),
        fallbacks: fallbacks.value(),
        default: isDefault.checked,
        disabled: disabled.checked,
        block_ai_crawlers: blockAI.checked,
        quota: quota.value.trim(),
        accessibility: accessibility.value,
        ai: aiFunctions.filter(([, input]) => input.checked).map(([name]) => name),
        registration: registration.value,
        sign_in: services.filter(([, input]) => input.checked).map(([name]) => name),
        registration_notify: words(notify.value),
        comments: comments.value(aiFunctions.some(([name, input]) => name === 'comments' && input.checked)),
        theme: theme ? theme.value : undefined,
        plugins: uses.value(),
      }),
      problem: uses.problem,
    };
  }

  // The comments of the visitors below the pages of the site (see view-comments.js): the page types that take them,
  // none switching them off, who may write, how they are moderated, what the check of the AI service does (where the
  // site has it check them, among its functions above), after how many days they end, who hears of those that wait
  // besides the people who moderate, and the house rules in the form.
  function commentFields(defined) {
    const settings = defined || {};
    const field = (name, attrs) =>
      h('input', {
        type: 'text',
        'data-comments': name,
        autocomplete: 'off',
        spellcheck: 'false',
        autocapitalize: 'none',
        ...attrs,
      });
    const choice = (name, current, options) =>
      h(
        'select',
        { 'data-comments': name },
        options.map(([value, label]) => h('option', { value, selected: (current || options[0][0]) === value }, label)),
      );
    const types = field('types', { value: (settings.types || []).join(', '), placeholder: 'article' });
    const who = choice('who', settings.who, [
      ['guests', t('Visitors with an account, and guests who confirm their address')],
      ['accounts', t('Only visitors signed in')],
    ]);
    const moderation = choice('moderation', settings.moderation, [
      ['all', t('Every comment waits for a moderator')],
      ['first', t('The first comment of a writer waits, later ones show at once')],
      ['none', t('Every comment shows at once')],
    ]);
    const check = choice('check', settings.check, [
      ['hint', t('It refuses spam; the rest goes on as the moderation says, with its answer beside it')],
      ['decide', t('Besides, it shows what fits and takes back what breaks the rules')],
    ]);
    const closeAfter = h('input', {
      type: 'number',
      min: 0,
      max: 3650,
      'data-comments': 'close_after',
      value: settings.close_after || 0,
    });
    const notify = field('notify', { value: (settings.notify || []).join(', '), placeholder: 'office@example.org' });
    const rules = h('textarea', { 'data-comments': 'rules', rows: 3, maxlength: 2000 }, settings.rules || '');
    const el = h(
      'fieldset',
      { class: 'site-ai' },
      h('legend', {}, t('Comments')),
      C.state.me && C.state.me.visitors
        ? null
        : h(
            'p',
            { class: 'muted small' },
            t(
              'The server has no visitor accounts: comments take effect once its configuration names a directory for them.',
            ),
          ),
      h('label', { class: 'stack' }, t('Page types that take comments'), types),
      h(
        'p',
        { class: 'muted small' },
        t(
          'Separated by commas, such as article, event. None: the site takes no comments. A page closes or switches off its own in its metadata. Comments need the public address.',
        ),
      ),
      h('label', { class: 'stack' }, t('Who may write'), who),
      h('label', { class: 'stack' }, t('Moderation'), moderation),
      h('label', { class: 'stack' }, t('Check by the AI service'), check),
      h(
        'p',
        { class: 'muted small' },
        t(
          'Where the site has the AI service check the comments (above). A comment is the input of the model: with the second, a clever text may show until a moderator or the reports of the visitors take it back.',
        ),
      ),
      h('label', { class: 'stack' }, t('Close after days (0: never)'), closeAfter),
      h(
        'p',
        { class: 'muted small' },
        t('Counted from the date of the page: then the comments still show, and no new one is taken.'),
      ),
      h('label', { class: 'stack' }, t('Tell of comments that wait (optional)'), notify),
      h(
        'p',
        { class: 'muted small' },
        t('E-mail addresses, separated by commas, besides the people who moderate the comments of the site.'),
      ),
      h('label', { class: 'stack' }, t('House rules (optional)'), rules),
    );
    // checked: the site has the AI service check its comments, which the check needs
    const value = (checked) => ({
      types: words(types.value),
      who: who.value,
      moderation: moderation.value,
      check: checked ? check.value : '',
      close_after: Number(closeAfter.value) || 0,
      notify: words(notify.value),
      rules: rules.value.trim(),
    });
    return { el, value };
  }

  // The field of the path below which the live server has the accounts, subscriptions, statistics and feeds on the
  // hosts of the site, and the path it has now.
  function functionsField(def) {
    const prefix = def.functions_prefix || '';
    const input = h('input', {
      type: 'text',
      'data-field': 'functions_prefix',
      value: prefix,
      placeholder: '/-/',
      'aria-label': t('Path of the functions'),
      autocomplete: 'off',
      spellcheck: 'false',
      autocapitalize: 'none',
    });
    return { input, path: prefix || '/-/' };
  }

  // The message of a refused change, with the further problems below it.
  function showError(box, e) {
    if (!(e instanceof api.ApiError)) throw e;
    const more = ((e.data && e.data.site_problems) || []).slice(1).map((p) => h('li', {}, api.message(p)));
    put(clear(box), h('p', {}, e.message), more.length ? h('ul', { class: 'problems' }, more) : null);
    box.hidden = false;
  }

  // An address that may wrap only after its dots (a narrow column would otherwise break it anywhere).
  const address = (text) =>
    h(
      'code',
      {},
      text.split('.').flatMap((part, i) => (i ? [h('wbr'), '.' + part] : [part])),
    );

  // What lies in the folder of a site, in a sentence.
  function contentSentence(content) {
    return (
      [
        tn(content.total_files, '{n} file', '{n} files'),
        tn(content.pages, '{n} page', '{n} pages'),
        tn(content.media, '{n} media file', '{n} media files'),
      ].join(', ') + (content.drafts ? ' · ' + tn(content.drafts, '{n} draft', '{n} drafts') : '')
    );
  }

  async function sitesView(root) {
    const content = h('div', {});
    const admin = !!state.me.admin;
    root.append(
      h(
        'div',
        { class: 'page-head' },
        h('h1', {}, t('Sites')),
        admin
          ? h(
              'button',
              { type: 'button', class: 'btn primary', 'data-act': 'new-site', onclick: () => createDialog() },
              icon('add'),
              t('New site'),
            )
          : null,
      ),
      content,
    );

    // After a change: the sites of the whole UI (the selector in the top bar), then this view. A dialog closes only
    // after it, so that nothing is opened again from a row that is out of date.
    async function changed(message) {
      if (message) ui.toast(message, 'success');
      await C.reloadSites();
      await draw();
    }

    // The people of a site: its managers (the administrators name them) and its editors (its managers too). While
    // neither names anybody, every editor works in the site.
    async function peopleDialog(name) {
      let people;
      try {
        people = await api.sitePeople(name);
      } catch (e) {
        ui.reportError(e, t('Loading the people of the site'));
        return;
      }
      const known = state.sites.find((s) => s.name === name);
      const fields = sitePeople(people, people.may_change_managers);
      const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
      ui.modal({
        title: t('People of “{name}”', { name: known ? siteLabel(known) : name }),
        wide: true,
        content: [fields.el, msg],
        actions: [
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: t('Save'),
            kind: 'primary',
            onClick: async (close) => {
              msg.hidden = true;
              try {
                await api.saveSitePeople(name, { ...fields.value(), version: people.version });
                await changed(t('Saved.'));
                close();
              } catch (e) {
                showError(msg, e);
              }
            },
          },
        ],
      });
    }

    // The plugins of the server, for the fields of the sites; null where it has none (or they cannot be loaded: the
    // definitions keep theirs).
    let pluginList;
    async function serverPlugins() {
      if (!state.me.plugins) return null;
      if (pluginList) return pluginList;
      try {
        pluginList = (await api.plugins()).plugins;
      } catch (e) {
        ui.reportError(e, t('Loading the plugins'));
        return null;
      }
      return pluginList;
    }

    // What is missing before the site can be saved (a setting a plugin needs), shown in the box; true if anything is.
    function refused(box, fields) {
      const problem = fields.problem();
      if (!problem) return false;
      clear(box).append(problem);
      box.hidden = false;
      return true;
    }

    async function createDialog() {
      let themes;
      try {
        themes = await api.themes();
      } catch (e) {
        ui.reportError(e, t('Loading the themes'));
        return;
      }
      const name = h('input', {
        type: 'text',
        'data-field': 'name',
        autocomplete: 'off',
        autocapitalize: 'none',
        spellcheck: 'false',
        'aria-label': t('Name'),
      });
      // The first site is the default one: it answers every address, the one a platform gave the installation too.
      const fields = siteFields(
        { timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || '', default: !(state.sites || []).length },
        themes,
        await serverPlugins(),
      );
      const title = fields.title;
      title.addEventListener('input', () => {
        if (!name.dataset.touched)
          name.value = slug(title.value)
            .replace(/[./]+/g, '-')
            .replace(/-+/g, '-')
            .replace(/^[-_]+|-+$/g, '')
            .slice(0, 63);
      });
      name.addEventListener('input', () => {
        name.dataset.touched = name.value ? '1' : '';
      });
      const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
      const dlg = ui.modal({
        title: t('New site'),
        wide: true,
        content: [
          fields.head,
          h('label', { class: 'stack' }, t('Name'), name),
          h(
            'p',
            { class: 'muted small' },
            t(
              'Lower-case letters, digits, - and _. The content lies in the folder /sites/<name>; a folder that holds content already becomes the content of the site, else it gets a home page with the title.',
            ),
          ),
          fields.el,
          msg,
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: t('Create'),
            kind: 'primary',
            onClick: async (close) => {
              msg.hidden = true;
              if (refused(msg, fields)) return;
              try {
                const created = await api.createSite({ name: name.value.trim(), ...fields.value() });
                await changed(
                  created.adopted
                    ? t('Site “{name}” created with the content that was in {folder} already.', {
                        name: created.site.name,
                        folder: created.site.root,
                      })
                    : t('Site “{name}” created, with a home page.', { name: created.site.name }),
                );
                close();
              } catch (e) {
                showError(msg, e);
              }
            },
          },
        ],
      });
      title.focus();
      return dlg;
    }

    async function editDialog(site) {
      const fields = siteFields(site.definition, null, await serverPlugins());
      const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
      ui.modal({
        title: t('Edit site “{name}”', { name: site.name }),
        wide: true,
        content: [
          fields.head,
          fields.el,
          h('p', { class: 'muted small' }, t('The change applies here at once and goes live with the next publish.')),
          msg,
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: t('Save'),
            kind: 'primary',
            onClick: async (close) => {
              msg.hidden = true;
              if (refused(msg, fields)) return;
              try {
                const { theme, ...definition } = fields.value();
                await api.updateSite(site.name, { ...definition, version: site.version });
                await changed(t('Saved.'));
                close();
              } catch (e) {
                showError(msg, e);
              }
            },
          },
        ],
      });
    }

    async function setDisabled(site, disabled) {
      if (
        disabled &&
        !(await ui.confirmDialog({
          title: t('Take “{name}” off the net?', { name: site.name }),
          message: t(
            'After the next publish the live server answers the addresses of the site with “not found”. Its content stays, and the editorial server still shows it.',
          ),
          confirmLabel: t('Take off the net'),
          danger: true,
        }))
      )
        return;
      try {
        await api.updateSite(site.name, { ...site.definition, disabled, version: site.version });
        await changed(
          disabled
            ? t('“{name}” is off the net after the next publish.', { name: site.name })
            : t('“{name}” is back on the net after the next publish.', { name: site.name }),
        );
      } catch (e) {
        if (!(e instanceof api.ApiError)) throw e;
        ui.toast(e.message, 'error');
      }
    }

    function renameDialog(site) {
      const name = h('input', {
        type: 'text',
        'data-field': 'name',
        value: site.name,
        autocomplete: 'off',
        autocapitalize: 'none',
        spellcheck: 'false',
        'aria-label': t('New name'),
      });
      const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
      const plan = h('div', { class: 'rename-plan' });
      let checked = null; // the name the plan was made for
      const dlg = ui.modal({
        title: t('Rename site “{name}”', { name: site.name }),
        wide: true,
        content: [h('label', { class: 'stack' }, t('New name'), name), plan, msg],
        actions: [],
      });
      const check = async () => {
        msg.hidden = true;
        try {
          const dryRun = await api.renameSite(site.name, name.value.trim(), true);
          checked = dryRun.to;
          put(
            clear(plan),
            dryRun.moves_folder
              ? h(
                  'p',
                  {},
                  tf('The folder {from} becomes {to}: {content}. References inside the site stay valid.', {
                    from: h('code', {}, dryRun.root),
                    to: h('code', {}, dryRun.new_root),
                    content: contentSentence(dryRun.content),
                  }),
                )
              : h('p', {}, tf('The content stays in {folder}.', { folder: h('code', {}, dryRun.root) })),
            h(
              'p',
              { class: 'muted small' },
              t('Live keeps the old name until you publish both sites, the old and the new one (under “Changes”).'),
            ),
          );
          setActions();
        } catch (e) {
          checked = null;
          clear(plan);
          showError(msg, e);
          setActions();
        }
      };
      const setActions = () =>
        dlg.setActions([
          { label: t('Cancel'), onClick: (close) => close() },
          checked && checked === name.value.trim()
            ? {
                label: t('Rename'),
                kind: 'primary',
                onClick: async (close) => {
                  try {
                    await api.renameSite(site.name, checked, false);
                    await changed(t('“{from}” is now “{to}”.', { from: site.name, to: checked }));
                    close();
                  } catch (e) {
                    showError(msg, e);
                  }
                },
              }
            : { label: t('Check'), kind: 'primary', onClick: check },
        ]);
      name.addEventListener('input', setActions);
      name.addEventListener('keydown', (e) => {
        if (e.key === 'Enter') {
          e.preventDefault();
          check();
        }
      });
      setActions();
      name.select();
    }

    async function deleteDialog(site) {
      const broken = !site.definition;
      let plan;
      try {
        plan = await api.deleteSite(site.name, { dry_run: true, keep_content: broken });
      } catch (e) {
        ui.reportError(e, t('Delete site'));
        return;
      }
      const keep = h('input', { type: 'checkbox', 'data-field': 'keep_content', checked: broken, disabled: broken });
      const blocked = plan.blocked || [];
      // Where the site goes: into the trash, from where it comes back with its content, unless its content is too
      // large for it (the definition alone always fits); what is live stays live until the next publish anyway.
      const tooLarge = h(
        'div',
        { class: 'restore-block', 'data-kind': 'too-large' },
        h('strong', {}, t('Too large for the trash:')),
        ' ',
        t('once deleted, what is not live yet is gone for good.'),
      );
      const note = h('p', { class: 'muted small' });
      const showWhereItGoes = () => {
        tooLarge.hidden = !plan.too_large_for_trash || keep.checked;
        const trashed = C.trash.note() !== '' && tooLarge.hidden;
        const live = site.live === 'same' || site.live === 'changed';
        note.textContent = [
          live ? t('Live keeps the site until the next publish; a release brings it back (Releases → Files).') : '',
          !live && !trashed ? t('Nothing of it is live yet: what no release holds cannot be brought back.') : '',
          trashed ? C.trash.note().trim() : '',
        ]
          .filter(Boolean)
          .join(' ');
      };
      const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
      const dlg = ui.modal({
        title: t('Delete site “{name}”', { name: site.name }),
        wide: true,
        content: [
          plan.content
            ? h(
                'p',
                {},
                tf('Deletes the definition of the site and its folder {folder} with everything in it: {content}.', {
                  folder: h('code', {}, plan.root),
                  content: contentSentence(plan.content),
                }),
              )
            : h('p', {}, t('Deletes the definition of the site.')),
          blocked.length
            ? h(
                'ul',
                { class: 'problems' },
                blocked.map((b) => h('li', {}, api.message(b))),
              )
            : null,
          h('label', { class: 'check' }, keep, ' ', t('Keep the folder and its content (only the site goes)')),
          tooLarge,
          note,
          msg,
        ],
        actions: [],
      });
      const setActions = () =>
        dlg.setActions([
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: t('Delete'),
            kind: 'danger',
            disabled: blocked.length > 0 && !keep.checked,
            onClick: async (close) => {
              try {
                const res = await api.deleteSite(site.name, { keep_content: keep.checked });
                C.trash.deleted(res, t('Site “{name}” deleted.', { name: site.name }), siteLabel(site));
                await changed();
                close();
              } catch (e) {
                showError(msg, e);
              }
            },
          },
        ]);
      keep.addEventListener('change', () => {
        setActions();
        showWhereItGoes();
      });
      setActions();
      showWhereItGoes();
    }

    // The row of a site: its name and state, what its definition says (addresses, time zone, public address), its
    // theme, and the menu of what can be done with it.
    function row(site) {
      const def = site.definition;
      const gone = site.live === 'deleted';
      const menuItems = gone ? [] : siteMenu(site);
      const none = (text) => h('span', { class: 'muted' }, text);
      return h(
        'tr',
        { 'data-site': site.name, class: [(gone || (def && def.disabled)) && 'dim'] },
        nameCell(site),
        h(
          'td',
          {},
          def && def.hosts && def.hosts.length
            ? def.hosts.map((host) => h('div', {}, address(host)))
            : none(def && def.default ? t('every host') : '–'),
          languageRows(def, (lang) => lang.hosts || []),
        ),
        h('td', {}, (def && def.timezone) || none('UTC')),
        h(
          'td',
          {},
          def && def.base_url ? address(def.base_url) : none('–'),
          languageRows(def, (lang) => (lang.base_url ? [lang.base_url] : [])),
        ),
        h('td', {}, site.theme || none('–')),
        h(
          'td',
          { class: 'actions' },
          menuItems.length ? ui.menu(t('More'), menuItems, { id: 'site-' + site.name }) : null,
        ),
      );
    }

    // the addresses of the languages with hosts of their own (see languageHostFields), each with its code
    function languageRows(def, of) {
      return Object.entries((def && def.language_hosts) || {})
        .sort(([a], [b]) => a.localeCompare(b))
        .flatMap(([lang, own]) =>
          of(own).map((text) => h('div', {}, h('span', { class: 'muted small' }, lang + ' '), address(text))),
        );
    }

    // the name of a site with its chips (default, off the net, live state), its folder and its problems
    function nameCell(site) {
      const def = site.definition || {};
      const gone = site.live === 'deleted';
      const live = LIVE[site.live];
      const chips = [
        def.default ? h('span', { class: 'chip ok' }, t('Default site')) : null,
        anybody(def.managers) || anybody(def.editors)
          ? h('span', { class: 'chip', 'data-info': 'own-people' }, t('own people'))
          : null,
        def.disabled ? h('span', { class: 'chip deleted' }, t('off the net')) : null,
        live ? h('span', { class: ['chip', live[0]] }, live[1]) : null,
      ];
      return h(
        'td',
        {},
        h('strong', {}, def.title || site.name),
        def.title ? h('span', { class: 'muted' }, ' (', site.name, ')') : null,
        ' ',
        chips,
        h(
          'div',
          { class: 'muted small' },
          h('code', {}, site.root),
          site.root_exists || gone ? null : [' ', t('(the folder does not exist yet)')],
        ),
        site.problems.map((p) => h('div', { class: 'error-msg small' }, api.message(p))),
        (site.missing_packs || []).length
          ? h(
              'div',
              { class: 'small', 'data-info': 'packs' },
              icon('translate'),
              ' ',
              t('No language pack for {languages}: visitors see the texts of Camus there in English.', {
                languages: site.missing_packs.map(C.i18n.languageName).join(', '),
              }),
              ' ',
              h('a', { href: '#/extensions' }, t('To the languages')),
            )
          : null,
      );
    }

    // What can be done with a site. Without a definition that can be read, only deleting is; without its folder,
    // nothing that shows its content.
    function siteMenu(site) {
      const def = site.definition;
      const noContent = !def || !site.root_exists;
      const go = (hash) => () => {
        location.hash = hash;
      };
      const onNet =
        def && def.disabled
          ? { id: 'enable', label: t('Put back on the net'), icon: 'public', onClick: () => setDisabled(site, false) }
          : {
              id: 'disable',
              label: t('Take off the net …'),
              icon: 'public',
              disabled: !def,
              onClick: () => setDisabled(site, true),
            };
      return [
        { id: 'edit', label: t('Edit …'), icon: 'edit', disabled: !def, onClick: () => editDialog(site) },
        { id: 'people', label: t('People …'), icon: 'people', disabled: !def, onClick: () => peopleDialog(site.name) },
        {
          id: 'settings',
          label: t('Theme and settings'),
          icon: 'settings',
          disabled: noContent,
          onClick: go('#/edit' + site.root + '/_site.yaml'),
        },
        {
          id: 'content',
          label: t('Content'),
          icon: 'article',
          disabled: noContent,
          onClick: go('#/content/' + encodeURIComponent(site.name)),
        },
        { id: 'export', label: t('Export'), icon: 'upload', disabled: noContent, onClick: () => C.siteExport(site) },
        {
          id: 'import',
          label: t('Import …'),
          icon: 'download',
          disabled: noContent,
          onClick: () => C.siteImport(site, changed),
        },
        {
          id: 'preview',
          label: t('Preview'),
          icon: 'visibility',
          disabled: noContent,
          onClick: () => window.open(api.previewURL(site.name, '/'), '_blank', 'noopener'),
        },
        onNet,
        {
          id: 'rename',
          label: t('Rename …'),
          icon: 'arrow-forward',
          disabled: !def,
          onClick: () => renameDialog(site),
        },
        { id: 'delete', label: t('Delete …'), icon: 'delete', onClick: () => deleteDialog(site) },
      ];
    }

    // The sites, drawn again after every change. The table stays while they load again (only the first draw says
    // "Loading …"), so it neither flashes nor leaves a moment without the rows; a draw that a later one overtook is
    // dropped.
    let latestDraw = 0;
    async function draw() {
      if (!admin) {
        drawManaged();
        return;
      }
      const thisDraw = ++latestDraw;
      if (!content.querySelector('[data-card=site-store]'))
        clear(content).append(h('p', { class: 'muted' }, t('Loading …')));
      let store;
      try {
        store = await api.siteStore();
      } catch (e) {
        if (thisDraw !== latestDraw) return;
        clear(content);
        ui.reportError(e, t('Loading the sites'));
        return;
      }
      if (thisDraw !== latestDraw) return;
      clear(content);
      content.append(
        h(
          'section',
          { class: 'card', 'data-card': 'site-store' },
          store.sites.length
            ? h(
                'table',
                { class: 'table sites' },
                h(
                  'thead',
                  {},
                  h(
                    'tr',
                    {},
                    [t('Site'), t('Addresses'), t('Time zone'), t('Public address'), t('Theme'), ''].map((label) =>
                      h('th', {}, label),
                    ),
                  ),
                ),
                h('tbody', {}, store.sites.map(row)),
              )
            : h(
                'div',
                { class: 'empty' },
                h('p', {}, t('There is no site yet.')),
                h(
                  'p',
                  {},
                  h(
                    'button',
                    { type: 'button', class: 'btn primary', onclick: () => createDialog() },
                    t('Create the first site'),
                  ),
                ),
              ),
          h(
            'footer',
            {},
            h(
              'p',
              { class: 'muted small' },
              tf(
                'A change applies here at once and goes live with the next publish (under “Changes”, together with the content of the site). The sites are files in {store}, one per site: an operator or a script may write them as well.',
                { store: h('code', {}, '/site-store') },
              ),
            ),
          ),
        ),
      );
    }
    // The sites a manager names the editors of: those they manage (see GET /sites, may_change_people).
    function drawManaged() {
      const managed = state.sites.filter((s) => s.may_change_people);
      clear(content).append(
        h(
          'section',
          { class: 'card', 'data-card': 'managed-sites' },
          managed.length
            ? h(
                'table',
                { class: 'table sites' },
                h('thead', {}, h('tr', {}, h('th', {}, t('Site')), h('th', {}, ''))),
                h(
                  'tbody',
                  {},
                  managed.map((managedSite) =>
                    h(
                      'tr',
                      { 'data-site': managedSite.name },
                      h(
                        'td',
                        {},
                        h('strong', {}, siteLabel(managedSite)),
                        managedSite.title ? h('span', { class: 'muted' }, ' (', managedSite.name, ')') : null,
                      ),
                      h(
                        'td',
                        { class: 'actions' },
                        h(
                          'button',
                          {
                            type: 'button',
                            class: 'btn',
                            'data-act': 'people',
                            onclick: () => peopleDialog(managedSite.name),
                          },
                          t('People …'),
                        ),
                      ),
                    ),
                  ),
                ),
              )
            : h('div', { class: 'empty' }, h('p', {}, t('You manage no site.'))),
          h('footer', {}, h('p', { class: 'muted small' }, t('As a manager of a site you name who works in it.'))),
        ),
      );
    }

    draw();
  }

  C.views.sites = sitesView;
})();
