// Direct editing: the caret, the selection and the formatted text of the editable elements of the page, as js/runs.js
// has them (see inline/core.js).
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const runs = window.Camus.runs;
  Object.assign(E, {
    MARKUP: runs.MARKUP,
    caretOf: runs.caretOf,
    focusAt: runs.focusAt,
    insertText: runs.insertText,
    lengthOf: runs.lengthOf,
    makeEditable: runs.makeEditable,
    readPlain: runs.readPlain,
    readRuns: runs.readRuns,
    setCaret: runs.setCaret,
    setSelection: runs.setSelection,
    writeRuns: runs.writeRuns,
  });
})();
