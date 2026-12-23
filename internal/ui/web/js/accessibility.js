// The check of accessibility (package a11y on the server, accessibility_api.go): what each rule says and what to do
// about it, and the list of what the check found on a page, for the form editor, the dialog of a publish, the hints
// and the editor in the page (inline.js), which brings this file along.
//
//   C.accessibility.label(finding)   what it is, in a few words
//   C.accessibility.help(finding)    why it matters and what to do
//   C.accessibility.sorted(findings) the errors in the content first, then its warnings, then those of the theme
//   C.accessibility.list(findings, { onPick })  a list of them; with onPick each one in the content is a button
//   C.accessibility.summary(errors, warnings)   "2 errors, 1 warning"
//   C.accessibility.show(report, button, count)  the number on the button of an editor, and its title
//   C.accessibility.intro(report)                the sentence above the list of a page
//   C.accessibility.contrast(color, against, darken)  the contrast of two colors (#rgb, #rrggbb) as WCAG measures it,
//                                                4.5 for 4.5:1; darken: percent of black mixed into the first
//   C.accessibility.barriers(report)             what the report of a site found, as running text for the statement
//                                                on accessibility ('' for nothing)
//   C.accessibility.runner(ask)                  one check at a time: { now(), changed() }
//   C.accessibility.busy(button, spinner, fn)    the button waits for fn; isBusy(button) while it does
(function () {
  'use strict';
  const C = window.Camus;
  const { t, tn } = C;

  const LABELS = {
    'page-lang': () => t('The page names no language'),
    'page-title': () => t('The page has no title'),
    'image-description': () => t('Image without a description'),
    'image-alt': () => t('Image without an alt attribute'),
    'image-alt-filename': () => t('The description of an image is the name of its file'),
    'link-name': () => t('Link without text'),
    'link-text': () => t('Link text that says nothing'),
    'link-same-text': () => t('The same link text for different targets'),
    'button-name': () => t('Button without text'),
    'field-label': () => t('Field without a label'),
    'frame-title': () => t('Embedded content without a title'),
    'table-headers': () => t('Table without a header'),
    'empty-heading': () => t('Empty heading'),
    'heading-order': () => t('A heading skips a level'),
    'page-heading': () => t('The page has no main heading'),
    'video-captions': () => t('Video without captions'),
  };

  function label(finding) {
    const of = LABELS[finding.rule];
    return of ? of() : finding.rule;
  }

  // help says what a finding means for the people it keeps out, and what to do about it.
  function help(finding) {
    const text = finding.text || '';
    const levels = finding.levels || [];
    switch (finding.rule) {
      case 'page-lang':
        return t('Screen readers may read it in the wrong language. The theme writes the language into <html lang>.');
      case 'page-title':
        return t('Browsers and screen readers name the page by its title. The theme writes it into <title>.');
      case 'image-description':
        return t(
          'People who cannot see the image learn nothing of it. Describe it here or in the media, or mark it there as decoration.',
        );
      case 'image-alt':
        return t('Screen readers read the name of its file instead. The template writes alt, empty for decoration.');
      case 'image-alt-filename':
        return t('“{text}” is the name of a file. Say what the image shows instead.', { text });
      case 'link-name':
        return t('Screen readers read only its address, {text}. Give it a text, or the image in it a description.', {
          text,
        });
      case 'link-text':
        return t(
          '“{text}” does not say where the link leads. Write what is behind it: “Program of the summer festival” instead of “here”.',
          { text },
        );
      case 'link-same-text':
        return t('Several links read “{text}” but lead to different places. Make each text say where it leads.', {
          text,
        });
      case 'button-name':
        return t('Screen readers cannot say what it does. Give it a text or a label.');
      case 'field-label':
        return t('Whoever uses a screen reader does not know what to enter. Give the field a label.');
      case 'frame-title':
        return t('Screen readers cannot say what it shows. Give the video or the map a description.');
      case 'table-headers':
        return t(
          'Screen readers cannot name the column of a cell. Make the first row the header: in the text with a line of dashes below it, in the editor with “Header row”. Where the first column names the rows, make it the header column too: equals signs in the first cell of that line (|===|---|), in the editor “Header column”.',
        );
      case 'empty-heading':
        return t('Screen readers announce a heading with nothing to say. Write its text or make it a paragraph.');
      case 'heading-order':
        return t(
          '“{text}” is a heading of level {to} after one of level {from}. Take the next level, so that the outline of the page holds together.',
          { text, from: levels[0], to: levels[1] },
        );
      case 'page-heading':
        return t('The theme shows the title of the page as a heading of the first level.');
      case 'video-captions':
        return t(
          'Whoever cannot hear it misses what is said. Upload captions in WebVTT beside the video, named after it with their language: talk.en.vtt for talk.mp4.',
        );
      default:
        return '';
    }
  }

  // the errors in the content first, then its warnings, then what the theme shows around it
  function sorted(findings) {
    const rank = (f) => (f.theme ? 2 : f.level === 'error' ? 0 : 1);
    return [...(findings || [])].sort((a, b) => rank(a) - rank(b));
  }

  function summary(errors, warnings) {
    const parts = [];
    if (errors) parts.push(tn(errors, '{n} error', '{n} errors'));
    if (warnings) parts.push(tn(warnings, '{n} warning', '{n} warnings'));
    return parts.length ? parts.join(', ') : t('Nothing found');
  }

  // What the button of the check says (the editor, the bar of the editor in the page): the number of findings in the
  // content, red where an error is among them, and in its title what they are. report: null where the check failed.
  function show(report, button, count) {
    const found = report && report.checked ? report.errors + report.warnings : 0;
    count.hidden = !found;
    count.textContent = String(found);
    count.dataset.level = report && report.errors ? 'error' : 'warning';
    button.title =
      report && report.checked
        ? t('Accessibility: {summary}', { summary: summary(report.errors, report.warnings) })
        : t('What keeps people with disabilities from using the page');
  }

  // the sentence above the list of a page
  function intro(report) {
    if (!report.checked) return t('This page has no content of its own to check.');
    if (!report.errors && !report.warnings) return t('The check finds nothing in the content of the page.');
    return t('In the content of the page, as your draft has it: {summary}.', {
      summary: summary(report.errors, report.warnings),
    });
  }

  // The relative luminance of a color (WCAG 2.1), with darken percent of black mixed into it as color-mix in srgb
  // does; null: no color like #rgb or #rrggbb.
  function luminance(color, darken = 0) {
    const hex = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(String(color || '').trim());
    if (!hex) return null;
    const digits = hex[1].length === 3 ? [...hex[1]].map((x) => x + x) : hex[1].match(/../g);
    const [red, green, blue] = digits.map((pair) => {
      const value = ((parseInt(pair, 16) / 255) * (100 - darken)) / 100;
      return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
  }

  // The contrast of two colors, 1 to 21; null where one is no color.
  function contrast(color, against, darken = 0) {
    const first = luminance(color, darken);
    const second = luminance(against);
    if (first === null || second === null) return null;
    return (Math.max(first, second) + 0.05) / (Math.min(first, second) + 0.05);
  }

  // an element: attributes (on… listens, false, null and undefined leave it out), then children
  function h(tag, attrs, ...kids) {
    const el = document.createElement(tag);
    for (const [key, value] of Object.entries(attrs || {})) {
      if (value === false || value === null || value === undefined) continue;
      if (key.startsWith('on')) el.addEventListener(key.slice(2), value);
      else el.setAttribute(key, value === true ? '' : value);
    }
    for (const kid of kids.flat()) if (kid !== null && kid !== undefined && kid !== false) el.append(kid);
    return el;
  }

  // what a finding says: its level, what it is, what it is about, and what to do
  function row(finding, onPick) {
    const where = finding.theme
      ? t('Written by the theme or an extension, not by the content: an administrator fixes it there.')
      : finding.from
        ? t('In an element this page takes from {page}.', { page: finding.from })
        : '';
    const level = finding.level === 'error' ? t('Error') : t('Warning');
    const head = [
      h('span', { class: 'camus-a11y-level', 'data-level': finding.level }, level),
      ' ',
      h('strong', {}, label(finding)),
    ];
    const body = [
      h('span', { class: 'camus-a11y-help' }, help(finding)),
      where ? h('span', { class: 'camus-a11y-where' }, where) : null,
      h('span', { class: 'camus-a11y-wcag' }, 'WCAG ' + finding.wcag),
    ];
    const pickable = onPick && !finding.theme && !finding.from && (finding.field || finding.element);
    return h(
      'li',
      { class: 'camus-a11y-item', 'data-rule': finding.rule, 'data-level': finding.level, 'data-theme': finding.theme },
      pickable
        ? h(
            'button',
            {
              type: 'button',
              class: 'camus-a11y-pick',
              title: t('Show it in the page'),
              onclick: () => onPick(finding),
            },
            head,
          )
        : h('span', { class: 'camus-a11y-head' }, head),
      body,
    );
  }

  // list is the list of a report's findings, errors first, or a sentence that there are none; onPick(finding) leads
  // to where one lies.
  function list(findings, { onPick } = {}) {
    const all = sorted(findings);
    if (!all.length) return h('p', { class: 'camus-a11y-none' }, t('The check finds nothing on this page.'));
    return h(
      'ul',
      { class: 'camus-a11y-list' },
      all.map((finding) => row(finding, onPick)),
    );
  }

  // The reference to a page of the report (its path, /sites/<site>/news/a.yaml): ref:/news/a, ref:/ for the start page
  // of the site, ref:/news/ for the index page of a folder.
  const refOf = (path) =>
    'ref:' +
    String(path)
      .replace(/^\/sites\/[^/]+/, '')
      .replace(/\.yaml$/, '')
      .replace(/(^|\/)index$/, '$1');

  // What the report of a site (/_camus/api/sites/<site>/accessibility) found, as running text for the statement on
  // accessibility (see the field "issues" of the type accessibility-statement, which suggests "barriers"): a sentence
  // with the day of the check, then a list with an item for each rule, its criterion of WCAG and the pages it was found
  // on, as links (the first five, then how many more); the errors first, then the rules found on the most pages. ''
  // where the check found nothing. The editor then says why, what to use instead and until when it is to be fixed.
  function barriers(report) {
    const byRule = new Map();
    for (const page of report.found || [])
      for (const finding of page.findings || []) {
        const entry = byRule.get(finding.rule) || { finding, pages: [] };
        if (!entry.pages.includes(page)) entry.pages.push(page);
        byRule.set(finding.rule, entry);
      }
    if (!byRule.size) return '';
    const markup = C.markup;
    const weight = (entry) => (entry.finding.level === 'error' ? 0 : 1);
    const items = [...byRule.values()]
      .sort((x, y) => weight(x) - weight(y) || y.pages.length - x.pages.length)
      .map(({ finding, pages }) => {
        const runs = [markup.run(label(finding) + ' (WCAG ' + finding.wcag + '): ', 0)];
        pages.slice(0, 5).forEach((page, i) => {
          if (i) runs.push(markup.run(', ', 0));
          runs.push(markup.run(page.title || page.url || page.path, 0, { href: refOf(page.path) }));
        });
        if (pages.length > 5)
          runs.push(markup.run(' ' + tn(pages.length - 5, 'and {n} more page', 'and {n} more pages'), 0));
        return '- ' + markup.toMarkup(runs);
      });
    const day = new Date(report.checked || Date.now()).toLocaleDateString(C.i18n.lang, { dateStyle: 'long' });
    return t('The check of accessibility found on {day}:', { day }) + '\n\n' + items.join('\n');
  }

  // One check at a time, for the editor and the bar of the editor in the page. now() asks the server through ask(),
  // whose answer (a report, or null) can take seconds where the pages lie on slow storage. While a check runs, now()
  // answers with it where nothing changed since it began (changed() says that something did), else with the one check
  // that follows it for all who ask meanwhile. So a button clicked many times and every pause in the typing cost one
  // check, not one each, which would slow each other down, and an older answer never shows over a newer one.
  function runner(ask) {
    let running = null; // the check under way: a promise of its report
    let following = null; // the check after it, for what changed while it ran
    let changes = 0; // the changes noted so far
    let began = 0; // the changes as the check under way began
    function now() {
      if (!running) {
        began = changes;
        running = Promise.resolve()
          .then(ask)
          .catch(() => null)
          .finally(() => {
            running = null;
          });
        return running;
      }
      if (began === changes) return running;
      if (!following)
        following = running.then(() => {
          following = null;
          return now();
        });
      return following;
    }
    return {
      now,
      changed: () => {
        changes++;
      },
    };
  }

  // busy shows on a button that what it opens is on its way until fn is done: a spinner (an element of the class
  // spinner) in place of its icon (its first one), and aria-busy. It stays focusable (aria-disabled, where disabled
  // would take the focus away), and its handler refuses clicks while it waits (isBusy), so that its list does not open
  // once a click.
  async function busy(button, spinner, fn) {
    const icon = button.querySelector('svg');
    const turning = h('span', { class: spinner, 'aria-hidden': 'true' });
    button.setAttribute('aria-busy', 'true');
    button.setAttribute('aria-disabled', 'true');
    if (icon) icon.replaceWith(turning);
    else button.prepend(turning);
    try {
      return await fn();
    } finally {
      button.removeAttribute('aria-busy');
      button.removeAttribute('aria-disabled');
      if (icon) turning.replaceWith(icon);
      else turning.remove();
    }
  }
  const isBusy = (button) => button.getAttribute('aria-busy') === 'true';

  C.accessibility = { label, help, sorted, summary, list, show, intro, contrast, barriers, runner, busy, isBusy };
})();
