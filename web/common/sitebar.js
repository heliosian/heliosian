import {queries} from '/rail.js';
import {noteError, openFeedback} from '/feedback.js';
import {appOrigin, currentApp} from '/origins.js';
import {el, svg} from '/elements.js';

const unusedOrder = ['who', 'when', 'team', 'celebrate', 'loop', 'wiki'];
const listKey = 'sites-shown';

let known = JSON.parse(localStorage.getItem(listKey) || '[]');

function photosAfterTeam(sites) {
  const photos = sites.find(s => s.key === 'photos');
  const rest = sites.filter(s => s !== photos);
  const team = rest.findIndex(s => s.key === 'team');
  return photos && team >= 0 ? [...rest.slice(0, team + 1), photos, ...rest.slice(team + 1)] : sites;
}

function byUse(sites) {
  const kept = document.cookie.match(/(?:^|; )sites=([^;]*)/);
  const order = kept ? kept[1].split('|')[3].split(':') : unusedOrder;
  const place = s => (order.includes(s.key) ? order.indexOf(s.key) : order.length);
  return photosAfterTeam([...sites].sort((a, b) => place(a) - place(b)));
}

async function readSites() {
  const a = await queries({
    apps: '(from APP (where (!= key "home")) (order order asc) (columns key name subtitle))',
    shown: '(from APP @a (where (exists EFFECTIVE_MEMBER (= group @a.visible_to) (= person @viewer))) (columns key))',
    admin: '(from APP (where (= key "home") (admin_of "home")) (columns key))',
  });
  const shown = new Set(a.shown.result);
  const all = a.admin.result.length > 0;
  return a.apps.result.map(id => a.apps.resources.APP[id])
    .filter(x => all || shown.has(x.id) || x.key === currentApp())
    .map(x => ({key: x.key, name: x.name, tagline: x.subtitle || ''}));
}

export function sites() {
  return byUse(known);
}

function shortName(site) {
  return site.name.replace(/^(Helios |HCA-)/, '');
}

export function siteMark(key) {
  return `/brand/apps/${key}.png`;
}

const hoverGrace = 150;

export function hoverMenu(button, menu, open, close) {
  let timer;
  const enter = e => {
    if (e.pointerType !== 'mouse') {
      return;
    }
    clearTimeout(timer);
    open();
  };
  const leave = e => {
    if (e.pointerType !== 'mouse') {
      return;
    }
    clearTimeout(timer);
    timer = setTimeout(close, hoverGrace);
  };
  for (const node of [button, menu]) {
    node.addEventListener('pointerenter', enter);
    node.addEventListener('pointerleave', leave);
  }
}

export function hoverClick(e) {
  if (matchMedia('(hover: none)').matches) {
    return false;
  }
  return !e.pointerType || e.pointerType === 'mouse';
}

export function closeBarMenus() {
  for (const menu of document.querySelectorAll('.user-menu, .site-menu, .spoof-menu')) {
    menu.hidden = true;
  }
}

function siteLink(key, words) {
  const a = el('a', 'site-link' + (key === 'home' ? ' site-home' : ''), words);
  a.href = appOrigin(key);
  a.dataset.site = key;
  if (key === currentApp()) {
    a.setAttribute('aria-current', 'page');
  }
  return a;
}

function siteRow(site) {
  const row = el('a', 'site-row' + (site.key === currentApp() ? ' is-current' : ''));
  row.href = appOrigin(site.key);
  row.dataset.site = site.key;
  const icon = el('img');
  icon.src = siteMark(site.key);
  icon.alt = '';
  const text = el('span');
  text.append(el('span', 'site-row-name', site.name), el('span', 'site-row-tagline', site.tagline));
  row.append(icon, text);
  return row;
}

const nav = el('nav', 'topbar-sites');
nav.setAttribute('aria-label', 'Sites');
const more = el('button', 'site-more');
more.type = 'button';
more.setAttribute('aria-haspopup', 'menu');
more.append(el('span', '', 'More sites'), svg('chevron-down'));
const menu = el('div', 'site-menu');
menu.hidden = true;

function fit() {
  const links = [...nav.querySelectorAll('.site-link')];
  for (const a of links) {
    a.hidden = false;
  }
  for (let i = links.length - 1; i > 0 && nav.scrollWidth > nav.clientWidth; i--) {
    links[i].hidden = true;
  }
  const phone = !nav.clientWidth;
  for (const row of menu.querySelectorAll('.site-row')) {
    const a = links.find(l => l.dataset.site === row.dataset.site);
    row.hidden = !phone && Boolean(a) && !a.hidden;
  }
  more.classList.toggle('is-current', Boolean(menu.querySelector('.site-row.is-current:not([hidden])')));
}

function paint() {
  const list = sites();
  nav.replaceChildren(siteLink('home', 'Home'), ...list.map(s => siteLink(s.key, shortName(s))), more);
  menu.replaceChildren(siteRow({key: 'home', name: 'Heliosian', tagline: 'Home'}), ...list.map(siteRow), menuFoot());
  fit();
}

function openMenu(anchor) {
  closeBarMenus();
  menu.hidden = false;
  placeMenu(anchor, menu);
}

export function placeMenu(anchor, node) {
  const gap = 8;
  const at = anchor.getBoundingClientRect();
  const low = at.top > innerHeight / 2;
  const left = Math.max(gap, Math.min(at.left, innerWidth - node.offsetWidth - gap));
  node.style.left = left + 'px';
  node.style.top = low ? 'auto' : at.bottom + gap + 'px';
  node.style.bottom = low ? innerHeight - at.top + gap + 'px' : 'auto';
  node.style.maxHeight = (low ? at.top : innerHeight - at.bottom) - 2 * gap + 'px';
}

export function initSites(bar, brand) {
  brand.after(nav);
  document.body.append(menu);
  paint();
  new ResizeObserver(fit).observe(nav);
  document.fonts.ready.then(fit);
  readSites().then(list => {
    known = list;
    localStorage.setItem(listKey, JSON.stringify(list));
    paint();
  }).catch(err => noteError('sites: ' + err.message));
  const close = () => {
    menu.hidden = true;
  };
  hoverMenu(more, menu, () => openMenu(more), close);
  more.addEventListener('click', e => {
    e.stopPropagation();
    if (menu.hidden) {
      openMenu(more);
    } else if (!hoverClick(e)) {
      close();
    }
  });
  brand.addEventListener('click', e => {
    if (nav.clientWidth) {
      return;
    }
    e.preventDefault();
    e.stopPropagation();
    if (menu.hidden) {
      openMenu(brand);
    } else {
      close();
    }
  });
  document.addEventListener('click', close);
  document.addEventListener('keydown', e => {
    if (e.key === 'Escape') {
      close();
    }
  });
}

function menuFoot() {
  const foot = document.createElement('div');
  foot.className = 'site-foot';
  foot.append(feedbackLine(), repoLine());
  return foot;
}

function feedbackLine() {
  const line = document.createElement('button');
  line.type = 'button';
  line.className = 'site-feedback';
  const mark = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  mark.setAttribute('viewBox', '0 0 24 24');
  mark.setAttribute('aria-hidden', 'true');
  const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  path.setAttribute('d', 'M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z');
  mark.append(path);
  line.append(mark, document.createTextNode('Report a problem or idea'));
  line.addEventListener('click', () => {
    closeBarMenus();
    openFeedback();
  });
  return line;
}

function repoLine() {
  const line = document.createElement('a');
  line.className = 'site-repo';
  line.href = 'https://github.com/heliosian/heliosian';
  line.target = '_blank';
  line.rel = 'noopener';
  const mark = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  mark.setAttribute('viewBox', '0 0 24 24');
  mark.setAttribute('aria-hidden', 'true');
  const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  path.setAttribute('d', 'M12 .5C5.37.5 0 5.87 0 12.5c0 5.3 3.44 9.8 8.21 11.39.6.11.82-.26.82-.58 0-.29-.01-1.05-.02-2.06-3.34.73-4.04-1.61-4.04-1.61-.55-1.39-1.34-1.76-1.34-1.76-1.09-.75.08-.73.08-.73 1.21.09 1.84 1.24 1.84 1.24 1.07 1.84 2.81 1.31 3.5 1 .11-.78.42-1.31.76-1.61-2.67-.3-5.47-1.33-5.47-5.93 0-1.31.47-2.38 1.24-3.22-.12-.3-.54-1.52.12-3.18 0 0 1.01-.32 3.3 1.23a11.5 11.5 0 0 1 6 0c2.29-1.55 3.3-1.23 3.3-1.23.66 1.66.24 2.88.12 3.18.77.84 1.24 1.91 1.24 3.22 0 4.61-2.81 5.62-5.49 5.92.43.37.81 1.1.81 2.22 0 1.6-.01 2.9-.01 3.29 0 .32.22.7.83.58A12.01 12.01 0 0 0 24 12.5C24 5.87 18.63.5 12 .5z');
  mark.append(path);
  line.append(mark, document.createTextNode('Built for the community, by the community'));
  return line;
}
