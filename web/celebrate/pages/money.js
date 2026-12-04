import {state, celebration, shownCelebration, party} from '../state.js';
import {el} from '/elements.js';
import {setTitle} from '/shell.js';
import {themedPage, pageHeadMain} from '../chrome.js';
import {moneyBody, invitationMoney} from '/moneypage.js';

function partyMoney(c) {
  return state.model.payments.filter(p => p.status !== 'cancelled').flatMap(p => {
    const found = party(p.group);
    if (!(p.group === c.id || (found && found.celebration === c.id))) {
      return [];
    }
    const what = [found ? found.title : p.name || c.title, p.for && p.for !== p.person ? `for ${p.forName || 'a guest'}` : ''].filter(Boolean).join(' ');
    return [{added: p.added || '', status: p.status || '', amount: p.amount, kind: 'party', payer: p.payerName || p.payerEmail || 'Someone', what}];
  });
}

export function moneyPage() {
  const c = celebration(shownCelebration());
  if (!c || !state.model.runsCelebrations.has(c.id)) {
    const out = el('div', 'page');
    out.append(el('h1', 'page-title', 'Not here'), el('p', 'row-text', 'Only those who run this celebration see its money.'));
    return out;
  }
  setTitle(`Money · ${c.title}`);
  const page = themedPage('host-page');
  const head = el('div', 'page-head');
  head.append(pageHeadMain('Money', c.title));
  page.append(head, moneyBody(async () => [...(c.inv ? await invitationMoney(c.inv) : []), ...partyMoney(c)]));
  return page;
}
