// Direct editing: the simple fields, a line of text or a text with line breaks (see inline/core.js).
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const { changed, fields, insertText, leaveField, makeEditable, norm, readPlain, textTools } = E;

  // ---- Simple fields (text, plain) ---------------------------------------------------------
  function setupText(node, path, multiline) {
    makeEditable(node, path);
    node.classList.add('camus-field');
    const get = () => {
      const t = readPlain(node);
      return multiline ? t.replace(/\n+$/, '') : norm(t);
    };
    const f = { path, kind: multiline ? 'plain' : 'text', node, get, orig: get() };
    fields.set(path, f);
    node.addEventListener('input', () => {
      // remove a leftover <br>: the placeholder appears
      if (!node.textContent.trim() && node.children.length) node.textContent = '';
      changed();
    });
    node.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && !multiline) {
        e.preventDefault();
        node.blur();
      }
      if (e.key === 'Escape') node.blur();
    });
    node.addEventListener('blur', leaveField);
    node.addEventListener('focus', () => textTools.showFor({ node, path }));
    node.addEventListener('paste', (e) => {
      e.preventDefault();
      const text = (e.clipboardData && e.clipboardData.getData('text/plain')) || '';
      insertText(node, multiline ? text.replace(/\r/g, '') : norm(text));
      node.dispatchEvent(new Event('input', { bubbles: true }));
    });
  }

  Object.assign(E, { setupText });
})();
