// Tasks: what the editors are to do, about a page, a file, a folder, a site or nothing in particular (see tasks.js).
// The list shows the user's tasks, all open ones, those the user created, or the done ones, narrowed to a site or to
// tasks about nothing in particular, or (from the chip of a row in the content) to what one page or folder is about.
// Beside them the hints: what Camus finds lacking (see hints.js), each of which can become a task.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, icon, put, state, t, tn, ui } = C;

  // Where a comment is (see comments.js): the field it is on, and the beginning of its passage.
  function commentPlace(anchor) {
    const field = anchor.label || anchor.field;
    if (!anchor.quote) return t('Comment on “{field}”', { field });
    const quote = anchor.quote.length > 100 ? anchor.quote.slice(0, 100) + '…' : anchor.quote;
    return t('Comment on “{field}”: “{quote}”', { field, quote });
  }
  C.views = C.views || {};

  const SHOW_KEY = 'camus.tasksShow'; // the list chosen last, remembered in the browser
  const SHOWS = ['mine', 'open', 'created', 'done', 'hints'];
  const remembered = () => {
    try {
      return localStorage.getItem(SHOW_KEY);
    } catch {
      return null;
    }
  };
  const remember = (show) => {
    try {
      localStorage.setItem(SHOW_KEY, show);
    } catch {
      /* not remembered */
    }
  };

  async function tasksView(root, params) {
    let show = SHOWS.includes(params.show) ? params.show : SHOWS.includes(remembered()) ? remembered() : 'open';
    const subject = params.subject || '';
    const list = h('div', {});
    const labels = {
      mine: t('For me'),
      open: t('All open'),
      created: t('Created by me'),
      done: t('Completed'),
      hints: t('Hints'),
    };
    const hintsCount = h('span', { class: 'seg-count', 'data-hints-count': '', hidden: true });
    const segments = SHOWS.map((id) =>
      h(
        'button',
        {
          type: 'button',
          class: 'segment',
          'data-show': id,
          onclick: () => {
            show = id;
            remember(id);
            draw();
          },
        },
        labels[id],
        id === 'hints' ? hintsCount : null,
      ),
    );
    // how many hints there are: on the segment, from the hints of every site at first, then from those shown
    function countHints(n) {
      hintsCount.textContent = String(n);
      hintsCount.hidden = !n;
    }
    const where = h(
      'select',
      { 'data-act': 'where', 'aria-label': t('Where'), onchange: () => draw() },
      h('option', { value: '' }, t('Every site')),
      state.sites.map((s) => h('option', { value: s.name }, s.name)),
      state.library ? h('option', { value: C.LIBRARY }, t('Library')) : null,
      h('option', { value: '-', 'data-tasks-only': '' }, t('About nothing in particular')),
    );
    // in the hints: which kind of hint the list shows ("" every kind)
    let kind = '';
    const kindSel = h('select', {
      'data-act': 'kind',
      'aria-label': t('Kind'),
      hidden: true,
      onchange: () => {
        kind = kindSel.value;
        draw();
      },
    });
    // in the hints of a site: the report of what the check of accessibility finds in all its pages, as CSV
    const report = h(
      'a',
      {
        class: 'btn small text',
        'data-act': 'accessibility-report',
        download: '',
        hidden: true,
        title: t('Every finding of the check of accessibility in the pages of the site, as CSV'),
      },
      icon('download'),
      t('Accessibility report'),
    );
    const narrowed = subject
      ? h(
          'div',
          { class: 'banner', 'data-info': 'subject' },
          t('Only the tasks about {path} and what is in it.', { path: subject }),
          ' ',
          h('a', { href: '#/tasks' }, t('Show all')),
        )
      : null;
    put(
      root,
      h(
        'div',
        { class: 'page-head' },
        h('h1', {}, t('Tasks')),
        h(
          'div',
          { class: 'row' },
          h('button', { type: 'button', class: 'btn', onclick: () => draw() }, t('Reload')),
          h(
            'button',
            {
              type: 'button',
              class: 'btn primary',
              'data-act': 'new-task',
              onclick: async () => {
                if (await C.tasks.create(subject)) draw();
              },
            },
            icon('add'),
            t('New task'),
          ),
        ),
      ),
      h(
        'p',
        { class: 'muted' },
        t(
          'What is to be done, about a page, a file, a folder, a site or nothing in particular. Every editor sees every task; they are never published.',
        ),
      ),
      h(
        'div',
        { class: 'row wrap tasks-filter' },
        h('div', { class: 'segmented', role: 'group', 'aria-label': t('Show') }, segments),
        subject ? null : where,
        kindSel,
        report,
      ),
      narrowed,
      list,
    );

    // Marks a task done, or opens it again.
    async function toggle(task) {
      try {
        await api.updateTask(task.id, { state: task.state === 'done' ? 'open' : 'done' });
      } catch (e) {
        ui.reportError(e, t('Saving the task'));
        return;
      }
      ui.toast(task.state === 'done' ? t('Opened again.') : t('Marked as done.'), 'success');
      if (C.updateBadge) C.updateBadge();
      draw();
    }

    // the link of the report of accessibility, in the hints of a site
    function showReport() {
      const reported = show === 'hints' && !subject && state.sites.some((s) => s.name === where.value);
      report.hidden = !reported;
      if (reported) report.href = api.accessibilityReportCSV(where.value);
    }

    async function draw() {
      for (const b of segments) b.setAttribute('aria-pressed', String(b.dataset.show === show));
      kindSel.hidden = show !== 'hints';
      // hints are about something: none is about nothing in particular
      where.querySelector('[data-tasks-only]').hidden = show === 'hints';
      if (show === 'hints' && where.value === '-') where.value = '';
      showReport();
      if (show === 'hints') return drawHints();
      let tasks;
      try {
        await C.tasks.loadPeople();
        tasks = (
          await api.tasks({
            state: show === 'done' ? 'done' : 'open',
            mine: show === 'mine' ? 'true' : undefined,
            subject: subject || undefined,
            below: subject ? 'true' : undefined,
          })
        ).tasks;
      } catch (e) {
        ui.reportError(e, t('Loading the tasks'));
        return;
      }
      const me = state.me ? state.me.user : '';
      if (show === 'created') tasks = tasks.filter((x) => x.creator === me);
      const place = subject ? '' : where.value;
      if (place === '-') tasks = tasks.filter((x) => !x.subject);
      else if (place) tasks = tasks.filter((x) => x.subject_info && x.subject_info.site === place);
      clear(list);
      if (!tasks.length) {
        list.append(
          h(
            'div',
            { class: 'empty' },
            h(
              'p',
              {},
              show === 'mine'
                ? t('There is nothing for you to do.')
                : show === 'done'
                  ? t('No task is done yet.')
                  : t('There are no open tasks.'),
            ),
            h(
              'p',
              { class: 'muted' },
              t(
                'A task can be created here, from the menu “More” of a page or a folder, in the editor and in the details of a file.',
              ),
            ),
          ),
        );
        return;
      }
      const rows = tasks.map((task) =>
        h(
          'tr',
          { 'data-task': task.id, class: [task.state === 'done' && 'dim', C.tasks.overdue(task) && 'overdue'] },
          h(
            'td',
            { class: 'task-check' },
            h(
              'button',
              {
                type: 'button',
                class: 'icon',
                'data-act': 'toggle',
                'aria-pressed': String(task.state === 'done'),
                'aria-label': task.state === 'done' ? t('Open it again') : t('Mark as done'),
                title: task.state === 'done' ? t('Open it again') : t('Mark as done'),
                onclick: () => toggle(task),
              },
              icon(task.state === 'done' ? 'check' : 'task'),
            ),
          ),
          h(
            'td',
            {},
            h(
              'button',
              {
                type: 'button',
                class: 'task-title',
                'data-act': 'open',
                onclick: async () => {
                  if (await C.tasks.open(task)) draw();
                },
              },
              task.title,
            ),
            task.anchor
              ? h('small', { class: 'muted task-text', 'data-info': 'comment-field' }, commentPlace(task.anchor))
              : task.text
                ? h('small', { class: 'muted task-text' }, task.text.slice(0, 140))
                : null,
          ),
          h('td', {}, C.tasks.subjectLink(task, true) || h('span', { class: 'muted' }, t('Nothing in particular'))),
          h('td', { 'data-for': task.assignee || task.role }, C.tasks.forLabel(task)),
          h('td', {}, C.tasks.dueChip(task)),
          h('td', { class: 'status' }, C.tasks.stateChip(task), comments(task)),
        ),
      );
      list.append(
        h(
          'table',
          { class: 'table tasks' },
          h(
            'thead',
            {},
            h(
              'tr',
              {},
              h('th', {}, h('span', { class: 'visually-hidden' }, t('Completed'))),
              h('th', {}, t('Task')),
              h('th', {}, t('About')),
              h('th', {}, t('For')),
              h('th', {}, t('Due')),
              h('th', {}, t('Status')),
            ),
          ),
          h('tbody', {}, rows),
        ),
      );
    }
    // The hints of the site chosen (or every site), or of what one page or folder is about, and those set aside.
    async function drawHints() {
      const place = subject ? '' : where.value;
      let found;
      try {
        await C.tasks.loadPeople();
        found = await api.hints(place ? { site: place } : {});
      } catch (e) {
        ui.reportError(e, t('Loading the hints'));
        return;
      }
      const inside = (x) => !subject || x.subject === subject || x.subject.startsWith(subject.replace(/\/$/, '') + '/');
      const hints = found.hints.filter(inside);
      const dismissed = found.dismissed.filter(inside);
      countHints(hints.length);
      const counts = {};
      for (const x of hints) counts[x.kind] = (counts[x.kind] || 0) + 1;
      if (!counts[kind]) kind = '';
      put(
        clear(kindSel),
        h('option', { value: '' }, t('Every kind ({n})', { n: hints.length })),
        C.hints.KINDS.filter((k) => counts[k]).map((k) =>
          h('option', { value: k }, C.hints.kindLabel(k) + ' (' + counts[k] + ')'),
        ),
      );
      kindSel.value = kind;
      const shown = kind ? hints.filter((x) => x.kind === kind) : hints;
      clear(list);
      put(
        list,
        shown.length
          ? C.hints.table(shown, { onChange: draw })
          : h(
              'div',
              { class: 'empty' },
              h('p', {}, t('Camus finds nothing lacking.')),
              h(
                'p',
                { class: 'muted' },
                t(
                  'Hints name links that point nowhere or to what goes offline, languages without a language pack, rights that end, images without a description, barriers on pages and translations that are out of date or missing. They go by themselves once fixed.',
                ),
              ),
            ),
        dismissed.length
          ? h(
              'details',
              { class: 'hints-dismissed' },
              h(
                'summary',
                {},
                tn(dismissed.length, '{n} hint set aside as not needed', '{n} hints set aside as not needed'),
              ),
              C.hints.table(dismissed, { onChange: draw, dismissed: true }),
            )
          : null,
      );
    }

    // how many comments a task has
    function comments(task) {
      const n = (task.log || []).filter((e) => e.kind === 'comment').length;
      return n
        ? h('span', { class: 'chip', title: tn(n, '{n} comment', '{n} comments') }, icon('comment'), String(n))
        : null;
    }
    await draw();
    // an address that names a task (the link of an e-mail, see admin/notify.go) opens it
    if (params.task && (await C.tasks.open(params.task))) draw();
    if (show !== 'hints')
      api.hints().then(
        (found) => countHints(found.hints.length),
        () => {
          /* the count is optional */
        },
      );
  }

  C.views.tasks = tasksView;
})();
