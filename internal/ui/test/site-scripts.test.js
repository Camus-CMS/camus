'use strict';
// Two scripts of the pages of a site, in jsdom, which lays nothing out: the widths they measure are made up. The menu
// of the theme Stage (extensions/culture/themes/stage/assets/js/stage.js) folds into its button where its entries do
// not fit; the search of a site (internal/render/search.js) puts the words of a missing address into the search of the
// not-found page. No Camus is needed.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { JSDOM } = require('jsdom');

const STAGE = fs.readFileSync(
  path.resolve(__dirname, '../../../extensions/culture/themes/stage/assets/js/stage.js'),
  'utf8',
);
const SEARCH = fs.readFileSync(path.resolve(__dirname, '../../render/search.js'), 'utf8');

// stage opens a page with the header of Stage in a window as wide as narrow says (a phone: true) and runs the script.
// The width of the bar and of the list of entries is what the test sets with fit; a change of it reaches the script
// with resize, as the browser's ResizeObserver would tell it.
function stage({ narrow = false } = {}) {
  const dom = new JSDOM(
    `<header class="site-header" data-header><div class="wrap bar">
      <a class="brand" href="/">Site</a>
      <button class="menu-toggle" type="button" aria-expanded="false" data-menu-toggle>Menu</button>
      <nav class="nav"><ul class="nav-list"><li class="nav-item"><a href="/program">Program</a></li>
        <li class="nav-item has-sub"><a href="/about">About us</a><ul class="nav-sub"><li><a href="/team">Team</a></li></ul>
        </li></ul></nav></div></header><main><p>Text</p></main>`,
    { url: 'https://stage.example/', runScripts: 'outside-only' },
  );
  const browser = dom.window;
  const doc = browser.document;
  const bar = doc.querySelector('.bar');
  const list = doc.querySelector('.nav-list');
  const header = doc.querySelector('.site-header');
  // what each box needs and has, while the menu is laid out wide; folded (is-compact) everything fits. A dropdown,
  // there while not measured (is-measuring), reaches past the list.
  const widths = { bar: { needs: 900, has: 1000 }, list: { needs: 400, has: 400 } };
  const measured = [];
  const box = (element, name) => {
    Object.defineProperty(element, 'clientWidth', { get: () => widths[name].has });
    Object.defineProperty(element, 'scrollWidth', {
      get: () => {
        if (name === 'list') measured.push(header.className);
        if (header.classList.contains('is-compact')) return widths[name].has;
        const reaching = name === 'list' && !header.classList.contains('is-measuring') ? 240 : 0;
        return Math.max(widths[name].needs + reaching, widths[name].has);
      },
    });
  };
  box(bar, 'bar');
  box(list, 'list');
  let observer = null;
  browser.ResizeObserver = class {
    constructor(callback) {
      observer = { callback, boxes: [] };
    }
    observe(element) {
      observer.boxes.push(element);
    }
  };
  browser.matchMedia = (query) => ({
    matches: query === '(max-width: 62rem)' && narrow,
    addEventListener() {},
  });
  browser.eval(STAGE);
  const resize = () => observer.callback([]);
  resize(); // a ResizeObserver tells of each box once at first
  return {
    header,
    observed: () => observer.boxes,
    measured,
    fit(name, needs, has = widths[name].has) {
      widths[name] = { needs, has };
    },
    resize,
    toggle: () => doc.querySelector('[data-menu-toggle]').click(),
  };
}

test('The menu of Stage folds into its button where its entries do not fit, measured with them in one line', () => {
  const page = stage();
  assert.deepEqual(
    page.observed().map((element) => element.className),
    ['wrap bar'],
    'the width of the bar is watched',
  );
  assert.ok(!page.header.classList.contains('is-compact'), 'entries that fit stay in the bar');
  assert.ok(
    page.measured.every((classes) => classes.includes('is-measuring')),
    'a dropdown, which reaches past the list, is out of the way while the menu is measured',
  );
  assert.ok(!page.header.classList.contains('is-measuring'), 'and back after it');

  // more entries than the bar holds
  page.fit('bar', 1100);
  page.resize();
  assert.ok(!page.header.classList.contains('is-compact'), 'the same width: not measured again');
  page.fit('bar', 1100, 990);
  page.resize();
  assert.ok(page.header.classList.contains('is-compact'), 'a bar too narrow for the entries folds the menu');
  page.toggle();
  assert.equal(page.header.querySelector('[data-menu-toggle]').getAttribute('aria-expanded'), 'true');
  assert.ok(page.header.classList.contains('is-open'));

  // a wider window holds them again: the menu is laid out wide, and closed
  page.fit('bar', 1100, 1200);
  page.resize();
  assert.ok(!page.header.classList.contains('is-compact'));
  assert.ok(!page.header.classList.contains('is-open'), 'the opened menu closes as it unfolds');

  // a list squeezed in a bar that holds it all the same
  page.fit('list', 520, 480);
  page.fit('bar', 1000, 1000);
  page.resize();
  assert.ok(page.header.classList.contains('is-compact'), 'entries that slide over each other fold the menu');
});

test('In a narrow window the menu of Stage is folded by its styles, not marked by the script', () => {
  const page = stage({ narrow: true });
  page.fit('bar', 1100, 600);
  page.resize();
  assert.ok(!page.header.classList.contains('is-compact'));
  assert.deepEqual(page.measured, [], 'nothing measured');
});

// search opens the page at the address with a search form of the site, marked as on the not-found page or not, with
// the value the field has, and runs the script of the search.
function search(address, { marked = true, value = '' } = {}) {
  const dom = new JSDOM(
    `<main><form class="search" role="search" action="/search" data-search-suggest="/search.json"
      ${marked ? 'data-search-address' : ''}><input type="search" name="q" value="${value}"></form></main>`,
    { url: 'https://lindenhain.example' + address, runScripts: 'outside-only' },
  );
  dom.window.eval(SEARCH);
  return dom.window.document.querySelector('input[name=q]').value;
}

test('The search on the not-found page holds the words of the address that was not found', () => {
  assert.equal(search('/program/2027/jazz-nigth'), 'jazz nigth', 'its last part, hyphens as spaces');
  assert.equal(search('/news/summer_fair.html'), 'summer fair', 'without an ending');
  assert.equal(search('/m%C3%BCnster-tage/2027/'), 'münster tage', 'the last part with a letter in it, decoded');
  assert.equal(search('/2027/12'), '', 'no words: an empty field');
  assert.equal(search('/news/summer-fair', { value: 'fair' }), 'fair', 'a query of the field stays');
  assert.equal(search('/news/summer-fair', { marked: false }), '', 'any other page: no words of its address');
});
