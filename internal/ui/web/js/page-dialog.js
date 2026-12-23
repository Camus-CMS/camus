// The dialogs of the UI over a page that is edited directly: the page opens the UI in a frame as large as its window
// (inline/ui-dialog.js), and the UI draws nothing there but the dialog the page asks for, with the page showing through
// around it. So publishing from the page is publishing from the UI: the same check, the same questions, the same
// rights. app.js starts it in place of the UI where the frame asks for a dialog.
//
//   C.pageDialog.asked()                what the page asks for, or null (the UI is the UI)
//   C.pageDialog.run(page, follow)      shows it; follow() loads the frame again where the language changed (app.js)
(function () {
  'use strict';
  const C = window.Camus;
  const { ai, api, comments, previewLinks, publishPage, publishing, state, t, theme, ui } = C;

  // The property of the element of the frame that says what is asked for (see inline/ui-dialog.js): the browser hands
  // out that element only where the page around it is of the same origin.
  function asked() {
    try {
      return (window.frameElement && window.frameElement.camusDialog) || null;
    } catch {
      return null;
    }
  }

  // Each dialog by its name; true once it did what it is for.
  const DIALOGS = {
    // the page as saved, with the images and files it shows
    publish: (page) =>
      publishing.flow({ paths: [page.path], with_files: true }, publishPage.direct(page.site), {
        // not an error here: the button is always there, whether the page is live as saved or not
        nothing: (error) =>
          ui.toast(
            /being prepared/.test(error.raw) ? error.message : t('Nothing to publish: the page is live as saved.'),
            'info',
          ),
      }),
    'preview-link': (page) => previewLinks.dialog({ path: page.path, isDir: false, title: page.title }),
    // a comment (page.comment: its id), as the server has it now: to read, to answer, to resolve
    comment: async (page) => comments.thread(await api.task(page.comment)),
    // a new comment on a place in the page (page.anchor, see task.Anchor)
    'new-comment': async (page) => ((await comments.write(page.path, page.anchor)) ? true : null),
    // the AI service writes or revises a text of the page (page.action, page.field, page.text: see suggest in
    // js/ai.js): the text the editor took
    write: async (page) => {
      const texts = async () => ai.pageText((await api.model(page.path, { draft: 1 })).data);
      const text = await ai.suggest(page.action, page.field, page.text, { path: page.path, page: texts });
      return text === null ? false : { text };
    },
  };

  const dialogOpen = () => !!document.querySelector('.overlay');
  // resolves once a dialog is open (or none is any more): what went wrong opens one of its own after the first
  function until(isOpen) {
    return new Promise((resolve) => {
      if (dialogOpen() === isOpen) return resolve();
      const observer = new MutationObserver(() => {
        if (dialogOpen() !== isOpen) return;
        observer.disconnect();
        resolve();
      });
      observer.observe(document.body, { childList: true });
    });
  }

  async function run(page, follow) {
    document.documentElement.classList.add('page-dialog'); // nothing but dialogs (app.css)
    C.onUnauthorized = null; // the page says what went wrong; its window does not go to the sign-in page for it
    C.updateBadge = null; // there is no rail whose numbers a dialog could change
    leadOut(page);
    let done;
    try {
      state.me = await api.me();
      if (state.me.settings) theme.apply(state.me.settings.theme);
      if (follow()) return; // the frame loads again in the language of the user, and is asked again
      [state.sites, state.library] = await Promise.all([api.sites(), api.library()]);
      until(true).then(page.ready);
      done = await DIALOGS[page.kind](page);
      await until(false);
    } catch (e) {
      page.failed(e.message);
      return;
    }
    // What the UI said last is for the page to say: this window goes with the dialog. A dialog closed without an answer
    // (Escape) has nothing to add.
    const messages = done === null ? [] : [...document.querySelectorAll('#toasts .toast')];
    const answer = done ? done.text : undefined;
    page.close({
      done: done === true || answer !== undefined,
      answer,
      messages: messages.map((el) => ({ text: el.textContent, error: el.classList.contains('error') })),
    });
  }

  // A link to a view of the UI, and a dialog that goes to one itself, open it in the window of the page. And a click on
  // a button of a dialog begins something new: what the UI said before (that a time is missing, say) is over.
  function leadOut(page) {
    document.addEventListener(
      'click',
      (e) => {
        const at = e.target.closest ? e.target : e.target.parentElement;
        if (at.closest('.dialog > footer button')) document.getElementById('toasts').replaceChildren();
        const link = at.closest('a[href^="#/"]');
        if (!link || e.ctrlKey || e.metaKey || e.shiftKey) return; // in a tab of its own it is the UI
        e.preventDefault();
        e.stopPropagation();
        page.go('/_camus/ui/' + link.getAttribute('href'));
      },
      true,
    );
    window.addEventListener('hashchange', () => page.go('/_camus/ui/' + location.hash));
  }

  C.pageDialog = { asked, run };
})();
