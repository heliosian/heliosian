import {pictureUrl, videoUrl, photoPath, sayDay} from './state.js';
import {el, svg, button, iconButton, toast} from '/elements.js';
import {sharpen, pixelsOf} from './sharp.js';
import {parseDate} from '/days.js';

const twice = 300;
const nearby = 40;
const settleTime = 120;
const besides = 2;
const quick = 1;
const closer = 2;
const glide = {duration: 320, easing: 'cubic-bezier(0.25, 0.1, 0.25, 1)'};
const closest = 6;
const weekdayFormat = new Intl.DateTimeFormat('en-US', {weekday: 'long'});
const timeFormat = new Intl.DateTimeFormat('en-US', {hour: 'numeric', minute: '2-digit'});
const sharesFiles = Boolean(navigator.canShare && navigator.canShare({files: [new File([], 'photo.jpg', {type: 'image/jpeg'})]}));
// An iPhone or iPad lets a page put a photo into the Photos app only through its share sheet.
const savesToPhotos = sharesFiles && 'GestureEvent' in window && navigator.maxTouchPoints > 1;
let shown = null;

export function closeViewer() {
  if (!shown) {
    return;
  }
  shown.stop.abort();
  shown.slides.forEach(letGoOf);
  shown.watch.disconnect();
  clearTimeout(shown.settling);
  clearTimeout(shown.tapping);
  shown.node.remove();
  shown = null;
}

export function lengthOf(photo) {
  return `${Math.floor(photo.seconds / 60)}:${String(photo.seconds % 60).padStart(2, '0')}`;
}

function infoRow(icon, words, more) {
  const row = el('div', 'viewer-info-row');
  const lines = el('div');
  lines.append(el('div', '', words));
  if (more) {
    lines.append(el('small', '', more));
  }
  row.append(svg(icon), lines);
  return row;
}

// The camera's own time, where the original file has it. Vidigami's is often that of the upload, so its hour is never shown.
async function readTime(a, photo) {
  const answer = await fetch(pictureUrl(a, photo, 'taken')).catch(() => null);
  const {taken} = answer && answer.ok ? await answer.json() : {};
  photo.cameraTime = taken || '';
}

function whenTaken({cameraTime: time, taken}) {
  if (time) {
    return [sayDay(time.slice(0, 10)), `${timeFormat.format(new Date(time))}, ${weekdayFormat.format(new Date(time))}`];
  }
  return taken ? [sayDay(taken), weekdayFormat.format(parseDate(taken))] : [];
}

function fillInfo(info, a, photo) {
  const [date, more] = whenTaken(photo);
  const megapixels = (photo.width * photo.height / 1e6).toFixed(1);
  info.replaceChildren(
    el('h2', '', 'Info'),
    ...(date ? [infoRow('calendar', date, more)] : []),
    infoRow('image', `${photo.width} × ${photo.height}`, photo.kind === 'video' ? `Video, ${lengthOf(photo)}` : `${megapixels} MP`),
    infoRow('tag', a.name),
  );
}

function fillDay(day, photo) {
  const [date, more] = whenTaken(photo);
  day.replaceChildren(...(date ? [el('div', '', date), el('small', '', more)] : []));
}

function originalOf(a, photo, n) {
  const video = photo.kind === 'video';
  return {
    url: video ? videoUrl(a, photo) : pictureUrl(a, photo, 'original'),
    name: `${a.name.replace(/[\\/:]+/g, ' ')} ${n + 1}.${video ? 'mp4' : 'jpg'}`,
    type: video ? 'video/mp4' : 'image/jpeg',
    word: video ? 'video' : 'photo',
  };
}

async function readFile({url, name, type, word}, signal, arrived) {
  const parts = [];
  try {
    const answer = await fetch(url, {signal});
    if (!answer.ok) {
      throw new Error(answer.status);
    }
    const size = Number(answer.headers.get('Content-Length'));
    let have = 0;
    for (const reader = answer.body.getReader(); ;) {
      const {done, value} = await reader.read();
      if (done) {
        break;
      }
      parts.push(value);
      have += value.length;
      arrived(size ? have / size : 0);
    }
  } catch {
    throw new Error(`The ${word} did not load. Please try again.`);
  }
  return new File(parts, name, {type});
}

function slideFor(a, photos, n) {
  const photo = photos[n];
  const video = photo.kind === 'video';
  const slide = el('div', 'viewer-slide');
  const picture = el(video ? 'video' : 'img', 'viewer-picture');
  slide.style.setProperty('--at', n);
  picture.style.setProperty('--ratio', photo.width / photo.height);
  picture.style.setProperty('--most', photo.width + 'px');
  picture.style.backgroundImage = `url("${pictureUrl(a, photo, 'small')}")`;
  if (video) {
    slide.classList.add('is-video');
    picture.playsInline = true;
    picture.preload = 'none';
    picture.setAttribute('aria-label', `Video ${n + 1} of ${photos.length}`);
  } else {
    picture.alt = `Photo ${n + 1} of ${photos.length}`;
    picture.draggable = false;
  }
  slide.append(picture);
  if (video) {
    slide.append(iconButton('play', 'Play video', 'viewer-play', () => {
      slide.classList.add('is-playing');
      picture.controls = true;
      picture.src = videoUrl(a, photo);
      picture.play().catch(() => {});
    }));
  }
  return {slide, picture, video, photo, pixels: 0, loader: null};
}

function stopVideo({slide, picture}) {
  if (picture.src) {
    slide.classList.remove('is-playing');
    picture.controls = false;
    picture.pause();
    picture.removeAttribute('src');
    picture.load();
  }
}

function letGoOf(item) {
  if (item.video) {
    stopVideo(item);
  }
  if (item.loader) {
    item.loader.stop();
  }
}

async function load(a, item, pixels) {
  if (item.video) {
    return;
  }
  if (pixels > item.pixels) {
    if (item.loader) {
      item.loader.stop();
    }
    item.pixels = pixels;
    item.loader = sharpen(a, item.photo, pixels, img => {
      item.picture.src = img.src;
    });
  }
  const {loader} = item;
  if (!await loader.done && item.loader === loader) {
    item.pixels = 0;
  }
}

export function openViewer(a, photos, first, {onClose, onStep}) {
  closeViewer();
  let n = -1;
  let width = 0;
  let scale = 1;
  let hiding = false;
  const slides = new Map();
  const stop = new AbortController();
  const on = (target, type, act, options) => target.addEventListener(type, act, {...options, signal: stop.signal});
  const node = el('div', 'viewer');
  node.setAttribute('role', 'dialog');
  node.tabIndex = -1;
  node.setAttribute('aria-modal', 'true');
  node.setAttribute('aria-label', a.name);
  const main = el('div', 'viewer-main');
  const strip = el('div', 'viewer-strip');
  const reel = el('div', 'viewer-reel');
  reel.style.setProperty('--count', photos.length);
  strip.append(reel);
  const info = el('aside', 'viewer-info');
  info.hidden = true;
  const prev = iconButton('chevron-left', 'Previous', 'viewer-step viewer-prev', () => step(-1));
  const next = iconButton('chevron-right', 'Next', 'viewer-step viewer-next', () => step(1));
  const zoom = iconButton('zoom-in', 'Zoom in', 'viewer-tool viewer-zoom', () => toggleZoom());
  const save = savesToPhotos ? iconButton('download', 'Save to Photos', 'viewer-tool', () => share(save, 'Tap to save')) : el('a', 'viewer-tool');
  if (!savesToPhotos) {
    save.append(svg('download'));
    on(save, 'click', () => toast(`Downloading the ${photos[n].kind}`));
  }
  const day = el('div', 'viewer-day');
  const tools = el('div', 'viewer-tools');
  tools.append(zoom, save);
  const top = el('div', 'viewer-top');
  top.append(iconButton('chevron-left', 'Back to album', 'viewer-tool viewer-back', onClose), day, tools);
  const bottom = el('div', 'viewer-bottom');
  const details = button('Info', 'info', 'viewer-act', () => toggleInfo());
  const pass = button('Share', 'share-out', 'viewer-act', () => share(pass, 'Tap to share'));
  pass.hidden = !sharesFiles;
  bottom.append(pass, details);
  main.append(strip, top, bottom, prev, next);
  node.append(main, info);

  function whole(item) {
    return pixelsOf(item.picture.getBoundingClientRect());
  }

  async function tellTime(at) {
    if (photos[at].cameraTime === undefined) {
      await readTime(a, photos[at]);
    }
    if (at === n) {
      fillInfo(info, a, photos[n]);
      fillDay(day, photos[n]);
    }
  }

  async function readAround(at) {
    const here = slides.get(at);
    [at, at + 1, at - 1].filter(m => photos[m]).forEach(tellTime);
    await load(a, here, quick);
    if (at !== n) {
      return;
    }
    const near = [at + 1, at - 1, at + 2].filter(m => slides.has(m)).map(m => slides.get(m));
    await Promise.all([load(a, here, whole(here)), ...near.map(item => load(a, item, quick))]);
    if (at === n && slides.has(at + 1)) {
      load(a, slides.get(at + 1), whole(slides.get(at + 1)));
    }
  }

  function sharpenAround() {
    history.replaceState(history.state, '', photoPath(a, photos[n]));
    onStep(n);
    readAround(n);
  }

  function show(to) {
    if (to === n) {
      return;
    }
    unzoom();
    n = to;
    dropFile();
    for (const [at, item] of slides) {
      const {slide, picture, video} = item;
      if (video && at !== n) {
        stopVideo(item);
      }
      if (Math.abs(at - n) > besides) {
        letGoOf(item);
        picture.removeAttribute('src');
        slide.remove();
        slides.delete(at);
      }
    }
    for (let at = Math.max(0, n - besides); at <= Math.min(photos.length - 1, n + besides); at++) {
      if (!slides.has(at)) {
        slides.set(at, slideFor(a, photos, at));
        reel.append(slides.get(at).slide);
      }
    }
    prev.hidden = n === 0;
    next.hidden = n === photos.length - 1;
    zoom.hidden = slides.get(n).video;
    fillInfo(info, a, photos[n]);
    fillDay(day, photos[n]);
    if (!savesToPhotos) {
      const original = originalOf(a, photos[n], n);
      save.href = original.url;
      save.download = original.name;
    }
    clearTimeout(shown.settling);
    shown.settling = setTimeout(sharpenAround, settleTime);
  }

  function go(to) {
    show(to);
    strip.scrollTo({left: to * width, behavior: 'instant'});
  }

  function step(by) {
    if (photos[n + by]) {
      go(n + by);
    }
  }

  function zoomTo(to, x, y, smooth) {
    const {slide, picture, video} = slides.get(n);
    const next = Math.min(closest, Math.max(1, to));
    if (video || next === scale) {
      return;
    }
    const before = picture.getBoundingClientRect();
    picture.getAnimations().forEach(moving => moving.cancel());
    const across = (x - before.left) / before.width;
    const down = (y - before.top) / before.height;
    scale = next;
    const zoomed = scale > 1;
    if (zoomed) {
      load(a, slides.get(n), Infinity);
    }
    node.classList.toggle('is-zoomed', zoomed);
    slide.classList.toggle('is-zoomed', zoomed);
    picture.style.setProperty('--zoom', scale);
    const after = picture.getBoundingClientRect();
    // An iPhone's Safari applies a scrollBy twice to an element that has just begun to scroll.
    slide.scrollTo(slide.scrollLeft + after.left + across * after.width - x, slide.scrollTop + after.top + down * after.height - y);
    if (smooth) {
      const rest = picture.getBoundingClientRect();
      const from = `translate(${before.left - rest.left}px, ${before.top - rest.top}px) scale(${before.width / rest.width})`;
      picture.animate({transform: [from, 'none'], transformOrigin: ['0 0', '0 0']}, glide);
    }
    if (!zoomed && hiding) {
      hiding = false;
      node.classList.remove('is-quiet');
    }
    const label = zoomed ? 'Zoom out' : 'Zoom in';
    if (zoom.title !== label) {
      zoom.replaceChildren(svg(zoomed ? 'zoom-out' : 'zoom-in'));
      zoom.title = label;
      zoom.setAttribute('aria-label', label);
    }
  }

  function unzoom() {
    if (scale > 1) {
      zoomTo(1, 0, 0);
    }
  }

  function toggleZoom(x, y) {
    const box = strip.getBoundingClientRect();
    const {picture} = slides.get(n);
    const filling = Math.max(closer, box.width / picture.offsetWidth, box.height / picture.offsetHeight);
    zoomTo(scale > 1 ? 1 : filling, x ?? box.left + box.width / 2, y ?? box.top + box.height / 2, true);
  }

  function toggleInfo() {
    info.hidden = !info.hidden;
  }

  function hideWhileZoomed() {
    if (scale > 1 && !node.classList.contains('is-quiet')) {
      toggleControls();
      hiding = true;
    }
  }

  function toggleControls() {
    hiding = false;
    if (node.classList.toggle('is-quiet')) {
      info.hidden = true;
    }
  }

  let file = null;

  function dropFile() {
    if (file) {
      file.reading.abort();
      file = null;
    }
    label(pass, 'Share');
    label(save, `${savesToPhotos ? 'Save' : 'Download'} the ${photos[n].kind}`);
  }

  function fileNow() {
    if (!file) {
      const reading = new AbortController();
      const now = {reading, done: null, part: 0, arrived: () => {}};
      now.done = readFile(originalOf(a, photos[n], n), reading.signal, part => {
        now.part = part;
        now.arrived();
      });
      now.done.catch(() => {
        if (file === now) {
          file = null;
        }
      });
      file = now;
    }
    return file;
  }

  function label(tool, words, state) {
    const text = tool.querySelector('span');
    if (text) {
      text.textContent = words;
    } else {
      tool.title = words;
    }
    tool.setAttribute('aria-label', words);
    tool.classList.toggle('is-filling', state === 'filling');
    tool.classList.toggle('is-ready', state === 'ready');
  }

  async function share(tool, again) {
    const now = fileNow();
    now.arrived = () => tool.style.setProperty('--part', Math.max(0.04, now.part));
    now.arrived();
    const shows = setTimeout(() => label(tool, photos[n].kind === 'video' ? 'Downloading video' : 'Downloading full-res', 'filling'), 150);
    const usual = tool === pass ? 'Share' : `Save the ${photos[n].kind}`;
    try {
      const whole = await now.done;
      if (now.reading.signal.aborted) {
        return;
      }
      clearTimeout(shows);
      label(tool, usual);
      await navigator.share({files: [whole]});
    } catch (err) {
      if (now.reading.signal.aborted) {
        return;
      }
      if (err.name === 'NotAllowedError') {
        label(tool, again, 'ready');
        return;
      }
      label(tool, usual);
      if (err.name !== 'AbortError' && err.name !== 'InvalidStateError') {
        throw err;
      }
    } finally {
      clearTimeout(shows);
    }
  }

  const acts = {ArrowLeft: () => step(-1), ArrowRight: () => step(1), Escape: onClose, i: toggleInfo, z: () => toggleZoom()};
  on(document, 'keydown', e => {
    if (e.metaKey || e.ctrlKey || e.altKey || !acts[e.key]) {
      return;
    }
    e.preventDefault();
    acts[e.key]();
  });
  on(strip, 'scroll', () => {
    if (strip.clientWidth === width) {
      show(Math.min(photos.length - 1, Math.max(0, Math.round(strip.scrollLeft / width))));
    }
  }, {passive: true});
  let tap = null;
  on(strip, 'click', e => {
    if (e.target.controls || e.target.closest('button')) {
      return;
    }
    clearTimeout(shown.tapping);
    if (tap && Math.hypot(e.clientX - tap.clientX, e.clientY - tap.clientY) < nearby) {
      tap = null;
      toggleZoom(e.clientX, e.clientY);
      hideWhileZoomed();
      return;
    }
    tap = e;
    shown.tapping = setTimeout(() => {
      tap = null;
      toggleControls();
    }, twice);
  });
  on(node, 'wheel', e => {
    if (e.ctrlKey) {
      e.preventDefault();
      zoomTo(scale * Math.exp(-Math.max(-50, Math.min(50, e.deltaY)) / 100), e.clientX, e.clientY);
    }
  }, {passive: false});
  let pinch = null;
  const between = ([one, two]) => ({
    apart: Math.hypot(one.clientX - two.clientX, one.clientY - two.clientY),
    x: (one.clientX + two.clientX) / 2,
    y: (one.clientY + two.clientY) / 2,
  });
  let gestureFrom = 1;
  // Safari alone sends these, on an iPhone beside the touches that already zoom.
  on(node, 'gesturestart', e => {
    e.preventDefault();
    gestureFrom = scale;
  }, {passive: false});
  on(node, 'gesturechange', e => {
    e.preventDefault();
    if (!pinch) {
      zoomTo(gestureFrom * e.scale, e.clientX, e.clientY);
      hideWhileZoomed();
    }
  }, {passive: false});
  let from = null;
  const pulled = e => {
    const touch = e.changedTouches[0];
    const down = touch.clientY - from.clientY;
    return down > 0 && down > 2 * Math.abs(touch.clientX - from.clientX) ? down : 0;
  };
  const letGo = () => {
    from = null;
    strip.style.transform = '';
  };
  on(strip, 'touchstart', e => {
    if (e.touches.length === 2) {
      letGo();
      pinch = {apart: between(e.touches).apart, scale};
      return;
    }
    const still = e.touches.length === 1 && scale === 1 && !e.target.controls;
    from = still ? e.touches[0] : null;
  }, {passive: true});
  on(strip, 'touchmove', e => {
    if (pinch && e.touches.length === 2) {
      e.preventDefault();
      const {apart, x, y} = between(e.touches);
      zoomTo(pinch.scale * apart / pinch.apart, x, y);
      hideWhileZoomed();
      return;
    }
    if (from) {
      strip.style.transform = `translateY(${pulled(e)}px)`;
    }
  }, {passive: false});
  on(strip, 'touchend', e => {
    if (e.touches.length < 2) {
      pinch = null;
    }
    const away = from && pulled(e) > 100;
    letGo();
    if (away) {
      onClose();
    }
  });
  on(strip, 'touchcancel', () => {
    pinch = null;
    letGo();
  });

  const watch = new ResizeObserver(() => {
    width = strip.clientWidth;
    strip.scrollTo({left: n * width, behavior: 'instant'});
  });
  on(stop.signal, 'abort', () => dropFile());
  shown = {node, slides, stop, watch, settling: 0, tapping: 0};
  document.body.append(node);
  width = strip.clientWidth;
  go(first);
  watch.observe(strip);
  node.focus({preventScroll: true});
}
