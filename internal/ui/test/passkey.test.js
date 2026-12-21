'use strict';
// The script of the passkeys of the visitor accounts (internal/visitor/web/passkey.js), in jsdom with a browser that
// is made up: which RP ID it asks with, on a host of the languages of a site whose passkeys are for the host of the
// site (see internal/visitor/hosts.go). No Camus is needed.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { JSDOM } = require('jsdom');

const SCRIPT = fs.readFileSync(path.resolve(__dirname, '../../visitor/web/passkey.js'), 'utf8');

const settled = () => new Promise((resolve) => setTimeout(resolve, 10));

// page loads the script on the host with a form (get or create) whose options name rpId, in a browser that can use the
// related origins or not (capabilities: what getClientCapabilities says; undefined: the browser has no such function),
// and refuses the RP IDs of refuse with a SecurityError, or everything with error.
async function page(host, kind, rpId, { capabilities, refuse = [], error } = {}) {
  const options =
    kind === 'create'
      ? {
          challenge: 'AAAA',
          rp: { id: rpId, name: 'Lindenhain' },
          user: { id: 'AAAA', name: 'ada', displayName: 'Ada' },
        }
      : { challenge: 'AAAA', rpId };
  const dom = new JSDOM(
    `<div data-passkey-box hidden><form data-passkey="${kind}" data-cancelled="Cancelled" data-unusable="Unusable"
      data-options='${JSON.stringify(options)}'><input type="hidden" name="credential">
      <button type="submit">Passkey</button><p data-passkey-error hidden></p></form></div>`,
    { url: `https://${host}/-/account/`, runScripts: 'outside-only' },
  );
  const browser = dom.window;
  const asked = [];
  const sent = [];
  browser.PublicKeyCredential = function () {};
  if (capabilities !== undefined)
    browser.PublicKeyCredential.getClientCapabilities = () => Promise.resolve(capabilities);
  const answer = (publicKey) => {
    const id = publicKey.rp ? publicKey.rp.id : publicKey.rpId;
    asked.push(id);
    if (error) return Promise.reject(new browser.DOMException('no', error));
    if (refuse.includes(id)) return Promise.reject(new browser.DOMException('not related', 'SecurityError'));
    const buffer = new Uint8Array([1, 2, 3]).buffer;
    const response = publicKey.rp
      ? { clientDataJSON: buffer, attestationObject: buffer }
      : { clientDataJSON: buffer, authenticatorData: buffer, signature: buffer, userHandle: buffer };
    return Promise.resolve({ id: 'key', type: 'public-key', response });
  };
  Object.defineProperty(browser.navigator, 'credentials', {
    value: { get: (o) => answer(o.publicKey), create: (o) => answer(o.publicKey) },
  });
  browser.HTMLFormElement.prototype.submit = function () {
    sent.push(JSON.parse(this.elements.credential.value));
  };
  browser.eval(SCRIPT);
  await settled();
  const form = browser.document.querySelector('form');
  return {
    shown: !browser.document.querySelector('[data-passkey-box]').hidden,
    error: () => browser.document.querySelector('[data-passkey-error]'),
    asked,
    sent,
    async click() {
      form.requestSubmit();
      await settled();
    },
  };
}

test('A browser with related origins asks for the passkeys of the host of the site on a host of its languages', async () => {
  for (const kind of ['get', 'create']) {
    const form = await page('lindenhain-en.example', kind, 'lindenhain.example', {
      capabilities: { relatedOrigins: true },
    });
    assert.ok(form.shown, kind);
    await form.click();
    assert.deepEqual(form.asked, ['lindenhain.example'], kind);
    assert.equal(form.sent.length, 1, kind);
    assert.equal(form.sent[0].id, 'key');
  }
});

test('A browser without related origins asks for the passkeys of its own host', async () => {
  for (const capabilities of [{ relatedOrigins: false }, {}, undefined]) {
    for (const kind of ['get', 'create']) {
      const form = await page('lindenhain-en.example', kind, 'lindenhain.example', { capabilities });
      assert.ok(form.shown);
      await form.click();
      assert.deepEqual(form.asked, ['lindenhain-en.example'], `${kind} ${JSON.stringify(capabilities)}`);
      assert.equal(form.sent.length, 1);
    }
  }
});

test('A browser refused the host of the site asks again for the passkeys of its own host', async () => {
  for (const kind of ['get', 'create']) {
    const form = await page('lindenhain-en.example', kind, 'lindenhain.example', {
      capabilities: { relatedOrigins: true },
      refuse: ['lindenhain.example'],
    });
    await form.click();
    assert.deepEqual(form.asked, ['lindenhain.example', 'lindenhain-en.example'], kind);
    assert.equal(form.sent.length, 1, kind);
  }
});

test('The RP ID of the host itself or of a domain it lies in stays, and a cancel is no reason to ask again', async () => {
  for (const host of ['lindenhain.example', 'en.lindenhain.example']) {
    const form = await page(host, 'get', 'lindenhain.example');
    await form.click();
    assert.deepEqual(form.asked, ['lindenhain.example'], host);
  }
  const cancelled = await page('lindenhain-en.example', 'get', 'lindenhain.example', {
    capabilities: { relatedOrigins: true },
    error: 'NotAllowedError',
  });
  await cancelled.click();
  assert.deepEqual(cancelled.asked, ['lindenhain.example']);
  assert.equal(cancelled.sent.length, 0);
  assert.equal(cancelled.error().textContent, 'Cancelled');
  assert.equal(cancelled.error().hidden, false);
});
