import {pictureUrl, videoUrl, photoPath} from './state.js';
import {el, iconButton} from '/elements.js';
import {coverImage} from './covers.js';
import {sheet} from './sheet.js';
import {sharpen, pixelsOf} from './sharp.js';

const calm = 1.5;
const settleTime = 150;

function playIn(item, src) {
  const video = el('video', 'feed-video');
  Object.assign(video, {src, controls: true, playsInline: true});
  const watch = new IntersectionObserver(([seen]) => {
    if (!seen.isIntersecting) {
      watch.disconnect();
      video.pause();
      video.removeAttribute('src');
      video.load();
      video.remove();
    }
  });
  item.append(video);
  watch.observe(video);
  video.play().catch(() => {});
}

function feedPhoto(a, photo, n, onOpen) {
  const node = el('div', 'feed-photo');
  const link = el('a');
  link.href = photoPath(a, photo);
  link.setAttribute('aria-label', `${photo.kind === 'video' ? 'Video' : 'Photo'} ${n + 1}`);
  link.addEventListener('click', e => onOpen(e, n));
  link.append(coverImage(pictureUrl(a, photo, 'small'), pictureUrl(a, photo, 'thumb')));
  node.append(link);
  if (photo.kind === 'video') {
    node.append(iconButton('play', 'Play video', 'photo-play', () => playIn(node, videoUrl(a, photo))));
  }
  return node;
}

function layFeed(photos, width, room, gap) {
  let top = 0;
  const boxes = photos.map(photo => {
    const ratio = photo.width / photo.height;
    const wide = Math.min(width, (room - 2 * gap) * ratio, photo.width);
    const box = {left: (width - wide) / 2, top, width: wide, height: wide / ratio};
    top += box.height + gap;
    return box;
  });
  return {boxes, height: Math.max(0, top - gap)};
}

export function photoFeed(a, photos, onOpen) {
  const node = el('div', 'photo-feed');
  const tiles = sheet(node, n => feedPhoto(a, photos[n], n, onOpen));
  const sharp = new Map();
  let last = {top: 0, time: 0};
  let settling = 0;

  function forget(n) {
    const {loader, layers} = sharp.get(n);
    loader.stop();
    layers.forEach(img => img.remove());
    sharp.delete(n);
  }

  function sharpenIn(n) {
    const link = tiles.item(n).firstChild;
    const layers = [];
    const loader = sharpen(a, photos[n], pixelsOf(tiles.size(n)), img => {
      img.className = 'feed-sharp';
      layers.push(img);
      link.append(img);
    });
    sharp.set(n, {loader, layers});
  }

  function sharpenAround(first, end) {
    for (const n of sharp.keys()) {
      if (n < first || n > end) {
        forget(n);
      }
    }
    for (let n = first; n <= end; n++) {
      if (!sharp.has(n) && tiles.item(n) && photos[n].kind === 'photo') {
        sharpenIn(n);
      }
    }
  }

  function look(seen) {
    if (node.isConnected) {
      const [first, end] = seen();
      sharpenAround(Math.max(0, first - 1), Math.min(photos.length - 1, end + 1));
    }
  }

  return {
    node,
    tiles,
    fit: (width, room, narrow) => {
      tiles.lay(layFeed(photos, width, room, narrow ? 4 : 16));
      [...sharp.keys()].forEach(forget);
    },
    scrolled: (top, room, seen) => {
      const now = performance.now();
      const speed = Math.abs(top - last.top) / room / Math.max(1, now - last.time) * 1000;
      last = {top, time: now};
      clearTimeout(settling);
      if (speed < calm) {
        look(seen);
      } else {
        settling = setTimeout(look, settleTime, seen);
      }
    },
  };
}
