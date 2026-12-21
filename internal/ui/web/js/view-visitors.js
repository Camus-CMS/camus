// The visitors of a site (publishers, where visitors.dir is set): accounts for the live site, by invitation or, where
// the site takes registrations, registered by the visitors themselves. A visitor gets an e-mail with a link, chooses a
// password on the site and signs in there; the roles open the pages whose access names them. Where the site asks for
// approval, a registration waits here, first in the list, until a publisher approves it, with roles, or rejects it.
// Visitors never get the roles of the editorial server. Below, the e-mail subscriptions of the overviews of the site:
// how many subscribed, the e-mails of new entries that went to them, and the subscribers, whom a publisher may remove.
// Last, the entries of the form pages of the site: what visitors sent, to read, download as CSV and delete.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, currentSite, fmtBytes, fmtDate, h, put, siteByName, t, ui } = C;
  C.views = C.views || {};

  // Role picker: a checkbox for each role the access settings of the site name (and each the visitor has besides),
  // further ones as text, for pages that are to ask for them later.
  function roleEditor(known, current) {
    const set = new Set(current);
    const boxes = [...new Set([...known, ...current])]
      .sort()
      .map((role) =>
        h(
          'label',
          { class: 'check role-option' },
          h('input', { type: 'checkbox', checked: set.has(role), 'data-role': role }),
          ' ',
          h('strong', {}, role),
          known.includes(role) ? null : h('span', { class: 'muted small' }, ' – ', t('no page asks for it')),
        ),
      );
    const extra = h('input', {
      type: 'text',
      'data-field': 'more-roles',
      placeholder: t('more roles, separated by commas'),
      'aria-label': t('More roles'),
    });
    return {
      el: h(
        'div',
        { class: 'roles' },
        boxes.length ? boxes : h('p', { class: 'muted small' }, t('No page of the site asks for a role yet.')),
        h('label', { class: 'stack' }, t('More roles'), extra),
      ),
      value: () => [
        ...boxes
          .map((b) => b.querySelector('input'))
          .filter((i) => i.checked)
          .map((i) => i.dataset.role),
        ...extra.value
          .split(',')
          .map((x) => x.trim())
          .filter(Boolean),
      ],
    };
  }

  const rolesHint = () =>
    h(
      'p',
      { class: 'muted small' },
      t(
        'A visitor sees what is open to everybody, what is open to everybody signed in (authenticated), and the pages whose access names one of the visitor’s roles.',
      ),
    );

  function status(visitor) {
    switch (visitor.state) {
      case 'disabled':
        return h('span', { class: 'chip deleted' }, t('locked'));
      case 'invited':
        return h('span', { class: 'chip modified', title: t('The invitation is not taken up yet') }, t('invited'));
      case 'pending':
        return h('span', { class: 'chip draft', title: t('Registered, waits for approval') }, t('waits'));
      default:
        return h('span', { class: 'chip ok' }, t('active'));
    }
  }

  async function visitorsView(root, params) {
    // the site asked for, else the current one, else the first one the user publishes (see site.Site.Publishes)
    const here = currentSite();
    const site =
      siteByName(params.site) || (here && here.publishes ? here : C.state.sites.find((s) => s.publishes) || here);
    if (!site) {
      root.append(h('div', { class: 'empty' }, h('p', {}, t('There is no site yet.'))));
      return;
    }
    const content = h('div', {});
    const subscriptions = h('section', { class: 'subscriptions' });
    const forms = h('section', { class: 'forms' });
    root.append(
      h(
        'div',
        { class: 'page-head' },
        h('h1', {}, t('Visitors of “{site}”', { site: site.name })),
        h(
          'button',
          { type: 'button', class: 'btn primary', 'data-act': 'invite', onclick: () => inviteDialog() },
          t('Invite'),
        ),
      ),
      h('p', { class: 'muted' }, t('Visitors sign in on the live site and see the pages their roles open.')),
      content,
      subscriptions,
      forms,
    );
    let known = []; // the roles the access settings of the site name

    function inviteDialog() {
      const email = h('input', { type: 'email', autocomplete: 'off', 'data-field': 'email' });
      const name = h('input', { type: 'text', autocomplete: 'off', 'data-field': 'name' });
      const roles = roleEditor(known, []);
      const msg = h('p', { class: 'banner error', role: 'alert', hidden: true });
      ui.modal({
        title: t('Invite a visitor'),
        wide: true,
        content: [
          h('label', { class: 'stack' }, t('E-mail address'), email),
          h('label', { class: 'stack' }, t('Name (optional)'), name),
          h('strong', {}, t('Roles')),
          roles.el,
          rolesHint(),
          msg,
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: t('Send invitation'),
            kind: 'primary',
            onClick: async (close) => {
              msg.hidden = true;
              try {
                const visitor = await api.inviteVisitor(site.name, {
                  email: email.value,
                  name: name.value,
                  roles: roles.value(),
                });
                close();
                ui.toast(t('An invitation went to {email}.', { email: visitor.email }), 'success');
                draw();
              } catch (e) {
                if (!(e instanceof api.ApiError)) throw e;
                msg.textContent = e.message;
                msg.hidden = false;
              }
            },
          },
        ],
      });
      email.focus();
    }

    function approveDialog(visitor) {
      const roles = roleEditor(known, visitor.roles);
      const msg = h('p', { class: 'banner error', role: 'alert', hidden: true });
      ui.modal({
        title: t('Approve “{email}”', { email: visitor.email }),
        wide: true,
        content: [
          h(
            'p',
            {},
            t('{email} registered on {date}. Once approved, the visitor can sign in and gets an e-mail saying so.', {
              email: visitor.name ? visitor.name + ' <' + visitor.email + '>' : visitor.email,
              date: fmtDate(visitor.created_at),
            }),
          ),
          h('strong', {}, t('Roles')),
          roles.el,
          rolesHint(),
          msg,
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: t('Approve'),
            kind: 'primary',
            onClick: async (close) => {
              msg.hidden = true;
              try {
                await api.approveVisitor(site.name, visitor.id, { roles: roles.value() });
                close();
                ui.toast(t('Approved. {email} can sign in now.', { email: visitor.email }), 'success');
                draw();
              } catch (e) {
                if (!(e instanceof api.ApiError)) throw e;
                msg.textContent = e.message;
                msg.hidden = false;
              }
            },
          },
        ],
      });
    }

    async function remove(visitor, pending) {
      const confirmed = await ui.confirmDialog({
        title: pending ? t('Reject registration') : t('Delete visitor'),
        message: pending
          ? t('The registration of “{email}” will be deleted; the visitor is not told.', { email: visitor.email })
          : t('The account of “{email}” will be deleted for good.', { email: visitor.email }),
        confirmLabel: pending ? t('Reject') : t('Delete'),
        danger: true,
      });
      if (confirmed) act(() => api.deleteVisitor(site.name, visitor.id), pending ? t('Rejected.') : t('Deleted.'));
    }

    function editDialog(visitor) {
      const name = h('input', { type: 'text', value: visitor.name || '', 'data-field': 'name' });
      const roles = roleEditor(known, visitor.roles);
      const msg = h('p', { class: 'banner error', role: 'alert', hidden: true });
      ui.modal({
        title: t('Edit visitor “{email}”', { email: visitor.email }),
        wide: true,
        content: [
          h('label', { class: 'stack' }, t('Name'), name),
          h('strong', {}, t('Roles')),
          roles.el,
          rolesHint(),
          h(
            'p',
            { class: 'muted small' },
            t('Changes reach the live site within a few seconds, running sessions too.'),
          ),
          msg,
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: t('Save'),
            kind: 'primary',
            onClick: async (close) => {
              try {
                await api.updateVisitor(site.name, visitor.id, { name: name.value, roles: roles.value() });
                close();
                ui.toast(t('Saved.'), 'success');
                draw();
              } catch (e) {
                if (!(e instanceof api.ApiError)) throw e;
                msg.textContent = e.message;
                msg.hidden = false;
              }
            },
          },
        ],
      });
    }

    // How the visitor signs in, for a publisher who helps them in: a passkey whose device is lost, or the person at a
    // service connected by mistake, goes; every session of the account ends with it. The last way may go too: the
    // account then waits for a new invitation (or a link by e-mail from the form to sign in).
    function signInDialog(visitor) {
      const list = h('ul', { class: 'passkeys', 'data-ways': '' });
      let changed = false;
      const dialog = ui.modal({
        title: t('How “{email}” signs in', { email: visitor.email }),
        wide: true,
        content: [
          list,
          h(
            'p',
            { class: 'muted small' },
            t(
              'Taking a way away ends every session of the visitor, who then signs in another way. With no way left, the visitor needs a new invitation, or signs in with a link by e-mail.',
            ),
          ),
        ],
        actions: [{ label: t('Close'), onClick: (close) => close() }],
      });
      dialog.closed.then(() => changed && draw());

      async function take(current, question, call, ok) {
        const ways = (current.password ? 1 : 0) + (current.links ? 1 : 0);
        const last = ways + current.passkeys.length + current.sign_in.length === 1;
        const confirmed = await ui.confirmDialog({
          title: question.title,
          message: question.message,
          content: last
            ? h(
                'p',
                { class: 'banner warn' },
                t('It is the only way the visitor signs in: afterwards a new invitation lets them choose one.'),
              )
            : null,
          confirmLabel: question.label,
          danger: true,
        });
        if (!confirmed) return;
        try {
          fill(await call());
          changed = true;
          ui.toast(ok, 'success');
        } catch (e) {
          if (!(e instanceof api.ApiError)) throw e;
          ui.toast(e.message, 'error');
        }
      }

      function fill(current) {
        const line = (attrs, title, note, button) =>
          h('li', attrs, h('div', {}, title, h('div', { class: 'muted small' }, note)), button);
        put(
          clear(list),
          current.password
            ? line(
                { 'data-way': 'password' },
                h('strong', {}, t('Password')),
                t('A forgotten password is set anew with “Forgot your password?” on the site.'),
              )
            : null,
          current.links
            ? line(
                { 'data-way': 'links' },
                h('strong', {}, t('Links by e-mail')),
                t('A link to the address signs the visitor in.'),
              )
            : null,
          current.passkeys.map((key) =>
            line(
              { 'data-passkey': key.id },
              [
                h('strong', {}, key.name),
                ' ',
                h(
                  'span',
                  {
                    class: 'chip',
                    title: key.synced
                      ? t('A password manager or the phone copies it to the other devices of the visitor.')
                      : t('It never leaves its device.'),
                  },
                  key.synced ? t('Synced') : t('On one device'),
                ),
              ],
              key.last_used
                ? t('Added on {date}, last used on {used}.', {
                    date: fmtDate(key.created),
                    used: fmtDate(key.last_used),
                  })
                : t('Added on {date}, not used yet.', { date: fmtDate(key.created) }),
              h(
                'button',
                {
                  type: 'button',
                  class: 'btn small danger-text',
                  onclick: () =>
                    take(
                      current,
                      {
                        title: t('Remove passkey “{name}”', { name: key.name }),
                        message: t(
                          '{email} no longer signs in with this passkey, and every session of the account ends.',
                          { email: current.email },
                        ),
                        label: t('Remove'),
                      },
                      () => api.takeVisitorPasskey(site.name, current.id, key.id),
                      t('Removed. Running sessions end within a few seconds.'),
                    ),
                },
                t('Remove'),
              ),
            ),
          ),
          current.sign_in.map((service) =>
            line(
              { 'data-service': service.provider },
              h('strong', {}, service.title),
              t('Connected on {date}.', { date: fmtDate(service.since) }),
              h(
                'button',
                {
                  type: 'button',
                  class: 'btn small danger-text',
                  onclick: () =>
                    take(
                      current,
                      {
                        title: t('Disconnect {service}', { service: service.title }),
                        message: t(
                          '{email} no longer signs in with {service}, and every session of the account ends.',
                          { email: current.email, service: service.title },
                        ),
                        label: t('Disconnect'),
                      },
                      () => api.takeVisitorService(site.name, current.id, service.provider),
                      t('Disconnected. Running sessions end within a few seconds.'),
                    ),
                },
                t('Disconnect'),
              ),
            ),
          ),
        );
        if (!list.children.length) {
          list.append(
            h(
              'li',
              { class: 'muted', 'data-way': 'none' },
              t('No way to sign in is left: a new invitation lets the visitor choose one.'),
            ),
          );
        }
      }
      fill(visitor);
    }

    async function act(fn, ok) {
      try {
        await fn();
        ui.toast(ok, 'success');
        draw();
      } catch (e) {
        if (!(e instanceof api.ApiError)) throw e;
        ui.toast(e.message, 'error');
      }
    }

    function row(visitor) {
      const locked = visitor.state === 'disabled';
      const pending = visitor.state === 'pending';
      return h(
        'tr',
        { 'data-visitor': visitor.email, class: [locked && 'dim'] },
        h(
          'td',
          {},
          h('strong', {}, visitor.name || visitor.email),
          visitor.name ? h('div', { class: 'muted small' }, visitor.email) : null,
          h(
            'div',
            { class: 'muted small' },
            visitor.invited_by
              ? t('invited by {user} on {date}', { user: visitor.invited_by, date: fmtDate(visitor.created_at) })
              : t('registered on {date}', { date: fmtDate(visitor.created_at) }),
          ),
          // the links by e-mail and the passkeys the visitor signs in with, and the services, besides (or instead
          // of) a password
          visitor.links
            ? h('div', { class: 'muted small', 'data-links': '' }, t('signs in with links by e-mail'))
            : null,
          visitor.passkeys.length
            ? h(
                'div',
                { class: 'muted small', 'data-passkeys': visitor.passkeys.length },
                visitor.passkeys.length === 1
                  ? t('signs in with a passkey')
                  : t('signs in with {count} passkeys', { count: visitor.passkeys.length }),
              )
            : null,
          visitor.sign_in.length
            ? h(
                'div',
                { class: 'muted small', 'data-sign-in': visitor.sign_in.map((s) => s.provider).join(' ') },
                visitor.password
                  ? t('also signs in with {services}', { services: visitor.sign_in.map((s) => s.title).join(', ') })
                  : t('signs in with {services}, without a password', {
                      services: visitor.sign_in.map((s) => s.title).join(', '),
                    }),
              )
            : null,
        ),
        h(
          'td',
          {},
          visitor.roles.length
            ? visitor.roles.map((r) => h('span', { class: 'chip' }, r))
            : h('span', { class: 'muted' }, t('none')),
        ),
        h('td', {}, status(visitor)),
        h('td', { class: 'muted small' }, visitor.last_login ? fmtDate(visitor.last_login) : t('never')),
        pending
          ? h(
              'td',
              { class: 'actions' },
              h(
                'button',
                { type: 'button', class: 'btn small primary', onclick: () => approveDialog(visitor) },
                t('Approve'),
              ),
              h(
                'button',
                { type: 'button', class: 'btn small danger-text', onclick: () => remove(visitor, true) },
                t('Reject'),
              ),
            )
          : actions(visitor, locked),
      );
    }

    function actions(visitor, locked) {
      return h(
        'td',
        { class: 'actions' },
        h('button', { type: 'button', class: 'btn small', onclick: () => editDialog(visitor) }, t('Edit')),
        visitor.passkeys.length || visitor.sign_in.length
          ? h(
              'button',
              { type: 'button', class: 'btn small', 'data-act': 'sign-in', onclick: () => signInDialog(visitor) },
              t('Sign-in'),
            )
          : null,
        visitor.state === 'invited'
          ? h(
              'button',
              {
                type: 'button',
                class: 'btn small',
                title: t('Sends a new link; the earlier one no longer works.'),
                onclick: () =>
                  act(
                    () => api.reinviteVisitor(site.name, visitor.id),
                    t('A new invitation went to {email}.', { email: visitor.email }),
                  ),
              },
              t('Invite again'),
            )
          : null,
        h(
          'button',
          {
            type: 'button',
            class: 'btn small',
            onclick: () =>
              act(
                () => api.updateVisitor(site.name, visitor.id, { disabled: !locked }),
                locked ? t('Unlocked.') : t('Locked. Running sessions end within a few seconds.'),
              ),
          },
          locked ? t('Unlock') : t('Lock'),
        ),
        h(
          'button',
          { type: 'button', class: 'btn small danger-text', onclick: () => remove(visitor, false) },
          t('Delete'),
        ),
      );
    }

    async function draw() {
      clear(content).append(h('p', { class: 'muted' }, t('Loading …')));
      let answer;
      try {
        answer = await api.visitors(site.name);
      } catch (e) {
        clear(content);
        ui.reportError(e, t('Loading the visitors'));
        return;
      }
      known = answer.roles;
      // the registrations waiting for approval first, the rest as they come
      const visitors = [...answer.visitors].sort((a, b) => (b.state === 'pending') - (a.state === 'pending'));
      const waiting = visitors.filter((v) => v.state === 'pending').length;
      put(
        clear(content),
        h('p', { class: 'muted small', 'data-registration': answer.registration }, registration(answer.registration)),
        answer.base_url
          ? null
          : h(
              'p',
              { class: 'banner warn' },
              t(
                'The site has no public address yet (base_url in its definition), which the link of an invitation needs.',
              ),
            ),
        waiting
          ? h(
              'p',
              { class: 'banner' },
              waiting === 1
                ? t('One registration waits for approval.')
                : t('{n} registrations wait for approval.', { n: waiting }),
            )
          : null,
        answer.visitors.length
          ? h(
              'table',
              { class: 'table visitors' },
              h(
                'thead',
                {},
                h(
                  'tr',
                  {},
                  [t('Visitor'), t('Roles'), t('Status'), t('Last sign-in'), ''].map((label) => h('th', {}, label)),
                ),
              ),
              h('tbody', {}, visitors.map(row)),
            )
          : h('div', { class: 'empty' }, h('p', {}, t('The site has no visitors yet.'))),
      );
    }

    // The overviews that have subscribers (an event or article overview offers the subscription with its field
    // “Offer an e-mail subscription”).
    async function drawSubscriptions() {
      let answer;
      try {
        answer = await api.subscriptions(site.name);
      } catch (e) {
        ui.reportError(e, t('Loading the e-mail subscriptions'));
        return;
      }
      put(
        clear(subscriptions),
        h('h2', {}, t('E-mail subscriptions')),
        h(
          'p',
          { class: 'muted small' },
          t(
            'Visitors subscribe to an event or article overview whose field “Offer an e-mail subscription” is on. They confirm their address (with an account, they subscribe on their account page) and choose whether they get an e-mail soon after new entries appear or once a week; every e-mail has a link to unsubscribe.',
          ),
        ),
        outboxBanner(answer.outbox),
        sampleRow(answer.offered),
        answer.subscriptions.length
          ? h(
              'table',
              { class: 'table subscriptions' },
              h(
                'thead',
                {},
                h(
                  'tr',
                  {},
                  [t('Overview'), t('Subscribers'), t('Last e-mail'), ''].map((label) => h('th', {}, label)),
                ),
              ),
              h('tbody', {}, answer.subscriptions.map(subscriptionRow)),
            )
          : h('div', { class: 'empty' }, h('p', {}, t('No overview of the site has subscribers yet.'))),
      );
    }

    // How the e-mails of an overview that offers the subscription look (whether it has subscribers or not).
    function sampleRow(offered) {
      if (!offered || !offered.length) return null;
      const choice = h(
        'select',
        { 'aria-label': t('Overview') },
        offered.map((overview) => h('option', { value: overview.path }, overview.title || overview.path)),
      );
      return h(
        'div',
        { class: 'sample-row' },
        h('span', { class: 'muted small' }, t('How the e-mails look:')),
        choice,
        h(
          'button',
          {
            type: 'button',
            class: 'btn small',
            'data-act': 'sample',
            onclick: () => sampleDialog(offered.find((overview) => overview.path === choice.value)),
          },
          t('Show the e-mail'),
        ),
      );
    }

    // The next e-mail to the subscribers of an overview, with its newest entries on the live site (a newsletter: its
    // newest article, whole), in the look of the site; a test of it goes to the address of the account.
    function sampleDialog(overview) {
      C.mailSample({
        title: t('E-mail of “{title}”', { title: overview.title || overview.path }),
        intro: overview.newsletter
          ? t('The e-mail of its newest article on the live site, as the subscribers get it, in the look of the site.')
          : t('The next e-mail to the subscribers, with the newest entries of the live site, in the look of the site.'),
        load: () => api.subscriptionSample(site.name, overview.path),
        frame: api.subscriptionSampleFrame(site.name, overview.path),
        send: () => api.sendSubscriptionSample(site.name, overview.path),
      });
    }

    // The e-mails of new entries in the outbox: a warning when sending them fails, or when they have waited an hour.
    function outboxBanner(outbox) {
      if (!outbox || !outbox.waiting) return null;
      const times = { since: fmtDate(outbox.since), retry: fmtDate(outbox.retry) };
      if (outbox.failures) {
        return h(
          'div',
          { class: 'banner warn', role: 'alert', 'data-info': 'outbox' },
          h('p', {}, h('strong', {}, t('The e-mails of the subscriptions cannot be sent at the moment.'))),
          h('p', {}, t('The error: {error}', { error: outbox.error || '' })),
          h(
            'p',
            { class: 'small' },
            t(
              'They wait since {since}; next try: {retry}. Whoever runs the server should check its mail settings.',
              times,
            ),
          ),
        );
      }
      if (Date.now() - new Date(outbox.since).getTime() < 60 * 60 * 1000) return null;
      return h(
        'div',
        { class: 'banner warn', 'data-info': 'outbox' },
        t(
          'E-mails of the subscriptions have been waiting to be sent since {since}. With many subscribers that takes a while; should it stay so, whoever runs the server should check its mail settings.',
          times,
        ),
      );
    }

    // How the last e-mail of an overview went, once it went to all.
    function outcome(sent) {
      if (!sent.done) return null;
      if (sent.dropped) return t('Not sent to all: it waited too long.');
      return sent.refused
        ? t('It went to {delivered}; the mail server refused {refused}.', sent)
        : t('It went to {delivered}.', sent);
    }

    function subscriptionRow(list) {
      const last = list.sent[0];
      const sent = last && {
        date: fmtDate(last.at),
        entries: last.entries,
        recipients: last.recipients,
        title: last.title,
      };
      return h(
        'tr',
        { 'data-list': list.path, class: [!list.offered && 'dim'] },
        h(
          'td',
          {},
          h('strong', {}, list.title || list.path),
          h('div', { class: 'muted small' }, list.path),
          list.offered
            ? null
            : h(
                'span',
                { class: 'chip deleted', title: t('The overview no longer offers the subscription: nothing is sent.') },
                t('not offered'),
              ),
        ),
        h(
          'td',
          {},
          String(list.subscribers),
          list.weekly ? h('div', { class: 'muted small' }, t('{n} of them weekly', { n: list.weekly })) : null,
          list.waiting
            ? h(
                'div',
                { class: 'muted small' },
                list.waiting === 1
                  ? t('One new entry waits to be sent.')
                  : t('{n} new entries wait to be sent.', { n: list.waiting }),
              )
            : null,
          list.waiting_weekly
            ? h(
                'div',
                { class: 'muted small' },
                list.waiting_weekly === 1
                  ? t('One new entry waits for the weekly e-mail.')
                  : t('{n} new entries wait for the weekly e-mail.', { n: list.waiting_weekly }),
              )
            : null,
        ),
        h(
          'td',
          { class: 'muted small' },
          !last
            ? t('none yet')
            : last.entry
              ? t('{date}: “{title}” to {recipients} subscribers', sent)
              : last.weekly
                ? t('{date}: the weekly one, {entries} entries to {recipients} subscribers', sent)
                : t('{date}: {entries} entries to {recipients} subscribers', sent),
          last && outcome(last) ? h('div', {}, outcome(last)) : null,
        ),
        h(
          'td',
          { class: 'actions' },
          h('button', { type: 'button', class: 'btn small', onclick: () => subscribersDialog(list) }, t('Subscribers')),
        ),
      );
    }

    async function subscribersDialog(list) {
      const body = h('div', {}, h('p', { class: 'muted' }, t('Loading …')));
      ui.modal({
        title: t('Subscribers of “{title}”', { title: list.title || list.path }),
        wide: true,
        content: [
          h(
            'p',
            { class: 'muted small' },
            t('Each confirmed the address through the link of an e-mail; the date is the consent.'),
          ),
          body,
        ],
        actions: [{ label: t('Close'), onClick: (close) => close() }],
      });
      async function fill() {
        let answer;
        try {
          answer = await api.subscribers(site.name, list.path);
        } catch (e) {
          clear(body);
          ui.reportError(e, t('Loading the subscribers'));
          return;
        }
        put(
          clear(body),
          answer.subscribers.length
            ? h(
                'table',
                { class: 'table' },
                h(
                  'tbody',
                  {},
                  answer.subscribers.map((subscriber) =>
                    h(
                      'tr',
                      { 'data-subscriber': subscriber.email },
                      h(
                        'td',
                        {},
                        h('strong', {}, subscriber.name || subscriber.email),
                        subscriber.name ? h('div', { class: 'muted small' }, subscriber.email) : null,
                      ),
                      h(
                        'td',
                        {},
                        subscriber.weekly
                          ? h(
                              'span',
                              { class: 'chip', title: t('Gets the new entries once a week, on Monday morning.') },
                              t('weekly'),
                            )
                          : null,
                      ),
                      h('td', { class: 'muted small' }, t('since {date}', { date: fmtDate(subscriber.confirmed_at) })),
                      h(
                        'td',
                        { class: 'actions' },
                        h(
                          'button',
                          { type: 'button', class: 'btn small danger-text', onclick: () => remove(subscriber) },
                          t('Remove'),
                        ),
                      ),
                    ),
                  ),
                ),
              )
            : h('p', { class: 'muted' }, t('Nobody has subscribed (any more).')),
        );
      }
      async function remove(subscriber) {
        const confirmed = await ui.confirmDialog({
          title: t('Remove subscriber'),
          message: t('“{email}” gets no more e-mails about “{title}”; the address is not told.', {
            email: subscriber.email,
            title: list.title || list.path,
          }),
          confirmLabel: t('Remove'),
          danger: true,
        });
        if (!confirmed) return;
        try {
          await api.removeSubscriber(site.name, list.path, subscriber.email);
          ui.toast(t('Removed.'), 'success');
        } catch (e) {
          if (!(e instanceof api.ApiError)) throw e;
          ui.toast(e.message, 'error');
        }
        fill();
        drawSubscriptions();
      }
      fill();
    }

    // The form pages that have entries (see Forms in docs/SITES.md), each until the time its field “Keep entries”
    // gave it.
    async function drawForms() {
      let answer;
      try {
        answer = await api.forms(site.name);
      } catch (e) {
        ui.reportError(e, t('Loading the entries of the forms'));
        return;
      }
      put(
        clear(forms),
        h('h2', {}, t('Forms')),
        h(
          'p',
          { class: 'muted small' },
          t(
            'What visitors send with a form page of the site is kept here, each entry for the days the page says, and goes by e-mail to the addresses the page names.',
          ),
        ),
        answer.forms.length
          ? h(
              'table',
              { class: 'table forms' },
              h(
                'thead',
                {},
                h(
                  'tr',
                  {},
                  [t('Form'), t('Entries'), t('Last entry'), ''].map((label) => h('th', {}, label)),
                ),
              ),
              h('tbody', {}, answer.forms.map(formRow)),
            )
          : h('div', { class: 'empty' }, h('p', {}, t('No form of the site has entries.'))),
      );
    }

    function formRow(form) {
      return h(
        'tr',
        { 'data-form': form.page },
        h('td', {}, h('strong', {}, form.title || form.page), h('div', { class: 'muted small' }, form.page)),
        h('td', {}, String(form.entries)),
        h('td', { class: 'muted small' }, fmtDate(form.last)),
        h(
          'td',
          { class: 'actions' },
          h(
            'button',
            { type: 'button', class: 'btn small', 'data-act': 'entries', onclick: () => entriesDialog(form) },
            t('Entries'),
          ),
          h(
            'a',
            {
              class: 'btn small text',
              href: api.formEntriesCSV(site.name, form.page),
              download: '',
              'data-act': 'csv',
              title: t('Download the entries as CSV'),
            },
            'CSV',
          ),
        ),
      );
    }

    // The entries of a form page, the newest first, each with the fields as they were when it was sent.
    function entriesDialog(form) {
      const body = h('div', {}, h('p', { class: 'muted' }, t('Loading …')));
      const title = form.title || form.page;
      ui.modal({
        title: t('Entries of “{title}”', { title }),
        wide: true,
        content: [body],
        actions: [
          {
            label: t('Delete all'),
            kind: 'danger',
            onClick: async (close) => {
              const confirmed = await ui.confirmDialog({
                title: t('Delete all entries'),
                message: t('Every entry of “{title}” is deleted; that cannot be undone.', { title }),
                confirmLabel: t('Delete all'),
                danger: true,
              });
              if (!confirmed) return;
              try {
                await api.deleteFormEntries(site.name, form.page);
                ui.toast(t('Deleted.'), 'success');
                close();
              } catch (e) {
                if (!(e instanceof api.ApiError)) throw e;
                ui.toast(e.message, 'error');
              }
              drawForms();
            },
          },
          { label: t('Close'), onClick: (close) => close() },
        ],
      });
      async function fill() {
        let answer;
        try {
          answer = await api.formEntries(site.name, form.page);
        } catch (e) {
          clear(body);
          ui.reportError(e, t('Loading the entries of the forms'));
          return;
        }
        put(
          clear(body),
          answer.entries.length
            ? answer.entries.map((entry) =>
                h(
                  'article',
                  { class: 'form-entry', 'data-entry': entry.id },
                  h(
                    'div',
                    { class: 'row wrap' },
                    h('strong', { class: 'grow' }, fmtDate(entry.at)),
                    h('span', { class: 'muted small' }, t('kept until {date}', { date: fmtDate(entry.until) })),
                    h(
                      'button',
                      { type: 'button', class: 'btn small danger-text', onclick: () => remove(entry) },
                      t('Delete'),
                    ),
                  ),
                  h(
                    'dl',
                    { class: 'entry-fields' },
                    entry.fields.flatMap((field) => [
                      h('dt', {}, field.label),
                      field.files && field.files.length
                        ? h('dd', {}, fileLinks(entry, field.files))
                        : h('dd', { style: { whiteSpace: 'pre-wrap' } }, field.value || '–'),
                    ]),
                  ),
                ),
              )
            : h('p', { class: 'muted' }, t('The form has no entries (any more).')),
        );
      }
      // the files sent in a field of an entry, each a link that downloads it (the browser does not show it: a visitor
      // sent it)
      function fileLinks(entry, files) {
        return h(
          'ul',
          { class: 'entry-files' },
          files.map((file) =>
            h(
              'li',
              {},
              h('a', { href: api.formFile(site.name, form.page, entry.id, file.n), download: file.name }, file.name),
              ' ',
              h('span', { class: 'muted small' }, fmtBytes(file.size)),
            ),
          ),
        );
      }
      async function remove(entry) {
        const confirmed = await ui.confirmDialog({
          title: t('Delete entry'),
          message: t('The entry of {date} is deleted; that cannot be undone.', { date: fmtDate(entry.at) }),
          confirmLabel: t('Delete'),
          danger: true,
        });
        if (!confirmed) return;
        try {
          await api.deleteFormEntries(site.name, form.page, entry.id);
          ui.toast(t('Deleted.'), 'success');
        } catch (e) {
          if (!(e instanceof api.ApiError)) throw e;
          ui.toast(e.message, 'error');
        }
        fill();
        drawForms();
      }
      fill();
    }

    draw();
    drawSubscriptions();
    drawForms();
  }

  // registration says how visitors get an account of the site (its definition, under Sites).
  function registration(mode) {
    switch (mode) {
      case 'open':
        return t('Visitors come by invitation, or register on the site and can sign in at once.');
      case 'approval':
        return t(
          'Visitors come by invitation, or register on the site; a registration waits here until it is approved.',
        );
      default:
        return t(
          'Visitors come by invitation: an e-mail with a link, through which they choose a password, create a passkey or go on without either. Whether they can register themselves is set in the definition of the site, under Sites.',
        );
    }
  }

  C.views.visitors = visitorsView;
})();
