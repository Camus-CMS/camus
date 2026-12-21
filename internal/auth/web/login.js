// Login page: a button for each provider (Google, say), which leads there and back; a button for a passkey, which the
// browser asks the person for; or name and password, sent to /_camus/auth/login, and then the redirect. Where the
// account has a second factor, the answer asks for it (second_factor: verify): its passkey, or a code of its app, which
// goes to /_camus/auth/login/code. Where it needs one and has none, the answer brings what it may set up
// (second_factor: setup): a new passkey, or a new app (QR code and key), whose first code signs in, and its recovery
// codes are shown once. A sign-in through a provider that did not work comes back here with the reason
// (?error=…&provider=…).
//
// A forgotten password: ?forgot asks for a link by e-mail (/_camus/auth/forgot, the same answer whether there is such
// an account or not), and the link of the e-mail, ?reset=…, sets the new password (/_camus/auth/reset), with which the
// account then signs in here as always. The link that confirms the address a provider gave, ?through=…, finishes that
// sign-in with its button (/_camus/auth/through), in the browser that signed in.
(function () {
  'use strict';
  const byId = (id) => document.getElementById(id);
  const { t, message } = window.CamusAuth;
  const form = byId('form');
  const error = byId('error');
  const params = new URLSearchParams(location.search);
  const next = params.get('next') || '';

  function show(msg) {
    error.textContent = msg;
    error.hidden = !msg;
  }

  // post sends the body as JSON; the answer is { ok, status, data }.
  async function post(path, body) {
    const res = await fetch(path, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    return { ok: res.ok, status: res.status, data: await res.json().catch(() => ({})) };
  }

  const failed = (data) => (data.error ? message(data.error) : t('Sign-in did not work.'));

  // showIn shows msg in the element of the id, or hides it without one.
  function showIn(id, msg) {
    byId(id).textContent = msg;
    byId(id).hidden = !msg;
  }

  // Passkeys (WebAuthn). The options of the server carry their binary values in base64url, and so does the answer of
  // the browser that goes back.
  const passkeys = !!(window.PublicKeyCredential && navigator.credentials);
  const fromB64 = (s) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0));
  const toB64 = (buffer) =>
    btoa(String.fromCharCode(...new Uint8Array(buffer)))
      .replace(/\+/g, '-')
      .replace(/\//g, '_')
      .replace(/=+$/, '');
  const refs = (list) => (list || []).map((c) => ({ ...c, id: fromB64(c.id) }));

  function answerOf(credential) {
    const reply = credential.response;
    const response = { clientDataJSON: toB64(reply.clientDataJSON) };
    if (reply.attestationObject) {
      response.attestationObject = toB64(reply.attestationObject);
      response.transports = reply.getTransports ? reply.getTransports() : [];
    } else {
      response.authenticatorData = toB64(reply.authenticatorData);
      response.signature = toB64(reply.signature);
      response.userHandle = reply.userHandle ? toB64(reply.userHandle) : '';
    }
    return { id: credential.id, type: credential.type, response };
  }

  async function createPasskey(options) {
    const publicKey = {
      ...options,
      challenge: fromB64(options.challenge),
      user: { ...options.user, id: fromB64(options.user.id) },
      excludeCredentials: refs(options.excludeCredentials),
    };
    return answerOf(await navigator.credentials.create({ publicKey }));
  }

  async function getPasskey(options) {
    const publicKey = {
      ...options,
      challenge: fromB64(options.challenge),
      allowCredentials: refs(options.allowCredentials),
    };
    return answerOf(await navigator.credentials.get({ publicKey }));
  }

  // Why the browser gave no passkey: cancelled (or timed out: browsers do not tell the two apart), one the account has
  // already, or not at this address.
  function passkeyRefused(e) {
    switch (e && e.name) {
      case 'NotAllowedError':
      case 'AbortError':
        return t('The passkey was cancelled or took too long.');
      case 'InvalidStateError':
        return t('This passkey is added already.');
      case 'SecurityError':
        return t('Passkeys do not work at this address.');
      default:
        return t('The browser could not use a passkey.');
    }
  }

  // Why a sign-in through a provider ended here (the reasons of auth.Reason…).
  function refusal(reason, provider) {
    switch (reason) {
      case 'not_invited':
        return t('There is no account for you yet. Please ask an administrator to invite you.');
      case 'not_allowed':
        return t('This {provider} account may not sign in here. Please use the account of your organization.', {
          provider,
        });
      case 'locked':
        return t('Your account is locked. Please contact an administrator.');
      case 'cancelled':
        return t('Sign-in was cancelled.');
      case 'second_factor':
        return t('{provider} signed you in without the second factor your account needs here.', { provider });
      case 'sent':
        return t(
          '{provider} does not confirm e-mail addresses, so we sent a link to the address it gave. Open it in this browser within 30 minutes to finish signing in.',
          {
            provider,
          },
        );
      default:
        return t('Signing in through {provider} did not work. Please try again.', { provider });
    }
  }

  // A sign-in with a passkey alone: the browser asks for any passkey of the person for this address.
  async function passkeySignIn(button) {
    show('');
    byId('refused').hidden = true;
    button.disabled = true;
    try {
      const begun = await post('/_camus/auth/passkey/begin', {});
      if (!begun.ok) {
        show(failed(begun.data));
        return;
      }
      let credential;
      try {
        credential = await getPasskey(begun.data.options);
      } catch (e) {
        show(passkeyRefused(e));
        return;
      }
      const done = await post('/_camus/auth/passkey/login', { token: begun.data.token, credential, next });
      if (!done.ok) {
        show(failed(done.data));
        return;
      }
      location.assign(done.data.redirect || '/_camus/ui/');
    } catch {
      show(t('No connection to the server.'));
    } finally {
      button.disabled = false;
    }
  }

  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    show('');
    const username = byId('username').value.trim();
    const password = byId('password').value;
    if (!username || !password) {
      show(t('Please enter your name and password.'));
      return;
    }
    byId('submit').disabled = true;
    try {
      const { ok, data } = await post('/_camus/auth/login', { username, password, next });
      if (!ok) {
        show(failed(data));
        byId('password').value = '';
        byId('password').focus();
        return;
      }
      if (data.second_factor === 'verify') secondStep(data, false);
      else if (data.second_factor === 'setup') secondStep(data, true);
      else location.assign(data.redirect || '/_camus/ui/');
    } catch {
      show(t('No connection to the server.'));
    } finally {
      byId('submit').disabled = false;
    }
  });

  // The second step: the passkey and the code of the app the account has, or, with setup, a passkey or an app to set
  // up first (whose first code it is then). What the browser cannot use is left out.
  let token = '';
  let passkey = null; // the offer of the server: { token, options }
  function secondStep(data, setup) {
    form.hidden = byId('providers').hidden = byId('or').hidden = byId('refused').hidden = true;
    byId('intro').hidden = true;
    byId('setup-intro').hidden = !setup;
    passkey = passkeys && data.passkey ? data.passkey : null;
    const app = setup ? data.app : data.code;
    if (passkey) {
      byId('passkey-step').hidden = false;
      byId('passkey-intro').hidden = setup;
      byId('passkey-new').hidden = !setup;
      byId('device-bound').hidden = !data.device_bound;
      byId('passkey-use').textContent = setup ? t('Set up a passkey') : t('Use your passkey');
      byId('passkey-use').focus();
    }
    if (app) {
      byId('code-or').hidden = !passkey;
      askForCode(app.token, setup ? app : null, !passkey);
    }
    if (!passkey && !app) {
      byId('passkey-step').hidden = false;
      byId('passkey-intro').hidden = byId('passkey-use').hidden = true;
      showPasskeyError(t('Your account needs a passkey, which this browser cannot use here.'));
    }
  }

  function showPasskeyError(msg) {
    byId('passkey-error').textContent = msg;
    byId('passkey-error').hidden = !msg;
  }

  // Once the server has seen the answer of the passkey, its offer is used up: what is left is to start again.
  function startAgain() {
    const button = byId('passkey-use');
    button.textContent = t('Start again');
    button.onclick = () => location.reload();
  }

  byId('passkey-use').addEventListener('click', async (e) => {
    if (!passkey || e.currentTarget.onclick) return;
    const setup = !byId('passkey-new').hidden;
    showPasskeyError('');
    e.currentTarget.disabled = true;
    try {
      let credential;
      try {
        credential = setup ? await createPasskey(passkey.options) : await getPasskey(passkey.options);
      } catch (err) {
        showPasskeyError(passkeyRefused(err));
        return;
      }
      const body = { token: passkey.token, credential, next };
      if (setup) body.name = byId('passkey-name').value.trim();
      const done = await post(setup ? '/_camus/auth/passkey/second/new' : '/_camus/auth/passkey/second', body);
      if (!done.ok) {
        showPasskeyError(failed(done.data));
        startAgain();
        return;
      }
      location.assign(done.data.redirect || '/_camus/ui/');
    } catch {
      showPasskeyError(t('No connection to the server.'));
    } finally {
      byId('passkey-use').disabled = false;
    }
  });

  // The code of the app, or, with setup, the app to set up (whose first code it is then); focus: the field gets it.
  function askForCode(sealed, setup, focus) {
    token = sealed;
    byId('app-setup').hidden = !setup;
    if (setup) {
      byId('qr').src = setup.qr;
      byId('qr').alt = t('QR code for the authenticator app');
      byId('secret').textContent = setup.secret.replace(/(.{4})(?=.)/g, '$1 ');
      byId('code-intro').textContent = t('Then enter the code the app shows now.');
    }
    byId('recovery-hint').hidden = !!setup;
    byId('code-form').hidden = false;
    if (focus) byId('code').focus();
  }

  function showCodeError(msg) {
    byId('code-error').textContent = msg;
    byId('code-error').hidden = !msg;
  }

  byId('code-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    showCodeError('');
    const code = byId('code').value.trim();
    if (!code) {
      showCodeError(t('Please enter the code.'));
      return;
    }
    byId('code-submit').disabled = true;
    try {
      const { ok, data } = await post('/_camus/auth/login/code', { token, code, next });
      if (!ok) {
        showCodeError(failed(data));
        byId('code').value = '';
        byId('code').focus();
        return;
      }
      if (data.recovery_codes) showRecoveryCodes(data.recovery_codes, data.redirect);
      else location.assign(data.redirect || '/_camus/ui/');
    } catch {
      showCodeError(t('No connection to the server.'));
    } finally {
      byId('code-submit').disabled = false;
    }
  });

  // The recovery codes of an app set up just now, shown this once before the sign-in goes on.
  function showRecoveryCodes(codes, redirect) {
    byId('app-setup').hidden = byId('code-form').hidden = true;
    byId('setup-intro').hidden = byId('passkey-step').hidden = byId('code-or').hidden = true;
    const list = byId('recovery-codes');
    for (const code of codes) {
      const item = document.createElement('li');
      item.textContent = code;
      list.append(item);
    }
    byId('recovery').hidden = false;
    byId('copy').addEventListener('click', async () => {
      try {
        await navigator.clipboard.writeText(codes.join('\n'));
        byId('copy').textContent = t('Copied');
      } catch {
        byId('copy').hidden = true;
      }
    });
    byId('continue').addEventListener('click', () => location.assign(redirect || '/_camus/ui/'));
    byId('continue').focus();
  }

  // The modes of a forgotten password, instead of the sign-in: asking for the link, and setting the password with it.
  const forgotMode = params.has('forgot');
  const resetToken = params.get('reset') || '';
  if (forgotMode || resetToken) {
    form.hidden = byId('intro').hidden = true;
    byId('title').textContent = t('A new password');
    byId('back').hidden = false;
  }

  if (forgotMode) {
    byId('forgot-form').hidden = false;
    byId('forgot-name').focus();
  }

  byId('forgot-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    showIn('forgot-error', '');
    const name = byId('forgot-name').value.trim();
    if (!name) {
      showIn('forgot-error', t('Please enter your name or e-mail address.'));
      return;
    }
    byId('forgot-submit').disabled = true;
    try {
      const { ok, data } = await post('/_camus/auth/forgot', { name, lang: window.CamusAuth.lang });
      if (!ok) {
        showIn('forgot-error', data.error ? message(data.error) : t('No connection to the server.'));
        return;
      }
      byId('forgot-form').hidden = true;
      byId('forgot-sent').hidden = false;
    } catch {
      showIn('forgot-error', t('No connection to the server.'));
    } finally {
      byId('forgot-submit').disabled = false;
    }
  });

  // A link that is not valid (any more): what is left is to ask for a new one.
  function linkGone(data) {
    byId('reset-form').hidden = true;
    showIn('refused', data.error ? message(data.error) : t('No connection to the server.'));
    byId('again').hidden = false;
  }

  async function startReset() {
    try {
      const { ok, data } = await post('/_camus/auth/reset/check', { token: resetToken });
      if (!ok) {
        linkGone(data);
        return;
      }
      byId('reset-intro').textContent = t('Choose the new password for {user}.', { user: data.username });
      byId('reset-username').value = data.username;
      byId('reset-form').hidden = false;
      byId('new-password').focus();
    } catch {
      linkGone({});
    }
  }
  if (resetToken) startReset();

  // The link that confirms the address a provider gave: whose it is, and its button, which finishes the sign-in.
  const throughToken = params.get('through') || '';
  async function startThrough() {
    try {
      const { ok, data } = await post('/_camus/auth/through/check', { token: throughToken });
      if (!ok) {
        showIn('refused', data.error ? message(data.error) : t('No connection to the server.'));
        return;
      }
      byId('through-intro').textContent = t('Sign in as {email} with {provider}?', data);
      byId('through').hidden = false;
      byId('through-submit').focus();
    } catch {
      showIn('refused', t('No connection to the server.'));
    }
  }
  if (throughToken) {
    form.hidden = byId('intro').hidden = true;
    byId('title').textContent = t('Confirm your address');
    byId('back').hidden = false;
    startThrough();
  }

  byId('through-submit').addEventListener('click', async () => {
    byId('through-submit').disabled = true;
    try {
      const { ok, data } = await post('/_camus/auth/through', { token: throughToken });
      if (!ok) {
        byId('through').hidden = true;
        showIn('refused', data.error ? message(data.error) : t('No connection to the server.'));
        return;
      }
      location.assign(data.redirect || '/_camus/ui/');
    } catch {
      showIn('refused', t('No connection to the server.'));
    } finally {
      byId('through-submit').disabled = false;
    }
  });

  byId('reset-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    showIn('reset-error', '');
    const password = byId('new-password').value;
    if (!password) {
      showIn('reset-error', t('Please enter the new password.'));
      return;
    }
    if (password !== byId('repeat-password').value) {
      showIn('reset-error', t('The two passwords are not the same.'));
      return;
    }
    byId('reset-submit').disabled = true;
    try {
      const { ok, status, data } = await post('/_camus/auth/reset', { token: resetToken, password });
      if (status === 410) {
        linkGone(data);
        return;
      }
      if (!ok) {
        showIn('reset-error', data.error ? message(data.error) : t('No connection to the server.'));
        return;
      }
      // Set: the sign-in, with the name filled in (the link is used up, and leaves the address).
      history.replaceState(null, '', location.pathname);
      byId('reset-form').hidden = byId('back').hidden = true;
      byId('title').textContent = t('Sign in');
      form.hidden = byId('intro').hidden = byId('reset-done').hidden = false;
      byId('username').value = data.username;
      byId('password').focus();
    } catch {
      showIn('reset-error', t('No connection to the server.'));
    } finally {
      byId('reset-submit').disabled = false;
    }
  });

  function render(info) {
    if (forgotMode || resetToken || throughToken) return; // no sign-in on these pages
    byId('forgot-link').hidden = !info.password_reset;
    byId('setup').hidden = !info.setup_required;
    const all = info.providers || [];
    const providers = all.filter((p) => p.kind === 'redirect');
    const box = byId('providers');
    for (const p of providers) {
      const link = document.createElement('a');
      link.className = 'provider';
      link.href = p.start + (next ? '?next=' + encodeURIComponent(next) : '');
      link.textContent = t('Sign in with {provider}', { provider: p.title });
      box.append(link);
    }
    const withPasskey = passkeys && all.some((p) => p.kind === 'passkey');
    if (withPasskey) {
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'provider';
      button.textContent = t('Sign in with a passkey');
      button.addEventListener('click', () => passkeySignIn(button));
      box.append(button);
    }
    if (providers.length || withPasskey) box.hidden = byId('or').hidden = false;
    if (providers.length)
      byId('intro').textContent = t('Sign in with {providers} or with your name and password.', {
        providers: providers.map((p) => p.title).join(', '),
      });
    else if (withPasskey) byId('intro').textContent = t('Sign in with a passkey or with your name and password.');
    const reason = params.get('error');
    if (reason) {
      const name = params.get('provider') || '';
      const provider = all.find((p) => p.name === name);
      const refused = byId('refused');
      refused.textContent = refusal(reason, provider ? provider.title : name);
      if (reason === 'sent') {
        refused.className = 'note';
        refused.setAttribute('role', 'status');
      }
      refused.hidden = false;
    }
  }

  fetch('/_camus/auth/info', { credentials: 'same-origin' })
    .then((r) => r.json())
    .then(render)
    .catch(() => render({}));
})();
