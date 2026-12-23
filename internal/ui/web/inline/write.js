// Direct editing: the AI service writes and revises the texts of the page, as in the form (js/ai.js): the sparkle in
// the toolbar of a text (inline/texttools.js) opens a menu of what it can do with it; the dialogs of the editorial UI
// over the page (inline/ui-dialog.js) ask for the notes or the instructions, wait for the service and show the
// suggestion beside the text it replaces. In running text it works on the block one is in, not on the whole text. Only
// a suggestion that is taken goes into the text, and into the draft as a step of its own, which Undo takes back.
// Shown only where the site uses the service for writing (site.ai).
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const { caretOf, flush, h, insertText, lengthOf, readPlain, sayMessages, setSelection, siteInfo, t } = E;
  const { textTools, toast, uiDialog, uiDialogOpen } = E;
  const { menusOf, writing } = window.Camus;

  let writes = false; // whether the site uses the service for writing
  siteInfo().then((site) => {
    writes = Array.isArray(site.ai) && site.ai.includes('write');
    if (writes) textTools.update();
  });

  // Has the service write a text for a field ({type, name}) that holds text now, and the editor review it: resolves to
  // the text they took, null where they took none.
  async function writeText(action, field, text) {
    if (uiDialogOpen()) return null;
    if (writing.revises(action) && !text.trim()) {
      toast(t('The field is empty: there is nothing to revise.'));
      return null;
    }
    // the service reads the draft for a teaser, and the text taken is to be a step of its own
    if (!(await flush())) return null;
    const { answer, messages } = await uiDialog('write', t('Write with the AI service'), { action, field, text });
    sayMessages(messages);
    return answer === undefined ? null : answer;
  }

  // What the service works on at a place in the page: the block of a running text, or the whole of a simple field.
  // {field, get(), set(text), focus()}
  function textAt({ node, path, block }) {
    if (block) return { field: { type: 'blocks' }, ...block };
    const caret = caretOf(node);
    const focus = () => {
      node.focus();
      if (caret) setSelection(node, caret.start, caret.end);
    };
    return {
      field: {
        type: node.dataset.camusKind === 'text' ? 'text' : 'textarea',
        name: path.slice(path.lastIndexOf('.') + 1),
      },
      get: () => readPlain(node).trim(),
      focus,
      // as if it had been typed over the text there was
      set(text) {
        node.focus();
        setSelection(node, 0, lengthOf(node));
        insertText(node, text);
        node.dispatchEvent(new Event('input', { bubbles: true }));
      },
    };
  }

  const { closeMenus, openMenu } = menusOf(E);
  let openAt = null; // the button whose menu is open
  function openWriteMenu(place, button) {
    const text = textAt(place);
    if (openAt === button) {
      closeMenus();
      text.focus();
      return;
    }
    const write = async (action) => {
      const taken = await writeText(action, text.field, text.get());
      if (taken === null) return text.focus();
      text.set(taken);
      await flush();
    };
    const menu = openMenu(button, {
      className: 'camus-aimenu',
      label: t('Write with the AI service'),
      items: writing.actionsFor(text.field).map(([action, label]) =>
        h(
          'button',
          {
            type: 'button',
            class: 'camus-menuitem',
            role: 'menuitem',
            'data-act': 'ai-' + action,
            onclick: () => {
              closeMenus();
              write(action);
            },
          },
          label,
        ),
      ),
      escape: text.focus,
      onClose: () => (openAt = null),
    });
    openAt = button;
    menu.querySelector('button').focus();
  }
  textTools.add({
    act: 'ai-write',
    icon: 'ai',
    label: t('Write with the AI service'),
    menu: true,
    shown: () => writes,
    run: openWriteMenu,
  });

  Object.assign(E, { canWrite: () => writes, writeText });
})();
