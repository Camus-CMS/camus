// The image editor: turn an image, cut a part out of it and shrink it, and save the result as a new image beside the
// original (see imageedit_api.go). The part is drawn with the mouse (a new one anywhere in the image, moved by dragging
// it, resized at its eight handles) or typed in pixels of the image; an aspect ratio holds it in shape, and the size of
// the result is chosen with a slider or typed. The original stays as it is.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, h, i18n, joinPath, put, slug, t, ui } = C;

  const MIN = 8; // the smallest part, in pixels of the image
  const FORMATS = { jpeg: '.jpg', png: '.png', webp: '.webp' };
  const HANDLES = ['nw', 'n', 'ne', 'e', 'se', 's', 'sw', 'w'];
  // the usual aspect ratios, named where a part has one of them (besides those of the server and of the templates)
  const USUAL = ['1:1', '5:4', '4:3', '3:2', '16:10', '16:9', '2:1', '21:9', '4:5', '3:4', '2:3', '9:16'];

  const clamp = (value, low, high) => Math.min(high, Math.max(low, value));
  const baseName = (p) => p.split('/').pop();
  const stem = (name) => name.replace(/\.[^.]+$/, '');
  const dirOf = (p) => p.replace(/\/[^/]*$/, '') || '/';

  // The ratio [width, height] of "16:9", or null.
  function ratioOf(text) {
    const m = /^\s*(\d+)\s*[:x/]\s*(\d+)\s*$/.exec(String(text || ''));
    return m && +m[1] > 0 && +m[2] > 0 ? [+m[1], +m[2]] : null;
  }

  // ratioName names the aspect ratio of a part width × height wide: one of the known ratios ([w, h], in lowest terms)
  // it has ("16:9"), the one it nearly has ("≈ 3:2", within a percent), or else the numbers ("1.52:1", "1:1.52" in
  // the language of the UI).
  function ratioName(width, height, known) {
    const exact = known.find(([w, hh]) => width * hh === height * w);
    if (exact) return exact[0] + ':' + exact[1];
    const value = width / height;
    let near = null;
    for (const [w, hh] of known) {
      const off = Math.abs(value / (w / hh) - 1);
      if (off < 0.01 && (!near || off < near.off)) near = { name: w + ':' + hh, off };
    }
    if (near) return '≈ ' + near.name;
    const number = (n) => n.toLocaleString(i18n.locale, { maximumFractionDigits: 2 });
    return value >= 1 ? number(value) + ':1' : '1:' + number(1 / value); // upright: "1:1.52", not "0.66:1"
  }

  // lowest is a ratio [w, h] in lowest terms.
  function lowest([w, hh]) {
    let a = w,
      b = hh;
    while (b) [a, b] = [b, a % b];
    return [w / a, hh / a];
  }

  // choiceChips is a choice of a few as buttons that stay pressed, wrapping as they need. No <select>: Safari's native
  // menu swallows the press of the mouse that follows it, which here is the one that grabs the part. group.value is
  // the value of the pressed button (setting it presses another, quietly); onchange hears of a press.
  function choiceChips(field, label, options, onchange) {
    const group = h('div', { class: 'choice-chips', role: 'group', 'aria-label': label, 'data-field': field });
    let current = options[0].value;
    const press = (value) => {
      current = value;
      for (const button of group.children) button.setAttribute('aria-pressed', String(button.dataset.value === value));
    };
    for (const option of options) {
      group.append(
        h(
          'button',
          {
            type: 'button',
            class: 'choice-chip',
            'data-value': option.value,
            onclick: () => {
              press(option.value);
              onchange(option.value);
            },
          },
          option.label,
        ),
      );
    }
    press(current);
    Object.defineProperty(group, 'value', { get: () => current, set: press });
    group.button = (value) => [...group.children].find((button) => button.dataset.value === value);
    group.setDisabled = (disabled) => {
      for (const button of group.children) button.disabled = disabled;
    };
    return group;
  }

  // turnPoint moves a point of an image, in percent from the left and from the top, to its place in the image turned
  // (degrees clockwise, then mirrored left to right), as the server turns the focal point.
  function turnPoint([left, top], turn) {
    let x = left - 50,
      y = top - 50;
    for (let quarter = 0; quarter < turn.rotate / 90; quarter++) [x, y] = [-y, x];
    if (turn.mirror) x = -x;
    return [x + 50, y + 50];
  }

  // The largest part of an image of width × height in the ratio, placed around the focal point as the server places its
  // crops (as CSS object-position does).
  function largest(width, height, ratio, focus) {
    const proportion = ratio[0] / ratio[1];
    const partW = Math.min(width, height * proportion),
      partH = partW / proportion;
    return { x: ((width - partW) * focus[0]) / 100, y: ((height - partH) * focus[1]) / 100, w: partW, h: partH };
  }

  // Opens the editor for an image (item: its entry in the media list) of a site (its name). opts.ratios: the aspect
  // ratios of the server ("16:9"), offered first; opts.existing: the site-relative paths of the files there are, so
  // that the name it suggests is a free one. Resolves to the new image ({path, ref, width, height, …}) or null.
  async function editImage(site, item, opts = {}) {
    let info;
    try {
      info = await api.imageInfo(site, item.path);
    } catch (e) {
      ui.reportError(e, t('Opening the image'));
      return null;
    }
    // the image as displayed; turned a quarter, it is as wide as it was high
    let fullW = info.width,
      fullH = info.height;
    // the focal point of the image, else the one Camus suggests: where the parts in a ratio lie
    const focusMatch = /^\s*(\d+)\s*%\s+(\d+)\s*%\s*$/.exec(
      (item.meta && item.meta.focus) || info.suggested_focus || '',
    );
    const baseFocus = focusMatch ? [+focusMatch[1], +focusMatch[2]] : [50, 50];
    let focus = baseFocus;
    let turn = { rotate: 0, mirror: false }; // degrees clockwise, then mirrored left to right
    const taken = new Set(opts.existing || []);
    const original = info.format === 'gif' ? 'png' : info.format;

    let crop = { x: 0, y: 0, w: fullW, h: fullH };
    let ratio = null; // [w, h] while a ratio holds the part in shape
    let scale = 1; // the result: this share of the part
    let nameTouched = false;
    let chosenTemplate = -1; // the template that made the part and the size, while they hold (see holdTemplate)
    let dlg = null; // the dialog, once it is open

    // ---- the image with the part on it, drawn turned into a canvas (a variant, upright whatever its EXIF says)
    const source = new Image();
    const image = h('canvas', { class: 'image-editor-canvas' });
    const sized = Math.min(1, 1600 / Math.max(fullW, fullH)); // the size of the canvas until the image is there
    image.width = Math.max(1, Math.round(fullW * sized));
    image.height = Math.max(1, Math.round(fullH * sized));
    function paint() {
      const sourceW = source.naturalWidth,
        sourceH = source.naturalHeight;
      if (!sourceW || !sourceH) return;
      const quarter = turn.rotate % 180 !== 0;
      image.width = quarter ? sourceH : sourceW;
      image.height = quarter ? sourceW : sourceH;
      const context = image.getContext('2d');
      if (!context) return;
      context.translate(image.width / 2, image.height / 2);
      if (turn.mirror) context.scale(-1, 1);
      context.rotate((turn.rotate * Math.PI) / 180);
      context.drawImage(source, -sourceW / 2, -sourceH / 2);
    }
    source.addEventListener('load', paint);
    source.src = api.previewURL(site, item.path, 'w=1600');
    const box = h(
      'div',
      {
        class: 'crop-box',
        tabindex: '0',
        role: 'group',
        'aria-label': t('The part: drag it with the mouse, or move it with the arrow keys'),
      },
      HANDLES.map((handle) => h('span', { class: 'crop-handle', 'data-handle': handle })),
    );
    // the aspect ratio of the part, in it, where the eye is while it is dragged
    const ratioBadge = h('span', { class: 'crop-ratio', 'data-info': 'ratio-badge', 'aria-hidden': 'true' });
    box.append(ratioBadge);
    const stage = h('div', { class: 'image-editor-stage' }, image, box);
    const hint = h(
      'p',
      { class: 'muted small' },
      t('Draw a part into the image, drag it to move it, pull its handles to resize it.'),
    );

    // ---- the controls
    const number = (label, oninput) =>
      h('input', { type: 'number', min: '0', step: '1', 'aria-label': label, oninput: (e) => oninput(e.target) });
    const ratioSelect = choiceChips(
      'ratio',
      t('Aspect ratio'),
      [
        { value: 'free', label: t('Free') },
        { value: 'original', label: t('As the original ({w} × {h})', { w: fullW, h: fullH }) },
        ...(opts.ratios || []).map((r) => ({ value: r, label: r })),
        { value: 'custom', label: t('Own ratio …') },
      ],
      () => chooseRatio(),
    );
    const originalOption = ratioSelect.button('original');
    // templates for a fixed size: the shape and the size of the new image in one choice
    const templates = [
      { label: t('Shared link ({w} × {h})', { w: 1200, h: 630 }), w: 1200, h: 630 },
      { label: t('Square post ({w} × {h})', { w: 1080, h: 1080 }), w: 1080, h: 1080 },
      { label: t('Portrait post ({w} × {h})', { w: 1080, h: 1350 }), w: 1080, h: 1350 },
      { label: t('Story ({w} × {h})', { w: 1080, h: 1920 }), w: 1080, h: 1920 },
      { label: t('Wide ({w} × {h})', { w: 1920, h: 1080 }), w: 1920, h: 1080 },
    ];
    const templateSelect = choiceChips(
      'template',
      t('Template'),
      [
        { value: '', label: t('None') },
        ...templates.map((template, index) => ({ value: String(index), label: template.label })),
      ],
      () => chooseTemplate(),
    );
    const small = h('p', { class: 'muted small', 'data-info': 'small', hidden: true });
    const partRatio = h('p', { class: 'muted small', 'data-info': 'part-ratio', 'aria-live': 'polite' });
    const known = [
      ...new Set([...USUAL, ...(opts.ratios || []), ...templates.map((template) => template.w + ':' + template.h)]),
    ]
      .map(ratioOf)
      .filter(Boolean)
      .map(lowest);
    const upright = h('input', { type: 'checkbox', 'data-field': 'upright', onchange: () => chooseRatio() });
    const turnButton = (glyph, label, act, onclick) =>
      h(
        'button',
        { type: 'button', class: 'btn small', title: label, 'aria-label': label, 'data-act': act, onclick },
        glyph,
      );
    const turns = h(
      'span',
      { class: 'row wrap' },
      turnButton('↺', t('Turn left'), 'turn-left', () => turnBy(-90)),
      turnButton('↻', t('Turn right'), 'turn-right', () => turnBy(90)),
      turnButton('⇆', t('Mirror left to right'), 'mirror', () => turnTo(turn.rotate, !turn.mirror)),
      turnButton('⇅', t('Mirror top to bottom'), 'flip', () => turnTo(turn.rotate + 180, !turn.mirror)),
    );
    const uprightLabel = h('label', { class: 'check' }, upright, ' ', t('Portrait'));
    const customW = number(t('Ratio: width'), () => chooseRatio());
    const customH = number(t('Ratio: height'), () => chooseRatio());
    customW.value = '1200';
    customH.value = '630';
    const custom = h('span', { class: 'row', hidden: true }, customW, ':', customH);

    const cropFields = {
      x: number(t('From the left, in pixels'), (el) => typedCrop('x', el)),
      y: number(t('From the top, in pixels'), (el) => typedCrop('y', el)),
      w: number(t('Width of the part, in pixels'), (el) => typedCrop('w', el)),
      h: number(t('Height of the part, in pixels'), (el) => typedCrop('h', el)),
    };
    for (const k of ['x', 'y', 'w', 'h']) cropFields[k].dataset.field = 'crop-' + k;
    const outW = number(t('Width of the new image, in pixels'), (el) => typedSize('w', el));
    const outH = number(t('Height of the new image, in pixels'), (el) => typedSize('h', el));
    outW.dataset.field = 'width';
    outH.dataset.field = 'height';
    const slider = h('input', {
      type: 'range',
      min: '1',
      max: '100',
      step: '1',
      'data-field': 'scale',
      'aria-label': t('Size of the new image, in percent of the part'),
      oninput: (e) => {
        scale = +e.target.value / 100;
        draw();
      },
    });
    const formatSelect = choiceChips(
      'format',
      t('Format'),
      [
        { value: '', label: t('As the original ({format})', { format: original.toUpperCase() }) },
        { value: 'jpeg', label: 'JPEG' },
        { value: 'png', label: 'PNG' },
        { value: 'webp', label: 'WebP' },
      ],
      () => draw(),
    );
    const name = h('input', {
      type: 'text',
      'data-field': 'name',
      'aria-label': t('Name of the new image'),
      spellcheck: 'false',
      autocomplete: 'off',
      oninput: () => {
        nameTouched = true;
      },
    });
    // where the result goes: a new image beside the original, or over the original itself (in its own format)
    const saveAs = (value, label, extra) =>
      h(
        'label',
        { class: 'check' },
        h('input', {
          type: 'radio',
          name: 'image-editor-save',
          value,
          'data-field': 'save-' + value,
          onchange: () => draw(),
          ...extra,
        }),
        ' ',
        label,
      );
    const asNew = saveAs('new', t('As a new image'), { checked: true });
    const asReplace = saveAs(
      'replace',
      t('Over the original'),
      info.format === 'gif' ? { disabled: true, title: t('A GIF cannot be replaced: save it as a new image.') } : {},
    );
    const replacing = () => asReplace.querySelector('input').checked;
    const nameField = h('div', {});
    const notice = h('p', { class: 'banner warn', role: 'status', hidden: true });
    const summary = h('p', { class: 'muted small', 'data-info': 'result', 'aria-live': 'polite' });

    const field = (label, ...control) =>
      h('div', { class: 'schema-field' }, h('span', { class: 'schema-label' }, label), ...control);
    const controls = h(
      'div',
      { class: 'image-editor-controls' },
      field(t('Template'), templateSelect, small),
      field(t('Turn'), turns),
      field(t('Aspect ratio'), ratioSelect, uprightLabel, custom),
      field(
        t('Part (pixels of the original)'),
        h(
          'div',
          { class: 'image-editor-grid' },
          h('label', {}, t('Left'), cropFields.x),
          h('label', {}, t('Top'), cropFields.y),
          h('label', {}, t('Width'), cropFields.w),
          h('label', {}, t('Height'), cropFields.h),
        ),
        partRatio,
      ),
      field(
        t('Size of the new image'),
        slider,
        h('span', { class: 'row' }, outW, '×', outH, 'px'),
        h('p', { class: 'muted small' }, t('At most as large as the part: images are not enlarged.')),
      ),
      field(t('Save'), h('span', { class: 'row wrap' }, asNew, asReplace)),
      field(t('Format'), formatSelect),
      put(nameField, field(t('Name'), name)),
      summary,
    );

    // ---- the state as the dialog shows it
    const format = () => formatSelect.value || original;
    const size = () => [Math.max(1, Math.round(crop.w * scale)), Math.max(1, Math.round(crop.h * scale))];
    const rounded = () => {
      const x = clamp(Math.round(crop.x), 0, fullW - MIN);
      const y = clamp(Math.round(crop.y), 0, fullH - MIN);
      return { x, y, w: clamp(Math.round(crop.w), MIN, fullW - x), h: clamp(Math.round(crop.h), MIN, fullH - y) };
    };
    const freeName = (base, ext) => {
      const folder = dirOf(item.path);
      let candidate = base + ext;
      for (let n = 2; taken.has(joinPath(folder, candidate)); n++) candidate = base + '-' + n + ext;
      return candidate;
    };
    function draw() {
      const part = rounded();
      box.style.left = (part.x / fullW) * 100 + '%';
      box.style.top = (part.y / fullH) * 100 + '%';
      box.style.width = (part.w / fullW) * 100 + '%';
      box.style.height = (part.h / fullH) * 100 + '%';
      for (const k of ['x', 'y', 'w', 'h']) if (cropFields[k] !== document.activeElement) cropFields[k].value = part[k];
      const [width, height] = size();
      if (outW !== document.activeElement) outW.value = width;
      if (outH !== document.activeElement) outH.value = height;
      outW.max = part.w;
      outH.max = part.h;
      slider.value = String(Math.max(1, Math.round(scale * 100)));
      showRatio(part);
      holdTemplate(width, height);
      if (!nameTouched)
        name.value = freeName(slug(stem(baseName(item.path))) + '-' + width + 'x' + height, FORMATS[format()]);
      if (replacing()) formatSelect.value = '';
      formatSelect.setDisabled(replacing());
      nameField.hidden = replacing();
      summary.textContent = replacing()
        ? t('The new image: {w} × {h} px, {format}. It replaces the original.', {
            w: width,
            h: height,
            format: format().toUpperCase(),
          })
        : t('The new image: {w} × {h} px, {format}. The original stays as it is.', {
            w: width,
            h: height,
            format: format().toUpperCase(),
          });
      if (dlg) dlg.setActions(actions(false));
    }

    // fit brings the part into the image: moved in where it sticks out, made smaller (in its ratio) where it is larger.
    function fit() {
      let partW = crop.w,
        partH = crop.h;
      if (ratio) {
        const proportion = ratio[0] / ratio[1];
        partW = Math.min(partW, fullW, fullH * proportion);
        partH = partW / proportion;
      } else {
        partW = Math.min(partW, fullW);
        partH = Math.min(partH, fullH);
      }
      partW = Math.max(partW, MIN);
      partH = Math.max(partH, MIN);
      crop = { x: clamp(crop.x, 0, fullW - partW), y: clamp(crop.y, 0, fullH - partH), w: partW, h: partH };
    }

    // turnBy turns the image as it is shown by degrees clockwise. A mirrored image turns the other way round before its
    // mirror, so that it turns as the editor sees it.
    const turnBy = (degrees) => turnTo(turn.rotate + (turn.mirror ? -degrees : degrees), turn.mirror);

    // turnTo turns the image (degrees clockwise, then mirrored): its sizes swap with a quarter turn, the focal point
    // follows, and the part becomes the whole turned image again (or the largest in the ratio chosen).
    function turnTo(rotate, mirror) {
      turn = { rotate: ((rotate % 360) + 360) % 360, mirror };
      const quarter = turn.rotate % 180 !== 0;
      fullW = quarter ? info.height : info.width;
      fullH = quarter ? info.width : info.height;
      focus = turnPoint(baseFocus, turn);
      originalOption.textContent = t('As the original ({w} × {h})', { w: fullW, h: fullH });
      crop = { x: 0, y: 0, w: fullW, h: fullH };
      paint();
      chooseRatio();
    }

    // showRatio names the aspect ratio the part has, in it and below its numbers.
    function showRatio(part) {
      const named = ratioName(part.w, part.h, known);
      ratioBadge.textContent = named;
      partRatio.textContent = t('Aspect ratio of the part: {ratio}', { ratio: named });
    }

    // holdTemplate keeps the template chosen pressed while the new image (width × height) is what it made: its shape,
    // and its size or, for an image smaller than the template, all of the part. Choosing another ratio or size lets it
    // go, for good; moving the part does not.
    function holdTemplate(width, height) {
      const template = templates[chosenTemplate];
      const holds =
        !!template &&
        !!ratio &&
        ratio[0] * template.h === ratio[1] * template.w &&
        ((width === template.w && height === template.h) || (scale === 1 && Math.round(crop.w) < template.w));
      if (!holds) {
        chosenTemplate = -1;
        small.hidden = true;
      }
      templateSelect.value = holds ? String(chosenTemplate) : '';
    }

    // chooseTemplate gives the part the shape of the template (around the focal point) and the new image its size, or
    // as much of it as the image has: images are not enlarged.
    function chooseTemplate() {
      const template = templates[+templateSelect.value];
      small.hidden = true;
      chosenTemplate = -1;
      if (!templateSelect.value || !template) return;
      ratioSelect.value = 'custom';
      customW.value = String(template.w);
      customH.value = String(template.h);
      upright.checked = false;
      chooseRatio();
      chosenTemplate = +templateSelect.value;
      scale = Math.min(1, template.w / crop.w);
      if (scale === 1 && Math.round(crop.w) < template.w) {
        small.textContent = t('The image is smaller than the template: the new image is {w} × {h}.', {
          w: Math.round(crop.w),
          h: Math.round(crop.h),
        });
        small.hidden = false;
      }
      draw();
    }

    function chooseRatio() {
      const choice = ratioSelect.value;
      custom.hidden = choice !== 'custom';
      upright.disabled = !ratioOf(choice); // the ratios of the server turn upright; an own one is typed as meant
      if (choice === 'free') ratio = null;
      else if (choice === 'original') ratio = [fullW, fullH];
      else ratio = choice === 'custom' ? ratioOf(customW.value + ':' + customH.value) : ratioOf(choice);
      if (ratio && upright.checked && !upright.disabled) ratio = [Math.min(...ratio), Math.max(...ratio)];
      if (ratio) crop = largest(fullW, fullH, ratio, focus);
      draw();
    }

    function typedCrop(key, el) {
      if (el.value === '') return;
      const value = Math.round(+el.value);
      const proportion = ratio && ratio[0] / ratio[1];
      if (key === 'x' || key === 'y') crop[key] = value;
      else if (key === 'w') {
        crop.w = value;
        if (proportion) crop.h = value / proportion;
      } else {
        crop.h = value;
        if (proportion) crop.w = value * proportion;
      }
      fit();
      draw();
    }

    function typedSize(key, el) {
      if (el.value === '') return;
      scale = clamp(+el.value / (key === 'w' ? crop.w : crop.h), 0.0001, 1);
      draw();
    }

    // ---- the mouse: a new part anywhere, the part moved by dragging it, resized at a handle
    const at = (e) => {
      const rect = image.getBoundingClientRect();
      if (!rect.width || !rect.height) return null;
      return {
        x: clamp(((e.clientX - rect.left) / rect.width) * fullW, 0, fullW),
        y: clamp(((e.clientY - rect.top) / rect.height) * fullH, 0, fullH),
      };
    };
    let drag = null;
    stage.addEventListener('pointerdown', (e) => {
      const point = at(e);
      if (!point) return;
      e.preventDefault();
      if (stage.setPointerCapture) stage.setPointerCapture(e.pointerId);
      const handle = e.target.dataset && e.target.dataset.handle;
      if (handle) drag = { mode: 'resize', handle, start: { ...crop } };
      // inside the part it moves, unless it fills the image and cannot: then a new part is drawn there too
      else if (e.target === box && (crop.w < fullW - 0.5 || crop.h < fullH - 0.5))
        drag = { mode: 'move', from: point, start: { ...crop } };
      else drag = { mode: 'new', anchor: point, start: { ...crop } };
      // for the arrow keys; without scrolling, which would move the image away under the pointer that just grabbed it
      box.focus({ preventScroll: true });
    });
    stage.addEventListener('pointermove', (e) => {
      if (!drag || !(e.buttons & 1)) return;
      const point = at(e);
      if (!point) return;
      if (drag.mode === 'move') {
        crop = { ...drag.start, x: drag.start.x + point.x - drag.from.x, y: drag.start.y + point.y - drag.from.y };
        fit();
      } else if (drag.mode === 'new') {
        span(drag.anchor, point);
      } else {
        resize(drag.handle, drag.start, point);
      }
      draw();
    });
    const end = () => {
      if (drag && drag.mode === 'new' && (crop.w <= MIN || crop.h <= MIN)) crop = drag.start; // a click, no part
      drag = null;
      draw();
    };
    stage.addEventListener('pointerup', end);
    stage.addEventListener('pointercancel', end);

    // span makes the part reach from the anchor to the point, in the ratio if one holds.
    function span(anchor, point) {
      let partW = Math.abs(point.x - anchor.x),
        partH = Math.abs(point.y - anchor.y);
      const right = point.x >= anchor.x,
        down = point.y >= anchor.y;
      if (ratio) {
        const proportion = ratio[0] / ratio[1];
        const room = Math.min(right ? fullW - anchor.x : anchor.x, (down ? fullH - anchor.y : anchor.y) * proportion);
        partW = Math.min(Math.max(partW, partH * proportion), room);
        partH = partW / proportion;
      }
      crop = { x: right ? anchor.x : anchor.x - partW, y: down ? anchor.y : anchor.y - partH, w: partW, h: partH };
    }

    // resize moves the edges a handle holds to the point; with a ratio a corner keeps its opposite corner, and an edge
    // keeps the middle of the part on the other axis.
    function resize(handle, start, point) {
      const left = start.x,
        top = start.y,
        right = start.x + start.w,
        bottom = start.y + start.h;
      if (!ratio) {
        const newLeft = handle.includes('w') ? clamp(point.x, 0, right - MIN) : left;
        const newRight = handle.includes('e') ? clamp(point.x, left + MIN, fullW) : right;
        const newTop = handle.includes('n') ? clamp(point.y, 0, bottom - MIN) : top;
        const newBottom = handle.includes('s') ? clamp(point.y, top + MIN, fullH) : bottom;
        crop = { x: newLeft, y: newTop, w: newRight - newLeft, h: newBottom - newTop };
        return;
      }
      const proportion = ratio[0] / ratio[1];
      if (handle.length === 2) {
        span({ x: handle.includes('w') ? right : left, y: handle.includes('n') ? bottom : top }, point);
        return;
      }
      if (handle === 'e' || handle === 'w') {
        const middle = top + start.h / 2;
        const most = Math.min(handle === 'e' ? fullW - left : right, Math.min(middle, fullH - middle) * 2 * proportion);
        const partW = clamp(handle === 'e' ? point.x - left : right - point.x, MIN, most);
        crop = {
          x: handle === 'e' ? left : right - partW,
          y: middle - partW / proportion / 2,
          w: partW,
          h: partW / proportion,
        };
      } else {
        const middle = left + start.w / 2;
        const most = Math.min(
          handle === 's' ? fullH - top : bottom,
          (Math.min(middle, fullW - middle) * 2) / proportion,
        );
        const partH = clamp(handle === 's' ? point.y - top : bottom - point.y, MIN, most);
        crop = {
          x: middle - (partH * proportion) / 2,
          y: handle === 's' ? top : bottom - partH,
          w: partH * proportion,
          h: partH,
        };
      }
    }

    // ---- the keyboard: the arrow keys move the part (with Shift in larger steps)
    const STEPS = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] };
    box.addEventListener('keydown', (e) => {
      const step = STEPS[e.key];
      if (!step) return;
      e.preventDefault();
      const by = e.shiftKey ? 0.1 : 0.01;
      crop = { ...crop, x: crop.x + step[0] * by * fullW, y: crop.y + step[1] * by * fullH };
      fit();
      draw();
    });

    // ---- saving
    async function save(close) {
      const part = rounded();
      const [width, height] = size();
      const replace = replacing();
      const target = replace ? '' : joinPath(dirOf(item.path), name.value.trim());
      if (
        replace &&
        !(await ui.confirmDialog({
          title: t('Replace “{name}”?', { name: baseName(item.path) }),
          message: t(
            'Every page that shows it shows the new image once you publish. The releases keep the old one: it can be brought back.',
          ),
          confirmLabel: t('Replace'),
        }))
      )
        return;
      notice.hidden = true;
      dlg.setActions(actions(true));
      try {
        const made = await api.editImage(site, item.path, {
          rotate: turn.rotate,
          mirror: turn.mirror,
          crop: { x: part.x, y: part.y, width: part.w, height: part.h },
          width,
          height,
          format: formatSelect.value,
          target,
          replace,
        });
        close(made);
      } catch (e) {
        dlg.setActions(actions(false));
        if (!(e instanceof api.ApiError)) throw e;
        if (e.status === 409 && e.data && e.data.exists) {
          taken.add(target);
          nameTouched = false;
          draw();
          notice.textContent = t('A file of that name is there already. The name now suggests a free one.');
        } else notice.textContent = e.message;
        notice.hidden = false;
      }
    }
    const actions = (busy) => [
      { label: t('Cancel'), onClick: (close) => close(null) },
      {
        label: busy ? t('Saving …') : replacing() ? t('Replace the original') : t('Save as a new image'),
        kind: 'primary',
        disabled: busy,
        onClick: save,
      },
    ];

    dlg = ui.modal({
      title: t('Edit “{name}”', { name: baseName(item.path) }),
      wide: true,
      persistent: true,
      content: [
        notice,
        h('div', { class: 'image-editor' }, h('div', { class: 'image-editor-view' }, stage, hint), controls),
      ],
      actions: actions(false),
    });
    dlg.el.classList.add('image-editor-dialog');
    ratioSelect.value = 'free';
    chooseRatio();
    return dlg.closed;
  }

  Object.assign(C, { editImage });
})();
