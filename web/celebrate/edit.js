import {state, me, allows, household, billable, admits, inAudience, audienceWords, ticketFor, money, currentCelebration, partyPath, partiesPath, party, celebration, category, categoriesOf, celebrationLabel, celebrationPath, celebrationPagePath, whenLine, menuEntry, menuList, menuArranged, footList, buttonPrefix} from './state.js';
import {write, queries, rowsOf} from '/rail.js';
import {sheetStamp} from '/stamp.js';
import {addressSuggest} from '/address.js';
import {heliosPlace, heliosAddressLine} from '/heliosaddress.js';
import {createPersonPicker} from '/picker.js';
import {listed, known, personByEmail, emailOf, photoOf, wordsOf, gradeOf, isStudent, isParent, isStaff, relativesOf} from '/directory.js';
import {openPersonCard} from '/personcard.js';
import {api, visitor} from '/api.js';
import {keyBetween} from '/order.js';
import {el, svg, toast, button, link} from '/elements.js';
import {appOrigin} from '/origins.js';
import {personRow} from '/personrow.js';
import {tabbedFields} from '/tabs.js';
import {imageTools, postFlyer, postSharePicture, setPicture} from '/images.js';
import {openModal, closeModal, popup} from '/modal.js';
import {load, navigate} from '/router.js';
import {field, text, textarea, select, fillSelect, checkbox, segmented, whenPickers} from '/form.js';
import {themeUpload, postTheme} from '/themeupload.js';
import {themeOf} from '/themes.js';
import {dataGrid} from '/datagrid.js';
import {familyDropdown} from '/rules.js';
import {gatherInvitation, mineOrHousehold, invitationRow, dayWords} from '/invitation.js';
import {writeWithAI} from '/aiwrite.js';
import {textTools, calloutPick, indentLists} from '/texttools.js';
import {sitePath} from '/markdown.js';

export const {uploadImage, openImageSearch, imagePicker} = imageTools('/api/celebrate');

function inDirectory(p, person) {
  const family = household().find(h => h.id === person.id);
  if (family) {
    return {id: family.id, name: family.name, email: family.email, family: true, guest: false};
  }
  if (!inAudience(p, person)) {
    throw new Error(`${person.name_show} is in the directory, and this party is for ${audienceWords(p)}.`);
  }
  return {id: person.id, name: person.name_show, email: emailOf(person), photoUrl: photoOf(person), title: wordsOf(person), guest: false};
}

async function knownGuest(p, who) {
  if (who.email) {
    const {person} = await api('POST', '/api/do/person-at', {address: who.email});
    if (person) {
      const found = await personByEmail(who.email);
      return found ? inDirectory(p, found) : {...who, id: person};
    }
  }
  const want = who.name.toLowerCase();
  const family = household().find(h => h.name.toLowerCase() === want);
  if (family) {
    return inDirectory(p, family);
  }
  const match = (await listed()).find(x => x.name_show.toLowerCase() === want);
  if (match && confirm(`${match.name_show}${wordsOf(match) ? ` (${wordsOf(match)})` : ''} is in the directory. Give the ticket to them?\n\nCancel adds a guest named ${who.name} instead.`)) {
    return inDirectory(p, match);
  }
  const named = state.model.guests.find(g => g.name.toLowerCase() === want);
  return named ? {...who, id: named.id} : who;
}

function guestEdits(as, guest) {
  const edits = [{insert: 'PERSON', as, row: guest.name ? {source: 'guest', name_long_override: guest.name} : {source: 'guest'}}];
  if (guest.email) {
    edits.push({insert: 'PERSON_EMAIL', row: {person: '@' + as, address: guest.email, primary: true, source: 'guest'}});
  }
  return edits;
}

function paidPlace(p, payer, holder, member) {
  const edits = [];
  if (p.price) {
    edits.push({insert: 'PAYMENT', row: {person: payer, for: holder, group: p.id, amount: p.row.price, added: sheetStamp()}});
  }
  edits.push({insert: 'MEMBER', row: {group: p.id, person: holder, member: 'yes', added_by: me().id, added: sheetStamp(), ...member}});
  return edits;
}

async function saved(edits, words) {
  try {
    await write(edits);
    await load();
    toast(words);
  } catch (err) {
    toast(err.message);
  }
}

function peoplePicker(options) {
  return createPersonPicker(el('div'), {people: listed, address: true, ...options});
}

export function openPerson(v) {
  return openPersonCard(v);
}

function personChip(person, on, disabledWhy) {
  const chip = personRow({name: person.name, email: person.email, photoUrl: person.photoUrl}, {
    button: true,
    className: 'person-chip' + (on ? ' is-on' : ''),
    lines: [person.grade || person.title],
  });
  if (disabledWhy) {
    chip.disabled = true;
    chip.title = disabledWhy;
  }
  return chip;
}

function buyEdits(p, payer, places, note, editor) {
  const viewer = me().id;
  const room = editor || !p.capacity ? places.length : p.remaining;
  const edits = [];
  let sold = 0;
  let waited = 0;
  places.forEach((who, i) => {
    let ref = who.id;
    if (!ref) {
      edits.push(...guestEdits('g' + i, who));
      ref = '@g' + i;
    }
    const brought = who.id && household().some(h => h.id === who.id) ? {} : {guest_of: viewer};
    if (i < room) {
      edits.push(...paidPlace(p, payer, ref, {...brought, note}));
      sold++;
      return;
    }
    edits.push({insert: 'MEMBER', row: {group: p.waitlistGroup, person: ref, member: 'yes', added_by: viewer, added: sheetStamp(), ...brought, note}});
    waited++;
  });
  return {edits, sold, waited};
}

function openVisitorBuy(p) {
  const waiting = p.availability === 'waitlist';
  const name = text('', {required: true, maxLength: 120, placeholder: 'Sam Rivera'});
  const email = text('', {type: 'email', required: true, maxLength: 200, placeholder: 'sam@heliosschool.org'});
  const rows = el('div', 'visitor-people');
  const total = el('div', 'buy-total');
  const people = () => [...rows.querySelectorAll('input')].map(i => i.value.trim()).filter(Boolean);
  const paint = () => {
    const n = Math.max(people().length, 1);
    total.replaceChildren(el('strong', '', p.price ? `${n} × ${money(p.price)} = ${money(n * p.price)}` : 'Free'),
      el('small', '', waiting ? 'Nobody is billed until the hosts give you a place.' : p.price ? 'Next, you pay by card on Stripe’s secure page.' : 'Nothing is billed.'));
  };
  const addRow = value => {
    const input = text(value, {maxLength: 120, placeholder: rows.children.length ? 'Another guest’s name' : 'Your name'});
    input.addEventListener('input', paint);
    rows.append(input);
    return input;
  };
  const first = addRow('');
  name.addEventListener('input', () => {
    if (!first.dataset.touched) {
      first.value = name.value;
      paint();
    }
  });
  first.addEventListener('input', () => {
    first.dataset.touched = 'yes';
  });
  const more = button('Add another', 'plus', 'link-button', () => addRow('').focus());
  const note = textarea('', 3);
  paint();
  openModal(waiting ? `Join the waitlist for ${p.title}` : `Tickets to ${p.title}`, [
    field('Your name', name, '', true),
    field('Your email', email, 'Where your tickets and receipt are sent.', true),
    field('Who’s coming', rows, 'One name per ticket.'), more,
    field('Note to the hosts', note),
    total,
  ], {
    saveLabel: waiting ? 'Join the Waitlist' : p.price ? 'Continue to Payment' : 'Get Tickets',
    submit: async () => {
      const taken = await api('POST', '/open/celebrate/tickets', {party: p.id, name: name.value, email: email.value, people: people(), note: note.value});
      if (taken.pay) {
        location.href = taken.pay;
        return;
      }
      await load();
      toast(taken.waiting && !taken.tickets ? 'You’re on the waitlist. Check your email.'
        : taken.waiting ? `${taken.tickets} on tickets, ${taken.waiting} on the waitlist. Check your email.`
        : 'You’re in! Check your email for your tickets.');
    },
  });
}

export async function payOwed(p) {
  try {
    location.href = (await api('POST', '/api/do/checkout', {payments: p.owed.map(x => x.id)})).pay;
  } catch (err) {
    toast(err.message);
  }
}

export function openBuy(p) {
  if (visitor) {
    openVisitorBuy(p);
    return;
  }
  const editor = p.can.edit;
  if (p.availability === 'waitlist') {
    openWaitlist(p);
    return;
  }
  const waiting = false;
  const fields = [];
  const chosen = new Set();
  let purchaser = '';
  const bills = billable();
  const added = [];

  const billRow = el('div', 'chip-pick');
  const billField = field('Who’s paying?', billRow, 'An adult in your family.', true);
  const paintBill = () => {
    billRow.replaceChildren();
    for (const b of bills) {
      const chip = personChip(b, purchaser === b.email);
      chip.addEventListener('click', () => {
        purchaser = b.email;
        paintBill();
      });
      billRow.append(chip);
    }
  };
  if (bills.length) {
    purchaser = bills[0].email;
  }
  paintBill();
  if (!waiting) {
    fields.push(billField);
  }

  const who = el('div', 'chip-pick');
  const whoWrap = el('div');
  whoWrap.append(who);
  const whoField = field(waiting ? 'Who wants a ticket?' : "Who’s coming?", whoWrap, `This party is for ${audienceWords(p)}.`, true);
  const whyNot = person => {
    const have = ticketFor(p, person.email);
    if (have && have.status === 'Ticket') {
      return `${person.name} already has a ticket`;
    }
    if (have) {
      return `${person.name} is already on the waitlist`;
    }
    if (!admits(p, person)) {
      return `This party is for ${audienceWords(p)}`;
    }
    return '';
  };
  const paintWho = () => {
    who.replaceChildren();
    for (const person of household()) {
      const chip = personChip(person, chosen.has(person.email), whyNot(person));
      chip.addEventListener('click', () => {
        if (chosen.has(person.email)) {
          chosen.delete(person.email);
        } else {
          chosen.add(person.email);
        }
        paintWho();
        paintTotal();
      });
      who.append(chip);
    }
    for (const a of added) {
      const chip = personChip({name: a.name, photoUrl: a.photoUrl, title: a.guest ? 'Guest' : a.title}, true);
      chip.title = 'Remove';
      chip.addEventListener('click', () => {
        added.splice(added.indexOf(a), 1);
        paintWho();
        paintTotal();
      });
      who.append(chip);
    }
  };
  paintWho();
  const addRow = el('div', 'who-add');
  addRow.append(button('Add someone', 'plus', 'button button-secondary button-small', () => openAddSomeone(p, editor, async picked => {
    let person = picked;
    try {
      person = picked.guest ? await knownGuest(p, picked) : picked;
    } catch (err) {
      toast(err.message);
      return;
    }
    const family = household().find(h => person.id ? h.id === person.id : person.email && h.email === person.email);
    if (family) {
      const why = whyNot(family);
      if (why) {
        toast(why);
        return;
      }
      chosen.add(family.email);
      toast(`${family.name} is in your family, so they’re picked above`);
      paintWho();
      paintTotal();
      return;
    }
    if ((person.id && added.some(a => a.id === person.id)) || (person.email && added.some(a => a.email === person.email))) {
      toast(`${person.name} is already on the list`);
      return;
    }
    added.push(person);
    paintWho();
    paintTotal();
  })));
  whoWrap.append(addRow);
  fields.push(whoField);

  const note = textarea('', 2);
  note.placeholder = 'Anything the hosts should know (optional)';
  fields.push(field('Note', note));

  const total = el('div', 'buy-total');
  const paintTotal = () => {
    const n = chosen.size + added.length;
    total.replaceChildren();
    if (!n) {
      total.append(el('span', 'buy-total-hint', 'Pick at least one person.'));
      return;
    }
    const names = [...chosen].map(email => (household().find(h => h.email === email) || {}).name || email)
      .concat(added.map(a => a.name));
    total.append(el('span', 'buy-total-names', names.join(', ')));
    if (waiting) {
      const billed = bills.find(b => b.email === purchaser);
      total.append(el('span', 'buy-total-sum', `${n} on the waitlist`));
      total.append(el('span', 'buy-total-hint', `If a place opens up, tickets are ${money(p.price)} each${billed ? `, billed to ${billed.name}` : ''}.`));
      return;
    }
    total.append(el('span', 'buy-total-sum', `${n} ${n === 1 ? 'ticket' : 'tickets'} × ${money(p.price)} = ${money(n * p.price)}`));
    const room = p.remaining;
    if (!editor && p.capacity && n > room) {
      const over = n - room;
      total.append(el('span', 'buy-total-hint', room
        ? `Only ${room} left: ${over} of these will go on the waitlist.`
        : 'This party is full: these will go on the waitlist.'));
    }
  };
  paintTotal();
  fields.push(total);
  if (state.model.settings.ticketNote && !waiting) {
    fields.push(el('p', 'buy-note', state.model.settings.ticketNote));
  }

  let done = null;
  const adding = editor && (p.availability !== 'available' || p.salesClosed);
  openModal(adding ? `Add attendees to ${p.title}` : `Tickets for ${p.title}`, fields, {
    saveLabel: adding ? 'Add Attendee' : p.price ? 'Continue to Payment' : 'Get Tickets',
    submit: async () => {
      const payer = bills.find(b => b.email === purchaser);
      if (!payer) {
        throw new Error('Pick who to bill.');
      }
      const others = added.map(a => (a.id ? {id: a.id} : a));
      const places = [...chosen].map(email => household().find(h => h.email === email)).concat(others);
      if (!places.length) {
        throw new Error('Pick at least one person.');
      }
      done = buyEdits(p, payer.id, places, note.value.trim(), editor);
      const written = await write(done.edits);
      const payments = done.edits.map((e, i) => (e.insert === 'PAYMENT' ? written.result[i] : '')).filter(Boolean);
      if (!adding && payments.length) {
        done.pay = (await api('POST', '/api/do/checkout', {payments})).pay;
      }
      return written;
    },
    afterSave: () => {
      if (done.pay) {
        location.href = done.pay;
        return;
      }
      const parts = [];
      if (done.sold) {
        parts.push(`${done.sold} ${done.sold === 1 ? 'ticket' : 'tickets'} taken`);
      }
      if (done.waited) {
        parts.push(`${done.waited} on the waitlist`);
      }
      toast(parts.join(', ') || 'Done');
    },
  });
}

function waitlistEdits(p, have, want, note) {
  const viewer = me().id;
  const edits = [];
  let extras = have ? have.extra.length : 0;
  if (!have) {
    edits.push({insert: 'MEMBER', row: {group: p.waitlistGroup, person: viewer, member: 'yes', added_by: viewer, added: sheetStamp(), note}});
  }
  for (const extra of have ? have.extra.slice(Math.max(0, want - 1)) : []) {
    edits.push({delete: extra.id});
    extras--;
  }
  for (let i = 0; extras + 1 < want; i++, extras++) {
    edits.push({insert: 'PERSON', as: 'w' + i, row: {source: 'guest'}});
    edits.push({insert: 'MEMBER', row: {group: p.waitlistGroup, person: '@w' + i, member: 'yes', added_by: viewer, added: sheetStamp(), guest_of: have ? have.person : viewer}});
  }
  return edits;
}

export function openWaitlist(p) {
  const have = [...p.waitlisted].find(a => a.mine);
  const fields = [];
  fields.push(el('p', 'form-lead', `${p.title} is full. Say how many tickets your family would like and the hosts will give them as places open up - nothing is billed until then, and you\u2019ll get a note when it happens.`));
  const quantity = text(have ? have.quantity || 1 : 1, {type: 'number', min: 1, max: 20, step: 1, required: true});
  const qWrap = el('div', 'field-unit');
  qWrap.append(quantity, el('span', 'field-unit-label', `at ${money(p.price)} each, if a place opens up`));
  fields.push(field('How many tickets?', qWrap, `This party is for ${audienceWords(p)}.`, true));
  const note = textarea('', 2);
  if (!have) {
    note.placeholder = 'Anything the hosts should know - who it\u2019s for, dates that work (optional)';
    fields.push(field('Note', note));
  } else if (have.note) {
    fields.push(field('Note', el('p', 'buy-note', `\u201c${have.note}\u201d`)));
  }
  const asker = have ? have.addedBy || have.name : me().name;
  fields.push(el('p', 'buy-note', `If the hosts give you places, the tickets are billed to ${asker}.`));
  openModal(have ? `Your place on the waitlist for ${p.title}` : `Join the waitlist for ${p.title}`, fields, {
    saveLabel: have ? 'Update' : 'Join the Waitlist',
    submit: () => {
      const edits = waitlistEdits(p, have, Math.max(1, Number(quantity.value) || 1), note.value.trim());
      return edits.length ? write(edits) : null;
    },
    afterSave: () => toast(have ? 'Waitlist request updated' : 'You\u2019re on the waitlist'),
    onDelete: have ? () => write([{delete: have.ticketId}, ...have.extra.map(x => ({delete: x.id}))]) : null,
    deleteLabel: 'Leave waitlist',
    confirmDelete: `Leave the waitlist for ${p.title}?`,
  });
}

function guestWords(p) {
  if (p.students && !p.adults) {
    return {lead: 'This party is for students, so a guest is a child who isn\u2019t in the directory - a cousin, a friend from another school.', label: 'Full name of the child', example: 'e.g., Percy Jackson'};
  }
  if (p.adults && !p.students) {
    return {lead: 'This party is for adults, so a guest is an adult who isn\u2019t in the directory - a partner, a friend, a visiting relative.', label: 'Full name of the adult', example: 'e.g., Sally Jackson'};
  }
  return {lead: 'A guest is anyone who isn\u2019t in the directory - a visiting cousin, a non-Helios sibling, a friend.', label: 'Full name', example: 'e.g., Percy Jackson'};
}

let guestListId = 0;

function guestFields(p, name, email) {
  const words = guestWords(p);
  const suggestions = el('datalist');
  suggestions.id = 'known-guests-' + ++guestListId;
  for (const g of state.model.guests) {
    const option = el('option');
    option.value = g.name;
    suggestions.append(option);
  }
  name.setAttribute('list', suggestions.id);
  const named = field(words.label, name, words.example, true);
  named.append(suggestions);
  return [
    el('p', 'form-lead', words.lead),
    named,
    field('Email address', email, 'Optional - so the hosts can reach them, e.g., percy.jackson@gmail.com'),
  ];
}

function openAddSomeone(p, editor, onAdd, opts = {}) {
  const wrap = el('div', 'add-someone');
  if (opts.lead) {
    wrap.append(el('p', 'form-lead', opts.lead));
  }
  const guestPanel = el('div');
  const name = text('', {placeholder: 'Percy Jackson', maxLength: 120, required: true});
  const email = text('', {type: 'email', placeholder: 'percy.jackson@gmail.com', maxLength: 200});
  guestPanel.append(...guestFields(p, name, email));
  const guest = () => {
    const n = name.value.trim();
    if (!n) {
      name.focus();
      return null;
    }
    const e = email.value.trim().toLowerCase();
    if (e && !e.includes('@')) {
      email.focus();
      return null;
    }
    return {guest: true, name: n, email: e};
  };
  let mode = editor ? 'directory' : 'guest';
  let chosen = null;
  let picker = null;
  const submit = () => {
    const who = mode === 'directory' ? chosen : guest();
    if (!who) {
      if (mode === 'directory') {
        picker.input.focus();
      }
      return;
    }
    onAdd(who);
    shut();
  };
  if (opts.guestExtra) {
    guestPanel.append(opts.guestExtra);
  }
  const addGuest = button('Add guest', 'plus', 'button', submit);
  if (!opts.hold) {
    guestPanel.append(addGuest);
  }
  for (const input of [name, email]) {
    input.addEventListener('keydown', ev => {
      if (ev.key === 'Enter') {
        ev.preventDefault();
        submit();
      }
    });
  }

  let directoryPanel = null;
  if (editor) {
    const kinds = [];
    if (p.adults) {
      kinds.push('an adult');
    }
    if (p.students) {
      kinds.push('a student');
    }
    const label = kinds.length === 2 ? 'Search the directory…' : `Search for ${kinds.join(' or ')}…`;
    picker = peoplePicker({placeholder: label, allow: person => inAudience(p, person), onPick: (email, person) => {
      chosen = {email, id: person ? person.id : '', name: person ? person.name_show : email, photoUrl: person ? photoOf(person) : '', title: person ? wordsOf(person) : ''};
      if (!opts.hold) {
        submit();
        return;
      }
      if (person) {
        picker.set(person);
      }
      opts.onChoose(person);
    }});
    picker.input.addEventListener('input', () => {
      chosen = null;
    });
    directoryPanel = el('div');
    directoryPanel.append(field('Who', picker.mount, `This party is for ${audienceWords(p)}.`));
  }
  if (directoryPanel) {
    const which = segmented([{label: 'From the directory', value: 'directory'}, {label: 'Guest', value: 'guest'}], 'directory', v => {
      mode = v;
      directoryPanel.hidden = v !== 'directory';
      guestPanel.hidden = v !== 'guest';
      if (opts.hold) {
        opts.onChoose(v === 'directory' && chosen ? picker.person : null);
      }
      (v === 'directory' ? picker.input : name).focus();
    });
    guestPanel.hidden = true;
    wrap.append(which.wrap);
  }
  if (opts.extra) {
    wrap.append(opts.extra);
  }
  if (directoryPanel) {
    wrap.append(directoryPanel, guestPanel);
  } else {
    wrap.append(guestPanel);
  }
  if (opts.foot) {
    wrap.append(opts.foot);
  }
  if (opts.hold) {
    const actions = el('div', 'add-someone-actions');
    if (opts.beside) {
      actions.append(opts.beside);
    }
    actions.append(button(opts.hold, 'ticket', 'button', submit));
    wrap.append(actions);
  }
  const {shut} = popup(opts.title || 'Add someone', wrap);
  const first = wrap.querySelector('input:not([hidden])');
  if (first && !opts.hold) {
    first.focus();
  }
}

export function openReassign(p, a) {
  const fields = [];
  fields.push(el('p', 'form-lead', `${a.name}’s ticket to ${p.title} goes to whoever you pick; ${a.name} comes off the list.`));
  let mode = 'directory';
  let picked = null;
  const kinds = [];
  if (p.adults) {
    kinds.push('an adult');
  }
  if (p.students) {
    kinds.push('a student');
  }
  const picker = peoplePicker({placeholder: kinds.length === 2 ? 'Search the directory…' : `Search for ${kinds.join(' or ')}…`, allow: person => inAudience(p, person)});
  const directoryPanel = field('Who', picker.mount, `This party is for ${audienceWords(p)}.`);
  const name = text('', {placeholder: 'Percy Jackson', maxLength: 120});
  const email = text('', {type: 'email', placeholder: 'percy.jackson@gmail.com', maxLength: 200});
  const guestPanel = el('div');
  guestPanel.append(...guestFields(p, name, email));
  guestPanel.hidden = true;
  const which = segmented([{label: 'From the directory', value: 'directory'}, {label: 'Guest', value: 'guest'}], mode, v => {
    mode = v;
    directoryPanel.hidden = v !== 'directory';
    guestPanel.hidden = v !== 'guest';
  });
  fields.push(which.wrap, directoryPanel, guestPanel);
  fields.push(el('p', 'buy-note', `The ticket stays billed to ${a.purchaserName || a.purchaser || 'the family that took it'}; if it was resold, that is settled between the two families.`));
  openModal(`Reassign ${a.name}’s ticket`, fields, {
    replace: true,
    saveLabel: 'Reassign',
    submit: async () => {
      if (mode === 'directory') {
        picked = picker.person;
        if (!picked) {
          throw new Error('Pick someone from the directory.');
        }
        return write([{set: a.ticketId, cells: {person: picked.id}}]);
      }
      if (!name.value.trim()) {
        throw new Error('Give the guest a name.');
      }
      const who = await knownGuest(p, {name: name.value.trim(), email: email.value.trim().toLowerCase()});
      if (who.id) {
        return write([{set: a.ticketId, cells: {person: who.id}}]);
      }
      return write([...guestEdits('g', who), {set: a.ticketId, cells: {person: '@g'}}]);
    },
    afterSave: () => toast('Ticket reassigned'),
  });
}

function removeEdits(a) {
  return [{delete: a.ticketId}, ...(a.extra || []).map(x => ({delete: x.id}))];
}

export async function removeTicket(p, a) {
  const what = a.status === 'Ticket' ? `Remove ${a.name}’s ticket to ${p.title}?` : `Take ${a.name} off the waitlist for ${p.title}?`;
  if (!confirm(what)) {
    return;
  }
  await saved(removeEdits(a), a.status === 'Ticket' ? 'Ticket removed' : 'Off the waitlist');
}

export async function givePlace(p, a) {
  const n = a.quantity || 1;
  const payer = a.addedById || a.person;
  const places = n === 1 ? 'a ticket' : n + ' tickets';
  const billed = p.price ? `, billed to ${a.addedBy || a.name} at ${money(p.price)} each` : '';
  if (!confirm(`Give ${a.name} ${places} to ${p.title}${billed}? They come off the waitlist and are emailed their tickets.`)) {
    return;
  }
  const edits = removeEdits(a);
  edits.push(...paidPlace(p, payer, a.person, a.guestOf ? {guest_of: a.guestOf} : {}));
  for (const x of a.extra) {
    edits.push(...paidPlace(p, payer, x.person, {guest_of: a.person}));
  }
  await saved(edits, `${a.name} has ${places}`);
}

export function openAddTicket(p) {
  let paid = Boolean(p.price);
  const box = el('div', 'ticket-kind');
  const lead = el('p', 'form-lead');
  const guestOf = peoplePicker({placeholder: 'Search for an adult\u2026', allow: person => !isStudent(person)});
  const guestOfField = field('Guest of', guestOf.mount, 'Optional - who is bringing them. They get the note, and the ticket sits with their family to pass on. Blank means you.');
  const raise = p.capacity ? checkbox('Raise the capacity by one', true, `So this ticket takes none of the ${p.capacity} paid places.`) : null;
  const paidPanel = el('div');
  const invoice = peoplePicker({placeholder: 'Search for an adult\u2026', allow: person => !isStudent(person)});
  paidPanel.append(field('Invoice', invoice.mount, 'Who pays for it, and is emailed the ticket: the ticket holder, or a student\u2019s parent, unless you pick someone else. Blank, for a guest by name, bills you.'));
  const billTo = async person => {
    if (!person) {
      invoice.reset();
      return;
    }
    if (!isStudent(person)) {
      invoice.set(person);
      return;
    }
    const parent = relativesOf(person, 'parents')[0];
    if (!parent) {
      invoice.reset();
      return;
    }
    invoice.set(parent);
  };
  const show = () => {
    lead.textContent = paid
      ? `A ticket at the party\u2019s price, ${money(p.price)}, billed to whoever the Invoice picker names.`
      : 'A ticket at no charge - for a helper, a performer, a family you\u2019d like to treat. Nothing is billed.';
    guestOfField.hidden = paid;
    paidPanel.hidden = !paid;
    if (raise) {
      raise.wrap.hidden = paid;
    }
  };
  if (p.price) {
    const kind = segmented([{label: `Paid \u00b7 ${money(p.price)}`, value: 'paid'}, {label: 'Free', value: 'free'}], 'paid', v => {
      paid = v === 'paid';
      show();
    });
    box.append(kind.wrap);
  }
  box.append(lead, paidPanel);
  show();
  openAddSomeone(p, true, async picked => {
    let person = picked;
    try {
      person = picked.guest ? {...picked, ...await knownGuest(p, picked)} : picked;
    } catch (err) {
      toast(err.message);
      return;
    }
    const fresh = person.guest && !person.id;
    const edits = fresh ? guestEdits('g', person) : [];
    const holder = fresh ? '@g' : person.id;
    const host = person.guest && guestOf.person;
    const billed = invoice.person;
    if (paid) {
      edits.push(...paidPlace(p, billed ? billed.id : person.guest ? me().id : person.id, holder, person.guest ? {guest_of: me().id} : {}));
    } else {
      edits.push({insert: 'MEMBER', row: {group: p.id, person: holder, member: 'yes', added_by: me().id, added: sheetStamp(), note: 'Free ticket from the hosts', ...(person.guest ? {guest_of: host ? host.id : me().id} : {})}});
      if (raise && raise.input.checked) {
        edits.push({set: p.id, cells: {capacity: String(p.capacity + 1)}});
      }
    }
    await saved(edits, paid ? (billed ? `${person.name} has a ticket, invoiced to ${billed.name_show}` : `${person.name} has a ticket`)
      : host ? `${person.name} has a free ticket as ${host.name_show}’s guest` : `${person.name} has a free ticket`);
  }, {title: 'Add a ticket', foot: box, beside: raise && raise.wrap, hold: 'Add Ticket', onChoose: billTo, guestExtra: guestOfField});
}

export function openTicket(p, a) {
  const form = ticketForm(p, a);
  return openPersonCard(a, [{label: 'Ticket', icon: svg('ticket'), fields: form.fields}], form);
}

function ticketForm(p, a) {
  const fields = [];
  const facts = el('div', 'ticket-facts');
  const fact = (label, value) => {
    if (!value) {
      return;
    }
    const row = el('div', 'ticket-fact');
    row.append(el('span', 'ticket-fact-label', label), el('span', '', value));
    facts.append(row);
  };
  fact('Party', p.title);
  fact('Billed to', a.purchaserName ? `${a.purchaserName} (${a.purchaser})` : a.purchaser);
  fact('Price', a.price ? money(a.price) : 'Free');
  fact('Taken', a.added);
  fact('Added by', a.addedBy);
  if (a.status === 'Waitlist') {
    fact('Tickets asked for', String(a.quantity || 1));
  }
  fact('Note', a.note);
  fields.push(facts);
  if (a.status === 'Waitlist') {
    const card = el('div', 'appoint-card');
    const words = el('div', 'setting-text');
    words.append(el('div', 'setting-label', 'Give the places'), el('div', 'setting-hint', 'They come off the waitlist and hold the tickets, billed to whoever asked, and are emailed them.'));
    const n = a.quantity || 1;
    card.append(words, button(`Give ${n === 1 ? 'a ticket' : n + ' tickets'}`, 'ticket', 'button button-small', () => {
      closeModal();
      givePlace(p, a);
    }));
    fields.push(card);
  }
  if (a.status === 'Ticket') {
    const card = el('div', 'appoint-card');
    const words = el('div', 'setting-text');
    words.append(el('div', 'setting-label', 'Reassign this ticket'), el('div', 'setting-hint', 'Give it to someone else - a sibling, or another family it was resold to.'));
    card.append(words, button('Reassign', 'people', 'button button-secondary button-small', () => openReassign(p, a)));
    fields.push(card);
  }
  return {
    fields,
    onDelete: () => write(removeEdits(a)),
    deleteLabel: 'Remove',
    confirmDelete: `Remove ${a.name} from ${p.title}?`,
  };
}

function hostChips(initial) {
  const hosts = initial.map(h => ({...h}));
  const wrap = el('div');
  const list = el('div', 'chip-pick');
  const picker = peoplePicker({placeholder: 'Add a host from the directory…'});
  const paint = () => {
    list.replaceChildren();
    for (const h of hosts) {
      const chip = personChip(h, true);
      chip.title = 'Remove';
      chip.addEventListener('click', () => {
        hosts.splice(hosts.indexOf(h), 1);
        paint();
      });
      list.append(chip);
    }
  };
  const add = button('Add', 'plus', 'button button-secondary button-small', () => {
    const email = picker.value;
    if (!email || hosts.some(h => h.email === email)) {
      return;
    }
    const person = picker.person;
    if (!person) {
      return;
    }
    hosts.push({id: person.id, email, name: person.name_show, photoUrl: photoOf(person)});
    picker.reset();
    paint();
  });
  const row = el('div', 'guest-add');
  row.append(picker.mount, add);
  paint();
  list.classList.add('chip-pick-roomy');
  wrap.append(list, row);
  return {wrap, value: () => hosts.map(h => h.id)};
}

function today() {
  return sheetStamp().slice(0, 10);
}

function waitlistGroupEdits(ref, title, visibleTo, eligible) {
  const edits = [
    {insert: 'GROUP', as: 'wl', row: {kind: 'group', parent: ref, name: `${title} Waitlist`, status: 'open', listed: true, added_by: me().id, visible_to: visibleTo, members_visible_to: visibleTo}},
    {set: '@wl', cells: eligible ? {join: 'direct', eligible} : {join: 'direct'}},
    {set: ref, cells: {waitlist: '@wl'}},
  ];
  return edits;
}

function eligibleOf(t) {
  if (t.adults && !t.students) {
    return state.model.roleGroups.adults;
  }
  if (t.students && !t.adults && !t.parentTicket) {
    return state.model.roleGroups.students;
  }
  return '';
}

function whenCells(f) {
  return {start: f.start, end: f.end, all_day: Boolean(f.start) && f.start.length === 10};
}

function ticketCells(t) {
  if (!t.adults && !t.students) {
    throw new Error('Let adults, students, or both hold a ticket.');
  }
  return {
    price: t.price ? String(t.price) : '', unit: t.unit.trim(), capacity: t.capacity ? String(t.capacity) : '', minimum: t.minimum ? String(t.minimum) : '',
    join: t.ticketsOpen ? 'direct' : 'none', eligible: eligibleOf(t), parent_attendance: t.students ? t.attendance : '', parent_ticket_required: t.students && t.parentTicket,
    restriction: t.restriction.trim(),
  };
}

function changed(cells, row) {
  const out = {};
  for (const [k, v] of Object.entries(cells)) {
    const was = row[k] || '';
    const now = typeof v === 'boolean' ? (v ? 'Yes' : 'No') : v;
    if (now !== was && !(now === 'No' && was === '')) {
      out[k] = v;
    }
  }
  return out;
}

function hideEdits(p, hidden) {
  const shownTo = hidden ? '' : (celebration(p.celebration) || {row: {}}).row.visible_to || '';
  const edits = [{set: p.id, cells: {visible_to: shownTo}}];
  if (p.waitlistGroup) {
    edits.push({set: p.waitlistGroup, cells: {visible_to: shownTo, members_visible_to: shownTo}});
  }
  return edits;
}

function waitlistSwitch(p, on, eligible) {
  if (on && !p.waitlistGroup) {
    return waitlistGroupEdits(p.id, p.title, p.row.visible_to || '', eligible);
  }
  if (!on && p.waitlistGroup) {
    if (p.waitlisted.length) {
      throw new Error('People are waiting: give them places or take them off the waitlist before turning it off.');
    }
    return [{set: p.id, cells: {waitlist: ''}}, {delete: p.waitlistGroup}];
  }
  return [];
}

function hostEdits(p, ids) {
  const edits = [];
  for (const id of ids) {
    if (!p.hostRows.some(m => m.person === id)) {
      edits.push({insert: 'MEMBER', row: {group: p.row.managed_by, person: id, member: 'yes'}});
    }
  }
  for (const m of p.hostRows) {
    if (!ids.includes(m.person)) {
      edits.push({delete: m.id});
    }
  }
  return edits;
}

function parentOf(celebrationId, categoryId) {
  return categoryId || celebrationId;
}

async function hostParty(f, t, curates) {
  const c = celebration(f.celebration);
  const under = f.category ? category(f.category).row : c.row;
  const hidden = curates && f.status === 'Hidden';
  const cells = {
    kind: 'party', parent: under.id, name: f.title.trim(), subtitle: f.subtitle.trim(), description: f.description.trim(), slug: f.prettyId.trim().toLowerCase(),
    location: f.location.trim(), address_override: f.address.trim(), ...whenCells(f), ...ticketCells(t),
    status: curates && f.status !== 'Pending' ? 'open' : 'pending', listed: true, added_by: me().id, added: today(),
    visible_to: hidden ? '' : under.visible_to || '', members_visible_to: under.members_visible_to || '',
  };
  for (const k of Object.keys(cells)) {
    if (cells[k] === '' || cells[k] === false) {
      delete cells[k];
    }
  }
  const edits = [
    {insert: 'GROUP', as: 'p', row: cells},
    {insert: 'GROUP', as: 'm', row: {kind: 'group', name: `${cells.name} Managers`, status: 'open', added_by: me().id}},
    {set: '@m', cells: {managed_by: '@m'}},
    ...f.hostIds.map(id => ({insert: 'MEMBER', row: {group: '@m', person: id, member: 'yes'}})),
    {set: '@p', cells: {managed_by: '@m'}},
  ];
  if (t.waitlist) {
    edits.push(...waitlistGroupEdits('@p', cells.name, cells.visible_to || '', cells.eligible || ''));
  }
  const ids = await write(edits);
  return ids.result[0];
}

function partyEdits(p, f, curates) {
  const edits = [];
  const cells = changed({
    name: f.title.trim(), subtitle: f.subtitle.trim(), description: f.description.trim(), slug: f.prettyId.trim().toLowerCase(),
    location: f.location.trim(), address_override: f.address.trim(), ...whenCells(f),
  }, p.row);
  if (curates) {
    const parent = parentOf(f.celebration, f.category);
    if (parent !== p.row.parent) {
      cells.parent = parent;
    }
    if (f.status === 'Open' && p.status === 'Pending') {
      cells.status = 'open';
    }
    if (f.status === 'Pending' && p.status !== 'Pending') {
      cells.status = 'pending';
    }
  }
  if (Object.keys(cells).length) {
    edits.push({set: p.id, cells});
  }
  if (curates && (f.status === 'Hidden') !== (p.status === 'Hidden')) {
    edits.push(...hideEdits(p, f.status === 'Hidden'));
  }
  edits.push(...hostEdits(p, f.hostIds));
  return edits;
}

function withAI(box, facts) {
  const wrap = el('div');
  wrap.append(box, writeWithAI(box, '/api/do/describe-event', facts));
  return wrap;
}

export function openParty(p) {
  const adding = !p;
  const user = me();
  const title = text(p ? p.title : '', {required: true, maxLength: 40, placeholder: 'Fondue & Fort Night'});
  const subtitle = text(p ? p.subtitle : '', {maxLength: 60, placeholder: 'Sweet & Savory Fondue, plus Build-Your-Own Fort'});
  const description = textarea(p ? p.row.description || '' : '', 5);
  description.placeholder = 'Everything a guest should know about the party';
  const pretty = text(p ? p.prettyId : '', {maxLength: 40, placeholder: 'fondue'});
  const prettyHint = el('small', '', '');
  const paintPretty = () => {
    const v = pretty.value.trim().toLowerCase();
    prettyHint.textContent = v ? `${location.origin}/g/${v}` : 'Lower-case letters, digits and hyphens; optional. Without one the party lives at /g/{id}.';
  };
  pretty.addEventListener('input', paintPretty);
  paintPretty();
  const prettyField = field('Friendly address', pretty);
  prettyField.append(prettyHint);
  const curates = allows('celebrate.curate');
  const basics = [
    field('Title (the “fun” title)', title, 'Up to 40 characters, so it fits a flyer.', true),
    field('Subtitle (a short, obvious description)', subtitle, 'Up to 60 characters: what you’ll actually do.'),
    field('Description', withAI(description, () => ({
      kind: 'party', title: title.value, subtitle: subtitle.value, when: start.value() || '', where: [place.value, address.value].filter(Boolean).join(', '),
    })), 'Markdown works: **bold**, *italic*, - a list, [words](https://a.link). The first paragraph is the card’s summary; a line "> [!chip] Adults" puts a chip above the title, and "> [!note] 📣 Good to know" starts a tinted callout.'),
  ];
  const share = p ? sharePicker(p, () => title.value) : null;
  if (share) {
    basics.push(share.wrap);
  }

  const start = whenPickers('Starts', p ? p.start : '', null, 'No start time');
  const end = whenPickers('Ends', p ? p.end : '', null, 'No end time');
  const whenWrap = el('div', 'field-when');
  whenWrap.append(start.wrap, end.wrap);
  // Named place, not location: window.location is what the address hint
  // under the friendly-address field reads.
  const place = text(p ? p.location : '', {maxLength: 120, placeholder: heliosPlace});
  const address = addressSuggest(text(p ? p.row.address_override || '' : '', {maxLength: 200, placeholder: heliosAddressLine}));
  const when = [
    field('When', whenWrap),
    field('Where, in words', place, 'Shown to everyone: the neighborhood or the venue, not the street.'),
    field('Street address', address, 'Shown only to signed-in Helios members, with a map link.'),
  ];

  const tickets = adding ? ticketFields(null, curates) : null;

  const initialHosts = p ? p.hostPeople : [{id: user.id, email: user.email, name: user.name, photoUrl: user.photoUrl}];
  const hostIds = hostChips(initialHosts);
  const hosts = [
    field('Who runs it', hostIds.wrap, 'These people can edit the party and see who is coming, and the page names them as its hosts. Click a face to remove it.'),
  ];

  const panels = [
    {label: 'Basics', icon: svg('party'), fields: basics},
    {label: 'When & where', icon: svg('calendar'), fields: when},
    ...(tickets ? [{label: 'Tickets', icon: svg('ticket'), fields: tickets.fields}] : []),
    {label: 'Hosts', icon: svg('people'), fields: hosts},
  ];
  let status = null;
  let celebrationPick = null;
  let category = null;
  if (curates) {
    status = select([{label: 'Open', value: 'Open'}, {label: 'Pending approval', value: 'Pending'}, {label: 'Hidden', value: 'Hidden'}], p ? p.status : 'Open');
    const shownCelebration = p ? p.celebration : (currentCelebration() || {}).id;
    celebrationPick = select(state.model.celebrations.map(c => ({label: celebrationLabel(c), value: c.id})), shownCelebration);
    category = select([], '');
    const paintCategories = () => {
      const was = category.value || (p ? p.category : '');
      category.replaceChildren(new Option('No category', ''), ...categoriesOf(celebrationPick.value).map(c => new Option(c.title, c.id)));
      category.value = categoriesOf(celebrationPick.value).some(c => c.id === was) ? was : '';
    };
    celebrationPick.addEventListener('change', paintCategories);
    paintCategories();
    panels.push({label: 'Admin', icon: svg('shield'), fields: [
      prettyField,
      field('Status', status, 'Open is listed for everyone; Pending waits for approval; Hidden is parked.'),
      field('Celebration', celebrationPick, 'Which year the party belongs to.'),
      field('Category', category, 'For the filter on the parties page.'),
    ]});
  }
  const intro = adding && !curates ? [el('p', 'form-lead', 'Thank you for hosting! The celebration committee will review your party before it is listed.')] : [];
  const fields = () => ({
    title: title.value, subtitle: subtitle.value, description: description.value, hostIds: hostIds.value(),
    start: start.value(), end: end.value(), location: place.value, address: address.value, prettyId: pretty.value,
    status: curates ? status.value : '', celebration: curates ? celebrationPick.value : state.model.latest, category: curates ? category.value : '',
  });
  let made = '';
  openModal(adding ? 'Donate a Party' : `Edit ${p.title}`, [...intro, tabbedFields(panels)], {
    wide: true,
    saveLabel: adding ? (curates ? 'Add Party' : 'Submit for Approval') : 'Save',
    submit: async () => {
      const f = fields();
      if (!f.hostIds.length) {
        throw new Error('A party needs at least one host.');
      }
      if (adding) {
        made = await hostParty(f, tickets.values(), curates);
        return made;
      }
      await saveSharePicture(p, share.value());
      const edits = partyEdits(p, f, curates);
      return edits.length ? write(edits) : null;
    },
    afterSave: () => {
      const saved = party(adding ? made : p.id);
      if (saved) {
        navigate(partyPath(saved));
        if (adding && !curates) {
          toast('Submitted - an admin will review it');
        }
      }
    },
    onDelete: p && curates ? () => write(deleteEdits(p)) : null,
    confirmDelete: p ? `Delete ${p.title}? This cannot be undone.` : '',
    afterDelete: () => navigate(partiesPath()),
  });
}

function deleteEdits(p) {
  if (p.attendees.length || p.waitlisted.length) {
    throw new Error('Remove its tickets and waitlist first, or hide it instead.');
  }
  const edits = [];
  if (p.image) {
    edits.push({delete: p.image});
  }
  if (p.waitlistGroup) {
    edits.push({set: p.id, cells: {waitlist: ''}}, {delete: p.waitlistGroup});
  }
  for (const answers of [p.row.rsvp_yes, p.row.rsvp_no].filter(Boolean)) {
    edits.push({set: p.id, cells: {[answers === p.row.rsvp_yes ? 'rsvp_yes' : 'rsvp_no']: ''}}, {delete: answers});
  }
  edits.push({delete: p.id});
  return edits;
}

function ticketFields(p, saleSwitches) {
  const price = text(p ? p.price : '', {type: 'number', min: 0, step: '0.01', required: true, placeholder: '65'});
  const unit = text(p ? p.unit : '', {maxLength: 40, placeholder: 'person, adult, child, family'});
  const capacity = text(p && p.capacity ? p.capacity : '', {type: 'number', min: 1, step: 1, placeholder: 'Leave blank for no limit'});
  const minimum = text(p && p.minimum ? p.minimum : '', {type: 'number', min: 1, step: 1, placeholder: 'Leave blank for none'});
  const ticketsOpen = checkbox('Tickets on sale', p ? p.ticketsOpen : true, 'When off, the party is listed but doesn’t sell tickets.');
  const waitlist = checkbox('Take a waitlist when full', p ? p.waitlist : true, 'When on, a full party shows Sold Out and allows a waitlist.');
  const adults = checkbox('Adults', p ? p.adults : true, 'Parents and staff can hold a ticket.');
  const students = checkbox('Students', p ? p.students : true, 'Students can hold a ticket.');
  const restriction = text(p ? p.row.restriction || '' : '', {maxLength: 40, placeholder: 'Ages 6–10, Grades 3–5, 21 and over'});
  let stay = (p && p.parentAttendance) || 'welcome';
  let parentPays = p && p.parentTicket ? 'ticket' : 'included';
  const parentPick = segmented([{label: 'Parent included in the ticket', value: 'included'}, {label: 'Parent needs a ticket too', value: 'ticket'}], parentPays, v => {
    parentPays = v;
    paintSummary();
  });
  const stayPick = segmented([{label: 'Drop-off only', value: 'dropoff'}, {label: 'Parents welcome', value: 'welcome'}, {label: 'Parent required', value: 'required'}], stay, v => {
    stay = v;
    paintStay();
    paintSummary();
  });

  const autoUnits = ['', 'person', 'adult', 'child'];
  const paintUnit = () => {
    if (!autoUnits.includes(unit.value.trim().toLowerCase())) {
      return;
    }
    const a = adults.input.checked;
    const s = students.input.checked;
    unit.value = a && !s ? 'adult' : s && !a ? 'child' : 'person';
  };
  const priceInput = el('div', 'tix-money');
  priceInput.append(el('span', 'tix-money-sign', '$'), price);
  const summary = el('div', 'tix-price-summary');
  function paintSummary() {
    const per = unit.value.trim() || 'ticket';
    const cost = Number(price.value || 0);
    const line = price.value === '' ? `$… per ${per}` : cost ? `${money(cost)} per ${per}` : 'Free';
    const room = Number(capacity.value || 0);
    const least = Number(minimum.value || 0);
    const a = adults.input.checked;
    const s = students.input.checked;
    const limit = restriction.value.trim();
    const pays = parentPays === 'ticket' ? 'the parent needs a ticket of their own' : 'the parent is included with the child’s ticket';
    const parents = {
      dropoff: 'Drop-off only: parents don’t stay.',
      welcome: `Parents are welcome to stay or drop off; a parent who stays ${parentPays === 'ticket' ? 'needs a ticket of their own' : 'is included with the child’s ticket'}.`,
      required: `A parent is required (this is not drop-off), and ${pays}.`,
    };
    const notes = [
      (room ? `Up to ${room} tickets` : 'No limit on tickets') + (least ? `; it goes ahead once ${least} are sold.` : '.'),
      (a && s ? 'Adults and students' : a ? 'Adults only' : s ? 'Students only' : 'Nobody can come yet') + (limit ? ` · ${limit}` : ''),
      s ? parents[stay] : '',
    ].filter(Boolean);
    summary.replaceChildren(el('div', 'tix-price-line', line), ...notes.map(n => el('div', 'tix-price-note', n)));
  }
  for (const input of [price, unit, capacity, minimum, restriction]) {
    input.addEventListener('input', paintSummary);
  }
  paintUnit();
  const priceBox = el('div', 'tix-price');
  priceBox.append(field('Price per ticket', priceInput, p && p.raised > 0 ? 'Tickets already bought keep the price they were bought at.' : '', true), summary);

  unit.setAttribute('list', 'tix-units');
  const units = el('datalist');
  units.id = 'tix-units';
  for (const word of ['Adult', 'Child', 'Person', 'Family']) {
    const option = el('option');
    option.value = word;
    units.append(option);
  }
  const unitBox = el('div', 'tix-icon-input');
  unitBox.append(svg('person'), unit, units);

  const iconLabel = (icon, words) => {
    const label = el('span', 'tix-label');
    label.append(svg(icon), el('span', '', words));
    return label;
  };
  const counts = el('div', 'tix-counts');
  counts.append(
    field(iconLabel('ticket', 'Ticket capacity'), capacity, 'Total number of tickets you can sell.'),
    field(iconLabel('people', 'Minimum to hold the party'), minimum, 'The party goes ahead only with at least this many tickets sold.'),
  );

  const saleRow = (icon, box) => {
    box.wrap.classList.add('tix-row');
    box.wrap.prepend(svg(icon));
    return box.wrap;
  };
  const sale = el('div', 'tix-sale');
  sale.append(saleRow('tag', ticketsOpen), saleRow('people', waitlist));

  const parentRow = el('div', 'tix-stay-row');
  parentRow.append(el('div', 'tix-stay-title', 'Does the parent pay?'), parentPick.wrap);
  const stayBox = el('div', 'tix-stay');
  stayBox.append(el('div', 'tix-stay-title', 'Parent attendance'), stayPick.wrap, parentRow);
  function paintStay() {
    stayBox.hidden = !students.input.checked;
    parentRow.hidden = stay === 'dropoff';
  }
  for (const box of [adults, students]) {
    box.input.addEventListener('change', () => {
      paintStay();
      paintUnit();
      paintSummary();
    });
  }
  paintStay();
  paintSummary();
  const who = el('div', 'tix-who');
  who.append(el('div', 'field-group-label', 'Who can come'), adults.wrap, students.wrap,
    field('Other limits', restriction, 'Optional, shown on the party: an age, a grade, anything else.'), stayBox);

  return {
    fields: [
      priceBox,
      field('One ticket covers', unitBox, 'e.g. Adult, Child, or a description like “Family (up to 4)”.'),
      counts, ...(saleSwitches ? [sale] : []), who,
    ],
    values: () => ({
      unit: unit.value, price: Number(price.value || 0), capacity: Number(capacity.value || 0), minimum: Number(minimum.value || 0),
      ticketsOpen: ticketsOpen.input.checked, waitlist: waitlist.input.checked, adults: adults.input.checked,
      students: students.input.checked, attendance: stay, parentTicket: stay !== 'dropoff' && parentPays === 'ticket',
      restriction: restriction.value,
    }),
  };
}

export function openTickets(p) {
  const tickets = ticketFields(p, true);
  openModal(`Edit tickets for ${p.title}`, tickets.fields, {
    submit: () => {
      const t = tickets.values();
      const wanted = ticketCells(t);
      const cells = changed(wanted, p.row);
      const edits = [...(Object.keys(cells).length ? [{set: p.id, cells}] : []), ...waitlistSwitch(p, t.waitlist, wanted.eligible)];
      if (cells.eligible !== undefined && p.waitlistGroup) {
        edits.push({set: p.waitlistGroup, cells: {eligible: cells.eligible}});
      }
      return edits.length ? write(edits) : null;
    },
  });
}

export async function savePartyFields(p, changes) {
  try {
    if (changes.image !== undefined) {
      if (changes.image) {
        await setPicture(p.id, changes.image, p.image);
      } else if (p.image) {
        await write([{delete: p.image}]);
      }
    }
    if (changes.flyer) {
      await postFlyer(p.id, changes.flyer);
    } else if (changes.flyer !== undefined) {
      await write([{set: p.id, cells: {flyer_original: ''}}]);
    }
    await load();
  } catch (err) {
    toast(err.message);
  }
}

export async function setPartyStatus(p, status) {
  await saved(status === 'Open' ? [{set: p.id, cells: {status: 'open'}}] : hideEdits(p, true), status === 'Open' ? `${p.title} is open` : `${p.title} is hidden`);
}

export async function openContacts(p) {
  await listed();
  const signUps = [...p.attendees, ...p.waitlisted].map(a => ({a, relation: ''}));
  const relations = new Set();
  const firstName = a => (a.name || a.email).split(' ')[0];
  const follows = {Parents: ['parents', 'Parent'], Children: ['children', 'Child'], Siblings: ['siblings', 'Sibling']};
  const familyOf = r => {
    const info = known(r.a.email);
    if (!info) {
      return [];
    }
    const out = [];
    for (const [relation, [path, as]] of Object.entries(follows)) {
      if (!relations.has(relation)) {
        continue;
      }
      for (const q of relativesOf(info, path).filter(emailOf)) {
        out.push({a: {email: emailOf(q), name: q.name_show}, relation: `${as} of ${firstName(r.a)}`});
      }
    }
    return out;
  };
  const titleOf = r => {
    const info = known(r.a.email);
    if (!info) {
      return r.relation ? '' : 'Guest';
    }
    if (isStudent(info)) {
      return gradeOf(info) || 'Student';
    }
    return [isParent(info) ? 'Parent' : '', isStaff(info) ? 'Staff' : ''].filter(Boolean).join(', ');
  };
  const mailLink = e => {
    const link = el('a', 'contact-email', e);
    link.href = `mailto:${e}`;
    return link;
  };
  const statusOf = a => {
    if (a.status === 'Waitlist') {
      return `${a.status} (${a.quantity || 1})`;
    }
    if (a.status === 'Ticket' && !a.price) {
      return 'Free ticket';
    }
    return a.status || '';
  };
  const columns = [
    {label: 'Name', get: r => r.a.name || r.a.email || ''},
    {label: 'Title', get: titleOf},
    {label: 'Description', get: r => r.relation || r.a.line || ''},
    {label: 'Email', get: r => r.a.email || '', show: r => (r.a.email ? mailLink(r.a.email) : '')},
    {label: 'Status', get: r => statusOf(r.a)},
    ...(p.invited ? [{label: 'RSVP', get: r => ({yes: 'Yes', maybe: 'Maybe', no: 'No', none: 'No RSVP yet'})[r.a.rsvp] || ''}] : []),
    {label: 'Purchaser', get: r => r.a.purchaserName || r.a.purchaser || ''},
    {label: 'Purchaser Email', get: r => r.a.purchaser || '', show: r => (r.a.purchaser ? mailLink(r.a.purchaser) : '')},
    {label: 'Note', get: r => r.a.note || ''},
  ];
  const holder = el('div');
  const count = el('span', 'contact-count');
  const paint = () => {
    const seen = new Set(signUps.map(r => r.a.email).filter(Boolean));
    const rows = [...signUps];
    for (const r of signUps) {
      for (const k of familyOf(r)) {
        if (!seen.has(k.a.email)) {
          seen.add(k.a.email);
          rows.push(k);
        }
      }
    }
    holder.replaceChildren(rows.length ? dataGrid({columns, rows}).wrap : el('div', 'panel-empty', 'Nobody is coming yet.'));
    count.textContent = `${rows.length} ${rows.length === 1 ? 'person' : 'people'}`;
  };
  const tools = el('div', 'contact-tools');
  tools.append(count, familyDropdown(['Parents', 'Children', 'Siblings'], relations, paint));
  paint();
  openModal(`Who’s coming to ${p.title}`, [tools, holder], {wide: 'table'});
}

async function invitationAt(address) {
  const g = await invitationRow(decodeURIComponent((address.trim().match(/\/g\/([^/?#]+)/) || [])[1] || address.trim()));
  if (!g || !g.theme) {
    throw new Error('There’s no Gather invitation you can see at that link.');
  }
  return g;
}

function publicEdits(g) {
  if (g.visible_to === state.model.everyone) {
    return [];
  }
  if (!confirm(`${g.name} isn’t public: only the people on its list can open it. A celebration’s invitation is public, so anyone with the link can see it and RSVP. Make it public?`)) {
    throw new Error('A celebration’s invitation has to be public.');
  }
  return [{set: g.id, cells: {visible_to: state.model.everyone}}];
}

async function myInvitations() {
  const columns = '(order start desc) (columns name start path)';
  const gathered = `${gatherInvitation} (!= status "closed")`;
  const a = await queries({
    hosting: `(from GROUP (where ${gathered} (in managed_by (select EFFECTIVE_MEMBER.group (= person @viewer)))) ${columns})`,
    invited: `(from GROUP (where ${gathered} (in id (select EFFECTIVE_MEMBER.group ${mineOrHousehold}))) ${columns})`,
  });
  const linked = new Set(state.model.celebrations.map(c => c.invitation).filter(Boolean));
  const hosting = rowsOf(a.hosting, 'GROUP').map(g => ({...g, hosting: true}));
  const invited = rowsOf(a.invited, 'GROUP').filter(g => !hosting.some(h => h.id === g.id));
  return [...hosting, ...invited].filter(g => !linked.has(g.id));
}

function fillInvitationChoices(box, list, address) {
  box.replaceChildren();
  if (!list.length) {
    box.append(el('p', 'hint', 'None of your Gather invitations is waiting for a celebration. Paste a link below.'));
    return;
  }
  for (const g of list) {
    const choice = el('button', 'invite-choice');
    choice.type = 'button';
    choice.append(svg('mail'), el('span', 'invite-choice-name', g.name), el('span', 'invite-choice-line', [dayWords({start: g.start || ''}, true), g.hosting ? 'Hosting' : 'Invited'].join(' · ')));
    choice.addEventListener('click', () => {
      address.value = appOrigin('gather') + g.path;
      for (const other of box.children) {
        other.classList.toggle('is-on', other === choice);
      }
    });
    box.append(choice);
  }
}

function openNewCelebration() {
  const address = text('', {required: true, maxLength: 300, placeholder: 'https://gather.heliosian.com/g/earthlings'});
  const choices = el('div', 'invite-choices');
  choices.append(el('p', 'hint', 'Looking for your invitations…'));
  myInvitations().then(list => fillInvitationChoices(choices, list, address), err => {
    choices.replaceChildren(el('p', 'hint', 'Couldn’t load your invitations: ' + err.message));
  });
  const hosting = checkbox('Takes parties', true, 'Anyone may host a party under it, which waits for an admin’s approval, until its date has passed. Off, only admins add parties.');
  openModal('Add a celebration', [
    field('Your Gather invitations', choices, 'Pick one, or paste the link to another below. Its name, date, place and everything else come from there, and follow it when it changes.'),
    field('Gather invitation link', address, '', true),
    hosting.wrap,
  ], {
    submit: async () => {
      const top = state.model.top;
      if (!top) {
        throw new Error('There is no Celebrate category to file a celebration under.');
      }
      const g = await invitationAt(address.value);
      const slug = [g.slug || 'celebration', (g.start || '').slice(0, 4)].filter(Boolean).join('-');
      const opened = publicEdits(g);
      await write([{insert: 'GROUP', row: {
        kind: 'celebration', parent: top.id, status: 'open', added_by: me().id, visible_to: top.visible_to || '', members_visible_to: top.members_visible_to || '',
        name: g.name, slug, invitation: g.id, adding: hosting.input.checked ? 'approval' : '',
      }}, ...opened]);
    },
  });
}

export function openCelebration(c) {
  if (!c) {
    openNewCelebration();
    return;
  }
  const loading = id => (id ? [{label: 'Loading…', value: id}] : []);
  const invitation = select([{label: 'None', value: ''}, ...loading(c.invitation)], c.invitation);
  invitation.disabled = !state.model.admin;
  const themeOptions = [{label: 'The invitation’s', value: ''}];
  const theme = select([...themeOptions, ...loading(c.row.theme)], c.row.theme || '');
  queries({
    invites: `(from GROUP (where ${gatherInvitation} (!= status "closed")) (order start desc) (columns name))`,
    themes: '(from THEME (where (or (blank added_by) (= added_by @viewer))) (order name asc) (columns key name))',
  }).then(a => {
    fillSelect(invitation, [{label: 'None', value: ''}, ...rowsOf(a.invites, 'GROUP').map(g => ({label: g.name, value: g.id}))], invitation.value);
    themeOptions.push(...rowsOf(a.themes, 'THEME').map(t => ({label: t.name, value: t.id})));
    fillSelect(theme, themeOptions, theme.value);
  }, err => toast('Couldn’t load the invitations and themes: ' + err.message));
  const themeRow = el('div', 'celebration-theme');
  themeRow.append(theme, button('Upload a theme', 'upload', 'button button-secondary button-small', () => themeUpload(postTheme, id => {
    if (!themeOptions.some(o => o.value === id)) {
      themeOptions.push({label: themeOf(id).name, value: id});
      fillSelect(theme, themeOptions, id);
    }
    theme.value = id;
  })));
  const code = text(c.code, {required: true, maxLength: 40, placeholder: 'SC-2027'});
  const title = text(c.title, {required: true, maxLength: 120, placeholder: 'Helios Spring Celebration 2027'});
  const subtitle = text(c.subtitle, {maxLength: 120, placeholder: 'The theme'});
  const start = whenPickers('Starts', c.start, null, 'No start time');
  const end = whenPickers('Ends', c.end, null, 'No end time');
  const whenWrap = el('div', 'field-when');
  whenWrap.append(start.wrap, end.wrap);
  const place = text(c.location, {maxLength: 120});
  const address = text(c.row.address_override || '', {maxLength: 200});
  const description = textarea(c.description, 4);
  const hosting = checkbox('Takes parties', c.adding === 'approval', 'Anyone may host a party under it, which waits for an admin’s approval, until its date has passed. Off, only admins add parties.');
  const onSale = checkbox('Tickets are on sale', !c.salesClosed, 'Turn this off to close ticket sales and waitlist requests for families. Party hosts and admins can still add attendees.');
  const image = imagePicker(c.image, c.imageUrl, {dropzone: true, query: () => title.value, label: 'Banner image', hint: 'The background of the banner across the top of the parties page.'});
  const share = sharePicker(c, () => title.value);
  const own = el('div', 'celebration-own');
  own.append(
    field('Title', title, 'The banner’s big line: "Helios Spring Celebration 2026".', true),
    field('Subtitle', subtitle, 'The banner’s small line above it: the theme.'),
    field('When', whenWrap), field('Where', place), field('Address', address),
    field('Description', description, 'Markdown works. Each link in it, like [Learn More](https://celebrate.heliosschool.org), is a button on the banner; Add to Calendar is there while the celebration is still to come.'),
    image.wrap, share.wrap,
  );
  const showOwn = () => {
    own.hidden = Boolean(invitation.value);
    title.required = !invitation.value;
  };
  invitation.addEventListener('change', showOwn);
  showOwn();
  openModal(`Edit ${c.title}`, [
    field('Code', code, 'Short and unique, like SC-2027: the celebration’s address on the site.', true),
    field('Invitation', invitation, 'The Gather invitation it is drawn from: its name, date and place, its card and pages, RSVPs and who\u2019s coming, in its design. Its invitation mail sends families here to answer. None draws it from the fields below.'),
    field('Site theme', themeRow, 'What Celebrate is dressed in on this celebration’s pages: the backdrop, sidebar, colors and heading font. The invitation’s card keeps its own design.'),
    own, onSale.wrap, hosting.wrap,
  ], {
    submit: async () => {
      await saveSharePicture(c, share.value());
      const cells = {
        slug: code.value.trim().toLowerCase(), adding: hosting.input.checked ? 'approval' : '', sales_closed: !onSale.input.checked, invitation: invitation.value, theme: theme.value,
        ...(invitation.value ? {} : {
          name: title.value.trim(), subtitle: subtitle.value.trim(), ...whenCells({start: start.value(), end: end.value()}),
          location: place.value.trim(), address_override: address.value.trim(), description: description.value.trim(),
        }),
      };
      const diff = changed(cells, c.row);
      const opened = diff.invitation ? publicEdits(await invitationRow(diff.invitation)) : [];
      if (Object.keys(diff).length) {
        await write([{set: c.id, cells: diff}, ...opened]);
      }
      if (invitation.value) {
        return;
      }
      const picked = image.value();
      if (picked && picked !== c.image) {
        await setPicture(c.id, picked, c.image);
      } else if (!picked && c.image) {
        await write([{delete: c.image}]);
      }
    },
    onDelete: state.model.admin ? () => write([...(c.image ? [{delete: c.image}] : []), {delete: c.id}]) : null,
    confirmDelete: `Delete ${c.title}? Only a celebration with no parties or categories can be deleted.`,
  });
}

function sharePicker(x, query) {
  return imagePicker(x.sharePicture, x.sharePictureUrl, {
    dropzone: true, plain: true, query, label: 'Link preview picture',
    hint: 'What a link to it shows when shared in a message or post, cropped to a wide 1200 × 630. None draws the preview from its details.',
  });
}

async function saveSharePicture(x, picked) {
  if (picked === x.sharePicture) {
    return;
  }
  if (picked) {
    await postSharePicture(x.id, picked);
    return;
  }
  await write([{set: x.id, cells: {share_picture_original: ''}}]);
}

function settingEdit(key, value) {
  const row = state.model.settingRows.find(s => s.key === key);
  return row ? {set: row.id, cells: {value}} : {insert: 'SETTING', row: {app: 'celebrate', key, value}};
}

export function openCategory(c, celebrationId, after) {
  const input = text(c ? c.title : '', {required: true, maxLength: 120});
  const under = celebration(celebrationId);
  openModal(c ? 'Rename category' : `Add a category to ${under.title}`, [field('Title', input, '', true)], {
    submit: () => {
      if (c) {
        return write([{set: c.id, cells: {name: input.value.trim()}}]);
      }
      const last = categoriesOf(celebrationId).at(-1);
      return write([{insert: 'GROUP', row: {
        kind: 'category', parent: celebrationId, name: input.value.trim(), status: 'open', listed: true, added_by: me().id,
        order: keyBetween(last ? last.order : undefined, undefined), visible_to: under.row.visible_to || '', members_visible_to: under.row.members_visible_to || '',
      }}]);
    },
    afterSave: after,
    onDelete: c ? () => write([{delete: c.id}]) : null,
    confirmDelete: c ? `Delete the category ${c.title}? Only one with no parties filed under it can be deleted.` : '',
    afterDelete: after,
  });
}

export function openSettings() {
  const s = state.model.settings;
  const intro = textarea(s.partiesIntro, 3);
  const note = textarea(s.ticketNote, 4);
  openModal('Settings', [
    field('Parties intro', intro, 'The line under the parties page heading.'),
    field('Ticket note', note, 'Shown on the ticket form: how invoicing works, the refund policy.'),
  ], {
    submit: () => write([settingEdit('Parties Intro', intro.value.trim()), settingEdit('Ticket Note', note.value.trim())]),
  });
}

function pageDestinations(c, page) {
  const base = `/celebrations/${encodeURIComponent(c.code)}`;
  const out = c.pages.filter(p => !page || p.id !== page.id).map(p => [p.title, `${base}/${p.slug}`]);
  if (c.inv) {
    out.push(['Invitation', base], ['RSVP', base + '/rsvp'], ['Parties', base + '/parties']);
  } else {
    out.push(['Parties', base]);
  }
  out.push(['Photos', base + '/photos'], ['Donate a Party (/host)', '/host']);
  return out;
}

function siteLink(href) {
  return /^https?:\/\/\S+$/.test(href) || sitePath.test(href);
}

const buttonLinkHelp = 'Use a site path like /parties or a link starting with http:// or https://.';

function linkPick(c, page, current, hint = '') {
  const where = el('select');
  for (const [label, path] of pageDestinations(c, page)) {
    where.append(new Option(label, path));
  }
  where.append(new Option('Another link…', ''));
  const url = text('', {placeholder: '/parties or https://…'});
  const urlField = field('Link', url, hint);
  if (current) {
    const known = [...where.options].some(o => o.value === current);
    where.value = known ? current : '';
    url.value = known ? '' : current;
  }
  urlField.hidden = where.value !== '';
  where.addEventListener('change', () => {
    urlField.hidden = where.value !== '';
  });
  return {fields: [field('Goes to', where), urlField], href: () => where.value || url.value.trim()};
}

function insertLines(body, kind, lines) {
  const at = body.selectionStart ?? body.value.length;
  const before = body.value.slice(0, at);
  const after = body.value.slice(at);
  const row = new RegExp(`> \\[!${kind}\\][^\\n]*\\n$`).test(before);
  const gap = !before || row || before.endsWith('\n\n') ? '' : before.endsWith('\n') ? '\n' : '\n\n';
  const tail = !after || after.startsWith('\n') || new RegExp(`^> \\[!${kind}\\]`).test(after) ? '\n' : '\n\n';
  body.value = before + gap + lines.join('\n') + tail + after;
  body.dispatchEvent(new Event('input', {bubbles: true}));
}

async function insertPageSales(body, c) {
  const a = await queries({sold: `(from GROUP (where (= parent ${JSON.stringify(c.inv.id)}) (in kind "ticket" "item") (= status "open")) (order order asc) (columns kind name price sales_closed))`});
  const picks = rowsOf(a.sold, 'GROUP').sort((x, y) => (x.kind === 'item') - (y.kind === 'item')).map(sold => ({
    sold, check: checkbox(sold.name, false, [sold.kind === 'ticket' ? 'Ticket' : 'Add-on', sold.price ? `$${sold.price}` : '', sold.sales_closed === 'Yes' ? 'Off sale: it won’t show until you turn it on.' : ''].filter(Boolean).join(' · ')),
  }));
  const status = el('small', 'describe-status');
  const form = el('div');
  const actions = el('div', 'modal-actions');
  let shut = () => {};
  if (picks.length) {
    form.append(...picks.map(p => p.check.wrap));
    actions.append(button('Insert', 'plus', 'button', () => {
      const chosen = picks.filter(p => p.check.input.checked);
      if (!chosen.length) {
        status.classList.add('error');
        status.textContent = 'Tick at least one.';
        return;
      }
      insertLines(body, '(addon|ticket)', chosen.map(p => `> [!${p.sold.kind === 'ticket' ? 'ticket' : 'addon'}] [${p.sold.name.replace(/[[\]]/g, '')}](${p.sold.id})`));
      shut();
      body.focus();
    }), status);
    form.append(actions);
  } else {
    form.append(el('p', 'hint', 'This invitation has no tickets or add-ons yet. Add them in Edit Tickets on Gather.'));
  }
  ({shut} = popup('Insert tickets or add-ons', form));
}

function insertPageButton(body, c, page) {
  const words = text('', {required: true, maxLength: 60, placeholder: 'Get tickets'});
  const pick = linkPick(c, page, '', 'Replace each closing parenthesis with %29.');
  const status = el('small', 'describe-status');
  const form = el('div');
  const actions = el('div', 'modal-actions');
  let shut = () => {};
  actions.append(button('Insert', 'plus', 'button', () => {
    const href = pick.href();
    status.classList.add('error');
    if (!words.value.trim()) {
      status.textContent = 'Give the button its words.';
      return;
    }
    if (!siteLink(href)) {
      status.textContent = buttonLinkHelp;
      return;
    }
    insertLines(body, 'button', [`> [!button] [${words.value.trim().replace(/[[\]]/g, '')}](${href})`]);
    shut();
    body.focus();
  }), status);
  form.append(field('Words on the button', words, '', true), ...pick.fields, actions);
  ({shut} = popup('Insert a button', form));
  words.focus();
}

const pageAudiences = [
  ['', 'Public', () => 'Everyone who can open this celebration, including visitors when it’s public.'],
  ['helios', 'Helios Only', () => 'Anyone signed in who can open this celebration.'],
  ['invited', 'Only Invited', c => (c.inv ? 'Families on the invitation’s guest list.' : 'Families on the invitation’s guest list. This celebration has no invitation, so only those who run it will see this page.')],
  ['private', 'Hidden', () => 'Nobody sees it in the menu, you included.'],
];

function audienceLabel(value) {
  return pageAudiences.find(a => a[0] === value)[1];
}

function ordered(items) {
  let last = '';
  return items.map((item, i) => {
    const next = items.slice(i + 1).find(x => x.order);
    last = item.order || keyBetween(last || undefined, next ? next.order : undefined);
    return {...item, order: last};
  });
}

function storedOrder(item) {
  return (item.unlisted ? '-' : '') + item.order;
}

function missingRows(c, items) {
  return items.filter(item => item.entry && !item.entry.row)
    .map(item => ({insert: 'CELEBRATION_PAGE', row: {group: c.id, slug: item.entry.slug, title: item.entry.slug, order: storedOrder(item)}}));
}

function moveBatch(c, items, from, to) {
  const rest = items.filter((_, i) => i !== from);
  const moved = {...items[from], order: keyBetween(rest[to - 1] ? rest[to - 1].order : undefined, rest[to] ? rest[to].order : undefined)};
  const all = items.map((item, i) => (i === from ? moved : item));
  const id = moved.page ? moved.page.id : moved.entry.row && moved.entry.row.id;
  return [...missingRows(c, all), ...(id ? [{set: id, cells: {order: storedOrder(moved)}}] : [])];
}

function listWrite(status, paint, batch) {
  return async () => {
    try {
      await write(batch());
      await load();
    } catch (err) {
      status.classList.add('error');
      status.textContent = err.message;
    }
    paint();
  };
}

function sidebarSwitch(c, items, i, status, paint) {
  const listed = checkbox('In sidebar', !items[i].unlisted);
  listed.wrap.classList.add('in-sidebar');
  listed.input.addEventListener('change', listWrite(status, paint, () => {
    const all = ordered(items).map((item, at) => (at === i ? {...item, unlisted: !listed.input.checked} : item));
    const flipped = all[i];
    if (flipped.page) {
      return [{set: flipped.page.id, cells: {order: storedOrder(flipped)}}];
    }
    const row = flipped.entry.row;
    return [...missingRows(c, all), ...(row ? [{set: row.id, cells: {order: storedOrder(flipped)}}] : [])];
  }));
  return listed.wrap;
}

function moveButtons(status, paint, up, down, upBatch, downBatch) {
  const move = batch => listWrite(status, paint, batch);
  const first = button('', 'up', 'edit-icon', move(upBatch));
  first.setAttribute('aria-label', 'Move up');
  first.disabled = !up;
  const second = button('', 'down', 'edit-icon', move(downBatch));
  second.setAttribute('aria-label', 'Move down');
  second.disabled = !down;
  return [first, second];
}

function audienceTag(value) {
  return el('span', 'admin-tag' + (value ? '' : ' is-on'), audienceLabel(value));
}

function listRow(words, audience, sub, moves, edit) {
  const row = el('div', 'admin-row');
  const body = el('div', 'grow');
  const name = el('div', 'admin-row-name');
  name.append(el('span', '', words));
  if (audience !== null) {
    name.append(audienceTag(audience));
  }
  body.append(name, sub);
  row.append(body, ...moves, button('Edit', 'edit', 'button button-secondary button-small', edit));
  return row;
}

function movesFor(c, items, i, status, paint) {
  return moveButtons(status, paint, i > 0, i < items.length - 1, () => moveBatch(c, ordered(items), i, i - 1), () => moveBatch(c, ordered(items), i, i + 1));
}

const entryNotes = {
  _invitation: 'Always first.',
  _photos: 'Shows once there are photos.',
  _guests: 'Shows to guests when the invitation shows them its guest list.',
  _manage: 'Only those who run the guest list see it.',
  _questions: 'Only those who run the guest list see it.',
  _notes: 'Only those who run the guest list see it.',
  _money: 'Only those who run the celebration see it.',
  _donate: 'Opens the form to donate a party, while this celebration takes parties.',
};

function entryRow(celebrationId, entry, moves, paint) {
  const note = entry.invite ? 'Invitation page. Its words are edited on Gather.' : entryNotes[entry.slug];
  return listRow(entry.label, entry.hasAudience ? entry.audience : null, el('div', 'sub', note), moves, () => openMenuEntry(celebrationId, entry.slug, paint));
}

export function pageList(celebrationId, status) {
  const list = el('div');
  const paint = () => {
    list.replaceChildren();
    const c = celebration(celebrationId);
    if (c.inv) {
      list.append(entryRow(celebrationId, menuEntry(c, '_invitation'), [], paint));
    }
    const items = menuList(c);
    items.forEach((item, i) => {
      const moves = [sidebarSwitch(c, items, i, status, paint), ...movesFor(c, items, i, status, paint)];
      if (!item.page) {
        list.append(entryRow(celebrationId, item.entry, moves, paint));
        return;
      }
      const path = celebrationPagePath(item.page);
      list.append(listRow(item.page.title, item.page.audience, link(path, 'sub', location.host + path), moves, () => openCelebrationPage(item.page, celebrationId)));
    });
  };
  paint();
  return {list, paint};
}

export function openPages(celebrationId) {
  const status = el('span', 'save-status');
  const {list} = pageList(celebrationId, status);
  const add = el('div', 'add-row');
  add.append(button('Add a page', 'plus', 'button button-secondary', () => openCelebrationPage(null, celebrationId)), status);
  openModal(`Pages of ${celebration(celebrationId).title}`, [
    el('p', 'hint', 'Every page in the sidebar, in this order. Turning off In sidebar leaves a page out of it without changing who can open it.'), list, add,
  ], {wide: true});
}

export function openSidebarButtons(celebrationId) {
  const status = el('span', 'save-status');
  const list = el('div');
  const paint = () => {
    list.replaceChildren();
    const c = celebration(celebrationId);
    const items = footList(c);
    items.forEach((item, i) => {
      const moves = movesFor(c, items, i, status, paint);
      const entry = item.entry;
      if (!entry.custom) {
        list.append(entryRow(celebrationId, entry, moves, paint));
        return;
      }
      list.append(listRow(entry.label, entry.audience, el('div', 'sub', entry.href), moves, () => openFootButton(celebrationId, entry, paint)));
    });
  };
  paint();
  const add = el('div', 'add-row');
  add.append(button('Add a button', 'plus', 'button button-secondary', () => openFootButton(celebrationId, null, paint)), status);
  openModal(`Sidebar buttons of ${celebration(celebrationId).title}`, [
    el('p', 'hint', 'The buttons under the menu, in this order.'), list, add,
  ], {wide: true});
}

function openMenuEntry(celebrationId, slug, after) {
  const c = celebration(celebrationId);
  const entry = menuEntry(c, slug);
  const kind = slug === '_donate' ? 'button' : 'page';
  const fields = [];
  let name = null;
  if (!entry.invite) {
    name = text(entry.own, {maxLength: 60, placeholder: entry.standard});
    fields.push(field('Name', name, `Leave blank for ${entry.standard}.`));
  }
  let audience = null;
  if (entry.hasAudience) {
    const note = entry.invite ? 'This shows or hides the page on Celebrate. The invitation on Gather still shows it.' : `This shows or hides the ${kind === 'button' ? 'button' : 'menu row'}. It doesn’t change who can open what it leads to.`;
    audience = audiencePick(c, entry.audience, note);
    fields.push(audience.field);
  }
  openModal(`Edit the ${entry.standard} ${kind}`, fields, {
    submit: () => {
      const cells = {title: (name && name.value.trim()) || slug, audience: audience ? audience.input.value : ''};
      const items = ordered(slug === '_donate' ? footList(c) : menuList(c));
      const own = items.find(item => item.entry && item.entry.slug === slug);
      const others = own ? missingRows(c, items).filter(edit => edit.row.slug !== slug) : [];
      if (entry.row) {
        return write([...others, {set: entry.row.id, cells}]);
      }
      return write([...others, {insert: 'CELEBRATION_PAGE', row: {group: celebrationId, slug, order: own ? own.order : keyBetween(undefined, undefined), ...cells}}]);
    },
    afterSave: after,
  });
}

function openFootButton(celebrationId, entry, after) {
  const c = celebration(celebrationId);
  const words = text(entry ? entry.label : '', {required: true, maxLength: 60, placeholder: 'Get tickets'});
  const pick = linkPick(c, null, entry ? entry.href : '');
  const audience = audiencePick(c, entry ? entry.audience : '', '');
  openModal(entry ? `Edit the ${entry.label} button` : 'Add a button', [
    field('Words on the button', words, '', true), ...pick.fields, audience.field,
  ], {
    submit: () => {
      const body = pick.href();
      if (!siteLink(body)) {
        throw new Error(buttonLinkHelp);
      }
      const cells = {title: words.value.trim(), body, audience: audience.input.value};
      if (entry) {
        return write([{set: entry.row.id, cells}]);
      }
      const items = ordered(footList(c));
      const slug = buttonPrefix + Math.random().toString(36).slice(2, 10);
      const order = keyBetween(items.at(-1).order, undefined);
      return write([...missingRows(c, items), {insert: 'CELEBRATION_PAGE', row: {group: celebrationId, slug, order, ...cells}}]);
    },
    afterSave: after,
    onDelete: entry ? () => write([{delete: entry.row.id}]) : null,
    confirmDelete: entry ? `Delete the button ${entry.label}?` : '',
    afterDelete: after,
  });
}

function audiencePick(c, value, note) {
  const hint = el('small', '');
  const paint = picked => {
    hint.textContent = [pageAudiences.find(a => a[0] === picked)[2](c), note].filter(Boolean).join(' ');
  };
  const input = segmented(pageAudiences.map(([v, label]) => ({value: v, label})), value, paint);
  paint(value);
  const wrap = field('Who can see it', input.wrap);
  wrap.append(hint);
  return {input, field: wrap};
}

function pageSlug(words) {
  return words.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 40).replace(/-$/, '');
}

export function openCelebrationPage(page, celebrationId) {
  const under = celebration(celebrationId);
  const title = text(page ? page.title : '', {required: true, maxLength: 120});
  const slug = text(page ? page.slug : '', {required: true, maxLength: 40, placeholder: 'sponsors'});
  let slugTyped = Boolean(page);
  slug.addEventListener('input', () => {
    slug.value = slug.value.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-/, '');
    slugTyped = slug.value !== '';
  });
  slug.addEventListener('change', () => {
    slug.value = pageSlug(slug.value);
  });
  title.addEventListener('input', () => {
    if (!slugTyped) {
      slug.value = pageSlug(title.value);
    }
  });
  const address = el('div', 'page-address');
  address.append(el('span', 'page-address-base', location.host + celebrationPagePath({celebration: celebrationId, slug: ''})), slug);
  const body = textarea(page ? page.body : '', 14);
  body.placeholder = 'What the page says';
  const bodyWrap = el('div');
  const tools = el('div', 'page-tools');
  const insert = button('Insert button', 'plus', 'button button-small button-secondary', () => insertPageButton(body, under, page));
  indentLists(body);
  const sales = under.inv ? [button('Insert tickets or add-ons', 'plus', 'button button-small button-secondary', () => insertPageSales(body, under).catch(err => toast(err.message)))] : [];
  bodyWrap.append(textTools(body, calloutPick(body), insert, ...sales), body, tools);
  tools.append(writeWithAI(body, '/api/do/describe-event', () => ({
    kind: 'celebration_page', heading: title.value, title: under.title, subtitle: under.subtitle,
    when: whenLine(under), where: [under.location, under.address].filter(Boolean).join(', '),
  })));
  const audience = audiencePick(under, page ? page.audience : '');
  const saved = () => ({celebration: celebrationId, slug: slug.value.trim().toLowerCase()});
  openModal(page ? `Edit ${page.title}` : `Add a page to ${under.title}`, [
    field('Title', title, 'Its name in the menu and at the top of the page.', true),
    field('Address', address, `Lowercase letters, numbers and dashes. ${under.title} alone has this page; another year can have its own page at the same address.`, true),
    audience.field,
    field('Page', bodyWrap, 'Select words and use the buttons above to make them bold, italic, a list, a link or a callout. Insert button adds a button; buttons on lines one after another sit in a row. Insert tickets or add-ons sells them right on the page.'),
  ], {
    wide: true,
    submit: () => {
      slug.value = pageSlug(slug.value);
      const cells = {title: title.value.trim(), slug: saved().slug, body: body.value.trim(), audience: audience.input.value};
      if (page) {
        return write([{set: page.id, cells}]);
      }
      const last = under.pages.at(-1);
      if (!menuArranged(under)) {
        return write([{insert: 'CELEBRATION_PAGE', row: {group: celebrationId, order: keyBetween(last ? last.order : undefined, undefined), ...cells}}]);
      }
      const items = ordered(menuList(under));
      const at = items.findLastIndex(item => item.page || item.entry.invite);
      const order = keyBetween(items[at] ? items[at].order : undefined, items[at + 1] ? items[at + 1].order : undefined);
      return write([...missingRows(under, items), {insert: 'CELEBRATION_PAGE', row: {group: celebrationId, order, ...cells}}]);
    },
    afterSave: () => navigate(celebrationPagePath(saved())),
    onDelete: page ? () => write([{delete: page.id}]) : null,
    confirmDelete: page ? `Delete the page ${page.title}? Its address stops working.` : '',
    afterDelete: () => navigate(celebrationPath(celebrationId)),
  });
}
