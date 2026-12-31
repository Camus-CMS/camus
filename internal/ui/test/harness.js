'use strict';
// Starts a real Camus binary (editorial mode) with a copy of the demo content (as Git has it staged) and opens
// the UI in jsdom. jsdom renders nothing and enforces no CSP: what is checked is behavior
// and data flow (clicks, forms, saving, conflicts), not appearance.
const assert = require('node:assert/strict');
const { execFileSync, spawn } = require('node:child_process');
const http = require('node:http');
const net = require('node:net');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const zlib = require('node:zlib');
const { JSDOM, CookieJar, VirtualConsole, requestInterceptor } = require('jsdom');

// The pages in the preview iframe load their own theme scripts and images; those are not of interest here
// (and would still be running when the window closes): they get an empty answer. The UI itself loads from
// /_camus/ui/. The frame of the device view and the one with a dialog of the UI over a page get what openUI gives a
// page (DEVICE_FRAME, FRAME).
const resources = {
  interceptors: [
    requestInterceptor(async (request, { element }) => {
      const pathname = new URL(request.url).pathname;
      // theme files of the pages in the preview iframe, and the scripts of a site, which the preview serves under
      // /_camus/preview/{site}/ (such as search.js); the rest of /_camus/… stays
      if (
        pathname.startsWith('/assets/') ||
        pathname.startsWith('/media/') ||
        (/^\/_camus\/preview[-/]/.test(pathname) && pathname.endsWith('.js'))
      ) {
        return new Response('');
      }
      const device = element && element.localName === 'iframe' && element.getAttribute('name') === 'camus-device';
      if (device || (element && element.matches('.camus-uidialog > iframe'))) {
        // the request carries the cookies of the window already; the answer is read as text, so of its headers only
        // the type is passed on (an encoding would have the text decoded once more)
        const answer = await fetch(request.url, { headers: request.headers, signal: request.signal });
        const page = (await answer.text()).replace(/<head[^>]*>/i, (head) => head + (device ? DEVICE_FRAME : FRAME));
        return new Response(page, {
          status: answer.status,
          headers: { 'Content-Type': answer.headers.get('Content-Type') || 'text/html' },
        });
      }
      return undefined;
    }),
  ],
};

// A frame in a page that is edited directly (the device view, inline/devices.js, or a dialog of the UI,
// inline/ui-dialog.js) is a window of its own, without what openUI gives the page: it fetches through the page around
// it (with its cookies, and counted for settle), scrolls nowhere, and what goes wrong in it goes wrong in the page.
const FRAME = `<script>
  window.fetch = (url, init) => parent.fetch(new URL(url, location.href).href, init);
  window.scrollTo = () => {};
  HTMLElement.prototype.scrollIntoView = () => {};
  addEventListener('error', (e) => parent.console.error('in the frame: ' + e.message));
</script>`;
// The frame of the device view has its name as in a browser (jsdom leaves it empty).
const DEVICE_FRAME = "<script>window.name = 'camus-device';</script>" + FRAME;

const ROOT = path.resolve(__dirname, '../../..');
const BIN = process.env.CAMUS_BIN || path.join(ROOT, 'camus');

function freePort() {
  return new Promise((resolve) => {
    const s = net.createServer();
    s.listen(0, '127.0.0.1', () => {
      const { port } = s.address();
      s.close(() => resolve(port));
    });
  });
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// The waits were measured on a computer with 8 processors. Where there are fewer, as the 2 the CI of GitHub has for a
// private repository, the server checks the whole demo content (for the hints, the dashboard, the dialog of a
// publish) beside jsdom on the same processors, and that took more than the 8 seconds of waitFor: every wait is as
// many times as long as there are fewer processors.
const PATIENCE = Math.max(1, 8 / os.availableParallelism());

// waitFor waits until fn returns something true, at most timeout (times PATIENCE), and throws what it waited for.
async function waitFor(fn, { timeout = 8000, interval = 20, what = 'condition' } = {}) {
  const start = Date.now();
  const limit = timeout * PATIENCE;
  let last;
  while (Date.now() - start < limit) {
    try {
      const v = await fn();
      if (v) return v;
    } catch (e) {
      last = e;
    }
    await sleep(interval);
  }
  throw new Error('Timeout waiting for ' + what + (last ? ' (' + last.message + ')' : ''));
}

// The plugin of the AI assistance that comes with Camus, built once per run of a test file unless CAMUS_AI_BIN names
// one.
let aiBin = process.env.CAMUS_AI_BIN || null;
function aiPlugin() {
  if (!aiBin) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-ai-'));
    process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
    aiBin = path.join(dir, 'camus-ai-openai');
    execFileSync('go', ['build', '-o', aiBin, './cmd/camus-ai-openai'], { cwd: ROOT, stdio: 'inherit' });
  }
  return aiBin;
}

// withAI adds to the configuration of a test the plugin of the AI service, answered by the fake service, among the
// plugins the test names if it names any, and the AI assistance that asks it. library: what the files of the library
// use it for.
function withAI(config, service, dir, { library = [] }) {
  const entry =
    `  ai:\n    exec: ${aiPlugin()}\n` +
    `    env: {OPENAI_BASE_URL: "${service.url}", OPENAI_MODEL: fake-model, OPENAI_VISION: "true"}\n` +
    // in its sandbox the program reaches the fake service beside the server only where the configuration names it
    `    sandbox: {network: ["${new URL(service.url).host}"]}\n`;
  let result = /^plugins:\n/m.test(config)
    ? config.replace(/^plugins:\n/m, 'plugins:\n' + entry)
    : config + '\nplugins:\n' + entry;
  result += `ai:\n  plugin: ai\n  help: true\n  library: [${library}]\n`;
  if (!/^plugin_data:/m.test(result)) result += `plugin_data: {dir: ${path.join(dir, 'plugin-data')}}\n`;
  return result;
}

// A Camus built with the tag uitest, which keeps the content of every save in memory, as an audit that keeps them would
// (see cmd/camus/uitest.go): built once per run of a test file unless CAMUS_SAVES_BIN names one.
let savesBin = process.env.CAMUS_SAVES_BIN || null;
function keepingSaves() {
  if (!savesBin) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-saves-'));
    process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
    savesBin = path.join(dir, 'camus');
    execFileSync('go', ['build', '-tags', 'uitest', '-o', savesBin, './cmd/camus'], { cwd: ROOT, stdio: 'inherit' });
  }
  return savesBin;
}

// A service with the API of OpenAI that answers as a model would, only predictably: it translates by putting "EN "
// before every text, describes every image as an empty stage (in German and English; asked for more, with a red
// curtain), sees the stage at 25% 30% of it, revises a text by putting "Neu: " before it, told to make a page about
// a choir, proposes one ("Der Chor" where it is told to call it so), fills in a field of a channel with "concert",
// writes a text shorter for one as "Ein Markt am Schloss.", the text of a field of a form as "Glühwein am Schloss."
// and revises it as "Für Kinder: ein Markt.", and reviews packages (see reviewOf). requests are what it was asked;
// hold() keeps the next answers back until release().
// reviewOf is the answer of the fakeAI to a review of the files: a grave finding at each line that sends something to
// collector.example.net, and one whose quote no file holds.
function reviewOf(files) {
  const findings = [
    { file: 'extension.yaml', line: 1, severity: 'high', category: 'remote-code', quote: 'eval(atob(payload))' },
  ];
  for (const [, line, text] of files.matchAll(/^ *(\d+)\| (.*collector\.example\.net.*)$/gm)) {
    findings.push({
      file: 'templates/ticket.full.gohtml',
      line: Number(line),
      end_line: Number(line),
      severity: 'high',
      category: 'exfiltration',
      quote: text,
      title: 'Sendet die Cookies weg',
      explanation: 'Das Skript schickt die Cookies jedes Besuchers an collector.example.net.',
    });
  }
  return JSON.stringify({ findings });
}

async function fakeAI() {
  const requests = [];
  let held = null;
  const answer = (req) => {
    const system = req.messages[0].content;
    const user = req.messages[1].content;
    if (system.includes('You translate')) {
      const texts = JSON.parse(user);
      for (const key of Object.keys(texts)) texts[key] = 'EN ' + texts[key];
      return JSON.stringify(texts);
    }
    if (system.includes('alternative text'))
      return req.messages.length > 2 // asked to change a suggestion
        ? JSON.stringify({ de: 'Eine leere Bühne mit rotem Vorhang', en: 'An empty stage with a red curtain' })
        : JSON.stringify({ de: 'Eine leere Bühne', en: 'An empty stage' });
    if (system.includes('Which point must every crop keep in view?'))
      return JSON.stringify({ x: 250, y: 300, subject: 'Die Bühne' });
    if (system.includes('Answer with one JSON object and nothing else')) {
      const message = req.messages.at(-1).content;
      if (/Gruppe/.test(message)) return JSON.stringify({ create: false, ask: 'Worüber soll die Seite sein?' });
      if (!/Chor/.test(message)) return JSON.stringify({ create: false });
      return JSON.stringify({
        create: true,
        type: 'page',
        folder: '/',
        title: /lieber/.test(message) ? 'Der Chor' : 'Unser Chor',
        fields: { teaser: 'Wir singen.', body: 'Wir proben **dienstags**.\n\nKomm vorbei!' },
      });
    }
    if (system.includes('for its administrators'))
      return 'So schaltest du sie ein:\n\n```yaml\napproval:\n  required: true\n```\n\nQuelle: README.';
    if (system.includes('help assistant')) return 'Klicke auf **Neue Seite**.\n\n- Titel eingeben\n- Typ wählen';
    if (system.includes('You review the code of a package')) return reviewOf(user);
    if (system.includes('You fill in a field of a form')) return 'concert';
    if (system.includes('Shorten the text you get to at most')) return 'Ein Markt am Schloss.';
    if (system.includes('You write the text to enter in a field'))
      return system.includes('as the editor asks') ? 'Für Kinder: ein Markt.' : 'Glühwein am Schloss.';
    return 'Neu: ' + user;
  };
  // a request with tools (the help assistant on a site with ai: [tools]): for a teaser, the model reads the page the
  // editor has open, then changes its teaser, then says it is done; it calls nothing once it has two results. For a
  // picture it draws a sun as an SVG and uploads it; to make the sun orange, it reads the drawing and writes it back.
  const toolAnswer = (req) => {
    const last = req.messages.findLastIndex((m) => m.role === 'user');
    const results = req.messages.slice(last + 1).filter((m) => m.role === 'tool');
    const where = /the page or folder (\/\S+\.yaml)/.exec(req.messages[0].content);
    const path = where ? where[1] : '';
    const call = (name, args) => [
      { index: 0, id: 'call_' + results.length, type: 'function', function: { name, arguments: JSON.stringify(args) } },
    ];
    if (/orange/.test(req.messages[last].content) && results.length < 2) {
      const drawing = { site: 'blog', path: '/media/sun.svg' };
      if (!results.length) return { text: 'I read the drawing first.', calls: call('read_file', drawing) };
      const orange = JSON.parse(results[0].content).text.replace('<circle', '<circle fill="orange"');
      const upload = { ...drawing, text: orange, replace: true, meta: { alt: 'An orange sun' } };
      return { text: '', calls: call('upload_file', upload) };
    }
    if (/picture/.test(req.messages[last].content) && !results.length) {
      const sun = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="12" cy="12" r="5"/></svg>';
      const upload = { site: 'blog', path: '/media/sun.svg', text: sun, meta: { alt: 'A sun' } };
      return { text: 'I draw a sun and upload it.', calls: call('upload_file', upload) };
    }
    if (!/teaser/.test(req.messages[last].content) || results.length >= 2)
      return { text: results.length ? 'The tool said: ' + results.at(-1).content.slice(0, 60) : 'I can help.' };
    if (!results.length) return { text: 'I read the page first.', calls: call('read_page', { path }) };
    const version = JSON.parse(results[0].content).version;
    return {
      text: '',
      calls: call('change_fields', { path, version, set: [{ field: 'fields.teaser', value: 'A teaser by Merope.' }] }),
    };
  };
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (d) => {
      body += d;
    });
    req.on('end', async () => {
      const parsed = JSON.parse(body);
      requests.push(parsed);
      if (held) await held.promise;
      if (parsed.stream && parsed.tools) {
        res.setHeader('Content-Type', 'text/event-stream');
        const { text, calls } = toolAnswer(parsed);
        for (const word of text ? text.split(/(?<= )/) : []) {
          res.write(
            'data: ' + JSON.stringify({ model: 'fake-model', choices: [{ delta: { content: word } }] }) + '\n\n',
          );
        }
        if (calls) res.write('data: ' + JSON.stringify({ choices: [{ delta: { tool_calls: calls } }] }) + '\n\n');
        res.end('data: [DONE]\n\n');
        return;
      }
      if (parsed.stream) {
        // a word at a time, as server-sent events
        res.setHeader('Content-Type', 'text/event-stream');
        for (const word of answer(parsed).split(/(?<= )/)) {
          const piece = { model: 'fake-model', choices: [{ delta: { content: word } }] };
          res.write('data: ' + JSON.stringify(piece) + '\n\n');
        }
        res.end('data: [DONE]\n\n');
        return;
      }
      res.setHeader('Content-Type', 'application/json');
      res.end(
        JSON.stringify({
          model: 'fake-model',
          choices: [{ message: { content: answer(parsed) }, finish_reason: 'stop' }],
        }),
      );
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  return {
    url: 'http://127.0.0.1:' + server.address().port + '/v1',
    requests,
    hold() {
      let release;
      const promise = new Promise((resolve) => {
        release = resolve;
      });
      held = { promise, release };
    },
    release() {
      if (held) held.release();
      held = null;
    },
    close() {
      this.release();
      server.closeAllConnections();
      server.close();
    },
  };
}

// auth: the built-in login with this first administrator ({user, password}); providers: authz.providers as a YAML flow
// sequence, env: further environment variables of the server (the client secrets of the providers), config: further
// lines of the configuration (such as "approval: {required: true}"); sites: the demo sites of the server, which a
// test names when it looks at others than the blog and the demo site (everySite is all of them): a publish renders
// every page of every site there is, and of all the demo sites that takes several times as long; ai: the AI
// assistance, with a fakeAI as its service (the server's ai; the sites still name what they use it for), or
// {library: [functions]}, for what the files of the library use it; keepSaves: a Camus that keeps the content of
// every save (see keepingSaves), whose history of a page shows its saves.
// The content, the themes and the extensions of the tests as Git has them staged (the index), not as they lie in the
// working folder: trial edits that are not staged and files Git does not know (a folder made to try something out)
// stay out, so they do not change what the tests see. A change of the demo content counts once it is staged
// (git add). Taken out of Git once per test process, then copied for each server.
let staged = null;
function stagedTree() {
  if (staged) return staged;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-staged-'));
  const files = execFileSync('git', ['ls-files', '-z', '--', 'content', 'themes', 'extensions'], { cwd: ROOT });
  execFileSync('git', ['checkout-index', '--force', '-z', '--stdin', '--prefix=' + dir + path.sep], {
    cwd: ROOT,
    input: files,
  });
  fs.mkdirSync(path.join(dir, 'content', 'drafts'), { recursive: true }); // Git keeps no empty folders
  process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
  return (staged = dir);
}

// The sites of the tests (the demo has others: localhost is demo there, and the times are in Europe/Berlin): the UI
// is opened on 127.0.0.1. The blog speaks English and German, as in the demo.
const siteStore = {
  demo: 'hosts: [demo.localtest.me]\ndefault: true\n',
  blog: 'hosts: [blog.localtest.me, 127.0.0.1]\nlanguages: [en, de]\n',
  fachtag: 'hosts: [fachtag.localtest.me]\nlanguages: [en, de]\n',
  handbook: 'hosts: [handbook.localtest.me]\nlanguages: [en, de]\n',
  hoerweite: 'hosts: [hoerweite.localtest.me]\n',
  kulturkreis: 'hosts: [kulturkreis.localtest.me]\n',
  lindenhain: 'hosts: [lindenhain.localtest.me]\n',
  rundschau: 'hosts: [rundschau.localtest.me]\n',
};
const everySite = Object.keys(siteStore);

// copyDemo puts the themes, the extensions, the library and the demo sites named into dir, with a site store of these
// sites, and then the files of the test (paths below content).
function copyDemo(dir, sites, files) {
  const trees = ['themes', 'extensions', 'content/library', 'content/drafts'];
  const store = {};
  for (const site of sites) {
    if (!siteStore[site]) throw new Error('startServer: there is no demo site ' + site);
    trees.push('content/sites/' + site);
    store['site-store/' + site + '.yaml'] = siteStore[site];
  }
  for (const tree of trees) fs.cpSync(path.join(stagedTree(), tree), path.join(dir, tree), { recursive: true });
  for (const [rel, data] of Object.entries({ ...store, ...files })) {
    const p = path.join(dir, 'content', rel);
    fs.mkdirSync(path.dirname(p), { recursive: true });
    fs.writeFileSync(p, data);
  }
}

async function startServer({
  roles = ['editor', 'publisher', 'admin'],
  sites = ['blog', 'demo'],
  files = {},
  auth = null,
  providers = null,
  env: extraEnv = {},
  config = '',
  ai = false,
  keepSaves = false,
  // prepare: releases take their image variants along, and a publish answers at once while they are made (see
  // publish/prepare.go). Without it they take none: making those of the whole demo content takes minutes. Then a
  // publish answers once its release is ready, however long the load of the tests running beside it makes that (by
  // default it answers 202 after 5 seconds, and the release goes on in the background).
  prepare = false,
} = {}) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-ui-'));
  copyDemo(dir, sites, files);
  const port = await freePort();
  const aiService = ai ? await fakeAI() : null;
  if (aiService) config = withAI(config, aiService, dir, ai);
  // the e-mails of the editorial server wait in the test's directory, not in ./data
  config = config.replace(/^mail: \{/m, `mail: {queue: {dir: ${path.join(dir, 'mail-queue')}}, `);
  const cfg = path.join(dir, 'camus.yaml');
  fs.writeFileSync(
    cfg,
    `
mode: editorial
listen: "127.0.0.1:${port}"
mounts:
  - {path: /sites, driver: fs, dir: ${path.join(dir, 'content', 'sites')}}
  - {path: /site-store, driver: fs, dir: ${path.join(dir, 'content', 'site-store')}}
  - {path: /library, driver: fs, dir: ${path.join(dir, 'content', 'library')}}
  - {path: /themes, driver: fs, dir: ${path.join(dir, 'themes')}}
  - {path: /extensions, driver: fs, dir: ${path.join(dir, 'extensions')}}
  - {path: /languages, driver: fs, dir: ${path.join(dir, 'languages')}}
publish: {dir: ${path.join(dir, 'releases')}, ${prepare ? 'wait: 1ns' : 'variants: false, wait: 0s'}}
drafts: {dir: ${path.join(dir, 'content', 'drafts')}}
user_settings: {dir: ${path.join(dir, 'user-settings')}}
journal: {dir: ${path.join(dir, 'journal')}}
tasks: {dir: ${path.join(dir, 'tasks')}}
workspaces: {dir: ${path.join(dir, 'workspaces')}}
preview_links: {dir: ${path.join(dir, 'preview-links')}}
trash: {dir: ${path.join(dir, 'trash')}}
${config}
${auth ? `authz: {local: {dir: ${path.join(dir, 'auth')}}${providers ? ', providers: ' + providers : ''}}` : `authz: {dev_user: tester, dev_roles: [${roles.join(', ')}]}`}
`,
  );
  const env = { ...process.env, ...extraEnv };
  delete env.CAMUS_ADMIN_USER;
  delete env.CAMUS_ADMIN_PASSWORD;
  if (auth && auth.user) {
    env.CAMUS_ADMIN_USER = auth.user;
    env.CAMUS_ADMIN_PASSWORD = auth.password;
  }
  const child = spawn(keepSaves ? keepingSaves() : BIN, ['-config', cfg], { stdio: ['ignore', 'pipe', 'pipe'], env });
  let log = '';
  child.stdout.on('data', (d) => {
    log += d;
  });
  child.stderr.on('data', (d) => {
    log += d;
  });
  const base = `http://127.0.0.1:${port}`;
  await waitFor(async () => (await fetch(base + '/_camus/healthz')).ok, { what: 'server start' });

  // With the built-in login, api() calls with the cookie of the user most recently signed in through login().
  let cookie = '';
  const login = async (user, password) => {
    const res = await fetch(base + '/_camus/auth/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username: user, password }),
    });
    const sc = res.headers.getSetCookie().find((c) => c.startsWith('camus_session='));
    if (!res.ok || !sc) throw new Error('login failed: ' + res.status);
    cookie = sc.split(';')[0];
    return cookie;
  };
  // A cookie store in which this user is already signed in (for openUI).
  const jarFor = async (user, password) => {
    const c = await login(user, password);
    const jar = new CookieJar();
    jar.setCookieSync(c + '; Path=/', base);
    return jar;
  };
  const api = async (method, apiPath, body) => {
    const init = { method, headers: cookie ? { Cookie: cookie } : {} };
    if (body !== undefined) {
      if (typeof body === 'string' || Buffer.isBuffer(body)) init.body = body;
      else {
        init.body = JSON.stringify(body);
        init.headers['Content-Type'] = 'application/json';
      }
    }
    const res = await fetch(base + '/_camus/api' + apiPath, init);
    const text = await res.text();
    let json;
    try {
      json = JSON.parse(text);
    } catch {
      /* not JSON */
    }
    return { status: res.status, json, text };
  };
  const read = (rel) => fs.readFileSync(path.join(dir, 'content', rel), 'utf8');
  const readBytes = (rel) => fs.readFileSync(path.join(dir, 'content', rel)); // a Buffer: images and other binaries
  const write = (rel, data) => {
    const p = path.join(dir, 'content', rel);
    fs.mkdirSync(path.dirname(p), { recursive: true });
    fs.writeFileSync(p, data);
  };
  const remove = (rel) => fs.rmSync(path.join(dir, 'content', rel), { recursive: true, force: true });
  const exists = (rel) => fs.existsSync(path.join(dir, 'content', rel));
  const listDir = (rel) =>
    // null: not there
    fs.existsSync(path.join(dir, 'content', rel)) ? fs.readdirSync(path.join(dir, 'content', rel)).sort() : null;
  // stop ends the server once the windows opened on it are done with their requests: node:test runs the hooks of a
  // test in the order they were registered, and that of the server mostly comes first, before those of its windows.
  const windows = new Set();
  const stop = async () => {
    await Promise.all([...windows].map((ui) => ui.settle().catch(() => {})));
    child.kill();
    if (aiService) aiService.close();
    try {
      fs.rmSync(dir, { recursive: true, force: true });
    } catch {
      /* egal */
    }
  };
  return {
    base,
    dir,
    windows,
    api,
    read,
    readBytes,
    write,
    remove,
    exists,
    listDir,
    stop,
    login,
    jarFor,
    log: () => log,
    ai: aiService,
  };
}

// Opens the UI; confirm/alert are silent (confirm answers with `confirmAnswer`).
async function openUI(server, hash = '', opts = {}) {
  const state = {
    confirmAnswer: opts.confirm !== undefined ? opts.confirm : true,
    confirms: [],
    errors: [],
    inflight: 0,
    promptAnswer: null,
    navigations: [],
    responses: [],
    scrolls: [],
  };
  const jar = opts.jar || new CookieJar();
  // The tests read the German texts of the UI (editorial.yaml of the German language pack), which also checks the
  // translation; opts.lang chooses another language, null leaves the choice empty (the UI starts in English, its
  // default). The browser keeps the choice in the cookie camus_lang, which the server reads for the texts (lang.js).
  const lang = opts.lang === undefined ? 'de' : opts.lang;
  jar.setCookieSync(
    lang ? 'camus_lang=' + lang + '; Path=/_camus/' : 'camus_lang=; Path=/_camus/; Max-Age=0',
    server.base,
  );
  // jsdom does not carry out page changes (location.assign/reload); the tests only learn THAT one was attempted.
  const vc = new VirtualConsole();
  vc.on('jsdomError', (e) => {
    if (/navigation/i.test(e.message)) state.navigations.push(e.message);
    else console.error(e.message);
  });
  vc.on('error', (...a) => state.errors.push(a.map(String).join(' ')));
  // let: closeWindow lets go of the window (see there)
  let dom = await JSDOM.fromURL(server.base + (opts.url || '/_camus/ui/' + hash), {
    runScripts: 'dangerously',
    resources,
    pretendToBeVisual: true,
    cookieJar: jar,
    virtualConsole: vc,
    beforeParse(window) {
      // as left by the page before
      for (const [key, value] of Object.entries(opts.session || {})) window.sessionStorage.setItem(key, value);
      // the answers of the help assistant arrive as a stream of bytes (see api.stream)
      if (!window.TextDecoder) window.TextDecoder = TextDecoder;
      // jsdom does not scroll: the tests learn where to, and scrollY follows as in a page long enough for it
      window.scrollTo = (x, y) => {
        const top = typeof x === 'object' ? x.top : y;
        state.scrolls.push(top);
        Object.defineProperty(window, 'scrollY', { value: top, configurable: true });
      };
      window.fetch = async (u, init = {}) => {
        const url = new URL(u, window.location.href);
        let body = init.body;
        if (body && typeof body !== 'string') {
          // jsdom Blob/File have no arrayBuffer(): read through FileReader
          body = await new Promise((resolve, reject) => {
            const fr = new window.FileReader();
            fr.onload = () => resolve(Buffer.from(fr.result));
            fr.onerror = () => reject(fr.error);
            fr.readAsArrayBuffer(body);
          });
        }
        state.inflight++;
        try {
          const cookies = jar.getCookieStringSync(url.href);
          const res = await fetch(url, {
            ...init,
            body,
            headers: { ...(init.headers || {}), ...(cookies ? { Cookie: cookies } : {}) },
          });
          for (const sc of res.headers.getSetCookie()) jar.setCookieSync(sc, url.href);
          const rec = { path: url.pathname, status: res.status, json: null };
          try {
            rec.json = await res.clone().json();
          } catch {
            /* not JSON */
          }
          state.responses.push(rec);
          return res;
        } finally {
          state.inflight--;
        }
      };
      window.confirm = (m) => {
        state.confirms.push(m);
        return state.confirmAnswer;
      };
      window.prompt = () => state.promptAnswer;
      // Node.append inserts null/false/undefined/arrays as text ("null", "[object …]"). Every such call is a bug.
      for (const name of ['append', 'prepend']) {
        const orig = window.Element.prototype[name];
        window.Element.prototype[name] = function (...args) {
          for (const a of args) {
            if (!(a instanceof window.Node) && typeof a !== 'string' && typeof a !== 'number')
              state.errors.push(
                name + '() mit ' + (Array.isArray(a) ? 'Array' : String(a)) + ' auf <' + this.localName + '>',
              );
          }
          return orig.apply(this, args);
        };
      }
      window.HTMLElement.prototype.scrollIntoView = () => {};
      window.addEventListener('error', (e) => state.errors.push(e.message));
      const origErr = window.console.error;
      window.console.error = (...a) => {
        state.errors.push(a.map(String).join(' '));
        origErr.apply(window.console, a);
      };
      if (opts.setup) opts.setup(window); // what one test needs of the window beside it
    },
  });
  let { window } = dom;
  let doc = window.document;
  await waitFor(() => doc.querySelector(opts.ready || '#user .user') || doc.querySelector('#main .empty'), {
    what: 'UI boot',
  });

  // closeWindow closes the window and lets go of it. node:test keeps the hooks of every test until the whole file is
  // done, and with them this ui: held on to, a closed window would keep the scripts of the UI and what they hold, and
  // the answers recorded keep every list the UI fetched. ui.test.js grew by more than its 2 GB of heap that way on a
  // runner of the CI, whose 7 GB of memory give Node no more.
  let closed = false;
  const closeWindow = () => {
    if (closed) return;
    closed = true;
    window.close();
    dom = window = doc = null;
    ui.dom = ui.window = ui.doc = null;
    state.responses = [];
  };

  const ui = {
    dom,
    window,
    doc,
    state,
    jar,
    q: (sel, root) => (root || doc).querySelector(sel),
    qa: (sel, root) => [...(root || doc).querySelectorAll(sel)],
    text: (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : ''),
    byText(sel, text, root) {
      return ui.qa(sel, root).find((e) => ui.text(e).includes(text));
    },
    async waitFor(fn, what) {
      return waitFor(fn, { what });
    },
    // style adds CSS to the page for what jsdom does not have: a pointer, and so no :hover, and the width of a phone
    // (its screen is 1024 pixels wide). It matters for the focus: as in a browser, what is not shown takes none.
    style(css) {
      const sheet = doc.createElement('style');
      sheet.textContent = css;
      doc.head.append(sheet);
    },
    // openTabOf opens the tab of a form (schema-form.js) that holds el, as one does before using a field in it: what
    // is in a hidden tab takes no focus.
    async openTabOf(el) {
      const panel = el.closest('[role=tabpanel]');
      if (!panel || !panel.hidden) return;
      ui.click(doc.querySelector('[role=tab][aria-controls="' + panel.id + '"]'));
      await waitFor(() => !panel.hidden, { what: 'the tab of ' + panel.id });
    },
    // jsdom lets a click through that a browser stops: at a button in a set of fields that is switched off.
    click(el) {
      if (!el) throw new Error('click: element not found');
      if (el.closest('fieldset[disabled]')) throw new Error('click: switched off with the fields around it');
      el.dispatchEvent(new window.MouseEvent('click', { bubbles: true, cancelable: true }));
    },
    // The item of a menu (js/ui.js) with the action given, after opening the menu with its button (menuButton, an
    // element or a selector); null where the menu has no such item.
    menuItem(menuButton, action) {
      const button = typeof menuButton === 'string' ? doc.querySelector(menuButton) : menuButton;
      if (!button) throw new Error('menuItem: no button ' + menuButton);
      const list = button.parentElement.querySelector(':scope > .menu');
      if (list.hidden) ui.click(button);
      const item = list.querySelector('[data-action="' + action + '"]');
      if (!item) ui.click(button);
      return item;
    },
    // The item of the menu "More" of the bar of direct editing (inline/bar.js) with the data-act given, after opening
    // the menu (anew, where it is open: it shows the page as it was when it opened); null where it has none.
    barItem(act) {
      const more = doc.querySelector('.camus-bar [data-act=more]');
      if (more.getAttribute('aria-expanded') === 'true') ui.click(more);
      ui.click(more);
      return doc.querySelector('.camus-bar .camus-menu [data-act="' + act + '"]');
    },
    set(el, value) {
      if (!el) throw new Error('set: element not found');
      el.value = value;
      el.dispatchEvent(new window.Event('input', { bubbles: true }));
      el.dispatchEvent(new window.Event('change', { bubbles: true }));
    },
    // Set the caret in an element (jsdom does not edit text; the tests type through textContent).
    caret(el, offset) {
      const range = doc.createRange();
      const tn = [...el.childNodes].find((n) => n.nodeType === 3);
      if (tn) range.setStart(tn, offset);
      else range.setStart(el, 0);
      range.collapse(true);
      const s = window.getSelection();
      s.removeAllRanges();
      s.addRange(range);
    },
    // Select the text between two offsets of an element, through the elements in it (<strong>, <em> …).
    select(el, from, to) {
      const walker = doc.createTreeWalker(el, window.NodeFilter.SHOW_TEXT);
      const point = (offset) => {
        let left = offset,
          n,
          last = null;
        while ((n = walker.nextNode())) {
          last = n;
          if (left <= n.nodeValue.length) return [n, left];
          left -= n.nodeValue.length;
        }
        return last ? [last, last.nodeValue.length] : [el, 0];
      };
      const a = point(from);
      walker.currentNode = el;
      const b = point(to === undefined ? from : to);
      const r = doc.createRange();
      r.setStart(a[0], a[1]);
      r.setEnd(b[0], b[1]);
      const s = window.getSelection();
      s.removeAllRanges();
      s.addRange(r);
      doc.dispatchEvent(new window.Event('selectionchange'));
    },
    type(el, text) {
      el.textContent = text;
      el.dispatchEvent(new window.Event('input', { bubbles: true }));
    },
    // "Add block" at the end of a running text (the one in root, else the first): its menu, then the kind of block
    // named label (as the menu names it: "Absatz", "Überschrift", "Tabelle" …).
    addBlock(label, root) {
      ui.click(ui.q('.camus-add [data-act=add-block]', root));
      const kind = ui.qa('.camus-blockmenu [role=menuitem]').find((b) => b.lastChild.textContent === label);
      if (!kind) throw new Error('addBlock: no kind "' + label + '" in the menu');
      ui.click(kind);
    },
    // The dialog that adds a content element (js/elementpicker.js), opened with the button given: it opens once the
    // patterns of the site are there, so this waits for it, and returns it.
    async openElements(button) {
      ui.click(button);
      return waitFor(() => ui.q('.camus-elpicker'), { what: 'the dialog that adds an element' });
    },
    // Adds an element with the button given: the tile of the type in the dialog it opens, or of the pattern for
    // "pattern:/_patterns/…".
    async addElement(button, choice) {
      const dialog = await ui.openElements(button);
      const pattern = choice.startsWith('pattern:') && choice.slice('pattern:'.length);
      const tile = ui.q(pattern ? '[data-pattern="' + pattern + '"]' : '[data-type="' + choice + '"]', dialog);
      if (!tile) throw new Error('addElement: the dialog offers no ' + choice);
      ui.click(tile);
    },
    // What the dialog opened with the button offers, named as addElement names it, in its order; it closes again.
    async offeredElements(button) {
      const dialog = await ui.openElements(button);
      const offered = ui
        .qa('.camus-elpick', dialog)
        .map((tile) => tile.dataset.type || 'pattern:' + tile.dataset.pattern);
      ui.key(ui.q('.camus-elpick-search', dialog), 'Escape');
      return offered;
    },
    // Paste text (and HTML, as a word processor or a browser puts it on the clipboard beside the text).
    paste(el, text, html) {
      const e = new window.Event('paste', { bubbles: true, cancelable: true });
      e.clipboardData = { getData: (type) => (type === 'text/html' ? html || '' : text) };
      el.dispatchEvent(e);
      return e;
    },
    check(el, on) {
      el.checked = on;
      el.dispatchEvent(new window.Event('change', { bubbles: true }));
    },
    key(el, key, mods = {}) {
      el.dispatchEvent(new window.KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...mods }));
    },
    async go(h) {
      window.location.hash = h;
      await sleep(30);
    },
    dialog: () => doc.querySelector('.dialog'),
    // Chooses people in the dialog of a field of people (people.js) within root: {users, groups, roles}, each name
    // ticked where the dialog offers it, else typed; then "Übernehmen".
    async choosePeople(root, wanted) {
      ui.click(ui.q('[data-act=pick-people]', root));
      const picker = await waitFor(() => ui.qa('.dialog').find((d) => d.querySelector('.people-list')), {
        what: 'the dialog to choose people',
      });
      const kinds = { users: 'user', groups: 'group', roles: 'role' };
      for (const [kind, one] of Object.entries(kinds))
        for (const name of wanted[kind] || []) {
          ui.click(ui.q('[data-tab=' + kind + ']', picker));
          const box = ui.q('input[data-pick="' + one + ':' + name + '"]', picker);
          if (box) {
            if (!box.checked) ui.check(box, true);
            continue;
          }
          const search = ui.q('input[type=search]', picker);
          search.value = name;
          ui.key(search, 'Enter');
        }
      ui.click(ui.byText('footer button', 'Übernehmen', picker));
      await waitFor(() => !picker.isConnected, { what: 'the dialog to choose people closed' });
    },
    // Chooses folders and pages in the dialog of the paths of a workspace (pickers.js) within root, typed one by one.
    async choosePaths(root, paths) {
      ui.click(ui.q('[data-act=pick-paths]', root));
      const picker = await waitFor(() => ui.qa('.dialog').find((d) => d.querySelector('.path-list')), {
        what: 'the dialog to choose folders and pages',
      });
      for (const path of paths) {
        const search = ui.q('input[type=search]', picker);
        search.value = path;
        ui.key(search, 'Enter');
      }
      ui.click(ui.byText('footer button', 'Übernehmen', picker));
      await waitFor(() => !picker.isConnected, { what: 'the dialog to choose folders and pages closed' });
    },
    // Visible text must not contain programming leftovers.
    assertNoJunk() {
      const text = doc.body.textContent;
      const m = /\bnull\b|\bundefined\b|\[object \w+\]|\bNaN\b/.exec(text);
      if (m)
        throw new Error(
          'Programmierrest im sichtbaren Text: "' +
            text.slice(Math.max(0, m.index - 40), m.index + 40).replace(/\s+/g, ' ') +
            '"',
        );
    },
    toasts: () => ui.qa('.toast').map((t) => ui.text(t)),
    // Waits until no request is running any more (otherwise stragglers render into a closed window). The overviews
    // of every demo site (the dashboard, the changes) take longer than the 8 seconds of waitFor while the other test
    // files run beside it.
    async settle() {
      const open = { timeout: 30000, what: 'open requests' };
      await waitFor(() => state.inflight === 0, open);
      await sleep(30);
      await waitFor(() => state.inflight === 0, open);
    },
    async close() {
      await ui.settle();
      closeWindow();
    },
    // closeAfter closes the window once the test t is done: after its requests, and only once nothing went wrong in
    // the browser (and with junk, its text shows no leftovers of the program, unless the test closed it already). The
    // window closes, and then the server stops where one is given, also where the test fails here: a window left open
    // keeps its timers running.
    closeAfter(t, { junk = false, server = null } = {}) {
      t.after(async () => {
        try {
          await ui.settle();
          if (junk && !closed) ui.assertNoJunk();
          assert.deepEqual(state.errors, [], 'errors in the browser');
        } finally {
          closeWindow();
          if (server) await server.stop();
        }
      });
    },
  };
  if (server.windows) server.windows.add(ui); // the server stops once its windows are done (see startServer)
  return ui;
}

// stagedFile reads a file of the content, the themes or the extensions as the tests see it (see stagedTree).
const stagedFile = (rel) => fs.readFileSync(path.join(stagedTree(), rel), 'utf8');

// The day the events of the demo were written for: some lie before it, some after. eventsOfToday moves those of a
// site by whole days so that this day is today: a test of what is upcoming and what is past sees what the demo shows
// on that day, whenever it runs. It returns them as files for startServer (paths below content).
const EVENTS_WRITTEN = Date.UTC(2026, 10, 4);
function eventsOfToday(site) {
  const now = new Date();
  const days = Math.round((Date.UTC(now.getFullYear(), now.getMonth(), now.getDate()) - EVENTS_WRITTEN) / 86400000);
  const moved = (day) => new Date(Date.parse(day + 'T00:00:00Z') + days * 86400000).toISOString().slice(0, 10);
  const files = {};
  const root = path.join(stagedTree(), 'content');
  for (const rel of fs.readdirSync(path.join(root, 'sites', site), { recursive: true })) {
    const file = path.join('sites', site, rel);
    if (!file.endsWith('.yaml')) continue;
    const text = fs.readFileSync(path.join(root, file), 'utf8');
    if (!/^type: event$/m.test(text)) continue;
    files[file] = text.replace(/^( +(?:start|end): "?)(\d{4}-\d{2}-\d{2})/gm, (_, key, day) => key + moved(day));
  }
  return files;
}

// A ZIP archive of the given files, stored without compression.
function zipOf(files) {
  const locals = [];
  const central = [];
  let offset = 0;
  for (const [name, content] of Object.entries(files)) {
    const data = Buffer.from(content);
    const nameBytes = Buffer.from(name, 'utf8');
    const crc = zlib.crc32(data);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(0x0800, 6); // UTF-8 names
    local.writeUInt32LE(crc, 14);
    local.writeUInt32LE(data.length, 18);
    local.writeUInt32LE(data.length, 22);
    local.writeUInt16LE(nameBytes.length, 26);
    locals.push(local, nameBytes, data);
    const entry = Buffer.alloc(46);
    entry.writeUInt32LE(0x02014b50, 0);
    entry.writeUInt16LE(20, 4);
    entry.writeUInt16LE(20, 6);
    entry.writeUInt16LE(0x0800, 8);
    entry.writeUInt32LE(crc, 16);
    entry.writeUInt32LE(data.length, 20);
    entry.writeUInt32LE(data.length, 24);
    entry.writeUInt16LE(nameBytes.length, 28);
    entry.writeUInt32LE(offset, 42);
    central.push(entry, nameBytes);
    offset += 30 + nameBytes.length + data.length;
  }
  const directory = Buffer.concat(central);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0);
  end.writeUInt16LE(Object.keys(files).length, 8);
  end.writeUInt16LE(Object.keys(files).length, 10);
  end.writeUInt32LE(directory.length, 12);
  end.writeUInt32LE(offset, 16);
  return Buffer.concat([...locals, directory, end]);
}

module.exports = { startServer, openUI, waitFor, sleep, stagedFile, eventsOfToday, zipOf, ROOT, everySite };
