// The comments of the visitors below the pages of a site (see internal/visitor/comments.go), for whoever moderates a
// site that takes them (its publishers, and the role moderator): those that wait, the oldest first, those that show,
// those refused and those visitors reported, the newest first, each with its page, its writer (the name, and the
// confirmed address or that of the account), its text, what the AI service found and the reports. A comment that
// waits is approved or refused (as spam or against the rules), any is deleted, one that shows is answered as the site,
// and its writer goes on the block list of the site, whose comments are refused at once. A decision ends the reports
// of a comment. What is decided shows on the live site within a minute.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, currentSite, fmtDate, h, put, siteByName, t, tn, ui } = C;
  C.views = C.views || {};

  const STATES = () => [
    ['waiting', t('Waiting')],
    ['shown', t('Shown')],
    ['refused', t('Refused')],
    ['reported', t('Reported')],
  ];

  // What the AI service found, and why visitors reported a comment.
  const VERDICTS = () => ({
    fits: t('The AI service finds it fitting'),
    rules: t('The AI service finds it against the house rules'),
    spam: t('The AI service takes it for spam'),
    failed: t('The AI service gave no answer'),
  });
  const REASONS = () => ({
    spam: t('Spam or advertising'),
    rules: t('Against the house rules'),
    unlawful: t('Unlawful'),
  });
  // who decided about a comment: a person, the AI service (visitor.CheckDecider), a plugin (visitor.PluginDecider) or
  // the import of a site (visitor.ImportDecider)
  const decider = (name) => {
    if (name === 'ai:check') return t('the AI service');
    if (name === 'import') return t('the import of the site');
    if (name.startsWith('plugin:')) return t('the plugin {name}', { name: name.slice('plugin:'.length) });
    return name;
  };

  // What the AI service and the plugins of the site found about a comment, where they checked it.
  function checked(comment) {
    const lines = [];
    if (comment.check) {
      const verdict = comment.check.verdict;
      lines.push(
        h(
          'p',
          { class: 'small', 'data-check': verdict },
          h('strong', {}, VERDICTS()[verdict] || verdict),
          comment.check.why ? ': ' + comment.check.why : '',
        ),
      );
    }
    for (const verdict of comment.verdicts || []) {
      const name = verdict.plugin;
      lines.push(
        h(
          'p',
          { class: 'small', 'data-verdict': verdict.verdict, 'data-plugin': name },
          h(
            'strong',
            {},
            verdict.verdict === 'spam'
              ? t('The plugin {name} takes it for spam', { name })
              : t('The plugin {name} finds nothing wrong', { name }),
          ),
          verdict.why ? ': ' + verdict.why : '',
        ),
      );
    }
    return lines;
  }

  // The reports of the visitors about a comment that nobody decided about yet: why, and their words.
  function reported(comment) {
    const reports = comment.reports || [];
    if (!reports.length) return null;
    const title =
      comment.state === 'waiting'
        ? tn(
            reports.length,
            'Reported by {n} visitor: it waits until you decide',
            'Reported by {n} visitors: it waits until you decide',
          )
        : tn(reports.length, 'Reported by {n} visitor', 'Reported by {n} visitors');
    return h(
      'div',
      { class: 'small', 'data-reports': reports.length },
      h('strong', {}, title),
      h(
        'ul',
        {},
        reports.map((report) =>
          h(
            'li',
            {},
            REASONS()[report.reason] || report.reason,
            report.text ? ': ' + report.text : '',
            h('span', { class: 'muted' }, ' · ' + fmtDate(report.at)),
          ),
        ),
      ),
    );
  }

  async function commentsView(root, params) {
    // the site asked for, else the current one, else the first that takes comments and that the user moderates
    const here = currentSite();
    const takes = (s) => s && s.moderates && s.comments;
    const site = siteByName(params.site) || (takes(here) ? here : C.state.sites.find(takes) || here);
    if (!takes(site)) {
      root.append(
        h('h1', {}, t('Comments')),
        h(
          'div',
          { class: 'empty' },
          h(
            'p',
            {},
            t('No site you moderate takes comments of its visitors. A site takes them under Sites, Comments.'),
          ),
        ),
      );
      return;
    }
    let show = STATES().some(([state]) => state === params.show) ? params.show : 'waiting';
    const segments = STATES().map(([state, label]) =>
      h(
        'button',
        {
          type: 'button',
          class: 'segment',
          'data-show': state,
          onclick: () => {
            show = state;
            draw();
          },
        },
        label,
      ),
    );
    const list = h('div', { class: 'comments-list' });
    const blocked = h('section', { class: 'comments-blocked' });
    const checkNote = h('p', { class: 'muted small', hidden: true });
    put(
      root,
      h(
        'div',
        { class: 'page-head' },
        h('h1', {}, t('Comments on “{site}”', { site: site.name })),
        h('button', { type: 'button', class: 'btn', onclick: () => draw() }, t('Reload')),
      ),
      h(
        'p',
        { class: 'muted' },
        t(
          'What visitors write below the pages of the site. What you decide shows on the live site within a minute; nobody changes the words of a comment.',
        ),
      ),
      checkNote,
      h(
        'div',
        { class: 'row wrap' },
        h('div', { class: 'segmented', role: 'group', 'aria-label': t('Show') }, segments),
      ),
      list,
      blocked,
    );

    async function draw() {
      for (const b of segments) b.setAttribute('aria-pressed', String(b.dataset.show === show));
      let answer;
      try {
        answer = await api.comments(site.name, show);
      } catch (e) {
        ui.reportError(e, t('Loading the comments'));
        return;
      }
      const comments = show === 'waiting' ? answer.comments.slice().reverse() : answer.comments;
      checkNote.textContent = answer.check
        ? answer.check === 'decide'
          ? t(
              'The AI service checks every new comment: it refuses spam, shows what fits and takes back what breaks the rules. Look at what it decided.',
            )
          : t('The AI service checks every new comment: it refuses spam; you decide about the rest.')
        : '';
      checkNote.hidden = !answer.check;
      put(
        clear(list),
        comments.length
          ? comments.map(card)
          : h(
              'div',
              { class: 'empty' },
              h(
                'p',
                {},
                {
                  waiting: t('No comment waits.'),
                  shown: t('No comment shows.'),
                  refused: t('No comment was refused in the last 30 days.'),
                  reported: t('No comment is reported.'),
                }[show],
              ),
            ),
      );
      drawBlocked();
    }

    // card is a comment with what can be done with it.
    function card(comment) {
      const writer = comment.site
        ? t('{name} (editorial team)', { name: comment.name })
        : comment.deleted
          ? t('Deleted')
          : comment.name;
      const state = {
        waiting: t('Waiting'),
        shown: t('Shown'),
        refused: comment.reason === 'spam' ? t('Refused as spam') : t('Refused: against the rules'),
      }[comment.state];
      const decided = comment.decided_by && !comment.site;
      return h(
        'article',
        { class: 'card', 'data-comment': comment.id },
        h(
          'div',
          { class: 'card-head' },
          h(
            'div',
            {},
            h('strong', {}, writer),
            comment.address ? h('span', { class: 'muted small' }, ' · ' + comment.address) : null,
            h(
              'div',
              { class: 'muted small' },
              t('On “{page}” ({path}), {date}', {
                page: comment.page_title || comment.page,
                path: comment.page,
                date: fmtDate(comment.at),
              }),
              comment.parent ? ' · ' + t('a reply') : '',
            ),
          ),
          h('span', { class: 'chip' }, state),
        ),
        h('p', { style: { whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' } }, comment.text || t('Deleted')),
        checked(comment),
        reported(comment),
        decided
          ? h(
              'p',
              { class: 'muted small' },
              t('Decided by {name} on {date}', {
                name: decider(comment.decided_by),
                date: fmtDate(comment.decided_at),
              }),
            )
          : null,
        h('footer', {}, actions(comment)),
      );
    }

    // actions are the buttons of what can be done with a comment: approve one that does not show (keep one that shows
    // and was reported, which ends its reports), refuse, reply to one that shows, block its writer, delete.
    function actions(comment) {
      const buttons = [];
      const button = (label, act, onclick, kind) =>
        h('button', { type: 'button', class: ['btn small', kind], 'data-act': act, onclick }, label);
      const open = !comment.deleted;
      if (comment.state !== 'shown' && open) {
        buttons.push(button(t('Approve'), 'approve', () => decide(comment, 'shown', ''), 'primary'));
      } else if ((comment.reports || []).length && open) {
        buttons.push(button(t('Keep it'), 'keep', () => decide(comment, 'shown', ''), 'primary'));
      }
      if (comment.state !== 'refused' && !comment.site && open) {
        buttons.push(
          button(t('Refuse as spam'), 'spam', () => decide(comment, 'refused', 'spam')),
          button(t('Refuse: against the rules'), 'rules', () => decide(comment, 'refused', 'rules')),
        );
      }
      if (comment.state === 'shown' && open && !comment.site) {
        buttons.push(button(t('Reply'), 'reply', () => replyDialog(comment)));
      }
      if (comment.writer && !comment.site) {
        buttons.push(button(t('Block the writer'), 'block', () => block(comment)));
      }
      buttons.push(button(t('Delete'), 'delete', () => remove(comment), 'danger-text'));
      return buttons;
    }

    async function decide(comment, state, reason) {
      try {
        await api.moderateComment(site.name, comment.id, { page: comment.page, state, reason });
      } catch (e) {
        ui.reportError(e, t('Deciding about the comment'));
        return;
      }
      const done = state !== 'shown' ? t('Refused.') : comment.state === 'shown' ? t('Kept.') : t('Approved.');
      ui.toast(done, 'success');
      if (C.updateBadge) C.updateBadge();
      draw();
    }

    async function remove(comment) {
      const confirmed = await ui.confirmDialog({
        title: t('Delete comment'),
        message: t('The comment of {name} is deleted; that cannot be undone. Replies below it stay.', {
          name: comment.name || t('Deleted'),
        }),
        confirmLabel: t('Delete'),
        danger: true,
      });
      if (!confirmed) return;
      try {
        await api.deleteVisitorComment(site.name, comment.id, comment.page);
      } catch (e) {
        ui.reportError(e, t('Deleting the comment'));
        return;
      }
      ui.toast(t('Deleted.'), 'success');
      draw();
    }

    function replyDialog(comment) {
      const text = h('textarea', { id: 'comment-reply', rows: 5, maxlength: 5000, required: true });
      ui.modal({
        title: t('Reply to {name}', { name: comment.name }),
        wide: true,
        content: [
          h('blockquote', { style: { whiteSpace: 'pre-wrap' } }, comment.text),
          h(
            'div',
            { class: 'field' },
            h('label', { for: 'comment-reply' }, t('Your reply')),
            text,
            h(
              'p',
              { class: 'muted small' },
              t('It shows at once below the comment, under your name and marked as the editorial team.'),
            ),
          ),
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close() },
          {
            label: t('Reply'),
            kind: 'primary',
            onClick: async (close) => {
              if (!text.value.trim()) {
                text.focus();
                return;
              }
              try {
                await api.replyToComment(site.name, comment.id, { page: comment.page, text: text.value });
              } catch (e) {
                ui.reportError(e, t('Replying to the comment'));
                return;
              }
              ui.toast(t('Replied.'), 'success');
              close();
              draw();
            },
          },
        ],
      });
      text.focus();
    }

    async function block(comment) {
      const confirmed = await ui.confirmDialog({
        title: t('Block the writer'),
        message: t(
          'Every new comment of {name} ({address}) is refused at once, without a word to them. Their comments so far stay as they are.',
          { name: comment.name, address: comment.address || comment.writer },
        ),
        confirmLabel: t('Block the writer'),
        danger: true,
      });
      if (!confirmed) return;
      try {
        const current = (await api.blockedWriters(site.name)).writers;
        await api.setBlockedWriters(
          site.name,
          current.concat([
            { writer: comment.writer, name: comment.name + (comment.address ? ' · ' + comment.address : '') },
          ]),
        );
      } catch (e) {
        ui.reportError(e, t('Blocking the writer'));
        return;
      }
      ui.toast(t('Blocked.'), 'success');
      drawBlocked();
    }

    async function drawBlocked() {
      let writers;
      try {
        writers = (await api.blockedWriters(site.name)).writers;
      } catch (e) {
        ui.reportError(e, t('Loading the block list'));
        return;
      }
      put(
        clear(blocked),
        h('h2', {}, t('Block list')),
        h(
          'p',
          { class: 'muted small' },
          t('The comments of these writers are refused at once. Block a writer from one of their comments.'),
        ),
        writers.length
          ? h(
              'table',
              { class: 'table' },
              h(
                'thead',
                {},
                h(
                  'tr',
                  {},
                  [t('Writer'), t('Blocked'), ''].map((label) => h('th', {}, label)),
                ),
              ),
              h(
                'tbody',
                {},
                writers.map((writer) =>
                  h(
                    'tr',
                    { 'data-writer': writer.writer },
                    h('td', {}, writer.name || writer.writer),
                    h(
                      'td',
                      { class: 'muted small' },
                      t('{date} by {name}', { date: fmtDate(writer.at), name: writer.by }),
                    ),
                    h(
                      'td',
                      { class: 'actions' },
                      h(
                        'button',
                        {
                          type: 'button',
                          class: 'btn small',
                          'data-act': 'unblock',
                          onclick: () => unblock(writers, writer),
                        },
                        t('Unblock'),
                      ),
                    ),
                  ),
                ),
              ),
            )
          : h('p', { class: 'muted' }, t('Nobody is blocked.')),
      );
    }

    async function unblock(writers, writer) {
      try {
        await api.setBlockedWriters(
          site.name,
          writers.filter((other) => other.writer !== writer.writer),
        );
      } catch (e) {
        ui.reportError(e, t('Unblocking the writer'));
        return;
      }
      ui.toast(t('Unblocked.'), 'success');
      drawBlocked();
    }

    draw();
  }

  C.views.comments = commentsView;
})();
