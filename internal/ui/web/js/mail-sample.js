// How an e-mail to the subscribers of an overview looks (see subscriptions_api.go and newsletter_api.go): the e-mail as
// HTML, in a frame without scripts, and as text, with its subject; a test of it goes to the address of the account.
(function () {
  'use strict';
  const C = window.Camus;
  const { api, clear, h, icon, put, t, tn, ui } = C;

  // C.issueWait(): how long an article of a newsletter waits once live before it goes out, in words ("15 minutes").
  C.issueWait = function issueWait() {
    const minutes = ((C.state.me && C.state.me.newsletters) || {}).delay_minutes || 0;
    return tn(minutes, '{n} minute', '{n} minutes');
  };

  // C.mailingsBanner(mailings, onChange, ask): the articles a publish or an approval sends whole to the subscribers of
  // a newsletter once live (the mailings of a dry run or of a request, see newsletter_api.go), which whoever makes them
  // go live says yes to: el the banner (null without any), agreed() whether they did; onChange follows the yes. ask
  // false: whoever only submits a request, who says nothing yet (the one who approves it says yes).
  C.mailingsBanner = function mailingsBanner(sent, onChange, ask = true) {
    const mailings = sent || [];
    const yes = h('input', { type: 'checkbox', 'data-act': 'confirm-mailings', onchange: onChange });
    const el = mailings.length
      ? h(
          'div',
          { class: 'banner warn', 'data-info': 'mailings' },
          mailings.map((mailing) =>
            h(
              'p',
              {},
              icon('mail'),
              ' ',
              tn(
                mailing.subscribers,
                'Sends “{title}” as an e-mail to the subscriber of “{list}”, {wait} after it went live.',
                'Sends “{title}” as an e-mail to the {n} subscribers of “{list}”, {wait} after it went live.',
                { title: mailing.title, list: mailing.list_title, wait: C.issueWait() },
              ),
            ),
          ),
          h(
            'p',
            { class: 'muted small' },
            t('Taken offline before then, it goes to nobody; what is changed after it went is not sent again.'),
          ),
          ask
            ? h('label', { class: 'check' }, yes, ' ', tn(mailings.length, 'Yes, send it', 'Yes, send them'))
            : h('p', { class: 'muted small' }, t('Whoever approves the request confirms the e-mails.')),
        )
      : null;
    return { el, agreed: () => !ask || !mailings.length || yes.checked };
  };

  // C.mailSample({ title, intro, load, frame, send }): the dialog; load gives the e-mail ({subject, text, html}), frame
  // is the address of its HTML as a page of its own (a frame written here, srcdoc, would have the policy of the UI,
  // which refuses the styles of the e-mail and the images of the site), send sends the test and gives where it went
  // ({to}).
  C.mailSample = async function mailSample({ title, intro, load, frame: address, send }) {
    const body = h('div', { class: 'mail-sample' }, h('p', { class: 'muted' }, t('Loading …')));
    const close = { label: t('Close'), onClick: (done) => done() };
    const dlg = ui.modal({
      title,
      wide: true,
      content: [h('p', { class: 'muted small' }, intro), body],
      actions: [close],
    });
    let sample;
    try {
      sample = await load();
    } catch (e) {
      if (!(e instanceof api.ApiError)) throw e;
      put(clear(body), h('div', { class: 'banner warn', role: 'alert' }, e.message));
      return;
    }
    const frame = h('iframe', {
      class: 'mail-frame',
      title: t('The e-mail as HTML'),
      sandbox: '',
      src: address,
    });
    const text = h('pre', { class: 'mail-text' }, sample.text);
    const segments = [
      ['html', t('HTML')],
      ['text', t('Text')],
    ].map(([which, label]) =>
      h('button', { type: 'button', class: 'segment', 'data-show': which, onclick: () => show(which) }, label),
    );
    function show(which) {
      frame.hidden = which !== 'html';
      text.hidden = which !== 'text';
      for (const segment of segments) segment.setAttribute('aria-pressed', String(segment.dataset.show === which));
    }
    show(sample.html ? 'html' : 'text');
    put(
      clear(body),
      h('p', {}, h('span', { class: 'muted' }, t('Subject:')), ' ', h('strong', {}, sample.subject)),
      sample.html ? h('div', { class: 'segmented', role: 'group', 'aria-label': t('Show') }, segments) : null,
      frame,
      text,
    );
    dlg.setActions([
      close,
      {
        label: t('Send a test to me'),
        kind: 'primary',
        onClick: async () => {
          try {
            const answer = await send();
            ui.toast(t('A test went to {email}.', { email: answer.to }), 'success');
          } catch (e) {
            ui.reportError(e, t('Sending the test'));
          }
        },
      },
    ]);
  };
})();
