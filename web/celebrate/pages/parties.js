import {state, parties, whenParts, highlightYears, currentCelebration, celebrationCalendarLink, celebrationUpcoming, categoriesOf, partiesPath, invitationPath, invitationPageId, shownInvitation, celebrationLabel, celebration, shownCelebration, visitorView} from '../state.js';
import {el, svg, button, toast, lazyImage} from '/elements.js';
import {visitorRsvp} from '/visitorrsvp.js';
import {appOrigin} from '/origins.js';
import {dropMenu} from '/dropdown.js';
import {openCelebration, openPages, openSidebarButtons} from '../edit.js';
import {selectPill} from '/form.js';
import {tabStrip} from '/tabs.js';
import {inTab, listPath, listTab, listCategory, searchParties, shownTabs, themedPage, pageHeadMain} from '../chrome.js';
import {setTitle, setSearch, renderChrome, signIn} from '/shell.js';
import {visitor} from '/api.js';
import {render} from '/router.js';
import {partyCard} from '../cards.js';
import {themed} from '/themes.js';
import {inviteCard} from '/envelope.js';
import {openSheet, fillDeck} from '/sheets.js';
import {loadDetails, noteOpened, rsvpPanel, deckOf, cardWords, partyRsvpLink} from '/invitation.js';
import {openPhotoLightbox} from '/crop.js';

export function signInPanel(title, words, label) {
  const panel = el('div', 'panel sign-in-panel');
  panel.append(el('h3', 'sign-in-title', title), el('p', 'sign-in-words', words), button(label, 'lock', 'button', signIn));
  return panel;
}

function visitorRsvpPanel(inv, view = visitorView(inv)) {
  const holder = el('div', 'visitor-rsvp-holder');
  view.then(shown => holder.replaceChildren(shown.seatRsvp ? partyRsvpLink(inv) : visitorRsvp(shown, `/open/invitation/${inv.id}`, inv.look))).catch(err => toast(err.message));
  return holder;
}

function shown(id) {
  return parties(id).filter(p => inTab(p, state.tab) && (!state.category || p.category === state.category));
}

export function celebrationBand(c) {
  const band = el('div', 'gala-band' + (c.imageUrl ? ' has-image' : ''));
  if (c.imageUrl) {
    band.style.backgroundImage = `url("${c.imageUrl}")`;
  }
  const words = el('div', 'gala-words');
  if (c.subtitle) {
    words.append(el('div', 'gala-kicker', c.subtitle));
  }
  words.append(el('div', 'gala-title', c.title));
  const when = whenParts(c);
  const line = [when.day, when.time, c.location].filter(Boolean).join(' · ');
  if (line) {
    words.append(el('div', 'gala-when', line));
  }
  band.append(words);
  const buttons = c.links.map(l => ({text: l.text, href: l.url}));
  if (celebrationUpcoming(c)) {
    buttons.push({text: 'Add to Calendar', href: celebrationCalendarLink(c), icon: 'calendar'});
  }
  for (const b of buttons) {
    const a = el('a', 'button button-small gala-button');
    if (b.icon) {
      a.append(svg(b.icon));
    }
    a.append(el('span', '', b.text));
    a.href = b.href;
    a.target = '_blank';
    a.rel = 'noopener';
    band.append(a);
  }
  if (!visitor && state.model.runsCelebrations.has(c.id)) {
    band.append(button('Celebration settings', 'gear', 'button button-small gala-button', () => openCelebration(c)));
  }
  return band;
}

function editMenu(inv) {
  const c = celebration(shownCelebration());
  const items = [];
  if (state.model.runsCelebrations.has(c.id)) {
    items.push({icon: 'gear', words: 'Celebration settings', note: 'Tickets on sale, parties, site theme', run: () => openCelebration(c)});
  }
  if (inv.host) {
    items.push({icon: 'mail', words: 'Invitation on Gather', note: 'The card, pages, guest list and email', run: () => {
      location.href = appOrigin('gather') + inv.path;
    }});
  }
  if (state.model.runsCelebrations.has(c.id)) {
    items.push(
      {icon: 'doc', words: 'Edit Pages', note: 'The sidebar’s pages: order, who sees them, your own', run: () => openPages(c.id)},
      {icon: 'list', words: 'Edit Sidebar Buttons', note: 'The buttons at the sidebar’s foot: add, order, link', run: () => openSidebarButtons(c.id)},
    );
  }
  if (!items.length) {
    return null;
  }
  const toggle = el('button', 'invitation-edit');
  toggle.type = 'button';
  toggle.append(svg('edit'), el('span', '', 'Edit'));
  const holder = dropMenu(toggle, items);
  holder.classList.add('invitation-edit-holder');
  return holder;
}

function invitationSection(inv, part) {
  const section = themed(el('section', 'invitation-section is-' + part), inv.look);
  const column = el('div', 'invitation-column invite-column');
  const above = el('div', 'invite-sheets is-above');
  const stage = el('div', 'invitation-stage invite-stage');
  const below = el('div', 'invite-sheets is-below');
  const side = el('div', 'invitation-side');
  column.append(above, stage, below);
  section.append(column, side);
  const showDeck = details => {
    const item = fillDeck(inv.look, deckOf(inv, inv.pages), invitationPageId(), above, below, picked => {
      history.replaceState(null, '', invitationPath(picked.card ? '' : picked.id));
      showDeck(details);
      renderChrome();
    });
    stage.replaceChildren(item.card ? inviteCard({...cardWords(inv, details), hostedBy: '', hosts: []}) : openSheet(inv.look, item));
  };
  const ahead = state.ahead?.id === inv.id ? state.ahead : {};
  const fillSide = (details, sales) => {
    side.replaceChildren();
    if (details.household.length && inv.status !== 'cancelled' && !inv.passed) {
      side.append(rsvpPanel(inv, details, redraw, sales));
    }
  };
  if (visitor) {
    showDeck({hosts: []});
    if (inv.status !== 'cancelled') {
      side.append(visitorRsvpPanel(inv, ahead.view));
    }
    return section;
  }
  const edit = editMenu(inv);
  if (edit) {
    section.classList.add('has-edit');
    section.append(edit);
  }
  const redraw = async () => fillSide(await loadDetails(inv));
  loadDetails(inv, ahead.details).then(details => {
    showDeck(details);
    fillSide(details, ahead.sales);
    noteOpened(inv, details);
  });
  return section;
}

function polaroid({photo, label}, i) {
  const b = el('button', 'polaroid');
  b.type = 'button';
  b.style.setProperty('--tilt-share', String([-1, 0.6, -0.4, 1, -0.8, 0.4, -0.6, 0.8][i % 8]));
  b.setAttribute('aria-label', 'Open full size');
  b.append(lazyImage('', photo.thumb), el('span', 'polaroid-caption', label));
  b.addEventListener('click', () => openPhotoLightbox(photo.image));
  return b;
}

function highlightYear(y) {
  const year = el('div', 'past-year');
  const top = el('div', 'past-year-head');
  top.append(el('h2', 'past-year-title', celebrationLabel(y)));
  const links = el('div', 'past-year-links');
  if (y.inv.album) {
    const album = el('a', 'button button-small');
    album.append(svg('image'), el('span', '', 'See album'));
    album.href = y.inv.album;
    album.target = '_blank';
    album.rel = 'noopener';
    links.append(album);
  }
  top.append(links);
  year.append(top, polaroidWall(yearPhotos(y)));
  return year;
}

function yearPhotos(y) {
  const label = celebrationLabel(y);
  return y.inv.highlights.map(photo => ({photo, label}));
}

function polaroidWall(photos) {
  const wall = el('div', 'polaroids');
  wall.append(...photos.map(polaroid));
  return wall;
}

function albumMenu(years) {
  const albums = years.filter(y => y.inv.album);
  if (!albums.length) {
    return null;
  }
  const toggle = el('button', 'button button-small');
  toggle.type = 'button';
  toggle.append(svg('image'), el('span', '', 'See album'), svg('chevron-down'));
  return dropMenu(toggle, albums.map(y => ({icon: 'image', words: celebrationLabel(y), run: () => window.open(y.inv.album, '_blank', 'noopener')})));
}

function mixedWall(years) {
  const photos = years.flatMap(yearPhotos);
  for (let i = photos.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    [photos[i], photos[j]] = [photos[j], photos[i]];
  }
  return polaroidWall(photos);
}

export function photosPage() {
  setTitle('Photos');
  const c = celebration(shownCelebration());
  const years = c ? highlightYears(c) : [];
  const page = themedPage('photos-page');
  const own = years.length > 0 && years[0].id === c.id;
  const head = el('div', 'page-head');
  head.append(pageHeadMain(own ? 'Highlights' : 'Highlights from past years', c ? c.title : 'Photos'));
  page.append(head);
  if (!years.length) {
    page.append(el('p', 'panel-empty', 'No photos yet.'));
    return page;
  }
  const shown = el('div', 'past-years');
  const album = el('div', 'past-album');
  const menu = albumMenu(years);
  const show = focus => {
    if (!focus && years.length > 1) {
      album.replaceChildren(...(menu ? [menu] : []));
      shown.replaceChildren(mixedWall(years));
      return;
    }
    album.replaceChildren();
    shown.replaceChildren(...years.filter(y => !focus || y.id === focus).map(highlightYear));
  };
  if (years.length > 1) {
    const chips = el('div', 'past-chips');
    const chip = (label, focus) => {
      const b = el('button', 'past-chip' + (focus ? '' : ' is-active'), label);
      b.type = 'button';
      b.addEventListener('click', () => {
        for (const other of chips.children) {
          other.classList.toggle('is-active', other === b);
        }
        show(focus);
      });
      return b;
    };
    chips.append(chip('All years', ''), ...years.map(y => chip(celebrationLabel(y), y.id)), album);
    page.append(chips);
  }
  show('');
  page.append(shown);
  return page;
}

export function invitationPage() {
  const inv = shownInvitation();
  setTitle(inv.name);
  return invitationSection(inv, 'card');
}

export function rsvpPage() {
  const inv = shownInvitation();
  setTitle('RSVP');
  return invitationSection(inv, 'rsvp');
}

function grid(id) {
  const wrap = el('div');
  const items = shown(id);
  if (!items.length) {
    const panel = el('div', 'panel');
    const words = {
      available: currentCelebration()?.salesClosed ? 'No parties have room right now.' : 'No parties have tickets right now - check the waitlist, or see all upcoming parties.',
      waitlist: 'No upcoming parties have a waitlist.',
      upcoming: 'No parties coming up yet.',
      past: 'No party has happened yet.',
    };
    panel.append(el('div', 'panel-empty', state.category ? 'Nothing matches.' : words[state.tab]));
    wrap.append(panel);
    return wrap;
  }
  const g = el('div', 'card-grid');
  for (const p of items) {
    g.append(partyCard(p));
  }
  wrap.append(g);
  return wrap;
}

export function partiesPage() {
  state.tab = listTab();
  const filled = shownTabs(false);
  if (filled.length && !filled.some(t => t.key === state.tab)) {
    state.tab = filled[0].key;
  }
  state.category = listCategory();
  const c = currentCelebration();
  setTitle('Parties');
  const page = themedPage();
  if (c && !c.inv) {
    page.append(celebrationBand(c));
  }
  const head = el('div', 'page-head');
  const main = pageHeadMain('Community Fun(d)raiser Parties', c ? c.title : '');
  if (state.model.settings.partiesIntro) {
    main.append(el('p', 'page-intro', state.model.settings.partiesIntro));
  }
  head.append(main);
  const options = state.model.celebrations
    .filter(x => x.id === state.celebration || parties(x.id).length)
    .map(x => ({key: x.id, label: celebrationLabel(x)}));
  if (options.length > 1 && !(c && c.inv)) {
    head.append(selectPill('calendar', options, state.celebration, picked => {
      state.celebration = picked;
      history.replaceState(null, '', partiesPath());
      render();
    }));
  }
  page.append(head);

  const bar = el('div', 'list-bar');
  const list = el('div');
  const paint = () => list.replaceChildren(grid(state.celebration));
  const paintTabs = () => {
    bar.replaceChildren();
    bar.append(tabStrip(shownTabs(true), state.tab, 2, key => {
      state.tab = key;
      history.pushState(null, '', listPath(state.tab, state.category));
      paintTabs();
      paint();
      renderChrome();
    }));
    const filter = el('label', 'select-pill filter-pill');
    filter.append(svg('list'));
    const sel = el('select');
    sel.append(new Option('All categories', ''));
    for (const cat of categoriesOf(state.celebration)) {
      const o = new Option(cat.title, cat.id);
      o.selected = state.category === cat.id;
      sel.append(o);
    }
    sel.addEventListener('change', () => {
      state.category = sel.value;
      history.pushState(null, '', listPath(state.tab, state.category));
      paint();
    });
    filter.append(sel, svg('chevron-down'));
    bar.append(filter);
  };
  paintTabs();
  paint();
  page.append(bar, list);
  setSearch('Search parties by title, host, or keyword…', searchParties);
  return page;
}
