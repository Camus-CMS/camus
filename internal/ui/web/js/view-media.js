// Media: view, upload, delete images, videos and documents of a site, copy as a reference, describe and tag them. The
// media are shown by folder. Uploads go to the folder chosen above them (any folder of the site, remembered per site in
// the browser), or to the folder they are dropped on. Tags (the metadata of files and folders, see meta_api.go) filter
// the view: a file shows when it has every chosen tag, or when its folder has them; chosen files get tags or lose them
// all at once, and new files get the tags the view is filtered by. Every file says where it is used and what it lacks
// (no description, rights that expired or expire soon, see media_api.go and docs/DAM.md), and "Show" narrows the view
// to those.
(function () {
  'use strict';
  const C = window.Camus;
  const {
    access,
    api,
    baseName,
    clear,
    copyText,
    currentSite,
    debounce,
    deleteFlow,
    editImage,
    fmtBytes,
    fmtDay,
    h,
    icon,
    mediaSource,
    newFolder,
    noSite,
    pickers,
    put,
    schemaEditor,
    state,
    t,
    tags,
    tn,
    ui,
    uploadFiles,
  } = C;
  C.views = C.views || {};

  // How many changes of a description the AI service is told of (see maxDescribeTurns in ai_api.go).
  const MAX_DESCRIBE_TURNS = 10;

  // Where uploads go unless another folder is chosen; offered even before it exists, the first upload creates it. The
  // folder chosen is remembered for the site, and the pickers upload there too (see js/uploads.js).
  const DEFAULT_FOLDER = C.uploadFolder.DEFAULT;
  const folderOf = (p) => p.slice(0, p.lastIndexOf('/')) || '/';

  // What "Show" narrows the view to (#/media/<site>?show=…).
  const SHOWS = {
    attention: (m) => !!(m.undescribed || m.expired || m.expiring),
    undescribed: (m) => !!m.undescribed,
    unused: (m) => !(m.used_by || []).length,
    expiring: (m) => !!(m.expired || m.expiring),
    twins: (m) => !!(m.twins && m.twins.length),
  };
  const showLabels = () => [
    ['', t('All files')],
    ['attention', t('Files that need attention')],
    ['undescribed', t('Images without a description')],
    ['unused', t('Files no page uses')],
    ['expiring', t('Rights expired or ending soon')],
    ['twins', t('Files that are there twice')],
  ];

  // The fields of the metadata of a file of a kind (image, video, audio, document): a field can be meant for some only.
  const fieldsFor = (fields, kind) => fields.filter((f) => !f.kinds || !f.kinds.length || f.kinds.includes(kind));
  const blank = (v) =>
    v === undefined || v === null || (typeof v === 'string' && !v.trim()) || (Array.isArray(v) && !v.length);

  // The site or the library to switch to: the site the UI works on, and the library when there is one.
  function sources(shown) {
    const site = currentSite();
    if (!state.library || !site) return null;
    return h(
      'nav',
      { class: 'tabs media-sources', 'aria-label': t('Media of') },
      [
        [site, t('Site “{site}”', { site: C.siteLabel(site) })],
        [state.library, t('Library')],
      ].map(([source, label]) =>
        h(
          'a',
          {
            href: '#/media/' + encodeURIComponent(source.name),
            class: ['tab', source === shown && 'active'],
            'aria-current': source === shown ? 'page' : null,
            'data-source': source.library ? 'library' : 'site',
          },
          label,
        ),
      ),
    );
  }

  async function mediaView(root, params) {
    const site = mediaSource(params.site) || currentSite();
    if (!site) {
      root.append(noSite());
      return;
    }
    // The library: its files are referenced as lib:/…, and they are used on the pages of every site.
    const library = !!site.library;
    const refOf = (item) => (library ? 'lib:' : 'ref:') + item.path;
    let items = [];
    let folders = [];
    let shown = []; // the files the view shows right now (for "Select all shown")
    const selected = new Set(); // site-relative paths of the chosen files
    // The folder chosen in the tree: the view shows its files and those of the folders in it, and uploads go there.
    let target = C.uploadFolder.of(site.name);
    const sections = h('div', { class: 'media-folders' });
    const tree = h('nav', { class: 'picker-tree media-tree', id: 'media-tree', 'aria-label': t('Folders') });
    const opened = new Set(C.fileTree.wayTo(target)); // the folders open in the tree
    let revealed = null; // the folder the tree last scrolled to (see revealChosen)
    // Where the window is wide, the tree stands beside the files. On a phone it is a drawer that opens from the side,
    // as the menu does (app.css): the bar above the files, which stays in view while they scroll, opens it with a
    // button that names the folder chosen, and uploads into that folder. Choosing a folder, the scrim, the close button
    // or Escape close the drawer.
    const barFolder = h('span', { class: 'media-bar-folder' });
    const drawerToggle = h(
      'button',
      {
        type: 'button',
        class: 'btn media-bar-tree',
        'data-act': 'tree',
        'aria-controls': 'media-side',
        'aria-expanded': 'false',
        onclick: () => openDrawer(!browse.classList.contains('drawer-open')),
      },
      icon('folder'),
      barFolder,
    );
    const bar = h(
      'div',
      { class: 'media-bar' },
      drawerToggle,
      h(
        'button',
        { type: 'button', class: 'btn primary', 'data-act': 'bar-upload', onclick: () => fileInput.click() },
        t('Upload'),
      ),
    );
    const scrim = h('div', { class: 'scrim media-scrim', hidden: true, onclick: () => openDrawer(false) });
    const drawerHead = h(
      'div',
      { class: 'media-drawer-head' },
      h('h2', {}, t('Folders')),
      h(
        'button',
        {
          type: 'button',
          class: 'btn',
          'data-act': 'drawer-new-folder',
          // the drawer closes first: it lies above the dialogs
          onclick: () => {
            openDrawer(false);
            createFolder();
          },
        },
        t('New folder'),
      ),
      h(
        'button',
        {
          type: 'button',
          class: 'icon',
          'data-act': 'close-drawer',
          'aria-label': t('Close'),
          onclick: () => openDrawer(false),
        },
        icon('close'),
      ),
    );
    const side = h('div', { class: 'media-side', id: 'media-side' }, drawerHead, tree);
    side.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && browse.classList.contains('drawer-open')) {
        e.stopPropagation();
        openDrawer(false);
      }
    });
    const browse = h('div', { class: 'media-browse' }, side, scrim, sections);
    function openDrawer(open) {
      if (open === browse.classList.contains('drawer-open')) return;
      browse.classList.toggle('drawer-open', open);
      drawerToggle.setAttribute('aria-expanded', String(open));
      scrim.hidden = !open;
      if (!open) {
        drawerToggle.focus();
        return;
      }
      revealed = null; // opened, the tree shows the chosen folder, wherever it was scrolled before
      revealChosen();
      const chosen = tree.querySelector('.picker-folder[aria-current="true"]');
      if (chosen) chosen.focus();
    }
    const search = h('input', {
      type: 'search',
      placeholder: t('Search by name or tag …'),
      'aria-label': t('Search the media'),
      oninput: debounce(() => draw(), 80),
    });
    const filter = tags.filter(() => draw());
    const showSelect = h(
      'select',
      { 'data-act': 'show', 'aria-label': t('Show'), onchange: () => draw() },
      showLabels().map(([value, label]) => h('option', { value }, label)),
    );
    showSelect.value = SHOWS[params.show] ? params.show : '';
    // the page a file is used on, as its address in its site ("/news/b"); for the library with the name of the site
    const pageLabel = (resourcePath) => {
      const owner = library
        ? state.sites
            .filter((s) => resourcePath.startsWith(s.root + '/'))
            .sort((a, b) => b.root.length - a.root.length)[0]
        : site;
      const address =
        resourcePath
          .slice(owner ? owner.root.length : 0)
          .replace(/\.ya?ml$/, '')
          .replace(/\/index$/, '') || '/';
      return library && owner ? owner.name + ': ' + address : address;
    };
    const uploadHint = h('p', { class: 'muted small', 'data-kind': 'upload-tags', hidden: true });
    // How much the media take, and of how much (the quota of the site or the library).
    const storageInfo = h('p', { class: 'muted small storage-info', 'data-info': 'storage', hidden: true });
    async function drawStorage() {
      let storage;
      try {
        storage = await api.storage(site.name);
      } catch {
        return; // only a hint
      }
      storageInfo.hidden = false;
      storageInfo.classList.toggle('full', storage.quota > 0 && storage.used >= storage.quota * 0.9);
      storageInfo.textContent = storage.quota
        ? t('{used} of {quota} taken', { used: fmtBytes(storage.used), quota: fmtBytes(storage.quota) })
        : t('{used} taken', { used: fmtBytes(storage.used) });
    }
    const selectionBar = h('div', {
      class: 'selection-bar',
      role: 'region',
      'aria-label': t('Selection'),
      hidden: true,
    });
    const fileInput = h('input', {
      type: 'file',
      multiple: true,
      class: 'visually-hidden',
      'aria-label': t('Choose files'),
      onchange: async (e) => {
        await upload(target, [...e.target.files]);
        e.target.value = '';
      },
    });

    put(
      root,
      h(
        'div',
        { class: 'page-head' },
        h(
          'div',
          {},
          h('h1', {}, library ? t('Media – Library') : t('Media – {site}', { site: C.siteLabel(site) })),
          storageInfo,
        ),
        h(
          'div',
          { class: 'row wrap media-head-actions' },
          h(
            'button',
            { type: 'button', class: 'btn', 'data-act': 'new-folder', onclick: createFolder },
            t('New folder'),
          ),
          h('button', { type: 'button', class: 'btn primary', onclick: () => fileInput.click() }, t('Upload')),
          fileInput,
        ),
      ),
      sources(site),
      library
        ? h(
            'p',
            { class: 'muted', 'data-info': 'library' },
            t('Every site can use these files: as lib:/… in fields and links, delivered under /lib/… of every site.'),
          )
        : null,
      h(
        'div',
        { class: 'media-tools' },
        h('div', { class: 'row wrap' }, search, h('label', { class: 'inline' }, t('Show'), ' ', showSelect)),
        filter.el,
        uploadHint,
      ),
      selectionBar,
      bar,
      browse,
    );

    // Drag & drop: onto a folder puts the files there, anywhere else into the chosen folder.
    const zoneOf = (e) => e.target.closest('.media-folder') || sections;
    const mark = (zone) => {
      for (const x of [sections, ...sections.querySelectorAll('.drop')]) x.classList.remove('drop');
      if (zone) zone.classList.add('drop');
    };
    sections.addEventListener('dragover', (e) => {
      e.preventDefault();
      mark(zoneOf(e));
    });
    sections.addEventListener('dragleave', (e) => {
      if (!sections.contains(e.relatedTarget)) mark(null);
    });
    sections.addEventListener('drop', async (e) => {
      e.preventDefault();
      const zone = zoneOf(e);
      mark(null);
      const files = [...(e.dataTransfer ? e.dataTransfer.files : [])];
      if (files.length) await upload(zone.dataset.folder || target, files);
    });

    // The tags the view is filtered by, which new files get.
    const filterTags = () => (filter.active() && !filter.untagged() ? filter.chosen() : []);

    async function upload(folder, files) {
      if (!files.length) return;
      const uploaded = await uploadFiles(site.name, folder, files);
      if (!uploaded.length) return;
      const itemTags = filterTags();
      if (itemTags.length) {
        try {
          await api.changeTags(site.name, uploaded, itemTags);
          tags.forget(site.name);
        } catch (e) {
          ui.reportError(e, t('Tagging the new files'));
        }
      }
      load();
    }

    // A folder chosen in the tree: the view shows it (a search, the tags and "Show" end, which look through every
    // folder), the way to it opens, and uploads go there. A click on the folder chosen already closes it again.
    function choose(folder) {
      const fromDrawer = browse.classList.contains('drawer-open');
      const searching = search.value.trim() || filter.active() || showSelect.value;
      if (folder === target && !searching && opened.has(folder)) opened.delete(folder);
      else for (const at of C.fileTree.wayTo(folder)) opened.add(at);
      target = folder;
      C.uploadFolder.remember(site.name, folder);
      search.value = '';
      showSelect.value = '';
      filter.clear();
      draw();
      openDrawer(false);
      // chosen in the drawer while the files were scrolled: the folder shows from its start, below the bar
      if (fromDrawer && sections.getBoundingClientRect().top < bar.getBoundingClientRect().bottom)
        sections.scrollIntoView({ block: 'start' });
    }

    // A new folder inside the chosen one, which then becomes the target.
    async function createFolder() {
      const made = await newFolder(site, target);
      if (!made) return;
      folders.push({ path: made, pages: 0, media: 0 });
      choose(made);
    }

    // folderName: how the tree and the bar name a folder, the root after the site.
    const folderName = (path) =>
      path === '/' ? (library ? t('Library') : site.name) : path.slice(path.lastIndexOf('/') + 1);

    // treeFolders: the folders of the tree, sorted, and how many files are in each and below it. They are the folders
    // of the site (and the default one even before it exists) but those that hold pages, in them or below, and no
    // files: the folders of the pages are most of a site, and they crowded the files out of the tree, above all on a
    // phone; a file goes beside a page through the content view. The chosen folder and the way to it stay.
    function treeFolders() {
      if (target !== DEFAULT_FOLDER && !folders.some((f) => f.path === target)) target = DEFAULT_FOLDER; // it is gone
      const count = new Map();
      for (const item of items)
        for (const at of C.fileTree.wayTo(folderOf(item.path))) count.set(at, (count.get(at) || 0) + 1);
      const holdsPages = new Set(folders.filter((f) => f.pages).flatMap((f) => C.fileTree.wayTo(f.path)));
      const paths = new Set(['/', DEFAULT_FOLDER, target]);
      for (const folder of folders) if (count.get(folder.path) || !holdsPages.has(folder.path)) paths.add(folder.path);
      for (const path of [...paths]) for (const at of C.fileTree.wayTo(path)) paths.add(at);
      return { sorted: [...paths].sort(C.fileTree.compareFolders), count };
    }

    // The tree of the folders (see treeFolders), each with how many files are in it and below it. A folder shows where
    // every folder it is in is open; the arrow before one opens or closes it, a click on it chooses it, and files
    // dropped on it go into it.
    function fillFolders() {
      const { sorted, count } = treeFolders();
      barFolder.textContent = folderName(target);
      drawerToggle.setAttribute('aria-label', t('Folders: {name}', { name: folderName(target) }));
      const hasSubfolders = (path) => sorted.some((other) => other !== path && C.fileTree.parentOf(other) === path);
      const shown = (path) => path === '/' || C.fileTree.wayTo(C.fileTree.parentOf(path)).every((at) => opened.has(at));
      const scrolled = tree.scrollTop; // emptying the tree scrolls it to the top: a folder opened below would jump away
      clear(tree);
      for (const path of sorted.filter(shown)) {
        const name = folderName(path);
        const isOpen = opened.has(path);
        const node = h(
          'div',
          { class: 'picker-node' },
          hasSubfolders(path)
            ? h(
                'button',
                {
                  type: 'button',
                  class: ['picker-twisty', isOpen && 'open'],
                  'data-toggle': path,
                  'aria-expanded': String(isOpen),
                  'aria-label': isOpen ? t('Close “{name}”', { name }) : t('Open “{name}”', { name }),
                  onclick: () => {
                    if (isOpen) opened.delete(path);
                    else opened.add(path);
                    fillFolders();
                  },
                },
                icon('caret-down'),
              )
            : h('span', { class: 'picker-twisty' }),
          h(
            'button',
            {
              type: 'button',
              class: 'picker-folder',
              'data-folder': path,
              title: path,
              'aria-current': path === target ? 'true' : null,
              'aria-expanded': hasSubfolders(path) ? String(isOpen) : null,
              onclick: () => choose(path),
            },
            icon('folder'),
            h('span', { class: 'grow' }, name),
            h('small', { class: 'muted' }, String(count.get(path) || 0)),
          ),
        );
        // through the CSSOM: the CSP allows no style attributes
        node.style.paddingInlineStart = (path === '/' ? 0 : path.split('/').length - 1) * 16 + 'px';
        tree.append(node);
      }
      tree.scrollTop = scrolled;
      revealChosen();
    }
    // revealChosen scrolls the tree to the chosen folder when it has become another one or the drawer of a phone was
    // opened, as when the view opens with a folder remembered deep down, which a tree lower than the folders hid. A
    // folder the person scrolled away from stays where it is until another is chosen.
    function revealChosen() {
      const node = tree.querySelector('.picker-folder[aria-current="true"]');
      if (revealed === target || !node || !tree.clientHeight) return; // the same, or not laid out yet
      revealed = target;
      const frame = tree.getBoundingClientRect();
      const box = node.getBoundingClientRect();
      if (box.top < frame.top || box.bottom > frame.bottom)
        tree.scrollTop += box.top - frame.top - (tree.clientHeight - box.height) / 2;
    }
    // Files dropped on a folder of the tree go into it, and it is chosen, to show them.
    const treeFolderOf = (e) => e.target.closest('.picker-folder[data-folder]');
    tree.addEventListener('dragover', (e) => {
      const folder = treeFolderOf(e);
      for (const marked of tree.querySelectorAll('.drop')) if (marked !== folder) marked.classList.remove('drop');
      if (!folder) return;
      e.preventDefault();
      folder.classList.add('drop');
    });
    tree.addEventListener('dragleave', (e) => {
      if (!tree.contains(e.relatedTarget))
        for (const marked of tree.querySelectorAll('.drop')) marked.classList.remove('drop');
    });
    tree.addEventListener('drop', async (e) => {
      const folder = treeFolderOf(e);
      if (!folder) return;
      e.preventDefault();
      folder.classList.remove('drop');
      const files = [...(e.dataTransfer ? e.dataTransfer.files : [])];
      if (!files.length) return;
      choose(folder.dataset.folder);
      await upload(folder.dataset.folder, files);
    });

    // The tags of everything, for the filter: how many files and folders have each one.
    function recount() {
      filter.update(tags.count([...items.map((m) => tags.of(m.meta)), ...folders.map((f) => tags.of(f.meta))]));
    }

    // The metadata of a file or folder changed (subject.rel: its site-relative path).
    function apply(rel, folder, meta) {
      const entry = folder ? folders.find((f) => f.path === rel) : items.find((m) => m.path === rel);
      if (entry) entry.meta = meta;
    }

    function changed() {
      tags.forget(site.name);
      pickers.forget(site.name);
      recount();
      draw();
    }

    // The metadata of a file or folder in a dialog, with the fields the site defines for them (the tags at least; for a
    // file those meant for its kind). For a file also: what the file says about itself that is not filled in yet (to
    // take over), whether its rights end, and the pages that use it (item: its entry in the media list).
    // The texts of the metadata of a file in the further languages (values.translations, see model.MetaTranslations):
    // per language the fields a translation has of its own (a description, a caption, a credit), each with the text as
    // it is beneath. The library serves every site, so it offers the further languages of all of them.
    function translatedMeta(values, fields) {
      const langs = site.languages
        ? site.languages.slice(1)
        : [...new Set((C.state.sites || []).flatMap((s) => (s.languages || []).slice(1)))];
      const own = fields.filter((f) =>
        f.translate === undefined ? ['text', 'textarea', 'blocks'].includes(f.type) : f.translate,
      );
      if (!langs.length || !own.length) return null;
      const all = values.translations && typeof values.translations === 'object' ? values.translations : {};
      values.translations = all;
      const base = site.languages ? site.languages[0].toUpperCase() : '';
      return langs.map((lang) => {
        const texts = all[lang] && typeof all[lang] === 'object' ? all[lang] : (all[lang] = {});
        return h(
          'details',
          { class: 'section meta-translation', 'data-lang': lang, open: Object.keys(texts).length > 0 },
          h('summary', {}, t('Texts in {lang}', { lang: lang.toUpperCase() })),
          schemaEditor(
            texts,
            { fields: own },
            {
              site: site.name,
              idPrefix: 'file-meta-' + lang + '-',
              onChange: () => {},
              original: base ? { values, lang: base } : null,
            },
          ),
        );
      });
    }

    // The languages of the descriptions of a file: that of the site first, then its further ones (for the library:
    // those of every site, the first that of the first site).
    function metaLanguages() {
      const sites = C.state.sites || [];
      const base = site.languages
        ? site.languages[0]
        : (sites[0] && sites[0].languages && sites[0].languages[0]) || 'en';
      const further = site.languages ? site.languages.slice(1) : sites.flatMap((s) => (s.languages || []).slice(1));
      return [...new Set([base, ...further])];
    }

    // The button that asks the AI service for descriptions of an image (item), where the site uses it for that: a
    // raster image, or an SVG, which the service reads from its code.
    function describeButton(item, onclick) {
      const describable = item && item.kind === 'image' && (item.raster || /\.svg$/i.test(item.path));
      if (!describable || !C.ai.can(site, 'describe')) return null;
      return h(
        'p',
        { class: 'ai-offer' },
        h(
          'button',
          { type: 'button', class: 'btn small', 'data-act': 'describe', onclick },
          icon('ai'),
          t('Suggest a description'),
        ),
      );
    }

    // The AI service suggests a description of the image at rel in each language, and changes it as the editor asks:
    // a conversation ("more detailed", "with the text of the poster"), in which the editor may also change the latest
    // suggestion by hand. Those the editor takes go into the form (values), which render draws anew; saving the dialog
    // saves them.
    async function suggestDescriptions(rel, values, render) {
      const langs = metaLanguages();
      const context = [
        values.caption ? 'caption: ' + values.caption : '',
        values.credit ? 'credit: ' + values.credit : '',
      ]
        .filter(Boolean)
        .join('; ');
      const ask = (history) =>
        C.ai.run(t('Describing the image'), (signal) =>
          api.aiDescribe(site.name, rel, { langs, context, history: history.slice(-MAX_DESCRIBE_TURNS) }, signal),
        );
      const first = await ask([]);
      if (!first) return;
      // the suggestions, each with what the editor asked to change in it (the latest without)
      const turns = [{ descriptions: first.descriptions }];
      let fields = []; // [language, textarea] of the latest suggestion
      const latest = () => {
        const edited = {};
        for (const [lang, area] of fields) {
          const text = area.value.replace(/\s+/g, ' ').trim(); // a description is one line
          if (text) edited[lang] = text;
        }
        return edited;
      };
      const log = h('div', { class: 'help-log describe-log', 'aria-live': 'polite' });
      const draw = () => {
        const last = turns[turns.length - 1];
        const label = (lang) => t('Description in {lang}', { lang: lang.toUpperCase() });
        fields = langs
          .filter((lang) => last.descriptions[lang])
          .map((lang) => [
            lang,
            h('textarea', { rows: 3, value: last.descriptions[lang], 'data-lang': lang, 'aria-label': label(lang) }),
          ]);
        put(
          clear(log),
          turns.map((turn) => [
            h(
              'div',
              { class: 'help-turn assistant', 'data-turn': 'assistant' },
              turn === last
                ? fields.map(([lang, area]) => h('label', { class: 'stack' }, label(lang), area))
                : langs
                    .filter((lang) => turn.descriptions[lang])
                    .map((lang) => h('p', {}, h('strong', {}, lang.toUpperCase() + ': '), turn.descriptions[lang])),
            ),
            turn.instructions ? h('div', { class: 'help-turn user', 'data-turn': 'user' }, turn.instructions) : null,
          ]),
        );
        log.scrollTop = log.scrollHeight;
      };
      const request = h('textarea', {
        rows: 2,
        'data-field': 'describe-ask',
        'aria-label': t('What should be different?'),
        placeholder: t('What should be different? Say “more detailed” or “with the text of the poster”.'),
        onkeydown: (e) => {
          if (e.key === 'Enter' && !e.shiftKey) {
            e.preventDefault();
            again();
          }
        },
      });
      const again = async () => {
        const instructions = request.value.trim();
        if (!instructions) return;
        const last = turns[turns.length - 1];
        const edited = latest();
        if (Object.keys(edited).length) last.descriptions = edited; // the suggestion as the editor left it
        last.instructions = instructions;
        const out = await ask(
          turns.map(({ descriptions, instructions: asked }) => ({ descriptions, instructions: asked })),
        );
        if (!out) {
          delete last.instructions; // the request stays in the field, to send again
          draw();
          return;
        }
        turns.push({ descriptions: out.descriptions });
        request.value = '';
        draw();
        request.focus();
      };
      draw();
      const taken = await ui.modal({
        title: t('Suggested descriptions'),
        wide: true,
        content: [
          log,
          h(
            'form',
            {
              class: 'help-ask',
              onsubmit: (e) => {
                e.preventDefault();
                again();
              },
            },
            request,
            h('button', { type: 'submit', class: 'btn', 'data-act': 'describe-again' }, icon('ai'), t('Revise')),
          ),
          h('p', { class: 'muted small' }, t('Check them before you use them: the AI service can be wrong.')),
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close(null) },
          { label: t('Use them'), kind: 'primary', onClick: (close) => close(latest()) },
        ],
      }).closed;
      if (!taken) return;
      for (const [lang, text] of Object.entries(taken)) {
        if (lang === langs[0]) values.alt = text;
        else {
          values.translations =
            values.translations && typeof values.translations === 'object' ? values.translations : {};
          values.translations[lang] = { ...(values.translations[lang] || {}), alt: text };
        }
      }
      render();
    }

    // The focal point the AI service sees in the image at rel, asked for while its details are open: when the site
    // uses the service for it, the image has a focal point to set and the service was not asked for it yet. A promise
    // of {focus, subject} (null when the service gives none), which answer.suggested takes over for the next render;
    // signal gives up on it.
    function focusOfAI({ rel, item, fields, answer, signal }) {
      const wanted =
        item &&
        item.kind === 'image' &&
        item.raster &&
        C.ai.can(site, 'focus') &&
        !(answer.suggested && answer.suggested.by === 'ai') &&
        fields.some((f) => f.type === 'focus');
      if (!wanted) return null;
      return api
        .aiFocus(site.name, rel, { lang: C.i18n.lang }, signal)
        .then((found) => {
          answer.suggested = { focus: found.focus, by: 'ai', subject: found.subject };
          return found;
        })
        .catch(() => null);
    }

    // drawingRatio gives the ratio of width to height of an SVG that has no size of its own, only a viewBox: such an
    // image is drawn as large as its box, and a box that takes its size from the image (the pad of the focal point)
    // would have none, so it is given the ratio instead. null for any other image, or when the file cannot be read.
    async function drawingRatio(url) {
      try {
        const res = await fetch(url, { credentials: 'same-origin' });
        if (!res.ok) return null;
        const svg = new DOMParser().parseFromString(await res.text(), 'image/svg+xml').documentElement;
        if (!svg || svg.localName !== 'svg') return null;
        const absolute = (value) => /^\s*[\d.]+\s*(px)?\s*$/.test(value || '');
        if (absolute(svg.getAttribute('width')) && absolute(svg.getAttribute('height'))) return null;
        const box = (svg.getAttribute('viewBox') || '')
          .trim()
          .split(/[\s,]+/)
          .map(Number);
        return box.length === 4 && box[2] > 0 && box[3] > 0 ? box[2] / box[3] : null;
      } catch {
        return null;
      }
    }

    async function editMeta(rel, folder, name, item) {
      let answer;
      try {
        answer = await api.meta(site.name, rel);
      } catch (e) {
        ui.reportError(e, t('Loading the metadata'));
        return;
      }
      const all = (folder ? site.folder_meta : site.file_meta) || [];
      const fields = folder || !item ? all : fieldsFor(all, item.kind);
      let values = { ...answer.meta };
      let version = answer.version;
      const embedded = answer.embedded || {};
      const notice = h('p', { class: 'banner warn', role: 'status', hidden: true });
      const offer = h('div', { class: 'banner', 'data-info': 'embedded', hidden: true });
      const form = h('div', { class: 'meta-form' });
      // The fields the file has something for that is not filled in here (tags: that are not there yet).
      const missing = () =>
        fields.filter((f) => {
          if (blank(embedded[f.name])) return false;
          if (f.name !== 'tags') return blank(values[f.name]);
          const have = tags.of(values).map((x) => x.toLowerCase());
          return embedded.tags.some((x) => !have.includes(String(x).toLowerCase()));
        });
      const drawOffer = () => {
        const list = missing();
        offer.hidden = !list.length;
        if (!list.length) return clear(offer);
        put(
          clear(offer),
          h(
            'p',
            {},
            t('The file says something about itself that is not filled in here: {fields}.', {
              fields: list.map((f) => f.label || f.name).join(', '),
            }),
          ),
          h(
            'button',
            {
              type: 'button',
              class: 'btn small',
              'data-act': 'take-embedded',
              onclick: () => {
                for (const f of missing()) {
                  values[f.name] = f.name === 'tags' ? [...tags.of(values), ...embedded.tags] : embedded[f.name];
                }
                if (values.tags) values.tags = tags.of(values); // without repeats
                render();
              },
            },
            t('Take it over'),
          ),
        );
      };
      // the image itself, for the focal point (see the field type "focus")
      const image =
        !folder && item && item.kind === 'image' ? api.previewURL(site.name, rel, item.raster ? 'w=640' : '') : '';
      const imageRatio = image && /\.svg$/i.test(rel) ? await drawingRatio(image) : null;
      const focusAsked = new AbortController();
      const focusSuggestion = folder ? null : focusOfAI({ rel, item, fields, answer, signal: focusAsked.signal });
      const render = () => {
        put(
          clear(form),
          schemaEditor(
            values,
            { fields },
            {
              site: site.name,
              idPrefix: 'file-meta-',
              onChange: drawOffer,
              image,
              imageRatio,
              ratios: site.ratios,
              suggestedFocus: answer.suggested && answer.suggested.focus,
              suggestedBy: answer.suggested && answer.suggested.by,
              suggestedSubject: answer.suggested && answer.suggested.subject,
              focusSuggestion,
            },
          ),
          folder ? null : translatedMeta(values, fields),
          library ? null : accessOf(values, rel, folder),
        );
        drawOffer();
      };
      render();
      const file = !folder && item;
      const describe = describeButton(file, () => suggestDescriptions(rel, values, render));
      const dlg = ui.modal({
        title: folder ? t('Metadata of the folder {folder}', { folder: rel }) : t('Metadata of “{name}”', { name }),
        wide: !folder,
        content: [
          notice,
          file && expiryNotice(item),
          file && C.tasks.strip(site.root + rel, { label: name }),
          offer,
          describe,
          form,
          file && usesOf(item, () => dlg.close(null)),
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close(null) },
          {
            label: t('Save'),
            kind: 'primary',
            onClick: async (close) => {
              try {
                close(await api.saveMeta(site.name, rel, values, version));
              } catch (e) {
                if (!(e instanceof api.ApiError) || e.status !== 409 || !e.data || e.data.conflict !== 'changed') {
                  ui.reportError(e, t('Saving the metadata'));
                  return;
                }
                values = { ...e.data.meta };
                version = e.data.version;
                render();
                notice.textContent = t(
                  'Someone else changed them in the meantime. This is what is there now; make your change again.',
                );
                notice.hidden = false;
              }
            },
          },
        ],
      });
      const saved = await dlg.closed;
      focusAsked.abort(); // a suggestion still on its way is of no use any more
      if (!saved) return;
      apply(rel, folder, saved.meta);
      changed();
      ui.toast(t('Saved. It goes live when you publish.'), 'success');
      await carryRights(item, answer.meta, saved.meta);
      if (!folder) load(); // what the file lacks, as the server sees it now
    }

    // Who may see a file or a folder on the live site (access.js); the library has nothing to keep from anybody: what
    // is in it is there for every site.
    function accessOf(values, rel, folder) {
      return access.section(values, { site: site.name, address: rel, folder });
    }

    // The images cut out of an image in the image editor (their source is it), in its details.
    function derivedOf(item) {
      const derived = item.derived || [];
      if (!derived.length) return null;
      return h(
        'div',
        { class: 'media-uses', 'data-info': 'derived' },
        h('h3', {}, t('Cut out of it')),
        h(
          'ul',
          {},
          derived.map((p) => h('li', {}, h('code', {}, p))),
        ),
      );
    }

    // carryRights offers to give the images cut out of item its credit, rights and expiry, where saving its details
    // changed them: they are derived from it and stand under the same rights.
    async function carryRights(item, before = {}, after = {}) {
      const derived = (item && item.derived) || [];
      const fields = ['credit', 'license', 'expires'].filter(
        (f) =>
          JSON.stringify(blank(before[f]) ? null : before[f]) !== JSON.stringify(blank(after[f]) ? null : after[f]),
      );
      if (!derived.length || !fields.length) return;
      const carry = await ui.confirmDialog({
        title: t('Carry the rights over?'),
        message: tn(
          derived.length,
          'An image was cut out of this one: {names}. Give it the same credit, rights and expiry?',
          '{n} images were cut out of this one: {names}. Give them the same credit, rights and expiry?',
          { names: derived.map(baseName).join(', ') },
        ),
        confirmLabel: t('Carry over'),
      });
      if (!carry) return;
      const set = {};
      const unset = [];
      for (const f of fields) {
        if (blank(after[f])) unset.push(f);
        else set[f] = after[f];
      }
      try {
        await api.changeMeta(site.name, derived, set, unset);
        ui.toast(tn(derived.length, 'Carried over to {n} image.', 'Carried over to {n} images.'), 'success');
      } catch (e) {
        ui.reportError(e, t('Carrying the rights over'));
      }
    }

    // The image editor (js/image-editor.js): a new image cut out of item and shrunk, beside it in its folder.
    async function cutOut(item) {
      const made = await editImage(site.name, item, { ratios: site.ratios, existing: items.map((m) => m.path) });
      if (!made) return;
      pickers.forget(site.name);
      tags.forget(site.name);
      ui.toast(
        made.replaced
          ? t('Replaced: {name}. Every page shows the new image once you publish.', { name: baseName(made.path) })
          : t('Saved as a new image: {name}. It goes live when you publish.', { name: baseName(made.path) }),
        'success',
      );
      load();
    }

    // When the rights of a file end, said in its details (nothing while they do not end soon).
    function expiryNotice(item) {
      if (!item.expired && !item.expiring) return null;
      const date = fmtDay((item.meta || {}).expires);
      return h(
        'p',
        { class: ['banner', item.expired ? 'error' : 'warn'], 'data-info': 'expiry' },
        item.expired
          ? t('Usable until {date}: the site no longer shows this file and no longer delivers it.', { date })
          : t('Usable until {date}: from the day after, the site no longer shows it.', { date }),
      );
    }

    // The pages that use a file, as links into the editor (leaving closes the details), and the images cut out of it.
    function usesOf(item, leave) {
      const used = item.used_by || [];
      return h(
        'div',
        {},
        h(
          'div',
          { class: 'media-uses', 'data-info': 'uses' },
          h('h3', {}, t('Used on')),
          used.length
            ? h(
                'ul',
                {},
                used.map((p) => h('li', {}, h('a', { href: '#/edit' + p, onclick: leave }, pageLabel(p)))),
              )
            : h('p', { class: 'muted' }, t('No page uses this file.')),
        ),
        derivedOf(item),
      );
    }

    // Tags for all chosen files at once (adding), or away from all of them (not adding).
    async function bulk(adding) {
      const paths = [...selected];
      let list = [];
      const field = tags.input({
        site: site.name,
        label: t('Tags'),
        placeholder: t('e.g. summer party, stage'),
        onChange: (l) => {
          list = l;
        },
      });
      const take = (tag) => {
        field.field.value = tags.parse(field.field.value + ',' + tag).join(', ') + ', ';
        list = tags.parse(field.field.value);
        field.field.focus();
      };
      const present = tags.count(paths.map((p) => tags.of((items.find((m) => m.path === p) || {}).meta)));
      const dlg = ui.modal({
        title: adding ? t('Add tags') : t('Remove tags'),
        content: [
          h(
            'p',
            {},
            adding
              ? tn(
                  paths.length,
                  'These tags are added to the chosen file:',
                  'These tags are added to the {n} chosen files:',
                )
              : tn(
                  paths.length,
                  'These tags are removed from the chosen file:',
                  'These tags are removed from the {n} chosen files:',
                ),
          ),
          field,
          !adding && present.length
            ? h(
                'div',
                { class: 'row wrap present-tags' },
                h('span', { class: 'muted' }, t('The chosen files have:')),
                present.map((x) =>
                  h(
                    'button',
                    { type: 'button', class: 'chip filter-chip', onclick: () => take(x.tag) },
                    x.tag,
                    h('small', {}, ' ', x.count),
                  ),
                ),
              )
            : null,
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close(null) },
          {
            label: adding ? t('Add') : t('Remove'),
            kind: 'primary',
            onClick: async (close) => {
              if (!list.length) {
                field.field.focus();
                return;
              }
              try {
                close(await api.changeTags(site.name, paths, adding ? list : [], adding ? [] : list));
              } catch (e) {
                ui.reportError(e, adding ? t('Add tags') : t('Remove tags'));
              }
            },
          },
        ],
      });
      const result = await dlg.closed;
      if (!result) return;
      const done = Object.entries(result.changed || {});
      for (const [rel, meta] of done) apply(rel, false, meta);
      changed();
      ui.toast(
        done.length
          ? tn(
              done.length,
              'The tags of {n} file were changed. It goes live when you publish.',
              'The tags of {n} files were changed. They go live when you publish.',
            )
          : t('Nothing changed: the files already had these tags, or did not have them.'),
        'success',
      );
    }

    // What the chosen files say about themselves (IPTC/XMP) fills the empty fields of their metadata.
    async function takeEmbedded() {
      let result;
      try {
        result = await api.takeEmbedded(site.name, [...selected]);
      } catch (e) {
        ui.reportError(e, t('Take over what the files say'));
        return;
      }
      const done = Object.entries(result.changed || {});
      for (const [rel, meta] of done) apply(rel, false, meta);
      changed();
      if (done.length) load();
      ui.toast(
        done.length
          ? tn(
              done.length,
              'Taken over for {n} file. It goes live when you publish.',
              'Taken over for {n} files. They go live when you publish.',
            )
          : t('The files say nothing that is not filled in already.'),
        'success',
      );
    }

    // Fields of the metadata for all chosen files at once: a credit for a whole shoot, the rights, an expiry. Only the
    // fields filled in are set; the others stay as they are. The fields are those of the kinds chosen (an image
    // description only with images), without the tags (they have actions of their own).
    async function setFields() {
      const paths = [...selected];
      const kinds = new Set(paths.map((p) => (items.find((m) => m.path === p) || {}).kind));
      const fields = (site.file_meta || []).filter(
        (f) => f.name !== 'tags' && (!f.kinds || !f.kinds.length || f.kinds.some((k) => kinds.has(k))),
      );
      const values = {};
      const notice = h('p', { class: 'banner warn', role: 'status', hidden: true });
      const dlg = ui.modal({
        title: t('Set fields'),
        wide: true,
        content: [
          h(
            'p',
            {},
            tn(
              paths.length,
              'The fields filled in here are set for the chosen file; the empty ones stay as they are.',
              'The fields filled in here are set for the {n} chosen files; the empty ones stay as they are.',
            ),
          ),
          notice,
          schemaEditor(values, { fields }, { site: site.name, idPrefix: 'bulk-meta-', onChange: () => {} }),
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close(null) },
          {
            label: t('Set'),
            kind: 'primary',
            onClick: async (close) => {
              const set = Object.fromEntries(Object.entries(values).filter(([, v]) => !blank(v) && v !== false));
              if (!Object.keys(set).length) {
                notice.textContent = t('Fill in at least one field.');
                notice.hidden = false;
                return;
              }
              try {
                close(await api.changeMeta(site.name, paths, set));
              } catch (e) {
                ui.reportError(e, t('Set fields'));
              }
            },
          },
        ],
      });
      const result = await dlg.closed;
      if (!result) return;
      const done = Object.entries(result.changed || {});
      for (const [rel, meta] of done) apply(rel, false, meta);
      changed();
      if (done.length) load();
      ui.toast(
        done.length
          ? tn(
              done.length,
              'The fields of {n} file were set. It goes live when you publish.',
              'The fields of {n} files were set. They go live when you publish.',
            )
          : t('Nothing changed: the files had these values already.'),
        'success',
      );
    }

    function drawSelection() {
      clear(selectionBar);
      // deleted or moved in the meantime
      for (const p of [...selected]) if (!items.some((m) => m.path === p)) selected.delete(p);
      selectionBar.hidden = !selected.size;
      if (!selected.size) return;
      selectionBar.append(
        h('strong', {}, tn(selected.size, '{n} file chosen', '{n} files chosen')),
        h(
          'div',
          { class: 'row wrap' },
          h(
            'button',
            { type: 'button', class: 'btn small', 'data-act': 'add-tags', onclick: () => bulk(true) },
            icon('add'),
            t('Add tags'),
          ),
          h(
            'button',
            { type: 'button', class: 'btn small', 'data-act': 'remove-tags', onclick: () => bulk(false) },
            t('Remove tags'),
          ),
          h(
            'button',
            { type: 'button', class: 'btn small', 'data-act': 'set-fields', onclick: setFields },
            icon('edit'),
            t('Set fields …'),
          ),
          h(
            'button',
            {
              type: 'button',
              class: 'btn small',
              'data-act': 'take-embedded',
              title: t('Fill the empty fields with what the files say about themselves (IPTC/XMP)'),
              onclick: takeEmbedded,
            },
            t('Take over what the files say'),
          ),
          shown.some((m) => !selected.has(m.path))
            ? h(
                'button',
                {
                  type: 'button',
                  class: 'btn small text',
                  'data-act': 'select-shown',
                  onclick: () => {
                    for (const m of shown) selected.add(m.path);
                    draw();
                  },
                },
                t('Choose all shown'),
              )
            : null,
          h(
            'button',
            {
              type: 'button',
              class: 'btn small text',
              'data-act': 'clear-selection',
              onclick: () => {
                selected.clear();
                draw();
              },
            },
            t('Clear the choice'),
          ),
        ),
      );
    }

    // What a file lacks and where it is used, as chips: rights that expired or end soon, an image shown without a
    // description, and on how many pages it is (a click opens its details, which name them).
    function stateOf(item, open) {
      const chips = [];
      const date = fmtDay((item.meta || {}).expires);
      if (item.expired)
        chips.push(
          h(
            'span',
            { class: 'chip deleted', 'data-state': 'expired', title: t('The site no longer shows it.') },
            t('Expired (usable until {date})', { date }),
          ),
        );
      else if (item.expiring)
        chips.push(h('span', { class: 'chip modified', 'data-state': 'expiring' }, t('Usable until {date}', { date })));
      if (item.undescribed)
        chips.push(
          h(
            'span',
            {
              class: 'chip modified',
              'data-state': 'undescribed',
              title: t('A page shows it, but neither the page nor the medium describes it for screen readers.'),
            },
            t('No description'),
          ),
        );
      if (item.twins && item.twins.length)
        chips.push(
          h(
            'span',
            {
              class: 'chip',
              'data-state': 'twins',
              title: t('The same content is there as: {refs}', { refs: item.twins.join(', ') }),
            },
            t('Twice'),
          ),
        );
      const uses = (item.used_by || []).length;
      chips.push(
        h(
          'button',
          { type: 'button', class: 'chip use-chip', 'data-state': uses ? 'used' : 'unused', onclick: open },
          uses ? tn(uses, 'On {n} page', 'On {n} pages') : t('Not used'),
        ),
      );
      return h('div', { class: 'media-state' }, chips);
    }

    function card(item) {
      const name = baseName(item.path);
      const more = moreMenu(item, name);
      const itemTags = tags.of(item.meta);
      const figure = h('figure', {
        class: ['media-card', selected.has(item.path) && 'selected'],
        'data-path': item.path,
      });
      const check = h('input', {
        type: 'checkbox',
        checked: selected.has(item.path),
        'aria-label': t('Choose {name}', { name }),
        onchange: (e) => {
          if (e.target.checked) selected.add(item.path);
          else selected.delete(item.path);
          figure.classList.toggle('selected', e.target.checked);
          drawSelection();
        },
      });
      figure.append(
        h(
          'div',
          { class: 'media-thumb-box' },
          h(
            'a',
            {
              href: api.previewURL(site.name, item.path),
              target: '_blank',
              rel: 'noopener',
              class: 'media-thumb',
              'aria-label': t('Open {name}', { name }),
            },
            pickers.thumb(site.name, item),
          ),
          h('label', { class: 'media-check', title: t('Choose {name}', { name }) }, check),
        ),
        h(
          'figcaption',
          {},
          h('strong', { title: item.path }, name),
          h('small', { class: 'muted' }, ' ', fmtBytes(item.size)),
          stateOf(item, () => editMeta(item.path, false, name, item)),
          h('div', { class: 'media-tags' }, access.chip(item.meta && item.meta.access), tags.chips(itemTags)),
          // two buttons, the details and "More" with everything else, so that they fit a card of half a phone
          h(
            'div',
            { class: 'media-actions' },
            h(
              'button',
              {
                type: 'button',
                class: 'btn small',
                'data-act': 'meta',
                title: t('Details of {name}', { name }),
                'aria-label': t('Details of {name}', { name }),
                onclick: () => editMeta(item.path, false, name, item),
              },
              icon('edit'),
              h('span', { class: 'btn-label' }, t('Details')),
            ),
            more,
          ),
        ),
      );
      // a right-click on the card opens its menu "More" at the pointer
      ui.contextMenu(figure, more);
      return figure;
    }

    // The menu "More" of a file: editing an image (one of pixels), copying its reference, then duplicating, copying,
    // renaming and moving it with the dialog of the content list (see relocate.js), which shows what changes before
    // it does it and updates the references to it; deleting it comes last.
    function moreMenu(item, name) {
      const cut =
        item.kind === 'image' && item.raster
          ? {
              id: 'edit-image',
              label: t('Edit image'),
              icon: 'crop',
              title: t('Cut out and shrink {name}, as a new image', { name }),
              onClick: () => cutOut(item),
            }
          : null;
      const reference = {
        id: 'reference',
        label: t('Copy reference'),
        icon: 'link',
        onClick: async () => {
          await copyText(refOf(item));
          ui.toast(t('Reference copied: {ref}', { ref: refOf(item) }), 'success');
        },
      };
      const relocate = C.relocate.menuItems({
        site,
        path: item.resource,
        isDir: false,
        onDone: () => {
          selected.clear();
          pickers.forget(site.name);
          tags.forget(site.name);
          load();
        },
      });
      const remove = {
        id: 'delete',
        label: t('Delete'),
        icon: 'delete',
        danger: true,
        onClick: async () => {
          if (await deleteFlow(item.resource, name)) {
            selected.delete(item.path);
            pickers.forget(site.name);
            tags.forget(site.name);
            load();
          }
        },
      };
      const items = [cut, reference, ...relocate, remove].filter(Boolean);
      return ui.menu(t('More'), items, { id: 'more', title: t('More for {name}', { name }) });
    }

    function folderHead(folder, count) {
      const info = folders.find((f) => f.path === folder);
      const itemTags = tags.of(info && info.meta);
      return h(
        'h2',
        { class: 'media-folder-head' },
        h('code', {}, folder),
        h('span', { class: 'muted' }, tn(count, '{n} file', '{n} files')),
        folder === target ? h('span', { class: 'chip' }, t('Upload target')) : null,
        access.chip(info && info.meta && info.meta.access),
        tags.chips(itemTags),
        info && folder !== '/'
          ? h(
              'button',
              {
                type: 'button',
                class: 'btn small text',
                'data-act': 'folder-tags',
                title: t('Tags of the folder {folder}', { folder }),
                'aria-label': t('Tags of the folder {folder}', { folder }),
                onclick: () => editMeta(folder, true, folder),
              },
              icon(itemTags.length ? 'edit' : 'tag'),
              itemTags.length ? null : t('Tags'),
            )
          : null,
      );
    }

    // The media by folder: those of the folder chosen in the tree, which comes first and is there even while it is
    // empty, and of the folders in it. A search, a filter or "Show" look through every folder instead: a search finds
    // names and tags; the filter shows the files with the chosen tags, and the folders that have them with everything
    // in them; "Show" the files that lack something.
    function draw() {
      fillFolders();
      clear(sections);
      const query = search.value.trim().toLowerCase();
      const filtering = filter.active();
      const showing = SHOWS[showSelect.value];
      const folderTags = new Map(folders.map((f) => [f.path, tags.of(f.meta)]));
      const folderMatches = (folder) => filtering && !filter.untagged() && filter.test(folderTags.get(folder) || []);
      const found = (text, itemTags) =>
        !query || text.toLowerCase().includes(query) || itemTags.some((x) => x.toLowerCase().includes(query));
      const searching = !!(query || filtering || showing);
      const inTarget = (path) => target === '/' || path === target || path.startsWith(target + '/');
      const visible = (item, itemTags) =>
        (searching || inTarget(folderOf(item.path))) &&
        found(item.path, itemTags) &&
        (!filtering || filter.test(itemTags) || folderMatches(folderOf(item.path))) &&
        (!showing || showing(item));
      const byFolder = new Map();
      if (!searching) byFolder.set(target, []);
      shown = items.filter((item) => visible(item, tags.of(item.meta)));
      for (const item of shown) {
        const folder = folderOf(item.path);
        if (!byFolder.has(folder)) byFolder.set(folder, []);
        byFolder.get(folder).push(item);
      }
      for (const f of folders) {
        if (!showing && folderMatches(f.path) && !byFolder.has(f.path) && found(f.path, folderTags.get(f.path)))
          byFolder.set(f.path, []);
      }
      const itemTags = filterTags();
      uploadHint.hidden = !itemTags.length;
      uploadHint.textContent = itemTags.length
        ? t('New files get the tags {tags}.', { tags: itemTags.join(', ') })
        : '';
      drawSelection();
      if (!byFolder.size) {
        sections.append(h('div', { class: 'empty' }, h('p', {}, t('Nothing found.'))));
        return;
      }
      for (const folder of [...byFolder.keys()].sort((a, b) => (b === target) - (a === target) || (a < b ? -1 : 1))) {
        const list = byFolder.get(folder);
        sections.append(
          h(
            'section',
            { class: 'media-folder', 'data-folder': folder },
            folderHead(folder, list.length),
            list.length
              ? h('div', { class: 'media-grid' }, list.map(card))
              : h('div', { class: 'empty' }, h('p', {}, t('No media here yet. Drag files here or use “Upload”.'))),
          ),
        );
      }
    }

    async function load() {
      try {
        [items, folders] = await Promise.all([api.media(site.name), api.folders(site.name)]);
      } catch (e) {
        ui.reportError(e, t('Loading the media'));
        return;
      }
      recount();
      draw();
      drawStorage();
    }
    // An address that names a file (#/media/<site>?file=/media/x.jpg, from a task) opens its details.
    load().then(() => {
      const item = params.file && items.find((x) => x.path === params.file);
      if (item) editMeta(item.path, false, baseName(item.path), item);
    });
  }

  C.views.media = mediaView;
})();
