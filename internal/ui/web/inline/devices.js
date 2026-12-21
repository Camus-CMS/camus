// Direct editing: the page as on another device. The switch Desktop | Tablet | Phone (in the bar, and in the view
// without editing beside the button that turns editing on) shows the page in a frame of the size of a tablet or a phone
// over the page itself: the theme lays it out as on that device, and the page is edited in the frame as in the window
// (inline/core.js knows the frame by its name). What the editor in the frame shows at the bottom of its page (the bar,
// or the button that turns editing on) stands below the frame instead, outside the page, with this switch in it.
// Desktop, or Escape, closes the frame and loads the page in the window again: with what was changed in the frame, in
// the mode the frame was in (editing or the view), at the place it showed. Below 30rem the window is a phone already
// and the switch gives way (inline.css).
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const { LANG, framed, h, icon, info, keepPlace, t } = E;

  // The window of a common tablet and phone, upright, in CSS pixels.
  const DEVICES = {
    desktop: { icon: 'desktop', label: () => t('Desktop') },
    tablet: { icon: 'tablet', label: () => t('Tablet'), width: 768, height: 1024 },
    phone: { icon: 'smartphone', label: () => t('Mobile phone'), width: 390, height: 844 },
  };
  const FRAME = 'camus-device'; // the name of the frame, which the editor in it knows (inline/core.js)
  const BEZEL = 10; // the border around the window of the device (inline.css)
  const ROOM = 16; // the room around the frame and below it
  // the device view while it is open: { device, el, frame, foot, size, docked (the bar of the frame below it) }
  let view = null;
  // In the frame: the editor of the page around it, which shows the bar of this one below the frame.
  const host = framed ? hostEditor() : null;

  function hostEditor() {
    try {
      const outer = window.parent.Camus && window.parent.Camus.inline;
      return outer && outer.dock ? outer : null;
    } catch {
      return null; // a page of another host around the frame
    }
  }

  // The switch Desktop | Tablet | Phone: a segmented button of icons, the device shown checked. In the frame only the
  // place for it, where the page around the frame puts its own (see dock).
  function deviceSwitch() {
    if (framed) return host ? h('span', { class: 'camus-devslot' }) : null;
    const shown = view ? view.device : 'desktop';
    return h(
      'div',
      { class: 'camus-switch camus-devices', role: 'group', 'aria-label': t('Device') },
      Object.entries(DEVICES).map(([name, device]) =>
        h(
          'button',
          {
            type: 'button',
            class: 'camus-seg',
            title: device.width
              ? device.label() + ' (' + device.width + ' × ' + device.height + ')'
              : t('The page in the whole window'),
            'aria-label': device.label(),
            'aria-pressed': String(name === shown),
            'data-device': name,
            onclick: () => show(name),
          },
          icon(device.icon),
        ),
      ),
    );
  }

  // Shows what the editor puts at the bottom of the page (the bar, or the button that turns editing on): in the page,
  // or, in the frame, below the frame, outside the page (until the frame leaves the page).
  function showBar(el) {
    if (host && host.dock(el)) {
      document.documentElement.classList.add('camus-docked');
      window.addEventListener('pagehide', () => host.undock(el));
    } else document.body.append(el);
  }

  async function show(name) {
    if (name === (view ? view.device : 'desktop')) return;
    if (name === 'desktop') return close();
    if (view) {
      view.device = name;
      for (const btn of view.el.querySelectorAll('[data-device]'))
        btn.setAttribute('aria-pressed', String(btn.dataset.device === name));
      return fit();
    }
    // what is typed goes into the draft first: the frame loads the page from it (another click may have opened it
    // meanwhile)
    if (info.active !== false && !(await E.flush(false, () => show(name)))) return;
    if (view) show(name);
    else open(name);
  }

  // The frame, and below it the switch and the size until the page in the frame puts its bar there (see dock).
  function open(name) {
    keepPlace(); // the frame opens at the place the page shows (inline/place.js)
    view = { device: name, docked: null };
    view.size = h('span', { class: 'camus-devsize' });
    view.foot = h('div', { class: 'camus-devfoot' }, deviceSwitch(), view.size);
    view.frame = h('iframe', { name: FRAME, src: location.pathname + location.search, title: t('Device view') });
    view.el = h(
      'div',
      { class: 'camus-devview', role: 'dialog', 'aria-modal': 'true', 'aria-label': t('Device view'), lang: LANG },
      view.frame,
      view.foot,
    );
    document.body.append(view.el);
    document.documentElement.classList.add('camus-devicing');
    fit();
    window.addEventListener('resize', fit);
    document.addEventListener('keydown', (ev) => {
      if (ev.key === 'Escape' && view) {
        ev.preventDefault();
        close();
      }
    });
    // the editor of the page itself says nothing while the one in the frame works (inline/presence.js)
    document.dispatchEvent(new CustomEvent('camus:device', { detail: { device: name } }));
    view.foot.querySelector('[aria-pressed="true"]').focus();
  }

  // Puts the bar (or the button) of the editor in the frame below the frame, with the switch of the devices and the
  // size in the place it keeps for them; false where no frame is open. undock takes it away when the frame leaves its
  // page: the switch below the frame stands in for it until the next page puts its own there.
  function dock(el) {
    if (!view) return false;
    const focused = view.foot.contains(document.activeElement);
    if (view.docked) view.docked.remove();
    view.docked = el;
    view.frame.after(el);
    const slot = el.querySelector('.camus-devslot');
    if (slot) slot.replaceWith(deviceSwitch(), view.size);
    view.foot.hidden = true;
    if (focused) el.querySelector('[data-device][aria-pressed="true"]')?.focus();
    fit();
    return true;
  }
  function undock(el) {
    if (!view || view.docked !== el) return;
    el.remove();
    view.docked = null;
    view.foot.append(view.size);
    view.foot.hidden = false;
    fit();
  }

  // The frame is as large as the window of the device where the browser window has room for it beside what stands
  // below it, else as large as the room; the size says how large.
  function fit() {
    if (!view) return;
    const device = DEVICES[view.device];
    const below = (view.docked || view.foot).offsetHeight || 64;
    const width = Math.max(240, Math.min(device.width, window.innerWidth - 2 * ROOM - 2 * BEZEL));
    const height = Math.max(240, Math.min(device.height, window.innerHeight - below - 3 * ROOM - 2 * BEZEL));
    view.frame.style.width = width + 'px';
    view.frame.style.height = height + 'px';
    view.size.textContent = width + ' × ' + height;
    view.el.dataset.device = view.device;
  }

  // Back to the whole window: what is typed in the frame goes into the draft first; then the window loads the page
  // the frame shows (it may have followed a link, or turned editing on or off), at the place it shows.
  async function close() {
    if (!view) return;
    const here = location.pathname + location.search;
    let to = here;
    try {
      const inner = view.frame.contentWindow;
      const editor = inner.Camus && inner.Camus.inline;
      if (editor && editor.dirtyFields && editor.dirtyFields().length && !(await editor.flush(false, close))) return;
      if (editor && editor.keepPlace) editor.keepPlace();
      if (inner.location.origin === location.origin) to = inner.location.pathname + inner.location.search;
    } catch {
      /* a page of another host in the frame: back to this page */
    }
    if (to === here) location.reload();
    else location.href = to;
  }

  Object.assign(E, { deviceSwitch, dock, showBar, undock });
})();
