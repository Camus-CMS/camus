// Direct editing: who else works on the page, as the form of the editorial UI shows it (js/presence.js; on the server
// presence_api.go). The editor tells the server now and then that the page is open here, and whether it holds changes;
// the bar names who else has the page open or is changing it. When somebody saves the page meanwhile, a page without
// changes here loads again as saved, at the same place; one with changes keeps them, and saving asks whether to merge.
// When somebody saved the page over changes of this user, the bar says so until the user has seen it (overwritten.go).
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const {
    bar,
    changedBy,
    comparing,
    dialog,
    dirtyFields,
    getVersion,
    h,
    hasDraft,
    icon,
    info,
    keepPlace,
    LANG,
    post,
    refreshBar,
    t,
    toUI,
    toast,
    uiDialogOpen,
  } = E;

  // What a page that loaded again as saved says once it is there (it cannot say it before it goes).
  const NOTICE_KEY = 'camus.inline.saved';

  const url = (params) =>
    '/_camus/api/presence' +
    info.path.split('/').map(encodeURIComponent).join('/') +
    '?' +
    new URLSearchParams(params).toString();

  // Starts the heartbeat, once the bar is there. The saved page beside a draft is only there to look at: it says
  // nothing.
  function watchPresence() {
    if (comparing || !info.path) return;
    try {
      const notice = sessionStorage.getItem(NOTICE_KEY);
      sessionStorage.removeItem(NOTICE_KEY);
      if (notice) toast(notice + ' ' + t('You see the page as saved now.'));
    } catch {
      /* storage may be blocked */
    }
    const name =
      window.crypto && crypto.randomUUID ? crypto.randomUUID() : String(Math.random()).slice(2) + String(Date.now());
    const people = h('span', { class: 'camus-people', hidden: true });
    bar.status.after(people);
    let notices = []; // that somebody saved the page over changes of this user, the newest first
    const told = h(
      'button',
      { type: 'button', class: 'camus-told', 'data-act': 'overwritten', hidden: true, onclick: () => showNotices() },
      icon('warning'),
      t('Saved over your changes'),
    );
    people.after(told);
    let every = 15000;
    let timer = null;
    let heardOf = null; // the version of the page the editor last heard was saved meanwhile

    async function beat() {
      clearTimeout(timer);
      if (framing) return;
      const params = { window: name, version: getVersion() || '' };
      if (hasDraft() || dirtyFields().length) params.changing = 1;
      try {
        const res = await fetch(url(params), { credentials: 'same-origin' });
        if (res.ok) heard(await res.json());
      } catch {
        /* no connection: the next heartbeat tries again */
      }
      timer = setTimeout(beat, every);
    }

    function heard(answer) {
      if (answer.every > 0) every = answer.every * 1000;
      show(answer.others || [], answer.elsewhere);
      notices = answer.notices || [];
      told.hidden = !notices.length;
      if (answer.gone || !answer.behind || answer.version === heardOf) return;
      if (uiDialogOpen()) return; // the page stays while it is being published: the next heartbeat looks again
      const changes = hasDraft() || dirtyFields().length > 0;
      // somebody is typing or choosing here, though nothing changed yet: the next heartbeat looks again
      const active = document.activeElement;
      if (
        !changes &&
        ((active && active.closest && active.closest('[data-camus-field]')) || document.querySelector('.camus-overlay'))
      )
        return;
      heardOf = answer.version;
      if (!changes) {
        try {
          sessionStorage.setItem(NOTICE_KEY, changedBy(answer.by, false));
        } catch {
          /* it loads all the same */
        }
        keepPlace();
        location.reload();
        return;
      }
      info.stale = true;
      refreshBar();
      toast(changedBy(answer.by, false) + ' ' + t('Your changes stay: saving asks whether to merge them with theirs.'));
    }

    // Who else has the page open: the first one by name, the others counted (the title names them all).
    function show(others, elsewhere) {
      const lines = others.map((person) =>
        person.changing
          ? t('{name} is changing this page', { name: person.name || person.user })
          : t('{name} has this page open', { name: person.name || person.user }),
      );
      if (elsewhere) lines.push(t('You have this page open in another window too'));
      people.hidden = !lines.length;
      people.title = lines.join('\n');
      people.dataset.users = others.map((person) => person.user).join(' ');
      people.textContent = '';
      if (!lines.length) return;
      people.append(
        icon(others.some((person) => person.changing) ? 'edit' : 'people'),
        lines.length === 1 ? lines[0] : t('{first} (+{n})', { first: lines[0], n: lines.length - 1 }),
      );
    }

    // What the newest notice says, as the form of the editorial UI says it (js/presence.js): who saved over the user's
    // changes, or merged them keeping the other version, and what of them is lost; the way to the user's version in the
    // history of the page, and "OK", which says the notices were seen.
    function showNotices() {
      const notice = notices[0];
      if (!notice) return;
      const at = new Date(notice.at);
      const values = {
        name: notice.by_name || notice.by,
        date: isNaN(at) ? '' : at.toLocaleString(LANG, { dateStyle: 'medium', timeStyle: 'short' }),
      };
      let text = notice.merged
        ? t(
            '{name} merged this page with your changes and kept the other version where you both changed a field ({date}).',
            values,
          )
        : t('{name} saved this page without having seen your changes ({date}).', values);
      if (notice.fields && notice.fields.length)
        text +=
          ' ' +
          t('Of your changes, these are lost: {fields}.', {
            fields: notice.fields.map((field) => field.field || field.path).join(', '),
          });
      const seen = notices.map((one) => one.id);
      dialog(
        t('Saved over your changes'),
        text,
        [
          { label: t('Later') },
          notice.state
            ? {
                label: t('Compare with your version'),
                run: () => toUI('/_camus/ui/#/history' + info.path + '?with=' + encodeURIComponent(notice.state)),
              }
            : null,
          {
            label: t('OK'),
            primary: true,
            run: async () => {
              const res = await post('/_camus/api/notices/dismiss', { ids: seen }).catch(() => null);
              if (!res || !res.ok) return void toast(t('No connection to the server.'), true);
              notices = notices.filter((one) => !seen.includes(one.id));
              told.hidden = !notices.length;
            },
          },
        ].filter(Boolean),
      );
    }

    // closing the window or going to another page: the others learn at once that the editor is gone
    const gone = () => fetch(url({ window: name, leave: 1 }), { credentials: 'same-origin', keepalive: true });
    window.addEventListener('pagehide', () => gone().catch(() => {}));
    // The device view shows the page in a frame over this one (inline/devices.js): the editor in the frame has the page
    // open now, and this one says nothing until it is closed (that loads the page again). It does not load again when
    // somebody saves the page meanwhile, which would close the frame.
    let framing = false;
    document.addEventListener('camus:device', () => {
      framing = true;
      clearTimeout(timer);
      gone().catch(() => {});
    });
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible') beat();
    });
    beat();
  }

  Object.assign(E, { watchPresence });
})();
