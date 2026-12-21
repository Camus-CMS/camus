// Files and folders of a site, as several views need them: uploading files, deleting a file (with a warning about the
// pages that point at it) and creating a folder.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, joinPath, pickers, put, slug, t, tf, tn, ui } = C;

  // The name of an uploaded file as a reference allows it (see js/uploads.js).
  const safeName = C.safeFileName;

  // A file whose content is there already (in the site or the library): skip it, or upload it all the same. With more
  // files to come, the answer can hold for all of them. Resolves to {keep, all} or null (cancelled: skip).
  async function askDuplicate(name, duplicates, more) {
    const forAll = h('input', { type: 'checkbox', 'data-field': 'for-all' });
    let keep = false;
    const dlg = ui.modal({
      title: t('“{name}” is there already', { name }),
      content: [
        h('p', {}, t('A file with the same content is there already:')),
        h(
          'ul',
          { 'data-info': 'duplicates' },
          duplicates.map((twin) =>
            h(
              'li',
              {},
              h('code', {}, twin.ref),
              ' ',
              h(
                'span',
                { class: 'muted' },
                twin.site === C.LIBRARY ? t('(library)') : t('(site “{site}”)', { site: twin.site }),
              ),
            ),
          ),
        ),
        h('p', { class: 'muted' }, t('Use the file that is there, so that it is described and kept only once.')),
        more ? h('label', { class: 'check' }, forAll, ' ', t('The same for all further files')) : null,
      ],
      actions: [
        { label: t('Skip'), kind: 'primary', onClick: (close) => close(true) },
        {
          label: t('Upload all the same'),
          onClick: (close) => {
            keep = true;
            close(true);
          },
        },
      ],
    });
    if (!(await dlg.closed)) return null;
    return { keep, all: forAll.checked };
  }

  // A ZIP archive unpacked into relDir; the files it skipped are named afterwards. Resolves to the paths that arrived.
  async function unpackArchive(site, relDir, file, report) {
    let answer;
    try {
      answer = await api.unpack(site, relDir || '/', file, 'duplicates=refuse');
    } catch (e) {
      if (!(e instanceof api.ApiError)) throw e;
      ui.toast(file.name + ': ' + e.message, 'error');
      return [];
    }
    for (const u of answer.uploaded) report(u);
    if (answer.skipped.length) {
      ui.modal({
        title: t('Not everything in “{name}” was taken', { name: file.name }),
        content: [
          h('p', {}, tn(answer.skipped.length, '{n} file was skipped:', '{n} files were skipped:')),
          h(
            'ul',
            { 'data-info': 'skipped' },
            answer.skipped.map((x) => h('li', {}, h('code', {}, x.name), ' – ', C.serverMessage(x.reason))),
          ),
        ],
        actions: [{ label: t('OK'), kind: 'primary', onClick: (close) => close(true) }],
      });
    }
    return answer.uploaded.map((u) => u.path);
  }

  // Uploads files into a folder of the site (picker or drag & drop; relDir relative to the site root, "library" as the
  // site for the library) and resolves to the site-relative paths of those that arrived. A ZIP archive is unpacked into
  // the folder. A file whose content is there already is asked about first (see askDuplicate). Afterwards the editor
  // hears what happened on the way: what the files said about themselves was taken over, the location of photos
  // removed, HEIC photos (iPhones) became JPEGs.
  async function uploadFiles(site, relDir, files) {
    const uploaded = [];
    const happened = { described: 0, located: 0, converted: 0 }; // what the server did on the way, file by file
    let always = null; // the answer to a duplicate, once it holds for all
    const report = (answer) => {
      if (!answer) return;
      if (answer.imported && answer.imported.length) happened.described++;
      if (answer.location_removed) happened.located++;
      if (answer.converted) happened.converted++;
    };
    for (const [index, file] of files.entries()) {
      if (/\.zip$/i.test(file.name)) {
        uploaded.push(...(await unpackArchive(site, relDir, file, report)));
        continue;
      }
      const target = joinPath(relDir, safeName(file.name));
      try {
        let answer;
        try {
          answer = await api.uploadMedia(site, target, file, always && always.keep ? '' : 'duplicates=refuse');
        } catch (e) {
          if (!(e instanceof api.ApiError) || e.status !== 409 || !e.data.duplicates) throw e;
          const choice = always || (await askDuplicate(file.name, e.data.duplicates, index < files.length - 1));
          if (choice && choice.all) always = choice;
          if (!choice || !choice.keep) continue;
          answer = await api.uploadMedia(site, target, file);
        }
        uploaded.push((answer && answer.path) || target); // a HEIC photo arrives as a JPEG
        report(answer);
      } catch (e) {
        if (!(e instanceof api.ApiError)) throw e;
        ui.toast(file.name + ': ' + e.message, 'error');
      }
    }
    if (uploaded.length) {
      pickers.forget(site);
      ui.toast(
        tn(
          uploaded.length,
          '{n} file uploaded. It goes live when you publish.',
          '{n} files uploaded. They go live when you publish.',
        ),
        'success',
      );
    }
    tellWhatHappened(happened);
    return uploaded;
  }

  // tellWhatHappened tells the editor what the server did to the uploads on their way: what the files said about
  // themselves was taken over, HEIC photos became JPEGs, the location of photos was removed.
  function tellWhatHappened({ described, converted, located }) {
    if (described) {
      ui.toast(
        tn(
          described,
          'What {n} file says about itself was taken over: a description, a credit, tags …',
          'What {n} files say about themselves was taken over: descriptions, credits, tags …',
        ),
        'success',
      );
    }
    if (converted) {
      ui.toast(
        tn(
          converted,
          '{n} HEIC photo became a JPEG, which every browser shows.',
          '{n} HEIC photos became JPEGs, which every browser shows.',
        ),
        'success',
      );
    }
    if (located) {
      ui.toast(
        tn(
          located,
          'The location was removed from {n} photo, so that the site does not reveal where it was taken.',
          'The location was removed from {n} photos, so that the site does not reveal where they were taken.',
        ),
        'success',
      );
    }
  }

  async function deleteFlow(fullPath, label) {
    const versions = await translationsOf(fullPath);
    if (versions) return deleteOriginal(fullPath, label, versions);
    if (
      !(await ui.confirmDialog({
        title: t('Delete'),
        message: t('Really delete “{name}”? It stays live until the next publish.', { name: label }) + C.trash.note(),
        confirmLabel: t('Delete'),
        danger: true,
      }))
    )
      return false;
    try {
      C.trash.deleted(await api.deleteResource(fullPath), t('Deleted.'), label);
      if (C.updateBadge) C.updateBadge(); // a change more, and the drafts of the page are gone
      return true;
    } catch (e) {
      if (e instanceof api.ApiError && e.status === 409)
        ui.errorDialog(
          t('“{name}” is still in use', { name: label }),
          new api.ApiError(409, { ...e.data, error: t('Other pages still refer to it, so it cannot be deleted.') }),
        );
      else ui.reportError(e, t('Delete'));
      return false;
    }
  }

  // The translations of a page that is an original on a site with more than one language: [[lang, resource path], …];
  // null for any other file.
  async function translationsOf(fullPath) {
    const site = (C.state.sites || []).find((s) => fullPath.startsWith(s.root + '/'));
    if (!/\.ya?ml$/.test(fullPath) || !site || (site.languages || []).length < 2) return null;
    try {
      const tr = (await api.model(fullPath)).translation;
      if (!tr || tr.original) return null;
      const others = Object.entries(tr.versions).filter(([lang, version]) => lang !== tr.lang && version);
      return others.length ? others : null;
    } catch {
      return null;
    }
  }

  // Deleting an original asks what becomes of its translations: they go with it, or one of them becomes the original,
  // which the others then translate (see translations_api.go).
  async function deleteOriginal(fullPath, label, versions) {
    const choice = (value, text) =>
      h(
        'label',
        { class: 'check' },
        h('input', { type: 'radio', name: 'keep', value, checked: value === '' }),
        ' ',
        text,
      );
    const choices = h(
      'div',
      { class: 'stack', role: 'radiogroup', 'aria-label': t('What becomes of the translations?') },
      choice('', t('Delete the translations too')),
      versions.map(([lang]) =>
        choice(
          lang,
          t('Make the version in {lang} the original; the others translate it', { lang: lang.toUpperCase() }),
        ),
      ),
    );
    const done = await ui.modal({
      title: t('Delete'),
      content: [
        h(
          'p',
          {},
          t('Really delete “{name}”? It stays live until the next publish.', { name: label }) + C.trash.note(),
        ),
        h('p', {}, t('It is the original of these translations:')),
        h(
          'ul',
          {},
          versions.map(([lang, version]) => h('li', {}, lang.toUpperCase(), ' ', h('code', {}, version))),
        ),
        choices,
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(false) },
        {
          label: t('Delete'),
          kind: 'danger',
          onClick: async (close) => {
            const keep = choices.querySelector('input:checked').value;
            try {
              C.trash.deleted(await api.deleteOriginal({ path: fullPath, keep }), t('Deleted.'), label);
              if (C.updateBadge) C.updateBadge();
              close(true);
            } catch (e) {
              if (e instanceof api.ApiError && e.status === 409) {
                close(false);
                ui.errorDialog(
                  t('“{name}” is still in use', { name: label }),
                  new api.ApiError(409, {
                    ...e.data,
                    error: t('Other pages still refer to it, so it cannot be deleted.'),
                    referenced_by: (e.data.blocked || []).flatMap((b) => b.from),
                    referenced_unseen: (e.data.blocked || []).reduce((n, b) => n + (b.unseen || 0), 0),
                  }),
                );
              } else ui.reportError(e, t('Delete'));
            }
          },
        },
      ],
    }).closed;
    return done === true;
  }

  // A new, empty folder in dir (site-relative, "" or "/" for the root): somewhere to put pages and media. The name is
  // made URL-safe the same way a page's name is. Resolves to the site-relative path of the new folder, or null.
  function newFolder(site, dir) {
    const name = h('input', {
      type: 'text',
      placeholder: t('e.g. handbook'),
      'aria-label': t('Folder name'),
      autocomplete: 'off',
      spellcheck: 'false',
    });
    const where = h('p', { class: 'muted', 'aria-live': 'polite' });
    const slugOf = () => slug(name.value).replace(/\//g, '');
    const update = () => {
      const folder = slugOf();
      const at = { path: h('code', {}, joinPath(dir, folder) + '/') };
      put(
        clear(where),
        !folder
          ? t('Enter a name: letters, digits, - and _.')
          : folder.startsWith('_')
            ? tf(
                'The folder will be at {path}. Its name starts with _: its pages are records, which other pages name in a list of references (a venue, say), and the website never shows them on their own.',
                at,
              )
            : tf('The folder will be at {path}', at),
      );
    };
    name.addEventListener('input', update);
    update();
    const dlg = ui.modal({
      title: t('New folder in {dir}', { dir: joinPath(dir) }),
      content: [h('label', { class: 'stack' }, t('Name'), name), where],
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
            try {
              await api.createFolder(joinPath(site.root, dir, cleanName));
              close(joinPath(dir, cleanName));
              pickers.forget(site.name);
              ui.toast(t('Folder “{name}” created.', { name: cleanName }), 'success');
            } catch (e) {
              if (e instanceof api.ApiError && e.status === 409)
                ui.toast(t('“{name}” already exists here.', { name: cleanName }), 'error');
              else if (e instanceof api.ApiError && e.status === 501) ui.toast(e.message, 'error');
              else ui.reportError(e, t('Creating the folder'));
            }
          },
        },
      ],
    });
    setTimeout(() => name.focus(), 0);
    return dlg.closed;
  }

  Object.assign(C, { uploadFiles, deleteFlow, newFolder });
})();
