// Translating a page or a folder (see translations_api.go): the dialog that makes a translation of a page in another
// language of its site, or the version of a folder there. It goes to the place in the folder of that language that
// matches the original's: a folder that has a version there already stays as it is, the others the editor names (the
// original's names to begin with), and they become the versions of the original's folders. The server checks every
// change as a dry run. Where the site uses the AI service for translating, the texts of a page can be translated in
// advance right away, into the user's draft of the new translation (see ai.js).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, debounce, h, put, t, tf, ui } = C;

  /**
   * open(site, from, lang): from is the resource path of the page or folder, lang the language of the translation.
   * Resolves to the resource path of the translation once it is made, or null.
   */
  async function open(site, from, lang) {
    const isPage = /\.ya?ml$/.test(from);
    let plan;
    try {
      plan = await api.translate({ source: from, lang, dry_run: true });
    } catch (e) {
      ui.reportError(e, t('Translate'));
      return null;
    }
    const label = lang.toUpperCase();
    if (plan.problems.length) {
      ui.toast(plan.problems.map(api.message).join(' '), 'error');
      return null;
    }
    // The address of the translation as inputs: the folder of the language, then a segment per folder below it (fixed
    // where the folder has a version already) and the name of the page (none for the home page of the language).
    const root = plan.folders.length ? plan.folders[0].path : plan.to;
    const segments = plan.to === root ? [] : plan.to.slice(root === '/' ? 1 : root.length + 1).split('/');
    const parts = segments.map((segment, i) => {
      const folder = plan.folders[i + 1]; // undefined for the name of the page itself
      if (folder && folder.state === 'translated') return { fixed: segment };
      const input = h('input', {
        type: 'text',
        value: segment,
        autocomplete: 'off',
        spellcheck: 'false',
        'aria-label': folder ? t('Folder for {folder}', { folder: folder.original }) : t('Name of the translation'),
      });
      return { input };
    });
    const address = () =>
      parts.reduce(
        (to, part) => (to === '/' ? '/' : to + '/') + (part.fixed || C.slug(part.input.value).replace(/\//g, '')),
        root,
      );
    const line = h(
      'p',
      { class: 'translate-address' },
      h('code', {}, root),
      parts.map((part, i) => [
        i === 0 && root === '/' ? null : h('span', { class: 'muted' }, '/'),
        part.fixed ? h('code', {}, part.fixed) : part.input,
      ]),
    );
    const notes = h('div', { 'aria-live': 'polite' });
    const machine =
      isPage && C.ai.can(site, 'translate') ? h('input', { type: 'checkbox', 'data-field': 'pretranslate' }) : null;
    const show = (current) => {
      const folders = current.folders.filter((folder) => folder.state !== 'translated');
      put(
        clear(notes),
        current.problems.length
          ? h(
              'ul',
              { class: 'problems' },
              current.problems.map((p) => h('li', {}, api.message(p))),
            )
          : null,
        folders.length
          ? h(
              'ul',
              { class: 'muted small' },
              folders.map((folder) => {
                const names = { path: h('code', {}, folder.path), original: h('code', {}, folder.original) };
                return h(
                  'li',
                  {},
                  folder.state === 'new'
                    ? tf('New folder {path}, the version of {original}', names)
                    : tf('{path} becomes the version of {original}', names),
                );
              }),
            )
          : null,
        h(
          'p',
          { class: 'muted small' },
          isPage
            ? t(
                'The translation starts with the texts of the page; what is the same in every language (dates, images, links) it takes from the original.',
              )
            : t('Its pages are translated one by one; lists of the folder in this language show the translated ones.'),
        ),
      );
      dlg.setActions(actions(current.problems.length > 0));
    };
    const check = debounce(async () => {
      try {
        show(await api.translate({ source: from, lang, target: address(), dry_run: true }));
      } catch (e) {
        ui.reportError(e, t('Translate'));
      }
    }, 250);
    const actions = (blocked) => [
      { label: t('Cancel'), onClick: (close) => close(null) },
      {
        label: t('Translate'),
        kind: 'primary',
        disabled: blocked,
        onClick: async (close) => {
          try {
            const made = await api.translate({ source: from, lang, target: address() });
            ui.toast(t('Translation made.'), 'success');
            if (machine && machine.checked) {
              await C.ai.run(t('Pre-translating'), (signal) =>
                api.pretranslate({ path: made.path, only: 'all' }, signal),
              );
            }
            close(made.path);
          } catch (e) {
            if (e instanceof api.ApiError && e.data && e.data.problems) show(e.data);
            else ui.reportError(e, t('Translate'));
          }
        },
      },
    ];
    const dlg = ui.modal({
      title: t('Translate into {lang}', { lang: label }),
      wide: true,
      content: [
        h('p', {}, t('The translation will be at:')),
        line,
        notes,
        machine
          ? h(
              'label',
              { class: 'check' },
              machine,
              ' ',
              t('Pre-translate the texts with the AI service'),
              h('span', { class: 'muted small' }, ' – ', t('into your draft of the translation, for you to check')),
            )
          : null,
      ],
      actions: actions(false),
    });
    for (const part of parts) if (part.input) part.input.addEventListener('input', check);
    show(plan);
    return dlg.closed;
  }

  C.translate = { open };
})();
