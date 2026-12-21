// Stage: the switch between light and dark (the browser remembers the choice), the menu button on narrow screens and
// where the menu does not fit its bar (Escape and a click elsewhere close it), a line below the header once the page
// scrolls, and the slideshows of events. Without the script the menu stays open on a phone, its entries wrap where they
// do not fit, the dropdowns still open on hover and focus, the page keeps the scheme of the settings, and the slides of
// a slideshow lie side by side to be swiped.
(function () {
  const root = document.documentElement;
  const scheme = document.querySelector('[data-scheme-toggle]');
  if (scheme) {
    scheme.addEventListener('click', function () {
      const next = root.dataset.scheme === 'dark' ? 'light' : 'dark';
      root.dataset.scheme = next;
      try {
        localStorage.setItem('stage-scheme', next);
      } catch {
        /* storage blocked: the choice lasts until the page is left */
      }
    });
  }

  const header = document.querySelector('[data-header]');
  const toggle = document.querySelector('[data-menu-toggle]');
  function setOpen(open) {
    if (!header || !toggle) return;
    header.classList.toggle('is-open', open);
    toggle.setAttribute('aria-expanded', open ? 'true' : 'false');
  }
  if (toggle) {
    toggle.addEventListener('click', function () {
      setOpen(!header.classList.contains('is-open'));
    });
    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && header.classList.contains('is-open')) {
        setOpen(false);
        toggle.focus();
      }
    });
    document.addEventListener('click', function (e) {
      if (!header.contains(e.target)) setOpen(false);
    });
  }
  // The menu folds into its button in a narrow window (stage.css) and as well in a wider one whose bar its entries do
  // not fit, as many or as long as the site has them: then the header is marked is-compact. Each change of the width
  // lays the menu out wide again and measures it, in the same frame, so nothing flickers; the dropdowns, hidden but
  // there, are taken out meanwhile (is-measuring), since one at the end reaches past the bar without being in the way.
  const bar = header && header.querySelector('.bar');
  const list = header && header.querySelector('.nav-list');
  if (bar && list && toggle && window.ResizeObserver) {
    const narrow = window.matchMedia('(max-width: 62rem)');
    const overflows = function (box) {
      return box.scrollWidth > box.clientWidth + 1;
    };
    const fit = function () {
      header.classList.remove('is-compact');
      if (narrow.matches) return;
      header.classList.add('is-measuring');
      const tight = overflows(bar) || overflows(list);
      header.classList.remove('is-measuring');
      if (tight) header.classList.add('is-compact');
      else setOpen(false);
    };
    let width = -1;
    new ResizeObserver(function () {
      if (bar.clientWidth === width) return;
      width = bar.clientWidth;
      fit();
    }).observe(bar);
    // the font of the theme may come after the first measure, and with it longer entries
    if (document.fonts) document.fonts.ready.then(fit);
  }

  function onScroll() {
    if (header) header.classList.toggle('is-scrolled', window.scrollY > 8);
  }
  window.addEventListener('scroll', onScroll, { passive: true });
  onScroll();

  // A slideshow (the partial "slideshow" in partials/event.gohtml) shows one slide at a time and changes to the next
  // every six seconds, with a fade (stage.css). It never starts by itself for a visitor whose system asks for less
  // motion, or while the page is edited (data-still); it waits while the pointer or the focus is on it; and once a
  // visitor steps through the slides (the arrows, the dots, a swipe) it stops for good, so that what they chose stays
  // (WCAG 2.2.2). The button below it pauses and plays it, and says which it will do.
  const INTERVAL = 6000;
  const lessMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
  document.querySelectorAll('[data-slideshow]').forEach(function (show) {
    const slides = Array.prototype.slice.call(show.querySelectorAll('.show-slide'));
    if (slides.length < 2) return;
    const words = show.dataset;
    const track = show.querySelector('.show-track');
    const count = show.querySelector('.show-count');
    const toggle = show.querySelector('[data-play-toggle]');
    const label = toggle.querySelector('span');
    const total = String(slides.length);
    const numbered = function (text, i) {
      return text.replace('{n}', String(i + 1)).replace('{count}', total);
    };
    let at = 0;
    let playing = !lessMotion.matches && !('still' in words);
    let held = false;
    let timer = null;

    const dots = slides.map(function (slide, i) {
      slide.setAttribute('aria-label', numbered(words.slide, i));
      const dot = document.createElement('button');
      dot.type = 'button';
      dot.className = 'show-dot';
      dot.setAttribute('aria-label', numbered(words.dot, i));
      dot.addEventListener('click', function () {
        stop();
        go(i);
      });
      show.querySelector('.show-dots').appendChild(dot);
      return dot;
    });

    function go(i) {
      at = (i + slides.length) % slides.length;
      slides.forEach(function (slide, k) {
        slide.classList.toggle('is-current', k === at);
      });
      dots.forEach(function (dot, k) {
        if (k === at) dot.setAttribute('aria-current', 'true');
        else dot.removeAttribute('aria-current');
      });
      count.textContent = at + 1 + ' / ' + total;
      schedule();
    }

    // the next change, while the slides change by themselves and nobody is on them; the bar of the current dot fills
    // up meanwhile (class is-playing, taken away and set again so that it starts anew)
    function schedule() {
      clearTimeout(timer);
      show.classList.remove('is-playing');
      // a screen reader hears of a new slide only while they do not change by themselves
      track.setAttribute('aria-live', playing ? 'off' : 'polite');
      toggle.classList.toggle('is-paused', !playing);
      label.textContent = playing ? words.pause : words.play;
      if (!playing || held) return;
      void show.offsetWidth; // a new frame for the animation
      show.classList.add('is-playing');
      timer = setTimeout(function () {
        go(at + 1);
      }, INTERVAL);
    }

    function stop() {
      playing = false;
      schedule();
    }

    function hold(on) {
      held = on;
      schedule();
    }

    show.querySelectorAll('[hidden]').forEach(function (part) {
      part.hidden = false;
    });
    show.style.setProperty('--show-interval', INTERVAL / 1000 + 's');
    show.classList.add('is-live');
    toggle.addEventListener('click', function () {
      playing = !playing;
      schedule();
    });
    show.querySelectorAll('[data-step]').forEach(function (button) {
      button.addEventListener('click', function () {
        stop();
        go(at + Number(button.dataset.step));
      });
    });
    show.addEventListener('pointerenter', function (e) {
      if (e.pointerType === 'mouse') hold(true);
    });
    show.addEventListener('pointerleave', function (e) {
      if (e.pointerType === 'mouse') hold(false);
    });
    show.addEventListener('focusin', function () {
      hold(true);
    });
    show.addEventListener('focusout', function (e) {
      if (!show.contains(e.relatedTarget)) hold(false);
    });
    // a swipe across the image steps, as the slides side by side did without the script
    let startX = null;
    track.addEventListener('pointerdown', function (e) {
      if (e.pointerType !== 'mouse') startX = e.clientX;
    });
    track.addEventListener('pointerup', function (e) {
      if (startX === null) return;
      const moved = e.clientX - startX;
      startX = null;
      if (Math.abs(moved) < 40) return;
      stop();
      go(at + (moved < 0 ? 1 : -1));
    });
    track.addEventListener('pointercancel', function () {
      startX = null;
    });
    lessMotion.addEventListener('change', function () {
      if (lessMotion.matches) stop();
    });
    go(0);
  });
})();
