'use strict';
// The script of the visitor statistics (internal/analytics/web/analytics.js), in jsdom with a browser that is made up:
// what it sends to the live server, and when. No Camus is needed.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { JSDOM } = require('jsdom');

const SCRIPT = fs.readFileSync(path.resolve(__dirname, '../../analytics/web/analytics.js'), 'utf8');

// page loads the script into a page of lindenhain.example at /en/about (as the statistics count it), shown or hidden,
// in a browser with Global Privacy Control or not. consent is the data-consent of its element (with the words of the
// question for ask), kept the answer the browser kept before (or 'denied': it keeps nothing), preset what a consent
// tool set before the script ran, at the fragment the page is opened at. Time goes on only with wait.
const KEY = 'camus-analytics-consent';
const WORDS = {
  'data-label': 'Visitor statistics',
  'data-question': 'May this site measure?',
  'data-accept': 'Accept',
  'data-decline': 'Decline',
  'data-privacy': 'Privacy policy',
  'data-privacy-href': '/en/privacy#statistics',
};
function page({ hidden = false, gpc = false, consent, kept, preset, at = '' } = {}) {
  const dom = new JSDOM(
    `<p><a href="https://example.org/shop/?item=1#top" id="out"><span>Shop</span></a>
      <a href="/en/program" id="own">Program</a> <a href="https://lindenhain.example/" id="home">Home</a>
      <a href="mailto:info@lindenhain.example" id="mail">Mail</a></p>
    <footer><a href="#camus-consent" id="ask">Statistics</a> <button data-camus-consent id="again">Settings</button>
      <a href="/en/privacy#camus-consent" id="elsewhere">Privacy</a></footer>`,
    { url: 'https://lindenhain.example/about' + at, runScripts: 'outside-only' },
  );
  const browser = dom.window;
  const sent = [];
  let now = 1_000_000_000_000;
  let visibility = hidden ? 'hidden' : 'visible';
  browser.Date.now = () => now;
  Object.defineProperty(browser.document, 'visibilityState', { get: () => visibility });
  Object.defineProperty(browser.navigator, 'globalPrivacyControl', { value: gpc });
  browser.navigator.sendBeacon = (to, body) => {
    sent.push({ to, ...JSON.parse(body) });
    return true;
  };
  if (kept === 'denied')
    Object.defineProperty(browser, 'localStorage', {
      get: () => {
        throw new browser.DOMException('The site keeps nothing', 'SecurityError');
      },
    });
  else if (kept) browser.localStorage.setItem(KEY, JSON.stringify(kept));
  if (preset !== undefined) browser.camusAnalyticsConsent = preset;
  const element = browser.document.createElement('script');
  element.src = 'https://lindenhain.example/-/analytics.js';
  element.setAttribute('data-path', '/en/about');
  if (consent) element.setAttribute('data-consent', consent);
  if (consent === 'ask') for (const [name, value] of Object.entries(WORDS)) element.setAttribute(name, value);
  Object.defineProperty(browser.document, 'currentScript', { value: element, configurable: true });
  browser.eval(SCRIPT);
  // jsdom does not go to the address of a link
  for (const kind of ['click', 'auxclick']) browser.addEventListener(kind, (e) => e.preventDefault());
  const show = (state) => {
    visibility = state;
    browser.document.dispatchEvent(new browser.Event('visibilitychange'));
  };
  return {
    browser,
    sent,
    wait: (seconds) => (now += seconds * 1000),
    hide: () => show('hidden'),
    show: () => show('visible'),
    leave: () => browser.dispatchEvent(new browser.Event('pagehide')),
    // a click on the element (a link, or what is in one) that the selector names
    click: (selector, options = {}) =>
      browser.document
        .querySelector(selector)
        .dispatchEvent(
          new browser.MouseEvent(options.type || 'click', { bubbles: true, cancelable: true, ...options }),
        ),
    // the question at the foot of the page, null for none
    question: () => browser.document.getElementById('camus-consent'),
    answer: (yes) => browser.document.querySelector(`#camus-consent [data-camus-answer=${yes ? 'yes' : 'no'}]`).click(),
    kept: () => JSON.parse(browser.localStorage.getItem(KEY)),
  };
}

test('The time a page was shown goes to the live server when it is hidden, the first time as a view', () => {
  const shown = page();
  shown.wait(12);
  shown.hide();
  shown.wait(300); // behind another tab: no time
  shown.show();
  shown.wait(5.4);
  shown.hide();
  shown.leave(); // after the page was hidden: nothing more to tell
  assert.deepEqual(shown.sent, [
    { to: 'https://lindenhain.example/-/analytics', path: '/en/about', seconds: 12, first: true },
    { to: 'https://lindenhain.example/-/analytics', path: '/en/about', seconds: 5, first: false },
  ]);

  const closed = page();
  closed.wait(3);
  closed.leave(); // a browser that closes it without hiding it first
  assert.deepEqual(
    closed.sent.map((beacon) => [beacon.seconds, beacon.first]),
    [[3, true]],
  );
});

test('A page opened behind another tab counts from when it is shown, and one never shown tells nothing', () => {
  const behind = page({ hidden: true });
  behind.wait(60);
  behind.show();
  behind.wait(7);
  behind.hide();
  assert.deepEqual(
    behind.sent.map((beacon) => [beacon.seconds, beacon.first]),
    [[7, true]],
  );

  const never = page({ hidden: true });
  never.wait(60);
  never.leave();
  assert.deepEqual(never.sent, []);
});

test('A link followed to another site goes to the live server, not one of the site itself', () => {
  const links = page();
  links.click('#out span'); // what is in the link
  links.click('#own');
  links.click('#home');
  links.click('#mail');
  links.click('#out', { type: 'auxclick', button: 1 }); // the middle button: a new tab
  links.click('#out', { type: 'auxclick', button: 2 }); // the right one: a menu
  // without the query and the fragment, which may hold anything
  const beacon = {
    to: 'https://lindenhain.example/-/analytics',
    path: '/en/about',
    link: 'https://example.org/shop/',
  };
  assert.deepEqual(links.sent, [beacon, beacon]);
});

test('Under Global Privacy Control the script does nothing', () => {
  const opted = page({ gpc: true });
  opted.wait(10);
  opted.click('#out');
  opted.hide();
  assert.deepEqual(opted.sent, []);
});

test('Asked for a yes first, the script asks at the foot of the page and sends nothing before the yes', () => {
  const asked = page({ consent: 'ask' });
  const question = asked.question();
  assert.ok(question, 'no question');
  assert.equal(question.getAttribute('role'), 'region');
  assert.equal(question.getAttribute('aria-label'), 'Visitor statistics');
  assert.equal(question.querySelector('.camus-consent-question').textContent, 'May this site measure? Privacy policy');
  assert.equal(question.querySelector('a').getAttribute('href'), '/en/privacy#statistics');
  assert.deepEqual(
    [...question.querySelectorAll('button')].map((button) => [button.textContent, button.hasAttribute('aria-pressed')]),
    [
      ['Accept', false],
      ['Decline', false],
    ],
  );
  assert.notEqual(
    asked.browser.document.activeElement,
    question.querySelector('button'),
    'the question took the focus',
  );
  asked.wait(20);
  asked.click('#out');
  asked.hide();
  asked.show();
  assert.deepEqual(asked.sent, []);

  asked.answer(true); // measured from the yes on
  assert.equal(asked.question(), null);
  assert.deepEqual(asked.kept(), { yes: true, at: 1_000_000_000_000 + 20_000 });
  asked.wait(4);
  asked.click('#out');
  asked.hide();
  assert.deepEqual(asked.sent, [
    { to: 'https://lindenhain.example/-/analytics', path: '/en/about', link: 'https://example.org/shop/' },
    { to: 'https://lindenhain.example/-/analytics', path: '/en/about', seconds: 4, first: true },
  ]);

  const next = page({ consent: 'ask', kept: asked.kept() }); // the next page: asked no more
  assert.equal(next.question(), null);
  next.wait(3);
  next.hide();
  assert.deepEqual(
    next.sent.map((beacon) => [beacon.seconds, beacon.first]),
    [[3, true]],
  );

  const yearLater = page({ consent: 'ask', kept: { yes: true, at: 1_000_000_000_000 - 366 * 24 * 3600 * 1000 } });
  assert.ok(yearLater.question(), 'not asked again after a year');
  yearLater.wait(3);
  yearLater.hide();
  assert.deepEqual(yearLater.sent, []);
});

test('A no is kept: nothing is sent, and the question comes again only when the visitor asks for it', () => {
  const declined = page({ consent: 'ask' });
  declined.answer(false);
  assert.equal(declined.question(), null);
  assert.equal(declined.kept().yes, false);
  declined.wait(5);
  declined.click('#out');
  declined.hide();
  assert.deepEqual(declined.sent, []);

  const next = page({ consent: 'ask', kept: declined.kept() });
  assert.equal(next.question(), null);
  next.click('#ask'); // a link to #camus-consent, as a page may have one
  const again = next.question();
  assert.ok(again, 'not asked again');
  assert.equal(again.querySelector('[data-camus-answer=no]').getAttribute('aria-pressed'), 'true');
  assert.equal(again.querySelector('[data-camus-answer=yes]').getAttribute('aria-pressed'), 'false');
  assert.equal(next.browser.document.activeElement, again, 'the question has the focus, no answer');
  next.click('#again'); // an element of the theme: the same question, once
  assert.equal(next.browser.document.querySelectorAll('#camus-consent').length, 1);
  next.answer(false);
  next.click('#elsewhere'); // a link to the question on another page: that page asks, not this one
  assert.equal(next.question(), null);
  next.click('#again');
  next.answer(true);
  next.wait(2);
  next.hide();
  assert.deepEqual(
    next.sent.map((beacon) => [beacon.seconds, beacon.first]),
    [[2, true]],
  );

  const yes = page({ consent: 'ask', kept: { yes: true, at: 1_000_000_000_000 } });
  yes.click('#ask');
  yes.browser.document.querySelector('#camus-consent [data-camus-answer=no]').click(); // taken back
  yes.wait(6);
  yes.click('#out');
  yes.hide();
  assert.deepEqual(yes.sent, []);
  assert.equal(yes.kept().yes, false);

  const opened = page({ consent: 'ask', kept: { yes: false, at: 1_000_000_000_000 }, at: '#camus-consent' });
  assert.ok(opened.question(), 'a page opened at #camus-consent asks');
});

test('Where the browser keeps nothing, the question comes on every page, and a yes holds for the page', () => {
  const forgetful = page({ consent: 'ask', kept: 'denied' });
  assert.ok(forgetful.question());
  forgetful.answer(true);
  forgetful.wait(2);
  forgetful.hide();
  assert.equal(forgetful.sent.length, 1);
});

test('A consent tool of the site tells the script the answer, which it keeps no more than the page', () => {
  const tool = page({ consent: 'tool' });
  assert.equal(tool.question(), null);
  tool.wait(5);
  tool.click('#out');
  tool.click('#ask'); // the question of Camus does not come
  assert.equal(tool.question(), null);
  tool.browser.CamusAnalytics.consent(true);
  tool.wait(3);
  tool.browser.CamusAnalytics.consent(false); // taken back: what was not told is lost
  tool.wait(9);
  tool.click('#out');
  tool.hide();
  tool.browser.CamusAnalytics.consent(true);
  tool.show();
  tool.wait(2);
  tool.hide();
  assert.deepEqual(
    tool.sent.map((beacon) => [beacon.seconds, beacon.first]),
    [[2, true]],
  );
  assert.equal(tool.browser.localStorage.getItem(KEY), null);

  const preset = page({ consent: 'tool', preset: true }); // the tool decided before the script ran
  preset.wait(4);
  preset.hide();
  assert.equal(preset.sent.length, 1);
  const no = page({ consent: 'tool', preset: false });
  no.wait(4);
  no.hide();
  assert.deepEqual(no.sent, []);
});

test('Under Global Privacy Control the script asks nothing, and a consent tool changes nothing', () => {
  const asked = page({ consent: 'ask', gpc: true });
  assert.equal(asked.question(), null);
  const tool = page({ consent: 'tool', gpc: true });
  tool.browser.CamusAnalytics.consent(true);
  tool.wait(4);
  tool.hide();
  assert.deepEqual(tool.sent, []);
});
