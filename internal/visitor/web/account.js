// The proof of work of the form to register (see register.go): a number n for which the SHA-256 of "<stamp>:<n>"
// begins with the zero bits the form names. The page finds it while the visitor fills the form, in small steps so that
// it stays responsive, and sends the form with it. SHA-256 is written out here: crypto.subtle is there only on pages
// served over HTTPS.
/* global module -- the tests of the package run the script in Node */
(function () {
  'use strict';

  /* eslint-disable camus/short-names -- K, w and a to h are the names of the standard (FIPS 180-4) */
  const K = new Uint32Array([
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5, 0xd807aa98,
    0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174, 0xe49b69c1, 0xefbe4786,
    0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da, 0x983e5152, 0xa831c66d, 0xb00327c8,
    0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967, 0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13,
    0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85, 0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819,
    0xd6990624, 0xf40e3585, 0x106aa070, 0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a,
    0x5b9cca4f, 0x682e6ff3, 0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7,
    0xc67178f2,
  ]);
  const INIT = [0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19];
  const w = new Uint32Array(64);

  function rotr(x, n) {
    return (x >>> n) | (x << (32 - n));
  }

  // compress takes the block of 64 bytes at offset into the state.
  function compress(state, bytes, offset) {
    let i, j;
    for (i = 0; i < 16; i++) {
      j = offset + i * 4;
      w[i] = (bytes[j] << 24) | (bytes[j + 1] << 16) | (bytes[j + 2] << 8) | bytes[j + 3];
    }
    for (i = 16; i < 64; i++) {
      const s0 = rotr(w[i - 15], 7) ^ rotr(w[i - 15], 18) ^ (w[i - 15] >>> 3);
      const s1 = rotr(w[i - 2], 17) ^ rotr(w[i - 2], 19) ^ (w[i - 2] >>> 10);
      w[i] = (w[i - 16] + s0 + w[i - 7] + s1) | 0;
    }
    let a = state[0],
      b = state[1],
      c = state[2],
      d = state[3];
    let e = state[4],
      f = state[5],
      g = state[6],
      h = state[7];
    for (i = 0; i < 64; i++) {
      const t1 = (h + (rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25)) + ((e & f) ^ (~e & g)) + K[i] + w[i]) | 0;
      const t2 = ((rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22)) + ((a & b) ^ (a & c) ^ (b & c))) | 0;
      h = g;
      g = f;
      f = e;
      e = (d + t1) | 0;
      d = c;
      c = b;
      b = a;
      a = (t1 + t2) | 0;
    }
    state[0] += a;
    state[1] += b;
    state[2] += c;
    state[3] += d;
    state[4] += e;
    state[5] += f;
    state[6] += g;
    state[7] += h;
  }

  /* eslint-enable camus/short-names */

  // prefix is the state after the whole blocks of bytes, and the bytes after them.
  function prefix(bytes) {
    const state = new Uint32Array(INIT);
    const whole = bytes.length - (bytes.length % 64);
    for (let i = 0; i < whole; i += 64) compress(state, bytes, i);
    return { state: state, rest: bytes.subarray(whole), length: bytes.length };
  }

  // finish is the digest of the message that went into start, followed by tail.
  function finish(start, tail) {
    const rest = start.rest.length + tail.length;
    const size = Math.ceil((rest + 9) / 64) * 64;
    const block = new Uint8Array(size);
    block.set(start.rest);
    block.set(tail, start.rest.length);
    block[rest] = 0x80;
    const bits = (start.length + tail.length) * 8;
    block[size - 5] = Math.floor(bits / 0x100000000);
    block[size - 4] = bits >>> 24;
    block[size - 3] = bits >>> 16;
    block[size - 2] = bits >>> 8;
    block[size - 1] = bits;
    const state = new Uint32Array(start.state);
    for (let i = 0; i < size; i += 64) compress(state, block, i);
    return state;
  }

  function utf8(text) {
    return new TextEncoder().encode(text);
  }

  // sha256 is the SHA-256 of a text, in hex.
  function sha256(text) {
    const state = finish(prefix(utf8(text)), new Uint8Array(0));
    let out = '';
    for (let i = 0; i < 8; i++) out += ('0000000' + state[i].toString(16)).slice(-8);
    return out;
  }

  // zeros says whether a digest begins with bits zero bits.
  function zeros(state, bits) {
    for (let i = 0; i < bits; i++) {
      if ((state[i >> 5] >>> (31 - (i & 31))) & 1) return false;
    }
    return true;
  }

  // solve tries the numbers from on, count of them; it is the first that proves the work, or -1.
  function solve(challenge, bits, from, count) {
    const start = prefix(utf8(challenge + ':'));
    for (let n = from; n < from + count; n++) {
      if (zeros(finish(start, utf8(String(n))), bits)) return n;
    }
    return -1;
  }

  if (typeof module !== 'undefined') {
    module.exports = { sha256: sha256, solve: solve };
  }
  if (typeof document === 'undefined') return;
  // the script of the comments (comments.js), which comes after this one in the same file, proves its stamps itself
  window.camusProof = { solve: solve };

  // Each form with a stamp gets its proof: a page may show several (the forms of form pages in elements), and each
  // brings this script after it, which takes on those before it that no copy took on yet.
  document.querySelectorAll('form[data-pow]:not([data-pow-started])').forEach(function (form) {
    form.setAttribute('data-pow-started', '');
    prove(form);
  });

  function prove(form) {
    const challenge = form.getAttribute('data-pow');
    const bits = parseInt(form.getAttribute('data-bits'), 10) || 0;
    const button = form.querySelector('button[type=submit]');
    let found = -1;
    let waiting = false;
    // The server takes the form only some seconds after it made it (minFillTime): a visitor whose browser fills it in
    // at once waits for them here instead of being taken for a program.
    const ready = Date.now() + 3500;

    function send() {
      const wait = ready - Date.now();
      if (wait > 0) {
        setTimeout(send, wait);
        return;
      }
      form.elements.pow.value = String(found);
      form.submit();
    }

    (function work(from) {
      found = solve(challenge, bits, from, 2000);
      if (found >= 0) {
        if (waiting) send();
        return;
      }
      setTimeout(work, 0, from + 2000);
    })(0);

    form.addEventListener('submit', function (event) {
      event.preventDefault();
      if (waiting) return;
      waiting = true;
      button.disabled = true;
      button.textContent = button.getAttribute('data-wait');
      if (found >= 0) send();
    });
  }
})();
