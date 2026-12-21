// Aurora: color scheme switch (the choice stays in the browser), a shadow on the header when scrolling and the
// dropdowns of the navigation.
(function () {
  const root = document.documentElement;
  const button = document.querySelector('[data-scheme-toggle]');
  function effective() {
    const s = root.dataset.scheme;
    if (s === 'light' || s === 'dark') return s;
    return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  }
  if (button) {
    button.addEventListener('click', function () {
      const next = effective() === 'dark' ? 'light' : 'dark';
      root.dataset.scheme = next;
      try {
        localStorage.setItem('aurora-scheme', next);
      } catch {
        /* storage blocked: the choice lasts until the page is left */
      }
    });
  }
  const header = document.querySelector('.site-header');
  function onScroll() {
    if (header) header.classList.toggle('is-scrolled', window.scrollY > 8);
  }
  window.addEventListener('scroll', onScroll, { passive: true });
  onScroll();

  // Dropdowns: the button opens and closes one; Escape, a click elsewhere or tabbing out of it closes it.
  const groups = Array.prototype.slice.call(document.querySelectorAll('[data-nav-group]'));
  function setOpen(group, open) {
    group.classList.toggle('is-open', open);
    group.querySelector('.nav-toggle').setAttribute('aria-expanded', open ? 'true' : 'false');
  }
  groups.forEach(function (group) {
    const toggle = group.querySelector('.nav-toggle');
    toggle.addEventListener('click', function () {
      const open = !group.classList.contains('is-open');
      groups.forEach(function (g) {
        setOpen(g, false);
      });
      setOpen(group, open);
    });
    group.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && group.classList.contains('is-open')) {
        setOpen(group, false);
        toggle.focus();
      }
    });
    group.addEventListener('focusout', function (e) {
      if (e.relatedTarget && !group.contains(e.relatedTarget)) setOpen(group, false);
    });
  });
  document.addEventListener('click', function (e) {
    groups.forEach(function (g) {
      if (!g.contains(e.target)) setOpen(g, false);
    });
  });
})();
