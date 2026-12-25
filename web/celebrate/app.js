import {loadModel, partiesPath, canHost, celebrationByCode, celebrationPageOf, celebrationPagePath, pageOwner, familyMember, partyAt, fetchParty, me, state, shownInvitation, shownLook, celebrationAt, gradebands} from './state.js';
import {setGuestHost} from '/guesthost.js';
import {answerAs, dayWords, hourWords} from '/invitation.js';
import {themed, sidebarIn} from '/themes.js';
import {initChrome} from './chrome.js';
import {showPage, clearSearch, setTitle} from '/shell.js';
import {visitor} from '/api.js';
import {el, toast} from '/elements.js';
import {initModal, openModal} from '/modal.js';
import {startApp, load, loadRow, notFound} from '/router.js';
import {partiesPage, invitationPage, rsvpPage, photosPage, signInPanel} from './pages/parties.js';
import {partyPage} from './pages/party.js';
import {myPage} from './pages/my.js';
import {hostingPage} from './pages/hosting.js';
import {adminPage} from './pages/admin.js';
import {openParty} from './edit.js';
import {celebrationPage} from './pages/page.js';
import {guestsPage, managePage, questionsPage, notesPage} from './pages/guests.js';
import {moneyPage} from './pages/money.js';

setGuestHost({
  me,
  answer: (e, word) => answerAs(shownInvitation(), word),
  isParty: () => false,
  gradebands,
  dayLabel: date => dayWords({start: date}, true),
  classroomColors: () => Object.fromEntries(state.model.classrooms.map(c => [c.name, c.color])),
  everyone: () => state.model.everyone,
  whenWords: () => {
    const day = dayWords(shownInvitation());
    const hours = hourWords(shownInvitation());
    return {day, when: hours ? `${day}, ${hours}` : day};
  },
});

function siteTheme() {
  const look = shownLook();
  const shell = document.querySelector('.app-shell');
  shell.removeAttribute('style');
  sidebarIn(look);
  if (look) {
    themed(shell, look);
  }
}

function party(parts) {
  const segment = parts.length === 2 ? parts[1] : '';
  return loadRow(segment, {
    find: partyAt,
    load: fetchParty,
    settle: p => {
      if (p.path !== location.pathname) {
        history.replaceState(null, '', p.path);
      }
    },
    show: partyPage,
    missing: 'That party',
  });
}

const hostPages = {guests: guestsPage, manage: managePage, questions: questionsPage, notes: notesPage};

const routes = {
  '': () => (shownInvitation() ? invitationPage() : partiesPage()),
  parties: () => partiesPage(),
  celebrations: parts => {
    const c = celebrationByCode(parts[1]);
    if (!c) {
      return notFound('That celebration');
    }
    const own = parts.length === 3 ? celebrationPageOf(c, parts[2]) : null;
    if (own) {
      return celebrationPage(own);
    }
    if (parts.length === 3 && c.locked.has((parts[2] || '').toLowerCase())) {
      return lockedPage();
    }
    if (visitor && parts.length === 3 && !['photos', 'parties', 'rsvp', ...Object.keys(hostPages)].includes(parts[2])) {
      return signInPrompt();
    }
    if (parts[2] === 'money') {
      return moneyPage();
    }
    if (parts[2] === 'photos') {
      return photosPage();
    }
    if (!c.inv || parts[2] === 'parties') {
      return partiesPage();
    }
    if (parts[2] === 'rsvp') {
      return rsvpPage();
    }
    return (hostPages[parts[2]] || invitationPage)();
  },
  rsvp: () => (shownInvitation() ? rsvpPage() : partiesPage()),
  photos: () => photosPage(),
  g: party,
  my: membersOnly(parts => {
    if (!parts[1]) {
      return myPage(null);
    }
    const person = familyMember(parts[1]);
    return person ? myPage(person.email) : notFound('That person');
  }),
  hosting: membersOnly(() => hostingPage()),
  guests: () => guestsPage(),
  manage: () => managePage(),
  questions: () => questionsPage(),
  notes: () => notesPage(),
  money: membersOnly(() => moneyPage()),
  admin: membersOnly(() => adminPage()),
  host: membersOnly(() => {
    history.replaceState(null, '', partiesPath());
    const page = partiesPage();
    setTimeout(() => {
      if (canHost()) {
        openParty(null);
        return;
      }
      toast('This celebration isn’t taking parties right now.');
    });
    return page;
  }),
};

function ownPage(parts) {
  const owner = parts.length === 1 ? pageOwner(parts[0]) : null;
  if (!owner) {
    return visitor && parts.length === 1 ? signInPrompt() : notFound('That page');
  }
  const page = celebrationPageOf(owner, parts[0]);
  if (!page) {
    return lockedPage();
  }
  if (celebrationPagePath(page) !== location.pathname) {
    history.replaceState(null, '', celebrationPagePath(page));
  }
  return celebrationPage(page);
}

function signInPrompt() {
  setTitle('Sign in');
  const out = el('div', 'visitor-only');
  out.append(signInPanel('Sign in', 'This page is for signed-in Helios families.', 'Sign in'));
  return out;
}

function lockedPage() {
  if (visitor) {
    return signInPrompt();
  }
  setTitle('Not for you');
  const out = el('div', 'page');
  out.append(el('h1', 'page-title', 'Not here'), el('p', 'row-text', 'This page is only for some families, and you aren’t one of them.'));
  return out;
}

function membersOnly(page) {
  return visitor ? signInPrompt : page;
}

initChrome();
initModal(load);
const returned = new URL(location.href);
const unpaid = returned.searchParams.get('unpaid');
if (unpaid) {
  returned.searchParams.delete('unpaid');
  history.replaceState(history.state, '', returned.pathname + returned.search + returned.hash);
  openModal('Your tickets aren’t paid yet', [el('p', '', 'They’re held for you. Pay now, or later from the link in your tickets email.')], {
    saveLabel: 'Pay Now',
    submit: () => {
      location.href = '/open/pay/' + encodeURIComponent(unpaid);
      return new Promise(() => {});
    },
  });
}
if (returned.searchParams.has('paid')) {
  returned.searchParams.delete('paid');
  history.replaceState(history.state, '', returned.pathname + returned.search + returned.hash);
  toast(visitor ? 'Thanks for paying!' : 'Thanks for paying! Your tickets show Paid as soon as Stripe confirms it.');
}
startApp({
  model: loadModel,
  routes,
  fallback: ownPage,
  missing: 'is not on the site, or is not something you can see.',
  prepare: () => {
    clearSearch();
    state.celebration = celebrationAt(location.pathname);
    siteTheme();
  },
  show: node => {
    state.ahead = null;
    showPage(node);
  },
});
