// Podium: the height of the bar at the top for what sticks below it, and the tabs of the days of the program. Without
// the script the days stand one below the other and the tabs jump to them.
(() => {
  const root = document.documentElement;
  const header = document.querySelector('.site-header');
  if (header) {
    const measure = () => root.style.setProperty('--bar-h', `${header.offsetHeight}px`);
    measure();
    new ResizeObserver(measure).observe(header);
  }

  // One day at a time: the one the address names (#2027-03-17), otherwise today, otherwise the first.
  const tabs = document.querySelector('[data-day-tabs]');
  if (!tabs) return;
  const days = [...document.querySelectorAll('[data-day]')];
  const links = [...tabs.querySelectorAll('[data-day-tab]')];
  const show = (id) => {
    for (const day of days) day.hidden = day.dataset.day !== id;
    for (const link of links) {
      if (link.dataset.dayTab === id) link.setAttribute('aria-current', 'true');
      else link.removeAttribute('aria-current');
    }
  };
  const known = (id) => days.some((day) => day.dataset.day === id);
  const now = new Date();
  const pad = (n) => String(n).padStart(2, '0');
  const today = `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
  const wanted = decodeURIComponent(location.hash.slice(1));
  show(known(wanted) ? wanted : known(today) ? today : days[0].dataset.day);
  for (const link of links) {
    link.addEventListener('click', (event) => {
      event.preventDefault();
      show(link.dataset.dayTab);
      history.replaceState(null, '', `#${link.dataset.dayTab}`);
    });
  }
  addEventListener('hashchange', () => {
    const id = decodeURIComponent(location.hash.slice(1));
    if (known(id)) show(id);
  });
})();
