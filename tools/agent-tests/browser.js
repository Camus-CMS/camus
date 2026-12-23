// What the agent sees of a page and what it does there. It sees the page as a screen reader presents it, from the
// accessibility tree of Chrome: headings, texts, and the controls it can use, each with a number. So it finds what a
// person who cannot see the screen finds, and a button without a name is as lost to it as to them.

// The roles of what can be used: each gets a number the actions name.
const ACTIONABLE = new Set([
  'button',
  'link',
  'textbox',
  'searchbox',
  'checkbox',
  'radio',
  'combobox',
  'listbox',
  'option',
  'menuitem',
  'menuitemcheckbox',
  'menuitemradio',
  'tab',
  'switch',
  'slider',
  'spinbutton',
  'treeitem',
]);

// The roles of the parts of a page that are named in the snapshot, with what they hold below them.
const REGIONS = new Set([
  'banner',
  'navigation',
  'main',
  'complementary',
  'contentinfo',
  'region',
  'form',
  'search',
  'dialog',
  'alertdialog',
  'group',
  'tabpanel',
  'menu',
  'toolbar',
  'table',
  'list',
]);

// The snapshot is cut there: the agent gets the beginning of a very long page, and is told so.
const MAX_SNAPSHOT = 24000;

// quoted is a name or a text in quotes, cut where it is long.
const quoted = (text, max = 160) => {
  const flat = String(text).replace(/\s+/g, ' ').trim();
  return JSON.stringify(flat.length > max ? flat.slice(0, max) + '…' : flat);
};

// states are what an actionable node says of itself: its value, whether it is checked, chosen, open, unusable.
function states(node) {
  const said = [];
  if (node.value !== undefined && node.value !== '' && node.role !== 'link') said.push('= ' + quoted(node.value, 400));
  if (node.checked !== undefined) said.push(node.checked === true ? 'checked' : node.checked ? 'mixed' : 'unchecked');
  if (node.pressed !== undefined) said.push(node.pressed ? 'pressed' : 'not pressed');
  if (node.selected) said.push('selected');
  if (node.expanded !== undefined) said.push(node.expanded ? 'expanded' : 'collapsed');
  if (node.required) said.push('required');
  if (node.disabled) said.push('disabled');
  if (node.readonly) said.push('read-only');
  if (node.invalid && node.invalid !== 'false') said.push('invalid');
  if (node.focused) said.push('focused');
  return said.length ? ' (' + said.join(', ') + ')' : '';
}

// findModal is the dialog that keeps the page behind it from being used, if one is open.
function findModal(node) {
  if (node.modal && (node.role === 'dialog' || node.role === 'alertdialog')) return node;
  for (const child of node.children || []) {
    const found = findModal(child);
    if (found) return found;
  }
  return null;
}

// snapshot is the page as the agent sees it: { text, refs }, refs mapping each number to its node of the tree.
export async function snapshot(page) {
  // a dialog of the editorial UI over a page that is edited directly is in a frame, which counts as part of the page;
  // the previews in the frames of the editors do not
  const includeIframes = !!(await page.$('[role="dialog"][aria-modal="true"] > iframe'));
  const tree = await page.accessibility.snapshot({ interestingOnly: true, includeIframes });
  const refs = new Map();
  const lines = [];
  const title = await page.title();
  const address = new URL(page.url());
  lines.push(`Page ${quoted(title)} at ${address.pathname}${address.hash}`);
  if (!tree) return { text: lines.join('\n') + '\n(empty)', refs };
  const modal = findModal(tree);
  if (modal) lines.push('A dialog is open: the page behind it cannot be used until it is closed.');

  const walk = (node, depth) => {
    const indent = '  '.repeat(depth);
    const children = node.children || [];
    if (ACTIONABLE.has(node.role)) {
      const ref = refs.size + 1;
      refs.set(ref, node);
      lines.push(indent + controlLine(node, ref));
      if (SHOWS_ENTRIES.has(node.role)) for (const child of children) walk(child, depth + 1);
      return;
    }
    const leaf = leafLine(node);
    if (leaf !== undefined) {
      if (leaf) lines.push(indent + leaf);
      return;
    }
    if (REGIONS.has(node.role)) {
      lines.push(`${indent}${node.role}${node.name ? ' ' + quoted(node.name) : ''}${node.modal ? ' (modal)' : ''}:`);
      for (const child of children) walk(child, depth + 1);
      return;
    }
    for (const child of children) walk(child, depth);
  };
  walk(modal || tree, 0);

  let text = lines.join('\n');
  if (text.length > MAX_SNAPSHOT) {
    const cut = text.lastIndexOf('\n', MAX_SNAPSHOT);
    const left = text.slice(cut).split('\n').length;
    text = text.slice(0, cut) + `\n… (${left} more lines: the page is long)`;
  }
  return { text, refs };
}

// The controls whose entries are shown below them, each with a number of its own.
const SHOWS_ENTRIES = new Set(['listbox', 'treeitem']);

// choicesOf are the choices a list to choose from names.
function choicesOf(node) {
  return (node.children || []).flatMap((child) => {
    if (child.role === 'option') return [child.name];
    if (child.role === 'MenuListPopup') return (child.children || []).map((option) => option.name);
    return [];
  });
}

// controlLine is the line of a control, with its number, what it says of itself, and the choices of a list.
function controlLine(node, ref) {
  let line = `[${ref}] ${node.role} ${quoted(node.name || '')}${states(node)}`;
  const choices = choicesOf(node);
  if (choices.length && node.role !== 'listbox')
    line += ' choices: ' + choices.map((choice) => quoted(choice, 60)).join(' | ');
  return line;
}

// leafLine is the line of a text, a heading, an image or a message, which the snapshot shows without what lies below
// it, and undefined for any other node. A text without words is an empty line, left out.
function leafLine(node) {
  switch (node.role) {
    case 'StaticText':
    case 'text':
      return node.name && node.name.trim() ? quoted(node.name, 300) : '';
    case 'heading':
      return `heading ${node.level ? node.level + ' ' : ''}${quoted(node.name || '')}`;
    case 'img':
    case 'image':
      return `image ${quoted(node.name || '(no description)')}`;
    case 'alert':
    case 'status':
      return `${node.role}: ${quoted(node.name || textOf(node), 300)}`;
  }
  return undefined;
}

// textOf is the text below a node, for a region that has no name of its own.
function textOf(node) {
  if (node.role === 'StaticText') return node.name || '';
  return (node.children || []).map(textOf).filter(Boolean).join(' ');
}

// settle waits until the page holds still after an action: its requests answered, and a moment to draw.
export async function settle(page) {
  await page.waitForNetworkIdle({ idleTime: 300, timeout: 8000 }).catch(() => {});
  await new Promise((resolve) => setTimeout(resolve, 200));
}

// handleOf is the element of a number of the last snapshot.
async function handleOf(refs, ref) {
  const node = refs.get(Number(ref));
  if (!node) throw new Error(`there is no [${ref}] on the page now: take a number from the page as it is now`);
  const handle = await node.elementHandle();
  if (!handle) throw new Error(`[${ref}] is gone from the page`);
  return handle;
}

// act does what a call of a tool asks on the page (its name and arguments), and says what came of it in a sentence.
// files are the files the task gives the agent to upload, by name.
export async function act(page, refs, { name, args, files = {} }) {
  switch (name) {
    case 'click': {
      const handle = await handleOf(refs, args.ref);
      await handle.click();
      return `Clicked [${args.ref}].`;
    }
    case 'type': {
      const handle = await handleOf(refs, args.ref);
      await handle.click();
      // what the field holds is replaced
      await handle.evaluate((element) => {
        if (typeof element.select === 'function') element.select();
        else {
          const range = document.createRange();
          range.selectNodeContents(element);
          getSelection().removeAllRanges();
          getSelection().addRange(range);
        }
      });
      await page.keyboard.press('Backspace');
      await page.keyboard.type(String(args.text ?? ''));
      return `Typed into [${args.ref}].`;
    }
    case 'choose': {
      const handle = await handleOf(refs, args.ref);
      const chosen = await handle.evaluate((element, option) => {
        if (element.tagName !== 'SELECT') return null;
        const wanted = String(option).trim().toLowerCase();
        const match = [...element.options].find(
          (entry) => entry.label.trim().toLowerCase() === wanted || entry.value.toLowerCase() === wanted,
        );
        if (!match) return [...element.options].map((entry) => entry.label).join(' | ') || '(none)';
        element.value = match.value;
        element.dispatchEvent(new Event('input', { bubbles: true }));
        element.dispatchEvent(new Event('change', { bubbles: true }));
        return true;
      }, args.option);
      if (chosen === null) throw new Error(`[${args.ref}] is no list to choose from: click it instead`);
      if (chosen !== true) throw new Error(`[${args.ref}] has no choice ${quoted(args.option)}; it has: ${chosen}`);
      return `Chose ${quoted(args.option)} in [${args.ref}].`;
    }
    case 'press': {
      await page.keyboard.press(String(args.key));
      return `Pressed ${args.key}.`;
    }
    case 'upload': {
      const file = files[args.file];
      if (!file) throw new Error(`there is no file ${quoted(args.file)}; the files of the task: ${Object.keys(files)}`);
      const handle = await handleOf(refs, args.ref);
      const [chooser] = await Promise.all([page.waitForFileChooser({ timeout: 5000 }), handle.click()]);
      await chooser.accept([file]);
      return `Chose the file ${args.file} in the dialog [${args.ref}] opened.`;
    }
  }
  throw new Error(`there is no action ${name}`);
}

// TOOLS are the actions as the model is offered them, besides those that end the task or note something.
export const TOOLS = [
  {
    name: 'click',
    description: 'Click a control of the page: a button, a link, a tab, a checkbox, an entry of a list.',
    parameters: { ref: { type: 'integer', description: 'its number on the page' } },
  },
  {
    name: 'type',
    description: 'Type a text into a field, in place of what it holds.',
    parameters: {
      ref: { type: 'integer', description: 'the number of the field' },
      text: { type: 'string', description: 'the text' },
    },
  },
  {
    name: 'choose',
    description: 'Choose one of the choices of a list (a combobox that names its choices).',
    parameters: {
      ref: { type: 'integer', description: 'the number of the list' },
      option: { type: 'string', description: 'the choice, as the page names it' },
    },
  },
  {
    name: 'press',
    description: 'Press a key: Enter, Escape, Tab, ArrowDown, ArrowUp.',
    parameters: { key: { type: 'string', description: 'the key' } },
  },
  {
    name: 'upload',
    description: 'Click a control that opens the dialog for choosing a file, and choose one of the files of the task.',
    parameters: {
      ref: { type: 'integer', description: 'the number of the control' },
      file: { type: 'string', description: 'the name of the file' },
    },
  },
  {
    name: 'note',
    description:
      'Note, in a sentence, something that was unclear, hard to find or surprising, for the makers of the system.',
    parameters: { text: { type: 'string', description: 'the note' } },
  },
  {
    name: 'done',
    description: 'The task is done: say what you did.',
    parameters: { summary: { type: 'string', description: 'what you did' } },
  },
  {
    name: 'give_up',
    description: 'You cannot do the task: say where you got stuck.',
    parameters: { reason: { type: 'string', description: 'where and why' } },
  },
].map(({ name, description, parameters }) => ({
  type: 'function',
  function: {
    name,
    description,
    parameters: { type: 'object', properties: parameters, required: Object.keys(parameters) },
  },
}));
