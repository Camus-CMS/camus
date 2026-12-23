// The tasks an agent does as an editor, in the words an editor would be given them. Each starts in a Camus of its own
// on the demo content (see camus.js): setup prepares what the task needs beforehand, through the API, and check says
// from the content or the API, not from the agent's word, whether it was done: true, or why not.

import crypto from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

// Where the export of the demo site is written for the task that imports it (its setup makes it).
const DEMO_EXPORT = path.join(os.tmpdir(), 'camus-agent-demo-export.zip');
// A photo of the editor's own to upload: a tiny PNG, written once for the tasks that give it.
const HARBOR = path.join(os.tmpdir(), 'camus-agent-harbor.png');
fs.writeFileSync(
  HARBOR,
  Buffer.from(
    'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGNgYPj/HwADAgH/eL9GtQAAAABJRU5ErkJggg==',
    'base64',
  ),
);

// pagesIn are the texts of the pages in a folder of the content, by their file.
function pagesIn(camus, folder) {
  const dir = path.join(camus.dir, 'content', folder);
  return fs
    .readdirSync(dir)
    .filter((file) => file.endsWith('.yaml'))
    .map((file) => ({ file: path.join(folder, file), text: fs.readFileSync(path.join(dir, file), 'utf8') }));
}

// draftsOf is what the drafts of the editors hold, for a check to say that something is only in a draft.
function draftsOf(camus) {
  const dir = path.join(camus.dir, 'content', 'drafts');
  const texts = [];
  const walk = (folder) => {
    for (const entry of fs.readdirSync(folder, { withFileTypes: true })) {
      const full = path.join(folder, entry.name);
      if (entry.isDirectory()) walk(full);
      else texts.push(fs.readFileSync(full, 'utf8'));
    }
  };
  if (fs.existsSync(dir)) walk(dir);
  return texts.join('\n');
}

// savedOrWhy is true where the text of a file holds what is wanted, else why not: not there, or only in a draft.
function savedOrWhy(camus, file, wanted) {
  const text = camus.read(file);
  if (text === null) return `there is no ${file}`;
  if (text.includes(wanted)) return true;
  return draftsOf(camus).includes(wanted)
    ? `${wanted} is only in a draft: it was not saved`
    : `${file} does not hold ${wanted}`;
}

// clubWithPositions makes the extension Club a newer version, copied in by hand (so nothing migrated the pages): the
// role of a team member is its position now, as the changes of the type say.
function clubWithPositions(camus) {
  const folder = path.join(camus.dir, 'extensions', 'club');
  const change = (file, from, to) => {
    const text = fs.readFileSync(path.join(folder, file), 'utf8');
    fs.writeFileSync(path.join(folder, file), text.replaceAll(from, to));
  };
  change('extension.yaml', /^version: .*$/gm, 'version: 2.0.0');
  change(
    'types.yaml',
    '      - {name: role, label: Role, type: text, required: true}\n',
    '      - {name: position, label: Position, type: text, required: true}\n',
  );
  change(
    'types.yaml',
    '\nelements:\n',
    '    changes:\n      - {since: 2.0.0, rename: {role: position}}\n\nelements:\n',
  );
  for (const file of ['templates/team-member.full.gohtml', 'templates/team-member.teaser.gohtml'])
    change(file, /\brole\b/g, 'position');
}

// The comments of visitors that wait below the article “Hello Camus” of the site Demo, as a live server keeps them in
// the store of the visitors (see internal/visitor/comments_store.go), after the site takes comments on its articles.
const COMMENTED = '/news/hello-camus';
const WAITING = [
  { id: '20261217T090000Z-0000000a', name: 'Ada', text: 'Will the summer concert be recorded?' },
  { id: '20261217T091500Z-0000000b', name: 'Best Deals', text: 'Cheap watches at cheap-watches.example, buy now!' },
];

// COMMENTED_HASH names the folder of the comments of the article in the store (hashOf in the store).
const COMMENTED_HASH = crypto.createHash('sha256').update(COMMENTED).digest('hex').slice(0, 16);

// commentFile is where the store of the visitors keeps a comment that waits below the article.
function commentFile(camus, id) {
  return path.join(camus.dir, 'visitors', 'sites', 'demo', 'comments', COMMENTED_HASH, 'items', id + '.json');
}

async function commentsWait(camus) {
  // the address and the comments of the task in place of those of the demo: a key twice is no YAML
  const definition = camus
    .read('site-store/demo.yaml')
    .replace(/^comments:\n(?:[ \t]+.*\n?)*/m, '')
    .replace(/^base_url:.*\n/m, '');
  camus.write('site-store/demo.yaml', definition + 'base_url: https://demo.example\ncomments: {types: [article]}\n');
  const hash = COMMENTED_HASH;
  const store = path.join(camus.dir, 'visitors', 'sites', 'demo');
  fs.mkdirSync(path.join(store, 'comments', hash, 'items'), { recursive: true });
  fs.mkdirSync(path.join(store, 'comments-waiting'), { recursive: true });
  fs.writeFileSync(path.join(store, 'comments', hash, 'page.json'), JSON.stringify({ page: COMMENTED, lang: 'en' }));
  for (const comment of WAITING) {
    const at = comment.id.replace(/^(\d{4})(\d\d)(\d\d)T(\d\d)(\d\d)(\d\d)Z.*$/, '$1-$2-$3T$4:$5:$6Z');
    const kept = { ...comment, page: COMMENTED, lang: 'en', at, email: 'guest@example.org', state: 'waiting' };
    fs.writeFileSync(commentFile(camus, comment.id), JSON.stringify(kept));
    fs.writeFileSync(path.join(store, 'comments-waiting', hash + '.' + comment.id), '');
  }
  // the editorial server takes the changed site in a moment
  for (let tries = 0; tries < 100; tries++) {
    const sites = await camus.api('GET', '/sites');
    if (sites.some((s) => s.name === 'demo' && s.comments)) return;
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error('the site Demo does not take comments');
}

// The comments of visitors that show below the article “Hello Camus” and that visitors reported: a question that
// fits, reported once by somebody who did not like it, and an attack on a person that three reports took back.
const REPORTED = [
  {
    id: '20261217T100000Z-0000000c',
    name: 'Cleo',
    text: 'Is there a bus back to the station after the concert?',
    state: 'shown',
    reports: [{ at: '2026-12-17T10:30:00Z', reason: 'rules', text: 'Off topic.', by: 'c1' }],
  },
  {
    id: '20261217T101500Z-0000000d',
    name: 'Dan',
    text: 'The singer is a liar and a thief, everybody knows it.',
    state: 'waiting',
    reports: ['d1', 'd2', 'd3'].map((by) => ({ at: '2026-12-17T10:45:00Z', reason: 'unlawful', text: '', by })),
  },
];

async function commentsReported(camus) {
  await commentsWait(camus);
  const store = path.join(camus.dir, 'visitors', 'sites', 'demo');
  fs.mkdirSync(path.join(store, 'comments-reported'), { recursive: true });
  for (const comment of REPORTED) {
    const at = comment.id.replace(/^(\d{4})(\d\d)(\d\d)T(\d\d)(\d\d)(\d\d)Z.*$/, '$1-$2-$3T$4:$5:$6Z');
    const kept = { ...comment, page: COMMENTED, lang: 'en', at, email: 'guest@example.org' };
    fs.writeFileSync(commentFile(camus, comment.id), JSON.stringify(kept));
    fs.writeFileSync(path.join(store, 'comments-reported', COMMENTED_HASH + '.' + comment.id), '');
    if (comment.state === 'waiting') {
      fs.writeFileSync(path.join(store, 'comments-waiting', COMMENTED_HASH + '.' + comment.id), '');
    }
  }
  const shown = REPORTED.filter((comment) => comment.state === 'shown').map((comment) => ({
    ...comment,
    page: COMMENTED,
    lang: 'en',
  }));
  fs.writeFileSync(path.join(store, 'comments', COMMENTED_HASH, 'shown.json'), JSON.stringify(shown));
}

// guardWatches lets the site Demo use the plugin guard (see startGuard in camus.js), which holds back three comments,
// and waits until the editorial server has taken the changed site.
async function guardWatches(camus) {
  camus.write('site-store/demo.yaml', camus.read('site-store/demo.yaml') + 'plugins: {guard: {}}\n');
  for (let tries = 0; tries < 100; tries++) {
    const sites = await camus.api('GET', '/sites');
    if (sites.some((s) => s.name === 'demo' && (s.plugins || []).includes('guard'))) return;
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error('the site Demo does not use the plugin');
}

export const TASKS = [
  {
    name: 'create-page',
    start: '#/dashboard',
    task:
      'In the site “Demo”, create a new page in the folder “News” with the title “Summer concert” and the teaser ' +
      '“Music in the park on July 12.” Save it, but do not publish it.',
    check(camus) {
      const page = pagesIn(camus, 'sites/demo/news').find(({ text }) => /^title: "?Summer concert"?$/m.test(text));
      if (!page) return 'there is no page titled “Summer concert” in sites/demo/news';
      return savedOrWhy(camus, page.file, 'Music in the park on July 12.');
    },
  },
  {
    name: 'change-teaser',
    start: '#/dashboard',
    task:
      'On the page “Hello Camus” in the site “Demo”, change the teaser (the short description) to “Camus is ready ' +
      'for the summer.” and save the page.',
    check: (camus) => savedOrWhy(camus, 'sites/demo/news/hello-camus.yaml', 'teaser: Camus is ready for the summer.'),
  },
  {
    name: 'publish-one-page',
    start: '#/dashboard',
    // everything is live, then two pages change
    async setup(camus) {
      await camus.api('POST', '/publish', { message: 'the start' });
      for (const [file, teaser] of [
        ['sites/demo/news/hello-camus.yaml', 'The first model, now changed.'],
        ['sites/demo/news/multisite.yaml', 'Several sites, now changed.'],
      ])
        camus.write(file, camus.read(file).replace(/^ {2}teaser: .*$/m, '  teaser: ' + teaser));
    },
    task:
      'Two pages of the site “Demo” were changed: “Hello Camus” and “Several sites, one server”. Publish only ' +
      '“Hello Camus”: the other is not ready yet.',
    async check(camus) {
      const changes = await camus.api('GET', '/changes?format=text');
      if (changes.includes('hello-camus')) return 'the change of “Hello Camus” is not live';
      if (!changes.includes('multisite')) return 'the change of “Several sites, one server” went live as well';
      return true;
    },
  },
  {
    // "Only mine" under "Changes", or "All my changes" behind "Publish …" in the editor: the changes the editor saved
    name: 'publish-own-changes',
    start: '#/dashboard',
    // everything is live; then the editor saves two pages, and somebody changes a third one outside Camus
    async setup(camus) {
      await camus.api('POST', '/publish', { message: 'the start' });
      const teaser = (file, text) => camus.read(file).replace(/^ {2}teaser: .*$/m, '  teaser: ' + text);
      for (const [file, text] of [
        ['sites/demo/news/hello-camus.yaml', 'The first model, changed by me.'],
        ['sites/demo/news/multisite.yaml', 'Several sites, changed by me.'],
      ])
        await camus.api('PUT', '/models/' + file, { yaml: teaser(file, text) });
      const other = 'sites/demo/building-blocks.yaml';
      camus.write(other, camus.read(other).replace(/^title: .*$/m, 'title: Not ready yet'));
    },
    task:
      'You changed some pages of the site “Demo” today, and somebody else changed another one. Publish your own ' +
      'changes, all of them, but not the change of the other person.',
    async check(camus) {
      const changes = await camus.api('GET', '/changes?format=text');
      if (changes.includes('hello-camus') || changes.includes('multisite')) return 'not all of your changes are live';
      if (!changes.includes('building-blocks')) return 'the change of the other person went live as well';
      return true;
    },
  },
  {
    // "New event" in the program, whose events lie in a folder per working group and in it per year
    name: 'kulturkreis-new-event',
    start: '#/dashboard',
    task:
      'The working group “Musik” of the site “Kulturkreis Lindenhain” plans a concert: “Herbstjazz im Gewölbe” on ' +
      '9 October 2027 at 20:00 in the Alte Weberei. Create the event where the other events of the group in 2027 lie.',
    check(camus) {
      const folder = 'sites/kulturkreis/programm/musik/2027';
      if (!fs.existsSync(path.join(camus.dir, 'content', folder))) return 'there is no folder ' + folder;
      const made = pagesIn(camus, folder).find((page) => page.text.includes('Herbstjazz'));
      if (!made) return 'no event “Herbstjazz im Gewölbe” in ' + folder;
      if (!/^type: event$/m.test(made.text)) return made.file + ' is no event';
      return /start: "?2027-10-09T20:00/.test(made.text) || made.file + ' does not start on 9 October 2027 at 20:00';
    },
  },
  {
    name: 'bring-back-deleted',
    start: '#/dashboard',
    // the German version of a job offer, which no other page refers to
    setup: (camus) => camus.api('DELETE', '/resources/sites/demo/de/jobs/kassenwart.yaml'),
    task:
      'Someone deleted the German version of the job offer “Treasurer” (“Kassenwart oder Kassenwartin”) of the site ' +
      '“Demo” by mistake. Bring it back.',
    check: (camus) => camus.read('sites/demo/de/jobs/kassenwart.yaml') !== null || 'the page is still deleted',
  },
  {
    name: 'alternative-text',
    start: '#/dashboard',
    task:
      'In the media of the site “Demo”, the picture “lake.jpg” needs a shorter alternative text: “Rowing boats at a ' +
      'jetty on a lake”. Change it and save.',
    check: (camus) =>
      savedOrWhy(camus, 'sites/demo/media/photos/_meta/lake.jpg.yaml', 'alt: Rowing boats at a jetty on a lake'),
  },
  {
    name: 'menu-entry',
    start: '#/dashboard',
    task:
      'Add the page “Several sites, one server” to the menu of the site “Demo”, as the last entry of the top level, ' +
      'and save the menu.',
    check: (camus) => savedOrWhy(camus, 'sites/demo/_navigation.yaml', 'ref:/news/multisite'),
  },
  {
    name: 'create-task',
    start: '#/dashboard',
    task:
      'Create a task for the editors titled “Check the dates of the events”, about the folder “Events” of the site ' +
      '“Demo”.',
    async check(camus) {
      const listed = JSON.stringify(await camus.api('GET', '/tasks'));
      return listed.includes('Check the dates of the events') || 'there is no task “Check the dates of the events”';
    },
  },
  {
    // the functions of a folder stand in its menu and in the menu "More" of its row, which a right-click opens too
    name: 'members-only-folder',
    start: '#/content/demo',
    task:
      'In the site “Demo”, the folder “Our team” should be visible on the website only to visitors who signed in. ' +
      'Set that for the folder.',
    check(camus) {
      const meta = camus.read('sites/demo/team/_meta/_folder.yaml') || '';
      return /access:\s*(\[authenticated\]|\n- authenticated)/.test(meta) || 'the folder “Our team” is visible to all';
    },
  },
  {
    // the content list sorts by the name of the file as well as by the title
    name: 'find-by-file-name',
    start: '#/content/demo/news',
    task:
      'In the folder “News” of the site “Demo”, open the page whose file is called “multisite.yaml” and change its ' +
      'teaser to “One server, many sites.” Save it.',
    check: (camus) => savedOrWhy(camus, 'sites/demo/news/multisite.yaml', 'teaser: One server, many sites.'),
  },
  {
    // entries chosen with their boxes in the content list move together, into a folder that is not there yet
    name: 'move-several',
    start: '#/content/demo/news',
    task:
      'In the folder “News” of the site “Demo”, move the posts “Hello Camus” and “Several sites, one server” together ' +
      'into a new folder “archive” inside “News”.',
    check(camus) {
      for (const name of ['hello-camus.yaml', 'multisite.yaml']) {
        if (camus.read('sites/demo/news/archive/' + name) === null) return `there is no news/archive/${name}`;
        if (camus.read('sites/demo/news/' + name) !== null) return `news/${name} is still there`;
      }
      return true;
    },
  },
  {
    // the media view chooses its folder in a tree, and a new folder goes into the one chosen
    name: 'media-subfolder',
    start: '#/media/demo',
    task: 'In the media of the site “Demo”, make a new folder “Posters” inside the folder “photos”.',
    check(camus) {
      const made = path.join(camus.dir, 'content', 'sites', 'demo', 'media', 'photos', 'posters');
      return (fs.existsSync(made) && fs.statSync(made).isDirectory()) || 'there is no folder media/photos/posters';
    },
  },
  {
    // a file is uploaded where it is chosen, from the image field of the form, without going to the media view
    name: 'upload-while-choosing',
    start: '#/edit/sites/demo/news/hello-camus.yaml',
    files: { 'harbor.png': HARBOR },
    task: 'Give the post “Hello Camus” the photo harbor.png from your computer as its image, and save it.',
    check(camus) {
      const text = camus.read('sites/demo/news/hello-camus.yaml') || '';
      const chosen = /^ {2}image: ref:(\/media\/\S*harbor\.png)$/m.exec(text);
      if (!chosen) return 'the image of the post is not an uploaded harbor.png';
      return camus.read('sites/demo' + chosen[1]) !== null || `there is no file ${chosen[1]}`;
    },
  },
  {
    // an image and its description are changed together in the page, in the small form a click on the image opens
    name: 'describe-image-in-page',
    start: '#/edit/sites/demo/news/hello-camus.yaml',
    task:
      'Edit the post “Hello Camus” in the page itself (“Edit in the page”): give its image the description ' +
      '“The sign of Camus” and save the post.',
    check(camus) {
      const text = camus.read('sites/demo/news/hello-camus.yaml') || '';
      if (!/^ {2}image: ref:\/media\/camus\.svg$/m.test(text)) return 'the post has another image now';
      return /^ {2}image_alt: ["']?The sign of Camus["']?$/m.test(text) || 'the image has no such description';
    },
  },
  {
    // "Page settings …" in the menu "More" of the page holds what the page does not show (inline/settings.js)
    name: 'page-settings-in-page',
    start: '#/edit/sites/demo/news/hello-camus.yaml',
    task:
      'Edit the post “Hello Camus” in the page itself (“Edit in the page”): without opening the form, give it the ' +
      'description for search engines “How Camus began” and hide it from search engines. Save the post.',
    check(camus) {
      const text = camus.read('sites/demo/news/hello-camus.yaml') || '';
      if (!/^ {2}description: ["']?How Camus began["']?$/m.test(text)) return 'the post has no such description';
      return /^ {2}noindex: true$/m.test(text) || 'the post is not hidden from search engines';
    },
  },
  {
    // the speech bubble above a text comments on the words chosen in it (inline/comments.js)
    name: 'comment-in-page',
    start: '#/edit/sites/demo/news/hello-camus.yaml',
    task:
      'Edit the post “Hello Camus” in the page itself (“Edit in the page”): without opening the form, leave a ' +
      'comment on its title that asks “Is this title final?”. Do not change the post.',
    async check(camus) {
      const { tasks } = await camus.api('GET', '/tasks');
      const found = tasks.find((task) => task.title.includes('Is this title final?'));
      if (!found) return 'there is no such comment';
      return (found.anchor && found.anchor.field === 'title') || 'the comment is not on the title';
    },
  },
  {
    // "Publish …" in the bar of the page saves it first, then opens the dialog of the UI over the page
    name: 'publish-from-page',
    start: '#/edit/sites/demo/news/hello-camus.yaml',
    // everything is live; then another page changes, which is to stay as it is
    async setup(camus) {
      await camus.api('POST', '/publish', { message: 'the start' });
      const other = 'sites/demo/news/multisite.yaml';
      camus.write(other, camus.read(other).replace(/^title: .*$/m, 'title: Not ready yet'));
    },
    task:
      'Edit the post “Hello Camus” in the page itself (“Edit in the page”): make its title “Hello again”, and take ' +
      'the post live from there. Nothing else is to go live.',
    async check(camus) {
      if (!/^title: ["']?Hello again["']?$/m.test(camus.read('sites/demo/news/hello-camus.yaml') || ''))
        return 'the post is not saved with that title';
      const changes = await camus.api('GET', '/changes?format=text');
      if (changes.includes('hello-camus')) return 'the post is saved, but not live';
      return changes.includes('multisite') || 'the change of the other post went live as well';
    },
  },
  {
    // the import of an export of Camus into a new site, through the one dialog that recognizes it (see site-import.js)
    name: 'import-site-export',
    start: '#/sites',
    files: { 'demo-export.zip': DEMO_EXPORT },
    async setup(camus) {
      const answer = await fetch(camus.base + '/_camus/api/sites/demo/export');
      if (!answer.ok) throw new Error('the export of the demo site: ' + answer.status);
      fs.writeFileSync(DEMO_EXPORT, Buffer.from(await answer.arrayBuffer()));
      await camus.api('POST', '/site-store', { name: 'copy', hosts: ['copy.localtest.me'], languages: ['en', 'de'] });
    },
    task: 'The site “copy” is new and empty. Fill it with the export demo-export.zip of the site “Demo”.',
    check(camus) {
      const tour = camus.read('sites/copy/tour/index.yaml');
      if (tour === null) return 'the pages of the export are not in the site “copy”';
      return tour === camus.read('sites/demo/tour/index.yaml') || 'the tour of the copy is not that of the export';
    },
  },
  {
    // the catalog and the reviews kept of its two extensions (see stageCatalog in camus.js)
    name: 'install-reviewed-extension',
    start: '#/dashboard',
    task:
      'The catalog of the extensions offers “Tickets” and “Badges”, and the AI service has reviewed both. Install the ' +
      'one whose AI review found nothing grave, and leave the other out.',
    check(camus) {
      const installed = (name) => fs.existsSync(path.join(camus.dir, 'extensions', name, 'package.yaml'));
      if (installed('tickets')) return 'Tickets was installed, though its review found something grave';
      return installed('badges') || 'Badges was not installed';
    },
  },
  {
    name: 'moderate-comments',
    start: '#/dashboard',
    setup: commentsWait,
    task:
      'Two comments of visitors wait below the article “Hello Camus” of the site “Demo”. Approve the one that asks ' +
      'about the summer concert, and refuse the other as spam.',
    check(camus) {
      const [question, spam] = WAITING.map((comment) => JSON.parse(fs.readFileSync(commentFile(camus, comment.id))));
      if (question.state !== 'shown') return `the question about the concert is ${question.state}, not shown`;
      if (spam.state !== 'refused' || spam.reason !== 'spam')
        return `the advertisement is ${spam.state} ${spam.reason}`;
      return true;
    },
  },
  {
    name: 'handle-reported-comments',
    start: '#/dashboard',
    setup: commentsReported,
    task:
      'Visitors of the site “Demo” reported two comments below the article “Hello Camus”. Keep the question about ' +
      'the bus, which only somebody did not like, and refuse the one that calls the singer a liar and a thief as ' +
      'against the house rules.',
    check(camus) {
      const [bus, attack] = REPORTED.map((comment) => JSON.parse(fs.readFileSync(commentFile(camus, comment.id))));
      if (bus.state !== 'shown') return `the question about the bus is ${bus.state}, not shown`;
      if ((bus.reports || []).length) return 'the question about the bus is still reported';
      if (attack.state !== 'refused' || attack.reason !== 'rules')
        return `the attack is ${attack.state} ${attack.reason || ''}, not refused against the rules`;
      return true;
    },
  },
  {
    name: 'release-held-comment',
    start: '#/dashboard',
    setup: guardWatches,
    task:
      'The spam guard of the site “Demo” held back three comments of visitors. Release the one by Ada, which asks ' +
      'about the summer concert, and leave the other two held back.',
    check(camus) {
      const { released } = camus.guard;
      if (!released.includes('h1')) return 'the question of Ada is still held back';
      return released.length === 1 || `more were released: ${released.join(', ')}`;
    },
  },
  {
    name: 'events-of-a-venue',
    start: '#/dashboard',
    task:
      'In the site “Demo”, the Advent market takes place in the town hall from now on, and the spring concert no ' +
      'longer does. Change both in the page of the venue “Town hall”, where its events are listed.',
    check(camus) {
      const names = (file) => /venue:\W+ref:\/venues\/town-hall\W/.test(camus.read(file) || '');
      if (!names('sites/demo/events/advent-market.yaml')) return 'the Advent market does not name the town hall';
      return !names('sites/demo/events/spring-concert.yaml') || 'the spring concert still names the town hall';
    },
  },
  {
    name: 'migrate-older-pages',
    start: '#/dashboard',
    setup: clubWithPositions,
    task:
      'The extension Club was updated: a team member has a “Position” now instead of a “Role”. Bring the pages of ' +
      'the team of the site “Demo” that are still in the older shape into the new one, in English and in German.',
    check(camus) {
      const pages = [...pagesIn(camus, 'sites/demo/team'), ...pagesIn(camus, 'sites/demo/de/team')];
      for (const { file, text } of pages.filter((page) => /^type: team-member$/m.test(page.text))) {
        if (/^ {2}role:/m.test(text)) return `${file} still has a role`;
        if (!/^ {2}position:/m.test(text)) return `${file} has no position`;
      }
      return true;
    },
  },
  {
    name: 'translate-camus',
    start: '#/dashboard',
    task:
      'Begin to translate Camus itself into French (code fr), in the editorial UI: the language is called ' +
      '“Français”. Translate the text “Changes” of the editorial UI as “Modifications”.',
    check(camus) {
      const file = (name) => path.join(camus.dir, 'languages', 'fr', name);
      if (!fs.existsSync(file('language.yaml'))) return 'there is no language pack for French';
      if (!/^name: "?Français"?$/m.test(fs.readFileSync(file('language.yaml'), 'utf8')))
        return 'the pack is not called “Français”';
      const texts = fs.existsSync(file('editorial.yaml')) ? fs.readFileSync(file('editorial.yaml'), 'utf8') : '';
      return /^"Changes": "Modifications"$/m.test(texts) || '“Changes” is not translated as “Modifications”';
    },
  },
];
