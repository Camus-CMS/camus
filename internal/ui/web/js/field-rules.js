// The rules of a field beyond its kind (see schema/layout.go on the server), as the form of a page (schema-form.js,
// entries.js) and editing in the page (inline/values.js, inline/entries.js) follow them: whether a field shows with
// the values beside it (its condition, "when"), what is wrong with a text by its length and its pattern, and with an
// e-mail address, a phone number, a color or a time of day by its kind, and with a number or a range by its bounds and
// its step. The server checks the same at publish.
//
//   C.fieldRules = { shownWith(field, values), valueProblem(field, value), textProblem(field, value), lengthOf(text),
//                    numberRules(field) }
(function () {
  'use strict';
  const C = window.Camus;
  const { t } = C;

  // nothing, blank text, an empty list, or an object of nothing but those, as schema.isEmpty
  const isEmpty = (v) =>
    v === undefined ||
    v === null ||
    (typeof v === 'string' && v.trim() === '') ||
    (Array.isArray(v) ? !v.length : typeof v === 'object' && Object.values(v).every(isEmpty));

  // holds says whether the value of a field meets a condition on it (schema.Condition.Holds): one of the values "is",
  // none of the values "not", a number more than "more" and less than "less". A field without a value counts as "" and
  // as false, and is neither more nor less than anything; a choice of several has one of the values when one of the
  // options chosen is among them.
  function holds(condition, value) {
    const is = (condition.is || []).map(String);
    const not = (condition.not || []).map(String);
    const set = (bound) => bound !== undefined && bound !== null && bound !== '';
    if (isEmpty(value)) {
      const nothing = (values) => values.includes('') || values.includes('false');
      return (!is.length || nothing(is)) && !nothing(not) && !set(condition.more) && !set(condition.less);
    }
    const chosen = Array.isArray(value) ? value : [value];
    const among = (values) => chosen.some((item) => values.includes(String(item)));
    // a number, or a text that is one (as schema.numberOf): not a yes or no, which JavaScript would count as 1 and 0
    const numberOf = (item) =>
      typeof item === 'number' ? item : typeof item === 'string' && item.trim() !== '' ? Number(item) : NaN;
    const beyond = (bound, more) => {
      const limit = numberOf(bound);
      return chosen.some((item) => {
        const number = numberOf(item);
        return isFinite(limit) && isFinite(number) && (more ? number > limit : number < limit);
      });
    };
    return (
      (!is.length || among(is)) &&
      !among(not) &&
      (!set(condition.more) || beyond(condition.more, true)) &&
      (!set(condition.less) || beyond(condition.less, false))
    );
  }

  // shownWith says whether a field shows with the values beside it (schema.FieldDef.Shown): the value of each field
  // its condition names meets what it names there.
  function shownWith(field, values) {
    return Object.entries(field.when || {}).every(([name, condition]) => holds(condition, values[name]));
  }

  // The regular expressions of the patterns of fields, by their pattern: null for one JavaScript cannot read, which is
  // left to the check at publish (the pattern is Go's, see schema.patternOf).
  const patterns = new Map();
  function matchesPattern(pattern, value) {
    if (!patterns.has(pattern)) {
      let re;
      try {
        re = new RegExp('^(?:' + pattern + ')$', 'u');
      } catch {
        re = null;
      }
      patterns.set(pattern, re);
    }
    const re = patterns.get(pattern);
    return !re || re.test(value);
  }

  // The characters of a text as the check at publish counts them: without the spaces around it.
  const lengthOf = (value) => [...String(value).trim()].length;

  // textProblem: what is wrong with a text by the length and the pattern its field asks for; '' where nothing is.
  function textProblem(field, value) {
    if (typeof value !== 'string' || isEmpty(value)) return '';
    const count = lengthOf(value);
    if (field.min_length != null && count < field.min_length)
      return t('At least {n} characters, now {count}.', { n: field.min_length, count });
    if (field.max_length != null && count > field.max_length)
      return t('At most {n} characters, now {count}.', { n: field.max_length, count });
    if (field.pattern && !matchesPattern(field.pattern, value)) return t('Does not have the form the field asks for.');
    return '';
  }

  // The forms of the values of the kinds that have one, as schema.checkFieldValue checks them: an e-mail address alone
  // (its domain with a dot), a phone number of digits, spaces and + ( ) - / . with three digits at least, # and six
  // hexadecimal digits, hours and minutes of 24 hours.
  const EMAIL = /^[^\s@<>()",;:]+@[^\s@<>()",;:]+\.[^\s@<>()",;:]+$/;
  const PHONE = /^\+?[0-9 ()./-]+$/;
  const COLOR = /^#[0-9a-fA-F]{6}$/;
  const CLOCK = /^([01][0-9]|2[0-3]):[0-5][0-9]$/;
  const KIND_FORMS = {
    email: [(v) => EMAIL.test(v), () => t('Is no e-mail address, such as ada@example.org.')],
    phone: [
      (v) => PHONE.test(v) && (v.match(/[0-9]/g) || []).length >= 3 && v.length <= 40,
      () => t('Is no phone number: digits, spaces and + ( ) - / .'),
    ],
    color: [(v) => COLOR.test(v), () => t('Is no color: # and six hexadecimal digits, such as #1d5fa8.')],
    time: [(v) => CLOCK.test(v), () => t('Is no time of day, such as 19:30.')],
  };

  // The bounds and the step of a number and of a range (schema.FieldDef.Bounds, StepOf): a range has 0 and 100 without
  // bounds and steps of 1 without a step of its own; null for none.
  function numberRules(field) {
    const range = field.type === 'range';
    return {
      least: Number.isFinite(field.min) ? field.min : range ? 0 : null,
      most: Number.isFinite(field.max) ? field.max : range ? 100 : null,
      step: field.step > 0 ? field.step : range ? 1 : null,
    };
  }

  // numberProblem: what is wrong with a number by the bounds and the step of its field; '' where nothing is.
  function numberProblem(field, value) {
    if (typeof value !== 'number') return '';
    const { least, most, step } = numberRules(field);
    if (least !== null && value < least) return t('At least {n}.', { n: least });
    if (most !== null && value > most) return t('At most {n}.', { n: most });
    const steps = step ? (value - (least ?? 0)) / step : 0;
    if (Math.abs(steps - Math.round(steps)) > 1e-9)
      return t('In steps of {step} from {from}.', { step, from: least ?? 0 });
    return '';
  }

  // valueProblem: what is wrong with a value that is not empty by the form of its kind, then by the length and the
  // pattern of its text; '' where nothing is.
  function valueProblem(field, value) {
    if (field.type === 'number' || field.type === 'range') return numberProblem(field, value);
    const form = KIND_FORMS[field.type];
    if (form && typeof value === 'string' && !isEmpty(value) && !form[0](value.trim())) return form[1]();
    return textProblem(field, value);
  }

  C.fieldRules = { shownWith, valueProblem, textProblem, lengthOf, numberRules };
})();
