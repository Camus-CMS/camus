// Approvals: the four-eyes approval. Changes submitted under "Changes" wait here as a release that is not live yet;
// somebody who neither submitted them nor wrote any of them approves them (the release goes live) or rejects them. A
// release made live in an emergency waits here to be confirmed afterwards. Changes with a time wait here as well, until
// it comes (see publish/schedule.go): submitted for one, or scheduled by a publisher where no approval is required.
// Where rules ask for several approvals (see admin/approval_rules.go), a request says which, and who gave them so far;
// it goes live with the last. Each request leads to its review (view-review.js), where its changes are looked at one
// after the other.
(function () {
  'use strict';
  const C = window.Camus;
  const { access, api, changeRow, clear, countChips, fmtDate, h, put, t, tn, ui } = C;
  C.views = C.views || {};

  const STATES = {
    pending: [t('waits'), 'modified'],
    emergency: [t('emergency, to be confirmed'), 'deleted'],
    approved: [t('approved'), 'ok'],
    confirmed: [t('emergency, confirmed'), 'ok'],
    rejected: [t('rejected'), 'deleted'],
    withdrawn: [t('withdrawn'), ''],
    replaced: [t('replaced'), ''],
    // what it holds went live without an approval, by a publish of the same changes
    published: [t('published directly'), 'ok'],
    scheduled: [t('scheduled'), 'draft'],
    live: [t('went live'), 'ok'],
    missed: [t('missed its time'), 'deleted'],
  };
  const future = (time) => !!time && new Date(time) > new Date();
  const stateChip = (request) => [
    request.stale
      ? h('span', { class: 'chip conflict' }, t('stale'))
      : h('span', { class: ['chip', STATES[request.state][1]] }, STATES[request.state][0]),
    (request.required || []).some((requirement) => requirement.overdue)
      ? [' ', h('span', { class: 'chip conflict', 'data-info': 'overdue' }, t('overdue'))]
      : null,
  ];

  // What a requirement of a request is called: its name, or for the approval it needs without rules, who gives that.
  const requirementLabel = (request, requirement) =>
    requirement.name !== 'default'
      ? requirement.name
      : request.reviewed
        ? t('Reviewer of the workspace')
        : t('Publisher');
  // The requirements of a request that wait for approvals.
  const missingOf = (request) =>
    (request.required || []).filter((requirement) => requirement.by.length < requirement.count);
  const labels = (request, requirements) =>
    requirements.map((requirement) => requirementLabel(request, requirement)).join(', ');
  const waitingFor = (request) => labels(request, missingOf(request));
  // What an approval that is not the last counts for, and what the request waits for after it. Who may give several of
  // the approvals it waits for gives one of them, which one the server decides.
  function countsFor(request) {
    const waiting = missingOf(request);
    const yours = waiting.filter((requirement) => requirement.yours);
    if (yours.length !== 1)
      return t('Your approval counts for one of: {yours}. It goes live once it has every approval it needs.', {
        yours: labels(request, yours),
      });
    const after = waiting.filter(
      (requirement) => requirement !== yours[0] || requirement.count - requirement.by.length > 1,
    );
    return t('Your approval counts for {yours}; then it waits for: {waiting}.', {
      yours: requirementLabel(request, yours[0]),
      waiting: labels(request, after),
    });
  }
  // Who approved for a requirement of a request, each with the note of their approval.
  const approvedBy = (request, requirement) =>
    requirement.by
      .map((user) => {
        const agreement = (request.agreements || []).find((agreed) => agreed.by === user);
        return agreement && agreement.note ? t('{user} (“{note}”)', { user, note: agreement.note }) : user;
      })
      .join(', ');
  // The notes of a decided request: where some agreed to it before the decision, each with the name of who wrote it.
  function notesOf(request, note) {
    const agreed = (request.agreements || []).filter((agreement) => agreement.note);
    if (!agreed.length) return note;
    return [...agreed, { by: (request.decision || {}).by, note }]
      .filter((approval) => approval.note)
      .map((approval) => t('{user}: {note}', { user: approval.by, note: approval.note }))
      .join('; ');
  }
  // Who approved a request: those who agreed to it, where it needed several approvals, and who decided it.
  const approversOf = (request) =>
    [...(request.agreements || []).map((agreement) => agreement.by), (request.decision || {}).by]
      .filter(Boolean)
      .join(', ');

  // Why who looks may not approve (or confirm) a request.
  function refusal(request) {
    if (request.stale) return t('This request can no longer go live.');
    switch (request.refusal) {
      case 'own_request':
        return request.state === 'emergency'
          ? t('You published this yourself; someone else confirms it.')
          : t('You submitted this yourself; someone else approves it.');
      case 'own_changes':
        return t('You wrote some of these changes; someone else approves them.');
      case 'unseen':
        return t('This request holds changes you do not see; somebody who sees all of it decides about it.');
      case 'role':
        return t('You need the role “publisher” for this.');
      case 'reviewer':
        return t('The reviewers of the workspace “{workspace}” decide about this.', {
          workspace: request.workspace_title || request.workspace,
        });
      case 'rules':
        return t('None of the approvals it needs is yours to give.');
      case 'agreed':
        return t('You approved this already; it waits for: {waiting}.', { waiting: waitingFor(request) });
      case 'approved_for':
        return t('What you approve for has its approvals already; it waits for: {waiting}.', {
          waiting: waitingFor(request),
        });
      case 'preparing':
        return t('Its release is still being prepared; it can be approved once that is done.');
      case 'approving':
        return t('It was approved and goes live once its release is prepared.');
    }
    return null;
  }

  // A dialog with a note: required (a rejection says why) or not, and with a choice of when (a whenField) where one is
  // given. The note when confirmed ({note, ...when.value()} with a choice), otherwise null.
  // mailings: the e-mails it sends (see C.mailingsBanner), which the confirming button waits for a yes to.
  async function withNote({ title, message, label, confirmLabel, danger, required, when, mailings }) {
    const note = h('textarea', { rows: 3 });
    const mails = C.mailingsBanner(mailings, () => dlg.setActions(actions()));
    const actions = () => [
      { label: t('Cancel'), onClick: (close) => close(null) },
      {
        label: confirmLabel,
        kind: danger ? 'danger' : 'primary',
        disabled: !mails.agreed(),
        onClick: (close) => {
          if (required && !note.value.trim()) {
            ui.toast(t('Say why you reject the request.'), 'error');
            note.focus();
            return;
          }
          if (!when) return close(note.value.trim());
          const time = when.value();
          if (time) close({ note: note.value.trim(), ...time });
        },
      },
    ];
    const dlg = ui.modal({
      title,
      content: [
        message ? h('p', {}, message) : null,
        mails.el,
        h('label', { class: 'stack' }, label, note),
        when && when.el,
      ],
      actions: actions(),
    });
    const result = await dlg.closed;
    return typeof result === 'string' || (result && typeof result === 'object') ? result : null;
  }

  // The decisions about a request, each in a dialog; after() shows the request anew once one is made.
  function decisions(after) {
    // Decides about a request (approve, reject, withdraw, confirm, reschedule) and says how it went (done(answer)).
    async function decide(request, action, body, done) {
      try {
        const res = await api.decideApproval(request.id, action, body);
        ui.toast(done(res), 'success');
        if (res.preparing) C.preparations.watch(res.release);
      } catch (e) {
        ui.reportRefusal(e, t('That did not work'));
      }
      after();
      C.updateBadge();
    }

    // Approving makes it live now, or at a time: the one it was submitted with (while it lies ahead), or another. Where
    // it needs several approvals and this is not the last, it waits for the others, and its time stays what it is.
    async function approve(request) {
      if (request.required && !request.last) {
        const note = await withNote({
          title: t('Approve'),
          message: countsFor(request),
          label: t('Note (optional)'),
          confirmLabel: t('Approve'),
        });
        if (note !== null)
          decide(request, 'approve', { note }, (res) =>
            t('Approved. It waits for further approvals: {waiting}.', {
              waiting: res.waiting.map((name) => requirementLabel(request, { name })).join(', '),
            }),
          );
        return;
      }
      const timed = future(request.live_at);
      let mailings;
      try {
        mailings = (await api.approvalMailings(request.id)).mailings;
      } catch (e) {
        ui.reportError(e, t('The e-mails it sends'));
        return;
      }
      const body = await withNote({
        title: t('Approve and make live'),
        message: timed
          ? t('It was submitted to go live on {time}.', { time: fmtDate(request.live_at) })
          : request.live_at
            ? t('It was submitted to go live on {time}; that has passed.', { time: fmtDate(request.live_at) })
            : null,
        label: t('Note (optional)'),
        confirmLabel: t('Approve'),
        mailings,
        when: ui.whenField({
          keep: timed ? t('At its time: {time}', { time: fmtDate(request.live_at) }) : null,
          now: t('Now'),
        }),
      });
      if (body === null) return;
      decide(request, 'approve', body, (res) =>
        res.scheduled
          ? t('Approved: it goes live on {time}.', { time: fmtDate(res.live_at) })
          : res.preparing
            ? t('Approved. The release goes live once its image variants are made.')
            : res.rebased
              ? t('Approved: the changes are live, on top of what went live in the meantime.')
              : t('Approved: the release is live.'),
      );
    }

    // Another time for a request: a scheduled one goes live then (or now), a pending one once it is approved.
    async function reschedule(request) {
      const when = ui.whenField({
        at: future(request.live_at) ? request.live_at : null,
        now: request.state === 'scheduled' ? t('Now') : t('As soon as it is approved'),
      });
      const time = await ui.modal({
        title: t('Change the time'),
        content: [
          request.live_at
            ? h('p', {}, t('It is to go live on {time}.', { time: fmtDate(request.live_at) }))
            : h('p', {}, t('It has no time: it goes live as soon as it is approved.')),
          when.el,
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close(null) },
          {
            label: t('Save'),
            kind: 'primary',
            onClick: (close) => {
              const value = when.value();
              if (value) close(value);
            },
          },
        ],
      }).closed;
      if (!time) return;
      decide(request, 'reschedule', time, (res) =>
        res.live_at
          ? t('It goes live on {time}.', { time: fmtDate(res.live_at) })
          : res.preparing
            ? t('It goes live once its image variants are made.')
            : res.active
              ? t('It is live now.')
              : t('It goes live as soon as it is approved.'),
      );
    }

    async function publishNow(request) {
      const ok = await ui.confirmDialog({
        title: t('Make it live now?'),
        message: t('It goes live right away instead of on {time}.', { time: fmtDate(request.live_at) }),
        confirmLabel: t('Publish now'),
      });
      if (ok)
        decide(request, 'reschedule', { now: true }, (res) =>
          res.preparing ? t('It goes live once its image variants are made.') : t('It is live now.'),
        );
    }

    async function reject(request) {
      const note = await withNote({
        title: t('Reject the request'),
        message: t('The changes stay in the working tree; they can be submitted again.'),
        label: t('Why do you reject it?'),
        confirmLabel: t('Reject'),
        danger: true,
        required: true,
      });
      if (note !== null) decide(request, 'reject', { note }, () => t('Rejected.'));
    }

    async function withdraw(request) {
      const ok = await ui.confirmDialog({
        title: t('Withdraw the request?'),
        message:
          request.state === 'scheduled'
            ? t('It does not go live at its time. The changes stay in the working tree; you can publish them again.')
            : t('The changes stay in the working tree; you can submit them again.'),
        confirmLabel: t('Withdraw'),
      });
      if (ok) decide(request, 'withdraw', {}, () => t('Withdrawn.'));
    }

    async function confirmEmergency(request) {
      const note = await withNote({
        title: t('Confirm the emergency'),
        message: t('The release is live already. Confirming it approves it afterwards.'),
        label: t('Note (optional)'),
        confirmLabel: t('Confirm'),
      });
      if (note !== null)
        decide(request, 'confirm', { note }, (res) =>
          res.state === 'emergency'
            ? t('Confirmed for your part. It waits for further approvals: {waiting}.', { waiting: waitingFor(res) })
            : t('Confirmed.'),
        );
    }

    return { approve, confirmEmergency, publishNow, reject, reschedule, withdraw };
  }

  // The approvals a request needs where it needs several: each with who gave it, or that it waits.
  function requiredOf(request) {
    if (!request.required) return null;
    return h(
      'div',
      { 'data-info': 'required' },
      h('p', {}, t('It needs these approvals:')),
      h(
        'ul',
        {},
        request.required.map((requirement) => {
          const label = requirementLabel(request, requirement);
          const missing = requirement.count - requirement.by.length;
          return h(
            'li',
            { 'data-requirement': requirement.name },
            requirement.count > 1 ? t('{label} ({count} people)', { label, count: requirement.count }) : label,
            ': ',
            requirement.by.length ? t('approved by {users}', { users: approvedBy(request, requirement) }) : null,
            requirement.by.length && missing > 0 ? '; ' : null,
            missing > 0 ? h('span', { class: 'muted' }, tn(missing, 'one more needed', '{n} more needed')) : null,
            missing > 0 && requirement.due && !requirement.overdue
              ? h(
                  'span',
                  { class: 'muted', 'data-info': 'due' },
                  '; ',
                  t('due on {time}', { time: fmtDate(requirement.due) }),
                )
              : null,
            requirement.yours && missing > 0 ? [' ', h('span', { class: 'chip ok' }, t('yours'))] : null,
            missing > 0 && requirement.overdue
              ? [
                  ' ',
                  h(
                    'span',
                    { class: 'chip conflict', 'data-info': 'overdue' },
                    t('overdue since {time}', { time: fmtDate(requirement.due) }),
                  ),
                ]
              : null,
          );
        }),
      ),
    );
  }

  // Files folded away: the request names the first of them (named) and counts all (count).
  function fileList(named, count) {
    return h(
      'details',
      {},
      h('summary', {}, t('Show the files')),
      h(
        'ul',
        {},
        named.map((p) => h('li', {}, h('code', {}, p))),
      ),
      count > named.length ? h('p', {}, t('… and {n} more.', { n: count - named.length })) : null,
    );
  }

  // The files changed outside of Camus, folded away: the request names the first of them.
  function externalFiles(request) {
    const named = request.external_paths || [];
    return h(
      'details',
      {},
      h('summary', {}, t('Show the files')),
      h(
        'ul',
        {},
        named.map((p) => h('li', {}, h('code', {}, p))),
      ),
      request.external > named.length ? h('p', {}, t('… and {n} more.', { n: request.external - named.length })) : null,
    );
  }

  // When a waiting request goes live, if it has a time; and who approved it for that time.
  function timeOf(request) {
    if (!request.live_at) return null;
    const time = fmtDate(request.live_at);
    const decision = request.decision || {};
    return h(
      'p',
      { 'data-info': 'live-at' },
      request.state === 'scheduled'
        ? decision.action === 'approved'
          ? t('Approved by {user}; goes live on {time}.', { user: approversOf(request) || t('unknown'), time })
          : t('Goes live on {time}.', { time })
        : future(request.live_at)
          ? t('To go live on {time}, once approved.', { time })
          : t('Its time ({time}) has passed: approved now, it goes live right away.', { time }),
    );
  }

  // the buttons that change the time of a waiting request, or make a scheduled one live now
  function timeActions(request, after) {
    if (!request.may_reschedule) return [];
    const act = decisions(after);
    const out = [];
    if (request.state === 'scheduled')
      out.push(
        h(
          'button',
          { type: 'button', class: 'btn primary', 'data-act': 'now', onclick: () => act.publishNow(request) },
          t('Publish now'),
        ),
      );
    out.push(
      h(
        'button',
        { type: 'button', class: 'btn', 'data-act': 'reschedule', onclick: () => act.reschedule(request) },
        request.live_at ? t('Change the time …') : t('Set a time …'),
      ),
    );
    return out;
  }

  // What who looks may do with a waiting request, as buttons; why names why they may not approve (or confirm) it, and
  // after() shows the request anew once they decided.
  function actionsOf(request, why, after) {
    const act = decisions(after);
    const actions = [];
    if (request.state === 'scheduled') {
      actions.push(...timeActions(request, after));
      if (request.may_withdraw)
        actions.push(
          h(
            'button',
            { type: 'button', class: 'btn', 'data-act': 'withdraw', onclick: () => act.withdraw(request) },
            t('Withdraw'),
          ),
        );
    } else if (request.state === 'pending') {
      actions.push(
        h(
          'button',
          {
            type: 'button',
            class: 'btn primary',
            'data-act': 'approve',
            disabled: !request.may_approve,
            title: why,
            onclick: () => act.approve(request),
          },
          t('Approve'),
        ),
      );
      if (request.may_reject)
        actions.push(
          h(
            'button',
            { type: 'button', class: 'btn', 'data-act': 'reject', onclick: () => act.reject(request) },
            t('Reject …'),
          ),
        );
      actions.push(...timeActions(request, after));
      if (request.may_withdraw)
        actions.push(
          h(
            'button',
            { type: 'button', class: 'btn', 'data-act': 'withdraw', onclick: () => act.withdraw(request) },
            t('Withdraw'),
          ),
        );
    } else {
      actions.push(
        h(
          'button',
          {
            type: 'button',
            class: 'btn primary',
            'data-act': 'confirm',
            disabled: !request.may_approve,
            title: why,
            onclick: () => act.confirmEmergency(request),
          },
          t('Confirm …'),
        ),
      );
    }
    return actions;
  }

  // who made the request, how, and when
  function metaOf(request) {
    const values = { user: request.by || t('unknown'), time: fmtDate(request.at) };
    if (request.state === 'emergency') return t('Published in an emergency by {user} · {time}', values);
    // scheduled where no approval is required: nobody decided anything about it
    if (request.state === 'scheduled' && !request.decision) return t('Scheduled by {user} · {time}', values);
    return t('Submitted by {user} · {time}', values);
  }

  // Why who looks may not decide about a request now (see refusal); a scheduled one waits for nothing but its time,
  // unless it is stale.
  const whyNot = (request) =>
    request.state === 'scheduled' ? (request.stale ? refusal(request) : null) : refusal(request);
  // why (see whyNot) as a line, where the request is not stale (that says why on its own).
  const whyLine = (request, why) =>
    why && !request.stale ? h('p', { class: 'muted', 'data-info': 'refusal' }, why) : null;

  // The review of a request (see view-review.js), at the change of path where one is given.
  const reviewHref = (id, path) =>
    '#/approvals/' + encodeURIComponent(id) + (path ? '?path=' + encodeURIComponent(path) : '');

  // What the card and the review of a request say about it besides its changes: where it comes from, its time, the
  // approvals it needs, who wrote it, and what to know before deciding about it.
  function detailsOf(request) {
    return [
      request.workspace
        ? h(
            'p',
            { class: 'muted', 'data-info': 'workspace' },
            request.reviewed
              ? t('From the workspace “{workspace}”: its reviewers decide.', {
                  workspace: request.workspace_title || request.workspace,
                })
              : t('From the workspace “{workspace}”', { workspace: request.workspace_title || request.workspace }),
          )
        : null,
      timeOf(request),
      request.reason ? h('p', {}, t('Reason: {reason}', { reason: request.reason })) : null,
      requiredOf(request),
      h(
        'p',
        { 'data-info': 'authors' },
        request.authors.length
          ? t('Changes by: {users}', { users: request.authors.join(', ') })
          : t('Nobody in Camus wrote these changes.'),
      ),
      request.external
        ? h(
            'div',
            { class: 'banner warn', 'data-info': 'external' },
            tn(
              request.external,
              '{n} changed file was changed outside of Camus (for example with Git); nobody can tell who wrote it.',
              '{n} changed files were changed outside of Camus (for example with Git); nobody can tell who wrote them.',
            ),
            externalFiles(request),
          )
        : null,
      request.diverged_count
        ? h(
            'div',
            { class: 'banner warn', 'data-info': 'diverged' },
            tn(
              request.diverged_count,
              'Since it was submitted, {n} file of this request was changed again or taken back in the working tree. What is approved is the state that was submitted.',
              'Since it was submitted, {n} files of this request were changed again or taken back in the working tree. What is approved is the state that was submitted.',
            ),
            fileList(request.diverged || [], request.diverged_count),
          )
        : null,
      h(
        'p',
        { class: 'muted small' },
        request.paths && request.paths.length
          ? t('Partial publish: {paths}', { paths: request.paths.join(', ') })
          : t('Everything in the working tree'),
        request.unseen
          ? [' ', tn(request.unseen, 'and {n} path you do not see', 'and {n} paths you do not see')]
          : null,
      ),
      request.stale
        ? h(
            'div',
            { class: 'banner error', 'data-info': 'stale' },
            request.state === 'scheduled' || request.live_at
              ? t(
                  'Meanwhile another release with changes to the same paths went live. This request can no longer go live at its time: withdraw it, and schedule the changes again.',
                )
              : t(
                  'Meanwhile another release with changes to the same paths went live. This request can no longer go live; submit the changes again.',
                ),
          )
        : null,
    ];
  }

  async function approvalsView(root) {
    const content = h('div', {});
    const prepared = () => draw();
    document.addEventListener('camus-prepared', prepared);
    root.append(
      h(
        'div',
        { class: 'page-head' },
        h('h1', {}, t('Approvals')),
        h('button', { type: 'button', class: 'btn', onclick: () => draw() }, t('Reload')),
      ),
      C.preparations.banner(),
      content,
    );

    // The changes of the release of a request, loaded when they are unfolded. Each leads to the review of the request,
    // at that change.
    function changesOf(request) {
      const list = h('div', {}, h('p', { class: 'muted' }, t('Loading …')));
      let loaded = false;
      const details = h(
        'details',
        {
          ontoggle: async () => {
            if (loaded || !details.open) return;
            loaded = true;
            try {
              const diff = await api.releaseChanges(request.id, { limit: 200 });
              put(
                clear(list),
                h('p', {}, countChips(diff.total, diff.unseen)),
                h(
                  'ul',
                  { class: 'changes' },
                  diff.changes.map((c) =>
                    changeRow(
                      // a file changed again or taken back since: the row says so
                      (request.diverged || []).includes(c.path)
                        ? { ...c, pending: request.id, pending_changed: true }
                        : c,
                      { href: (change) => reviewHref(request.id, change.path) },
                    ),
                  ),
                ),
                diff.truncated ? h('p', { class: 'muted' }, t('… more changes not listed.')) : null,
                access.changes(diff.access),
              );
            } catch (e) {
              clear(list);
              ui.reportError(e, t('Loading the changes'));
            }
          },
        },
        h('summary', {}, t('Show the changes')),
        list,
      );
      return details;
    }

    function requestCard(request) {
      const why = whyNot(request);
      return h(
        'section',
        { class: 'card', 'data-request': request.id },
        h('header', { class: 'card-head' }, h('h3', {}, request.message || t('(no note)')), stateChip(request)),
        h(
          'div',
          { class: 'group-body' },
          h('p', { class: 'muted' }, metaOf(request)),
          ...detailsOf(request),
          changesOf(request),
          whyLine(request, why),
        ),
        h(
          'footer',
          {},
          h(
            'a',
            {
              class: 'btn',
              href: reviewHref(request.id),
              'data-act': 'review',
              title: t('Look at each change, then decide'),
            },
            t('Review'),
          ),
          actionsOf(request, why, draw),
        ),
      );
    }

    function decidedTable(decided) {
      return h(
        'table',
        { class: 'table approvals' },
        h(
          'thead',
          {},
          h(
            'tr',
            {},
            [t('Time'), t('Note'), t('Submitted by'), t('State'), t('Decided by'), t('Comment')].map((label) =>
              h('th', {}, label),
            ),
          ),
        ),
        h(
          'tbody',
          {},
          decided.map((request) => {
            const decision = request.decision || {};
            // a missed time says why, in the words of the server
            const note = request.state === 'missed' ? C.serverMessage(decision.note || '') : decision.note;
            return h(
              'tr',
              { 'data-request': request.id },
              h('td', {}, fmtDate(request.went_live || decision.at || request.at)),
              h('td', {}, h('a', { href: reviewHref(request.id) }, request.message || t('(no note)'))),
              h('td', {}, request.by || ''),
              h('td', {}, stateChip(request)),
              h('td', {}, request.state === 'missed' ? '' : approversOf(request)),
              h('td', {}, notesOf(request, note || request.reason || '')),
            );
          }),
        ),
      );
    }

    async function draw() {
      clear(content).append(h('p', { class: 'muted' }, t('Loading …')));
      let list;
      try {
        list = await api.approvals();
      } catch (e) {
        clear(content);
        ui.reportError(e, t('Loading the approvals'));
        return;
      }
      C.preparations.shown(list.open.filter((r) => r.preparing || r.approving).map((r) => r.id));
      clear(content).append(
        h(
          'p',
          { class: 'muted' },
          list.required
            ? t('A release goes live once someone approves it who neither submitted it nor wrote any of its changes.')
            : t(
                'Publishing needs no approval here: publishers publish directly. Editors submit their changes for a publisher to approve.',
              ),
          list.reviewed
            ? [
                ' ',
                t(
                  'What a workspace with reviewers changes goes live once one of them approves it, who neither submitted it nor wrote any of it.',
                ),
              ]
            : null,
          list.rules
            ? [
                ' ',
                t(
                  'Some changes need several approvals, by people with certain roles: a request says which, and goes live with the last.',
                ),
              ]
            : null,
        ),
      );
      if (!list.open.length) {
        content.append(h('div', { class: 'empty' }, h('p', {}, t('✓ Nothing waits for an approval'))));
      } else {
        content.append(h('h2', {}, t('Waiting')));
        for (const request of list.open) content.append(requestCard(request));
      }
      if (list.decided.length) content.append(h('h2', {}, t('Decided')), decidedTable(list.decided));
    }
    draw();
    return () => document.removeEventListener('camus-prepared', prepared);
  }

  C.views.approvals = approvalsView;
  C.approvals = { actionsOf, detailsOf, metaOf, reviewHref, stateChip, whyLine, whyNot };
})();
