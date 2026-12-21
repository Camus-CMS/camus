// Channels (see channels_api.go and plugin.Channel): places outside Camus the editors send pages to, each a plugin of
// the server: a calendar of the region, a ticket shop, a job board. The editor of a page chooses them in a section of
// its own, a folder in a dialog, for every page in it; what they choose lies in the metadata ("channels") and counts
// once it is published:
//
//	channels:
//	  regiocal: {category: Concert}   sent, with the values of the fields of the channel
//	  tickets: true                   sent
//	  newsletter: false               not sent, whatever a folder above says
//
// A page takes what the nearest folder above it chooses, and the values of the fields of all of them where it gives
// none. What the plugin noted on a page (there, on its way, to do, refused, failed) the section shows, and the
// overview of the channels lists for every page sent (see C.channels.overview, in the view of the plugins). A note
// with a sheet (a target with a form alone) opens what to enter there, each value to copy (see sheet), and a channel
// whose target fetches what is sent to it names the addresses of its feed. Where the site uses the AI service for its
// channels (site.ai: channels), a field the channel says what to suggest for has a button that asks the service for
// its value from the texts of the page, and the sheet offers a value longer than the form takes as the service wrote
// it shorter (else cut at a word: see plugin.SheetEntry.Max).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, i18n, icon, put, state, t, ui } = C;

  const isObj = (v) => !!v && typeof v === 'object' && !Array.isArray(v);

  // A text of the plugin of a channel (its title, a label, a note) in the language of the UI, where it translates it.
  const text = (channel, value) => i18n.themeText((channel && channel.translations) || null, value || '');
  const title = (channel) => text(channel, (channel && (channel.title || channel.name)) || '');

  // The states of a note (plugin.StateDone, …): the class of its chip and its words.
  const STATES = {
    done: ['ok', () => t('there')],
    pending: ['', () => t('on its way')],
    todo: ['modified', () => t('to do')],
    rejected: ['deleted', () => t('refused')],
    failed: ['deleted', () => t('failed')],
  };

  // The chip of the state of a note; null without a note.
  function stateChip(channel, note) {
    if (!note) return null;
    const [cls, words] = STATES[note.state] || ['', () => t('noted')];
    return h(
      'span',
      {
        class: ['chip', cls, 'channel-state'],
        'data-state': note.state || '',
        title: note.text ? text(channel, note.text) : null,
      },
      words(),
    );
  }

  // What the plugin noted on a page, inline: its state (where it says one), its text, the link to the page out there,
  // the button that opens what to enter by hand (onSheet()), where the note has a sheet, and the values it proposes
  // for the fields of the page (see proposalParts). The line of the plugins in the editor shows it too (see
  // C.pluginStrip).
  function noteParts(channel, note, onSheet, propose) {
    if (!note) return null;
    const link = /^https?:\/\//.test(note.link || '') ? note.link : '';
    return [
      note.state ? stateChip(channel, note) : null,
      note.text ? [note.state ? ' ' : null, text(channel, note.text)] : null,
      link ? [' ', h('a', { href: link, target: '_blank', rel: 'noopener' }, t('Open there'))] : null,
      sheetButton(note, onSheet),
      proposalParts(channel, note, propose),
    ];
  }

  // What the plugin noted on a page, as a line of the section of the channels.
  function noteLine(channel, note, onSheet, propose) {
    if (!note) return null;
    return h(
      'p',
      { class: 'channel-note small', 'data-channel-note': channel.name },
      noteParts(channel, note, onSheet, propose),
    );
  }

  // The values the plugin proposes for fields of the page (note.proposals: the address of its ticket shop, say), each
  // with a button that takes it into the form, where the form has the field and it holds another value; saved with
  // the page, as if typed. propose comes from the editor of the page: has(field), value(field), apply(field, value),
  // which tells the lines of the notes of the page to draw anew (see C.notesChanged), or answers false where it could
  // not take it. null without one.
  function proposalParts(channel, note, propose) {
    if (!propose || !(note.proposals || []).length) return null;
    return note.proposals
      .filter((offer) => propose.has(offer.field) && String(propose.value(offer.field) ?? '') !== offer.value)
      .map((offer) => {
        const label = text(channel, offer.label || offer.field);
        const shown = offer.value.length > 60 ? offer.value.slice(0, 59) + '…' : offer.value;
        return [
          ' ',
          h(
            'span',
            { class: 'channel-proposal', 'data-proposal': offer.field },
            label,
            ': ',
            h('code', { title: offer.value }, shown),
            ' ',
            h(
              'button',
              {
                type: 'button',
                class: 'btn small',
                'data-act': 'propose',
                'aria-label': t('Take “{label}” into the form', { label }),
                onclick: () => {
                  if (propose.apply(offer.field, offer.value) === false) return;
                  ui.toast(t('Taken into the form: save the page to keep it.'), 'success');
                },
              },
              t('Take over'),
            ),
          ),
        ];
      });
  }

  // The button that opens the sheet of a note; null without one.
  function sheetButton(note, onSheet) {
    if (!note || !(note.sheet || []).length || !onSheet) return null;
    return [
      ' ',
      h(
        'button',
        { type: 'button', class: 'btn small', 'data-act': 'sheet', onclick: () => onSheet() },
        t('Enter by hand …'),
      ),
    ];
  }

  // Copies a value to the clipboard, and says whether it could.
  async function copy(value) {
    let copied;
    try {
      await navigator.clipboard.writeText(value);
      copied = true;
    } catch {
      // without the clipboard of the browser (an address without https, say): through a selected field
      const field = h('textarea', { class: 'visually-hidden', readonly: true }, value);
      document.body.append(field);
      field.select();
      try {
        copied = document.execCommand('copy');
      } catch {
        copied = false;
      }
      field.remove();
    }
    ui.toast(
      copied ? t('Copied.') : t('It could not be copied: select it and copy it by hand.'),
      copied ? 'success' : '',
    );
    return copied;
  }

  // The length of a text in characters, as the server counts them.
  const length = (value) => [...(value || '')].length;

  // What a sheet says of the text to enter where it is not the value of the plugin: revised by an editor, written by
  // the AI service as the channel asks, shortened by it, or cut at a word.
  function textChip(entry) {
    const counts = { from: length(entry.value), to: length(entry.text), max: entry.max, user: entry.revised_by };
    const chip = (by, label, title, cls = 'modified') =>
      h('span', { class: ['chip', cls], 'data-text': by, title }, label);
    if (entry.revised) {
      return chip('revised', t('revised'), t('Revised by {user}: read it before you enter it.', counts));
    }
    if (!entry.text) return null;
    if (entry.text_by === 'written') {
      return chip(
        'written',
        t('written by the AI service'),
        t('Written by the AI service as the channel asks: read it before you enter it.'),
      );
    }
    if (entry.text_by === 'shortened') {
      return chip(
        'shortened',
        t('shortened by the AI service'),
        t('From {from} to {to} characters, as the form takes at most {max}: read it before you enter it.', counts),
      );
    }
    return chip(
      'cut',
      t('cut to {max} characters', counts),
      t('Cut at a word: the form takes at most {max} characters.', counts),
      '',
    );
  }

  // An entry of a sheet: its label, what is wrong with it or that it changed, the text to enter with a button that
  // copies it (a file as a link to it; a text other than the value of the plugin, with the value below) and the menu of
  // the AI service where it has one (menu(entry): an element or null), and how to enter it.
  function sheetEntry(channel, entry, index, menu) {
    const value = entry.revised || entry.text || entry.value || '';
    const label = text(channel, entry.label);
    let shown;
    if (entry.kind === 'long') {
      const rows = Math.min(10, Math.max(3, value.split('\n').length));
      shown = h('textarea', { readonly: true, rows, 'aria-label': label }, value);
    } else if (entry.kind === 'file' && /^https?:\/\//.test(value)) {
      shown = h('a', { class: 'sheet-file', href: value, target: '_blank', rel: 'noopener' }, value);
    } else {
      shown = h('input', { type: 'text', readonly: true, value, 'aria-label': label });
    }
    return h(
      'div',
      {
        class: ['sheet-entry', 'stack', entry.problem && 'problem', entry.changed && 'changed'],
        'data-sheet-entry': String(index),
      },
      h(
        'div',
        { class: 'row wrap sheet-label' },
        h('strong', {}, label),
        entry.changed ? h('span', { class: 'chip modified' }, t('changed')) : null,
        entry.problem ? h('span', { class: 'chip deleted' }, text(channel, entry.problem)) : null,
        textChip(entry),
      ),
      h(
        'div',
        { class: 'row sheet-value' },
        shown,
        value
          ? h(
              'button',
              {
                type: 'button',
                class: 'btn small',
                'data-act': 'copy',
                'aria-label': t('Copy “{field}”', { field: label }),
                onclick: () => copy(value),
              },
              t('Copy'),
            )
          : null,
        menu ? menu(entry) : null,
      ),
      value !== (entry.value || '')
        ? h(
            'details',
            { class: 'sheet-whole small' },
            h('summary', {}, t('The text of the page ({count} characters)', { count: length(entry.value) })),
            h('textarea', { readonly: true, rows: 6, 'aria-label': label }, entry.value || ''),
          )
        : null,
      entry.help ? h('small', { class: 'muted' }, text(channel, entry.help)) : null,
    );
  }

  // The menu of the AI service for the entry at index of a sheet, where the site uses the service for its channels
  // and the entry is a text (opts as for sheet; redraw(note) once a text was kept); null for none.
  function sheetMenu(site, channel, opts, redraw) {
    if (!opts.path || !C.ai || !C.ai.can(site, 'channels')) return null;
    return (index) => (entry) => {
      if (entry.kind === 'file' || (entry.kind !== 'long' && !entry.write) || !entry.value) return null;
      return C.ai.sheetMenu(entry, {
        write: (action, instructions, signal) =>
          api.aiSheet({ path: opts.path, channel: channel.name, entry: index, action, instructions }, signal),
        keep: async (revised, value) => {
          try {
            const out = await api.reviseSheet(site.name, channel.name, opts.path, {
              entry: index,
              value,
              text: revised,
            });
            redraw(out.note);
            ui.toast(revised ? t('Kept: the sheet offers it to enter.') : t('The revision is undone.'), 'success');
            if (opts.after) opts.after();
            C.notesChanged(site.name, opts.path);
          } catch (e) {
            ui.reportError(e, title(channel));
          }
        },
      });
    };
  }

  /**
   * sheet(siteName, channel, note, opts): what to enter by hand in the form of a channel (note.sheet), field by field,
   * each value with a button that copies it, the form behind the link of the note, and the actions of the plugin for
   * the page (one that says it was entered, say).
   *   opts: path (the resource path of the page; "" where it is gone: no actions), title (of the page), after() once
   *   an action ran. Where the page is shown, its line of the plugins and its channels hear of it themselves (see
   *   C.onNotes).
   */
  async function sheet(siteName, channel, note, opts) {
    const site = state.sites.find((s) => s.name === siteName);
    let actions = [];
    if (opts.path && site) {
      try {
        const found = await api.pagePlugins(siteName, opts.path);
        const plug = found.plugins.find((p) => p.name === channel.name);
        actions = plug ? plug.actions : [];
      } catch {
        // the sheet works without them
      }
    }
    const link = /^https?:\/\//.test(note.link || '') ? note.link : '';
    const entries = h('div', { class: 'sheet stack', 'data-sheet': channel.name });
    const menu = sheetMenu(site, channel, opts, (changed) => draw(changed));
    const draw = (shown) =>
      put(
        clear(entries),
        (shown.sheet || []).map((entry, i) => sheetEntry(channel, entry, i, menu && menu(i))),
      );
    draw(note);
    ui.modal({
      title: opts.title ? title(channel) + ': ' + opts.title : title(channel),
      wide: true,
      content: [
        h(
          'p',
          { class: 'channel-note', 'data-channel-note': channel.name },
          stateChip(channel, note),
          note.text ? [' ', text(channel, note.text)] : null,
        ),
        h(
          'p',
          { class: 'muted' },
          t('Enter these values in the form, each in its field: the button beside a value copies it.'),
        ),
        link
          ? h(
              'p',
              {},
              h(
                'a',
                { class: 'btn', href: link, target: '_blank', rel: 'noopener', 'data-act': 'open-form' },
                t('Open the form'),
              ),
            )
          : null,
        entries,
      ],
      actions: [
        ...actions.map((action) => ({
          label: text(channel, action.label),
          kind: 'primary',
          onClick: async (close) => {
            close();
            await C.pluginStart(site, channel, action, { page: opts.path, after: opts.after });
          },
        })),
        { label: t('Close'), onClick: (close) => close() },
      ],
    });
  }

  // Where the live servers serve what is sent to a channel whose target fetches it; null for another channel.
  function feedLine(channel) {
    const feed = channel.feed;
    if (!feed) return null;
    const anchor = (href, label) => h('a', { href, target: '_blank', rel: 'noopener' }, label);
    return h(
      'p',
      { class: 'small channel-feed', 'data-feed': channel.name },
      h('strong', {}, title(channel)),
      ': ',
      t('the target fetches its feed'),
      ' ',
      anchor(feed.ics, t('Calendar (.ics)')),
      ' · ',
      anchor(feed.jsonld, t('List for programs (.jsonld)')),
      feed.live
        ? null
        : h(
            'span',
            { class: 'warning-msg' },
            ' ',
            t(
              'The live servers do not run the plugin (live: true in the configuration of the server): they serve no feed yet.',
            ),
          ),
    );
  }

  // What the metadata (values) choose for a channel themselves: undefined for nothing, true or false, or the values
  // of its fields (which send it).
  function own(values, name) {
    return isObj(values.channels) ? values.channels[name] : undefined;
  }

  // Sets what the metadata choose for a channel (undefined: nothing); "channels" goes when nothing is left in it.
  function setOwn(values, name, value) {
    const all = isObj(values.channels) ? { ...values.channels } : {};
    if (value === undefined || value === null) delete all[name];
    else all[name] = value;
    if (Object.keys(all).length) values.channels = all;
    else delete values.channels;
  }

  // Whether the page or folder is sent to the channel: by its own choice, else by that of the folders above.
  function sentTo(values, channel) {
    const value = own(values, channel.name);
    if (value === undefined || value === null) return !!(channel.inherited && channel.inherited.sent);
    return value !== false;
  }

  /**
   * chooser(values, channel, opts): the choice of a channel for a page or a folder (values: its metadata, changed in
   * place): whether it is sent, and the values of the fields of the channel where it is.
   *   opts: folder (true for a folder), onChange() after every change, suggest(channel, field) where the AI service
   *   suggests the values of the fields the channel says what to suggest for (a page only): resolves to {value} or
   *   null; propose: the fields of the page the values the plugin proposes go into (see proposalParts).
   */
  function chooser(values, channel, opts) {
    const inherited = channel.inherited || { sent: false };
    const box = h('div', { class: 'channel stack', 'data-channel': channel.name });
    const changed = () => opts.onChange && opts.onChange();
    const mode = () => {
      const value = own(values, channel.name);
      return value === undefined || value === null ? '' : value === false ? 'stop' : 'send';
    };
    function draw() {
      const current = mode();
      const from = inherited.from ? inherited.from.replace(/\/$/, '') : '';
      const folderName = from ? from.slice(from.lastIndexOf('/') + 1) || from : '';
      const asAbove = from
        ? inherited.sent
          ? t('As the folder {folder}: sent', { folder: folderName })
          : t('As the folder {folder}: not sent', { folder: folderName })
        : t('Not sent');
      const select = h(
        'select',
        { 'aria-label': title(channel), 'data-channel-choice': channel.name },
        h('option', { value: '', selected: current === '' }, asAbove),
        h('option', { value: 'send', selected: current === 'send' }, opts.folder ? t('Send its pages') : t('Send')),
        inherited.sent || current === 'stop'
          ? h(
              'option',
              { value: 'stop', selected: current === 'stop' },
              opts.folder ? t('Do not send its pages') : t('Do not send'),
            )
          : null,
      );
      select.addEventListener('change', () => {
        const picked = select.value;
        if (picked === '') setOwn(values, channel.name, undefined);
        else if (picked === 'stop') setOwn(values, channel.name, false);
        else if (!isObj(own(values, channel.name))) setOwn(values, channel.name, true);
        changed();
        draw();
      });
      const takes =
        channel.page_types && channel.page_types.length
          ? h(
              'small',
              { class: 'muted' },
              t('Takes pages of the types {types}.', { types: channel.page_types.join(', ') }),
            )
          : null;
      put(
        clear(box),
        h(
          'div',
          { class: 'row wrap channel-head' },
          h('strong', {}, icon('plugin'), title(channel)),
          select,
          opts.folder ? takes : null,
        ),
        channel.description ? h('small', { class: 'muted' }, text(channel, channel.description)) : null,
        opts.folder ? feedLine(channel) : null,
        sentTo(values, channel) ? fields() : null,
        opts.folder
          ? null
          : noteLine(channel, channel.note, opts.onSheet && (() => opts.onSheet(channel)), opts.propose),
      );
    }
    // The fields of the channel: each with the value of its own, or empty for that of the folders above.
    function fields() {
      const defs = channel.fields || [];
      if (!defs.length) return null;
      const above = inherited.fields || {};
      return h(
        'div',
        { class: 'grid-2 channel-fields' },
        defs.map((field) => {
          const value = isObj(own(values, channel.name)) ? own(values, channel.name)[field.name] : undefined;
          const given = value === undefined || value === null ? '' : String(value);
          const label = text(channel, field.label || field.name) + (field.required ? ' *' : '');
          const inheritedValue = above[field.name] || '';
          const shown = (v) => (field.type === 'boolean' ? (v === 'true' ? t('yes') : t('no')) : text(channel, v));
          const placeholder = inheritedValue
            ? t('As above: {value}', { value: shown(inheritedValue) })
            : field.default
              ? t('Default: {value}', { value: shown(field.default) })
              : '';
          const data = { 'data-channel-field': field.name, 'aria-label': label };
          let input;
          if (field.type === 'select' || field.type === 'boolean') {
            const options = field.type === 'boolean' ? ['true', 'false'] : field.options || [];
            input = h(
              'select',
              data,
              h('option', { value: '' }, placeholder || '—'),
              options.map((option) => h('option', { value: option, selected: option === given }, shown(option))),
            );
          } else if (field.type === 'textarea') {
            input = h('textarea', { ...data, rows: 3, placeholder }, given);
          } else {
            input = h('input', { type: 'text', ...data, value: given, placeholder, autocomplete: 'off' });
          }
          const update = () => {
            const kept = isObj(own(values, channel.name)) ? { ...own(values, channel.name) } : {};
            const v = field.type === 'textarea' ? input.value.replace(/\s+$/, '') : input.value.trim();
            if (v) kept[field.name] = v;
            else delete kept[field.name];
            setOwn(values, channel.name, Object.keys(kept).length ? kept : true);
            changed();
          };
          input.addEventListener(input.tagName === 'SELECT' ? 'change' : 'input', update);
          const ask = suggestButton(channel, field, opts, (suggested) => {
            input.value = suggested;
            update();
            input.focus();
          });
          return h(
            'label',
            { class: 'stack' },
            label,
            ask ? h('div', { class: 'row channel-input' }, input, ask) : input,
            field.help ? h('small', { class: 'muted' }, text(channel, field.help)) : null,
          );
        }),
      );
    }
    draw();
    return box;
  }

  // The button beside a field of a channel that has the AI service suggest its value (opts.suggest(channel, field), see
  // chooser), which apply(value) puts in the field; null where the channel suggests nothing for it, or for a folder.
  function suggestButton(channel, field, opts, apply) {
    if (!opts.suggest || !field.suggest || opts.folder) return null;
    return h(
      'button',
      {
        type: 'button',
        class: 'btn small',
        'data-act': 'suggest',
        title: t('The AI service suggests it from the texts of the page'),
        'aria-label': t('Suggest “{field}”', { field: text(channel, field.label || field.name) }),
        onclick: async () => {
          const answer = await opts.suggest(channel, field);
          if (!answer) return;
          if (answer.value) apply(answer.value);
          else ui.toast(t('The texts of the page say nothing that fits.'), 'info');
        },
      },
      icon('ai'),
      t('Suggest'),
    );
  }

  // The channels a page is sent to, in words.
  function summaryOf(values, channels) {
    const sent = channels.filter((c) => sentTo(values, c)).map(title);
    return sent.length ? t('sent to {channels}', { channels: sent.join(', ') }) : t('not sent');
  }

  /**
   * section(values, opts): the channels of a page as a section of its form (values: its metadata, changed in place);
   * nothing where the site has no channel that takes the page.
   *   opts: site (its name), path (the resource path of the page), title (of the page), onChange(), page() the texts
   *   of the page as the form has them (for the AI service), propose: its fields, for the values the plugins propose
   *   (see proposalParts).
   */
  function section(values, opts) {
    const details = h('details', { class: 'section channels-section', 'data-section': 'channels', hidden: true });
    const site = state.sites.find((s) => s.name === opts.site);
    if (!site || !(site.channels || []).length) return details;
    const load = (keepOpen) =>
      api
        .channels(opts.site, opts.path)
        .then((answer) => draw(answer, keepOpen))
        .catch(() => {}); // the rest of the form works without it
    function draw(answer, keepOpen) {
      const list = answer.channels.filter((c) => c.takes || own(values, c.name) !== undefined);
      if (!list.length) return;
      const summary = h('small', { class: 'muted' }, ' ', summaryOf(values, list));
      const onSheet = (channel) => sheet(opts.site, channel, channel.note, { path: opts.path, title: opts.title });
      const suggest =
        opts.page && C.ai && C.ai.can(site, 'channels')
          ? (channel, field) =>
              C.ai.run(t('Suggesting with the AI service'), (signal) =>
                api.aiSuggest({ path: opts.path, channel: channel.name, field: field.name, page: opts.page() }, signal),
              )
          : null;
      put(
        clear(details),
        h('summary', {}, icon('plugin'), t('Channels'), summary),
        h(
          'p',
          { class: 'muted small' },
          t(
            'Places outside Camus the page goes to once it is published, such as calendars of the region or a ticket shop. A folder can send all its pages.',
          ),
        ),
        list.map((channel) =>
          chooser(values, channel, {
            onSheet,
            suggest,
            propose: opts.propose,
            onChange: () => {
              summary.textContent = ' ' + summaryOf(values, list);
              if (opts.onChange) opts.onChange();
            },
          }),
        ),
      );
      details.hidden = false;
      details.open = keepOpen || list.some((c) => sentTo(values, c) || c.note);
    }
    load(false);
    C.onNotes(details, opts.site, opts.path, () => load(true)); // an action in the line of the plugins, or the sheet
    return details;
  }

  /**
   * dialog(site, dir): the channels of a folder of the content (dir: its path in the site), saved in its metadata.
   * Resolves true once saved.
   */
  async function dialog(site, dir) {
    let answer, meta;
    try {
      [answer, meta] = await Promise.all([
        api.channels(site.name, C.joinPath(site.root, dir)),
        api.meta(site.name, dir),
      ]);
    } catch (e) {
      ui.reportError(e, t('Channels'));
      return false;
    }
    const values = { ...meta.meta };
    let touched = false;
    const msg = h('div', { class: 'banner error', role: 'alert', hidden: true });
    const dlg = ui.modal({
      title: t('Channels of the folder {folder}', { folder: dir }),
      wide: true,
      content: [
        h(
          'p',
          { class: 'muted' },
          t(
            'The pages of the folder and the folders in it go to these places outside Camus once they are published, as far as they are of a type the place takes, unless a page or a folder in it says otherwise.',
          ),
        ),
        answer.channels.length
          ? h(
              'div',
              { class: 'stack', 'data-section': 'folder-channels' },
              answer.channels.map((channel) =>
                chooser(values, channel, { folder: true, onChange: () => (touched = true) }),
              ),
            )
          : h('p', { class: 'muted' }, t('The site uses no channel.')),
        msg,
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(false) },
        {
          label: t('Save'),
          kind: 'primary',
          onClick: async (close) => {
            if (!touched) return close(false);
            msg.hidden = true;
            try {
              await api.saveMeta(site.name, dir, values, meta.version);
              close(true);
            } catch (e) {
              put(clear(msg), e.message);
              msg.hidden = false;
            }
          },
        },
      ],
    });
    const saved = await dlg.closed;
    if (saved) ui.toast(t('Saved. It goes live when you publish.'), 'success');
    return !!saved;
  }

  /**
   * overview(site): the pages of the site sent to its channels in the live release, and those a channel noted
   * something on, as a table: a column for each channel with how far the page got there.
   */
  function overview(site) {
    const box = h(
      'section',
      { class: 'card channels-overview', 'data-card': 'channels' },
      h('header', { class: 'card-head' }, h('h3', {}, icon('plugin'), t('Channels'))),
      h('p', { class: 'muted' }, t('Loading …')),
    );
    const head = box.firstChild;
    const load = () =>
      api
        .channelsOverview(site.name)
        .then(draw)
        .catch((e) => put(clear(box), head, h('p', { class: 'error-msg' }, e.message)));
    function draw(answer) {
      const channels = answer.channels;
      const pages = answer.pages;
      const body = !pages.length
        ? h(
            'p',
            { class: 'muted' },
            t('No page is sent to a channel yet. The editor of a page, or the content of a folder, chooses them.'),
          )
        : h(
            'div',
            { class: 'table-wrap' },
            h(
              'table',
              { class: 'table' },
              h(
                'thead',
                {},
                h(
                  'tr',
                  {},
                  h('th', {}, t('Page')),
                  channels.map((channel) => h('th', {}, title(channel), resendButton(site, channel, load))),
                ),
              ),
              h(
                'tbody',
                {},
                pages.map((page) =>
                  h(
                    'tr',
                    { 'data-address': page.address },
                    h(
                      'td',
                      {},
                      page.path
                        ? h('a', { href: '#/edit' + page.path }, page.title || page.address)
                        : h('span', { class: 'muted' }, page.address),
                      h('div', { class: 'muted small' }, page.address),
                    ),
                    channels.map((channel) => cell(site, channel, page, load)),
                  ),
                ),
              ),
            ),
          );
      put(
        clear(box),
        head,
        h(
          'p',
          { class: 'muted small' },
          t(
            'The pages sent to the channels in the live release, and those a channel noted something on: what is to do, refused and failed are hints and tasks as well.',
          ),
        ),
        channels.map(feedLine),
        body,
      );
    }
    load();
    return box;
  }

  // The button that sends the channel every page sent to it once more, so that it notes them anew, as it works now:
  // after its program or its profile changed (the buttons that fit, the fields of its sheet). For who publishes the
  // site; after: the overview anew, once the channel had a moment to answer.
  function resendButton(site, channel, after) {
    if (!site.publishes) return null;
    return h(
      'div',
      {},
      h(
        'button',
        {
          type: 'button',
          class: 'btn small',
          'data-act': 'resend',
          'data-channel': channel.name,
          onclick: async (e) => {
            const button = e.currentTarget;
            const ok = await ui.confirmDialog({
              title: title(channel),
              message: t(
                'Send every page sent to {channel} once more? It notes them anew, as it works now: after its program or its profile changed, say. A channel that hands pages over by itself hands them over again.',
                { channel: title(channel) },
              ),
              confirmLabel: t('Send again'),
            });
            if (!ok) return;
            await ui.busy(button, async () => {
              try {
                await api.resendChannel(site.name, channel.name);
                ui.toast(
                  t('Sent again: the notes change as soon as {channel} answers.', { channel: title(channel) }),
                  'success',
                );
                setTimeout(() => button.isConnected && after(), 3000); // still shown
              } catch (err) {
                ui.reportError(err, title(channel));
              }
            });
          },
        },
        t('Send again …'),
      ),
    );
  }

  // A page and a channel in the overview: whether it is sent, with the values of the fields, and the note, with what
  // to enter by hand where it has a sheet; a publisher drops the note of a page no longer sent (after: the overview
  // anew).
  function cell(site, channel, page, after) {
    const value = page.channels[channel.name];
    if (!value) return h('td', { class: 'muted' }, '–');
    const link = value.note && /^https?:\/\//.test(value.note.link || '') ? value.note.link : '';
    const fields = Object.entries(value.fields || {})
      .map(([k, v]) => {
        const def = (channel.fields || []).find((f) => f.name === k);
        return text(channel, (def && def.label) || k) + ': ' + text(channel, v);
      })
      .join(' · ');
    return h(
      'td',
      { 'data-channel': channel.name, 'data-sent': value.sent ? 'true' : 'false' },
      value.note ? stateChip(channel, value.note) : h('span', { class: 'chip' }, t('sent')),
      value.sent ? null : h('div', { class: 'muted small' }, value.over ? t('over') : t('no longer sent')),
      fields ? h('div', { class: 'muted small' }, fields) : null,
      value.note && value.note.text ? h('div', { class: 'small' }, text(channel, value.note.text)) : null,
      link ? h('a', { class: 'small', href: link, target: '_blank', rel: 'noopener' }, t('Open there')) : null,
      sheetButton(value.note, () =>
        sheet(site.name, channel, value.note, { path: page.path, title: page.title || page.address, after }),
      ),
      value.note && !value.sent && site.publishes
        ? h(
            'div',
            {},
            h(
              'button',
              {
                type: 'button',
                class: 'btn small',
                'data-act': 'forget-note',
                onclick: async (e) => {
                  const button = e.currentTarget; // gone from the event once it waited
                  const ok = await ui.confirmDialog({
                    title: title(channel),
                    message: t(
                      'Drop what {channel} noted on {page}? Do so once it is taken out there, or never was there.',
                      { channel: title(channel), page: page.title || page.address },
                    ),
                    confirmLabel: t('Drop'),
                  });
                  if (!ok) return;
                  await ui.busy(button, async () => {
                    try {
                      await api.forgetChannelNote(site.name, channel.name, page.address);
                      after();
                    } catch (err) {
                      ui.reportError(err, title(channel));
                    }
                  });
                },
              },
              t('Drop the note'),
            ),
          )
        : null,
    );
  }

  // What a hint of the kind channel (see hints.js) says: its label, and its detail.
  function hintLabel(channel) {
    switch (channel && channel.state) {
      case 'todo':
        return t('{channel}: to do', { channel: title(channel) });
      case 'rejected':
        return t('{channel}: refused', { channel: title(channel) });
      default:
        return t('{channel}: failed', { channel: title(channel) });
    }
  }
  function hintDetail(channel) {
    if (!channel) return null;
    const link = /^https?:\/\//.test(channel.link || '') ? channel.link : '';
    return h(
      'span',
      {},
      channel.text ? text(channel, channel.text) : '',
      link ? [' ', h('a', { href: link, target: '_blank', rel: 'noopener' }, t('Open there'))] : null,
    );
  }

  C.channels = { section, dialog, overview, sheet, chooser, stateChip, noteParts, hintLabel, hintDetail, title };
})();
