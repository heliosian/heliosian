import {el, svg, button, toast} from '/elements.js';
import {queries, rowsOf, write} from '/rail.js';
import {sheetStamp} from '/stamp.js';
import {keyBetween} from '/order.js';
import {popup} from '/modal.js';
import {field, text, textarea, checkbox, segmented} from '/form.js';
import {amountOk, centsOf} from '/addons.js';
import {lookWords} from '/themes.js';
import {load as reload} from '/router.js';
import {me} from './state.js';

const kinds = {
  ticket: {title: 'Tickets', add: 'Add ticket', one: 'Ticket', name: 'Adult', price: 'Free', icon: 'ticket', remove: 'Remove ticket'},
  item: {title: 'Add-ons', add: 'Add add-on', one: 'Add-on', name: 'Sponsor a classroom', price: 'Any amount', icon: 'gift', remove: 'Remove add-on'},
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

function blank(cells) {
  return Object.values(cells).every(v => !v);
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
  let billed = new Set();
  let selected = '';
  let form = null;
  let drafts = [];
  let edits = {};
  let moved = {};
  let dragging = '';
  let wording = null;
  let drafted = 0;
  let wasOnSale = true;
  let onSale = true;
  const live = () => sold.filter(g => g.status !== 'closed');
  const draftOf = key => drafts.find(d => d.key === key);
  const rowOf = id => live().find(x => x.id === id);
  const current = key => draftOf(key) || {...rowOf(key), ...edits[key], ...(moved[key] ? {order: moved[key]} : {})};
  const listed = kind => live().filter(x => x.kind === kind).sort((a, b) => (current(a.id).order < current(b.id).order ? -1 : 1));
  const load = async () => {
    const id = JSON.stringify(inv.id);
    const all = `(select GROUP.id (= parent ${id}) (in kind "ticket" "item"))`;
    const a = await queries({
      sold: `(from GROUP (where (= parent ${id}) (in kind "ticket" "item")) (order order asc) (columns kind name price pricing donation_amounts ages capacity description per_person order status sales_closed))`,
      holders: `(from MEMBER (where (in group ${all}) (= member "yes")) (include person) (columns group person))`,
      paid: `(from PAYMENT (where (in group ${all})) (include person) (columns group for person amount status stripe_invoice))`,
      event: `(from GROUP (where (= id ${id})) (columns sales_closed))`,
    });
    wasOnSale = rowsOf(a.event, 'GROUP')[0].sales_closed !== 'Yes';
    onSale = wasOnSale;
    const names = Object.fromEntries([...Object.values((a.holders.resources || {}).PERSON || {}), ...Object.values((a.paid.resources || {}).PERSON || {})].map(p => [p.id, p.name_show || 'A guest']));
    billed = new Set(rowsOf(a.paid, 'PAYMENT').map(p => p.group));
    payments = rowsOf(a.paid, 'PAYMENT').filter(p => p.status !== 'cancelled').map(p => ({...p, giver: names[p.person] || 'Someone'}));
    held = rowsOf(a.holders, 'MEMBER').map(m => ({...m, name: names[m.person] || 'A guest', pay: payments.find(p => p.group === m.group && p.for === m.person)}));
    sold = rowsOf(a.sold, 'GROUP').map(g => ({...g, sales_closed: g.sales_closed === 'Yes' ? 'Yes' : ''}));
    for (const id of [...Object.keys(edits), ...Object.keys(moved)]) {
      if (!rowOf(id)) {
        delete edits[id];
        delete moved[id];
      }
    }
  };
  const save = async batch => {
    try {
      await write(batch);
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
    top.append(field('Name', name), field(inv.partyRSVP ? 'Default donation' : 'Price', priced));
    const selling = checkbox('On sale', g.sales_closed !== 'Yes', 'When off, nobody can buy it or pay for an unpaid pick, and only hosts see it. Whoever already paid, or took it free, keeps theirs.');
    const sales = () => (selling.input.checked ? '' : 'Yes');
    if (g.kind === 'item') {
      const open = checkbox('Buyers choose what to pay', g.pricing === 'suggested', 'The price only suggests what to give; buyers choose their own. Leave the price blank for any amount.');
      const about = textarea(g.description, 3);
      const most = text(g.per_person, {placeholder: 'No limit'});
      most.inputMode = 'numeric';
      if (inv.partyRSVP) {
        const presets = textarea(g.donation_amounts, 3);
        presets.placeholder = '25\n50';
        const cells = () => ({name: name.value.trim(), price: amount(price.value), pricing: 'suggested', donation_amounts: presets.value.trim(), description: about.value.trim(), per_person: '', sales_closed: sales()});
        return {parts: [selling.wrap, top, field('Donation amounts', presets, 'One dollar amount per line. Guests can also enter their own or choose Maybe later.'), field('What it pays for', about)], cells, name};
      }
      const cells = () => ({name: name.value.trim(), price: amount(price.value), pricing: open.input.checked ? 'suggested' : '', description: about.value.trim(), per_person: most.value.trim(), sales_closed: sales()});
      const bottom = el('div', 'tickets-window-row');
      bottom.append(field('Most per person', most, 'At 1, guests just tick it; above 1, they choose how many.'));
      return {parts: [selling.wrap, top, open.wrap, field('What it pays for', about, 'Optional, shown under it, like “Art supplies for a classroom”.'), el('hr', 'tickets-window-rule'), bottom], cells, name};
    }
    const suggested = checkbox('Buyers choose what to pay', g.pricing === 'suggested', 'The price only suggests what to pay: buyers may pay more, less, or nothing.');
    const parts = [selling.wrap, top, suggested.wrap];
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
    const cells = () => ({name: name.value.trim(), price: amount(price.value), pricing: suggested.input.checked ? 'suggested' : '', sales_closed: sales(), ...(who ? {ages: who.value, capacity: cap.value.trim()} : {})});
    return {parts, cells, name};
  };
  const holderBox = g => {
    const box = el('div', 'tickets-window-holders');
    const head = el('div', 'tickets-window-holders-head');
    if (g.kind === 'ticket') {
      const mine = held.filter(h => h.group === g.id);
      const unpaid = mine.filter(h => h.pay && !h.pay.status && !h.pay.stripe_invoice).length;
      const words = [mine.length - unpaid ? `${mine.length - unpaid} held` : '', unpaid ? `${unpaid} picked, not paid` : ''].filter(Boolean).join(' · ');
      head.append(svg('groups'), el('span', '', words || 'None held yet'));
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
    head.append(svg('groups'), el('span', '', mine.length ? `${mine.length} sold · $${total} · $${paid} paid` : 'None sold yet'));
    box.append(head);
    for (const p of mine) {
      box.append(el('div', 'tickets-window-holder', `${p.giver} · $${p.amount} · ${p.status === 'paid' ? 'paid' : 'not paid yet'}`));
    }
    return box;
  };
  const design = () => inv.look.design || {};
  const ownWords = () => design().words || {};
  const keep = () => {
    if (!form) {
      return;
    }
    const cells = form.cells();
    if (selected === 'wording') {
      const own = ownWords();
      wording = Object.entries(cells).some(([k, v]) => v !== (own[k] || '')) ? cells : null;
      return;
    }
    const draft = draftOf(selected);
    if (draft) {
      Object.assign(draft, cells);
      return;
    }
    const row = rowOf(selected);
    const changed = Object.entries(cells).filter(([k, v]) => v !== (row[k] || ''));
    if (changed.length) {
      edits[selected] = Object.fromEntries(changed);
    } else {
      delete edits[selected];
    }
  };
  const pending = () => drafts.some(d => !blank(draftCells(d))) || Object.keys(edits).length > 0 || Object.keys(moved).length > 0 || wording !== null || onSale !== wasOnSale;
  const draftCells = d => {
    const {key, kind, ...cells} = d;
    return cells;
  };
  const choose = key => {
    if (key === selected) {
      return;
    }
    keep();
    selected = key;
    paint();
  };
  const add = kind => {
    keep();
    const draft = {key: `draft-${++drafted}`, kind, ...(inv.partyRSVP ? {name: 'Donation'} : {})};
    drafts.push(draft);
    selected = draft.key;
    paint();
  };
  const watch = card => {
    const sync = () => {
      keep();
      paintSide();
    };
    card.addEventListener('input', sync);
    card.addEventListener('change', sync);
    card.addEventListener('click', sync);
  };
  const wordingForm = () => {
    const words = lookWords(inv.look);
    const shown = wording || ownWords();
    const title = text(shown.support || '', {placeholder: words.support, maxLength: 140});
    const note = text(shown.supportNote || '', {placeholder: words.supportNote, maxLength: 140});
    const cells = () => ({support: title.value.trim(), supportNote: note.value.trim()});
    return {parts: [field('Heading', title, 'Leave it blank for the standard words.'), field('Note under it', note)], cells, name: title};
  };
  const paintWording = () => {
    form = wordingForm();
    const head = el('div', 'tickets-window-head');
    head.append(svg('heart'), el('h3', 'tickets-window-title', 'Additional Support wording'));
    const card = el('div', 'tickets-window-card');
    card.append(el('p', 'hint', 'What the box of add-ons says to guests above them.'), ...form.parts);
    watch(card);
    main.replaceChildren(head, card);
  };
  const designEdit = () => {
    const next = {...design()};
    const words = {...(next.words || {})};
    for (const [k, v] of Object.entries(wording)) {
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
    return next;
  };
  const paintMain = () => {
    if (selected === 'wording') {
      paintWording();
      return;
    }
    const draft = draftOf(selected);
    const g = current(selected);
    form = fields(g);
    const head = el('div', 'tickets-window-head');
    head.append(svg(kinds[g.kind].icon), el('h3', 'tickets-window-title', draft ? `New ${kinds[g.kind].one.toLowerCase()}` : rowOf(selected).name || kinds[g.kind].one));
    const card = el('div', 'tickets-window-card');
    card.append(...form.parts);
    if (!draft) {
      card.append(holderBox(g));
    }
    watch(card);
    main.replaceChildren(head, card);
    if (draft) {
      main.append(button('Discard', 'trash', 'link-button tickets-window-remove', () => {
        drafts = drafts.filter(d => d !== draft);
        form = null;
        selected = '';
        paint();
      }));
      form.name.focus();
      return;
    }
    main.append(button(kinds[g.kind].remove, 'trash', 'link-button tickets-window-remove', async () => {
      const sold = held.some(h => h.group === g.id) || billed.has(g.id);
      const asked = sold
        ? `Remove ${g.name || 'this'}? Some have already been bought, so it comes off sale and leaves this list, and what was bought stays, still to be paid where it isn’t yet.`
        : `Remove ${g.name || 'this'}? It comes off sale.`;
      if (!confirm(asked)) {
        return;
      }
      if (await save([sold ? {set: g.id, cells: {status: 'closed'}} : {delete: g.id}])) {
        toast(`${g.name || 'It'} is removed.`);
        delete edits[g.id];
        form = null;
        selected = '';
        await load();
        paint();
      }
    }));
  };
  const sideItem = (key, kind, shown, draft) => {
    const item = el('button', 'tickets-window-item' + (draft ? ' is-draft' : '') + (selected === key ? ' is-on' : ''));
    item.type = 'button';
    item.append(svg(kinds[kind].icon), el('span', 'tickets-window-item-name', shown.name || `New ${kinds[kind].one.toLowerCase()}`), el('span', 'tickets-window-item-price', draft ? 'Not saved' : shown.sales_closed ? 'Off' : priceWords(shown)));
    item.addEventListener('click', () => choose(key));
    if (draft) {
      return item;
    }
    item.draggable = true;
    item.title = 'Drag to reorder';
    item.addEventListener('dragstart', e => {
      dragging = key;
      e.dataTransfer.effectAllowed = 'move';
      e.dataTransfer.setData('text/plain', key);
      item.classList.add('is-dragging');
    });
    item.addEventListener('dragend', () => {
      dragging = '';
      item.classList.remove('is-dragging');
    });
    item.addEventListener('dragover', e => {
      if (dragging && dragging !== key && rowOf(dragging).kind === kind) {
        e.preventDefault();
      }
    });
    item.addEventListener('drop', e => {
      e.preventDefault();
      const box = item.getBoundingClientRect();
      drop(kind, key, e.clientY > box.top + box.height / 2);
    });
    return item;
  };
  const drop = (kind, target, after) => {
    const ids = listed(kind).map(g => g.id).filter(id => id !== dragging);
    const at = ids.indexOf(target) + (after ? 1 : 0);
    const before = at > 0 ? current(ids[at - 1]).order : null;
    const next = at < ids.length ? current(ids[at]).order : null;
    moved[dragging] = keyBetween(before, next);
    dragging = '';
    paintSide();
  };
  const setAll = (kind, closed) => {
    keep();
    for (const d of drafts.filter(x => x.kind === kind)) {
      d.sales_closed = closed;
    }
    for (const g of listed(kind)) {
      const next = {...edits[g.id], sales_closed: closed};
      if (closed === g.sales_closed) {
        delete next.sales_closed;
      }
      if (Object.keys(next).length) {
        edits[g.id] = next;
      } else {
        delete edits[g.id];
      }
    }
    paint();
  };
  const paintSide = () => {
    const sale = inv.partyRSVP
      ? checkbox('Offer a donation with RSVP', onSale)
      : checkbox('Offer payment with RSVP', onSale, onSale ? 'The RSVP box offers the tickets and add-ons that are on sale.' : 'The RSVP box offers nothing to buy. What’s on sale can still be bought from a Celebrate page.');
    sale.wrap.classList.add('tickets-window-sale');
    sale.input.addEventListener('change', () => {
      onSale = sale.input.checked;
      paintSide();
    });
    side.replaceChildren(sale.wrap);
    for (const kind of inv.partyRSVP ? ['item'] : ['ticket', 'item']) {
      const heading = el('div', 'tickets-window-heading tickets-window-all');
      heading.append(el('span', '', inv.partyRSVP ? 'Donation' : kinds[kind].title));
      if (listed(kind).length + drafts.filter(x => x.kind === kind).length) {
        heading.append(button('All on', null, 'link-button', () => setAll(kind, '')), button('All off', null, 'link-button', () => setAll(kind, 'Yes')));
      }
      side.append(heading);
      const list = el('div', 'tickets-window-list');
      for (const g of listed(kind)) {
        list.append(sideItem(g.id, kind, current(g.id), false));
      }
      for (const d of drafts.filter(x => x.kind === kind)) {
        list.append(sideItem(d.key, kind, {...d}, true));
      }
      side.append(list);
      if (!inv.partyRSVP || listed(kind).length + drafts.length === 0) {
        side.append(button(inv.partyRSVP ? 'Add donation' : kinds[kind].add, 'plus', 'button button-secondary button-small tickets-window-add', () => add(kind)));
      }
    }
    if (inv.partyRSVP) {
      return;
    }
    side.append(el('div', 'tickets-window-heading', 'Wording'));
    const words = el('button', 'tickets-window-item' + (selected === 'wording' ? ' is-on' : ''));
    words.type = 'button';
    words.append(svg('heart'), el('span', 'tickets-window-item-name', (wording && wording.support) || lookWords(inv.look).support));
    words.addEventListener('click', () => choose('wording'));
    side.append(words);
  };
  const paint = () => {
    const valid = selected === 'wording' || draftOf(selected) || rowOf(selected);
    if (!valid) {
      const rows = inv.partyRSVP ? listed('item') : live();
      if (rows.length) {
        selected = rows[0].id;
      } else if (drafts.length) {
        selected = drafts[0].key;
      } else {
        add(inv.partyRSVP ? 'item' : 'ticket');
        return;
      }
    }
    paintSide();
    paintMain();
  };
  const problem = (g, cells) => {
    if (!cells.name) {
      return 'Give it a name.';
    }
    if (inv.partyRSVP) {
      const amounts = (cells.donation_amounts || '').split('\n').map(v => v.trim()).filter(Boolean);
      if (amounts.some(v => !amountOk(v) || centsOf(v) < 50) || new Set(amounts.map(centsOf)).size !== amounts.length) {
        return 'Enter distinct donation amounts of at least $0.50, one per line.';
      }
    }
    if (cells.per_person && !(Number.isInteger(Number(cells.per_person)) && Number(cells.per_person) >= 1)) {
      return 'Write the most per person as a whole number, like 1 or 4, or leave it blank.';
    }
    return '';
  };
  const submit = async () => {
    keep();
    const adding = drafts.filter(d => !blank(draftCells(d)));
    const checks = [...adding.map(d => [d.key, d, draftCells(d)]), ...Object.keys(edits).map(id => [id, rowOf(id), current(id)])];
    for (const [key, g, cells] of checks) {
      const wrong = problem(g, cells);
      if (wrong) {
        selected = key;
        paint();
        toast(wrong);
        return false;
      }
    }
    const batch = [];
    const orders = live().map(g => current(g.id).order).sort();
    let last = orders.length ? orders[orders.length - 1] : null;
    for (const d of adding) {
      last = keyBetween(last, null);
      const row = {kind: d.kind, parent: inv.id, status: 'open', order: last, added_by: me().id, added: sheetStamp().slice(0, 10)};
      for (const [k, v] of Object.entries(draftCells(d))) {
        if (v) {
          row[k] = k === 'sales_closed' ? true : v;
        }
      }
      batch.push({insert: 'GROUP', row});
    }
    for (const id of new Set([...Object.keys(edits), ...Object.keys(moved)])) {
      const cells = {...edits[id]};
      if ('sales_closed' in cells) {
        cells.sales_closed = cells.sales_closed === 'Yes';
      }
      batch.push({set: id, cells: {...cells, ...(moved[id] ? {order: moved[id]} : {})}});
    }
    const next = wording ? designEdit() : null;
    const event = {};
    if (next) {
      event.design = Object.keys(next).length ? JSON.stringify(next) : '';
    }
    if (onSale !== wasOnSale) {
      event.sales_closed = !onSale;
    }
    if (Object.keys(event).length) {
      batch.push({set: inv.id, cells: event});
    }
    if (!batch.length) {
      return true;
    }
    if (!await save(batch)) {
      return false;
    }
    if (next) {
      inv.look.design = next;
    }
    toast(adding.length && onSale ? `${adding.map(d => d.name).join(', ')} ${adding.length === 1 ? 'is' : 'are'} on sale.` : 'Saved.');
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
  const shut = popup(inv.partyRSVP ? 'Edit donation' : 'Edit tickets', wrap, {wide: true}).shut;
  foot.append(button('Cancel', null, 'button button-secondary', () => {
    keep();
    if (!pending() || confirm('Discard your unsaved changes?')) {
      shut();
    }
  }), saving);
  main.append(el('p', 'hint', 'Loading tickets…'));
  load().then(paint, err => main.replaceChildren(el('p', 'save-status error', 'Couldn’t load the tickets: ' + err.message)));
}
