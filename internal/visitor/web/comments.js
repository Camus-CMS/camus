// The comments below a page (see internal/visitor/comments.go). The block of the theme comes the same for everybody,
// with the form hidden; this script asks the live server what depends on the visitor (data-state): the stamp of the
// form, who writes (signed in, remembered in this browser, or a guest who gives a name and an address), which of the
// comments are theirs, and its texts. It proves the stamp (window.camusProof, from account.js before it in the same
// file), sends the form with fetch to the page (data-action) and shows what became of it: the comment in the list, or
// that it waits. It puts a button Reply below each comment, Delete below the visitor's own and Report below those of
// others, which opens a short form with a stamp and a proof of its own; and where the page was opened by a link of an
// e-mail (?comment-confirm=, ?comment-delete=, ?comment-stop=) the button that confirms or deletes the comment, or
// stops the e-mails of its replies: a link alone changes nothing, since mail programs open links to check them.
(function () {
  'use strict';

  const section = document.querySelector('section.comments[data-state]');
  if (!section) return;
  const form = section.querySelector('form.comment-form');
  const notice = section.querySelector('.comment-notice');
  const action = section.getAttribute('data-action');
  const page = section.getAttribute('data-comments');
  const lang = section.getAttribute('data-lang') || '';
  let texts = {};
  let state = null;
  let current = null; // the proof of the stamp of the form (see proof)

  function el(tag, attrs, children) {
    const node = document.createElement(tag);
    Object.keys(attrs || {}).forEach(function (name) {
      node.setAttribute(name, attrs[name]);
    });
    (children || []).forEach(function (child) {
      node.append(child);
    });
    return node;
  }

  // say shows a notice of the block; error marks it as one.
  function say(text, error) {
    notice.replaceChildren(el('p', { class: error ? 'comment-error' : 'comment-message' }, [text]));
  }

  function post(fields) {
    return fetch(action, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { Accept: 'application/json' },
      body: new URLSearchParams(fields),
    }).then(function (response) {
      return response.json().catch(function () {
        return { error: texts.failed || 'Failed.' };
      });
    });
  }

  // place puts a comment that just came (its HTML, as the list shows it) into the list: a reply below its comment.
  function place(reply) {
    const holder = el('div');
    holder.innerHTML = reply.html; // made by the server of escaped texts (writeComment)
    const item = holder.firstElementChild;
    if (!item) return;
    const parent = item.getAttribute('data-parent');
    let list;
    if (parent && document.getElementById('comment-' + parent)) {
      const above = document.getElementById('comment-' + parent);
      list = above.querySelector('ol.comment-replies');
      if (!list) {
        list = el('ol', { class: 'comment-replies' });
        above.append(list);
      }
    } else {
      list = section.querySelector('ol.comment-list');
      if (!list) {
        list = el('ol', { class: 'comment-list' });
        const none = section.querySelector('.comments-none');
        if (none) none.replaceWith(list);
        else section.querySelector('h2').after(list);
      }
    }
    list.append(item);
    if (state) state.mine = (state.mine || []).concat([reply.id]);
    buttons(item);
  }

  // buttons gives a comment of the list its buttons: Reply below a comment (not a reply: replies go one level deep),
  // Delete below the visitor's own, Report below those of other visitors.
  function buttons(item) {
    if (item.querySelector(':scope > .comment-buttons')) return;
    const id = item.getAttribute('data-comment');
    const row = el('p', { class: 'comment-buttons' });
    const deleted = !!item.querySelector(':scope > article .comment-deleted');
    const mine = !!state && (state.mine || []).indexOf(id) >= 0;
    if (form && !form.hidden && !item.classList.contains('comment-reply') && !deleted) {
      const reply = el('button', { type: 'button', class: 'comment-reply-button' }, [texts.reply]);
      reply.addEventListener('click', function () {
        answer(item, id);
      });
      row.append(reply);
    }
    if (mine) {
      const remove = el('button', { type: 'button', class: 'comment-delete-button' }, [texts.delete]);
      remove.addEventListener('click', function () {
        if (!window.confirm(texts['delete.ask'])) return;
        post({ do: 'delete', id: id }).then(gone);
      });
      row.append(remove);
    }
    if (state && !mine && !deleted && !item.classList.contains('comment-site')) {
      const report = el('button', { type: 'button', class: 'comment-report-button', 'aria-expanded': 'false' }, [
        texts.report,
      ]);
      report.addEventListener('click', function () {
        reportForm(item, id, report);
      });
      row.append(report);
    }
    if (row.childElementCount) item.querySelector('article').after(row);
  }

  // reportForm opens the form of a report below a comment (one at a time): why, as choices, and a few words. It asks
  // the live server for a stamp of its own and works out its proof while the visitor fills it in.
  function reportForm(item, id, opener) {
    const open = section.querySelector('form.comment-report');
    if (open) open.closeReport();
    const reasons = el('fieldset', {}, [el('legend', {}, [texts['report.why']])]);
    ['spam', 'rules', 'unlawful'].forEach(function (reason) {
      const choice = el('input', { type: 'radio', name: 'reason', value: reason, required: 'required' });
      reasons.append(el('label', {}, [choice, ' ', texts['report.' + reason]]));
    });
    const textID = 'comment-report-' + id;
    const words = el('textarea', { id: textID, name: 'text', rows: '3', maxlength: '1000' });
    const problem = el('p', { class: 'comment-problem', role: 'alert', hidden: 'hidden' });
    const send = el('button', { type: 'submit' }, [texts['report.send']]);
    const cancel = el('button', { type: 'button' }, [texts.cancel]);
    const report = el('form', { class: 'comment-form comment-report', 'aria-label': texts['report.title'] }, [
      reasons,
      el('p', { class: 'comment-field' }, [el('label', { for: textID }, [texts['report.text']]), words]),
      problem,
      el('p', { class: 'comment-actions' }, [send, ' ', cancel]),
    ]);
    let proven = null;
    let stamp = '';
    report.closeReport = function () {
      if (proven) proven.stopped = true;
      report.remove();
      opener.setAttribute('aria-expanded', 'false');
    };
    cancel.addEventListener('click', function () {
      report.closeReport();
      opener.focus();
    });
    fresh()
      .then(function (answer) {
        stamp = answer.stamp;
        proven = proof(stamp, answer.bits || 0);
      })
      .catch(function () {});
    report.addEventListener('submit', function (event) {
      event.preventDefault();
      if (send.disabled) return;
      send.disabled = true;
      (function wait() {
        const left = proven ? Math.max(proven.ready - Date.now(), 0) : 200;
        if (!proven || proven.n < 0 || left > 0) {
          setTimeout(wait, left || 200);
          return;
        }
        post({
          do: 'report',
          id: id,
          reason: report.elements.reason.value,
          text: words.value,
          form: stamp,
          pow: String(proven.n),
          website: '',
        })
          .then(function (reply) {
            if (reply.error) {
              send.disabled = false;
              problem.textContent = reply.error;
              problem.hidden = false;
              return;
            }
            const thanks = el('p', { class: 'comment-message', role: 'status', tabindex: '-1' }, [reply.message]);
            report.replaceWith(thanks);
            opener.remove();
            thanks.focus();
          })
          .catch(function () {
            send.disabled = false;
            problem.textContent = texts.failed;
            problem.hidden = false;
          });
      })();
    });
    item.querySelector(':scope > .comment-buttons').after(report);
    opener.setAttribute('aria-expanded', 'true');
    reasons.querySelector('input').focus();
  }

  // answer moves the form below a comment, to reply to it; cancel moves it back below the list.
  const home = form && form.parentNode;
  const homeNext = form && form.nextSibling;
  let cancel = null;
  function answer(item, id) {
    form.elements.parent.value = id;
    item.append(form);
    if (!cancel) {
      cancel = el('button', { type: 'button', class: 'comment-cancel' }, [texts.cancel]);
      cancel.addEventListener('click', back);
      form.querySelector('.comment-actions').append(' ', cancel);
    }
    form.elements.text.focus();
  }
  function back() {
    form.elements.parent.value = '';
    home.insertBefore(form, homeNext);
    if (cancel) cancel.remove();
    cancel = null;
  }

  // gone takes a deleted comment off the list: a comment with replies stays, without its words.
  function gone(reply) {
    if (!reply.id) {
      say(reply.error || texts.failed, true);
      return;
    }
    const item = document.getElementById('comment-' + reply.id);
    if (item && item.querySelector('ol.comment-replies li')) {
      item.querySelector('article').replaceChildren(el('p', { class: 'comment-deleted' }, [reply.message]));
      const row = item.querySelector(':scope > .comment-buttons');
      if (row) row.remove();
    } else if (item) {
      item.remove();
    }
    say(reply.message);
  }

  // guest shows the fields of a guest (name, address, remember) or hides them, and switches their inputs on or off,
  // so that the browser neither checks nor sends hidden ones; name alone keeps the field of the name.
  function guest(show, name) {
    form.querySelectorAll('.comment-guest').forEach(function (box) {
      const on = show || (name && box.contains(form.elements.name));
      box.hidden = !on;
      box.querySelectorAll('input').forEach(function (input) {
        input.disabled = !on;
      });
    });
  }

  // proof finds the proof of a stamp, in small steps so that the page stays responsive: n, once found; ready, when the
  // server takes the form (some seconds after it made the stamp, minFillTime); stopped ends the work.
  function proof(challenge, bits) {
    const found = { n: -1, ready: Date.now() + 3500, stopped: false };
    (function work(from) {
      if (found.stopped) return;
      const n = window.camusProof ? window.camusProof.solve(challenge, bits, from, 2000) : 0;
      if (n >= 0) {
        found.n = n;
        return;
      }
      setTimeout(work, 0, from + 2000);
    })(0);
    return found;
  }

  // prove finds the proof of the stamp of the form.
  function prove() {
    if (current) current.stopped = true;
    current = proof(form.elements.form.value, state.bits || 0);
  }

  // fresh asks for a new stamp: each is taken once.
  function fresh() {
    return fetch(
      section.getAttribute('data-state') + '?page=' + encodeURIComponent(page) + '&lang=' + encodeURIComponent(lang),
      { credentials: 'same-origin', cache: 'no-store' },
    ).then(function (response) {
      if (!response.ok) throw new Error(String(response.status));
      return response.json();
    });
  }

  function setUp(answer) {
    state = answer;
    texts = answer.t || {};
    section.querySelectorAll('li.comment[data-comment]').forEach(buttons);
    if (!form) return;
    if (answer.who === 'accounts' && !answer.signed_in) {
      const link = el('a', { href: answer.sign_in }, [texts.signin]);
      form.after(el('p', { class: 'comment-signin' }, [link]));
      return;
    }
    const as = form.querySelector('.comment-as');
    if (answer.signed_in) {
      guest(false, !answer.named);
      if (answer.named) {
        as.textContent = texts.as.replace('{name}', answer.name);
        as.hidden = false;
      }
    } else if (answer.remembered) {
      guest(false, false);
      as.replaceChildren(texts.as.replace('{name}', answer.remembered.name), ' ');
      const other = el('button', { type: 'button', class: 'comment-other' }, [texts.other]);
      other.addEventListener('click', function () {
        guest(true, false);
        other.remove();
        form.elements.name.focus();
      });
      as.append(other);
      as.hidden = false;
    } else {
      guest(true, false);
    }
    form.elements.form.value = answer.stamp;
    form.hidden = false;
    section.querySelectorAll('li.comment[data-comment]').forEach(function (item) {
      const row = item.querySelector(':scope > .comment-buttons');
      if (row) row.remove();
      buttons(item);
    });
    prove();
  }

  // show marks the fields the server found wrong, and says what is wrong.
  function show(reply) {
    const problem = form.querySelector('.comment-problem');
    form.querySelectorAll('[aria-invalid]').forEach(function (input) {
      input.removeAttribute('aria-invalid');
    });
    const lines = [reply.error || texts.failed];
    Object.keys(reply.problems || {}).forEach(function (name) {
      const input = form.elements[name];
      if (input) input.setAttribute('aria-invalid', 'true');
      const label = input && form.querySelector('label[for="' + input.id + '"]');
      lines.push((label ? label.textContent + ': ' : '') + reply.problems[name]);
    });
    problem.textContent = lines.join(' ');
    problem.hidden = false;
  }

  function send(button, label) {
    const wait = Math.max(current.ready - Date.now(), 0);
    if (current.n < 0 || wait > 0) {
      setTimeout(send, current.n < 0 ? 200 : wait, button, label);
      return;
    }
    form.elements.pow.value = String(current.n);
    const fields = new FormData(form);
    post(fields)
      .then(function (reply) {
        button.disabled = false;
        button.textContent = label;
        if (reply.error) {
          show(reply);
          return;
        }
        form.querySelector('.comment-problem').hidden = true;
        form.elements.text.value = '';
        if (reply.state === 'shown') place(reply);
        else say(reply.message);
        back();
      })
      .catch(function () {
        button.disabled = false;
        button.textContent = label;
        show({ error: texts.failed });
      })
      .then(function () {
        return fresh().then(function (answer) {
          form.elements.form.value = answer.stamp;
          prove();
        });
      })
      .catch(function () {});
  }

  if (form) {
    form.addEventListener('submit', function (event) {
      event.preventDefault();
      const button = form.querySelector('button[type=submit]');
      if (button.disabled) return;
      const label = button.textContent;
      button.disabled = true;
      button.textContent = texts.sending;
      send(button, label);
    });
  }

  // link offers the button of a link of an e-mail, and takes the token out of the address.
  function link() {
    const query = new URLSearchParams(window.location.search);
    const kinds = [
      ['comment-confirm', 'confirm', 'confirm.ask', 'confirm.button'],
      ['comment-delete', 'delete', 'delete.ask', 'delete.button'],
      ['comment-stop', 'stop', 'stop.ask', 'stop.button'],
    ];
    kinds.forEach(function (kind) {
      const token = query.get(kind[0]);
      if (!token) return;
      query.delete(kind[0]);
      const rest = query.toString();
      window.history.replaceState(null, '', window.location.pathname + (rest ? '?' + rest : '') + '#comments');
      const button = el('button', { type: 'button', class: 'comment-link-button' }, [texts[kind[3]]]);
      button.addEventListener('click', function () {
        button.disabled = true;
        post({ do: kind[1], token: token }).then(function (reply) {
          if (reply.error) say(reply.error, true);
          else if (reply.state === 'shown') {
            place(reply);
            say(texts.mine);
          } else if (reply.state === 'deleted') gone(reply);
          else say(reply.message);
        });
      });
      notice.replaceChildren(el('p', {}, [texts[kind[2]]]), el('p', {}, [button]));
      section.scrollIntoView();
    });
  }

  fresh()
    .then(function (answer) {
      setUp(answer);
      link();
    })
    .catch(function () {});
})();
