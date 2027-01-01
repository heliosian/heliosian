import {state, canApprove, hostedParties, pendingParties, parties, shownCelebration, partyPath, whenLine, canHost} from '../state.js';
import {el, link, button, imageThumb, svg} from '/elements.js';
import {tabStrip} from '/tabs.js';
import {dollars} from '/addons.js';
import {hostingShown, themedPage, pageHeadMain, siteName} from '../chrome.js';
import {setTitle, renderChrome} from '/shell.js';
import {setSearch} from '/sitesearch.js';
import {openParty, setPartyStatus} from '../edit.js';
import {availabilityBadge} from '../cards.js';

let query = '';

const intros = {
  mine: 'The parties you run. Open one to see who is coming, offer waitlist places, and change its settings.',
  approvals: 'Parties from any year waiting for an admin to approve them.',
  all: 'Every party in this celebration, whoever hosts it.',
};

function hostRow(p) {
  const row = link(partyPath(p), 'row is-link' + (p.status !== 'Open' ? ' is-muted' : ''));
  row.append(imageThumb(p.imageUrl, p.title));
  const body = el('div', 'row-body');
  const label = el('div', 'label');
  label.append(el('span', '', whenLine(p) || 'Date to come'));
  body.append(label);
  body.append(el('div', 'row-title', p.title));
  const counts = [];
  counts.push(`${p.sold} sold${p.capacity ? ` of ${p.capacity}` : ''}`);
  if (p.waiting) {
    counts.push(`${p.waiting} waiting`);
  }
  counts.push(`${dollars(p.raised)} raised`);
  body.append(el('div', 'row-text', counts.join(' · ')));
  if (p.status === 'Pending') {
    body.append(el('div', 'row-pending', 'Waiting for an admin to approve this party.'));
  }
  row.append(body);
  const actions = el('div', 'row-actions');
  actions.append(availabilityBadge(p));
  if (canApprove(p)) {
    actions.append(button('Approve', 'check', 'button button-small', () => setPartyStatus(p, 'Open')));
  }
  if (p.can.edit) {
    actions.append(button('', 'edit', 'edit-icon', () => openParty(p)));
  }
  const chevron = svg('chevron-right');
  chevron.classList.add('chevron');
  actions.append(chevron);
  row.append(actions);
  return row;
}

export function hostingPage() {
  setTitle('Hosting');
  const page = themedPage();
  const head = el('div', 'page-head');
  const main = pageHeadMain('Hosting', siteName());
  const intro = el('p', 'page-intro');
  main.append(intro);
  head.append(main);
  if (canHost()) {
    head.append(button('Donate a Party', 'plus', 'button', () => openParty(null)));
  }
  page.append(head);
  const body = el('div');
  const bar = el('div', 'list-bar');
  page.append(bar, body);
  const items = [{key: 'mine', label: 'My Parties', count: hostedParties().length}];
  if (state.model.curates) {
    items.push({key: 'approvals', label: 'Approval Needed', count: pendingParties().length});
  }
  if (state.model.curates) {
    items.push({key: 'all', label: 'All Parties', count: parties(shownCelebration()).length});
  }
  state.hostingTab = hostingShown();
  if (!items.some(i => i.key === state.hostingTab)) {
    state.hostingTab = 'mine';
  }
  const paint = () => {
    bar.replaceChildren(tabStrip(items, state.hostingTab, 2, key => {
      state.hostingTab = key;
      history.pushState(null, '', key === 'mine' ? '/hosting' : '/hosting?show=' + key);
      paint();
      renderChrome();
    }));
    body.replaceChildren();
    intro.textContent = intros[state.hostingTab];
    let list = state.hostingTab === 'mine' ? hostedParties() : state.hostingTab === 'approvals' ? pendingParties() : parties(shownCelebration());
    list = list.filter(p => !query || p.title.toLowerCase().includes(query));
    const panel = el('div', 'panel');
    if (!list.length) {
      panel.append(el('div', 'panel-empty', state.hostingTab === 'approvals' ? 'Nothing waiting for approval.' : state.hostingTab === 'mine' ? (canHost() ? "You aren’t hosting a party yet - Donate a Party to post one." : "You aren’t hosting a party. Hosting is closed for now.") : 'Nothing matches.'));
    }
    for (const p of list) {
      panel.append(hostRow(p));
    }
    body.append(panel);
  };
  paint();
  setSearch('Search these parties…', q => {
    query = q;
    paint();
  });
  return page;
}
