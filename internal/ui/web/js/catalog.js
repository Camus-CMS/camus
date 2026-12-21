// The catalog (see docs/CATALOG.md), a tab of the extensions: what the catalogs of the configuration offer, as cards
// with their pictures, a search and filters; the details of a package with its pictures, versions and changes, and
// where each was built; installing, updating and removing; the review of a version by the AI service. For
// administrators (GET /catalog);
// the pictures come through the editorial server (GET /catalog/image), so that the browser asks no catalog itself.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, fmtDay, fmtDate, h, i18n, icon, t, tn, ui } = C;

  const titleOf = (pkg) => i18n.themeText(pkg.translations, pkg.title || pkg.name);
  const kindOf = (pkg) => ({ theme: t('Theme'), language: t('Language pack') })[pkg.kind] || t('Extension');
  const imageURL = (source, address) => api.catalogImageURL(source.address, address);
  const folderOf = (pkg) => (({ theme: '/themes/', language: '/languages/' })[pkg.kind] || '/extensions/') + pkg.name;

  // withdrawnStates are the chips of a version installed that its catalog withdrew, or switched off.
  function withdrawnStates(installed) {
    const switchedOff = installed.switched_off;
    if (switchedOff && switchedOff.on)
      return [
        ['deleted', t('Withdrawn: {reason}', { reason: switchedOff.reason })],
        ['modified', t('Switched on again against its catalog')],
      ];
    if (switchedOff) return [['deleted', t('Switched off: {reason}', { reason: switchedOff.reason })]];
    if (installed.withdrawn) return [['deleted', t('Withdrawn: {reason}', { reason: installed.withdrawn })]];
    return [];
  }

  // states are what a package of the source is here: [kind of chip, text] for each.
  function states(source, pkg) {
    const out = [];
    const installed = pkg.installed;
    if (installed) {
      const origin = installed.origin;
      out.push(['ok', t('Installed {version}', { version: installed.version || '?' })]);
      if (installed.update) out.push(['draft', t('Update to {version}', { version: installed.update })]);
      out.push(...withdrawnStates(installed));
      const version = pkg.versions.find((v) => v.version === installed.version);
      if (version && version.suits === false) out.push(['deleted', t('Does not suit this Camus')]);
      if (origin && origin.changed && origin.changed.length) out.push(['modified', t('Changed locally')]);
      if (!origin) out.push(['', t('Installed by hand')]);
      else if (origin.catalog && origin.catalog !== source.catalog)
        out.push(['', t('From the catalog {catalog}', { catalog: origin.catalog })]);
    } else if (!pkg.newest && !pkg.next) {
      out.push(['deleted', t('No version suits this Camus')]);
    }
    // a newer version that waits for the minimum age of the catalog
    if (pkg.next && !(installed && installed.version === pkg.next.version))
      out.push(['', t('{version} from {date}', { version: pkg.next.version, date: fmtDay(pkg.next.available) })]);
    return out;
  }

  const chips = (list) =>
    list.length
      ? h(
          'div',
          { class: 'catalog-states' },
          list.map(([kind, text]) => h('span', { class: ['chip', kind] }, text)),
        )
      : null;

  // migratedText says how many pages and drafts an update brought into the shape of its version (see migrate.go); ""
  // where it changed none.
  function migratedText(answer) {
    const migrated = answer.migrated;
    if (!migrated) return '';
    const pages = tn(migrated.pages, '{n} page', '{n} pages');
    if (!migrated.drafts) return t('{pages} migrated into its shape.', { pages });
    return t('{pages} and {drafts} migrated into its shape.', {
      pages,
      drafts: tn(migrated.drafts, '{n} draft', '{n} drafts'),
    });
  }

  // install installs the version of the package ("" for the newest), and asks first where the server does (409). It
  // names the ZIP shown by its hash, so that the consent is to that package alone. True when the view is to be drawn
  // anew: the package was installed, or the catalog now offers another one than the view showed.
  async function install(source, pkg, version, button) {
    const chosen = version || pkg.newest || '';
    const shown = pkg.versions.find((v) => v.version === chosen);
    const body = { source: source.address, name: pkg.name, version: chosen, sha256: shown ? shown.sha256 : '' };
    const send = async (confirm) => {
      try {
        return await ui.busy(button, () => api.installPackage({ ...body, confirm }));
      } catch (e) {
        if (!confirm && e.status === 409 && e.data.code === 'confirm') return e;
        ui.reportError(e, t('Installing “{title}”', { title: titleOf(pkg) }));
        return e.status === 409 && e.data.code === 'changed' ? 'changed' : null;
      }
    };
    let answer = await send(false);
    if (answer instanceof Error) {
      const ok = await ui.confirmDialog({
        title: t('Install “{title}” anyway?', { title: titleOf(pkg) }),
        message: answer.data.installed ? t('It replaces what is installed now:') : t('Before it is installed:'),
        content: h(
          'ul',
          { class: 'catalog-reasons' },
          (answer.data.reasons || []).map((reason) => h('li', {}, C.serverMessage(reason))),
        ),
        confirmLabel: t('Install'),
      });
      answer = ok ? await send(true) : null;
    }
    if (answer === 'changed') return true; // the view shows what the catalog offers now
    if (!answer) return false;
    if (answer.unchanged) {
      ui.toast(t('“{title}” {version} is installed already.', { title: titleOf(pkg), version: answer.version }));
      return false;
    }
    const installed = t('“{title}” {version} is installed. It goes live with the next publish.', {
      title: answer.title || titleOf(pkg),
      version: answer.version,
    });
    ui.toast([installed, migratedText(answer)].filter(Boolean).join(' '), 'success');
    if (C.updateBadge) C.updateBadge(); // an update installed is no news any more
    return true;
  }

  // remove removes the extension or theme from the working tree, after asking; true when it was removed.
  async function remove(pkg) {
    const ok = await ui.confirmDialog({
      title: t('Remove “{title}”?', { title: titleOf(pkg) }),
      message: t('The folder {folder} leaves the working tree. That goes live with the next publish.', {
        folder: folderOf(pkg),
      }),
      confirmLabel: t('Remove'),
      danger: true,
    });
    if (!ok) return false;
    try {
      const remove = { theme: api.removeTheme, language: api.removeLanguage }[pkg.kind] || api.removeExtension;
      await remove(pkg.name);
    } catch (e) {
      ui.reportError(e, t('Removing “{title}”', { title: titleOf(pkg) }));
      return false;
    }
    ui.toast(t('“{title}” is removed. That goes live with the next publish.', { title: titleOf(pkg) }), 'success');
    if (C.updateBadge) C.updateBadge();
    return true;
  }

  // installButton installs the newest version of the card: an update where an older one is installed.
  function installButton(source, pkg, changed) {
    const installed = pkg.installed;
    const label = !installed
      ? t('Install')
      : installed.update
        ? t('Update')
        : installed.version === pkg.newest
          ? t('Installed')
          : t('Install {version}', { version: pkg.newest || '' });
    const button = h(
      'button',
      {
        type: 'button',
        class: ['btn', 'small', (!installed || installed.update) && 'primary'],
        disabled: !pkg.newest || (installed && !installed.update && installed.version === pkg.newest),
        'data-install': pkg.name,
        onclick: async () => {
          if (await install(source, pkg, '', button)) changed();
        },
      },
      label,
    );
    return button;
  }

  function card(source, pkg, open, changed) {
    const title = titleOf(pkg);
    const picture = (pkg.pictures || [])[0];
    return h(
      'article',
      { class: 'catalog-card', 'data-package': pkg.name },
      h(
        'button',
        {
          type: 'button',
          class: ['catalog-picture', !picture && 'empty'],
          'aria-label': t('Details of “{title}”', { title }),
          onclick: () => open(source, pkg),
        },
        picture
          ? h('img', { src: imageURL(source, picture), alt: '', loading: 'lazy' })
          : pkg.icon
            ? h('img', { class: 'catalog-icon-large', src: imageURL(source, pkg.icon), alt: '', loading: 'lazy' })
            : icon('extension'),
      ),
      h(
        'div',
        { class: 'catalog-card-body' },
        h(
          'div',
          { class: 'catalog-title' },
          pkg.icon && picture ? h('img', { class: 'catalog-icon', src: imageURL(source, pkg.icon), alt: '' }) : null,
          h('h3', {}, h('button', { type: 'button', class: 'catalog-open', onclick: () => open(source, pkg) }, title)),
          h('span', { class: 'chip' }, kindOf(pkg)),
        ),
        pkg.author ? h('div', { class: 'muted small' }, t('by {author}', { author: pkg.author })) : null,
        pkg.description
          ? h('p', { class: 'catalog-description' }, i18n.themeText(pkg.translations, pkg.description))
          : null,
        chips(states(source, pkg)),
        h(
          'footer',
          { class: 'catalog-card-foot' },
          h('span', { class: 'muted small' }, pkg.newest ? t('Version {version}', { version: pkg.newest }) : ''),
          installButton(source, pkg, changed),
        ),
      ),
    );
  }

  // gallery is the pictures of the package: the first large, the others to choose below it.
  function gallery(source, pkg) {
    const pictures = pkg.pictures || [];
    if (!pictures.length) return null;
    const shot = h('img', { class: 'catalog-shot', src: imageURL(source, pictures[0]), alt: '' });
    const thumbs = h(
      'div',
      { class: 'catalog-thumbs' },
      pictures.map((picture, i) =>
        h(
          'button',
          {
            type: 'button',
            class: ['catalog-thumb', i === 0 && 'active'],
            'aria-label': t('Picture {n}', { n: i + 1 }),
            onclick: (e) => {
              shot.src = imageURL(source, picture);
              for (const b of thumbs.children) b.classList.toggle('active', b === e.currentTarget);
            },
          },
          h('img', { src: imageURL(source, picture), alt: '', loading: 'lazy' }),
        ),
      ),
    );
    return h('div', { class: 'catalog-gallery' }, shot, pictures.length > 1 ? thumbs : null);
  }

  // facts are what the package says of itself, and the catalog it comes from.
  function facts(source, pkg) {
    const link = (address, text) =>
      /^https?:\/\//i.test(address || '') ? h('a', { href: address, target: '_blank', rel: 'noopener' }, text) : null;
    const tags = pkg.tags || [];
    const rows = [
      [t('Name'), h('code', {}, pkg.name)],
      [t('Kind'), kindOf(pkg)],
      [t('Author'), pkg.author],
      [t('License'), pkg.license],
      [t('Homepage'), link(pkg.homepage, pkg.homepage)],
      [t('In the catalog'), link(pkg.page, t('Page of the package'))],
      [
        t('Tags'),
        tags.length
          ? h(
              'span',
              { class: 'row wrap' },
              tags.map((tag) => h('span', { class: 'chip tag' }, tag)),
            )
          : null,
      ],
      [
        t('Catalog'),
        [
          source.catalog || source.address,
          ' ',
          h('small', { class: 'muted' }, source.address),
          source.unsigned ? h('div', { class: 'warning-msg small' }, t('Its packages are not signed.')) : null,
        ],
      ],
    ].filter(([, value]) => value);
    return h(
      'dl',
      { class: 'catalog-facts' },
      rows.flatMap(([term, value]) => [h('dt', {}, term), h('dd', {}, value)]),
    );
  }

  // buildPart says where a version was built, as the key of its builder signed it (see catalog.Build): the
  // repository, the folder of the package in it, the commit and the run of the pipeline; nothing without a build.
  function buildPart(build) {
    if (!build) return null;
    const link = (address, text) => h('a', { href: address, target: '_blank', rel: 'noopener' }, text);
    return h(
      'div',
      { class: 'muted small catalog-build', 'data-revision': build.revision },
      t('Built from'),
      ' ',
      link(build.repository, build.repository.replace(/^https?:\/\//i, '')),
      build.path ? [' ', h('code', {}, build.path)] : null,
      ', ',
      t('commit'),
      ' ',
      h('code', { title: build.revision }, build.revision.slice(0, 12)),
      build.run ? [' · ', link(build.run, t('Pipeline run'))] : null,
    );
  }

  // installedPart says what is installed of the package: its version, where it came from, what was changed since, and
  // whether it was withdrawn or switched off; switched tells that it was switched on or off.
  function installedPart(pkg, switched) {
    const installed = pkg.installed;
    if (!installed) return null;
    const origin = installed.origin;
    const lines = [h('strong', {}, t('Installed: version {version}', { version: installed.version || '?' }))];
    if (!origin)
      lines.push(h('div', { class: 'muted small' }, t('Installed by hand (uploaded, or written as files).')));
    else if (origin.error) lines.push(h('div', { class: 'error-msg small' }, origin.error));
    else
      lines.push(
        h(
          'div',
          { class: 'muted small' },
          t('From the catalog {catalog}, on {date} by {user}.', {
            catalog: origin.catalog,
            date: fmtDate(origin.installed),
            user: origin.by || '?',
          }),
          origin.unsigned ? ' ' + t('Unsigned.') : '',
        ),
        buildPart(origin.build),
      );
    if (origin && origin.changed && origin.changed.length)
      lines.push(
        h(
          'div',
          { class: 'warning-msg small' },
          t('Changed by hand since: {files}', { files: origin.changed.join(', ') }),
        ),
      );
    if (installed.switched_off) lines.push(switchedOffPart(pkg, installed.switched_off, switched));
    else if (installed.withdrawn)
      lines.push(h('div', { class: 'error-msg small' }, t('Withdrawn: {reason}', { reason: installed.withdrawn })));
    return h('section', { class: 'catalog-installed' }, lines);
  }

  // switchedOffPart says that the catalog switched the version installed off, and whether an administrator switched it
  // on again; with the button to switch it on again, or off again.
  function switchedOffPart(pkg, entry, switched) {
    const toggle = (on, button) =>
      ui.busy(button, async () => {
        if (await switchPackage(pkg, entry, on)) switched();
      });
    if (!entry.on)
      return h(
        'div',
        { class: 'error-msg small', 'data-switched-off': '' },
        h('p', {}, t('Switched off: {reason}', { reason: entry.reason })),
        h(
          'p',
          {},
          t(
            'The sites that use it are served without it, live and in the preview: with the built-in theme, or without the extension. That holds until another version is installed and published.',
          ),
        ),
        h(
          'button',
          { type: 'button', class: 'btn small danger', onclick: (e) => toggle(true, e.currentTarget) },
          t('Switch on again…'),
        ),
      );
    return h(
      'div',
      { class: 'warning-msg small', 'data-switched-off': 'on' },
      h('p', {}, t('Switched off by its catalog: {reason}', { reason: entry.reason })),
      h(
        'p',
        {},
        t('{user} switched it on again on {date}: {reason}', {
          user: entry.on.by || '?',
          date: fmtDate(entry.on.at),
          reason: entry.on.reason,
        }),
      ),
      h(
        'button',
        { type: 'button', class: 'btn small', onclick: (e) => toggle(false, e.currentTarget) },
        t('Switch off again'),
      ),
    );
  }

  // switchPackage switches the version of entry on again against its catalog, after asking why, or off again; true
  // when it was.
  async function switchPackage(pkg, entry, on) {
    let reason = '';
    if (on) {
      const field = h('textarea', { id: 'catalog-switch-reason', rows: 3, maxlength: 1000, required: true });
      const answer = await ui.modal({
        title: t('Switch “{title}” on again?', { title: titleOf(pkg) }),
        content: [
          h('p', {}, t('Switched off by its catalog: {reason}', { reason: entry.reason })),
          h(
            'p',
            {},
            t(
              'Switched on again, version {version} runs on the editorial server and the live servers as before, against its catalog. The audit records who did it and why.',
              { version: entry.version },
            ),
          ),
          h('label', { for: 'catalog-switch-reason' }, t('Why it is used all the same')),
          field,
        ],
        actions: [
          { label: t('Cancel'), onClick: (close) => close(false) },
          {
            label: t('Switch on again'),
            kind: 'danger',
            onClick: (close) => {
              if (!field.value.trim()) {
                field.reportValidity();
                return;
              }
              close(field.value.trim());
            },
          },
        ],
      }).closed;
      if (!answer) return false;
      reason = answer;
    }
    try {
      await api.switchPackage({
        kind: entry.kind,
        name: entry.name,
        version: entry.version,
        catalog: entry.catalog,
        on,
        reason,
      });
    } catch (e) {
      ui.reportError(e, t('Switching “{title}”', { title: titleOf(pkg) }));
      return false;
    }
    ui.toast(
      on
        ? t('“{title}” is switched on again.', { title: titleOf(pkg) })
        : t('“{title}” is switched off again.', { title: titleOf(pkg) }),
      'success',
    );
    return true;
  }

  // The AI review of a version (see catalog_review.go): what the AI service found in its code, each finding with the
  // lines it cites, kept for every administrator by the hash of its ZIP.
  const severityChip = { high: 'deleted', medium: 'modified', low: '' };
  const severityLabel = (severity) => ({ high: t('Grave'), medium: t('Medium'), low: t('Low') })[severity] || severity;
  const categoryLabel = (category) =>
    ({
      exfiltration: t('Sends data away'),
      'remote-code': t('Loads code from elsewhere'),
      'editor-session': t('Uses the session of an editor'),
      obfuscation: t('Hard to read on purpose'),
      tracking: t('Tracks visitors'),
      deception: t('Deceives'),
      mining: t('Uses the computers of the visitors'),
      injection: t('Input unescaped'),
      reviewer: t('Speaks to the reviewer'),
    })[category] || t('Other');
  const canReview = () => !!(C.state.me && C.state.me.ai);

  // reviewWords is what a review found, in a few words.
  function reviewWords(summary) {
    const parts = [];
    if (summary.high) parts.push(tn(summary.high, '{n} grave finding', '{n} grave findings'));
    if (summary.medium) parts.push(tn(summary.medium, '{n} medium finding', '{n} medium findings'));
    if (summary.low) parts.push(tn(summary.low, '{n} low finding', '{n} low findings'));
    return parts.length ? parts.join(', ') : t('Nothing found');
  }

  // review has the AI service review the version of the package of the source (reviewed: {source, pkg, version}),
  // which may take minutes; the review, or null where it failed.
  async function review(reviewed, button) {
    const { source, pkg, version } = reviewed;
    const body = {
      source: source.address,
      name: pkg.name,
      version: version.version,
      sha256: version.sha256,
      lang: C.i18n.lang,
    };
    try {
      const stored = await ui.busy(button, () => api.reviewPackage(body));
      version.review = stored.summary;
      return stored;
    } catch (e) {
      ui.reportError(e, t('Reviewing “{title}” {version}', { title: titleOf(pkg), version: version.version }));
      return null;
    }
  }

  // citedLines are the lines a finding cites, each after its number.
  function citedLines(finding) {
    const lines = finding.code.split('\n');
    const width = String(finding.line + lines.length - 1).length;
    return lines.map((line, i) => String(finding.line + i).padStart(width) + '  ' + line).join('\n');
  }

  // findingPart is a finding of a review: how grave, what, where, the lines it cites and why it matters.
  function findingPart(finding) {
    const where = finding.end_line > finding.line ? finding.line + '–' + finding.end_line : String(finding.line);
    return h(
      'section',
      { class: 'catalog-finding', 'data-severity': finding.severity },
      h(
        'h3',
        {},
        h('span', { class: ['chip', severityChip[finding.severity]] }, severityLabel(finding.severity)),
        ' ',
        finding.title || categoryLabel(finding.category),
      ),
      h(
        'div',
        { class: 'muted small' },
        categoryLabel(finding.category),
        ' · ',
        h('code', {}, finding.file + ':' + where),
      ),
      h('pre', { class: 'catalog-code' }, h('code', {}, citedLines(finding))),
      finding.explanation ? h('p', {}, finding.explanation) : null,
    );
  }

  // showReview shows what the review of the version found (reviewed: {source, pkg, version}); where the AI service is
  // there, it reviews the version again. redraw is told of a new review.
  function showReview(reviewed, stored, redraw) {
    const { pkg, version } = reviewed;
    const found = stored.review;
    const summary = stored.summary;
    const reasons = { binary: t('no text (a picture, a font)'), minified: t('minified: a line too long to cite') };
    ui.modal({
      title: t('AI review of “{title}” {version}', { title: titleOf(pkg), version: version.version }),
      wide: true,
      content: h(
        'div',
        { class: 'catalog-review' },
        h(
          'p',
          {},
          t('Reviewed on {date} for {person} with {model}: {found}.', {
            date: fmtDate(summary.reviewed),
            person: summary.by || '?',
            model: summary.model || '?',
            found: reviewWords(summary),
          }),
        ),
        h(
          'p',
          { class: 'muted small' },
          t(
            'A review is a hint, not a promise: a model can miss what does harm. It replaces neither the signature of the catalog nor a look at the code.',
          ),
        ),
        found.dropped
          ? h(
              'p',
              { class: 'muted small' },
              tn(
                found.dropped,
                'The model gave {n} more finding whose lines the files do not hold: it is left out.',
                'The model gave {n} more findings whose lines the files do not hold: they are left out.',
              ),
            )
          : null,
        found.findings.length ? found.findings.map(findingPart) : h('p', {}, t('The review found nothing.')),
        found.unreviewed.length
          ? h(
              'details',
              {},
              h('summary', {}, tn(found.unreviewed.length, '{n} file not read', '{n} files not read')),
              h(
                'ul',
                {},
                found.unreviewed.map((file) =>
                  h('li', {}, h('code', {}, file.file), ' – ', reasons[file.reason] || file.reason),
                ),
              ),
            )
          : null,
      ),
      actions: [
        canReview() && {
          label: t('Review again'),
          onClick: async (close) => {
            const again = await review(reviewed, null);
            if (!again) return;
            close(true);
            redraw();
            showReview(reviewed, again, redraw);
          },
        },
        { label: t('Close'), kind: 'primary', onClick: (close) => close(true) },
      ].filter(Boolean),
    });
  }

  // reviewCell is what the review of the version found, to look at, or a button that has the AI service review it.
  function reviewCell(source, pkg, version) {
    const reviewed = { source, pkg, version };
    const cell = h('td', { class: 'catalog-review-cell' });
    const draw = () => {
      clear(cell);
      if (version.review) {
        const summary = version.review;
        const kind = summary.high ? 'deleted' : summary.medium ? 'modified' : 'ok';
        const look = h(
          'button',
          {
            type: 'button',
            class: ['btn', 'small', 'text'],
            onclick: async () => {
              let stored;
              try {
                stored = await ui.busy(look, () => api.packageReview(version.sha256));
              } catch (e) {
                ui.reportError(
                  e,
                  t('The AI review of “{title}” {version}', { title: titleOf(pkg), version: version.version }),
                );
                return;
              }
              showReview(reviewed, stored, draw);
            },
          },
          h('span', { class: ['chip', kind] }, reviewWords(summary)),
        );
        cell.append(look);
        return;
      }
      if (!canReview()) return;
      const button = h(
        'button',
        {
          type: 'button',
          class: 'btn small',
          onclick: async () => {
            const stored = await review(reviewed, button);
            if (!stored) return;
            draw();
            showReview(reviewed, stored, draw);
          },
        },
        t('Review'),
      );
      cell.append(button);
    };
    draw();
    return cell;
  }

  // versionsTable is the versions of the package, the newest first, each to install and to review; installed is told
  // when one was installed.
  function versionsTable(source, pkg, installed) {
    const current = pkg.installed && pkg.installed.version;
    const row = (version) => {
      const button = h(
        'button',
        {
          type: 'button',
          class: 'btn small',
          disabled: !!version.withdrawn || version.suits === false || current === version.version,
          onclick: async () => {
            if (await install(source, pkg, version.version, button)) installed();
          },
        },
        current === version.version ? t('Installed') : t('Install'),
      );
      return h(
        'tr',
        { 'data-version': version.version },
        h('td', {}, h('strong', {}, version.version), buildPart(version.build)),
        h('td', {}, version.published ? fmtDay(version.published) : ''),
        h(
          'td',
          {},
          version.camus || t('all'),
          version.suits === false ? h('div', { class: 'error-msg small' }, t('Does not suit this Camus')) : null,
        ),
        h(
          'td',
          {},
          version.withdrawn
            ? h('div', { class: 'error-msg small' }, t('Withdrawn: {reason}', { reason: version.withdrawn }))
            : null,
          version.available
            ? h('div', { class: 'muted small' }, t('New: offered from {date}', { date: fmtDate(version.available) }))
            : null,
          version.changes || '',
        ),
        reviewCell(source, pkg, version),
        h('td', { class: 'actions' }, button),
      );
    };
    return h(
      'table',
      { class: 'table catalog-versions' },
      h(
        'thead',
        {},
        h(
          'tr',
          {},
          [t('Version'), t('Published'), t('For Camus'), t('Changes'), t('AI review'), ''].map((label) =>
            h('th', {}, label),
          ),
        ),
      ),
      h('tbody', {}, pkg.versions.map(row)),
    );
  }

  // details shows the package: its pictures, what it says of itself, what is installed of it, and its versions, each
  // to install.
  function details(source, pkg, changed) {
    const installed = pkg.installed;
    const done = () => {
      dialog.close(true);
      changed();
    };
    const newest = pkg.newest && !(installed && installed.version === pkg.newest);
    const dialog = ui.modal({
      title: titleOf(pkg),
      wide: true,
      content: h(
        'div',
        { class: 'catalog-details', 'data-package': pkg.name },
        gallery(source, pkg),
        pkg.description ? h('p', { class: 'catalog-lead' }, i18n.themeText(pkg.translations, pkg.description)) : null,
        facts(source, pkg),
        installedPart(pkg, done),
        h('h3', {}, t('Versions')),
        versionsTable(source, pkg, done),
      ),
      actions: [
        installed && {
          label: t('Remove'),
          kind: 'danger-text',
          onClick: async () => {
            if (await remove(pkg)) done();
          },
        },
        { label: t('Close'), onClick: (close) => close(false) },
        newest && {
          label: installed
            ? t('Update to {version}', { version: pkg.newest })
            : t('Install {version}', { version: pkg.newest }),
          kind: 'primary',
          onClick: async () => {
            if (await install(source, pkg, '', null)) done();
          },
        },
      ].filter(Boolean),
    });
  }

  // matches says whether the package is one the filters let through.
  function matches(pkg, filter) {
    if (filter.kind && pkg.kind !== filter.kind) return false;
    if (filter.tag && !(pkg.tags || []).includes(filter.tag)) return false;
    if (filter.installed && !pkg.installed) return false;
    const words = filter.text.toLowerCase().split(/\s+/).filter(Boolean);
    const text = [
      pkg.name,
      titleOf(pkg),
      pkg.description && i18n.themeText(pkg.translations, pkg.description),
      pkg.author,
    ]
      .concat(pkg.tags || [])
      .join(' ')
      .toLowerCase();
    return words.every((word) => text.includes(word));
  }

  // view draws the catalog into content.
  async function view(content) {
    const filter = { text: '', kind: '', tag: '', installed: false };
    let catalog;

    // load fetches what the catalogs offer and draws it; loaded again (after an installation), it keeps the place the
    // page was scrolled to.
    async function load() {
      const again = !!catalog;
      const scrolled = window.scrollY;
      if (!again) clear(content).append(h('p', { class: 'muted' }, t('Loading …')));
      try {
        catalog = await api.catalog();
      } catch (e) {
        if (!again) clear(content);
        ui.reportError(e, t('Loading the catalog'));
        return;
      }
      draw();
      if (again) window.scrollTo(0, scrolled);
    }

    const results = h('div', {});
    function draw() {
      clear(content);
      if (!catalog.sources.length) {
        content.append(
          h('p', { class: 'muted card-pad' }, t('No catalog is configured (catalog.sources in the configuration).')),
        );
        return;
      }
      const tags = [...new Set(catalog.sources.flatMap((s) => s.packages.flatMap((p) => p.tags || [])))].sort();
      const search = h('input', {
        type: 'search',
        class: 'catalog-search',
        placeholder: t('Search the catalog'),
        'aria-label': t('Search the catalog'),
        value: filter.text,
        oninput: () => {
          filter.text = search.value;
          showResults();
        },
      });
      const kind = h(
        'select',
        {
          'aria-label': t('Kind'),
          onchange: () => {
            filter.kind = kind.value;
            showResults();
          },
        },
        [
          ['', t('All kinds')],
          ['extension', t('Extensions')],
          ['theme', t('Themes')],
          ['language', t('Language packs')],
        ].map(([value, label]) => h('option', { value, selected: filter.kind === value }, label)),
      );
      const tag = tags.length
        ? h(
            'select',
            {
              'aria-label': t('Tag'),
              onchange: () => {
                filter.tag = tag.value;
                showResults();
              },
            },
            [h('option', { value: '' }, t('All tags'))].concat(
              tags.map((name) => h('option', { value: name, selected: filter.tag === name }, name)),
            ),
          )
        : null;
      const installedOnly = h('input', {
        type: 'checkbox',
        checked: filter.installed,
        onchange: () => {
          filter.installed = installedOnly.checked;
          showResults();
        },
      });
      content.append(
        h(
          'div',
          { class: 'catalog-toolbar' },
          search,
          kind,
          tag,
          h('label', { class: 'inline' }, installedOnly, t('Installed only')),
          h(
            'button',
            { type: 'button', class: 'btn small text', title: t('Ask the catalogs again'), onclick: load },
            t('Refresh'),
          ),
        ),
        results,
      );
      showResults();
    }

    function showResults() {
      clear(results);
      for (const source of catalog.sources) {
        const packages = source.packages.filter((pkg) => matches(pkg, filter));
        const notes = [
          source.unsigned
            ? h(
                'p',
                { class: 'warning-msg small' },
                icon('warning'),
                t('An unsigned folder, for the development of packages: what it offers is installed as it is.'),
              )
            : null,
          source.error
            ? h('p', { class: 'error-msg small' }, t('The catalog cannot be reached: {error}', { error: source.error }))
            : null,
          (source.problems || []).length
            ? h(
                'details',
                { class: 'small' },
                h('summary', {}, t('Left out: {n}', { n: source.problems.length })),
                h(
                  'ul',
                  {},
                  source.problems.map((p) => h('li', {}, p)),
                ),
              )
            : null,
        ];
        results.append(
          h(
            'section',
            { class: 'catalog-source', 'data-source': source.address },
            h(
              'header',
              { class: 'catalog-source-head' },
              h('h2', {}, source.catalog || source.address),
              h('small', { class: 'muted' }, source.address),
              source.unsigned ? h('span', { class: 'chip modified' }, t('unsigned')) : null,
              source.fetched
                ? h('small', { class: 'muted' }, t('as of {date}', { date: fmtDate(source.fetched) }))
                : null,
            ),
            notes,
            packages.length
              ? h(
                  'div',
                  { class: 'catalog-grid' },
                  packages.map((pkg) => card(source, pkg, (s, p) => details(s, p, load), load)),
                )
              : h(
                  'p',
                  { class: 'muted' },
                  source.packages.length ? t('Nothing matches.') : t('The catalog offers nothing.'),
                ),
          ),
        );
      }
    }

    await load();
  }

  C.catalog = { view, remove, buildPart, migratedText };
})();
