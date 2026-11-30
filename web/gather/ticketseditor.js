import {el, button, toast} from '/elements.js';
import {queries, rowsOf, write} from '/rail.js';
import {sheetStamp} from '/stamp.js';
import {keyBetween} from '/order.js';
import {me} from './state.js';

const holders = [['', 'Anyone'], ['adults', 'Adults'], ['students', 'Students'], ['staff', 'Staff']];

function input(value, placeholder, className) {
  const node = el('input', className);
  node.value = value || '';
  node.placeholder = placeholder;
  return node;
}

function check(words, on) {
  const label = el('label', 'tickets-editor-check');
  const box = el('input');
  box.type = 'checkbox';
  box.checked = on;
  label.append(box, el('span', '', words));
  return {label, box};
}

function whoPicker(roles, value) {
  const who = el('select', 'tickets-type');
  for (const [slug, words] of holders) {
    if (!slug || roles[slug]) {
      who.append(new Option(`Who may hold one: ${words}`, slug ? roles[slug] : ''));
    }
  }
  who.value = value || '';
  return who;
}

function amount(text) {
  return String(text || '').replace(/[$,\s]/g, '');
}

export function ticketsEditor(inv) {
  const wrap = el('div', 'tickets-editor');
  let roles = {};
  const load = async () => {
    const id = JSON.stringify(inv.id);
    const sold = `(select GROUP.id (= parent ${id}) (in kind "ticket" "item"))`;
    const a = await queries({
      sold: `(from GROUP (where (= parent ${id}) (in kind "ticket" "item")) (order order asc) (columns kind name price pricing eligible capacity order status))`,
      roles: '(from GROUP (where (in slug "adults" "students" "staff")) (columns slug))',
      holders: `(from MEMBER (where (in group ${sold}) (= member "yes")) (include person) (columns group person))`,
      paid: `(from PAYMENT (where (in group ${sold})) (columns group for amount status))`,
    });
    roles = Object.fromEntries(rowsOf(a.roles, 'GROUP').map(g => [g.slug, g.id]));
    const names = Object.fromEntries(Object.values((a.holders.resources || {}).PERSON || {}).map(p => [p.id, p.name_show || 'A guest']));
    const payments = rowsOf(a.paid, 'PAYMENT').filter(p => p.status !== 'cancelled');
    const held = rowsOf(a.holders, 'MEMBER').map(m => ({...m, name: names[m.person] || 'A guest', pay: payments.find(p => p.group === m.group && p.for === m.person)}));
    paint(rowsOf(a.sold, 'GROUP'), held, payments);
  };
  const save = async (edits, words) => {
    try {
      await write(edits);
      if (words) {
        toast(words);
      }
      return true;
    } catch (err) {
      toast(err.message);
      await load();
      return false;
    }
  };
  const fields = (g, onChange) => {
    const name = input(g.name, g.kind === 'ticket' ? 'Adult' : 'Donation', 'tickets-editor-name');
    const price = input(g.price, g.kind === 'ticket' ? 'Free' : 'Any amount', 'tickets-amount');
    price.inputMode = 'decimal';
    const suggested = check('Buyers choose what to pay', g.pricing === 'suggested');
    const line = el('div', 'tickets-editor-line');
    line.append(name, el('span', 'tickets-editor-dollar', '$'), price);
    const parts = [line, suggested.label];
    const read = () => ({name: name.value.trim(), price: amount(price.value), pricing: suggested.box.checked ? 'suggested' : ''});
    let who = null;
    let cap = null;
    if (g.kind === 'ticket') {
      who = whoPicker(roles, g.eligible);
      cap = input(g.capacity, 'No limit', 'tickets-amount');
      cap.inputMode = 'numeric';
      const limit = el('label', 'tickets-editor-check');
      limit.append(el('span', '', 'How many'), cap);
      parts.push(who, limit);
    }
    const all = () => ({...read(), ...(who ? {eligible: who.value, capacity: cap.value.trim()} : {})});
    if (onChange) {
      name.addEventListener('change', () => onChange({name: name.value.trim()}));
      price.addEventListener('change', () => onChange({price: amount(price.value)}));
      suggested.box.addEventListener('change', () => onChange({pricing: suggested.box.checked ? 'suggested' : ''}));
      if (who) {
        who.addEventListener('change', () => onChange({eligible: who.value}));
        cap.addEventListener('change', () => onChange({capacity: cap.value.trim()}));
      }
    }
    return {parts, all, name};
  };
  const holderList = (held, g) => {
    const mine = held.filter(h => h.group === g.id);
    const list = el('div', 'tickets-editor-holders');
    list.append(el('div', 'tickets-editor-holders-title', mine.length ? `${mine.length} held` : 'None held yet'));
    for (const h of mine) {
      const state = !h.pay ? 'free' : `$${h.pay.amount} · ${h.pay.status === 'paid' ? 'paid' : 'not paid yet'}`;
      list.append(el('div', 'tickets-editor-holder', `${h.name} · ${state}`));
    }
    return list;
  };
  const itemSales = (payments, g) => {
    const mine = payments.filter(p => p.group === g.id);
    if (!mine.length) {
      return el('div', 'tickets-editor-holders-title', 'None sold yet');
    }
    const paid = mine.filter(p => p.status === 'paid').reduce((n, p) => n + Number(p.amount || 0), 0);
    const all = mine.reduce((n, p) => n + Number(p.amount || 0), 0);
    return el('div', 'tickets-editor-holders-title', `${mine.length} sold · $${all} · $${paid} paid`);
  };
  const row = (g, held, payments) => {
    const r = el('div', 'tickets-editor-row');
    const f = fields(g, cells => save([{set: g.id, cells}]));
    r.append(...f.parts, g.kind === 'ticket' ? holderList(held, g) : itemSales(payments, g));
    r.append(button('Remove', 'trash', 'link-button', async () => {
      if (await save([{delete: g.id}], `${g.name || 'It'} is removed.`)) {
        await load();
      }
    }));
    return r;
  };
  const adder = (kind, words, last) => {
    const holder = el('div');
    const open = button(words, 'plus', 'button button-secondary button-small', () => {
      const f = fields({kind});
      const form = el('div', 'tickets-editor-row tickets-editor-new');
      const add = button('Add', 'plus', 'button button-small', async () => {
        const cells = f.all();
        if (!cells.name) {
          toast('Give it a name.');
          return;
        }
        add.disabled = true;
        const row = {kind, parent: inv.id, status: 'open', order: keyBetween(last || null, null), added_by: me().id, added: sheetStamp()};
        for (const [k, v] of Object.entries(cells)) {
          if (v) {
            row[k] = v;
          }
        }
        if (await save([{insert: 'GROUP', row}])) {
          await load();
          return;
        }
        add.disabled = false;
      });
      const cancel = button('Cancel', null, 'link-button', () => holder.replaceChildren(open));
      const actions = el('div', 'tickets-editor-line');
      actions.append(add, cancel);
      form.append(...f.parts, actions);
      holder.replaceChildren(form);
      f.name.focus();
    });
    holder.append(open);
    return holder;
  };
  const paint = (sold, held, payments) => {
    wrap.replaceChildren(el('p', 'hint', 'Sell tickets and add-ons beside the RSVP. Guests pick a ticket for each person coming and pay by card; buying stays optional. Changes save as you make them.'));
    const live = sold.filter(g => g.status !== 'closed');
    const last = live.length ? live[live.length - 1].order : '';
    for (const [kind, title, words] of [['ticket', 'Tickets', 'Add a ticket type'], ['item', 'Add-ons', 'Add an add-on']]) {
      wrap.append(el('h3', 'tickets-editor-title', title));
      for (const g of live.filter(x => x.kind === kind)) {
        wrap.append(row(g, held, payments));
      }
      wrap.append(adder(kind, words, last));
    }
  };
  load().catch(err => wrap.replaceChildren(el('p', 'save-status error', 'Couldn’t load the tickets: ' + err.message)));
  return wrap;
}
