// Direct editing: what the small form of an image (see openValue in inline/values.js) offers to describe it with, below
// the input of its description:
//
//   - the description the image has in the media, in the language of the page, to take it over;
//   - on a page in another language the one its original gives the same image, or else the one the media have in their
//     main language, to have the AI service translate it;
//   - a suggestion of the AI service, which looks at the image.
//
// The service is offered only where the site uses it for that (site.ai; for an image of the library, what the library
// uses it for). Whatever is taken goes into the input, where the editor reads it and changes it: only "Apply" puts it
// into the draft.
(function () {
  'use strict';
  const E = window.Camus.inline;
  if (!E) return; // no editing on this page (see inline/core.js)
  const { h, icon, info, libraryInfo, libraryLanguage, siteInfo, t, toast } = E;

  const DESCRIBABLE = /\.(jpe?g|png|gif|webp|svg)$/i; // what the AI service is shown (see imageOf in admin)
  const oneLine = (text) => (typeof text === 'string' ? text.replace(/\s+/g, ' ').trim() : '');
  const valueAt = (data, path) => path.split('.').reduce((node, step) => (node == null ? node : node[step]), data);
  const encoded = (path) => path.split('/').map(encodeURIComponent).join('/');
  const uses = (site, use) => !!site && Array.isArray(site.ai) && site.ai.includes(use);

  // The metadata of the image ref ("ref:/media/…", "lib:/…"); none where they cannot be read: then nothing of them is
  // offered, and the form works without.
  async function metaOf(ref) {
    try {
      const res = await fetch(address(ref, '/meta'), { credentials: 'same-origin' });
      return (res.ok && (await res.json()).meta) || {};
    } catch {
      return {};
    }
  }
  const inLibrary = (ref) => ref.startsWith('lib:');
  const address = (ref, endpoint) =>
    '/_camus/api/sites/' +
    (inLibrary(ref) ? 'library' : encodeURIComponent(info.site)) +
    endpoint +
    encoded(ref.slice(4));

  // The texts the metadata meta of an image have in the language lang, over those in the main language of the media
  // (mediaLang), and whether the description is one in lang. An image that only decorates has nothing to say.
  function textsIn(meta, lang, mediaLang) {
    const all = meta.decorative === true ? {} : meta;
    const own = (all.translations || {})[lang] || {};
    return { ...all, ...own, isOwn: lang === mediaLang || !!oneLine(own.alt), main: oneLine(all.alt) };
  }

  // What the original of the page describes the same image with, where place says (see sourcesOf): {text, lang}, null
  // where the page is no translation, shows another image there or the original gives it no description.
  function originalText(ref, { lang, original }, place) {
    if (!original || original.lang === lang || valueAt(original.data, place.image) !== ref) return null;
    const text = oneLine(valueAt(original.data, place.description));
    return text ? { text, lang: original.lang, original: true } : null;
  }

  // What there is to describe the image ref with. page is what the server says about the page (GET models: its language
  // and its original), place where the image and its description lie in the original.
  // taken: the description of the media in the language of the page. source: a text in another language to translate,
  // {text, lang, original: whether it is that of the original}. describe: whether the AI service suggests one, and
  // context: what it is told of the image besides its name, as in the details of a file (js/view-media.js).
  async function sourcesOf(ref, page, place) {
    const [site, library, meta] = await Promise.all([siteInfo(), inLibrary(ref) ? libraryInfo() : null, metaOf(ref)]);
    const siteLang = (site.languages || [])[0];
    const mediaLang = inLibrary(ref) ? await libraryLanguage() : siteLang;
    const versions = page.translation || { lang: siteLang };
    const texts = textsIn(meta, versions.lang, mediaLang);
    let source = originalText(ref, versions, place);
    if (!source && !texts.isOwn && texts.main) source = { text: texts.main, lang: mediaLang, original: false };
    return {
      lang: versions.lang,
      taken: texts.isOwn ? oneLine(texts.alt) : '',
      source: uses(site, 'translate') ? source : null,
      describe: DESCRIBABLE.test(ref) && uses(inLibrary(ref) ? library : site, 'describe'),
      context: ['caption', 'credit']
        .filter((name) => oneLine(texts[name]))
        .map((name) => name + ': ' + oneLine(texts[name]))
        .join('; '),
    };
  }

  // The answer of the server to a request to the AI service; throws what the server says went wrong.
  async function ask(url, body, signal) {
    const res = await fetch(url, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
      signal,
    });
    const answer = await res.json().catch(() => null);
    if (!res.ok) throw new Error((answer && answer.error) || 'HTTP ' + res.status);
    return answer;
  }

  // Puts text into the input as if it had been typed: the browser can undo it, and the form takes the change.
  function typeInto(input, text) {
    input.focus();
    input.select();
    if (document.execCommand && document.execCommand('insertText', false, text)) return;
    input.value = text;
    input.dispatchEvent(new Event('input', { bubbles: true }));
  }

  // The offers below the input of a description (a control of the form, see openValue). imageOf() is the image the form
  // has now, page and place as in sourcesOf. They follow the image as another one is chosen in the form; stop, which
  // the form calls when it closes, gives up on an answer still on its way.
  function offerDescriptions({ form, description, imageOf, page, place }) {
    const { el: input, row } = description;
    const box = h('div', { class: 'camus-offers' });
    const status = h('small', { class: 'camus-note', role: 'status' });
    row.append(box, status);
    let shown = null; // the image the offers are for
    let sources = null;
    let waiting = null; // the AbortController of the answer on its way
    let written = null; // the text of the AI service in the input, as long as nobody changed it

    const stop = () => {
      if (waiting) waiting.abort();
      waiting = null;
    };
    const button = (act, name, label, onclick) =>
      h('button', { type: 'button', class: 'camus-btn', 'data-act': act, onclick }, name ? icon(name) : null, label);

    // One text with where it is from, and the button that takes it over or has it translated.
    const offer = (label, text, lang, action) =>
      h('div', { class: 'camus-offer' }, h('small', {}, label, ' ', h('q', { lang, dir: 'auto' }, text)), action);

    function draw() {
      const { taken, source, describe, lang } = sources;
      const isTaken = taken === oneLine(input.value);
      box.replaceChildren(
        ...[
          taken && !isTaken
            ? offer(
                t('In the media:'),
                taken,
                lang,
                button('take-description', null, t('Take over from the media'), () => typeInto(input, taken)),
              )
            : null,
          source
            ? offer(
                source.original ? t('In the original:') : t('In the media:'),
                source.text,
                source.lang,
                button('translate-description', 'ai', t('Translate with the AI service'), translate),
              )
            : null,
          describe ? button('describe', 'ai', t('Suggest a description'), suggest) : null,
        ].filter(Boolean),
      );
    }

    // While the AI service works (with a model on a machine of one's own that may take minutes), a button that gives up
    // stands in the place of the offers. call(signal) resolves to the text.
    async function wait(act, call) {
      const controller = new AbortController();
      waiting = controller;
      status.textContent = t('The AI service is working on it …');
      const spinner = h('span', { class: 'camus-spinner', 'aria-hidden': 'true' });
      const giveUp = h('button', { type: 'button', class: 'camus-btn', 'data-act': 'stop-waiting' }, spinner);
      giveUp.append(t('Stop waiting'));
      giveUp.addEventListener('click', () => controller.abort());
      box.replaceChildren(giveUp);
      giveUp.focus();
      let text = '';
      try {
        text = oneLine(await call(controller.signal));
      } catch (err) {
        if (!controller.signal.aborted) toast(err.message, true);
      }
      if (waiting !== controller) return; // the form closed, or has another image meanwhile with offers of its own
      waiting = null;
      status.textContent = text ? t('Written by the AI service: check it before you apply it.') : '';
      written = text;
      if (text) typeInto(input, text);
      draw();
      if (!text) (box.querySelector('[data-act="' + act + '"]') || input).focus();
    }
    const suggest = () =>
      wait('describe', async (signal) => {
        const { lang, context } = sources;
        const answer = await ask(address(shown, '/ai/describe'), { langs: [lang], context }, signal);
        return answer.descriptions[lang];
      });
    const translate = () =>
      wait('translate-description', async (signal) => {
        const { text, lang } = sources.source;
        return (await ask('/_camus/api/ai/translate', { path: info.path, text, lang }, signal)).text;
      });

    async function follow() {
      const ref = imageOf() || '';
      if (ref === shown) {
        if (!sources || waiting) return;
        if (oneLine(input.value) !== written) status.textContent = '';
        draw(); // the description of the media goes and comes with what is typed
        return;
      }
      shown = ref;
      sources = null;
      stop();
      status.textContent = '';
      box.replaceChildren();
      if (!ref) return;
      const found = await sourcesOf(ref, page, place);
      if (ref !== shown) return;
      sources = found;
      draw();
    }
    form.addEventListener('input', follow);
    follow();
    return { stop };
  }

  Object.assign(E, { offerDescriptions, typeInto });
})();
