import {el, svg} from '/elements.js';

const stepMax = 20;

export function agesFit(type, kid, guest) {
  return type.ages === 'adults' ? !kid : type.ages === 'kids' ? kid || guest : true;
}

export function likelyTicket(types, child) {
  return types.find(t => t.ages === (child ? 'kids' : 'adults')) || types.find(t => !t.ages);
}

export function centsOf(text) {
  const n = Number(String(text || '').replace(/[$,\s]/g, ''));
  return Number.isFinite(n) ? Math.round(n * 100) : NaN;
}

export function money(cents) {
  return '$' + (cents % 100 ? (cents / 100).toFixed(2) : String(cents / 100));
}

export function dollars(amount) {
  return money(centsOf(amount) || 0);
}

export const amountOk = value => !value.trim() || /^\$?\s*(\d{1,3}(,\d{3})+|\d+)(\.\d{1,2})?$/.test(value.trim());

export function ticketLabel(ticket) {
  if (ticket.suggested) {
    return `${ticket.name} · ${ticket.cents ? `suggested ${money(ticket.cents)}` : 'pay what you wish'}`;
  }
  return `${ticket.name} · ${ticket.cents ? money(ticket.cents) : 'free'}`;
}

function stepButton(words, label, run) {
  const b = el('button', 'button button-secondary button-small', words);
  b.type = 'button';
  b.setAttribute('aria-label', label);
  b.addEventListener('click', run);
  return b;
}

export function addonRow(item, tally, amounts) {
  const card = el('div', 'tickets-addon');
  const pick = el('label', 'tickets-addon-pick');
  const box = el('input');
  box.type = 'checkbox';
  const check = el('span', 'tickets-addon-check');
  check.append(svg('check'));
  const words = el('span', 'tickets-addon-words');
  words.append(el('span', 'tickets-addon-name', item.anyAmount || !item.cents ? item.name : `${item.name} · ${money(item.cents)}`));
  if (item.about) {
    words.append(el('span', 'tickets-addon-about', item.about));
  }
  pick.append(box, check, words);
  card.append(pick);
  if (item.anyAmount) {
    const amount = el('input', 'tickets-amount');
    amount.inputMode = 'decimal';
    amount.placeholder = '$0';
    amounts.push(amount);
    amount.addEventListener('input', () => {
      box.checked = centsOf(amount.value) > 0;
      tally();
    });
    box.addEventListener('change', () => {
      if (box.checked && !amount.value.trim()) {
        amount.value = item.cents ? String(item.cents / 100) : '';
        amount.focus();
      }
      if (!box.checked) {
        amount.value = '';
      }
      tally();
    });
    card.append(amount);
    return {node: card, pick: () => {
      const cents = centsOf(amount.value);
      return box.checked && cents > 0 ? {item: {item: item.id, amount: amount.value.trim()}, cents} : null;
    }};
  }
  const most = item.most || stepMax;
  if (most === 1) {
    box.addEventListener('change', tally);
    return {node: card, pick: () => (box.checked ? {item: {item: item.id, quantity: 1}, cents: item.cents, quantity: 1} : null)};
  }
  let n = 0;
  const count = el('strong', 'tickets-count', '0');
  const set = next => {
    n = Math.max(0, Math.min(most, next));
    count.textContent = String(n);
    box.checked = n > 0;
    tally();
  };
  box.addEventListener('change', () => set(box.checked ? Math.max(n, 1) : 0));
  const stepper = el('div', 'tickets-stepper');
  stepper.append(stepButton('−', `One fewer ${item.name}`, () => set(n - 1)), count, stepButton('+', `One more ${item.name}`, () => set(n + 1)));
  card.append(stepper);
  return {node: card, pick: () => (n ? {item: {item: item.id, quantity: n}, cents: item.cents, quantity: n} : null)};
}
