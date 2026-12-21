// Releases being prepared (see publish/prepare.go): a publish, a submission and an approval answer once the image
// variants of their release are made, or after a few seconds, while the rest goes on in the background. While some
// wait or run, a banner in the views "Changes" and "Approvals" says how far they came; once one is done, a toast says
// what became of it, and the views draw again (the event camus-prepared).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, fmtDate, h, t, ui } = C;

  const running = (p) => p.state === 'waiting' || p.state === 'preparing';
  const keyOf = (p) => p.id + '|' + p.kind;
  const watched = new Map(); // the preparations seen waiting or running, until they are done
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

  async function poll() {
    timer = null;
    try {
      list = await api.preparations();
    } catch {
      list = []; // the display is optional; the next look is soon
    }
    const seen = new Map(list.map((p) => [keyOf(p), p]));
    let done = false;
    for (const key of [...watched.keys()]) {
      const p = seen.get(key);
      if (!p || !running(p)) {
        watched.delete(key);
        if (p) finished(p);
        done = true;
      }
    }
    for (const p of list) if (running(p)) watched.set(keyOf(p), p);
    render();
    if (done) {
      document.dispatchEvent(new CustomEvent('camus-prepared'));
      if (C.updateBadge) C.updateBadge();
    }
    if (watched.size) timer = setTimeout(poll, 1500);
  }

  // watch looks at the preparations soon, and again while some wait or run.
  function watch() {
    if (!timer) timer = setTimeout(poll, 300);
  }

  // banner is the element that shows the preparations that wait or run (hidden while there are none).
  function banner() {
    const el = h('div', { class: 'banner', 'data-info': 'preparing', role: 'status', hidden: true });
    banners.add(el);
    render();
    watch();
    return el;
  }

  C.preparations = { watch, banner };
})();
