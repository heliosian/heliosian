import {el, svg} from '/elements.js';
import {addonRow, likelyTicket} from '/addons.js';

function cents(text) {
  const n = Number(String(text || '').replace(/[$,\s]/g, ''));
  return Number.isFinite(n) ? Math.round(n * 100) : NaN;
}

export const amountOk = v => !v.trim() || /^\$?\s*(\d{1,3}(,\d{3})+|\d+)(\.\d{1,2})?$/.test(v.trim());

export function money(c) {
  return '$' + (c % 100 ? (c / 100).toFixed(2) : String(c / 100));
}

function label(t) {
  const price = cents(t.price) || 0;
  if (t.suggested) {
    return `${t.name} · ${price ? `suggested ${money(price)}` : 'pay what you wish'}`;
  }
  return `${t.name} · ${price ? money(price) : 'free'}`;
}

export function visitorTickets(view) {
  const types = (view.sold || []).filter(s => s.kind === 'ticket');
  const items = (view.sold || []).filter(s => s.kind === 'item');
  const fitting = child => types.filter(t => !child || t.ages !== 'adults');
  const suggested = t => (t && t.suggested && cents(t.price) ? String(cents(t.price) / 100) : '');
  const choose = (pick, id) => {
    pick.type = id;
    pick.amount = suggested(types.find(t => t.id === id));
  };
  return {
    selling: types.length > 0 || items.length > 0,
    types,
    fitting,
    fresh: child => {
      const pick = {type: '', amount: ''};
      const likely = likelyTicket(fitting(child).filter(t => !t.soldOut), child);
      if (likely) {
        choose(pick, likely.id);
      }
      return pick;
    },
    picked: pick => {
      const t = types.find(x => x.id === pick.type);
      if (!t) {
        return null;
      }
      return {type: t.id, cents: t.suggested ? cents(pick.amount.trim() || 0) : cents(t.price) || 0, amount: t.suggested ? pick.amount.trim() || '0' : ''};
    },
    row: (pick, child, changed) => {
      const row = el('div', 'tickets-row visitor-ticket');
      const words = el('span', 'visitor-ticket-label');
      words.append(svg('ticket'), el('span', '', 'Ticket'));
      const select = el('select', 'tickets-type');
      select.setAttribute('aria-label', 'Ticket');
      for (const t of fitting(child)) {
        const option = new Option(t.soldOut ? `${label(t)} · sold out` : label(t), t.id);
        option.disabled = Boolean(t.soldOut);
        select.append(option);
      }
      select.value = pick.type;
      const amount = el('input', 'tickets-amount');
      amount.inputMode = 'decimal';
      amount.placeholder = '$0';
      amount.setAttribute('aria-label', 'Amount');
      const sync = () => {
        const t = types.find(x => x.id === pick.type);
        amount.hidden = !(t && t.suggested);
        amount.value = pick.amount;
      };
      select.addEventListener('change', () => {
        choose(pick, select.value);
        sync();
        changed();
      });
      amount.addEventListener('input', () => {
        pick.amount = amount.value;
        changed();
      });
      sync();
      row.append(words, select, amount);
      return row;
    },
    support: (words, changed) => {
      const amounts = [];
      const node = el('div', 'visitor-support');
      const list = el('div', 'tickets-addons');
      const rows = items.map(it => addonRow({id: it.id, name: it.name, cents: cents(it.price) || 0, about: it.about || '', most: Number(it.perPerson) || 0, anyAmount: it.suggested || !it.price}, changed, amounts));
      list.append(...rows.map(r => r.node));
      node.append(el('h3', 'visitor-subtitle', words.support), el('p', 'visitor-note', words.supportNote), list);
      return {node: items.length ? node : null, amounts, picks: () => rows.map(r => r.pick()).filter(Boolean)};
    },
  };
}

export function unpaidNotice() {
  const unpaid = new URLSearchParams(location.search).get('unpaid');
  if (!unpaid) {
    return null;
  }
  const box = el('div', 'tickets-unpaid');
  const pay = el('a', 'button visitor-send', 'Pay Now');
  pay.href = '/open/pay/' + encodeURIComponent(unpaid);
  box.append(el('p', 'visitor-note', 'Your order isn’t paid yet. Tickets aren’t held until paid: pay now, or later from the link in your tickets email.'), pay);
  return box;
}
