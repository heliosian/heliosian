import {el, svg} from '/elements.js';
import {replyKey, replyRows} from '/questionfields.js';

export const loadFailed = 'Something went wrong loading it. Try again in a moment.';

export function sendTo(api) {
  return async (method, path, body) => {
    const res = await fetch(api + path, {method, headers: {'Content-Type': 'application/json'}, body: JSON.stringify(body)});
    if (!res.ok) {
      throw new Error(await res.text() || 'Something went wrong');
    }
    return res.status === 204 ? null : res.json();
  };
}

export function showGone(root, words) {
  const box = el('div', 'invite-gone');
  box.append(el('h1', '', 'This invitation is not here'), el('p', '', words));
  root.replaceChildren(box);
}

export async function readView(res, root) {
  if (res.ok) {
    return res.json();
  }
  showGone(root, res.status === 404 ? 'The link may be incomplete, or the event may have been taken down. Ask whoever invited you for a fresh one.' : loadFailed);
  return null;
}

function people(view) {
  return [
    {key: view.key, name: view.name, short: 'you', answer: view.answer, kid: view.kid},
    ...view.family.map(p => ({...p, short: p.name.split(' ')[0]})),
    ...view.brought.map(p => ({...p, short: p.name.split(' ')[0], brought: true})),
  ];
}

function details(view, send) {
  const replies = {};
  for (const r of view.replies) {
    replies[replyKey(r.question, r.person, r.family)] = r;
  }
  return {
    questions: view.questions,
    replies,
    family: view.familyGroup || null,
    household: people(view).map(p => ({id: p.key, short: p.short, kid: Boolean(p.kid), going: p.answer === 'yes'})),
    save: (q, target, value) => send('POST', '/reply', {question: q.id, person: target.person || '', family: target.family || '', value}),
  };
}

function answerRow(view, words, p, status, send, load) {
  const own = p.key === view.key;
  const row = el('div', 'reply-row');
  row.append(el('span', 'reply-name', own ? `${p.name} (you)` : p.name));
  const choices = el('div', 'reply-choices');
  for (const [word, label] of [['yes', words.yes], ...(view.maybe ? [['maybe', words.maybe]] : []), ['no', words.no]]) {
    const on = p.answer === word;
    const b = el('button', `reply-choice is-${word}` + (on ? ' is-on' : ''));
    b.type = 'button';
    b.setAttribute('aria-pressed', String(on));
    if (on) {
      b.append(svg('check'));
    }
    b.append(el('span', '', label));
    b.addEventListener('click', () => {
      b.disabled = true;
      send('POST', '', {answer: on ? '' : word, key: own ? '' : p.key}).then(load).catch(err => {
        b.disabled = false;
        status.textContent = err.message;
      });
    });
    choices.append(b);
  }
  row.append(choices);
  if (p.brought) {
    const x = el('button', 'reply-remove', '×');
    x.type = 'button';
    x.title = 'Remove this guest';
    x.addEventListener('click', () => send('DELETE', '/guest', {key: p.key}).then(load).catch(err => {
      status.textContent = err.message;
    }));
    row.append(x);
  }
  return row;
}

function guestForm(view, status, send, load) {
  const box = el('div', 'bring');
  box.append(el('h3', 'bring-title', view.brought.length ? 'Bringing someone else?' : 'Bringing someone?'));
  const form = el('form', 'bring-form');
  const name = el('input');
  name.placeholder = 'Guest’s name';
  name.required = true;
  const email = el('input');
  email.type = 'email';
  email.placeholder = 'Their email (optional)';
  const child = el('label', 'bring-child');
  child.hidden = !view.questions.some(q => q.asked === 'kids' || q.asked === 'adults');
  const childBox = el('input');
  childBox.type = 'checkbox';
  child.append(childBox, el('span', '', 'Child'));
  const add = el('button', 'bring-add', 'Add guest');
  add.type = 'submit';
  form.append(name, email, child, add);
  form.addEventListener('submit', ev => {
    ev.preventDefault();
    add.disabled = true;
    send('POST', '/guest', {name: name.value.trim(), email: email.value.trim(), child: childBox.checked}).then(load).catch(err => {
      add.disabled = false;
      status.textContent = err.message;
    });
  });
  box.append(form, el('p', 'invite-panel-note', 'A guest with an email address gets an invitation of their own.'));
  return box;
}

function rsvpPanel(view, words, send, load) {
  const panel = el('section', 'invite-panel');
  const everyone = people(view);
  panel.append(el('h2', 'invite-panel-title', everyone.some(p => !p.answer) ? words.rsvpAsk : words.rsvpTitle));
  const status = el('p', 'reply-status');
  const rowOf = h => answerRow(view, words, everyone.find(p => p.key === h.id), status, send, load);
  panel.append(...replyRows(details(view, send), rowOf, load), status);
  if (view.guests) {
    panel.append(guestForm(view, status, send, load));
  }
  return panel;
}

function notesPanel(view, send, load) {
  const panel = el('section', 'invite-panel');
  panel.append(el('h2', 'invite-panel-title', 'Write the hosts'), el('p', 'invite-panel-note', 'A question or a note for the hosts. The admins can read it too; guests outside your family can’t.'));
  for (const n of view.notes) {
    const line = el('div', 'note' + (n.host ? ' is-reply' : ''));
    line.append(el('strong', '', n.host ? n.by : 'You'), el('p', '', n.text));
    panel.append(line);
  }
  const text = el('textarea', 'note-text');
  text.rows = 2;
  text.maxLength = 2000;
  text.placeholder = 'Write the hosts…';
  const status = el('p', 'reply-status');
  const go = el('button', 'bring-add', 'Send');
  go.type = 'button';
  go.addEventListener('click', () => {
    if (!text.value.trim()) {
      return;
    }
    go.disabled = true;
    send('POST', '/comment', {text: text.value.trim()}).then(load).catch(err => {
      go.disabled = false;
      status.textContent = err.message;
    });
  });
  const row = el('div', 'note-write');
  row.append(text, go);
  panel.append(row, status);
  return panel;
}

export function rsvpPanels(view, words, send, load) {
  return [...(view.past ? [] : [rsvpPanel(view, words, send, load)]), ...(view.takesNotes ? [notesPanel(view, send, load)] : [])];
}
