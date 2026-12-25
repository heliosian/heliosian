import {queries, rowsOf} from '/rail.js';
import {api} from '/api.js';
import {el, svg, button, toast} from '/elements.js';
import {lookWords} from '/themes.js';
import {personQuestions, questionField, replyKey} from '/questionfields.js';
import {addonRow, agesFit, likelyTicket, centsOf, money, amountOk, ticketLabel} from '/addons.js';

const household = '(or (= person @viewer) (in person (household @viewer)))';

export function sellable(row) {
  return {id: row.id, kind: row.kind, name: row.name, cents: centsOf(row.price) || 0, suggested: row.pricing === 'suggested', ages: row.ages || '', about: row.description || '', most: Number(row.per_person) || 0, anyAmount: row.kind === 'item' && (row.pricing === 'suggested' || !row.price)};
}

export async function loadSales(inv) {
  const id = JSON.stringify(inv.id);
  const sold = `(select GROUP.id (= parent ${id}) (in kind "ticket" "item"))`;
  const a = await queries({
    sold: `(from GROUP (where (= parent ${id}) (in kind "ticket" "item")) (order order asc) (columns kind name price pricing ages description per_person status sales_closed))`,
    people: `(from PERSON (where (or (= id @viewer) (in id (household @viewer)))) (order name_sort asc) (columns name_show child))`,
    students: `(from PERSON (where (or (= id @viewer) (in id (household @viewer))) (student id)) (columns name_show))`,
    me: '(from PERSON (where (= id @viewer)) (columns name_show))',
    held: `(from MEMBER (where (in group ${sold}) (= member "yes") (or ${household} (= guest_of @viewer))) (include person) (columns group person guest_of))`,
    guests: `(from MEMBER (where (= group ${id}) (= member "yes") (= guest_of @viewer) (in person (select MEMBER.person (= group ${JSON.stringify(inv.rsvpYes)})))) (include person) (columns person))`,
    paid: `(from PAYMENT (where (in group ${sold}) (or (= person @viewer) (in person (household @viewer)))) (columns group person for amount added status stripe_invoice))`,
    declined: `(from MEMBER (where (= group ${JSON.stringify(inv.rsvpNo)}) (= member "yes")) (columns person added))`,
    event: `(from GROUP (where (= id ${id})) (columns sales_closed))`,
  });
  a.me = a.me.result[0];
  const [event] = rowsOf(a.event, 'GROUP');
  const sold_ = rowsOf(a.sold, 'GROUP').map(row => ({...sellable(row), retired: row.status !== 'open' || row.sales_closed === 'Yes'}));
  const guestPeople = Object.values((a.guests.resources || {}).PERSON || {});
  const names = Object.fromEntries([...rowsOf(a.people, 'PERSON'), ...Object.values((a.held.resources || {}).PERSON || {}), ...guestPeople].map(p => [p.id, p.name_show]));
  const students = new Set(a.students.result);
  const kids = new Set([...students, ...[...rowsOf(a.people, 'PERSON'), ...guestPeople].filter(p => p.child === 'Yes').map(p => p.id)]);
  const outside = new Set(guestPeople.filter(p => p.source === 'guest').map(p => p.id));
  const soldOut = students.has(a.me) ? [] : (await api('POST', '/api/do/sold-out-tickets', {event: inv.id})).soldOut;
  const declined = new Map(rowsOf(a.declined, 'MEMBER').map(m => [m.person, m.added]));
  const billed = rowsOf(a.paid, 'PAYMENT').filter(p => p.status !== 'cancelled');
  const dropping = billed.filter(p => tentative(p) && p.for && (declined.get(p.for) || '') >= p.added);
  const payments = billed.filter(p => !dropping.includes(p));
  const closed = event.sales_closed === 'Yes';
  const off = new Set(rowsOf(a.sold, 'GROUP').filter(row => row.sales_closed === 'Yes').map(row => row.id));
  const stopped = pay => tentative(pay) && (closed || off.has(pay.group));
  const everyHeld = rowsOf(a.held, 'MEMBER').filter(m => !dropping.some(p => p.group === m.group && p.for === m.person))
    .map(m => ({...m, name: names[m.person] || 'A guest', pay: payments.find(p => p.group === m.group && p.for === m.person)}));
  const held = everyHeld.filter(m => !stopped(m.pay));
  return {
    closed,
    types: sold_.filter(t => t.kind === 'ticket' && !t.retired),
    retired: sold_.filter(t => t.retired && held.some(h => h.group === t.id)),
    items: sold_.filter(t => t.kind === 'item' && !t.retired),
    addons: sold_.filter(t => t.kind === 'item'),
    people: rowsOf(a.people, 'PERSON').map(p => ({id: p.id, name: p.name_show})).sort((x, y) => (y.id === a.me) - (x.id === a.me)),
    student: students.has(a.me),
    guests: rowsOf(a.guests, 'MEMBER').map(m => ({id: m.person, name: names[m.person] || 'A guest'})),
    soldOut: new Set(soldOut),
    may: (type, person) => agesFit(type, kids.has(person), outside.has(person)),
    child: person => kids.has(person),
    held,
    ticketed: new Set(rowsOf(a.held, 'MEMBER').map(m => m.person)),
    owed: payments.filter(p => !p.status && !stopped(p)),
    extras: payments.filter(p => !p.for && !stopped(p)),
    me: a.me,
    payments,
    everyHeld,
    off,
  };
}

export function ticketsPanel(inv, details, changed = () => {}, sales = loadSales(inv)) {
  const box = el('div', 'tickets-panel');
  box.hidden = true;
  const slots = new Map();
  sales.then(d => {
    if (!takesGuests(inv) && !d.guests.length && (d.closed ? !d.types.length && !d.held.length && !d.extras.length && !d.owed.length : !d.types.length && !d.items.length && !d.retired.length && !d.extras.length && !d.owed.length)) {
      return;
    }
    box.hidden = false;
    paint(box, inv, d, slots, details, changed);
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

function takesGuests(inv) {
  return inv.bringsGuests && inv.status === 'open' && !inv.passed && Boolean(inv.rsvpYes);
}

export function standing(pay) {
  return !pay ? 'Free' : pay.status === 'paid' ? 'Paid' : 'Not paid yet';
}

export function tentative(pay) {
  return Boolean(pay) && !pay.status && !pay.stripe_invoice;
}

function payable(d) {
  return d.owed.filter(p => !(tentative(p) && p.for && d.soldOut.has(p.group)));
}

export function owedButton(owed, icon) {
  const due = owed.reduce((n, p) => n + centsOf(p.amount), 0);
  return button(`Pay ${money(due)} owed`, icon, 'button button-secondary tickets-owed', async () => {
    try {
      location.href = (await api('POST', '/api/do/checkout', {payments: owed.map(p => p.id)})).pay;
    } catch (err) {
      toast(err.message);
    }
  });
}

function paint(box, inv, loaded, slots, details, changed) {
  let d = loaded;
  box.replaceChildren();
  const words = lookWords(inv.look);
  const typeOf = id => d.types.find(t => t.id === id);
  const heldType = id => typeOf(id) || d.retired.find(t => t.id === id);
  const itemOf = id => d.addons.find(t => t.id === id);
  const gave = () => d.extras.map(x => el('div', 'tickets-slot-held', `You gave: ${(itemOf(x.group) || {name: 'Add-on'}).name} · ${money(centsOf(x.amount))} · ${standing(x)}`));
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
  const owed = el('div', 'tickets-owed-slot');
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
    const due = payable(d);
    const all = count + due.length;
    const sum = cents + due.reduce((n, p) => n + centsOf(p.amount), 0);
    const label = el('span', 'tickets-total-label');
    label.append(el('strong', '', 'Total'), el('span', '', ` (${all} ${all === 1 ? 'item' : 'items'})`));
    total.replaceChildren(label, el('strong', 'tickets-total-sum', money(sum)));
    go.querySelector('span').textContent = count && sum ? 'Continue to Payment' : 'Get Tickets';
    go.disabled = !count;
    owed.replaceChildren(...(due.length && !count ? [owedButton(due, 'ticket')] : []));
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
  const ticketLabelOf = () => {
    const label = el('span', 'tickets-slot-label');
    label.append(svg('ticket'), el('span', '', 'Ticket'));
    return label;
  };
  const typeSelect = choices => {
    const pick = el('select', 'tickets-type');
    pick.setAttribute('aria-label', 'Ticket');
    for (const t of choices) {
      const gone = d.soldOut.has(t.id);
      const option = new Option(gone ? `${ticketLabel(t)} · sold out` : ticketLabel(t), t.id);
      option.disabled = gone;
      pick.append(option);
    }
    return pick;
  };
  const holderRow = (choices, holder, child) => {
    const row = el('div', 'tickets-row');
    const pick = typeSelect(choices);
    const open = likelyTicket(choices.filter(t => !d.soldOut.has(t.id)), child);
    pick.value = open ? open.id : '';
    const amount = amountInput(0);
    amount.hidden = true;
    pick.addEventListener('change', () => {
      const t = typeOf(pick.value);
      amount.hidden = !(t && t.suggested);
      amount.value = t && t.suggested && t.cents ? String(t.cents / 100) : '';
      tally();
    });
    row.append(ticketLabelOf(), pick, amount);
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
  const changeable = has => tentative(has.pay) && d.people.some(p => p.id === has.pay.person);
  const unpaidRow = (has, redraw) => {
    const wrap = el('div', 'tickets-pending');
    const row = el('div', 'tickets-row');
    const current = heldType(has.group);
    const choices = [...(current.retired ? [current] : []), ...d.types.filter(t => t.id === has.group || (!d.closed && d.may(t, has.person)))];
    const pick = typeSelect(choices);
    const mine = [...pick.options].find(o => o.value === has.group);
    mine.disabled = false;
    pick.value = has.group;
    const amount = el('input', 'tickets-amount');
    amount.inputMode = 'decimal';
    amount.placeholder = '$0';
    amount.value = has.pay.amount.replace(/[$\s]/g, '');
    amount.hidden = !current.suggested;
    amount.disabled = d.closed || current.retired;
    let unsaved = false;
    const change = async () => {
      unsaved = false;
      const t = typeOf(pick.value);
      const value = t && t.suggested ? amount.value.trim() || '0' : '';
      if (!amountOk(value)) {
        toast('Write each amount as dollars, like 25 or 25.50.');
        redraw();
        return;
      }
      if (t && !(t.suggested ? centsOf(value) : t.cents) && !confirm('A free ticket can’t be changed here once you take it. Take it?')) {
        redraw();
        return;
      }
      pick.disabled = true;
      amount.disabled = true;
      try {
        await api('POST', '/api/do/change-ticket', {event: inv.id, person: has.person, type: pick.value, amount: value});
        toast('Ticket changed.');
      } catch (err) {
        toast(err.message);
      }
      try {
        d = await loadSales(inv);
      } catch (err) {
        toast(err.message);
        return;
      }
      redraw();
      changed();
    };
    pick.addEventListener('change', () => {
      const t = typeOf(pick.value);
      amount.hidden = !(t && t.suggested);
      if (t && t.suggested) {
        amount.value = t.cents ? String(t.cents / 100) : '';
        if (!t.cents) {
          unsaved = true;
          amount.disabled = false;
          amount.focus();
          return;
        }
      }
      change();
    });
    amount.addEventListener('change', change);
    const left = e => {
      if (unsaved && e.relatedTarget !== pick && e.relatedTarget !== amount) {
        change();
      }
    };
    pick.addEventListener('blur', left);
    amount.addEventListener('blur', left);
    row.append(ticketLabelOf(), pick, amount);
    wrap.append(row, el('div', 'tickets-slot-held', d.soldOut.has(has.group) ? 'Sold out · can’t be paid unless a place opens' : 'Not paid yet · not held until paid'));
    return wrap;
  };
  const ticketSlot = (node, person, name) => {
    let entry = null;
    const redraw = () => {
      if (entry) {
        rows.splice(rows.indexOf(entry), 1);
        entry = null;
      }
      node.replaceChildren();
      const has = d.held.find(h => h.person === person);
      const who = name ? [el('div', 'tickets-slot-name', name)] : [];
      if (has && changeable(has)) {
        node.append(...who, unpaidRow(has, redraw));
      } else if (has) {
        const t = heldType(has.group);
        node.append(el('div', 'tickets-slot-held', `${name ? `${name} · ` : ''}${t ? t.name : 'Ticket'} ticket · ${standing(has.pay)}`));
      } else {
        const choices = d.closed ? [] : d.types.filter(t => d.may(t, person));
        if (choices.length) {
          const row = holderRow(choices, () => ({person}), d.child(person));
          entry = row.entry;
          node.append(...who, row);
        }
      }
      tally();
    };
    redraw();
  };
  for (const [person, node] of slots) {
    if (person) {
      ticketSlot(node, person);
    }
  }
  const home = slots.get('') || box;
  const household = new Set(d.people.map(p => p.id));
  const others = new Map([
    ...d.held.filter(h => !slots.has(h.person) && (!household.has(h.person) || changeable(h))).map(h => [h.person, h.name]),
    ...d.guests.filter(g => !slots.has(g.id) && !household.has(g.id) && !d.closed && d.types.some(t => d.may(t, g.id))).map(g => [g.id, g.name]),
  ]);
  for (const [person, name] of others) {
    const node = el('div', 'tickets-guest-line');
    home.append(node);
    ticketSlot(node, person, name);
  }
  const given = answers => Object.entries(answers).filter(([, v]) => v).map(([question, value]) => ({question, value}));
  const guestCard = child => {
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
    line.append(face, name, remove);
    card.append(line);
    const answers = {};
    let block = null;
    const asked = details ? personQuestions(details, {kid: child, going: true}) : [];
    if (asked.length) {
      block = el('div', 'question-block');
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
    }
    return {card, line, name, answers, block, remove};
  };
  const addButtons = add => {
    adds.append(button('Add Adult Guest', 'plus', 'button button-secondary tickets-add-guest', add(false)));
    if (takesGuests(inv) || d.types.some(t => agesFit(t, true, true))) {
      adds.append(button('Add Child Guest', 'plus', 'button button-secondary tickets-add-guest', add(true)));
    }
    home.append(adds);
  };
  const guests = el('div', 'tickets-guests');
  const adds = el('div', 'tickets-add-guests');
  const addGuest = child => () => {
    const choices = d.types.filter(t => agesFit(t, child, true));
    const {card, line, name, answers, block, remove} = guestCard(child);
    let row = null;
    remove.addEventListener('click', () => {
      row.entry.pick = () => null;
      card.remove();
      tally();
    });
    row = holderRow(choices, () => ({
      name: name.value.trim(), ...(child ? {child: true} : {}),
      answers: given(answers),
    }), child);
    const ticket = el('div', 'reply-ticket-line');
    const mark = el('span', 'reply-sent-said is-yes');
    mark.append(svg('check'));
    const slot = el('div', 'tickets-slot');
    slot.append(row);
    ticket.append(mark, slot);
    line.after(ticket);
    if (block) {
      card.append(block);
    }
    row.entry.unpicked = () => card.isConnected && !row.entry.pick();
    row.entry.who = () => name.value.trim() || 'your guest';
    guests.append(card);
    name.focus();
  };
  if (d.closed || !d.types.length) {
    const free = el('div', 'tickets-free-guests');
    const listed = () => free.replaceChildren(...d.guests.filter(g => !household.has(g.id) && !d.ticketed.has(g.id)).map(g => freeGuest(g, listed)));
    const freeGuest = (g, redraw) => {
      const line = el('div', 'reply-locked-line');
      const mark = el('span', 'reply-sent-said is-yes');
      mark.append(svg('check'));
      const remove = el('button', 'icon-button tickets-guest-remove');
      remove.type = 'button';
      remove.setAttribute('aria-label', `Remove ${g.name}`);
      remove.append(svg('close'));
      remove.addEventListener('click', async () => {
        if (!confirm(`Take ${g.name} off your RSVP?`)) {
          return;
        }
        try {
          await api('POST', '/api/do/remove-guest', {group: inv.id, person: g.id});
          d = await loadSales(inv);
        } catch (err) {
          toast(err.message);
          return;
        }
        redraw();
        changed();
      });
      line.append(el('div', 'avatar reply-sent-avatar', g.name[0].toUpperCase()), el('span', 'reply-name', g.name), mark, remove);
      return line;
    };
    listed();
    home.append(free, guests);
    const addFree = child => () => {
      const {card, name, answers, block, remove} = guestCard(child);
      remove.addEventListener('click', () => card.remove());
      const save = button('Add to RSVP', 'check', 'button tickets-guest-save', async () => {
        if (!name.value.trim()) {
          toast('Write your guest’s name.');
          return;
        }
        save.disabled = true;
        try {
          await api('POST', '/api/do/add-rsvp-guest', {event: inv.id, name: name.value.trim(), child, answers: given(answers)});
          card.remove();
          d = await loadSales(inv);
        } catch (err) {
          save.disabled = false;
          toast(err.message);
          return;
        }
        listed();
        changed();
      });
      if (block) {
        card.append(block);
      }
      card.append(save);
      guests.append(card);
      name.focus();
    };
    if (d.types.length || takesGuests(inv)) {
      addButtons(addFree);
    }
  } else {
    home.append(guests);
    addButtons(addGuest);
  }
  if (d.closed || (!d.types.length && !d.items.length)) {
    box.append(...gave());
    tally();
    box.append(owed);
    box.hidden = !d.extras.length && !d.owed.length;
    return;
  }
  if (d.items.length) {
    const support = el('section', 'tickets-support');
    const head = el('div', 'tickets-support-head');
    const mark = el('span', 'tickets-support-mark');
    mark.append(svg('heart'));
    const titles = el('div');
    titles.append(el('div', 'tickets-support-title', words.support), el('div', 'tickets-support-note', words.supportNote));
    head.append(mark, titles);
    support.append(head);
    const list = el('div', 'tickets-addons');
    for (const it of d.items) {
      const left = it.most ? it.most - d.extras.filter(x => x.group === it.id && x.person === d.me).length : 0;
      if (it.most && left < 1) {
        continue;
      }
      const row = addonRow({...it, most: left}, tally, amounts);
      list.append(row.node);
      rows.push(row);
    }
    support.append(list, ...gave());
    box.append(support);
  } else {
    box.append(...gave());
  }
  box.append(owed);
  box.append(total, go);
  tally();
  const submit = async () => {
    if (amounts.some(i => i.isConnected && !i.hidden && !amountOk(i.value))) {
      toast('Write each amount as dollars, like 25 or 25.50.');
      return;
    }
    const bare = rows.find(r => r.unpicked && r.unpicked());
    if (bare) {
      toast(`Choose a ticket for ${bare.who()}.`);
      return;
    }
    const picks = rows.map(r => r.pick()).filter(Boolean);
    const order = {event: inv.id, tickets: picks.filter(p => p.ticket).map(p => p.ticket), items: picks.filter(p => p.item).map(p => p.item), owed: payable(d).map(p => p.id)};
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
      paint(box, inv, await loadSales(inv), slots, details, changed);
      changed();
    } catch (err) {
      toast(err.message);
      go.disabled = false;
    }
  };
}
