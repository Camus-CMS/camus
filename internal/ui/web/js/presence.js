// Who else works on a page (see presence_api.go on the server). An open editor of a page tells the server now and then
// that it is open, and whether it holds changes that are not saved; the answer names the other people who have the page
// open or keep a draft of it, and says whether the page was saved since the version the editor works on, and by whom.
// Nothing is locked: the editor shows who else is there, and what to do when somebody saved in the meantime.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, fmtDate, h, icon, t } = C;

  // Every this many heartbeats, the answer names the others' drafts of the page too (finding them reads every draft);
  // and the heartbeat after one that brought news (a save, somebody who came or went).
  const DRAFTS_EVERY = 20;

  // A name for the window of an editor: the server tells it apart from the other windows of the same person. Each
  // editor makes its own, so that the end of one never ends the next one in the same window.
  const newWindowName = () =>
    window.crypto && crypto.randomUUID ? crypto.randomUUID() : String(Math.random()).slice(2) + String(Date.now());

  // The people of an answer with what is known of the others' drafts (drafts: from the last answer that named them).
  function withDrafts(others, drafts) {
    const people = others.map((person) => ({ ...person }));
    for (const holder of drafts) {
      const present = people.find((person) => person.user === holder.user);
      if (present) present.draft = present.draft || holder.draft;
      else people.push({ user: holder.user, name: holder.name, draft: holder.draft });
    }
    return people;
  }

  // watch(path, opts) starts the heartbeat of an editor of the page at path. opts: version() → the version it works on
  // (of the page, or of the user's draft of it); changing() → whether it holds changes that are not saved yet;
  // onAnswer(answer) hears of each answer (see presenceAnswer on the server), whose others include those who keep a
  // draft of the page as far as known. It returns {beat(), stop()}: beat tells at once (after a change, say), stop
  // tells that the editor closed.
  function watch(path, opts) {
    const windowName = newWindowName();
    let timer = null;
    let stopped = false;
    let beats = 0;
    let every = 15000;
    let busy = null;
    let drafts = []; // who kept a draft of the page when the server last looked
    let askDrafts = true;
    let news = ''; // the version of the page and the people who have it open, as last heard
    function beat() {
      if (stopped) return Promise.resolve();
      if (busy) return busy;
      clearTimeout(timer);
      const params = { window: windowName, version: opts.version() || '' };
      if (opts.changing()) params.changing = 1;
      if (askDrafts || beats % DRAFTS_EVERY === 0) params.drafts = 1;
      beats++;
      busy = api
        .presence(path, params)
        .then((answer) => {
          if (stopped) return;
          if (answer.every > 0) every = answer.every * 1000;
          const others = answer.others || [];
          if (answer.drafts) drafts = others.filter((person) => person.draft);
          const heard = [answer.version || '', ...others.map((person) => person.user).sort()].join('\n');
          askDrafts = !answer.drafts && heard !== news;
          news = heard;
          opts.onAnswer({ ...answer, others: answer.drafts ? others : withDrafts(others, drafts) });
        })
        .catch(() => {}) // no connection, or signed out: the next heartbeat tries again, the app says the rest
        .finally(() => {
          busy = null;
          if (!stopped) timer = setTimeout(beat, every);
        });
      return busy;
    }
    // back in front: what happened meanwhile shows at once (a browser slows the timers of a window in the background)
    const onVisible = () => {
      if (document.visibilityState === 'visible') beat();
    };
    // closing the window or reloading it: the others learn at once that it is gone
    const onHide = () => api.presenceLeave(path, windowName);
    document.addEventListener('visibilitychange', onVisible);
    window.addEventListener('pagehide', onHide);
    beat();
    return {
      beat,
      stop() {
        if (stopped) return;
        stopped = true;
        clearTimeout(timer);
        document.removeEventListener('visibilitychange', onVisible);
        window.removeEventListener('pagehide', onHide);
        api.presenceLeave(path, windowName);
      },
    };
  }

  // The people of an answer, as a line for the head of the editor (null when there is nobody): who has the page open,
  // who is changing it, who keeps a draft of it while they are away, and this user in another window.
  function line(people, elsewhere) {
    const items = people.map((person) => {
      const name = person.name || person.user;
      const text = person.changing
        ? t('{name} is changing this page', { name })
        : person.open
          ? t('{name} has this page open', { name })
          : t('{name} has unsaved changes to this page from {date}', { name, date: fmtDate(person.draft) });
      return h(
        'span',
        {
          class: ['presence-person', person.changing || (!person.open && person.draft) ? 'changing' : 'open'],
          'data-user': person.user,
          title:
            person.open && person.draft
              ? t('Also keeps unsaved changes from {date}', { date: fmtDate(person.draft) })
              : null,
        },
        icon(person.open ? 'account' : 'edit'),
        text,
      );
    });
    if (elsewhere)
      items.push(
        h(
          'span',
          { class: 'presence-person self', 'data-user': '' },
          icon('open-in-new'),
          t('You have this page open in another window too'),
        ),
      );
    return items.length ? items : null;
  }

  // Shows the people of an answer in el (empty when there is nobody).
  function show(el, people, elsewhere) {
    const items = line(people, elsewhere);
    clear(el).hidden = !items;
    if (items) el.append(...items);
  }

  // Who changed a page, as a sentence: by is the "by" of a conflict or a heartbeat (who, and when; null where the
  // server does not know it), deleted whether they deleted it.
  function changedBy(by, deleted) {
    if (!by) return deleted ? t('Someone deleted this page.') : t('Someone else saved this page.');
    const values = { name: by.name || by.user, date: fmtDate(by.at) };
    if (by.you)
      return deleted
        ? t('You deleted this page in another window ({date}).', values)
        : t('You saved this page in another window ({date}).', values);
    return deleted ? t('{name} deleted this page ({date}).', values) : t('{name} saved this page ({date}).', values);
  }

  // What somebody else changed in a page: compared from before (the YAML the page was when this editor began, or the
  // user's draft began) to after (its YAML now), field by field or line by line. site: the site of the page (the
  // names of its fields). It returns the element; the choice of how it compares is part of it.
  function changes(before, after, site) {
    const box = h('div', { class: 'their-changes' });
    let mode = 'fields';
    let ignoreFormat = false;
    let docs = null;
    // the data of the two texts (the YAML parsed as the form reads it), asked for once
    const load = () =>
      (docs =
        docs ||
        Promise.all(
          [before, after].map((yaml) =>
            api.convert({ yaml }).then((res) => ({ yaml, data: res.data, parse_error: res.parse_error })),
          ),
        ));
    async function draw() {
      const shown = h('div', {}, h('p', { class: 'muted' }, t('Loading …')));
      clear(box).append(
        h(
          'div',
          { class: 'row' },
          C.compare.controls({
            mode,
            ignoreFormat,
            modes: ['fields', 'yaml'], // side by side needs the pages as they show, which nobody rendered
            onMode: (m) => {
              mode = m;
              draw();
            },
            onIgnoreFormat: (v) => {
              ignoreFormat = v;
              draw();
            },
          }),
        ),
        shown,
      );
      try {
        const [b, a] = await load();
        clear(shown).append(...(await C.compare.page({ before: b, after: a, site, mode, ignoreFormat })));
      } catch (e) {
        clear(shown).append(h('div', { class: 'banner error' }, api.message(e)));
      }
    }
    draw();
    return box;
  }

  // ---- What the user is told: somebody saved a page over their changes (see overwritten.go on the server) ----------
  // A notice as a sentence: who saved over the user's changes, or merged them keeping the other version, and when.
  function overwritten(notice) {
    const values = { name: notice.by_name || notice.by, date: fmtDate(notice.at) };
    return notice.merged
      ? t(
          '{name} merged this page with your changes and kept the other version where you both changed a field ({date}).',
          values,
        )
      : t('{name} saved this page without having seen your changes ({date}).', values);
  }
  // That whoever saved the page will hear what of their changes a save over them loses (see overwritten.go): by is the
  // "by" of a conflict; '' where nobody else is known.
  const willBeTold = (by) =>
    by && !by.you ? t('{name} is told which changes are lost.', { name: by.name || by.user }) : '';
  // What of the user's changes is lost, as a sentence ('' where that is not known).
  const lostFields = (notice) =>
    notice.fields && notice.fields.length
      ? t('Of your changes, these are lost: {fields}.', {
          fields: notice.fields.map((field) => field.field || field.path).join(', '),
        })
      : '';
  // Where the user sees the page as their changes left it, compared with the page now: its history, where it keeps
  // that version; else the page.
  const noticeHref = (notice) =>
    notice.state ? '#/history' + notice.path + '?with=' + encodeURIComponent(notice.state) : '#/edit' + notice.path;

  // The notices of a page as banners above an editor, each with the way to the user's version and "OK", which
  // dismisses it; onSeen(notice) hears of that. Notices shown already stay as they are.
  function notices(el, list, onSeen) {
    const shown = new Set([...el.children].map((child) => child.dataset.notice));
    const wanted = new Set(list.map((notice) => notice.id));
    for (const child of [...el.children]) if (!wanted.has(child.dataset.notice)) child.remove();
    for (const notice of list) {
      if (shown.has(notice.id)) continue;
      const banner = h(
        'div',
        { class: 'banner warn', role: 'status', 'data-info': 'overwritten', 'data-notice': notice.id },
        h('span', {}, overwritten(notice), ' ', lostFields(notice)),
        h(
          'span',
          { class: 'row' },
          notice.state
            ? h('a', { class: 'btn small', href: noticeHref(notice) }, t('Compare with your version'))
            : null,
          h(
            'button',
            {
              type: 'button',
              class: 'btn small',
              'data-act': 'notice-seen',
              onclick: async () => {
                try {
                  await api.dismissNotices([notice.id]);
                } catch (e) {
                  return void C.ui.reportError(e, t('OK'));
                }
                banner.remove();
                el.hidden = !el.children.length;
                if (onSeen) onSeen(notice);
              },
            },
            t('OK'),
          ),
        ),
      );
      el.append(banner);
    }
    el.hidden = !el.children.length;
  }

  C.presence = { watch, show, changedBy, changes, overwritten, lostFields, noticeHref, notices, willBeTold };
})();
