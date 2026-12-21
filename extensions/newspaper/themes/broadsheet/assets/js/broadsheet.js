// Broadsheet: today's date above the masthead in the language of the page, "Today" (with the time) for the dates of
// today in the lists, and the name of the newspaper in the bar of the sections once the masthead is out of view. The
// script writes the date, not the server, so the pages do not depend on the day and are kept as long as they do not
// change. Without the script the line above the masthead shows the edition only, and the lists show every date as it
// is.
(function () {
  const now = new Date();
  const pad = (n) => String(n).padStart(2, '0');
  const today = now.getFullYear() + '-' + pad(now.getMonth() + 1) + '-' + pad(now.getDate());
  const lang = document.documentElement.lang || undefined;

  for (const el of document.querySelectorAll('time[data-today]')) {
    el.dateTime = today;
    try {
      el.textContent = now.toLocaleDateString(lang, {
        weekday: 'long',
        day: 'numeric',
        month: 'long',
        year: 'numeric',
      });
    } catch {
      el.textContent = now.toLocaleDateString();
    }
  }

  for (const el of document.querySelectorAll('time[data-day]')) {
    if (el.dataset.day === today && el.dataset.todayLabel) {
      el.textContent = el.dataset.todayLabel;
      el.dataset.isToday = '';
    }
  }

  const masthead = document.querySelector('[data-masthead]');
  const bar = document.querySelector('[data-sections]');
  if (masthead && bar && 'IntersectionObserver' in window) {
    new IntersectionObserver(function (entries) {
      bar.classList.toggle('is-stuck', !entries[0].isIntersecting);
    }).observe(masthead);
  }
})();
