// Manual: on a small screen the button in the bar opens the table of contents of the documentation over the page; the
// current page is scrolled into view in it; the contents of the page beside it mark the heading being read; a button
// copies the code of a code block. Without the script the table of contents stands below the page, and everything else
// works as it is.
(function () {
  const root = document.documentElement;
  const sidebar = document.querySelector('[data-sidebar]');
  const button = document.querySelector('[data-menu]');

  if (sidebar && button) {
    root.classList.add('has-menu');
    button.hidden = false;
    const narrow = window.matchMedia('(width < 64rem)');
    const toggle = (open) => {
      button.setAttribute('aria-expanded', String(open));
      sidebar.toggleAttribute('data-open', open);
      root.classList.toggle('menu-open', open);
    };
    button.addEventListener('click', () => toggle(!sidebar.hasAttribute('data-open')));
    sidebar.addEventListener('click', (event) => {
      if (event.target.closest('a')) toggle(false);
    });
    document.addEventListener('keydown', (event) => {
      if (event.key === 'Escape' && sidebar.hasAttribute('data-open')) {
        toggle(false);
        button.focus();
      }
    });
    narrow.addEventListener('change', () => toggle(false));
  }

  // the current page in the table of contents, in view where the list is longer than the window
  const current = sidebar && sidebar.querySelector('a[aria-current="page"]');
  if (current && current.offsetTop > sidebar.clientHeight - 80) {
    sidebar.scrollTop = current.offsetTop - sidebar.clientHeight / 3;
  }

  // the contents of the page: the heading last scrolled past is the one being read; at the end of the page, where the
  // last headings cannot get that far up, the last one in view
  const links = [...document.querySelectorAll('[data-contents] a[href^="#"]')];
  const headings = links.map((link) => document.getElementById(decodeURIComponent(link.hash.slice(1)))).filter(Boolean);
  if (headings.length) {
    let queued = false;
    const mark = () => {
      queued = false;
      // the editor of the editorial UI builds the text anew: its headings are no longer those of the page
      if (!headings[0].isConnected) return;
      const line = Math.min(160, window.innerHeight * 0.3);
      let active = headings[0];
      for (const h of headings) if (h.getBoundingClientRect().top <= line) active = h;
      if (window.innerHeight + window.scrollY >= root.scrollHeight - 2) {
        const inView = headings.filter((h) => h.getBoundingClientRect().top < window.innerHeight);
        if (inView.length) active = inView[inView.length - 1];
      }
      for (const link of links) link.classList.toggle('is-active', link.hash.slice(1) === active.id);
    };
    const later = () => {
      if (!queued) {
        queued = true;
        requestAnimationFrame(mark);
      }
    };
    window.addEventListener('scroll', later, { passive: true });
    window.addEventListener('resize', later);
    mark();
  }

  // copying a code block
  if (navigator.clipboard) {
    for (const copy of document.querySelectorAll('[data-copy]')) {
      const code = copy.closest('.el-code') && copy.closest('.el-code').querySelector('pre code');
      if (!code) continue;
      const label = copy.textContent;
      copy.hidden = false;
      copy.addEventListener('click', () => {
        navigator.clipboard.writeText(code.textContent).then(() => {
          copy.textContent = copy.dataset.copied || label;
          copy.classList.add('is-done');
          setTimeout(() => {
            copy.textContent = label;
            copy.classList.remove('is-done');
          }, 2000);
        });
      });
    }
  }
})();
