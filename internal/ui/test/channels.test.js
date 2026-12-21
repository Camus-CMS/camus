'use strict';
// Channels (see channels.js, channels_api.go): a plugin that is a calendar of the region, made up for the test. The
// content of a folder sends its events there with a category, the editor of a page keeps one of them back; once
// published, the calendar hears of what is sent alone, and what it notes shows on the page, in the overview under
// Plugins and, as it asks the editors to enter the event by hand, among the hints.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { startServer, openUI, waitFor } = require('./harness');

// The calendar: a plugin at an address that speaks the protocol of the plugins (camus.plugin/v1alpha1). heard is what
// it heard: the type of each event, the address of the page and the values of the fields of the channel. With form,
// it takes its events through a form alone: its note has the sheet to enter there, with an action that says it was
// entered (actions: what it was asked) and one that says it was taken out there, each offered as the note says; a
// page withdrawn after that asks to take it out there; its target fetches a feed as well. max: the most characters the
// form takes for the text of the sheet; write: the sheet has a tip as well, which the AI service writes. The AI service
// may suggest the category.
async function fakeCalendar(t, { form = false, max = 0, write = false } = {}) {
  const calendar = { heard: [], actions: [] };
  const sheet = (page, changed) => [
    { label: 'Title', value: page.title, changed },
    { label: 'Text', value: 'A market in the castle square.\nWith mulled wine.', kind: 'long', max },
    { label: 'Image', value: 'https://demo.localtest.me/media/market.jpg', kind: 'file', help: 'Upload it' },
    ...(write ? [{ label: 'Tip', value: 'A market.', kind: 'long', write: 'An inviting tip for the radio' }] : []),
  ];
  const manifest = {
    api: 'camus.plugin/v1alpha1',
    id: 'regiocal',
    version: '1.0.0',
    title: 'Regional calendar',
    events: [{ type: 'camus.page.published' }, { type: 'camus.page.changed' }, { type: 'camus.page.withdrawn' }],
    channel: {
      page_types: ['event'],
      fields: [
        {
          name: 'category',
          label: 'Category',
          type: 'select',
          options: ['Concert', 'Market'],
          suggest: 'What the event is above all',
        },
      ],
    },
    translations: {
      de: {
        'Regional calendar': 'Regionalkalender',
        Category: 'Kategorie',
        Concert: 'Konzert',
        Market: 'Markt',
        'Enter it in the form': 'Im Formular eintragen',
        'Entered in the form': 'Im Formular eingetragen',
        'Mark as entered': 'Als eingetragen markieren',
        'Mark as taken out': 'Als herausgenommen markieren',
        Title: 'Titel',
        'Upload it': 'Lade es hoch',
        'Take it out there': 'Dort herausnehmen',
        'Noted as entered.': 'Als eingetragen notiert.',
        'Noted: it is no longer there.': 'Notiert: Sie ist dort nicht mehr.',
        'The address it knows': 'Die Adresse, die er kennt',
      },
    },
  };
  if (form) {
    manifest.channel.feed = true;
    manifest.actions = ['entered', 'taken-out'].map((id) => ({
      id,
      context: 'page',
      page_types: ['event'],
      role: 'editor',
      label: id === 'entered' ? 'Mark as entered' : 'Mark as taken out',
      by_note: true,
    }));
  }
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (d) => (body += d));
    req.on('end', () => {
      res.setHeader('Content-Type', 'application/json');
      if (req.method === 'GET' && req.url === '/v1alpha1/health') return res.end('{}');
      if (req.method === 'GET' && req.url === '/v1alpha1/manifest') return res.end(JSON.stringify(manifest));
      if (req.method === 'POST' && req.url === '/v1alpha1/actions/entered') {
        const action = JSON.parse(body);
        calendar.actions.push(action);
        const note = { state: 'done', text: 'Entered in the form', link: 'https://regiocal.example/form' };
        note.sheet = sheet(action.page, false);
        note.actions = ['taken-out'];
        return res.end(JSON.stringify({ message: 'Noted as entered.', note }));
      }
      if (req.method === 'POST' && req.url === '/v1alpha1/actions/taken-out') {
        calendar.actions.push(JSON.parse(body));
        return res.end(JSON.stringify({ message: 'Noted: it is no longer there.', forget: true }));
      }
      if (req.method !== 'POST' || req.url !== '/v1alpha1/events') {
        res.statusCode = 404;
        return res.end('{"error":"no such thing"}');
      }
      const event = JSON.parse(body);
      const page = event.data.page;
      calendar.heard.push({ type: event.type, url: page.url, channel: page.channel || {}, ld: page.jsonld });
      let reply = { note: { state: 'todo', text: 'Enter it in the form', link: 'https://regiocal.example/form' } };
      if (event.type === 'camus.page.withdrawn') {
        reply = form
          ? { note: { state: 'todo', text: 'Take it out there', actions: ['taken-out'] } }
          : { forget: true };
      } else if (form) {
        reply.note.sheet = sheet(page, Boolean(page.note));
        reply.note.actions = page.note ? ['entered', 'taken-out'] : ['entered'];
      }
      if (event.type !== 'camus.page.withdrawn') {
        // values for fields of the page: one the type of an event has, one it has not
        reply.note.proposals = [
          { field: 'address', value: 'Castle square 1, Lindenhain', label: 'The address it knows' },
          { field: 'ticket_url', value: 'https://regiocal.example/tickets' },
        ];
      }
      res.end(JSON.stringify(reply));
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  t.after(() => server.close());
  calendar.url = `http://127.0.0.1:${server.address().port}`;
  return calendar;
}

// day is the date the given number of days from today, as an event writes it.
const day = (days) => new Date(Date.now() + days * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);

// ADVENT_MARKET is the advent market of the demo, a month from now whenever the tests run: an event that is over goes
// to no channel (see eventEnd in internal/plugins/pages.go), and that of the demo was over on 13 December 2026.
const ADVENT_MARKET = `type: event
title: "Advent market"
fields:
  start: "${day(30)}"
  end: "${day(31)}"
  location: "Castle square"
  teaser: "Two days of Christmas market with choirs."
  body: |
    Open all day.
`;

// start starts the server with the calendar (form, max, write: see fakeCalendar); ai: the site uses the AI service for
// its channels.
async function start(t, { form = false, max = 0, write = false, ai = false, files = {} } = {}) {
  const calendar = await fakeCalendar(t, { form, max, write });
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-channels-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const server = await startServer({
    ai,
    config: `live: {poll_interval: 100ms}\nplugin_data: {dir: ${dir}}\nplugins:\n  regiocal: {url: "${calendar.url}", rights: [channel, actions]}\n`,
    files: {
      'site-store/demo.yaml':
        'hosts: [localhost, demo.localtest.me]\ndefault: true\nlanguages: [en, de]\nplugins: {regiocal: {}}\n' +
        'base_url: https://demo.localtest.me\n' +
        (ai ? 'ai: [channels]\n' : ''),
      'sites/demo/events/advent-market.yaml': ADVENT_MARKET,
      ...files,
    },
  });
  t.after(() => server.stop());
  await waitFor(
    async () => {
      const list = await server.api('GET', '/plugins');
      return list.json && list.json.plugins.every((p) => p.ready);
    },
    { what: 'the plugin' },
  );
  // it heard that nothing is live yet: what goes live next goes to it
  await waitFor(() => fs.existsSync(path.join(dir, 'regiocal', 'cursor.json')), { what: 'the cursor' });
  const ui = await openUI(server, '#/content/demo/events');
  ui.closeAfter(t, { junk: true });
  return { server, calendar, ui };
}

const FOLDER_META = 'sites/demo/events/_meta/_folder.yaml';
const optionTexts = (ui, select) => [...select.options].map((o) => ui.text(o));

test('A folder sends its events to a calendar, a page keeps back, and what the calendar notes shows', async (t) => {
  const { server, calendar, ui } = await start(t);

  // The folder sends its pages, filed under a category.
  await ui.waitFor(() => ui.q('[data-menu=folder]'), 'the menu of the folder');
  ui.click(ui.menuItem('[data-menu=folder]', 'folder-channels'));
  const choice = await ui.waitFor(() => ui.q('.dialog [data-channel-choice=regiocal]'), 'the dialog');
  assert.equal(ui.text(ui.q('.dialog h2')), 'Kanäle des Ordners /events');
  assert.deepEqual(optionTexts(ui, choice), ['Nicht gesendet', 'Seine Seiten senden']);
  assert.match(ui.text(ui.dialog()), /Regionalkalender/);
  assert.match(ui.text(ui.dialog()), /Nimmt Seiten der Typen event an\./);
  ui.set(choice, 'send');
  const category = await ui.waitFor(() => ui.q('.dialog [data-channel-field=category]'), 'the field of the channel');
  assert.deepEqual(optionTexts(ui, category), ['—', 'Konzert', 'Markt']);
  ui.set(category, 'Market');
  ui.click(ui.byText('.dialog footer button', 'Speichern'));
  await ui.waitFor(() => server.exists(FOLDER_META), 'saved in the metadata of the folder');
  assert.match(server.read(FOLDER_META), /channels:\n\s+regiocal:\n\s+category: Market/);

  // A page of it shows what the folder chooses, and keeps back.
  await ui.go('#/edit/sites/demo/events/spring-concert.yaml');
  const own = await ui.waitFor(() => ui.q('.channels-section [data-channel-choice=regiocal]'), 'the section');
  assert.ok(!ui.q('.channels-section').hidden, 'the section is there');
  assert.deepEqual(optionTexts(ui, own), ['Wie der Ordner events: gesendet', 'Senden', 'Nicht senden']);
  assert.match(ui.text(ui.q('.channels-section summary')), /gesendet an Regionalkalender/);
  assert.equal(ui.q('.channels-section [data-channel-field=category] option').textContent, 'Wie oben: Markt');
  ui.set(own, 'stop');
  assert.match(ui.text(ui.q('.channels-section summary')), /nicht gesendet/);
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(
    () => /regiocal: false/.test(server.read('sites/demo/events/spring-concert.yaml')),
    'saved in the page',
  );

  // Published: the calendar hears of the events of the folder, not of the one kept back, nor of any other page.
  assert.equal((await server.api('POST', '/publish', {})).status, 201);
  await waitFor(() => calendar.heard.length > 0, { what: 'what the calendar hears' });
  await new Promise((resolve) => setTimeout(resolve, 500));
  const urls = calendar.heard.map((h) => h.url);
  assert.ok(urls.includes('/events/advent-market'), 'the advent market: ' + urls.join(' '));
  assert.ok(!urls.includes('/events/spring-concert'), 'not the page kept back');
  assert.ok(
    urls.every((u) => u.startsWith('/events/') && u !== '/events/archive' && u !== '/events'),
    'events alone: ' + urls.join(' '),
  );
  const advent = calendar.heard.find((h) => h.url === '/events/advent-market');
  assert.equal(advent.type, 'camus.page.published');
  assert.deepEqual(advent.channel, { category: 'Market' });
  assert.equal(advent.ld['@type'], 'Event');
  assert.equal(advent.ld.location.name, 'Castle square');

  // The editor of a page shows what the calendar noted.
  await ui.go('#/edit/sites/demo/events/advent-market.yaml');
  const note = await ui.waitFor(() => ui.q('.channels-section [data-channel-note=regiocal]'), 'the note');
  assert.match(ui.text(note), /zu tun/);
  assert.match(ui.text(note), /Im Formular eintragen/);
  assert.equal(note.querySelector('a').getAttribute('href'), 'https://regiocal.example/form');
  assert.ok(ui.q('.channels-section').open, 'open, as the page is sent');

  // The value the calendar proposes for a field of the page goes into the form with a click, in the section and in
  // the line of the plugins alike, and is saved with the page; none is offered for a field the type has not.
  const proposal = await ui.waitFor(() => note.querySelector('[data-proposal=address]'), 'the proposal');
  assert.match(ui.text(proposal), /Die Adresse, die er kennt: Castle square 1, Lindenhain/);
  await ui.waitFor(() => ui.q('.plugin-strip [data-proposal=address]'), 'in the line of the plugins as well');
  assert.ok(!ui.q('[data-proposal=ticket_url]'), 'none for a field the type has not');
  ui.click(proposal.querySelector('[data-act=propose]'));
  assert.equal(ui.q('#sf-address').value, 'Castle square 1, Lindenhain');
  await ui.waitFor(() => !ui.q('[data-proposal=address]'), 'offered no more, once taken');
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(
    () => /address: Castle square 1, Lindenhain/.test(server.read('sites/demo/events/advent-market.yaml')),
    'saved in the page',
  );

  // The overview under Plugins lists it.
  await ui.go('#/plugins/demo');
  const row = await ui.waitFor(
    () => ui.q('[data-card=channels] tr[data-address="/events/advent-market"]'),
    'the row of the page',
  );
  assert.match(ui.text(row), /zu tun/);
  assert.match(ui.text(row), /Kategorie: Markt/);
  assert.ok(!ui.q('[data-card=channels] tr[data-address="/events/spring-concert"]'), 'not the page kept back');

  // The hints name it, with the task made for whoever published.
  await ui.go('#/tasks?show=hints&subject=' + encodeURIComponent('/sites/demo/events/advent-market.yaml'));
  const hint = await ui.waitFor(() => ui.q('tr[data-hint=channel]'), 'the hint');
  assert.match(ui.text(hint), /Regionalkalender: zu tun/);
  assert.match(ui.text(hint), /Im Formular eintragen/);
  assert.ok(hint.querySelector('[data-task]'), 'the task made of it');
});

test('What to enter by hand in the form of a channel, the feed of its target, and a note dropped', async (t) => {
  const { server, calendar, ui } = await start(t, {
    form: true,
    files: { [FOLDER_META]: 'channels:\n  regiocal: {category: Market}\n' },
  });
  const copied = [];
  Object.defineProperty(ui.window.navigator, 'clipboard', {
    configurable: true,
    value: { writeText: async (value) => copied.push(value) },
  });

  // The dialog of the folder tells where the live servers serve the feed, and that they do not run the plugin yet.
  await ui.waitFor(() => ui.q('[data-menu=folder]'), 'the menu of the folder');
  ui.click(ui.menuItem('[data-menu=folder]', 'folder-channels'));
  const feed = await ui.waitFor(() => ui.q('.dialog [data-feed=regiocal]'), 'the feed in the dialog');
  const hrefs = [...feed.querySelectorAll('a')].map((a) => a.getAttribute('href'));
  assert.deepEqual(hrefs, [
    'https://demo.localtest.me/-/channels/regiocal.ics',
    'https://demo.localtest.me/-/channels/regiocal.jsonld',
  ]);
  assert.match(ui.text(feed), /Regionalkalender: das Ziel holt seinen Feed ab/);
  assert.match(ui.text(feed), /Die Live-Server führen das Plugin nicht aus/);
  ui.click(ui.byText('.dialog footer button', 'Abbrechen'));

  // Published: the note of the advent market has a sheet, to enter by hand. The line of the plugins at the top of the
  // editor shows how it stands, the sheet, and of the actions only the one that fits: it is to be entered.
  assert.equal((await server.api('POST', '/publish', {})).status, 201);
  await waitFor(() => calendar.heard.some((h) => h.url === '/events/advent-market'), { what: 'the advent market' });
  await ui.go('#/edit/sites/demo/events/advent-market.yaml');
  const open = await ui.waitFor(
    () => ui.q('.channels-section [data-channel-note=regiocal] [data-act=sheet]'),
    'the button of the sheet',
  );
  assert.equal(ui.text(open), 'Von Hand eintragen …');
  const strip = await ui.waitFor(() => ui.q('.plugin-strip [data-plugin=regiocal]'), 'the line of the plugins');
  const stripText = () => ui.text(ui.q('.plugin-strip [data-plugin=regiocal]'));
  const stripActions = () => ui.qa('.plugin-strip [data-plugin=regiocal] [data-action]').map((b) => ui.text(b));
  assert.match(ui.text(strip), /Regionalkalender: zu tun Im Formular eintragen Dort öffnen Von Hand eintragen …/);
  assert.deepEqual(stripActions(), ['Als eingetragen markieren']);
  ui.click(strip.querySelector('[data-act=sheet]'));
  await ui.waitFor(() => ui.q('.dialog [data-sheet=regiocal]'), 'the sheet from the line of the plugins');
  ui.click(ui.byText('.dialog footer button', 'Schließen'));
  await ui.waitFor(() => !ui.dialog(), 'the sheet closed');
  ui.click(open);
  const sheet = await ui.waitFor(() => ui.q('.dialog [data-sheet=regiocal]'), 'the sheet');
  assert.equal(ui.text(ui.q('.dialog h2')), 'Regionalkalender: Advent market');
  assert.equal(ui.q('.dialog [data-act=open-form]').getAttribute('href'), 'https://regiocal.example/form');
  const entries = ui.qa('[data-sheet-entry]', sheet);
  assert.equal(entries.length, 3);
  assert.match(ui.text(entries[0]), /^Titel/);
  assert.equal(entries[0].querySelector('input').value, 'Advent market');
  assert.ok(!entries[0].classList.contains('changed'), 'nothing changed: nothing was entered yet');
  assert.equal(entries[1].querySelector('textarea').value, 'A market in the castle square.\nWith mulled wine.');
  assert.equal(
    entries[2].querySelector('a.sheet-file').getAttribute('href'),
    'https://demo.localtest.me/media/market.jpg',
  );
  assert.match(ui.text(entries[2]), /Lade es hoch/);
  ui.click(entries[1].querySelector('[data-act=copy]'));
  await ui.waitFor(() => ui.toasts().includes('Kopiert.'), 'copied');
  assert.deepEqual(copied, ['A market in the castle square.\nWith mulled wine.']);

  // Entered: the action of the plugin, with the note and its sheet (which offers no other action yet); the section
  // and the line of the plugins both show the note it answers, and now the action that fits it.
  assert.deepEqual(
    ui.qa('.dialog footer button').map((b) => ui.text(b)),
    ['Als eingetragen markieren', 'Schließen'],
  );
  ui.click(ui.byText('.dialog footer button', 'Als eingetragen markieren'));
  await ui.waitFor(() => calendar.actions.length === 1, 'the action');
  const action = calendar.actions[0];
  assert.equal(action.action, 'entered');
  assert.equal(action.page.url, '/events/advent-market');
  assert.equal(action.page.note.sheet.length, 3);
  await ui.waitFor(() => ui.toasts().some((m) => /Als eingetragen notiert\./.test(m)), 'the message of the plugin');
  await ui.waitFor(
    () => /dort Im Formular eingetragen/.test(ui.text(ui.q('.channels-section [data-channel-note=regiocal]'))),
    'the note it answered, in the section',
  );
  await ui.waitFor(() => /dort Im Formular eingetragen/.test(stripText()), 'and in the line of the plugins');
  assert.deepEqual(stripActions(), ['Als herausgenommen markieren']);
  // what no longer fits (from a view shown before): refused
  const again = await server.api('POST', '/sites/demo/plugins/regiocal/actions/entered', {
    page: '/sites/demo/events/advent-market.yaml',
  });
  assert.equal(again.status, 409);
  assert.equal(calendar.actions.length, 1);

  // The overview: the feed, and the sheet of the page.
  await ui.go('#/plugins/demo');
  const row = await ui.waitFor(
    () => ui.q('[data-card=channels] tr[data-address="/events/advent-market"]'),
    'the row of the page',
  );
  assert.ok(ui.q('[data-card=channels] [data-feed=regiocal]'), 'the feed in the overview');
  assert.ok(row.querySelector('[data-act=sheet]'), 'the sheet in the overview');
  assert.ok(!row.querySelector('[data-act=forget-note]'), 'a page sent keeps its note');

  // Sent again (after the program or the profile of the channel changed, say): the calendar hears of every page sent
  // to it once more, and notes it anew.
  const heardBefore = calendar.heard.length;
  ui.click(ui.q('[data-card=channels] th [data-act=resend][data-channel=regiocal]'));
  await ui.waitFor(() => ui.dialog(), 'the question');
  assert.match(ui.text(ui.dialog()), /Jede Seite, die an Regionalkalender gesendet wird, noch einmal senden\?/);
  ui.click(ui.byText('.dialog footer button', 'Erneut senden'));
  await ui.waitFor(() => ui.toasts().some((m) => /Erneut gesendet/.test(m)), 'sent again');
  await waitFor(
    () =>
      calendar.heard
        .slice(heardBefore)
        .some((h) => h.type === 'camus.page.changed' && h.url === '/events/advent-market'),
    { what: 'the advent market sent again' },
  );

  // No longer sent: the calendar asks to take it out there; once it is, a publisher drops the note.
  server.write(
    'sites/demo/events/advent-market.yaml',
    server.read('sites/demo/events/advent-market.yaml') + 'meta: {channels: {regiocal: false}}\n',
  );
  assert.equal((await server.api('POST', '/publish', {})).status, 201);
  await waitFor(
    () => calendar.heard.some((h) => h.type === 'camus.page.withdrawn' && h.url === '/events/advent-market'),
    { what: 'the page withdrawn' },
  );
  await ui.go('#/dashboard');
  await ui.go('#/plugins/demo');
  const drop = await ui.waitFor(
    () => ui.q('[data-card=channels] tr[data-address="/events/advent-market"] [data-act=forget-note]'),
    'the button that drops the note',
  );
  assert.match(ui.text(drop.closest('td')), /nicht mehr gesendet/);
  assert.match(ui.text(drop.closest('td')), /Dort herausnehmen/);
  ui.click(drop);
  await ui.waitFor(() => ui.dialog(), 'the question');
  assert.match(ui.text(ui.dialog()), /Verwerfen, was Regionalkalender zu Advent market notiert hat\?/);
  ui.click(ui.byText('.dialog footer button', 'Verwerfen'));
  await ui.waitFor(
    () => !ui.q('[data-card=channels] tr[data-address="/events/advent-market"]'),
    'the page gone from the overview',
  );
});

test('The AI service suggests the value of a field of a channel, writes the texts of its sheet, and revises them there', async (t) => {
  const { server, calendar, ui } = await start(t, {
    form: true,
    max: 30,
    write: true,
    ai: true,
    files: { [FOLDER_META]: 'channels:\n  regiocal: {category: Market}\n' },
  });
  // Suggest: the service reads the texts of the page and picks one of the choices; it goes into the field.
  await ui.go('#/edit/sites/demo/events/advent-market.yaml');
  const suggest = await ui.waitFor(
    () => ui.q('.channels-section [data-channel=regiocal] [data-act=suggest]'),
    'the button that suggests',
  );
  assert.equal(ui.text(suggest), 'Vorschlagen');
  const select = ui.q('.channels-section [data-channel-field=category]');
  assert.equal(select.value, '', 'the page takes the category of its folder');
  ui.click(suggest);
  await ui.waitFor(() => select.value === 'Concert', 'the suggested category');
  const asked = server.ai.requests.at(-1).messages;
  assert.match(asked[0].content, /What the event is above all/);
  assert.match(asked[1].content, /Advent market/);
  ui.click(ui.byText('button', 'Speichern'));
  await ui.waitFor(
    () => /regiocal:\s*\n\s+category: Concert/.test(server.read('sites/demo/events/advent-market.yaml')),
    'the category saved',
  );

  // Published: the text of the sheet is longer than the form takes; the service wrote it shorter, and the sheet offers
  // that, marked, with the text of the page below. The tip it wrote as the channel asks.
  assert.equal((await server.api('POST', '/publish', {})).status, 201);
  await waitFor(() => calendar.heard.some((h) => h.url === '/events/advent-market'), { what: 'the advent market' });
  await ui.go('#/dashboard');
  await ui.go('#/edit/sites/demo/events/advent-market.yaml');
  ui.click(
    await ui.waitFor(
      () => ui.q('.channels-section [data-channel-note=regiocal] [data-act=sheet]'),
      'the button of the sheet',
    ),
  );
  const sheet = await ui.waitFor(() => ui.q('.dialog [data-sheet=regiocal]'), 'the sheet');
  const text = ui.qa('[data-sheet-entry]', sheet)[1];
  assert.equal(text.querySelector('.sheet-value textarea').value, 'Ein Markt am Schloss.');
  assert.equal(ui.text(text.querySelector('[data-text=shortened]')), 'vom KI-Dienst gekürzt');
  assert.equal(text.querySelector('.sheet-whole textarea').value, 'A market in the castle square.\nWith mulled wine.');
  const tip = ui.qa('[data-sheet-entry]', sheet)[3];
  assert.equal(tip.querySelector('.sheet-value textarea').value, 'Glühwein am Schloss.');
  assert.equal(ui.text(tip.querySelector('[data-text=written]')), 'vom KI-Dienst geschrieben');
  // What the channel asks the service after a publish goes on in the background, for the other events as well: the
  // request looked for is among the latest, but on a slow computer not always the last.
  const asks = (pattern) => server.ai.requests.findLast((request) => pattern.test(request.messages[0].content));
  assert.ok(asks(/An inviting tip for the radio/), 'the request of the tip');
  assert.equal(ui.qa('[data-sheet-entry]', sheet)[0].querySelector('[data-menu=ai-sheet]'), null, 'a line has none');
  assert.equal(ui.qa('[data-sheet-entry]', sheet)[2].querySelector('[data-menu=ai-sheet]'), null, 'a file has none');

  // Revised in the sheet as the editor says: the suggestion, counted against the limit, is kept for everybody.
  const menu = (entry, action) => {
    ui.click(entry.querySelector('[data-menu=ai-sheet]'));
    ui.click(entry.querySelector(`[data-action=${action}]`));
  };
  menu(text, 'revise');
  const instructions = await ui.waitFor(
    () => ui.qa('.dialog').at(-1).querySelector('textarea[aria-label="Was soll sich ändern?"]'),
    'the question what should change',
  );
  ui.set(instructions, 'für Kinder');
  ui.click(ui.byText('.dialog button', 'Schreiben'));
  const suggestion = await ui.waitFor(
    () => ui.qa('.dialog').at(-1).querySelector('textarea[aria-label="Vorschlag"]'),
    'the suggestion',
  );
  assert.equal(suggestion.value, 'Für Kinder: ein Markt.');
  assert.equal(ui.text(ui.qa('.dialog').at(-1).querySelector('[data-count]')), '22 von höchstens 30 Zeichen');
  const revision = asks(/as the editor asks/);
  assert.match(revision.messages[0].content, /as the editor asks: für Kinder/);
  assert.equal(revision.messages[1].content, 'Ein Markt am Schloss.');
  ui.click(ui.byText('.dialog button', 'Übernehmen'));
  const revised = await ui.waitFor(() => {
    const entry = ui.qa('.dialog [data-sheet=regiocal] [data-sheet-entry]')[1];
    return entry && entry.querySelector('[data-text=revised]') ? entry : null;
  }, 'the revised text');
  assert.equal(revised.querySelector('.sheet-value textarea').value, 'Für Kinder: ein Markt.');
  const { json } = await server.api('GET', '/sites/demo/channels?path=/sites/demo/events/advent-market.yaml');
  const kept = json.channels[0].note.sheet[1];
  assert.equal(kept.revised, 'Für Kinder: ein Markt.');
  assert.equal(kept.text, 'Ein Markt am Schloss.', 'the text of the service stays below it');

  // Undone: the text of the service again.
  menu(revised, 'undo');
  await ui.waitFor(() => {
    const entry = ui.qa('.dialog [data-sheet=regiocal] [data-sheet-entry]')[1];
    return entry && entry.querySelector('.sheet-value textarea').value === 'Ein Markt am Schloss.';
  }, 'the revision undone');
});
