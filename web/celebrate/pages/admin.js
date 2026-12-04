import {state, anyAllowance, me, money, whenLine, celebration, categoriesOf, parties, party, celebrationLabel, celebrationPagePath} from '../state.js';
import {write} from '/rail.js';
import {el, button, link} from '/elements.js';
import {openCelebration, openCategory, openSettings, openCelebrationPage, audienceLabel} from '../edit.js';
import {load} from '/router.js';
import {keyBetween} from '/order.js';
import {adminPage as buildAdminPage, adminsCard, groupMembers} from '/admin.js';
import {openModal} from '/modal.js';
import {field} from '/form.js';
import {createPersonPicker} from '/picker.js';
import {listed, isStudent} from '/directory.js';

function ranCelebrations() {
  return state.model.celebrations.filter(c => state.model.runsCelebrations.has(c.id));
}

function firstRan(id) {
  return state.model.runsCelebrations.has(id) ? id : (ranCelebrations()[0] || {}).id;
}

function celebrationPicker(shown, onPick) {
  const pick = el('select');
  for (const c of ranCelebrations()) {
    const o = new Option(celebrationLabel(c), c.id);
    o.selected = c.id === shown;
    pick.append(o);
  }
  pick.addEventListener('change', () => onPick(pick.value));
  return pick;
}

function celebrationsCard() {
  const card = el('div', 'card');
  card.append(el('h2', '', 'Celebrations'));
  card.append(el('div', 'hint', "Each year's Spring Celebration. Parties are filed under one, and the site opens on the latest. One that takes parties lets anyone host a party under it, waiting for approval, until its date has passed."));
  for (const c of ranCelebrations()) {
    const row = el('div', 'admin-row');
    const body = el('div', 'grow');
    const name = el('div', 'admin-row-name');
    name.append(el('span', '', celebrationLabel(c)));
    if (c.id === state.model.latest) {
      name.append(el('span', 'admin-tag is-on', 'Latest'));
    }
    if (c.adding === 'approval') {
      name.append(el('span', 'admin-tag is-on', 'Takes parties'));
    }
    body.append(name, el('div', 'sub', [c.code, c.subtitle, whenLine(c)].filter(Boolean).join(' · ')));
    row.append(body, button('Edit', 'edit', 'button button-secondary button-small', () => openCelebration(c)));
    card.append(row);
  }
  if (state.model.admin) {
    const add = el('div', 'add-row');
    add.append(button('Add a celebration', 'plus', 'button', () => openCelebration(null)));
    card.append(add);
  }
  return card;
}

function categoriesCard() {
  const card = el('div', 'card');
  card.append(el('h2', '', 'Categories'));
  card.append(el('div', 'hint', 'The choices in the party filter, in this order. Each celebration keeps its own.'));
  let shown = firstRan(state.celebration);
  const list = el('div');
  const status = el('span', 'save-status');
  const paint = () => {
    list.replaceChildren();
    const cats = categoriesOf(shown);
    cats.forEach((cat, i) => {
      const row = el('div', 'admin-row');
      row.append(el('div', 'grow', cat.title));
      const move = async to => {
        const rest = cats.filter(c => c.id !== cat.id);
        const order = keyBetween(rest[to - 1] ? rest[to - 1].order : undefined, rest[to] ? rest[to].order : undefined);
        try {
          await write([{set: cat.id, cells: {order}}]);
          await load();
        } catch (err) {
          status.classList.add('error');
          status.textContent = err.message;
        }
      };
      const up = button('', 'up', 'edit-icon', () => move(i - 1));
      up.disabled = i === 0;
      const down = button('', 'down', 'edit-icon', () => move(i + 1));
      down.disabled = i === cats.length - 1;
      row.append(up, down, button('Rename', 'edit', 'button button-secondary button-small', () => openCategory(cat, shown, paint)));
      list.append(row);
    });
    if (!cats.length) {
      list.append(el('div', 'hint', 'No categories yet.'));
    }
  };
  const pick = celebrationPicker(shown, id => {
    shown = id;
    paint();
  });
  paint();
  const add = el('div', 'add-row');
  add.append(button('Add a category', 'plus', 'button', () => openCategory(null, shown, paint)), status);
  card.append(pick, list, add);
  return card;
}

function pagesCard() {
  const card = el('div', 'card');
  card.append(el('h2', '', 'Pages'));
  card.append(el('div', 'hint', 'Pages of your own at an address you choose, listed in the menu in this order. Each belongs to one celebration: it shows only while that celebration is the one shown, and everyone who sees the celebration sees its pages.'));
  let shown = firstRan(state.celebration);
  const list = el('div');
  const status = el('span', 'save-status');
  const paint = () => {
    list.replaceChildren();
    const pages = state.model.celebrations.find(c => c.id === shown).pages;
    pages.forEach((page, i) => {
      const row = el('div', 'admin-row');
      const body = el('div', 'grow');
      const path = celebrationPagePath(page);
      const name = el('div', 'admin-row-name');
      name.append(el('span', '', page.title), el('span', 'admin-tag' + (page.audience ? '' : ' is-on'), audienceLabel(page.audience)));
      body.append(name, link(path, 'sub', location.host + path));
      const move = async to => {
        const rest = pages.filter(p => p.id !== page.id);
        const order = keyBetween(rest[to - 1] ? rest[to - 1].order : undefined, rest[to] ? rest[to].order : undefined);
        try {
          await write([{set: page.id, cells: {order}}]);
          await load();
        } catch (err) {
          status.classList.add('error');
          status.textContent = err.message;
        }
      };
      const up = button('', 'up', 'edit-icon', () => move(i - 1));
      up.disabled = i === 0;
      const down = button('', 'down', 'edit-icon', () => move(i + 1));
      down.disabled = i === pages.length - 1;
      row.append(body, up, down, button('Edit', 'edit', 'button button-secondary button-small', () => openCelebrationPage(page, shown)));
      list.append(row);
    });
    if (!pages.length) {
      list.append(el('div', 'hint', 'No pages yet.'));
    }
  };
  const pick = celebrationPicker(shown, id => {
    shown = id;
    paint();
  });
  paint();
  const add = el('div', 'add-row');
  add.append(button('Add a page', 'plus', 'button', () => openCelebrationPage(null, shown)), status);
  card.append(pick, list, add);
  return card;
}

function settingsCard() {
  const card = el('div', 'card');
  card.append(el('h2', '', 'Settings'));
  card.append(el('div', 'hint', 'The intro under the parties heading and the note on the ticket form. Whether anyone can host a party is each celebration’s, under Celebrations.'));
  for (const [label, value] of [['Parties intro', state.model.settings.partiesIntro], ['Ticket note', state.model.settings.ticketNote]]) {
    const row = el('div', 'admin-row');
    const body = el('div', 'grow');
    body.append(el('div', '', label), el('div', 'sub', value || '—'));
    row.append(body);
    card.append(row);
  }
  const add = el('div', 'add-row');
  add.append(button('Edit Settings', 'edit', 'button', openSettings));
  card.append(add);
  return card;
}

const statusWords = {'': 'Owed', requested: 'Requested', paid: 'Paid', cancelled: 'Cancelled'};

function openPayer(x) {
  const mount = el('div');
  const picker = createPersonPicker(mount, {people: async () => (await listed()).filter(p => !isStudent(p))});
  openModal(`Who pays for ${x.forName || x.name || 'this'}?`, [field('Payer', mount, `Now ${x.payerName || x.payerEmail}.`, true)], {
    submit: () => {
      if (!picker.person) {
        throw new Error('Pick an adult from the directory.');
      }
      return write([{set: x.id, cells: {person: picker.person.id}}]);
    },
  });
}

function paymentsCard() {
  const card = el('div', 'card');
  card.append(el('h2', '', 'Payments'));
  card.append(el('div', 'hint', 'One row for every place billed, and for anything sold outside the app. People pay through Stripe Checkout when they take tickets, or later from the Pay button on the party and in their tickets email, and each row turns Paid on its own when Stripe says the money is in. Set where a row stands by hand only for money that came some other way, or a row that isn’t owed after all.'));
  let shown = firstRan(state.model.latest);
  const partyPick = el('select');
  const status = el('select');
  for (const [label, value] of [['Every status', 'all'], ['Owed', ''], ['Requested', 'requested'], ['Paid', 'paid'], ['Cancelled', 'cancelled']]) {
    status.append(new Option(label, value));
  }
  const find = el('input', 'invoice-search');
  find.type = 'search';
  find.placeholder = 'Search payer, ticket holder, invoice…';
  const pick = celebrationPicker(shown, id => {
    shown = id;
    paintParties();
    paint();
  });
  const bar = el('div', 'invoice-bar');
  bar.append(pick, partyPick, status, find);
  const totals = el('div', 'invoice-totals');
  const table = el('div');
  card.append(bar, totals, table);
  const rows = () => {
    const groups = new Set([shown, ...parties(shown).map(p => p.id)]);
    return state.model.payments.filter(x => groups.has(x.group));
  };
  const paintParties = () => {
    partyPick.replaceChildren(new Option('Every party', ''));
    for (const p of parties(shown).filter(p => rows().some(x => x.group === p.id)).sort((a, b) => a.title.localeCompare(b.title))) {
      partyPick.append(new Option(p.title, p.id));
    }
  };
  const label = x => (x.group === shown ? x.name : (party(x.group) || {title: ''}).title);
  const paint = () => {
    table.replaceChildren();
    totals.replaceChildren();
    const q = find.value.trim().toLowerCase();
    const list = rows().filter(x => (!partyPick.value || x.group === partyPick.value)
      && (status.value === 'all' || (x.status || '') === status.value)
      && (!q || [x.payerName, x.payerEmail, x.forName, x.stripe_checkout, x.stripe_invoice, label(x)].some(v => (v || '').toLowerCase().includes(q))));
    const sum = which => list.filter(x => (x.status || '') === which).reduce((n, x) => n + (Number(x.amount) || 0), 0);
    totals.append(el('div', 'invoice-total', `${list.length} ${list.length === 1 ? 'payment' : 'payments'} · ${money(sum('paid'))} paid · ${money(sum('requested'))} requested · ${money(sum(''))} owed · ${money(sum('cancelled'))} cancelled`));
    const byPayer = new Map();
    for (const x of list) {
      if (!byPayer.has(x.person)) {
        byPayer.set(x.person, []);
      }
      byPayer.get(x.person).push(x);
    }
    if (!byPayer.size) {
      table.append(el('div', 'hint', rows().length ? 'Nothing matches.' : 'No payments yet.'));
    }
    const payers = [...byPayer.entries()].sort((a, b) => (a[1][0].payerName || '').localeCompare(b[1][0].payerName || ''));
    for (const [, items] of payers) {
      const first = items[0];
      const head = el('div', 'invoice-head');
      const owed = items.filter(x => x.status !== 'cancelled').reduce((n, x) => n + (Number(x.amount) || 0), 0);
      head.append(el('span', 'invoice-name', first.payerName || first.payerEmail), el('span', 'invoice-email', `${first.payerEmail} · ${items.length} ${items.length === 1 ? 'row' : 'rows'}`));
      head.append(el('span', 'invoice-sum', money(owed)));
      table.append(head);
      for (const x of items.sort((a, b) => (a.added || '').localeCompare(b.added || ''))) {
        const row = el('div', 'invoice-row invoice-ledger-row');
        const set = el('select', 'invoice-status');
        for (const [value, words] of Object.entries(statusWords)) {
          const o = new Option(words, value);
          o.selected = (x.status || '') === value;
          set.append(o);
        }
        set.addEventListener('change', async () => {
          try {
            await write([{set: x.id, cells: {status: set.value}}]);
            await load();
          } catch (err) {
            alert(err.message);
          }
        });
        row.append(el('span', 'invoice-date', (x.added || '').slice(0, 10)), el('span', 'invoice-party', label(x)), el('span', 'invoice-who', x.forName || ''),
          el('span', 'invoice-price', money(Number(x.amount) || 0)), el('span', 'invoice-number', x.stripe_checkout || x.stripe_invoice || 'not paid yet'), set,
          button('', 'people', 'edit-icon', () => openPayer(x)));
        table.append(row);
      }
    }
  };
  partyPick.addEventListener('change', paint);
  status.addEventListener('change', paint);
  find.addEventListener('input', paint);
  paintParties();
  paint();
  return card;
}

function sections() {
  const admin = state.model.admin;
  return [
    {title: 'Display', tabs: [
      {key: 'celebrations', label: 'Celebrations', card: celebrationsCard},
      {key: 'categories', label: 'Categories', card: categoriesCard},
      {key: 'pages', label: 'Pages', card: pagesCard},
      ...(admin ? [{key: 'settings', label: 'Settings', card: settingsCard}] : []),
    ]},
    {title: 'Money', tabs: [
      {key: 'payments', label: 'Payments', card: paymentsCard},
    ]},
    ...(admin ? [{title: 'Editing & Control', tabs: [
      {key: 'admins', label: 'Admins', card: () => adminsCard({
        hint: 'Whoever is on this list can approve parties, edit any party, keep the payments, and reach this page. Hosts edit their own parties without being here. Co-hosts of a celebration’s invitation do the same for that celebration alone. Both manage the guest list of each celebration’s invitation.',
        ...groupMembers(['in', {n: 'id'}, ['select', 'APP.admins', ['=', {n: 'key'}, 'celebrate']]]),
      })},
    ]}] : []),
  ];
}

export function adminPage() {
  return buildAdminPage({appName: 'Helios Celebrate', allowed: anyAllowance(), email: me().email, sections: sections()});
}
