// Direct editing: a dialog of the editorial UI over the page. What the UI has a dialog for (publishing with its check,
// the preview links, the comments, the AI service) opens as that very dialog, not as a second one made for the page:
// the UI runs in a frame as large as the window that draws nothing but the dialog (js/page-dialog.js), and the page
// shows through around it.
//
// The frame carries what it is asked for as a property of its element (camusDialog). Only a page of the same origin
// reaches that, so nothing else can ask for a dialog, or answer for one.
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const { LANG, bar, h, info, t, toUI, toast } = E;

  const PATIENCE = 30000; // ms the UI may take to show the dialog before the page gives up
  let open = null; // the element that holds the frame, from the click until the dialog closed

  // Opens the dialog kind of the UI for this page (see DIALOGS in js/page-dialog.js); label names it for those who hear
  // the page, asked is what else it is to know (the comment it shows, say). Resolves once it closed: done says whether
  // it did what it is for, answer is what it was asked for, where there is such a thing (a text), and messages are what
  // the UI has to say of it ([{text, error}]), for the page to show.
  function uiDialog(kind, label, asked) {
    if (open) return Promise.resolve({ done: false, messages: [] });
    return new Promise((resolve) => {
      // The dialog lies over everything, in the document that holds the bar: with the page shown as on a phone, that is
      // the one around the frame (inline/devices.js).
      const around = bar.el.ownerDocument;
      const frame = h('iframe', { src: '/_camus/ui/', title: label });
      const el = h('div', { class: 'camus-uidialog', lang: LANG, 'data-dialog': kind, 'aria-hidden': 'true' }, frame);
      const close = (answer) => {
        if (open !== el) return;
        open = null;
        clearTimeout(waiting);
        window.removeEventListener('pagehide', leave);
        el.remove();
        // the page is no longer inert: the focus goes back to the button
        around.defaultView.Camus.dialogs.refresh();
        resolve(answer);
      };
      const leave = () => close({ done: false, messages: [] });
      const failed = (text) => close({ done: false, messages: [{ text, error: true }] });
      const waiting = setTimeout(() => failed(t('No connection to the server.')), PATIENCE);
      frame.camusDialog = {
        ...asked,
        kind,
        path: info.path,
        site: info.site,
        title: info.title,
        // The dialog is there: it shows, and keeps the keyboard, only now. Until then the page stays usable.
        ready() {
          clearTimeout(waiting);
          el.removeAttribute('aria-hidden');
          for (const [name, value] of [
            ['role', 'dialog'],
            ['aria-modal', 'true'],
            ['aria-label', label],
          ])
            el.setAttribute(name, value);
          el.classList.add('shown');
          frame.focus();
        },
        close,
        failed,
        // a link in the dialog: the view of the UI it leads to opens in the window
        go(url) {
          leave();
          toUI(url);
        },
      };
      open = el;
      window.addEventListener('pagehide', leave);
      around.body.append(el);
    });
  }

  // what the UI had to say, once its dialog closed
  const sayMessages = (messages) => messages.forEach(({ text, error }) => toast(text, error));

  Object.assign(E, { sayMessages, uiDialog, uiDialogOpen: () => !!open });
})();
