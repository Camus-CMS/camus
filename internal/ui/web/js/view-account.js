// My account: details of the signed-in user, their settings (color scheme, language, where the UI starts, what leaving
// an editor does with the draft, which e-mails they get, at once or once a day), change the password and add the second
// factors a sign-in with it needs as well, passkeys and an authenticator app (built-in login, for an account that has
// one), the sessions and the API tokens of the scripts, log out.
(function () {
  'use strict';
  const C = window.Camus;
  const { STRENGTH, api, clear, copyText, decidesOnly, fmtDate, h, i18n, siteByName, state, t, theme, tn, ui } = C;
  C.views = C.views || {};

  async function logout() {
    try {
      await api.logout();
    } catch {
      /* the session ends anyway */
    }
    location.assign('/_camus/login');
  }

  // The settings of the user: each one is saved as soon as it is chosen (the language reloads the page, as in the top
  // bar).
  function settingsCard(me) {
    const settings = me.settings || {};
    const save = async (change, control) => {
      control.disabled = true;
      try {
        me.settings = await api.saveSettings(change);
        ui.toast(t('Setting saved.'), 'success');
      } catch (e) {
        ui.reportError(e, t('Saving the setting'));
      } finally {
        control.disabled = false;
      }
    };
    const language = h(
      'select',
      { id: 'setting-language', onchange: () => C.chooseLanguage(language.value, language) },
      Object.entries(i18n.languages).map(([code, name]) => h('option', { value: code, lang: code }, name)),
    );
    language.value = i18n.lang;
    // A select is named by its label; the segmented buttons of the color scheme name themselves (a group with a label
    // of its own).
    const row = (label, control, hint) =>
      h(
        'div',
        { class: 'setting' },
        control.tagName === 'SELECT'
          ? h('label', { class: 'setting-label', for: control.id }, label)
          : h('p', { class: 'setting-label' }, label),
        control,
        hint ? h('p', { class: 'muted small' }, hint) : null,
      );
    const rows = [
      row(t('Color scheme'), theme.control(), t('“System” follows the setting of your computer.')),
      row(t('Language'), language),
    ];
    // Where the UI starts: only for somebody who works on sites (not before the password change or without the role
    // "editor": whoever only decides about requests starts with the approvals).
    if (state.sites.length && !decidesOnly()) {
      const fallback = state.sites.find((s) => s.default) || state.sites[0];
      const site = h(
        'select',
        { id: 'setting-start-site', onchange: () => save({ start_site: site.value }, site) },
        h('option', { value: '' }, t('The default of the server ({site})', { site: fallback.name })),
        state.sites.map((s) => h('option', { value: s.name }, s.name)),
      );
      site.value = siteByName(settings.start_site) ? settings.start_site : '';
      const views = [
        ['dashboard', t('Dashboard')],
        ['changes', t('Changes')],
        ['content', t('Content')],
        ['media', t('Media')],
        ['tasks', t('Tasks')],
        ['extensions', t('Extensions')],
        ['releases', t('Releases')],
      ];
      const view = h(
        'select',
        { id: 'setting-start-view', onchange: () => save({ start_view: view.value }, view) },
        views.map(([value, label]) => h('option', { value }, label)),
      );
      view.value = settings.start_view || 'dashboard';
      rows.push(
        row(
          t('Start site'),
          site,
          t(
            'The site the UI chooses when you open it. The site you choose in the top bar while you work applies to that tab only.',
          ),
        ),
        row(t('Start area'), view, t('Where the UI opens when no address says otherwise.')),
      );
      const keep = h('input', {
        type: 'checkbox',
        id: 'setting-keep-drafts',
        checked: !!settings.keep_drafts,
        onchange: () => save({ keep_drafts: keep.checked }, keep),
      });
      rows.push(
        h(
          'div',
          { class: 'setting' },
          h('label', { class: 'check' }, keep, ' ', t('Always keep drafts when leaving the editor')),
          h(
            'p',
            { class: 'muted small' },
            t(
              'Otherwise leaving the form or a page you edit in place asks whether to keep your draft of it or throw it away. Your drafts are under “Drafts”.',
            ),
          ),
        ),
      );
    }
    // The e-mails of the editorial server, where it sends any: for each kind whether the user gets it at once (until
    // they choose otherwise), collected in one e-mail a day at a time they choose, or not at all; and to which address.
    // The time of the e-mail a day is one of the time zone of the browser in which it was chosen (digest.go).
    if (me.mail) {
      const kinds = [
        ['approvals', t('Requests for an approval that I may decide about')],
        ['decisions', t('What became of my requests, and of those of the workspaces I manage')],
        ['tasks', t('Tasks given to me, and comments on my tasks')],
        ['overwritten', t('Pages somebody saved over my changes')],
      ];
      // who publishes a site that takes comments: those of the visitors that wait (comments_notify.go)
      if (me.visitors && (C.state.sites || []).some((s) => s.publishes && s.comments))
        kinds.push(['comments', t('Comments of visitors that wait for me')]);
      // administrators where there is a catalog: what it says of the packages installed from it (catalog_news.go)
      if (me.catalog)
        kinds.push(['catalog', t('New versions of the extensions and themes installed, and withdrawn ones')]);
      const delivery = (kind) =>
        (settings.mail_off || {})[kind] ? 'off' : (settings.mail_digest || {})[kind] ? 'digest' : 'now';
      const browserZone = () => {
        try {
          return Intl.DateTimeFormat().resolvedOptions().timeZone || '';
        } catch {
          return '';
        }
      };
      // a choice of the e-mails: saved, and then what the server says of those waiting (they may go out earlier now)
      const chosen = async (change, control) => {
        await save(change, control);
        try {
          me.mail = (await api.me()).mail || me.mail;
        } catch {
          /* what waits is told again on the next visit */
        }
        refresh();
      };
      const choices = kinds.map(([kind]) => {
        const choice = h(
          'select',
          {
            id: 'setting-mail-' + kind,
            'data-mail': kind,
            onchange: async () => {
              const off = {},
                digest = {};
              for (const other of choices) {
                off[other.dataset.mail] = other.value === 'off';
                digest[other.dataset.mail] = other.value === 'digest';
              }
              await chosen({ mail_off: off, mail_digest: digest, digest_zone: browserZone() }, choice);
            },
          },
          h('option', { value: 'now' }, t('At once')),
          h('option', { value: 'digest' }, t('Once a day')),
          h('option', { value: 'off' }, t('Not at all')),
        );
        choice.value = delivery(kind);
        return choice;
      });
      const at = h('input', {
        type: 'time',
        id: 'setting-digest-at',
        step: 60,
        required: true,
        value: settings.digest_at || '07:00',
        onchange: async () => {
          if (!/^\d{2}:\d{2}$/.test(at.value)) return;
          await chosen({ digest_at: at.value, digest_zone: browserZone() }, at);
        },
      });
      const zone = h('p', { class: 'muted small', 'data-info': 'digest-zone' });
      const waiting = h('p', { class: 'muted small', 'data-info': 'digest-waiting' });
      const daily = h(
        'div',
        { class: 'mail-digest', 'data-setting': 'digest' },
        h('label', { class: 'setting-label', for: at.id }, t('The e-mail a day comes at')),
        at,
        zone,
        waiting,
      );
      // what is shown of the e-mail a day: only where a kind is collected, with its time zone, and how many wait for it
      function refresh() {
        const settings = me.settings || {};
        daily.hidden = !choices.some((choice) => choice.value === 'digest');
        zone.textContent = t('In the time zone {zone}.', { zone: settings.digest_zone || me.mail.zone || '' });
        const n = me.mail.collected || 0;
        waiting.hidden = !n;
        if (n)
          waiting.textContent = tn(
            n,
            '1 e-mail waits for the next one, on {time}.',
            '{n} e-mails wait for the next one, on {time}.',
            {
              time: fmtDate(me.mail.next),
            },
          );
      }
      refresh();
      const address = me.mail.address;
      rows.push(
        h(
          'div',
          { class: 'setting', 'data-setting': 'mail' },
          h('p', { class: 'setting-label' }, t('E-mails')),
          h(
            'div',
            { class: 'mail-kinds' },
            kinds.map(([, label], i) => [h('label', { for: choices[i].id }, label), choices[i]]),
          ),
          h(
            'p',
            { class: 'muted small', 'data-info': 'mail-address' },
            address
              ? me.source === 'header'
                ? t(
                    'They go to {address}, the address your sign-in names, while you sign in at least once in 30 days.',
                    { address },
                  )
                : t('They go to {address}.', { address })
              : me.local
                ? t('Your account has no e-mail address, so you get none. An administrator adds one under “Users”.')
                : t('Camus knows no e-mail address of yours for the way you sign in, so you get none.'),
          ),
          daily,
        ),
      );
    }
    return h(
      'section',
      { class: 'card settings' },
      h(
        'header',
        { class: 'card-head' },
        h('h3', {}, t('Settings')),
        h('small', { class: 'muted' }, t('Saved with your account; they apply wherever you sign in.')),
      ),
      h('div', { class: 'card-pad' }, rows),
    );
  }

  // The second factors of the password: passkeys, added with the current password and made by the browser, which also
  // sign in alone; and an authenticator app, set up with the current password and the first code of the app, which
  // brings the recovery codes, shown once. The current password takes either away, unless it is the last second factor
  // of an account that needs one. Two cards: the passkeys and the app.
  function secondFactorCards() {
    const keysCard = h('section', { class: 'card', 'data-card': 'passkeys' });
    const card = h('section', { class: 'card', 'data-card': 'second-factor' });
    async function draw() {
      let status;
      try {
        status = await api.secondFactor();
      } catch (e) {
        ui.reportError(e, t('Loading the second factor'));
        return;
      }
      drawPasskeys(status);
      drawApp(status);
    }

    function drawPasskeys(status) {
      const need = STRENGTH[status.needs] || 0;
      // a passkey counts for what the account needs where it stays on its device or need allows a synced one
      const counts = (key) => need < STRENGTH.device_bound || !key.synced;
      const appCounts = need < STRENGTH.phishing_resistant && status.set_up;
      // the last second factor that counts stays, where the account needs one
      const last = (key) =>
        need > 0 && counts(key) && !appCounts && !status.passkeys.some((other) => other.id !== key.id && counts(other));
      const missing = need >= STRENGTH.phishing_resistant && !status.passkeys.some(counts);
      keysCard.hidden = status.setting === 'off' && !status.passkeys.length;
      clear(keysCard).append(
        h('header', { class: 'card-head' }, h('h3', {}, t('Passkeys'))),
        h(
          'div',
          { class: 'card-pad' },
          missing
            ? h(
                'p',
                { class: 'banner warn' },
                need >= STRENGTH.device_bound
                  ? t(
                      'Your account needs a passkey that stays on its device, such as a security key. You add it at your next sign-in, or now.',
                    )
                  : t('Your account needs a passkey. You add it at your next sign-in, or now.'),
              )
            : null,
          h(
            'p',
            {},
            t(
              'With a passkey you sign in without your password: your phone, your computer or a security key keeps it and asks for your PIN, fingerprint or face. Nobody can phish it, and it is the second factor of your password as well.',
            ),
          ),
          status.passkeys.length
            ? h(
                'ul',
                { class: 'passkeys' },
                status.passkeys.map((key) =>
                  h(
                    'li',
                    {},
                    h(
                      'div',
                      {},
                      h('strong', {}, key.name),
                      ' ',
                      h(
                        'span',
                        {
                          class: 'chip',
                          title: key.synced
                            ? t('Your password manager or your phone copies it to your other devices.')
                            : t('It never leaves its device.'),
                        },
                        key.synced ? t('Synced') : t('On one device'),
                      ),
                      h(
                        'div',
                        { class: 'muted small' },
                        key.last_used
                          ? t('Added on {date}, last used on {used}.', {
                              date: fmtDate(key.created),
                              used: fmtDate(key.last_used),
                            })
                          : t('Added on {date}, not used yet.', { date: fmtDate(key.created) }),
                      ),
                    ),
                    h(
                      'button',
                      {
                        type: 'button',
                        class: 'btn small',
                        disabled: last(key),
                        title: last(key) ? t('Your account needs it as its second factor.') : null,
                        onclick: () => removePasskey(key),
                      },
                      t('Remove …'),
                    ),
                  ),
                ),
              )
            : null,
          api.passkeysWork
            ? null
            : h('p', { class: 'muted small' }, t('This browser cannot use passkeys at this address.')),
        ),
        h(
          'footer',
          {},
          status.setting !== 'off' && api.passkeysWork
            ? h(
                'button',
                { type: 'button', class: ['btn', !status.passkeys.length && 'primary'], onclick: () => addPasskey() },
                t('Add a passkey …'),
              )
            : null,
        ),
      );
    }

    // What the app is to the account: set up or not, besides its passkeys or alone.
    function appText(status) {
      const keys = status.passkeys.length > 0;
      if (status.set_up)
        return keys
          ? t('Set up on {date}. A sign-in with your password needs a code of it or one of your passkeys as well.', {
              date: fmtDate(status.since),
            })
          : t('Set up on {date}. A sign-in with your password needs a code of your authenticator app as well.', {
              date: fmtDate(status.since),
            });
      if (status.setting === 'off') return t('Second factors are switched off here.');
      return keys
        ? t(
            'Not set up. Besides your passkeys, an authenticator app on your phone can be the second factor of your password.',
          )
        : t(
            'Not set up. With an authenticator app on your phone, a sign-in with your password needs a code of it as well, so that your password alone is not enough.',
          );
    }

    function drawApp(status) {
      const need = STRENGTH[status.needs] || 0;
      // the app is the only second factor of an account that needs one
      const only = need === STRENGTH.two_factors && !status.passkeys.length;
      clear(card).append(
        h('header', { class: 'card-head' }, h('h3', {}, t('Authenticator app'))),
        h(
          'div',
          { class: 'card-pad' },
          need === STRENGTH.two_factors && !status.set_up && !status.passkeys.length
            ? h(
                'p',
                { class: 'banner warn' },
                t(
                  'Your account needs a second factor: a passkey or an authenticator app. You set it up at your next sign-in, or now.',
                ),
              )
            : null,
          h('p', {}, appText(status)),
          status.set_up
            ? h(
                'p',
                { class: 'muted small' },
                tn(status.recovery_codes, '{n} recovery code left.', '{n} recovery codes left.'),
              )
            : null,
          need >= STRENGTH.phishing_resistant
            ? h(
                'p',
                { class: 'muted small' },
                t('Your account needs a passkey: the codes of an app do not count for it.'),
              )
            : status.set_up && only
              ? h(
                  'p',
                  { class: 'muted small' },
                  t('Your account needs a second factor. You can set up a new app, but not go without one.'),
                )
              : null,
        ),
        h(
          'footer',
          {},
          status.set_up && !only
            ? h(
                'button',
                { type: 'button', class: 'btn', onclick: () => remove(status.passkeys.length > 0) },
                t('Remove …'),
              )
            : null,
          status.setting !== 'off' && need < STRENGTH.phishing_resistant
            ? h(
                'button',
                {
                  type: 'button',
                  class: ['btn', !status.set_up && !status.passkeys.length && 'primary'],
                  onclick: () => setUp(status.set_up),
                },
                status.set_up ? t('Set up a new app …') : t('Set up an app …'),
              )
            : null,
        ),
      );
    }

    // Enter in the field of a step does what its last button does, as in a form.
    function submitsOnEnter(input, dlg) {
      input.addEventListener('keydown', (e) => {
        if (e.key !== 'Enter') return;
        e.preventDefault();
        dlg.foot.querySelector('.btn:last-child')?.click();
      });
    }

    // A dialog that asks for the current password first: what it says (intro), the label and kind of its button, and
    // what it does then with the password.
    function passwordStep(dlg, { intro, label, kind, then }) {
      const password = h('input', { type: 'password', autocomplete: 'current-password' });
      submitsOnEnter(password, dlg);
      const error = h('p', { class: 'banner error', role: 'alert', hidden: true });
      clear(dlg.body).append(h('p', {}, intro), h('label', { class: 'stack' }, t('Current password'), password), error);
      dlg.setActions([
        { label: t('Cancel'), onClick: (close) => close(null) },
        {
          label,
          kind,
          onClick: async () => {
            error.hidden = true;
            try {
              await then(password.value);
            } catch (e) {
              if (!(e instanceof api.ApiError)) throw e;
              error.textContent = e.message;
              error.hidden = false;
            }
          },
        },
      ]);
      password.focus();
    }

    function setUp(replaces) {
      const dlg = ui.modal({ title: t('Set up an authenticator app') });
      passwordStep(dlg, {
        intro: replaces
          ? t('The new app replaces the one you have, and you get new recovery codes. Your password confirms it.')
          : t(
              'You need an authenticator app on your phone, such as Microsoft Authenticator, Google Authenticator or 1Password. Your password confirms that it is you.',
            ),
        label: t('Continue'),
        kind: 'primary',
        then: async (password) => scan(dlg, await api.beginSecondFactor(password)),
      });
    }

    // The app reads the QR code (or the key typed in); its first code ends setting it up.
    function scan(dlg, setup) {
      const code = h('input', {
        type: 'text',
        inputmode: 'numeric',
        autocomplete: 'one-time-code',
        spellcheck: 'false',
      });
      submitsOnEnter(code, dlg);
      const error = h('p', { class: 'banner error', role: 'alert', hidden: true });
      clear(dlg.body).append(
        h('p', {}, t('Scan this code with the app.')),
        h('img', { class: 'qr', src: setup.qr, alt: t('QR code for the authenticator app'), width: 200, height: 200 }),
        h(
          'p',
          { class: 'muted small' },
          t('Or type this key into the app:'),
          ' ',
          h('code', {}, setup.secret.replace(/(.{4})(?=.)/g, '$1 ')),
        ),
        h('label', { class: 'stack' }, t('Then enter the code the app shows now.'), code),
        error,
      );
      dlg.setActions([
        { label: t('Cancel'), onClick: (close) => close(null) },
        {
          label: t('Set up'),
          kind: 'primary',
          onClick: async () => {
            error.hidden = true;
            try {
              const done = await api.confirmSecondFactor(setup.token, code.value.trim());
              recoveryCodes(dlg, done.recovery_codes);
            } catch (e) {
              if (!(e instanceof api.ApiError)) throw e;
              error.textContent = e.message;
              error.hidden = false;
              code.value = '';
              dlg.focus(code);
            }
          },
        },
      ]);
      code.focus();
    }

    // The recovery codes of the new app, shown this once.
    function recoveryCodes(dlg, codes) {
      clear(dlg.body).append(
        h(
          'p',
          {},
          t(
            'The app is set up. These are your recovery codes: keep them in a safe place, apart from your phone. Without your app, each of them signs you in once. They are shown only now.',
          ),
        ),
        h(
          'ol',
          { class: 'recovery-codes' },
          codes.map((code) => h('li', {}, h('code', {}, code))),
        ),
      );
      dlg.setActions([
        {
          label: t('Copy the codes'),
          onClick: async () => {
            if (await copyText(codes.join('\n'))) ui.toast(t('Copied.'), 'success');
          },
        },
        {
          label: t('I have kept them'),
          kind: 'primary',
          onClick: (close) => {
            close(null);
            ui.toast(t('The authenticator app is set up.'), 'success');
            draw();
          },
        },
      ]);
    }

    // keys: whether passkeys stay as the second factor
    function remove(keys) {
      const dlg = ui.modal({ title: t('Remove the authenticator app') });
      passwordStep(dlg, {
        intro: keys
          ? t(
              'Then your passkeys are the second factor of your password, and your recovery codes no longer count. Your password confirms it.',
            )
          : t(
              'Then your password alone signs you in again, and your recovery codes no longer count. Your password confirms it.',
            ),
        label: t('Remove'),
        kind: 'danger',
        then: async (password) => {
          await api.removeSecondFactor(password);
          dlg.close(null);
          ui.toast(t('The authenticator app is removed.'), 'success');
          draw();
        },
      });
    }

    // A passkey: the password confirms it, then the browser makes it, which asks where to keep it.
    function addPasskey() {
      const dlg = ui.modal({ title: t('Add a passkey') });
      passwordStep(dlg, {
        intro: t(
          'Your password confirms that it is you. Then your browser asks where to keep the passkey: on this device, on your phone or on a security key.',
        ),
        label: t('Continue'),
        kind: 'primary',
        then: async (password) => namePasskey(dlg, await api.beginPasskey(password)),
      });
    }

    // The name of the new passkey; its button has the browser make it (a click: browsers make one only for one).
    function namePasskey(dlg, offer) {
      const name = h('input', { type: 'text', maxlength: 64, placeholder: t('YubiKey, iPhone …') });
      submitsOnEnter(name, dlg);
      const error = h('p', { class: 'banner error', role: 'alert', hidden: true });
      clear(dlg.body);
      // hints asks the browser for a security key: what an account gets that needs a passkey staying on its device
      if ((offer.options.hints || []).includes('security-key'))
        dlg.body.append(
          h(
            'p',
            { class: 'banner warn' },
            t('Your account needs a passkey that stays on its device, such as a security key.'),
          ),
        );
      dlg.body.append(h('label', { class: 'stack' }, t('Name of the passkey'), name), error);
      const fail = (message) => {
        error.textContent = message;
        error.hidden = false;
      };
      dlg.setActions([
        { label: t('Cancel'), onClick: (close) => close(null) },
        {
          label: t('Add passkey'),
          kind: 'primary',
          onClick: async () => {
            error.hidden = true;
            let credential;
            try {
              credential = await api.makePasskey(offer.options);
            } catch (e) {
              fail(api.passkeyRefused(e));
              return;
            }
            try {
              await api.addPasskey(offer.token, credential, name.value.trim());
            } catch (e) {
              if (!(e instanceof api.ApiError)) throw e;
              // the server has seen the passkey: what is left is to start again
              fail(e.message);
              dlg.setActions([{ label: t('Close'), onClick: (close) => close(null) }]);
              return;
            }
            dlg.close(null);
            ui.toast(t('The passkey is added.'), 'success');
            draw();
          },
        },
      ]);
      name.focus();
    }

    function removePasskey(key) {
      const dlg = ui.modal({ title: t('Remove the passkey') });
      passwordStep(dlg, {
        intro: t(
          '“{name}” no longer signs you in. Remove it from your device as well, in your password manager or the settings of your browser. Your password confirms it.',
          { name: key.name },
        ),
        label: t('Remove'),
        kind: 'danger',
        then: async (password) => {
          await api.removePasskey(key.id, password);
          dlg.close(null);
          ui.toast(t('The passkey is removed.'), 'success');
          draw();
        },
      });
    }

    draw();
    return [keysCard, card];
  }

  // ---- Sessions ----

  // What browser on which system signed a session in, as far as its User-Agent tells.
  function browserOf(agent) {
    const text = agent || '';
    const browser = /Edg\//.test(text)
      ? 'Edge'
      : /Firefox\//.test(text)
        ? 'Firefox'
        : /OPR\//.test(text)
          ? 'Opera'
          : /Chrome\//.test(text)
            ? 'Chrome'
            : /Safari\//.test(text)
              ? 'Safari'
              : '';
    const system = /iPhone/.test(text)
      ? 'iPhone'
      : /iPad/.test(text)
        ? 'iPad'
        : /Android/.test(text)
          ? 'Android'
          : /Macintosh|Mac OS X/.test(text)
            ? 'macOS'
            : /Windows/.test(text)
              ? 'Windows'
              : /CrOS/.test(text)
                ? 'ChromeOS'
                : /Linux/.test(text)
                  ? 'Linux'
                  : '';
    if (browser && system) return t('{browser} on {system}', { browser, system });
    return browser || system || t('An unknown browser');
  }

  // How a session was signed in: with the password, a passkey or through a provider (its title).
  const wayOf = (session) =>
    session.via === 'password' ? t('Password') : session.via === 'passkey' ? t('Passkey') : session.title;

  // A time without a request in words, from seconds (a whole number of minutes).
  const idleText = (seconds) =>
    seconds % 3600 === 0
      ? tn(seconds / 3600, '{n} hour', '{n} hours')
      : tn(Math.round(seconds / 60), '{n} minute', '{n} minutes');

  // The sessions of an account as a list: the browser, how and when it signed in, its last request and when it ends
  // without another, and a button that ends it (end(session)); the session the UI works in is marked and has none.
  function sessionItems(sessions, end) {
    return h(
      'ul',
      { class: 'sessions' },
      sessions.map((session) =>
        h(
          'li',
          { 'data-session': session.id },
          h(
            'div',
            {},
            h('strong', { title: session.agent }, browserOf(session.agent)),
            ' ',
            session.current ? h('span', { class: 'chip ok' }, t('This session')) : null,
            ' ',
            h(
              'span',
              { class: 'chip' },
              session.mfa ? t('{way} and a second factor', { way: wayOf(session) }) : wayOf(session),
            ),
            h(
              'div',
              { class: 'muted small' },
              t('Signed in on {date} from {ip}.', { date: fmtDate(session.started), ip: session.ip }),
              ' ',
              t('Last request on {date} from {ip}; without another it ends on {ends}.', {
                date: fmtDate(session.seen),
                ip: session.seen_ip,
                ends: fmtDate(session.ends),
              }),
            ),
          ),
          session.current
            ? null
            : h('button', { type: 'button', class: 'btn small', onclick: () => end(session) }, t('End')),
        ),
      ),
    );
  }

  // The sessions of the account that is signed in: where else it is, and ending them.
  function sessionsCard() {
    const card = h('section', { class: 'card', 'data-card': 'sessions' });
    async function end(action, done) {
      try {
        await action();
        ui.toast(done, 'success');
      } catch (e) {
        if (!(e instanceof api.ApiError)) throw e;
        ui.toast(e.message, 'error');
      }
      draw();
    }
    async function draw() {
      let answer;
      try {
        answer = await api.sessions();
      } catch (e) {
        ui.reportError(e, t('Loading the sessions'));
        return;
      }
      const others = answer.sessions.filter((session) => !session.current);
      clear(card).append(
        h('header', { class: 'card-head' }, h('h3', {}, t('Sessions'))),
        h(
          'div',
          { class: 'card-pad' },
          h(
            'p',
            {},
            t(
              'Where you are signed in. A session ends when you sign out there, after {idle} without a request, or when you end it here.',
              { idle: idleText(answer.idle) },
            ),
          ),
          sessionItems(answer.sessions, (session) =>
            end(() => api.endSession(session.id), t('The session has ended.')),
          ),
        ),
        h(
          'footer',
          {},
          others.length
            ? h(
                'button',
                {
                  type: 'button',
                  class: 'btn',
                  'data-act': 'end-others',
                  onclick: () => end(() => api.endOtherSessions(), t('Your other sessions have ended.')),
                },
                t('End all other sessions'),
              )
            : null,
        ),
      );
    }
    draw();
    return card;
  }

  // ---- API tokens ----

  // The API tokens of an account as a list: its name, its roles, whether it only reads and the sites it is limited to,
  // when it was made, until when it counts and its last request, and a button that revokes it (revoke(token)).
  function tokenItems(tokens, revoke) {
    return h(
      'ul',
      { class: 'tokens' },
      tokens.map((token) =>
        h(
          'li',
          { 'data-token': token.id },
          h(
            'div',
            {},
            h('strong', {}, token.name),
            ' ',
            token.expired ? h('span', { class: 'chip deleted' }, t('expired')) : null,
            !token.expired && token.refused ? h('span', { class: 'chip deleted' }, t('refused by the policy')) : null,
            ' ',
            token.roles.map((role) => h('span', { class: 'chip' }, role)),
            token.read_only ? h('span', { class: 'chip' }, t('only reads')) : null,
            token.sites?.length
              ? h('span', { class: 'chip' }, t('only in {sites}', { sites: token.sites.join(', ') }))
              : null,
            token.client
              ? h(
                  'div',
                  { class: 'muted small' },
                  t('An app connected it through OAuth ({host}).', {
                    host: token.client.redirect,
                  }),
                )
              : null,
            h(
              'div',
              { class: 'muted small' },
              token.expired
                ? t('Made on {date}, expired on {expires}.', {
                    date: fmtDate(token.created),
                    expires: fmtDate(token.expires),
                  })
                : t('Made on {date}, counts until {expires}.', {
                    date: fmtDate(token.created),
                    expires: fmtDate(token.expires),
                  }),
              ' ',
              token.last_used
                ? t('Last used on {date} from {ip}.', { date: fmtDate(token.last_used), ip: token.last_ip })
                : t('Not used yet.'),
            ),
          ),
          h('button', { type: 'button', class: 'btn small', onclick: () => revoke(token) }, t('Revoke')),
        ),
      ),
    );
  }

  // Asks whether the token (or the connection of an agent) is to be revoked; true for yes.
  const revokes = (token) =>
    ui.confirmDialog({
      title: token.client ? t('Revoke connection') : t('Revoke token'),
      message: token.client
        ? t('The agent of “{name}” can no longer reach Camus.', { name: token.name })
        : t('Scripts that use “{name}” can no longer reach the API.', { name: token.name }),
      confirmLabel: t('Revoke'),
      danger: true,
    });

  // The agents connected with the account through OAuth (see auth/oauth.go): their apps, whose connection the
  // account revokes here. They connect from the app; the card shows only once there is one.
  function agentsCard() {
    const card = h('section', { class: 'card', 'data-card': 'agents', hidden: true });
    async function revoke(token) {
      if (!(await revokes(token))) return;
      try {
        await api.revokeToken(token.id);
        ui.toast(t('The connection is revoked.'), 'success');
      } catch (e) {
        if (!(e instanceof api.ApiError)) throw e;
        ui.toast(e.message, 'error');
      }
      draw();
    }
    async function draw() {
      let answer;
      try {
        answer = await api.tokens();
      } catch (e) {
        ui.reportError(e, t('Loading the connected agents'));
        return;
      }
      const agents = answer.tokens.filter((token) => token.client);
      card.hidden = !agents.length;
      clear(card).append(
        h('header', { class: 'card-head' }, h('h3', {}, t('Connected agents'))),
        h(
          'div',
          { class: 'card-pad' },
          h(
            'p',
            {},
            t(
              'These apps work with Camus in your name through its MCP server, with what you allowed them when you connected them, until you revoke them.',
            ),
          ),
          tokenItems(agents, revoke),
        ),
      );
    }
    draw();
    return card;
  }

  // The API tokens of the account that is signed in: those it has, and making a new one, which its password confirms
  // (an account without one: its sign-in, which is recent enough).
  function tokensCard(me) {
    const card = h('section', { class: 'card', 'data-card': 'tokens', hidden: true });
    async function revoke(token) {
      if (!(await revokes(token))) return;
      try {
        await api.revokeToken(token.id);
        ui.toast(t('The token is revoked.'), 'success');
      } catch (e) {
        if (!(e instanceof api.ApiError)) throw e;
        ui.toast(e.message, 'error');
      }
      draw();
    }

    function create(answer) {
      const dlg = ui.modal({ title: t('New API token') });
      const name = h('input', { type: 'text', maxlength: 64, placeholder: t('Backup, deployment, …') });
      const boxes = answer.roles.map((role) =>
        h(
          'label',
          { class: 'check' },
          h('input', { type: 'checkbox', 'data-role': role, checked: role === 'editor' }),
          ' ',
          role,
        ),
      );
      const choices = [...new Set([7, 30, 90, 365, answer.days])].filter((n) => n <= answer.days).sort((a, b) => a - b);
      const days = h(
        'select',
        {},
        choices.map((n) => h('option', { value: n }, tn(n, '{n} day', '{n} days'))),
      );
      days.value = String(choices.includes(90) ? 90 : choices[choices.length - 1]);
      const readOnly = h('input', { type: 'checkbox', 'data-read-only': '' });
      // the sites it may be limited to: those the account sees (none chosen: all of them)
      const sites = (answer.sites || []).map((site) =>
        h('label', { class: 'check' }, h('input', { type: 'checkbox', 'data-site': site }), ' ', site),
      );
      const password = me.password ? h('input', { type: 'password', autocomplete: 'current-password' }) : null;
      const error = h('p', { class: 'banner error', role: 'alert', hidden: true });
      dlg.body.append(
        h('label', { class: 'stack' }, t('Name'), name),
        h('fieldset', { class: 'roles' }, h('legend', {}, t('Roles of the token')), boxes),
        h(
          'label',
          { class: 'check' },
          readOnly,
          ' ',
          t('The token only reads'),
          h('span', { class: 'muted small' }, ' ', t('It changes nothing: every request that writes is refused.')),
        ),
        sites.length
          ? h(
              'fieldset',
              { class: 'roles' },
              h('legend', {}, t('Sites of the token')),
              sites,
              h(
                'p',
                { class: 'muted small' },
                t(
                  'None chosen: every site you work in. With some chosen: only those, and it writes nothing outside them, such as into the library.',
                ),
              ),
            )
          : null,
        h('label', { class: 'stack' }, t('Counts for'), days),
        password
          ? h('label', { class: 'stack' }, t('Current password'), password)
          : h(
              'p',
              { class: 'muted small' },
              t('Your sign-in confirms it: if it is older than 15 minutes, sign out and in again first.'),
            ),
        error,
      );
      dlg.setActions([
        { label: t('Cancel'), onClick: (close) => close(null) },
        {
          label: t('Make token'),
          kind: 'primary',
          onClick: async () => {
            error.hidden = true;
            try {
              const made = await api.createToken({
                name: name.value,
                roles: boxes
                  .map((b) => b.querySelector('input'))
                  .filter((i) => i.checked)
                  .map((i) => i.dataset.role),
                days: Number(days.value),
                read_only: readOnly.checked,
                sites: sites
                  .map((b) => b.querySelector('input'))
                  .filter((i) => i.checked)
                  .map((i) => i.dataset.site),
                password: password ? password.value : '',
              });
              shown(dlg, made.token);
              draw();
            } catch (e) {
              if (!(e instanceof api.ApiError)) throw e;
              error.textContent = e.message;
              error.hidden = false;
            }
          },
        },
      ]);
      name.focus();
    }

    // The token appears exactly once: copyable, with what a script does with it.
    function shown(dlg, token) {
      clear(dlg.body).append(
        h('p', {}, t('Your new token:')),
        h('code', { class: 'temp-password', 'data-token-value': '' }, token),
        h(
          'p',
          { class: 'muted' },
          t('It is shown only now and stored nowhere. A script sends it with every request to the API:'),
        ),
        h('pre', { class: 'small' }, 'Authorization: Bearer ' + token),
      );
      dlg.setActions([
        {
          label: t('Copy'),
          onClick: async () => {
            await copyText(token);
            ui.toast(t('Copied.'), 'success');
          },
        },
        { label: t('Done'), kind: 'primary', onClick: (close) => close(null) },
      ]);
    }

    async function draw() {
      let answer;
      try {
        answer = await api.tokens();
      } catch (e) {
        ui.reportError(e, t('Loading the API tokens'));
        return;
      }
      const scripts = answer.tokens.filter((token) => !token.client); // the agents have a card of their own
      card.hidden = !answer.enabled && !scripts.length;
      // the policy of the sign-in allows the tokens of the account no role (see auth.SignInPolicy.TokenRole)
      const makes = answer.enabled && answer.roles.length > 0;
      clear(card).append(
        h('header', { class: 'card-head' }, h('h3', {}, t('API tokens'))),
        h(
          'div',
          { class: 'card-pad' },
          answer.enabled
            ? h(
                'p',
                {},
                t(
                  'With an API token a script works with the API of Camus in your name: with the roles you give it, until it expires or you revoke it. It opens no pages of Camus and makes no other token.',
                ),
              )
            : h(
                'p',
                { class: 'banner warn' },
                t('API tokens are switched off: yours count for nothing until an administrator switches them on.'),
              ),
          answer.enabled && !makes
            ? h(
                'p',
                { class: 'banner warn' },
                t(
                  'The policy of the sign-in allows your account no API tokens: a token reaches the API without a second factor.',
                ),
              )
            : null,
          scripts.length ? tokenItems(scripts, revoke) : null,
        ),
        h(
          'footer',
          {},
          makes
            ? h(
                'button',
                { type: 'button', class: 'btn', 'data-act': 'new-token', onclick: () => create(answer) },
                t('New token'),
              )
            : null,
        ),
      );
    }
    draw();
    return card;
  }

  async function accountView(root) {
    const me = state.me;
    const forced = !!me.must_change_password;
    root.append(h('div', { class: 'page-head' }, h('h1', {}, t('My account'))));

    if (forced) {
      root.append(
        h(
          'div',
          { class: 'banner warn', role: 'alert' },
          t(
            'Your password must be changed before you can continue. That applies to one-time passwords an administrator has issued.',
          ),
        ),
      );
    }

    const roles = me.roles.length
      ? me.roles.map((r) => h('span', { class: 'chip' }, r))
      : [h('span', { class: 'muted' }, t('none'))];
    root.append(
      h(
        'section',
        { class: 'card' },
        h('header', { class: 'card-head' }, h('h3', {}, t('Signed in as'))),
        h(
          'dl',
          { class: 'facts' },
          h('dt', {}, t('Name')),
          h('dd', {}, me.name || me.user),
          h('dt', {}, t('Username')),
          h('dd', {}, h('code', {}, me.user)),
          h('dt', {}, t('Roles')),
          h('dd', { class: 'row wrap' }, roles),
          h('dt', {}, t('Sign-in')),
          h(
            'dd',
            {},
            me.source === 'local'
              ? me.sign_in && me.sign_in.provider !== 'password'
                ? t('Through {provider}', { provider: me.sign_in.title })
                : t('Built-in sign-in')
              : me.source === 'header'
                ? t('Gateway (single sign-on)')
                : t('Development mode (without sign-in)'),
          ),
        ),
        me.source === 'local'
          ? h('footer', {}, h('button', { type: 'button', class: 'btn', onclick: () => logout() }, t('Sign out')))
          : null,
      ),
    );

    root.append(settingsCard(me));
    if (me.local && !forced) root.append(sessionsCard(), tokensCard(me), agentsCard());

    if (!me.local) {
      root.append(h('p', { class: 'muted' }, t('Password and roles are not managed here but by the sign-in service.')));
      return;
    }
    if (!me.password) {
      root.append(
        h(
          'p',
          { class: 'muted' },
          me.sign_in
            ? t('This account has no password: you sign in through {provider}.', { provider: me.sign_in.title })
            : t('This account has no password: you sign in through a service such as Google.'),
        ),
      );
      return;
    }

    const cur = h('input', { type: 'password', autocomplete: 'current-password', 'aria-label': t('Current password') });
    const n1 = h('input', { type: 'password', autocomplete: 'new-password', 'aria-label': t('New password') });
    const n2 = h('input', {
      type: 'password',
      autocomplete: 'new-password',
      'aria-label': t('Repeat the new password'),
    });
    const msg = h('p', { class: 'banner error', role: 'alert', hidden: true });
    const save = h('button', { type: 'button', class: 'btn primary', onclick: submit }, t('Change password'));
    const show = (text) => {
      msg.textContent = text;
      msg.hidden = !text;
    };

    async function submit() {
      show('');
      if (!cur.value || !n1.value) {
        show(t('Please enter the current and the new password.'));
        return;
      }
      if (n1.value !== n2.value) {
        show(t('The two new passwords are not the same.'));
        return;
      }
      try {
        await ui.busy(save, () => api.changePassword(cur.value, n1.value));
      } catch (e) {
        if (!(e instanceof api.ApiError)) throw e;
        show(e.message);
        return;
      }
      ui.toast(t('Password changed.'), 'success');
      if (forced) {
        location.hash = '#/changes';
        location.reload();
        return;
      } // restart, now with full permissions
      cur.value = n1.value = n2.value = '';
    }

    root.append(
      h(
        'section',
        { class: 'card' },
        h('header', { class: 'card-head' }, h('h3', {}, t('Change password'))),
        h(
          'div',
          { class: 'card-pad' },
          h('label', { class: 'stack' }, t('Current password'), cur),
          h('label', { class: 'stack' }, t('New password'), n1),
          h(
            'p',
            { class: 'muted small' },
            t('At least 10 characters. A whole sentence is better than a word with special characters.'),
          ),
          h('label', { class: 'stack' }, t('Repeat the new password'), n2),
          msg,
        ),
        h('footer', {}, save),
      ),
    );
    if (!forced) root.append(...secondFactorCards());
  }

  Object.assign(C, { logout, revokes, sessionItems, tokenItems });
  C.views.account = accountView;
})();
