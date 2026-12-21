// The conditions of the fields of a form page (see schema.FormConditions): a field whose box says data-show-if shows
// only while the field of that name shows and its value meets the condition, data-show-is (one-of, none-of, filled,
// empty, more, less) with the values of data-show-values (JSON). A field that does not show is hidden, and its inputs
// are switched off, so that the browser neither checks nor sends them; the server leaves them out all the same.
//
// And its steps: an element form-step (data-form-step) begins a step, up to the next one. Each step goes into a group
// named by its title, and one shows at a time, with a line that says which, and buttons to go back and on; the next
// one comes only once the fields of this one are right, as the browser checks them, and a step whose fields all do not
// show is passed over. The form is sent from the last step, after a check of every step; where the server found
// something wrong, the step of its first field shows.
//
// And its fields for files (data-max): a file larger than that, or more files than data-most, make the field wrong as
// soon as they are chosen, with the text of the field (data-too-large, data-too-many), so that a visitor does not wait
// for a large file to be sent in vain; the server checks them all the same.
/* global module -- the tests of the package run the script in Node */
(function () {
  'use strict';

  const DATE = /^\d{4}-\d{2}-\d{2}$/;
  // a number as visitors and editors write it: 12, -3, 2.5 or 2,5 (as schema.formNumber)
  function numberOf(text) {
    let s = String(text).trim();
    if (s.indexOf('.') < 0) s = s.replace(',', '.');
    return s !== '' && isFinite(s) ? Number(s) : null;
  }
  // the order of a value against a bound: as numbers where both are, else as dates; null where they cannot be compared
  function compare(value, bound) {
    const x = numberOf(value);
    const y = numberOf(bound);
    if (x !== null && y !== null) return x > y ? 1 : x < y ? -1 : 0;
    const a = String(value).trim();
    const b = String(bound).trim();
    if (DATE.test(a) && DATE.test(b)) return a > b ? 1 : a < b ? -1 : 0;
    return null;
  }

  // holds says whether the values of a field (none for an empty one) meet a condition (as schema.FormCondition.Holds).
  function holds(is, wanted, values) {
    const same = (value) => wanted.some((want) => want.toLowerCase() === value.toLowerCase());
    switch (is) {
      case 'filled':
        return values.length > 0;
      case 'empty':
        return values.length === 0;
      case 'none-of':
        return !values.some(same);
      case 'more':
      case 'less':
        return (
          wanted.length > 0 &&
          values.some((value) => {
            const order = compare(value, wanted[0]);
            return order !== null && (is === 'more' ? order > 0 : order < 0);
          })
        );
      default:
        return wanted.length ? values.some(same) : values.length > 0;
    }
  }

  // shownFields says, for each field, whether it shows: valuesOf(name) gives the values of the field of that name,
  // those of a field that does not show being none. A field by a field by another follows within a few rounds.
  function shownFields(fields, valuesOf) {
    const shown = new Map(fields.map((field) => [field.name, true]));
    for (let round = 0; round <= fields.length; round++) {
      for (const field of fields) {
        const values = shown.get(field.when) === false ? null : valuesOf(field.when);
        shown.set(field.name, values !== null && holds(field.is, field.values, values));
      }
    }
    return fields.map((field) => shown.get(field.name));
  }

  if (typeof module !== 'undefined') {
    module.exports = { shownFields: shownFields, holds: holds };
  }
  if (typeof document === 'undefined') return;

  // Each form of the page gets its conditions: a page may show several (the forms of form pages in elements), and each
  // brings this script after it, which takes on those before it that no copy took on yet.
  document.querySelectorAll('form[data-pow]:not([data-conditions-started])').forEach(function (form) {
    form.setAttribute('data-conditions-started', '');
    conditions(form);
    steps(form);
    files(form);
  });

  function files(form) {
    form.querySelectorAll('input[type="file"][data-max]').forEach((input) => {
      const check = (tell) => {
        const max = Number(input.dataset.max) || 0;
        const most = Number(input.dataset.most) || 1;
        const chosen = Array.prototype.slice.call(input.files || []);
        let problem = '';
        if (chosen.length > most) problem = input.dataset.tooMany || '';
        else if (max && chosen.some((file) => file.size > max)) problem = input.dataset.tooLarge || '';
        input.setCustomValidity(problem);
        if (problem && tell) input.reportValidity();
      };
      input.addEventListener('change', () => check(true));
      check(false);
    });
  }

  function steps(form) {
    const markers = Array.prototype.slice.call(form.querySelectorAll('[data-form-step]'));
    const container = markers.length ? markers[0].parentElement : null;
    // the steps as the theme rendered them: the elements of the fields in one box, a step from each mark to the next
    if (!container || markers.some((marker) => marker.parentElement !== container)) return;
    const texts = markers[0].dataset;
    const ids = form.elements['form-id'] ? form.elements['form-id'].value : 'form'; // as the ids of its fields begin
    const groups = [];
    Array.prototype.slice.call(container.children).forEach((child) => {
      if (child.hasAttribute('data-form-step') || !groups.length) {
        const group = document.createElement('div');
        group.className = 'form-step';
        group.setAttribute('role', 'group');
        group.style.display = 'contents'; // the fields stay where the look of the theme puts them
        container.insertBefore(group, child);
        groups.push(group);
        if (child.hasAttribute('data-form-step')) {
          child.id = child.id || ids + '-step-' + groups.length;
          group.setAttribute('aria-labelledby', child.id);
        }
      }
      groups[groups.length - 1].appendChild(child);
    });
    const inputs = (group) => Array.prototype.slice.call(group.querySelectorAll('input, select, textarea'));
    // a step counts while one of its fields shows (see conditions)
    const counts = (group) => inputs(group).some((input) => !input.disabled && input.type !== 'hidden');
    const steps = groups.filter((group) => inputs(group).length);
    if (steps.length < 2) {
      groups.forEach((group) => (group.style.display = 'contents'));
      return;
    }
    form.noValidate = true; // the browser cannot show what is wrong in a step that is hidden: the script checks
    const progress = document.createElement('p');
    progress.className = 'form-help form-progress';
    progress.setAttribute('role', 'status');
    container.insertBefore(progress, container.firstChild);
    const submit = form.querySelector('.form-submit');
    const nav = document.createElement('p');
    nav.className = 'form-submit form-step-nav';
    nav.style.cssText = 'display:flex;flex-wrap:wrap;gap:.75rem';
    const button = (text, act) => {
      const made = document.createElement('button');
      made.type = 'button';
      made.textContent = text;
      made.addEventListener('click', act);
      nav.appendChild(made);
      return made;
    };
    const back = button(texts.back || 'Back', () => go(-1));
    const next = button(texts.next || 'Next', () => go(1));
    (submit || container).parentNode.insertBefore(nav, submit || container.nextSibling);
    let shown = steps[0];
    // hidden, also for a theme that sets the display of buttons
    const toggle = (node, on) => {
      node.hidden = !on;
      node.style.display = on ? '' : 'none';
    };

    // the steps that count now, and the one that shows among them
    function show(step, focus) {
      const counting = steps.filter(counts);
      // a step whose fields no longer show gives way to the next one that counts, or the last
      if (counting.indexOf(step) < 0) {
        step = counting.find((other) => steps.indexOf(other) > steps.indexOf(step)) || counting[counting.length - 1];
      }
      shown = step;
      const at = counting.indexOf(step);
      groups.forEach((group) => (group.style.display = group === step ? 'contents' : 'none'));
      const first = at <= 0;
      const last = at === counting.length - 1;
      toggle(back, !first);
      toggle(next, !last);
      if (submit) toggle(submit, last);
      nav.style.display = first && last ? 'none' : 'flex';
      progress.textContent = (texts.progress || 'Step {n} of {count}')
        .replace('{n}', String(at + 1))
        .replace('{count}', String(counting.length));
      if (focus) {
        const field = inputs(step).find((input) => !input.disabled && input.type !== 'hidden');
        if (field) field.focus();
      }
    }
    // checked says whether the fields of a step are right, and shows the first that is not
    function checked(step) {
      const wrong = inputs(step).find((input) => !input.disabled && !input.checkValidity());
      if (!wrong) return true;
      show(step, false);
      wrong.reportValidity();
      wrong.focus();
      return false;
    }
    function go(by) {
      const counting = steps.filter(counts);
      const at = counting.indexOf(shown);
      if (by > 0 && !checked(shown)) return;
      const to = counting[Math.min(Math.max(at + by, 0), counting.length - 1)];
      if (to) show(to, true);
    }
    // Enter in a field goes on; the form leaves the last step only once every step is right, before the script of its
    // proof of work sends it
    document.addEventListener(
      'submit',
      (event) => {
        if (event.target !== form) return;
        const counting = steps.filter(counts);
        const wrong = counting.find((step) => inputs(step).some((input) => !input.disabled && !input.checkValidity()));
        if (shown === counting[counting.length - 1] && !wrong) return;
        event.preventDefault();
        event.stopPropagation();
        if (shown !== counting[counting.length - 1]) go(1);
        else checked(wrong);
      },
      true,
    );
    form.addEventListener('change', () => show(shown, false));
    const problem = steps.find((step) => step.querySelector('.has-problem, [aria-invalid="true"]'));
    show(problem || steps[0], false);
  }

  function conditions(form) {
    const boxes = Array.prototype.slice.call(form.querySelectorAll('[data-show-if]'));
    if (!boxes.length) return;
    const fields = boxes.map((box) => {
      let values;
      try {
        values = JSON.parse(box.getAttribute('data-show-values') || '[]');
      } catch {
        values = []; // marks the server did not write: as without values
      }
      const input = box.querySelector('[name]');
      return {
        box: box,
        name: input ? input.name : '',
        when: box.getAttribute('data-show-if'),
        is: box.getAttribute('data-show-is') || 'one-of',
        values: values,
      };
    });
    // the values of a field as the server compares them: what is ticked or selected, a text trimmed and not empty
    const valuesOf = (name) =>
      Array.prototype.slice
        .call(form.querySelectorAll('[name="' + name + '"]'))
        .filter((input) => (input.type !== 'radio' && input.type !== 'checkbox') || input.checked)
        .map((input) => input.value.trim())
        .filter((value) => value !== '');

    function update() {
      shownFields(fields, valuesOf).forEach((shown, i) => {
        const box = fields[i].box;
        box.hidden = !shown;
        box.style.display = shown ? '' : 'none'; // a theme that sets the display of the field would show it otherwise
        box.querySelectorAll('input, select, textarea').forEach((input) => {
          input.disabled = !shown;
        });
      });
    }
    form.addEventListener('input', update);
    form.addEventListener('change', update);
    update();
  }
})();
