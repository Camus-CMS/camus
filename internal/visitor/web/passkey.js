// The passkeys of the visitor accounts (see passkeys.go): the forms data-passkey="get" (to sign in) and "create" (to
// add one to the account, or to take up the link of an invitation or a registration with one) carry the options of
// the server for WebAuthn in data-options, their binary values in base64url, and the sealed state of the ceremony in
// a hidden field (token, or ceremony where token holds the link). The script shows them where the browser has
// passkeys, asks it on submit (navigator.credentials), and sends the form with its answer in the field credential, in
// the form of PublicKeyCredential.toJSON(). A form to sign in with data-autofill offers the passkeys in the autofill of
// the address field too (conditional mediation), where the browser can. Without the script the forms stay hidden, in
// their boxes data-passkey-box.
//
// Where the languages of a site have hosts of their own, the options name the host of the public address of the site
// as the RP ID on all of them (see hosts.go): a browser on another host uses it where it can (related origins), else
// the host of the page, which the server takes as well; so does a browser that is refused the RP ID (it cannot reach
// the related origins, say).
(function () {
  'use strict';

  const forms = document.querySelectorAll('form[data-passkey]');
  const usable = !!(window.PublicKeyCredential && navigator.credentials);
  document.querySelectorAll('[data-passkey-unsupported]').forEach(function (hint) {
    hint.hidden = usable;
  });
  if (!forms.length || !usable) return;

  function fromB64(text) {
    return Uint8Array.from(atob(text.replace(/-/g, '+').replace(/_/g, '/')), function (c) {
      return c.charCodeAt(0);
    });
  }

  function toB64(buffer) {
    return btoa(String.fromCharCode.apply(null, new Uint8Array(buffer)))
      .replace(/\+/g, '-')
      .replace(/\//g, '_')
      .replace(/=+$/, '');
  }

  function refs(list) {
    return (list || []).map(function (ref) {
      return Object.assign({}, ref, { id: fromB64(ref.id) });
    });
  }

  // answerOf is the answer of the browser as the server reads it.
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
    return { id: credential.id, type: credential.type, response: response };
  }

  // publicKeyOf reads the options of the form for navigator.credentials.
  function publicKeyOf(form) {
    const options = JSON.parse(form.getAttribute('data-options'));
    const publicKey = Object.assign({}, options, { challenge: fromB64(options.challenge) });
    if (options.user) {
      publicKey.user = Object.assign({}, options.user, { id: fromB64(options.user.id) });
      publicKey.excludeCredentials = refs(options.excludeCredentials);
    } else {
      publicKey.allowCredentials = refs(options.allowCredentials);
    }
    return publicKey;
  }

  // refused says why the browser gave no passkey: cancelled (or timed out: browsers do not tell the two apart), one
  // the account has already, or none at all here.
  function refused(form, error) {
    const name = error && error.name;
    let message = form.getAttribute('data-unusable');
    if (name === 'NotAllowedError' || name === 'AbortError') message = form.getAttribute('data-cancelled');
    if (name === 'InvalidStateError' && form.hasAttribute('data-exists')) message = form.getAttribute('data-exists');
    const shown = form.querySelector('[data-passkey-error]');
    if (shown) {
      shown.textContent = message;
      shown.hidden = false;
    }
  }

  // rpIdOf is the RP ID of the options.
  function rpIdOf(publicKey) {
    return publicKey.rp ? publicKey.rp.id : publicKey.rpId;
  }

  // own says whether the RP ID is the host of the page or a domain it lies in, which every browser takes.
  function own(rpId) {
    const host = location.hostname;
    return !rpId || rpId === host || host.endsWith('.' + rpId);
  }

  // toOwn makes the options ask for the passkeys of the host of the page.
  function toOwn(publicKey) {
    if (publicKey.rp) publicKey.rp = Object.assign({}, publicKey.rp, { id: location.hostname });
    else publicKey.rpId = location.hostname;
  }

  // settle keeps the RP ID of the options where the browser can use it on this host, else asks for the passkeys of the
  // host of the page.
  function settle(publicKey) {
    if (own(rpIdOf(publicKey))) return Promise.resolve();
    const capabilities = PublicKeyCredential.getClientCapabilities
      ? Promise.resolve(PublicKeyCredential.getClientCapabilities()).catch(function () {
          return {};
        })
      : Promise.resolve({});
    return capabilities.then(function (can) {
      if (!can || can.relatedOrigins !== true) toOwn(publicKey);
    });
  }

  // ask asks the browser (create, or get with the extra options), again with the host of the page where it refuses
  // the RP ID.
  function ask(create, publicKey, extra) {
    function once() {
      const options = Object.assign({ publicKey: publicKey }, extra);
      return create ? navigator.credentials.create(options) : navigator.credentials.get(options);
    }
    return once().catch(function (error) {
      if (!error || error.name !== 'SecurityError' || own(rpIdOf(publicKey))) throw error;
      toOwn(publicKey);
      return once();
    });
  }

  function send(form, credential) {
    form.elements.credential.value = JSON.stringify(answerOf(credential));
    form.submit();
  }

  forms.forEach(function (form) {
    const create = form.getAttribute('data-passkey') === 'create';
    let publicKey;
    try {
      publicKey = publicKeyOf(form);
    } catch {
      return; // options the script cannot read: the form stays hidden
    }
    // the form shows once its RP ID is settled, so that the button asks at once (some browsers ask only right after a
    // click)
    settle(publicKey).then(function () {
      offer(form, create, publicKey);
    });
  });

  function offer(form, create, publicKey) {
    const button = form.querySelector('button[type="submit"]');
    const box = form.closest('[data-passkey-box]');
    if (box) box.hidden = false;
    let autofill = null; // the request of the autofill, ended before the button asks

    form.addEventListener('submit', function (event) {
      event.preventDefault();
      if (!form.reportValidity() || button.disabled) return;
      if (autofill) autofill.abort();
      button.disabled = true;
      ask(create, publicKey).then(
        function (credential) {
          send(form, credential);
        },
        function (error) {
          button.disabled = false;
          refused(form, error);
        },
      );
    });

    if (create || !form.hasAttribute('data-autofill') || !PublicKeyCredential.isConditionalMediationAvailable) return;
    PublicKeyCredential.isConditionalMediationAvailable().then(function (available) {
      if (!available) return;
      autofill = new AbortController();
      ask(false, publicKey, { mediation: 'conditional', signal: autofill.signal })
        .then(function (credential) {
          send(form, credential);
        })
        .catch(function () {}); // ended for the button, or nothing chosen
    });
  }
})();
