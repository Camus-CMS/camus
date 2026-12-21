// Makes the screenshots of the editorial handbook: every view of SHOTS, in English and in German, as a WebP in
// docs/images/en and docs/images/de, which docs/HANDBOOK.md and docs/HANDBOOK.de.md show (and with them the handbook
// site and the PDFs), and the two of the README in docs/readme. They are made rather than taken by hand, so that they
// follow the UI: run it whenever the UI changed in a way a screenshot shows, and commit them.
//
// For each language a server of its own runs: the binary ../../camus (go build -o camus ./cmd/camus first: the UI is
// embedded in it) or $CAMUS_BIN, on the content, the themes and the extensions as Git has them staged, with an editor
// who may do everything. Before the screenshots, prepare() leaves the demo site as a day of work does: published once,
// then a change saved, a draft, tasks and a comment, so that the views show something to do. Chrome is taken from
// $CHROME, or from where it is usually installed.
//
//   npm install && npm run shots              every screenshot
//   npm run shots -- dashboard editor         only those whose names contain one of the words
//   npm run shots -- readme                   the two of the README

import { execFileSync, spawn } from 'node:child_process';
import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import puppeteer from 'puppeteer-core';

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.join(here, '..', '..');
const BIN = process.env.CAMUS_BIN || path.join(root, 'camus');
const OUT = path.join(root, 'docs', 'images');
const CHROMES = [
  '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  '/Applications/Chromium.app/Contents/MacOS/Chromium',
  '/usr/bin/google-chrome',
  '/usr/bin/chromium',
  '/usr/bin/chromium-browser',
];
// The window: wide enough for the form beside the preview, sharp at twice its pixels where a reader zooms in. A part of
// it (a dialog) is cut out with MARGIN around it.
const WIDTH = 1280;
const HEIGHT = 800;
const SCALE = 2;
const QUALITY = 80;
const MARGIN = 16;
// The editor the screenshots show at the top right.
const USER = 'alex';
const LANGS = ['en', 'de'];

// The texts prepare() writes, in the language of the screenshots.
const TEXTS = {
  en: {
    release: 'The site as it started',
    teaser: 'The first article on the new CMS, with what it is for and how it began.',
    note: 'Two more examples to come.',
    tasks: ['Check the opening hours on the contact page', 'Ask the club for photos of the summer festival'],
    comment: 'Is this still the first one? There are older articles now.',
    reply: 'Right, I will change it to “an early article”.',
    label: 'Short description',
    job: 'Coaches for the youth group',
    market: 'The advent market goes offline after its last evening',
  },
  de: {
    release: 'Die Site zum Start',
    teaser: 'Das erste Model auf dem neuen CMS, wozu es dient und wie es anfing.',
    note: 'Zwei weitere Beispiele folgen.',
    tasks: ['Öffnungszeiten auf der Kontaktseite prüfen', 'Den Verein um Fotos vom Sommerfest bitten'],
    comment: 'Ist das noch das erste? Inzwischen gibt es ältere Artikel.',
    reply: 'Stimmt, ich mache „ein frühes Model“ daraus.',
    label: 'Kurzbeschreibung',
    job: 'Trainerinnen und Trainer für die Jugendgruppe',
    market: 'Der Adventsmarkt geht nach seinem letzten Abend vom Netz',
  },
};

// demo is the content path of a page of the demo site in the language: its English one, or the German one below de/.
const demo = (lang, en, de) => '/sites/demo/' + (lang === 'de' ? 'de/' + (de || en) : en);

// the filter of the media view by the tag of the photos of the demo
const PHOTOS = 'button.filter-chip::-p-text(Photos)';

// The screenshots of the README, which both READMEs show: in English only, in the dark colors and in a wider window,
// in which the form and the preview of a post have room beside each other.
const README = { langs: ['en'], dark: true, width: 1440, height: 900 };
// the post of the Camus Journal both show, whose cover fills the preview
const README_POST = 'posts/releases-like-in-git';

// The screenshots: a view of the editorial UI by its hash (or a page by its url, ready once its selector is there),
// in the language given, after the clicks on the buttons the selectors name, one after the other. The whole window is
// taken, or the element clip names (a dialog) with a margin. A screenshot made in some languages only names them
// (langs), one in the dark colors says so (dark), one in another window gives its size (width, height), and one that
// lies elsewhere than docs/images/<language>/<name>.webp names its file from the root of the repository.
const SHOTS = [
  { name: 'dashboard', hash: () => '#/dashboard' },
  { name: 'content', hash: () => '#/content/demo' },
  { name: 'new-page', hash: () => '#/content/demo', click: '[data-act="new-page"]', clip: '[role="dialog"]' },
  // the program of the Kulturkreis, whose events lie in a folder per working group and in it per year
  {
    name: 'new-event',
    hash: () => '#/content/kulturkreis/programm',
    click: '[data-act="new-event"]',
    clip: '[role="dialog"]',
  },
  // two posts chosen with their icons, now check marks, and the bar below the list that deletes, moves and copies them
  {
    name: 'content-chosen',
    hash: (lang) => '#/content/demo' + (lang === 'de' ? '/de/news' : '/news'),
    click: ['tr[data-name="hello-camus.yaml"] [data-pick]', 'tr[data-name="multisite.yaml"] [data-pick]'],
  },
  { name: 'editor', hash: (lang) => '#/edit' + demo(lang, 'news/hello-camus.yaml') },
  // the original of the board: its translation shares the entries and has no buttons to add, move or delete them
  {
    name: 'entries',
    hash: () => '#/edit/sites/demo/team/board.yaml',
    click: '[data-entries="members"] [data-act="toggle-entry"]',
  },
  {
    name: 'in-page',
    url: (lang) => '/_camus/preview/demo/' + (lang === 'de' ? 'de/bausteine' : 'building-blocks'),
    ready: '.camus-bar',
  },
  {
    name: 'add-element',
    hash: (lang) => '#/edit' + demo(lang, 'building-blocks.yaml', 'bausteine.yaml'),
    click: '.el-add [data-act="add-element"]',
    clip: '[role="dialog"]',
  },
  { name: 'history', hash: (lang) => '#/history' + demo(lang, 'news/hello-camus.yaml') },
  { name: 'media', hash: () => '#/media/demo', click: PHOTOS },
  {
    name: 'file-details',
    hash: () => '#/media/demo',
    click: [PHOTOS, '[data-path="/media/photos/lake.jpg"] [data-act="meta"]'],
    clip: '[role="dialog"]',
  },
  {
    name: 'image-editor',
    hash: () => '#/media/demo',
    // a photo of the first row: one further down lies below the window, where its menu does not open in time
    click: [
      PHOTOS,
      '[data-path="/media/photos/house.jpg"] [data-menu="more"]',
      '[data-path="/media/photos/house.jpg"] [data-action="edit-image"]',
    ],
    clip: '[role="dialog"]',
  },
  // the German translation of an article, with its original opened above the form
  {
    name: 'translation',
    hash: () => '#/edit/sites/demo/de/news/hello-camus.yaml',
    click: 'summary::-p-text(Original (EN))',
  },
  { name: 'tasks', hash: () => '#/tasks' },
  {
    name: 'comment',
    hash: (lang) => '#/edit' + demo(lang, 'news/hello-camus.yaml'),
    click: '.field-comments [data-comment]',
    clip: '[role="dialog"]',
  },
  { name: 'changes', hash: () => '#/changes' },
  {
    name: 'publish',
    hash: () => '#/changes',
    click: '.card[data-scope="site:demo"] footer button',
    clip: '[role="dialog"]',
  },
  { name: 'calendar', hash: () => '#/changes?show=calendar' },
  { name: 'releases', hash: () => '#/releases' },
  { name: 'site-settings', hash: () => '#/edit/sites/demo/_site.yaml' },
  { name: 'account', hash: () => '#/account' },
  {
    name: 'readme-editor',
    ...README,
    file: 'docs/readme/editor.webp',
    hash: () => `#/edit/sites/blog/${README_POST}.yaml`,
  },
  {
    name: 'readme-in-page',
    ...README,
    file: 'docs/readme/in-page.webp',
    url: () => '/_camus/preview/blog/' + README_POST,
    ready: '.camus-bar',
  },
  // last: the browser keeps the width of the preview, and the editors above show it as wide as it is
  {
    name: 'preview-desktop',
    hash: (lang) => '#/edit' + demo(lang, 'news/hello-camus.yaml'),
    click: '.preview-devices [data-device="desktop"]',
    clip: '.preview-pane',
  },
];

// chrome is the program of Chrome: $CHROME, else the first of the usual places that exists.
function chrome() {
  const found = [process.env.CHROME, ...CHROMES].find((file) => file && fs.existsSync(file));
  if (!found) throw new Error('no Chrome found: set CHROME to its program');
  return found;
}

// freePort is a port on 127.0.0.1 that nothing listens on now, for a server.
function freePort() {
  return new Promise((resolve, reject) => {
    const server = net.createServer();
    server.on('error', reject);
    server.listen(0, '127.0.0.1', () => {
      const { port } = server.address();
      server.close(() => resolve(port));
    });
  });
}

// staged puts the content, the themes and the extensions as the Git index has them into dir, with the sites as the
// store has them but without the plugins they name, which are not there; the demo is the site the UI starts with.
function staged(dir) {
  const files = execFileSync('git', ['ls-files', '-z', '--', 'content', 'themes', 'extensions'], { cwd: root });
  execFileSync('git', ['checkout-index', '--force', '-z', '--stdin', '--prefix=' + dir + path.sep], {
    cwd: root,
    input: files,
  });
  const store = path.join(dir, 'content', 'site-store');
  for (const name of fs.readdirSync(store).filter((file) => file.endsWith('.yaml'))) {
    let definition = fs.readFileSync(path.join(store, name), 'utf8');
    definition = definition.replace(/^plugins:\n(?:[ \t]+.*\n?)*/m, '').replace(/^default:.*\n/m, '');
    if (name === 'demo.yaml') definition += 'default: true\n';
    fs.writeFileSync(path.join(store, name), definition);
  }
  fs.mkdirSync(path.join(dir, 'content', 'drafts'), { recursive: true });
}

// startServer starts an editorial server on what staged put into dir and waits until it answers; stop() ends it.
async function startServer(dir) {
  const port = await freePort();
  const config = path.join(dir, 'camus.yaml');
  const folder = (name) => path.join(dir, name);
  fs.writeFileSync(
    config,
    `mode: editorial
listen: "127.0.0.1:${port}"
mounts:
  - {path: /sites, driver: fs, dir: ${folder('content/sites')}}
  - {path: /site-store, driver: fs, dir: ${folder('content/site-store')}}
  - {path: /library, driver: fs, dir: ${folder('content/library')}}
  - {path: /themes, driver: fs, dir: ${folder('themes')}}
  - {path: /extensions, driver: fs, dir: ${folder('extensions')}}
  - {path: /languages, driver: fs, dir: ${folder('languages')}}
publish: {dir: ${folder('releases')}, variants: false}
drafts: {dir: ${folder('content/drafts')}}
user_settings: {dir: ${folder('user-settings')}}
journal: {dir: ${folder('journal')}}
tasks: {dir: ${folder('tasks')}}
workspaces: {dir: ${folder('workspaces')}}
preview_links: {dir: ${folder('preview-links')}}
trash: {dir: ${folder('trash')}}
visitors: {dir: ${folder('visitors')}}
mail: {from: noreply@demo.example}
authz: {dev_user: ${USER}, dev_roles: [editor, publisher, admin]}
`,
  );
  // in dir, where it puts what it keeps without a folder named for it (the queue of e-mails)
  const child = spawn(BIN, ['-config', config], { cwd: dir, stdio: ['ignore', 'pipe', 'pipe'] });
  let log = '';
  child.stdout.on('data', (data) => (log += data));
  child.stderr.on('data', (data) => (log += data));
  const base = `http://127.0.0.1:${port}`;
  for (let tries = 0; ; tries++) {
    try {
      if ((await fetch(base + '/_camus/api/sites')).ok) break;
    } catch {
      // not listening yet
    }
    if (tries > 300 || child.exitCode !== null) {
      child.kill();
      throw new Error('the server did not start:\n' + log);
    }
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  return { base, log: () => log, stop: () => child.kill() };
}

// api makes a request to the API of the editorial server and returns its answer as JSON; one that fails stops the run.
async function api(base, method, apiPath, body) {
  const init = { method, headers: {} };
  if (body !== undefined) {
    init.body = JSON.stringify(body);
    init.headers['Content-Type'] = 'application/json';
  }
  const answer = await fetch(base + '/_camus/api' + apiPath, init);
  const text = await answer.text();
  if (!answer.ok) throw new Error(`${method} ${apiPath}: ${answer.status} ${text}`);
  return text ? JSON.parse(text) : null;
}

// prepared waits until the releases being prepared have gone live: a publish answers once it has begun.
async function prepared(base) {
  for (let tries = 0; tries < 600; tries++) {
    const list = await api(base, 'GET', '/preparations');
    const failed = list.find((preparation) => preparation.state === 'failed');
    if (failed) throw new Error('the release was not prepared: ' + JSON.stringify(failed));
    if (!list.some((preparation) => ['waiting', 'preparing'].includes(preparation.state))) return;
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
  throw new Error('the release took more than two minutes to prepare');
}

// prepare leaves the demo site as a day of work does: published once; then a change of an article saved, another one
// begun in a draft, a third one to go live in two days and an event to go offline after it; two tasks for the editor,
// and a comment with a reply on words of the saved article.
async function prepare(base, lang) {
  const texts = TEXTS[lang];
  await api(base, 'POST', '/publish', { message: texts.release });
  await prepared(base);
  const article = demo(lang, 'news/hello-camus.yaml');
  const saved = await api(base, 'GET', '/models' + article);
  const yaml = saved.yaml.replace(/^( {2}teaser: ).*$/m, `$1${JSON.stringify(texts.teaser)}`);
  await api(base, 'PUT', '/models' + article, { yaml, version: saved.version });
  const other = demo(lang, 'news/multisite.yaml');
  const before = await api(base, 'GET', '/models' + other);
  const teaser = /^ {2}teaser: (.*)$/m.exec(before.yaml);
  const longer = JSON.stringify(teaser[1].replace(/^"|"$/g, '') + ' ' + texts.note);
  await api(base, 'PUT', '/models' + other, {
    yaml: before.yaml.replace(teaser[0], '  teaser: ' + longer),
    draft: true,
    version: before.version,
  });
  const job = demo(lang, 'jobs/youth-coach.yaml', 'jobs/jugendtrainer.yaml');
  const coach = await api(base, 'GET', '/models' + job);
  const retitled = coach.yaml.replace(/^title: .*$/m, 'title: ' + JSON.stringify(texts.job));
  await api(base, 'PUT', '/models' + job, { yaml: retitled, version: coach.version });
  const inDays = (days, hour) => new Date(new Date().setHours(hour, 0, 0, 0) + days * 86400000);
  await api(base, 'POST', '/publish', { message: texts.job, paths: [job], live_at: inDays(2, 9).toISOString() });
  await prepared(base);
  const market = demo(lang, 'events/advent-market.yaml', 'events/adventsmarkt.yaml');
  const event = await api(base, 'GET', '/models' + market);
  const until = inDays(5, 20);
  const local = new Date(until.getTime() - until.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
  await api(base, 'PUT', '/models' + market, {
    yaml: /^meta:\n/m.test(event.yaml)
      ? event.yaml.replace(/^meta:\n/m, `meta:\n  offline_at: "${local}"\n`)
      : event.yaml.replace(/^(title: .*\n)/m, `$1meta:\n  offline_at: "${local}"\n`),
    version: event.version,
  });
  await api(base, 'POST', '/publish', { message: texts.market, paths: [market] });
  await prepared(base);
  const due = new Date(Date.now() + 3 * 86400000).toISOString().slice(0, 10);
  await api(base, 'POST', '/tasks', { title: texts.tasks[0], assignee: USER, due, subject: demo(lang, 'index.yaml') });
  await api(base, 'POST', '/tasks', { title: texts.tasks[1], assignee: USER });
  const quote = texts.teaser.split(' ').slice(1, 3).join(' ');
  const comment = await api(base, 'POST', '/tasks', {
    text: texts.comment,
    subject: article,
    anchor: { field: 'fields.teaser', label: texts.label, quote },
  });
  await api(base, 'POST', '/tasks/' + comment.id + '/comments', { text: texts.reply });
}

// still makes a page hold still for its picture: no transitions, animations or blinking caret, and no messages that
// come and go.
const STILL = `*, *::before, *::after { transition: none !important; animation: none !important; }
* { caret-color: transparent !important; }
.toast { display: none !important; }`;

// settle waits until the page loads nothing more and makes it hold still.
async function settle(page) {
  await page.waitForNetworkIdle({ idleTime: 400, timeout: 20000 }).catch(() => {});
  await page.addStyleTag({ content: STILL }).catch(() => {});
}

// shoot opens what a shot shows in the language, in its window and colors, clicks what it names, and saves the
// picture; it returns its file.
async function shoot(page, base, lang, shot) {
  const file = shot.file ? path.join(root, shot.file) : path.join(OUT, lang, shot.name + '.webp');
  const width = shot.width || WIDTH;
  const height = shot.height || HEIGHT;
  fs.mkdirSync(path.dirname(file), { recursive: true });
  await page.goto('about:blank');
  await page.setViewport({ width, height, deviceScaleFactor: SCALE });
  await page.emulateMediaFeatures([{ name: 'prefers-color-scheme', value: shot.dark ? 'dark' : 'light' }]);
  if (shot.url) {
    await page.goto(base + shot.url(lang), { waitUntil: 'networkidle0' });
    await page.waitForSelector(shot.ready, { timeout: 15000 });
  } else {
    const hash = shot.hash(lang);
    await page.goto(base + '/_camus/ui/' + hash, { waitUntil: 'networkidle0' });
    const view = hash.match(/^#\/(\w+)/)[1];
    await page.waitForSelector(`.view[data-view="${view}"]`, { timeout: 15000 });
  }
  await settle(page);
  for (const selector of [].concat(shot.click || [])) {
    const button = await page.waitForSelector(selector, { visible: true, timeout: 10000 });
    await button.click();
    await settle(page);
  }
  const options = { path: file, type: 'webp', quality: QUALITY };
  if (shot.clip) {
    const element = await page.waitForSelector(shot.clip, { visible: true, timeout: 10000 });
    await settle(page);
    // the picture of what the window shows: one taken beyond it lays the page out again and may catch a frame of the
    // preview before it is drawn anew (an empty page)
    options.captureBeyondViewport = false;
    const box = await element.boundingBox();
    const x = Math.max(0, box.x - MARGIN);
    const y = Math.max(0, box.y - MARGIN);
    options.clip = {
      x,
      y,
      width: Math.min(width, box.x + box.width + MARGIN) - x,
      height: Math.min(height, box.y + box.height + MARGIN) - y,
    };
  }
  await page.screenshot(options);
  return file;
}

// main makes the screenshots the words of the command line name, or all of them, in every language.
async function main() {
  if (!fs.existsSync(BIN)) throw new Error('there is no ' + BIN + ': go build -o camus ./cmd/camus');
  const words = process.argv.slice(2);
  const wanted = SHOTS.filter((shot) => !words.length || words.some((word) => shot.name.includes(word)));
  const browser = await puppeteer.launch({ executablePath: chrome(), headless: true });
  try {
    for (const lang of LANGS) {
      const shots = wanted.filter((shot) => (shot.langs || LANGS).includes(lang));
      if (!shots.length) continue;
      const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-shots-'));
      let server = null;
      try {
        staged(dir);
        server = await startServer(dir);
        await prepare(server.base, lang);
        const context = await browser.createBrowserContext();
        const page = await context.newPage();
        await page.setCookie({ name: 'camus_lang', value: lang, url: server.base });
        for (const shot of shots) {
          const file = await shoot(page, server.base, lang, shot);
          console.log(`${path.relative(root, file)} (${Math.round(fs.statSync(file).size / 1024)} KB)`);
        }
        await context.close();
      } finally {
        if (server) server.stop();
        fs.rmSync(dir, { recursive: true, force: true });
      }
    }
  } finally {
    await browser.close();
  }
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
