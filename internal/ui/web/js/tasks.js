// The tasks of the editors (see tasks_api.go), as the views need them: the dialog that shows, creates and changes a
// task, what a task is about as a link, and the strip that lists the open tasks of a page or a file (in the editor, in
// the details of a file) with a button for a new one. A task made of a hint (see hints.js) is about what the hint is
// about, and done by itself once the hint no longer holds. A comment on a place in a page (see comments.js) is a task
// too. Whom the text of a task or a comment names with an @ hears of it: the fields offer the people as one types.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, baseName, clear, encPath, fmtDate, fmtDay, h, icon, put, state, t, tn, todayISO, ui } = C;

  // Whom a task can be for (GET /people), loaded when a dialog first needs it and again after a minute.
  let people = null;
  let peopleAt = 0;
  async function loadPeople() {
    if (people && Date.now() - peopleAt < 60000) return people;
    try {
      people = await api.people();
      peopleAt = Date.now();
    } catch {
      people = people || { people: [], roles: [] };
    }
    return people;
  }
  // what is typed of a name after an @ that begins a word, up to the caret (as task.Mentions reads it)
  const TYPED = /(?:^|[^\p{L}\p{N}_@.+-])@([\p{L}\p{N}_.@+-]*)$/u;

  // mentions(area): below a field for text, the people whose names begin as what is typed after an @ there (at most
  // six), as buttons that put the name in. Whom the text names so hears of it once it is saved.
  function mentions(area) {
    const box = h('div', { class: 'mentions row wrap', hidden: true });
    let asked = 0;
    async function offer() {
      const ask = ++asked;
      const typed = TYPED.exec(area.value.slice(0, area.selectionStart || 0));
      if (!typed) {
        box.hidden = true;
        return;
      }
      const known = (await loadPeople()).people;
      if (ask !== asked) return;
      const start = typed[1].toLowerCase();
      const me = state.me ? state.me.user : '';
      const found = known
        .filter(
          (person) =>
            person.name !== me &&
            [person.name, ...String(person.display || '').split(/\s+/)].some((word) =>
              word.toLowerCase().startsWith(start),
            ),
        )
        .slice(0, 6);
      if (!found.length) {
        box.hidden = true;
        return;
      }
      put(
        clear(box),
        h('span', { class: 'muted small' }, t('Mention:')),
        found.map((person) =>
          h(
            'button',
            {
              type: 'button',
              class: 'btn small text',
              'data-mention': person.name,
              onclick: () => take(person.name, typed[1].length),
            },
            person.display ? person.display + ' (@' + person.name + ')' : '@' + person.name,
          ),
        ),
      );
      box.hidden = false;
    }
    // the name chosen in place of what was typed of it, and a space after it
    function take(name, typedLength) {
      const caret = area.selectionStart;
      const from = caret - typedLength;
      area.value = area.value.slice(0, from) + name + ' ' + area.value.slice(caret);
      area.focus();
      area.setSelectionRange(from + name.length + 1, from + name.length + 1);
      box.hidden = true;
    }
    area.addEventListener('input', offer);
    area.addEventListener('click', offer);
    area.addEventListener('keyup', (e) => {
      if (/^(Arrow|Home|End)/.test(e.key)) offer();
    });
    return box;
  }

  // The name to show for a user: their display name where Camus knows it.
  function nameOf(user) {
    if (!user) return '';
    if (state.me && user === state.me.user) return state.me.name || user;
    const p = people && people.people.find((x) => x.name === user);
    return (p && p.display) || user;
  }

  const STATES = ['open', 'doing', 'done'];
  const stateLabel = (s) => ({ open: t('Open'), doing: t('In progress'), done: t('Completed') })[s] || s;
  const overdue = (task) => task.state !== 'done' && !!task.due && task.due < todayISO();

  // The site or the library a resource path lies in (the deepest root), or null.
  function ownerOf(path) {
    if (!path) return null;
    if (state.library && (path === state.library.root || path.startsWith(state.library.root + '/')))
      return state.library;
    return (
      state.sites
        .filter((s) => s.root && (path === s.root || path.startsWith(s.root + '/')))
        .sort((a, b) => b.root.length - a.root.length)[0] || null
    );
  }

  // What a task is about, worked out in the browser where the server has not said it yet (a new task): its kind by
  // its name, the site it lies in, its path there.
  function guessInfo(path, label) {
    const owner = ownerOf(path);
    if (!owner) return { kind: 'folder', site: '', rel: path, missing: true };
    const rel = path.slice(owner.root.length) || '/';
    const kind =
      rel === '/'
        ? owner.library
          ? 'library'
          : 'site'
        : /\.ya?ml$/.test(rel)
          ? 'page'
          : /\.[A-Za-z0-9]+$/.test(rel)
            ? 'file'
            : 'folder';
    return { kind, site: owner.library ? C.LIBRARY : owner.name, rel, title: label || '' };
  }

  // The name of what a task is about.
  function subjectLabel(info) {
    switch (info.kind) {
      case 'site':
        return t('Site “{site}”', { site: info.site });
      case 'library':
        return t('The library');
      case 'page':
        return info.title || baseName(info.rel);
      case 'folder':
        return info.rel + '/';
      default:
        return baseName(info.rel);
    }
  }
  const KIND_ICON = { page: 'page', file: 'media', folder: 'folder', site: 'public', library: 'media' };
  // The link that opens what a task is about where it is worked on (see subjectHref).
  const OPEN_LABEL = {
    page: () => t('Open in the editor'),
    file: () => t('Open the file'),
    folder: () => t('Open the folder'),
  };

  // Where what a task is about (at path) is worked on: a page in its editor (at the place of a comment, the id of a
  // comment on it), a file in its details, a folder in the content.
  function subjectHref(info, path, comment) {
    if (info.missing || !info.site) return null;
    const site = encodeURIComponent(info.site);
    switch (info.kind) {
      case 'page':
        return '#/edit' + path + (comment ? '?comment=' + encodeURIComponent(comment) : '');
      case 'file':
        return '#/media/' + site + '?file=' + encodeURIComponent(info.rel);
      case 'folder':
        return info.site === C.LIBRARY ? '#/media/' + site : '#/content/' + site + encPath(info.rel);
      default:
        return info.site === C.LIBRARY ? '#/media/' + site : '#/content/' + site;
    }
  }

  // What a task is about, as a link (with the site it lies in where the view shows tasks of several sites); null for a
  // task about nothing in particular.
  function subjectLink(task, withSite) {
    if (!task.subject) return null;
    const info = task.subject_info || guessInfo(task.subject);
    const label = [icon(KIND_ICON[info.kind] || 'file'), subjectLabel(info)];
    const href = subjectHref(info, task.subject, task.anchor ? task.id : '');
    const where =
      withSite && info.site && info.kind !== 'site' && info.kind !== 'library'
        ? h('small', { class: 'muted' }, ' ', info.site === C.LIBRARY ? t('Library') : info.site)
        : null;
    return h(
      'span',
      { class: 'task-subject', 'data-subject': task.subject },
      href ? h('a', { href }, label) : h('span', {}, label),
      where,
      info.missing
        ? h('span', { class: 'chip conflict', title: t('It was deleted, or moved outside of Camus.') }, t('Gone'))
        : null,
    );
  }

  // Whom a task is for, as text.
  function forLabel(task) {
    if (task.assignee) return nameOf(task.assignee);
    if (task.role) return t('Role {role}', { role: task.role });
    return '';
  }

  // The due day as a chip, red when it is past.
  function dueChip(task) {
    if (!task.due) return null;
    return h(
      'span',
      {
        class: ['chip', overdue(task) && 'overdue'],
        'data-due': task.due,
        title: overdue(task) ? t('Overdue') : t('Due'),
      },
      icon('event'),
      fmtDay(task.due),
    );
  }

  function stateChip(task) {
    if (task.state === 'open') return null;
    return h(
      'span',
      { class: ['chip', task.state === 'done' ? 'ok' : 'doing'], 'data-state': task.state },
      stateLabel(task.state),
    );
  }

  // A line of the log of a task, as a sentence. Clearing a role because the task went to a person (and the other way
  // round) is no line of its own.
  function entryText(entry, log) {
    const who = nameOf(entry.user);
    switch (entry.kind) {
      case 'created':
        return t('{user} created the task', { user: who });
      case 'comment':
        return who;
      case 'state':
        return t('{user} set it to “{state}”', { user: who, state: stateLabel(entry.text) });
      case 'assignee':
      case 'role': {
        if (!entry.text) {
          const other = log.some(
            (e) => e !== entry && e.at === entry.at && (e.kind === 'assignee' || e.kind === 'role'),
          );
          if (other) return null;
          return t('{user} took it from whom it was for', { user: who });
        }
        return entry.kind === 'assignee'
          ? t('{user} gave it to {name}', { user: who, name: nameOf(entry.text) })
          : t('{user} gave it to the role {role}', { user: who, role: entry.text });
      }
      case 'due':
        return entry.text
          ? t('{user} set the due date to {day}', { user: who, day: fmtDay(entry.text) })
          : t('{user} removed the due date', { user: who });
      case 'title':
        return t('{user} renamed it to “{title}”', { user: who, title: entry.text });
      case 'text':
        return t('{user} changed the description', { user: who });
      case 'subject':
        return entry.text
          ? t('{user} set what it is about to {path}', { user: who, path: entry.text })
          : t('{user} removed what it is about', { user: who });
      case 'resolved':
        return t('Camus marked it done: what the hint said is fixed');
      case 'anchor':
        return t('{user} moved the comment to “{field}”', { user: who, field: entry.text });
      default:
        return who;
    }
  }

  // The log of a task, the comments among its lines; onChange(task) hears of the task after a comment in it was
  // changed or deleted.
  function logList(task, onChange) {
    const items = [];
    const me = state.me ? state.me.user : '';
    for (const entry of task.log || []) {
      if (entry.kind === 'comment') {
        items.push(
          commentEntry(entry, {
            mayEdit: !!(onChange && entry.id && entry.user === me),
            mayDelete: !!(onChange && entry.id && (entry.user === me || task.may_delete_comments)),
            edit: async (words) => onChange(await api.editComment(task.id, entry.id, words)),
            remove: async () => onChange(await api.deleteComment(task.id, entry.id)),
          }),
        );
        continue;
      }
      const text = entryText(entry, task.log);
      if (text === null) continue;
      items.push(
        h(
          'li',
          { class: 'task-entry', 'data-kind': entry.kind },
          h(
            'div',
            { class: 'task-entry-head' },
            h('strong', {}, text),
            h('small', { class: 'muted' }, fmtDate(entry.at)),
          ),
        ),
      );
    }
    return h('ol', { class: 'task-log' }, items);
  }

  // puts the focus on what matches in a dialog that is still open, else on the dialog
  function refocus(holder, selector) {
    if (!holder || !holder.isConnected) return;
    const target = holder.querySelector(selector) || holder;
    if (target === holder && !holder.hasAttribute('tabindex')) holder.setAttribute('tabindex', '-1');
    target.focus();
  }

  // A comment as a line of a list: who wrote it, when (and that it was changed since), its text; a deleted one says
  // so. opts.mayEdit offers to change its text in place, which opts.edit(text) saves; opts.mayDelete to delete it,
  // which opts.remove() does once confirmed (opts.question and opts.warning ask; by default for a comment that leaves
  // the others as they are). Both draw the list anew, or say what went wrong.
  function commentEntry(entry, opts) {
    const head = h(
      'div',
      { class: 'task-entry-head' },
      h('strong', {}, nameOf(entry.user)),
      h('small', { class: 'muted' }, fmtDate(entry.at)),
      entry.edited && !entry.deleted
        ? h('small', { class: 'muted', 'data-info': 'edited', title: fmtDate(entry.edited) }, t('(edited)'))
        : null,
    );
    const item = h('li', { class: 'task-entry comment', 'data-kind': 'comment', 'data-entry': entry.id || '' }, head);
    if (entry.deleted) {
      item.append(h('p', { class: 'task-comment muted', 'data-info': 'deleted' }, t('Comment deleted')));
      return item;
    }
    const shown = h('p', { class: 'task-comment' }, entry.text);
    item.append(shown);
    function editing() {
      const area = h('textarea', { rows: 3, 'data-field': 'edit-comment', 'aria-label': t('Your comment') });
      area.value = entry.text;
      const box = h(
        'div',
        { class: 'comment-edit stack' },
        area,
        mentions(area),
        h(
          'div',
          { class: 'row' },
          h(
            'button',
            {
              type: 'button',
              class: 'btn small primary',
              'data-act': 'save-comment',
              onclick: async () => {
                const words = area.value.trim();
                if (!words) {
                  area.focus();
                  ui.toast(t('A comment needs its text.'), 'error');
                  return;
                }
                const holder = item.closest('.dialog');
                try {
                  await opts.edit(words);
                } catch (e) {
                  ui.reportError(e, t('Saving the comment'));
                  return;
                }
                // the list is drawn anew: the focus goes back to the comment
                const key = String(entry.id || '').replace(/["\\]/g, '\\$&');
                refocus(holder, '[data-entry="' + key + '"] [data-act="edit-comment"]');
              },
            },
            t('Save'),
          ),
          h(
            'button',
            {
              type: 'button',
              class: 'btn small',
              'data-act': 'cancel-comment',
              onclick: () => {
                box.replaceWith(shown);
                acts.hidden = false;
                (acts.querySelector('button') || item).focus();
              },
            },
            t('Cancel'),
          ),
        ),
      );
      shown.replaceWith(box);
      acts.hidden = true;
      area.focus();
    }
    async function deleting() {
      const confirmed = await ui.confirmDialog({
        title: opts.question || t('Delete the comment?'),
        message: opts.warning || t('Its text is gone for good; the other comments stay.'),
        confirmLabel: t('Delete'),
        danger: true,
      });
      if (!confirmed) return;
      const holder = item.closest('.dialog');
      try {
        await opts.remove();
      } catch (e) {
        ui.reportError(e, t('Deleting the comment'));
        return;
      }
      refocus(holder, '[data-field="reply"], [data-field="comment"]');
    }
    const acts = h(
      'span',
      { class: 'task-entry-acts' },
      opts.mayEdit
        ? h(
            'button',
            { type: 'button', class: 'btn small text', 'data-act': 'edit-comment', onclick: editing },
            t('Edit'),
          )
        : null,
      opts.mayDelete
        ? h(
            'button',
            { type: 'button', class: 'btn small text danger-text', 'data-act': 'delete-comment', onclick: deleting },
            t('Delete'),
          )
        : null,
    );
    if (opts.mayEdit || opts.mayDelete) head.append(acts);
    return item;
  }

  // The choice whom a task is for: nobody in particular, the user, a person Camus knows, a role, or a name typed in
  // (a person signed in through a gateway that has not used the tasks yet).
  function forChooser(task) {
    const me = state.me ? state.me.user : '';
    const select = h('select', { 'data-field': 'for', 'aria-label': t('For') });
    const other = h('input', {
      type: 'text',
      'data-field': 'for-name',
      placeholder: t('User name'),
      'aria-label': t('User name'),
      hidden: true,
    });
    const known = new Set(people.people.map((p) => p.name));
    if (task && task.assignee) known.add(task.assignee);
    if (me) known.delete(me);
    const roles = new Set(people.roles);
    if (task && task.role) roles.add(task.role);
    put(
      select,
      h('option', { value: '' }, t('Nobody in particular')),
      me ? h('option', { value: 'user:' + me }, t('Me ({name})', { name: nameOf(me) })) : null,
      known.size
        ? h(
            'optgroup',
            { label: t('People') },
            [...known].sort().map((name) => h('option', { value: 'user:' + name }, nameOf(name))),
          )
        : null,
      h(
        'optgroup',
        { label: t('Roles') },
        [...roles]
          .sort()
          .map((role) => h('option', { value: 'role:' + role }, t('Anybody with the role {role}', { role }))),
      ),
      h('option', { value: 'other' }, t('Somebody else …')),
    );
    select.value = task && task.assignee ? 'user:' + task.assignee : task && task.role ? 'role:' + task.role : '';
    select.addEventListener('change', () => {
      other.hidden = select.value !== 'other';
      if (!other.hidden) other.focus();
    });
    return {
      el: h('div', { class: 'row wrap' }, select, other),
      // {assignee, role} as chosen
      value() {
        if (select.value === 'other') return { assignee: other.value.trim(), role: '' };
        if (select.value.startsWith('user:')) return { assignee: select.value.slice(5), role: '' };
        if (select.value.startsWith('role:')) return { assignee: '', role: select.value.slice(5) };
        return { assignee: '', role: '' };
      },
      setMe() {
        if (me) select.value = 'user:' + me;
        other.hidden = true;
      },
    };
  }

  // The choice what a task is about: nothing in particular, a site (or the library), and in it a page or a file chosen
  // with the picker (a folder only comes from where the task was created). fixed: it cannot be changed (a task made of
  // a hint is about what the hint is about). known: what the server says the task is about (its title, whether it is
  // gone). onOpen: told when the link beside what is chosen, which opens it where it is worked on, is followed;
  // comment: the id of a comment on it, whose place the link opens.
  function subjectChooser(initial, { label, fixed, known, onOpen, comment } = {}) {
    let path = initial || '';
    let info = path ? known || guessInfo(path, label) : null;
    const where = h('select', { 'data-field': 'where', 'aria-label': t('Where'), disabled: !!fixed });
    put(
      where,
      h('option', { value: '' }, t('Nothing in particular')),
      state.sites.map((s) => h('option', { value: s.root }, t('Site “{site}”', { site: s.name }))),
      state.library ? h('option', { value: state.library.root }, t('The library')) : null,
    );
    const shown = h('div', { class: 'row wrap task-chosen' });
    function draw() {
      const owner = ownerOf(path);
      where.value = owner ? owner.root : '';
      clear(shown);
      if (!owner) return;
      const chosen =
        info && info.kind !== 'site' && info.kind !== 'library'
          ? h('span', { class: 'chip', 'data-chosen': path }, icon(KIND_ICON[info.kind] || 'file'), subjectLabel(info))
          : null;
      // what is saved, not a new choice
      const href = chosen && onOpen && path === initial ? subjectHref(info, path, comment) : null;
      const open = href
        ? h(
            'a',
            { class: 'btn small text', href, 'data-act': 'open-subject', onclick: () => onOpen() },
            OPEN_LABEL[info.kind](),
          )
        : null;
      if (fixed) {
        put(shown, chosen, open);
        return;
      }
      if (chosen)
        shown.append(
          chosen,
          open || '',
          h(
            'button',
            {
              type: 'button',
              class: 'btn small text',
              'data-act': 'whole-site',
              onclick: () => {
                path = owner.root;
                info = guessInfo(path);
                draw();
              },
            },
            owner.library ? t('The whole library') : t('The whole site'),
          ),
        );
      shown.append(
        h(
          'button',
          {
            type: 'button',
            class: 'btn small',
            'data-act': 'pick-subject',
            onclick: async () => {
              const ref = await C.pickers.pick(owner.library ? C.LIBRARY : owner.name, {
                only: owner.library ? 'media' : undefined,
              });
              if (!ref) return;
              const picked = /^(ref|lib):(\/.*)$/.exec(ref);
              if (!picked) return;
              const [, scheme, where] = picked;
              // A page comes by its address ("ref:/news/a"), a file by its path in the site or the library.
              const page =
                scheme === 'ref' && !owner.library
                  ? (await C.pickers.load(owner.name)).pages.find((p) => p.url === where)
                  : null;
              const root = scheme === 'lib' && state.library ? state.library.root : owner.root;
              path = page ? page.path : root + where;
              info = guessInfo(path, page && page.title);
              draw();
            },
          },
          owner.library ? t('Choose a file …') : t('Choose a page or a file …'),
        ),
      );
    }
    where.addEventListener('change', () => {
      path = where.value;
      info = path ? guessInfo(path) : null;
      draw();
    });
    draw();
    return { el: h('div', { class: 'stack-fields' }, where, shown), value: () => path };
  }

  // What a task is about, in its dialog: for a new one what it is created from (fixed when it is made of a hint), for
  // one that is there what it is about, with a link to it that calls close.
  function aboutChooser(task, { subject, label, hint }, close) {
    if (!task) return subjectChooser(subject, { label, fixed: !!hint });
    return subjectChooser(task.subject, {
      known: task.subject_info,
      onOpen: close,
      comment: task.anchor ? task.id : '',
    });
  }

  // The dialog of a task: a new one (task null; subject and label say what it is about, where it is created from; hint
  // the key of the hint it is made of, title the title it begins with) or one that is there, with its log and a field
  // for a comment. Resolves to the task as it is afterwards, "deleted", or null when nothing changed.
  async function dialog(task, { subject, label, hint, title: proposed } = {}) {
    await loadPeople();
    let current = task;
    let changed = false;
    const title = h('input', {
      type: 'text',
      maxlength: 200,
      'data-field': 'title',
      value: task ? task.title : proposed || '',
    });
    const text = h('textarea', { rows: 4, 'data-field': 'text' });
    text.value = task ? task.text : '';
    const textMentions = mentions(text);
    const madeOfHint = task ? !!task.hint : !!hint;
    // the link to what the task is about closes the dialog as Cancel does
    const about = aboutChooser(task, { subject, label, hint }, () => dlg.close(changed ? current : null));
    const forWhom = forChooser(task);
    const due = h('input', { type: 'date', 'data-field': 'due', value: task ? task.due : '' });
    const stateSel = h(
      'select',
      { 'data-field': 'state' },
      STATES.map((s) => h('option', { value: s }, stateLabel(s))),
    );
    stateSel.value = task ? task.state : 'open';
    const log = h('div', { class: 'task-log-box' });
    const comment = h('textarea', {
      rows: 2,
      'data-field': 'comment',
      placeholder: t('Write a comment …'),
      'aria-label': t('Comment'),
    });
    const commentMentions = mentions(comment);
    async function postComment() {
      const words = comment.value.trim();
      if (!words) return true;
      try {
        current = await api.commentTask(current.id, words);
      } catch (e) {
        ui.reportError(e, t('Adding the comment'));
        return false;
      }
      changed = true;
      comment.value = '';
      drawLog();
      return true;
    }
    function drawLog() {
      if (!current) return;
      put(
        clear(log),
        h('h3', {}, t('History and comments')),
        logList(current, (updated) => {
          current = updated;
          changed = true;
          drawLog();
        }),
        h(
          'div',
          { class: 'task-comment-box' },
          comment,
          h(
            'button',
            { type: 'button', class: 'btn small', 'data-act': 'comment', onclick: postComment },
            t('Add comment'),
          ),
        ),
        commentMentions,
      );
    }
    drawLog();
    // the fields as they are in the form
    function values() {
      return {
        title: title.value.trim(),
        text: text.value,
        subject: about.value(),
        due: due.value,
        state: stateSel.value,
        ...forWhom.value(),
      };
    }
    async function save(close) {
      const chosen = values();
      if (!chosen.title) {
        title.focus();
        ui.toast(t('A task needs a title.'), 'error');
        return;
      }
      try {
        if (!current) {
          const created = await api.createTask({
            title: chosen.title,
            text: chosen.text,
            subject: chosen.subject,
            due: chosen.due,
            assignee: chosen.assignee,
            role: chosen.role,
            ...(hint ? { hint } : {}),
          });
          close(created);
          return;
        }
        if (!(await postComment())) return;
        const change = {};
        for (const key of ['title', 'text', 'subject', 'due', 'state', 'assignee', 'role'])
          if (chosen[key] !== (current[key] || '')) change[key] = chosen[key];
        // a person takes it from a role and the other way round: only the one chosen goes to the server
        if (change.assignee === '' && chosen.role) delete change.assignee;
        if (change.role === '' && chosen.assignee) delete change.role;
        if (Object.keys(change).length) current = await api.updateTask(current.id, change);
        close(Object.keys(change).length || changed ? current : null);
      } catch (e) {
        ui.reportError(e, current ? t('Saving the task') : t('Creating the task'));
      }
    }
    const actions = [];
    if (task && task.may_delete)
      actions.push({
        label: t('Delete'),
        kind: 'danger-text',
        onClick: async (close) => {
          if (
            !(await ui.confirmDialog({
              title: t('Delete the task?'),
              message: t('“{task}” and its comments are gone for good.', { task: current.title }),
              confirmLabel: t('Delete'),
              danger: true,
            }))
          )
            return;
          try {
            await api.deleteTask(current.id);
          } catch (e) {
            ui.reportError(e, t('Deleting the task'));
            return;
          }
          close('deleted');
        },
      });
    actions.push(
      { label: t('Cancel'), onClick: (close) => close(changed ? current : null) },
      { label: task ? t('Save') : t('Create'), kind: 'primary', onClick: save },
    );
    const mine = h(
      'button',
      { type: 'button', class: 'btn small text', 'data-act': 'take', onclick: () => forWhom.setMe() },
      t('Take it on myself'),
    );
    const dlg = ui.modal({
      title: task ? t('Task') : t('New task'),
      wide: true,
      content: [
        ...intro(task, madeOfHint),
        h('label', { class: 'stack' }, t('Title'), title),
        h('label', { class: 'stack' }, t('Description'), text),
        textMentions,
        h('div', { class: 'stack' }, h('span', {}, t('About')), about.el),
        h('div', { class: 'task-fields' }, [
          h('div', { class: 'stack' }, h('span', {}, t('For')), forWhom.el, mine),
          h('label', { class: 'stack' }, t('Due'), due),
          task ? h('label', { class: 'stack' }, t('Status'), stateSel) : null,
        ]),
        log,
      ],
      actions,
    });
    dlg.el.classList.add('task-dialog');
    title.focus();
    const result = await dlg.closed;
    if (result) {
      if (result === 'deleted') ui.toast(t('Task deleted.'), 'success');
      else ui.toast(task ? t('Task saved.') : t('Task created.'), 'success');
      if (C.updateBadge) C.updateBadge();
    }
    return result;
  }

  // What the dialog of a task says before its fields: who created it and when, that it was made of a hint, and where in
  // its page a comment is.
  function intro(task, madeOfHint) {
    return [
      ...(task && task.anchor && C.comments
        ? C.comments.placeOfComment(task.anchor, !!(task.anchor_info && task.anchor_info.lost))
        : []),
      task
        ? h(
            'p',
            { class: 'muted small' },
            t('Created by {user} on {date}', { user: nameOf(task.creator), date: fmtDate(task.created) }),
          )
        : null,
      madeOfHint
        ? h(
            'p',
            { class: 'banner', 'data-info': 'hint' },
            t('Made of a hint: Camus marks it done by itself once what the hint says is fixed.'),
          )
        : null,
    ];
  }

  // Shows a task (by its id or as the list has it) in the dialog; resolves like dialog().
  async function open(task) {
    if (typeof task === 'string') {
      try {
        task = await api.task(task);
      } catch (e) {
        ui.reportError(e, t('Loading the task'));
        return null;
      }
    }
    return dialog(task);
  }

  // A new task, about subject where it is given (label: its name, such as the title of a page); more: the hint it is
  // made of and the title it begins with (see dialog).
  const create = (subject, label, more) => dialog(null, { subject, label, ...more });

  // The chip of a row that counts the open tasks of a page, a file or a folder, a link to them in the list of tasks.
  function countChip(count, path) {
    if (!count) return null;
    return h(
      'a',
      {
        class: 'chip task',
        href: '#/tasks?subject=' + encodeURIComponent(path),
        title: t('Open tasks about this'),
        'data-tasks': String(count),
      },
      icon('task'),
      tn(count, '{n} task', '{n} tasks'),
    );
  }

  // The open tasks of a page or a file, as a strip: each one opens its dialog, the button creates one about it. label
  // is the name of what it is about. onChange is told after a task was changed; onComment(task) opens a comment on a
  // place in the page, else it opens as a task. The strip has refresh(), which loads the tasks anew.
  function strip(path, { label, onChange, onComment } = {}) {
    const el = h('div', { class: 'task-strip', 'data-tasks-of': path });
    async function draw() {
      let tasks = [];
      try {
        tasks = (await api.tasks({ subject: path, state: 'open' })).tasks;
      } catch {
        /* the strip is optional */
      }
      await loadPeople();
      put(
        clear(el),
        tasks.map((task) =>
          h(
            'button',
            {
              type: 'button',
              class: ['chip', 'task', overdue(task) && 'overdue'],
              'data-task': task.id,
              'data-comment': task.anchor ? task.id : null,
              title: [forLabel(task), task.due ? fmtDay(task.due) : ''].filter(Boolean).join(' · '),
              onclick: async () => {
                if (task.anchor && onComment) onComment(task);
                else if (await open(task)) changed();
              },
            },
            icon(task.anchor ? 'comment' : 'task'),
            task.title,
          ),
        ),
        h(
          'button',
          {
            type: 'button',
            class: 'btn small text',
            'data-act': 'new-task',
            onclick: async () => {
              if (await create(path, label)) changed();
            },
          },
          icon('add'),
          t('Task'),
        ),
      );
    }
    function changed() {
      draw();
      if (onChange) onChange();
    }
    draw();
    el.refresh = draw;
    return el;
  }

  C.tasks = {
    dialog,
    open,
    create,
    countChip,
    strip,
    subjectLink,
    subjectHref,
    subjectLabel,
    forLabel,
    dueChip,
    stateChip,
    overdue,
    loadPeople,
    nameOf,
    mentions,
    commentEntry,
  };
})();
