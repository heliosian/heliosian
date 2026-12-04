import {el} from '/elements.js';
import {queries, rowsOf} from '/rail.js';
import {segmented} from '/form.js';
import {centsOf, money} from '/addons.js';

const kinds = [['donation', 'Donations'], ['ticket', 'Ticket sales'], ['party', 'Party tickets']];

export async function invitationMoney(inv) {
  const sold = `(select GROUP.id (= parent ${JSON.stringify(inv.id)}) (in kind "ticket" "item"))`;
  const a = await queries({paid: `(from PAYMENT (where (in group ${sold}) (= status "paid")) (include person for group) (columns person for group amount added))`});
  const people = a.paid.resources.PERSON || {};
  const groups = a.paid.resources.GROUP || {};
  const nameOf = id => (people[id] && people[id].name_show) || '';
  return rowsOf(a.paid, 'PAYMENT').map(p => {
    const group = groups[p.group] || {};
    return moneyEntry(p, group.kind === 'item' ? 'donation' : 'ticket', nameOf(p.person), nameOf(p.for), group.name);
  });
}

export function moneyEntry(p, kind, payer, guest, what) {
  const buyer = payer || 'Someone';
  const other = p.for && p.for !== p.person;
  return {added: p.added || '', amount: p.amount, kind, who: other ? guest || 'A guest' : buyer, what, buyer: other ? `bought by ${buyer}` : ''};
}

function totals(rows) {
  const table = el('table', 'money-totals');
  const line = (tag, ...cells) => {
    const tr = el('tr');
    tr.append(...cells.map(c => el(tag, '', c)));
    table.append(tr);
    return tr;
  };
  const sum = list => money(list.reduce((n, r) => n + (centsOf(r.amount) || 0), 0));
  line('th', '', 'Received');
  for (const [kind, words] of kinds) {
    const own = rows.filter(r => r.kind === kind);
    if (own.length) {
      line('td', words, sum(own));
    }
  }
  line('td', 'Total', sum(rows)).className = 'money-sum';
  return table;
}

function paymentRow(r) {
  const row = el('div', 'money-row');
  const words = el('div', 'money-words');
  words.append(el('div', 'money-who', r.who), el('div', 'money-what', [r.what, r.buyer, r.added.slice(0, 10)].filter(Boolean).join(' · ')));
  row.append(words, el('strong', 'money-amount', money(centsOf(r.amount) || 0)));
  return row;
}

export function moneyBody(load) {
  const body = el('div', 'money-page');
  body.append(el('p', 'hint', 'Loading payments…'));
  load().then(found => {
    const rows = found.slice().sort((x, y) => (x.added < y.added ? 1 : x.added > y.added ? -1 : 0));
    if (!rows.length) {
      body.replaceChildren(el('p', 'hint', 'No money has come in yet.'));
      return;
    }
    const list = el('div', 'money-list');
    const paint = kind => list.replaceChildren(...rows.filter(r => !kind || r.kind === kind).map(paymentRow));
    const used = kinds.filter(([kind]) => rows.some(r => r.kind === kind));
    const pick = segmented([{value: '', label: 'All'}, ...used.map(([value, label]) => ({value, label}))], '', paint);
    paint('');
    body.replaceChildren(totals(rows), pick.wrap, list);
  }).catch(err => body.replaceChildren(el('p', 'save-status error', 'Couldn’t load the payments: ' + err.message)));
  return body;
}
