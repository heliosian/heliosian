import {queries, rowsOf} from '/rail.js';
import {api} from '/api.js';
import {el, svg, button, toast} from '/elements.js';
import {lookWords} from '/themes.js';
import {personQuestions, questionField, replyKey} from '/questionfields.js';

const household = '(or (= person @viewer) (in person (household @viewer)))';

const amountOk = v => !v.trim() || /^\$?\s*(\d{1,3}(,\d{3})+|\d+)(\.\d{1,2})?$/.test(v.trim());

export function money(cents) {
  return '$' + (cents % 100 ? (cents / 100).toFixed(2) : String(cents / 100));
}

export function centsOf(text) {
  const n = Number(String(text || '').replace(/[$,\s]/g, ''));
  return Number.isFinite(n) ? Math.round(n * 100) : NaN;
}

export function ticketLabel(t) {
  if (t.suggested) {
    return `${t.name} · ${t.cents ? `suggested ${money(t.cents)}` : 'pay what you wish'}`;
  }
  return `${t.name} · ${t.cents ? money(t.cents) : 'free'}`;
}

export function sellable(row) {
  return {id: row.id, kind: row.kind, name: row.name, cents: centsOf(row.price) || 0, suggested: row.pricing === 'suggested', ages: row.ages || '', about: row.description || '', anyAmount: row.kind === 'item' && (row.pricing === 'suggested' || !row.price)};
}

function tierWords(t) {
  return t.suggested ? t.name : `${t.name} · ${money(t.cents)}`;
}

export function tierChoices(tiers, name, rows, tally, amounts) {
  const list = el('div', 'tickets-tiers');
  list.setAttribute('role', 'radiogroup');
  list.setAttribute('aria-label', 'Donation tiers');
  let chosen = '';
  const given = {};
  const choice = t => {
    const label = el('label', 'tickets-tier');
    const radio = el('input');
    radio.type = 'radio';
    radio.name = name;
    radio.checked = !t;
    const text = el('span', 'tickets-tier-words');
    text.append(el('span', 'tickets-tier-name', t ? tierWords(t) : 'No donation tier'));
    if (t && t.about) {
      text.append(el('span', 'tickets-tier-about', t.about));
    }
    if (t && t.suggested) {
      const input = el('input', 'tickets-amount tickets-tier-amount');
      input.inputMode = 'decimal';
      input.placeholder = '$0';
      input.value = t.cents ? String(t.cents / 100) : '';
      input.hidden = true;
      input.addEventListener('input', tally);
      given[t.id] = input;
      amounts.push(input);
      text.append(input);
    }
    radio.addEventListener('change', () => {
      chosen = t ? t.id : '';
      for (const [id, input] of Object.entries(given)) {
        input.hidden = id !== chosen;
      }
      tally();
    });
    label.append(radio, text);
    return label;
  };
  list.append(choice(null), ...tiers.map(choice));
  rows.push({pick: () => {
    const t = tiers.find(x => x.id === chosen);
    if (!t) {
      return null;
    }
    if (!t.suggested) {
      return {tier: t.id, cents: t.cents};
    }
    const amount = given[t.id].value.trim();
    const cents = centsOf(amount || 0) || 0;
    return cents >= 50 ? {tier: t.id, tierAmount: amount, cents} : null;
  }});
  return list;
}

export function agesFit(type, kid) {
  return type.ages === 'adults' ? !kid : type.ages === 'kids' ? kid : true;
}

async function load(inv) {
  const id = JSON.stringify(inv.id);
  const sold = `(select GROUP.id (= parent ${id}) (in kind "ticket" "item" "tier"))`;
  const a = await queries({
    sold: `(from GROUP (where (= parent ${id}) (in kind "ticket" "item" "tier") (= status "open")) (order order asc) (columns kind name price pricing ages description))`,
    people: `(from PERSON (where (or (= id @viewer) (in id (household @viewer)))) (order name_sort asc) (columns name_show child))`,
    students: `(from PERSON (where (or (= id @viewer) (in id (household @viewer))) (student id)) (columns name_show))`,
    me: '(from PERSON (where (= id @viewer)) (columns name_show))',
    held: `(from MEMBER (where (in group ${sold}) (= member "yes") (or ${household} (= guest_of @viewer))) (include person) (columns group person guest_of))`,
    paid: `(from PAYMENT (where (in group ${sold}) (or (= person @viewer) (in person (household @viewer)))) (columns group for amount status))`,
    event: `(from GROUP (where (= id ${id})) (columns sales_closed))`,
  });
  a.me = a.me.result[0];
  const sold_ = rowsOf(a.sold, 'GROUP').map(sellable);
  const names = Object.fromEntries([...rowsOf(a.people, 'PERSON'), ...Object.values((a.held.resources || {}).PERSON || {})].map(p => [p.id, p.name_show]));
  const students = new Set(a.students.result);
  const kids = new Set([...students, ...rowsOf(a.people, 'PERSON').filter(p => p.child === 'Yes').map(p => p.id)]);
  const payments = rowsOf(a.paid, 'PAYMENT').filter(p => p.status !== 'cancelled');
  return {
    closed: rowsOf(a.event, 'GROUP')[0].sales_closed === 'Yes',
    types: sold_.filter(t => t.kind === 'ticket'),
    items: sold_.filter(t => t.kind === 'item'),
    tiers: sold_.filter(t => t.kind === 'tier'),
    people: rowsOf(a.people, 'PERSON').map(p => ({id: p.id, name: p.name_show})).sort((x, y) => (y.id === a.me) - (x.id === a.me)),
    student: students.has(a.me),
    may: (type, person) => agesFit(type, kids.has(person)),
    held: rowsOf(a.held, 'MEMBER').map(m => ({...m, name: names[m.person] || 'A guest', pay: payments.find(p => p.group === m.group && p.for === m.person)})),
    owed: payments.filter(p => !p.status),
    extras: payments.filter(p => !p.for),
  };
}

export function ticketsPanel(inv, details) {
  const box = el('div', 'tickets-panel');
  box.hidden = true;
  const slots = new Map();
  load(inv).then(d => {
    if (!d.types.length && !d.items.length && !d.tiers.length) {
      return;
    }
    box.hidden = false;
    paint(box, inv, d, slots, details);
  }).catch(err => console.error('tickets', err));
  return {box, slot: person => {
    const node = el('div', 'tickets-slot');
    slots.set(person, node);
    return node;
  }, guests: () => {
    const node = el('div', 'tickets-guest-slot');
    slots.set('', node);
    return node;
  }};
}

function paid(pay) {
  return !pay ? 'Free' : pay.status === 'paid' ? 'Paid' : 'Not paid yet';
}

function owedButton(d) {
  const due = d.owed.reduce((n, p) => n + centsOf(p.amount), 0);
  return button(`Pay ${money(due)} owed`, 'ticket', 'button button-secondary tickets-owed', async () => {
    try {
      location.href = (await api('POST', '/api/do/checkout', {payments: d.owed.map(p => p.id)})).pay;
    } catch (err) {
      toast(err.message);
    }
  });
}

function paint(box, inv, d, slots, details) {
  box.replaceChildren();
  const words = lookWords(inv.look);
  const typeOf = id => d.types.find(t => t.id === id);
  const itemOf = id => d.items.find(t => t.id === id) || d.tiers.find(t => t.id === id);
  for (const node of slots.values()) {
    node.replaceChildren();
  }
  if (d.student) {
    return;
  }
  const rows = [];
  const amounts = [];
  const total = el('div', 'tickets-total');
  const go = button('Get Tickets', 'ticket', 'button tickets-go', () => submit());
  go.append(svg('arrow'));
  const tally = () => {
    let cents = 0;
    let count = 0;
    for (const r of rows) {
      const pick = r.pick();
      if (pick) {
        count += pick.quantity || 1;
        cents += pick.cents * (pick.quantity || 1);
      }
    }
    const label = el('span', 'tickets-total-label');
    label.append(el('strong', '', 'Total'), el('span', '', ` (${count} ${count === 1 ? 'item' : 'items'})`));
    total.replaceChildren(label, el('strong', 'tickets-total-sum', money(cents)));
    go.querySelector('span').textContent = cents ? 'Continue to Payment' : 'Get Tickets';
    go.disabled = !count;
  };
  const amountInput = cents => {
    const input = el('input', 'tickets-amount');
    input.inputMode = 'decimal';
    input.value = cents ? (cents / 100).toFixed(cents % 100 ? 2 : 0) : '';
    input.placeholder = '$0';
    input.addEventListener('input', tally);
    amounts.push(input);
    return input;
  };
  const holderRow = (label, choices, holder) => {
    const row = el('div', 'tickets-row');
    const pick = el('select', 'tickets-type');
    for (const t of choices) {
      pick.append(new Option(ticketLabel(t), t.id));
    }
    const amount = amountInput(0);
    amount.hidden = true;
    pick.addEventListener('change', () => {
      const t = typeOf(pick.value);
      amount.hidden = !(t && t.suggested);
      amount.value = t && t.suggested && t.cents ? String(t.cents / 100) : '';
      tally();
    });
    row.append(label, pick, amount);
    row.entry = {
      pick: () => {
        const t = typeOf(pick.value);
        if (!t) {
          return null;
        }
        const cents = t.suggested ? centsOf(amount.value.trim() || 0) : t.cents;
        return {ticket: {type: t.id, ...holder(), ...(t.suggested ? {amount: amount.value.trim() || '0'} : {})}, cents};
      },
    };
    rows.push(row.entry);
    pick.dispatchEvent(new Event('change'));
    return row;
  };
  for (const [person, node] of slots) {
    if (!person) {
      continue;
    }
    const has = d.held.find(h => h.person === person);
    if (has) {
      const t = typeOf(has.group);
      node.append(el('div', 'tickets-slot-held', `${t ? t.name : 'Ticket'} ticket · ${paid(has.pay)}`));
      continue;
    }
    if (d.closed) {
      continue;
    }
    const choices = d.types.filter(t => d.may(t, person));
    if (choices.length) {
      const label = el('span', 'tickets-slot-label');
      label.append(svg('ticket'), el('span', '', 'Ticket'));
      node.append(holderRow(label, choices, () => ({person})));
    }
  }
  const home = slots.get('') || box;
  const household = new Set(d.people.map(p => p.id));
  for (const h of d.held.filter(x => !household.has(x.person))) {
    const t = typeOf(h.group);
    home.append(el('div', 'tickets-slot-held', `${h.name} · ${t ? t.name : 'Ticket'} ticket · ${paid(h.pay)}`));
  }
  if (d.closed) {
    box.append(el('p', 'hint tickets-closed', 'Tickets aren’t on sale right now.'));
    for (const x of d.extras) {
      box.append(el('div', 'tickets-slot-held', `You gave: ${(itemOf(x.group) || {name: 'Add-on'}).name} · ${money(centsOf(x.amount))} · ${paid(x)}`));
    }
    if (d.owed.length) {
      box.append(owedButton(d));
    }
    return;
  }
  const guests = el('div', 'tickets-guests');
  home.append(guests);
  const addGuest = child => () => {
    const choices = d.types.filter(t => !child || t.ages !== 'adults');
    const card = el('div', 'tickets-guest-card');
    const line = el('div', 'reply-locked-line');
    const face = el('div', 'avatar reply-sent-avatar', '?');
    const name = el('input', 'tickets-guest');
    name.placeholder = child ? 'Child’s name' : 'Guest’s name';
    name.maxLength = 120;
    name.addEventListener('input', () => {
      face.textContent = (name.value.trim()[0] || '?').toUpperCase();
    });
    const remove = el('button', 'icon-button tickets-guest-remove');
    remove.type = 'button';
    remove.setAttribute('aria-label', 'Remove this guest');
    remove.append(svg('close'));
    let row = null;
    remove.addEventListener('click', () => {
      row.entry.pick = () => null;
      card.remove();
      tally();
    });
    line.append(face, name, remove);
    const answers = {};
    const label = el('span', 'tickets-slot-label');
    label.append(svg('ticket'), el('span', '', 'Ticket'));
    row = holderRow(label, choices, () => ({
      name: name.value.trim(), ...(child ? {child: true} : {}),
      answers: Object.entries(answers).filter(([, v]) => v).map(([question, value]) => ({question, value})),
    }));
    const ticket = el('div', 'reply-ticket-line');
    const mark = el('span', 'reply-sent-said is-yes');
    mark.append(svg('check'));
    const slot = el('div', 'tickets-slot');
    slot.append(row);
    ticket.append(mark, slot);
    card.append(line, ticket);
    const asked = details ? personQuestions(details, {kid: child, going: true}) : [];
    if (asked.length) {
      const block = el('div', 'question-block');
      const local = {
        questions: details.questions,
        replies: {},
        save: async (q, target, next) => {
          answers[q.id] = next;
          local.replies[replyKey(q.id, target.person, '')] = {value: next};
        },
      };
      const draw = () => block.replaceChildren(...asked.map(q => questionField(q, {person: 'new'}, local, draw)));
      draw();
      card.append(block);
    }
    guests.append(card);
    name.focus();
  };
  if (d.types.length) {
    const adds = el('div', 'tickets-add-guests');
    adds.append(button('Add Adult Guest', 'plus', 'button button-secondary tickets-add-guest', addGuest(false)));
    if (d.types.some(t => t.ages !== 'adults')) {
      adds.append(button('Add Child Guest', 'plus', 'button button-secondary tickets-add-guest', addGuest(true)));
    }
    home.append(adds);
  }
  if (d.items.length || d.tiers.length) {
    const support = el('section', 'tickets-support');
    const head = el('div', 'tickets-support-head');
    const mark = el('span', 'tickets-support-mark');
    mark.append(svg('heart'));
    const titles = el('div');
    titles.append(el('div', 'tickets-support-title', words.support), el('div', 'tickets-support-note', words.supportNote));
    head.append(mark, titles);
    support.append(head);
    if (d.tiers.length) {
      support.append(tierChoices(d.tiers, 'tickets-tier', rows, tally, amounts));
    }
    for (const it of d.items) {
      const row = el('div', 'tickets-item');
      const icon = el('span', 'tickets-item-mark');
      icon.append(svg(it.anyAmount ? 'heart' : 'ticket'));
      if (it.anyAmount) {
        const amount = amountInput(0);
        row.append(icon, el('span', 'tickets-item-name', it.name), amount);
        rows.push({pick: () => (centsOf(amount.value) > 0 ? {item: {item: it.id, amount: amount.value.trim()}, cents: centsOf(amount.value)} : null)});
      } else {
        let n = 0;
        const count = el('strong', 'tickets-count', '0');
        const step = delta => () => {
          n = Math.max(0, Math.min(20, n + delta));
          count.textContent = String(n);
          tally();
        };
        const stepper = el('div', 'tickets-stepper');
        stepper.append(button('−', null, 'button button-secondary button-small', step(-1)), count, button('+', null, 'button button-secondary button-small', step(1)));
        row.append(icon, el('span', 'tickets-item-name', `${it.name} · ${money(it.cents)}`), stepper);
        rows.push({pick: () => (n ? {item: {item: it.id, quantity: n}, cents: it.cents, quantity: n} : null)});
      }
      support.append(row);
    }
    for (const x of d.extras) {
      support.append(el('div', 'tickets-slot-held', `You gave: ${(itemOf(x.group) || {name: 'Add-on'}).name} · ${money(centsOf(x.amount))} · ${paid(x)}`));
    }
    box.append(support);
  }
  if (d.owed.length) {
    box.append(owedButton(d));
  }
  box.append(total, go);
  tally();
  const submit = async () => {
    if (amounts.some(i => i.isConnected && !i.hidden && !amountOk(i.value))) {
      toast('Write each amount as dollars, like 25 or 25.50.');
      return;
    }
    const picks = rows.map(r => r.pick()).filter(Boolean);
    const tier = picks.find(p => p.tier);
    const order = {event: inv.id, tickets: picks.filter(p => p.ticket).map(p => p.ticket), items: picks.filter(p => p.item).map(p => p.item), tier: tier ? tier.tier : '', tierAmount: tier ? tier.tierAmount || '' : ''};
    if (order.tickets.some(t => 'name' in t && !t.name)) {
      toast('Give each guest a name.');
      return;
    }
    go.disabled = true;
    try {
      const bought = await api('POST', '/api/do/buy-tickets', order);
      if (bought.pay) {
        location.href = bought.pay;
        return;
      }
      toast('You have your tickets. Check your email.');
      paint(box, inv, await load(inv), slots, details);
    } catch (err) {
      toast(err.message);
      go.disabled = false;
    }
  };
}
