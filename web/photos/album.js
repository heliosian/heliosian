import {photosOf, pictureUrl, photoPath, dateOf, countOf} from './state.js';
import {el, svg, button, iconButton, lazyImage} from '/elements.js';
import {setTitle} from '/shell.js';
import {navigate, render, trail} from '/router.js';
import {coverImage, coversAtOnce} from './covers.js';
import {layRows} from './rows.js';
import {sheet} from './sheet.js';
import {pixelsOf} from './sharp.js';
import {photoFeed} from './feed.js';
import {openViewer, lengthOf} from './viewer.js';

const narrow = 600;
const smallEnough = 800;
let shown = null;
let watch = null;

function photoTile(a, photo, n, onOpen) {
  const node = el('a', 'photo-tile');
  node.href = photoPath(a, photo);
  node.setAttribute('aria-label', `${photo.kind === 'video' ? 'Video' : 'Photo'} ${n + 1}`);
  node.addEventListener('click', e => onOpen(e, n));
  node.append(coverImage(box => pictureUrl(a, photo, photo.kind === 'photo' && pixelsOf(box) > smallEnough ? 'medium' : 'small'), pictureUrl(a, photo, 'thumb')));
  if (photo.kind === 'video') {
    const length = el('span', 'photo-length', lengthOf(photo));
    length.append(svg('play'));
    node.append(length);
  }
  return node;
}

function photoGrid(a, photos, onOpen) {
  const node = el('div', 'photo-grid');
  const tiles = sheet(node, n => photoTile(a, photos[n], n, onOpen));
  return {node, tiles, fit: (width, room, small) => tiles.lay(layRows(photos, width, small ? 150 : 220, small ? 3 : 4)), scrolled: () => {}};
}

function leaveViewer(a) {
  if (history.state && history.state.viewer) {
    history.back();
    return;
  }
  history.replaceState({trail: trail()}, '', a.path);
  render();
}

function view(at, n) {
  const {a, photos} = at;
  at.seen = n;
  openViewer(a, photos, n, {
    onClose: () => leaveViewer(a),
    onStep: next => {
      at.seen = next;
    },
  });
}

function open(at, n) {
  history.replaceState({...history.state, scroll: document.querySelector('#main').scrollTop}, '');
  history.pushState({viewer: true, trail: trail()}, '', photoPath(at.a, at.photos[n]));
  view(at, n);
}

function hero(a, photos) {
  const first = photos.find(p => p.kind === 'photo');
  if (!first) {
    return [];
  }
  const picture = lazyImage('album-hero', pictureUrl(a, first, 'medium'));
  picture.style.backgroundImage = `url("${pictureUrl(a, first, 'small')}")`;
  return [picture];
}

function visible() {
  const main = document.querySelector('#main');
  const {top, bottom: end} = main.getBoundingClientRect();
  const bottom = end - parseFloat(getComputedStyle(main).paddingBottom);
  const from = Math.max(top, document.querySelector('#topbar').getBoundingClientRect().bottom);
  return {main, top: from, bottom, middle: (from + bottom) / 2};
}

function goTo(at, n) {
  const {main, middle} = visible();
  const {top, bottom} = at.view.tiles.at(n);
  main.scrollTop += (top + bottom) / 2 - middle;
  at.here = {n, top: main.scrollTop};
}

function reveal(at, n) {
  const {top, bottom} = visible();
  const box = at.view.tiles.at(n);
  if (box.top < top || box.bottom > bottom) {
    goTo(at, n);
  }
  scrolled(at);
}

function sizeOf(at) {
  const {top, bottom} = visible();
  return {width: at.body.clientWidth, room: bottom - top};
}

function fit(at) {
  const {width, room} = sizeOf(at);
  if (!at.view || !width || (width === at.size.width && room === at.size.room)) {
    return;
  }
  at.size = {width, room};
  const {here} = at;
  at.view.fit(width, room, width < narrow);
  if (here.n >= 0) {
    goTo(at, here.n);
  }
  scrolled(at);
}

function scrolled(at) {
  const {width, room} = sizeOf(at);
  if (!at.view || width !== at.size.width || room !== at.size.room) {
    return;
  }
  const {main, top, bottom, middle} = visible();
  const {tiles} = at.view;
  if (main.scrollTop !== at.here.top) {
    const n = tiles.at(0).top > top ? -1 : tiles.below(middle);
    at.here = {n, top: main.scrollTop};
  }
  tiles.show(top, bottom);
  at.view.scrolled(main.scrollTop, room, () => {
    const now = visible();
    return tiles.seen(now.top, now.bottom);
  });
}

function choose(at, feed) {
  const make = feed ? photoFeed : photoGrid;
  at.view = make(at.a, at.photos, (e, n) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey) {
      return;
    }
    e.preventDefault();
    open(at, n);
  });
  at.size = {};
  at.body.replaceChildren(at.view.node);
  fit(at);
  const other = iconButton(feed ? 'collage' : 'single', feed ? 'Show as a collage' : 'Show one photo at a time', 'album-switch', () => {
    localStorage.setItem('albumView', feed ? 'collage' : 'feed');
    choose(at, !feed);
  });
  at.toggle.replaceChildren(other);
}

function show(at, photos, id) {
  const {a, head, line, body} = at;
  line.prepend([dateOf(a), countOf(photos)].filter(Boolean).join(' · '));
  if (!photos.length) {
    body.replaceChildren(el('p', 'album-none', 'No photos here yet.'));
    return;
  }
  const pictures = hero(a, photos);
  head.prepend(...pictures);
  head.classList.toggle('has-hero', pictures.length > 0);
  at.photos = photos;
  choose(at, localStorage.getItem('albumView') === 'feed');
  if (id) {
    viewPhoto(at, id);
    return;
  }
  if (history.state && history.state.scroll) {
    document.querySelector('#main').scrollTop = history.state.scroll;
    return;
  }
  const wanted = new URLSearchParams(location.search).get('photo');
  const n = wanted ? photos.findIndex(p => p.id === wanted) : -1;
  if (n >= 0) {
    goTo(at, n);
    scrolled(at);
    at.view.tiles.item(n).classList.add('is-found');
  }
}

function viewPhoto(at, id) {
  const n = at.photos ? at.photos.findIndex(p => p.id === id) : -1;
  if (n >= 0) {
    view(at, n);
  }
}

function read(at, id) {
  const {a, page, body} = at;
  body.replaceChildren(el('p', 'album-none', 'Loading photos…'));
  photosOf(a).then(photos => {
    if (page.isConnected) {
      show(at, photos, id);
    }
  }, () => {
    const again = button('Try again', 'sync', 'button button-small', () => read(at, id));
    const none = el('div', 'album-none');
    none.append(el('p', '', 'The photos did not load.'), again);
    body.replaceChildren(none);
  });
}

export function albumPage(a, id) {
  setTitle(a.name);
  if (shown && shown.a.id === a.id && shown.page.isConnected) {
    if (id) {
      viewPhoto(shown, id);
    } else if (shown.view && shown.seen !== undefined) {
      const {seen} = shown;
      requestAnimationFrame(() => reveal(shown, seen));
      shown.seen = undefined;
    }
    return shown.page;
  }
  coversAtOnce(24);
  const page = el('div', 'album-page');
  const head = el('header', 'album-head');
  const line = el('p', 'album-about');
  const source = el('a', 'album-source');
  source.href = a.url;
  source.target = '_blank';
  source.rel = 'noopener';
  source.title = 'Open on Vidigami, which asks you to sign in';
  source.append(svg('sync'), 'Vidigami');
  line.append(source);
  const back = iconButton('chevron-left', 'Back', 'album-back', () => (trail().length ? history.back() : navigate('/')));
  head.append(back, el('h1', '', a.name), line);
  const body = el('div', 'album-body');
  const toggle = el('div', 'album-toggle');
  page.append(toggle, head, body);
  const at = {a, page, head, line, body, toggle, size: {}, here: {n: -1, top: 0}};
  shown = at;
  const main = document.querySelector('#main');
  main.onscroll = () => scrolled(shown);
  if (watch) {
    watch.disconnect();
  }
  watch = new ResizeObserver(() => fit(at));
  watch.observe(main);
  watch.observe(body);
  read(shown, id);
  return page;
}
