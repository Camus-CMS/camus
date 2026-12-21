// Dialogs, messages and the shared display of errors.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, icon, localInput, t, tf, tn } = C;

  // ---- Messages ----------------------------------------------------------------------------
  // The errors the UI showed last, for the help assistant (see ai.js): what went wrong is often what one asks about.
  const shown = [];
  function remember(message) {
    const text = (typeof message === 'string' ? message : (message && message.textContent) || '').trim();
    if (!text) return;
    shown.push(text.slice(0, 400));
    if (shown.length > 5) shown.shift();
  }

  function toast(msg, kind, ms) {
    if (kind === 'error') remember(msg);
    const box = document.getElementById('toasts');
    const el = h('div', { class: ['toast', kind || 'info'], role: kind === 'error' ? 'alert' : 'status' }, msg);
    box.append(el);
    setTimeout(() => el.remove(), ms || (kind === 'error' ? 9000 : 4000));
    return el;
  }

  // ---- Dialogs -------------------------------------------------------------------------------
  const stack = [];
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && stack.length) stack[stack.length - 1].close(null);
  });

  // modal({title, content, actions:[{label, kind, onClick(close)}], wide}) → {close, el, closed}
  function modal(opts) {
    const opener = document.activeElement;
    const overlay = h('div', { class: 'overlay' });
    const head = h(
      'header',
      {},
      h('h2', {}, opts.title || ''),
      h(
        'button',
        { class: 'icon', type: 'button', 'aria-label': t('Close'), title: t('Close'), onclick: () => api.close(null) },
        icon('close'),
      ),
    );
    const body = h('div', { class: 'dialog-body' }, opts.content);
    const foot = h('footer', {});
    const dlg = h(
      'div',
      {
        class: ['dialog', opts.wide && 'wide'],
        role: 'dialog',
        'aria-modal': 'true',
        'aria-label': opts.title || t('Dialog'),
      },
      head,
      body,
      foot,
    );
    overlay.append(dlg);
    overlay.addEventListener('mousedown', (e) => {
      if (e.target === overlay && !opts.persistent) api.close(null);
    });
    let resolve;
    const closed = new Promise((r) => {
      resolve = r;
    });
    // While an action that takes a while runs (one that returns a promise, such as a request to the server), the dialog
    // stands still: every action waits, so a second click does not start a second one (publishing after submitting),
    // and the content is inert, so nothing in it changes after the action has read it (a box ticked while publishing).
    // The button that started it turns meanwhile and keeps the focus. Closing stays possible: what runs goes on (the
    // import of a site says so).
    let running = false;
    let buttons = []; // [button, action] of the actions shown
    let wanted = null; // what the action put the focus on meanwhile (see focus): inert until it is done
    async function run(action, button) {
      if (running || !action.onClick) return;
      const result = action.onClick(api.close, api);
      if (!result || typeof result.then !== 'function') return;
      running = true;
      const before = document.activeElement;
      stand(button);
      try {
        await result;
      } finally {
        running = false;
        resume(button, before);
      }
    }
    function stand(button) {
      dlg.setAttribute('aria-busy', 'true');
      body.setAttribute('inert', '');
      for (const [btn] of buttons) btn.disabled = btn !== button;
      if (!button) return;
      // disabled, it would lose the focus; it only refuses clicks until the action is done (see run)
      button.setAttribute('aria-disabled', 'true');
      button.classList.add('busy');
      button.prepend(h('span', { class: 'btn-spinner', 'aria-hidden': 'true' }));
      if (dlg.contains(document.activeElement) || document.activeElement === document.body) button.focus();
    }
    function resume(button, before) {
      dlg.removeAttribute('aria-busy');
      body.removeAttribute('inert');
      for (const [btn, shown] of buttons) btn.disabled = !!shown.disabled;
      if (button) {
        button.removeAttribute('aria-disabled');
        button.classList.remove('busy');
        const spinner = button.querySelector(':scope > .btn-spinner');
        if (spinner) spinner.remove();
      }
      if (!stack.includes(api)) return;
      // the focus where the action put it, else back where it was if the busy button is gone or disabled now
      const target = wanted || (button && button.isConnected && !button.disabled ? button : before);
      wanted = null;
      if (target && target !== document.activeElement && target.isConnected && dlg.contains(target)) target.focus();
    }
    const api = {
      el: dlg,
      body,
      foot,
      closed,
      close(result) {
        const i = stack.indexOf(api);
        if (i < 0) return;
        stack.splice(i, 1);
        overlay.remove();
        C.dialogs.refresh(); // the page behind it is no longer inert, so the focus can go back
        if (opener && opener.focus) opener.focus();
        resolve(result);
      },
      setActions(actions) {
        clear(foot);
        buttons = (actions || []).map((action) => [
          h(
            'button',
            {
              type: 'button',
              class: ['btn', action.kind],
              disabled: action.disabled || running,
              onclick: (e) => run(action, e.currentTarget),
            },
            action.label,
          ),
          action,
        ]);
        foot.append(...buttons.map(([btn]) => btn));
      },
      // focus(el) puts the focus on el in the dialog; while an action runs, once it is done (the content is inert
      // until then)
      focus(el) {
        if (running) wanted = el;
        else el.focus();
      },
    };
    api.setActions(opts.actions);
    stack.push(api);
    document.body.append(overlay);
    const first = dlg.querySelector('input:not([type=hidden]), textarea, select, .btn.primary, .btn');
    if (first) first.focus();
    return api;
  }

  async function confirmDialog(opts) {
    const res = await modal({
      title: opts.title,
      content: [h('p', {}, opts.message), opts.content],
      actions: [
        { label: opts.cancelLabel || t('Cancel'), onClick: (close) => close(false) },
        {
          label: opts.confirmLabel || t('OK'),
          kind: opts.danger ? 'danger' : 'primary',
          onClick: (close) => close(true),
        },
      ],
    }).closed;
    return res === true;
  }

  // Disable a button while an action is running.
  async function busy(btn, fn) {
    if (btn) btn.disabled = true;
    try {
      return await fn();
    } finally {
      if (btn) btn.disabled = false;
    }
  }

  // ---- When changes go live ------------------------------------------------------------------
  // A choice of when changes go live: now, or at a time, which is picked in the time zone of the browser and sent with
  // its offset. opts.label asks the question; opts.now names "now" (as soon as it is approved, say); opts.keep names a
  // time they have already, the first choice then; opts.at is the time the field starts with, chosen unless opts.keep
  // is; opts.onChange is told when the choice changes. value() is {} to keep the time, {now: true}, or {live_at}; null,
  // after a message, where the time is missing or past.
  let whens = 0;
  function whenField(opts = {}) {
    const name = 'when-' + ++whens;
    const first = opts.keep ? 'keep' : opts.at ? 'at' : 'now';
    const radio = (value) => h('input', { type: 'radio', name, value, checked: value === first });
    const keep = opts.keep ? radio('keep') : null;
    const now = radio('now');
    const later = radio('at');
    const input = h('input', {
      type: 'datetime-local',
      'aria-label': t('Date and time'),
      min: localInput(new Date()),
      value: opts.at ? localInput(opts.at) : '',
    });
    const label = opts.label || t('When does it go live?');
    const el = h(
      'div',
      { class: 'stack when', role: 'radiogroup', 'aria-label': label, 'data-info': 'when' },
      h('span', {}, label),
      keep ? h('label', { class: 'check' }, keep, ' ', opts.keep) : null,
      h('label', { class: 'check' }, now, ' ', opts.now || t('Now')),
      h(
        'span',
        { class: 'check' },
        h('label', { class: 'check' }, later, ' ', t('At')),
        C.dateField(input, { className: 'grow' }),
      ),
    );
    const changed = () => opts.onChange && opts.onChange();
    el.addEventListener('change', (e) => {
      if (e.target !== input) changed();
    });
    // picking a time chooses it
    const pick = () => {
      if (later.checked) return;
      later.checked = true;
      changed();
    };
    input.addEventListener('focus', pick);
    input.addEventListener('input', pick);
    return {
      el,
      timed: () => later.checked,
      value() {
        if (keep && keep.checked) return {};
        if (now.checked) return { now: true };
        const at = new Date(input.value);
        if (!input.value || isNaN(at)) {
          toast(t('Choose the date and the time.'), 'error');
          input.focus();
          return null;
        }
        if (at <= new Date()) {
          toast(t('The time lies in the past.'), 'error');
          input.focus();
          return null;
        }
        return { live_at: at.toISOString().replace(/\.\d{3}Z$/, 'Z') };
      },
    };
  }

  // ---- Making errors readable (the server's messages are translated by api.js) -------------

  function editLink(resourcePath, label) {
    return h('a', { href: '#/edit' + resourcePath }, label || t('Edit'));
  }

  // What the checks of the plugins found in the pages of a release (publish.CheckFinding): per finding the plugin and
  // its check, the page with a link to its editor (which calls onLeave, if given, to close a dialog), what is wrong and
  // where to read more. A link of a plugin opens only where it is a web address.
  function checkFindings(findings, onLeave) {
    const web = (link) => /^https?:\/\//i.test(link || '');
    return h(
      'ul',
      { class: 'problems plugin-findings' },
      findings.map((finding) =>
        h(
          'li',
          { 'data-plugin': finding.plugin, 'data-path': finding.path || null },
          h('strong', {}, finding.title || finding.plugin),
          finding.check ? [' · ', finding.check] : null,
          ': ',
          finding.path
            ? [
                h('code', {}, finding.path),
                ' ',
                h('a', { href: '#/edit' + finding.path, onclick: () => onLeave && onLeave() }, t('Edit')),
              ]
            : finding.address
              ? h('code', {}, finding.address)
              : t('all the pages of the site {site}', { site: finding.site }),
          h(
            'div',
            {},
            finding.failed ? t('The plugin did not answer: {error}', { error: finding.message }) : finding.message,
            web(finding.link)
              ? [' ', h('a', { href: finding.link, target: '_blank', rel: 'noopener noreferrer' }, t('Read more'))]
              : null,
          ),
        ),
      ),
    );
  }

  // The pages that still refer to what was to go (a page or a file that is deleted): those the user sees, and how many
  // they do not see.
  function referrers(details) {
    const seen = details.referenced_by || [];
    if (!seen.length && !details.referenced_unseen) return [];
    return [
      h('p', {}, t('Still referred to by:')),
      h(
        'ul',
        { class: 'problems' },
        seen.map((p) => h('li', {}, h('code', {}, p), ' ', editLink(p))),
        details.referenced_unseen
          ? h(
              'li',
              { 'data-info': 'unseen' },
              tn(details.referenced_unseen, '{n} page you do not see', '{n} pages you do not see'),
            )
          : null,
      ),
    ];
  }

  // Details of an error: broken references, invalid models, barriers in pages, theme problems.
  function problems(err) {
    const details = err.data || {};
    const out = [];
    out.push(h('p', { class: 'error-msg' }, err.message));
    const rep = details.report;
    if (rep && rep.broken && rep.broken.length) {
      out.push(h('h3', {}, t('Broken references')));
      out.push(
        h(
          'ul',
          { class: 'problems' },
          rep.broken.map((link) =>
            h(
              'li',
              {},
              tf('{page} refers to {ref}, which does not exist.', {
                page: h('code', {}, link.from),
                ref: h('code', {}, 'ref:' + link.ref),
              }),
              ' ',
              editLink(link.from),
            ),
          ),
        ),
      );
    }
    if (rep && rep.invalid && rep.invalid.length) {
      out.push(h('h3', {}, t('Invalid pages')));
      out.push(
        h(
          'ul',
          { class: 'problems' },
          rep.invalid.map((b) => h('li', {}, h('code', {}, b.path), ': ', b.error, ' ', editLink(b.path))),
        ),
      );
    }
    if (rep && rep.translations && rep.translations.length) {
      out.push(h('h3', {}, t('Translations')));
      out.push(
        h(
          'ul',
          { class: 'problems' },
          rep.translations.map((p) =>
            h('li', {}, h('code', {}, p.path), ': ', api.message(p.message), ' ', editLink(p.path)),
          ),
        ),
      );
    }
    if (details.unseen)
      out.push(
        h(
          'p',
          { class: 'muted', 'data-info': 'unseen' },
          tn(details.unseen, 'And {n} problem in pages you do not see.', 'And {n} problems in pages you do not see.'),
        ),
      );
    if (details.site_problems && details.site_problems.length > 1) {
      // the first one is the message above
      out.push(h('h3', {}, t('Problems with the sites')));
      out.push(
        h(
          'ul',
          { class: 'problems' },
          details.site_problems.map((p) => h('li', {}, api.message(p))),
        ),
      );
    }
    if (details.accessibility && details.accessibility.length) {
      // a site that requires accessibility: the pages with errors in their content, each with what the check found
      out.push(h('h3', {}, t('Barriers for people with disabilities')));
      out.push(
        h(
          'ul',
          { class: 'problems a11y-pages' },
          details.accessibility.map((page) =>
            h(
              'li',
              { 'data-path': page.path },
              h('code', {}, page.path),
              ' ',
              editLink(page.path),
              C.accessibility.list(page.findings || []),
            ),
          ),
        ),
      );
    }
    if (details.plugin_checks && details.plugin_checks.length) {
      out.push(h('h3', {}, t('What the checks of the plugins found')));
      out.push(checkFindings(details.plugin_checks));
    }
    if (details.problems && details.problems.length) {
      out.push(h('h3', {}, t('Theme problems')));
      out.push(
        h(
          'ul',
          { class: 'problems' },
          details.problems.map((problem) =>
            h(
              'li',
              {},
              typeof problem === 'string'
                ? problem
                : [
                    h('strong', {}, problem.site),
                    ': ',
                    problem.message,
                    problem.path ? [' ', editLink(problem.path)] : null,
                  ],
            ),
          ),
        ),
      );
    }
    out.push(...referrers(details));
    return h('div', {}, out);
  }

  function errorDialog(title, err) {
    remember(err.message);
    return modal({
      title,
      content: problems(err),
      actions: [{ label: t('Close'), kind: 'primary', onClick: (close) => close() }],
    });
  }

  // Show the error of a call as a message; true if it was an error.
  function reportError(err, what) {
    if (!(err instanceof api.ApiError)) throw err;
    if (err.status === 401) toast(t('Not signed in.'), 'error');
    else if (err.status === 403) toast(t('You do not have permission for this.'), 'error');
    else if (
      err.data &&
      (err.data.report ||
        err.data.problems ||
        err.data.accessibility ||
        (err.data.referenced_by && err.data.referenced_by.length) ||
        err.data.referenced_unseen ||
        (err.data.site_problems && err.data.site_problems.length > 1))
    )
      errorDialog(what || t('That did not work'), err);
    else toast((what ? what + ': ' : '') + err.message, 'error');
    return true;
  }

  // Like reportError, but a refusal (403) that the server gives a reason for which this interface knows (such as the
  // four-eyes approval: "nobody approves changes they wrote themselves") is shown with that reason.
  function reportRefusal(err, what) {
    if (err instanceof api.ApiError && err.status === 403 && err.message !== err.raw) {
      toast((what ? what + ': ' : '') + err.message, 'error');
      return true;
    }
    return reportError(err, what);
  }

  // A small dropdown menu: a button that opens a list of actions.
  //   items: [{ id, label, onClick, disabled, title, icon, checked }]: an item with "checked" (true or false) is one of
  //   a choice, marked when it is the chosen one. opts.icon makes the button an icon button, with the label as its
  //   name. Keyboard: Enter/Space/ArrowDown open it, ArrowUp/ArrowDown move, Escape closes it and returns the focus to
  //   the button; a click anywhere else closes it too. The menu returned can also be opened at a point of the window
  //   (openAt, see contextMenu).
  function menu(label, items, opts = {}) {
    const button = opts.icon
      ? h(
          'button',
          {
            type: 'button',
            class: ['icon', opts.class],
            'aria-haspopup': 'menu',
            'aria-expanded': 'false',
            'data-menu': opts.id || null,
            'aria-label': label,
            title: opts.title || label,
          },
          icon(opts.icon),
        )
      : h(
          'button',
          {
            type: 'button',
            class: ['btn', 'small', opts.class],
            'aria-haspopup': 'menu',
            'aria-expanded': 'false',
            'data-menu': opts.id || null,
            title: opts.title || null,
          },
          label,
          icon('caret-down'),
        );
    const choice = items.some((item) => typeof item.checked === 'boolean');
    const entries = items.map((item) =>
      h(
        'li',
        { role: 'none' },
        h(
          'button',
          {
            type: 'button',
            role: choice ? 'menuitemradio' : 'menuitem',
            'aria-checked': choice ? String(!!item.checked) : null,
            class: ['menu-item', item.danger && 'danger'],
            disabled: item.disabled,
            title: item.title || null,
            'data-action': item.id || null,
            onclick: () => {
              close();
              if (item.onClick) item.onClick();
            },
          },
          item.icon ? icon(item.icon) : null,
          h('span', { class: 'grow' }, item.label),
          item.checked ? icon('check') : null,
        ),
      ),
    );
    const list = h('ul', { class: 'menu', role: 'menu', hidden: true }, entries);
    const wrap = h('span', { class: 'menu-wrap' }, button, list);
    const enabledItems = () => [...list.querySelectorAll('.menu-item:not([disabled])')];

    function onOutsideClick(e) {
      if (!list.contains(e.target) && (e.type === 'contextmenu' || !wrap.contains(e.target))) close();
    }
    function onKey(e) {
      const buttons = enabledItems();
      const at = buttons.indexOf(document.activeElement);
      if (e.key === 'Escape') {
        e.preventDefault();
        close();
        button.focus();
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        (buttons[(at + 1) % buttons.length] || buttons[0]).focus();
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        (buttons[(at - 1 + buttons.length) % buttons.length] || buttons[0]).focus();
      } else if (e.key === 'Tab') close();
    }
    // The list is positioned relative to the window, not to its row: inside a table or a card with "overflow: hidden"
    // an absolutely positioned list is cut off (or makes the container scroll) when its row is near the bottom. It
    // opens below the button, or above it when there is not enough room below, with its right edge on the button's, and
    // always stays inside the window. Opened at a point (a right-click), it begins there, as a menu of the desktop
    // does.
    let point = null;
    function place() {
      const box = point
        ? { top: point.y, bottom: point.y, left: point.x, right: point.x }
        : button.getBoundingClientRect();
      const height = list.offsetHeight,
        width = list.offsetWidth;
      const gap = point ? 0 : 4,
        edge = 8;
      const room = { below: window.innerHeight - box.bottom, above: box.top };
      const up = room.below < height + gap + edge && room.above > room.below;
      const top = Math.max(
        edge,
        Math.min(up ? box.top - height - gap : box.bottom + gap, window.innerHeight - height - edge),
      );
      // the list ends where the button ends: at its right, or at its left where the line goes from right to left; at a
      // point it begins there, to the right of it or, from right to left, to the left
      const rtl = getComputedStyle(list).direction === 'rtl';
      const end = point ? (rtl ? box.left - width : box.left) : rtl ? box.left : box.right - width;
      const left = Math.max(edge, Math.min(end, window.innerWidth - width - edge));
      list.style.position = 'fixed';
      list.style.margin = '0';
      list.style.right = 'auto';
      list.style.top = top + 'px';
      list.style.left = left + 'px';
      list.dataset.placement = up ? 'up' : 'down';
    }
    // The list follows the button only while nothing moves; when the page scrolls or resizes it closes, like a native
    // menu.
    const onMove = (e) => {
      if (!list.contains(e.target)) close();
    };
    function open() {
      list.hidden = false;
      place();
      button.setAttribute('aria-expanded', 'true');
      document.addEventListener('click', onOutsideClick, true);
      document.addEventListener('contextmenu', onOutsideClick, true);
      document.addEventListener('keydown', onKey);
      window.addEventListener('scroll', onMove, true);
      window.addEventListener('resize', onMove);
      const first = enabledItems()[0];
      if (first) first.focus();
    }
    function close() {
      list.hidden = true;
      button.setAttribute('aria-expanded', 'false');
      for (const property of ['position', 'margin', 'right', 'top', 'left']) list.style.removeProperty(property);
      delete list.dataset.placement;
      point = null;
      document.removeEventListener('click', onOutsideClick, true);
      document.removeEventListener('contextmenu', onOutsideClick, true);
      document.removeEventListener('keydown', onKey);
      window.removeEventListener('scroll', onMove, true);
      window.removeEventListener('resize', onMove);
    }
    button.addEventListener('click', () => (list.hidden ? open() : close()));
    // at a point of the window (x, y), or at the button without one
    wrap.openAt = (x, y) => {
      if (!list.hidden) close();
      point = x === undefined ? null : { x, y };
      open();
    };
    button.addEventListener('keydown', (e) => {
      if (e.key === 'ArrowDown' && list.hidden) {
        e.preventDefault();
        open();
      }
    });
    return wrap;
  }

  // A right-click on a row of a list or on a card (target) opens its menu (moreMenu, made by menu) at the pointer, as
  // the desktop does; the key of the context menu (or Shift+F10) opens it at its button. A right-click with Shift held
  // keeps the menu of the browser, for a link to open elsewhere, and so does one in a field, to paste.
  function contextMenu(target, moreMenu) {
    if (!moreMenu) return;
    target.addEventListener('contextmenu', (e) => {
      if (e.target.closest('input, textarea, select, [contenteditable="true"]')) return;
      const fromKeyboard = e.button !== 2;
      if (e.shiftKey && !fromKeyboard) return;
      e.preventDefault();
      if (fromKeyboard) moreMenu.openAt();
      else moreMenu.openAt(e.clientX, e.clientY);
    });
  }

  C.ui = {
    toast,
    modal,
    confirmDialog,
    busy,
    problems,
    errorDialog,
    reportError,
    reportRefusal,
    editLink,
    checkFindings,
    menu,
    contextMenu,
    whenField,
    recentErrors: () => shown.slice(),
  };
})();
