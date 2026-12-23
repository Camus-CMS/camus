// Direct editing: the image fields (see inline/core.js). An image and its description belong together: where the page
// gives the image a description of its own (image_alt beside image, see descriptionOf in inline/values.js), a click on
// the image opens the small form of the values with both. An image without one, such as the one of a card, which only
// adorns it, is chosen in the media picker at once.
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const {
    carriesFiles,
    changed,
    definitionOf,
    fields,
    flush,
    info,
    isImage,
    openValue,
    pickMedia,
    reloadKeepingPlace,
    t,
    toast,
    uploadFile,
  } = E;

  function setupImage(node, path) {
    node.classList.add('camus-field', 'camus-image');
    node.setAttribute('role', 'button');
    node.setAttribute('tabindex', '0');
    node.setAttribute('aria-haspopup', 'dialog');
    node.setAttribute('aria-label', t('Change image'));
    let value;
    fields.set(path, { path, kind: 'image', node, get: () => value, orig: undefined });
    const shown = () => (node.tagName === 'IMG' ? [node] : [...node.querySelectorAll('img')]);
    const described = definitionOf(node, path).then((def) => !!def && def.fields.length > 1);

    // The image chosen or dropped (ref) goes into the form, where its description is looked at too; none yet: the form
    // opens with the one the page has, and a place without an image asks for one first.
    async function change(ref) {
      const withForm = await described;
      const chosen = ref || (withForm && shown().length ? null : await pickMedia());
      if (chosen && !isImage(chosen)) return;
      if (withForm && (chosen || shown().length)) openValue(node, path, chosen);
      else if (chosen) use(chosen);
    }
    // An image without a description takes the place of the one shown, and goes into the draft at once.
    async function use(ref) {
      value = ref;
      // "ref:/media/x.jpg" → "/media/x.jpg" (assigned to the site by the editorial UI); the library's under /lib/
      const src = (ref.startsWith('lib:') ? '/lib' : '') + ref.slice(4);
      const images = shown();
      for (const img of images) {
        img.setAttribute('src', src);
        img.removeAttribute('srcset');
        img.removeAttribute('sizes');
      }
      for (const s of node.querySelectorAll('source')) s.remove();
      changed();
      const sent = await flush(false, images.length ? undefined : reloadKeepingPlace);
      if (sent && !images.length) reloadKeepingPlace(); // a place that was empty: the theme writes the image into it
    }

    const open = (e) => {
      e.preventDefault();
      e.stopPropagation();
      change();
    };
    node.addEventListener('click', open);
    node.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' || e.key === ' ') open(e);
    });
    // an image dropped on it is uploaded, where the uploads of the site go, and is the one chosen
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
        await change(await uploadFile(info.site, window.Camus.uploadFolder.of(info.site), files[0]));
      } catch (err) {
        toast(files[0].name + ': ' + err.message, true);
      }
    });
  }

  Object.assign(E, { setupImage });
})();
