// Direct editing: the image fields, with the media picker of the page (see inline/core.js), which a list of references
// uses for its files too (see inline/references.js).
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const { LANG, changed, fields, flush, folderBrowser, h, info, t, toast } = E;

  // ---- Image ----------------------------------------------------------------------------------------- The images of
  // a site, or of the library ("library", see docs/DAM.md), or all its files (every); null when there is none (no
  // library).
  async function mediaOf(source, every) {
    const res = await fetch('/_camus/api/sites/' + encodeURIComponent(source) + '/media', {
      credentials: 'same-origin',
    });
    if (res.status === 404 && source === LIBRARY) return null;
    if (!res.ok) throw new Error('HTTP ' + res.status);
    return (await res.json()).filter((m) => every || m.kind === 'image');
  }
  const LIBRARY = 'library';

  // An upload from the page into a site or the library (source), into folder; gives the reference of the file ("ref:/…"
  // or "lib:/…"). A file whose content is there already is not uploaded again: the one there is used instead, and the
  // toast says so. The name becomes fit for an address as in the editorial UI (see js/uploads.js).
  async function uploadFile(source, folder, file) {
    const rel = folder.replace(/\/+$/, '') + '/' + window.Camus.safeFileName(file.name);
    const address =
      '/_camus/api/sites/' + encodeURIComponent(source) + '/media' + rel.split('/').map(encodeURIComponent).join('/');
    const res = await fetch(address + '?duplicates=refuse', { method: 'PUT', credentials: 'same-origin', body: file });
    const answer = await res.json().catch(() => null);
    if (res.status === 409 && answer && answer.duplicates && answer.duplicates.length) {
      toast(
        t('“{name}” is there already as {ref}: that one is used.', { name: file.name, ref: answer.duplicates[0].ref }),
      );
      return answer.duplicates[0].ref;
    }
    if (!res.ok) throw new Error((answer && answer.error) || 'HTTP ' + res.status);
    return (source === LIBRARY ? 'lib:' : 'ref:') + ((answer && answer.path) || rel);
  }
  // Whether what is dragged holds files (not an element of the page that is moved).
  const carriesFiles = (e) => !!e.dataTransfer && [...(e.dataTransfer.types || [])].includes('Files');

  const LIMIT = 200; // tiles the picker shows at once: the search or a folder narrows a longer list down
  // Our own media picker: the page is the editing surface, there is no editorial UI around it. It offers the images of
  // the site and, when there is a library, those of the library ("lib:/…"); with every, all their files (a file that is
  // no image shows its kind of file instead of a thumbnail). They show as tiles, or by folder (see folderBrowser in
  // inline/core.js); the search finds them in every folder. At most LIMIT tiles show at once, and the picker says how
  // many there are. Files can be uploaded on the way, with the button or dropped on the picker: into the folder shown,
  // else where the uploads of the site go (see js/uploads.js). One file uploaded is chosen at once; of several, the
  // tiles show them to choose one.
  async function pickMedia(every = false) {
    const { comparePaths } = window.Camus.fileTree;
    let siteItems, libraryItems;
    try {
      [siteItems, libraryItems] = await Promise.all([mediaOf(info.site, every), mediaOf(LIBRARY, every)]);
    } catch {
      toast(t('The list of media could not be loaded.'), true);
      return null;
    }
    const byPath = (a, b) => comparePaths(a.path, b.path);
    siteItems.sort(byPath);
    if (libraryItems) libraryItems.sort(byPath);
    let fromLibrary = false;
    let items = siteItems;
    const source = () => (fromLibrary ? LIBRARY : info.site);
    return new Promise((resolve) => {
      const overlay = h('div', { class: 'camus-overlay', lang: LANG });
      const done = (v) => {
        overlay.remove();
        window.Camus.dialogs.refresh();
        resolve(v);
      };
      const grid = h('div', { class: 'camus-picker' });
      const browser = folderBrowser(grid, {
        redraw: () => draw(),
        endSearch: () => {
          search.value = '';
        },
      });
      const more = h('p', { class: 'camus-more', role: 'status', hidden: true });
      const uploadTarget = () => browser.folder() || window.Camus.uploadFolder.of(source());
      const uploadNote = h('small', { class: 'camus-upload-note' });
      const fileInput = h('input', {
        type: 'file',
        multiple: true,
        hidden: true,
        accept: every ? null : 'image/*',
        'aria-label': t('Choose files'),
        onchange: async () => {
          const files = [...fileInput.files];
          fileInput.value = '';
          await upload(files);
        },
      });
      async function upload(files) {
        if (!files.length) return;
        const refs = [];
        for (const file of files) {
          try {
            refs.push(await uploadFile(source(), uploadTarget(), file));
          } catch (err) {
            toast(file.name + ': ' + err.message, true);
          }
        }
        if (refs.length === 1) {
          done(refs[0]);
          return;
        }
        if (!refs.length) return;
        toast(t('{n} files uploaded: choose one.', { n: refs.length }));
        try {
          if (fromLibrary) libraryItems = await mediaOf(LIBRARY, every);
          else siteItems = await mediaOf(info.site, every);
        } catch {
          toast(t('The list of media could not be loaded.'), true);
          return;
        }
        (fromLibrary ? libraryItems : siteItems).sort(byPath);
        items = fromLibrary ? libraryItems : siteItems;
        draw();
      }
      const uploads = h(
        'div',
        { class: 'camus-upload' },
        h(
          'button',
          { type: 'button', class: 'camus-btn', 'data-act': 'upload', onclick: () => fileInput.click() },
          t('Upload'),
        ),
        uploadNote,
        fileInput,
      );
      let typing = null; // the search waits until the typing pauses
      const search = h('input', {
        type: 'search',
        class: 'camus-search',
        placeholder: every ? t('Search files …') : t('Search images …'),
        'aria-label': every ? t('Search files') : t('Search images'),
        oninput: () => {
          clearTimeout(typing);
          typing = setTimeout(draw, 120);
        },
      });
      const thumb = (m) =>
        '/_camus/preview/' +
        encodeURIComponent(fromLibrary ? LIBRARY : info.site) +
        m.path.split('/').map(encodeURIComponent).join('/') +
        (m.raster ? '?w=160' : '');
      // The site or the library.
      const sources = h('div', { class: 'camus-tags', role: 'group', 'aria-label': t('Media of') });
      if (libraryItems) {
        for (const [library, label] of [
          [false, t('This site')],
          [true, t('Library')],
        ]) {
          const chip = h(
            'button',
            {
              type: 'button',
              class: 'camus-chip',
              'aria-pressed': String(!library),
              'data-source': library ? 'library' : 'site',
              onclick: () => {
                fromLibrary = library;
                items = library ? libraryItems : siteItems;
                for (const other of sources.children) other.setAttribute('aria-pressed', String(other === chip));
                draw();
              },
            },
            label,
          );
          sources.append(chip);
        }
      }
      // The tags of the images (their metadata) narrow the choice: a chosen tag shows the images that have it, several
      // those with all of them.
      const key = (tag) => tag.toLocaleLowerCase();
      const tagsOf = (m) =>
        m.meta && Array.isArray(m.meta.tags) ? m.meta.tags.filter((x) => typeof x === 'string') : [];
      const counts = new Map();
      for (const m of [...siteItems, ...(libraryItems || [])])
        for (const tag of tagsOf(m)) {
          const c = counts.get(key(tag)) || { tag, n: 0 };
          c.n++;
          counts.set(key(tag), c);
        }
      const chosen = new Set();
      const chips = h('div', { class: 'camus-tags', role: 'group', 'aria-label': t('Filter by tags') });
      for (const tagCount of [...counts.values()].sort((a, b) => (key(a.tag) < key(b.tag) ? -1 : 1))) {
        const chip = h(
          'button',
          {
            type: 'button',
            class: 'camus-chip',
            'aria-pressed': 'false',
            onclick: () => {
              if (chosen.has(key(tagCount.tag))) chosen.delete(key(tagCount.tag));
              else chosen.add(key(tagCount.tag));
              chip.setAttribute('aria-pressed', String(chosen.has(key(tagCount.tag))));
              draw();
            },
          },
          tagCount.tag,
          ' ',
          h('small', {}, String(tagCount.n)),
        );
        chips.append(chip);
      }
      const tile = (item) =>
        h(
          'button',
          {
            type: 'button',
            class: 'camus-pick',
            title: item.path,
            onclick: () => done((fromLibrary ? 'lib:' : 'ref:') + item.path),
          },
          item.kind === 'image'
            ? h('img', { src: thumb(item), alt: '', loading: 'lazy' })
            : h('b', { class: 'camus-filekind', 'aria-hidden': 'true' }, item.path.split('.').pop().toUpperCase()),
          h('span', {}, item.path.split('/').pop()),
        );

      function draw() {
        const query = search.value.trim().toLowerCase();
        const tagged = items.filter((m) => {
          const tags = tagsOf(m).map(key);
          return [...chosen].every((x) => tags.includes(x));
        });
        const found = (m) =>
          !query || m.path.toLowerCase().includes(query) || tagsOf(m).some((x) => key(x).includes(query));
        const inFolder = browser.show(tagged, {
          key: source(),
          rootName: fromLibrary ? t('Library') : info.site,
          searching: !!query,
        });
        const shown = inFolder || tagged.filter(found);
        uploadNote.textContent = t('Into {folder}', { folder: uploadTarget() });
        grid.replaceChildren(...shown.slice(0, LIMIT).map(tile));
        if (!shown.length)
          grid.append(
            h(
              'p',
              {},
              items.length
                ? t('Nothing found.')
                : fromLibrary
                  ? every
                    ? t('The library has no files yet. Upload them in the editorial UI under “Media”.')
                    : t('The library has no images yet. Upload them in the editorial UI under “Media”.')
                  : every
                    ? t('This site has no files yet. Upload them in the editorial UI under “Media”.')
                    : t('This site has no images yet. Upload them in the editorial UI under “Media”.'),
            ),
          );
        more.hidden = shown.length <= LIMIT;
        more.textContent = more.hidden
          ? ''
          : inFolder
            ? t('{shown} of {n} are shown: the search narrows them down.', { shown: LIMIT, n: shown.length })
            : t('{shown} of {n} are shown: the search or a folder narrows them down.', {
                shown: LIMIT,
                n: shown.length,
              });
      }
      overlay.append(
        h(
          'div',
          {
            class: 'camus-dialog wide',
            role: 'dialog',
            'aria-modal': 'true',
            'aria-label': every ? t('Choose a file') : t('Choose an image'),
          },
          h('strong', {}, every ? t('Choose a file') : t('Choose an image')),
          h('div', { class: 'camus-pickhead' }, libraryItems ? sources : h('span'), browser.views),
          uploads,
          search,
          counts.size ? chips : null,
          browser.el,
          more,
          h(
            'div',
            { class: 'camus-row' },
            h('button', { type: 'button', class: 'camus-btn', onclick: () => done(null) }, t('Cancel')),
          ),
        ),
      );
      overlay.addEventListener('mousedown', (e) => {
        if (e.target === overlay) done(null);
      });
      overlay.addEventListener('keydown', (e) => {
        if (e.key === 'Escape') done(null);
      });
      // files dropped on the picker are uploaded
      overlay.addEventListener('dragover', (e) => {
        if (!carriesFiles(e)) return;
        e.preventDefault();
        browser.el.classList.add('camus-drop');
      });
      overlay.addEventListener('dragleave', (e) => {
        if (!overlay.contains(e.relatedTarget)) browser.el.classList.remove('camus-drop');
      });
      overlay.addEventListener('drop', (e) => {
        const files = [...(e.dataTransfer ? e.dataTransfer.files || [] : [])];
        if (!files.length) return;
        e.preventDefault();
        browser.el.classList.remove('camus-drop');
        upload(files);
      });
      document.body.append(overlay);
      draw();
      search.focus();
    });
  }

  function setupImage(node, path) {
    node.classList.add('camus-field', 'camus-image');
    node.setAttribute('role', 'button');
    node.setAttribute('tabindex', '0');
    node.setAttribute('aria-label', t('Change image'));
    let value;
    const f = { path, kind: 'image', node, get: () => value, orig: undefined };
    fields.set(path, f);
    const choose = async (e) => {
      e.preventDefault();
      e.stopPropagation();
      use(await pickMedia());
    };
    // the image chosen (or uploaded) takes the place of the one shown
    const use = (ref) => {
      if (!ref || !/^(ref|lib):\/\S+\.(png|jpe?g|gif|webp|svg|avif)$/i.test(ref)) {
        if (ref) toast(t('Please choose an image.'), true);
        return;
      }
      value = ref;
      // "ref:/media/x.jpg" → "/media/x.jpg" (assigned to the site by the editorial UI); the library's under /lib/
      const src = (ref.startsWith('lib:') ? '/lib' : '') + ref.slice(4);
      const imgs = node.tagName === 'IMG' ? [node] : [...node.querySelectorAll('img')];
      for (const img of imgs) {
        img.setAttribute('src', src);
        img.removeAttribute('srcset');
        img.removeAttribute('sizes');
      }
      for (const s of node.querySelectorAll('source')) s.remove();
      changed();
      flush(); // a choice, not typing: into the draft at once
    };
    node.addEventListener('click', choose);
    node.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' || e.key === ' ') choose(e);
    });
    // an image dropped on it is uploaded, where the uploads of the site go, and takes its place
    node.addEventListener('dragover', (e) => {
      if (!carriesFiles(e)) return;
      e.preventDefault();
      node.classList.add('camus-drop');
    });
    node.addEventListener('dragleave', (e) => {
      if (!node.contains(e.relatedTarget)) node.classList.remove('camus-drop');
    });
    node.addEventListener('drop', async (e) => {
      const files = [...(e.dataTransfer ? e.dataTransfer.files || [] : [])];
      if (!files.length) return;
      e.preventDefault();
      e.stopPropagation();
      node.classList.remove('camus-drop');
      try {
        use(await uploadFile(info.site, window.Camus.uploadFolder.of(info.site), files[0]));
      } catch (err) {
        toast(files[0].name + ': ' + err.message, true);
      }
    });
  }

  Object.assign(E, { pickMedia, setupImage });
})();
