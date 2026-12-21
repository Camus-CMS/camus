// Hints (see hints_api.go): what Camus finds lacking in the sites, worked out anew whenever they are shown. Each hint
// says what it is and leads to where it is fixed; it can become a task (done by itself once the hint no longer holds),
// and a missing translation that is not needed can be set aside. The list of tasks shows them (view-tasks.js).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, baseName, fmtDate, fmtDay, h, icon, state, t, tn, ui } = C;

  // The kinds of hints, in the order the server lists them (what blocks publishing first).
  const KINDS = [
    'broken',
    'invalid',
    'channel',
    'offline',
    'pack',
    'older',
    'rights',
    'undescribed',
    'accessibility',
    'outdated',
    'untranslated',
  ];

  // The name of a kind of hints, for the filter of the list.
  function kindLabel(kind) {
    return (
      {
        broken: t('Broken links'),
        invalid: t('Pages that cannot be read'),
        channel: t('Channels that need you'),
        offline: t('Links to what goes offline'),
        pack: t('Languages without a language pack'),
        older: t('Pages in an older shape'),
        rights: t('Rights that end'),
        undescribed: t('Images without a description'),
        accessibility: t('Barriers on pages'),
        outdated: t('Translations out of date'),
        untranslated: t('Missing translations'),
      }[kind] || kind
    );
  }

  const ICONS = {
    broken: 'link-off',
    invalid: 'warning',
    channel: 'plugin',
    offline: 'visibility-off',
    pack: 'translate',
    older: 'extension',
    rights: 'event',
    undescribed: 'media',
    accessibility: 'accessibility',
    outdated: 'translate',
    untranslated: 'translate',
  };

  // The name of what a hint is about: the title of a page, the name of a file.
  function nameOf(hint) {
    const info = hint.subject_info || {};
    return info.title || baseName(info.rel || hint.subject);
  }
  const LANG = (hint) => (hint.lang || '').toUpperCase();
  const LANGUAGE = (hint) => C.i18n.languageName(hint.lang || '');

  // What the hint says, in a few words.
  function label(hint) {
    switch (hint.kind) {
      case 'broken':
        return t('Broken link');
      case 'invalid':
        return t('Page cannot be read');
      case 'channel':
        return C.channels.hintLabel(hint.channel);
      case 'offline':
        return hint.offline ? t('Link to what is offline') : t('Link to what goes offline');
      case 'pack':
        return t('No language pack for {language}', { language: LANGUAGE(hint) });
      case 'older':
        return t('Page in an older shape');
      case 'rights':
        return hint.expired ? t('Rights expired') : t('Rights end soon');
      case 'undescribed':
        return t('Image without a description');
      case 'accessibility':
        return t('Barriers on the page');
      case 'outdated':
        return t('Translation out of date');
      case 'untranslated':
        return t('No {lang} version', { lang: LANG(hint) });
      default:
        return hint.kind;
    }
  }

  // What the hint says in detail, below its label.
  function detail(hint) {
    switch (hint.kind) {
      case 'broken':
        return h('span', {}, t('Points to {ref}, which is not there. Publishing refuses it.', { ref: hint.ref }));
      case 'invalid':
        return h('span', {}, hint.error);
      case 'channel':
        return C.channels.hintDetail(hint.channel);
      case 'offline':
        return h('span', {}, offlineDetail(hint));
      case 'pack':
        return h(
          'span',
          {},
          t(
            'The site has content in {language} ({code}), but Camus has no language pack for it: visitors see the texts of Camus there in English (search, forms, accounts, dates, the e-mails).',
            { language: LANGUAGE(hint), code: hint.lang },
          ),
        );
      case 'older':
        return h('span', {}, olderDetail(hint.edits || []));
      case 'rights':
        return h(
          'span',
          {},
          hint.expired
            ? t('Since {day}. Pages that show it should no longer do so.', { day: fmtDay(hint.expires_at) })
            : t('On {day}.', { day: fmtDay(hint.expires_at) }),
        );
      case 'undescribed':
        return h(
          'span',
          {},
          tn(
            (hint.used_by || []).length,
            'Shown by {n} page without a description.',
            'Shown by {n} pages without a description.',
          ),
        );
      case 'accessibility':
        return h('span', {}, accessibilityDetail(hint.accessibility || {}));
      case 'outdated':
        return h('span', {}, t('The original changed since it was translated.'));
      case 'untranslated':
        return h('span', {}, t('The site expects this page in {lang} as well.', { lang: LANG(hint) }));
      default:
        return null;
    }
  }

  // What migrating a page in an older shape changes in it (see migrate.go): its first edits, in words.
  function olderDetail(edits) {
    const shown = 4;
    const words = edits.slice(0, shown).map((edit) => {
      const vars = { field: edit.field, to: edit.to };
      const said = {
        rename: () => t('“{field}” becomes “{to}”', vars),
        remove: () => t('“{field}” goes', vars),
        value: () => t('“{field}” gets “{to}”', vars),
        fill: () => t('“{field}” gets “{to}”', vars),
        become: () => t('the element becomes a “{to}”', vars),
      }[edit.change];
      const text = said ? said() : edit.field;
      return edit.element ? edit.element + ': ' + text : text;
    });
    if (edits.length > shown) words.push('…');
    return t(
      'Its type or its elements changed since it was written. Migrating brings it into their shape: {changes}.',
      {
        changes: words.join('; '),
      },
    );
  }

  // What the check of accessibility finds in the content of a page (see accessibility.js): how much, and of what kind.
  function accessibilityDetail(found) {
    const kinds = (found.rules || []).map((rule) => C.accessibility.label({ rule })).join(', ');
    return C.accessibility.summary(found.errors, found.warnings) + (kinds ? ': ' + kinds : '');
  }

  // What a link to what goes off the net says: whose time it is (that of the page itself, of a folder, of the site),
  // and what becomes of the link then.
  function offlineDetail(hint) {
    const vars = { ref: hint.ref, time: fmtDate(hint.offline_at), folder: hint.offline_from };
    if (hint.offline) {
      if (hint.offline_from === '/')
        return t(
          'Points to {ref}, which is off the net with the site since {time}. The link keeps only its text, and an image or file it names is gone.',
          vars,
        );
      if (hint.offline_from)
        return t(
          'Points to {ref}, which is off the net with the folder {folder} since {time}. The link keeps only its text, and an image or file it names is gone.',
          vars,
        );
      return t(
        'Points to {ref}, which is off the net since {time}. The link keeps only its text, and an image or file it names is gone.',
        vars,
      );
    }
    if (hint.offline_from === '/')
      return t(
        'Points to {ref}, which goes off the net with the site at {time}. From then the link keeps only its text, and an image or file it names is gone.',
        vars,
      );
    if (hint.offline_from)
      return t(
        'Points to {ref}, which goes off the net with the folder {folder} at {time}. From then the link keeps only its text, and an image or file it names is gone.',
        vars,
      );
    return t(
      'Points to {ref}, which goes off the net at {time}. From then the link keeps only its text, and an image or file it names is gone.',
      vars,
    );
  }

  // The title a task made of the hint begins with.
  function taskTitle(hint) {
    const name = nameOf(hint);
    switch (hint.kind) {
      case 'broken':
        return t('Fix the link to {ref} in {name}', { ref: hint.ref, name });
      case 'invalid':
        return t('Repair the page {name}', { name });
      case 'channel':
        return C.channels.title(hint.channel) + ': ' + name;
      case 'offline':
        return t('Check the link to {ref} in {name}', { ref: hint.ref, name });
      case 'pack':
        return t('Install a language pack for {language}', { language: LANGUAGE(hint) });
      case 'older':
        return t('Migrate {name}', { name });
      case 'rights':
        return t('Check the rights of {name}', { name });
      case 'undescribed':
        return t('Describe the image {name}', { name });
      case 'accessibility':
        return t('Remove the barriers on {name}', { name });
      case 'outdated':
        return t('Update the translation {name}', { name });
      case 'untranslated':
        return t('Translate {name} into {lang}', { name, lang: LANG(hint) });
      default:
        return name;
    }
  }

  // The button that leads to where the hint is fixed: the details of a file, the editor of a page, the dialog that
  // translates a page; or that fixes it: a page in an older shape is migrated at once (onChange is told after).
  function fixButton(hint, onChange) {
    const info = hint.subject_info || {};
    if (info.missing) return null;
    if (hint.kind === 'older') {
      const button = h(
        'button',
        {
          type: 'button',
          class: 'btn small',
          'data-act': 'fix',
          onclick: async () => {
            try {
              await ui.busy(button, () => api.migratePage(hint.subject));
            } catch (e) {
              ui.reportError(e, t('Migrating “{name}”', { name: nameOf(hint) }));
              return;
            }
            ui.toast(t('“{name}” is in the shape of its type now.', { name: nameOf(hint) }), 'success');
            onChange && onChange();
          },
        },
        t('Migrate'),
      );
      return button;
    }
    if (hint.kind === 'untranslated') {
      const site = state.sites.find((s) => s.name === info.site);
      if (!site) return null;
      return h(
        'button',
        {
          type: 'button',
          class: 'btn small',
          'data-act': 'fix',
          onclick: async () => {
            const made = await C.translate.open(site, hint.subject, hint.lang);
            if (made) location.hash = '#/edit' + made;
          },
        },
        t('Translate …'),
      );
    }
    if (hint.kind === 'pack')
      return h('a', { class: 'btn small', href: '#/extensions', 'data-act': 'fix' }, t('To the languages'));
    const href = C.tasks.subjectHref(info, hint.subject);
    if (!href) return null;
    const labels = {
      broken: t('Fix'),
      invalid: t('Fix'),
      channel: t('Open'),
      offline: t('Check'),
      rights: t('Check'),
      undescribed: t('Describe'),
      accessibility: t('Fix'),
      outdated: t('Update'),
    };
    return h('a', { class: 'btn small', href, 'data-act': 'fix' }, labels[hint.kind]);
  }

  // The rows of a table of hints. onChange is told after one became a task, was set aside or brought back.
  function rows(hints, { onChange, dismissed } = {}) {
    return hints.map((hint) => {
      const task = hint.task
        ? h(
            'button',
            {
              type: 'button',
              class: 'chip task',
              'data-task': hint.task.id,
              title: t('The task made of this hint'),
              onclick: async () => {
                if (await C.tasks.open(hint.task.id)) onChange && onChange();
              },
            },
            icon('task'),
            hint.task.title,
          )
        : h(
            'button',
            {
              type: 'button',
              class: 'btn small text',
              'data-act': 'take-over',
              onclick: async () => {
                const made = await C.tasks.create(hint.subject, nameOf(hint), {
                  hint: hint.key,
                  title: taskTitle(hint),
                });
                if (made) onChange && onChange();
              },
            },
            icon('add'),
            t('Take over as task'),
          );
      const setAside = {
        untranslated: {
          title: t('Hide this hint: this page needs no version in this language.'),
          done: () => t('Set aside: the page needs no {lang} version.', { lang: LANG(hint) }),
        },
        pack: {
          title: t('Hide this hint: the site makes do with the texts of Camus in English in this language.'),
          done: () => t('Set aside: the site makes do without a pack for {language}.', { language: LANGUAGE(hint) }),
        },
      }[hint.kind];
      const aside = !setAside
        ? null
        : dismissed
          ? h(
              'button',
              {
                type: 'button',
                class: 'btn small text',
                'data-act': 'restore',
                onclick: async () => {
                  try {
                    await api.restoreHint(hint.subject, hint.key);
                  } catch (e) {
                    ui.reportError(e, t('Bringing the hint back'));
                    return;
                  }
                  ui.toast(t('The hint is back among the others.'), 'success');
                  onChange && onChange();
                },
              },
              t('Needed after all'),
            )
          : h(
              'button',
              {
                type: 'button',
                class: 'btn small text',
                'data-act': 'dismiss',
                title: setAside.title,
                onclick: async () => {
                  try {
                    await api.dismissHint(hint.subject, hint.key);
                  } catch (e) {
                    ui.reportError(e, t('Setting the hint aside'));
                    return;
                  }
                  ui.toast(setAside.done(), 'success');
                  onChange && onChange();
                },
              },
              t('Not needed'),
            );
      return h(
        'tr',
        { 'data-hint': hint.kind, 'data-key': hint.key, 'data-subject': hint.subject },
        h('td', { class: 'task-check' }, icon(ICONS[hint.kind] || 'warning')),
        h(
          'td',
          {},
          h('strong', { class: 'hint-label' }, label(hint)),
          h('small', { class: 'muted hint-detail' }, detail(hint)),
          dismissed && hint.dismissed
            ? h(
                'small',
                { class: 'muted hint-detail' },
                t('Set aside by {user} on {day}.', {
                  user: C.tasks.nameOf(hint.dismissed.user),
                  day: fmtDay(hint.dismissed.at),
                }),
              )
            : null,
        ),
        h('td', {}, C.tasks.subjectLink(hint, true)),
        h('td', { class: 'hint-actions' }, h('div', { class: 'row wrap' }, fixButton(hint, onChange), task, aside)),
      );
    });
  }

  // A table of hints.
  function table(hints, options) {
    return h(
      'table',
      { class: 'table tasks hints', 'data-dismissed': options && options.dismissed ? 'true' : null },
      h(
        'thead',
        {},
        h(
          'tr',
          {},
          h('th', {}, h('span', { class: 'visually-hidden' }, t('Kind'))),
          h('th', {}, t('Hint')),
          h('th', {}, t('About')),
          h('th', {}, h('span', { class: 'visually-hidden' }, t('Actions'))),
        ),
      ),
      h('tbody', {}, rows(hints, options)),
    );
  }

  C.hints = { KINDS, kindLabel, label, detail, taskTitle, table };
})();
