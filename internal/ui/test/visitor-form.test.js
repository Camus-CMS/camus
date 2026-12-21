'use strict';
// The script of the conditions of a form page (internal/visitor/web/form.js), in jsdom with markup as the theme writes
// it (element-form-input.gohtml, element-form-choice.gohtml, render.FormField.Condition): a field shows only while the
// field it names shows and has a value that meets its condition; one that does not show is hidden and its inputs are
// switched off, so that the browser neither checks nor sends them. Each form of a page has its conditions and its
// proof of work (internal/visitor/web/account.js), as a page shows the forms of form pages in elements. No Camus is
// needed.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { JSDOM } = require('jsdom');

const SCRIPT = fs.readFileSync(path.resolve(__dirname, '../../visitor/web/form.js'), 'utf8');
const PROOF = fs.readFileSync(path.resolve(__dirname, '../../visitor/web/account.js'), 'utf8');

const when = (field, is, values) =>
  `data-show-if="${field}" data-show-is="${is}" data-show-values="${JSON.stringify(values).replace(/"/g, '&#34;')}"`;

function page() {
  const dom = new JSDOM(
    `<form method="post" data-pow>
      <div class="camus-form-field"><label for="f0">Name</label><input id="f0" name="field-0" required></div>
      <fieldset class="camus-form-field"><legend>Are you a member?</legend>
        <label><input type="radio" name="field-1" value="Yes"> Yes</label>
        <label><input type="radio" name="field-1" value="No"> No</label></fieldset>
      <div class="camus-form-field" ${when('field-1', 'one-of', ['Yes'])}>
        <label for="f2">Member number</label><input id="f2" name="field-2" required></div>
      <fieldset class="camus-form-field" ${when('field-1', 'one-of', ['Yes'])}>
        <legend>Guests</legend>
        <label><input type="checkbox" name="field-3" value="Partner"> Partner</label>
        <label><input type="checkbox" name="field-3" value="Children"> Children</label></fieldset>
      <div class="camus-form-field" ${when('field-3', 'one-of', ['Children'])}>
        <label for="f4">Ages of the children</label><input id="f4" name="field-4"></div>
      <div class="camus-form-field" ${when('field-5', 'one-of', [])}>
        <label for="f6">Anything else</label><textarea id="f6" name="field-6"></textarea></div>
      <div class="camus-form-field"><label for="f5">Topic</label>
        <select id="f5" name="field-5"><option value="">–</option><option>Tickets</option></select></div>
      <div class="camus-form-field"><label for="f7">Persons</label><input id="f7" name="field-7" type="number"></div>
      <div class="camus-form-field" ${when('field-7', 'more', ['1'])}>
        <label for="f8">Who comes along</label><input id="f8" name="field-8"></div>
      <div class="camus-form-field" ${when('field-1', 'none-of', ['Yes'])}>
        <label for="f9">Why not?</label><input id="f9" name="field-9"></div>
      <div class="camus-form-field" ${when('field-0', 'empty', [])}>
        <label for="f10">Tell us who you are</label><input id="f10" name="field-10"></div>
    </form>`,
    { url: 'https://lindenhain.example/contact', runScripts: 'outside-only' },
  );
  dom.window.eval(SCRIPT);
  const doc = dom.window.document;
  const box = (name) => doc.querySelector('[name="' + name + '"]').closest('.camus-form-field');
  const choose = (name, value, on = true) => {
    const input = doc.querySelector('[name="' + name + '"][value="' + value + '"]');
    input.checked = on;
    input.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  };
  const type = (name, value) => {
    const input = doc.querySelector('[name="' + name + '"]');
    input.value = value;
    input.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
  };
  const shown = () =>
    ['field-2', 'field-3', 'field-4', 'field-6', 'field-8', 'field-9', 'field-10'].filter((name) => {
      const hidden = box(name).hidden;
      assert.equal(box(name).style.display, hidden ? 'none' : '', name + ': hidden for a theme that sets a display');
      for (const input of box(name).querySelectorAll('input, textarea'))
        assert.equal(input.disabled, hidden, name + ': an input that does not show is neither checked nor sent');
      return !hidden;
    });
  return { dom, doc, choose, type, shown };
}

test('A field of a form shows while its choice has one of its options chosen, and a field by it follows', () => {
  const { dom, doc, choose, shown } = page();
  assert.deepEqual(shown(), ['field-9', 'field-10'], 'nothing chosen yet: no member, and no name');
  choose('field-1', 'Yes');
  assert.deepEqual(shown(), ['field-2', 'field-3', 'field-10'], 'a member gives a number and may bring guests');
  choose('field-3', 'Children');
  assert.deepEqual(shown(), ['field-2', 'field-3', 'field-4', 'field-10']);
  choose('field-3', 'Children', false);
  choose('field-3', 'Partner');
  assert.deepEqual(shown(), ['field-2', 'field-3', 'field-10']);
  choose('field-3', 'Children');
  choose('field-1', 'No');
  assert.deepEqual(shown(), ['field-9', 'field-10'], 'the children were chosen among the guests, which no longer show');

  // a condition without values holds for any option chosen, not for the empty one of a select
  const topic = doc.querySelector('select');
  topic.value = 'Tickets';
  topic.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  assert.deepEqual(shown(), ['field-6', 'field-9', 'field-10']);
  topic.value = '';
  topic.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  assert.deepEqual(shown(), ['field-9', 'field-10']);
});

test('A field of a form shows by what is typed: more than a number, or an empty field', () => {
  const { type, shown } = page();
  type('field-7', '2');
  assert.deepEqual(shown(), ['field-8', 'field-9', 'field-10'], 'two persons: who comes along');
  type('field-7', '1');
  assert.deepEqual(shown(), ['field-9', 'field-10']);
  type('field-0', '  ');
  assert.deepEqual(shown(), ['field-9', 'field-10'], 'spaces are no name');
  type('field-0', 'Ada');
  assert.deepEqual(shown(), ['field-9'], 'once the name is typed, it is not asked for again');
});

test('Each form of a page has its conditions, also where another form has fields of the same names', () => {
  // as a page shows the forms of two form pages in elements: each form brings the script after it
  const form = (id) =>
    `<form method="post" data-pow id="${id}">
      <fieldset class="camus-form-field"><legend>Are you a member?</legend>
        <label><input type="radio" name="field-0" value="Yes"> Yes</label>
        <label><input type="radio" name="field-0" value="No"> No</label></fieldset>
      <div class="camus-form-field" ${when('field-0', 'one-of', ['Yes'])}>
        <label for="${id}-field-1">Member number</label><input id="${id}-field-1" name="field-1"></div>
    </form>`;
  const dom = new JSDOM(form('form-1') + '<script>/*1*/</script>' + form('form-2') + '<script>/*2*/</script>', {
    runScripts: 'outside-only',
  });
  const doc = dom.window.document;
  // the script runs where it stands: the first copy sees only the first form, the second one both
  const second = doc.getElementById('form-2');
  second.remove();
  dom.window.eval(SCRIPT);
  doc.body.insertBefore(second, doc.body.lastElementChild);
  dom.window.eval(SCRIPT);
  const number = (id) => doc.getElementById(id + '-field-1').closest('.camus-form-field');
  assert.ok(number('form-1').hidden && number('form-2').hidden, 'nobody is a member yet');
  const yes = doc.querySelector('#form-2 [value="Yes"]');
  yes.checked = true;
  yes.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  assert.ok(number('form-1').hidden, 'the first form keeps its own state');
  assert.ok(!number('form-2').hidden, 'a member of the second form gives a number');
});

test('Each form of a page finds its own proof of work and sends itself with it', () => {
  const form = (id, stamp) =>
    `<form method="post" data-pow="${stamp}" data-bits="0" id="${id}">
      <input type="hidden" name="pow" value=""><button type="submit" data-wait="Wait …">Send</button></form>`;
  const dom = new JSDOM(form('form-1', 'one') + '<script></script>' + form('form-2', 'two') + '<script></script>', {
    runScripts: 'outside-only',
  });
  const doc = dom.window.document;
  dom.window.TextEncoder = TextEncoder; // as in a browser
  let now = 0;
  dom.window.Date.now = () => now; // the server takes a form only some seconds after it made it
  const sent = [];
  for (const each of doc.forms) each.submit = () => sent.push(each.id);
  const second = doc.getElementById('form-2');
  second.remove();
  dom.window.eval(PROOF);
  doc.body.insertBefore(second, doc.body.lastElementChild);
  dom.window.eval(PROOF);
  now = 10000;
  second.dispatchEvent(new dom.window.Event('submit', { cancelable: true }));
  assert.deepEqual(sent, ['form-2'], 'the form sent goes once, the other one stays');
  assert.equal(second.elements.pow.value, '0');
  assert.equal(doc.getElementById('form-1').elements.pow.value, '');
  assert.equal(second.querySelector('button').textContent, 'Wait …');
});

// a form in three steps as the theme renders it (element-form-step.gohtml): the second shows only for members
function stepped(problem = '') {
  const dom = new JSDOM(
    `<form method="post" data-pow><input type="hidden" name="form-id" value="form-1">
      <div class="form-inputs">
        <p class="form-step-title" data-form-step data-back="Zurück" data-next="Weiter"
          data-progress="Schritt {n} von {count}"><span>You</span></p>
        <div class="form-field"><label for="f0">Name</label><input id="f0" name="field-1" required></div>
        <fieldset class="form-field"><legend>Are you a member?</legend>
          <label><input type="radio" name="field-2" value="Yes"> Yes</label>
          <label><input type="radio" name="field-2" value="No"> No</label></fieldset>
        <p class="form-step-title" data-form-step><span>Membership</span></p>
        <div class="form-field" ${when('field-2', 'one-of', ['Yes'])}>
          <label for="f4">Member number</label><input id="f4" name="field-4" required></div>
        <p class="form-step-title" data-form-step><span>Message</span></p>
        <div class="form-field${problem}">
          <label for="f6">Message</label><textarea id="f6" name="field-6" required></textarea></div>
      </div>
      <p class="form-submit"><button type="submit">Send</button></p>
    </form>`,
    { runScripts: 'outside-only' },
  );
  dom.window.eval(SCRIPT);
  const doc = dom.window.document;
  const form = doc.forms[0];
  const sent = [];
  form.addEventListener('submit', (event) => {
    event.preventDefault(); // as the script of the proof of work, which sends the form itself
    sent.push(true);
  });
  const step = () =>
    [...doc.querySelectorAll('.form-step')]
      .filter((group) => group.style.display !== 'none')
      .map((group) => group.querySelector('[data-form-step]').textContent.trim());
  const nav = (text) => [...doc.querySelectorAll('.form-step-nav button')].find((b) => b.textContent === text);
  const shows = (node) => !node.hidden && node.style.display !== 'none';
  const set = (name, value) => {
    const input = doc.querySelector('[name="' + name + '"]' + (value === true ? '[value="Yes"]' : ''));
    if (value === true) input.checked = true;
    else input.value = value;
    input.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  };
  const submit = () => {
    const event = new dom.window.Event('submit', { bubbles: true, cancelable: true });
    form.dispatchEvent(event);
    return sent.length;
  };
  return { doc, form, step, nav, shows, set, submit };
}

test('A form in steps shows one at a time and goes on once its fields are right', () => {
  const { doc, form, step, nav, shows, set, submit } = stepped();
  const progress = () => doc.querySelector('.form-progress').textContent;
  assert.deepEqual(step(), ['You']);
  assert.equal(progress(), 'Schritt 1 von 2', 'the step of the members does not count yet');
  assert.ok(form.noValidate, 'the script checks the fields of the steps');
  assert.equal(doc.querySelector('.form-step').getAttribute('aria-labelledby'), 'form-1-step-1');
  assert.ok(
    !shows(nav('Zurück')) && shows(nav('Weiter')) && !shows(doc.querySelector('.form-submit:not(.form-step-nav)')),
  );

  nav('Weiter').click();
  assert.deepEqual(step(), ['You'], 'the name is required');
  set('field-1', 'Ada');
  set('field-2', true);
  assert.equal(progress(), 'Schritt 1 von 3', 'a member gives the number in a step of its own');
  assert.equal(submit(), 0, 'Enter in a field goes on instead of sending');
  assert.deepEqual(step(), ['Membership']);
  assert.equal(doc.activeElement.name, 'field-4', 'the first field of the step has the focus');
  nav('Zurück').click();
  assert.deepEqual(step(), ['You']);
  nav('Weiter').click();
  set('field-4', '42');
  nav('Weiter').click();
  assert.deepEqual(step(), ['Message']);
  assert.equal(progress(), 'Schritt 3 von 3');
  assert.ok(!shows(nav('Weiter')) && shows(doc.querySelector('.form-submit:not(.form-step-nav)')));

  assert.equal(submit(), 0, 'the message is required');
  set('field-6', 'Hello');
  assert.equal(submit(), 1, 'from the last step, with every step right, the form is sent');
});

test('A form in steps shows the step of what the server found wrong', () => {
  const { step } = stepped(' has-problem');
  assert.deepEqual(step(), ['Message']);
});
