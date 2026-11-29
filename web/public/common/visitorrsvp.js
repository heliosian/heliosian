import {el, svg} from '/elements.js';
import {lookWords} from '/themes.js';
import {replyKey, personBlock, familyBlock, missingNote} from '/questionfields.js';

function input(value, type, placeholder, onInput) {
  const node = el('input', 'visitor-input');
  node.type = type;
  node.value = value;
  node.placeholder = placeholder;
  node.maxLength = type === 'email' ? 200 : 120;
  node.addEventListener('input', () => onInput(node.value));
  return node;
}

function labeled(label, node) {
  const wrap = el('label', 'visitor-field');
  wrap.append(el('span', '', label), node);
  return wrap;
}

export function visitorRsvp(view, base, look) {
  const panel = el('section', 'visitor-rsvp');
  const state = {name: '', email: '', answer: '', guests: [], replies: {}, sent: false, error: ''};
  const words = lookWords(look);
  const answers = [['yes', words.yes], ...(view.maybe ? [['maybe', words.maybe]] : []), ['no', words.no]];
  const asksKids = view.questions.some(q => q.asked === 'kids' || q.asked === 'adults');
  const details = () => ({
    questions: view.questions,
    replies: state.replies,
    family: view.questions.some(q => q.asked === 'household') ? {id: 'family', name: 'your family'} : null,
    household: [
      {id: '', short: 'you', kid: false, going: state.answer === 'yes'},
      ...state.guests.map((g, i) => ({id: 'guest' + i, short: g.name.trim() || 'your guest', kid: g.child, going: state.answer === 'yes'})),
    ],
    save: (q, target, value) => {
      const key = replyKey(q.id, target.person, target.family);
      state.replies[key] = {question: q.id, person: target.person || '', family: target.family || '', value};
      return Promise.resolve();
    },
  });
  const redraw = () => {
    paint();
    return Promise.resolve();
  };

  const submit = async button => {
    state.error = '';
    button.disabled = true;
    try {
      const res = await fetch(base + '/rsvp', {
        method: 'POST', headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({
          name: state.name, email: state.email, answer: state.answer,
          guests: state.guests.map(g => ({name: g.name, child: g.child})),
          replies: Object.values(state.replies),
        }),
      });
      if (!res.ok) {
        throw new Error((await res.text()) || 'Something went wrong; try again.');
      }
      state.sent = true;
    } catch (err) {
      state.error = err.message;
    }
    paint();
  };

  const thanks = () => {
    const word = answers.find(a => a[0] === state.answer)[1];
    panel.append(el('h2', 'visitor-title', 'Thanks for your RSVP'),
      el('p', 'visitor-note', `${state.name.trim()}, you answered ${word}${state.guests.length ? ` for you and ${state.guests.length === 1 ? 'your guest' : `your ${state.guests.length} guests`}` : ''}. We've emailed ${state.email.trim()} a confirmation with a link to change it.`));
    const again = el('button', 'visitor-link', 'Change my RSVP');
    again.type = 'button';
    again.addEventListener('click', () => {
      state.sent = false;
      paint();
    });
    panel.append(again);
  };

  const guestRow = (g, i) => {
    const row = el('div', 'visitor-guest');
    row.append(input(g.name, 'text', 'Guest’s name', v => {
      g.name = v;
    }));
    if (asksKids) {
      const child = el('label', 'visitor-child');
      const box = el('input');
      box.type = 'checkbox';
      box.checked = g.child;
      box.addEventListener('change', () => {
        g.child = box.checked;
        paint();
      });
      child.append(box, el('span', '', 'Child'));
      row.append(child);
    }
    const remove = el('button', 'visitor-remove', '×');
    remove.type = 'button';
    remove.title = 'Remove this guest';
    remove.addEventListener('click', () => {
      state.guests.splice(i, 1);
      state.replies = Object.fromEntries(Object.entries(state.replies).filter(([, r]) => !r.person.startsWith('guest')));
      paint();
    });
    row.append(remove);
    return row;
  };

  const paint = () => {
    panel.replaceChildren();
    if (state.sent) {
      thanks();
      return;
    }
    if (view.past) {
      panel.append(el('h2', 'visitor-title', 'This event has passed'));
      return;
    }
    panel.append(el('h2', 'visitor-title', 'Will you be there?'));
    panel.append(labeled('Your name', input(state.name, 'text', 'Sam Rivera', v => {
      state.name = v;
    })), labeled('Your email', input(state.email, 'email', 'sam@example.com', v => {
      state.email = v;
    })));
    const choices = el('div', 'visitor-choices');
    for (const [word, label] of answers) {
      const on = state.answer === word;
      const b = el('button', `visitor-choice is-${word}` + (on ? ' is-on' : ''));
      b.type = 'button';
      b.setAttribute('aria-pressed', String(on));
      if (on) {
        b.append(svg('check'));
      }
      b.append(el('span', '', label));
      b.addEventListener('click', () => {
        state.answer = word;
        paint();
      });
      choices.append(b);
    }
    panel.append(choices);
    const d = details();
    const mine = personBlock(d, d.household[0], redraw);
    if (mine) {
      panel.append(mine);
    }
    if (view.guests && state.answer !== 'no') {
      const box = el('div', 'visitor-guests');
      box.append(el('h3', 'visitor-subtitle', 'Bringing anyone?'));
      state.guests.forEach((g, i) => {
        box.append(guestRow(g, i));
        const block = personBlock(d, d.household[i + 1], redraw);
        if (block) {
          box.append(block);
        }
      });
      const add = el('button', 'visitor-link', '+ Add a guest');
      add.type = 'button';
      add.addEventListener('click', () => {
        state.guests.push({name: '', child: false});
        paint();
        const fields = panel.querySelectorAll('.visitor-guest .visitor-input');
        fields[fields.length - 1].focus();
      });
      box.append(add);
      panel.append(box);
    }
    for (const node of [familyBlock(d, redraw), missingNote(d)]) {
      if (node) {
        panel.append(node);
      }
    }
    const send = el('button', 'visitor-send', 'Send RSVP');
    send.type = 'button';
    send.disabled = !state.answer;
    send.addEventListener('click', () => submit(send));
    panel.append(send);
    if (state.error) {
      panel.append(el('p', 'visitor-error', state.error));
    }
    panel.append(el('p', 'visitor-note', 'No account needed. We’ll email you a confirmation with a link to change your answer.'));
  };
  paint();
  return panel;
}
