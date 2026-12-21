// Makes the demo site "handbook" of the extension Docs from the editorial handbook: docs/HANDBOOK.md (English, the
// site's first language) and docs/HANDBOOK.de.md (German, below /de) become content/sites/handbook, a page for every
// chapter in a folder for every part of the documentation, with a navigation that is its table of contents. The running
// text stays running text; tables and numbered lists become the content elements "table" and "steps" of the extension.
// Links between the chapters become references to the pages, links to a heading references to its anchor.
//
// The folder is made anew every time: what was changed in it by hand is gone. Run it whenever a handbook has changed,
// and commit the site with it. With a folder as its argument, it makes the site there instead, in a folder that is
// empty or not there yet: a test compares that with the site in the repository.
//
//   node tools/handbook-site/handbook-site.js [folder]
import { execFileSync } from 'node:child_process';
import { copyFileSync, existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, '..', '..');
const out = process.argv[2] ? resolve(process.argv[2]) : join(root, 'content', 'sites', 'handbook');
if (process.argv[2] && existsSync(out) && readdirSync(out).length > 0) {
  console.error(`${out} is not empty`);
  process.exit(1);
}

// The parts of the documentation: a folder each, with the chapters of the handbook in it (by their number).
const PARTS = [
  {
    chapters: [1, 2],
    en: {
      slug: 'getting-started',
      title: 'Getting started',
      teaser: 'The essentials of Camus, and how to find your way around the editorial UI.',
    },
    de: {
      slug: 'erste-schritte',
      title: 'Erste Schritte',
      teaser: 'Das Wichtigste über Camus, und wie du dich in der Redaktionsoberfläche zurechtfindest.',
    },
  },
  {
    chapters: [3, 4, 5, 6, 7],
    en: {
      slug: 'pages',
      title: 'Pages',
      teaser:
        'Finding, creating and editing pages, their content elements, the special pages, and copying, moving and deleting them.',
    },
    de: {
      slug: 'seiten',
      title: 'Seiten',
      teaser:
        'Seiten finden, anlegen und bearbeiten, ihre Inhaltselemente, die besonderen Seiten, und wie du sie kopierst, verschiebst und löschst.',
    },
  },
  {
    chapters: [8, 9, 10],
    en: {
      slug: 'media-and-languages',
      title: 'Media and languages',
      teaser: 'Images and files, content in several languages, and what the AI can do for you.',
    },
    de: {
      slug: 'medien-und-sprachen',
      title: 'Medien und Sprachen',
      teaser: 'Bilder und Dateien, Inhalte in mehreren Sprachen, und was die KI dir abnehmen kann.',
    },
  },
  {
    chapters: [11, 12],
    en: {
      slug: 'working-together',
      title: 'Working together',
      teaser: 'Tasks for the editorial team, and how changes go live.',
    },
    de: {
      slug: 'zusammenarbeit',
      title: 'Zusammenarbeit',
      teaser: 'Aufgaben für die Redaktion, und wie Änderungen live gehen.',
    },
  },
  {
    chapters: [13, 14, 15],
    en: {
      slug: 'the-site',
      title: 'The site',
      teaser:
        'The settings of a site, what search engines and shared links show of it, and the newsletter and e-mail subscriptions.',
    },
    de: {
      slug: 'die-site',
      title: 'Die Site',
      teaser:
        'Die Einstellungen einer Site, was Suchmaschinen und geteilte Links von ihr zeigen, und Newsletter und E-Mail-Abos.',
    },
  },
  {
    chapters: [16, 17, 18],
    about: true,
    en: {
      slug: 'reference',
      title: 'Reference',
      teaser: 'Frequent questions, keyboard shortcuts, the terms of Camus, and how this site is made.',
    },
    de: {
      slug: 'nachschlagen',
      title: 'Nachschlagen',
      teaser: 'Häufige Fragen, Tastenkürzel, die Begriffe von Camus, und wie diese Site gemacht ist.',
    },
  },
];

// A short description of every chapter, for its page and for the overview of its part.
const TEASERS = {
  en: {
    1: 'The three stages of a page, draft, saved and live, and what Camus promises about them.',
    2: 'Signing in, the interface at a glance, your settings, and who may do what.',
    3: 'The content view, creating pages and folders, searching, and who may see a page.',
    4: 'The editor and editing directly in the page: drafts, the form, running text, links and anchors.',
    5: 'Building a page from parts such as text, images, lists and columns.',
    6: 'The navigation, the not-found page, the search, redirects, events and articles.',
    7: 'Duplicating, copying, moving and deleting pages, undoing changes, and the history of a page.',
    8: 'Uploading files, their details, focal point and expiry, tags, the image editor and the library.',
    9: 'Translating pages, what a translation shares with its original, and settings and media in other languages.',
    10: 'What an AI service does for you in the editorial UI, and why nothing it suggests is saved without you.',
    11: 'Tasks for the editorial team: creating them, the list, comments and hints.',
    12: 'From the working tree to the live site: workspaces, the changes, approval, releases and rolling back.',
    13: 'The name, the theme and its settings, and the plugins of a site.',
    14: 'What search engines and shared links show of a page, and how to hide one.',
    15: 'Visitors subscribe to an overview by e-mail: announcements of new entries, and the newsletter that sends each new article whole.',
    16: 'Answers to what editors ask most often.',
    17: 'The keys that save time in the editor and in the page.',
    18: 'The words of Camus, from the working tree to the release.',
  },
  de: {
    1: 'Die drei Stufen einer Seite, Entwurf, gespeichert und live, und was Camus dabei verspricht.',
    2: 'Anmelden, die Oberfläche im Überblick, deine Einstellungen, und wer was darf.',
    3: 'Die Inhalte-Ansicht, Seiten und Ordner anlegen, suchen, und wer eine Seite sehen darf.',
    4: 'Der Editor und das direkte Bearbeiten in der Seite: Entwürfe, das Formular, Fließtext, Links und Sprungmarken.',
    5: 'Eine Seite aus Teilen bauen, etwa aus Text, Bildern, Listen und Spalten.',
    6: 'Die Navigation, die 404-Seite, die Suche, Weiterleitungen, Veranstaltungen und Artikel.',
    7: 'Seiten duplizieren, kopieren, verschieben und löschen, Änderungen zurücknehmen, und der Verlauf einer Seite.',
    8: 'Dateien hochladen, ihre Angaben, Fokuspunkt und Ablauf, Schlagwörter, der Bildeditor und die Bibliothek.',
    9: 'Seiten übersetzen, was eine Übersetzung mit dem Original teilt, und Einstellungen und Medien in anderen Sprachen.',
    10: 'Was ein KI-Dienst in der Redaktionsoberfläche für dich tut, und warum nichts, was er vorschlägt, ohne dich gespeichert wird.',
    11: 'Aufgaben für die Redaktion: anlegen, die Liste, Kommentare und Hinweise.',
    12: 'Vom Arbeitsstand zur Live-Site: Workspaces, die Änderungen, die Freigabe, Releases und das Zurückrollen.',
    13: 'Der Name, das Theme und seine Einstellungen, und die Plugins einer Site.',
    14: 'Was Suchmaschinen und geteilte Links von einer Seite zeigen, und wie du eine verbirgst.',
    15: 'Besucher abonnieren eine Übersicht per E-Mail: Hinweise auf neue Einträge, und der Newsletter, der jeden neuen Artikel ganz verschickt.',
    16: 'Antworten auf das, was Redakteure am häufigsten fragen.',
    17: 'Die Tasten, die im Editor und in der Seite Zeit sparen.',
    18: 'Die Begriffe von Camus, vom Arbeitsstand bis zum Release.',
  },
};

// The page that tells how this site is made: the last page of the last part, and an example of every content element
// of the extension.
const ABOUT = {
  en: {
    slug: 'about-this-site',
    title: 'About this site',
    teaser:
      'This documentation is the editorial handbook of Camus, made into a site with the extension Docs and its theme Manual.',
    body: [
      'Every chapter of the handbook is a page here, and the parts of the navigation group them. The navigation (`_navigation.yaml`) is the table of contents on the left: its order is the order of the pages, and **Previous** and **Next** below a page follow it. The headings of a page are its contents on the right.',
      '## Made from the handbook',
      'The handbook itself is written in Markdown (`docs/HANDBOOK.md` and `docs/HANDBOOK.de.md`). A script makes this site from it: running text stays running text, tables become the element **Table** and numbered lists the element **Steps**.',
    ],
    elements: [
      {
        type: 'note',
        tone: 'warning',
        body: 'The script makes the folder of the site anew every time. What is changed here by hand is gone the next time it runs: change the handbook instead.',
      },
      {
        type: 'steps',
        title: 'When the handbook changes',
        steps: [
          'Change `docs/HANDBOOK.md` and `docs/HANDBOOK.de.md`.',
          'Run `node tools/handbook-site/handbook-site.js` in the repository.',
          'Look at the site, then commit it with the handbook.',
        ],
      },
      {
        type: 'code',
        language: 'YAML',
        caption: 'content/sites/handbook/_navigation.yaml (an excerpt)',
        code: 'type: navigation\ntitle: Navigation\nfields:\n  items:\n    - label: Getting started\n      url: ref:/getting-started\n      children:\n        - label: The essentials\n          url: ref:/getting-started/the-essentials',
      },
      {
        type: 'text',
        body: '## The content elements of Docs\n\nBesides text, a doc page can hold these elements, in any order:',
      },
      {
        type: 'table',
        rows: 'Element | What it is for\n**Note** | a note, a tip, something important or a warning, set off from the text\n**Code** | code, a command or a configuration, with a button to copy it\n**Table** | a table written as text, one row per line\n**Steps** | the numbered steps of a task',
      },
      {
        type: 'note',
        tone: 'tip',
        body: 'A table is written as Markdown writes it: `Setting | Effect`, one row per line. The pipes at the edges and the line of dashes below the head may be there or not.',
      },
    ],
  },
  de: {
    slug: 'ueber-diese-site',
    title: 'Über diese Site',
    teaser:
      'Diese Dokumentation ist das Redaktionshandbuch von Camus, als Site gebaut mit der Erweiterung Docs und ihrem Theme Manual.',
    body: [
      'Jedes Kapitel des Handbuchs ist hier eine Seite, und die Teile der Navigation fassen sie zusammen. Die Navigation (`_navigation.yaml`) ist das Inhaltsverzeichnis links: Ihre Reihenfolge ist die der Seiten, und **Zurück** und **Weiter** unter einer Seite folgen ihr. Die Überschriften einer Seite sind ihr Inhalt rechts.',
      '## Aus dem Handbuch gemacht',
      'Das Handbuch selbst ist in Markdown geschrieben (`docs/HANDBOOK.md` und `docs/HANDBOOK.de.md`). Ein Skript macht diese Site daraus: Fließtext bleibt Fließtext, Tabellen werden zum Element **Tabelle** und nummerierte Listen zum Element **Schritte**.',
    ],
    elements: [
      {
        type: 'note',
        tone: 'warning',
        body: 'Das Skript legt den Ordner der Site jedes Mal neu an. Was hier von Hand geändert wird, ist beim nächsten Lauf weg: Ändere stattdessen das Handbuch.',
      },
      {
        type: 'steps',
        title: 'Wenn sich das Handbuch ändert',
        steps: [
          'Ändere `docs/HANDBOOK.md` und `docs/HANDBOOK.de.md`.',
          'Starte `node tools/handbook-site/handbook-site.js` im Repository.',
          'Sieh dir die Site an und committe sie mit dem Handbuch.',
        ],
      },
      {
        type: 'code',
        language: 'YAML',
        caption: 'content/sites/handbook/de/_navigation.yaml (ein Ausschnitt)',
        code: 'type: navigation\ntitle: Navigation\nmeta:\n  translation_of: ref:/_navigation\nfields:\n  items:\n    - label: Erste Schritte\n      url: ref:/de/erste-schritte\n      children:\n        - label: Das Wichtigste in Kürze\n          url: ref:/de/erste-schritte/das-wichtigste-in-kuerze',
      },
      {
        type: 'text',
        body: '## Die Inhaltselemente von Docs\n\nNeben Text kann eine Doku-Seite diese Elemente enthalten, in jeder Reihenfolge:',
      },
      {
        type: 'table',
        rows: 'Element | Wofür\n**Hinweis** | ein Hinweis, ein Tipp, etwas Wichtiges oder eine Warnung, vom Text abgesetzt\n**Code** | Code, ein Befehl oder eine Konfiguration, mit einem Knopf zum Kopieren\n**Tabelle** | eine Tabelle, als Text geschrieben, eine Zeile je Reihe\n**Schritte** | die nummerierten Schritte einer Aufgabe',
      },
      {
        type: 'note',
        tone: 'tip',
        body: 'Eine Tabelle schreibst du, wie Markdown sie schreibt: `Einstellung | Wirkung`, eine Zeile je Reihe. Die senkrechten Striche am Rand und die Zeile aus Strichen unter dem Kopf dürfen da sein oder fehlen.',
      },
    ],
  },
};

const SITE = {
  en: {
    title: 'Editorial handbook',
    search: { slug: 'search', title: 'Search', intro: 'Every page of the handbook.' },
  },
  de: { title: 'Redaktionshandbuch', search: { slug: 'suche', title: 'Suche', intro: 'Alle Seiten des Handbuchs.' } },
};

// slug is the name of a page or an anchor for a text, by the rule of the editor: "Über uns" → "ueber-uns".
function slug(text) {
  return text
    .replace(/\s+/g, ' ')
    .trim()
    .toLowerCase()
    .replace(/ä/g, 'ae')
    .replace(/ö/g, 'oe')
    .replace(/ü/g, 'ue')
    .replace(/ß/g, 'ss')
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
}

// anchorName is the name of an anchor for a heading, as the editor and the template function anchored
// (internal/theme/sections.go) give it: the slug, at most 40 characters long.
const anchorName = (text) => slug(text).slice(0, 40).replace(/-+$/, '') || 'anchor';

// plain is Markdown inline text without its marks: what a heading says.
const plain = (text) =>
  text
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/[*_`]/g, '')
    .trim();

// A slugger gives the headings of one Markdown document the anchors GitHub gives them (as tools/handbook-pdf does).
function slugger() {
  const seen = new Map();
  return (text) => {
    const base = plain(text)
      .toLowerCase()
      .replace(/[^\p{L}\p{M}\p{N}\p{Pc} -]/gu, '')
      .replace(/ /g, '-');
    const count = seen.get(base) ?? 0;
    seen.set(base, count + 1);
    return count ? `${base}-${count}` : base;
  };
}

// parse splits a handbook into its title, its introduction and its chapters ("## 3. Title"), each with its lines.
function parse(markdown) {
  const lines = markdown.replace(/\r\n/g, '\n').split('\n');
  const doc = { title: '', intro: [], chapters: [], slugs: [] };
  const slug = slugger();
  let current = null;
  for (const line of lines) {
    const heading = /^(#{1,4}) (.*)$/.exec(line);
    if (heading && heading[1] === '#') {
      doc.title = heading[2].trim();
      continue;
    }
    if (heading) slug.last = slug(heading[2]);
    const chapter = heading && heading[1] === '##' && /^(\d+)\. (.*)$/.exec(heading[2]);
    if (chapter) {
      current = { number: Number(chapter[1]), title: chapter[2].trim(), slug: slug.last, lines: [], headings: [] };
      doc.chapters.push(current);
    } else if (heading && heading[1] === '##') {
      current = { skip: true, lines: [] }; // the contents of the handbook: the navigation is that here
    } else if (current) {
      if (heading && !current.skip) current.headings.push({ text: heading[2].trim(), github: slug.last });
      current.lines.push(line);
    } else {
      doc.intro.push(line);
    }
  }
  return doc;
}

// The place of every page and every heading of a handbook: the GitHub anchor → the content path of its page and the
// anchor of the heading there.
function places(doc, paths) {
  const map = new Map();
  for (const chapter of doc.chapters) {
    const path = paths.get(chapter.number);
    map.set(chapter.slug, { path });
    const taken = new Set();
    for (const heading of chapter.headings) {
      let name = anchorName(plain(heading.text));
      for (let n = 2; taken.has(name); n++) name = `${anchorName(plain(heading.text))}-${n}`;
      taken.add(name);
      heading.anchor = name;
      map.set(heading.github, { path, anchor: name, heading });
    }
  }
  return map;
}

// links rewrites the links of Markdown inline text outside its code: one to a chapter becomes a reference to its page,
// one to a heading a reference to its anchor (or the anchor alone on the same page), one to another document of the
// repository its text. The headings linked to are marked, so that they get their anchor written into the text. In its
// code, the examples of references (`ref:/program`, `lib:/media/logo.svg`) get an invisible word joiner after the
// colon: Camus takes every "ref:/…" of a page for a reference, in code too, and would not publish a site whose
// references lead nowhere.
function links(text, map, page) {
  return text
    .split(/(`[^`]*`)/)
    .map((piece, i) =>
      i % 2
        ? piece.replace(/\b(ref|lib):\//g, '$1:\u2060/')
        : piece.replace(/\[([^\]]*)\]\(([^)\s]*)\)/g, (all, label, href) => {
            if (/^(https?|mailto):/.test(href)) return all;
            if (!href.startsWith('#')) return label;
            const to = map.get(decodeURIComponent(href.slice(1)));
            if (!to) throw new Error(`${page}: a link to the anchor ${href} that is not there`);
            if (!to.anchor) return `[${label}](ref:${to.path})`;
            to.heading.linked = true;
            return to.path === page ? `[${label}](#${to.anchor})` : `[${label}](ref:${to.path}#${to.anchor})`;
          }),
    )
    .join('');
}

// A screenshot alone in its paragraph, ![its description](images/en/dashboard.webp) (see tools/handbook-shots), becomes
// an image element; its file is copied into the media of the site, below screenshots/ (SCREENSHOTS: the files taken).
const SCREENSHOT = /^!\[([^\]]+)\]\(images\/([a-z]{2})\/([\w-]+\.webp)\)$/;
const SCREENSHOTS = new Set();

// listItems gathers the items of the list that begins at line start into items, each with the lines that continue it,
// and returns the line after the list.
function listItems(lines, start, items) {
  let i = start;
  for (; i < lines.length; i++) {
    const next = /^(\*|-|\d+\.) (.*)$/.exec(lines[i]);
    if (next) items.push(next[2].trim());
    else if (/^ {2,}\S/.test(lines[i]) && items.length) items[items.length - 1] += ' ' + lines[i].trim();
    else break;
  }
  return i;
}

// convert turns the lines of a chapter into running text and content elements: a list of segments, each running text
// in the block syntax of Camus, a table, steps or a screenshot.
function convert(chapter, map, page) {
  const segments = [];
  const text = () => {
    let last = segments[segments.length - 1];
    if (!last || last.type !== 'text') segments.push((last = { type: 'text', blocks: [] }));
    return last;
  };
  const inline = (s) => links(s, map, page);
  const lines = chapter.lines;
  for (let i = 0; i < lines.length;) {
    const line = lines[i];
    if (!line.trim()) {
      i++;
      continue;
    }
    const heading = /^(#{3,4}) (.*)$/.exec(line);
    if (heading) {
      const h = chapter.headings.find((x) => x.text === heading[2].trim() && !x.used);
      h.used = true;
      text().blocks.push({
        heading: h,
        level: heading[1].length === 3 ? '##' : '###',
        text: inline(heading[2].trim()),
      });
      i++;
      continue;
    }
    if (line.startsWith('|')) {
      const rows = [];
      for (; i < lines.length && lines[i].startsWith('|'); i++) {
        const cells = lines[i]
          .trim()
          .replace(/^\|/, '')
          .replace(/\|$/, '')
          .split('|')
          .map((c) => c.trim());
        if (cells.every((c) => /^:?-+:?$/.test(c))) continue;
        rows.push(cells.map(inline).join(' | '));
      }
      // a head with nothing in it (| | |) is no head: the first column names the rows then, and heads them
      const head = !/^[\s|]*$/.test(rows[0]);
      segments.push(head ? { type: 'table', rows } : { type: 'table', rows: rows.slice(1), head: false, side: true });
      continue;
    }
    const shot = SCREENSHOT.exec(line.trim());
    if (shot) {
      const [, alt, lang, file] = shot;
      SCREENSHOTS.add(`${lang}/${file}`);
      segments.push({ type: 'image', image: `ref:/media/screenshots/${lang}/${file}`, alt });
      i++;
      continue;
    }
    const item = /^(\*|-|\d+\.) (.*)$/.exec(line);
    if (item) {
      const ordered = /\d/.test(item[1]);
      const items = [];
      i = listItems(lines, i, items);
      if (ordered) segments.push({ type: 'steps', steps: items.map(inline) });
      else text().blocks.push({ text: items.map((x) => '- ' + inline(x)).join('\n') });
      continue;
    }
    const para = [];
    for (; i < lines.length && lines[i].trim() && !/^(#{3,4} |\||(\*|-|\d+\.) )/.test(lines[i]); i++)
      para.push(lines[i].trim());
    let p = inline(para.join(' '));
    if (/^(#{2,3} |> |- )/.test(p)) p = '\\' + p;
    text().blocks.push({ text: p });
  }
  return segments;
}

// The text of a segment of running text, with the anchors of the headings that links lead to.
const textOf = (segment) =>
  segment.blocks
    .map((b) => (b.heading ? `${b.level} ${b.text}${b.heading.linked ? ` {#${b.heading.anchor}}` : ''}` : b.text))
    .join('\n\n');

// YAML: a text as a quoted scalar, and as a literal block indented by n spaces (two more than its key; a text that
// begins with a space says so, as YAML would take that space for the indentation).
const quoted = (s) => JSON.stringify(s);
const block = (s, n) =>
  (/^\s/.test(s) ? '|2\n' : '|\n') +
  s
    .split('\n')
    .map((l) => (l ? ' '.repeat(n) + l : ''))
    .join('\n');

function element(e) {
  const lines = [`    - type: ${e.type}`];
  for (const [key, value] of Object.entries(e)) {
    if (key === 'type') continue;
    if (typeof value === 'boolean') lines.push(`      ${key}: ${value}`);
    else if (Array.isArray(value)) lines.push(`      ${key}: ${block(value.join('\n'), 8)}`);
    else if (typeof value === 'string' && value.includes('\n')) lines.push(`      ${key}: ${block(value, 8)}`);
    else lines.push(`      ${key}: ${quoted(value)}`);
  }
  return lines.join('\n');
}

function page({ type = 'doc', title, date, of, teaser, body, elements = [], extra = [] }) {
  const lines = [`type: ${type}`, `title: ${quoted(title)}`];
  const meta = [];
  if (date) meta.push(`  date: ${quoted(date)}`);
  if (of) meta.push(`  translation_of: ref:${of}`);
  if (meta.length) lines.push('meta:', ...meta);
  const fields = [...extra];
  if (teaser) fields.push(`  teaser: ${quoted(teaser)}`);
  if (body) fields.push(`  body: ${block(body, 4)}`);
  if (elements.length) fields.push('  elements:', ...elements.map(element));
  if (fields.length) lines.push('fields:', ...fields);
  return lines.join('\n') + '\n';
}

function write(path, text) {
  mkdirSync(dirname(join(out, path)), { recursive: true });
  writeFileSync(join(out, path), text);
}

// asOf is the day the handbook last changed: its last commit, or today where it has changes not yet committed. Today
// is the day here, as Git dates the commit, not the day in UTC: committed after midnight, the page keeps its date.
function asOf(file) {
  try {
    const changed = execFileSync('git', ['status', '--porcelain', '--', file], { cwd: root, encoding: 'utf8' }).trim();
    const committed = execFileSync('git', ['log', '-1', '--format=%cs', '--', file], {
      cwd: root,
      encoding: 'utf8',
    }).trim();
    if (!changed && committed) return committed;
  } catch {
    // not in a git checkout: today
  }
  const today = new Date();
  const pad = (number) => String(number).padStart(2, '0');
  return `${today.getFullYear()}-${pad(today.getMonth() + 1)}-${pad(today.getDate())}`;
}

const LANGS = [
  { lang: 'en', file: 'docs/HANDBOOK.md', base: '' },
  { lang: 'de', file: 'docs/HANDBOOK.de.md', base: '/de' },
];

rmSync(out, { recursive: true, force: true });
const docs = {};
for (const { lang, file, base } of LANGS) {
  const doc = parse(readFileSync(join(root, file), 'utf8'));
  const date = asOf(file);
  const numbers = PARTS.flatMap((p) => p.chapters);
  if (doc.chapters.map((c) => c.number).join() !== numbers.join()) {
    throw new Error(`${file}: the chapters are ${doc.chapters.map((c) => c.number)}, the parts know ${numbers}`);
  }
  const paths = new Map();
  for (const part of PARTS) {
    for (const n of part.chapters) {
      const chapter = doc.chapters.find((c) => c.number === n);
      chapter.page = slug(chapter.title);
      paths.set(n, `${base}/${part[lang].slug}/${chapter.page}`);
    }
  }
  const map = places(doc, paths);
  // all chapters first: a link of a later one marks a heading of an earlier one, which then gets its anchor written
  for (const chapter of doc.chapters) chapter.segments = convert(chapter, map, paths.get(chapter.number));
  docs[lang] = { doc, date, paths, map };
}

for (const { lang, base } of LANGS) {
  const { doc, date, paths, map } = docs[lang];
  const original = (path) => (lang === 'en' ? undefined : path.replace(/^\/de/, '') || '/');
  const en = docs.en;
  const nav = [];
  for (const [partIndex, part] of PARTS.entries()) {
    const partPath = `${base}/${part[lang].slug}`;
    write(
      `${partPath.slice(1)}/index.yaml`,
      page({
        title: part[lang].title,
        date,
        teaser: part[lang].teaser,
        of: lang === 'en' ? undefined : `/${PARTS[partIndex].en.slug}`,
      }),
    );
    const children = [];
    for (const number of part.chapters) {
      const chapter = doc.chapters.find((c) => c.number === number);
      const path = paths.get(number);
      const segments = chapter.segments;
      const [first, ...rest] = segments;
      const body = first && first.type === 'text' ? textOf(first) : '';
      const elements = (body ? rest : segments).map((s) => (s.type === 'text' ? { type: 'text', body: textOf(s) } : s));
      write(
        `${path.slice(1)}.yaml`,
        page({
          title: chapter.title,
          date,
          of: lang === 'en' ? undefined : en.paths.get(number),
          teaser: TEASERS[lang][number],
          body,
          elements,
        }),
      );
      children.push({ label: chapter.title, url: path });
    }
    if (part.about) {
      const about = ABOUT[lang];
      const path = `${partPath}/${about.slug}`;
      write(
        `${path.slice(1)}.yaml`,
        page({
          title: about.title,
          date,
          of: lang === 'en' ? undefined : `/${PARTS[partIndex].en.slug}/${ABOUT.en.slug}`,
          teaser: about.teaser,
          body: about.body.join('\n\n'),
          elements: about.elements,
        }),
      );
      children.push({ label: about.title, url: path });
    }
    nav.push({ label: part[lang].title, url: partPath, children });
  }

  // the home page: the introduction of the handbook, without the line that switches the language and without the
  // sentences that send the reader to the other documents of the repository, which this site does not have
  const intro = doc.intro
    .join('\n')
    .split(/\n\s*\n/)
    .map((p) => p.trim().replace(/\s*\n\s*/g, ' '))
    .filter((p) => p && !/HANDBOOK(\.[a-z]{2})?\.md\)/.test(p))
    .map((p) =>
      p
        .split(/(?<=\.) (?=\p{Lu})/u)
        .filter((sentence) => !/\]\((?!#|https?:|mailto:)[^)]*\)/.test(sentence))
        .join(' '),
    )
    .filter(Boolean);
  write(
    `${base ? 'de/' : ''}index.yaml`,
    page({
      title: SITE[lang].title,
      date,
      of: original(base || '/'),
      teaser: plain(intro[0]),
      body: intro
        .slice(1)
        .map((p) => links(p, map, base || '/'))
        .join('\n\n'),
    }),
  );

  // the navigation: the table of contents
  const navLines = ['type: navigation', 'title: Navigation'];
  if (lang !== 'en') navLines.push('meta:', '  translation_of: ref:/_navigation');
  navLines.push('fields:', '  items:');
  for (const item of nav) {
    navLines.push(`    - label: ${quoted(item.label)}`, `      url: ref:${item.url}`, '      children:');
    for (const child of item.children)
      navLines.push(`        - label: ${quoted(child.label)}`, `          url: ref:${child.url}`);
  }
  write(`${base ? 'de/' : ''}_navigation.yaml`, navLines.join('\n') + '\n');

  // the search page
  const search = SITE[lang].search;
  write(
    `${base ? 'de/' : ''}${search.slug}.yaml`,
    page({
      type: 'search',
      title: search.title,
      of: lang === 'en' ? undefined : `/${SITE.en.search.slug}`,
      extra: [`  intro: ${quoted(search.intro)}`],
    }),
  );
}

write(
  '_site.yaml',
  [
    'type: site',
    'title: handbook',
    'fields:',
    '  theme: manual',
    '  extensions: [docs]',
    '  settings:',
    '    site_title: Camus Handbook',
    '    label: Docs demo',
    '    favicon: ref:/media/favicon.svg',
    '    accent: "#2f6fdb"',
    '    color_scheme: auto',
    '    show_updated: true',
    '    footer_text: Made from docs/HANDBOOK.md with the extension Docs.',
    '  translations:            # the texts of the settings in German, for the pages in /de',
    '    de:',
    '      site_title: Camus-Handbuch',
    '      label: Docs-Demo',
    '      footer_text: Aus docs/HANDBOOK.de.md gemacht, mit der Erweiterung Docs.',
    '',
  ].join('\n'),
);
for (const shot of SCREENSHOTS) {
  mkdirSync(dirname(join(out, 'media', 'screenshots', shot)), { recursive: true });
  copyFileSync(join(root, 'docs', 'images', shot), join(out, 'media', 'screenshots', shot));
}
write(
  'media/favicon.svg',
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#2f6fdb"/><path d="M18 16h18a10 10 0 0 1 10 10v22H28a10 10 0 0 1-10-10z" fill="#fff"/><path d="M24 26h16M24 33h16M24 40h10" stroke="#2f6fdb" stroke-width="3" stroke-linecap="round"/></svg>\n',
);
console.log(
  `content/sites/handbook: ${docs.en.doc.chapters.length} chapters in ${PARTS.length} parts, in English and German`,
);
