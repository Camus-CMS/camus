// Who may see the pages and files of a site on the live server (see access_api.go and the package access): the field
// "access" in the metadata of a page, of a file or a folder, and in the settings of the site for all of it. The nearest
// setting decides; a folder's covers everything in it. Only a publisher changes one, everybody else sees it.
//
// This script names a setting in words, draws the choice that changes it, marks what is protected with a lock, shows
// who may see a folder of the content (with its own setting and the protected areas of the site in a dialog), and names
// what a publication shows to others than before (the changes, the approvals).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, encPath, h, icon, put, state, t, ui } = C;

  const PUBLIC = 'public';
  const AUTHENTICATED = 'authenticated';

  // A setting as the server keeps it: a list of words, or null for none (then what lies above holds). What is no list
  // (a file edited by hand, which the server does not save so) the form shows as none, to be chosen anew.
  const isPublic = (who) => !Array.isArray(who) || !who.length || (who.length === 1 && who[0] === PUBLIC);
  const same = (a, b) => (a || []).length === (b || []).length && (a || []).every((x) => (b || []).includes(x));

  // Who a setting lets see it, in words: everybody, everybody signed in, or the roles.
  function words(who) {
    if (isPublic(who)) return t('everybody');
    if (who[0] === AUTHENTICATED) return t('everybody signed in');
    return who.length === 1
      ? t('the role {role}', { role: who[0] })
      : t('the roles {roles}', { roles: who.join(', ') });
  }

  // The words of the server's messages (public, authenticated, "a, b") as the interface says them.
  const spoken = (text) =>
    words(
      text
        .split(',')
        .map((x) => x.trim())
        .filter(Boolean),
    );

  // What a setting belongs to, as a short name: the site, the folder /a, the page /a/b, the file /a/c.pdf.
  function origin(decision) {
    if (!decision || !decision.kind) return '';
    switch (decision.kind) {
      case 'site':
        return t('the settings of the site');
      case 'folder':
        return t('the folder {path}', { path: decision.from });
      case 'page':
        return t('the page {path}', { path: decision.from });
      default:
        return t('the file {path}', { path: decision.from });
    }
  }

  // May the user change who may see something? Who publishes the site (see site.Site.Publishes; an administrator
  // does).
  const mayChange = () => {
    const site = C.currentSite();
    return !!(state.me && (state.me.admin || (site && site.publishes)));
  };

  // A lock with who may see it, for what is protected (null for what everybody may see). title: where it is set.
  function chip(who, title) {
    if (isPublic(who)) return null;
    return h(
      'span',
      { class: 'chip access', 'data-access': who.join(','), title: title || words(who) },
      icon('lock'),
      words(who),
    );
  }

  // The mark of an own setting in a list: the lock, or for an exception that lets everybody see it the globe.
  function mark(who) {
    if (!isPublic(who)) return chip(who, t('Set here: visible to {who}', { who: words(who) }));
    return h(
      'span',
      { class: 'chip access public', 'data-access': PUBLIC, title: t('Set here: visible to everybody') },
      icon('public'),
      t('everybody'),
    );
  }

  /**
   * choice(value, opts): the choice of the own setting of a page, a file, a folder or the site.
   *   value: its setting now (null: none); opts: above (the decision that holds without it), roles (the roles to
   *   offer), site (true for the settings of the site), onChange(value) with the new setting (null: none).
   * Without the role publisher it shows the setting and cannot be changed.
   */
  function choice(value, opts) {
    const may = mayChange();
    const above = opts.above || {};
    let current = Array.isArray(value) && value.length ? [...value] : null;
    const mode = (who) => (!who ? '' : who[0] === PUBLIC || who[0] === AUTHENTICATED ? who[0] : 'roles');
    const inherit = opts.site
      ? t('No setting: everybody')
      : above.kind
        ? t('As above: {who} (set by {where})', { who: words(above.access), where: origin(above) })
        : t('As above: everybody');
    const select = h(
      'select',
      { 'aria-label': t('Who may see it'), 'data-access-choice': '', disabled: !may, value: mode(current) },
      h('option', { value: '' }, inherit),
      h('option', { value: PUBLIC }, t('Everybody, also without signing in')),
      h('option', { value: AUTHENTICATED }, t('Everybody signed in')),
      h('option', { value: 'roles' }, t('Only certain roles …')),
    );
    const listId = 'access-roles-' + Math.random().toString(36).slice(2);
    const roles = h('input', {
      type: 'text',
      'aria-label': t('Roles'),
      'data-access-roles': '',
      placeholder: t('member, board'),
      list: listId,
      disabled: !may,
      value: mode(current) === 'roles' ? current.join(', ') : '',
      hidden: mode(current) !== 'roles',
    });
    const known = h(
      'datalist',
      { id: listId },
      (opts.roles || []).map((role) => h('option', { value: role })),
    );
    const note = h('p', { class: 'muted small' });
    const named = () =>
      roles.value
        .split(/[,\s]+/)
        .map((x) => x.trim())
        .filter((x, i, all) => x && all.indexOf(x) === i);
    const describe = () => {
      const holds = current || (opts.site ? null : above.access);
      const noRoles = select.value === 'roles' && !named().length;
      note.textContent = noRoles
        ? t('Name at least one role; until then what lies above holds.')
        : t('On the live site: visible to {who}.', { who: words(holds) });
    };
    const changed = () => {
      const picked = select.value;
      roles.hidden = picked !== 'roles';
      const next = picked === 'roles' ? (named().length ? named() : null) : picked ? [picked] : null;
      const differs = !same(next, current) || !next !== !current;
      current = next;
      describe();
      if (differs) opts.onChange(current);
    };
    select.addEventListener('change', () => {
      changed();
      if (select.value === 'roles') roles.focus();
    });
    roles.addEventListener('input', changed);
    describe();
    return h(
      'div',
      { class: 'access-choice' },
      h('div', { class: 'row wrap' }, select, roles, known),
      note,
      may ? null : h('p', { class: 'muted small' }, t('Only a publisher changes who may see it.')),
    );
  }

  // GET …/access?path=: who may see an address (own, above, original, roles); null when it cannot be asked.
  async function of(site, address, folder) {
    try {
      return await api.access(site, { path: address, folder: folder ? 'true' : '' });
    } catch (e) {
      ui.reportError(e, t('Who may see it'));
      return null;
    }
  }

  // What a translation keeps of its original: it is protected like it as well.
  function originalNote(answer) {
    if (!answer || !answer.original) return null;
    return h(
      'p',
      { class: 'banner', 'data-access-original': answer.original_path },
      icon('lock'),
      ' ',
      t('Like its original {path}, it is visible only to {who}.', {
        path: answer.original_path,
        who: words(answer.original.access),
      }),
    );
  }

  /**
   * field(values, opts): who may see a page, file or folder, in its form: the choice of its own setting
   * (values.access, changed in place) below a line that says what holds now.
   *   opts: site (its name), address (the page's address, the file's or folder's path), folder, onChange().
   */
  function field(values, opts) {
    const box = h('div', { class: 'access-field' }, h('p', { class: 'muted' }, t('Loading …')));
    of(opts.site, opts.address, opts.folder).then((answer) => {
      if (!answer) return clear(box);
      if (opts.onLoad) opts.onLoad(answer);
      put(
        clear(box),
        originalNote(answer),
        choice(values.access || null, {
          above: answer.above,
          roles: answer.roles,
          onChange: (who) => {
            if (who) values.access = who;
            else delete values.access;
            if (opts.onChange) opts.onChange();
          },
        }),
      );
    });
    return box;
  }

  /**
   * section(values, opts): who may see a page, a file or a folder (values.access, see field) as a section of its form.
   * It names who may see it now, and is open when that is not everybody.
   *   opts: site, address, folder (see field), onChange() (optional).
   */
  function section(values, opts) {
    let above = null; // what holds without its own setting, once it is known
    const summary = h('small', { class: 'muted' });
    const details = h('details', { class: 'section access-section', open: !isPublic(values.access) });
    const show = () => {
      summary.textContent = ' ' + words(values.access || (above && above.access));
    };
    show();
    return put(
      details,
      h('summary', {}, icon('lock'), t('Who may see it'), summary),
      h('p', { class: 'muted small' }, t('On the live site. In the editorial UI, editors see everything.')),
      field(values, {
        ...opts,
        onLoad: (answer) => {
          above = answer.above;
          show();
          if (!isPublic(values.access || above.access) || answer.original) details.open = true;
        },
        onChange: () => {
          show();
          if (opts.onChange) opts.onChange();
        },
      }),
    );
  }

  // The own setting of a file or folder of the content (keyed by the resource path of the file or folder), from the
  // settings of a site (GET …/access): a page's is in the page, a file's in _meta/<name>.yaml, a folder's in
  // _meta/_folder.yaml.
  function ownSettings(settings) {
    const out = new Map();
    for (const setting of settings || []) {
      if (setting.kind === 'site') continue;
      const subject = setting.file.replace(/\/_meta\/_folder\.ya?ml$/, '').replace(/\/_meta\/([^/]+)\.ya?ml$/, '/$1');
      out.set(subject, setting);
    }
    return out;
  }

  // The protected areas of a site: every setting that is not "everybody", with a link to where it is set.
  function areas(site, answer) {
    const list = (answer.settings || []).filter((s) => !isPublic(s.access) || s.kind !== 'site');
    if (!list.length) return h('p', { class: 'muted' }, t('Everything on this site is visible to everybody.'));
    const where = (s) => {
      const rel = s.file.slice(site.root.length);
      if (s.kind === 'page' || s.kind === 'site') return '#/edit' + s.file;
      if (s.kind === 'folder')
        return '#/content/' + encodeURIComponent(site.name) + encPath(s.path === '/' ? '' : s.path);
      return '#/content/' + encodeURIComponent(site.name) + encPath(rel.replace(/\/_meta\/[^/]+$/, ''));
    };
    const kind = { site: t('Site'), folder: t('Folder'), page: t('Page'), file: t('File') };
    return h(
      'table',
      { class: 'table access-areas' },
      h('thead', {}, h('tr', {}, h('th', {}, t('Path')), h('th', {}, t('Kind')), h('th', {}, t('Visible to')))),
      h(
        'tbody',
        {},
        list.map((setting) =>
          h(
            'tr',
            { 'data-path': setting.path, 'data-kind': setting.kind },
            h('td', {}, h('a', { href: where(setting) }, setting.path)),
            h('td', {}, kind[setting.kind] || setting.kind),
            h('td', {}, chip(setting.access) || words(setting.access)),
          ),
        ),
      ),
    );
  }

  // The settings that cannot be read: until they are mended, only administrators see what they are about.
  function problems(answer) {
    const list = answer.problems || [];
    if (!list.length) return null;
    return h(
      'div',
      { class: 'banner error', 'data-access-problems': '' },
      h(
        'p',
        {},
        t('These settings cannot be read. Until they are mended, only administrators see what they are about:'),
      ),
      h(
        'ul',
        {},
        list.map((p) => h('li', {}, h('code', {}, p.path), ' – ', C.serverMessage(p.message))),
      ),
    );
  }

  // Saves the own setting of a folder (rel: its path in the site) in its metadata, or of the whole site (rel "").
  async function save(site, rel, who) {
    if (!rel) return api.setSiteAccess(site.name, who);
    const answer = await api.meta(site.name, rel);
    const meta = { ...answer.meta };
    if (who) meta.access = who;
    else delete meta.access;
    return api.saveMeta(site.name, rel, meta, answer.version);
  }

  /**
   * dialog(site, rel): who may see a folder of the content (rel: its path in the site, "" for the whole site), with the
   * choice of its own setting and the protected areas of the site. Resolves true once a setting was saved.
   */
  async function dialog(site, rel) {
    let all, here;
    try {
      [all, here] = await Promise.all([
        api.access(site.name),
        api.access(site.name, { path: rel || '/', folder: 'true' }),
      ]);
    } catch (e) {
      ui.reportError(e, t('Who may see it'));
      return false;
    }
    let value = rel ? here.own : (all.settings.find((s) => s.kind === 'site') || {}).access || null;
    const touched = { yes: false };
    const may = mayChange();
    const dlg = ui.modal({
      title: rel
        ? t('Who may see the folder {folder}', { folder: rel })
        : t('Who may see the site {site}', { site: site.name }),
      wide: true,
      content: [
        h(
          'p',
          { class: 'muted' },
          rel
            ? t('On the live site, for everything in the folder, unless a page, file or folder in it says otherwise.')
            : t('On the live site, for every page and file, unless a folder, page or file says otherwise.'),
        ),
        choice(value, {
          above: here.above,
          roles: all.roles,
          site: !rel,
          onChange: (who) => {
            value = who;
            touched.yes = true;
          },
        }),
        problems(all),
        h('h3', {}, t('Protected areas of the site')),
        areas(site, all),
      ],
      actions: may
        ? [
            { label: t('Cancel'), onClick: (close) => close(false) },
            {
              label: t('Save'),
              kind: 'primary',
              onClick: async (close) => {
                if (!touched.yes) return close(false);
                try {
                  await save(site, rel, value);
                  close(true);
                } catch (e) {
                  ui.reportError(e, t('Who may see it'));
                }
              },
            },
          ]
        : [{ label: t('Close'), onClick: (close) => close(false) }],
    });
    const saved = await dlg.closed;
    if (saved) ui.toast(t('Saved. It goes live when you publish.'), 'success');
    return !!saved;
  }

  // The line above the content of a protected folder: who may see it on the live site and what says so.
  function banner(answer) {
    if (!answer) return null;
    const holds =
      answer.own && answer.own.length ? { access: answer.own, kind: 'folder', from: answer.path } : answer.above;
    if (isPublic(holds.access)) return null;
    return h(
      'p',
      { class: 'banner access-banner', 'data-access': holds.access.join(',') },
      icon('lock'),
      ' ',
      t('On the live site, this folder is visible only to {who} (set by {where}).', {
        who: words(holds.access),
        where: origin(holds),
      }),
    );
  }

  // What a publication changes about who may see what (GET /changes: access): a list, what becomes visible to more
  // people first and marked. null when nothing changes.
  function changes(list) {
    if (!list || !list.length) return null;
    const sorted = [...list].sort((a, b) => b.looser - a.looser || (a.site + a.path).localeCompare(b.site + b.path));
    return h(
      'div',
      { class: 'access-changes', 'data-access-changes': '' },
      h('h3', {}, icon('lock'), t('Who may see what')),
      h(
        'ul',
        {},
        sorted.map((change) =>
          h(
            'li',
            {
              class: [change.looser && 'looser'],
              'data-path': change.path,
              'data-looser': change.looser ? 'true' : 'false',
            },
            h('strong', {}, change.site + ':' + change.path),
            change.from && change.from !== change.path
              ? h('small', { class: 'muted' }, ' ', t('(from {path})', { path: change.from }))
              : null,
            ' ',
            change.looser
              ? t('becomes visible to {who} (now: {before})', {
                  who: words(change.after),
                  before: words(change.before),
                })
              : t('becomes visible only to {who} (now: {before})', {
                  who: words(change.after),
                  before: words(change.before),
                }),
          ),
        ),
      ),
    );
  }

  C.access = { words, spoken, isPublic, chip, mark, choice, field, section, ownSettings, dialog, banner, changes, of };
})();
