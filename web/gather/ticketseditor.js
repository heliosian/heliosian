import {el, svg, button, toast} from '/elements.js';
import {queries, rowsOf, write} from '/rail.js';
import {sheetStamp} from '/stamp.js';
import {keyBetween} from '/order.js';
import {popup} from '/modal.js';
import {field, text, textarea, checkbox, segmented} from '/form.js';
import {lookWords} from '/themes.js';
import {load as reload} from '/router.js';
import {me} from './state.js';

const kinds = {
  ticket: {title: 'Tickets', add: 'Add ticket', one: 'Ticket', name: 'Adult', price: 'Free', icon: 'ticket', remove: 'Remove ticket'},
  item: {title: 'Add-ons', add: 'Add add-on', one: 'Add-on', name: 'Donation', price: 'Any amount', icon: 'gift', remove: 'Remove add-on'},
  tier: {title: 'Donation tiers', add: 'Add tier', one: 'Tier', name: 'Sponsor', price: '250', icon: 'heart', remove: 'Remove tier'},
};

const ages = [{label: 'Anyone', value: ''}, {label: 'Adults', value: 'adults'}, {label: 'Kids', value: 'kids'}];

function amount(value) {
  return String(value || '').replace(/[$,\s]/g, '');
}

function priceWords(g) {
  if (!g.price) {
    return g.kind === 'ticket' && g.pricing !== 'suggested' ? 'Free' : 'Any amount';
  }
  return g.pricing === 'suggested' ? `$${g.price}+` : `$${g.price}`;
}

export function openTicketsWindow(inv) {
  const wrap = el('div', 'tickets-window');
  const side = el('div', 'tickets-window-side');
  const main = el('div', 'tickets-window-main');
  const foot = el('div', 'tickets-window-foot');
  wrap.append(side, main, foot);
  let sold = [];
  let held = [];
  let payments = [];
  let selected = '';
  let form = null;
  const live = () => sold.filter(g => g.status !== 'closed');
  const load = async () => {
    const id = JSON.stringify(inv.id);
    const all = `(select GROUP.id (= parent ${id}) (in kind "ticket" "item" "tier"))`;
    const a = await queries({
      sold: `(from GROUP (where (= parent ${id}) (in kind "ticket" "item" "tier")) (order order asc) (columns kind name price pricing ages capacity description order status))`,
      holders: `(from MEMBER (where (in group ${all}) (= member "yes")) (include person) (columns group person))`,
      paid: `(from PAYMENT (where (in group ${all})) (columns group for amount status))`,
    });
    const names = Object.fromEntries(Object.values((a.holders.resources || {}).PERSON || {}).map(p => [p.id, p.name_show || 'A guest']));
    payments = rowsOf(a.paid, 'PAYMENT').filter(p => p.status !== 'cancelled');
    held = rowsOf(a.holders, 'MEMBER').map(m => ({...m, name: names[m.person] || 'A guest', pay: payments.find(p => p.group === m.group && p.for === m.person)}));
    sold = rowsOf(a.sold, 'GROUP');
  };
  const save = async edits => {
    try {
      await write(edits);
      return true;
    } catch (err) {
      toast(err.message);
      return false;
    }
  };
  const fields = g => {
    const words = kinds[g.kind];
    const name = text(g.name, {placeholder: words.name, maxLength: 120});
    const price = text(g.price, {placeholder: words.price});
    price.inputMode = 'decimal';
    const priced = el('div', 'tickets-window-priced');
    priced.append(el('span', '', '$'), price);
    const top = el('div', 'tickets-window-row');
    top.append(field('Name', name), field('Price', priced));
    if (g.kind === 'tier') {
      const open = checkbox('Buyers choose what to pay', g.pricing === 'suggested', 'The amount only suggests what to give; buyers choose their own, at least $0.50. Leave the amount blank for no suggestion.');
      const about = textarea(g.description, 3);
      const cells = () => ({name: name.value.trim(), price: amount(price.value), pricing: open.input.checked ? 'suggested' : '', description: about.value.trim()});
      const changed = () => Object.entries(cells()).filter(([k, v]) => v !== (g[k] || ''));
      return {parts: [top, open.wrap, field('What it pays for', about, 'Optional, shown beside the tier, like “Art supplies for a classroom”.')], cells, changed, name, tier: true};
    }
    const suggested = checkbox('Buyers choose what to pay', g.pricing === 'suggested', 'The price only suggests what to pay: buyers may pay more, less, or nothing.');
    const parts = [top, suggested.wrap];
    let who = null;
    let cap = null;
    if (g.kind === 'ticket') {
      who = segmented(ages, g.ages || '', () => {});
      cap = text(g.capacity, {placeholder: 'No limit'});
      cap.inputMode = 'numeric';
      const bottom = el('div', 'tickets-window-row');
      const forField = el('div', 'field');
      forField.append(el('span', '', 'For'), who.wrap, el('small', '', 'Adults: anyone but students and children. Kids: students and children; a guest may choose either unless marked a child.'));
      bottom.append(forField, field('How many', cap));
      parts.push(el('hr', 'tickets-window-rule'), bottom);
    }
    const cells = () => ({name: name.value.trim(), price: amount(price.value), pricing: suggested.input.checked ? 'suggested' : '', ...(who ? {ages: who.value, capacity: cap.value.trim()} : {})});
    const changed = () => Object.entries(cells()).filter(([k, v]) => v !== (g[k] || ''));
    return {parts, cells, changed, name};
  };
  const holderBox = g => {
    const box = el('div', 'tickets-window-holders');
    const head = el('div', 'tickets-window-holders-head');
    if (g.kind === 'ticket') {
      const mine = held.filter(h => h.group === g.id);
      head.append(svg('groups'), el('span', '', mine.length ? `${mine.length} held` : 'None held yet'));
      box.append(head);
      for (const h of mine) {
        const state = !h.pay ? 'free' : `$${h.pay.amount} · ${h.pay.status === 'paid' ? 'paid' : 'not paid yet'}`;
        box.append(el('div', 'tickets-window-holder', `${h.name} · ${state}`));
      }
      return box;
    }
    const mine = payments.filter(p => p.group === g.id);
    const paid = mine.filter(p => p.status === 'paid').reduce((n, p) => n + Number(p.amount || 0), 0);
    const total = mine.reduce((n, p) => n + Number(p.amount || 0), 0);
    const none = g.kind === 'tier' ? 'Nobody has given at this tier yet' : 'None sold yet';
    const counted = g.kind === 'tier' ? `${mine.length} given` : `${mine.length} sold`;
    head.append(svg('groups'), el('span', '', mine.length ? `${counted} · $${total} · $${paid} paid` : none));
    box.append(head);
    return box;
  };
  const leave = () => !form || !form.changed().length || confirm('Discard your unsaved changes?');
  const choose = key => {
    if (key === selected || !leave()) {
      return;
    }
    selected = key;
    paint();
  };
  const design = () => inv.look.design || {};
  const wordingForm = () => {
    const words = lookWords(inv.look);
    const own = design().words || {};
    const title = text(own.support || '', {placeholder: words.support, maxLength: 140});
    const note = text(own.supportNote || '', {placeholder: words.supportNote, maxLength: 140});
    const cells = () => ({support: title.value.trim(), supportNote: note.value.trim()});
    const changed = () => Object.entries(cells()).filter(([k, v]) => v !== (own[k] || ''));
    return {parts: [field('Heading', title, 'Leave it blank for the standard words.'), field('Note under it', note)], cells, changed, name: title, wording: true};
  };
  const paintWording = () => {
    form = wordingForm();
    const head = el('div', 'tickets-window-head');
    head.append(svg('heart'), el('h3', 'tickets-window-title', 'Additional Support wording'));
    const card = el('div', 'tickets-window-card');
    card.append(el('p', 'hint', 'What the box of donation tiers and add-ons says to guests above them.'), ...form.parts);
    main.replaceChildren(head, card);
  };
  const saveWording = async () => {
    const next = {...design()};
    const words = {...(next.words || {})};
    for (const [k, v] of Object.entries(form.cells())) {
      if (v) {
        words[k] = v;
      } else {
        delete words[k];
      }
    }
    if (Object.keys(words).length) {
      next.words = words;
    } else {
      delete next.words;
    }
    const raw = Object.keys(next).length ? JSON.stringify(next) : '';
    if (!await save([{set: inv.id, cells: {design: raw}}])) {
      return false;
    }
    inv.look.design = next;
    toast('Saved.');
    return true;
  };
  const paintMain = () => {
    if (selected === 'wording') {
      paintWording();
      return;
    }
    const isNew = selected.startsWith('new-');
    const g = isNew ? {kind: selected.slice(4)} : live().find(x => x.id === selected);
    form = fields(g);
    const head = el('div', 'tickets-window-head');
    head.append(svg(kinds[g.kind].icon), el('h3', 'tickets-window-title', isNew ? `New ${kinds[g.kind].one.toLowerCase()}` : g.name || kinds[g.kind].one));
    const card = el('div', 'tickets-window-card');
    card.append(...form.parts);
    if (!isNew) {
      card.append(holderBox(g));
    }
    main.replaceChildren(head, card);
    if (isNew) {
      form.name.focus();
      return;
    }
    main.append(button(kinds[g.kind].remove, 'trash', 'link-button tickets-window-remove', async () => {
      if (!confirm(`Remove ${g.name || 'this'}? It comes off sale.`)) {
        return;
      }
      if (await save([{delete: g.id}])) {
        toast(`${g.name || 'It'} is removed.`);
        form = null;
        selected = '';
        await load();
        paint();
      }
    }));
  };
  const paintSide = () => {
    side.replaceChildren();
    for (const kind of ['ticket', 'item', 'tier']) {
      side.append(el('div', 'tickets-window-heading', kinds[kind].title));
      const list = el('div', 'tickets-window-list');
      for (const g of live().filter(x => x.kind === kind)) {
        const item = el('button', 'tickets-window-item' + (selected === g.id ? ' is-on' : ''));
        item.type = 'button';
        item.append(svg(kinds[kind].icon), el('span', 'tickets-window-item-name', g.name || kinds[kind].one), el('span', 'tickets-window-item-price', priceWords(g)));
        item.addEventListener('click', () => choose(g.id));
        list.append(item);
      }
      side.append(list, button(kinds[kind].add, 'plus', 'button button-secondary button-small tickets-window-add' + (selected === 'new-' + kind ? ' is-on' : ''), () => choose('new-' + kind)));
    }
    side.append(el('div', 'tickets-window-heading', 'Wording'));
    const wording = el('button', 'tickets-window-item' + (selected === 'wording' ? ' is-on' : ''));
    wording.type = 'button';
    wording.append(svg('heart'), el('span', 'tickets-window-item-name', lookWords(inv.look).support));
    wording.addEventListener('click', () => choose('wording'));
    side.append(wording);
  };
  const paint = () => {
    const rows = live();
    if (!selected || (selected !== 'wording' && !selected.startsWith('new-') && !rows.some(g => g.id === selected))) {
      selected = rows.length ? rows[0].id : 'new-ticket';
    }
    paintSide();
    paintMain();
  };
  const submit = async () => {
    if (form.wording) {
      return saveWording();
    }
    const cells = form.cells();
    if (!cells.name) {
      toast('Give it a name.');
      return false;
    }
    if (form.tier && cells.pricing !== 'suggested' && !(Number(cells.price) >= 0.5)) {
      toast('Give the tier an amount of at least $0.50.');
      return false;
    }
    if (selected.startsWith('new-')) {
      const rows = live();
      const order = keyBetween(rows.length ? rows[rows.length - 1].order : null, null);
      const row = {kind: selected.slice(4), parent: inv.id, status: 'open', order, added_by: me().id, added: sheetStamp().slice(0, 10)};
      for (const [k, v] of Object.entries(cells)) {
        if (v) {
          row[k] = v;
        }
      }
      if (!await save([{insert: 'GROUP', row}])) {
        return false;
      }
      toast(`${cells.name} is on sale.`);
      return true;
    }
    const changes = form.changed();
    if (!changes.length) {
      return true;
    }
    if (!await save([{set: selected, cells: Object.fromEntries(changes)}])) {
      return false;
    }
    toast('Saved.');
    return true;
  };
  const saving = button('Save changes', null, 'button', async () => {
    saving.disabled = true;
    if (await submit()) {
      shut();
      reload();
      return;
    }
    saving.disabled = false;
  });
  const shut = popup('Edit tickets', wrap, {wide: true}).shut;
  foot.append(button('Cancel', null, 'button button-secondary', () => {
    if (leave()) {
      shut();
    }
  }), saving);
  main.append(el('p', 'hint', 'Loading tickets…'));
  load().then(paint, err => main.replaceChildren(el('p', 'save-status error', 'Couldn’t load the tickets: ' + err.message)));
}
