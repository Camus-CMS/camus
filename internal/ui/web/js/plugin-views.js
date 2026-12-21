// The views of the plugins (see plugin/views.go and plugin_views_api.go): pages a plugin describes as data, at
// #/plugins/<site>/<plugin>/<view>, and their cards on the dashboard. The server hands over only what can be drawn: the
// kinds of blocks it knows, links to a view of the plugin, to a page of the site in the editor or out of Camus with
// https or http, and the buttons and forms of the actions the user may start. This file draws it with the elements of
// the UI, as it draws everything else: headings, paragraphs, notices, figures as on the statistics, lists, tables,
// links, buttons and forms. A button or a form starts its action as the card of the plugin does (see
// C.pluginUI.start), and draws the view anew after it. No code of a plugin runs here.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, encPath, h, icon, put, state, t, ui } = C;

  // The address of a view of a plugin for a site, with the parameters it is asked with.
  function href(siteName, pluginName, viewName, params) {
    const query = params && Object.keys(params).length ? '?' + new URLSearchParams(params) : '';
    return '#/plugins/' + [siteName, pluginName, viewName].map(encodeURIComponent).join('/') + query;
  }

  // The blocks of a view, drawn for the site and the plugin of ctx ({site, plug, reload}: reload draws the view anew,
  // after an action). Its headings are of the level given: 2 on the page of the view, 3 on a card.
  function blocks(ctx, list, level) {
    const tx = (value) => C.pluginUI.text(ctx.plug, value || '');

    // A link to target, with label: out of Camus in a tab of its own, to a view of the plugin, or to a page in the
    // editor; its label alone where there is none.
    function link(target, label, attrs = {}) {
      if (!target) return h('span', attrs, label);
      if (target.url)
        return h('a', { ...attrs, href: target.url, target: '_blank', rel: 'noopener noreferrer' }, label);
      if (target.view)
        return h('a', { ...attrs, href: href(ctx.site.name, ctx.plug.name, target.view, target.params) }, label);
      return h('a', { ...attrs, href: '#/edit' + encPath(target.page) }, label);
    }

    // A button that starts an action of the plugin with the values of its parameters.
    function button(spec) {
      const action = ctx.plug.actions.find((a) => a.id === spec.action);
      if (!action) return null;
      const el = h(
        'button',
        {
          type: 'button',
          class: 'btn',
          'data-action': action.id,
          onclick: () =>
            C.pluginUI.start(ctx.site, ctx.plug, action, { button: el, values: spec.params || {}, after: ctx.reload }),
        },
        tx(spec.text || action.label),
      );
      return el;
    }
    const buttons = (specs) => (specs || []).map(button);

    // The fields of an action as a form, filled with values, and the button that starts it.
    function form(block) {
      const action = ctx.plug.actions.find((a) => a.id === block.action);
      if (!action) return null;
      const values = block.values || {};
      const fields = (action.params || []).map((field) => [
        field,
        C.pluginUI.field(ctx.plug, field, values[field.name]),
      ]);
      const msg = h('p', { class: 'banner error', role: 'alert', hidden: true });
      const submit = h('button', { type: 'submit', class: 'btn primary' }, tx(action.label));
      return h(
        'form',
        {
          class: 'plugin-form',
          'data-form': action.id,
          onsubmit: (e) => {
            e.preventDefault();
            msg.hidden = true;
            const params = {};
            for (const [field, input] of fields) {
              const value = input.value();
              if (field.required && !value.trim()) {
                msg.textContent = t('“{field}” is required.', { field: tx(field.label) });
                msg.hidden = false;
                return;
              }
              params[field.name] = value;
            }
            C.pluginUI.start(ctx.site, ctx.plug, action, { button: submit, values: params, after: ctx.reload });
          },
        },
        action.description ? h('p', {}, tx(action.description)) : null,
        fields.map(([, input]) => input.el),
        msg,
        h('div', { class: 'plugin-buttons' }, submit),
      );
    }

    // A table, with a last column for the buttons of its rows where a row has any.
    function table(block) {
      const withButtons = block.rows.some((row) => (row.buttons || []).length);
      return h(
        'div',
        { class: 'plugin-table' },
        h(
          'table',
          { class: 'table' },
          h(
            'thead',
            {},
            h(
              'tr',
              {},
              block.columns.map((column) => h('th', { scope: 'col' }, tx(column))),
              withButtons ? h('th', { scope: 'col' }, h('span', { class: 'visually-hidden' }, t('Actions'))) : null,
            ),
          ),
          h(
            'tbody',
            {},
            block.rows.map((row) =>
              h(
                'tr',
                {},
                row.cells.map((cell) => h('td', {}, cell.link ? link(cell.link, tx(cell.text)) : tx(cell.text))),
                withButtons ? h('td', {}, h('div', { class: 'plugin-buttons' }, buttons(row.buttons))) : null,
              ),
            ),
          ),
        ),
      );
    }

    const NOTICE = { error: 'banner error', warning: 'banner warn', success: 'banner success' };
    function block(spec) {
      switch (spec.kind) {
        case 'heading':
          return h('h' + level, { class: 'plugin-heading' }, tx(spec.text));
        case 'text':
          return h('p', { class: 'plugin-text' }, tx(spec.text));
        case 'notice':
          return h('p', { class: NOTICE[spec.tone] || 'banner', 'data-tone': spec.tone }, tx(spec.text));
        case 'figures':
          return h(
            'div',
            { class: 'stats-tiles' },
            spec.figures.map((figure) =>
              h(
                'div',
                { class: 'stats-tile' },
                h('strong', {}, tx(figure.value)),
                h('span', {}, tx(figure.label)),
                figure.detail ? h('small', { class: 'muted' }, tx(figure.detail)) : null,
              ),
            ),
          );
        case 'list':
          return h(
            'ul',
            { class: 'dash-list plugin-list' },
            spec.items.map((item) =>
              h(
                'li',
                {},
                h(
                  'div',
                  { class: 'dash-main' },
                  link(item.link, tx(item.text)),
                  item.detail ? h('small', { class: 'muted' }, tx(item.detail)) : null,
                ),
                item.chip || (item.buttons || []).length
                  ? h(
                      'div',
                      { class: 'plugin-buttons' },
                      item.chip ? h('span', { class: 'chip' }, tx(item.chip)) : null,
                      buttons(item.buttons),
                    )
                  : null,
              ),
            ),
          );
        case 'table':
          return table(spec);
        case 'links':
          return h(
            'p',
            { class: 'plugin-links' },
            spec.links.map((l) => link(l, tx(l.text))),
          );
        case 'buttons':
          return h('div', { class: 'plugin-buttons' }, buttons(spec.buttons));
        case 'form':
          return form(spec);
      }
      return null; // a kind this UI does not know (the server hands over none)
    }
    return (list || []).map(block);
  }

  // The page of a view of a plugin for the site, as params name it ({plugin, view, params}).
  async function page(root, site, params) {
    const head = h('div', { class: 'page-head' });
    const content = h('div', { class: 'plugin-view' });
    root.append(head, content);
    const back = h(
      'a',
      { class: 'btn text', href: '#/plugins/' + encodeURIComponent(site.name) },
      icon('arrow-back'),
      t('All plugins of the site'),
    );
    let plugins;
    try {
      plugins = (await api.plugins()).plugins;
    } catch (e) {
      ui.reportError(e, t('Loading the plugins'));
      return;
    }
    const plug = plugins.find((p) => p.name === params.plugin && site.plugins.includes(p.name));
    const view = plug && (plug.views || []).find((v) => v.name === params.view);
    if (!view || !C.pluginUI.mayView(view, site)) {
      put(head, h('h1', {}, t('Plugins')));
      put(content, h('p', { class: 'banner error' }, t('The plugin offers you no such view for this site.')), back);
      return;
    }
    const tx = (value) => C.pluginUI.text(plug, value);
    async function draw() {
      content.setAttribute('aria-busy', 'true');
      try {
        const result = await api.pluginView(site.name, plug.name, view.name, { params: params.params });
        put(
          clear(content),
          (result.blocks || []).length
            ? blocks({ site, plug, reload: draw }, result.blocks, 2)
            : h('p', { class: 'muted' }, t('The plugin shows nothing here at the moment.')),
        );
      } catch (e) {
        put(
          clear(content),
          h('p', { class: 'banner error' }, t('This could not be loaded: {error}', { error: e.message })),
        );
      } finally {
        content.removeAttribute('aria-busy');
      }
    }
    put(
      head,
      h(
        'div',
        {},
        h('h1', {}, tx(view.label)),
        h(
          'p',
          { class: 'muted' },
          view.description ? [tx(view.description), ' '] : null,
          t('A view of the plugin “{plugin}” for “{site}”.', { plugin: tx(plug.title), site: site.title || site.name }),
        ),
      ),
      h(
        'div',
        { class: 'plugin-view-actions' },
        back,
        h('button', { type: 'button', class: 'btn', onclick: () => draw() }, t('Reload')),
      ),
    );
    await draw();
  }

  // The cards of the views of the plugins for the dashboard: for each site the user works in, those of each plugin it
  // uses that are cards and that the user may open, as the dashboard makes a card ({id, title, symbol, href, load}; see
  // view-dashboard.js). A card the plugin has nothing for (no blocks, no number) is left out.
  async function cards() {
    const sites = (state.sites || []).filter((s) => (s.plugins || []).length);
    if (!state.me.plugins || !sites.length) return [];
    const { plugins } = await api.plugins();
    const out = [];
    for (const site of sites) {
      for (const plug of plugins) {
        if (!plug.ready || !site.plugins.includes(plug.name)) continue;
        for (const view of plug.views || []) {
          if (!view.card || !C.pluginUI.mayView(view, site)) continue;
          const label = C.pluginUI.text(plug, view.label);
          out.push({
            id: ['plugin', site.name, plug.name, view.name].join(':'),
            title: sites.length > 1 ? t('{view} ({site})', { view: label, site: site.title || site.name }) : label,
            symbol: 'plugin',
            href: href(site.name, plug.name, view.name),
            load: async (refill) => {
              const result = await api.pluginView(site.name, plug.name, view.name, { card: true });
              if (!(result.blocks || []).length && !result.count) return null;
              return {
                count: result.count,
                alert: result.alert,
                content: blocks({ site, plug, reload: refill }, result.blocks, 3),
              };
            },
          });
        }
      }
    }
    return out;
  }

  C.pluginViews = { href, page, cards };
})();
