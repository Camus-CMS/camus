// Direct editing: the check of accessibility (js/accessibility.js). It counts what it finds in the content of the
// draft, when the page opens and a moment after text went into the draft. The number stands on the button "More" of the
// bar and beside "Accessibility" in its menu (inline/bar.js), which opens the list; a finding in the content leads to
// its place in the page.
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const { bar, comparing, dialog, dirtyFields, flush, info, t, toast } = E;
  const { accessibility } = window.Camus;

  let last = null; // what the last check found; null where it could not run
  let timer = null;

  // The findings of the draft as the server has it; null where the check could not run (no number is shown then). One
  // check at a time: a click and every pause in the typing join it.
  const checks = accessibility.runner(async () => {
    last = null;
    try {
      const res = await fetch('/_camus/api/accessibility' + info.path.split('/').map(encodeURIComponent).join('/'), {
        credentials: 'same-origin',
      });
      if (res.ok) last = await res.json();
    } catch {
      /* no number */
    }
    showOnMore();
    return last;
  });

  // Puts the number of findings into count, red where an error is among them (accessibility.show, which says in the
  // title of a button what they are): that title, "" where nothing was found.
  function showCount(count) {
    const says = { title: '' };
    accessibility.show(last, says, count);
    return count.hidden ? '' : says.title;
  }

  // The button "More" holds the number while its menu is closed. Its name begins with what is seen on it, the word and
  // the number, for those who speak the names of buttons to the computer (WCAG 2.1, 2.5.3), and says what it counts.
  function showOnMore() {
    const summary = showCount(bar.count);
    const more = t('More');
    bar.more.title = summary || more;
    bar.more.setAttribute('aria-label', summary ? more + ' ' + bar.count.textContent + ' – ' + summary : more);
  }

  function checkNow() {
    clearTimeout(timer);
    return checks.now();
  }
  // Starts counting, once the bar is there. The saved page beside a draft is only there to look at.
  function watchAccessibility() {
    if (comparing) return;
    checkNow();
    // the draft changed on the server: the check after the next pause sees it
    document.addEventListener('camus:draft', () => {
      clearTimeout(timer);
      checks.changed();
      timer = setTimeout(checkNow, 1500);
    });
  }

  // Checks the page as the draft has it, saving what is typed first, and lists what the check finds; a finding picked
  // leads to its place in the page. The list comes once, however often it is asked for while it is on its way (slow
  // storage takes seconds): the button "More" turns a spinner meanwhile.
  async function accessibilityDialog() {
    if (accessibility.isBusy(bar.more)) return;
    const report = await accessibility.busy(bar.more, 'camus-spinner', async () => {
      if (dirtyFields().length && !(await flush())) return undefined;
      return checkNow();
    });
    if (report === undefined) return; // what was typed could not go into the draft, which says why
    if (!report) {
      toast(t('The check of accessibility could not run.'), true);
      return;
    }
    let close = null;
    const list = report.checked
      ? accessibility.list(report.findings, {
          onPick: (finding) => {
            close();
            showFinding(finding);
          },
        })
      : null;
    close = dialog(t('Accessibility'), accessibility.intro(report), [{ label: t('Close'), primary: true }], list);
  }

  // Leads to where a finding lies in the page.
  function showFinding(finding) {
    const place = placeOfFinding(finding);
    if (!place) return;
    showPlace(place);
    if (place.isContentEditable) place.focus({ preventScroll: true });
  }
  // Leads to a place in the page, marked for a moment.
  function showPlace(place) {
    if (place.scrollIntoView) place.scrollIntoView({ block: 'center', behavior: 'smooth' });
    // one mark at a time; on the same place it starts anew
    for (const marked of document.querySelectorAll('.camus-a11y-flash')) marked.classList.remove('camus-a11y-flash');
    void place.offsetWidth;
    place.classList.add('camus-a11y-flash');
    setTimeout(() => place.classList.remove('camus-a11y-flash'), 2000);
  }
  // Where a finding lies in the page: its field, else the content element it lies in, else the field around it
  // ("fields.gallery" for "fields.gallery.0").
  function placeOfFinding(finding) {
    const marked = (attribute, value) =>
      [...document.querySelectorAll('[' + attribute + ']')].find((node) => node.getAttribute(attribute) === value);
    const field = finding.field || '';
    let place = field && marked('data-camus-field', field);
    let element = finding.element || '';
    while (!place && element) {
      place = marked('data-camus-element', element);
      const outer = element.replace(/\.columns\.\d+\.elements\.\d+$/, ''); // the columns it lies in
      element = outer === element ? '' : outer;
    }
    for (let around = field; !place && around.includes('.');) {
      around = around.slice(0, around.lastIndexOf('.'));
      place = marked('data-camus-field', around);
    }
    return place || null;
  }

  Object.assign(E, { accessibilityDialog, showCount, showPlace, watchAccessibility });
})();
