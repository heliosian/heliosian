import {el} from '/elements.js';

const usual = 8;
const screensAhead = 2;
const fast = 3;
const settleTime = 120;
const slow = 600;
const againAfter = 1500;

const waiting = new WeakMap();
const loading = new Map();
let scheduled = false;
let atOnce = usual;
let settling = 0;
let last = {target: null, top: 0, time: 0};

export function showCovers() {
  if (scheduled) {
    return;
  }
  scheduled = true;
  requestAnimationFrame(() => {
    scheduled = false;
    loadNext();
  });
}

function wait(img) {
  img.dataset.waits = '';
  showCovers();
}

function distance({top, bottom}) {
  return Math.max(0, top - innerHeight, -bottom);
}

function boxOf(img) {
  return img.parentElement.getBoundingClientRect();
}

function putBackPassed() {
  for (const img of loading.keys()) {
    if (!img.isConnected || distance(boxOf(img)) > screensAhead * innerHeight) {
      finished(img);
      img.removeAttribute('src');
      img.dataset.waits = '';
    }
  }
}

function showQuick(img) {
  const {quick} = waiting.get(img);
  const {style} = img.parentElement;
  if (quick && !style.backgroundImage) {
    style.backgroundImage = `url("${quick}")`;
  }
}

function load(img, box, seen) {
  const {src} = waiting.get(img);
  delete img.dataset.waits;
  loading.set(img, setTimeout(showQuick, slow, img));
  img.fetchPriority = seen ? 'high' : 'low';
  img.src = typeof src === 'function' ? src(box) : src;
}

function loadNext() {
  putBackPassed();
  const near = [...document.querySelectorAll('img[data-waits]')]
    .map(img => ({img, box: boxOf(img)}))
    .filter(({box}) => box.width && distance(box) < screensAhead * innerHeight)
    .sort((a, b) => distance(a.box) - distance(b.box) || a.box.top - b.box.top || a.box.left - b.box.left);
  for (const {img, box} of near) {
    const seen = distance(box) === 0;
    if (loading.size < (seen ? atOnce : atOnce / 2)) {
      load(img, box, seen);
    } else if (seen) {
      showQuick(img);
    } else {
      return;
    }
  }
}

function finished(img) {
  clearTimeout(loading.get(img));
  loading.delete(img);
}

export function coversAtOnce(most = usual) {
  atOnce = most;
}

export function coverImage(src, quick = '') {
  const img = el('img');
  img.alt = '';
  img.decoding = 'async';
  let tried = false;
  img.addEventListener('load', () => {
    img.classList.add('is-loaded');
    finished(img);
    showCovers();
  });
  img.addEventListener('error', () => {
    finished(img);
    showCovers();
    if (tried) {
      img.remove();
      return;
    }
    tried = true;
    img.removeAttribute('src');
    setTimeout(wait, againAfter, img);
  });
  waiting.set(img, {src, quick});
  wait(img);
  return img;
}

function scrolled({target}) {
  const top = target.scrollTop || 0;
  const now = performance.now();
  const speed = target === last.target ? Math.abs(top - last.top) / innerHeight / Math.max(1, now - last.time) * 1000 : 0;
  last = {target, top, time: now};
  clearTimeout(settling);
  if (speed > fast) {
    settling = setTimeout(showCovers, settleTime);
    return;
  }
  showCovers();
}

document.addEventListener('scroll', scrolled, {capture: true, passive: true});
addEventListener('resize', showCovers);
