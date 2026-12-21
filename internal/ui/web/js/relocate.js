// Copy, duplicate, rename and move: one dialog for pages, media files and whole folders.
//
// The dialog shows what an operation would do before it does it: every change of the inputs triggers a "dry run" on the
// server, and the answer (files, pages that will be updated, conflicts, warnings) is shown live. The confirm button is
// only active when the server says the operation can be carried out.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, siteLabel, state, t, tf, tn, ui } = C;

  // Shorten a resource path for display: "/sites/blog/posts/a.yaml" → "/posts/a.yaml".
  const inSite = (site, resourcePath) =>
    resourcePath.startsWith(site.root + '/') ? resourcePath.slice(site.root.length) : resourcePath;

  const MODES = {
    duplicate: {
      label: t('Duplicate'),
      confirm: t('Duplicate'),
      done: t('Duplicated.'),
      hint: t('Creates a copy next to the original.'),
    },
    copy: {
      label: t('Copy to …'),
      confirm: t('Copy'),
      done: t('Copied.'),
      hint: t('Creates a copy at any place, also in another site.'),
    },
    move: {
      label: t('Rename / Move'),
      confirm: t('Move'),
      done: t('Moved.'),
      hint: t('Changes the name or the place. The address changes; references of other pages are updated if you want.'),
    },
  };

  // Where a copy goes by default: next to the original, with "-copy" (in the language of the UI) added to the name.
  function copyAddress(address, isPage) {
    const suffix = t('-copy');
    const dot = isPage ? -1 : address.lastIndexOf('.');
    const slash = address.lastIndexOf('/');
    return dot > slash ? address.slice(0, dot) + suffix + address.slice(dot) : address + suffix;
  }

  // Where the translations of the original now at to would go: [{lang, from, to}] (resource paths), empty when it has
  // none to move.
  async function translationMoves(site, to) {
    if ((site.languages || []).length < 2 || /\/index\.ya?ml$/.test(to)) return [];
    let doc, listed;
    try {
      [doc, listed] = await Promise.all([api.model(to), api.translations(site.name)]);
    } catch {
      return [];
    }
    const tr = doc.translation;
    if (!tr || tr.original) return [];
    const folderVersions = (listed.folders || {})[C.dirName(to)] || {};
    const moves = [];
    for (const [lang, version] of Object.entries(tr.versions)) {
      if (lang === tr.lang || !version || !folderVersions[lang]) continue;
      const target = folderVersions[lang] + '/' + C.baseName(version);
      if (target !== version) moves.push({ lang, from: version, to: target });
    }
    return moves;
  }

  // After originals moved (targets: where they are now): their translations can move along, each into the version of
  // the page's new folder in its language (where that folder has one), with its own name. The editor ticks which.
  async function moveTranslations(site, targets) {
    const found = [];
    for (const to of targets) found.push(await translationMoves(site, to));
    const moves = found.flat();
    if (!moves.length) return;
    const pages = found.filter((list) => list.length).length;
    const boxes = moves.map((move) =>
      h(
        'label',
        { class: 'check' },
        h('input', { type: 'checkbox', checked: true, 'data-lang': move.lang }),
        ' ',
        move.lang.toUpperCase(),
        ' ',
        h('code', {}, inSite(site, move.from)),
        ' → ',
        h('code', {}, inSite(site, move.to)),
      ),
    );
    const chosen = await ui.modal({
      title: t('Move the translations as well?'),
      content: [
        h(
          'p',
          {},
          tn(
            pages,
            'The page has translations. Each can move into the version of its new folder in its language.',
            'The pages have translations. Each can move into the version of its new folder in its language.',
          ),
        ),
        h('div', { class: 'stack' }, boxes),
      ],
      actions: [
        { label: t('Leave them where they are'), onClick: (close) => close(null) },
        {
          label: t('Move'),
          kind: 'primary',
          onClick: (close) => close(moves.filter((_, i) => boxes[i].querySelector('input').checked)),
        },
      ],
    }).closed;
    for (const move of chosen || []) {
      try {
        await api.moveFiles({ source: move.from, target: move.to, update_references: true, dry_run: false });
      } catch (e) {
        if (!(e instanceof api.ApiError)) throw e;
        ui.errorDialog(t('{action} is not possible', { action: MODES.move.confirm }), e);
        return;
      }
    }
    if (chosen && chosen.length)
      ui.toast(tn(chosen.length, 'Translation moved.', '{n} translations moved.'), 'success');
  }

  /**
   * Opens the dialog.
   *   site:   the site object (name, root)
   *   path:   resource path of the page, media file or folder ("/sites/blog/posts/a.yaml")
   *   isDir:  the path is a folder
   *   title:  title of the page (for the default title of a copy)
   *   mode:   "duplicate" | "copy" | "move"
   *   onDone: called with { mode, from, to, plan } after the operation went through
   */
  function open(options) {
    const { site, path, isDir } = options;
    const isPage = !isDir && /\.ya?ml$/.test(path);
    const extension = isPage ? /\.ya?ml$/.exec(path)[0] : '';
    const sourceAddress = isPage ? inSite(site, path).slice(0, -extension.length) : inSite(site, path);
    let mode = options.mode || 'duplicate';

    // ---- inputs --------------------------------------------------------------------------------
    const addressLabel = isPage ? t('New address') : isDir ? t('New folder path') : t('New path');
    const siteSelect = h(
      'select',
      { 'aria-label': t('Target site'), 'data-field': 'site' },
      state.sites.map((s) => h('option', { value: s.name, selected: s.name === site.name }, siteLabel(s))),
    );
    const addressInput = h('input', {
      type: 'text',
      spellcheck: 'false',
      autocapitalize: 'none',
      autocomplete: 'off',
      'aria-label': addressLabel,
      'data-field': 'address',
    });
    const titleInput = h('input', {
      type: 'text',
      'aria-label': t('Title of the copy'),
      'data-field': 'title',
      value: t('{title} (copy)', { title: options.title || '' }),
    });
    const updateReferences = h('input', { type: 'checkbox', checked: true, 'data-field': 'update-references' });
    const leaveRedirect = h('input', { type: 'checkbox', 'data-field': 'leave-redirect' });
    const retargetInside = h('input', { type: 'checkbox', checked: true, 'data-field': 'retarget' });
    const preview = h('div', { class: 'relocate-preview', 'aria-live': 'polite', 'data-preview': '1' });

    const modeRadios = Object.entries(MODES).map(([id, info]) =>
      h(
        'label',
        { class: 'check relocate-mode' },
        h('input', {
          type: 'radio',
          name: 'relocate-mode',
          value: id,
          checked: id === mode,
          onchange: () => setMode(id),
        }),
        ' ',
        h('strong', {}, info.label),
      ),
    );
    const modeHint = h('p', { class: 'muted small' });

    const titleRow = h('label', { class: 'stack' }, t('Title of the copy'), titleInput);
    const siteRow = h('label', { class: 'stack' }, t('Target site'), siteSelect);
    const referencesRow = h(
      'label',
      { class: 'check' },
      updateReferences,
      ' ',
      t('Adjust the references of other pages so that they keep pointing at the target'),
    );
    const redirectRow = h(
      'label',
      { class: 'check' },
      leaveRedirect,
      ' ',
      isDir
        ? t(
            'Leave a redirect at the old address of the folder, for every address below it too (bookmarks and search engines keep finding its pages)',
          )
        : t('Leave a redirect at the old address (bookmarks and search engines keep finding the page)'),
    );
    const retargetRow = h(
      'label',
      { class: 'check' },
      retargetInside,
      ' ',
      t('Point references between the copied pages at the copies'),
    );

    // ---- state ---------------------------------------------------------------------------------
    let plan = null; // the last dry-run answer that belongs to the current inputs
    let failure = ''; // or the reason why there is none
    let sequence = 0; // answers of outdated requests are ignored
    let timer = null;
    let working = false;

    const siteNamed = (name) => state.sites.find((s) => s.name === name) || site;
    const targetSite = () => (mode === 'move' ? site : siteNamed(siteSelect.value));
    const cleanAddress = () => {
      let address = addressInput.value.trim();
      if (address && !address.startsWith('/')) address = '/' + address;
      return address.replace(/\/+$/, '');
    };
    const targetPath = () => targetSite().root + cleanAddress() + (isPage ? extension : '');

    function request(dryRun) {
      const body = { source: path, target: targetPath(), dry_run: dryRun };
      if (mode === 'move') {
        body.update_references = updateReferences.checked;
        body.leave_redirect = leaveRedirect.checked && (isPage || isDir);
        return api.moveFiles(body);
      }
      if (isPage) body.new_title = titleInput.value;
      if (isDir) body.retarget_inside_copy = retargetInside.checked;
      return api.copyFiles(body);
    }

    function setMode(next) {
      mode = next;
      modeHint.textContent = MODES[mode].hint;
      if (mode === 'move') {
        siteSelect.value = site.name;
        addressInput.value = sourceAddress;
      } else if (!addressInput.value || addressInput.value === sourceAddress)
        addressInput.value = copyAddress(sourceAddress, isPage);
      siteRow.hidden = mode !== 'copy';
      titleRow.hidden = !(isPage && mode !== 'move');
      referencesRow.hidden = mode !== 'move';
      redirectRow.hidden = !(mode === 'move' && (isPage || isDir));
      retargetRow.hidden = !(mode !== 'move' && isDir);
      for (const radio of modeRadios)
        radio.querySelector('input').checked = radio.querySelector('input').value === mode;
      refresh();
    }

    // ---- dry run and its display ---------------------------------------------------------------
    function refresh() {
      clearTimeout(timer);
      plan = null;
      failure = '';
      const address = cleanAddress();
      if (!address) {
        failure = t('Please enter a name.');
        render();
        return;
      }
      if (!/^\/[A-Za-z0-9_\-./~%]+$/.test(address)) {
        failure = t('Allowed are letters, digits and _ - . / (no spaces or accented letters).');
        render();
        return;
      }
      if (targetPath() === path) {
        failure = t('That is the current place. Change the name or the folder.');
        render();
        return;
      }
      const mine = ++sequence;
      working = true;
      render();
      timer = setTimeout(async () => {
        try {
          const answer = await request(true);
          if (mine !== sequence) return;
          plan = answer;
        } catch (e) {
          if (mine !== sequence) return;
          if (!(e instanceof api.ApiError)) throw e;
          failure = e.message;
        } finally {
          if (mine === sequence) {
            working = false;
            render();
          }
        }
      }, 250);
    }

    function renderPlan(answer) {
      const parts = [];
      const target = h('code', {}, inSite(targetSite(), targetPath()));
      const files = tn(answer.total_files, '{n} file', '{n} files');
      const moving = mode === 'move';
      const summary = isDir
        ? moving
          ? tf('The folder with {files} will be moved to {target}.', { files, target })
          : tf('The folder with {files} will be copied to {target}.', { files, target })
        : isPage
          ? moving
            ? tf('The page will be moved to {target}.', { target })
            : tf('The page will be copied to {target}.', { target })
          : moving
            ? tf('The file will be moved to {target}.', { target })
            : tf('The file will be copied to {target}.', { target });
      parts.push(h('p', { class: 'relocate-summary' }, summary));
      if (answer.conflicts.length)
        parts.push(
          h(
            'div',
            { class: 'banner error', role: 'alert', 'data-kind': 'conflicts' },
            h('strong', {}, t('This does not work:')),
            h(
              'ul',
              {},
              answer.conflicts.map((c) => h('li', {}, api.message(c))),
            ),
          ),
        );
      if (answer.blocked.length)
        parts.push(
          h(
            'div',
            { class: 'banner error', role: 'alert', 'data-kind': 'blocked' },
            h(
              'ul',
              {},
              answer.blocked.map((b) => h('li', {}, api.message(b))),
            ),
          ),
        );
      if (answer.rewrites.length) {
        const items = answer.rewrites.map((rewrite) =>
          h(
            'li',
            { 'data-page': rewrite.path },
            h('code', {}, inSite(site, rewrite.path)),
            ' ',
            h(
              'small',
              { class: 'muted' },
              rewrite.changes
                .slice(0, 3)
                .map((change) => change.from + ' → ' + change.to)
                .join(' · '),
              rewrite.changes.length > 3 ? ' …' : '',
            ),
          ),
        );
        parts.push(
          h(
            'div',
            { class: 'relocate-rewrites', 'data-kind': 'rewrites' },
            h(
              'strong',
              {},
              tn(answer.rewrites.length, '{n} other page will be adjusted:', '{n} other pages will be adjusted:'),
            ),
            items.length > 5 ? h('details', {}, h('summary', {}, t('Show')), h('ul', {}, items)) : h('ul', {}, items),
          ),
        );
      } else if (mode === 'move' && updateReferences.checked) {
        parts.push(h('p', { class: 'muted small' }, t('No other page refers to it.')));
      }
      if (answer.redirect) parts.push(h('p', { class: 'muted small' }, t('A redirect stays at the old place.')));
      for (const warning of answer.warnings)
        parts.push(h('div', { class: 'banner warn', 'data-kind': 'warning' }, api.message(warning)));
      return parts;
    }

    function render() {
      clear(preview);
      if (failure) preview.append(h('p', { class: 'banner error', role: 'alert', 'data-kind': 'failure' }, failure));
      else if (plan) preview.append(...renderPlan(plan));
      else if (working) preview.append(h('p', { class: 'muted' }, t('Checking …')));
      dialog.setActions([
        { label: t('Cancel'), onClick: (close) => close(null) },
        {
          label: MODES[mode].confirm,
          kind: 'primary',
          disabled: !plan || plan.conflicts.length > 0 || plan.blocked.length > 0 || working,
          onClick: confirm,
        },
      ]);
    }

    async function confirm(close) {
      try {
        const result = await request(false);
        close(result);
        const warnings =
          result.warnings && result.warnings.length ? ' ' + result.warnings.map(api.message).join(' ') : '';
        ui.toast(MODES[mode].done + warnings, warnings ? 'info' : 'success');
        const to = targetPath();
        if (mode === 'move' && isPage && targetSite() === site) await moveTranslations(site, [to]);
        if (options.onDone) options.onDone({ mode, from: path, to, plan: result });
      } catch (e) {
        if (!(e instanceof api.ApiError)) throw e;
        ui.errorDialog(t('{action} is not possible', { action: MODES[mode].confirm }), e);
      }
    }

    for (const input of [addressInput, titleInput, siteSelect, updateReferences, leaveRedirect, retargetInside]) {
      input.addEventListener(input === addressInput || input === titleInput ? 'input' : 'change', refresh);
    }

    const kind = isDir ? t('Folder') : isPage ? t('Page') : t('File');
    const dialog = ui.modal({
      title: t('{kind} “{name}”', { kind, name: inSite(site, path).replace(/^\//, '') }),
      wide: true,
      persistent: true,
      content: [
        h('div', { class: 'relocate-modes', role: 'radiogroup', 'aria-label': t('What should happen?') }, modeRadios),
        modeHint,
        siteRow,
        h('label', { class: 'stack' }, addressLabel, addressInput),
        titleRow,
        referencesRow,
        redirectRow,
        retargetRow,
        preview,
      ],
      actions: [],
    });
    setMode(mode);
    addressInput.focus();
    addressInput.select();
    return dialog;
  }

  /**
   * Moves or copies the entries chosen in a list into one folder, each keeping its name. The server plans each as for
   * the dialog above, and the dialog shows all of it before anything happens.
   *   site:    the site they lie in
   *   entries: [{path, isDir}] with their resource paths
   *   mode:    "move" | "copy"
   * Resolves to true once something was moved or copied.
   */
  async function openMany(options) {
    const { site, entries } = options;
    const moving = options.mode === 'move';
    const isPage = (entry) => !entry.isDir && /\.ya?ml$/.test(entry.path);
    const siteSelect = h(
      'select',
      { 'aria-label': t('Target site'), 'data-field': 'site' },
      state.sites.map((s) => h('option', { value: s.name, selected: s.name === site.name }, siteLabel(s))),
    );
    const folderList = h('datalist', { id: 'relocate-folders' });
    const folderInput = h('input', {
      type: 'text',
      spellcheck: 'false',
      autocapitalize: 'none',
      autocomplete: 'off',
      placeholder: '/',
      list: 'relocate-folders',
      'aria-label': t('Target folder'),
      'data-field': 'folder',
    });
    const updateReferences = h('input', { type: 'checkbox', checked: true, 'data-field': 'update-references' });
    const leaveRedirect = h('input', { type: 'checkbox', 'data-field': 'leave-redirect' });
    const preview = h('div', { class: 'relocate-preview', 'aria-live': 'polite', 'data-preview': '1' });

    let plans = null; // the last dry-run answers that belong to the inputs, one for each entry
    let failure = '';
    let sequence = 0;
    let timer = null;
    let working = false;

    const targetSite = () => (moving ? site : state.sites.find((s) => s.name === siteSelect.value) || site);
    const cleanFolder = () => {
      let folder = folderInput.value.trim().replace(/\/+$/, '');
      if (folder && !folder.startsWith('/')) folder = '/' + folder;
      return folder;
    };
    const targetOf = (entry) => targetSite().root + cleanFolder() + '/' + C.baseName(entry.path);
    function request(entry, dryRun) {
      const body = { source: entry.path, target: targetOf(entry), dry_run: dryRun };
      if (!moving) return api.copyFiles(body);
      body.update_references = updateReferences.checked;
      body.leave_redirect = leaveRedirect.checked && (isPage(entry) || entry.isDir);
      return api.moveFiles(body);
    }

    // the folders of the target site to choose from; a folder that is not there yet is typed
    async function offerFolders() {
      try {
        const data = await C.pickers.load(targetSite());
        const items = [...data.pages.map((page) => ({ path: page.rel })), ...data.media.map((m) => ({ path: m.path }))];
        clear(folderList).append(...C.fileTree.of(items).folders.map((f) => h('option', { value: f.path })));
      } catch {
        clear(folderList);
      }
    }

    function refresh() {
      clearTimeout(timer);
      plans = null;
      failure = '';
      if (!folderInput.value.trim()) failure = t('Choose the target folder.');
      else if (cleanFolder() && !/^\/[A-Za-z0-9_\-./~%]+$/.test(cleanFolder()))
        failure = t('Allowed are letters, digits and _ - . / (no spaces or accented letters).');
      else if (entries.every((entry) => targetOf(entry) === entry.path))
        failure = t('The entries are there already. Choose another folder.');
      if (failure) {
        render();
        return;
      }
      const mine = ++sequence;
      working = true;
      render();
      timer = setTimeout(async () => {
        const answers = await Promise.all(
          entries.map((entry) =>
            request(entry, true).catch((e) => {
              if (!(e instanceof api.ApiError)) throw e;
              return { failure: e.message };
            }),
          ),
        );
        if (mine !== sequence) return;
        plans = answers;
        working = false;
        render();
      }, 250);
    }

    const problemsOf = (answer) =>
      answer.failure ? [answer.failure] : [...answer.conflicts, ...answer.blocked].map((m) => api.message(m));

    function renderPlans() {
      const target = h('code', {}, cleanFolder() || '/');
      const count = tn(entries.length, '{n} entry', '{n} entries');
      const parts = [
        h(
          'p',
          { class: 'relocate-summary' },
          moving
            ? tf('Moves {entries} to {target}.', { entries: count, target })
            : tf('Copies {entries} to {target}.', { entries: count, target }),
        ),
      ];
      const items = entries.map((entry, i) => {
        const problems = problemsOf(plans[i]);
        return h(
          'li',
          { 'data-source': entry.path, class: problems.length ? 'failed' : null },
          h('code', {}, inSite(site, entry.path)),
          ' → ',
          h('code', {}, inSite(targetSite(), targetOf(entry))),
          problems.length
            ? h(
                'ul',
                { class: 'danger-text', 'data-kind': 'problems' },
                problems.map((problem) => h('li', {}, problem)),
              )
            : null,
        );
      });
      parts.push(h('ul', { class: 'restore-list relocate-many' }, items));
      const rewrites = plans.reduce((sum, answer) => sum + ((answer.rewrites || []).length || 0), 0);
      if (rewrites)
        parts.push(
          h(
            'p',
            { class: 'muted small', 'data-kind': 'rewrites' },
            tn(rewrites, '{n} other page will be adjusted.', '{n} other pages will be adjusted.'),
          ),
        );
      for (const warning of plans.flatMap((answer) => answer.warnings || []))
        parts.push(h('div', { class: 'banner warn', 'data-kind': 'warning' }, api.message(warning)));
      return parts;
    }

    function render() {
      clear(preview);
      if (failure) preview.append(h('p', { class: 'banner error', role: 'alert', 'data-kind': 'failure' }, failure));
      else if (plans) preview.append(...renderPlans());
      else if (working) preview.append(h('p', { class: 'muted' }, t('Checking …')));
      dialog.setActions([
        { label: t('Cancel'), onClick: (close) => close(false) },
        {
          label: moving ? MODES.move.confirm : MODES.copy.confirm,
          kind: 'primary',
          disabled: !plans || working || plans.some((answer) => problemsOf(answer).length),
          onClick: confirm,
        },
      ]);
    }

    // One after the other: what an earlier one changed (a page it moved) a later one plans anew.
    async function confirm(close) {
      let done = 0;
      const moved = [];
      for (const entry of entries) {
        try {
          await request(entry, false);
        } catch (e) {
          if (!(e instanceof api.ApiError)) throw e;
          close(done > 0);
          if (done) toastDone(done);
          const name = C.baseName(entry.path);
          ui.errorDialog(
            moving ? t('“{name}” cannot be moved', { name }) : t('“{name}” cannot be copied', { name }),
            e,
          );
          return;
        }
        done++;
        if (isPage(entry)) moved.push(targetOf(entry));
      }
      close(true);
      toastDone(done);
      if (moving) await moveTranslations(site, moved);
    }
    const toastDone = (done) =>
      ui.toast(
        moving
          ? tn(done, '{n} entry moved.', '{n} entries moved.')
          : tn(done, '{n} entry copied.', '{n} entries copied.'),
        'success',
      );

    folderInput.addEventListener('input', refresh);
    for (const input of [updateReferences, leaveRedirect]) input.addEventListener('change', refresh);
    siteSelect.addEventListener('change', () => {
      offerFolders();
      refresh();
    });

    const dialog = ui.modal({
      title: moving
        ? tn(entries.length, 'Move {n} entry', 'Move {n} entries')
        : tn(entries.length, 'Copy {n} entry', 'Copy {n} entries'),
      wide: true,
      persistent: true,
      content: [
        moving ? null : h('label', { class: 'stack' }, t('Target site'), siteSelect),
        h('label', { class: 'stack' }, t('Target folder'), folderInput),
        folderList,
        moving
          ? h(
              'label',
              { class: 'check' },
              updateReferences,
              ' ',
              t('Adjust the references of other pages so that they keep pointing at the target'),
            )
          : null,
        moving
          ? h(
              'label',
              { class: 'check' },
              leaveRedirect,
              ' ',
              t('Leave a redirect at each old address (bookmarks and search engines keep finding the pages)'),
            )
          : null,
        preview,
      ].filter(Boolean),
      actions: [],
    });
    refresh();
    offerFolders();
    folderInput.focus();
    return (await dialog.closed) === true;
  }

  /**
   * The entries of a "More" menu for a page, a media file or a folder. Pages that are not copyable on their own (the
   * home page, the settings and the navigation, folder pages named index.yaml) get no entries: the folder is what gets
   * copied or moved.
   */
  // The items of the "More" menu of a page, a medium or a folder. The server's rules are the same: the site settings
  // (_site.yaml) and the navigation (_navigation.yaml) cannot be copied or moved; the home page (index.yaml in the site
  // root) can be copied but not moved. options.extra adds items of the caller (for instance "Undo changes").
  function menuItems(options) {
    const root = (options.site && options.site.root) || '';
    const relative = options.path.startsWith(root + '/') ? options.path.slice(root.length) : options.path;
    const settingsFile = !options.isDir && /^\/_(site|navigation)\.ya?ml$/.test(relative);
    const homePage = !options.isDir && /^\/index\.ya?ml$/.test(relative);
    const items = settingsFile
      ? []
      : Object.entries(MODES).map(([mode, info]) => {
          const refused = mode === 'move' && homePage;
          return {
            id: mode,
            label: info.label + (mode === 'move' ? ' …' : ''),
            disabled: refused,
            title: refused ? t('The home page can be copied, but not moved or renamed.') : null,
            onClick: () => open({ ...options, mode }),
          };
        });
    return items.concat(options.extra || []);
  }

  C.relocate = { open, openMany, menuItems };
})();
