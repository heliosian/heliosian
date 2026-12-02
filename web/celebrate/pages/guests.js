import {state, shownInvitation} from '../state.js';
import {el} from '/elements.js';
import {setTitle} from '/shell.js';
import {notFound, load} from '/router.js';
import {visitor} from '/api.js';
import {lookWords} from '/themes.js';
import {asEvent, guestListWords, guestListShown, loadDetails} from '/invitation.js';
import {fetchInvites} from '/guestlist.js';
import {comingCard, guestListSection, inviteHostCall} from '/invites.js';
import {hostQuestions} from '/questions.js';
import {notesPanel} from '/hostnotes.js';
import {themedPage, pageHeadMain} from '../chrome.js';
import {signInPanel} from './parties.js';

function visitorCounts(inv) {
  const words = lookWords(inv.look);
  const counts = state.model.inviteCounts[inv.id] || {};
  const wrap = el('div', 'visitor-counts');
  wrap.append(pageHeadMain(guestListWords(inv), inv.name));
  const list = el('div', 'visitor-count-list');
  for (const [key, label] of [['yes', words.yes], ...(inv.maybe ? [['maybe', words.maybe]] : []), ['guests', 'Invited']]) {
    const item = el('div', 'visitor-count');
    item.append(el('span', 'visitor-count-n', String(counts[key] || 0)), el('span', 'visitor-count-label', label));
    list.append(item);
  }
  wrap.append(list, signInPanel('Who’s who', 'Sign in with your Helios account to see the guest list.', 'Sign in'));
  return wrap;
}

export function guestsPage() {
  const inv = shownInvitation();
  if (!inv || !guestListShown(inv)) {
    return notFound('That page');
  }
  setTitle(`${guestListWords(inv)} · ${inv.name}`);
  const page = themedPage();
  if (visitor) {
    page.append(visitorCounts(inv));
    return page;
  }
  const e = asEvent(inv);
  const show = () => fetchInvites(e).then(view => {
    page.replaceChildren(comingCard(e, view, show, `${inv.name} · ${guestListWords(inv)}`));
  }, err => {
    page.replaceChildren(el('p', 'save-status error', 'Couldn’t load the guest list: ' + err.message));
  });
  show();
  return page;
}

function hostPage(title, fill) {
  const inv = shownInvitation();
  if (visitor || !inv || !inv.host) {
    return notFound('That page');
  }
  setTitle(`${title} · ${inv.name}`);
  const page = themedPage('host-page');
  const body = el('div');
  const head = el('div', 'page-head');
  head.append(pageHeadMain(title, inv.name));
  page.append(head, body);
  fill(inv, body);
  return page;
}

export function managePage() {
  return hostPage('Manage list', (inv, body) => {
    const e = asEvent(inv);
    const show = () => fetchInvites(e).then(view => {
      body.replaceChildren(view.list.some(r => r.invited) ? guestListSection(e, view, load) : inviteHostCall(e, view, load));
    }, err => {
      body.replaceChildren(el('p', 'save-status error', 'Couldn’t load the guest list: ' + err.message));
    });
    show();
  });
}

export function questionsPage() {
  return hostPage('Questions', (inv, body) => loadDetails(inv).then(details => body.replaceChildren(hostQuestions(inv, details)), err => {
    body.replaceChildren(el('p', 'save-status error', 'Couldn’t load the questions: ' + err.message));
  }));
}

export function notesPage() {
  return hostPage('Notes from guests', (inv, body) => body.replaceChildren(notesPanel(asEvent(inv), true)));
}
