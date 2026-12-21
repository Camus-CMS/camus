// Picker dialog for internal references: pages ("ref:/news/a") and media ("ref:/media/logo.png"), also those of the
// library ("lib:/media/logo.png", see docs/DAM.md).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, baseName, clear, debounce, fmtBytes, h, icon, t, tags, tn, ui } = C;

  const cache = new Map(); // site → {at, pages, media}
  async function load(site) {
    const hit = cache.get(site);
    if (hit && Date.now() - hit.at < 20000) return hit;
    const [pages, media] = await Promise.all([api.pages(site), api.media(site)]);
    const v = { at: Date.now(), pages, media };
    cache.set(site, v);
    return v;
  }
  // The media of the library, loaded like those of a site (it has no pages); null while there is no library.
  async function loadLibrary() {
    if (!C.state.library) return null;
    const hit = cache.get(C.LIBRARY);
    if (hit && Date.now() - hit.at < 20000) return hit;
    const v = { at: Date.now(), pages: [], media: await api.media(C.LIBRARY) };
    cache.set(C.LIBRARY, v);
    return v;
  }
  function forget(site) {
    cache.delete(site);
  }
  // Which of the references that lead nowhere the user sees lead into a hidden part of the site they do not see: no
  // broken links, which the editor names as such (a Set; empty where the server cannot say).
  async function unseen(site, refs) {
    if (!site || !refs.length) return new Set();
    try {
      return new Set((await api.unseenRefs(site, refs)).unseen);
    } catch {
      return new Set();
    }
  }

  function thumb(site, item) {
    if (item.kind !== 'image')
      return h('span', { class: 'thumb file' }, item.kind === 'video' ? '▶' : item.kind === 'audio' ? '♪' : '≣');
    return h('img', {
      class: 'thumb',
      loading: 'lazy',
      alt: '',
      src: api.previewURL(site, item.path, item.raster ? 'w=160' : ''),
    });
  }

  const LIMIT = 200; // entries a list shows at once: the search or a folder narrows a longer one down
  const VIEW_KEY = 'camus.pickerView'; // how the files are shown, "list" or "folders": remembered in the browser
  const FOLDER_KEY = 'camus.pickerFolder'; // {site or library, "pages:" and a site: the folder chosen last}
  const stored = (key) => {
    try {
      return JSON.parse(localStorage.getItem(key));
    } catch {
      return null;
    }
  };
  const store = (key, value) => {
    try {
      localStorage.setItem(key, JSON.stringify(value));
    } catch {
      /* not remembered */
    }
  };
  // the files of a source in the order of their paths (see js/filetree.js), sorted once per list
  const sorted = new WeakMap();
  const inOrder = (files) => {
    if (!sorted.has(files))
      sorted.set(
        files,
        [...files].sort((a, b) => C.fileTree.comparePaths(a.path, b.path)),
      );
    return sorted.get(files);
  };

  // Files dropped on an element (el) are uploaded into the folder uploads of the site go to (see js/uploads.js): the
  // first of them, for a field that holds one file, whose reference ("ref:/…") onRef gets. The element is marked while
  // files are dragged over it; what is dragged that is no file is left to the element.
  function dropFile(el, site, onRef) {
    const carriesFiles = (e) => !!e.dataTransfer && [...(e.dataTransfer.types || [])].includes('Files');
    el.addEventListener('dragover', (e) => {
      if (!carriesFiles(e)) return;
      e.preventDefault();
      el.classList.add('drop');
    });
    el.addEventListener('dragleave', (e) => {
      if (!el.contains(e.relatedTarget)) el.classList.remove('drop');
    });
    el.addEventListener('drop', async (e) => {
      const files = [...(e.dataTransfer ? e.dataTransfer.files || [] : [])];
      if (!files.length) return;
      e.preventDefault();
      el.classList.remove('drop');
      const uploaded = await C.uploadFiles(site, C.uploadFolder.of(site), files.slice(0, 1));
      if (uploaded.length) onRef('ref:' + uploaded[0]);
    });
  }

  // pick(site, {only: 'page'|'media', types: ['office'], records: true}) → "ref:/…" (or "lib:/…" for a file of the
  // library) or null; types offers only the pages of these types (a field "references" with types), records also the
  // pages in folders whose name starts with "_" (a field "references": data without a page of its own). The pages and
  // the files show as a list, or by folder: a tree of the folders beside the entries of the one chosen (see
  // js/filetree.js). The search finds them in every folder. A list shows at most LIMIT entries and says how many there
  // are. Files can be uploaded on the way, with the button or by dropping them on the dialog: into the folder shown,
  // else where the uploads of the site go (see js/uploads.js). One file uploaded is chosen at once; of several, the
  // list shows them to choose one.
  async function pick(site, opts) {
    opts = opts || {};
    let data;
    try {
      data = await load(site);
    } catch (e) {
      ui.reportError(e, t('Loading the selection'));
      return null;
    }
    let tab = opts.only || 'page';
    const types = opts.types && opts.types.length ? opts.types : null;
    // a page in a folder whose name starts with "_" is data without a page of its own: only a reference takes it
    const pages = data.pages.filter((p) => (opts.records || !p.record) && (!types || types.includes(p.type)));
    let query = '';
    // Where the media come from: the site, or the library (loaded when it is first chosen).
    let fromLibrary = false;
    let libraryData = null;
    let view = stored(VIEW_KEY) === 'folders' ? 'folders' : 'list';
    const chosenFolders = stored(FOLDER_KEY) || {};
    const opened = new Map(); // key → the folders open in the tree (at first the way to the folder chosen last)
    const source = () => (fromLibrary ? C.LIBRARY : site);
    const media = () => (fromLibrary && libraryData ? libraryData.media : data.media);
    const list = h('div', { class: 'picker-list', role: 'listbox', 'aria-label': t('Selection') });
    const tree = h('nav', { class: 'picker-tree', 'aria-label': t('Folders') });
    const crumbs = h('div', { class: 'picker-crumbs' });
    const browse = h('div', { class: 'picker-browse' }, tree, h('div', { class: 'picker-files' }, crumbs, list));
    const more = h('p', { class: 'muted small picker-more', role: 'status', hidden: true });
    const tabs = h('div', { class: 'tabs', role: 'tablist' });
    const sources = h('div', { class: 'row picker-sources', role: 'group', 'aria-label': t('Media of') });
    const views = h('div', { class: 'segmented picker-views', role: 'group', 'aria-label': t('Show as') });
    let shownFolder = null; // the folder whose files the tree shows (none in the list or while searching)
    const uploadTarget = () => shownFolder || C.uploadFolder.of(source());
    const uploadNote = h('small', { class: 'muted', 'data-info': 'upload-folder' });
    const fileInput = h('input', {
      type: 'file',
      multiple: true,
      class: 'visually-hidden',
      'aria-label': t('Choose files'),
      onchange: async (e) => {
        await upload([...e.target.files]);
        e.target.value = '';
      },
    });
    const uploads = h(
      'div',
      { class: 'row picker-upload' },
      h(
        'button',
        { type: 'button', class: 'btn small', 'data-act': 'picker-upload', onclick: () => fileInput.click() },
        t('Upload'),
      ),
      uploadNote,
      fileInput,
    );
    async function upload(files) {
      if (!files.length) return;
      const uploaded = await C.uploadFiles(source(), uploadTarget(), files);
      if (!uploaded.length) return;
      if (uploaded.length === 1) {
        choose((fromLibrary ? 'lib:' : 'ref:') + uploaded[0]);
        return;
      }
      try {
        if (fromLibrary) libraryData = await loadLibrary();
        else data = await load(site);
      } catch (e) {
        ui.reportError(e, t('Loading the selection'));
        return;
      }
      filter.update(tags.count(media().map((m) => tags.of(m.meta))));
      draw();
    }
    // files dropped on the dialog, while it shows the media
    browse.addEventListener('dragover', (e) => {
      if (tab !== 'media' || !e.dataTransfer || ![...(e.dataTransfer.types || [])].includes('Files')) return;
      e.preventDefault();
      browse.classList.add('drop');
    });
    browse.addEventListener('dragleave', (e) => {
      if (!browse.contains(e.relatedTarget)) browse.classList.remove('drop');
    });
    browse.addEventListener('drop', (e) => {
      const files = [...(e.dataTransfer ? e.dataTransfer.files || [] : [])];
      if (tab !== 'media' || !files.length) return;
      e.preventDefault();
      browse.classList.remove('drop');
      upload(files);
    });
    async function chooseSource(library) {
      if (library && !libraryData) {
        try {
          libraryData = await loadLibrary();
        } catch (e) {
          ui.reportError(e, t('Loading the selection'));
          return;
        }
      }
      fromLibrary = library && !!libraryData;
      filter.update(tags.count(media().map((m) => tags.of(m.meta))));
      draw();
    }
    const search = h('input', {
      type: 'search',
      placeholder: t('Search …'),
      'aria-label': t('Search'),
      oninput: debounce((e) => {
        query = e.target.value.trim().toLowerCase();
        draw();
      }, 100),
    });
    // The media can be narrowed by their tags (those of the file; the folder's own do not count here).
    const filter = tags.filter(() => draw());
    filter.update(tags.count(media().map((m) => tags.of(m.meta))));
    const choose = (ref) => dlg.close(ref);
    const match = (s) => !query || s.toLowerCase().includes(query);
    // what is in a list: at most LIMIT entries, and how many there are when there are more
    function fill(items, item, narrowed) {
      for (const entry of items.slice(0, LIMIT)) list.append(item(entry));
      more.hidden = items.length <= LIMIT;
      more.textContent = more.hidden
        ? ''
        : narrowed
          ? t('{shown} of {n} are shown: the search or a folder narrows them down.', { shown: LIMIT, n: items.length })
          : t('{shown} of {n} are shown: the search narrows them down.', { shown: LIMIT, n: items.length });
    }

    function draw() {
      clear(tabs);
      if (!opts.only) {
        for (const [id, label, count] of [
          ['page', t('Pages'), pages.length],
          ['media', t('Media'), data.media.length],
        ]) {
          tabs.append(
            h(
              'button',
              {
                type: 'button',
                role: 'tab',
                class: ['tab', tab === id && 'active'],
                'aria-selected': String(tab === id),
                onclick: () => {
                  tab = id;
                  draw();
                },
              },
              label + ' (' + count + ')',
            ),
          );
        }
      }
      clear(list);
      clear(sources);
      clear(views);
      sources.hidden = tab !== 'media' || !C.state.library;
      for (const [library, label] of [
        [false, t('This site')],
        [true, t('Library')],
      ]) {
        sources.append(
          h(
            'button',
            {
              type: 'button',
              class: ['chip', 'filter-chip'],
              'aria-pressed': String(fromLibrary === library),
              'data-source': library ? 'library' : 'site',
              onclick: () => chooseSource(library),
            },
            label,
          ),
        );
      }
      for (const [id, glyph, label] of [
        ['list', 'list', t('List')],
        ['folders', 'folder', t('Folders')],
      ]) {
        views.append(
          h(
            'button',
            {
              type: 'button',
              class: 'segment',
              'data-view': id,
              'aria-pressed': String(view === id),
              onclick: () => {
                view = id;
                store(VIEW_KEY, id);
                draw();
              },
            },
            icon(glyph),
            label,
          ),
        );
      }
      filter.el.hidden = tab !== 'media' || !media().some((m) => tags.of(m.meta).length);
      uploads.hidden = tab !== 'media';
      shownFolder = null;
      const folders = view === 'folders';
      browse.classList.toggle('by-folder', folders);
      tree.hidden = crumbs.hidden = !folders;
      if (tab === 'page') drawPages();
      else drawFiles();
    }

    // Pages by folder: where they lie in the site, the page of a folder (index.yaml) first in it, the others by title.
    const pageOrder = (a, b) =>
      Number(/\/index\.ya?ml$/.test(b.rel)) - Number(/\/index\.ya?ml$/.test(a.rel)) ||
      C.fileTree.compareNames(a.title || a.url, b.title || b.url);
    function drawPages() {
      const foundPage = (p) => match(p.title) || match(p.url);
      const inFolder =
        view === 'folders'
          ? byFolder(pages, { key: 'pages:' + site, rootName: site, pathOf: (p) => p.rel, order: pageOrder })
          : null;
      const items = inFolder && !query ? inFolder : pages.filter(foundPage);
      fill(
        items,
        (page) =>
          h(
            'button',
            { type: 'button', class: 'picker-item', role: 'option', onclick: () => choose('ref:' + page.url) },
            h('span', { class: 'grow' }, h('strong', {}, page.title || page.url), h('small', {}, ' ', page.url)),
            h('span', { class: 'chip' }, page.type),
          ),
        view !== 'folders' || !!query,
      );
      if (!items.length) list.append(h('p', { class: 'muted' }, t('No page found.')));
    }

    const tagged = () => inOrder(media()).filter((m) => filter.test(tags.of(m.meta)));
    const found = (m) => match(m.path) || tags.of(m.meta).some(match);
    function fileItem(item) {
      const prefix = fromLibrary ? 'lib:' : 'ref:';
      return h(
        'button',
        { type: 'button', class: 'picker-item', role: 'option', onclick: () => choose(prefix + item.path) },
        thumb(fromLibrary ? C.LIBRARY : site, item),
        h(
          'span',
          { class: 'grow' },
          h('strong', {}, baseName(item.path)),
          h('small', {}, ' ', item.path),
          tags.chips(tags.of(item.meta)),
        ),
        h('span', { class: 'muted' }, fmtBytes(item.size)),
      );
    }
    // Files by folder: the folders that hold files (with the tag filter: those with such files).
    function drawFiles() {
      const files = tagged();
      const inFolder =
        view === 'folders' ? byFolder(files, { key: source(), rootName: fromLibrary ? t('Library') : site }) : null;
      const items = inFolder && !query ? inFolder : files.filter(found);
      if (!inFolder || query) shownFolder = null;
      uploadNote.textContent = t('Into {folder}', { folder: uploadTarget() });
      fill(items, fileItem, view !== 'folders' || !!query);
      if (!items.length) list.append(h('p', { class: 'muted' }, t('No file found.')));
    }

    // By folder (see js/filetree.js): the tree of the folders of items beside their entries, the folder chosen last
    // under key (or the first that holds entries), and above them the way back up. Gives the entries of the chosen
    // folder. The tree shows at first only the way to the chosen folder and what lies directly in it: a click on a
    // folder chooses it and opens it (once more: closes it again), the arrow before it only opens or closes it. A
    // search shows what it finds in every folder, a folder chosen in the tree ends it.
    function byFolder(items, { key, rootName, pathOf, order }) {
      const entries = C.fileTree.of(items, { pathOf, order });
      let folder = chosenFolders[key];
      if (!entries.folders.some((f) => f.path === folder))
        folder = (entries.folders.find((f) => f.files) || entries.folders[0]).path;
      shownFolder = folder;
      if (!opened.has(key)) opened.set(key, new Set(C.fileTree.wayTo(folder)));
      const open = opened.get(key);
      const toggle = (path) => {
        if (open.has(path)) open.delete(path);
        else open.add(path);
      };
      const go = (path) => {
        if (path === folder && !query) toggle(path);
        else for (const at of C.fileTree.wayTo(path)) open.add(at);
        chosenFolders[key] = path;
        store(FOLDER_KEY, chosenFolders);
        if (query) {
          query = '';
          search.value = '';
        }
        draw();
      };
      // a folder shows where every folder it is in is open
      const shown = (entry) => !entry.parent || C.fileTree.wayTo(entry.parent).every((at) => open.has(at));
      clear(tree);
      for (const entry of entries.folders.filter(shown)) {
        const name = entry.path === '/' ? rootName : entry.name;
        const isOpen = open.has(entry.path);
        const row = h(
          'div',
          { class: 'picker-node' },
          entry.subfolders
            ? h(
                'button',
                {
                  type: 'button',
                  class: ['picker-twisty', isOpen && 'open'],
                  'data-toggle': entry.path,
                  'aria-expanded': String(isOpen),
                  'aria-label': isOpen ? t('Close “{name}”', { name }) : t('Open “{name}”', { name }),
                  onclick: () => {
                    toggle(entry.path);
                    draw();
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
              'data-folder': entry.path,
              'aria-current': !query && entry.path === folder ? 'true' : null,
              'aria-expanded': entry.subfolders ? String(isOpen) : null,
              onclick: () => go(entry.path),
            },
            icon('folder'),
            h('span', { class: 'grow' }, name),
            h('small', { class: 'muted' }, String(entry.total)),
          ),
        );
        row.style.paddingInlineStart = entry.depth * 16 + 'px'; // through the CSSOM: the CSP allows no style attributes
        tree.append(row);
      }
      clear(crumbs);
      if (query) crumbs.append(h('span', { class: 'muted' }, t('Found in every folder')));
      else {
        const parts = folder === '/' ? [] : folder.slice(1).split('/');
        const steps = [['/', rootName], ...parts.map((part, i) => ['/' + parts.slice(0, i + 1).join('/'), part])];
        steps.forEach(([path, name], i) => {
          if (i) crumbs.append(h('span', { class: 'muted', 'aria-hidden': 'true' }, ' / '));
          crumbs.append(
            i === steps.length - 1
              ? h('strong', {}, name)
              : h('button', { type: 'button', 'data-folder': path, onclick: () => go(path) }, name),
          );
        });
      }
      return entries.filesIn(folder);
    }

    draw();
    const dlg = ui.modal({
      title:
        opts.only === 'media'
          ? t('Choose a media file')
          : opts.only === 'page'
            ? t('Choose a page')
            : t('Choose a page or a media file'),
      wide: true,
      content: [
        tabs,
        h('div', { class: 'row wrap picker-head' }, sources, views),
        uploads,
        search,
        filter.el,
        browse,
        more,
      ],
      actions: [{ label: t('Cancel'), onClick: (close) => close(null) }],
    });
    search.focus();
    return dlg.closed;
  }

  // pickPaths(site, chosen) → the folders and pages chosen in a site, from its root ("/intern" for a folder with
  // everything in it, "/about.yaml" for a page, "/" for the whole site), or null. A tree of the folders with their
  // pages, each with a check box; what lies in a chosen folder is chosen with it. The search finds folders and pages by
  // title and path; a path that is not there yet, say a folder still to be made, is added as typed ("/…").
  async function pickPaths(site, chosen) {
    let data;
    try {
      data = await load(site);
    } catch (e) {
      ui.reportError(e, t('Loading the selection'));
      return null;
    }
    const { fileTree } = C;
    const picked = new Set(chosen || []);
    const items = [
      ...data.pages.map((page) => ({ path: page.rel, page })),
      ...data.media.map((m) => ({ path: m.path })),
    ];
    const entries = fileTree.of(items);
    const known = new Set([...entries.folders.map((f) => f.path), ...data.pages.map((page) => page.rel)]);
    // the pages of a folder: its own (index.yaml) first, the others by title
    const own = (x) => Number(/\/index\.ya?ml$/.test(x.path));
    const pagesIn = (folder) =>
      entries
        .filesIn(folder)
        .filter((x) => x.page)
        .sort((a, b) => own(b) - own(a) || fileTree.compareNames(a.page.title || a.path, b.page.title || b.path));
    const open = new Set(['/', ...[...picked].flatMap((p) => fileTree.wayTo(fileTree.parentOf(p)))]);
    let query = '';
    const list = h('div', { class: 'picker-list path-list', role: 'group' });
    const status = h('p', { class: 'muted small', role: 'status' });
    const search = h('input', {
      type: 'search',
      placeholder: t('Search, or type a path such as /intern …'),
      'aria-label': t('Search'),
      autocomplete: 'off',
      spellcheck: 'false',
      autocapitalize: 'none',
      oninput: debounce((e) => {
        query = e.target.value.trim();
        draw();
      }, 100),
      onkeydown: (e) => {
        if (e.key !== 'Enter') return;
        e.preventDefault();
        addTyped();
      },
    });
    // the folder a path lies in when that is chosen (the path is chosen with it)
    const coveredBy = (path) => [...picked].find((q) => q !== path && (q === '/' || path.startsWith(q + '/'))) || null;
    function choose(path, on) {
      if (!on) picked.delete(path);
      else {
        for (const q of [...picked]) if (path === '/' || q.startsWith(path + '/')) picked.delete(q);
        picked.add(path);
      }
      draw();
    }
    const typedPath = () => {
      if (!query.startsWith('/')) return '';
      const path = ('/' + query.split('/').filter(Boolean).join('/')).replace(/\s+/g, '-');
      return path;
    };
    function addTyped() {
      query = search.value.trim(); // Enter can come before the search caught up
      const path = typedPath();
      if (!path) return;
      choose(path, true);
      query = '';
      search.value = '';
      draw();
      search.focus();
    }
    const label = (path) => (path === '/' ? t('The whole site') : path);
    function row(path, { depth = 0, glyph, title, sub, twisty = null }) {
      const by = coveredBy(path);
      const box = h('input', {
        type: 'checkbox',
        checked: picked.has(path) || !!by,
        disabled: !!by,
        'data-pick-path': path,
        onchange: (e) => choose(path, e.target.checked),
      });
      const el = h(
        'div',
        { class: 'picker-node path-node', 'data-path': path },
        twisty || h('span', { class: 'picker-twisty' }),
        h(
          'label',
          { class: 'check grow', title: by ? t('In “{folder}”, which is chosen', { folder: label(by) }) : null },
          box,
          icon(glyph),
          h('span', { class: 'grow' }, h('strong', {}, title), sub ? h('small', { class: 'muted' }, ' ', sub) : null),
        ),
      );
      el.style.paddingInlineStart = depth * 16 + 'px'; // through the CSSOM: the CSP allows no style attributes
      return el;
    }
    const pageRow = (item, depth) =>
      row(item.path, { depth, glyph: 'page', title: item.page.title || baseName(item.path), sub: item.path });
    function folderRow(entry) {
      const pages = pagesIn(entry.path);
      const isOpen = open.has(entry.path);
      const name = entry.path === '/' ? t('The whole site') : entry.name;
      const twisty =
        entry.subfolders || pages.length
          ? h(
              'button',
              {
                type: 'button',
                class: ['picker-twisty', isOpen && 'open'],
                'data-toggle': entry.path,
                'aria-expanded': String(isOpen),
                'aria-label': isOpen ? t('Close “{name}”', { name }) : t('Open “{name}”', { name }),
                onclick: () => {
                  if (isOpen) open.delete(entry.path);
                  else open.add(entry.path);
                  draw();
                },
              },
              icon('caret-down'),
            )
          : null;
      return row(entry.path, {
        depth: entry.depth,
        glyph: 'folder',
        title: name,
        sub: entry.path === '/' ? site : null,
        twisty,
      });
    }
    function draw() {
      clear(list);
      const needle = query.toLowerCase();
      if (needle) {
        for (const entry of entries.folders.filter((f) => f.path.toLowerCase().includes(needle)))
          list.append(row(entry.path, { glyph: 'folder', title: label(entry.path) }));
        for (const item of items.filter(
          (x) => x.page && ((x.page.title || '') + ' ' + x.path).toLowerCase().includes(needle),
        ))
          list.append(pageRow(item, 0));
        const path = typedPath();
        if (path && !known.has(path))
          list.append(
            h(
              'button',
              { type: 'button', class: 'picker-item', 'data-act': 'add-path', onclick: addTyped },
              icon('add'),
              h('span', { class: 'grow' }, t('Add the path “{path}”', { path })),
            ),
          );
        if (!list.children.length) list.append(h('p', { class: 'muted' }, t('Nothing found.')));
      } else {
        // what is chosen but not there (yet): to take it away again
        for (const path of [...picked].filter((p) => !known.has(p)).sort(fileTree.comparePaths))
          list.append(
            row(path, { glyph: /\.[a-z0-9]+$/i.test(path) ? 'page' : 'folder', title: path, sub: t('not there yet') }),
          );
        // a folder, and when it is open its folders, then its pages
        const folder = (entry) => {
          list.append(folderRow(entry));
          if (!open.has(entry.path)) return;
          for (const sub of entries.folders.filter((f) => f.parent === entry.path)) folder(sub);
          for (const item of pagesIn(entry.path)) list.append(pageRow(item, entry.depth + 1));
        };
        folder(entries.folders[0]);
      }
      status.textContent = picked.size
        ? tn(picked.size, 'One chosen: {list}', '{n} chosen: {list}', { list: [...picked].map(label).join(', ') })
        : t('Nothing chosen yet.');
    }
    draw();
    const dlg = ui.modal({
      title: t('Choose folders and pages'),
      wide: true,
      content: [search, list, status],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(null) },
        {
          label: t('Apply'),
          kind: 'primary',
          onClick: (close) => close([...picked].sort(fileTree.comparePaths)),
        },
      ],
    });
    search.focus();
    return dlg.closed;
  }

  C.pickers = { pick, pickPaths, forget, thumb, load, loadLibrary, unseen, dropFile };
})();
