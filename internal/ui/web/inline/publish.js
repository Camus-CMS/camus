// Direct editing: publishing the page where it is edited. The bar says whether the page is live as it is saved, and its
// button saves the page and opens the dialog of the editorial UI that checks, publishes, schedules or submits it for
// approval (inline/ui-dialog.js, js/page-dialog.js): only this page, with the images and files it shows. All the
// changes a user made are published from the form, or under "Changes".
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const { bar, h, info, me, save, saved, t, toast, uiDialog } = E;
  const { accessibility, liveState } = window.Camus;

  const AGAIN = 3000; // ms until the next look while the release of the page is being prepared
  // what the dialog said, for the page that loads again as saved after it (it cannot say it before it goes)
  const MESSAGES_KEY = 'camus.inline.published';

  // The chip that says whether the page is live as saved. It stays hidden where the server cannot tell.
  let chip = null;
  let timer = null;
  function liveChip() {
    chip = h('span', { class: 'camus-live', 'data-info': 'live-state', hidden: true });
    return chip;
  }
  async function updateLive() {
    clearTimeout(timer);
    let state = null;
    try {
      const res = await fetch('/_camus/api/changes?limit=1&path=' + encodeURIComponent(info.path), {
        credentials: 'same-origin',
      });
      if (res.ok) state = liveState((await res.json()).changes[0]);
    } catch {
      /* no connection: it says nothing */
    }
    chip.hidden = !state;
    if (!state) return;
    chip.textContent = state.label;
    chip.dataset.state = state.kind;
    if (state.moving) timer = setTimeout(updateLive, AGAIN);
  }

  // The button that publishes. It says so for whoever may, and "Submit for approval" for the others, as the form does
  // (js/publish-page.js); the dialog decides it anew.
  function publishButton() {
    bar.publish = h(
      'button',
      { type: 'button', class: 'camus-btn primary', 'data-act': 'publish-page', onclick: publish },
      t('Publish …'),
    );
    me().then((account) => {
      const approval = (account && account.approval) || {};
      const inWorkspace = !!(account && account.workspaces && account.workspaces.current);
      if (!account || (approval.publish && !approval.required && (inWorkspace || info.publishes))) return;
      bar.publish.replaceChildren(
        h('span', { class: 'camus-long' }, t('Submit for approval …')),
        h('span', { class: 'camus-short' }, t('Submit …')),
      );
    });
    return bar.publish;
  }

  // Publishing starts with saving: what is live is the saved page. Where that has to ask something first (somebody else
  // saved the page meanwhile), nothing is published; the editor answers and clicks again. The button turns until the
  // dialog closed.
  const turning = (fn) =>
    accessibility.isBusy(bar.publish) ? fn() : accessibility.busy(bar.publish, 'camus-spinner', fn);
  function publish() {
    if (!accessibility.isBusy(bar.publish)) turning(() => save(false, check));
  }
  const check = (wasSaved) =>
    turning(async () => {
      const { messages } = await uiDialog('publish', t('Publish'));
      if (wasSaved) {
        // the page loads again, as every time it was saved: published or not
        try {
          sessionStorage.setItem(MESSAGES_KEY, JSON.stringify(messages));
        } catch {
          /* it loads all the same */
        }
        saved();
        return;
      }
      messages.forEach(({ text, error }) => toast(text, error));
      updateLive();
    });

  // Starts looking whether the page is live, once the bar is there, and says what the dialog said before the page
  // loaded again. A window that comes back to the front looks anew: somebody may have approved the page meanwhile.
  function watchLive() {
    try {
      const messages = JSON.parse(sessionStorage.getItem(MESSAGES_KEY) || '[]');
      sessionStorage.removeItem(MESSAGES_KEY);
      messages.forEach(({ text, error }) => toast(text, error));
    } catch {
      /* storage may be blocked */
    }
    updateLive();
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible') updateLive();
    });
  }

  Object.assign(E, { liveChip, publishButton, watchLive });
})();
