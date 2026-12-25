import {el} from '/elements.js';
import {standardWords} from '/themes.js';
import {sendTo, readView, showGone, loadFailed, rsvpPanels} from '/extrsvp.js';

const api = '/open/ext/' + encodeURIComponent(location.pathname.split('/').filter(Boolean).pop());
const send = sendTo(api);
const card = document.getElementById('card');

function paint(view) {
  document.title = view.title + ' · You’re invited';
  const body = el('div', 'body');
  body.append(el('div', 'kicker', view.cancelled ? 'This event is cancelled' : view.past ? 'This event has passed' : 'You’re invited'));
  body.append(el('h1', '', view.title));
  body.append(el('div', 'when', view.day + (view.hours ? ' · ' + view.hours : '')));
  if (view.place || view.location) {
    body.append(el('div', 'where', [view.place, view.location].filter(Boolean).join(', ')));
  }
  if (view.hosts.length) {
    body.append(el('div', 'hosts', 'Invited by ' + view.hosts.join(' and ') + (view.name ? ' · for ' + view.name : '')));
  }
  if (view.description) {
    body.append(el('div', 'words', view.description));
  }
  if (view.flyer) {
    const flyer = el('a', 'flyer');
    flyer.href = view.flyer;
    flyer.target = '_blank';
    const img = el('img');
    img.src = view.flyer;
    img.alt = 'The flyer';
    flyer.append(img);
    body.append(flyer);
  }
  if (!view.cancelled) {
    body.append(...rsvpPanels(view, standardWords, send, load));
  }
  card.replaceChildren(el('div', 'banner'), body);
}

async function load() {
  const view = await readView(await fetch(api), card);
  if (view) {
    paint(view);
  }
}

load().catch(() => showGone(card, loadFailed));
