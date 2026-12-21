// The AI assistance in the editorial UI (see ai_api.go): what a site can use it for (site.ai), the dialog that waits
// for an answer of the AI service (with a model on a machine of one's own that may take minutes) and can give up on it,
// and the menu of a text field of the form that writes and revises its text. Nothing the service suggests is saved by
// itself: a suggestion goes into the field once the editor takes it, and from there into the draft.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, icon, put, t, ui } = C;

  // can says whether a site (or the library) uses the AI service for a function: translate, write, describe, focus.
  const can = (site, fn) => !!(site && Array.isArray(site.ai) && site.ai.includes(fn));

  // run shows a dialog while call(signal) waits for the AI service; "Cancel" (or closing the dialog) gives up on it.
  // Resolves to the answer, or null when it was given up on or failed (the error is reported).
  async function run(title, call) {
    const controller = new AbortController();
    const dlg = ui.modal({
      title,
      persistent: true,
      content: [
        h(
          'p',
          { class: 'ai-wait', role: 'status' },
          h('span', { class: 'ai-spinner', 'aria-hidden': 'true' }),
          t('The AI service is working on it …'),
        ),
        h('p', { class: 'muted small' }, t('With a model on a machine of your own this can take a few minutes.')),
      ],
      actions: [{ label: t('Cancel'), onClick: (close) => close(null) }],
    });
    dlg.closed.then(() => controller.abort());
    try {
      return await call(controller.signal);
    } catch (e) {
      if (!controller.signal.aborted) ui.reportError(e, title);
      return null;
    } finally {
      dlg.close(null);
    }
  }

  // The kinds of field a text is written for, by the type of the field.
  const KINDS = { text: 'line', textarea: 'plain', blocks: 'markdown' };

  // The ways of writing and revising the text of a field, as far as they fit it: a teaser and a description for
  // search engines come from the texts of the whole page, for the fields with those names.
  function actionsFor(field) {
    const actions = [];
    if (field.type !== 'text') actions.push(['draft', t('Write from notes …')]);
    actions.push(['improve', t('Improve')], ['shorten', t('Shorten')]);
    if (field.name === 'teaser' || field.name === 'intro') actions.push(['teaser', t('Write a teaser from the page')]);
    if (field.name === 'description') actions.push(['description', t('Write a description from the page')]);
    actions.push(['ask', t('Revise as I say …')]);
    return actions;
  }

  // ask asks the editor for what the service is to work from (the notes of a draft) or to do (instructions); null
  // when the editor cancels.
  async function ask(action, text) {
    const notes = action === 'draft';
    const input = h('textarea', {
      rows: notes ? 8 : 3,
      value: notes ? text : '',
      'aria-label': notes ? t('Notes') : t('What should change?'),
      placeholder: notes
        ? t('Keywords, facts, a rough version: whatever the text is to say.')
        : t('e.g. friendlier, for children, in the first person'),
    });
    const extra = notes ? h('input', { type: 'text', 'aria-label': t('How should it be written? (optional)') }) : null;
    const answer = await ui.modal({
      title: notes ? t('Write from notes') : t('Revise as I say'),
      wide: notes,
      content: [
        h('label', { class: 'stack' }, notes ? t('Notes') : t('What should change?'), input),
        extra ? h('label', { class: 'stack' }, t('How should it be written? (optional)'), extra) : null,
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(null) },
        {
          label: t('Write'),
          kind: 'primary',
          onClick: (close) =>
            input.value.trim() ? close({ text: input.value, instructions: extra ? extra.value : '' }) : input.focus(),
        },
      ],
    }).closed;
    return answer;
  }

  // review shows a suggestion beside the text it replaces: "Use it" resolves to the suggestion (as the editor may have
  // changed it), anything else to null. max: the most characters the text may have, counted below it (0: none).
  async function review(before, suggestion, field, max = 0) {
    const multiline = field.type !== 'text';
    const input = multiline
      ? h('textarea', { rows: field.type === 'blocks' ? 12 : 4, value: suggestion, 'aria-label': t('Suggestion') })
      : h('input', { type: 'text', value: suggestion, 'aria-label': t('Suggestion') });
    const counter = max ? h('p', { class: 'muted small', 'data-count': '' }) : null;
    const count = () => {
      const counts = { count: [...input.value].length, max };
      counter.textContent = t('{count} of at most {max} characters', counts);
      counter.classList.toggle('warning-msg', counts.count > max);
    };
    if (counter) {
      count();
      input.addEventListener('input', count);
    }
    return ui.modal({
      title: t('Suggestion of the AI service'),
      wide: multiline,
      content: [
        before.trim()
          ? h('details', { class: 'ai-before' }, h('summary', {}, t('The text now')), h('pre', {}, before))
          : null,
        h('label', { class: 'stack' }, t('Suggestion'), input),
        counter,
        h('p', { class: 'muted small' }, t('Check it before you use it: the AI service can be wrong.')),
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(null) },
        { label: t('Use it'), kind: 'primary', onClick: (close) => close(input.value) },
      ],
    }).closed;
  }

  // replaceText puts text into an input or a textarea as if the editor had typed it: the browser can undo it, and the
  // form takes the change. Running text (js/blockfield.js) takes it as its value and draws its blocks anew.
  function replaceText(el, text) {
    if (typeof el.select !== 'function') {
      el.value = text;
      return;
    }
    el.focus();
    el.select();
    const typed =
      document.execCommand &&
      document.queryCommandSupported &&
      document.queryCommandSupported('insertText') &&
      document.execCommand('insertText', false, text);
    if (!typed) {
      el.value = text;
      el.dispatchEvent(new Event('input', { bubbles: true }));
    }
  }

  // writeMenu is the menu of a text field of the form: field is its definition, input() the input or textarea that
  // holds its text, ai what the form knows for it (ctx.ai: the page and its texts).
  function writeMenu(field, input, ai) {
    const write = async (action) => {
      const el = input();
      if (!el) return;
      let text = el.value;
      let instructions = '';
      if (action === 'draft' || action === 'ask') {
        const answer = await ask(action, text);
        if (!answer) return;
        if (action === 'draft') text = answer.text;
        instructions = action === 'ask' ? answer.text : answer.instructions;
      } else if ((action === 'improve' || action === 'shorten') && !text.trim()) {
        ui.toast(t('The field is empty: there is nothing to revise.'), 'info');
        return;
      }
      const body = {
        path: ai.path,
        action: action === 'ask' ? 'improve' : action,
        field: KINDS[field.type] || 'line',
        text,
        page: action === 'teaser' || action === 'description' ? ai.page() : '',
        instructions,
      };
      const out = await run(t('Writing with the AI service'), (signal) => api.aiWrite(body, signal));
      if (!out) return;
      const taken = await review(el.value, out.text, field);
      if (taken !== null && taken !== undefined) replaceText(el, taken);
    };
    return ui.menu(
      t('Write with the AI service'),
      actionsFor(field).map(([id, label]) => ({ id: 'ai-' + id, label, onClick: () => write(id) })),
      { icon: 'ai', id: 'ai-write', class: 'ai-menu' },
    );
  }

  // sheetMenu is the menu of a text of the sheet of a channel (entry: see plugin.SheetEntry in the protocol of the
  // plugins): it has the text written anew as the channel asks, improved, shortened or revised as the editor says, and
  // shows the suggestion beside it; a revised text can be undone. opts: write(action, instructions, signal) resolves
  // to {text, value}; keep(text, value) keeps the text the editor took for the value it was written for ("": undo).
  function sheetMenu(entry, opts) {
    const now = entry.revised || entry.text || entry.value || '';
    const write = async (action) => {
      let instructions = '';
      if (action === 'revise') {
        const answer = await ask('ask', now);
        if (!answer) return;
        instructions = answer.text;
      }
      const out = await run(t('Writing with the AI service'), (signal) => opts.write(action, instructions, signal));
      if (!out) return;
      const taken = await review(now, out.text, { type: 'textarea' }, entry.max || 0);
      if (taken && taken.trim()) await opts.keep(taken, out.value);
    };
    const items = [];
    if (entry.write)
      items.push({ id: 'write', label: t('Write anew as the channel asks'), onClick: () => write('write') });
    items.push(
      { id: 'improve', label: t('Improve'), onClick: () => write('improve') },
      { id: 'shorten', label: t('Shorten'), onClick: () => write('shorten') },
      { id: 'revise', label: t('Revise as I say …'), onClick: () => write('revise') },
    );
    if (entry.revised) {
      items.push({ id: 'undo', label: t('Undo the revision'), onClick: () => opts.keep('', entry.value) });
    }
    return ui.menu(t('Write with the AI service'), items, { icon: 'ai', id: 'ai-sheet', class: 'ai-menu' });
  }

  // pageText is what the service is told of a page for a teaser or a description: its title and its texts (not its
  // links, folders or settings), at most about 20,000 characters.
  function pageText(page) {
    const out = [];
    const walk = (value) => {
      if (typeof value === 'string') {
        const text = value.trim();
        if (text.length > 1 && !/^(ref|lib):\/|^\/|^https?:\/\/|^\d{4}-\d{2}-\d{2}/.test(text)) out.push(text);
      } else if (Array.isArray(value)) value.forEach(walk);
      else if (value && typeof value === 'object') Object.values(value).forEach(walk);
    };
    if (page.title) out.push(page.title);
    walk(page.fields);
    if (page.meta) walk(page.meta.description);
    return out.join('\n\n').slice(0, 20000);
  }

  // ---- The help assistant ------------------------------------------------------------------------------------------
  // A panel at the side of the window with a conversation with the help assistant (see ai_help.go), which answers from
  // the editorial handbook, and from the site the editor works on where it asks for that (site.ai: help). Where the
  // site asks for it (site.ai: create), it makes a page when the editor tells it to: it shows the page it proposes, and
  // the editor creates it with a click, the way "New page" does, or says what to change (see ai_create.go). Where it
  // asks for the tools (site.ai: tools), the assistant works with the tools of the MCP server instead: the panel shows
  // what it read and did, and each change it is to make, which the editor allows or not (see ai_tools.go). The
  // conversation belongs to this tab: each question takes the turns before it along.

  // {role: 'user' | 'assistant', text, sources, pages, failed}; asks: the text asks the editor about the page they
  // want; a proposed page besides: proposal, site (its name), state (proposed, creating, created, discarded, replaced:
  // by a later proposal) and, once it is created, menuError. With the tools: steps (the tools that ran), wait (the
  // change that waits for the editor) with decided (allowed, declined, passed: by the next message), and ask (the
  // question as it was asked, which the decision goes back with); continued: the answer goes on after a decision.
  const conversation = [];
  // what it is about: working in the editorial UI (from the handbook), or, for administrators, running and extending
  // Camus (from every document of Camus)
  let scope = 'editing';
  let panel = null;
  let running = null; // the AbortController of the answer being written

  // where tells the assistant where the editor is: the area, the site, the page or folder that is open (and the type
  // of the page in the editor), and the errors the UI showed last.
  function where() {
    const [view, ...rest] = location.hash.replace(/^#\/?/, '').split('?')[0].split('/');
    const out = { view: view || '', site: '', path: '', type: '', problems: ui.recentErrors() };
    const site = C.currentSite && C.currentSite();
    if (site) out.site = site.name;
    const tail = rest.map((part) => decodeURIComponent(part));
    if (view === 'edit' || view === 'history') {
      out.path = '/' + tail.join('/');
      const editing = C.state.editing;
      if (editing && editing.path === out.path) {
        out.type = editing.type;
        out.site = editing.site || out.site;
      }
    } else if ((view === 'content' || view === 'media') && tail.length) {
      out.site = tail[0];
      out.path = '/' + tail.slice(1).join('/');
    }
    return out;
  }

  // inline writes a line of an answer: **bold**, `code` and links (to a view of the UI, #/…, or to a web address)
  // become elements, everything else stays text.
  function inline(text) {
    const out = [];
    const marks = /\*\*([^*]+)\*\*|`([^`]+)`|\[([^\]]+)\]\(([^)\s]+)\)/g;
    let at = 0;
    for (const mark of text.matchAll(marks)) {
      if (mark.index > at) out.push(text.slice(at, mark.index));
      if (mark[1] !== undefined) out.push(h('strong', {}, mark[1]));
      else if (mark[2] !== undefined) out.push(h('code', {}, mark[2]));
      else if (/^#\//.test(mark[4])) out.push(h('a', { href: mark[4] }, mark[3]));
      else if (/^https?:\/\//.test(mark[4]))
        out.push(h('a', { href: mark[4], target: '_blank', rel: 'noopener' }, mark[3]));
      else out.push(mark[3]);
      at = mark.index + mark[0].length;
    }
    if (at < text.length) out.push(text.slice(at));
    return out;
  }

  // codeBlock shows the lines of a code block as they are, their indentation kept (YAML needs it), with a button that
  // copies them.
  function codeBlock(lines) {
    const code = lines.join('\n').replace(/\s+$/, '');
    return h(
      'div',
      { class: 'help-code' },
      h('pre', {}, h('code', {}, code)),
      h(
        'button',
        {
          type: 'button',
          class: 'icon',
          title: t('Copy'),
          'aria-label': t('Copy'),
          onclick: async () => {
            if (await C.copyText(code)) ui.toast(t('Copied.'), 'success');
          },
        },
        icon('copy'),
      ),
    );
  }

  // answer writes an answer of the assistant: paragraphs, lists (- … or 1. …), headings (### …) and code blocks (```),
  // with inline marks.
  function answer(text) {
    const blocks = [];
    let list = null;
    let code = null; // the lines of the code block that is open
    for (const raw of text.split('\n')) {
      if (/^\s*```/.test(raw)) {
        if (code) blocks.push(codeBlock(code));
        code = code ? null : [];
        list = null;
        continue;
      }
      if (code) {
        code.push(raw);
        continue;
      }
      const line = raw.trim();
      const bullet = /^[-*] (.*)$/.exec(line);
      const numbered = /^\d+[.)] (.*)$/.exec(line);
      if (bullet || numbered) {
        const kind = bullet ? 'ul' : 'ol';
        if (!list || list.localName !== kind) blocks.push((list = h(kind, {})));
        list.append(h('li', {}, inline((bullet || numbered)[1])));
        continue;
      }
      list = null;
      if (!line) continue;
      const heading = /^#{1,4} (.*)$/.exec(line);
      blocks.push(heading ? h('p', {}, h('strong', {}, inline(heading[1]))) : h('p', {}, inline(line)));
    }
    if (code) blocks.push(codeBlock(code)); // still being written
    return blocks;
  }

  const EXAMPLES = {
    editing: () => [
      t('How do I create a new page?'),
      t('Why do I not see my change on the website?'),
      t('How do I translate a page?'),
    ],
    operations: () => [
      t('How do I set up signing in with Google?'),
      t('How do I switch on the four-eyes approval?'),
      t('Which settings does the AI plugin take?'),
    ],
  };

  // knowsSite says whether the assistant knows the site the editor works on (for questions about working with it), and
  // creates whether it makes pages of it.
  const knowsSite = () => scope === 'editing' && can(C.currentSite && C.currentSite(), 'help');
  // works says whether it works with the tools on the site, which take the place of proposing pages
  const works = () => scope === 'editing' && can(C.currentSite && C.currentSite(), 'tools');
  const creates = () => !works() && scope === 'editing' && can(C.currentSite && C.currentSite(), 'create');

  // ---- The tools (see ai_tools.go) ---------------------------------------------------------------------------------

  // pageLink is a link to a page the arguments of a tool name, in the editor; null where they name none.
  function pageLink(args) {
    if (!args || typeof args.path !== 'string' || !args.path) return null;
    const path = '/' + args.path.replace(/^\/+/, '');
    return h('a', { href: '#/edit' + path }, path);
  }

  // what publishing names: whole sites, or files and folders
  const publishTarget = (args) =>
    [...(Array.isArray(args.sites) ? args.sites : []), ...(Array.isArray(args.paths) ? args.paths : [])].join(', ');

  // pathText is a page, a file or a folder a tool names: a page as a link to its editor, anything else as its path.
  function pathText(given) {
    if (typeof given !== 'string' || !given) return null;
    return /\.ya?ml$/.test(given) ? pageLink({ path: given }) : h('code', {}, given);
  }

  // the files a tool describes
  const filesOf = (args) => (Array.isArray(args.paths) ? args.paths : []).join(', ');

  // STEPS say what each tool did, from its arguments (args), the link to the page they name (page) and the step.
  const STEPS = {
    list_sites: () => t('Looked at the site'),
    describe_site: () => t('Looked at the types of the site'),
    list_pages: (args) =>
      args.folder ? t('Listed the pages in {folder}', { folder: args.folder }) : t('Listed the pages'),
    read_page: (args, page) => [t('Read:'), ' ', page],
    search: (args) => t('Searched for “{query}”', { query: args.query || '' }),
    list_media: () => t('Listed the files'),
    list_drafts: () => t('Listed your drafts'),
    list_changes: () => t('Listed what is not live yet'),
    create_page: (args, page) => [t('Created:'), ' ', page],
    update_page: (args, page) => [args.draft === false ? t('Saved:') : t('Wrote into your draft:'), ' ', page],
    change_fields: (args, page) => [
      args.draft === false ? t('Changed and saved:') : t('Changed in your draft:'),
      ' ',
      page,
    ],
    save_draft: (args, page) => [t('Saved your draft:'), ' ', page],
    discard_draft: (args, page) => [t('Discarded your draft:'), ' ', page],
    create_translation: (args, page) => [
      t('Made the translation ({language}):', { language: args.language || '' }),
      ' ',
      page,
    ],
    publish: (args, page, step) => {
      const what = publishTarget(args);
      if (step.done === 'checked' || args.dry_run) return t('Checked what would go live: {what}', { what });
      if (step.done === 'submitted') return t('Submitted for approval: {what}', { what });
      if (step.done === 'scheduled') return t('Scheduled to go live: {what}', { what });
      return t('Published: {what}', { what });
    },
    page_history: (args, page) => [t('Looked at the history of:'), ' ', page],
    read_menu: () => t('Read the menu'),
    list_tasks: () => t('Listed the tasks'),
    list_requests: () => t('Listed the requests for approval'),
    list_trash: () => t('Looked into the trash'),
    restore_page: (args, page) => [t('Brought an earlier state into your draft:'), ' ', page],
    delete: (args) => [
      args.dry_run ? t('Checked what deleting would take along:') : t('Deleted:'),
      ' ',
      pathText(args.path),
    ],
    move: (args) =>
      args.dry_run
        ? t('Checked moving {from} to {to}', { from: args.from || '', to: args.to || '' })
        : t('Moved {from} to {to}', { from: args.from || '', to: args.to || '' }),
    copy: (args) =>
      args.dry_run
        ? t('Checked copying {from} to {to}', { from: args.from || '', to: args.to || '' })
        : t('Copied {from} to {to}', { from: args.from || '', to: args.to || '' }),
    upload_file: (args) => t('Uploaded {path}', { path: args.path || '' }),
    set_file_meta: (args) => t('Described the files: {paths}', { paths: filesOf(args) }),
    restore_deleted: () => t('Brought back from the trash'),
    change_menu: (args) =>
      args.draft === false ? t('Changed and saved the menu') : t('Changed the menu in your draft'),
    create_task: (args) => t('Created the task “{title}”', { title: args.title || '' }),
    comment_task: () => t('Commented a task'),
    change_task: () => t('Changed a task'),
    withdraw_request: () => t('Withdrew a request for approval'),
  };

  // stepLabel says what a tool that ran did, as a line of the steps of an answer.
  function stepLabel(step) {
    const label = STEPS[step.tool];
    const args = step.arguments || {};
    return label ? label(args, pageLink(args), step) : t('Used the tool {tool}', { tool: step.tool });
  }

  // stepList shows the tools that ran for an answer, each with what became of it.
  function stepList(steps) {
    return h(
      'ul',
      { class: 'help-steps' },
      steps.map((step) =>
        h(
          'li',
          { class: [step.error && 'failed', step.declined && 'declined'], 'data-tool': step.tool },
          stepLabel(step),
          step.declined ? [' · ', t('not allowed')] : null,
          step.error ? h('span', { class: 'help-problem' }, ' · ', api.message(step.error)) : null,
        ),
      ),
    );
  }

  // WAITS say what each tool that waits for the editor is to do, from its arguments (args) and the link to the page
  // they name (page).
  const WAITS = {
    create_page: (args, page) => [t('Create the page:'), ' ', page],
    update_page: (args, page) => [t('Write the page:'), ' ', page],
    change_fields: (args, page) => [t('Change values of:'), ' ', page],
    save_draft: (args, page) => [t('Save your draft of:'), ' ', page],
    discard_draft: (args, page) => [t('Discard your draft of:'), ' ', page],
    create_translation: (args, page) => [
      t('Make the translation ({language}) of:', { language: args.language || '' }),
      ' ',
      page,
    ],
    publish: (args) =>
      args.live_at
        ? t('Publish {what} at {time}', { what: publishTarget(args), time: args.live_at })
        : t('Publish {what}', { what: publishTarget(args) }),
    restore_page: (args, page) => [t('Bring an earlier state into your draft of:'), ' ', page],
    delete: (args) => [t('Delete:'), ' ', pathText(args.path)],
    move: (args) => t('Move {from} to {to}', { from: args.from || '', to: args.to || '' }),
    copy: (args) => t('Copy {from} to {to}', { from: args.from || '', to: args.to || '' }),
    upload_file: (args) => t('Upload the file {path}', { path: args.path || '' }),
    set_file_meta: (args) => t('Describe the files: {paths}', { paths: filesOf(args) }),
    restore_deleted: () => t('Bring back from the trash what was deleted'),
    change_menu: () => t('Change the menu'),
    create_task: (args) => t('Create the task “{title}”', { title: args.title || '' }),
    comment_task: () => t('Comment a task'),
    change_task: () => t('Change a task'),
    withdraw_request: () => t('Withdraw a request for approval'),
  };

  // waitLabel says what the tool that waits for the editor is to do.
  function waitLabel(wait) {
    const label = WAITS[wait.tool];
    const args = wait.arguments || {};
    return label ? label(args, pageLink(args)) : t('Use the tool {tool}', { tool: wait.tool });
  }

  // plainValue is a value a tool is to write, as a line of text.
  const plainValue = (value) =>
    typeof value === 'string' ? value : value === undefined ? '' : JSON.stringify(value, null, 1);

  // IMAGE_TYPES are the kinds of image whose upload the card shows as a picture, by the ending of the file.
  const IMAGE_TYPES = {
    svg: 'image/svg+xml',
    png: 'image/png',
    jpg: 'image/jpeg',
    jpeg: 'image/jpeg',
    gif: 'image/gif',
    webp: 'image/webp',
    avif: 'image/avif',
  };

  // uploadDetails shows the file an upload is to put into the media, so that the editor sees it before they allow it:
  // the picture where it is one (an SVG the assistant drew, an image in base64), the text of a text file, the address
  // it is fetched from, and its alternative text. The picture is an img, which runs no script an SVG might hold.
  function uploadDetails(args) {
    const ending = String(args.path || '')
      .toLowerCase()
      .split('.')
      .pop();
    const type = IMAGE_TYPES[ending];
    const meta = args.meta || {};
    let source = '';
    if (type && args.text) source = 'data:' + type + ';charset=utf-8,' + encodeURIComponent(args.text);
    else if (type && args.content) source = 'data:' + type + ';base64,' + String(args.content).trim();
    const picture = source ? h('img', { class: 'help-upload', src: source, alt: meta.alt || '' }) : null;
    // a picture that takes the place of one is shown beside it, as it is now: a changed SVG above all
    const replaced =
      picture && args.replace && args.site
        ? h(
            'div',
            { class: 'help-replace' },
            h(
              'figure',
              {},
              h('img', {
                class: 'help-upload',
                src: api.previewURL(args.site, '/' + String(args.path).replace(/^\/+/, '')),
                alt: '',
              }),
              h('figcaption', { class: 'muted small' }, t('Before')),
            ),
            h('figure', {}, picture, h('figcaption', { class: 'muted small' }, t('After'))),
          )
        : null;
    return [
      replaced || picture,
      args.url ? h('p', { class: 'muted small' }, t('Fetched from {url}', { url: args.url })) : null,
      args.text
        ? h('details', {}, h('summary', {}, t('The file as text')), codeBlock(String(args.text).split('\n')))
        : null,
      meta.alt ? h('p', { class: 'muted small' }, t('Alternative text: {alt}', { alt: meta.alt })) : null,
    ];
  }

  // waitDetails shows what the tool that waits is to write: the values it changes, the page it writes, and where it
  // goes (the draft or the page itself); for any other tool, its arguments.
  function waitDetails(wait) {
    const args = wait.arguments || {};
    const intoDraft =
      args.draft === false
        ? h('p', { class: 'help-problem' }, t('It saves the page itself, not your draft.'))
        : h('p', { class: 'muted small' }, t('Into your draft: the page stays as it is until you save the draft.'));
    switch (wait.tool) {
      case 'change_fields':
        return [
          (Array.isArray(args.set) ? args.set : []).map((change) =>
            h(
              'div',
              { class: 'help-field', 'data-field': change.field },
              h('p', { class: 'muted small' }, change.field),
              change.remove
                ? h('p', {}, t('left out'))
                : answer(plainValue(change.list !== undefined ? change.list : change.value)),
            ),
          ),
          intoDraft,
        ];
      case 'update_page':
      case 'create_page':
        return [
          h('details', {}, h('summary', {}, t('The page as YAML')), codeBlock(String(args.yaml || '').split('\n'))),
          wait.tool === 'update_page' ? intoDraft : null,
        ];
      case 'publish':
        return args.message ? h('p', {}, args.message) : null;
      case 'restore_page':
        return intoDraft;
      case 'comment_task':
        return answer(String(args.text || ''));
      case 'delete':
        return h('p', { class: 'muted small' }, t('It goes into the trash, and stays live until the next publish.'));
      case 'upload_file':
        return uploadDetails(args);
      case 'save_draft':
      case 'discard_draft':
      case 'create_translation':
        return null;
    }
    return codeBlock(JSON.stringify(args, null, 2).split('\n'));
  }

  // waitCard shows the change the assistant is to make, with the buttons that allow it or not; then what the editor
  // decided.
  function waitCard(turn) {
    const wait = turn.wait;
    let end;
    switch (turn.decided) {
      case 'allowed':
        end = h('p', { class: 'help-done' }, t('Allowed.'));
        break;
      case 'declined':
        end = h('p', { class: 'muted small' }, t('Not allowed.'));
        break;
      case 'passed':
        end = h('p', { class: 'muted small' }, t('Not done: you wrote something else.'));
        break;
      default: {
        const action = (act, label, kind, run) =>
          h(
            'button',
            {
              type: 'button',
              class: ['btn small', kind],
              'data-act': act,
              disabled: !!running,
              onclick: () => decide(turn, run),
            },
            label,
          );
        end = [
          h(
            'div',
            { class: 'help-actions' },
            action('wait-allow', t('Allow'), 'primary', true),
            action('wait-decline', t('Decline'), '', false),
          ),
          h('p', { class: 'muted small' }, t('Or tell me what to change.')),
        ];
      }
    }
    return h(
      'div',
      { class: 'help-proposal help-wait', 'data-wait': wait.tool },
      h('p', {}, h('strong', {}, waitLabel(wait))),
      waitDetails(wait),
      end,
    );
  }

  // textOf is the text of what a label says (see stepLabel), for the history.
  const textOf = (label) =>
    (Array.isArray(label) ? label : [label]).map((part) => (part && part.textContent) || part || '').join('');

  // refreshEditor shows a page the assistant changed anew in the editor, where it is open there without changes.
  function refreshEditor(step) {
    const editing = C.state.editing;
    const path =
      step.arguments && typeof step.arguments.path === 'string' ? '/' + step.arguments.path.replace(/^\/+/, '') : '';
    if (editing && path && editing.path === path && !editing.changed) C.refresh();
  }

  // takeLine takes a line of an answer into the turn of the reply (see ai_help.go and ai_tools.go).
  function takeLine(reply, line) {
    if (line.sources && !reply.continued) reply.sources = line.sources;
    if (line.pages && !reply.continued) reply.pages = line.pages;
    if (line.delta) reply.text += line.delta;
    if (line.asks) reply.asks = true;
    if (line.step) {
      (reply.steps = reply.steps || []).push(line.step);
      if (line.step.writes && !line.step.error && !line.step.declined) refreshEditor(line.step);
    }
    if (line.wait) reply.wait = line.wait;
    if (line.error) {
      reply.failed = true;
      reply.text += (reply.text ? '\n\n' : '') + api.message(line.error);
    }
  }

  // failedWith writes what went wrong with a request into the turn of its reply; a cancelled one without an answer
  // goes.
  function failedWith(reply, e) {
    if (!(e instanceof api.ApiError)) throw e;
    if (!e.data.aborted) {
      reply.failed = true;
      reply.text = e.message;
    } else if (!reply.text && !reply.steps && conversation.includes(reply))
      conversation.splice(conversation.indexOf(reply), 1);
  }

  // decide tells the assistant what the editor decided about the change that waits: it makes it, or hears that it may
  // not, and goes on in a turn of its own.
  async function decide(turn, run) {
    if (running || turn.wait === undefined || turn.decided) return;
    turn.decided = run ? 'allowed' : 'declined';
    const reply = { role: 'assistant', text: '', sources: [], continued: true, ask: turn.ask };
    conversation.push(reply);
    running = new AbortController();
    panel.redraw();
    try {
      await api.aiHelp(
        {
          question: turn.ask.question,
          history: turn.ask.history,
          lang: C.i18n.lang,
          where: turn.ask.where,
          scope,
          steps: turn.wait.steps,
          decision: { id: turn.wait.id, run },
        },
        (line) => {
          takeLine(reply, line);
          panel.redraw();
        },
        running.signal,
      );
    } catch (e) {
      failedWith(reply, e);
    } finally {
      running = null;
      if (panel) panel.redraw();
    }
  }

  // valueText is the value of a field of a proposed page as the card shows it.
  function valueText(field) {
    if (field.text) return field.text;
    if (Array.isArray(field.value)) return field.value.join(', ');
    if (typeof field.value === 'boolean') return field.value ? t('Yes') : t('No');
    return String(field.value);
  }

  // proposalCard shows a page the assistant proposes: its type, its address, the entry of the menu it gets, its texts
  // and what it leaves to the editor, with the buttons that create it or discard it; then what became of it.
  function proposalCard(turn) {
    const page = turn.proposal;
    const facts = [
      [t('Type'), page.type_title || page.type],
      [t('Address'), h('code', {}, page.address)],
    ];
    if (page.menu)
      facts.push([
        t('Menu'),
        page.menu.under ? t('an entry below “{entry}”', { entry: page.menu.under }) : t('an entry at its top level'),
      ]);
    const action = (act, label, kind, onclick) =>
      h('button', { type: 'button', class: ['btn small', kind], 'data-act': act, onclick }, label);
    const discard = action('proposal-discard', t('Discard'), '', () => {
      turn.state = 'discarded';
      panel.redraw();
    });
    let end;
    switch (turn.state) {
      case 'created':
        end = [
          h(
            'p',
            { class: 'help-done' },
            t('Created.'),
            ' ',
            h('a', { href: '#/edit' + page.path }, t('Open in the editor')),
          ),
          turn.menuError
            ? h('p', { class: 'help-problem' }, t('The menu could not be changed: {error}', { error: turn.menuError }))
            : null,
        ];
        break;
      case 'discarded':
        end = h('p', { class: 'muted small' }, t('Discarded.'));
        break;
      case 'replaced':
        end = h('p', { class: 'muted small' }, t('Replaced by the proposal below.'));
        break;
      default:
        if (page.exists)
          end = [
            h(
              'p',
              { class: 'help-problem' },
              t('There is a page at this address already.'),
              ' ',
              h('a', { href: '#/edit' + page.path }, t('Open it')),
            ),
            h('div', { class: 'help-actions' }, discard),
          ];
        else if (page.refused)
          end = [
            h('p', { class: 'help-problem' }, api.message(page.refused)),
            h('div', { class: 'help-actions' }, discard),
          ];
        else
          end = [
            h(
              'div',
              { class: 'help-actions' },
              action('proposal-create', t('Create'), 'primary', () => createPage(turn)),
              discard,
            ),
            h('p', { class: 'muted small' }, t('Or tell me what to change.')),
          ];
        if (turn.state === 'creating') for (const button of end[0].querySelectorAll('button')) button.disabled = true;
    }
    return h(
      'div',
      { class: 'help-proposal', 'data-proposal': page.address },
      h('p', {}, h('strong', {}, t('New page: {title}', { title: page.title }))),
      h(
        'dl',
        {},
        facts.map(([term, value]) => [h('dt', {}, term), h('dd', {}, value)]),
      ),
      page.fields.map((field) =>
        h(
          'div',
          { class: 'help-field', 'data-field': field.name },
          h('p', { class: 'muted small' }, field.label || field.name),
          typeof field.value === 'string' && /\n/.test(field.value)
            ? answer(field.value)
            : h('p', {}, valueText(field)),
        ),
      ),
      page.open && page.open.length
        ? h('p', { class: 'muted small' }, t('Left open: {fields}', { fields: page.open.join(', ') }))
        : null,
      end,
    );
  }

  // createPage creates a proposed page, as "New page" does, and adds its entry to the menu; then the editor shows it.
  async function createPage(turn) {
    const page = turn.proposal;
    const site = C.siteByName(turn.site);
    if (!site || turn.state !== 'proposed') return;
    turn.state = 'creating';
    panel.redraw();
    const values = {};
    for (const field of page.fields) values[field.name] = field.value;
    const data = C.pageSkeleton({
      type: page.type,
      title: page.title,
      publicDir: page.dir,
      schema: (site.schemas || {})[page.type],
      sharedMeta: site.meta,
      values,
    });
    try {
      await api.saveModel(page.path, { create: true, data });
    } catch (e) {
      turn.state = 'proposed';
      if (e instanceof api.ApiError && e.status === 409) page.exists = true;
      else ui.reportError(e, t('Create'));
      panel.redraw();
      return;
    }
    turn.state = 'created';
    if (page.menu) turn.menuError = await addToMenu(page.menu, page.address);
    panel.redraw();
    location.hash = '#/edit' + page.path;
  }

  const collate = (a, b) => String(a || '').localeCompare(String(b || ''), C.i18n.lang, { sensitivity: 'base' });

  // menuEntry is the entry of a menu (see navigation.js) that leads to target, or, where that is "", is labeled
  // label; null for none.
  function menuEntry(items, target, label) {
    for (const item of items) {
      if (target ? String(item.url || '').replace(/^ref:/, '') === target : item.label === label) return item;
      const below = menuEntry(Array.isArray(item.children) ? item.children : [], target, label);
      if (below) return below;
    }
    return null;
  }

  // addToMenu adds the entry of a new page to the menu of its site, below the entry the proposal names: where the
  // entries there are in the order of their labels, in that order, else at their end. Resolves to what went wrong, ''
  // when nothing did.
  async function addToMenu(menu, address) {
    try {
      const doc = await api.model(menu.path);
      const data = doc.data;
      if (!data || typeof data !== 'object' || data.fields === null || typeof data.fields !== 'object')
        return t('It cannot be read.');
      if (!Array.isArray(data.fields.items)) data.fields.items = [];
      let list = data.fields.items;
      if (menu.target || menu.under) {
        const parent = menuEntry(list, menu.target, menu.under);
        if (!parent) return t('It has no entry “{entry}” any more.', { entry: menu.under || menu.target });
        if (!Array.isArray(parent.children)) parent.children = [];
        list = parent.children;
      }
      const sorted = list.every((item, i) => i === 0 || collate(list[i - 1].label, item.label) <= 0);
      let at = sorted ? list.findIndex((item) => collate(item.label, menu.label) > 0) : -1;
      if (at < 0) at = list.length;
      list.splice(at, 0, { label: menu.label, url: 'ref:' + address });
      await api.saveModel(menu.path, { data, version: doc.version });
      return '';
    } catch (e) {
      if (!(e instanceof api.ApiError)) throw e;
      return e.message;
    }
  }

  // turnText is what a turn said, as the assistant is told it again: a proposed page in words, and what became of it;
  // the changes the tools made, and the one that waited, with what the editor decided.
  function turnText(turn) {
    if (!turn.proposal) {
      const lines = turn.text ? [turn.text] : [];
      for (const step of turn.steps || [])
        if (step.writes && !step.error && !step.declined)
          lines.push(t('Done: {what}', { what: textOf(stepLabel(step)) }));
      if (turn.wait) {
        const decided = {
          allowed: t('You allowed it.'),
          declined: t('You did not allow it.'),
          passed: t('You wrote something else instead.'),
        };
        lines.push(
          t('I asked whether I may: {what}.', { what: textOf(waitLabel(turn.wait)) }) +
            ' ' +
            (decided[turn.decided] || ''),
        );
      }
      return lines.join('\n');
    }
    const p = turn.proposal;
    const said = t('I proposed the page “{title}” ({address}), of the type {type}.', {
      title: p.title,
      address: p.address,
      type: p.type_title || p.type,
    });
    if (turn.state === 'created') return said + ' ' + t('You created it.');
    if (turn.state === 'discarded') return said + ' ' + t('You discarded it.');
    return said;
  }

  // pageLinks are the pages of the site an answer comes from (the best three), each a link to it in the editor.
  function pageLinks(pages) {
    const out = [];
    for (const page of pages.slice(0, 3)) {
      if (out.length) out.push(' · ');
      out.push(page.path ? h('a', { href: '#/edit' + page.path }, page.title) : page.title);
    }
    return out;
  }

  // drawConversation shows the conversation so far, or, before the first question, what the assistant is for.
  function drawConversation(log) {
    if (!conversation.length) {
      let about = t(
        'I am Merope, the help assistant. Ask me about working with the editorial UI: I answer from the editorial handbook.',
      );
      if (scope === 'operations')
        about = t(
          'I am Merope, the help assistant. Ask me about setting up, running and extending Camus: I answer from its documentation, such as the README, the handbook and DAM.',
        );
      else if (knowsSite())
        about = t(
          'I am Merope, the help assistant. Ask me about working with the editorial UI and about this site: I answer from the editorial handbook and from the site, its types, its folders and the texts of its pages.',
        );
      put(
        clear(log),
        h('p', {}, about),
        works()
          ? h(
              'p',
              {},
              t(
                'And tell me what to do on this site (“Change the teaser of this page”): I read its pages, and you allow every change before I make it.',
              ),
            )
          : null,
        creates()
          ? h(
              'p',
              {},
              t(
                'And tell me to create a page (“Create a page about our summer party”): I propose it, and you create it with a click.',
              ),
            )
          : null,
        h(
          'div',
          { class: 'help-examples' },
          EXAMPLES[scope]().map((example) =>
            h('button', { type: 'button', class: 'chip', onclick: () => askHelp(example) }, example),
          ),
        ),
      );
      return;
    }
    put(
      clear(log),
      conversation.map((turn) =>
        turn.role === 'user'
          ? h('div', { class: 'help-turn user' }, turn.text)
          : h(
              'div',
              { class: ['help-turn assistant', turn.failed && 'failed'], 'data-turn': 'assistant' },
              turn.proposal
                ? proposalCard(turn)
                : [
                    turn.steps && turn.steps.length ? stepList(turn.steps) : null,
                    turn.text
                      ? answer(turn.text)
                      : running && turn === conversation[conversation.length - 1]
                        ? h('p', { class: 'muted' }, t('Merope is working on it …'))
                        : null,
                    turn.wait ? waitCard(turn) : null,
                  ],
              turn.sources && turn.sources.length
                ? h(
                    'p',
                    { class: 'help-sources muted small' },
                    t('Sources:'),
                    ' ',
                    // the best three: the others went along in case, the answer seldom needs them
                    turn.sources
                      .slice(0, 3)
                      .map((source) => source.title)
                      .join(' · '),
                  )
                : null,
              turn.pages && turn.pages.length
                ? h('p', { class: 'help-pages muted small' }, t('Pages of the site:'), ' ', pageLinks(turn.pages))
                : null,
            ),
      ),
    );
    log.scrollTop = log.scrollHeight;
  }

  // askHelp asks the assistant and writes the answer into the conversation as it comes.
  async function askHelp(question) {
    question = question.trim();
    if (!question || running) return;
    open();
    // a change that waits for the editor: the message passes it by
    for (const turn of conversation) if (turn.wait && !turn.decided) turn.decided = 'passed';
    const history = conversation
      .filter((turn) => (turn.text || turn.proposal || turn.wait || (turn.steps && turn.steps.length)) && !turn.failed)
      .map((turn) => ({ role: turn.role, text: turnText(turn) }))
      .filter((turn) => turn.text);
    // the page proposed last that is not created yet: the message may be about it; or it answers the question the
    // assistant asked about a page
    const pending = conversation.findLast((turn) => turn.proposal && turn.state !== 'replaced');
    const proposal = pending && pending.state === 'proposed' ? pending.proposal : undefined;
    const last = conversation[conversation.length - 1];
    const asked = Boolean(last && last.asks && !last.failed);
    const here = where();
    conversation.push({ role: 'user', text: question });
    const reply = { role: 'assistant', text: '', sources: [], ask: { question, history, where: here } };
    conversation.push(reply);
    running = new AbortController();
    panel.redraw();
    let agreed = false; // the message only agrees to the proposed page: it is created as with the button
    try {
      await api.aiHelp(
        { question, history, lang: C.i18n.lang, where: here, scope, proposal, asked },
        (line) => {
          takeLine(reply, line);
          if (line.create && proposal) {
            agreed = true;
            conversation.splice(conversation.indexOf(reply), 1);
          }
          if (line.proposal) {
            for (const turn of conversation) if (turn.proposal && turn.state === 'proposed') turn.state = 'replaced';
            Object.assign(reply, { proposal: line.proposal, site: here.site, state: 'proposed' });
          }
          panel.redraw();
        },
        running.signal,
      );
    } catch (e) {
      failedWith(reply, e);
    } finally {
      running = null;
      if (panel) panel.redraw();
    }
    if (agreed) await createPage(pending);
  }

  // open shows the panel (made the first time); its question field gets the focus.
  function open() {
    if (!panel) panel = makePanel();
    panel.el.hidden = false;
    const button = document.getElementById('help');
    if (button) button.setAttribute('aria-expanded', 'true');
    panel.focus();
  }

  function close() {
    if (!panel) return;
    panel.el.hidden = true;
    const button = document.getElementById('help');
    if (button) {
      button.setAttribute('aria-expanded', 'false');
      button.focus();
    }
  }

  function makePanel() {
    const log = h('div', { class: 'help-log', 'aria-live': 'polite' });
    const input = h('textarea', {
      rows: 2,
      maxlength: 10000, // as the server takes (maxQuestion in ai_help.go)
      'aria-label': t('Your question'),
      placeholder: t('Ask a question …'),
      onkeydown: (e) => {
        if (e.key === 'Enter' && !e.shiftKey) {
          e.preventDefault();
          send();
        }
      },
    });
    const button = h('button', { type: 'submit', class: 'btn primary' });
    const note = h('p', { class: 'muted small' });
    const send = () => {
      if (running) {
        running.abort();
        return;
      }
      const question = input.value;
      input.value = '';
      askHelp(question);
    };
    // Administrators choose what they ask about; a new choice begins a new conversation.
    const scopes =
      C.state.me && C.state.me.admin
        ? h(
            'div',
            { class: 'help-scope', role: 'group', 'aria-label': t('Ask about') },
            [
              ['editing', t('Editing')],
              ['operations', t('Operations')],
            ].map(([id, label]) =>
              h(
                'button',
                {
                  type: 'button',
                  class: 'chip',
                  'data-scope': id,
                  'aria-pressed': String(scope === id),
                  onclick: () => {
                    if (scope === id) return;
                    if (running) running.abort();
                    scope = id;
                    conversation.length = 0;
                    for (const other of scopes.querySelectorAll('[data-scope]'))
                      other.setAttribute('aria-pressed', String(other.dataset.scope === scope));
                    panel.redraw();
                    input.focus();
                  },
                },
                label,
              ),
            ),
          )
        : null;
    const el = h(
      'aside',
      { class: 'help-panel', 'aria-label': t('Help'), hidden: true },
      h(
        'header',
        {},
        // the help assistant has a name: Merope, after the wife of Sisyphus, whose stone is the logo; one of the
        // Pleiades, the sister who hides from view, a helper in the background until asked
        h('h2', {}, icon('help'), 'Merope'),
        h(
          'button',
          {
            type: 'button',
            class: 'btn small',
            'data-act': 'help-new',
            onclick: () => {
              if (running) running.abort();
              conversation.length = 0;
              panel.redraw();
              input.focus();
            },
          },
          t('New conversation'),
        ),
        h(
          'button',
          { type: 'button', class: 'icon', 'aria-label': t('Close'), title: t('Close'), onclick: close },
          icon('close'),
        ),
      ),
      scopes,
      log,
      h(
        'form',
        {
          class: 'help-ask',
          onsubmit: (e) => {
            e.preventDefault();
            send();
          },
        },
        input,
        button,
      ),
      note,
    );
    el.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') close();
    });
    document.body.append(el);
    return {
      el,
      redraw() {
        drawConversation(log);
        button.textContent = running ? t('Cancel') : t('Ask');
        note.textContent =
          knowsSite() || works()
            ? t('Answers from the documentation of Camus and from the site, worded by the AI service: it can be wrong.')
            : t('Answers from the documentation of Camus, worded by the AI service: it can be wrong.');
      },
      focus() {
        this.redraw();
        input.focus();
      },
    };
  }

  const help = {
    toggle: () => (panel && !panel.el.hidden ? close() : open()),
    open,
    close,
    ask: askHelp,
  };

  C.ai = { can, run, writeMenu, sheetMenu, pageText, help };
})();
