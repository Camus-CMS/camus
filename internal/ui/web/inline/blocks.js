// Direct editing: running text made of blocks (paragraphs, headings, quotes, lists, tables), with the marks and links
// in it, edited with the block editor (js/blockeditor.js) in the page (see inline/core.js).
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  // a link chooses its page as a reference of the page does (inline/values.js)
  Object.assign(E, { setupBlocks: window.Camus.blockEditor({ ...E, choosePage: () => E.pickPage() }) });
})();
