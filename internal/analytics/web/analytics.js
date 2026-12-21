// The script of the visitor statistics, in the pages of a site that has it (analytics_script in its definition, see
// ../beacon.go): it tells the live server how long the page was in view, and which links to other sites were followed
// from it, with navigator.sendBeacon to analytics beside its own address (/-/analytics). It sets no cookie; under
// Global Privacy Control it does nothing at all and asks nothing. data-path of its element names the page as the
// statistics count it (on the hosts of a language, the path in the folder of the language).
//
// data-consent of the element says whether it waits for a yes:
//
//	(none)  it measures without asking (analytics_script: always)
//	ask     it asks at the foot of the page, with the words of data-question, data-accept and data-decline and a link
//	        to data-privacy-href (analytics_script: consent); it keeps the answer in the browser (localStorage) for a
//	        year, and asks again on a click on a link to #camus-consent (or on a page opened at it) or on an element
//	        with data-camus-consent
//	tool    a consent tool of the site asks, and tells it the answer (analytics_script: tool): with
//	        CamusAnalytics.consent(true) or (false), or before the script runs, window.camusAnalyticsConsent = true
//
// Before a yes it measures and sends nothing; it measures from the yes on, and stops at a no.
//
// The time is the time the page was shown (not in a tab behind others, not in a window minimized), told whenever it is
// hidden: the first time as a view of its own, later (after it was shown again) as more time of the same view. A page
// that was never shown while it measured tells nothing.
(function () {
  'use strict';

  const script = document.currentScript;
  const api = { consent() {} };
  window.CamusAnalytics = api; // a consent tool may call it under Global Privacy Control too
  if (!script || navigator.globalPrivacyControl || !navigator.sendBeacon) return;
  const data = script.dataset;
  const page = data.path || location.pathname;
  const to = new URL('analytics', script.src).href;
  const KEY = 'camus-analytics-consent';
  const YEAR = 365 * 24 * 60 * 60 * 1000;

  let on = false; // whether it measures
  let shown = 0; // the milliseconds the page was shown and not told yet
  let since = 0; // since when it is shown (0: hidden, or not measured)
  let seen = false; // whether it was shown while measured
  let told = false; // whether the view was told

  function send(message) {
    message.path = page;
    try {
      navigator.sendBeacon(to, JSON.stringify(message));
    } catch {
      // the browser takes no more beacons for now: this one is lost
    }
  }

  function start() {
    if (on) return;
    on = true;
    if (document.visibilityState === 'visible') {
      since = Date.now();
      seen = true;
    }
  }

  function stop() {
    on = false;
    since = 0;
    shown = 0;
  }

  function tell() {
    if (!on) return;
    if (since) {
      shown += Date.now() - since;
      since = 0;
    }
    const seconds = Math.round(shown / 1000);
    if (!seen || (told && seconds < 1)) return;
    send({ seconds, first: !told });
    told = true;
    shown = 0;
  }

  document.addEventListener('visibilitychange', function () {
    if (document.visibilityState === 'hidden') {
      tell();
    } else if (on && !since) {
      since = Date.now();
      seen = true;
    }
  });
  window.addEventListener('pagehide', tell); // where a browser closes a page without hiding it first

  // A link to another site, followed with a click, the middle button or the keys (which click as well): its address
  // without the query and the fragment, which may hold anything.
  function followed(event) {
    if (!on || (event.type === 'auxclick' && event.button !== 1)) return;
    const link = event.target && event.target.closest ? event.target.closest('a[href]') : null;
    if (!link || (link.protocol !== 'http:' && link.protocol !== 'https:') || link.host === location.host) return;
    send({ link: link.origin + link.pathname });
  }
  document.addEventListener('click', followed, true);
  document.addEventListener('auxclick', followed, true);

  // ---- the yes ----

  // The answer kept in the browser: true, false, or undefined where there is none, or it is older than a year.
  function kept() {
    try {
      const answer = JSON.parse(localStorage.getItem(KEY) || 'null');
      if (answer && typeof answer.yes === 'boolean' && Date.now() - answer.at < YEAR) return answer.yes;
    } catch {
      // nothing kept, or the browser keeps nothing for the site
    }
    return undefined;
  }

  function keep(yes) {
    try {
      localStorage.setItem(KEY, JSON.stringify({ yes, at: Date.now() }));
    } catch {
      // the browser keeps nothing for the site: it asks again on the next page
    }
  }

  api.consent = function (yes) {
    yes = yes === true;
    if (data.consent === 'ask') {
      keep(yes);
      const question = document.getElementById('camus-consent');
      if (question) question.remove();
    }
    if (yes) start();
    else stop();
  };

  // The look of the question: at the foot of the window, over the page but not in its way, with two buttons alike, in
  // the colors of the page (Canvas, CanvasText: light or dark as its color-scheme). A theme changes it with the
  // variables --camus-consent-background, -color, -border and -button, or with rules of its own for .camus-consent,
  // which come first (the ones here weigh nothing).
  const STYLE = `
:where(.camus-consent){position:fixed;left:0;right:0;bottom:0;z-index:2147483000;box-sizing:border-box;display:flex;
flex-wrap:wrap;align-items:center;justify-content:center;gap:.75rem 1.5rem;margin:0;padding:1rem 1.25rem;font:inherit;
font-size:.95rem;line-height:1.45;color:var(--camus-consent-color,CanvasText);
background:var(--camus-consent-background,Canvas);border-top:1px solid var(--camus-consent-border,GrayText);
box-shadow:0 -2px 12px rgba(0,0,0,.15)}
:where(.camus-consent .camus-consent-question){max-width:46rem}
:where(.camus-consent a){color:inherit;text-decoration:underline}
:where(.camus-consent .camus-consent-answers){display:flex;flex-wrap:wrap;gap:.75rem}
:where(.camus-consent button){min-width:7rem;padding:.5rem 1.25rem;font:inherit;color:inherit;cursor:pointer;
background:var(--camus-consent-button,transparent);border:1px solid currentColor;border-radius:.25rem}
:where(.camus-consent button[aria-pressed=true]){font-weight:bold;outline:2px solid currentColor;outline-offset:2px}
`;
  let styled = false;

  function style() {
    if (styled) return;
    styled = true;
    try {
      const sheet = new CSSStyleSheet(); // not held back by a Content-Security-Policy without 'unsafe-inline'
      sheet.replaceSync(STYLE);
      document.adoptedStyleSheets = [sheet, ...document.adoptedStyleSheets];
    } catch {
      const element = document.createElement('style');
      element.textContent = STYLE;
      document.head.append(element);
    }
  }

  // ask shows the question at the foot of the page; the answer so far, where there is one, is the pressed button.
  function ask() {
    const before = document.getElementById('camus-consent');
    if (before) before.remove();
    style();
    const box = document.createElement('div'); // a div: the rules of a theme for its elements rarely name one
    box.id = 'camus-consent';
    box.className = 'camus-consent';
    box.setAttribute('role', 'region');
    box.setAttribute('aria-label', data.label || '');
    box.tabIndex = -1;
    const question = document.createElement('div');
    question.className = 'camus-consent-question';
    question.textContent = data.question || '';
    if (data.privacyHref) {
      const privacy = document.createElement('a');
      privacy.href = data.privacyHref;
      privacy.textContent = data.privacy || data.privacyHref;
      question.append(' ', privacy);
    }
    const answers = document.createElement('div');
    answers.className = 'camus-consent-answers';
    const now = kept();
    for (const [yes, label] of [
      [true, data.accept],
      [false, data.decline],
    ]) {
      const button = document.createElement('button');
      button.type = 'button';
      button.textContent = label || (yes ? 'Accept' : 'Decline');
      button.setAttribute('data-camus-answer', yes ? 'yes' : 'no');
      if (now !== undefined) button.setAttribute('aria-pressed', String(now === yes));
      button.addEventListener('click', function () {
        api.consent(yes);
      });
      answers.append(button);
    }
    box.append(question, answers);
    document.body.append(box);
    return box;
  }

  switch (data.consent) {
    case 'ask': {
      const answer = kept();
      if (answer === undefined || location.hash === '#camus-consent') ask();
      if (answer) start();
      // asked again: a link to #camus-consent (written in a page as well) or an element with data-camus-consent
      document.addEventListener('click', function (event) {
        const asker =
          event.target && event.target.closest
            ? event.target.closest('[data-camus-consent], a[href$="#camus-consent"]')
            : null;
        if (!asker || (asker.hash === '#camus-consent' && asker.pathname !== location.pathname)) return;
        event.preventDefault();
        ask().focus(); // the question first, no answer chosen for the visitor
      });
      break;
    }
    case 'tool':
      if (typeof window.camusAnalyticsConsent === 'boolean') api.consent(window.camusAnalyticsConsent);
      break;
    default:
      start();
  }
})();
