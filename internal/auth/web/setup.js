// Setup page: creates the first administrator (key from the server log).
(function () {
  'use strict';
  const byId = (id) => document.getElementById(id);
  const { t, message } = window.CamusAuth;
  const error = byId('error');
  byId('token').value = new URLSearchParams(location.search).get('token') || '';

  function show(msg) {
    error.textContent = msg;
    error.hidden = !msg;
  }

  byId('form').addEventListener('submit', async (e) => {
    e.preventDefault();
    show('');
    if (byId('password').value !== byId('password2').value) {
      show(t('The two passwords are not the same.'));
      return;
    }
    byId('submit').disabled = true;
    try {
      const res = await fetch('/_camus/auth/setup', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          token: byId('token').value.trim(),
          username: byId('username').value,
          display_name: byId('display_name').value,
          password: byId('password').value,
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        show(data.error ? message(data.error) : t('Setup did not work.'));
        if (res.status === 409) byId('done').hidden = false;
        return;
      }
      location.assign(data.redirect || '/_camus/ui/');
    } catch {
      show(t('No connection to the server.'));
    } finally {
      byId('submit').disabled = false;
    }
  });
})();
