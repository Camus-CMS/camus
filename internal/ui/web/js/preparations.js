// Releases being prepared (see publish/prepare.go): a publish, a submission and an approval answer once the image
// variants of their release are made, or after a few seconds, while the rest goes on in the background. While some
// wait or run, a banner in the views "Changes" and "Approvals" says how far they came; once one is done, a toast says
// what became of it, and the views draw again (the event camus-prepared).
//
//   C.preparations.banner()      the banner of a view
//   C.preparations.watch(id)     the server just answered that it prepares the release id
//   C.preparations.shown(ids)    a view shows the releases (or requests) ids as being prepared: once one is done, it
//                                draws again
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, fmtDate, h, t, ui } = C;

  const running = (p) => p.state === 'waiting' || p.state === 'preparing';
  const keyOf = (p) => p.id + '|' + p.kind;
  const watched = new Set(); // the preparations seen waiting or running, until they are done (keyOf)
  // The releases the UI was told are being prepared and has not looked for yet, by their id: true for one of an answer,
  // whose end a toast says, false for one a view shows. One that is ready before the next look is never seen running:
  // without this nobody would hear that it is done, and the view would go on saying "being published".
  const told = new Map();
  const banners = new Set();
  const placed = new WeakSet(); // the banners that were in the document once (a new one is not yet)
  let list = [];
  let timer = null;

  function describe(p) {
    const message = p.message || t('(no note)');
    const progress = p.progress || {};
    if (p.state === 'waiting') return t('“{message}” waits for its turn.', { message });
    if (progress.phase === 'images')
      return t('Preparing “{message}”: image variants {done} of {total}.', {
        message,
        done: progress.done,
        total: progress.total,
      });
    if (progress.phase === 'html')
      return t('Preparing “{message}”: the pages as visitors get them ({n} so far).', {
        message,
        n: progress.done || 0,
      });
    if (progress.phase === 'search')
      return t('Preparing “{message}”: the search index ({n} pages so far).', { message, n: progress.done || 0 });
    return t('Preparing “{message}”: looking through the pages ({n} so far).', { message, n: progress.done || 0 });
  }

  function finished(preparation) {
    if (preparation.state === 'failed')
      ui.toast(t('Preparing the release failed: {error}', { error: preparation.error }), 'error');
    else if (preparation.kind === 'submission' && preparation.live_at)
      ui.toast(
        t('The release is prepared: it goes live on {time}.', { time: fmtDate(preparation.live_at) }),
        'success',
      );
    else if (preparation.kind === 'submission')
      ui.toast(t('The release of the request is prepared: it can be approved now.'), 'success');
    else if (preparation.kind === 'approval') ui.toast(t('Approved: the release is live.'), 'success');
    else if (preparation.kind === 'scheduled') ui.toast(t('At its time: the release is live.'), 'success');
    else if (preparation.kind === 'search') ui.toast(t('The search is rebuilt: the release is live.'), 'success');
    else if (preparation.kind === 'html')
      ui.toast(t('The HTML of the pages is renewed: the release is live.'), 'success');
    else if (preparation.activate) ui.toast(t('Published: the release is live.'), 'success');
    else ui.toast(t('Release created (not live yet).'), 'success');
  }

  function render() {
    const now = list.filter(running);
    for (const el of banners) {
      if (el.isConnected) placed.add(el);
      else if (placed.has(el)) {
        banners.delete(el); // its view was left
        continue;
      }
      el.hidden = now.length === 0;
      clear(el).append(...now.map((p) => h('p', { 'data-preparation': p.id }, describe(p))));
    }
  }

  // The last preparation of a release, or of a request, in the list (its submission comes before its approval), but not
  // the one made ahead of its time, which changes nothing yet.
  const lastOf = (id) => list.findLast((p) => (p.id === id || p.request === id) && p.kind !== 'upcoming');

  async function poll() {
    timer = null;
    // what is told while the server answers is for the next look: this answer may not know it yet
    const seen = [...watched];
    const asked = [...told];
    told.clear();
    try {
      list = await api.preparations();
    } catch {
      list = []; // the display is optional; the next look is soon
      for (const [id, say] of asked) if (!told.has(id)) told.set(id, say); // no answer: asked again
    }
    const now = new Map(list.map((p) => [keyOf(p), p]));
    const ended = new Map(); // what is done since the last look, each once: whether a toast says so
    for (const key of seen) if (!now.has(key) || !running(now.get(key))) ended.set(key, true);
    for (const [id, say] of asked) {
      const p = lastOf(id);
      if (p && !running(p)) ended.set(keyOf(p), say || ended.has(keyOf(p)));
    }
    for (const [key, say] of ended) {
      watched.delete(key);
      if (say && now.has(key)) finished(now.get(key));
    }
    for (const p of list) if (running(p)) watched.add(keyOf(p));
    render();
    if (ended.size) {
      document.dispatchEvent(new CustomEvent('camus-prepared'));
      if (C.updateBadge) C.updateBadge();
    }
    if (watched.size || told.size) look(1500);
  }

  // look looks at the preparations soon (the one look that is due already, if there is one).
  function look(delay) {
    if (!timer) timer = setTimeout(poll, delay);
  }

  function watch(id) {
    told.set(id, true);
    look(300);
  }

  function shown(ids) {
    for (const id of ids) if (id && !told.has(id)) told.set(id, false);
    if (told.size) look(300);
  }

  // banner is the element that shows the preparations that wait or run (hidden while there are none).
  function banner() {
    const el = h('div', { class: 'banner', 'data-info': 'preparing', role: 'status', hidden: true });
    banners.add(el);
    render();
    look(300);
    return el;
  }

  C.preparations = { banner, shown, watch };
})();
