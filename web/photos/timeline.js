import {state, feedHeld, readFeed, sayDay, coverUrl, onGoogle, opensOn, pictureUrl} from './state.js';
import {el, svg, link, button} from '/elements.js';
import {setTitle} from '/shell.js';
import {coverImage, coversAtOnce} from './covers.js';
import {sharpen, pixelsOf} from './sharp.js';
import {sourceLabel} from './pages.js';
import {modeSwitch} from './modes.js';
import {lengthOf} from './viewer.js';

const atOnce = 10;
const thumbEnough = 440;
const settleTime = 200;
const sharps = new WeakMap();
let drawn = atOnce;

function googleLogo() {
  const logo = el('img');
  logo.src = '/google.svg';
  logo.alt = '';
  return logo;
}

function categoryOf(a) {
  const category = state.categories.find(c => c.id === a.category);
  return category ? category.name : '';
}

function away(a, className) {
  const node = el('a', className);
  Object.assign(node, {href: a.url, target: '_blank', rel: 'noopener', title: `Opens on ${opensOn(a)}`});
  return node;
}

function headOf(mark, name, day, source) {
  const head = el('header', 'post-head');
  const words = el('div', 'post-words');
  const line = el('div', 'album-line');
  line.append(...(day ? [el('span', '', day)] : []), ...source);
  words.append(name, line);
  head.append(mark, words);
  return head;
}

function whereTo(a, node) {
  const category = categoryOf(a);
  if (category) {
    node.append(el('span', 'post-category', category), svg('chevron-right'));
  }
  node.append(el('span', 'post-album', a.name));
  return node;
}

function picture(post, a, photo, big, more) {
  const node = link(`${a.path}?${new URLSearchParams({photo: photo.id})}`, 'post-picture');
  node.setAttribute('aria-label', more ? `See all ${post.items} in ${a.name}` : `${photo.kind === 'video' ? 'Video' : 'Photo'} in ${a.name}`);
  const thumb = pictureUrl(a, photo, 'thumb');
  node.append(coverImage(box => (pixelsOf(box) > thumbEnough ? pictureUrl(a, photo, 'small') : thumb), thumb));
  if (big) {
    node.style.setProperty('--ratio', photo.width / photo.height);
    if (photo.kind === 'photo') {
      node.dataset.sharp = '';
      sharps.set(node, {a, photo});
    }
  }
  if (more) {
    const words = el('span', 'post-more');
    words.append(el('b', '', `+${post.items - post.photos.length + 1}`), el('span', '', `See all ${post.items}`));
    node.append(words);
  } else if (photo.kind === 'video') {
    const length = el('span', 'photo-length', lengthOf(photo));
    length.append(svg('play'));
    node.append(length);
  }
  return node;
}

function postCard({post, a}) {
  const card = el('article', 'post');
  const by = post.by || a.name;
  card.append(
    headOf(el('span', 'post-mark', by[0].toUpperCase()), el('div', 'post-by', by), sayDay(post.day), [sourceLabel(svg('sync'), 'Vidigami')]),
    whereTo(a, link(a.path, 'post-where')),
  );
  if (post.text) {
    card.append(el('p', 'post-text', post.text));
  }
  const {photos} = post;
  const pair = photos.length === 2;
  const pictures = el('div', 'post-pictures' + (pair ? ' is-pair' : ''));
  pictures.append(...(pair ? photos : photos.slice(0, 1)).map(photo => picture(post, a, photo, true, false)));
  card.append(pictures);
  if (photos.length > 2) {
    const row = el('div', 'post-row');
    row.append(...photos.slice(1).map((photo, n, rest) => picture(post, a, photo, false, n === rest.length - 1 && post.items > photos.length)));
    card.append(row);
  }
  return card;
}

function albumCard({a, day}) {
  const card = el('article', 'post');
  const google = onGoogle(a.url);
  const mark = el('span', 'post-mark is-logo');
  mark.append(google ? googleLogo() : svg('image'));
  const name = away(a, 'post-by');
  name.textContent = a.name;
  const source = google ? [sourceLabel(googleLogo(), 'Google')] : [el('span', '', opensOn(a))];
  const category = categoryOf(a);
  card.append(headOf(mark, name, day ? sayDay(day) : a.year, [...source, ...(category ? [el('span', '', category)] : [])]));
  const cover = away(a, 'post-picture is-cover');
  cover.setAttribute('aria-label', `${a.name}, opens on ${opensOn(a)}`);
  cover.append(svg('image'));
  if (coverUrl(a, 0)) {
    cover.append(coverImage(box => coverUrl(a, pixelsOf(box))));
  }
  const pictures = el('div', 'post-pictures');
  pictures.append(cover);
  card.append(pictures);
  return card;
}

function sharpenIn(node) {
  const {a, photo} = sharps.get(node);
  sharpen(a, photo, pixelsOf(node.getBoundingClientRect()), img => {
    img.className = 'feed-sharp';
    const over = node.querySelector('.photo-length');
    node.insertBefore(img, over);
  });
}

function show(body, items) {
  if (!items.length) {
    body.replaceChildren(el('p', 'album-none', 'No photos here yet.'));
    return;
  }
  const root = document.querySelector('#main');
  const list = el('div', 'post-list');
  const end = el('div', 'post-end');
  const staying = new Map();
  const near = new IntersectionObserver(seen => {
    for (const {target, isIntersecting} of seen) {
      clearTimeout(staying.get(target));
      staying.delete(target);
      if (isIntersecting) {
        staying.set(target, setTimeout(() => {
          staying.delete(target);
          near.unobserve(target);
          sharpenIn(target);
        }, settleTime));
      }
    }
  }, {root, rootMargin: '50% 0px'});
  const add = (from, to) => {
    for (const item of items.slice(from, to)) {
      const card = item.post ? postCard(item) : albumCard(item);
      list.append(card);
      card.querySelectorAll('[data-sharp]').forEach(node => near.observe(node));
    }
    end.hidden = to >= items.length;
  };
  add(0, drawn);
  const further = new IntersectionObserver(([seen]) => {
    if (!seen.isIntersecting || drawn >= items.length) {
      return;
    }
    add(drawn, drawn + atOnce);
    drawn += atOnce;
    further.unobserve(end);
    further.observe(end);
  }, {root, rootMargin: '200% 0px'});
  body.replaceChildren(list, end);
  further.observe(end);
}

function read(body) {
  body.replaceChildren(el('p', 'album-none', 'Loading the feed…'));
  readFeed().then(items => {
    if (body.isConnected) {
      show(body, items);
    }
  }, () => {
    const none = el('div', 'album-none');
    none.append(el('p', '', 'The feed did not load.'), button('Try again', 'sync', 'button button-small', () => read(body)));
    body.replaceChildren(none);
  });
}

export function feedPage() {
  setTitle('Feed');
  coversAtOnce(16);
  const page = el('div', 'list-page feed-page');
  const body = el('div', 'feed-body');
  page.append(el('h1', '', 'Feed'), modeSwitch('feed'), body);
  const items = feedHeld();
  if (!(items && history.state && history.state.scroll)) {
    drawn = atOnce;
  }
  if (items) {
    show(body, items);
  } else {
    read(body);
  }
  return page;
}
