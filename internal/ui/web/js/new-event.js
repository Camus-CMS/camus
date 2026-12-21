// "New event" in the content list: a new event goes where the events of the site lie, without its editor looking for
// the folder. The list offers it in every folder that holds events, in it or below it; the dialog asks for the title,
// the start and, where the events lie in more than one folder (one per working group, per day of a conference), for
// the folder. Where the events of that folder lie in folders of years (a program by year), the event goes into the
// folder of the year of its start, which saving makes where it is missing.
//
// C.newEvent.places(site, here, pages) → where events go from the folder here; C.newEvent.dialog(site, places).
(function () {
  'use strict';
  const C = window.Camus;
  const { api, baseName, clear, dirName, h, joinPath, put, slug, t, tf, ui } = C;

  // YEAR: the name of a folder of a year.
  const YEAR = /^\d{4}$/;

  // The types of the site that are events: those with a start (a field "start" of the kind datetime, as the type
  // "event" of the core has), without the retired ones, which make no new pages.
  function eventTypes(site) {
    const schemas = site.schemas || {};
    return (site.types || []).filter((typ) => {
      const schema = schemas[typ];
      return (
        schema &&
        !schema.retired &&
        (schema.fields || []).some((field) => field.name === 'start' && field.type === 'datetime')
      );
    });
  }

  // Where new events go from the folder here (a resource path): the folders in it and below it, itself included, that
  // hold events, each {path, byYear, label}; a folder of years stands for the folder around it (byYear: its events lie
  // in folders of years), and in a folder of a year, that folder around it is where they go. The label is the title of
  // the page of the folder, with the path in the site where two have the same; typeTitle the title of the type of
  // those pages where all of them have the same, other than a plain page (a "Working group"). Empty where no event
  // lies there.
  function places(site, here, pages) {
    const types = eventTypes(site);
    if (!types.length) return [];
    const base = YEAR.test(baseName(here)) ? dirName(here) : here;
    const found = new Map();
    for (const pg of pages) {
      if (!types.includes(pg.type) || pg.record) continue;
      let folder = dirName(pg.path);
      const byYear = YEAR.test(baseName(folder));
      if (byYear) folder = dirName(folder);
      if (folder !== base && !folder.startsWith(base + '/')) continue;
      const place = found.get(folder) || { path: folder, byYear: false };
      place.byYear = place.byYear || byYear;
      found.set(folder, place);
    }
    const byPath = new Map(pages.map((pg) => [pg.path, pg]));
    const list = [...found.values()].map((place) => {
      const own = byPath.get(place.path + '/index.yaml');
      const rel = place.path.slice(site.root.length) || '/';
      return { ...place, rel, own, label: (own && own.title) || baseName(place.path) || rel };
    });
    for (const place of list)
      if (list.some((other) => other !== place && other.label === place.label))
        place.label = place.label + ' (' + place.rel + ')';
    list.sort((a, b) => C.fileTree.compareNames(a.label, b.label));
    const kinds = new Set(list.map((place) => (place.own ? place.own.type : '')));
    const [kind] = kinds;
    // a plain page says nothing of what its folder is
    const schema = kinds.size === 1 && kind && kind !== 'page' && (site.schemas || {})[kind];
    list.typeTitle = schema && schema.title ? schema.title : '';
    return list;
  }

  // The folder a new event of the place goes into, by the day of its start ("2027-06-12").
  const folderOf = (place, day) => (place.byYear && day ? joinPath(place.path, day.slice(0, 4)) : place.path);

  // The dialog: the title, the folder (where there is more than one), the type (where the site has more than one kind
  // of event), the day and the time of the start (none: all day). It makes the page as "New page" does, with its start,
  // and opens it in the editor.
  function dialog(site, placesList) {
    const schemas = site.schemas || {};
    const types = eventTypes(site);
    const title = h('input', { type: 'text', required: true });
    const place = h(
      'select',
      {},
      placesList.map((it, i) => h('option', { value: String(i) }, it.label)),
    );
    const typeNames = C.typeLabels(site, types);
    const type = h(
      'select',
      {},
      types.map((typ) => h('option', { value: typ }, typeNames.get(typ))),
    );
    const day = h('input', { type: 'date', required: true });
    const allDay = h('small', { class: 'muted', id: 'new-event-all-day' }, t('Empty: all day'));
    const time = h('input', { type: 'time', 'aria-describedby': allDay.id });
    const where = h('p', { class: 'muted', 'data-info': 'where' });
    const chosen = () => placesList[Number(place.value) || 0];
    const fileOf = () => {
      const name = slug(title.value);
      return name ? joinPath(folderOf(chosen(), day.value), name + '.yaml') : '';
    };
    const update = () => {
      const file = fileOf();
      const rel = file.slice(site.root.length);
      put(
        clear(where),
        file
          ? tf('Address: {address} · File: {file}', {
              address: h('code', {}, rel.replace(/\.yaml$/, '')),
              file: h('code', {}, rel),
            })
          : t('Enter a title.'),
      );
    };
    for (const input of [title, place, day]) input.addEventListener('input', update);
    place.addEventListener('change', update);
    update();
    const field = (label, input) => h('label', { class: 'stack' }, label, input);
    const dlg = ui.modal({
      title: t('New event'),
      content: [
        field(t('Title'), title),
        placesList.length > 1 ? field(placesList.typeTitle || t('Folder'), place) : null,
        types.length > 1 ? field(t('Type'), type) : null,
        h(
          'div',
          { class: 'row event-start' },
          field(t('Day'), C.dateField(day)),
          h('div', { class: 'stack' }, field(t('Time of day'), C.dateField(time)), allDay),
        ),
        where,
      ],
      actions: [
        { label: t('Cancel'), onClick: (close) => close(null) },
        {
          label: t('Create'),
          kind: 'primary',
          onClick: async (close) => {
            const path = fileOf();
            const missing = !path ? title : !day.value ? day : null;
            if (missing) {
              missing.focus();
              return;
            }
            const start = time.value ? day.value + 'T' + time.value : day.value;
            const publicDir = dirName(path).slice(site.root.length) || '/';
            try {
              await api.saveModel(path, {
                create: true,
                data: C.pageSkeleton({
                  type: type.value,
                  title: title.value.trim(),
                  publicDir,
                  schema: schemas[type.value],
                  sharedMeta: site.meta,
                  values: { start },
                }),
              });
              close(path);
              location.hash = '#/edit' + path;
            } catch (e) {
              if (e instanceof api.ApiError && e.status === 409) ui.toast(t('This page exists already.'), 'error');
              else ui.reportError(e, t('Create'));
            }
          },
        },
      ],
    });
    return dlg.closed;
  }

  C.newEvent = { dialog, places };
})();
