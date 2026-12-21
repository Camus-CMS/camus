// The suggestions of the search of a site (see render/search.go, Env.SearchForm), the view .js of its search page:
// while a query is typed into a search form of the site (form[data-search-suggest]), a list below the field shows the
// pages it finds, the best first (a file with its format beside its title). The arrow keys choose one, Enter opens it,
// Escape closes the list; the last entry leads to all the results. Without JavaScript the form works all the same: it
// opens the search page. Themes may restyle the list (.search-suggest). On the page of a site for an address it does
// not have (form[data-search-address]) the empty field holds the words of that address, which a visitor then searches
// with one key: the page is the same for every missing address, so only the browser knows which one was asked for.
(function () {
  'use strict';
  if (window.searchSuggest) return;
  window.searchSuggest = true;

  const style = document.createElement('style');
  style.textContent =
    'form[data-search-suggest]{position:relative}' +
    '.search-suggest{position:absolute;z-index:50;left:0;right:0;top:100%;min-width:16rem;margin:.25rem 0 0;' +
    'padding:.25rem 0;list-style:none;background:Canvas;color:CanvasText;border:1px solid color-mix(in srgb,' +
    'CanvasText 20%,transparent);border-radius:.4rem;box-shadow:0 .4rem 1.2rem rgb(0 0 0/.15);text-align:left}' +
    '.search-suggest li{margin:0}' +
    '.search-suggest a{display:block;padding:.4rem .7rem;color:inherit;text-decoration:none;font-weight:400}' +
    '.search-suggest strong{display:block}' +
    '.search-suggest span{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden;' +
    'font-size:.85em;opacity:.75}' +
    '.search-suggest [aria-selected=true] a,.search-suggest a:hover{background:color-mix(in srgb,CanvasText 8%,' +
    'transparent)}' +
    '.search-suggest mark{background:none;color:inherit;font-weight:700}' +
    '.search-suggest small{margin-left:.4em;padding:0 .3em;border:1px solid currentColor;border-radius:3px;' +
    'font-size:.7em;font-weight:600;opacity:.75}' +
    '.search-suggest .search-suggest-more{padding:.4rem .7rem;font-size:.85em}' +
    '.search-suggest .search-suggest-more a{display:inline;padding:0;text-decoration:underline}';
  document.head.append(style);

  let forms = 0;

  // wordsOf is what an address says in words: its last part with a letter in it, without an ending such as .html, its
  // hyphens and underscores spaces (/program/2027/jazz-night.html: "jazz night").
  function wordsOf(address) {
    const parts = address.split('/').map((part) => {
      try {
        return decodeURIComponent(part);
      } catch {
        return part; // a broken escape stays as it was typed
      }
    });
    const named = parts.reverse().find((part) => /\p{L}/u.test(part)) || '';
    return named
      .replace(/\.[a-z0-9]{1,5}$/i, '')
      .replace(/[-_+.\s]+/g, ' ')
      .trim();
  }

  // option is an entry of the list: a page found, its title and passage as the server marked them (escaped HTML), and
  // the format of a file.
  function option(id, hit) {
    const item = document.createElement('li');
    item.id = id;
    item.setAttribute('role', 'option');
    item.setAttribute('aria-selected', 'false');
    const link = document.createElement('a');
    link.href = hit.url;
    link.tabIndex = -1;
    const title = document.createElement('strong');
    title.innerHTML = hit.title;
    if (hit.format) {
      const format = document.createElement('small');
      format.textContent = hit.format;
      title.append(format);
    }
    const passage = document.createElement('span');
    passage.innerHTML = hit.snippet;
    link.append(title, passage);
    item.append(link);
    return item;
  }

  function enhance(form) {
    const input = form.querySelector('input[name=q]');
    if (!input) return;
    if ('searchAddress' in form.dataset && !input.value) input.value = wordsOf(location.pathname);
    const listId = 'search-suggest-' + ++forms;
    const list = document.createElement('ul');
    list.id = listId;
    list.className = 'search-suggest';
    list.setAttribute('role', 'listbox');
    list.hidden = true;
    form.append(list);
    input.setAttribute('role', 'combobox');
    input.setAttribute('aria-autocomplete', 'list');
    input.setAttribute('aria-controls', listId);
    input.setAttribute('aria-expanded', 'false');
    let timer = 0;
    let active = -1;
    let asked = 0;
    const options = () => [...list.querySelectorAll('[role=option]')];

    function close() {
      list.hidden = true;
      input.setAttribute('aria-expanded', 'false');
      input.removeAttribute('aria-activedescendant');
      active = -1;
    }

    function show(data) {
      list.replaceChildren(...data.hits.map((hit, i) => option(listId + '-' + i, hit)));
      const more = document.createElement('li');
      more.className = 'search-suggest-more';
      if (data.hits.length === 0) more.textContent = form.dataset.searchNone;
      else {
        const link = document.createElement('a');
        link.href = data.more;
        link.textContent = form.dataset.searchMore.replace('{n}', data.total);
        more.append(link);
      }
      list.append(more);
      list.hidden = false;
      input.setAttribute('aria-expanded', 'true');
      active = -1;
    }

    async function suggest() {
      const query = input.value.trim();
      const mine = ++asked;
      if (query.length < 2) return close();
      const address = new URL(form.dataset.searchSuggest, location.href);
      address.searchParams.set('q', query);
      address.searchParams.set('limit', '6');
      try {
        const res = await fetch(address, { credentials: 'same-origin', headers: { Accept: 'application/json' } });
        const data = res.ok ? await res.json() : null;
        if (mine !== asked) return; // a later query asked meanwhile
        if (data && data.available) show(data);
        else close();
      } catch {
        if (mine === asked) close();
      }
    }

    function move(step) {
      const all = options();
      if (list.hidden || all.length === 0) return;
      active += step;
      if (active >= all.length) active = -1;
      if (active < -1) active = all.length - 1;
      all.forEach((item, i) => item.setAttribute('aria-selected', String(i === active)));
      if (active >= 0) input.setAttribute('aria-activedescendant', all[active].id);
      else input.removeAttribute('aria-activedescendant');
    }

    input.addEventListener('input', () => {
      clearTimeout(timer);
      timer = setTimeout(suggest, 150);
    });
    input.addEventListener('keydown', (e) => {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        move(e.key === 'ArrowDown' ? 1 : -1);
      } else if (e.key === 'Enter' && active >= 0) {
        e.preventDefault();
        location.href = options()[active].querySelector('a').href;
      } else if (e.key === 'Escape') close();
    });
    input.addEventListener('blur', () => setTimeout(close, 200)); // a click on an entry comes first
    form.addEventListener('submit', close);
  }

  document.querySelectorAll('form[data-search-suggest]').forEach(enhance);
})();
