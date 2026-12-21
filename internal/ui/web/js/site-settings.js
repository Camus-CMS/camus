// The settings of a site in the form editor: _site.yaml (type "site") holds the theme of the site, the extensions it
// uses and the settings of its theme. The general form editor would show them as nested fields; this one shows a choice
// of theme with its description, a checkbox per installed extension, and a typed input per setting of the chosen theme
// with its default and description. It changes the fields of the model in place (fields.theme, fields.extensions,
// fields.settings, and on a site with more than one language fields.translations: the texts of the settings in the
// further ones) like the other editors and reports every change through ctx.onChange(); the page editor saves them
// through PUT /sites/{site}/config, which checks the roles per part (settings: publisher; theme, extensions: admin).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, baseName, clear, dirName, h, i18n, pickers, put, t } = C;

  const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
  const hex6 = (c) => (/^#[0-9a-f]{3}$/i.test(c) ? '#' + [...c.slice(1)].map((x) => x + x).join('') : c);
  const isObj = (v) => v && typeof v === 'object' && !Array.isArray(v);

  // Is this the settings file of a site (<root>/_site.yaml)?
  const isConfig = (path, siteInfo) =>
    !!siteInfo && dirName(path) === siteInfo.root && /^_site\.ya?ml$/.test(baseName(path));

  // A typed input for one setting of a theme: yes/no, a choice, a number, a color (picker and hex), an image (with the
  // media picker), or text.
  // name and def: the setting; value: its value now; enabled: whether it may be changed; set(v) takes a new value.
  function control(name, def, { value, site, enabled, set }) {
    switch (def.type) {
      case 'boolean':
        return h(
          'label',
          { class: 'check' },
          h('input', {
            type: 'checkbox',
            checked: !!value,
            disabled: !enabled,
            'aria-label': name,
            onchange: (e) => set(e.target.checked),
          }),
          ' ',
          t('Yes'),
        );
      case 'select':
        return h(
          'select',
          { disabled: !enabled, 'aria-label': name, value, onchange: (e) => set(e.target.value) },
          (def.options || []).map((o) => h('option', { value: o }, o)),
        );
      case 'number':
        return h('input', {
          type: 'number',
          step: 'any',
          value: value === undefined ? '' : String(value),
          disabled: !enabled,
          'aria-label': name,
          oninput: (e) => set(e.target.value === '' ? 0 : Number(e.target.value)),
        });
      case 'color': {
        const text = h('input', {
          type: 'text',
          value: value || '',
          disabled: !enabled,
          'aria-label': t('{name} (hex)', { name }),
          class: 'narrow',
        });
        const pick = h('input', {
          type: 'color',
          value: hex6(value || '#000000'),
          disabled: !enabled,
          'aria-label': t('{name} (color picker)', { name }),
        });
        pick.addEventListener('input', () => {
          text.value = pick.value;
          set(pick.value);
        });
        text.addEventListener('input', () => {
          set(text.value);
          if (/^#[0-9a-f]{6}$/i.test(text.value)) pick.value = text.value;
        });
        return h('span', { class: 'row' }, pick, text);
      }
      case 'image': {
        const text = h('input', {
          type: 'text',
          value: value || '',
          disabled: !enabled,
          'aria-label': name,
          placeholder: 'ref:/media/…',
          class: 'grow',
          oninput: (e) => set(e.target.value),
        });
        return h(
          'span',
          { class: 'row' },
          text,
          enabled
            ? h(
                'button',
                {
                  type: 'button',
                  class: 'btn small',
                  onclick: async () => {
                    const ref = await pickers.pick(site, { only: 'media' });
                    if (ref) {
                      text.value = ref;
                      set(ref);
                    }
                  },
                },
                t('Choose a media file'),
              )
            : null,
        );
      }
      default:
        return h('input', {
          type: 'text',
          value: value === undefined ? '' : String(value),
          disabled: !enabled,
          'aria-label': name,
          oninput: (e) => set(e.target.value),
        });
    }
  }

  // What WCAG 2.1 asks of the contrast of text (1.4.3, level AA).
  const TEXT_CONTRAST = 4.5;

  // The contrast of a color setting with what the theme says it stands with (def.contrast, see theme.Contrast): a line
  // a pair, with what the theme uses it for, marked where it is less than text needs. valueOf(name) is the value of a
  // setting now; update() draws the lines anew, after this setting or another one changed.
  function contrastNote(def, schema, valueOf, info) {
    const note = h('ul', { class: 'contrast-note muted small' });
    const ratioText = (ratio) =>
      t('contrast {ratio}:1', { ratio: ratio.toLocaleString(i18n.locale, { maximumFractionDigits: 1 }) });
    const update = (value) =>
      put(
        clear(note),
        def.contrast.map((pair) => {
          const against = schema[pair.against] ? valueOf(pair.against) : pair.against;
          const ratio = C.accessibility.contrast(value, against, pair.darken || 0);
          const low = ratio !== null && Math.round(ratio * 100) / 100 < TEXT_CONTRAST;
          return h(
            'li',
            { 'data-against': pair.against, 'data-low': low ? '' : null },
            pair.use ? i18n.themeText(info.translations, pair.use) + ': ' : '',
            ratio === null ? '–' : ratioText(ratio),
            low
              ? h(
                  'span',
                  { class: 'contrast-low' },
                  ' – ',
                  t('less than the 4.5:1 that text needs: hard to read for many people, on a phone in the sun for all'),
                )
              : null,
          );
        }),
      );
    return { note, update };
  }

  const infos = new Map(); // theme name → its description (settings, translations), loaded once per editor session
  const themeInfo = (name) => {
    if (!infos.has(name))
      infos.set(
        name,
        api.themeInfo(name).catch((e) => {
          infos.delete(name);
          throw e;
        }),
      );
    return infos.get(name);
  };

  /**
   * editor(fields, ctx): the editor for the fields of _site.yaml.
   *   ctx must have: site (the site's name), siteInfo (the site from GET /sites: its effective theme), me (the roles),
   *   onChange().
   */
  function editor(fields, ctx) {
    const box = h('div', { class: 'site-settings' }, h('p', { class: 'muted' }, t('Loading …')));
    const me = ctx.me || {};
    const mayChoose = !!me.admin; // theme and extensions
    const mayAdjust = !!(me.admin || ctx.siteInfo.publishes); // settings: who publishes the site
    let themes = [],
      extensions = [];
    const current = () => fields.theme || ctx.siteInfo.theme;
    const changed = () => ctx.onChange();

    // The extensions _site.yaml lists, changed in place; an empty list is left out of the file.
    const listed = () => (Array.isArray(fields.extensions) ? fields.extensions : []);
    function setListed(list) {
      if (list.length) fields.extensions = list;
      else delete fields.extensions;
      changed();
    }
    // The default of a setting as a page in lang shows it: a text in the translation the theme gives it (in its
    // theme.yaml, or a language pack), where it has one.
    function defaultIn(def, lang, info) {
      if (def.type !== 'text' || typeof def.default !== 'string') return def.default;
      const texts = (info.translations || {})[lang] || {};
      return texts[def.default] || def.default;
    }
    // A value is the default when it is the theme's default or that default as the site's first language shows it.
    const isDefault = (value, def, info) =>
      same(value, def.default) || same(value, defaultIn(def, (ctx.siteInfo.languages || [])[0], info));

    // The settings that differ from the theme's defaults; a value back at its default is removed, so the file stays
    // lean.
    function setSetting(name, def, value, info) {
      const settings = isObj(fields.settings) ? fields.settings : (fields.settings = {});
      if (isDefault(value, def, info)) delete settings[name];
      else settings[name] = value;
      if (!Object.keys(settings).length) delete fields.settings;
      changed();
    }

    // The text of a text setting in a further language (fields.translations.<lang>.<name>); an empty one is left out,
    // and the setting shows as it is.
    function setTranslation(lang, name, text) {
      const all = isObj(fields.translations) ? fields.translations : (fields.translations = {});
      const texts = isObj(all[lang]) ? all[lang] : (all[lang] = {});
      if (text.trim()) texts[name] = text;
      else delete texts[name];
      if (!Object.keys(texts).length) delete all[lang];
      if (!Object.keys(all).length) delete fields.translations;
      changed();
    }

    // On a site with more than one language: the text settings in each further one, with the setting as a page in it
    // shows it as the placeholder (the theme's default in its translation, while the site keeps it).
    function translationRows(schema, values, info) {
      const langs = (ctx.siteInfo.languages || []).slice(1);
      const texts = Object.keys(schema)
        .filter((key) => schema[key].type === 'text')
        .sort();
      if (!langs.length || !texts.length) return null;
      const all = isObj(fields.translations) ? fields.translations : {};
      return langs.map((lang) =>
        h(
          'div',
          { class: 'setting-translations', 'data-lang': lang },
          h('h3', {}, t('Texts in {lang}', { lang: lang.toUpperCase() })),
          texts.map((key) => {
            const own = isObj(all[lang]) ? all[lang][key] : undefined;
            const shown = values[key] === undefined ? defaultIn(schema[key], lang, info) : values[key];
            return h(
              'label',
              { class: 'stack setting-translation', 'data-setting': key },
              h('strong', {}, key),
              h('input', {
                type: 'text',
                value: own === undefined ? '' : String(own),
                placeholder: shown === undefined ? '' : String(shown),
                disabled: !mayAdjust,
                'aria-label': t('{name} in {lang}', { name: key, lang: lang.toUpperCase() }),
                oninput: (e) => setTranslation(lang, key, e.target.value),
              }),
            );
          }),
        ),
      );
    }

    const themeSection = h('details', { class: 'section', open: true });
    const extensionSection = h('details', { class: 'section', open: true });
    const settingsSection = h('details', { class: 'section', open: true });

    function drawTheme() {
      const select = h(
        'select',
        {
          'aria-label': t('Theme'),
          disabled: !mayChoose,
          value: current(),
          onchange: (e) => {
            fields.theme = e.target.value;
            changed();
            drawExtensions();
            drawSettings();
            describe();
          },
        },
        themes.map((th) =>
          h(
            'option',
            { value: th.name },
            (th.title ? th.title + ' (' + th.name + ')' : th.name) +
              (th.extension ? ' – ' + t('from the extension {name}', { name: th.extension }) : ''),
          ),
        ),
      );
      const about = h('p', { class: 'muted small' });
      const describe = () => {
        const th = themes.find((x) => x.name === current());
        about.textContent = th ? th.description || '' : '';
      };
      describe();
      put(
        clear(themeSection),
        h('summary', {}, t('Theme'), h('small', { class: 'muted' }, ' ', t('decides how the site looks'))),
        h('div', { class: 'row' }, select),
        about,
        mayChoose
          ? null
          : h('p', { class: 'muted small' }, t('Only administrators change the theme and the extensions.')),
      );
    }

    function drawExtensions() {
      const own = (themes.find((th) => th.name === current()) || {}).extension || '';
      const list = h('div', { class: 'extension-choice' });
      for (const extension of extensions) {
        const viaTheme = extension.name === own;
        const text = (s) => i18n.themeText(extension.translations, s);
        list.append(
          h(
            'label',
            { class: 'extension-option' },
            h('input', {
              type: 'checkbox',
              checked: viaTheme || listed().includes(extension.name),
              disabled: !mayChoose || viaTheme,
              'data-extension': extension.name,
              onchange: (e) =>
                setListed(
                  e.target.checked ? [...listed(), extension.name] : listed().filter((n) => n !== extension.name),
                ),
            }),
            h(
              'span',
              {},
              h('strong', {}, text(extension.title || extension.name)),
              viaTheme ? h('small', { class: 'muted' }, ' ', t('(with the theme)')) : null,
            ),
            extension.description ? h('small', { class: 'muted' }, text(extension.description)) : null,
          ),
        );
      }
      put(
        clear(extensionSection),
        h('summary', {}, t('Extensions'), h('small', { class: 'muted' }, ' ', t('bring types, elements and themes'))),
        extensions.length ? list : h('p', { class: 'muted' }, t('No extension is installed.')),
      );
    }

    async function drawSettings() {
      const name = current();
      clear(settingsSection).append(h('summary', {}, t('Settings')), h('p', { class: 'muted' }, t('Loading …')));
      let info;
      try {
        info = await themeInfo(name);
      } catch (e) {
        put(clear(settingsSection), h('summary', {}, t('Settings')), h('p', { class: 'banner error' }, e.message));
        return;
      }
      if (name !== current()) return; // another theme was chosen meanwhile
      const schema = info.settings_schema || {};
      const names = Object.keys(schema).sort();
      const values = isObj(fields.settings) ? fields.settings : {};
      const unknown = Object.keys(values).filter((k) => !schema[k]);
      const valueOf = (key) => {
        const now = isObj(fields.settings) ? fields.settings : {};
        return now[key] === undefined ? defaultIn(schema[key], (ctx.siteInfo.languages || [])[0], info) : now[key];
      };
      // the contrast of the colors: drawn anew whenever a setting changes, since one color may stand on another
      const notes = [];
      const redrawNotes = () => notes.forEach(([key, note]) => note.update(valueOf(key)));
      const rows = names.map((key) => {
        const def = schema[key];
        const value = values[key] === undefined ? defaultIn(def, (ctx.siteInfo.languages || [])[0], info) : values[key];
        const chip = h('span', { class: 'chip modified', hidden: isDefault(value, def, info) }, t('customized'));
        const note =
          def.type === 'color' && (def.contrast || []).length ? contrastNote(def, schema, valueOf, info) : null;
        if (note) notes.push([key, note]);
        return h(
          'div',
          { class: 'setting', 'data-setting': key },
          h(
            'label',
            { class: 'setting-label' },
            h('strong', {}, key),
            ' ',
            h('small', { class: 'muted' }, def.type),
            ' ',
            chip,
          ),
          control(key, def, {
            value,
            site: ctx.site,
            enabled: mayAdjust,
            set: (v) => {
              setSetting(key, def, v, info);
              chip.hidden = isDefault(v, def, info);
              redrawNotes();
            },
          }),
          def.description ? h('p', { class: 'muted small' }, i18n.themeText(info.translations, def.description)) : null,
          note ? note.note : null,
        );
      });
      redrawNotes();
      put(
        clear(settingsSection),
        h('summary', {}, t('Settings of {theme}', { theme: info.title || info.name })),
        names.length ? rows : h('p', { class: 'muted' }, t('This theme offers no settings.')),
        translationRows(schema, values, info),
        unknown.length
          ? h(
              'p',
              { class: 'banner warn', 'data-unknown': unknown.join(',') },
              t('{theme} does not know these settings; they are dropped when you save: {names}', {
                theme: info.title || info.name,
                names: unknown.join(', '),
              }),
            )
          : null,
        mayAdjust ? null : h('p', { class: 'muted small' }, t('You need the role “publisher” for this.')),
      );
    }

    Promise.all([api.themes(), api.extensions()])
      .then(([th, ex]) => {
        themes = th;
        extensions = ex;
        put(clear(box), themeSection, extensionSection, settingsSection);
        drawTheme();
        drawExtensions();
        drawSettings();
      })
      .catch((e) => {
        put(clear(box), h('p', { class: 'banner error' }, e.message));
      });
    return box;
  }

  // The fields to save, as PUT /sites/{site}/config takes them.
  function payload(fields, siteInfo) {
    return {
      theme: fields.theme || siteInfo.theme,
      extensions: Array.isArray(fields.extensions) ? fields.extensions : [],
      settings: isObj(fields.settings) ? fields.settings : {},
      translations: isObj(fields.translations) ? fields.translations : {},
    };
  }

  C.siteSettings = { editor, control, isConfig, payload };
})();
