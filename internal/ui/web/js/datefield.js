// A field for a date, a date and time or a time of day that shows when it is empty: Safari draws the day of today into
// an empty one, as if it held it, and neither Safari nor Chrome empties one with a click. The editorial UI and direct
// editing in the page (inline.js, which loads this file too) put every such input into one.
//
// C.dateField(input, opts) → a wrapper around input with "not set" over it while it is empty and has not the focus
// (the browser's own text is hidden then; with the focus it shows, so that a date can be typed), and a button that
// empties it, which sends "input" and "change" as typing would, so that whoever listens to the field hears of it.
// opts.prefix goes in front of the classes ("camus-" in the page, whose classes no theme style meets), opts.iconClass
// is the class of the icon there, opts.className a class of the wrapper more ("grow" in a row). wrapper.sync() says
// again whether the field is empty, after a script set its value.
(function () {
  'use strict';
  const C = (window.Camus = window.Camus || {});

  function dateField(input, opts = {}) {
    const prefix = opts.prefix || '';
    const wrapper = document.createElement('span');
    wrapper.className = prefix + 'date-field' + (opts.className ? ' ' + opts.className : '');
    const unset = document.createElement('span');
    unset.className = prefix + 'date-unset';
    unset.setAttribute('aria-hidden', 'true'); // a screen reader says of the input itself that it is empty
    unset.textContent = C.t('not set');
    const clear = document.createElement('button');
    clear.type = 'button';
    clear.className = prefix + 'date-clear';
    clear.setAttribute('aria-label', C.t('Clear'));
    clear.title = C.t('Clear');
    clear.append(C.icon('close', opts.iconClass));
    const sync = () => {
      wrapper.toggleAttribute('data-empty', !input.value);
      clear.hidden = !input.value || input.disabled || input.readOnly;
    };
    input.addEventListener('input', sync);
    input.addEventListener('change', sync);
    clear.addEventListener('click', () => {
      input.value = '';
      input.dispatchEvent(new Event('input', { bubbles: true }));
      input.dispatchEvent(new Event('change', { bubbles: true }));
      // the button is gone now: the focus goes back to the field, where a date can be typed again
      input.focus();
    });
    wrapper.append(input, unset, clear);
    wrapper.sync = sync;
    sync();
    return wrapper;
  }

  C.dateField = dateField;
})();
