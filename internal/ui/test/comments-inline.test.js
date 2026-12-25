'use strict';
// The editors' comments on the page that is edited directly (inline/comments.js): shown at their place, read and
// written in the dialogs of the editorial UI over the page (js/page-dialog.js), and listed in the menu "More". The
// comments in the form are tested in tasks.test.js. jsdom lays nothing out and knows no highlights, so what is marked
// is asked of a stand-in for them.
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const SUBJECT = '/sites/demo/guide/concert.yaml';
const FILES = {
  'sites/demo/guide/index.yaml': 'type: page\ntitle: Guide\n',
  ['.' + SUBJECT]:
    'type: page\ntitle: Concert in the park\nfields:\n  body: |\n    Doors open at seven.\n\n' +
    '    Tickets at the door from six.\nmeta:\n  author: Ada\n',
};
const URL_OF_PAGE = '/_camus/preview/demo/guide/concert';

const comment = async (server, text, anchor) => {
  const made = await server.api('POST', '/tasks', { text, subject: SUBJECT, anchor });
  assert.equal(made.status, 201, made.text);
  return made.json.id;
};
const openTasks = async (server) => (await server.api('GET', '/tasks?state=open&subject=' + SUBJECT)).json.tasks;

// The page as it is edited directly; marked() are the words of the comments marked in it.
async function session(t, comments = [], url = URL_OF_PAGE) {
  const server = await startServer({ files: FILES });
  t.after(() => server.stop());
  const ids = [];
  for (const [text, anchor] of comments) ids.push(await comment(server, text, anchor));
  const highlights = new Map();
  const ui = await openUI(server, '', {
    url,
    ready: '.camus-bar',
    setup: (window) => {
      window.CSS = { ...window.CSS, highlights, escape: (text) => text };
      window.Highlight = class {
        constructor(...ranges) {
          this.ranges = ranges;
        }
      };
    },
  });
  ui.closeAfter(t, { server });
  const marked = () => {
    const highlight = highlights.get('camus-comment');
    return highlight ? highlight.ranges.map(String) : [];
  };
  return { server, ui, ids, marked };
}

const pins = (ui) => ui.qa('.camus-pins [data-comment]');
const bodyBlocks = (ui) => ui.qa('.camus-blocks > p');
const tool = (ui) => ui.q('.camus-tools:not([hidden]) [data-act=comment]:not([hidden])');

async function pageDialog(ui, kind) {
  const el = await ui.waitFor(() => ui.q('.camus-uidialog.shown[data-dialog=' + kind + ']'), 'the dialog ' + kind);
  const doc = el.querySelector('iframe').contentDocument;
  const button = (label) => [...doc.querySelectorAll('.dialog footer button')].find((b) => ui.text(b) === label);
  return { el, doc, button, dialog: () => doc.querySelector('.dialog') };
}
const closed = (ui) => ui.waitFor(() => !ui.q('.camus-uidialog'), 'the dialog closed');
const setIn = (doc, el, value) => {
  el.value = value;
  el.dispatchEvent(new doc.defaultView.Event('input', { bubbles: true }));
};

test('A comment stands at its words in the page, is answered there and leaves the page once resolved', async (t) => {
  const { server, ui, ids, marked } = await session(t, [
    ['Is it not half past six?', { field: 'fields.body', label: 'Text', quote: 'Tickets at the door' }],
  ]);
  await ui.waitFor(() => pins(ui).length === 1, 'the speech bubble');
  assert.deepEqual(marked(), ['Tickets at the door']);
  assert.match(pins(ui)[0].getAttribute('aria-label'), /^Kommentar von .+: Is it not half past six\?$/);

  ui.click(pins(ui)[0]);
  const { doc, button, dialog } = await pageDialog(ui, 'comment');
  assert.equal(ui.text(doc.querySelector('.comment-quote')), 'Tickets at the door');
  assert.equal(doc.querySelectorAll('.comment-thread li').length, 1);
  assert.equal(button('Verschieben'), undefined, 'it is moved in the form');
  setIn(doc, doc.querySelector('[data-field=reply]'), 'The poster says seven.');
  ui.click(button('Antworten'));
  await ui.waitFor(() => doc.querySelectorAll('.comment-thread li').length === 2, 'the reply');
  assert.ok(dialog(), 'the dialog stays for more');
  ui.click(button('Erledigen'));
  await closed(ui);
  await ui.waitFor(() => !pins(ui).length, 'resolved, it leaves the page');
  assert.deepEqual(marked(), []);
  const task = (await server.api('GET', '/tasks/' + ids[0])).json;
  assert.equal(task.state, 'done');
  assert.deepEqual(
    task.log.filter((entry) => entry.kind === 'comment').map((entry) => entry.text),
    ['The poster says seven.'],
  );
  assert.deepEqual(ui.state.errors, []);
});

test('A comment is written on the words chosen in a text, after what was typed went into the draft', async (t) => {
  const { server, ui, marked } = await session(t);
  const block = bodyBlocks(ui)[1];
  block.focus();
  await ui.waitFor(() => tool(ui), 'the speech bubble in the toolbar of the block');
  ui.type(block, 'Tickets at the door from noon.');
  ui.select(block, 20, 29);
  ui.click(tool(ui));
  const { doc, button } = await pageDialog(ui, 'new-comment');
  assert.equal(ui.text(doc.querySelector('.comment-quote')), 'from noon');
  assert.match(ui.text(doc.querySelector('[data-info=comment-field]')), /Am Feld „Text“/);
  setIn(doc, doc.querySelector('[data-field=comment-text]'), 'Really that early?');
  ui.click(button('Kommentieren'));
  await closed(ui);
  await ui.waitFor(() => pins(ui).length === 1, 'the comment on the page');
  assert.deepEqual(marked(), ['from noon']);
  const [task] = await openTasks(server);
  assert.equal(task.title, 'Really that early?');
  assert.deepEqual([task.anchor.field, task.anchor.label, task.anchor.quote], ['fields.body', 'Text', 'from noon']);
  assert.match((await server.api('GET', '/models' + SUBJECT + '?draft=1')).text, /from noon/, 'typed text: a draft');
  assert.match(server.read(SUBJECT.slice(1)), /from six/, 'and not saved by it');

  // a dialog closed without a comment leaves none
  block.focus();
  ui.click(tool(ui));
  const again = await pageDialog(ui, 'new-comment');
  ui.click(again.button('Abbrechen'));
  await closed(ui);
  assert.equal((await openTasks(server)).length, 1);
  assert.deepEqual(ui.state.errors, []);
});

test('Without words chosen the comment is on the field: from the toolbar of a line of text, and by its keys', async (t) => {
  const { server, ui, marked } = await session(t);
  const title = ui.q('h1');
  title.focus();
  await ui.waitFor(() => tool(ui), 'a toolbar for the title too');
  const toolbar = tool(ui).closest('[role=toolbar]');
  assert.equal(toolbar.getAttribute('aria-label'), 'Text bearbeiten');

  // the keyboard: into the toolbar and back
  const press = (el, init) =>
    el.dispatchEvent(new ui.window.KeyboardEvent('keydown', { bubbles: true, cancelable: true, ...init }));
  press(title, { key: 'F10', altKey: true });
  assert.equal(ui.doc.activeElement, tool(ui));
  press(tool(ui), { key: 'Escape' });
  assert.equal(ui.doc.activeElement, title);

  press(title, { key: 'm', ctrlKey: true, altKey: true });
  const { doc, button } = await pageDialog(ui, 'new-comment');
  assert.equal(doc.querySelector('.comment-quote'), null);
  assert.match(ui.text(doc.querySelector('[data-info=comment-field]')), /Am Feld „Titel“/);
  setIn(doc, doc.querySelector('[data-field=comment-text]'), 'Which park?');
  ui.click(button('Kommentieren'));
  await closed(ui);
  await ui.waitFor(() => pins(ui).length === 1, 'the comment at the title');
  assert.deepEqual(marked(), [], 'no words are marked');
  assert.deepEqual((await openTasks(server))[0].anchor, { field: 'title', label: 'Titel' });

  bodyBlocks(ui)[0].focus();
  assert.equal(toolbar.hidden, true, 'the toolbar of the title goes with its focus');
  assert.deepEqual(ui.state.errors, []);
});

test('A value changed in a small form is commented on from the head of the form, which keeps what was typed', async (t) => {
  const { server, ui } = await session(t, [], '/_camus/preview/demo/news/hello-camus');
  await ui.waitFor(() => ui.barItem('comments'), 'the comments of the page');
  ui.click(ui.barItem('comments'));
  assert.match(ui.text(ui.q('.camus-overlay')), /Auf dieser Seite ist nichts offen/);
  ui.click(ui.byText('.camus-overlay button', 'Schließen'));

  ui.click(ui.q('[data-camus-field="meta.date"]'));
  const form = await ui.waitFor(() => ui.q('.camus-overlay form'), 'the small form');
  ui.set(ui.q('input', form), '2026-10-02');
  ui.click(ui.q('.camus-formhead [data-act=comment]', form));
  const { doc, button } = await pageDialog(ui, 'new-comment');
  assert.match(ui.text(doc.querySelector('[data-info=comment-field]')), /Am Feld „(Date|Datum)“/);
  setIn(doc, doc.querySelector('[data-field=comment-text]'), 'Was it that day?');
  ui.click(button('Kommentieren'));
  await closed(ui);
  await ui.waitFor(() => pins(ui).length === 1, 'the comment at the date');
  assert.equal(ui.q('.camus-overlay form input').value, '2026-10-02', 'the form is still open');
  const { tasks } = (await server.api('GET', '/tasks?subject=/sites/demo/news/hello-camus.yaml')).json;
  assert.deepEqual(
    tasks.map((task) => task.anchor.field),
    ['meta.date'],
  );
  assert.deepEqual(ui.state.errors, []);
});

test('The menu lists every open comment, also on a field the page does not show, and on words that are gone', async (t) => {
  const { ui, ids, marked } = await session(t, [
    ['Who is that?', { field: 'meta.author', label: 'Autor' }],
    ['Which door?', { field: 'fields.body', label: 'Text', quote: 'the side entrance' }],
  ]);
  await ui.waitFor(() => pins(ui).length === 1, 'the comment whose words are gone stays at its field');
  assert.equal(pins(ui)[0].dataset.comment, ids[1]);
  assert.deepEqual(marked(), []);

  ui.click(ui.q('.camus-morebtn'));
  const item = ui.q('.camus-menu [data-act=comments]');
  assert.match(ui.text(item), /Kommentare\s*2/);
  assert.equal(item.title, '2 offene Kommentare');
  ui.click(item);
  const list = () => ui.qa('.camus-commentlist [data-comment]');
  assert.equal(list().length, 2);
  const author = list().find((entry) => entry.dataset.comment === ids[0]);
  assert.match(ui.text(author), /Who is that\?.*Am Feld „Autor“.*Die Seite zeigt dieses Feld nicht/);
  ui.click(author);
  assert.equal(ui.q('.camus-overlay'), null, 'the list closes');
  const { doc } = await pageDialog(ui, 'comment');
  assert.match(ui.text(doc.querySelector('.comment-thread')), /Who is that\?/);
  assert.deepEqual(ui.state.errors, []);
});

test('Where the server keeps no tasks the page offers no comments', async (t) => {
  const server = await startServer({ files: FILES });
  const ui = await openUI(server, '', {
    url: URL_OF_PAGE,
    ready: '.camus-bar',
    setup: (window) => {
      const { fetch } = window;
      window.fetch = async (url, init) =>
        /\/tasks\?/.test(url) ? new Response('{"error":"no tasks"}', { status: 501 }) : fetch(url, init);
    },
  });
  ui.closeAfter(t, { server });
  ui.q('h1').focus();
  ui.click(ui.q('.camus-morebtn'));
  assert.ok(ui.q('.camus-menu [data-act=accessibility]'), 'the menu');
  assert.equal(ui.q('.camus-menu [data-act=comments]'), null);
  assert.equal(tool(ui), null);
  assert.deepEqual(ui.state.errors, []);
});

test('The toolbar of a line of text covers no text around it where there is room beside', async (t) => {
  const { ui } = await session(t);
  const win = ui.window;
  const heading = ui.q('[data-camus-field=title]');
  const above = win.document.createElement('p'); // what the theme shows above the title, a date
  above.textContent = '4 July 2027';
  heading.before(above);
  const rect = (left, top, width, height) => ({ left, top, width, height, right: left + width, bottom: top + height });
  const size = (name, value) =>
    Object.defineProperty(win.HTMLElement.prototype, name, {
      configurable: true,
      get() {
        return this.classList.contains('camus-tools') ? value : 0;
      },
    });
  size('offsetWidth', 48);
  size('offsetHeight', 48);
  Object.defineProperty(win.document.documentElement, 'clientWidth', { configurable: true, value: 1000 });
  let headingAt = rect(100, 200, 600, 60);
  let aboveIs = rect(100, 170, 90, 20); // the text; its paragraph is as wide as the title
  win.HTMLElement.prototype.getBoundingClientRect = function () {
    if (this === heading) return headingAt;
    if (!this.classList.contains('camus-tools')) return rect(0, 0, 0, 0);
    return rect(parseFloat(this.style.left), parseFloat(this.style.top), 48, 48);
  };
  let chosen = null; // jsdom lays no text out: the lines of the one text above the title
  win.Range.prototype.selectNodeContents = function (node) {
    chosen = node;
  };
  win.Range.prototype.getClientRects = () => (chosen.parentElement === above ? [aboveIs] : []);
  const placed = async () => {
    heading.blur();
    heading.focus();
    const bar = (await ui.waitFor(() => tool(ui), 'the toolbar of the title')).closest('.camus-tools');
    return [bar.style.left, bar.style.top];
  };

  assert.deepEqual(await placed(), ['652px', '144px'], 'above the end of the title, not on the date');
  aboveIs = rect(100, 170, 600, 20);
  assert.deepEqual(await placed(), ['708px', '200px'], 'beside the title, where the text above is as long');
  headingAt = rect(100, 200, 880, 60);
  aboveIs = rect(100, 170, 880, 20);
  assert.deepEqual(await placed(), ['100px', '144px'], 'above its start, where there is no room anywhere');
  aboveIs = rect(100, 100, 90, 20);
  assert.deepEqual(await placed(), ['100px', '144px'], 'and where nothing stands there');
});
