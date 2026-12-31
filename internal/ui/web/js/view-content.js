// Content: browse folders and pages of a site, create new pages, upload media, delete.
(function () {
  'use strict';
  const C = window.Camus;
  const {
    access,
    api,
    baseName,
    changeNote,
    clear,
    copyText,
    currentSite,
    deleteFlow,
    dirName,
    draftChip,
    encPath,
    partOf,
    h,
    icon,
    joinPath,
    localInput,
    newFolder,
    noSite,
    openURL,
    pickers,
    peopleLetChange,
    put,
    relocate,
    restore,
    siteByName,
    slug,
    t,
    tf,
    tn,
    todayISO,
    ui,
    uploadFiles,
  } = C;
  C.views = C.views || {};

  const MEDIA_EXT = /\.(png|jpe?g|gif|webp|avif|svg|ico|mp4|webm|mov|mp3|ogg|wav|m4a|pdf|txt|csv)$/i;
  const IMAGE_EXT = /\.(png|jpe?g|gif|webp|svg)$/i;
  const isModel = (n) => /\.ya?ml$/i.test(n);
  const hidden = (n) => n.startsWith('_') || n.startsWith('.');
  const isIndex = (en) => !en.dir && /^index\.ya?ml$/i.test(en.name);

  // How the list of a folder is sorted, as the user chose it last in this browser: by the title (that of a page, of a
  // folder that of its own page, else the name), by the date (see orderOf) or by the name of the file, each way up or
  // down. Until one is chosen, each folder is sorted as its pages are best found ("auto", see orderOf).
  const SORT_KEY = 'camus.contentSort';
  const SORTS = ['title', 'date', 'file'];
  function sortChoice() {
    try {
      const chosen = JSON.parse(localStorage.getItem(SORT_KEY));
      if (chosen && SORTS.includes(chosen.by)) return { by: chosen.by, down: !!chosen.down };
    } catch {
      // nothing chosen yet, or nothing readable: the default
    }
    return { by: 'auto', down: false };
  }
  // YEAR: the name of a folder of a year, as the events of a program or the articles of an archive lie in them.
  const YEAR = /^\d{4}$/;
  // A date of a page (pageItem.Date: "2027-06-12" or "2027-06-12T19:00") as the UI writes dates.
  const dateText = (value) => (value.includes('T') ? C.fmtDate(value) : C.fmtDay(value));
  function rememberSort(choice) {
    try {
      localStorage.setItem(SORT_KEY, JSON.stringify(choice));
    } catch {
      // not remembered: it holds while the list is open
    }
  }
  // The page a site shows for an address it does not have, in its root (render.NotFoundFile on the server).
  const NOT_FOUND = '_404.yaml';

  // The people of a part of a site (a folder, a page or a file: kind), chosen in a dialog (see people.js): its managers
  // (only who runs the site names them: an administrator, or a manager of a site with people of its own) and its
  // editors (the managers of the part and of the folders around it as well); and whether it is hidden from everybody
  // else on the editorial server, with readers who see it without changing it. While nobody is named, the part has no
  // people of its own. True once saved.
  async function partPeopleDialog(site, part, kind) {
    let people;
    try {
      people = await api.partPeople(site.name, part);
    } catch (e) {
      ui.reportError(e, t('Loading the people'));
      return false;
    }
    const managerField = people.may_change_managers
      ? C.people.field('manager', people.managers, {
          label: t('Managers'),
          title: t('Choose the managers'),
          hint:
            kind === 'folder'
              ? t(
                  'Managers change what lies in the folder, publish it and decide about the requests for it, and name its editors.',
                )
              : t('Managers change it, publish it and decide about the requests for it, and name its editors.'),
        })
      : null;
    const editorField = C.people.field('editor', people.editors, {
      label: t('Editors'),
      title: t('Choose the editors'),
      hint:
        kind === 'folder'
          ? t('Editors change what lies in the folder; its managers publish it. They need the role “editor”.')
          : t('Editors change it; its managers publish it. They need the role “editor”.'),
    });
    // hidden: only its people see it here, besides those who run the site and the managers of the folders around it;
    // its readers as well, who change nothing
    const readerField = C.people.field('reader', people.readers, {
      label: t('Readers'),
      title: t('Choose the readers'),
      hint: t('Readers see it without changing it. They need the role “editor”.'),
    });
    const readers = h('div', { hidden: !people.hidden }, readerField.el);
    const hiddenBox = h('input', {
      type: 'checkbox',
      checked: !!people.hidden,
      'data-act': 'hidden',
      onchange: () => (readers.hidden = !hiddenBox.checked),
    });
    const hiding = h(
      'div',
      { class: 'stack' },
      h('label', { class: 'check' }, hiddenBox, ' ', h('strong', {}, t('Hidden from everybody else'))),
      h(
        'p',
        { class: 'muted small' },
        t(
          'Here in the editorial system only its people see it then, besides the administrators and the managers of the site and of the folders around it; for everybody else it is not there. The live site shows what is published of it as it shows any other page: who may see it there is set under “Who may see it”.',
        ),
      ),
      readers,
    );
    const titles = {
      folder: t('People of the folder {path}', { path: people.path }),
      page: t('People of the page {path}', { path: people.path }),
      file: t('People of the file {path}', { path: people.path }),
    };
    const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
    const dialog = ui.modal({
      title: titles[kind] || titles.file,
      wide: true,
      content: [
        h(
          'div',
          { class: 'stack', 'data-section': 'part-people' },
          h(
            'p',
            { class: 'muted small' },
            kind === 'folder'
              ? t(
                  'While nobody is named here, whoever works in the site changes the folder. Once somebody is, only they change what lies in it, besides the administrators and the managers of the site and of the folders around it; everybody else still sees it, unless it is hidden.',
                )
              : t(
                  'While nobody is named here, whoever works in the site changes it. Once somebody is, only they change it, besides the administrators and the managers of the site and of the folders around it; everybody else still sees it, unless it is hidden. It takes its people along when it moves.',
                ),
          ),
          managerField ? managerField.el : null,
          editorField.el,
          hiding,
        ),
        msg,
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(false) },
        {
          label: t('Save'),
          kind: 'primary',
          onClick: async (close) => {
            msg.hidden = true;
            try {
              await api.savePartPeople(site.name, {
                path: people.path,
                ...(managerField ? { managers: managerField.value() } : {}),
                editors: editorField.value(),
                hidden: hiddenBox.checked,
                readers: hiddenBox.checked ? readerField.value() : {},
                version: people.version,
              });
              await C.reloadSites();
              ui.toast(t('Saved.'), 'success');
              close(true);
            } catch (e) {
              put(clear(msg), e.message);
              msg.hidden = false;
            }
          },
        },
      ],
    });
    return (await dialog.closed) === true;
  }

  // The time from which the live site no longer shows the pages of a folder (offline_at in its metadata, see the
  // fields of the folders in the schema), chosen in a dialog. True once saved.
  async function folderOfflineDialog(site, dir) {
    const field = (site.folder_meta || []).find((f) => f.name === 'offline_at');
    let answer;
    try {
      answer = await api.meta(site.name, dir);
    } catch (e) {
      ui.reportError(e, t('Loading the metadata'));
      return false;
    }
    const values = { ...answer.meta };
    const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
    const dialog = ui.modal({
      title: t('Offline time of the folder {folder}', { folder: dir }),
      content: [
        h(
          'div',
          { 'data-section': 'folder-offline' },
          C.schemaEditor(
            values,
            { fields: field ? [field] : [] },
            { site: site.name, idPrefix: 'folder-offline-', onChange: () => {} },
          ),
        ),
        msg,
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(false) },
        {
          label: t('Save'),
          kind: 'primary',
          onClick: async (close) => {
            msg.hidden = true;
            if (values.offline_at === '' || values.offline_at == null) delete values.offline_at;
            try {
              await api.saveMeta(site.name, dir, values, answer.version);
              ui.toast(t('Saved.'), 'success');
              close(true);
            } catch (e) {
              put(clear(msg), e.message);
              msg.hidden = false;
            }
          },
        },
      ],
    });
    return (await dialog.closed) === true;
  }

  // The time from which the live site shows none of the pages and files of the site (meta.offline_at of its settings,
  // see access_api.go), chosen in a dialog like that of a folder; only a publisher of the site sets it. True once
  // saved.
  async function siteOfflineDialog(site) {
    const folderField = (site.folder_meta || []).find((f) => f.name === 'offline_at');
    let answer;
    try {
      answer = await api.siteOffline(site.name);
    } catch (e) {
      ui.reportError(e, t('Loading the settings of the site'));
      return false;
    }
    const values = answer.offline_at ? { offline_at: answer.offline_at } : {};
    const field = {
      ...(folderField || { name: 'offline_at', type: 'datetime' }),
      label: t('Offline from'),
      help: t(
        'From this time the live site no longer shows any page or file of the site, by itself: every address answers “gone”, and the sitemap and the search name nothing. A folder or a page with an earlier time goes earlier. Everything stays here, where the time can be moved or removed. Like every change, the time counts once it is published.',
      ),
    };
    const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
    const dialog = ui.modal({
      title: t('Offline time of the site {site}', { site: site.name }),
      content: [
        h(
          'div',
          { 'data-section': 'site-offline' },
          C.schemaEditor(
            values,
            { fields: [field] },
            { site: site.name, idPrefix: 'site-offline-', onChange: () => {} },
          ),
        ),
        msg,
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(false) },
        {
          label: t('Save'),
          kind: 'primary',
          onClick: async (close) => {
            msg.hidden = true;
            try {
              await api.setSiteOffline(site.name, values.offline_at ? String(values.offline_at) : null);
              ui.toast(t('Saved.'), 'success');
              close(true);
            } catch (e) {
              put(clear(msg), e.message);
              msg.hidden = false;
            }
          },
        },
      ],
    });
    return (await dialog.closed) === true;
  }

  // Preset of a field according to the schema: the default value, otherwise empty (required fields stay visibly empty).
  // Three defaults are filled in here: "today" (the day the page is created), "now" (the minute it is created, for a
  // date with a time) and "here" (the folder it is created in, which a list page usually shows).
  function schemaDefault(field, publicDir) {
    if (field.default === 'today' && (field.type === 'date' || field.type === 'datetime')) return todayISO();
    if (field.default === 'now' && field.type === 'datetime') return localInput(Date.now());
    if (field.default === 'here' && field.type === 'directory') return publicDir || '/';
    if (field.default !== undefined && field.default !== null) return field.default;
    if (field.type === 'boolean') return false;
    if (['tags', 'references', 'elements', 'list'].includes(field.type)) return [];
    if (field.type === 'object') return {};
    return '';
  }

  // What the fields of a type require or preset: required fields (empty) and fields with a default. Everything optional
  // only appears in the editor, so the file stays lean.
  function presets(defs, publicDir) {
    const out = {};
    for (const def of defs || [])
      if (def.required || (def.default !== undefined && def.default !== null))
        out[def.name] = schemaDefault(def, publicDir);
    return out;
  }

  // A new page: its fields and metadata come from the schema of its type (the core's or the theme's). A type without a
  // schema (one the theme only has a view for) starts with empty fields and the shared metadata. values are those of
  // fields given already (the page the help assistant proposed, see ai.js), in the order of the schema.
  function skeleton({ type, title, publicDir, schema, sharedMeta, values = {} }) {
    const page = { type, title };
    const meta = presets(schema ? schema.meta : sharedMeta, publicDir);
    if (Object.keys(meta).length) page.meta = meta;
    const preset = presets(schema && schema.fields, publicDir);
    page.fields = {};
    for (const def of (schema && schema.fields) || []) {
      if (Object.hasOwn(values, def.name)) page.fields[def.name] = values[def.name];
      else if (Object.hasOwn(preset, def.name)) page.fields[def.name] = preset[def.name];
    }
    return page;
  }
  C.pageSkeleton = skeleton;

  async function contentView(root, params) {
    const site = siteByName(params.site) || currentSite();
    if (!site) {
      root.append(noSite());
      return;
    }
    const dir = params.dir ? '/' + params.dir.replace(/^\/+|\/+$/g, '') : '';
    const full = (name) => joinPath(site.root, dir, name);
    // the types of the pages of this folder, as the list last showed them: a new page is offered the most frequent
    let typesHere = [];
    const list = h('div', { class: 'file-list' });
    // The entries chosen (resource paths), and the bar that deletes, moves or copies all of them at once. They are
    // chosen as in a file manager and a mail app (see choose): the icon of an entry turns into a check mark. The bar
    // stands below the list, so that the rows do not move when it comes (app.css keeps it in the window).
    const selected = new Set();
    let pickable = []; // the paths of the entries shown that can be chosen, in the order of the list
    let anchor = null; // the entry a click with Shift counts from
    let pointer = 'mouse'; // what pressed last: a touch chooses one entry after another, as the icons do
    let swept = false; // the click that ends sweeping over the rows with the mouse chooses nothing more
    const selectionBar = h('div', {
      class: 'selection-bar content-selection',
      role: 'region',
      'aria-label': t('Selection'),
      hidden: true,
    });
    // who may see the folder on the live site, when not everybody
    const accessLine = h('div', { class: 'access-line' });
    // Who names the people of a part (the folder, or a page or a file in it): who runs the site, and the managers of
    // the parts with people of their own that hold it (see partPeopleDialog).
    const namesPeopleOf = (resourcePath) => {
      const around = partOf(site, resourcePath);
      return site.may_change_people || !!(around && around.may_change_people);
    };
    const namesPeople = !!dir && namesPeopleOf(joinPath(site.root, dir));
    const fileInput = h('input', {
      type: 'file',
      multiple: true,
      class: 'visually-hidden',
      'aria-label': t('Choose files'),
      onchange: async (e) => {
        if ((await uploadFiles(site.name, dir, [...e.target.files])).length) draw();
        e.target.value = '';
      },
    });

    // "New event", where events lie in the folder or below it (see new-event.js); the list says so once it is loaded
    let eventPlaces = [];
    const newEventButton = h(
      'button',
      {
        type: 'button',
        class: 'btn',
        'data-act': 'new-event',
        hidden: true,
        onclick: () => C.newEvent.dialog(site, eventPlaces),
      },
      t('New event'),
    );

    // The way to the folder begins with the site as the UI names it elsewhere (its title, else its name), then each
    // folder by the title of its page (see C.folderLabel), once the pages are loaded, by its name until then.
    const crumbs = h('nav', { class: 'breadcrumbs', 'aria-label': t('Path') });
    let pagesByPath = null; // the pages of the site by their paths, once loaded
    const folderName = (folderPath) => {
      const page =
        pagesByPath &&
        (pagesByPath.get(site.root + folderPath + '/index.yaml') ||
          pagesByPath.get(site.root + folderPath + '/index.yml'));
      return C.folderLabel(site, folderPath, page && page.title);
    };
    // the folders from the root of the site down to this one, as the path below the head and the dialogs name them
    const folderPaths = () =>
      dir
        .split('/')
        .filter(Boolean)
        .map((_, i, all) => '/' + all.slice(0, i + 1).join('/'));
    const folderTrail = () => folderPaths().map(folderName).join(' › ') || C.siteLabel(site);
    function drawTrail() {
      put(
        clear(crumbs),
        h('a', { href: '#/content/' + encodeURIComponent(site.name) }, C.siteLabel(site)),
        folderPaths().map((folderPath) => [
          h('span', { class: 'muted', 'aria-hidden': 'true' }, ' › '),
          h('a', { href: '#/content/' + encodeURIComponent(site.name) + encPath(folderPath) }, folderName(folderPath)),
        ]),
      );
    }
    drawTrail();
    put(
      root,
      h(
        'div',
        { class: 'page-head' },
        h('h1', {}, t('Content')),
        h(
          'div',
          { class: 'row' },
          h(
            'button',
            { type: 'button', class: 'btn primary', 'data-act': 'new-page', onclick: newPage },
            t('New page'),
          ),
          newEventButton,
          h(
            'button',
            { type: 'button', class: 'btn', 'data-act': 'new-folder', onclick: createFolder },
            t('New folder'),
          ),
          h('button', { type: 'button', class: 'btn', onclick: () => fileInput.click() }, t('Upload files')),
          folderMenu(),
          fileInput,
        ),
      ),
      crumbs,
      accessLine,
      peopleLetChange(joinPath(site.root, dir)) ? null : changeNote(joinPath(site.root, dir)),
      list,
      selectionBar,
    );
    list.addEventListener('pointerdown', (e) => (pointer = e.pointerType || 'mouse'));
    list.addEventListener('mousedown', sweep);
    list.addEventListener('click', choose);
    document.addEventListener('keydown', chooseByKey);

    // What a folder (folderDir, the root of the site for '') can be given besides its content: who may see it, who
    // changes it, where its pages go outside Camus, from when the live site no longer shows it. The same items stand in
    // the menu at the head of the folder and in the menu "More" of its row in the folder above; in the root of the
    // site they are those of the site. People are named for a folder only (peopleItems adds them to a row).
    function folderItems(folderDir, { people } = {}) {
      const items = [
        {
          id: 'access',
          label: t('Who may see it'),
          title: folderDir
            ? t('Who may see the folder {folder}', { folder: folderDir })
            : t('Who may see the site {site}', { site: site.name }),
          onClick: async () => {
            if (await access.dialog(site, folderDir)) draw();
          },
        },
      ];
      if (people)
        items.push({
          id: 'folder-people',
          label: t('People …'),
          title: t('Who changes the folder {folder}', { folder: folderDir }),
          onClick: async () => {
            if (await partPeopleDialog(siteByName(site.name) || site, folderDir, 'folder')) {
              Object.assign(site, siteByName(site.name) || {});
              draw();
            }
          },
        });
      if (folderDir && (site.channels || []).length)
        items.push({
          id: 'folder-channels',
          label: t('Channels …'),
          title: t('Where the pages of the folder {folder} go outside Camus', { folder: folderDir }),
          onClick: async () => {
            if (await C.channels.dialog(site, folderDir)) draw();
          },
        });
      if (folderDir)
        items.push({
          id: 'folder-offline',
          label: t('Offline from …'),
          title: t('From when the live site no longer shows the pages and files of the folder {folder}', {
            folder: folderDir,
          }),
          onClick: async () => {
            if (await folderOfflineDialog(site, folderDir)) draw();
          },
        });
      else if (site.publishes)
        items.push({
          id: 'site-offline',
          label: t('Offline from …'),
          title: t('From when the live site no longer shows any page or file of the site {site}', { site: site.name }),
          onClick: async () => {
            if (await siteOfflineDialog(site)) draw();
          },
        });
      return items;
    }

    // The menu at the head of the folder, beside the buttons that make something in it: of the site in its root.
    function folderMenu() {
      return ui.menu(dir ? t('Folder') : t('Site'), folderItems(dir, { people: namesPeople }), {
        id: 'folder',
        class: 'folder-menu',
        title: dir
          ? t('More for the folder {folder}', { folder: dir })
          : t('More for the site {site}', { site: site.name }),
      });
    }

    // drag & drop onto the whole list
    list.addEventListener('dragover', (e) => {
      e.preventDefault();
      list.classList.add('drop');
    });
    list.addEventListener('dragleave', () => list.classList.remove('drop'));
    list.addEventListener('drop', async (e) => {
      e.preventDefault();
      list.classList.remove('drop');
      const files = [...(e.dataTransfer ? e.dataTransfer.files : [])];
      if (files.length && (await uploadFiles(site.name, dir, files)).length) draw();
    });

    async function createFolder() {
      const made = await newFolder(site, dir);
      if (made) location.hash = '#/content/' + encodeURIComponent(site.name) + encPath(made);
    }

    // Delete a folder with everything in it (folder, with its name), or the entries chosen in the list (paths). The
    // server says first what that is and whether pages that stay still refer to it; the deletion only goes ahead when
    // none does (the protection a single page has, for all of it).
    const deleteFolder = (folder, name) => deleteMany({ folder, name });
    async function deleteMany({ folder, name, paths }) {
      const several = !folder;
      const ask = (dryRun) => (several ? api.deleteFiles(paths, dryRun) : api.deleteFolder(folder, dryRun));
      const title = several ? tn(paths.length, 'Delete {n} entry', 'Delete {n} entries') : t('Delete folder');
      // the paths as the dialog names them: below the folder, or in the site
      const shown = (path) => (several ? path.slice(site.root.length) : path.slice(folder.length + 1));
      let plan;
      try {
        plan = await ask(true);
      } catch (e) {
        ui.reportError(e, title);
        return false;
      }
      const files = (n) => tn(n, '{n} file', '{n} files');
      const list = (items, render) =>
        h(
          'ul',
          { class: 'restore-list' },
          items.slice(0, 20).map((x) => h('li', {}, render(x))),
          items.length > 20 ? h('li', { class: 'muted' }, t('… and {n} more', { n: items.length - 20 })) : null,
        );
      const blockedBy = plan.referrers || [];
      const content = [];
      const counts = {
        files: h('strong', {}, files(plan.total_files)),
        pages: tn(plan.pages, '{n} page', '{n} pages'),
        others: tn(plan.media, '{n} other file', '{n} other files'),
      };
      if (several)
        content.push(
          h(
            'p',
            {},
            tf('To be deleted: {entries} with {files} ({pages}, {others}).', {
              entries: tn(paths.length, '{n} entry', '{n} entries'),
              ...counts,
            }),
          ),
          list(paths, (path) => h('code', {}, shown(path))),
        );
      else if (!plan.total_files)
        content.push(h('p', {}, t('The folder “{name}” is empty and will be removed.', { name })));
      else
        content.push(
          h(
            'p',
            {},
            tf('The folder “{name}” and everything in it will be deleted: {files} ({pages}, {others}).', {
              name,
              ...counts,
            }),
          ),
          list(plan.files, (f) => h('code', {}, shown(f))),
        );
      if (blockedBy.length) {
        content.push(
          h(
            'div',
            { class: 'restore-block', 'data-kind': 'referrers' },
            h(
              'strong',
              {},
              several
                ? t('Not possible yet: pages that stay refer to what is chosen.')
                : t('Not possible yet: pages outside the folder refer to it.'),
            ),
            list(blockedBy, (r) => [
              h('code', {}, shown(r.path)),
              ' ← ',
              r.from.map((f, i) => [i ? ', ' : '', h('code', {}, f.slice(site.root.length))]),
              r.unseen
                ? [r.from.length ? ', ' : '', tn(r.unseen, '{n} page you do not see', '{n} pages you do not see')]
                : null,
            ]),
            h(
              'p',
              { class: 'muted' },
              several
                ? t('Change these references, or choose the pages that refer to it as well.')
                : t('Change these references, or first delete the pages that refer to it.'),
            ),
          ),
        );
      }
      content.push(...deletionFacts(plan, several, list, blockedBy.length > 0));
      const confirmLabel = several
        ? plan.total_files
          ? t('Delete ({files})', { files: files(plan.total_files) })
          : t('Delete')
        : plan.total_files
          ? t('Delete folder ({files})', { files: files(plan.total_files) })
          : t('Remove folder');
      const done = (res) =>
        several
          ? C.trash.deletedAll(
              res.deleted || [],
              tn(paths.length, '{n} entry deleted ({files}).', '{n} entries deleted ({files}).', {
                files: files(res.total_files),
              }),
            )
          : C.trash.deleted(
              res,
              t('Folder “{name}” deleted ({files}).', { name, files: files(res.total_files) }),
              name,
            );
      const impossible = blockedBy.length > 0 || (plan.blocked || []).length > 0;
      const dlg = ui.modal({
        title,
        wide: true,
        content,
        actions: impossible
          ? [{ label: t('Close'), kind: 'primary', onClick: (close) => close(false) }]
          : [
              { label: t('Cancel'), onClick: (close) => close(false) },
              {
                label: confirmLabel,
                kind: 'danger',
                onClick: async (close) => {
                  try {
                    const res = await ask(false);
                    close(true);
                    if (C.updateBadge) C.updateBadge();
                    done(res);
                  } catch (e) {
                    close(false);
                    ui.reportError(e, title);
                  }
                },
              },
            ],
      });
      return (await dlg.closed) === true;
    }

    // What a deletion of a folder or of several entries (several) does besides: what keeps it from happening, the lists
    // that will show nothing, what is too large for the trash, and where it can be undone.
    function deletionFacts(plan, several, list, blocked) {
      const facts = [];
      if ((plan.blocked || []).length)
        facts.push(
          h(
            'div',
            { class: 'restore-block', 'data-kind': 'blocked' },
            h('strong', {}, t('Not possible:')),
            list(plan.blocked, (b) => api.message(b)),
          ),
        );
      if (plan.uses_unseen)
        facts.push(
          h(
            'p',
            { class: 'muted', 'data-info': 'uses-unseen' },
            several
              ? tn(
                  plan.uses_unseen,
                  '{n} page you do not see uses a folder chosen as the source of a list.',
                  '{n} pages you do not see use a folder chosen as the source of a list.',
                )
              : tn(
                  plan.uses_unseen,
                  '{n} page you do not see uses the folder as the source of a list.',
                  '{n} pages you do not see use the folder as the source of a list.',
                ),
          ),
        );
      if ((plan.uses || []).length) {
        facts.push(
          h(
            'div',
            { class: 'restore-block', 'data-kind': 'uses' },
            h(
              'strong',
              {},
              several
                ? tn(
                    plan.uses.length,
                    '{n} page uses a folder chosen as the source of a list',
                    '{n} pages use a folder chosen as the source of a list',
                  )
                : tn(
                    plan.uses.length,
                    '{n} page uses the folder as the source of a list',
                    '{n} pages use the folder as the source of a list',
                  ),
            ),
            ' ',
            tn(plan.uses.length, 'and it will show nothing afterwards:', 'and they will show nothing afterwards:'),
            list(plan.uses, (f) => h('code', {}, f.slice(site.root.length))),
          ),
        );
      }
      if (plan.total_files && !blocked && plan.too_large_for_trash)
        facts.push(
          h(
            'div',
            { class: 'restore-block', 'data-kind': 'too-large' },
            h('strong', {}, t('Too large for the trash:')),
            ' ',
            t('once deleted, what is not live yet is gone for good.'),
          ),
        );
      if (plan.total_files && !blocked)
        facts.push(
          h(
            'p',
            { class: 'muted small' },
            t(
              'This only changes the working tree. What is live already stays live until you publish; until then you can bring it back with “Restore” or “Undo changes”.',
            ) + (plan.too_large_for_trash ? '' : C.trash.note()),
          ),
        );
      return facts;
    }

    // likelyType is the type a new page of this folder most likely has, of those offered: the one most of its pages
    // have, else "page", else the first. The first alone was the first by name ("accessibility-statement" in the root).
    function likelyType(offered) {
      const counts = new Map();
      for (const typ of typesHere) if (offered.includes(typ)) counts.set(typ, (counts.get(typ) || 0) + 1);
      const [most] = [...counts].sort((x, y) => y[1] - x[1])[0] || [];
      return most || (offered.includes('page') ? 'page' : offered[0]);
    }

    function newPage() {
      const name = h('input', { type: 'text', placeholder: t('e.g. my-first-post'), 'aria-label': t('File name') });
      const title = h('input', { type: 'text', placeholder: t('Title of the page'), 'aria-label': t('Title') });
      const schemas = site.schemas || {};
      // a retired type makes no new pages (its pages keep it)
      const offered = (site.types || ['page']).filter((typ) => !(schemas[typ] && schemas[typ].retired));
      const labels = C.typeLabels(site, offered);
      const type = h(
        'select',
        { 'aria-label': t('Type') },
        offered.map((typ) => h('option', { value: typ }, labels.get(typ))),
      );
      type.value = likelyType(offered);
      const where = h('p', { class: 'muted' });
      const slugOf = () => slug(name.value || title.value);
      const update = () => {
        const cleanName = slugOf();
        const pub = cleanName ? joinPath(dir, cleanName.replace(/\/index$/, '')) : '';
        put(
          clear(where),
          cleanName
            ? tf('Address: {address} · File: {file}', {
                address: h('code', {}, pub),
                file: h('code', {}, joinPath(dir, cleanName) + '.yaml'),
              })
            : t('Enter a name or a title.'),
        );
      };
      name.addEventListener('input', update);
      title.addEventListener('input', update);
      update();
      const dlg = ui.modal({
        title: t('New page in {dir}', { dir: folderTrail() }),
        content: [
          h('label', { class: 'stack' }, t('Title'), title),
          h('label', { class: 'stack' }, t('File name (optional, otherwise from the title)'), name),
          h('label', { class: 'stack' }, t('Type'), type),
          where,
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close(null) },
          {
            label: t('Create'),
            kind: 'primary',
            onClick: async (close) => {
              const cleanName = slugOf();
              if (!cleanName) {
                name.focus();
                return;
              }
              const path = full(cleanName + '.yaml');
              try {
                await api.saveModel(path, {
                  create: true,
                  data: skeleton({
                    type: type.value,
                    title: title.value.trim() || cleanName,
                    publicDir: dir || '/',
                    schema: schemas[type.value],
                    sharedMeta: site.meta,
                  }),
                });
                close(path);
                location.hash = '#/edit' + path;
              } catch (e) {
                if (e instanceof api.ApiError && e.status === 409) ui.toast(t('This page exists already.'), 'error');
                else ui.reportError(e, t('Create'));
              }
            },
          },
        ],
      });
      return dlg.closed;
    }

    // The folder, the changes of the working tree, the pages of the site and the user's drafts; null when the folder
    // cannot be read.
    async function load() {
      try {
        const multilingual = (site.languages || []).length > 1;
        const [entries, changes, pages, drafts, translations, tasks, settings, here] = await Promise.all([
          api.listDir(site.root + dir).catch((e) => {
            if (e.status === 404) return [];
            throw e;
          }),
          api.changes({ limit: 5000 }).catch(() => ({ changes: [] })),
          api.pages(site.name).catch(() => []),
          api.drafts().catch(() => []),
          multilingual ? api.translations(site.name).catch(() => NO_TRANSLATIONS) : NO_TRANSLATIONS,
          api
            .tasks({ state: 'open', subject: site.root, below: 'true' })
            .then((answer) => answer.tasks)
            .catch(() => []),
          // who may see what on the live site: the own settings of the entries, and what holds for the folder
          api.access(site.name).catch(() => ({ settings: [] })),
          api.access(site.name, { path: dir || '/', folder: 'true' }).catch(() => null),
        ]);
        return { entries, changes, pages, drafts, translations, tasks, settings, here };
      } catch (e) {
        clear(list);
        ui.reportError(e, t('Loading the folder'));
        return null;
      }
    }

    // draw loads the folder anew and shows it; render shows what was loaded last (after the order changed).
    let shownData = null;
    let sort = sortChoice();
    let order = sort; // the order the list is shown in (see orderOf)
    async function draw() {
      clear(list).append(h('p', { class: 'muted' }, t('Loading …')));
      const data = await load();
      if (!data) return;
      shownData = data;
      render(data);
    }

    function render(data) {
      // A file whose name begins with a dot (".DS_Store" of macOS, ".gitkeep") is never public and never a page; the
      // list leaves it out rather than offer it among the pages.
      const entries = data.entries.filter((en) => !en.name.startsWith('.'));
      const { changes } = data;
      liveBase = changes.base;
      put(clear(accessLine), access.banner(data.here), offlineBanner(data.here));
      const here = joinPath(site.root, dir);
      typesHere = data.pages.filter((pg) => dirName(pg.path) === here && pg.type).map((pg) => pg.type);
      eventPlaces = C.newEvent.places(site, here, data.pages);
      newEventButton.hidden = !eventPlaces.length;
      const removed = changes.changes.filter((c) => c.kind === 'deleted' && dirName(c.path) === here);
      const removedDirs = deletedFolders(changes.changes, here, entries);
      // In the root, a site without a not-found page of its own has a row for the built-in one, where its file would
      // be.
      const notFoundPath = full(NOT_FOUND);
      if (!dir && !entries.some((en) => en.name === NOT_FOUND) && !removed.some((c) => c.path === notFoundPath))
        entries.push({ name: NOT_FOUND, dir: false, builtIn: true });
      const dated = datesOf(here, data.pages);
      order = orderOf(entries, dated);
      pagesByPath = new Map(data.pages.map((pg) => [pg.path, pg]));
      drawTrail();
      sortEntries(entries, pagesByPath, dated);
      pickable = entries.filter(mayPick).map((en) => full(en.name));
      for (const chosen of [...selected]) if (!pickable.includes(chosen)) selected.delete(chosen);
      clear(list);
      drawSelection();
      if (!entries.length && !removed.length && !removedDirs.size) {
        list.append(
          h(
            'div',
            { class: 'empty' },
            h('p', {}, t('This folder is empty.')),
            h('p', { class: 'muted' }, t('Create a new page or drag files here.')),
          ),
        );
        return;
      }
      const rows = rowContext(data);
      const tbody = h(
        'tbody',
        {},
        entries.map((en) => (en.builtIn ? builtInNotFoundRow() : entryRow(en, rows))),
        removed.map((c) => removedRow(c, changes.base, rows.draftChip)),
        [...removedDirs].map(([name, n]) => removedFolderRow(name, n, changes.base)),
      );
      const head = h(
        'tr',
        {},
        sortHead('title', t('Title')),
        sortHead('date', t('Date'), 'date-col'),
        sortHead('file', t('File'), 'file-col'),
        h('th', { class: 'kind-col' }, t('Kind')),
        h('th', {}, t('Status')),
        h('th', {}, ''),
      );
      list.append(h('table', { class: 'table content-table' }, h('thead', {}, head), tbody));
      drawSelection();
    }

    // Whether an entry can be chosen: not the settings, the navigation and the not-found page of the site, which stay
    // where they are, nor the metadata of a folder.
    function mayPick(en) {
      if (en.builtIn || en.name === '_meta') return false;
      return dir || en.dir || !(/^_(navigation|site)\.ya?ml$/.test(en.name) || en.name === NOT_FOUND);
    }

    // The icon of an entry as a button that chooses it; chosen, it shows a check mark (app.css). lead: the icon, tone:
    // the kind of the entry, which gives the round badge of the icon its color, as the picture of a sender does in a
    // mail app, mark: the color of a page (tone "marked").
    function pickButton(path, name, { lead, tone, mark }) {
      const label = t('Choose {name}', { name });
      return marked(
        mark,
        h(
          'button',
          {
            type: 'button',
            class: ['pick', tone && 'tone-' + tone],
            'data-pick': path,
            'aria-pressed': 'false',
            'aria-label': label,
            title: label,
          },
          lead,
          icon('check', 'ic pick-check'),
        ),
      );
    }

    // The icon of an entry that cannot be chosen, where the button of the others stands, so that its title and the
    // name of its file stand where theirs do.
    const leadOf = ({ lead, tone, mark }) =>
      lead ? marked(mark, h('span', { class: ['lead', tone && 'tone-' + tone] }, lead)) : null;
    // A badge in the color a page has (pageItem.color, of the type's choice of a color, #rgb or #rrggbb: tone-marked).
    function marked(mark, badge) {
      if (mark && /^#[0-9a-f]{3}(?:[0-9a-f]{3})?$/i.test(mark)) badge.style.setProperty('--mark', mark);
      return badge;
    }

    // What a click on a row does that does not land on one of its links or buttons, nor in a menu.
    const ACTIVE = 'a, button, input, select, textarea, label, summary, [role="menu"]';

    // The entries of the list from one to another, both included.
    function entriesBetween(from, to) {
      const [first, last] = [pickable.indexOf(from), pickable.indexOf(to)].sort((x, y) => x - y);
      return first < 0 ? [to] : pickable.slice(first, last + 1);
    }

    // A click on the icon of an entry, or a tap on its row, chooses it or no longer; a click on the row with the mouse
    // chooses it alone, with Ctrl (on a Mac ⌘) besides the others, with Shift together with those between it and the
    // one clicked before.
    function choose(e) {
      const row = e.target.closest('tr[data-pick-row]');
      if (!row || swept) return;
      const onIcon = !!e.target.closest('.pick');
      if (!onIcon && e.target.closest(ACTIVE)) return;
      const path = row.dataset.pickRow;
      if (e.shiftKey && anchor) {
        for (const chosen of entriesBetween(anchor, path)) selected.add(chosen);
      } else if (onIcon || e.ctrlKey || e.metaKey || pointer !== 'mouse') {
        if (selected.has(path)) selected.delete(path);
        else selected.add(path);
        anchor = path;
      } else {
        const alone = selected.size === 1 && selected.has(path);
        selected.clear();
        if (!alone) selected.add(path);
        anchor = path;
      }
      drawSelection();
    }

    // Pressing the mouse on a row and moving it over others chooses all of them, with Ctrl (⌘) besides those chosen
    // before.
    function sweep(e) {
      const row = e.target.closest('tr[data-pick-row]');
      if (!row || e.button !== 0 || pointer !== 'mouse' || e.shiftKey || e.target.closest(ACTIVE)) return;
      e.preventDefault(); // no text gets selected while the mouse sweeps
      const before = e.ctrlKey || e.metaKey ? [...selected] : [];
      let moved = false;
      const over = (move) => {
        const to = move.target.closest ? move.target.closest('tr[data-pick-row]') : null;
        if (!to || !list.contains(to) || (to === row && !moved)) return;
        moved = true;
        selected.clear();
        for (const chosen of [...before, ...entriesBetween(row.dataset.pickRow, to.dataset.pickRow)]) {
          selected.add(chosen);
        }
        anchor = row.dataset.pickRow;
        drawSelection();
      };
      document.addEventListener('mousemove', over);
      document.addEventListener(
        'mouseup',
        () => {
          document.removeEventListener('mousemove', over);
          if (!moved) return;
          swept = true;
          setTimeout(() => (swept = false));
        },
        { once: true },
      );
    }

    // Ctrl+A (⌘A) chooses all entries, Escape none, where no field and no dialog has the keys.
    function chooseByKey(e) {
      if (!list.isConnected) {
        document.removeEventListener('keydown', chooseByKey);
        return;
      }
      // a dialog or an open menu has the keys (Escape closes the menu, not the choice)
      if (document.querySelector('[aria-modal="true"], .menu-wrap > [aria-expanded="true"]')) return;
      if (e.target.closest && e.target.closest('input, textarea, select, [contenteditable]')) return;
      if (e.key === 'Escape' && selected.size) {
        selected.clear();
        drawSelection();
      } else if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key === 'a' && pickable.length) {
        e.preventDefault();
        for (const chosen of pickable) selected.add(chosen);
        drawSelection();
      }
    }

    // Shows what is chosen: the rows and their icons, and the bar with what can be done.
    function drawSelection() {
      for (const row of list.querySelectorAll('tr[data-pick-row]')) {
        const chosen = selected.has(row.dataset.pickRow);
        row.classList.toggle('selected', chosen);
        const button = row.querySelector('.pick');
        if (button) button.setAttribute('aria-pressed', String(chosen));
      }
      clear(selectionBar);
      selectionBar.hidden = !selected.size;
      if (!selected.size) return;
      const button = (act, label, onclick, extra) =>
        h('button', { type: 'button', class: ['btn small', extra], 'data-act': act, onclick }, label);
      const all = () => {
        for (const chosen of pickable) selected.add(chosen);
        drawSelection();
      };
      const none = () => {
        selected.clear();
        drawSelection();
      };
      selectionBar.append(
        h('strong', {}, tn(selected.size, '{n} entry chosen', '{n} entries chosen')),
        h(
          'div',
          { class: 'row wrap' },
          button('move-chosen', t('Move to …'), () => relocateChosen('move')),
          button('copy-chosen', t('Copy to …'), () => relocateChosen('copy')),
          button('delete-chosen', [icon('delete'), t('Delete')], deleteChosen, 'danger-text'),
          selected.size < pickable.length ? button('select-all', t('Select all'), all, 'text') : null,
          button('clear-selection', t('Clear the choice'), none, 'text'),
        ),
      );
    }

    // The entries chosen, in the order of the list.
    const chosenPaths = () => pickable.filter((path) => selected.has(path));

    async function deleteChosen() {
      if (!(await deleteMany({ paths: chosenPaths() }))) return;
      selected.clear();
      drawSelection();
      pickers.forget(site.name);
      draw();
    }

    async function relocateChosen(mode) {
      const folders = new Set(shownData.entries.filter((en) => en.dir).map((en) => full(en.name)));
      const entries = chosenPaths().map((path) => ({ path, isDir: folders.has(path) }));
      if (!(await relocate.openMany({ site, entries, mode }))) return;
      selected.clear();
      drawSelection();
      pickers.forget(site.name);
      draw();
    }

    // The head of a column that sorts the list by it: the first click sorts the titles and the names from A, the dates
    // from the newest, a second one the other way.
    function sortHead(by, label, className) {
      const active = order.by === by;
      const choose = () => {
        sort = { by, down: active ? !order.down : by === 'date' };
        rememberSort(sort);
        if (shownData) render(shownData);
        const again = list.querySelector('[data-sort="' + by + '"]');
        if (again) again.focus();
      };
      return h(
        'th',
        { class: className, 'aria-sort': active ? (order.down ? 'descending' : 'ascending') : null },
        h(
          'button',
          { type: 'button', class: 'sort-head', 'data-sort': by, onclick: choose },
          label,
          active ? icon(order.down ? 'arrow-down' : 'arrow-up') : null,
        ),
      );
    }

    // The title an entry is shown and sorted with: that of a page, of a folder that of its own page (index.yaml), of
    // the navigation, the settings and the not-found page their names; the name of the file where there is none.
    function titleOf(en, pagesByPath) {
      if (!dir && en.name === NOT_FOUND && (en.builtIn || !pagesByPath.get(full(en.name)))) return t('Not-found page');
      if (!dir && /^_navigation\.ya?ml$/.test(en.name)) return t('Navigation');
      if (!dir && /^_site\.ya?ml$/.test(en.name)) return t('Site settings');
      const path = full(en.name);
      const page = en.dir
        ? pagesByPath.get(path + '/index.yaml') || pagesByPath.get(path + '/index.yml')
        : pagesByPath.get(path);
      return (page && page.title) || en.name;
    }

    // The date of each entry of the folder here, by its path: that of a page (see pageItem.Date), of a folder the
    // newest of the pages in it and below it.
    function datesOf(here, pages) {
      const dated = new Map();
      for (const pg of pages) {
        if (!pg.date || !pg.path.startsWith(here + '/')) continue;
        const entryPath = joinPath(here, pg.path.slice(here.length + 1).split('/')[0]);
        if (!dated.has(entryPath) || dated.get(entryPath) < pg.date) dated.set(entryPath, pg.date);
      }
      return dated;
    }

    // The order the list is shown in: the one chosen (see sortChoice), and until one is, by the date, newest first,
    // where most of the pages of the folder and of its folders of years have one (a program, a folder of articles),
    // else by the title.
    function orderOf(entries, dated) {
      if (sort.by !== 'auto') return sort;
      const counted = entries.filter((en) =>
        en.dir ? YEAR.test(en.name) : isModel(en.name) && !isIndex(en) && !hidden(en.name),
      );
      const withDate = counted.filter((en) => dated.has(full(en.name))).length;
      return withDate * 2 > counted.length ? { by: 'date', down: true } : { by: 'title', down: false };
    }

    // The order of the list: the page of the folder first, then the folders, then everything else, each by the column
    // of the order (see orderOf), the name of the file deciding between equal titles. By the date, what has none comes
    // last, by its title.
    function sortEntries(entries, pagesByPath, dated) {
      const key = (en) => (order.by === 'file' ? en.name : titleOf(en, pagesByPath));
      const way = order.down ? -1 : 1;
      const { compareNames } = C.fileTree;
      const byDate = (a, b) => {
        const [first, second] = [dated.get(full(a.name)), dated.get(full(b.name))];
        if (first && second) return way * (first < second ? -1 : first > second ? 1 : 0);
        return !!second - !!first;
      };
      const byKey = (a, b) => compareNames(key(a), key(b)) || compareNames(a.name, b.name);
      entries.sort(
        (a, b) =>
          isIndex(b) - isIndex(a) ||
          b.dir - a.dir ||
          (order.by === 'date' ? byDate(a, b) || byKey(a, b) : way * byKey(a, b)),
      );
    }

    // Deleted subfolders are no longer on disk: each gets a row of its own, with the number of the deleted files below
    // it (name → count).
    function deletedFolders(changes, here, entries) {
      const out = new Map();
      for (const c of changes) {
        if (c.kind !== 'deleted' || !c.path.startsWith(here + '/')) continue;
        const [seg, ...rest] = c.path.slice(here.length + 1).split('/');
        if (rest.length && !entries.some((en) => en.name === seg)) out.set(seg, (out.get(seg) || 0) + 1);
      }
      return out;
    }

    // A site without a not-found page of its own shows the built-in one; the row says so, and "Adjust" makes the
    // site's own from it (the server says what it holds) and opens it.
    function builtInNotFoundRow() {
      const adjust = async () => {
        const path = full(NOT_FOUND);
        try {
          await api.saveModel(path, { create: true, data: site.not_found_page });
          location.hash = '#/edit' + path;
        } catch (e) {
          ui.reportError(e, t('Adjust'));
        }
      };
      return h(
        'tr',
        { 'data-name': NOT_FOUND, class: 'dim' },
        h(
          'td',
          {},
          h(
            'div',
            { class: 'entry-title' },
            leadOf({ lead: icon('link-off'), tone: 'neutral' }),
            h(
              'div',
              {},
              h('span', {}, t('Not-found page')),
              h('div', { class: 'file-inline muted small' }, t('built in')),
            ),
          ),
        ),
        h('td', { class: 'date-col' }),
        h('td', { class: 'file-col' }, h('span', { class: 'muted' }, t('built in'))),
        h('td', { class: 'kind-col' }, t('For addresses the site does not have')),
        h('td', { class: 'status' }, ''),
        h(
          'td',
          { class: 'actions' },
          h('button', { type: 'button', class: 'btn small', onclick: adjust }, t('Adjust')),
        ),
      );
    }

    // What every row needs to know: the status of each path, the pages by path, the user's drafts, the language
    // versions of the pages and folders, the open tasks, who may see what.
    function rowContext({ changes, pages, drafts, translations, tasks, settings, here }) {
      const status = new Map(changes.changes.map((c) => [c.path, c.kind]));
      const byPath = new Map(pages.map((pg) => [pg.path, pg]));
      // the upcoming dates in each folder and below it, by the path of the folder
      const upcoming = new Map();
      for (const pg of pages)
        for (let folder = dirName(pg.path); pg.upcoming && folder.length > site.root.length; folder = dirName(folder))
          upcoming.set(folder, (upcoming.get(folder) || 0) + pg.upcoming);
      const draftOf = new Map(drafts.map((d) => [d.path, d]));
      const own = access.ownSettings(settings.settings);
      return {
        status,
        byPath,
        upcoming,
        // who may see a page, file or folder on the live site, where it says so itself
        accessMark: (path) => (own.has(path) ? access.mark(own.get(path).access) : null),
        // the folders with a time of their own from which the live site no longer shows their pages and files
        offlineFolders: settings.offline || {},
        // the mark of a file of this folder, which goes with it (answer about the folder: see offlineBanner)
        fileOffline: () => fileOfflineMark(here),
        // a folder, page or file with people of its own (see partOf): a mark that says so, and whether the user is one
        // of them; another where it is hidden from everybody else
        peopleMark: (path) => {
          const part = partOf(site, path);
          if (!part || joinPath(site.root, part.path).toLowerCase() !== path.toLowerCase()) return null;
          return [
            h(
              'span',
              {
                class: 'chip',
                'data-mark': 'part-people',
                title: part.changes
                  ? t('It has people of its own; you are among those who change it.')
                  : t('It has people of its own: only they change it.'),
              },
              icon('people'),
            ),
            part.hidden
              ? h(
                  'span',
                  {
                    class: 'chip',
                    'data-mark': 'part-hidden',
                    title: t('Hidden: here in the editorial system only its people and those who run the site see it.'),
                  },
                  icon('visibility-off'),
                )
              : null,
          ];
        },
        // Folders count as changed if anything below them was changed.
        dirChanged: (path) => changes.changes.some((c) => c.path.startsWith(path + '/')),
        translations,
        // The user's drafts: a chip beside the status of the page, and of a folder that holds pages with drafts.
        draftChip: (path, isDir) => {
          if (!isDir) return draftOf.has(path) ? draftChip(draftOf.get(path)) : null;
          const below = drafts.filter((d) => d.path.startsWith(path + '/'));
          return below.length ? draftChip({ stale: below.some((d) => d.stale || d.gone) }, below.length) : null;
        },
        // The open tasks about a page or a file, or about a folder and what is in it: a chip that leads to them.
        taskChip: (path, isDir) =>
          C.tasks.countChip(
            tasks.filter((x) => x.subject === path || (isDir && x.subject.startsWith(path + '/'))).length,
            path,
          ),
      };
    }

    // The mark of a page with a time from which the live site no longer shows it (meta.offline_at, or that of a folder
    // it lies in, offline_from; for a translation also that of its original): that it is off the net, or from when it
    // will be.
    function offlineMark(pg) {
      if (!pg || !pg.offline_at) return null;
      const time = C.fmtDate(pg.offline_at);
      const folder = pg.offline_from;
      if (folder === '/') return siteOfflineChip(pg.offline, pg.offline_at);
      if (pg.offline)
        return timeChip(
          true,
          pg.offline_at,
          folder
            ? t(
                'Off the net since {time}: the live site no longer shows the pages of the folder {folder}. To bring the page back, move or remove the time “Offline from” of the folder and publish.',
                { time, folder },
              )
            : t(
                'Off the net since {time}: the live site no longer shows the page. To bring it back, move or remove the time “Offline from” in its metadata and publish.',
                { time },
              ),
        );
      return timeChip(
        false,
        pg.offline_at,
        folder
          ? t('From {time} the live site no longer shows the page (“Offline from” of the folder {folder}).', {
              time,
              folder,
            })
          : t('From {time} the live site no longer shows the page (“Offline from” in its metadata).', { time }),
      );
    }

    // The mark of a folder with a time of its own from which the live site no longer shows its pages and files (at,
    // RFC 3339).
    function folderOfflineMark(at) {
      if (!at) return null;
      const time = C.fmtDate(at);
      return new Date(at).getTime() <= Date.now()
        ? timeChip(
            true,
            at,
            t(
              'Off the net since {time}: the live site no longer shows the pages and files of the folder. To bring them back, move or remove its time “Offline from” and publish.',
              { time },
            ),
          )
        : timeChip(
            false,
            at,
            t('From {time} the live site no longer shows the pages and files of the folder (“Offline from”).', {
              time,
            }),
          );
    }

    // The mark of a file of a folder whose pages and files leave the live site at a time, its own or that of a folder
    // it lies in (answer: see offlineBanner). A file has no such time of its own.
    function fileOfflineMark(answer) {
      if (!answer || !answer.offline_at) return null;
      const time = C.fmtDate(answer.offline_at);
      const folder = answer.offline_from;
      if (folder === '/') return siteOfflineChip(answer.offline, answer.offline_at);
      return answer.offline
        ? timeChip(
            true,
            answer.offline_at,
            t(
              'Off the net since {time}: the live site no longer delivers the file (“Offline from” of the folder {folder}). To bring it back, move or remove that time and publish.',
              { time, folder },
            ),
          )
        : timeChip(
            false,
            answer.offline_at,
            t('From {time} the live site no longer delivers the file (“Offline from” of the folder {folder}).', {
              time,
              folder,
            }),
          );
    }

    // The mark of a page or file that leaves the live site with the whole site (the time of its settings).
    function siteOfflineChip(gone, at) {
      const time = C.fmtDate(at);
      return gone
        ? timeChip(
            true,
            at,
            t(
              'Off the net since {time} with the whole site (“Offline from” of the site). To bring it back, move or remove that time in the root of the site and publish.',
              { time },
            ),
          )
        : timeChip(
            false,
            at,
            t('From {time} the live site no longer shows it, with the whole site (“Offline from” of the site).', {
              time,
            }),
          );
    }

    // A chip that says that something is off the net (gone), or from when it will be.
    function timeChip(gone, at, title) {
      return gone
        ? h(
            'span',
            { class: 'chip modified offline', 'data-mark': 'offline', title },
            icon('visibility-off'),
            t('offline'),
          )
        : h(
            'span',
            { class: 'chip offline', 'data-mark': 'offline-ahead', title },
            icon('visibility-off'),
            t('offline from {day}', { day: C.fmtDay(at) }),
          );
    }

    // The line above the list of a folder whose pages and files leave the live site at a time, its own or that of a
    // folder it lies in (answer: who may see the folder, see access_api.go).
    function offlineBanner(answer) {
      if (!answer || !answer.offline_at) return null;
      const time = C.fmtDate(answer.offline_at);
      const own = answer.offline_from === answer.path;
      let text;
      if (answer.offline_from === '/')
        text = answer.offline
          ? t(
              'Since {time} the live site no longer shows any page or file of the site (“Offline from …” in its root).',
              {
                time,
              },
            )
          : t(
              'From {time} the live site no longer shows any page or file of the site (“Offline from …” in its root).',
              {
                time,
              },
            );
      else if (answer.offline)
        text = own
          ? t('Since {time} the live site no longer shows the pages and files of this folder (“Offline from …”).', {
              time,
            })
          : t(
              'Since {time} the live site no longer shows the pages and files of this folder (set by the folder {folder}).',
              {
                time,
                folder: answer.offline_from,
              },
            );
      else
        text = own
          ? t('From {time} the live site no longer shows the pages and files of this folder (“Offline from …”).', {
              time,
            })
          : t(
              'From {time} the live site no longer shows the pages and files of this folder (set by the folder {folder}).',
              {
                time,
                folder: answer.offline_from,
              },
            );
      return h(
        'p',
        { class: 'banner offline-banner', 'data-offline': answer.offline_at },
        icon('visibility-off'),
        ' ',
        text,
      );
    }

    // Whether an internal file is one editors work on, and so not dimmed like the others: the navigation, the settings
    // and the not-found page of the site, which have no address and so no title in the list of pages and get their
    // names here, and an internal page with a title of its own (the footer of a theme, _footer.yaml).
    function named(en) {
      if (en.dir) return false;
      if (isModel(en.name) && en.title) return true;
      return !dir && (/^_(navigation|site)\.ya?ml$/.test(en.name) || en.name === NOT_FOUND);
    }

    // The row of an entry of the folder: its name, its kind, its status and what can be done with it.
    function entryRow(en, rows) {
      const path = full(en.name);
      const kind = rows.status.get(path);
      const state = en.dir ? (rows.dirChanged(path) ? 'modified' : '') : kind || '';
      const badge = state
        ? h('span', { class: ['badge', state], title: KIND_LABEL[state] }, KIND_SYM[state])
        : h('span', { class: 'muted' }, '');
      const special = named(en);
      const changed = state === 'modified';
      const remove = deleteItem(en, path);
      const pageDate = dateOf(en, path, rows);
      // the date in its column, and below the title where the list is too narrow for the column (app.css)
      const dateCell = () => (pageDate ? h('time', { datetime: pageDate }, dateText(pageDate)) : null);
      let cells;
      const picks = mayPick(en);
      if (en.dir) cells = folderCells(en, path, { changed, title: titleOf(en, rows.byPath), remove, rows });
      else if (isModel(en.name)) cells = pageCells(en, path, { pg: rows.byPath.get(path), state, remove });
      else if (MEDIA_EXT.test(en.name)) cells = mediaCells(en, path, changed, remove);
      else
        cells = {
          lead: icon('file'),
          tone: 'neutral',
          file: fileName(en.name),
          type: t('File'),
          actions: [ui.menu(t('More'), [remove], { id: 'more' })],
        };
      const row = h(
        'tr',
        { class: [hidden(en.name) && !special && 'dim'], 'data-name': en.name, 'data-pick-row': picks ? path : null },
        h(
          'td',
          {},
          h(
            'div',
            { class: 'entry-title' },
            picks ? pickButton(path, en.dir ? en.name + '/' : en.name, cells) : leadOf(cells),
            h(
              'div',
              {},
              cells.title,
              cells.note,
              inlineFileName(en.dir ? en.name + '/' : en.name),
              pageDate ? h('div', { class: 'date-inline muted small' }, dateCell()) : null,
            ),
          ),
        ),
        h('td', { class: 'date-col' }, dateCell()),
        h('td', { class: 'file-col' }, cells.file),
        h('td', { class: 'kind-col' }, cells.type),
        h(
          'td',
          { class: 'status' },
          badge,
          rows.accessMark(path),
          offlineMarkOf(en, path, rows),
          rows.peopleMark(path),
          rows.draftChip(path, en.dir),
          rows.taskChip(path, en.dir),
          languageChips(en, path, rows.translations),
        ),
        h('td', { class: 'actions' }, cells.actions),
      );
      // a right-click on the row opens its menu "More" at the pointer
      ui.contextMenu(
        row,
        cells.actions.find((action) => action && action.openAt),
      );
      return row;
    }

    // The day or the minute a page is about (the start of an event, the date of an article; see pageItem.Date), "" for
    // a folder and a page without one.
    function dateOf(en, path, rows) {
      const page = !en.dir && rows.byPath.get(path);
      return (page && page.date) || '';
    }

    // The offline mark of an entry: of a folder with a time of its own, of a page, or of a file the live site serves.
    function offlineMarkOf(en, path, rows) {
      if (en.dir) return folderOfflineMark(rows.offlineFolders[path]);
      if (isModel(en.name)) return offlineMark(rows.byPath.get(path));
      return hidden(en.name) ? null : rows.fileOffline();
    }

    // The other languages of a page or folder on a site with more than one: a link to each version it has, and a
    // button that translates it into a language it has none in (a folder: makes its version there, or links one).
    // Media, the settings of the site and the folders "_meta" have none.
    function languageChips(en, path, translations) {
      const langs = site.languages || [];
      const translatable = en.dir ? !hidden(en.name) : isModel(en.name) && !/^_site\.ya?ml$/.test(en.name);
      if (langs.length < 2 || !translatable) return null;
      const own = languageOf(path.slice(site.root.length) || '/');
      const versions = (en.dir ? translations.folders : translations.pages)[path] || {};
      const chips = langs
        .filter((lang) => lang !== own)
        .map((lang) => {
          const version = versions[lang];
          const label = lang.toUpperCase();
          if (version) {
            const href = en.dir
              ? '#/content/' + encodeURIComponent(site.name) + encPath(version.slice(site.root.length))
              : '#/edit' + version;
            // a translation whose original changed since it followed it, seen from either side
            const outdated =
              (translations.outdated || {})[version] === path || (translations.outdated || {})[path] === version;
            return h(
              'a',
              {
                class: ['chip lang', outdated && 'outdated'],
                href,
                hreflang: lang,
                title: outdated
                  ? t('{path}: the original has changed since the translation', {
                      path: version.slice(site.root.length),
                    })
                  : version.slice(site.root.length),
              },
              label,
            );
          }
          return h(
            'button',
            {
              type: 'button',
              class: 'chip lang missing',
              'data-translate': lang,
              title: t('Translate into {lang} …', { lang: label }),
              onclick: async () => {
                const made = await C.translate.open(site, path, lang);
                if (made && en.dir)
                  location.hash = '#/content/' + encodeURIComponent(site.name) + encPath(made.slice(site.root.length));
                else if (made) location.hash = '#/edit' + made;
              },
            },
            '+ ' + label,
          );
        });
      return chips.some(Boolean) ? h('span', { class: 'lang-chips' }, chips) : null;
    }

    // The language of a path of the site: that of the folder of a further language it lies in, the default otherwise.
    function languageOf(sitePath) {
      const first = sitePath.split('/')[1] || '';
      const langs = site.languages || [];
      return langs.slice(1).includes(first) ? first : langs[0];
    }

    // A folder is of the kind of its page where that is more than a page (a working group, an overview of events),
    // in the color of its page where its type gives it one, and says how many dates lie ahead in it and below it.
    function folderCells(en, path, { changed, title, remove, rows }) {
      const href = '#/content/' + encodeURIComponent(site.name) + encPath(joinPath(dir, en.name));
      const actions = [
        relocateMenu(path, { isDir: true, title: en.name, changed, folder: joinPath(dir, en.name), remove }),
      ];
      // the folder of a further language of the site, in its root, has the sign of translating
      const language = !dir && (site.languages || []).slice(1).includes(en.name);
      const page = !language && (rows.byPath.get(path + '/index.yaml') || rows.byPath.get(path + '/index.yml'));
      const upcoming = rows.upcoming.get(path) || 0;
      return {
        title: h('a', { href }, title),
        note: upcoming
          ? h(
              'div',
              { class: 'muted small', 'data-upcoming': upcoming },
              tn(upcoming, '{n} upcoming date', '{n} upcoming dates'),
            )
          : null,
        lead: icon(language ? 'translate' : 'folder'),
        tone: language ? 'language' : page && page.color ? 'marked' : 'folder',
        mark: page && page.color,
        file: fileName(en.name + '/'),
        type: page && page.type && page.type !== 'page' ? typeTitle(page.type) : t('Folder'),
        actions,
      };
    }

    // What a type is called: its title, else its name.
    const typeTitle = (typ) => (site.schemas && site.schemas[typ] && site.schemas[typ].title) || typ;

    // The name of a file in its column, and below the title where the list is too narrow for the column (app.css).
    function fileName(name) {
      return h('span', { class: 'file-name' }, name);
    }
    function inlineFileName(name) {
      return h('div', { class: 'file-name file-inline' }, name);
    }

    // The symbol in front of a page and the color of its badge: the home page has a house, the internal files of the
    // site are gray, as the other files are, a page with a color of its own (pageItem.color) has that.
    function pageLead(en, pg) {
      const symbol = icon(!dir && isIndex(en) ? 'home' : 'page');
      if (hidden(en.name)) return [symbol, 'neutral'];
      return [symbol, pg && pg.color ? 'marked' : 'page'];
    }

    // The kind of a page in its column: the title of its type; of an internal one, which is not among the pages, that
    // of the type the folder gives (a menu by that name), else that it is internal.
    function pageKind(en, pg) {
      if (pg) return typeTitle(pg.type);
      if (en.type === 'navigation') return t('Menu');
      if (en.type) return typeTitle(en.type);
      return hidden(en.name) ? t('internal') : t('Page');
    }

    // state: how the page differs from the live one ('' when it does not)
    function pageCells(en, path, { pg, state, remove }) {
      const navigation = !dir && /^_navigation\.ya?ml$/.test(en.name);
      const settings = !dir && /^_site\.ya?ml$/.test(en.name);
      const notFound = !dir && en.name === NOT_FOUND;
      // an internal page has no address and so is not among the pages: the folder gives its title and type
      const title = (pg && pg.title) || en.title || en.name;
      let name, type;
      let [lead, tone] = pageLead(en, pg);
      if (navigation || settings || notFound) {
        const [label, symbol, kind] = navigation
          ? [t('Navigation'), 'account-tree', t('Menu of the site')]
          : settings
            ? [t('Site settings'), 'tune', t('Theme, extensions, settings')]
            : [t('Not-found page'), 'link-off', t('For addresses the site does not have')];
        name = h('a', { href: '#/edit' + path }, label);
        lead = icon(symbol);
        tone = 'neutral';
        type = kind;
      } else {
        // the page of the folder, which comes first: the home page in the root of the site
        const own = isIndex(en)
          ? h('span', { class: 'chip', 'data-mark': 'folder-page' }, dir ? t('Page of the folder') : t('Home page'))
          : null;
        name = h('span', {}, h('a', { href: '#/edit' + path }, title), own ? [' ', own] : null);
        // a menu other than the navigation of the site (the footer of a theme) is one as well
        if (en.type === 'navigation') [lead, tone] = [icon('account-tree'), 'neutral'];
        type = pageKind(en, pg);
      }
      // "Edit" leads where the title does; a narrow list leaves it out (app.css)
      const actions = [h('a', { class: 'btn small edit-link', href: '#/edit' + path }, t('Edit'))];
      actions.push(
        relocateMenu(path, {
          isDir: false,
          title,
          changed: state === 'modified',
          published: state !== 'added',
          remove,
        }),
      );
      if (pg && pg.url) {
        const inPage = h(
          'a',
          {
            class: 'btn small',
            target: '_blank',
            rel: 'noopener',
            title: t('Open the page in its real view and edit it right there'),
            href: openURL(site.name, pg.url),
          },
          icon('open-in-new'),
          // a narrow list shows only the icon, and the words stay its name (app.css)
          h('span', { class: 'btn-label' }, t('In page')),
        );
        actions.unshift(inPage);
      }
      const mark = tone === 'marked' ? pg.color : null;
      return { title: name, lead, tone, mark, file: fileName(en.name), type, actions };
    }

    function mediaCells(en, path, changed, remove) {
      const rel = joinPath(dir, en.name);
      const preview = IMAGE_EXT.test(en.name)
        ? h('img', {
            // a drawing (a logo, often wide) is shown whole in its round badge, a photo fills it
            class: ['thumb', /svg$/i.test(en.name) && 'drawing'],
            alt: '',
            loading: 'lazy',
            src: api.previewURL(site.name, rel, /svg$/i.test(en.name) ? '' : 'w=160'),
          })
        : icon('file');
      const copyReference = async () => {
        await copyText('ref:' + rel);
        ui.toast(t('Reference copied: {ref}', { ref: 'ref:' + rel }), 'success');
      };
      // a narrow list shows only the icon, as it does for "In page", and the words stay its name (app.css)
      const actions = [
        h(
          'button',
          { type: 'button', class: 'btn small', onclick: copyReference },
          icon('copy'),
          h('span', { class: 'btn-label' }, t('Copy reference')),
        ),
      ];
      actions.push(relocateMenu(path, { isDir: false, title: en.name, changed, remove }));
      return {
        lead: preview,
        tone: IMAGE_EXT.test(en.name) ? '' : 'neutral',
        file: fileName(en.name),
        type: t('Media file'),
        actions,
      };
    }

    // The item of "More" that deletes a file, or a folder with everything in it: its last, in the color of errors,
    // where a row has no red button for it any more beside the ones used all the time.
    function deleteItem(en, path) {
      const remove = en.dir
        ? async () => {
            if (await deleteFolder(path, en.name)) {
              pickers.forget(site.name);
              draw();
            }
          }
        : async () => {
            if (await deleteFlow(path, en.name)) draw();
          };
      return {
        id: en.dir ? 'delete-folder' : 'delete',
        label: t('Delete'),
        icon: 'delete',
        danger: true,
        onClick: remove,
      };
    }

    // The item of the "More" menu that names who changes a folder, a page or a file (see partPeopleDialog), for those
    // who may; none for everybody else.
    function peopleItems(resourcePath, isDir, isPage) {
      if (!namesPeopleOf(resourcePath)) return [];
      const part = resourcePath.slice(site.root.length);
      const kind = isDir ? 'folder' : isPage ? 'page' : 'file';
      const item = {
        id: 'people',
        label: t('People …'),
        title: kind === 'folder' ? t('Who changes the folder {folder}', { folder: part }) : t('Who changes this'),
        onClick: async () => {
          if (await partPeopleDialog(siteByName(site.name) || site, part, kind)) {
            Object.assign(site, siteByName(site.name) || {});
            draw();
          }
        },
      };
      return [item];
    }

    // The "More" menu of a row (null without items): duplicate, copy elsewhere, rename/move (see relocate.js).
    // Afterwards the list is drawn again. A page (or a folder) with changes can be put back to what is live; that is
    // the "undo" for everything not yet published. A page that was published has a history, and so has every page where
    // the server keeps its saves. Every row can get a task, and remove, the item that deletes it, comes last.
    let liveBase = null; // the release that is live, from the last load
    function relocateMenu(resourcePath, { isDir, title, changed, published, folder, remove }) {
      const extra = changed ? revertItems(resourcePath, isDir) : [];
      const saves = !!(C.state.me && C.state.me.saves);
      if (published !== undefined && ((liveBase && published) || saves))
        extra.push({
          id: 'history',
          label: t('History'),
          title: saves ? t('The published and saved states of this page') : t('The published states of this page'),
          onClick: () => (location.hash = '#/history' + resourcePath),
        });
      // a page or a folder can be shown to somebody before it is published (see preview-links.js)
      if (C.previewLinks.maxDays() && (isDir || published !== undefined) && !/^_/.test(baseName(resourcePath)))
        extra.push({
          id: 'preview-link',
          label: t('Preview link …'),
          title: isDir
            ? t('Show this folder to somebody before it is published')
            : t('Show this page to somebody before it is published'),
          onClick: () => C.previewLinks.dialog({ path: resourcePath, isDir, title }),
        });
      // a folder: who may see it, its channels, from when it is offline, as at its own head
      if (folder) extra.push(...folderItems(folder));
      // the settings and the navigation of the site have no menu; a task about them is made in their editor, and they
      // are changed by those who run the site
      if (isDir || dir || !/^_(site|navigation)\.ya?ml$/.test(baseName(resourcePath)))
        extra.push(...peopleItems(resourcePath, isDir, published !== undefined), {
          id: 'task',
          label: t('New task …'),
          title: isDir ? t('A task about this folder') : t('A task about this'),
          onClick: async () => {
            if (await C.tasks.create(resourcePath, title)) draw();
          },
        });
      const items = relocate.menuItems({
        site,
        path: resourcePath,
        isDir,
        title,
        extra,
        onDone: () => {
          pickers.forget(site.name);
          draw();
        },
      });
      if (remove) items.push(remove);
      return items.length ? ui.menu(t('More'), items, { id: 'more' }) : null;
    }

    // "Undo changes" of a row that changed, when the live state is known.
    function revertItems(resourcePath, isDir) {
      if (!liveBase) return [];
      return [
        {
          id: 'revert',
          label: t('Undo changes …'),
          title: isDir
            ? t('Reset all changes in this folder to the live state')
            : t('Reset this file to the live state'),
          onClick: () =>
            restore.flow({
              release: liveBase,
              path: resourcePath,
              label: isDir ? joinPath(dir, baseName(resourcePath)) + '/' : baseName(resourcePath),
              revert: true,
              onDone: draw,
            }),
        },
      ];
    }

    // A file that was deleted but is still live: it can be restored from the live state (base).
    function removedRow(change, base, draftChip) {
      const bringBack = async () => {
        if (await restore.flow({ release: base, path: change.path, label: baseName(change.path) })) draw();
      };
      return h(
        'tr',
        { class: 'dim deleted-row', 'data-name': baseName(change.path) },
        h('td', {}, inlineFileName(h('s', {}, baseName(change.path)))),
        h('td', { class: 'date-col' }),
        h('td', { class: 'file-col' }, h('s', { class: 'file-name' }, baseName(change.path))),
        h('td', { class: 'kind-col' }, t('deleted')),
        h(
          'td',
          { class: 'status' },
          h('span', { class: 'badge deleted', title: t('Deleted') }, '−'),
          draftChip(change.path, false),
        ),
        h('td', { class: 'actions' }, liveUntilPublishing(base, bringBack)),
      );
    }

    // A folder that was deleted but whose files (count) are still live.
    function removedFolderRow(name, count, base) {
      const bringBack = async () => {
        const path = joinPath(site.root, dir, name);
        if (await restore.flow({ release: base, path, label: joinPath(dir, name) + '/' })) draw();
      };
      return h(
        'tr',
        { class: 'dim deleted-row', 'data-name': name, 'data-removed-dir': '1' },
        h('td', {}, h('s', {}, icon('folder'), name)),
        h('td', { class: 'date-col' }),
        h('td', { class: 'file-col' }, h('s', { class: 'file-name' }, name + '/')),
        h('td', { class: 'kind-col' }, t('Folder deleted ({files})', { files: tn(count, '{n} file', '{n} files') })),
        h('td', {}, h('span', { class: 'badge deleted', title: t('Deleted') }, '−')),
        h('td', { class: 'actions' }, liveUntilPublishing(base, bringBack)),
      );
    }

    // "live until publishing", and the button that restores it (when the live state is known)
    function liveUntilPublishing(base, bringBack) {
      return [
        h('small', { class: 'muted' }, t('live until publishing'), ' '),
        base ? h('button', { type: 'button', class: 'btn small', onclick: bringBack }, t('Restore')) : null,
      ];
    }
    const NO_TRANSLATIONS = { pages: {}, folders: {}, outdated: {} };
    const KIND_SYM = { added: '+', modified: '~', deleted: '−' };
    const KIND_LABEL = { added: t('New'), modified: t('Changed'), deleted: t('Deleted') };
    draw();
  }

  C.views.content = contentView;
})();
