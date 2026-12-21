'use strict';
// Creates static HTML snapshots of the UI (the DOM the UI made, with its CSS embedded), in English, so that its
// appearance can be judged without a running server: node snapshot.js <target folder>
const fs = require('node:fs');
const path = require('node:path');
const { startServer, openUI, sleep, ROOT, everySite } = require('./harness');

// keepValues writes what was typed or chosen into the attributes, which the HTML of a snapshot keeps (outerHTML does
// not show the values of the fields themselves).
function keepValues(doc) {
  doc.querySelectorAll('input:not([type=checkbox]):not([type=radio])').forEach((i) => i.setAttribute('value', i.value));
  doc
    .querySelectorAll('input[type=checkbox], input[type=radio]')
    .forEach((i) => i.toggleAttribute('checked', i.checked));
  doc.querySelectorAll('textarea').forEach((t) => (t.textContent = t.value));
  doc.querySelectorAll('option').forEach((o) => o.toggleAttribute('selected', o.selected));
}

async function main() {
  const out = path.resolve(process.argv[2] || 'snapshots');
  fs.mkdirSync(out, { recursive: true });
  const css = fs.readFileSync(path.join(ROOT, 'internal/ui/web/app.css'), 'utf8');
  const server = await startServer({ sites: everySite });
  try {
    // State as in everyday use: published, then changes
    server.write(
      'sites/blog/posts/short-lived.yaml',
      'type: article\ntitle: A draft that is deleted right away\nfields:\n  teaser: Not linked anywhere yet.\n',
    );
    await server.api('POST', '/publish', { message: 'First version of the demo sites' });
    server.write(
      'sites/blog/posts/hello-camus.yaml',
      server.read('sites/blog/posts/hello-camus.yaml').replace('title: Hello Camus', 'title: Hello Camus (revised)'),
    );
    server.write(
      'sites/blog/posts/new.yaml',
      'type: article\ntitle: A new draft\nmeta: {date: "2026-10-09", author: Editorial team}\nfields:\n  teaser: Not published yet.\n  body: A post in the making.\n',
    );
    server.write(
      'sites/demo/news/multisite.yaml',
      server.read('sites/demo/news/multisite.yaml').replace('Several sites, one server', 'Several sites, one program'),
    );
    await server.api('POST', '/publish', { message: 'Post revised', paths: ['/sites/demo'] });
    server.write('sites/blog/posts/hello-camus.yaml', server.read('sites/blog/posts/hello-camus.yaml') + '\n');
    server.remove('sites/blog/posts/short-lived.yaml'); // deleted by accident: shows with "Restore" in the changes
    const ui = await openUI(server, '', { lang: 'en' });
    const shot = async (name, hash, ready, extra) => {
      await ui.go(hash);
      await ui.waitFor(ready, name);
      if (extra) await extra();
      await sleep(150);
      keepValues(ui.doc);
      const doc = ui.doc.cloneNode(true);
      doc.querySelectorAll('script, link[rel=stylesheet], link[rel=icon], iframe').forEach((e) => e.remove());
      doc.querySelectorAll('img').forEach((i) => i.removeAttribute('src'));
      const style = doc.createElement('style');
      style.textContent = css;
      doc.head.append(style);
      fs.writeFileSync(path.join(out, name + '.html'), '<!doctype html>\n' + doc.documentElement.outerHTML);
      console.log('written:', name + '.html');
    };
    await shot('1-changes', '#/changes', () => ui.q('[data-view=changes] .card'));
    await shot('2-content', '#/content/blog/posts', () => ui.q('tr[data-name="hello-camus.yaml"]'));
    await shot('3-editor-form', '#/edit/sites/blog/posts/hello-camus.yaml', () =>
      ui.q('[data-view=edit] .editor-main'),
    );
    await shot(
      '4-editor-yaml',
      '#/edit/sites/blog/posts/hello-camus.yaml',
      () => ui.q('[data-view=edit] .editor-main'),
      async () => {
        ui.click(ui.byText('.tab', 'YAML'));
        await ui.waitFor(() => ui.q('textarea.yaml'), 'yaml');
      },
    );
    await shot('5-media', '#/media/blog', () => ui.qa('.media-card').length > 0);
    await shot('6-extensions', '#/extensions', () => ui.q('[data-card=sites] tr[data-site=blog]'));
    await shot('7-releases', '#/releases', () => ui.q('table.releases tbody tr'));
    await shot(
      '8-publish',
      '#/changes',
      () => ui.q('[data-view=changes] .card'),
      async () => {
        ui.click(ui.byText('button', 'Publish everything'));
        await ui.waitFor(() => ui.dialog() && ui.byText('.dialog button', 'Publish'), 'dialog');
      },
    );
    // Events: the editor with the fields from the schema of the theme
    await shot('9-event-form', '#/edit/sites/blog/events/cloud-content-summit-2027.yaml', () => ui.q('.schema'));
    await shot(
      '10-new-event',
      '#/content/blog/events',
      () => ui.byText('button', 'New page'),
      async () => {
        ui.click(ui.byText('button', 'New page'));
        await ui.waitFor(() => ui.dialog(), 'dialog');
        ui.set(ui.q('.dialog input[aria-label=Title]'), 'A new event');
        ui.set(ui.q('.dialog select[aria-label=Type]'), 'event');
      },
    );
    ui.click(ui.byText('.dialog button', 'Cancel'));
    // Restore: look through a release (what is missing, what differs?)
    await shot(
      '11-restore',
      '#/releases',
      () => ui.q('table.releases tbody tr'),
      async () => {
        ui.click(ui.byText('button', 'Files', ui.q('table.releases tbody tr')));
        await ui.waitFor(() => ui.q('.dialog tr[data-name="sites"]'), 'root of the release');
        for (const name of ['sites', 'blog', 'posts']) {
          ui.click(ui.byText('.dialog tbody a, .dialog .breadcrumbs a', name));
          await ui.waitFor(
            () => ui.q('.dialog .breadcrumbs') && ui.text(ui.q('.dialog .breadcrumbs')).endsWith(name),
            name,
          );
        }
      },
    );
    await ui.close();

    // Direct editing: the page in the theme, with block editor and toolbar
    server.write(
      'sites/blog/posts/edit-in-page.yaml',
      'type: article\ntitle: Editing right in the page\nmeta:\n  date: "2026-10-09"\n  author: Editorial team\n  tags: [Editorial, Editor]\nfields:\n  teaser: Change texts, headings and images where they are.\n  image: ref:/media/about.png\n  body: |\n    A click into the text is enough. The bar at the bottom saves only the fields you changed.\n\n    ## Blocks instead of a form\n\n    > Shortcuts such as ## or > turn the paragraph at once.\n\n    - Move blocks\n    - Turn and delete them\n',
    );
    // the real address, without a switch
    const page = await openUI(server, '', { url: '/posts/edit-in-page', ready: '.camus-bar', lang: 'en' });
    const quote = page.q('.camus-blocks > blockquote');
    quote.focus();
    const tools = page.q('.camus-tools');
    // in the snapshot directly above the focused block instead of absolutely positioned
    tools.style.position = 'static';
    quote.before(tools);
    page.type(page.q('h1'), 'Editing right in the page');
    await sleep(100);
    const cookie = 'camus_site=blog';
    const Cookie = cookie;
    const doc = page.doc.cloneNode(true);
    for (const link of [...doc.querySelectorAll('link[rel=stylesheet]')]) {
      const href = link.getAttribute('href');
      const res = await fetch(server.base + href, { headers: { Cookie: cookie } });
      const st = doc.createElement('style');
      st.textContent = await res.text();
      link.replaceWith(st);
    }
    doc.querySelectorAll('script, iframe, meta[name=camus-edit]').forEach((e) => e.remove());
    doc.querySelectorAll('img, source').forEach((i) => {
      i.removeAttribute('src');
      i.removeAttribute('srcset');
    });
    fs.writeFileSync(path.join(out, '12-edit-in-page.html'), '<!doctype html>\n' + doc.documentElement.outerHTML);
    console.log('written: 12-edit-in-page.html');
    await page.close();

    // Events: overview of the upcoming events in the theme (rendered by the server, without an editing bar)
    {
      const res = await fetch(server.base + '/events?camus-view=plain');
      const { JSDOM } = require('jsdom');
      const eventsDoc = new JSDOM(await res.text()).window.document;
      for (const link of [...eventsDoc.querySelectorAll('link[rel=stylesheet]')]) {
        const css = await (
          await fetch(server.base + link.getAttribute('href'), { headers: { Cookie: 'camus_site=blog' } })
        ).text();
        const st = eventsDoc.createElement('style');
        st.textContent = css;
        link.replaceWith(st);
      }
      eventsDoc.querySelectorAll('script').forEach((e) => e.remove());
      fs.writeFileSync(
        path.join(out, '13-events-overview.html'),
        '<!doctype html>\n' + eventsDoc.documentElement.outerHTML,
      );
      console.log('written: 13-events-overview.html');
    }

    // View without editing: the page as live, plus the small button to switch back
    const off = await openUI(server, '', {
      url: '/_camus/edit?mode=off&to=%2Fposts%2Fedit-in-page',
      ready: '.camus-pill',
      lang: 'en',
    });
    const doc2 = off.doc.cloneNode(true);
    for (const link of [...doc2.querySelectorAll('link[rel=stylesheet]')]) {
      const res = await fetch(server.base + link.getAttribute('href'), { headers: { Cookie } });
      const st = doc2.createElement('style');
      st.textContent = await res.text();
      link.replaceWith(st);
    }
    doc2.querySelectorAll('script, iframe, meta[name=camus-edit]').forEach((e) => e.remove());
    doc2.querySelectorAll('img, source').forEach((i) => {
      i.removeAttribute('src');
      i.removeAttribute('srcset');
    });
    fs.writeFileSync(
      path.join(out, '14-view-without-editing.html'),
      '<!doctype html>\n' + doc2.documentElement.outerHTML,
    );
    console.log('written: 14-view-without-editing.html');
    await off.close();
  } finally {
    server.stop();
  }

  // Copy / move dialog with its live preview (a folder rename that updates other pages)
  const dev = await startServer({ sites: everySite });
  try {
    const cssText = fs.readFileSync(path.join(ROOT, 'internal/ui/web/app.css'), 'utf8');
    const ui4 = await openUI(dev, '#/content/blog', { lang: 'en' });
    await ui4.waitFor(() => ui4.q('tr[data-name="posts"]'), 'content list');
    ui4.click(ui4.q('[data-menu=more]', ui4.q('tr[data-name="posts"]')));
    ui4.click(ui4.q('[data-action=move]', ui4.q('tr[data-name="posts"]')));
    await ui4.waitFor(() => ui4.dialog(), 'dialog');
    ui4.set(ui4.q('.dialog [data-field=address]'), '/journal');
    await ui4.waitFor(() => ui4.q('.dialog .relocate-summary'), 'preview');
    const doc4 = ui4.doc.cloneNode(true);
    for (const link of [...doc4.querySelectorAll('link[rel=stylesheet]')]) {
      const st = doc4.createElement('style');
      st.textContent = cssText;
      link.replaceWith(st);
    }
    doc4.querySelectorAll('script, iframe').forEach((e) => e.remove());
    fs.writeFileSync(path.join(out, '15-move-dialog.html'), '<!doctype html>\n' + doc4.documentElement.outerHTML);
    console.log('written: 15-move-dialog.html');
    await ui4.close();
  } finally {
    dev.stop();
  }

  // The page made of content elements, in the form editor
  const dev2 = await startServer({ sites: everySite });
  try {
    const cssText2 = fs.readFileSync(path.join(ROOT, 'internal/ui/web/app.css'), 'utf8');
    const ui5 = await openUI(dev2, '#/edit/sites/blog/building-blocks.yaml', { lang: 'en' });
    await ui5.waitFor(() => ui5.q('.elements-editor .el-card'), 'elements');
    await ui5.waitFor(() => ui5.q('.el-card[data-type=columns] .el-card'), 'nested elements');
    const doc5 = ui5.doc.cloneNode(true);
    for (const link of [...doc5.querySelectorAll('link[rel=stylesheet]')]) {
      const st = doc5.createElement('style');
      st.textContent = cssText2;
      link.replaceWith(st);
    }
    doc5.querySelectorAll('script, iframe').forEach((e) => e.remove());
    fs.writeFileSync(path.join(out, '16-content-elements.html'), '<!doctype html>\n' + doc5.documentElement.outerHTML);
    console.log('written: 16-content-elements.html');
    await ui5.close();
  } finally {
    dev2.stop();
  }

  // Built-in login: login page, user management, password change (a server of its own without a development user)
  const auth = await startServer({ sites: everySite, auth: { user: 'rosa', password: 'a long password' } });
  try {
    const { JSDOM } = require('jsdom');
    const css = async (d) => {
      for (const link of [...d.querySelectorAll('link[rel=stylesheet]')]) {
        const st = d.createElement('style');
        st.textContent = await (await fetch(auth.base + link.getAttribute('href'))).text();
        link.replaceWith(st);
      }
    };
    const login = new JSDOM(await (await fetch(auth.base + '/_camus/login')).text()).window.document;
    await css(login);
    login.querySelectorAll('script').forEach((e) => e.remove());
    fs.writeFileSync(path.join(out, '17-sign-in.html'), '<!doctype html>\n' + login.documentElement.outerHTML);
    console.log('written: 17-sign-in.html');

    await auth.login('rosa', 'a long password');
    await auth.api('POST', '/users', {
      username: 'emil',
      display_name: 'Emil Eder',
      roles: ['editor'],
      password: "Emil's long password",
    });
    await auth.api('POST', '/users', {
      username: 'pia',
      display_name: 'Pia Publisher',
      roles: ['editor', 'publisher'],
      password: "Pia's long password",
    });
    await auth.api('POST', '/users', { username: 'guest', roles: [], password: "the guest's long password" });
    await auth.api('PATCH', '/users/guest', { disabled: true });
    const jar = await auth.jarFor('rosa', 'a long password');
    const ui2 = await openUI(auth, '#/users', { jar, lang: 'en' });
    await ui2.waitFor(() => ui2.q('tr[data-user="emil"]'), 'users');
    const grab = async (name) => {
      keepValues(ui2.doc);
      const doc = ui2.doc.cloneNode(true);
      for (const link of [...doc.querySelectorAll('link[rel=stylesheet]')]) {
        const st = doc.createElement('style');
        st.textContent = css_;
        link.replaceWith(st);
      }
      doc.querySelectorAll('script, iframe').forEach((e) => e.remove());
      fs.writeFileSync(path.join(out, name + '.html'), '<!doctype html>\n' + doc.documentElement.outerHTML);
      console.log('written:', name + '.html');
    };
    const css_ = fs.readFileSync(path.join(ROOT, 'internal/ui/web/app.css'), 'utf8');
    await grab('18-users');
    ui2.click(ui2.byText('button', 'New account'));
    await ui2.waitFor(() => ui2.dialog(), 'dialog');
    ui2.set(ui2.q('.dialog input[aria-label=Username]'), 'new.person');
    await grab('19-new-account');
    await ui2.close();

    // One-time password: only "My account"
    const temp = (await auth.api('POST', '/users', { username: 'newcomer', roles: ['editor'] })).json.temp_password;
    const ui3 = await openUI(auth, '', {
      jar: await auth.jarFor('newcomer', temp),
      ready: '[data-view=account]',
      lang: 'en',
    });
    const doc3 = ui3.doc.cloneNode(true);
    for (const link of [...doc3.querySelectorAll('link[rel=stylesheet]')]) {
      const st = doc3.createElement('style');
      st.textContent = css_;
      link.replaceWith(st);
    }
    doc3.querySelectorAll('script, iframe').forEach((e) => e.remove());
    fs.writeFileSync(path.join(out, '20-new-password.html'), '<!doctype html>\n' + doc3.documentElement.outerHTML);
    console.log('written: 20-new-password.html');
    await ui3.close();
  } finally {
    auth.stop();
  }
}
main().catch((e) => {
  console.error(e);
  process.exit(1);
});
