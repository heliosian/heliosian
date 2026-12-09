import {el, svg, button, toast} from '/elements.js';
import {setTitle, renderChrome, pageHead} from '/shell.js';
import {loadRow, load, navigate} from '/router.js';
import {appOrigin} from '/origins.js';
import {openSheet, fillDeck} from '/sheets.js';
import {fetchInvites as fetchGuestList} from '/guestlist.js';
import {paintManageList, openGuestSettings, comingCard, dropMenu} from '/invites.js';
import {findInvite, fetchInvite, me, loadPages, pagesOf, loadHighlights, loadModel, state} from '../state.js';
import {photosBody, openPhotosEditor} from './photos.js';
import {loadDetails, noteOpened, asEvent, rsvpPanel, guestListWords, deckOf, cardWords} from '/invitation.js';
import {openPageEditor} from '../pageeditor.js';
import {andList} from '/andlist.js';
import {sealedEnvelope, inviteCard} from '/envelope.js';
import {openEditor} from '../editor.js';
import {openTicketsWindow} from '../ticketseditor.js';
import {themed, sidebarIn} from '/themes.js';
import {hostQuestions} from '/questions.js';
import {notesPanel} from '/hostnotes.js';
import {moneyBody, invitationMoney} from '/moneypage.js';

const opened = new Set();

export function invitePage(key, section, pageId) {
  return loadRow(key, {find: findInvite, load: fetchInvite, show: inv => drawSection(inv, key, section, pageId), missing: 'That invitation'});
}

function drawSection(inv, key, section, pageId) {
  if (!inv.theme) {
    location.replace(appOrigin('when') + inv.path);
    return el('div', 'list-page');
  }
  sidebarIn(inv.look);
  const pagesReady = loadPages(inv).then(renderChrome);
  const highlightsReady = loadHighlights(inv).then(renderChrome);
  if (section === 'photos') {
    return sectionPage(inv, key, 'Photos', photosBody(inv, `/g/${encodeURIComponent(key)}`, highlightsReady));
  }
  if (section === 'guests') {
    return sectionPage(inv, key, guestListWords(inv), guestsBody(inv));
  }
  if (section === 'manage' && inv.host) {
    return sectionPage(inv, key, 'Manage list', guestsBody(inv, true));
  }
  if (section === 'questions' && inv.host) {
    const body = el('div');
    loadDetails(inv).then(details => body.replaceChildren(hostQuestions(inv, details)));
    return sectionPage(inv, key, 'Questions', body);
  }
  if (section === 'notes' && inv.host) {
    return sectionPage(inv, key, 'Notes from guests', notesPanel(asEvent(inv), true));
  }
  if (section === 'money' && inv.money) {
    return sectionPage(inv, key, 'Money', moneyBody(() => invitationMoney(inv)));
  }
  if (section === 'p') {
    opened.add(inv.id);
  }
  return draw(inv, key, section === 'p' ? pageId : '', pagesReady);
}

function sectionPage(inv, key, title, body) {
  setTitle(`${title} · ${inv.name}`);
  const page = el('div', 'invite-section-page');
  body.classList.add('invite-section-body');
  page.append(pageHead(title), body);
  const backdrop = themed(el('div', 'invite-backdrop'), inv.look);
  backdrop.append(page);
  if (inv.host) {
    backdrop.append(hostTools(inv, key));
  }
  return backdrop;
}

function guestsBody(inv, manage = false) {
  const body = el('div', 'host-guests');
  const e = asEvent(inv);
  const refresh = () => load();
  fetchGuestList(e).then(view => {
    if (!manage) {
      body.replaceChildren(comingCard(e, view, refresh));
      return;
    }
    paintManageList(body, e, view, {refresh, reload: () => reloadInvite(inv.id), address: true});
  }, err => {
    body.replaceChildren(el('p', 'save-status error', 'Couldn’t load the guest list: ' + err.message));
  });
  return body;
}

async function reloadInvite(id) {
  await loadModel();
  if (!findInvite(id)) {
    await fetchInvite(id);
  }
}

function openPage(inv, key, p) {
  return openSheet(inv.look, p, ...(inv.host ? [button('Edit', 'edit', 'invite-sheet-edit', () => openPageEditor(inv, p, key))] : []));
}

function deck(inv, key, focus, above, below) {
  const base = `/g/${encodeURIComponent(key)}`;
  return fillDeck(inv.look, deckOf(inv, pagesOf(inv)), focus, above, below, item => navigate(item.card ? base : `${base}/p/${item.id}`));
}

function addressedTo(inv, details) {
  if (details.invited.length) {
    const mine = details.invited.some(p => p.id === me().id);
    const others = details.invited.filter(p => p.id !== me().id).map(p => p.short);
    return 'For ' + andList(mine ? ['you', ...others] : others);
  }
  return inv.host ? 'How your guests will see it' : 'For you';
}

function showCard(inv, details, stage, from) {
  const card = inviteCard(cardWords(inv, details));
  if (!from) {
    stage.replaceChildren(card);
    return;
  }
  const old = stage.firstChild;
  old.classList.add('is-outgoing', 'is-leaving');
  stage.append(card);
  const to = card.getBoundingClientRect();
  card.style.transformOrigin = 'top left';
  card.style.transform = `translate(${from.left - to.left}px, ${from.top - to.top}px) scale(${from.width / to.width})`;
  card.getBoundingClientRect();
  card.style.transition = 'transform 0.8s cubic-bezier(0.2, 0.8, 0.2, 1)';
  card.style.transform = '';
  setTimeout(() => old.remove(), 600);
}

function editSplit(inv, key) {
  const split = el('div', 'invite-edit-split');
  const main = button('Edit', 'edit', 'button button-secondary button-small invite-edit', () => openEditor(inv));
  const toggle = el('button', 'button button-secondary button-small invite-edit-more');
  toggle.type = 'button';
  toggle.setAttribute('aria-label', 'More ways to edit');
  toggle.append(svg('chevron-down'));
  const menu = dropMenu(toggle, [
    {icon: 'edit', words: 'Edit Event', run: () => openEditor(inv)},
    {icon: 'groups', words: 'Edit Guest List Settings', run: () => editGuestSettings(inv)},
    ...(inv.passed ? [] : [{icon: 'ticket', words: 'Edit Tickets', run: () => openTicketsWindow(inv)}]),
    {icon: 'image', words: 'Edit Photos', run: () => openPhotosEditor(inv)},
  ]);
  split.append(main, menu);
  return split;
}

function editGuestSettings(inv) {
  const e = asEvent(inv);
  fetchGuestList(e).then(view => openGuestSettings(e, view, () => load()), err => toast(err.message));
}

function hostTools(inv, key) {
  const tools = el('div', 'invite-host-tools');
  tools.append(
    button('Preview', 'eye', 'button button-secondary button-small', () => {
      location.href = '/preview/' + inv.id;
    }),
    editSplit(inv, key),
  );
  return tools;
}

function draw(inv, key, focus, pagesReady) {
  setTitle(inv.name);
  const page = themed(el('div', 'invite-page'), inv.look);
  const column = el('div', 'invite-column');
  const stage = el('div', 'invite-stage');
  const above = el('div', 'invite-sheets is-above');
  const below = el('div', 'invite-sheets is-below');
  const side = el('div', 'invite-side');
  stage.append(el('div', 'invite-loading', 'Opening…'));
  column.append(above, stage, below);
  page.append(column, side);
  const fillSide = details => {
    side.replaceChildren();
    if (inv.host && !page.querySelector('.invite-host-tools')) {
      page.append(hostTools(inv, key));
    }
    if (details.household.length && inv.status !== 'cancelled' && !inv.passed) {
      const rsvp = rsvpPanel(inv, details, redraw);
      side.append(rsvp);
      if (state.showRsvp) {
        state.showRsvp = false;
        requestAnimationFrame(() => rsvp.scrollIntoView({behavior: 'smooth', block: 'start'}));
      }
    }
  };
  const redraw = async () => fillSide(await loadDetails(inv));
  loadDetails(inv).then(details => {
    if (opened.has(inv.id)) {
      pagesReady.then(() => {
        const item = deck(inv, key, focus, above, below);
        if (item.card) {
          showCard(inv, details, stage, false);
        } else {
          stage.replaceChildren(openPage(inv, key, item));
        }
        fillSide(details);
      });
      return;
    }
    page.classList.add('is-sealed');
    const sealed = sealedEnvelope(inv.look, inv.name, addressedTo(inv, details), from => {
      opened.add(inv.id);
      page.classList.remove('is-sealed');
      showCard(inv, details, stage, from);
      fillSide(details);
      setTimeout(() => pagesReady.then(() => deck(inv, key, '', above, below)), 900);
      noteOpened(inv, details);
    });
    stage.replaceChildren(sealed);
    setTimeout(() => {
      if (!sealed.isConnected) {
        return;
      }
      sealed.querySelector('.env-seal').click();
    }, 1500);
  });
  return page;
}
