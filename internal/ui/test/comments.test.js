'use strict';
// The comments of the visitors in the interface: whoever publishes a site that takes them finds them in the view
// Comments and on the dashboard; a comment that waits is approved, one that shows is answered as the editorial team,
// its writer is blocked and unblocked, and a comment is deleted. Whoever only moderates sees the comments alone, with
// the reports of the visitors and the answers of the AI service and the plugins. The live server keeps them in the
// store of the visitors; the test puts them there as it would (see internal/visitor/comments_store.go).
const test = require('node:test');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { startServer, openUI } = require('./harness');

const PAGE = '/news/hello-camus';
const SHOWN = '20261217T090000Z-0000000a';
const WAITING = '20261217T091500Z-0000000b';

// visitorsWithComments makes a store of the visitors with a comment of Ada that shows and one of Ben that waits, both
// below the article “Hello Camus” of the demo.
function visitorsWithComments() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-visitors-'));
  const hash = crypto.createHash('sha256').update(PAGE).digest('hex').slice(0, 16);
  const store = path.join(dir, 'sites', 'demo');
  const comments = path.join(store, 'comments', hash);
  fs.mkdirSync(path.join(comments, 'items'), { recursive: true });
  fs.mkdirSync(path.join(store, 'comments-waiting'), { recursive: true });
  fs.writeFileSync(path.join(comments, 'page.json'), JSON.stringify({ page: PAGE, lang: 'en' }));
  const kept = (comment) => ({ page: PAGE, lang: 'en', at: '2026-12-17T09:00:00Z', ...comment });
  const shown = kept({
    id: SHOWN,
    name: 'Ada',
    email: 'ada@example.org',
    text: 'Will the summer concert be recorded?',
    state: 'shown',
  });
  const waiting = kept({
    id: WAITING,
    name: 'Ben',
    email: 'ben@example.org',
    text: 'Where can I park near the town hall?',
    state: 'waiting',
  });
  for (const comment of [shown, waiting]) {
    fs.writeFileSync(path.join(comments, 'items', comment.id + '.json'), JSON.stringify(comment));
  }
  fs.writeFileSync(path.join(comments, 'shown.json'), JSON.stringify([shown]));
  fs.writeFileSync(path.join(store, 'comments-waiting', hash + '.' + WAITING), '');
  return dir;
}

// visitorsWithReports makes a store of the visitors with two comments reported below the article “Hello Camus”: one
// of Ada that shows, which an import of the site took along, reported once and found fitting by the AI service and the
// plugin guard, and one of Ben that three reports took back, which the service did not answer about and the plugin
// took for spam (a comment refused would not be reported).
function visitorsWithReports() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-visitors-'));
  const hash = crypto.createHash('sha256').update(PAGE).digest('hex').slice(0, 16);
  const store = path.join(dir, 'sites', 'demo');
  const comments = path.join(store, 'comments', hash);
  for (const folder of ['comments-waiting', 'comments-reported']) {
    fs.mkdirSync(path.join(store, folder), { recursive: true });
  }
  fs.mkdirSync(path.join(comments, 'items'), { recursive: true });
  fs.writeFileSync(path.join(comments, 'page.json'), JSON.stringify({ page: PAGE, lang: 'en' }));
  const report = (reason, text, by) => ({ at: '2026-12-17T10:00:00Z', reason, text, by });
  const shown = {
    id: SHOWN,
    page: PAGE,
    lang: 'en',
    at: '2026-12-17T09:00:00Z',
    name: 'Ada',
    email: 'ada@example.org',
    text: 'The mayor never answers her mail.',
    state: 'shown',
    reports: [report('rules', 'An attack on a person.', 'a1')],
    check: {
      verdict: 'fits',
      why: 'A complaint about the town, not an attack.',
      model: 'm',
      at: '2026-12-17T09:00:15Z',
    },
    verdicts: [{ plugin: 'guard', verdict: 'fits', at: '2026-12-17T09:00:20Z' }],
    decided_by: 'import',
    decided_at: '2026-12-17T08:00:00Z',
  };
  const waiting = {
    id: WAITING,
    page: PAGE,
    lang: 'en',
    at: '2026-12-17T09:15:00Z',
    name: 'Ben',
    email: 'ben@example.org',
    text: 'Cheap watches at shop.example!',
    state: 'waiting',
    reports: [report('spam', '', 'b1'), report('spam', 'Advertising.', 'b2'), report('unlawful', '', 'b3')],
    check: { verdict: 'failed', at: '2026-12-17T09:15:15Z' },
    verdicts: [{ plugin: 'guard', verdict: 'spam', why: 'Known spam.', at: '2026-12-17T09:15:20Z' }],
  };
  for (const comment of [shown, waiting]) {
    fs.writeFileSync(path.join(comments, 'items', comment.id + '.json'), JSON.stringify(comment));
    fs.writeFileSync(path.join(store, 'comments-reported', hash + '.' + comment.id), '');
  }
  fs.writeFileSync(path.join(comments, 'shown.json'), JSON.stringify([shown]));
  fs.writeFileSync(path.join(store, 'comments-waiting', hash + '.' + WAITING), '');
  return dir;
}

const card = (ui, id) => ui.q('.comments-list [data-comment="' + id + '"]');
const cards = (ui) => ui.qa('.comments-list [data-comment]');

test('Whoever publishes a site that takes comments approves, answers, blocks and deletes them in the view Comments', async (t) => {
  const visitors = visitorsWithComments();
  t.after(() => fs.rmSync(visitors, { recursive: true, force: true }));
  const server = await startServer({
    files: {
      'site-store/demo.yaml':
        'hosts: [demo.localtest.me]\ndefault: true\nbase_url: https://demo.example\ncomments: {types: [article]}\n',
    },
    config: `visitors: {dir: ${visitors}}\nmail: {from: noreply@demo.example}\n`,
  });
  t.after(() => server.stop());

  // the dashboard: the comment that waits, with a link to the view
  const ui = await openUI(server, '#/dashboard');
  ui.closeAfter(t);
  const dash = () => ui.q('.dash-card[data-card=comments]');
  await ui.waitFor(() => dash() && !dash().hasAttribute('aria-busy'), 'the card of the comments that wait');
  assert.equal(ui.text(ui.q('.dash-title', dash())), 'Wartende Kommentare');
  assert.match(ui.text(dash()), /Ben/);
  assert.ok(ui.q('a[href="#/comments/demo?show=waiting"]', dash()), 'the card leads to the comments of the site');
  assert.ok(ui.q('a[href="#/comments"]'), 'the bar on the left has the comments, since the demo takes them');

  // the comments that wait: Ben's, with its page, its address and what can be done with it
  await ui.go('#/comments/demo');
  await ui.waitFor(() => card(ui, WAITING), 'the comment that waits');
  assert.equal(ui.text(ui.q('h1')), 'Kommentare auf „demo“');
  assert.equal(ui.q('.segment[data-show=waiting]').getAttribute('aria-pressed'), 'true');
  assert.equal(cards(ui).length, 1, 'only the comment that waits');
  const ben = ui.text(card(ui, WAITING));
  assert.match(ben, /ben@example\.org/);
  assert.match(ben, /Hello Camus/);
  assert.match(ben, /Where can I park near the town hall\?/);
  assert.deepEqual(
    ui.qa('footer button', card(ui, WAITING)).map((b) => ui.text(b)),
    ['Freigeben', 'Als Spam ablehnen', 'Ablehnen: gegen die Regeln', 'Schreiber sperren', 'Löschen'],
  );
  ui.click(ui.q('[data-act=approve]', card(ui, WAITING)));
  await ui.waitFor(() => ui.text(ui.q('.comments-list')) === 'Kein Kommentar wartet.', 'approved');
  const shown = await server.api('GET', '/sites/demo/comments?state=shown');
  assert.deepEqual(shown.json.comments.map((comment) => comment.id).sort(), [SHOWN, WAITING]);
  assert.equal(shown.json.comments.find((comment) => comment.id === WAITING).decided_by, 'tester');

  // the comments that show: Ada's is answered as the editorial team, and the reply shows below it
  ui.click(ui.q('.segment[data-show=shown]'));
  await ui.waitFor(() => cards(ui).length === 2, 'the comments that show');
  assert.equal(ui.q('.segment[data-show=shown]').getAttribute('aria-pressed'), 'true');
  ui.click(ui.q('[data-act=reply]', card(ui, SHOWN)));
  await ui.waitFor(() => ui.dialog(), 'the dialog of the reply');
  assert.equal(ui.text(ui.q('.dialog h2')), 'Ada antworten');
  ui.set(ui.q('.dialog #comment-reply'), 'Yes, it will be online a week later.');
  ui.click(ui.byText('.dialog footer button', 'Antworten'));
  await ui.waitFor(() => !ui.dialog() && cards(ui).length === 3, 'the reply');
  const reply = cards(ui).find((element) => ![SHOWN, WAITING].includes(element.dataset.comment));
  assert.match(ui.text(reply), /tester \(Redaktion\)/);
  assert.match(ui.text(reply), /Yes, it will be online a week later\./);
  assert.equal(ui.q('[data-act=reply]', reply), null, 'nobody answers the editorial team');
  assert.equal(ui.q('[data-act=block]', reply), null, 'nobody blocks the editorial team');
  const replied = (await server.api('GET', '/sites/demo/comments?state=shown')).json.comments;
  assert.equal(replied.find((comment) => comment.id === reply.dataset.comment).parent, SHOWN);

  // Ben's writer goes on the block list, and off it again
  ui.click(ui.q('[data-act=block]', card(ui, WAITING)));
  await ui.waitFor(() => ui.byText('.dialog footer button', 'Schreiber sperren'), 'the question');
  ui.click(ui.byText('.dialog footer button', 'Schreiber sperren'));
  await ui.waitFor(() => ui.q('.comments-blocked tr[data-writer="email:ben@example.org"]'), 'blocked');
  const blocked = (await server.api('GET', '/sites/demo/comments/blocked')).json.writers;
  assert.deepEqual(
    blocked.map((writer) => writer.writer),
    ['email:ben@example.org'],
  );
  ui.click(ui.q('.comments-blocked [data-act=unblock]'));
  await ui.waitFor(() => /Niemand ist gesperrt\./.test(ui.text(ui.q('.comments-blocked'))), 'unblocked');
  assert.deepEqual((await server.api('GET', '/sites/demo/comments/blocked')).json.writers, []);

  // Ben's comment is deleted
  ui.click(ui.q('[data-act=delete]', card(ui, WAITING)));
  await ui.waitFor(() => ui.byText('.dialog footer button', 'Löschen'), 'the question');
  assert.equal(ui.text(ui.q('.dialog h2')), 'Kommentar löschen');
  ui.click(ui.byText('.dialog footer button', 'Löschen'));
  await ui.waitFor(() => !card(ui, WAITING) && cards(ui).length === 2, 'deleted');
  const left = (await server.api('GET', '/sites/demo/comments?state=shown')).json.comments;
  assert.equal(
    left.some((comment) => comment.id === WAITING),
    false,
  );

  // a site that takes no comments says so
  await ui.go('#/comments/blog');
  await ui.waitFor(() => ui.q('#main .empty'), 'the note');
  assert.match(ui.text(ui.q('#main .empty')), /Keine Site, die du moderierst, nimmt Kommentare ihrer Besucher an/);
});

test('Whoever only moderates finds the comments reported, with the reports and the answers of the AI service and the plugins', async (t) => {
  const visitors = visitorsWithReports();
  t.after(() => fs.rmSync(visitors, { recursive: true, force: true }));
  const server = await startServer({
    roles: ['moderator'],
    files: {
      'site-store/demo.yaml':
        'hosts: [demo.localtest.me]\ndefault: true\nbase_url: https://demo.example\ncomments: {types: [article]}\n',
    },
    config: `visitors: {dir: ${visitors}}\nmail: {from: noreply@demo.example}\n`,
  });
  t.after(() => server.stop());

  // the start is the view of the comments, and the bar on the left has nothing else of the content
  const ui = await openUI(server, '');
  ui.closeAfter(t);
  await ui.waitFor(() => card(ui, WAITING), 'the comments that wait');
  assert.match(ui.window.location.hash, /^#\/comments/);
  assert.ok(ui.q('a[href="#/comments"]'), 'the bar has the comments');
  assert.equal(ui.q('a[href="#/content"]'), null, 'the bar has no content');

  // the comments reported: Ben's, which three reports took back, and Ada's, which shows
  ui.click(ui.q('.segment[data-show=reported]'));
  await ui.waitFor(() => cards(ui).length === 2, 'the comments reported');
  const ben = ui.text(card(ui, WAITING));
  assert.match(ben, /Von 3 Besuchern gemeldet: Er wartet, bis du entscheidest/);
  assert.match(ben, /Spam oder Werbung: Advertising\./);
  assert.match(ben, /Rechtswidrig/);
  assert.match(ben, /Der KI-Dienst hat nicht geantwortet/);
  assert.match(ben, /Das Plugin guard hält ihn für Spam: Known spam\./);
  const ada = ui.text(card(ui, SHOWN));
  assert.match(ada, /Von 1 Besucher gemeldet/);
  assert.match(ada, /Gegen die Hausregeln: An attack on a person\./);
  assert.match(ada, /Der KI-Dienst hält ihn für passend: A complaint about the town, not an attack\./);
  assert.match(ada, /Das Plugin guard findet nichts daran auszusetzen/);
  assert.match(ada, /Entschieden von dem Import der Site am/);

  // Ada's is kept: its report ends, and it shows on
  ui.click(ui.q('[data-act=keep]', card(ui, SHOWN)));
  await ui.waitFor(() => cards(ui).length === 1 && card(ui, WAITING), 'kept');
  const kept = (await server.api('GET', '/sites/demo/comments?state=shown')).json.comments;
  assert.deepEqual(
    kept.map((comment) => [comment.id, comment.reports || []]),
    [[SHOWN, []]],
  );
});
