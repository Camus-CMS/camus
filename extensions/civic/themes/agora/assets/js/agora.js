// Agora: on a narrow screen the navigation behind a button, and the filter of the register of the services. Without the
// script the navigation stands there, wrapped, and the register is whole.
(() => {
  const nav = document.querySelector('[data-nav]');
  const toggle = nav?.querySelector('.nav-toggle');
  if (nav && toggle) {
    const setOpen = (open) => {
      toggle.setAttribute('aria-expanded', String(open));
      nav.classList.toggle('is-open', open);
    };
    nav.classList.add('has-toggle');
    toggle.hidden = false;
    toggle.addEventListener('click', () => setOpen(toggle.getAttribute('aria-expanded') !== 'true'));
    // Escape closes the open navigation and gives the focus back to its button
    nav.addEventListener('keydown', (event) => {
      if (event.key === 'Escape' && nav.classList.contains('is-open')) {
        setOpen(false);
        toggle.focus();
      }
    });
  }

  // The register: every word typed must be in an entry (its title or other name, its short description), without regard
  // to case and to the marks of the letters (ä as a, ß as ss), as the register sorts. The count is said once the typing
  // pauses, so that a screen reader does not read every letter's result.
  const register = document.querySelector('[data-register]');
  const field = register?.querySelector('[data-register-filter]');
  if (!register || !field) return;
  const normalize = (text) =>
    text
      .normalize('NFD')
      .replace(/\p{Mn}/gu, '')
      .toLowerCase()
      .replace(/ß/g, 'ss')
      .replace(/\s+/g, ' ');
  const input = field.querySelector('input');
  const count = field.querySelector('[role="status"]');
  const none = register.querySelector('[data-register-none]');
  const letters = register.querySelector('.letters');
  const sections = [...register.querySelectorAll('[data-letter-section]')];
  const entries = [...register.querySelectorAll('[data-entry]')].map((li) => ({ li, text: normalize(li.textContent) }));
  const say = (n) => (n === 1 ? register.dataset.singular : register.dataset.plural).replace('{n}', String(n));
  let timer;
  field.hidden = false;
  input.addEventListener('input', () => {
    const words = normalize(input.value).trim().split(' ').filter(Boolean);
    let shown = 0;
    for (const entry of entries) {
      const match = words.every((word) => entry.text.includes(word));
      entry.li.hidden = !match;
      if (match) shown += 1;
    }
    for (const section of sections) section.hidden = !section.querySelector('[data-entry]:not([hidden])');
    if (letters) letters.hidden = words.length > 0; // the letters lead to parts that may be hidden now
    none.hidden = shown > 0;
    clearTimeout(timer);
    timer = setTimeout(() => {
      count.textContent = say(shown);
    }, 500);
  });
})();
