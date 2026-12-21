// User management (administrators only, only with the built-in login): accounts with a password, and accounts that
// sign in through a provider such as Google (invited by their e-mail address, or created at their first sign-in); and
// groups of accounts, whose members have the roles of the group, put in by an administrator or by a provider.
(function () {
  'use strict';
  const C = window.Camus;
  const { STRENGTH, api, clear, copyText, fmtDate, h, slug, state, t, tf, tn, ui } = C;
  C.views = C.views || {};

  const STANDARD = [
    ['editor', t('Edit content and media')],
    ['publisher', t('Publish, roll back, save settings')],
    ['auditor', t('Audit server (look at earlier states)')],
    ['translator', t('Translate Camus into every language (translator-fr: into French only)')],
    ['moderator', t('Moderate the comments of the visitors of the sites they work in')],
    ['admin', t('Everything, including users and themes')],
  ];

  // One-time passwords appear exactly once: conspicuous, copyable, with a note.
  function showTemp(title, name, pw) {
    const box = h('code', { class: 'temp-password', 'aria-label': t('One-time password') }, pw);
    ui.modal({
      title,
      content: [
        h('p', {}, tf('One-time password for {name}:', { name: h('strong', {}, name) })),
        box,
        h(
          'p',
          { class: 'muted' },
          tf(
            'It is shown only now and stored nowhere. Pass it on safely; {name} has to change it at the first sign-in.',
            { name: h('strong', {}, name) },
          ),
        ),
      ],
      actions: [
        {
          label: t('Copy'),
          onClick: async () => {
            await copyText(pw);
            ui.toast(t('Copied.'), 'success');
          },
        },
        { label: t('Done'), kind: 'primary', onClick: (close) => close() },
      ],
      persistent: true,
    });
  }

  // Role picker: the standard roles as checkboxes, further ones as text (comma-separated).
  function roleEditor(current) {
    const set = new Set(current);
    const boxes = STANDARD.map(([role, description]) => {
      const cb = h('input', { type: 'checkbox', checked: set.has(role), 'data-role': role });
      return h(
        'label',
        { class: 'check role-option' },
        cb,
        ' ',
        h('strong', {}, role),
        h('span', { class: 'muted small' }, ' – ' + description),
      );
    });
    const extra = h('input', {
      type: 'text',
      placeholder: t('more roles, separated by commas'),
      'aria-label': t('More roles'),
      value: current.filter((r) => !STANDARD.some(([s]) => s === r)).join(', '),
    });
    return {
      el: h(
        'div',
        { class: 'roles' },
        boxes,
        h('label', { class: 'stack' }, t('More roles (for your own path rules)'), extra),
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

  // The providers an account may sign in through: one checkbox each, with what the link is waiting for. Links to
  // providers that are no longer configured are offered too, so they can be taken away.
  function providerEditor(external, links) {
    const linked = new Map(links.map((l) => [l.name, l]));
    const options = [...external, ...links.filter((l) => !l.configured)];
    const boxes = options.map((provider) => {
      const link = linked.get(provider.name);
      const cb = h('input', { type: 'checkbox', checked: !!link, 'data-provider': provider.name });
      return h(
        'label',
        { class: 'check role-option' },
        cb,
        ' ',
        tf('Sign in through {provider}', { provider: h('strong', {}, provider.title) }),
        link
          ? h(
              'span',
              { class: 'muted small' },
              ' – ',
              link.linked ? t('linked') : t('waits for the first sign-in with the e-mail address'),
            )
          : null,
      );
    });
    return {
      el: boxes.length ? h('div', { class: 'roles' }, boxes) : null,
      value: () =>
        boxes
          .map((b) => b.querySelector('input'))
          .filter((i) => i.checked)
          .map((i) => i.dataset.provider),
    };
  }

  // The groups of an account: one checkbox for each group, and those providers put it in, which only the provider
  // changes (at the next sign-in through it).
  function groupEditor(groups, user) {
    const own = new Set(user.groups || []);
    const boxes = groups.map((group) =>
      h(
        'label',
        { class: 'check role-option' },
        h('input', { type: 'checkbox', checked: own.has(group.name), 'data-group': group.name }),
        ' ',
        h('strong', {}, group.title || group.name),
        h('span', { class: 'muted small' }, ' – ', group.roles.length ? group.roles.join(', ') : t('no roles')),
      ),
    );
    const claimed = (user.claimed || []).map((claim) =>
      h(
        'li',
        { 'data-claimed': claim.group },
        h('strong', {}, groupTitle(groups, claim.group)),
        ' ',
        h('span', { class: 'muted small' }, tf('through {provider}', { provider: claim.title })),
        claim.counts ? null : h('span', { class: 'muted small' }, ' – ', t('the provider no longer maps groups')),
      ),
    );
    return {
      el: groups.length
        ? h(
            'div',
            { class: 'roles' },
            boxes,
            claimed.length
              ? [
                  h(
                    'p',
                    { class: 'muted small' },
                    t('A provider put the account into these groups; it alone changes that:'),
                  ),
                  h('ul', { class: 'claimed' }, claimed),
                ]
              : null,
          )
        : null,
      value: () =>
        boxes
          .map((b) => b.querySelector('input'))
          .filter((i) => i.checked)
          .map((i) => i.dataset.group),
    };
  }

  const groupTitle = (groups, name) => {
    const group = groups.find((g) => g.name === name);
    return group && group.title ? group.title : name;
  };

  // The roles an account has by its groups (those of providers that map groups now).
  function rolesOfGroups(groups, user) {
    const names = [...(user.groups || []), ...(user.claimed || []).filter((c) => c.counts).map((c) => c.group)];
    return groups.filter((g) => names.includes(g.name)).flatMap((g) => g.roles);
  }

  // The groups of an account as chips: those of a provider say so.
  function groupChips(groups, user) {
    const chips = [
      ...(user.groups || []).map((name) => h('span', { class: 'chip', 'data-group': name }, groupTitle(groups, name))),
      ...(user.claimed || []).map((claim) =>
        h(
          'span',
          {
            class: ['chip', !claim.counts && 'dim'],
            'data-group': claim.group,
            title: tf('through {provider}', { provider: claim.title }),
          },
          // one text: a chip lays out its children apart, without the spaces between them
          groupTitle(groups, claim.group) + ' (' + claim.title + ')',
        ),
      ),
    ];
    return chips.length ? chips : h('span', { class: 'muted' }, t('none'));
  }

  // The password of an account: with its app, where it has one, marked where it lacks the second factor it needs.
  function passwordChip(user) {
    const need = STRENGTH[user.needs] || 0;
    const counting = need >= STRENGTH.device_bound ? user.passkeys - user.synced_passkeys : user.passkeys;
    const missing = need > 0 && !counting && !(need < STRENGTH.phishing_resistant && user.second_factor);
    if (missing)
      return h(
        'span',
        {
          class: ['chip', 'modified'],
          title:
            need >= STRENGTH.device_bound
              ? t('The account needs a passkey that stays on its device; it adds one at its next sign-in.')
              : need >= STRENGTH.phishing_resistant
                ? t('The account needs a passkey; it adds one at its next sign-in.')
                : t('The account needs a second factor; it sets one up at its next sign-in.'),
        },
        need >= STRENGTH.phishing_resistant ? t('Password, passkey missing') : t('Password, second factor missing'),
      );
    if (user.second_factor)
      return h(
        'span',
        { class: 'chip', title: t('With the codes of an authenticator app as the second factor') },
        t('Password and app'),
      );
    return h('span', { class: 'chip' }, t('Password'));
  }

  // How an account signs in: the password, its passkeys, which sign in alone and are the second factor of the
  // password as well, and its providers, an invitation marked as such.
  function signInChips(user) {
    const chips = [];
    if (user.password) chips.push(passwordChip(user));
    if (user.passkeys)
      chips.push(
        h(
          'span',
          {
            class: 'chip',
            title: !user.synced_passkeys
              ? t('On one device, not synced')
              : user.synced_passkeys === user.passkeys
                ? t('Synced to other devices')
                : t('{n} of them synced to other devices', { n: user.synced_passkeys }),
          },
          tn(user.passkeys, '{n} passkey', '{n} passkeys'),
        ),
      );
    for (const p of user.providers) {
      chips.push(
        h(
          'span',
          { class: ['chip', !p.linked && 'modified'], title: p.linked ? null : t('Invited, not signed in yet') },
          p.linked ? p.title : tf('{provider} (invited)', { provider: p.title }),
        ),
      );
    }
    return chips.length ? chips : h('span', { class: 'muted' }, t('none'));
  }

  async function usersView(root) {
    const me = state.me;
    const content = h('div', {});
    let users = [];
    let groups = [];
    // the ways of signing in besides the password (authz.providers)
    let external = [];
    try {
      external = ((await api.authInfo()).providers || []).filter((p) => p.kind === 'redirect');
    } catch {
      /* without them only accounts with a password */
    }
    root.append(
      h(
        'div',
        { class: 'page-head' },
        h('h1', {}, t('Users')),
        h('button', { type: 'button', class: 'btn primary', onclick: createDialog }, t('New account')),
      ),
      content,
    );

    function createDialog() {
      const name = h('input', {
        type: 'text',
        autocomplete: 'off',
        autocapitalize: 'none',
        'aria-label': t('Username'),
      });
      const display = h('input', { type: 'text', 'aria-label': t('Display name') });
      const email = h('input', { type: 'email', autocomplete: 'off', 'aria-label': t('E-mail address') });
      const pw = h('input', { type: 'password', autocomplete: 'new-password', 'aria-label': t('Password (optional)') });
      const roles = roleEditor(['editor']);
      const memberOf = groupEditor(groups, {});
      const msg = h('p', { class: 'banner error', role: 'alert', hidden: true });
      // How the account signs in: with a password, or through one of the providers (an invitation). An invitation needs
      // no username: the server makes it of the e-mail address.
      let via = '';
      const namePart = h(
        'div',
        {},
        h('label', { class: 'stack' }, t('Username'), name),
        h('p', { class: 'muted small' }, t('3 to 40 characters: lowercase letters, digits, dot, underscore, hyphen.')),
      );
      const emailHint = h('p', { class: 'muted small' });
      const displayHint = h('p', { class: 'muted small' });
      const passwordPart = h(
        'div',
        {},
        h('label', { class: 'stack' }, t('Password (optional)'), pw),
        h(
          'p',
          { class: 'muted small' },
          t(
            'Leave it empty and Camus creates a one-time password. Either way it has to be changed at the first sign-in.',
          ),
        ),
      );
      const choose = (value) => {
        via = value;
        const provider = external.find((p) => p.name === via);
        namePart.hidden = passwordPart.hidden = !!provider;
        emailHint.textContent = provider
          ? t(
              'Required: the first sign-in through {provider} with this address links the account, and the username is made of it. Roles apply from then on.',
              { provider: provider.title },
            )
          : t('Optional.');
        displayHint.textContent = provider
          ? t('Empty: the name {provider} gives at the first sign-in.', { provider: provider.title })
          : '';
        displayHint.hidden = !provider;
      };
      const ways = external.length
        ? h(
            'div',
            { class: 'roles', role: 'radiogroup', 'aria-label': t('Sign-in') },
            [{ name: '', title: t('Password') }, ...external].map((way) =>
              h(
                'label',
                { class: 'check role-option' },
                h('input', {
                  type: 'radio',
                  name: 'new-account-sign-in',
                  value: way.name,
                  checked: way.name === '',
                  'data-provider': way.name,
                  onchange: () => {
                    choose(way.name);
                    (way.name ? email : name).focus();
                  },
                }),
                ' ',
                way.name ? tf('Through {provider} (invitation by e-mail address)', { provider: way.title }) : way.title,
              ),
            ),
          )
        : null;
      choose('');
      const dlg = ui.modal({
        title: t('New account'),
        wide: true,
        content: [
          ways ? [h('strong', {}, t('Sign-in')), ways] : null,
          namePart,
          h('label', { class: 'stack' }, t('E-mail address'), email),
          emailHint,
          h('label', { class: 'stack' }, t('Display name (optional)'), display),
          displayHint,
          passwordPart,
          h('strong', {}, t('Roles')),
          roles.el,
          memberOf.el ? [h('strong', {}, t('Groups')), memberOf.el] : null,
          msg,
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: t('Create'),
            kind: 'primary',
            onClick: async (close) => {
              msg.hidden = true;
              try {
                const res = await api.createUser({
                  username: via ? '' : name.value,
                  display_name: display.value,
                  email: email.value,
                  roles: roles.value(),
                  groups: memberOf.value(),
                  password: via ? '' : pw.value,
                  provider: via,
                });
                close();
                if (res.temp_password) showTemp(t('Account created'), res.user.username, res.temp_password);
                else ui.toast(t('Account “{name}” created.', { name: res.user.username }), 'success');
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
      name.focus();
      return dlg;
    }

    function editDialog(user) {
      const display = h('input', { type: 'text', value: user.display_name || '', 'aria-label': t('Display name') });
      const email = h('input', {
        type: 'email',
        autocomplete: 'off',
        value: user.email || '',
        'aria-label': t('E-mail address'),
      });
      const roles = roleEditor(user.roles);
      const memberOf = groupEditor(groups, user);
      const providers = providerEditor(external, user.providers);
      const msg = h('p', { class: 'banner error', role: 'alert', hidden: true });
      ui.modal({
        title: t('Edit account “{name}”', { name: user.username }),
        wide: true,
        content: [
          h('label', { class: 'stack' }, t('Display name'), display),
          h('label', { class: 'stack' }, t('E-mail address'), email),
          providers.el
            ? [
                h('strong', {}, t('Sign-in')),
                providers.el,
                h(
                  'p',
                  { class: 'muted small' },
                  t(
                    'A new way of signing in waits for the first sign-in with the e-mail address. Taking one away ends the running sessions.',
                  ),
                ),
              ]
            : null,
          h('strong', {}, t('Roles')),
          roles.el,
          memberOf.el ? [h('strong', {}, t('Groups')), memberOf.el] : null,
          h(
            'p',
            { class: 'muted small' },
            t('Changes of roles and groups apply right away, also to running sessions.'),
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
                const change = { display_name: display.value, email: email.value, roles: roles.value() };
                if (providers.el) change.providers = providers.value();
                if (memberOf.el) change.groups = memberOf.value();
                await api.updateUser(user.username, change);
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

    async function act(fn, ok) {
      try {
        await fn();
        if (ok) ui.toast(ok, 'success');
        draw();
      } catch (e) {
        if (!(e instanceof api.ApiError)) throw e;
        ui.toast(e.message, 'error');
      }
    }

    // The sessions of the account: where it is signed in, and ending them (never the one the administrator works in).
    function sessionsDialog(user) {
      const dlg = ui.modal({ title: t('Sessions of “{name}”', { name: user.username }), wide: true });
      async function end(action) {
        try {
          await action();
          ui.toast(t('Ended.'), 'success');
        } catch (e) {
          if (!(e instanceof api.ApiError)) throw e;
          ui.toast(e.message, 'error');
        }
        await show();
      }
      async function show() {
        let sessions;
        try {
          sessions = await api.userSessions(user.username);
        } catch (e) {
          dlg.close(null);
          ui.reportError(e, t('Loading the sessions'));
          return;
        }
        clear(dlg.body).append(
          sessions.length
            ? C.sessionItems(sessions, (session) => end(() => api.endUserSession(user.username, session.id)))
            : h('p', { class: 'muted' }, t('The account is not signed in anywhere.')),
        );
        const others = sessions.filter((session) => !session.current);
        dlg.setActions([
          { label: t('Close'), onClick: (close) => close(null) },
          ...(others.length
            ? [
                {
                  label: others.length < sessions.length ? t('End all other sessions') : t('End all sessions'),
                  kind: 'danger',
                  onClick: () => end(() => api.endUserSessions(user.username)),
                },
              ]
            : []),
        ]);
      }
      show();
    }

    // The API tokens of the account, each to be revoked.
    function tokensDialog(user) {
      const dlg = ui.modal({ title: t('API tokens of “{name}”', { name: user.username }), wide: true });
      dlg.setActions([{ label: t('Close'), onClick: (close) => close(null) }]);
      async function revoke(token) {
        if (!(await C.revokes(token))) return;
        try {
          await api.revokeUserToken(user.username, token.id);
          ui.toast(t('The token is revoked.'), 'success');
        } catch (e) {
          if (!(e instanceof api.ApiError)) throw e;
          ui.toast(e.message, 'error');
        }
        await show();
        draw();
      }
      async function show() {
        let tokens;
        try {
          tokens = await api.userTokens(user.username);
        } catch (e) {
          dlg.close(null);
          ui.reportError(e, t('Loading the API tokens'));
          return;
        }
        clear(dlg.body).append(
          tokens.length ? C.tokenItems(tokens, revoke) : h('p', { class: 'muted' }, t('The account has no API token.')),
        );
      }
      show();
    }

    function row(user) {
      const self = user.username === me.user;
      const status = user.disabled
        ? h('span', { class: 'chip deleted' }, t('locked'))
        : user.must_change_password
          ? h('span', { class: 'chip modified' }, t('Password change required'))
          : !user.roles.length && !rolesOfGroups(groups, user).length
            ? h('span', { class: 'chip modified' }, t('waits for a role'))
            : h('span', { class: 'chip ok' }, t('active'));
      return h(
        'tr',
        { 'data-user': user.username, class: [user.disabled && 'dim'] },
        h(
          'td',
          {},
          h('strong', {}, user.display_name || user.username),
          user.display_name ? h('small', { class: 'muted' }, ' ', user.username) : null,
          self ? h('span', { class: 'chip' }, t('you')) : null,
          user.email ? h('div', { class: 'muted small' }, user.email) : null,
        ),
        h('td', {}, signInChips(user)),
        h(
          'td',
          {},
          user.roles.length
            ? user.roles.map((r) => h('span', { class: 'chip' }, r))
            : h('span', { class: 'muted' }, t('none')),
        ),
        h('td', {}, groupChips(groups, user)),
        h('td', {}, status),
        h('td', { class: 'muted small' }, user.last_login ? fmtDate(user.last_login) : t('never')),
        h(
          'td',
          { class: 'actions' },
          h('button', { type: 'button', class: 'btn small', onclick: () => editDialog(user) }, t('Edit')),
          h(
            'button',
            { type: 'button', class: 'btn small', 'data-act': 'sessions', onclick: () => sessionsDialog(user) },
            t('Sessions'),
          ),
          user.tokens
            ? h(
                'button',
                { type: 'button', class: 'btn small', 'data-act': 'tokens', onclick: () => tokensDialog(user) },
                t('Tokens'),
              )
            : null,
          h(
            'button',
            {
              type: 'button',
              class: 'btn small',
              disabled: self && !user.disabled,
              title: self ? t('Your own account cannot be locked.') : null,
              onclick: () =>
                act(
                  () => api.updateUser(user.username, { disabled: !user.disabled }),
                  user.disabled ? t('Unlocked.') : t('Locked. Running sessions have ended.'),
                ),
            },
            user.disabled ? t('Unlock') : t('Lock'),
          ),
          // only an account with a password has one to reset (one through a provider signs in there)
          user.password
            ? h(
                'button',
                {
                  type: 'button',
                  class: 'btn small',
                  onclick: async () => {
                    if (
                      !(await ui.confirmDialog({
                        title: t('Reset password'),
                        message: t(
                          'A new one-time password is created for “{name}”. The old password and all running sessions end right away.',
                          { name: user.username },
                        ),
                        confirmLabel: t('Reset'),
                        danger: true,
                      }))
                    )
                      return;
                    try {
                      const r = await api.resetPassword(user.username);
                      showTemp(t('Password reset'), user.username, r.temp_password);
                      draw();
                    } catch (e) {
                      if (!(e instanceof api.ApiError)) throw e;
                      ui.toast(e.message, 'error');
                    }
                  },
                },
                t('Reset password'),
              )
            : null,
          // the second factors of an account that lost them: its password signs in alone again, or it sets up new ones
          user.second_factor || user.passkeys
            ? h(
                'button',
                {
                  type: 'button',
                  class: 'btn small',
                  onclick: async () => {
                    if (
                      await ui.confirmDialog({
                        title: t('Remove the second factors'),
                        message: t(
                          'The authenticator app of “{name}”, its recovery codes and its passkeys no longer count, and all running sessions end. Where the account needs a second factor, it sets one up at its next sign-in.',
                          { name: user.username },
                        ),
                        confirmLabel: t('Remove'),
                        danger: true,
                      })
                    )
                      act(() => api.resetSecondFactor(user.username), t('The second factors are removed.'));
                  },
                },
                t('Remove second factors'),
              )
            : null,
          h(
            'button',
            {
              type: 'button',
              class: 'btn small danger-text',
              disabled: self,
              title: self ? t('Your own account cannot be deleted.') : null,
              onclick: async () => {
                if (
                  await ui.confirmDialog({
                    title: t('Delete account'),
                    message: t('The account “{name}” will be deleted for good.', { name: user.username }),
                    confirmLabel: t('Delete'),
                    danger: true,
                  })
                )
                  act(() => api.deleteUser(user.username), t('Deleted.'));
              },
            },
            t('Delete'),
          ),
        ),
      );
    }

    async function draw() {
      clear(content).append(h('p', { class: 'muted' }, t('Loading …')));
      try {
        [users, groups] = await Promise.all([api.users(), api.groups()]);
      } catch (e) {
        clear(content);
        ui.reportError(e, t('Loading the users'));
        return;
      }
      clear(content).append(
        h(
          'table',
          { class: 'table users' },
          h(
            'thead',
            {},
            h(
              'tr',
              {},
              [t('Account'), t('Sign-in'), t('Roles'), t('Groups'), t('Status'), t('Last sign-in'), ''].map((label) =>
                h('th', {}, label),
              ),
            ),
          ),
          h('tbody', {}, users.map(row)),
        ),
        groupsSection(),
        h(
          'details',
          { class: 'card-pad muted' },
          h('summary', {}, t('What do the roles mean?')),
          h(
            'ul',
            {},
            STANDARD.map(([r, d]) => h('li', {}, h('strong', {}, r), ' – ', d)),
          ),
        ),
      );
    }
    // ---- Groups ----

    function groupsSection() {
      return h(
        'section',
        { class: 'groups' },
        h(
          'div',
          { class: 'page-head' },
          h('h2', {}, t('Groups')),
          h(
            'button',
            { type: 'button', class: 'btn', 'data-act': 'new-group', onclick: () => groupDialog() },
            t('New group'),
          ),
        ),
        h(
          'p',
          { class: 'muted small' },
          t(
            'Whoever is in a group has its roles on top of their own, and is a member of the workspaces that name the group. An administrator puts accounts in it, or a provider does at every sign-in through it, if its settings map groups.',
          ),
        ),
        groups.length
          ? h(
              'table',
              { class: 'table users groups' },
              h(
                'thead',
                {},
                h(
                  'tr',
                  {},
                  [t('Group'), t('Roles'), t('Members'), ''].map((label) => h('th', {}, label)),
                ),
              ),
              h('tbody', {}, groups.map(groupRow)),
            )
          : h('p', { class: 'muted', 'data-info': 'no-groups' }, t('There is no group yet.')),
      );
    }

    function groupRow(group) {
      const display = (m) => {
        const user = users.find((u) => u.username === m.username);
        return (user && user.display_name) || m.username;
      };
      return h(
        'tr',
        { 'data-group': group.name },
        h(
          'td',
          {},
          h('strong', {}, group.title || group.name),
          group.title ? h('small', { class: 'muted' }, ' ', group.name) : null,
          group.description ? h('div', { class: 'muted small' }, group.description) : null,
        ),
        h(
          'td',
          {},
          group.roles.length
            ? group.roles.map((r) => h('span', { class: 'chip' }, r))
            : h('span', { class: 'muted' }, t('none')),
        ),
        h(
          'td',
          {},
          group.members.length
            ? group.members.map((member) =>
                h(
                  'span',
                  {
                    class: ['chip', !member.counts && 'dim'],
                    'data-member': member.username,
                    title: member.provider ? tf('through {provider}', { provider: member.title }) : null,
                  },
                  member.provider ? display(member) + ' (' + member.title + ')' : display(member),
                ),
              )
            : h('span', { class: 'muted' }, t('none')),
        ),
        h(
          'td',
          { class: 'actions' },
          h('button', { type: 'button', class: 'btn small', onclick: () => groupDialog(group) }, t('Edit')),
          h(
            'button',
            {
              type: 'button',
              class: 'btn small danger-text',
              onclick: async () => {
                if (
                  await ui.confirmDialog({
                    title: t('Delete group'),
                    message: t(
                      'The group “{group}” will be deleted; its members lose the roles they have by it, and it leaves the workspaces.',
                      { group: group.title || group.name },
                    ),
                    confirmLabel: t('Delete'),
                    danger: true,
                  })
                )
                  act(() => api.deleteGroup(group.name), t('Deleted.'));
              },
            },
            t('Delete'),
          ),
        ),
      );
    }

    // Creates a group, or changes one: title, description, roles and the members an administrator puts in it.
    function groupDialog(group) {
      const def = group || { name: '', title: '', description: '', roles: [], members: [] };
      const title = h('input', {
        type: 'text',
        value: def.title,
        'data-field': 'title',
        'aria-label': t('Title'),
        oninput: () => {
          if (!group && !name.dataset.touched)
            name.value = slug(title.value)
              .replace(/[^a-z0-9_-]+/g, '-')
              .replace(/^[^a-z]+/, '')
              .replace(/-+$/, '')
              .slice(0, 32);
        },
      });
      const name = h('input', {
        type: 'text',
        value: def.name,
        'data-field': 'name',
        'aria-label': t('Name'),
        autocomplete: 'off',
        autocapitalize: 'none',
        spellcheck: 'false',
        oninput: () => {
          name.dataset.touched = name.value ? '1' : '';
        },
      });
      const description = h(
        'textarea',
        { rows: 2, 'data-field': 'description', 'aria-label': t('Description') },
        def.description,
      );
      const roles = roleEditor(def.roles);
      const own = new Set(def.members.filter((m) => !m.provider).map((m) => m.username));
      const boxes = users.map((user) =>
        h(
          'label',
          { class: 'check role-option' },
          h('input', { type: 'checkbox', checked: own.has(user.username), 'data-member': user.username }),
          ' ',
          h('strong', {}, user.display_name || user.username),
          user.display_name ? h('span', { class: 'muted small' }, ' ', user.username) : null,
        ),
      );
      const claimed = def.members.filter((m) => m.provider);
      const msg = h('p', { class: 'banner error', role: 'alert', hidden: true });
      ui.modal({
        title: group ? t('Edit group “{group}”', { group: def.title || def.name }) : t('New group'),
        wide: true,
        content: [
          h('label', { class: 'stack' }, t('Title'), title),
          group
            ? null
            : [
                h('label', { class: 'stack' }, t('Name'), name),
                h(
                  'p',
                  { class: 'muted small' },
                  t('1 to 32 characters: lowercase letters, digits, underscore, hyphen; it stays.'),
                ),
              ],
          h('label', { class: 'stack' }, t('Description (optional)'), description),
          h('strong', {}, t('Roles')),
          roles.el,
          h('strong', {}, t('Members')),
          h('div', { class: 'roles members' }, boxes),
          claimed.length
            ? [
                h(
                  'p',
                  { class: 'muted small' },
                  t('Providers put these accounts in the group; they alone change that:'),
                ),
                h(
                  'ul',
                  { class: 'claimed' },
                  claimed.map((member) =>
                    h(
                      'li',
                      { 'data-claimed': member.username },
                      h('strong', {}, member.display_name || member.username),
                      ' ',
                      h('span', { class: 'muted small' }, tf('through {provider}', { provider: member.title })),
                    ),
                  ),
                ),
              ]
            : null,
          h(
            'p',
            { class: 'muted small' },
            t('Changes of roles and groups apply right away, also to running sessions.'),
          ),
          msg,
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: group ? t('Save') : t('Create'),
            kind: 'primary',
            onClick: async (close) => {
              msg.hidden = true;
              const body = {
                title: title.value.trim(),
                description: description.value.trim(),
                roles: roles.value(),
                members: boxes
                  .map((b) => b.querySelector('input'))
                  .filter((i) => i.checked)
                  .map((i) => i.dataset.member),
              };
              try {
                if (group) await api.updateGroup(group.name, body);
                else await api.createGroup({ name: name.value.trim(), ...body });
                close();
                ui.toast(
                  group ? t('Saved.') : t('Group “{group}” created.', { group: body.title || name.value.trim() }),
                  'success',
                );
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
      title.focus();
    }

    draw();
  }

  C.views.users = usersView;
})();
