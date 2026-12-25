// Review of a request of the four-eyes approval (see view-approvals.js): what it changes, one change after the other,
// each as it was submitted against the state it was built on, which is live (or the request is stale): a page field
// by field, line by line or side by side as visitors see it (see compare.js), a picture before and after, any other
// file line by line. Whoever may decide about the request decides here as well, and "As it goes live" opens the
// website as the release of the request holds it, where every link stays in that release.
(function () {
  'use strict';
  const C = window.Camus;
  const { access, api, approvals, baseName, changeName, clear, compare, countChips, h, icon, state, t } = C;
  C.views = C.views || {};

  // Files shown as pictures, and files compared line by line; anything else can only be downloaded.
  const PICTURE = /\.(avif|gif|ico|jpe?g|png|svg|webp)$/i;
  const TEXT = /\.(css|csv|gohtml|html?|ini|js|json|md|mjs|tmpl|toml|txt|xml|ya?ml)$/i;
  // The changes listed at most; a request with more names the rest in its count.
  const LIMIT = 2000;

  async function reviewView(root, { id, path }) {
    const content = h('div', {});
    root.append(content);
    const preparing = C.preparations.banner(); // shown below the head while the release of a request is prepared
    let request, diff;
    let chosen = path || null; // the path of the change shown
    let mode = 'fields';
    let ignoreFormat = true;
    const seen = new Set(); // the paths of the changes shown so far
    const prepared = () => load();
    document.addEventListener('camus-prepared', prepared);

    async function load() {
      clear(content).append(h('p', { class: 'muted' }, t('Loading …')));
      try {
        [request, diff] = await Promise.all([api.approval(id), api.releaseChanges(id, { limit: LIMIT })]);
      } catch (e) {
        clear(content).append(
          backLink(),
          h('div', { class: 'banner error' }, e.status === 404 ? t('This request does not exist.') : api.message(e)),
        );
        return;
      }
      if (request.preparing || request.approving) C.preparations.shown([id]);
      if (!diff.changes.some((change) => change.path === chosen))
        chosen = diff.changes.length ? diff.changes[0].path : null;
      draw();
    }

    // The changes in their order, and the place of the one shown among them.
    const changes = () => diff.changes;
    const place = () => changes().findIndex((change) => change.path === chosen);

    function draw() {
      if (chosen) seen.add(chosen);
      const list = h('ul', { class: 'history-versions review-changes', 'aria-label': t('Changes') });
      const shown = h('section', { class: 'history-compare', 'aria-live': 'polite' });
      // a page side by side takes the whole width: the changes move above it
      const wide = mode === 'visual' && !!chosen && changes()[place()].type === 'model';
      const layout = h('div', { class: ['history', 'review', wide && 'visual'] }, side(list), shown);
      root.classList.toggle('wide', wide);
      clear(content).append(head(), preparing, details(), layout);
      drawList(list);
      if (chosen) show(shown);
      else shown.append(h('p', { class: 'muted' }, t('This request changes nothing you may see.')));
    }

    // The note of the request, who made it, its state, and below what can be done with it.
    function head() {
      const why = approvals.whyNot(request);
      const open = ['pending', 'emergency', 'scheduled'].includes(request.state);
      const site = firstSite();
      return h(
        'div',
        { class: 'review-head' },
        h('nav', { class: 'breadcrumbs' }, backLink()),
        h('h1', {}, request.message || t('(no note)')),
        h('p', { class: 'muted row' }, approvals.metaOf(request), approvals.stateChip(request)),
        h(
          'div',
          { class: 'row review-actions' },
          site
            ? h(
                'a',
                {
                  class: 'btn',
                  href: api.releasePreviewURL(id, site.name, site.url),
                  target: '_blank',
                  rel: 'noopener',
                  'data-act': 'live-view',
                  title: t('The website as this request makes it live, in a new tab'),
                },
                icon('open-in-new'),
                open ? t('As it goes live') : t('As it was submitted'),
              )
            : null,
          open ? approvals.actionsOf(request, why, load) : null,
        ),
      );
    }

    // What to know about the request before deciding (see detailsOf), and why who looks may not decide.
    const details = () =>
      h(
        'div',
        { class: 'review-details' },
        ...approvals.detailsOf(request),
        approvals.whyLine(request, approvals.whyNot(request)),
      );

    // Where "As it goes live" starts: the first page the request adds or changes, otherwise the home page of the first
    // site it changes; null where it changes no site.
    function firstSite() {
      const page = changes().find((change) => change.type === 'model' && change.kind !== 'deleted' && change.url);
      if (page) return { name: siteName(page), url: page.url };
      const inSite = changes().find((change) => siteName(change));
      return inSite ? { name: siteName(inSite), url: '/' } : null;
    }

    // The list of the changes, with how many have been looked at, and who may see what anew.
    function side(list) {
      return h(
        'div',
        { class: 'review-side' },
        h(
          'p',
          { class: 'row' },
          countChips(diff.total, diff.unseen),
          h(
            'span',
            { class: 'muted', 'data-info': 'seen' },
            t('Looked at: {n} of {total}', { n: seen.size, total: changes().length }),
          ),
        ),
        list,
        diff.truncated ? h('p', { class: 'muted' }, t('… more changes not listed.')) : null,
        access.changes(diff.access),
      );
    }

    function drawList(list) {
      clear(list).append(
        ...changes().map((change) =>
          h(
            'li',
            {},
            h(
              'button',
              {
                type: 'button',
                class: 'history-version',
                'aria-pressed': String(change.path === chosen),
                'data-path': change.path,
                onclick: () => choose(change.path),
              },
              h(
                'span',
                { class: 'row' },
                C.kindBadge(change),
                h('strong', { class: 'grow' }, changeName(change)),
                seen.has(change.path)
                  ? h('span', { class: 'review-seen', title: t('looked at'), 'data-info': 'seen' }, icon('check'))
                  : null,
              ),
              h('small', { class: 'muted' }, change.path),
              chipsOf(change),
            ),
          ),
        ),
      );
    }

    // What the row of a change says besides its name: its kind of file, and that it changed again since.
    function chipsOf(change) {
      const diverged = (request.diverged || []).includes(change.path);
      const type = C.typeChip(change);
      if (!type && !diverged) return null;
      return h(
        'span',
        { class: 'row' },
        type,
        diverged
          ? h('span', { class: 'chip modified', 'data-info': 'pending-changed' }, t('changed since it was submitted'))
          : null,
      );
    }

    // Shows the change of path; the address names it, so that a reload or a link shows it again.
    function choose(path) {
      chosen = path;
      history.replaceState(history.state, '', approvals.reviewHref(id, path));
      draw();
    }

    let draws = 0;
    async function show(shown) {
      const my = ++draws;
      const change = changes()[place()];
      shown.append(compareHead(change), h('p', { class: 'muted' }, t('Loading …')));
      let body;
      try {
        body = await bodyOf(change);
      } catch (e) {
        body = [h('div', { class: 'banner error' }, api.message(e))];
      }
      if (my !== draws) return; // something else was chosen meanwhile
      clear(shown).append(compareHead(change), ...body);
    }

    // The name of the change, the way to the one before and after it, and for a page how it is compared.
    function compareHead(change) {
      const at = place();
      const step = (to, act, ...label) =>
        h(
          'button',
          {
            type: 'button',
            class: 'btn small',
            disabled: to < 0 || to >= changes().length,
            'data-act': act,
            onclick: () => choose(changes()[to].path),
          },
          ...label,
        );
      return h(
        'div',
        { class: 'history-compare-head' },
        h('h2', { class: 'row' }, changeName(change), C.typeChip(change)),
        h(
          'div',
          { class: 'row' },
          step(at - 1, 'previous', icon('arrow-back'), t('Previous')),
          h('span', { class: 'muted' }, t('{n} of {total}', { n: at + 1, total: changes().length })),
          step(at + 1, 'next', t('Next'), icon('arrow-forward')),
        ),
        change.type === 'model'
          ? compare.controls({
              mode,
              ignoreFormat,
              onMode: (how) => {
                mode = how;
                draw();
              },
              onIgnoreFormat: (ignore) => {
                ignoreFormat = ignore;
                draw();
              },
            })
          : null,
      );
    }

    // What a change shows: a page compared the chosen way, a picture before and after, a text line by line.
    async function bodyOf(change) {
      const before = change.kind === 'added' || !diff.base ? null : diff.base;
      const after = change.kind === 'deleted' ? null : id;
      if (change.type === 'model') return pageBody(change, before, after);
      if (PICTURE.test(change.path)) return [pictures(change, before, after)];
      if (TEXT.test(change.path)) {
        const [old, now] = await Promise.all([
          before ? api.releaseText(before, change.path) : '',
          after ? api.releaseText(after, change.path) : '',
        ]);
        return [compare.lines(old, now)];
      }
      return [
        h(
          'p',
          { class: 'muted' },
          t('This file cannot be shown here.'),
          ' ',
          before ? download(before, change.path, t('Download the one before')) : null,
          ' ',
          after ? download(after, change.path, t('Download the one submitted')) : null,
        ),
      ];
    }

    async function pageBody(change, before, after) {
      const [old, now] = await Promise.all([
        before ? api.releaseModel(before, change.path) : null,
        after ? api.releaseModel(after, change.path) : null,
      ]);
      const site = state.sites.find((s) => s.name === siteName(change)) || null;
      // a side of the pages side by side (see compare.sideBySide): the page in the release, or why it is not shown
      const sideOf = ({ release, doc, caption, which, missing }) => ({
        caption,
        state: which,
        url: release && doc && doc.url && site ? api.releasePreviewURL(release, site.name, doc.url) : null,
        reason: doc ? t('The page has no address of its own: there is nothing to show.') : missing,
      });
      return compare.page({
        before: old,
        after: now,
        site,
        mode,
        ignoreFormat,
        sides: [
          sideOf({
            release: before,
            doc: old,
            caption: t('Before'),
            which: 'before',
            missing: t('The page is new: it was not there before.'),
          }),
          sideOf({
            release: after,
            doc: now,
            caption: t('Submitted'),
            which: 'submitted',
            missing: t('The request deletes the page.'),
          }),
        ],
      });
    }

    // A picture before and after the request.
    function pictures(change, before, after) {
      const pane = (release, caption, which, missing) =>
        h(
          'figure',
          { class: 'history-pane', 'data-state': which },
          h('figcaption', {}, caption),
          release
            ? h('img', { class: 'review-picture', src: api.releaseFileURL(release, change.path), alt: caption })
            : h('div', { class: 'history-missing review-missing muted' }, missing),
        );
      return h(
        'div',
        { class: 'history-panes' },
        pane(before, t('Before'), 'before', t('The file is new: it was not there before.')),
        pane(after, t('Submitted'), 'submitted', t('The request deletes the file.')),
      );
    }

    const download = (release, path, label) =>
      h('a', { href: api.releaseFileURL(release, path), download: baseName(path) }, label);

    load();
    return () => document.removeEventListener('camus-prepared', prepared);
  }

  // The site a change belongs to ("" for none: the library, a theme, an extension).
  const siteName = (change) => (change.scope.startsWith('site:') ? change.scope.slice('site:'.length) : '');

  const backLink = () => h('a', { href: '#/approvals' }, icon('arrow-back'), t('Back to the approvals'));

  C.views.review = reviewView;
})();
