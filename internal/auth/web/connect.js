// The page on which a person connects an app with their account, through OAuth (see auth/oauth.go): the app sent
// them to /_camus/oauth/authorize, which keeps its request in a cookie and leads here. Not signed in, the page leads to
// the sign-in and back. Then it shows which app asks (/_camus/auth/oauth/request) and where it sends the person back,
// and asks what the app may: only read, or change with the roles chosen, in every site of the account or in some. The
// password confirms it, as for an API token (an account without one: a sign-in of the last minutes). Allow and Deny
// answer the app (/_camus/auth/oauth/allow, /deny), and the browser goes back to it with the answer.
(function () {
  'use strict';
  const byId = (id) => document.getElementById(id);
  const { t, message } = window.CamusAuth;
  const params = new URLSearchParams(location.search);
  // The request shown, which the answer names: another app may put its own into the cookie while the page is open.
  let shown = '';

  // The errors that come here instead of going back to the app: it is not known, or the address is not its own.
  const errors = {
    unknown_client: () => t('The app is not known to Camus. Please connect it again from the app.'),
    unknown_redirect: () =>
      t('The app wants to send you back to an address that is not its own. Camus does not connect it.'),
  };

  function refuse(msg) {
    byId('loading').hidden = true;
    byId('form').hidden = true;
    byId('refused').textContent = msg;
    byId('refused').hidden = false;
  }

  function show(msg) {
    byId('error').textContent = msg;
    byId('error').hidden = !msg;
  }

  async function call(method, path, body) {
    const res = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: body ? { 'Content-Type': 'application/json' } : {},
      body: body ? JSON.stringify(body) : undefined,
    });
    return { ok: res.ok, status: res.status, data: await res.json().catch(() => ({})) };
  }

  function box(name, value, text, checked) {
    const label = document.createElement('label');
    label.className = 'choice';
    const input = document.createElement('input');
    Object.assign(input, { type: 'checkbox', name, value, checked: !!checked });
    const span = document.createElement('span');
    span.textContent = text;
    label.append(input, ' ', span);
    return label;
  }

  const checked = (name) => [...document.querySelectorAll('input[name="' + name + '"]:checked')].map((i) => i.value);

  async function start() {
    if (params.get('error')) return refuse((errors[params.get('error')] || errors.unknown_client)());
    const { ok, status, data } = await call('GET', '/_camus/auth/oauth/request');
    if (status === 401) {
      location.href = '/_camus/login?next=' + encodeURIComponent(location.pathname);
      return;
    }
    if (!ok) return refuse(data.error ? message(data.error) : t('That did not work.'));
    if (!data.enabled) return refuse(t('API tokens are switched off, and with them the apps of the agents.'));
    if (!data.roles.length) return refuse(t('The policy of the sign-in allows your account no tokens.'));
    shown = data.request;
    const client = data.client;
    byId('asks').textContent = t('“{app}” wants to work in Camus with your account {account}.', {
      app: client.name || client.redirect,
      account: data.account.name || data.account.user,
    });
    byId('back').textContent = t('It sends you back to {host}.', { host: client.redirect });
    if (client.document) {
      byId('document').textContent = t('Described by {address}.', { address: client.document });
      byId('document').hidden = false;
    } else byId('unchecked').hidden = false;
    for (const role of data.roles) byId('roles').append(box('role', role, role, true));
    if (data.sites.length > 1) {
      byId('sites').hidden = false;
      for (const site of data.sites) byId('sites').append(box('site', site, site, false));
    }
    if (data.read_only) {
      document.querySelector('input[value="read"]').checked = true;
      document.querySelector('input[value="write"]').disabled = true;
    }
    byId('lasts').textContent = t('The connection lasts until you revoke it in My account, at most {n} days.', {
      n: data.days,
    });
    if (!data.password) {
      byId('confirm').hidden = true;
      byId('lasts').textContent += ' ' + t('Without a password, a sign-in of the last 15 minutes confirms it.');
    }
    byId('loading').hidden = true;
    byId('form').hidden = false;
    (data.password ? byId('password') : byId('allow')).focus();
  }

  async function answer(path, body) {
    show('');
    for (const button of document.querySelectorAll('button')) button.disabled = true;
    try {
      const { ok, status, data } = await call('POST', path, { request: shown, ...body });
      if (ok && data.redirect) {
        location.href = data.redirect;
        return;
      }
      if (status === 409) return refuse(message(data.error));
      show(data.error ? message(data.error) : t('That did not work.'));
    } catch {
      show(t('That did not work.'));
    }
    for (const button of document.querySelectorAll('button')) button.disabled = false;
  }

  byId('form').addEventListener('submit', (event) => {
    event.preventDefault();
    const roles = checked('role');
    if (!roles.length) return show(t('Choose at least one role.'));
    answer('/_camus/auth/oauth/allow', {
      roles,
      read_only: checked('access')[0] === 'read',
      sites: checked('site'),
      password: byId('password').value,
    });
  });
  byId('deny').addEventListener('click', () => answer('/_camus/auth/oauth/deny'));

  start().catch(() => refuse(t('That did not work.')));
})();
