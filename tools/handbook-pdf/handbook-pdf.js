// Makes PDFs of the editorial handbook: HANDBOOK.md and HANDBOOK.de.md in docs/ of the repository become HANDBOOK.pdf
// and HANDBOOK.de.pdf beside them. The Markdown becomes HTML (marked, with the anchors GitHub and GitLab give the
// headings, so the table of contents and the links between the chapters work in the PDF), and Chrome prints it, with
// the headings as the outline of the PDF. Chrome is taken from $CHROME, or from where it is usually installed.
//
//   cd tools/handbook-pdf && npm install && npm run pdf
import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, dirname, join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { Marked } from 'marked';
import puppeteer from 'puppeteer-core';

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, '..', '..');
const HANDBOOKS = [
  { lang: 'en', file: 'docs/HANDBOOK.md', pdf: 'docs/HANDBOOK.pdf', asOf: 'As of' },
  { lang: 'de', file: 'docs/HANDBOOK.de.md', pdf: 'docs/HANDBOOK.de.pdf', asOf: 'Stand' },
];
const CHROMES = [
  '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  '/Applications/Chromium.app/Contents/MacOS/Chromium',
  '/usr/bin/google-chrome',
  '/usr/bin/chromium',
  '/usr/bin/chromium-browser',
];

// The line that switches the language ("[English](HANDBOOK.md) · **Deutsch**"): the PDF is in one language.
const LANGUAGE_SWITCH =
  /^(?:\*\*[^*]+\*\*|\[[^\]]+\]\(HANDBOOK(?:\.[a-z]{2})?\.md\))(?: · (?:\*\*[^*]+\*\*|\[[^\]]+\]\(HANDBOOK(?:\.[a-z]{2})?\.md\)))+\n\n/m;

const escape = (text) =>
  text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

// plain is the text of rendered inline HTML, without its tags and entities.
function plain(html) {
  const entities = { amp: '&', lt: '<', gt: '>', quot: '"', '#39': "'" };
  return html.replace(/<[^>]*>/g, '').replace(/&(amp|lt|gt|quot|#39);/g, (_, name) => entities[name]);
}

// A slugger gives the headings of one document the anchors GitHub gives them: lower case, without punctuation, spaces
// as hyphens, and -1, -2 … for one that is there already.
function slugger() {
  const seen = new Map();
  return (text) => {
    const base = text
      .toLowerCase()
      .trim()
      .replace(/[^\p{L}\p{M}\p{N}\p{Pc} -]/gu, '')
      .replace(/ /g, '-');
    const count = seen.get(base) ?? 0;
    seen.set(base, count + 1);
    return count ? `${base}-${count}` : base;
  };
}

// html is a handbook as HTML, with the anchors of its headings, the anchors its links point to, and its images: the
// file of each → the JPEG the page shows instead.
function html(markdown) {
  const slug = slugger();
  const anchors = new Set();
  const targets = new Set();
  const images = new Map();
  const marked = new Marked({
    gfm: true,
    renderer: {
      heading({ tokens, depth }) {
        const inner = this.parser.parseInline(tokens);
        const id = slug(plain(inner));
        anchors.add(id);
        return `<h${depth} id="${escape(id)}">${inner}</h${depth}>\n`;
      },
      // A screenshot (docs/images, see tools/handbook-shots) is shown as a JPEG that jpegs makes of it.
      image({ href, text }) {
        if (/^(https?|data):/.test(href)) return `<img src="${escape(href)}" alt="${escape(text)}">`;
        const jpeg = join(work, href.replace(/\.\w+$/, '.jpg'));
        images.set(join(root, 'docs', href), jpeg);
        return `<img src="${escape(pathToFileURL(jpeg).href)}" alt="${escape(text)}">`;
      },
      // Links within the handbook and to the web stay links; those to the other documents of the repository (README,
      // DAM) would lead nowhere from a PDF and become their text.
      link({ href, title, tokens }) {
        const inner = this.parser.parseInline(tokens);
        if (href.startsWith('#')) targets.add(decodeURIComponent(href.slice(1)));
        else if (!/^(https?|mailto):/.test(href)) return inner;
        return `<a href="${escape(href)}"${title ? ` title="${escape(title)}"` : ''}>${inner}</a>`;
      },
    },
  });
  return { body: marked.parse(markdown.replace(LANGUAGE_SWITCH, '')), anchors, targets, images };
}

// asOf is the day the handbook last changed: its last commit, or today where it has changes not yet committed.
function asOf(file, lang) {
  let date = new Date();
  try {
    const changed = execFileSync('git', ['status', '--porcelain', '--', file], { cwd: root, encoding: 'utf8' }).trim();
    const committed = execFileSync('git', ['log', '-1', '--format=%cI', '--', file], { cwd: root, encoding: 'utf8' });
    if (!changed && committed.trim()) date = new Date(committed.trim());
  } catch {
    // not in a git checkout: today
  }
  return date.toLocaleDateString(lang === 'de' ? 'de-DE' : 'en-GB', { day: 'numeric', month: 'long', year: 'numeric' });
}

function chrome() {
  const found = [process.env.CHROME, ...CHROMES].find((path) => path && existsSync(path));
  if (!found) throw new Error('no Chrome found: set CHROME to the path of Chrome or Chromium');
  return found;
}

// jpegs makes the JPEG of every image (file → JPEG), 1600 pixels wide at most, which is sharp on A4: Chrome puts a
// JPEG into a PDF as it is, but any other image as all its pixels without loss, which made a PDF of 16 MB.
async function jpegs(images) {
  const chromium = await puppeteer.launch({ executablePath: chrome(), headless: true });
  try {
    const page = await chromium.newPage();
    for (const [file, jpeg] of images) {
      const type = file.endsWith('.png') ? 'png' : 'webp';
      const data = await page.evaluate(
        async (source, widest) => {
          const image = new Image();
          image.src = source;
          await image.decode();
          const scale = Math.min(1, widest / image.naturalWidth);
          const canvas = document.createElement('canvas');
          canvas.width = Math.round(image.naturalWidth * scale);
          canvas.height = Math.round(image.naturalHeight * scale);
          const context = canvas.getContext('2d');
          context.imageSmoothingQuality = 'high';
          context.drawImage(image, 0, 0, canvas.width, canvas.height);
          return canvas.toDataURL('image/jpeg', 0.82).split(',')[1];
        },
        `data:image/${type};base64,` + readFileSync(file).toString('base64'),
        1600,
      );
      mkdirSync(dirname(jpeg), { recursive: true });
      writeFileSync(jpeg, Buffer.from(data, 'base64'));
    }
  } finally {
    await chromium.close();
  }
}

const css = readFileSync(join(here, 'handbook.css'), 'utf8');
const browser = chrome();
const work = mkdtempSync(join(tmpdir(), 'camus-handbook-'));
try {
  for (const handbook of HANDBOOKS) {
    const { body, anchors, targets, images } = html(readFileSync(join(root, handbook.file), 'utf8'));
    await jpegs(images);
    const missing = [...targets].filter((target) => !anchors.has(target));
    if (missing.length) throw new Error(`${handbook.file}: links to anchors that are not there: ${missing.join(', ')}`);
    const title = plain(body.match(/<h1[^>]*>(.*?)<\/h1>/)[1]);
    const page = `<!doctype html>
<html lang="${handbook.lang}">
<head>
<meta charset="utf-8">
<title>Camus · ${escape(title)}</title>
<style>${css}
@page { @bottom-left { content: ${JSON.stringify(`Camus · ${title}`)}; } }</style>
</head>
<body>
${body.replace(/(<\/h1>\n)/, `$1<p class="as-of">${handbook.asOf} ${asOf(handbook.file, handbook.lang)}</p>\n`)}
</body>
</html>
`;
    const source = join(work, basename(handbook.file).replace(/\.md$/, '.html'));
    writeFileSync(source, page);
    execFileSync(
      browser,
      [
        '--headless',
        '--disable-gpu',
        '--no-first-run',
        '--no-default-browser-check',
        `--user-data-dir=${join(work, 'profile')}`,
        '--no-pdf-header-footer',
        '--generate-pdf-document-outline',
        `--print-to-pdf=${join(root, handbook.pdf)}`,
        pathToFileURL(source).href,
      ],
      { stdio: ['ignore', 'ignore', 'pipe'] },
    );
    console.log(`${handbook.pdf} (${handbook.file}, ${anchors.size} headings)`);
  }
} finally {
  rmSync(work, { recursive: true, force: true });
}
