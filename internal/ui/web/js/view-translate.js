// Translating Camus (see languagetexts_api.go on the server): whoever has the role translator translates the editorial
// UI, the sign-in pages, the e-mails and what the sites show their visitors into any language, the role
// translator-<code> into one, text by text, and sees how far each language is. Every text is saved when the field is
// left, checked as a language pack is (the placeholders, the plural forms), into the pack of the language in the
// working tree: the editorial server speaks it at once, the live sites with the next publish. A language without a
// pack gets its name first. The texts are entered in the direction of their language, beside the English source and,
// to help, the text of another language.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, debounce, h, i18n, icon, put, state, t, tn, ui } = C;
  C.views = C.views || {};

  // The parts of a language pack, as the server names them (langpack.Parts), in the order a translator takes them.
  const PARTS = [
    ['editorial', t('Editorial UI')],
    ['signin', t('Sign-in pages')],
    ['editors', t('E-mails to the editors')],
    ['site', t('Sites')],
    ['visitors', t('E-mails to visitors')],
  ];
  const PAGE = 50; // texts on a page of the list
  const percent = new Intl.NumberFormat(i18n.locale, { style: 'percent', maximumFractionDigits: 0 });
  const PLACEHOLDER = /\{\w+\}/g;

  // A code as language packs write it: the region in capitals (a role names it in lower case, translator-pt-br).
  const packCode = (code) => code.replace(/-([a-z]{2})$/, (m, region) => '-' + region.toUpperCase());

  // Whether the user may translate the language code; the server decides, this only shows the way.
  function mayTranslate(code) {
    const status = state.me && state.me.translates;
    if (!status || code === 'en') return false;
    return status.all || status.languages.includes(code.toLowerCase());
  }
  C.mayTranslate = mayTranslate;

  // The name of a language in itself ("Français"), for the pack of a language that has none yet.
  function ownName(code) {
    try {
      const name = new Intl.DisplayNames([code], { type: 'language' }).of(code) || '';
      return name && name !== code ? name.charAt(0).toLocaleUpperCase(code) + name.slice(1) : '';
    } catch {
      return '';
    }
  }

  // How far a language is: a bar and its numbers.
  function progress(translated, total, label) {
    return h(
      'span',
      { class: 'translate-progress' },
      h('progress', { max: total || 1, value: translated, 'aria-label': label }),
      h('span', { class: 'small' }, t('{translated} of {total}', { translated, total })),
    );
  }

  // The plural forms of a language and, for each, numbers it stands for: which form a translator writes when.
  function numbersOf(code, forms) {
    let rules;
    try {
      rules = new Intl.PluralRules(code);
    } catch {
      return {};
    }
    const out = {};
    for (let n = 0; n <= 1000; n++) {
      const form = rules.select(n);
      if (forms.includes(form) && (out[form] = out[form] || []).length < 4) out[form].push(n);
    }
    return out;
  }

  // A text as the server gives it (a string, or its forms) as one line: the forms one after another.
  const lineOf = (text) =>
    text && typeof text === 'object'
      ? Object.entries(text)
          .map(([form, value]) => form + ': ' + value)
          .join(' · ')
      : text || '';

  // #/translate: the languages the user may translate, how far each is, and a new one to begin.
  async function overview(root) {
    root.append(h('div', { class: 'page-head' }, h('h1', {}, t('Translate Camus'))));
    let languages;
    try {
      languages = await api.languages();
    } catch (e) {
      root.append(h('div', { class: 'banner error' }, e.message));
      return;
    }
    const mine = languages.filter((language) => !language.source && mayTranslate(language.code));
    const status = state.me.translates || { languages: [] };
    for (const code of (status.languages || []).map(packCode)) {
      const known = mine.some((language) => language.code.toLowerCase() === code.toLowerCase());
      if (!known && /^[a-z]{2,3}(-[A-Z]{2})?$/.test(code)) mine.push({ code, total: 0 });
    }
    root.append(
      h(
        'p',
        { class: 'muted' },
        t(
          'Camus is written in English. Translate its texts into your language: the editorial UI, the sign-in pages, the e-mails and what the sites show their visitors. Each text is saved as you leave it; what is not translated shows in English.',
        ),
      ),
      mine.length
        ? h(
            'ul',
            { class: 'translate-languages' },
            mine.map((language) =>
              h(
                'li',
                { 'data-language': language.code },
                h(
                  'a',
                  { href: '#/translate/' + encodeURIComponent(language.code) },
                  // the name of the language in itself, else in the language of the UI
                  language.name || ownName(language.code)
                    ? h('strong', { lang: language.code }, language.name || ownName(language.code))
                    : h('strong', {}, i18n.languageName(language.code)),
                  ' ',
                  h('code', {}, language.code),
                ),
                language.total
                  ? progress(
                      language.translated,
                      language.total,
                      t('How far {language} is', { language: language.name || language.code }),
                    )
                  : h('span', { class: 'muted small' }, t('Not begun yet')),
              ),
            ),
          )
        : h('p', { class: 'empty' }, t('There is no language you may translate.')),
    );
    if (!status.all) return;
    const code = h('input', {
      type: 'text',
      placeholder: t('Code, e.g. fr'),
      'aria-label': t('Language code'),
      size: 8,
    });
    root.append(
      h(
        'form',
        {
          class: 'row wrap',
          onsubmit: (e) => {
            e.preventDefault();
            const value = packCode(code.value.trim());
            if (!/^[a-z]{2,3}(-[A-Z]{2})?$/.test(value) || value === 'en') {
              ui.toast(t('That is no language code (like fr or pt-BR).'), 'error');
              return;
            }
            location.hash = '#/translate/' + encodeURIComponent(value);
          },
        },
        h('strong', {}, t('Another language:')),
        code,
        h('button', { type: 'submit', class: 'btn' }, icon('translate'), t('Translate')),
      ),
    );
  }

  // #/translate/<code>: the texts of a part of the pack of a language, each to translate.
  async function translateView(root, params) {
    if (!params.code) return overview(root);
    const code = params.code;
    const part = PARTS.some(([id]) => id === params.part) || params.part === 'formats' ? params.part : 'editorial';
    // beside the English: the language of the UI where it is another, else German (complete, built in)
    const reference =
      params.reference !== null ? params.reference : [i18n.lang, 'de'].find((lang) => lang !== code && lang !== 'en');
    // the address of the view with changes: a reference chosen stays in it, even none (""); the defaults do not
    const address = (changes) => {
      const values = { part, show: params.show, q: params.q, page: String(params.page), ...changes };
      if (values.show === 'open') values.show = '';
      const query = new URLSearchParams();
      for (const [key, value] of Object.entries(values))
        if (value && !(key === 'page' && value === '1') && !(key === 'part' && value === 'editorial'))
          query.set(key, value);
      const chosen = 'reference' in changes ? changes.reference : params.reference;
      if (chosen !== null) query.set('reference', chosen);
      const rest = query.toString();
      return '#/translate/' + encodeURIComponent(code) + (rest ? '?' + rest : '');
    };
    const head = h('div', { class: 'page-head' });
    root.append(head);
    let data, languages;
    try {
      [data, languages] = await Promise.all([
        api.languageTexts(code, part === 'formats' ? 'editorial' : part, reference || ''),
        api.languages(),
      ]);
    } catch (e) {
      head.append(h('h1', {}, t('Translate Camus')));
      root.append(h('div', { class: 'banner error' }, e.message));
      return;
    }
    const name = data.info.name || i18n.languageName(code);
    head.append(
      h('h1', {}, t('Translate Camus: {language}', { language: name })),
      h('a', { class: 'btn', href: '#/translate' }, t('All languages')),
    );
    if (!data.exists) {
      root.append(startForm(code));
      return;
    }
    root.append(
      aboutForm(code, data.info),
      h(
        'nav',
        { class: 'tabs translate-parts', 'aria-label': t('Parts of the language pack') },
        [...PARTS, ['formats', t('Dates and numbers')]].map(([id, label]) => {
          const counts = data.parts[id];
          return h(
            'a',
            {
              href: address({ part: id, page: '', q: '' }),
              class: ['tab', part === id && 'active'],
              'aria-current': part === id ? 'page' : null,
              'data-part': id,
            },
            label,
            counts ? h('span', { class: 'tab-count' }, percent.format(counts[0] / (counts[1] || 1))) : null,
          );
        }),
      ),
    );
    if (data.problems.length)
      root.append(
        h(
          'details',
          { class: 'small', 'data-problems': '' },
          h(
            'summary',
            { class: 'warning-msg' },
            tn(data.problems.length, 'One entry of the pack is left out', '{n} entries of the pack are left out'),
          ),
          h(
            'ul',
            {},
            data.problems.map((problem) => h('li', {}, problem)),
          ),
        ),
      );
    if (part === 'formats') {
      root.append(await formatsForm(code));
      return;
    }
    const counts = data.parts[part] || [0, 0];
    const overall = h('div', { class: 'translate-overall' });
    const showCounts = () =>
      clear(overall).append(progress(counts[0], counts[1], t('How far {language} is', { language: name })));
    showCounts();

    // what the list shows (filter, search, page) changes in place and in the address, without a step in the history
    const view = {
      show: params.show === 'all' || params.show === 'translated' ? params.show : 'open',
      q: params.q,
      page: params.page,
    };
    const remember = () =>
      history.replaceState(history.state, '', location.pathname + location.search + address({ ...view, page: '' }));
    const search = h('input', {
      type: 'search',
      value: view.q,
      placeholder: t('Search the texts'),
      'aria-label': t('Search the texts'),
      oninput: debounce(() => {
        Object.assign(view, { q: search.value, page: 1 });
        draw();
      }, 250),
    });
    const filter = h(
      'select',
      {
        'aria-label': t('Show'),
        onchange: () => {
          Object.assign(view, { show: filter.value, page: 1 });
          draw();
        },
      },
      [
        ['open', t('Not translated yet')],
        ['translated', t('Translated')],
        ['all', t('All texts')],
      ].map(([value, label]) => h('option', { value, selected: value === view.show }, label)),
    );
    const beside = h(
      'select',
      {
        'aria-label': t('Language beside the English'),
        onchange: () => {
          location.hash = address({ ...view, reference: beside.value });
        },
      },
      h('option', { value: '' }, t('None')),
      languages
        .filter((language) => !language.source && language.code !== code)
        .map((language) =>
          h('option', { value: language.code, selected: language.code === reference }, language.name || language.code),
        ),
    );
    const list = h('div', { class: 'translate-list' });
    const pages = h('nav', { class: 'row translate-pager', 'aria-label': t('Pages of the texts') });
    root.append(
      overall,
      h(
        'div',
        { class: 'row wrap translate-filters' },
        filter,
        search,
        h('label', { class: 'row' }, h('span', {}, t('Beside the English:')), beside),
      ),
      list,
      pages,
    );
    const numbers = numbersOf(code, data.forms);
    const options = {
      code,
      part,
      dir: data.dir,
      forms: data.forms,
      numbers,
      reference: data.reference,
      counted: (was, now) => {
        counts[0] += (now != null) - (was != null);
        showCounts();
      },
    };

    // The texts that match, a page of them. A text translated while the list shows the open ones stays until the list
    // is drawn again, so that it does not vanish under the cursor.
    function draw() {
      remember();
      const query = view.q.trim().toLocaleLowerCase();
      const found = data.texts.filter(
        (entry) =>
          (view.show === 'all' || (view.show === 'open') === (entry.text == null)) &&
          (!query ||
            [entry.key, lineOf(entry.english), lineOf(entry.reference), lineOf(entry.text)].some((text) =>
              text.toLocaleLowerCase().includes(query),
            )),
      );
      // a text that is what was searched for comes first, then those that begin with it
      if (query) {
        const rank = (entry) => {
          const key = entry.key.toLocaleLowerCase();
          return key === query ? 0 : key.startsWith(query) ? 1 : 2;
        };
        found.sort((one, other) => rank(one) - rank(other));
      }
      const count = Math.max(1, Math.ceil(found.length / PAGE));
      view.page = Math.min(Math.max(1, view.page), count);
      clear(list).append(
        ...found.slice((view.page - 1) * PAGE, view.page * PAGE).map((entry) => entryRow(entry, options)),
      );
      if (!found.length)
        list.append(
          h(
            'p',
            { class: 'empty' },
            view.show === 'open' && !query ? t('Every text of this part is translated.') : t('No text matches.'),
          ),
        );
      const turn = (step) => {
        view.page += step;
        draw();
        list.scrollIntoView({ block: 'start' });
        const first = list.querySelector('textarea');
        if (first) first.focus({ preventScroll: true });
      };
      put(
        clear(pages),
        count > 1
          ? h(
              'button',
              { type: 'button', class: 'btn small', disabled: view.page === 1, onclick: () => turn(-1) },
              icon('arrow-back'),
              t('Previous'),
            )
          : null,
        h(
          'span',
          { class: 'muted small' },
          count > 1
            ? t('{from}–{to} of {count}', {
                from: (view.page - 1) * PAGE + 1,
                to: Math.min(view.page * PAGE, found.length),
                count: found.length,
              })
            : tn(found.length, 'One text', '{n} texts'),
        ),
        count > 1
          ? h(
              'button',
              { type: 'button', class: 'btn small', disabled: view.page === count, onclick: () => turn(1) },
              t('Next'),
              icon('arrow-forward'),
            )
          : null,
      );
    }
    draw();
  }

  // A text to translate: the English (and the language beside it), the translation in the direction of its language,
  // one field per plural form where the text has a number in it; saved as the field is left.
  function entryRow(entry, options) {
    const { code, part, dir, forms, numbers } = options;
    const english = entry.english !== undefined ? entry.english : entry.key;
    const placeholders = [...new Set(lineOf(english).match(PLACEHOLDER) || [])];
    const message = h('div', { class: 'small translate-message', role: 'status' });
    const sourceId = 'translate-' + Math.random().toString(36).slice(2);
    const fields = entry.plural
      ? forms.map((form) => {
          const field = textField(entry.text && typeof entry.text === 'object' ? entry.text[form] : entry.text);
          field.setAttribute(
            'aria-label',
            t('Form for {numbers}', { numbers: (numbers[form] || []).join(', ') + ' …' }) + ' (' + form + ')',
          );
          field.dataset.form = form;
          return field;
        })
      : [textField(typeof entry.text === 'string' ? entry.text : lineOf(entry.text))];
    if (!entry.plural) fields[0].setAttribute('aria-label', t('Translation'));
    let saving = Promise.resolve();

    function textField(value) {
      const field = h('textarea', {
        lang: code,
        dir,
        rows: 1,
        'aria-describedby': sourceId,
        onchange: () => {
          saving = saving.then(save);
        },
      });
      field.value = value || '';
      field.rows = Math.min(8, Math.max(1, Math.ceil(field.value.length / 60)));
      return field;
    }

    function current() {
      if (!entry.plural) return fields[0].value.trim() ? fields[0].value : null;
      const out = {};
      for (const field of fields) if (field.value.trim()) out[field.dataset.form] = field.value;
      return Object.keys(out).length ? out : null;
    }

    function show(text) {
      if (entry.plural)
        for (const field of fields)
          field.value = (text && typeof text === 'object' ? text[field.dataset.form] : text) || '';
      else fields[0].value = typeof text === 'string' ? text : lineOf(text);
    }

    async function save() {
      const text = current();
      if (JSON.stringify(text) === JSON.stringify(entry.text == null ? null : entry.text)) return;
      clear(message).className = 'small translate-message';
      for (const field of fields) field.removeAttribute('aria-invalid');
      try {
        const saved = await api.saveLanguageText(code, part, { key: entry.key, text, was: entry.text ?? null });
        options.counted(entry.text, saved.text);
        entry.text = saved.text;
        message.textContent = saved.text == null ? t('Translation taken away.') : t('Saved.');
        message.classList.add('muted');
      } catch (e) {
        if (e instanceof api.ApiError && e.status === 409 && 'text' in e.data) {
          options.counted(entry.text, e.data.text);
          entry.text = e.data.text;
          show(entry.text);
          message.textContent = t('Somebody else changed this text meanwhile: their translation is shown now.');
        } else {
          for (const field of fields) field.setAttribute('aria-invalid', 'true');
          message.textContent = e.message;
        }
        message.classList.add('error-msg');
      }
    }

    return h(
      'section',
      { class: 'translate-entry', 'data-key': entry.key, 'aria-label': lineOf(english).slice(0, 80) },
      h(
        'div',
        { class: 'translate-source', id: sourceId },
        part === 'editors' || part === 'visitors' ? h('code', { class: 'small' }, entry.key) : null,
        h('p', { lang: 'en', dir: 'ltr' }, lineOf(english)),
        entry.reference != null
          ? h('p', { class: 'muted small', lang: options.reference, dir: 'auto' }, lineOf(entry.reference))
          : null,
        placeholders.length
          ? h('p', { class: 'muted small' }, t('Keep: {placeholders}', { placeholders: placeholders.join(' ') }))
          : null,
      ),
      h(
        'div',
        { class: 'translate-target' },
        entry.plural
          ? fields.map((field) =>
              h(
                'label',
                { class: 'translate-form' },
                h('span', { class: 'small muted' }, (numbers[field.dataset.form] || []).join(', ') + ' …'),
                field,
              ),
            )
          : fields,
        message,
      ),
    );
  }

  // The pack of a language that has none yet: its name in the language itself, and who translates it.
  function startForm(code) {
    const name = h('input', { type: 'text', value: ownName(code), lang: code, required: true });
    const author = h('input', { type: 'text' });
    const license = h('input', { type: 'text', placeholder: 'CC-BY-4.0' });
    return h(
      'form',
      {
        class: 'card translate-start',
        onsubmit: async (e) => {
          e.preventDefault();
          try {
            await api.saveLanguageInfo(code, {
              name: name.value.trim(),
              author: author.value.trim(),
              license: license.value.trim(),
              version: '0.1.0',
            });
          } catch (error) {
            ui.reportError(error, t('Begin the language'));
            return;
          }
          ui.toast(t('The pack of {language} is begun.', { language: name.value.trim() }), 'success');
          C.refresh();
        },
      },
      h('h2', {}, t('Begin the language')),
      h(
        'p',
        {},
        t(
          'There is no language pack for {code} yet. Give the language its name as it calls itself; the texts follow.',
          { code },
        ),
      ),
      h('label', { class: 'stack' }, h('span', {}, t('Name of the language')), name),
      h('label', { class: 'stack' }, h('span', {}, t('Translated by (optional)')), author),
      h('label', { class: 'stack' }, h('span', {}, t('License (optional)')), license),
      h('div', { class: 'row' }, h('button', { type: 'submit', class: 'btn primary' }, t('Begin the language'))),
    );
  }

  // What the pack says of itself (language.yaml): its name, version and who made it under which license.
  function aboutForm(code, info) {
    const FIELDS = [
      ['name', t('Name of the language')],
      ['version', t('Version')],
      ['author', t('Translated by')],
      ['license', t('License')],
      ['description', t('Description')],
      ['homepage', t('Web page')],
    ];
    const inputs = Object.fromEntries(
      FIELDS.map(([key]) => [
        key,
        h('input', { type: 'text', value: info[key] || '', lang: key === 'name' ? code : null }),
      ]),
    );
    return h(
      'details',
      { class: 'card translate-about' },
      h('summary', {}, t('About the language pack')),
      h(
        'form',
        {
          onsubmit: async (e) => {
            e.preventDefault();
            const out = {};
            for (const [key] of FIELDS) out[key] = inputs[key].value.trim();
            try {
              await api.saveLanguageInfo(code, out);
            } catch (error) {
              ui.reportError(error, t('About the language pack'));
              return;
            }
            ui.toast(t('Saved.'), 'success');
            C.refresh();
          },
        },
        FIELDS.map(([key, label]) => h('label', { class: 'stack' }, h('span', {}, label), inputs[key])),
        h('div', { class: 'row' }, h('button', { type: 'submit', class: 'btn' }, t('Save'))),
      ),
    );
  }

  // How the language writes dates, times and numbers (formats.yaml), as a whole: complete, or not at all.
  async function formatsForm(code) {
    let formats;
    try {
      formats = await api.languageFormats(code);
    } catch (e) {
      return h('div', { class: 'banner error' }, e.message);
    }
    const text = h('textarea', {
      class: 'code translate-formats',
      rows: 24,
      spellcheck: false,
      dir: 'ltr',
      'aria-label': t('Dates and numbers'),
    });
    text.value = formats.yaml;
    const problems = h('div', { role: 'status' });
    return h(
      'form',
      {
        class: 'card',
        onsubmit: async (e) => {
          e.preventDefault();
          clear(problems);
          try {
            await api.saveLanguageFormats(code, text.value);
          } catch (error) {
            problems.append(
              h('p', { class: 'error-msg' }, error.message),
              h(
                'ul',
                { class: 'small' },
                (error.data.problems || []).map((problem) => h('li', {}, problem)),
              ),
            );
            return;
          }
          ui.toast(t('Saved.'), 'success');
        },
      },
      h(
        'p',
        { class: 'muted' },
        formats.own
          ? t('How the language writes dates, times and numbers. Camus takes them only when they are complete.')
          : t(
              'The language writes dates, times and numbers as English does. Adapt the English ones below to give it its own; Camus takes them only when they are complete.',
            ),
      ),
      text,
      problems,
      h('div', { class: 'row' }, h('button', { type: 'submit', class: 'btn primary' }, t('Save'))),
    );
  }

  C.views.translate = translateView;
})();
