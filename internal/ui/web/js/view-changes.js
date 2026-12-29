// Changes: what differs between the working tree (the workspace the user works in) and the live state, and what should
// be published?
(function () {
  'use strict';
  const C = window.Camus;
  const {
    access,
    api,
    changeName,
    changeRow,
    clear,
    countChips,
    encPath,
    fmtDate,
    h,
    icon,
    noteOf,
    siteLabel,
    state,
    t,
    tf,
    tn,
    ui,
    workspace,
  } = C;
  C.views = C.views || {};

  // What a group of changes is called: the site by its title, the library, a theme, an extension or a language pack by
  // its kind and name (the dashboard names its groups so, too).
  function scopeLabel(group) {
    if (group.scope.startsWith('site:'))
      return t('Site “{name}”', {
        name: siteLabel(state.sites.find((s) => s.name === group.label) || { name: group.label }),
      });
    if (group.scope === 'library') return t('Library (used by every site)');
    if (group.scope.startsWith('theme:')) return t('Theme “{name}”', { name: group.label });
    if (group.scope.startsWith('extension:')) return t('Extension “{name}”', { name: group.label });
    if (group.scope.startsWith('language:')) return t('Language pack “{code}”', { code: group.label });
    return t('Other');
  }
  C.scopeLabel = scopeLabel;

  // Who may do what. A publisher publishes directly, and so does a manager of the workspace they work in (where it has
  // no reviewers, approval.publish), unless an approval is required: then everybody submits the changes for approval
  // (see view-approvals.js), and an emergency role may still publish at once, with a reason. An editor submits for
  // approval in any case.
  const me = () => state.me || {};
  const approvalRequired = () => !!(me().approval && me().approval.required);
  const canPublish = () => !!(me().approval && me().approval.publish) && !approvalRequired();
  const canSubmit = () => !!(me().editor || me().publisher || me().admin);
  const canAct = () => canPublish() || canSubmit();
  const mayEmergency = () => !!(me().approval && me().approval.emergency);
  // the yes to the e-mails of a newsletter is asked of whoever makes them go live (see C.mailingsBanner): whoever only
  // submits a request leaves it to the one who approves it
  const asksYes = (direct) => direct || mayEmergency();
  // Whether the user publishes a group: who publishes its site (see GET /sites, publishes), outside every site a
  // publisher; inside a workspace, whoever publishes it publishes all of it. Who does not, submits it for approval.
  const publishesGroup = (group) => {
    if (me().workspaces && me().workspaces.current) return true;
    const name = group.scope.startsWith('site:') ? group.scope.slice('site:'.length) : null;
    const known = name !== null && state.sites.find((s) => s.name === name);
    return known ? !!known.publishes : !!(me().publisher || me().admin);
  };
  const noRight = t('You need the role “publisher” for this.');
  // where the workspace the user works in has reviewers, one of them approves what is submitted from it
  const reviewedNote = (direct) =>
    !direct && me().approval && me().approval.reviewed
      ? h('p', { class: 'muted', 'data-info': 'reviewed' }, t('One of the reviewers of this workspace approves it.'))
      : null;

  // The sites a publish goes to whose languages Camus has no pack for (see packsOfPublish): worth knowing, it keeps
  // nobody from publishing.
  function packsBanner(missing) {
    if (!(missing || []).length) return null;
    return h(
      'div',
      { class: 'banner', 'data-info': 'packs' },
      missing.map((entry) =>
        h(
          'p',
          {},
          t(
            'Camus has no language pack for {languages}: visitors of {site} see the texts of Camus there in English (search, forms, accounts, dates).',
            {
              languages: entry.languages.map(C.i18n.languageName).join(', '),
              site: C.siteLabel(state.sites.find((s) => s.name === entry.site)) || entry.site,
            },
          ),
        ),
      ),
    );
  }

  // What the check of accessibility finds in the content of the pages a publish adds or changes (see
  // accessibility_api.go): each page with its count, its findings unfolded on demand, and a link to its editor, which
  // closes the dialog (onLeave).
  function accessibilityBanner(pages, onLeave) {
    if (!(pages || []).length) return null;
    return h(
      'div',
      { class: 'banner warn', 'data-info': 'accessibility' },
      h(
        'p',
        {},
        tn(
          pages.length,
          'The check of accessibility finds barriers in one of these pages:',
          'The check of accessibility finds barriers in {n} of these pages:',
        ),
      ),
      h(
        'ul',
        { class: 'a11y-pages' },
        pages.map((page) =>
          h(
            'li',
            { 'data-path': page.path },
            h(
              'details',
              {},
              h(
                'summary',
                {},
                h('a', { href: '#/edit' + encPath(page.path), onclick: () => onLeave() }, page.path),
                ' ',
                h('span', { class: 'muted' }, C.accessibility.summary(page.errors, page.warnings)),
              ),
              C.accessibility.list((page.findings || []).filter((finding) => !finding.theme)),
            ),
          ),
        ),
      ),
    );
  }

  // What the checks of the plugins found in the pages a publish adds or changes that does not keep it from going live
  // (see publish/pluginchecks.go), with links to the editors of the pages, which close the dialog (onLeave).
  function checksBanner(findings, onLeave) {
    if (!(findings || []).length) return null;
    return h(
      'div',
      { class: 'banner warn', 'data-info': 'plugin-checks' },
      h('p', {}, t('The checks of the plugins point this out:')),
      ui.checkFindings(findings, onLeave),
    );
  }

  // The dry run of the flow: what the server says would change. Null where the flow ends with it: the selection is live
  // as it is, or on its way (nothing says so, if given), or the check refused it (a dialog says why).
  async function dryRun(selection, direct, nothing) {
    const body = { ...selection, dry_run: true };
    try {
      return direct ? await api.publish(body) : await api.submitApproval(body);
    } catch (e) {
      if (!(e instanceof api.ApiError)) throw e;
      if (nothing && /^nothing to publish/.test(e.raw)) nothing(e);
      else
        ui.errorDialog(
          direct ? t('Publishing is not possible like this') : t('Submitting is not possible like this'),
          e,
        );
      return null;
    }
  }

  // The flow: dry run → summary with a message and a time → publish, schedule, or submit for approval.
  // direct: the user publishes the selection (else they submit it for approval). nothing(error), if given, is told
  // where there is nothing to publish, which is an error of the selection otherwise.
  async function publishFlow(selection, direct, { nothing } = {}) {
    const dry = await dryRun(selection, direct, nothing);
    if (!dry) return false;
    const diff = dry.diff;
    // The waiting requests the chosen changes meet. A change waits in one request at a time: a request (a submission,
    // or a schedule) replaces those that hold some of the chosen changes already, and takes their changes along; but
    // only one's own (an administrator's: any). A request whose time lies ahead holds its changes until then: what is
    // published leaves them out (diff.held), unless a request replaces it, which has to be chosen.
    const met = dry.replaces || [];
    const replaces = met.filter((r) => !r.holds);
    const blocked = replaces.filter((r) => !r.may_replace);
    const held = diff.held || [];
    const mayTakeHeld = held.every((x) => met.some((r) => r.id === x.id && r.may_replace));
    const requestName = (r) => ({ message: r.message || t('(no note)'), user: r.by || t('unknown') });
    // the note starts as what the changes are (see noteOf): the editor keeps it, writes another, or has the AI service
    // write one
    const msg = h('input', {
      type: 'text',
      value: noteOf(diff.changes, diff.truncated),
      placeholder: t('A short note, e.g. “New post about the fair”'),
      'aria-label': t('Message for the release'),
    });
    const activate = h('input', { type: 'checkbox', checked: true });
    const when = ui.whenField({ now: direct ? t('Now') : t('As soon as it is approved'), onChange: () => update() });
    // what is made is a request (submitted, or scheduled), which replaces what it meets, not a release
    const asRequest = () => !direct || when.timed();
    const takeHeld = h('input', { type: 'checkbox', 'data-act': 'take-held' });
    const shown = diff.changes.slice(0, 30);
    // publishing the live state anew (see republish): the content stays, the release is made anew
    const unchanged = !diff.total.added && !diff.total.modified && !diff.total.deleted;
    const replacing = blocked.length
      ? h(
          'div',
          { class: 'banner error', 'data-info': 'blocked' },
          blocked.map((request) =>
            h(
              'p',
              {},
              request.unseen
                ? t(
                    'A request you do not see waits for approval and holds some of these changes; it has to be decided first.',
                  )
                : t(
                    '“{message}” by {user} waits for approval and holds some of these changes; it has to be decided first.',
                    requestName(request),
                  ),
            ),
          ),
        )
      : replaces.length
        ? h(
            'div',
            { class: 'banner', 'data-info': 'replaces' },
            replaces.map((request) =>
              h(
                'p',
                {},
                request.unseen
                  ? t('This replaces a waiting request you do not see; its changes come along, as they are now.')
                  : t(
                      'This replaces the waiting request “{message}” by {user}; its changes come along, as they are now.',
                      requestName(request),
                    ),
              ),
            ),
          )
        : null;
    const takeRow = h(
      'label',
      { class: 'check' },
      takeHeld,
      ' ',
      t('Take them along: this replaces those requests, with their changes as they are now'),
    );
    // a request the user does not see (unseen) is named by its time alone
    const heldLine = (request) => {
      const values = { ...requestName(request), time: fmtDate(request.live_at) };
      if (request.unseen)
        return request.state === 'scheduled'
          ? tn(
              request.changes,
              'A request you do not see goes live on {time}; {n} of these changes waits for it and stays out until then.',
              'A request you do not see goes live on {time}; {n} of these changes wait for it and stay out until then.',
              values,
            )
          : tn(
              request.changes,
              'A request you do not see is to go live on {time}, once approved; {n} of these changes waits for it and stays out until then.',
              'A request you do not see is to go live on {time}, once approved; {n} of these changes wait for it and stay out until then.',
              values,
            );
      return request.state === 'scheduled'
        ? tn(
            request.changes,
            '“{message}” by {user} goes live on {time}; {n} of these changes waits for it and stays out until then.',
            '“{message}” by {user} goes live on {time}; {n} of these changes wait for it and stay out until then.',
            values,
          )
        : tn(
            request.changes,
            '“{message}” by {user} is to go live on {time}, once approved; {n} of these changes waits for it and stays out until then.',
            '“{message}” by {user} is to go live on {time}, once approved; {n} of these changes wait for it and stay out until then.',
            values,
          );
    };
    const heldBanner = held.length
      ? h(
          'div',
          { class: 'banner', 'data-info': 'held' },
          held.map((request) => h('p', {}, heldLine(request))),
          mayTakeHeld ? takeRow : null,
          h('p', { class: 'muted small' }, t('Under “Approvals” its time can be changed, or it can go live now.')),
        )
      : null;
    const mailings = C.mailingsBanner(dry.mailings, () => update(), asksYes(direct));
    const packs = packsBanner(dry.missing_packs);
    const barriers = accessibilityBanner(dry.accessibility, () => dlg.close(false));
    const hints = checksBanner(diff.checks, () => dlg.close(false));
    const activateRow = direct ? h('label', { class: 'check' }, activate, ' ', t('Make it live right away')) : null;
    const info = h('p', { class: 'muted', 'data-info': 'when-info' });
    const content = [
      unchanged
        ? h(
            'p',
            { 'data-info': 'unchanged' },
            t(
              'The check was successful. Nothing in the content changes: the release is made anew, with what this version of Camus makes of it, such as the image variants.',
            ),
          )
        : h('p', {}, t('The check was successful. This would change:'), ' ', countChips(diff.total, diff.unseen)),
      unchanged ? null : h('ul', { class: 'changes compact' }, shown.map(changeRow)),
      diff.changes.length > shown.length || diff.truncated
        ? h('p', { class: 'muted' }, t('… and more changes.'))
        : null,
      access.changes(diff.access),
      reviewedNote(direct),
      replacing,
      heldBanner,
      packs,
      barriers,
      hints,
      mailings.el,
      h('label', { class: 'stack' }, t('Note (appears in the release history)'), msg),
      noteButton(diff.changes, selection, msg),
      when.el,
      activateRow,
      info,
    ];
    // the body of a request: its time ("" for none), and what it replaces
    const requestBody = (at) => ({
      ...selection,
      message: msg.value.trim(),
      live_at: at || undefined,
      replace: replaces.length > 0,
      replace_held: mayTakeHeld && held.length > 0 && takeHeld.checked && asRequest(),
    });
    // the time chosen: "" for none, null where it is missing or past
    const chosenTime = () => {
      const value = when.value();
      return value && (value.live_at || '');
    };
    const submit = async (close) => {
      const at = chosenTime();
      if (at === null) return;
      try {
        const res = await api.submitApproval(requestBody(at));
        if (res.preparing) C.preparations.watch(res.id);
        ui.toast(
          at
            ? t('Submitted for approval, to go live on {time}. Someone else approves it under “Approvals”.', {
                time: fmtDate(at),
              })
            : res.preparing
              ? t(
                  'Submitted for approval. Its release is being prepared; then someone else approves it under “Approvals”.',
                )
              : t('Submitted for approval. Someone else approves it under “Approvals”.'),
          'success',
        );
        close(true);
      } catch (e) {
        close(false);
        ui.reportRefusal(e, t('Submit for approval'));
      }
    };
    const publish = async (close) => {
      try {
        const res = await api.publish({ ...selection, message: msg.value.trim(), activate: activate.checked });
        if (res.preparing) {
          ui.toast(
            activate.checked
              ? t('The release is being prepared: it goes live once its image variants are made.')
              : t('The release is being prepared.'),
          );
          C.preparations.watch(res.id);
        } else
          ui.toast(
            activate.checked ? t('Published: the release is live.') : t('Release created (not live yet).'),
            'success',
          );
        close(true);
      } catch (e) {
        close(false);
        ui.reportError(e, t('Publish'));
      }
    };
    const schedule = async (close) => {
      const at = chosenTime();
      if (at === null) return;
      try {
        const res = await api.publish(requestBody(at));
        if (res.preparing) C.preparations.watch(res.id);
        ui.toast(t('Scheduled: it goes live on {time}.', { time: fmtDate(res.live_at || at) }), 'success');
        close(true);
      } catch (e) {
        close(false);
        ui.reportRefusal(e, t('Schedule'));
      }
    };
    const emergency = async (close) => {
      if (await emergencyFlow(selection, msg.value.trim())) close(true);
    };
    const actions = () => {
      const list = [{ label: t('Cancel'), onClick: (close) => close(false) }];
      const timed = when.timed();
      const unsent = !mailings.agreed();
      if (direct) {
        list.push({ label: t('Submit for approval instead'), disabled: blocked.length > 0, onClick: submit });
        list.push(
          timed
            ? { label: t('Schedule'), kind: 'primary', disabled: blocked.length > 0 || unsent, onClick: schedule }
            : { label: t('Publish'), kind: 'primary', disabled: unsent, onClick: publish },
        );
      } else {
        if (mayEmergency() && !timed)
          list.push({ label: t('Emergency: publish now …'), kind: 'danger', disabled: unsent, onClick: emergency });
        list.push({
          label: replaces.length ? t('Submit anew') : t('Submit for approval'),
          kind: 'primary',
          disabled: blocked.length > 0,
          onClick: submit,
        });
      }
      return list;
    };
    const dlg = ui.modal({
      title: direct ? t('Publish') : t('Submit for approval'),
      wide: true,
      content,
      actions: actions(),
    });
    // what the dialog shows follows the time: a request replaces what it meets; a release has no time
    function update() {
      const timed = when.timed();
      if (replacing) replacing.hidden = !asRequest();
      takeRow.hidden = !asRequest();
      if (activateRow) activateRow.hidden = timed;
      info.textContent = direct
        ? timed
          ? t('It goes live at that time by itself. Until then, what it changes stays out of other publishes.')
          : ''
        : timed
          ? t(
              'It goes live at that time once someone approved it who neither submitted it nor wrote any of its changes; approved later, it goes live then.',
            )
          : t('It goes live once someone approves it who neither submitted it nor wrote any of its changes.');
      info.hidden = !info.textContent;
      dlg.setActions(actions());
    }
    update();
    msg.focus();
    msg.select();
    const sent = await dlg.closed;
    // what is live is no change any more; what is still being prepared counts until it is live (see preparations.js)
    if (sent && C.updateBadge) C.updateBadge();
    return sent;
  }

  // The button that has the AI service write the note of a release from what it changes (see ai_note.go): where
  // every site among the changes uses it for writing; the note it writes replaces the one in the field, which the
  // editor can still change. A theme or an extension alone, which belongs to no site, has none.
  function noteButton(changes, selection, msg) {
    const sites = new Set(changes.filter((c) => (c.scope || '').startsWith('site:')).map((c) => c.scope.slice(5)));
    const usable = [...sites].every((name) =>
      C.ai.can(
        state.sites.find((s) => s.name === name),
        'write',
      ),
    );
    if (!sites.size || !usable) return null;
    const suggest = async () => {
      const body = {
        sites: selection.sites,
        paths: selection.paths,
        with_files: selection.with_files,
        lang: C.i18n.lang,
      };
      const out = await C.ai.run(t('Writing with the AI service'), (signal) => api.aiReleaseNote(body, signal));
      if (!out) return;
      msg.value = out.text;
      msg.focus();
    };
    return h(
      'p',
      { class: 'ai-offer' },
      h(
        'button',
        {
          type: 'button',
          class: 'btn small',
          'data-act': 'suggest-note',
          title: t('The AI service writes the note from what changes; check it before you publish'),
          onclick: suggest,
        },
        icon('ai'),
        t('Write the note with the AI service'),
      ),
    );
  }

  // An emergency: the selection goes live at once, without an approval; the reason is recorded, and somebody else
  // confirms it afterwards. True when it went live.
  async function emergencyFlow(selection, message) {
    const reason = h('textarea', { rows: 3 });
    const done = await ui.modal({
      title: t('Publish in an emergency'),
      content: [
        h(
          'p',
          {},
          t(
            'The release goes live right away, without an approval. The reason is recorded, and someone else confirms it afterwards under “Approvals”.',
          ),
        ),
        h('label', { class: 'stack' }, t('Why does it have to go live without an approval?'), reason),
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(false) },
        {
          label: t('Publish now'),
          kind: 'danger',
          onClick: async (close) => {
            if (!reason.value.trim()) {
              ui.toast(t('Say why it has to go live now.'), 'error');
              reason.focus();
              return;
            }
            try {
              await api.publish({ ...selection, message, emergency: reason.value.trim() });
              ui.toast(
                t('Published in an emergency: the release is live. Someone else confirms it under “Approvals”.'),
                'success',
              );
              close(true);
            } catch (e) {
              close(false);
              ui.reportRefusal(e, t('Publish in an emergency'));
            }
          },
        },
      ],
    }).closed;
    return done === true;
  }

  // A card per group (a site, a theme, an extension, the rest) of the changes in data. Its button publishes the group
  // alone; the box in its title chooses it for publishing several groups together (onPick). A theme and an extension
  // that need each other have to go together: every publish is checked with everything else as it is live.
  function groupCard(group, data, { reload, onPick }) {
    const parts = group.parts || [];
    const rows = data.changes.filter((c) => c.scope === group.scope);
    const choice = chooser(group, parts, rows);
    const label = scopeLabel(group);
    // Everything of the group is being published (its release is being prepared), or waits for approval as it was
    // submitted, or the one or the other: there is nothing to publish (or submit) anew.
    const goes = !!group.going_live && group.going_live === countOf(group);
    const waits = !!group.waiting && group.waiting + (group.going_live || 0) === countOf(group);
    const direct = canPublish() && publishesGroup(group);
    const pick = h('input', {
      type: 'checkbox',
      disabled: !canAct() || goes || (waits && !direct),
      'aria-label': t('Choose {group} for publishing together', { group: label }),
      onchange: onPick,
    });
    // what the group publishes: all of it, or what is ticked in it (null when nothing is)
    const selection = choice ? choice.selection : () => group.publish;
    const list = changesOf(rows, data, reload, choice);
    if (choice) choice.list = list;
    const body = h('div', { class: 'group-body' }, choice ? choice.intro : null, list);
    const head = h(
      'header',
      { class: 'card-head' },
      h('h3', {}, h('label', { class: 'check group-pick' }, pick, ' ', label)),
      h('span', {}, countChips(group), ' ', goingChip(group), ' ', waitingChip(group)),
    );
    const btn = goes
      ? h('p', { class: 'muted', 'data-info': 'published' }, t('Published: it goes live once its release is prepared.'))
      : waits && !direct
        ? h('a', { class: 'btn', href: '#/approvals', 'data-act': 'to-approvals' }, t('To the request'))
        : publishButton(!!choice, selection, reload, direct);
    const card = h('section', { class: 'card', 'data-scope': group.scope }, head, body, h('footer', {}, btn));
    return { card, pick, selection, label, group };
  }

  const countOf = (counts) => counts.added + counts.modified + counts.deleted;

  // What of a group or a part waits for approval, or for its time: all of it as it was submitted (or scheduled), or
  // some of it (a part changed since, or was not submitted).
  function waitingChip(counts) {
    if (!counts.pending || !counts.pending.length) return null;
    if (counts.waiting !== countOf(counts))
      return h('span', { class: 'chip', 'data-info': 'partly' }, t('partly submitted'));
    return counts.scheduled === counts.waiting
      ? h('span', { class: 'chip draft', 'data-info': 'waits' }, t('scheduled'))
      : h('span', { class: 'chip draft', 'data-info': 'waits' }, t('waits for approval'));
  }

  // What of a group or a part a release being prepared takes live as it is: all of it, or some of it (a part changed
  // since, or was not published).
  function goingChip(counts) {
    if (!counts.going_live) return null;
    return counts.going_live === countOf(counts)
      ? h('span', { class: 'chip draft', 'data-info': 'going-live' }, t('being published'))
      : h('span', { class: 'chip', 'data-info': 'partly-going-live' }, t('partly being published'));
  }

  // A part of a group as an editor knows it: the navigation, the settings and the not-found page of a site by what
  // they are, a page or a folder by its title (that of the page of the folder), else by its name.
  function partName(group, part) {
    const name = part.path.split('/').pop();
    if (group.scope.startsWith('site:')) {
      if (/^_navigation\.ya?ml$/.test(name)) return t('Navigation');
      if (/^_site\.ya?ml$/.test(name)) return t('Site settings');
      if (name === '_404.yaml') return t('Not-found page');
    }
    return part.title || name;
  }
  // Where a part lies in its site, beside a title that does not say it ("news" beside "News" says nothing new).
  function partWhere(group, part) {
    const site = group.scope.startsWith('site:') && state.sites.find((s) => 'site:' + s.name === group.scope);
    const where =
      site && site.root && part.path.startsWith(site.root + '/') ? part.path.slice(site.root.length + 1) : '';
    const name = partName(group, part);
    if (!where || where.toLowerCase() === name.toLowerCase()) return null;
    return h('small', { class: 'muted' }, ' ', where);
  }

  // What of a group is chosen for publishing: its parts (the first level below the root of the site), each with a box,
  // and every change on its own, with a box in the list of the changes. The box of a part stands for its changes:
  // ticking it ticks them all, and a change ticked or not ticks the part, or leaves it half ticked. A part that waits
  // for approval as it is, or is being published, starts unticked, with its changes: it was submitted or published
  // already. "Select all" and "Deselect all" tick or untick everything (the latter opens the list, to choose single
  // changes from it). Null where there is nothing to choose: a theme or an extension (one piece), a single change.
  function chooser(group, parts, rows) {
    if (!parts.length || (parts.length === 1 && rows.length < 2)) return null;
    // a box named as the editor knows what it chooses, its path for the tests
    const box = (checked, label, chosen) =>
      h('input', { type: 'checkbox', checked, 'aria-label': label, 'data-path': chosen });
    const items = parts.map((part) => {
      const done = (part.waiting || 0) + (part.going_live || 0);
      const on = !(done && done === countOf(part));
      return {
        part,
        box: parts.length > 1 ? box(on, partName(group, part), part.path) : null,
        changes: rows
          .filter((c) => c.path === part.path || c.path.startsWith(part.path + '/'))
          .map((c) => ({ change: c, box: box(on, changeName(c), c.path) })),
      };
    });
    const boxes = new Map(items.flatMap((it) => it.changes.map((x) => [x.change, x.box])));
    const changeBoxes = [...boxes.values()];
    // how many of the changes in the list are ticked, beside the button that unfolds it (nothing while all are)
    const note = h('span', { class: 'chosen-note' });
    const update = () => {
      const n = changeBoxes.filter((b) => b.checked).length;
      note.textContent =
        n < changeBoxes.length ? ' · ' + t('{n} of {total} chosen', { n, total: changeBoxes.length }) : '';
    };
    // a part follows its changes (one whose changes the shortened list leaves out keeps its own box)
    const follow = (it) => {
      if (!it.box || !it.changes.length) return;
      const n = it.changes.filter((x) => x.box.checked).length;
      it.box.checked = n === it.changes.length;
      it.box.indeterminate = n > 0 && n < it.changes.length;
    };
    for (const it of items) {
      if (it.box)
        it.box.addEventListener('change', () => {
          it.box.indeterminate = false;
          for (const x of it.changes) x.box.checked = it.box.checked;
          update();
        });
      for (const x of it.changes)
        x.box.addEventListener('change', () => {
          follow(it);
          update();
        });
    }
    const choice = {
      list: null, // the folded list of the changes (groupCard sets it)
      note,
      boxOf: (c) => boxes.get(c) || null,
      setAll(on) {
        for (const it of items) {
          if (it.box) {
            it.box.checked = on;
            it.box.indeterminate = false;
          }
          for (const x of it.changes) x.box.checked = on;
        }
        if (!on && choice.list) choice.list.open = true;
        update();
      },
      // All of it as the group proposes it, or the paths of the parts ticked whole and of the changes ticked in the
      // others; null when nothing is ticked.
      selection() {
        const whole = (it) =>
          it.box ? it.box.checked && !it.box.indeterminate : it.changes.every((x) => x.box.checked);
        if (items.every(whole)) return group.publish;
        const paths = items.flatMap((it) =>
          whole(it) ? [it.part.path] : it.changes.filter((x) => x.box.checked).map((x) => x.change.path),
        );
        return paths.length ? { paths } : null;
      },
    };
    choice.intro = [
      h(
        'div',
        { class: 'choose-line' },
        h(
          'p',
          { class: 'muted' },
          parts.length > 1
            ? t('Choose the parts to publish now, or single changes in the list below:')
            : t('Choose the changes to publish now in the list below:'),
        ),
        h(
          'span',
          { class: 'choose-all' },
          h('button', { type: 'button', class: 'btn small text', onclick: () => choice.setAll(true) }, t('Select all')),
          h(
            'button',
            { type: 'button', class: 'btn small text', onclick: () => choice.setAll(false) },
            t('Deselect all'),
          ),
        ),
      ),
      parts.length > 1
        ? h(
            'ul',
            { class: 'parts' },
            items.map((it) =>
              h(
                'li',
                {},
                h(
                  'label',
                  { class: 'check' },
                  it.box,
                  ' ',
                  h('span', {}, partName(group, it.part)),
                  partWhere(group, it.part),
                  ' ',
                  countChips(it.part),
                  ' ',
                  goingChip(it.part),
                  ' ',
                  waitingChip(it.part),
                ),
              ),
            ),
          )
        : null,
    ];
    update();
    return choice;
  }

  // The changes of a group, folded away; each can be undone from the live state (data.base), and chosen for publishing
  // where the group can be divided (choice, see chooser).
  function changesOf(rows, data, reload, choice) {
    return h(
      'details',
      {},
      h('summary', {}, tn(rows.length, 'Show {n} change', 'Show {n} changes'), choice ? choice.note : null),
      h(
        'ul',
        { class: 'changes' },
        rows.map((c) =>
          changeRow(c, { restoreFrom: data.base, onDone: reload, history: true, box: choice && choice.boxOf(c) }),
        ),
      ),
      data.truncated ? h('p', { class: 'muted' }, t('The list is shortened; the numbers above are complete.')) : null,
    );
  }

  // The button that checks and publishes what selection() chooses (of several parts, or the whole group).
  function publishButton(ofParts, selection, reload, direct) {
    const publish = async () => {
      const chosen = selection();
      if (!chosen) {
        ui.toast(t('Choose at least one change.'), 'error');
        return;
      }
      if (await publishFlow(chosen, direct)) reload();
    };
    return h(
      'button',
      {
        type: 'button',
        class: 'btn primary',
        disabled: !canAct(),
        title: canAct() ? null : noRight,
        onclick: publish,
      },
      direct
        ? ofParts
          ? t('Check & publish selection')
          : t('Check & publish')
        : ofParts
          ? t('Check & submit selection')
          : t('Check & submit'),
    );
  }

  // Publishing the live state anew, without changes. After an update of Camus that is sometimes worth it: the new
  // release takes along what the new version makes of the same content, such as image variants it makes differently, or
  // at all (see publish/variants.go).
  function republish(reload) {
    return h(
      'div',
      { 'data-info': 'republish' },
      h(
        'p',
        { class: 'muted' },
        t(
          'After an update of Camus it is sometimes worth publishing the live state anew: the new release takes along what the new version makes of it, such as the image variants. The content stays as it is.',
        ),
      ),
      h(
        'button',
        {
          type: 'button',
          class: 'btn',
          onclick: async () => {
            if (await publishFlow({}, canPublish())) reload();
          },
        },
        canPublish() ? t('Publish anew …') : t('Submit anew for approval …'),
      ),
    );
  }

  // One publish for several groups: their sites and paths together.
  function together(cards) {
    const out = { sites: [], paths: [] };
    for (const c of cards) {
      const selection = c.selection();
      if (!selection) {
        ui.toast(t('Choose at least one change in “{group}”.', { group: c.label }), 'error');
        return null;
      }
      out.sites.push(...(selection.sites || []));
      out.paths.push(...(selection.paths || []));
    }
    if (!out.sites.length) delete out.sites;
    if (!out.paths.length) delete out.paths;
    return out;
  }

  // The requests that wait for an approval, and those that wait only for their time (scheduled: nobody has to decide
  // about them any more), each as a line that leads to them. Nothing while there are none.
  async function waitingInfo() {
    let list;
    try {
      list = await api.approvals({ limit: 1 });
    } catch {
      return null;
    }
    const timed = list.open.filter((request) => request.state === 'scheduled').length;
    const undecided = list.open.length - timed;
    if (!timed && !undecided) return null;
    const line = (words) => h('div', {}, h('a', { href: '#/approvals' }, words));
    return h(
      'div',
      { class: 'banner', 'data-info': 'approvals' },
      undecided ? line(tn(undecided, '{n} request waits for an approval', '{n} requests wait for an approval')) : null,
      timed ? line(tn(timed, '{n} request waits for its time', '{n} requests wait for their time')) : null,
    );
  }

  // What the media of the sites with changes lack (see media_api.go): images shown without a description, files whose
  // rights expired or end within 30 days, with a link to them in the media. Nothing while they lack nothing.
  async function mediaInfo(groups) {
    const names = groups
      .filter((g) => g.scope.startsWith('site:') || g.scope === 'library')
      .map((g) => (g.scope === 'library' ? C.LIBRARY : g.scope.slice('site:'.length)));
    const answers = await Promise.all(
      names.map((name) =>
        api.mediaNotices(name).then(
          (notices) => [name, notices],
          () => null, // the overview works without them
        ),
      ),
    );
    const lines = answers
      .filter((x) => x && (x[1].undescribed || x[1].expired || x[1].expiring))
      .map(([name, notices]) => {
        const parts = [];
        if (notices.undescribed)
          parts.push(tn(notices.undescribed, '{n} image without a description', '{n} images without a description'));
        if (notices.expired) parts.push(tn(notices.expired, '{n} file expired', '{n} files expired'));
        if (notices.expiring)
          parts.push(tn(notices.expiring, '{n} file expires within 30 days', '{n} files expire within 30 days'));
        return h(
          'p',
          { 'data-site': name },
          name === C.LIBRARY ? t('Media of the library:') : t('Media of “{site}”:', { site: name }),
          ' ',
          parts.join(' · '),
          ' · ',
          h('a', { href: '#/media/' + encodeURIComponent(name) + '?show=attention' }, t('Show them')),
        );
      });
    return lines.length ? h('div', { class: 'banner warn', 'data-info': 'media-notices' }, lines) : null;
  }

  async function liveInfo() {
    try {
      const [relsRaw, actsRaw] = await Promise.all([api.releases(), api.activations()]);
      const rels = relsRaw || [];
      const acts = actsRaw || [];
      const last = acts[acts.length - 1];
      if (!last) return h('p', { class: 'live-info muted' }, t('Nothing is live yet.'));
      const rel = rels.find((r) => r.id === last.release_id);
      return h(
        'p',
        { class: 'live-info' },
        h('span', { class: 'dot' }),
        ' ',
        tf('Live: {release}', { release: h('code', {}, last.release_id) }),
        ' · ',
        fmtDate(last.at),
        ' · ',
        last.by || t('unknown'),
        rel && rel.message ? ' · ' + t('“{message}”', { message: rel.message }) : '',
      );
    } catch {
      return null;
    }
  }

  // Why nothing of the changes (their counts, total) is left to publish, or to submit: everything is being published
  // already, or waits for approval; null while something is left.
  function nothingLeft(total) {
    const all = countOf(total);
    const goingLive = total.going_live || 0;
    if (goingLive + (canPublish() ? 0 : total.waiting || 0) !== all) return null;
    if (goingLive === all) return t('Everything is being published already.');
    return goingLive
      ? t('Everything is being published or waits for approval already.')
      : t('Everything waits for approval already.');
  }

  // In a workspace: the changes are its own, against the live state it stands on; publishing takes them live, and the
  // working tree follows wherever it held what was live.
  function workspaceInfo() {
    const current = workspace();
    if (!current) return null;
    return h(
      'p',
      { class: 'banner', 'data-info': 'workspace' },
      tf('You work in the workspace {workspace}: these are its changes against the live state. {more}', {
        workspace: h('strong', {}, current.title),
        more: h('a', { href: '#/workspaces' }, t('Conflicts and discarding')),
      }),
    );
  }

  // "Only mine": the changes the user wrote, to choose from and publish together (see C.ownChoice), instead of the
  // groups of all changes; or a line that says there are none.
  function ownCard(data, reload) {
    const choice = C.ownChoice(data.changes, me().user);
    if (!choice.count)
      return h(
        'div',
        { class: 'empty', 'data-info': 'no-own' },
        h('p', {}, t('You have no changes that are not published yet.')),
        h('p', { class: 'muted' }, h('a', { href: '#/changes' }, t('Show all changes'))),
      );
    // the user publishes them where they publish every site they lie in, else they submit them
    const direct = () => canPublish() && choice.scopes().every((scope) => publishesGroup({ scope }));
    const button = h(
      'button',
      {
        type: 'button',
        class: 'btn primary',
        'data-act': 'publish-own',
        disabled: !canAct(),
        title: canAct() ? null : noRight,
        onclick: async () => {
          const selection = choice.selection();
          if (!selection) {
            ui.toast(t('Choose at least one change.'), 'error');
            return;
          }
          if (await publishFlow(selection, direct())) reload();
        },
      },
      canPublish() ? t('Check & publish selection') : t('Check & submit selection'),
    );
    return h(
      'section',
      { class: 'card', 'data-scope': 'own' },
      h(
        'header',
        { class: 'card-head' },
        h('h3', {}, t('My changes')),
        h('span', { class: 'chip' }, tn(choice.count, '{n} change', '{n} changes')),
      ),
      h(
        'div',
        { class: 'group-body' },
        h(
          'p',
          { class: 'muted' },
          t(
            'What you changed and is not live yet. A change in which others worked as well starts unticked: publishing it takes their work live too. The images and files the pages show go along.',
          ),
        ),
        choice.el,
        data.truncated ? h('p', { class: 'muted' }, t('The list is shortened; the numbers above are complete.')) : null,
      ),
      h('footer', {}, button),
    );
  }

  // The switch between all changes and the user's own (mine=1 in the address of the view).
  function mineSwitch(mine) {
    const box = h('input', {
      type: 'checkbox',
      checked: mine,
      'data-act': 'only-mine',
      onchange: () => (location.hash = box.checked ? '#/changes?mine=1' : '#/changes'),
    });
    return h('label', { class: 'check only-mine' }, box, ' ', t('Only mine'));
  }

  // The two things Changes shows: what is not published yet, and the calendar of what happens at a time (see
  // calendar.js); the address of the view says which (show=calendar).
  function showSwitch(show) {
    const segment = (id, href, label) =>
      h('a', { class: 'segment', href, 'data-show': id, 'aria-current': show === id ? 'page' : null }, label);
    return h(
      'div',
      { class: 'segmented changes-show', role: 'group', 'aria-label': t('Show') },
      segment('changes', '#/changes', t('Not published yet')),
      segment('calendar', '#/changes?show=calendar', t('Calendar')),
    );
  }

  async function changesView(root, params = {}) {
    if (params.show === 'calendar') {
      const calendar = h('div', { 'data-calendar': '' });
      root.append(h('div', { class: 'page-head' }, h('h1', {}, t('Changes'))), showSwitch('calendar'), calendar);
      C.calendar.view(calendar, params);
      return undefined;
    }
    const content = h('div', {});
    const reload = (rescan) => draw(rescan);
    const prepared = () => reload(false);
    document.addEventListener('camus-prepared', prepared);
    root.append(
      h(
        'div',
        { class: 'page-head' },
        h('h1', {}, t('Changes')),
        h(
          'div',
          { class: 'row' },
          h('button', { type: 'button', class: 'btn', onclick: () => reload(false) }, t('Reload')),
          h(
            'button',
            {
              type: 'button',
              class: 'btn',
              title: t('Read every file again (only needed when timestamps were kept)'),
              onclick: () => reload(true),
            },
            t('Rescan everything'),
          ),
        ),
      ),
      h('div', { class: 'row wrap changes-switches' }, showSwitch('changes'), mineSwitch(!!params.mine)),
      C.preparations.banner(),
      content,
    );

    // as many changes as the server gives (5000): the list is cut in the order of the paths, so the groups at its end
    // would show none of theirs, as on the first publish of the shipped sites, which are more than 1000 files; the
    // fields that changed in each page, which the rows name; who wrote them only where the user's own are asked for,
    // which reads the journal
    const request = (rescan) => ({
      limit: 5000,
      rescan: rescan ? 'true' : '',
      authors: params.mine ? 'true' : '',
      fields: 'true',
    });

    async function draw(rescan) {
      clear(content).append(h('p', { class: 'muted' }, t('Loading …')));
      let data;
      try {
        data = await api.changes(request(rescan));
      } catch (e) {
        clear(content);
        ui.reportError(e, t('Loading the changes'));
        return;
      }
      C.preparations.shown(data.changes.map((change) => change.preparing));
      const [info, waiting, media] = await Promise.all([liveInfo(), waitingInfo(), mediaInfo(data.groups)]);
      clear(content);
      if (info) content.append(info);
      const inside = workspaceInfo();
      if (inside) content.append(inside);
      if (waiting) content.append(waiting);
      if (media) content.append(media);
      const total = data.total.added + data.total.modified + data.total.deleted;
      if (!total) {
        content.append(
          h(
            'div',
            { class: 'empty' },
            h('p', {}, t('✓ No changes')),
            h(
              'p',
              { class: 'muted' },
              workspace() ? t('The workspace matches the live state.') : t('The working tree matches the live state.'),
            ),
            data.base && canAct() ? republish(() => reload(false)) : null,
          ),
        );
        return;
      }
      if (params.mine) {
        content.append(ownCard(data, () => reload(false)));
        return;
      }
      const cards = [];
      const settled = nothingLeft(data.total);
      const picked = () => cards.filter((c) => c.pick.checked);
      const pickedDirect = () => canPublish() && picked().every((c) => publishesGroup(c.group));
      const publishPicked = h('button', {
        type: 'button',
        class: 'btn primary',
        hidden: true,
        onclick: async () => {
          const selection = together(picked());
          if (selection && (await publishFlow(selection, pickedDirect()))) reload(false);
        },
      });
      // while groups are chosen, the bar with their button stays in view
      const summary = h(
        'div',
        { class: 'summary' },
        h('strong', {}, tn(total, '{n} change', '{n} changes')),
        countChips(data.total, data.unseen),
        publishPicked,
        h(
          'button',
          {
            type: 'button',
            class: 'btn',
            disabled: !canAct() || !!settled,
            title: settled || (canAct() ? null : noRight),
            onclick: async () => {
              if (await publishFlow({}, canPublish())) reload(false);
            },
          },
          canPublish() ? t('Publish everything …') : t('Submit everything for approval …'),
        ),
      );
      const onPick = () => {
        const n = picked().length;
        publishPicked.hidden = !n;
        summary.classList.toggle('picking', n > 0);
        publishPicked.textContent = pickedDirect()
          ? tn(n, 'Check & publish the chosen group …', 'Check & publish {n} groups together …')
          : tn(n, 'Check & submit the chosen group …', 'Check & submit {n} groups together …');
      };
      content.append(summary);
      const accessChanges = access.changes(data.access); // what others may see once it is live
      if (accessChanges) content.append(accessChanges);
      if (data.groups.length > 1 && canAct()) {
        content.append(
          h(
            'p',
            { class: 'muted pick-hint' },
            t(
              'To publish several groups together, tick them in their titles: e.g. a theme and an extension that need each other.',
            ),
          ),
        );
      }
      for (const g of data.groups) {
        const c = groupCard(g, data, { reload: () => reload(false), onPick });
        cards.push(c);
        content.append(c.card);
      }
    }
    draw(false);
    return () => document.removeEventListener('camus-prepared', prepared);
  }

  C.views.changes = changesView;
  // what the editor publishes with (publish-page.js): the flow of a publish, and who may do what where
  C.publishing = { flow: publishFlow, canAct, canPublish, publishesScope: (scope) => publishesGroup({ scope }) };
})();
