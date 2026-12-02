import {el, svg} from '/elements.js';
import {lookWords} from '/themes.js';
import {replyKey, personBlock, familyBlock, missingNote} from '/questionfields.js';
import {amountOk, money} from '/addons.js';
import {visitorTickets, unpaidNotice} from '/visitortickets.js';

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
  const state = {name: '', email: '', answer: '', ticket: null, guests: [], replies: {}, sent: false, bought: 0, notes: [], pay: '', error: ''};
  const words = lookWords(look);
  const answers = [['yes', words.yes], ...(view.maybe ? [['maybe', words.maybe]] : []), ['no', words.no]];
  const asksKids = view.questions.some(q => q.asked === 'kids' || q.asked === 'adults');
  const tickets = visitorTickets(view);
  state.ticket = tickets.fresh(false);
  let tally = () => {};
  let support = tickets.support(words, () => tally());
  const coming = () => state.answer === 'yes';
  const takesGuests = () => view.guests || (coming() && tickets.types.length > 0);
  const sending = () => (view.guests || coming() ? state.guests : []);
  const holders = () => (coming() ? [{slot: '', pick: state.ticket}, ...state.guests.map((g, i) => ({slot: 'guest' + i, pick: g.ticket}))] : [])
    .map(h => ({...h, picked: tickets.picked(h.pick)})).filter(h => h.picked);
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
    const chosen = holders();
    const typed = [...chosen.map(h => h.picked.amount), ...support.amounts.map(i => i.value)];
    if (typed.some(v => !amountOk(v))) {
      state.error = 'Write each amount as dollars, like 25 or 25.50.';
      paint();
      return;
    }
    const bare = !view.guests && sending().find((g, i) => !chosen.some(h => h.slot === 'guest' + i));
    if (bare) {
      state.error = `Choose a ticket for ${bare.name.trim() || 'your guest'}.`;
      paint();
      return;
    }
    button.disabled = true;
    try {
      const res = await fetch(base + '/rsvp', {
        method: 'POST', headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({
          name: state.name, email: state.email, answer: state.answer,
          guests: sending().map(g => ({name: g.name, child: g.child})),
          replies: Object.values(state.replies),
          tickets: chosen.map(h => ({type: h.picked.type, person: h.slot, amount: h.picked.amount})),
          items: support.picks().map(p => p.item),
        }),
      });
      if (!res.ok) {
        throw new Error((await res.text()) || 'Something went wrong; try again.');
      }
      const bought = await res.json();
      if (bought.pay && !bought.notes) {
        location.href = bought.pay;
        return;
      }
      state.sent = true;
      state.bought = bought.tickets;
      state.notes = bought.notes || [];
      state.pay = bought.pay || '';
      if (!view.guests) {
        state.guests = [];
        state.replies = Object.fromEntries(Object.entries(state.replies).filter(([, r]) => !r.person.startsWith('guest')));
      }
      support = tickets.support(words, () => tally());
    } catch (err) {
      state.error = err.message;
    }
    paint();
  };

  const thanks = () => {
    const word = answers.find(a => a[0] === state.answer)[1];
    panel.append(el('h2', 'visitor-title', 'Thanks for your RSVP'),
      el('p', 'visitor-note', `${state.name.trim()}, you answered ${word}${sending().length ? ` for you and ${sending().length === 1 ? 'your guest' : `your ${sending().length} guests`}` : ''}. We've emailed ${state.email.trim()} a confirmation with a link to change it.${state.bought ? ' Your tickets are in a second email.' : ''}`));
    panel.append(...state.notes.map(note => el('p', 'visitor-note visitor-warning', note)));
    if (state.pay) {
      const pay = el('a', 'button visitor-send', 'Pay Now');
      pay.href = state.pay;
      panel.append(pay);
    }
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
    row.append(input(g.name, 'text', g.child ? 'Child’s name' : 'Guest’s name', v => {
      g.name = v;
    }));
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

  const addGuest = (text, child) => {
    const add = el('button', 'visitor-link', text);
    add.type = 'button';
    add.addEventListener('click', () => {
      state.guests.push({name: '', child, ticket: tickets.fresh(child)});
      paint();
      const fields = panel.querySelectorAll('.visitor-guest .visitor-input');
      fields[fields.length - 1].focus();
    });
    return add;
  };

  const paint = () => {
    panel.replaceChildren();
    tally = () => {};
    if (state.sent) {
      thanks();
      return;
    }
    if (view.past) {
      panel.hidden = true;
      return;
    }
    const unpaid = unpaidNotice();
    if (unpaid) {
      panel.append(unpaid);
    }
    panel.append(el('h2', 'visitor-title', words.rsvpAsk));
    panel.append(labeled('Your name', input(state.name, 'text', 'Sam Rivera', v => {
      state.name = v;
    })), labeled('Your email', input(state.email, 'email', 'sam@heliosschool.org', v => {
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
    if (coming() && tickets.types.length) {
      panel.append(tickets.row(state.ticket, false, () => tally()));
    }
    const d = details();
    const mine = personBlock(d, d.household[0], redraw);
    if (mine) {
      panel.append(mine);
    }
    if (takesGuests() && state.answer !== 'no') {
      const box = el('div', 'visitor-guests');
      box.append(el('h3', 'visitor-subtitle', 'Bringing anyone?'));
      state.guests.forEach((g, i) => {
        box.append(guestRow(g, i));
        if (coming() && tickets.fitting(g.child).length) {
          box.append(tickets.row(g.ticket, g.child, () => tally()));
        }
        const block = personBlock(d, d.household[i + 1], redraw);
        if (block) {
          box.append(block);
        }
      });
      const children = tickets.types.length ? view.guests || tickets.fitting(true).length > 0 : asksKids;
      const adds = el('div', 'visitor-add-guests');
      if (children) {
        adds.append(addGuest('+ Add Adult Guest', false), addGuest('+ Add Child Guest', true));
      } else {
        adds.append(addGuest(tickets.types.length ? '+ Add Adult Guest' : '+ Add a guest', false));
      }
      box.append(adds);
      panel.append(box);
    }
    for (const node of [familyBlock(d, redraw), missingNote(d)]) {
      if (node) {
        panel.append(node);
      }
    }
    if (support.node) {
      panel.append(support.node);
    }
    const total = el('div', 'tickets-total');
    if (tickets.selling) {
      panel.append(total);
    }
    const send = el('button', 'visitor-send', 'Send RSVP');
    send.type = 'button';
    send.disabled = !state.answer;
    send.addEventListener('click', () => submit(send));
    panel.append(send);
    const saved = el('p', 'visitor-note', 'Your RSVP is saved even if you don’t pay.');
    panel.append(saved);
    tally = () => {
      const picks = [...holders().map(h => h.picked), ...support.picks()];
      const sum = picks.reduce((n, p) => n + (p.cents || 0) * (p.quantity || 1), 0);
      total.replaceChildren(el('strong', '', 'Total'), el('strong', 'tickets-total-sum', money(sum)));
      send.textContent = sum ? 'Send RSVP and pay' : 'Send RSVP';
      saved.hidden = !sum;
    };
    tally();
    if (state.error) {
      panel.append(el('p', 'visitor-error', state.error));
    }
    panel.append(el('p', 'visitor-note', 'No account needed. We’ll email you a confirmation with a link to change your answer.'));
  };
  paint();
  return panel;
}
