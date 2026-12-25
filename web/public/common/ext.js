import {el, svg} from '/elements.js';
import {loadThemes, addShownThemes, themed, sidebarIn, lookWords, lookFrom} from '/themes.js';
import {inviteHead, madeWith} from '/sidebar.js';
import {andList} from '/andlist.js';
import {sealedEnvelope, inviteCard, showOpenedCard} from '/envelope.js';
import {sendTo, readView, showGone, loadFailed, rsvpPanels} from '/extrsvp.js';
import {openSheet, fillDeck} from '/sheets.js';
import {visitorRsvp} from '/visitorrsvp.js';
import {seatRsvp} from '/seatrsvp.js';
const token = location.pathname.split('/').filter(Boolean).pop();
const preview = location.pathname.startsWith('/preview/');
const visitor = document.documentElement.hasAttribute('data-visitor') && location.pathname.startsWith('/g/');
const api = (visitor ? '/open/invitation/' : '/open/ext/') + encodeURIComponent(token);
const send = preview ? keep : sendTo(api);
const root = document.getElementById('invite');
let view = null;
let opened = false;
let shownPage = '';
let made = 0;

function person(key) {
  return key === '' || key === view.key ? view : [...view.family, ...view.brought].find(p => p.key === key);
}

function keep(method, path, body) {
  if (path === '') {
    person(body.key).answer = body.answer;
  } else if (path === '/reply') {
    view.replies = view.replies.filter(r => !(r.question === body.question && (r.person || '') === body.person && (r.family || '') === body.family));
    if (body.value !== '') {
      view.replies.push(body);
    }
  } else if (path === '/guest' && method === 'POST') {
    made += 1;
    view.brought.push({key: 'preview-guest-' + made, name: body.name, kid: body.child});
  } else if (path === '/guest') {
    view.brought = view.brought.filter(p => p.key !== body.key);
  } else if (path === '/comment') {
    view.notes.push({text: body.text});
  }
  return Promise.resolve(null);
}

function lookOf() {
  return lookFrom(view);
}

function card() {
  return inviteCard({
    look: lookOf(), name: view.title, subtitle: view.subtitle || '', cancelled: view.cancelled, start: view.start || '', end: view.end || '', hours: view.hours || '',
    location: view.location || '', place: view.place || '', description: view.description || '', hosts: view.hosts, hostedBy: view.hostedBy || '',
  });
}

function sideHead(show) {
  const head = inviteHead({
    href: location.pathname, name: view.title, look: lookOf(), start: view.start || '', end: view.end || '', hours: view.hours || '', calendar: view.calendar || '',
    place: view.place || '', location: view.location || '', hostedBy: view.hostedBy || '', hosts: view.hosts,
  });
  head.querySelector('.nav-invite-top').addEventListener('click', ev => {
    ev.preventDefault();
    if (show) {
      show({id: ''});
    }
  });
  return head;
}

function sideLink(item, show) {
  const a = el('a', item.id === shownPage ? 'is-active' : '');
  a.href = '#';
  a.append(svg(item.card ? 'mail' : 'doc'), el('span', '', item.card ? 'Invitation' : item.title));
  a.addEventListener('click', ev => {
    ev.preventDefault();
    show(item);
  });
  return a;
}

function paint() {
  document.title = view.title + ' · You’re invited';
  const page = themed(el('div', 'invite-page'), lookOf());
  const column = el('div', 'invite-column');
  const above = el('div', 'invite-sheets is-above');
  const stage = el('div', 'invite-stage');
  const below = el('div', 'invite-sheets is-below');
  const side = el('div', 'invite-side');
  column.append(above, stage, below);
  page.append(column, side);
  const nav = el('nav', 'app-nav');
  const sidebar = el('aside', 'sidebar');
  sidebar.append(nav);
  const shell = el('div', 'ext-shell');
  shell.append(...(view.seatRsvp && !view.pages.length ? [] : [sidebar]), page);
  root.replaceChildren(...(preview ? [previewBar()] : []), shell);
  sidebarIn(lookOf());
  nav.replaceChildren(sideHead(null), madeWith());
  if (view.signIn) {
    page.classList.add('is-gate');
    const gate = themed(el('article', 'invite-card invite-gate'), lookOf());
    const art = el('div', 'card-art');
    art.setAttribute('aria-hidden', 'true');
    const body = el('div', 'card-body');
    body.append(el('h1', 'card-title', view.title), el('div', 'card-rule'), seatRsvp(view.seatRsvp, '', null, true));
    gate.append(art, body);
    stage.replaceChildren(gate);
    return;
  }
  const deck = [{id: '', title: view.title, card: true}, ...view.pages.map(p => ({...p, pictureUrl: p.picture || ''}))];
  const show = item => {
    shownPage = item.id;
    paintDeck();
    column.scrollIntoView({behavior: 'smooth', block: 'start'});
  };
  const paintDeck = from => {
    const item = fillDeck(lookOf(), deck, shownPage, above, below, show);
    if (item.card) {
      showOpenedCard(stage, card(), from);
    } else {
      stage.replaceChildren(openSheet(lookOf(), item));
    }
    nav.replaceChildren(sideHead(show), ...deck.map(p => sideLink(p, show)), madeWith());
  };
  const fill = from => {
    paintDeck(from);
    if (view.seatRsvp || view.seatPreview) {
      page.classList.add('is-party');
      const closed = view.cancelled ? 'This event was cancelled.' : view.past ? 'This event has passed.' : '';
      side.replaceChildren(seatRsvp(view.seatRsvp, closed, view.seatPreview));
      return;
    }
    side.replaceChildren(...(view.cancelled ? [] : visitor ? [visitorRsvp(view, api, lookOf())] : rsvpPanels(view, lookWords(lookOf()), send, load)));
  };
  if (opened || view.seatRsvp || view.seatPreview) {
    fill();
    return;
  }
  page.classList.add('is-sealed');
  const to = visitor ? 'For you' : view.family.length ? 'For ' + andList(['you', ...view.family.map(p => p.name.split(' ')[0])]) : 'For ' + view.name;
  stage.append(sealedEnvelope(lookOf(), view.title, to, from => {
    opened = true;
    page.classList.remove('is-sealed');
    fill(from);
  }));
}

function previewBar() {
  const bar = el('div', 'preview-bar');
  const back = el('a', 'preview-bar-back', 'Back to editing');
  back.href = '/';
  if (history.length > 1) {
    back.addEventListener('click', ev => {
      ev.preventDefault();
      history.back();
    });
  }
  const again = el('button', 'preview-bar-again', 'Start over');
  again.type = 'button';
  again.addEventListener('click', () => location.reload());
  const note = view.seatPreview ? 'Party RSVP preview. Nothing here is saved or sent.' : `Preview as the McBirds: ${andList([view.name, ...view.family.map(p => p.name)].map(n => n.split(' ')[0]))}. Nothing here is saved or sent.`;
  bar.append(el('span', '', note), again, back);
  return bar;
}

async function load() {
  if (preview && view) {
    paint();
    return;
  }
  if (visitor) {
    const sent = JSON.parse(document.getElementById('invitation').textContent);
    addShownThemes(sent.themes);
    view = sent.view;
  } else {
    const res = preview
      ? await fetch('/api/do/preview-invitation', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({group: token})})
      : await fetch(api);
    const read = await readView(res, root);
    if (!read) {
      return;
    }
    view = read;
  }
  if (view.signIn) {
    const byId = await fetch(view.seatRsvp.replace(/\/seat-rsvp$/, ''));
    if (byId.ok) {
      view = await byId.json();
    }
  }
  await loadThemes([view.theme, view.envelope, view.seal, view.liner]);
  paint();
}

load().catch(() => showGone(root, loadFailed));
