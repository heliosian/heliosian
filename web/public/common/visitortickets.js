import {el} from '/elements.js';

function cents(text) {
  const n = Number(String(text || '').replace(/[$,\s]/g, ''));
  return Number.isFinite(n) ? Math.round(n * 100) : NaN;
}

const amountOk = v => !v.trim() || /^\$?\s*(\d{1,3}(,\d{3})+|\d+)(\.\d{1,2})?$/.test(v.trim());

function money(c) {
  return '$' + (c % 100 ? (c / 100).toFixed(2) : String(c / 100));
}

function field(value, type, placeholder, className) {
  const node = el('input', className || 'visitor-input');
  node.type = type;
  node.value = value;
  node.placeholder = placeholder;
  node.maxLength = type === 'email' ? 200 : 120;
  return node;
}

function label(t) {
  const price = cents(t.price) || 0;
  if (t.suggested) {
    return `${t.name} · ${price ? `suggested ${money(price)}` : 'pay what you wish'}`;
  }
  return `${t.name} · ${price ? money(price) : 'free'}`;
}

export function visitorTickets(view, base) {
  const types = (view.sold || []).filter(s => s.kind === 'ticket');
  const items = (view.sold || []).filter(s => s.kind === 'item');
  const tiers = (view.sold || []).filter(s => s.kind === 'tier');
  const panel = el('section', 'visitor-rsvp visitor-tickets');
  if (view.past || (!types.length && !items.length && !tiers.length)) {
    panel.hidden = true;
    return panel;
  }
  const name = field('', 'text', 'Your name');
  const email = field('', 'email', 'Your email');
  const rows = [];
  const list = el('div', 'visitor-ticket-rows');
  const total = el('div', 'tickets-total');
  const error = el('p', 'visitor-error');
  const go = el('button', 'button visitor-send', 'Get Tickets');
  go.type = 'button';
  const tally = () => {
    let sum = 0;
    let count = 0;
    for (const r of rows) {
      const p = r.pick();
      if (p) {
        count += p.quantity || 1;
        sum += p.cents * (p.quantity || 1);
      }
    }
    total.replaceChildren(el('span', '', count ? `${count} chosen` : 'Nothing chosen yet'), el('strong', '', money(sum)));
    go.textContent = sum ? 'Continue to Payment' : 'Get Tickets';
    go.disabled = !count;
  };
  const amount = c => {
    const node = field(c ? String(c / 100) : '', 'text', '0', 'tickets-amount');
    node.inputMode = 'decimal';
    node.addEventListener('input', tally);
    return node;
  };
  const ticketRow = first => {
    const row = el('div', 'tickets-row');
    const who = field(first ? name.value : '', 'text', first ? 'Your name' : 'Guest’s name', 'tickets-guest');
    const pick = el('select', 'tickets-type');
    for (const t of types) {
      pick.append(new Option(label(t), t.id));
    }
    const price = amount(0);
    const sync = () => {
      const t = types.find(x => x.id === pick.value);
      price.hidden = !t.suggested;
      price.value = t.suggested && cents(t.price) ? String(cents(t.price) / 100) : '';
      tally();
    };
    pick.addEventListener('change', sync);
    const child = el('label', 'tickets-child');
    const childBox = el('input');
    childBox.type = 'checkbox';
    child.append(childBox, el('span', '', 'Child'));
    const none = el('span', 'tickets-none', 'No ticket here is for a child.');
    none.hidden = true;
    const fits = () => !pick.selectedOptions[0].disabled;
    childBox.addEventListener('change', () => {
      for (const option of pick.options) {
        option.disabled = childBox.checked && types.find(x => x.id === option.value).ages === 'adults';
      }
      const open = [...pick.options].find(o => !o.disabled);
      if (!fits() && open) {
        pick.value = open.value;
      }
      pick.hidden = !open;
      none.hidden = Boolean(open);
      sync();
      if (!open) {
        price.hidden = true;
      }
    });
    const remove = el('button', 'visitor-remove', '×');
    remove.type = 'button';
    remove.title = 'Remove this ticket';
    const entry = {
      who,
      pick: () => {
        if (!fits()) {
          return null;
        }
        const t = types.find(x => x.id === pick.value);
        return {ticket: {type: t.id, name: who.value.trim(), ...(childBox.checked ? {child: true} : {}), ...(t.suggested ? {amount: price.value.trim() || '0'} : {})}, cents: t.suggested ? cents(price.value.trim() || 0) : cents(t.price) || 0};
      },
    };
    remove.addEventListener('click', () => {
      rows.splice(rows.indexOf(entry), 1);
      row.remove();
      tally();
    });
    row.append(who, ...(first ? [] : [child]), pick, none, price, remove);
    rows.push(entry);
    list.append(row);
    sync();
    return entry;
  };
  name.addEventListener('input', () => {
    const first = rows.find(r => r.who);
    if (first && !first.who.dataset.touched) {
      first.who.value = name.value;
    }
  });
  const labeled = (text, node) => {
    const wrap = el('label', 'visitor-field');
    wrap.append(el('span', '', text), node);
    return wrap;
  };
  panel.append(el('h2', 'visitor-title', 'Tickets'));
  const unpaid = new URLSearchParams(location.search).get('unpaid');
  if (unpaid) {
    const box = el('div', 'tickets-unpaid');
    const pay = el('a', 'button visitor-send', 'Pay Now');
    pay.href = '/open/pay/' + encodeURIComponent(unpaid);
    box.append(el('p', 'visitor-note', 'Your tickets aren’t paid yet. They’re held for you: pay now, or later from the link in your tickets email.'), pay);
    panel.append(box);
  }
  panel.append(el('p', 'visitor-note', 'Optional, and separate from your RSVP.'), labeled('Your name', name), labeled('Your email', email));
  if (types.length) {
    const first = ticketRow(true);
    first.who.addEventListener('input', () => {
      first.who.dataset.touched = 'yes';
    });
    const more = el('button', 'visitor-link', '+ Add a ticket');
    more.type = 'button';
    more.addEventListener('click', () => ticketRow(false).who.focus());
    panel.append(el('div', 'visitor-field-label', 'Who’s coming? One name per ticket.'), list, more);
  }
  if (items.length || tiers.length) {
    panel.append(el('div', 'visitor-field-label', 'Additional Support'));
  }
  if (tiers.length) {
    const list = el('div', 'tickets-tiers');
    list.setAttribute('role', 'radiogroup');
    list.setAttribute('aria-label', 'Donation tiers');
    let chosen = '';
    const given = {};
    const tierWords = t => (t.suggested ? t.name : `${t.name} · ${money(cents(t.price))}`);
    for (const t of [null, ...tiers]) {
      const choice = el('label', 'tickets-tier');
      const radio = el('input');
      radio.type = 'radio';
      radio.name = 'visitor-tier';
      radio.checked = !t;
      const words = el('span', 'tickets-tier-words');
      words.append(el('span', 'tickets-tier-name', t ? tierWords(t) : 'No donation tier'));
      if (t && t.about) {
        words.append(el('span', 'tickets-tier-about', t.about));
      }
      if (t && t.suggested) {
        const a = amount(cents(t.price));
        a.classList.add('tickets-tier-amount');
        a.hidden = true;
        given[t.id] = a;
        words.append(a);
      }
      radio.addEventListener('change', () => {
        chosen = t ? t.id : '';
        for (const [id, a] of Object.entries(given)) {
          a.hidden = id !== chosen;
        }
        tally();
      });
      choice.append(radio, words);
      list.append(choice);
    }
    rows.push({pick: () => {
      const t = tiers.find(x => x.id === chosen);
      if (!t) {
        return null;
      }
      if (!t.suggested) {
        return {tier: t.id, cents: cents(t.price)};
      }
      const value = given[t.id].value.trim();
      const gift = cents(value || 0) || 0;
      return gift >= 50 ? {tier: t.id, tierAmount: value, cents: gift} : null;
    }});
    panel.append(list);
  }
  for (const it of items) {
    const row = el('div', 'tickets-row');
    if (it.suggested || !it.price) {
      const a = amount(0);
      row.append(el('span', 'tickets-name', it.name), a);
      rows.push({pick: () => (cents(a.value) > 0 ? {item: {item: it.id, amount: a.value.trim()}, cents: cents(a.value)} : null)});
    } else {
      const n = field('0', 'number', '0', 'tickets-amount');
      n.min = '0';
      n.max = '20';
      n.addEventListener('input', tally);
      row.append(el('span', 'tickets-name', `${it.name} · ${money(cents(it.price))} each`), n);
      rows.push({pick: () => (Number(n.value) > 0 ? {item: {item: it.id, quantity: Number(n.value)}, cents: cents(it.price), quantity: Number(n.value)} : null)});
    }
    panel.append(row);
  }
  go.addEventListener('click', async () => {
    error.textContent = '';
    if ([...panel.querySelectorAll('.tickets-amount')].some(i => !i.hidden && !amountOk(i.value))) {
      error.textContent = 'Write each amount as dollars, like 25 or 25.50.';
      return;
    }
    go.disabled = true;
    const picks = rows.map(r => r.pick()).filter(Boolean);
    try {
      const res = await fetch(base + '/tickets', {
        method: 'POST', headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({name: name.value, email: email.value, tickets: picks.filter(p => p.ticket).map(p => p.ticket), items: picks.filter(p => p.item).map(p => p.item), tier: picks.find(p => p.tier)?.tier || '', tierAmount: picks.find(p => p.tier)?.tierAmount || ''}),
      });
      if (!res.ok) {
        throw new Error((await res.text()) || 'Something went wrong; try again.');
      }
      const bought = await res.json();
      if (bought.pay) {
        location.href = bought.pay;
        return;
      }
      panel.replaceChildren(el('h2', 'visitor-title', 'You have your tickets'), el('p', 'visitor-note', `We've emailed ${email.value.trim()} the details.`));
    } catch (err) {
      error.textContent = err.message;
      go.disabled = false;
    }
  });
  panel.append(total, error, go);
  tally();
  return panel;
}
