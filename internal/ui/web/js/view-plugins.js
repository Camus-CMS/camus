// The plugins of the server (see package plugins and plugins_api.go): for the chosen site the actions of the plugins it
// uses that the user may start, emptying the cache of a CDN, say; for the administrators every plugin of the server,
// where it runs and how its sandbox holds it, whether it answers, the events that wait for it or that it did not take,
// to send again or to discard, and the rights it asks for, to grant or to withdraw one at a time (see rights.go). Which
// plugins a site uses, with what settings, its definition says (see view-sites.js, which takes the fields of the
// settings from here). In the editor of a page, a line shows what the plugins noted on the page (on a job board, with a
// link to the posting) and their actions for it (see C.pluginStrip). The views of a plugin, and their cards on the
// dashboard, plugin-views.js draws.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, currentSite, fmtDate, h, i18n, put, siteByName, state, t, tn, ui } = C;
  C.views = C.views || {};

  // A text of a plugin (a title, a label, a message) in the language of the UI, where the plugin translates it.
  const text = (plug, value) => i18n.themeText(plug.translations, value);

  // A field of a plugin, a setting of a site or a parameter of an action, as an input; value() is its text ("true" or
  // "false" for a box to tick).
  function pluginField(plug, field, given) {
    const value = given === undefined || given === null ? field.default || '' : given;
    const label = text(plug, field.label) + (field.required ? ' *' : '');
    const help = field.help ? h('p', { class: 'muted small' }, text(plug, field.help)) : null;
    const data = { 'data-plugin-field': field.name };
    if (field.type === 'boolean') {
      const box = h('input', { type: 'checkbox', ...data, checked: value === 'true' });
      return {
        el: [h('label', { class: 'check' }, box, ' ', label), help],
        value: () => (box.checked ? 'true' : 'false'),
      };
    }
    let input;
    if (field.type === 'select') {
      input = h(
        'select',
        { ...data, 'aria-label': label },
        field.required ? null : h('option', { value: '' }, '—'),
        (field.options || []).map((option) =>
          h('option', { value: option, selected: option === value }, text(plug, option)),
        ),
      );
    } else if (field.type === 'textarea') {
      input = h('textarea', { ...data, rows: 4, 'aria-label': label, spellcheck: 'false' }, value);
    } else {
      input = h('input', { type: 'text', ...data, value, 'aria-label': label, autocomplete: 'off' });
    }
    return { el: [h('label', { class: 'stack' }, label, input), help], value: () => input.value };
  }
  C.pluginField = pluginField;

  // Whether the user may start the action for the site (see mayRun in plugins_api.go): who works in the site, who
  // publishes it (the default), an administrator.
  function mayRun(action, site) {
    if (action.role === 'editor') return true;
    if (action.role === 'admin') return !!state.me.admin;
    return !!site.publishes;
  }

  // Whether the user may open the view of a plugin for the site: everybody who works in it, unless it names another
  // role (as plugin_views_api.go has it).
  function mayView(view, site) {
    if (view.role === 'publisher') return !!site.publishes;
    if (view.role === 'admin') return !!state.me.admin;
    return true;
  }

  // What the plugin answered, with the link it gives to read more.
  function done(plug, result) {
    const message = (result && result.message && text(plug, result.message)) || t('Done.');
    const link = result && /^https?:\/\//.test(result.link || '') ? result.link : '';
    ui.toast(
      link ? [message, ' ', h('a', { href: link, target: '_blank', rel: 'noopener' }, t('More'))] : message,
      'success',
      link ? 9000 : undefined,
    );
  }

  // What the plugins noted on a page changed, or may have (an action of the page ran): wherever the page is shown, its
  // line of the plugins and the channels of its form draw it anew (see onNotes).
  function notesChanged(siteName, resourcePath) {
    document.dispatchEvent(new CustomEvent('camus:notes', { detail: { site: siteName, path: resourcePath } }));
  }

  // redraw() whenever what the plugins noted on the page at resourcePath of the site changes, while el is shown.
  function onNotes(el, siteName, resourcePath, redraw) {
    const listener = (e) => {
      if (!el.isConnected) document.removeEventListener('camus:notes', listener);
      else if (e.detail.site === siteName && e.detail.path === resourcePath) redraw();
    };
    document.addEventListener('camus:notes', listener);
  }
  C.notesChanged = notesChanged;
  C.onNotes = onNotes;
  // for the views of the plugins (see plugin-views.js)
  C.pluginUI = { text, field: pluginField, mayRun, mayView, start };

  // What an action that failed says: one that goes by the note of the page, which no longer names it (it was shown
  // before the page changed there), in words of the UI.
  function failure(e) {
    return e instanceof api.ApiError && e.status === 409
      ? t('That no longer fits as the page stands there; it is shown as it stands now.')
      : e.message;
  }

  // Starts the action for the site (for the page at the resource path page, if one is named): with a dialog for its
  // parameters, where it has any, else after its question, where it asks one. values (from a button or a form of a view
  // of the plugin, see plugin-views.js) are what its fields hold: with a value for each required one, the action asks
  // only its question; the dialog shows them where it opens. button waits meanwhile; after hears that it was done. An
  // action of a page tells of the notes of the page, which it may have changed (see notesChanged).
  async function start(site, plug, action, { button, page, after, values } = {}) {
    const title = text(plug, action.label);
    const run = async (params) => {
      try {
        const result = await api.runPluginAction(site.name, plug.name, action.id, page ? { params, page } : { params });
        if (after) after();
        return result;
      } finally {
        if (page) notesChanged(site.name, page);
      }
    };
    const given = values || {};
    const filled = (action.params || []).every((field) => !field.required || String(given[field.name] || '').trim());
    if (!(action.params || []).length || (values && filled)) {
      if (action.confirm) {
        const ok = await ui.confirmDialog({
          title,
          message: text(plug, action.confirm),
          confirmLabel: t('Start'),
        });
        if (!ok) return;
      }
      await ui.busy(button, async () => {
        try {
          done(plug, await run({ ...given }));
        } catch (e) {
          if (e instanceof api.ApiError && e.status === 409) ui.toast(failure(e), 'info');
          else ui.reportError(e, title);
        }
      });
      return;
    }
    const fields = action.params.map((field) => [field, pluginField(plug, field, given[field.name])]);
    const msg = h('p', { class: 'banner error', role: 'alert', hidden: true });
    ui.modal({
      title,
      wide: true,
      content: [
        action.description ? h('p', {}, text(plug, action.description)) : null,
        fields.map(([, field]) => field.el),
        action.confirm ? h('p', { class: 'muted' }, text(plug, action.confirm)) : null,
        msg,
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close() },
        {
          label: t('Start'),
          kind: 'primary',
          onClick: async (close) => {
            msg.hidden = true;
            const params = {};
            for (const [field, input] of fields) {
              const value = input.value();
              if (field.required && !value.trim()) {
                msg.textContent = t('“{field}” is required.', { field: text(plug, field.label) });
                msg.hidden = false;
                return;
              }
              params[field.name] = value;
            }
            try {
              const result = await run(params);
              close();
              done(plug, result);
            } catch (e) {
              if (!(e instanceof api.ApiError)) throw e;
              msg.textContent = e.status === 403 ? t('You do not have permission for this.') : failure(e);
              msg.hidden = false;
            }
          },
        },
      ],
    });
  }

  // The line of the plugins in the editor of the page at resourcePath of the site: what each noted on the page (how it
  // stands there, its text, the link to it out there, and what to enter by hand where it has a sheet: see
  // C.channels.noteParts), and the actions for the page that fit (of those that go by the note, what it names). Hidden
  // while there is nothing to show; drawn anew whenever an action changes what a plugin noted (see onNotes).
  //   opts: title (of the page, for its sheet), propose: the fields of the page the values a plugin proposes go into
  //   (see C.channels.noteParts).
  function pluginStrip(siteName, resourcePath, opts = {}) {
    const el = h('div', { class: 'plugin-strip', 'data-info': 'plugins', hidden: true });
    const site = C.state.sites.find((s) => s.name === siteName);
    if (!state.me.plugins || !site || !site.plugins.length) return el;
    async function draw() {
      let found;
      try {
        found = await api.pagePlugins(site.name, resourcePath);
      } catch {
        return; // only a note
      }
      clear(el);
      for (const plug of found.plugins) {
        const note = plug.note;
        put(
          el,
          h(
            'span',
            { class: 'plugin-note', 'data-plugin': plug.name },
            C.icon('plugin'),
            h('strong', {}, text(plug, plug.title)),
            note
              ? [
                  ': ',
                  C.channels.noteParts(
                    plug,
                    note,
                    () => C.channels.sheet(site.name, plug, note, { path: resourcePath, title: opts.title }),
                    opts.propose,
                  ),
                ]
              : null,
            plug.actions.map((action) => {
              const button = h(
                'button',
                {
                  type: 'button',
                  class: 'btn small',
                  'data-action': action.id,
                  title: action.description ? text(plug, action.description) : null,
                  onclick: () => start(site, plug, action, { button, page: resourcePath }),
                },
                text(plug, action.label),
              );
              return button;
            }),
          ),
        );
      }
      el.hidden = !found.plugins.length;
    }
    draw();
    onNotes(el, site.name, resourcePath, draw);
    return el;
  }
  C.pluginStrip = pluginStrip;
  C.pluginStart = start; // the sheet of a channel starts the actions of its plugin (see channels.js)

  // A plugin the site uses: what it is, and the actions the user may start.
  function siteCard(site, plug) {
    const head = h(
      'header',
      { class: 'card-head' },
      h('h3', {}, text(plug, plug.title)),
      plug.version ? h('span', { class: 'muted small' }, plug.version) : null,
    );
    if (!plug.ready) {
      return h(
        'div',
        { class: 'card', 'data-plugin': plug.name },
        head,
        h('p', { class: 'muted' }, t('The plugin does not answer yet; its actions appear once it does.')),
      );
    }
    const actions = plug.actions.filter((a) => a.context === 'site' && mayRun(a, site));
    const views = (plug.views || []).filter((view) => mayView(view, site));
    return h(
      'div',
      { class: 'card', 'data-plugin': plug.name },
      head,
      plug.description ? h('p', {}, text(plug, plug.description)) : null,
      onPages(plug),
      atWork(plug),
      views.length
        ? h(
            'ul',
            { class: 'plugin-views' },
            views.map((view) =>
              h(
                'li',
                {},
                h(
                  'a',
                  { href: C.pluginViews.href(site.name, plug.name, view.name), 'data-view': view.name },
                  text(plug, view.label),
                ),
                view.description ? h('span', { class: 'muted small' }, text(plug, view.description)) : null,
              ),
            ),
          )
        : null,
      actions.length
        ? h(
            'ul',
            { class: 'plugin-actions' },
            actions.map((action) => {
              const button = h(
                'button',
                {
                  type: 'button',
                  class: 'btn',
                  'data-action': action.id,
                  onclick: () => start(site, plug, action, { button }),
                },
                text(plug, action.label),
              );
              return h(
                'li',
                {},
                button,
                action.description ? h('span', { class: 'muted small' }, text(plug, action.description)) : null,
              );
            }),
          )
        : views.length
          ? null
          : h('p', { class: 'muted small' }, nothingHere(plug, site)),
    );
  }

  // What a plugin shows on the pages and answers to visitors, made at the moment of the request: no part of a
  // release, which nobody approves and the audit server does not show. Nothing for a plugin with neither.
  function onPages(plug) {
    const functions = plug.functions || [];
    const routes = plug.routes || [];
    if (!functions.length && !routes.length) return null;
    const live = plug.live
      ? t('It runs on the live servers as well.')
      : t(
          'The live servers do not run it (live: true in the configuration of the server): there the pages show nothing in its place, and its addresses do not answer.',
        );
    return h(
      'div',
      { class: 'plugin-live', 'data-live': plug.live ? 'yes' : 'no' },
      functions.length
        ? h(
            'p',
            { class: 'small' },
            t('The templates can show what it answers: {functions}.', {
              functions: functions.map((f) => f.name).join(', '),
            }),
          )
        : null,
      routes.length
        ? h(
            'p',
            { class: 'small' },
            t('It answers visitors at {paths}.', {
              paths: routes.map((r) => '/-/plugins/' + plug.name + r.path).join(', '),
            }),
          )
        : null,
      h(
        'p',
        { class: 'muted small' },
        live,
        ' ',
        t(
          'What it gives is made at the moment of each request: it is not part of the release, nobody approves it, and the audit server does not show it.',
        ),
      ),
    );
  }

  // What a plugin does by itself: what it checks before pages go live, when it works without anybody starting it, and
  // what it keeps in Camus (see plugin.Check, plugin.Schedule, plugin.Store). Nothing for a plugin with none of it.
  function atWork(plug) {
    const checks = plug.checks || [];
    const schedules = plug.schedules || [];
    const collections = (plug.store && plug.store.collections) || [];
    if (!checks.length && !schedules.length && !collections.length) return null;
    return h(
      'div',
      { class: 'plugin-work' },
      checks.length
        ? [
            h('p', { class: 'small' }, t('Before pages go live, it checks:')),
            h(
              'ul',
              { class: 'small', 'data-info': 'checks' },
              checks.map((check) =>
                h(
                  'li',
                  { 'data-check': check.name },
                  h('strong', {}, text(plug, check.label)),
                  check.page_types && check.page_types.length
                    ? [' ', h('span', { class: 'muted' }, t('({types})', { types: check.page_types.join(', ') }))]
                    : null,
                  check.description ? [' – ', text(plug, check.description)] : null,
                ),
              ),
            ),
            h(
              'p',
              { class: 'muted small' },
              t(
                'What it finds that holds a page keeps the release from going live; the publish dialog shows the rest. While it does not answer, nothing it checks goes live.',
              ),
            ),
          ]
        : null,
      schedules.length
        ? [
            h('p', { class: 'small' }, t('It works on its own at these times:')),
            h(
              'ul',
              { class: 'small', 'data-info': 'schedules' },
              schedules.map((schedule) =>
                h(
                  'li',
                  { 'data-schedule': schedule.name },
                  schedule.description ? text(plug, schedule.description) : schedule.name,
                  ' ',
                  h('span', { class: 'muted' }, h('code', {}, schedule.cron), ' ', schedule.time_zone || 'UTC'),
                ),
              ),
            ),
          ]
        : null,
      collections.length
        ? h(
            'p',
            { class: 'small', 'data-info': 'store' },
            t('It keeps data of its own in Camus: {collections}.', {
              collections: collections.map((c) => (c.description ? text(plug, c.description) : c.name)).join(', '),
            }),
          )
        : null,
    );
  }

  // What a card without actions for the site says: where the actions for its pages are, if it has any the user may
  // start.
  function nothingHere(plug, site) {
    const forPages = plug.actions.some((a) => a.context === 'page' && mayRun(a, site));
    return forPages
      ? t('Its actions are in the editor of the pages it offers them for.')
      : t('The plugin offers you nothing to start for this site.');
  }

  // The status of a plugin for the administrators: whether it answers, why not.
  function statusChip(plug) {
    if (!plug.status) return null;
    if (plug.status.up && plug.ready) return h('span', { class: 'chip ok' }, t('answers'));
    return h(
      'span',
      { class: 'chip deleted', title: plug.status.error || '' },
      plug.status.checked ? t('does not answer') : t('starting'),
    );
  }

  // What the sandbox of a program holds (see internal/sandbox), and why it holds nothing on a system.
  const SANDBOX_HOLDS = {
    files: () => t('the files of the server'),
    processes: () => t('the other processes'),
    ports: () => t('the ports it listens at and connects to'),
    network: () => t('the network beyond the proxy'),
  };
  const SANDBOX_REASONS = {
    platform: () => t('Only Linux has the sandbox.'),
    kernel: () => t('The kernel has no Landlock (Linux 5.13 or newer), or the container refuses it.'),
    disabled: () => t('Landlock is not turned on in the kernel.'),
    refused: () => t('The container refuses the calls of Landlock.'),
  };

  // How the sandbox holds the program of a plugin the server starts, for the administrators: what it does not hold
  // here, and why it holds nothing. A plugin at an address has none: its own container holds it.
  function sandboxLine(plug) {
    const sandbox = plug.sandbox;
    if (!sandbox) return null;
    const holds = sandbox.holds.map((name) => (SANDBOX_HOLDS[name] || (() => name))()).join(', ');
    let chip;
    let note = null;
    if (sandbox.mode === 'off') {
      chip = h('span', { class: 'chip deleted' }, t('no sandbox'));
      note = t('turned off in the configuration');
    } else if (!sandbox.holds.length) {
      chip = h('span', { class: 'chip deleted' }, t('no sandbox'));
      note = (SANDBOX_REASONS[sandbox.reason] || (() => sandbox.reason))();
    } else if (sandbox.lacks.length) {
      chip = h('span', { class: 'chip modified', title: holds }, t('sandbox in part'));
      note = t('Not held here: {what}', {
        what: sandbox.lacks.map((name) => (SANDBOX_HOLDS[name] || (() => name))()).join(', '),
      });
    } else {
      chip = h('span', { class: 'chip ok', title: holds }, t('in a sandbox'));
    }
    const network = sandbox.network?.length
      ? h(
          'div',
          { class: 'muted small' },
          t('Reaches besides, as the configuration says: {hosts}', { hosts: sandbox.network.join(', ') }),
        )
      : null;
    return h('div', { 'data-info': 'sandbox' }, chip, note ? h('div', { class: 'muted small' }, note) : null, network);
  }

  // An event in the lists of the dialog: what it tells, of which release, since when, and why it failed.
  function eventItem(entry, failed, buttons) {
    const event = entry.event || {};
    return h(
      'li',
      { class: 'plugin-event', 'data-event': entry.id },
      h(
        'div',
        {},
        h('strong', {}, event.type || ''),
        ' ',
        h('code', { class: 'small' }, event.id || entry.id),
        event.subject ? [' – ', event.subject] : null,
      ),
      h(
        'div',
        { class: 'muted small' },
        failed
          ? t('Failed {time}', { time: fmtDate(entry.failed) })
          : new Date(entry.not_before) > new Date()
            ? t('Waits until {time}', { time: fmtDate(entry.not_before) })
            : t('Waits since {time}', { time: fmtDate(entry.since) }),
        entry.attempts ? ' · ' + tn(entry.attempts, '{n} attempt', '{n} attempts') : null,
      ),
      entry.error ? h('div', { class: 'error-msg small' }, entry.error) : null,
      buttons,
    );
  }

  // The events of a plugin: those that wait, the oldest first, and those it did not take, the newest first, each to
  // send again or to discard.
  async function eventsDialog(plug, changed) {
    const body = h('div', {});
    async function draw() {
      let events;
      try {
        events = await api.pluginEvents(plug.name);
      } catch (e) {
        ui.reportError(e, t('Events of {plugin}', { plugin: plug.title }));
        return;
      }
      const act = (entry, [label, kind, call, message]) =>
        h(
          'button',
          {
            type: 'button',
            class: ['btn', 'small', kind],
            onclick: async (e) => {
              await ui.busy(e.currentTarget, async () => {
                try {
                  await call(plug.name, entry.id);
                  ui.toast(message, 'success');
                } catch (err) {
                  ui.reportError(err, label);
                }
              });
              await draw();
              changed();
            },
          },
          label,
        );
      put(
        clear(body),
        h('h3', {}, t('Waiting'), ' ', h('span', { class: 'muted' }, String(events.waiting.length))),
        events.waiting.length
          ? h(
              'ul',
              { class: 'plugin-events' },
              events.waiting.map((entry) => eventItem(entry, false)),
            )
          : h('p', { class: 'muted' }, t('Nothing waits for the plugin.')),
        h('h3', {}, t('Not taken'), ' ', h('span', { class: 'muted' }, String(events.failed.length))),
        events.failed.length
          ? [
              h(
                'p',
                { class: 'muted small' },
                t(
                  'The plugin refused these events, or did not take them for a day. Sent again, an event goes to the end of those that wait.',
                ),
              ),
              h(
                'ul',
                { class: 'plugin-events' },
                events.failed.map((entry) =>
                  eventItem(
                    entry,
                    true,
                    h(
                      'div',
                      { class: 'actions' },
                      act(entry, [t('Send again'), 'primary', api.retryPluginEvent, t('The event waits again.')]),
                      act(entry, [t('Discard'), 'danger', api.discardPluginEvent, t('The event was discarded.')]),
                    ),
                  ),
                ),
              ),
            ]
          : h('p', { class: 'muted' }, t('The plugin took every event.')),
      );
    }
    await draw();
    ui.modal({
      title: t('Events of {plugin}', { plugin: text(plug, plug.title) }),
      wide: true,
      content: body,
      actions: [{ label: t('Close'), kind: 'primary', onClick: (close) => close() }],
    });
  }

  // Who the actions of a plugin are for (the scope of the right "actions"), in words of the UI.
  function roleNames(scope) {
    const names = { editor: t('editors'), publisher: t('publishers'), admin: t('administrators') };
    return scope.map((role) => names[role] || role).join(', ');
  }

  // What a right of a plugin is called (see plugin.RightNames).
  function rightLabel(name) {
    const labels = {
      release: t('Hear what went live'),
      pages: t('Hear of the pages'),
      checks: t('Check pages before they go live'),
      forms: t('Take the entries of forms'),
      comments: t('Hear of the comments of the visitors'),
      channel: t('Be a channel'),
      actions: t('Offer actions'),
      views: t('Show views'),
      functions: t('Give the templates values'),
      routes: t('Answer visitors'),
      schedules: t('Work at times'),
      store: t('Keep data in Camus'),
      network: t('Reach hosts on the internet'),
    };
    return labels[name] || name;
  }

  // The hosts of the right "network", in words of the UI.
  function hostNames(scope) {
    return scope.map((host) => (host === '*' ? t('all hosts') : host)).join(', ');
  }

  // What a right lets the plugin do, with what of it the scope covers: the types of the pages, the roles the actions
  // are for, what a channel does besides.
  function rightText(plug, name, scope) {
    switch (name) {
      case 'release':
        return t('After every release, the addresses that changed in the sites that use it, and the cache tags.');
      case 'pages':
        return scope.length
          ? t(
              'The pages of the types {types} that everybody may see, as visitors see them, when they are published, change or are withdrawn.',
              { types: scope.join(', ') },
            )
          : t(
              'The pages of every type that everybody may see, as visitors see them, when they are published, change or are withdrawn.',
            );
      case 'checks':
        return scope.length
          ? t(
              'The pages of the types {types} that everybody may see, as they would go live, before every release that adds or changes them. What it finds can keep the release from going live, and so can the plugin when it does not answer.',
              { types: scope.join(', ') },
            )
          : t(
              'The pages of every type that everybody may see, as they would go live, before every release that adds or changes them. What it finds can keep the release from going live, and so can the plugin when it does not answer.',
            );
      case 'forms':
        return t('What visitors enter in the forms whose editors hand the entries to the plugins: personal data.');
      case 'comments':
        return t(
          'The comments the visitors of the sites that use it write, under their names, and what becomes of them: personal data. It may refuse a new comment as spam.',
        );
      case 'channel':
        return [
          t('The editors send it pages, of which it hears with the values they set.'),
          scope.includes('feed') ? t('The live servers serve those pages for it to fetch.') : null,
          scope.includes('availability') ? t('The pages sent to it show how it stands with their tickets.') : null,
        ]
          .filter(Boolean)
          .join(' ');
      case 'actions':
        return t('Buttons in the editorial UI for {roles}; it hears who starts them.', { roles: roleNames(scope) });
      case 'views':
        return t(
          'Pages of its own in the editorial UI and cards on the dashboard for {roles}; it hears who opens them.',
          {
            roles: roleNames(scope),
          },
        );
      case 'functions':
        return t('The pages show what its functions answer, made at each request.');
      case 'routes':
        return t('It answers visitors at the addresses below /-/plugins/{plugin}/ of the sites that use it.', {
          plugin: plug.name,
        });
      case 'schedules':
        return t(
          'It hears of the times of its schedules, with the sites that use it and their settings, and works without anybody starting it.',
        );
      case 'store':
        return t(
          'It keeps documents of its own in the storage of the plugins, at most 16 MiB a collection, which it reads and writes through the API of Camus.',
        );
      case 'network':
        return scope.length
          ? t(
              'It reaches {hosts} on the internet, through the proxy of Camus. In its sandbox it reaches nothing else.',
              { hosts: hostNames(scope) },
            )
          : t(
              'It reaches every host it asks for on the internet, through the proxy of Camus. In its sandbox it reaches nothing else.',
            );
    }
    return '';
  }

  // A right of a plugin in the dialog of its rights: what it lets the plugin do, as the plugin asks for it now, whether
  // and by whom it was granted, and the button to grant or to withdraw it.
  function rightItem(plug, right, act) {
    const granted = right.granted;
    const scope = (right.asked || granted).scope || [];
    let chip;
    if (right.configured) chip = h('span', { class: 'chip ok' }, t('granted in the configuration'));
    else if (!granted) chip = h('span', { class: 'chip deleted' }, t('not granted'));
    else if (!right.asked) chip = h('span', { class: 'chip ok' }, t('granted, not asked for now'));
    else if (right.covered) chip = h('span', { class: 'chip ok' }, t('granted'));
    else chip = h('span', { class: 'chip modified' }, t('granted in part'));
    return h(
      'li',
      { class: 'plugin-event', 'data-right': right.name },
      h('div', {}, h('strong', {}, rightLabel(right.name)), ' ', chip),
      h('div', { class: 'small' }, rightText(plug, right.name, scope)),
      granted && !right.covered && right.asked
        ? h(
            'div',
            { class: 'muted small' },
            t('Granted so far: {what}', { what: rightText(plug, right.name, granted.scope || []) }),
          )
        : null,
      granted && granted.by
        ? h(
            'div',
            { class: 'muted small' },
            t('Granted by {user} on {time}, version {version}', {
              user: granted.by,
              time: fmtDate(granted.at),
              version: granted.version || '—',
            }),
          )
        : null,
      h(
        'div',
        { class: 'actions' },
        right.asked && !right.covered
          ? act(right.name, {
              label: t('Grant'),
              kind: 'primary',
              call: api.grantPluginRight,
              message: t('The right is granted.'),
            })
          : null,
        granted && !right.configured
          ? act(right.name, {
              label: t('Take away'),
              kind: 'danger',
              call: api.withdrawPluginRight,
              message: t('The right is withdrawn.'),
            })
          : null,
      ),
    );
  }

  // The rights a plugin asks for and has, each to grant or to withdraw; changed() hears of every change.
  function rightsDialog(plug, changed) {
    const body = h('div', {});
    let rights = plug.rights || [];
    const act = (name, { label, kind, call, message }) =>
      h(
        'button',
        {
          type: 'button',
          class: ['btn', 'small', kind],
          onclick: async (e) => {
            await ui.busy(e.currentTarget, async () => {
              try {
                rights = (await call(plug.name, name)).rights;
                ui.toast(message, 'success');
              } catch (err) {
                ui.reportError(err, label);
              }
            });
            draw();
            changed();
          },
        },
        label,
      );
    const grantAll = async (button) => {
      await ui.busy(button, async () => {
        try {
          for (const right of rights.filter((r) => r.asked && !r.covered)) {
            rights = (await api.grantPluginRight(plug.name, right.name)).rights;
          }
          ui.toast(t('Every right it asks for is granted.'), 'success');
        } catch (err) {
          ui.reportError(err, t('Grant all'));
        }
      });
      draw();
      changed();
    };
    function draw() {
      const missing = rights.filter((r) => !r.covered);
      put(
        clear(body),
        h(
          'p',
          { class: 'muted small' },
          t(
            'Camus hands the plugin only what you grant it here, and shows only that of it. Where an updated plugin asks for more, it keeps what it has until you grant the rest. The live servers follow within seconds.',
          ),
        ),
        rights.length
          ? h(
              'ul',
              { class: 'plugin-events' },
              rights.map((right) => rightItem(plug, right, act)),
            )
          : h('p', { class: 'muted' }, t('The plugin asks for no right.')),
        missing.length > 1
          ? h(
              'button',
              {
                type: 'button',
                class: 'btn primary',
                'data-act': 'grant-all',
                onclick: (e) => grantAll(e.currentTarget),
              },
              t('Grant all'),
            )
          : null,
      );
    }
    draw();
    ui.modal({
      title: t('Rights of {plugin}', { plugin: text(plug, plug.title) }),
      wide: true,
      content: body,
      actions: [{ label: t('Close'), kind: 'primary', onClick: (close) => close() }],
    });
  }

  // The button that opens the rights of a plugin: how many of those it asks for are not granted.
  function rightsButton(plug, changed) {
    if (!plug.ready) return h('span', { class: 'muted' }, '—');
    const rights = plug.rights || [];
    const missing = rights.filter((r) => !r.covered).length;
    return h(
      'button',
      {
        type: 'button',
        class: ['btn', 'small', missing && 'danger'],
        'data-act': 'rights',
        onclick: () => rightsDialog(plug, changed),
      },
      missing
        ? tn(missing, '{n} not granted', '{n} not granted')
        : t('{n} granted', { n: rights.filter((r) => r.granted).length }),
    );
  }

  // Who uses a plugin: the sites that name it, and the AI assistance where it answers for it, with the model it names.
  function usedBy(plug) {
    const sites = plug.sites.length ? h('div', {}, plug.sites.join(', ')) : null;
    if (!plug.ai) return sites || h('span', { class: 'muted' }, t('no site'));
    const model = plug.ai.model
      ? h('div', { class: 'muted small' }, t('Model: {model}', { model: plug.ai.model }))
      : null;
    return [h('div', { 'data-info': 'ai' }, t('the AI assistance'), model), sites];
  }

  // Every plugin of the server, for the administrators.
  function serverCard(plugins, changed) {
    return h(
      'div',
      { class: 'card', 'data-card': 'server-plugins' },
      h('header', { class: 'card-head' }, h('h3', {}, t('Plugins of the server'))),
      h(
        'p',
        { class: 'muted small' },
        t(
          'The configuration of the server names them (plugins); a site uses one where its definition names it, with its settings (Sites).',
        ),
      ),
      h(
        'table',
        { class: 'table' },
        h(
          'thead',
          {},
          h(
            'tr',
            {},
            [t('Plugin'), t('Runs'), t('Status'), t('Used by'), t('Rights'), t('Events')].map((label) =>
              h('th', {}, label),
            ),
          ),
        ),
        h(
          'tbody',
          {},
          plugins.map((plug) =>
            h(
              'tr',
              { 'data-plugin': plug.name },
              h(
                'td',
                {},
                h('strong', {}, text(plug, plug.title)),
                h('div', { class: 'muted small' }, plug.name, plug.version ? ' · ' + plug.version : ''),
              ),
              h(
                'td',
                {},
                h('div', {}, plug.runs === 'exec' ? t('started by the server') : t('at an address')),
                h('code', { class: 'small' }, plug.where),
                plug.live ? h('div', { class: 'muted small' }, t('also on the live servers')) : null,
                sandboxLine(plug),
              ),
              h('td', {}, statusChip(plug)),
              h('td', {}, usedBy(plug)),
              h('td', {}, rightsButton(plug, changed)),
              h(
                'td',
                {},
                h(
                  'button',
                  {
                    type: 'button',
                    class: ['btn', 'small', plug.failed && 'danger'],
                    'data-act': 'events',
                    onclick: () => eventsDialog(plug, changed),
                  },
                  t('{waiting} waiting, {failed} not taken', { waiting: plug.waiting, failed: plug.failed }),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  async function pluginsView(root, params) {
    const site = siteByName(params.site) || currentSite();
    if (site && params.plugin) {
      await C.pluginViews.page(root, site, params);
      return;
    }
    const content = h('div', {});
    root.append(h('div', { class: 'page-head' }, h('h1', {}, t('Plugins'))), content);
    async function draw() {
      let plugins;
      try {
        plugins = (await api.plugins()).plugins;
      } catch (e) {
        ui.reportError(e, t('Loading the plugins'));
        return;
      }
      const used = site ? plugins.filter((p) => site.plugins.includes(p.name)) : [];
      put(
        clear(content),
        site
          ? h(
              'section',
              { class: 'site-plugins' },
              h('h2', {}, t('For “{site}”', { site: site.title || site.name })),
              used.length
                ? used.map((plug) => siteCard(site, plug))
                : h('p', { class: 'muted' }, t('The site uses no plugin.')),
              used.some((plug) => plug.channel) ? C.channels.overview(site) : null,
            )
          : null,
        state.me.admin ? serverCard(plugins, draw) : null,
      );
    }
    await draw();
  }

  C.views.plugins = pluginsView;
})();
