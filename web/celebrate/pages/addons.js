import {el, svg, toast, button} from '/elements.js';
import {api, visitor} from '/api.js';
import {signIn} from '/shell.js';
import {addonRow, centsOf, money, amountOk, ticketLabel} from '/addons.js';
import {sellable, loadSales} from '/tickets.js';

async function signedOut(inv) {
  const view = await api('GET', `/open/invitation/${inv.id}/support`);
  return {items: view.items.map(i => sellable({...i, pricing: i.suggested ? 'suggested' : '', description: i.about, per_person: i.perPerson})), types: [], payments: [], soldOut: new Set(), student: false};
}

function input(label, type) {
  const wrap = el('label', 'addon-who');
  const node = el('input');
  node.type = type;
  node.maxLength = 120;
  wrap.append(el('span', '', label), node);
  return {wrap, node};
}

function standing(pay) {
  return !pay ? 'Free' : pay.status === 'paid' ? 'Paid' : 'Not paid yet';
}

function ticketCard(t, d, tally, amounts, taken) {
  const card = el('div', 'tickets-addon page-ticket');
  card.append(el('span', 'tickets-addon-name', ticketLabel(t)));
  if (t.about) {
    card.append(el('span', 'tickets-addon-about', t.about));
  }
  const gone = d.soldOut.has(t.id);
  const amount = el('input', 'tickets-amount');
  amount.inputMode = 'decimal';
  amount.value = t.cents ? String(t.cents / 100) : '';
  amount.placeholder = '$0';
  if (t.suggested && !gone) {
    amounts.push(amount);
    amount.addEventListener('input', tally);
    card.append(amount);
  }
  const wanted = [];
  for (const h of d.everyHeld.filter(x => x.group === t.id)) {
    card.append(el('div', 'tickets-slot-held', `${h.name} · ${standing(h.pay)}`));
  }
  if (gone) {
    card.append(el('div', 'tickets-slot-held', 'Sold out'));
    return {node: card, picks: () => []};
  }
  const who = el('div', 'page-ticket-who');
  const household = new Set(d.people.map(p => p.id));
  const replaceable = h => Boolean(h.pay) && !h.pay.status && !h.pay.stripe_invoice && d.off.has(h.group) && household.has(h.pay.person);
  const holds = id => d.everyHeld.some(h => h.person === id && !replaceable(h));
  const guests = d.guests.filter(g => !household.has(g.id));
  for (const person of [...d.people, ...guests].filter(p => d.may(t, p.id) && !holds(p.id))) {
    const label = el('label', 'page-ticket-person');
    const box = el('input');
    box.type = 'checkbox';
    box.addEventListener('change', () => {
      if (box.checked) {
        taken.get(person.id)?.();
        taken.set(person.id, () => {
          box.checked = false;
        });
      } else {
        taken.delete(person.id);
      }
      tally();
    });
    label.append(box, el('span', '', person.name));
    who.append(label);
    wanted.push(() => (box.checked ? {person: person.id} : null));
  }
  const guest = input('Or a guest’s name', 'text');
  guest.node.addEventListener('input', tally);
  wanted.push(() => {
    const typed = guest.node.value.trim().replace(/\s+/g, ' ');
    if (!typed) {
      return null;
    }
    const known = guests.find(g => g.name.toLowerCase() === typed.toLowerCase());
    if (known) {
      return taken.has(known.id) ? null : {person: known.id};
    }
    return {name: typed, ...(t.ages === 'kids' ? {child: true} : {})};
  });
  card.append(who, guest.wrap);
  return {node: card, picks: () => wanted.map(w => w()).filter(Boolean).map(holder => {
    const cents = t.suggested ? centsOf(amount.value.trim() || 0) : t.cents;
    return {ticket: {type: t.id, ...holder, ...(t.suggested ? {amount: amount.value.trim() || '0'} : {})}, cents};
  })};
}

function paint(box, inv, refs, d) {
  box.replaceChildren();
  const ids = refs.map(r => r.id);
  const types = ids.map(id => d.types.find(t => t.id === id)).filter(Boolean);
  const items = ids.map(id => d.items.find(i => i.id === id)).filter(Boolean);
  const asksTickets = refs.some(r => r.kind === 'ticket');
  if (d.student) {
    box.append(el('p', 'hint', 'Ask a parent to get this.'));
    return;
  }
  if (visitor && asksTickets) {
    box.append(button('Sign in to get tickets', 'lock', 'button', signIn));
  }
  const amounts = [];
  const rows = [];
  const taken = new Map();
  const sum = el('strong', 'tickets-total-sum');
  const total = el('div', 'tickets-total');
  total.append(el('strong', '', 'Total'), sum);
  const name = visitor ? input('Your name', 'text') : null;
  const email = visitor ? input('Your email', 'email') : null;
  const picks = () => rows.flatMap(r => (r.picks ? r.picks() : [r.pick()])).filter(Boolean);
  const cents = () => picks().reduce((n, p) => n + p.cents * (p.quantity || 1), 0);
  const go = button('Continue to Payment', '', 'button tickets-go', async () => {
    if (amounts.some(i => !amountOk(i.value))) {
      toast('Write each amount as dollars, like 25 or 25.50.');
      return;
    }
    const chosen = picks();
    const order = {tickets: chosen.filter(p => p.ticket).map(p => p.ticket), items: chosen.filter(p => p.item).map(p => p.item)};
    go.disabled = true;
    try {
      const bought = visitor
        ? await api('POST', `/open/invitation/${inv.id}/support`, {items: order.items, name: name.node.value, email: email.node.value})
        : await api('POST', '/api/do/buy-tickets', {...order, event: inv.id});
      if (bought.pay) {
        location.href = bought.pay;
        return;
      }
      toast('You have your tickets. Check your email.');
      paint(box, inv, refs, await loadSales(inv));
    } catch (err) {
      toast(err.message);
      go.disabled = false;
    }
  });
  go.append(svg('arrow'));
  const tally = () => {
    const chosen = picks();
    sum.textContent = money(cents());
    go.querySelector('span').textContent = chosen.length && !cents() ? 'Get Tickets' : 'Continue to Payment';
    go.disabled = !chosen.length;
  };
  const list = el('div', 'tickets-addons');
  const mine = d.payments.filter(p => ids.includes(p.group));
  if (!inv.passed) {
    for (const t of types) {
      const row = ticketCard(t, d, tally, amounts, taken);
      rows.push(row);
      list.append(row.node);
    }
    for (const item of items) {
      const left = item.most ? item.most - mine.filter(p => p.group === item.id && p.person === d.me).length : 0;
      if (item.most && left < 1) {
        continue;
      }
      const row = addonRow({...item, most: left}, tally, amounts);
      rows.push(row);
      list.append(row.node);
    }
  }
  if (rows.length) {
    box.append(list);
    if (visitor) {
      box.append(name.wrap, email.wrap);
    }
    box.append(total, go);
    tally();
  }
  for (const p of mine.filter(x => !x.for)) {
    const item = (d.addons || d.items).find(i => i.id === p.group);
    if (item) {
      box.append(el('div', 'tickets-slot-held', `You gave: ${item.name} · ${money(centsOf(p.amount))} · ${standing(p)}`));
    }
  }
  const owed = mine.filter(p => !p.status && !p.stripe_invoice && !d.soldOut.has(p.group) && (types.some(t => t.id === p.group) || items.some(i => i.id === p.group)));
  if (owed.length) {
    box.append(button(`Pay ${money(owed.reduce((n, p) => n + centsOf(p.amount), 0))} owed`, '', 'button button-secondary tickets-owed', async () => {
      try {
        location.href = (await api('POST', '/api/do/checkout', {payments: owed.map(p => p.id)})).pay;
      } catch (err) {
        toast(err.message);
      }
    }));
  }
}

export function saleBox(inv, refs) {
  const box = el('div', 'tickets-panel page-addons');
  (visitor ? signedOut(inv) : loadSales(inv)).then(d => paint(box, inv, refs, d)).catch(err => toast(err.message));
  return box;
}
