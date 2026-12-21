// The rule of a recurring event (see model.Repeat on the server), as the form of a page (schema-form.js) and direct
// editing in the page (inline/values.js) set it: how often, how far apart, on which weekdays or which day of the month,
// until when or how many times, the days left out, and single dates cancelled or moved to another time (changes; the
// server checks that each is a date of the series). The first date is the start of the event (startText: as it is
// written): its weekday is always one of the weekdays, and the choices of a month name its day. A rule left at "does
// not repeat" is set as '' (no field at all).
//
//   C.repeatRule({ id, value, startText, set, watch, cls }) → the element
//
// value is the rule as stored, set(rule) gets it as it should be stored, watch(fn) (optional) calls fn when the start
// may have changed, and cls are the classes of the place it stands in (APP: the editorial UI; the page editor brings
// its own).
(function () {
  'use strict';
  const C = window.Camus;
  const { t } = C;
  const DATE = /^\d{4}-\d{2}-\d{2}$/;
  const APP = {
    box: 'repeat-rule',
    row: 'row',
    wrap: 'row wrap',
    check: 'check',
    btn: 'btn small',
    iconBtn: 'btn small text',
    icon: undefined,
    dates: {}, // what C.dateField gets: the page editor brings its prefix of classes and its icon
  };

  // an element: attributes (on… listens, true sets it empty, false, null and undefined leave it out), then children
  function h(tag, attrs, ...kids) {
    const el = document.createElement(tag);
    for (const [name, attr] of Object.entries(attrs || {})) {
      if (attr === undefined || attr === null || attr === false) continue;
      if (name === 'class') el.className = attr;
      else if (name.startsWith('on')) el.addEventListener(name.slice(2), attr);
      else if (name === 'value') el.value = attr;
      else if (name === 'checked' || name === 'selected' || name === 'disabled') el[name] = true;
      else el.setAttribute(name, attr === true ? '' : String(attr));
    }
    for (const kid of kids.flat(Infinity)) {
      if (kid === null || kid === undefined || kid === false) continue;
      el.append(kid instanceof Node ? kid : document.createTextNode(String(kid)));
    }
    return el;
  }

  const WEEKDAYS = ['su', 'mo', 'tu', 'we', 'th', 'fr', 'sa'];
  // The choice of a rule every month by the weekday of the start, which lies in that week of its month.
  function nthWeekday(day, weekday) {
    switch (Math.floor((day - 1) / 7)) {
      case 0:
        return t('On the first {weekday}', { weekday });
      case 1:
        return t('On the second {weekday}', { weekday });
      case 2:
        return t('On the third {weekday}', { weekday });
      case 3:
        return t('On the fourth {weekday}', { weekday });
    }
    return t('On the fifth {weekday}', { weekday });
  }
  function repeatRule({ id, value, startText, set, watch, cls = APP }) {
    const icon = (name) => C.icon(name, cls.icon);
    // a date of the rule, which says when it is empty and can be emptied (see datefield.js)
    const date = (input) => C.dateField(input, cls.dates);
    const rule = value && typeof value === 'object' && !Array.isArray(value) ? { ...value } : {};
    const box = h('div', { class: cls.box, id: id + '-rule' });
    const first = () => {
      const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(startText());
      return m ? new Date(+m[1], +m[2] - 1, +m[3]) : null;
    };
    const weekdayName = (day, style) =>
      new Date(2026, 10, 1 + day).toLocaleDateString(C.i18n.locale, { weekday: style }); // 1 November 2026: a Sunday
    const store = () => {
      const value = { every: rule.every };
      if (rule.interval > 1) value.interval = rule.interval;
      const start = first();
      if (rule.every === 'week' && rule.days && rule.days.some((d) => !start || d !== WEEKDAYS[start.getDay()]))
        value.days = WEEKDAYS.filter((d) => rule.days.includes(d));
      if (rule.every === 'month' && rule.monthly && rule.monthly !== 'date') value.monthly = rule.monthly;
      if (rule.until) value.until = rule.until;
      else if (rule.count) value.count = rule.count;
      const except = (rule.except || []).filter((d) => DATE.test(d));
      if (except.length) value.except = except;
      const changes = (rule.changes || []).filter((c) => DATE.test(c.date || '') && (c.cancelled || c.to));
      if (changes.length)
        value.changes = changes.map((c) =>
          c.cancelled ? { date: c.date, cancelled: true } : { date: c.date, to: c.to },
        );
      set(rule.every ? value : '');
    };
    // whether the start of the series has a time of day
    const timed = () => /T\d{2}:\d{2}/.test(startText());
    // the choice the rule makes now: by what a month goes (monthly), and how it ends
    const chosen = (name) =>
      name === 'monthly' ? rule.monthly || 'date' : rule.until ? 'until' : rule.count ? 'count' : 'never';
    const radio = (name, value, label, extra) =>
      h(
        'label',
        { class: cls.check },
        h('input', {
          type: 'radio',
          name: id + '-' + name,
          value,
          checked: chosen(name) === value,
          onchange: () => {
            if (name === 'monthly') rule.monthly = value;
            if (name === 'ends') {
              rule.until = value === 'until' ? rule.until || startText().slice(0, 10) : undefined;
              rule.count = value === 'count' ? rule.count || 10 : undefined;
            }
            store();
            draw();
          },
        }),
        ' ',
        label,
        extra || null,
      );
    function draw() {
      box.replaceChildren();
      const every = h(
        'select',
        {
          id,
          'data-repeat': 'every',
          onchange: (e) => {
            rule.every = e.target.value || undefined;
            if (rule.every !== 'week') delete rule.days;
            if (rule.every !== 'month') delete rule.monthly;
            store();
            draw();
          },
        },
        h('option', { value: '' }, t('Does not repeat')),
        [
          ['day', t('Daily')],
          ['week', t('Weekly')],
          ['month', t('Monthly')],
          ['year', t('Yearly')],
        ].map(([value, label]) => h('option', { value, selected: rule.every === value }, label)),
      );
      box.append(h('div', { class: cls.wrap }, every));
      if (!rule.every) return;
      const unit = { day: t('day(s)'), week: t('week(s)'), month: t('month(s)'), year: t('year(s)') }[rule.every];
      box.append(
        h(
          'label',
          { class: cls.wrap },
          t('Interval'),
          ' ',
          h('input', {
            type: 'number',
            min: 1,
            max: 99,
            step: 1,
            'data-repeat': 'interval',
            value: rule.interval || 1,
            oninput: (e) => {
              const n = Math.round(Number(e.target.value));
              rule.interval = n >= 1 && n <= 99 ? n : 1;
              store();
            },
          }),
          ' ',
          unit,
        ),
      );
      const start = first();
      if (rule.every === 'week') {
        const own = start ? WEEKDAYS[start.getDay()] : '';
        const chosen = new Set(rule.days || []);
        if (own) chosen.add(own);
        box.append(
          h(
            'div',
            { class: cls.wrap + ' repeat-days', role: 'group', 'aria-label': t('Weekdays') },
            [1, 2, 3, 4, 5, 6, 0].map((day) =>
              h(
                'label',
                { class: cls.check, title: weekdayName(day, 'long') },
                h('input', {
                  type: 'checkbox',
                  value: WEEKDAYS[day],
                  checked: chosen.has(WEEKDAYS[day]),
                  disabled: WEEKDAYS[day] === own, // the first date is always one
                  onchange: (e) => {
                    if (e.target.checked) chosen.add(WEEKDAYS[day]);
                    else chosen.delete(WEEKDAYS[day]);
                    rule.days = [...chosen];
                    store();
                  },
                }),
                ' ',
                weekdayName(day, 'short'),
              ),
            ),
          ),
        );
      }
      if (rule.every === 'month' && start) {
        const day = start.getDate();
        const weekday = weekdayName(start.getDay(), 'long');
        const last = new Date(start.getFullYear(), start.getMonth() + 1, 0).getDate() - day < 7;
        box.append(
          h(
            'div',
            { class: cls.wrap, role: 'radiogroup' },
            radio('monthly', 'date', t('On day {day}', { day })),
            radio('monthly', 'weekday', nthWeekday(day, weekday)),
            last ? radio('monthly', 'last', t('On the last {weekday}', { weekday })) : null,
          ),
        );
      }
      const ends = chosen('ends');
      box.append(
        h(
          'div',
          { class: cls.wrap, role: 'radiogroup', 'aria-label': t('Ends') },
          h('span', {}, t('Ends')),
          radio('ends', 'never', t('never')),
          radio(
            'ends',
            'until',
            t('on'),
            ends === 'until'
              ? [
                  ' ',
                  date(
                    h('input', {
                      type: 'date',
                      'data-repeat': 'until',
                      value: rule.until || '',
                      oninput: (e) => {
                        rule.until = e.target.value || undefined;
                        store();
                      },
                    }),
                  ),
                ]
              : null,
          ),
          radio(
            'ends',
            'count',
            t('after'),
            ends === 'count'
              ? [
                  ' ',
                  h('input', {
                    type: 'number',
                    min: 1,
                    max: 1000,
                    step: 1,
                    'data-repeat': 'count',
                    value: rule.count,
                    oninput: (e) => {
                      const n = Math.round(Number(e.target.value));
                      rule.count = n >= 1 && n <= 1000 ? n : undefined;
                      store();
                    },
                  }),
                  ' ',
                  t('dates'),
                ]
              : null,
          ),
        ),
      );
      const except = rule.except || [];
      box.append(
        h(
          'div',
          { class: cls.wrap + ' repeat-except' },
          h('span', {}, t('Except on')),
          except.map((day, index) =>
            h(
              'span',
              { class: cls.row },
              date(
                h('input', {
                  type: 'date',
                  'data-repeat': 'except',
                  value: day,
                  oninput: (e) => {
                    except[index] = e.target.value;
                    rule.except = except;
                    store();
                  },
                }),
              ),
              h(
                'button',
                {
                  type: 'button',
                  class: cls.iconBtn,
                  title: t('Remove'),
                  'aria-label': t('Remove'),
                  onclick: () => {
                    except.splice(index, 1);
                    rule.except = except;
                    store();
                    draw();
                  },
                },
                icon('close'),
              ),
            ),
          ),
          h(
            'button',
            {
              type: 'button',
              class: cls.btn,
              'data-act': 'add-except',
              onclick: () => {
                rule.except = [...except, ''];
                draw();
                const inputs = box.querySelectorAll('[data-repeat=except]');
                if (inputs.length) inputs[inputs.length - 1].focus();
              },
            },
            t('Add a day'),
          ),
        ),
      );
      const changes = (rule.changes || []).map((c) => ({
        date: String(c.date || '').slice(0, 10),
        cancelled: c.cancelled === true,
        to: c.to ? String(c.to).slice(0, String(c.to).includes('T') ? 16 : 10) : '',
      }));
      rule.changes = changes;
      box.append(
        h(
          'div',
          { class: cls.wrap + ' repeat-changes' },
          h('span', {}, t('Changed dates')),
          changes.map((change, index) =>
            h(
              'span',
              { class: cls.wrap },
              date(
                h('input', {
                  type: 'date',
                  'data-repeat': 'change-date',
                  'aria-label': t('Date of the series'),
                  value: change.date,
                  oninput: (e) => {
                    change.date = e.target.value;
                    store();
                  },
                }),
              ),
              h(
                'select',
                {
                  'data-repeat': 'change-kind',
                  onchange: (e) => {
                    change.cancelled = e.target.value === 'cancelled';
                    change.to = change.cancelled
                      ? ''
                      : change.date && timed()
                        ? change.date + startText().slice(10, 16)
                        : change.date;
                    store();
                    draw();
                  },
                },
                h('option', { value: 'cancelled', selected: change.cancelled }, t('is cancelled')),
                h('option', { value: 'moved', selected: !change.cancelled }, t('moves to')),
              ),
              change.cancelled
                ? null
                : date(
                    h('input', {
                      type: timed() ? 'datetime-local' : 'date',
                      'data-repeat': 'change-to',
                      'aria-label': t('New date'),
                      // a date alone takes place at the time of the start: shown with it where the start has one
                      value: !change.to
                        ? ''
                        : !timed()
                          ? change.to.slice(0, 10)
                          : DATE.test(change.to)
                            ? change.to + startText().slice(10, 16)
                            : change.to,
                      oninput: (e) => {
                        change.to = e.target.value;
                        store();
                      },
                    }),
                  ),
              h(
                'button',
                {
                  type: 'button',
                  class: cls.iconBtn,
                  title: t('Remove'),
                  'aria-label': t('Remove'),
                  onclick: () => {
                    changes.splice(index, 1);
                    store();
                    draw();
                  },
                },
                icon('close'),
              ),
            ),
          ),
          h(
            'button',
            {
              type: 'button',
              class: cls.btn,
              'data-act': 'add-change',
              onclick: () => {
                changes.push({ date: '', cancelled: true, to: '' });
                draw();
                const inputs = box.querySelectorAll('[data-repeat=change-date]');
                if (inputs.length) inputs[inputs.length - 1].focus();
              },
            },
            t('Change a date'),
          ),
        ),
      );
    }
    draw();
    let drawnFor = String(first());
    if (watch)
      watch(() => {
        // the start changed: its weekday and its day of the month are other choices now
        if (String(first()) === drawnFor) return;
        drawnFor = String(first());
        draw();
      });
    return box;
  }

  C.repeatRule = repeatRule;
})();
