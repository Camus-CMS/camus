// Takes the pictures of the catalog of the repository (catalog/, see its README): a screenshot by Chrome, as WebP, of
// every page PICTURES names, on a screen and on a phone, light and dark. It starts a Camus of its own on a free port
// with the demo sites of the last commit, each on <site>.localhost (and the demo site once more as "paper", with the
// theme Paper), and the extensions and themes as they are, writes the pictures into catalog/ as <package>-<name>.webp,
// names them in the page of each package (pictures:), and removes the pictures of a package it no longer takes. Chrome
// is taken from $CHROME, or from where it is usually installed.
//
//   node tools/catalog-pictures/catalog-pictures.js [package …]
import { execFileSync, execSync, spawn } from 'node:child_process';
import {
  cpSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  openSync,
  readdirSync,
  readFileSync,
  rmSync,
  unlinkSync,
  writeFileSync,
} from 'node:fs';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, '..', '..');
const catalog = join(root, 'catalog');
const CHROMES = [
  '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  '/Applications/Chromium.app/Contents/MacOS/Chromium',
  '/usr/bin/google-chrome',
  '/usr/bin/chromium',
  '/usr/bin/chromium-browser',
];

const SCREEN = { width: 1280, height: 800 };
const PHONE = { width: 390, height: 844, mobile: true };

// shot is a picture: its name, the site and the path of the page, and how it is taken (PHONE, dark: true, and at, a
// selector of what is to be at the top).
const shot = (name, site, path, ...how) => ({ name, site, path, ...SCREEN, ...Object.assign({}, ...how) });
const DARK = { dark: true };

// The pictures of each package, the first the one its card shows.
const PICTURES = {
  aurora: [
    shot('home', 'blog', '/'),
    shot('post', 'blog', '/posts/hello-camus'),
    shot('posts', 'blog', '/posts'),
    shot('events', 'blog', '/events'),
    shot('dark', 'blog', '/', DARK),
    shot('phone', 'blog', '/', PHONE),
    shot('phone-post', 'blog', '/posts/hello-camus', PHONE, DARK),
  ],
  civic: [
    shot('home', 'lindenhain', '/'),
    shot('register', 'lindenhain', '/leistungen'),
    shot('service', 'lindenhain', '/leistungen/wohnsitz-anmelden'),
    shot('office', 'lindenhain', '/dienststellen/buergerbuero'),
    shot('easy-read', 'lindenhain', '/leichte-sprache'),
    shot('statement', 'lindenhain', '/barrierefreiheit'),
    shot('dark', 'lindenhain', '/leistungen/personalausweis', DARK),
    shot('phone', 'lindenhain', '/', PHONE),
    shot('phone-register', 'lindenhain', '/leistungen', PHONE),
    shot('phone-service', 'lindenhain', '/leistungen/personalausweis', PHONE, DARK),
  ],
  club: [
    shot('jobs', 'demo', '/jobs'),
    shot('job', 'demo', '/jobs/youth-coach'),
    shot('team', 'demo', '/team'),
    shot('member', 'demo', '/team/anna-berger'),
    shot('phone', 'demo', '/jobs', PHONE),
  ],
  conference: [
    shot('program', 'fachtag', '/program'),
    shot('home', 'fachtag', '/'),
    shot('session', 'fachtag', '/program/wednesday/ai-panel'),
    shot('speaker', 'fachtag', '/speakers/selin-aydin'),
    shot('speakers', 'fachtag', '/speakers'),
    shot('dark', 'fachtag', '/program', DARK),
    shot('phone', 'fachtag', '/program', PHONE),
    shot('phone-home', 'fachtag', '/', PHONE),
    shot('phone-session', 'fachtag', '/program/wednesday/ai-panel', PHONE, DARK),
  ],
  culture: [
    shot('home', 'kulturkreis', '/'),
    shot('program', 'kulturkreis', '/programm'),
    shot('event', 'kulturkreis', '/programm/kabarett-theater/2026/sommernachtstraum'),
    shot('groups', 'kulturkreis', '/arbeitskreise'),
    shot('phone', 'kulturkreis', '/', PHONE),
    shot('phone-program', 'kulturkreis', '/programm', PHONE),
  ],
  demo: [
    shot('home', 'demo', '/'),
    shot('gallery', 'demo', '/building-blocks', { at: '.el-gallery' }),
    shot('post', 'demo', '/news/hello-camus'),
    shot('phone', 'demo', '/', PHONE),
  ],
  docs: [
    shot('page', 'handbook', '/getting-started/the-essentials'),
    shot('home', 'handbook', '/'),
    shot('steps', 'handbook', '/pages/finding-and-creating-pages', { at: '.el-steps' }),
    shot('dark', 'handbook', '/reference/keyboard-shortcuts', DARK),
    shot('phone', 'handbook', '/getting-started/the-essentials', PHONE),
    shot('phone-dark', 'handbook', '/pages/finding-and-creating-pages', PHONE, DARK),
  ],
  newspaper: [
    shot('front', 'rundschau', '/'),
    shot('article', 'rundschau', '/politik/haushalt-2027'),
    shot('section', 'rundschau', '/kultur'),
    shot('dark', 'rundschau', '/', DARK),
    shot('phone', 'rundschau', '/', PHONE),
    shot('phone-article', 'rundschau', '/politik/haushalt-2027', PHONE),
  ],
  paper: [
    shot('home', 'paper', '/'),
    shot('article', 'paper', '/news/hello-camus'),
    shot('event', 'paper', '/events/advent-market'),
    shot('phone', 'paper', '/', PHONE),
  ],
  podcast: [
    shot('home', 'hoerweite', '/'),
    shot('episode', 'hoerweite', '/folgen/wochenmarkt'),
    shot('voice', 'hoerweite', '/stimmen/marianne-kessler'),
    shot('voices', 'hoerweite', '/stimmen'),
    shot('about', 'hoerweite', '/ueber'),
    shot('dark', 'hoerweite', '/folgen/stadtbibliothek', DARK),
    shot('phone', 'hoerweite', '/', PHONE),
    shot('phone-episode', 'hoerweite', '/folgen/wochenmarkt', PHONE, DARK),
  ],
};

const wanted = process.argv.slice(2);
for (const name of wanted) {
  if (!PICTURES[name]) throw new Error(`no package ${name}; known: ${Object.keys(PICTURES).join(', ')}`);
}
const packages = wanted.length ? wanted : Object.keys(PICTURES);

const tmp = mkdtempSync(join(tmpdir(), 'camus-pictures-'));
const children = [];

// main takes the pictures of the packages, and stops Camus and Chrome again.
async function main() {
  try {
    const port = await startCamus();
    const cdp = await startChrome();
    const { targetId } = await cdp.send('Target.createTarget', { url: 'about:blank' });
    const { sessionId } = await cdp.send('Target.attachToTarget', { targetId, flatten: true });
    await cdp.send('Page.enable', {}, sessionId);
    for (const name of packages) {
      const files = [];
      for (const picture of PICTURES[name]) {
        const file = `${name}-${picture.name}.webp`;
        writeFileSync(join(catalog, file), await take(cdp, sessionId, port, picture));
        files.push(file);
      }
      namePictures(name, files);
      console.log(`${name}: ${files.length} pictures`);
    }
  } finally {
    await Promise.all(
      children.map((child) =>
        child.exitCode === null && child.signalCode === null
          ? new Promise((resolve) => child.once('exit', resolve).kill())
          : null,
      ),
    );
    rmSync(tmp, { recursive: true, force: true, maxRetries: 5 });
  }
}

// startCamus starts an editorial server with the sites of the last commit, and the extensions and themes as they are,
// and returns its port.
async function startCamus() {
  execSync(`git archive HEAD content | tar -x -C "${tmp}"`, { cwd: root });
  cpSync(join(root, 'extensions'), join(tmp, 'extensions'), { recursive: true });
  cpSync(join(root, 'themes'), join(tmp, 'themes'), { recursive: true });
  const store = join(tmp, 'content', 'site-store');
  for (const file of readdirSync(store)) {
    const site = file.replace(/\.yaml$/, '');
    const yaml = readFileSync(join(store, file), 'utf8');
    writeFileSync(
      join(store, file),
      yaml.replace(/^hosts:.*$/m, `hosts: [${site}.localhost]`).replace(/^default:.*\n/m, ''),
    );
  }
  // the theme Paper has no demo site of its own: the demo site with it
  const sites = join(tmp, 'content', 'sites');
  cpSync(join(sites, 'demo'), join(sites, 'paper'), { recursive: true });
  const settings = readFileSync(join(sites, 'paper', '_site.yaml'), 'utf8');
  if (!/^fields:\n/m.test(settings)) throw new Error('the demo site has no fields to choose the theme Paper in');
  writeFileSync(join(sites, 'paper', '_site.yaml'), settings.replace(/^fields:\n/m, 'fields:\n  theme: paper\n'));
  writeFileSync(join(store, 'paper.yaml'), 'hosts: [paper.localhost]\ntimezone: Europe/Berlin\nlanguages: [en, de]\n');
  mkdirSync(join(tmp, 'content', 'drafts'));
  cpSync(join(root, 'configs', 'camus.yaml'), join(tmp, 'camus.yaml'));

  execFileSync('go', ['build', '-o', join(tmp, 'camus'), './cmd/camus'], { cwd: root, stdio: 'inherit' });
  const port = await freePort();
  // the configuration runs a live server beside the editorial one (live.listen): on a free port too, not on that of a
  // server that may run already
  const livePort = await freePort();
  const log = openSync(join(tmp, 'camus.log'), 'w');
  const args = ['-config', 'camus.yaml', '-listen', `127.0.0.1:${port}`, '-live-listen', `127.0.0.1:${livePort}`];
  const camus = spawn(join(tmp, 'camus'), args, { cwd: tmp, stdio: ['ignore', log, log] });
  children.push(camus);
  const base = `http://127.0.0.1:${port}`;
  for (let i = 0; ; i++) {
    try {
      if ((await fetch(`${base}/_camus/healthz`)).ok) return port;
    } catch {
      // not up yet
    }
    if (i > 100 || camus.exitCode !== null) {
      throw new Error('Camus did not start:\n' + readFileSync(join(tmp, 'camus.log'), 'utf8'));
    }
    await sleep(100);
  }
}

// startChrome starts Chrome without a window and returns a client of its DevTools protocol.
async function startChrome() {
  const binary = process.env.CHROME || CHROMES.find((path) => existsSync(path));
  if (!binary) throw new Error('Chrome is not found; give its path in $CHROME');
  const chrome = spawn(
    binary,
    [
      '--headless=new',
      '--remote-debugging-port=0',
      `--user-data-dir=${join(tmp, 'chrome')}`,
      '--no-first-run',
      '--no-default-browser-check',
      '--hide-scrollbars',
      'about:blank',
    ],
    { stdio: ['ignore', 'ignore', 'pipe'] },
  );
  children.push(chrome);
  const address = await new Promise((resolve, reject) => {
    let err = '';
    chrome.stderr.on('data', (data) => {
      err += data;
      const found = /DevTools listening on (ws:\/\/\S+)/.exec(err);
      if (found) resolve(found[1]);
    });
    chrome.on('exit', () => reject(new Error('Chrome ended:\n' + err)));
  });
  return CDP.open(address);
}

// take is the picture of the page as WebP: the viewport of its size, the color scheme, and the page shown once its
// fonts and the images it shows are there.
async function take(cdp, sessionId, port, picture) {
  const { width, height, mobile = false, dark = false, at } = picture;
  await cdp.send('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 1, mobile }, sessionId);
  await cdp.send(
    'Emulation.setEmulatedMedia',
    { features: [{ name: 'prefers-color-scheme', value: dark ? 'dark' : 'light' }] },
    sessionId,
  );
  const loaded = cdp.once('Page.loadEventFired', sessionId);
  await cdp.send(
    'Page.navigate',
    { url: `http://${picture.site}.localhost:${port}${picture.path}?camus-view=plain` },
    sessionId,
  );
  await loaded;
  const { result } = await cdp.send(
    'Runtime.evaluate',
    {
      expression: `(async () => {
        if (${JSON.stringify(at || '')}) {
          const el = document.querySelector(${JSON.stringify(at || 'body')});
          if (!el) return 'nothing at ' + ${JSON.stringify(at || '')};
          scrollTo(0, el.getBoundingClientRect().top + scrollY - 96);
        }
        await document.fonts.ready;
        const shown = () => [...document.images].filter((img) => {
          const r = img.getBoundingClientRect();
          return r.width > 0 && r.bottom > 0 && r.top < innerHeight;
        });
        const deadline = Date.now() + 15000;
        while (shown().some((img) => !img.complete) && Date.now() < deadline) await new Promise((r) => setTimeout(r, 200));
        await new Promise((r) => setTimeout(r, 600));
        const missing = shown().filter((img) => !img.complete || img.naturalWidth === 0).map((img) => img.src);
        return missing.length ? 'images missing: ' + missing.join(', ') : '';
      })()`,
      awaitPromise: true,
      returnByValue: true,
    },
    sessionId,
  );
  if (result.value) throw new Error(`${picture.site}${picture.path}: ${result.value}`);
  const { data } = await cdp.send('Page.captureScreenshot', { format: 'webp', quality: 78 }, sessionId);
  return Buffer.from(data, 'base64');
}

// namePictures names the files as the pictures of the package in its page, and removes its pictures it no longer has.
function namePictures(name, files) {
  const page = join(catalog, `${name}.yaml`);
  const line = `pictures: [${files.join(', ')}]`;
  const yaml = existsSync(page) ? readFileSync(page, 'utf8') : '';
  writeFileSync(page, /^pictures:.*$/m.test(yaml) ? yaml.replace(/^pictures:.*$/m, line) : `${line}\n${yaml}`);
  for (const file of readdirSync(catalog)) {
    if (file.startsWith(`${name}-`) && file.endsWith('.webp') && !files.includes(file)) unlinkSync(join(catalog, file));
  }
}

function freePort() {
  return new Promise((resolve, reject) => {
    const server = createServer();
    server.on('error', reject);
    server.listen(0, '127.0.0.1', () => {
      const { port } = server.address();
      server.close(() => resolve(port));
    });
  });
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

// CDP is a client of the DevTools protocol of Chrome over its WebSocket: commands, with the session of a page, and the
// next event of a kind.
class CDP {
  static async open(address) {
    const ws = new WebSocket(address);
    await new Promise((resolve, reject) => {
      ws.onopen = resolve;
      ws.onerror = () => reject(new Error('cannot reach Chrome at ' + address));
    });
    return new CDP(ws);
  }

  constructor(ws) {
    this.ws = ws;
    this.next = 0;
    this.pending = new Map();
    this.waiting = [];
    ws.onmessage = (event) => {
      const message = JSON.parse(event.data);
      if (message.id) {
        const call = this.pending.get(message.id);
        this.pending.delete(message.id);
        if (message.error) call.reject(new Error(`${call.method}: ${message.error.message}`));
        else call.resolve(message.result);
        return;
      }
      this.waiting = this.waiting.filter((w) => {
        if (w.method !== message.method || w.sessionId !== message.sessionId) return true;
        w.resolve(message.params);
        return false;
      });
    };
  }

  send(method, params = {}, sessionId) {
    const id = ++this.next;
    this.ws.send(JSON.stringify({ id, method, params, sessionId }));
    return new Promise((resolve, reject) => this.pending.set(id, { method, resolve, reject }));
  }

  once(method, sessionId) {
    return new Promise((resolve) => this.waiting.push({ method, sessionId, resolve }));
  }
}

await main();
