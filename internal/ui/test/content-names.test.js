'use strict';
// The editorial UI names what it shows as its editors do, not by the names of files and types: the kinds of pages by
// the titles of their types, the folders of the path by the titles of their pages, a footer by its title, and a
// folder by the kind of its page, in the color of its page and with the dates ahead in it (a working group of the
// site Kulturkreis).
const test = require('node:test');
const assert = require('node:assert/strict');
const { startServer, openUI } = require('./harness');

const day = (ahead) => new Date(Date.now() + ahead * 86400000).toISOString().slice(0, 10);
const GROUP = 'sites/kulturkreis/programm/kino';
const FILES = {
  [GROUP + '/index.yaml']: 'type: group\ntitle: Kino\nfields:\n  color: teal\n',
  [GROUP + '/next.yaml']: 'type: event\ntitle: Next film\nfields:\n  start: "' + day(5) + '"\n',
  [GROUP + '/gone.yaml']: 'type: event\ntitle: Old film\nfields:\n  start: "' + day(-5) + '"\n',
};

const row = (ui, name) => ui.q('tr[data-name="' + name + '"]');
const kind = (ui, name) => ui.text(ui.q('.kind-col', row(ui, name)));
const lead = (ui, name) => ui.q('.entry-title > :is(.pick, .lead)', row(ui, name));

test('The content list and the editor name kinds, folders and a footer by their titles', async (t) => {
  const server = await startServer({ files: FILES, sites: ['demo', 'kulturkreis'] });
  t.after(() => server.stop());
  const ui = await openUI(server, '#/content/kulturkreis');
  ui.closeAfter(t);
  await ui.waitFor(() => row(ui, '_footer.yaml') && /Fußzeile/.test(ui.text(row(ui, '_footer.yaml'))), 'the root');

  // the kind of a page is the title of its type; the footer, an internal page, is named by its title, as a menu
  assert.equal(kind(ui, 'index.yaml'), 'Startseite');
  assert.equal(kind(ui, 'impressum.yaml'), 'Seite');
  const footer = row(ui, '_footer.yaml');
  assert.equal(ui.text(ui.q('td a', footer)), 'Fußzeile');
  assert.equal(kind(ui, '_footer.yaml'), 'Menü');
  assert.equal(ui.q('.ic', lead(ui, '_footer.yaml')).dataset.icon, 'account-tree');
  assert.ok(!footer.classList.contains('dim'), 'editors work on the footer: it is not dimmed');
  assert.equal(kind(ui, 'programm'), 'Event-Übersicht', 'a folder of the kind of its page');

  // a working group: its kind, its color and its dates ahead
  await ui.go('#/content/kulturkreis/programm');
  await ui.waitFor(() => row(ui, 'kino') && ui.q('[data-upcoming]', row(ui, 'kino')), 'the program');
  assert.equal(kind(ui, 'kino'), 'Arbeitskreis');
  assert.ok(lead(ui, 'kino').classList.contains('tone-marked'), 'in the color of the group');
  assert.equal(lead(ui, 'kino').style.getPropertyValue('--mark'), '#0e6b73');
  assert.equal(ui.text(ui.q('[data-upcoming]', row(ui, 'kino'))), '1 kommender Termin');

  // the path and the dialog name the folders by the titles of their pages
  await ui.go('#/content/kulturkreis/programm/kino');
  await ui.waitFor(() => /Kino$/.test(ui.text(ui.q('[data-view=content] .breadcrumbs'))), 'the path of the group');
  assert.equal(ui.text(ui.q('[data-view=content] .breadcrumbs')), 'Kulturkreis Lindenhain › Programm › Kino');
  assert.ok(lead(ui, 'index.yaml').classList.contains('tone-marked'), 'the page of the group in its color');
  ui.click(ui.q('[data-act=new-page]'));
  await ui.waitFor(() => ui.dialog(), 'the dialog');
  assert.equal(ui.text(ui.q('.dialog h2')), 'Neue Seite in Programm › Kino');
  assert.ok(ui.qa('.dialog select[aria-label=Typ] option').some((option) => ui.text(option) === 'Veranstaltung'));
  assert.ok(!ui.qa('.dialog option').some((option) => /\(event\)/.test(ui.text(option))), 'no name beside a title');
  ui.click(ui.byText('.dialog button', 'Abbrechen'));

  // the editor: the way back by titles, the type by its title, a choice of colors with the color beside it
  await ui.go('#/edit/' + GROUP + '/next.yaml');
  await ui.waitFor(() => ui.q('.editor-head .breadcrumbs a'), 'the editor');
  assert.equal(ui.text(ui.q('.editor-head .breadcrumbs a')), 'Kulturkreis Lindenhain › Programm › Kino');
  const type = ui.q('select[aria-label=Typ]');
  assert.equal(ui.text(type.options[type.selectedIndex]), 'Veranstaltung');
  await ui.go('#/edit/' + GROUP + '/index.yaml');
  await ui.waitFor(() => ui.q('.select-color .color-swatch'), 'the form of the group');
  const swatch = ui.q('.select-color .color-swatch');
  assert.equal(swatch.style.getPropertyValue('--mark'), '#0e6b73');
  ui.set(ui.q('.select-color select'), 'red');
  assert.equal(swatch.style.getPropertyValue('--mark'), '#b3202c');
});
