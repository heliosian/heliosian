import {queries, rowsOf} from '/rail.js';
import {api} from '/api.js';
import {el, button, toast} from '/elements.js';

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
  return {id: row.id, kind: row.kind, name: row.name, cents: centsOf(row.price) || 0, suggested: row.pricing === 'suggested', eligible: row.eligible || '', anyAmount: row.kind === 'item' && (row.pricing === 'suggested' || !row.price)};
}

async function load(inv) {
  const id = JSON.stringify(inv.id);
  const sold = `(select GROUP.id (= parent ${id}) (in kind "ticket" "item"))`;
  const a = await queries({
    sold: `(from GROUP (where (= parent ${id}) (in kind "ticket" "item") (= status "open")) (order order asc) (columns kind name price pricing eligible))`,
    people: `(from PERSON (where (or (= id @viewer) (in id (household @viewer)))) (order name_sort asc) (columns name_show))`,
    students: `(from PERSON (where (= id @viewer) (student id)) (columns name_show))`,
    me: '(from PERSON (where (= id @viewer)) (columns name_show))',
    eligible: `(from EFFECTIVE_MEMBER (where (in group (select GROUP.eligible (= parent ${id}) (= kind "ticket"))) ${household}) (columns group person))`,
    held: `(from MEMBER (where (in group ${sold}) (= member "yes") (or ${household} (= guest_of @viewer))) (include person) (columns group person guest_of))`,
    paid: `(from PAYMENT (where (in group ${sold}) (or (= person @viewer) (in person (household @viewer)))) (columns group for amount status))`,
  });
  a.me = a.me.result[0];
  const sold_ = rowsOf(a.sold, 'GROUP').map(sellable);
  const names = Object.fromEntries([...rowsOf(a.people, 'PERSON'), ...Object.values((a.held.resources || {}).PERSON || {})].map(p => [p.id, p.name_show]));
  const eligibleIn = new Set(rowsOf(a.eligible, 'EFFECTIVE_MEMBER').map(m => `${m.group}/${m.person}`));
  const payments = rowsOf(a.paid, 'PAYMENT').filter(p => p.status !== 'cancelled');
  return {
    types: sold_.filter(t => t.kind === 'ticket'),
    items: sold_.filter(t => t.kind === 'item'),
    people: rowsOf(a.people, 'PERSON').map(p => ({id: p.id, name: p.name_show})).sort((x, y) => (y.id === a.me) - (x.id === a.me)),
    student: a.students.result.length > 0,
    may: (type, person) => !type.eligible || eligibleIn.has(`${type.eligible}/${person}`),
    held: rowsOf(a.held, 'MEMBER').map(m => ({...m, name: names[m.person] || 'A guest', pay: payments.find(p => p.group === m.group && p.for === m.person)})),
    owed: payments.filter(p => !p.status),
    extras: payments.filter(p => !p.for),
  };
}

export function ticketsPanel(inv) {
  const box = el('div', 'tickets-panel');
  box.hidden = true;
  load(inv).then(d => {
    if (!d.types.length && !d.items.length) {
      return;
    }
    box.hidden = false;
    paint(box, inv, d);
  }).catch(err => console.error('tickets', err));
  return box;
}

function paint(box, inv, d) {
  box.replaceChildren(el('div', 'side-title', 'Tickets'), el('p', 'hint tickets-hint', 'Optional, and separate from your RSVP.'));
  const typeOf = id => d.types.find(t => t.id === id);
  const itemOf = id => d.items.find(t => t.id === id);
  if (d.held.length || d.extras.length) {
    const mine = el('div', 'tickets-held');
    for (const x of d.extras) {
      mine.append(el('div', 'tickets-held-row', `${(itemOf(x.group) || {name: 'Add-on'}).name} · ${money(centsOf(x.amount))} · ${x.status === 'paid' ? 'Paid' : 'Not paid yet'}`));
    }
    for (const h of d.held) {
      const t = typeOf(h.group);
      const state = !h.pay ? 'Free' : h.pay.status === 'paid' ? `${money(centsOf(h.pay.amount))} · Paid` : `${money(centsOf(h.pay.amount))} · Not paid yet`;
      mine.append(el('div', 'tickets-held-row', `${h.name} · ${t ? t.name : 'Ticket'} · ${state}`));
    }
    box.append(mine);
  }
  if (d.owed.length) {
    const due = d.owed.reduce((n, p) => n + centsOf(p.amount), 0);
    box.append(button(`Pay ${money(due)}`, 'ticket', 'button button-small', async () => {
      try {
        location.href = (await api('POST', '/api/do/checkout', {payments: d.owed.map(p => p.id)})).pay;
      } catch (err) {
        toast(err.message);
      }
    }));
  }
  if (d.student) {
    box.append(el('p', 'hint', 'Ask a parent to get tickets.'));
    return;
  }
  const rows = [];
  const total = el('div', 'tickets-total');
  const go = button('Get Tickets', 'ticket', 'button tickets-go', () => submit());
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
    total.replaceChildren(el('span', '', count ? `${count} chosen` : 'Nothing chosen yet'), el('strong', '', money(cents)));
    go.querySelector('span:last-child').textContent = cents ? 'Continue to Payment' : 'Get Tickets';
    go.disabled = !count;
  };
  const amountInput = cents => {
    const input = el('input', 'tickets-amount');
    input.inputMode = 'decimal';
    input.value = cents ? (cents / 100).toFixed(cents % 100 ? 2 : 0) : '';
    input.placeholder = '0';
    input.addEventListener('input', tally);
    return input;
  };
  const holderRow = (label, choices, holder) => {
    const row = el('div', 'tickets-row');
    const pick = el('select', 'tickets-type');
    pick.append(new Option('No ticket', ''));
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
    rows.push({
      pick: () => {
        const t = typeOf(pick.value);
        if (!t) {
          return null;
        }
        const cents = t.suggested ? centsOf(amount.value.trim() || 0) : t.cents;
        return {ticket: {type: t.id, ...holder(), ...(t.suggested ? {amount: amount.value.trim() || '0'} : {})}, cents};
      },
    });
    return row;
  };
  const heldBy = new Set(d.held.map(h => h.person));
  for (const p of d.people.filter(p => !heldBy.has(p.id))) {
    const choices = d.types.filter(t => d.may(t, p.id));
    if (choices.length) {
      box.append(holderRow(el('span', 'tickets-name', p.name), choices, () => ({person: p.id})));
    }
  }
  const open = d.types.filter(t => !t.eligible);
  const guests = el('div', 'tickets-guests');
  box.append(guests);
  if (open.length) {
    box.append(button('Add a guest', 'plus', 'link-button', () => {
      const name = el('input', 'tickets-guest');
      name.placeholder = 'Guest’s name';
      name.maxLength = 120;
      const row = holderRow(name, open, () => ({name: name.value.trim()}));
      row.querySelector('select').value = open[0].id;
      row.querySelector('select').dispatchEvent(new Event('change'));
      guests.append(row);
      name.focus();
    }));
  }
  if (d.items.length) {
    box.append(el('div', 'side-title tickets-addons', 'Add-ons'));
    for (const it of d.items) {
      const row = el('div', 'tickets-row');
      if (it.anyAmount) {
        const amount = amountInput(0);
        row.append(el('span', 'tickets-name', it.name), amount);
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
        row.append(el('span', 'tickets-name', `${it.name} · ${money(it.cents)}`), stepper);
        rows.push({pick: () => (n ? {item: {item: it.id, quantity: n}, cents: it.cents, quantity: n} : null)});
      }
      box.append(row);
    }
  }
  box.append(total, go);
  tally();
  const submit = async () => {
    if ([...box.querySelectorAll('.tickets-amount')].some(i => !i.hidden && !amountOk(i.value))) {
      toast('Write each amount as dollars, like 25 or 25.50.');
      return;
    }
    const picks = rows.map(r => r.pick()).filter(Boolean);
    const order = {event: inv.id, tickets: picks.filter(p => p.ticket).map(p => p.ticket), items: picks.filter(p => p.item).map(p => p.item)};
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
      paint(box, inv, await load(inv));
    } catch (err) {
      toast(err.message);
      go.disabled = false;
    }
  };
}
