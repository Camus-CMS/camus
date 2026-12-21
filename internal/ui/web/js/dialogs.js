// Keeps the keyboard in an open dialog, in the editorial UI and in the editor of a page (both load this file): while a
// modal dialog is open (role dialog, aria-modal true), the page behind it is inert, so neither the keyboard nor a
// screen reader wanders off into it, and Tab and Shift+Tab go round within the dialog (WCAG 2.1, 2.1.2 and 2.4.3).
// When it closes, the focus goes back to where it was before it opened, unless the dialog put it somewhere itself.
//
// Every dialog gets this, wherever it is made: the page is watched for them, so a dialog only has to say what it is.
// Behind it means before it: what the dialog opens itself (a menu, a toolbar, the next dialog) comes after it in the
// page and stays usable. A region that announces messages (aria-live, such as the toasts) stays out of the inert part,
// so that what goes wrong in the dialog is still read out.
(function () {
  'use strict';
  const C = (window.Camus = window.Camus || {});

  const MODAL = '[role="dialog"][aria-modal="true"], [role="alertdialog"][aria-modal="true"]';
  const LIVE = '[aria-live], [role="status"], [role="alert"], [role="log"]';
  const FOCUSABLE = [
    'a[href]',
    'button:not([disabled])',
    'input:not([disabled]):not([type="hidden"])',
    'select:not([disabled])',
    'textarea:not([disabled])',
    '[contenteditable="true"]',
    '[tabindex]:not([tabindex="-1"])',
    'summary',
    'iframe',
  ].join(', ');

  const made = new Set(); // the elements made inert here, to give back as they were
  let open = []; // {dialog, before}: the dialogs open, the lowest first, with the element focused before each
  const recent = []; // the elements focused most recently, the last one last

  // visible: el is in the page and shown. A dialog below the one on top counts although it is inert then.
  const visible = (el) =>
    el.isConnected &&
    !el.closest('[hidden]') &&
    (typeof el.checkVisibility !== 'function' || el.checkVisibility({ visibilityProperty: true }));

  // dialogs are the dialogs open, the one on top last.
  const dialogs = () => [...document.querySelectorAll(MODAL)].filter(visible);
  function top() {
    const all = dialogs();
    return all[all.length - 1] || null;
  }

  // stops are the places in the dialog the keyboard reaches, in their order.
  const stops = (dialog) =>
    [...dialog.querySelectorAll(FOCUSABLE)].filter((el) => visible(el) && !el.closest('[inert]'));

  // outermost is the element of the page (a child of <body>) that holds el.
  function outermost(el) {
    let node = el;
    while (node.parentElement && node.parentElement !== document.body) node = node.parentElement;
    return node;
  }

  // within: el is in the dialog or in what it opened after it (a menu in the page after the dialog).
  function within(el, dialog) {
    if (!el || dialog.contains(el)) return true;
    const own = outermost(dialog);
    const other = outermost(el);
    return other !== own && !!(own.compareDocumentPosition(other) & Node.DOCUMENT_POSITION_FOLLOWING);
  }

  // behind are the elements behind the dialog: those before it at the top of the page, and on every level below that
  // the others beside the way down to it, but not a region that announces messages.
  function behind(dialog) {
    const out = [];
    for (let node = dialog; node.parentElement && node !== document.body; node = node.parentElement) {
      const parent = node.parentElement;
      for (const sibling of parent.children) {
        if (sibling === node) {
          if (parent === document.body) break;
          continue;
        }
        if (!/^(SCRIPT|STYLE|LINK|TEMPLATE)$/.test(sibling.tagName) && !sibling.matches(LIVE)) out.push(sibling);
      }
    }
    return out;
  }

  const usable = (el) => el && el.isConnected && !el.closest('[inert], [hidden]') && el !== document.body;

  // focusLost: the focus is nowhere, or where nobody can reach it now.
  function focusLost() {
    const active = document.activeElement;
    return !active || active === document.body || !active.isConnected || !!active.closest('[inert]');
  }

  // refresh makes the page fit the dialogs open now: the part behind the one on top inert, the rest not; the focus
  // into a dialog that opened without taking it, and back to where it was before one that closed.
  function refresh() {
    if (!document) return; // the window closed meanwhile
    const dialog = top();
    const inert = new Set(dialog ? behind(dialog) : []);
    for (const el of made) {
      if (inert.has(el)) continue;
      el.removeAttribute('inert');
      made.delete(el);
    }
    for (const el of inert) {
      if (el.hasAttribute('inert')) continue;
      el.setAttribute('inert', '');
      made.add(el);
    }

    const still = dialogs();
    const closed = open.filter((entry) => !still.includes(entry.dialog));
    open = open.filter((entry) => still.includes(entry.dialog));
    for (const added of still.filter((el) => !open.some((entry) => entry.dialog === el))) {
      const before = [...recent].reverse().find((el) => !added.contains(el)) || null;
      open.push({ dialog: added, before });
    }
    if (closed.length && focusLost()) {
      const back = [...closed].reverse().find((entry) => usable(entry.before));
      if (back) back.before.focus();
    }
    if (dialog && !within(document.activeElement, dialog)) enter(dialog, false);
  }

  // enter puts the focus on the first (or the last) stop of the dialog, or on the dialog itself where it has none.
  function enter(dialog, last) {
    const all = stops(dialog);
    const target = last ? all[all.length - 1] : all[0];
    if (target) return target.focus();
    if (!dialog.hasAttribute('tabindex')) dialog.setAttribute('tabindex', '-1');
    dialog.focus();
  }

  document.addEventListener('focusin', (event) => {
    recent.push(event.target);
    if (recent.length > 10) recent.shift();
    const dialog = top();
    if (dialog && !within(event.target, dialog)) enter(dialog, false);
  });

  // Tab on the last stop goes to the first, Shift+Tab on the first to the last. After the handlers of the dialog
  // itself, so that one that uses Tab (indenting in a list) keeps it.
  document.addEventListener('keydown', (event) => {
    if (event.key !== 'Tab' || event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey) return;
    const dialog = top();
    if (!dialog) return;
    const active = document.activeElement;
    if (active && !dialog.contains(active) && within(active, dialog)) return; // in a menu the dialog opened
    const all = stops(dialog);
    const first = all[0];
    const last = all[all.length - 1];
    if (!all.length || !dialog.contains(active)) {
      event.preventDefault();
      enter(dialog, event.shiftKey);
    } else if (event.shiftKey && (active === first || active === dialog)) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && active === last) {
      event.preventDefault();
      first.focus();
    }
  });

  // watch refreshes the page whenever a dialog may have opened or closed: an element added or removed, hidden or
  // made modal; every view opens its dialogs its own way, so this needs none of them to say so.
  function watch() {
    new MutationObserver(refresh).observe(document.body, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ['hidden', 'aria-modal', 'role'],
    });
    refresh();
  }
  if (document.body) watch();
  else document.addEventListener('DOMContentLoaded', watch);

  // C.dialogs.refresh(): at once, for a dialog that closes and hands the focus back itself, before the page watched
  // would see it (the element it focuses would still be inert then).
  C.dialogs = { refresh };
})();
