import {el, svg, button, toast} from '/elements.js';
import {api} from '/api.js';
import {pictureMade} from '/images.js';
import {openPhotoLightbox} from '/crop.js';
import {popup} from '/modal.js';
import {load as reload} from '/router.js';
import {loadHighlights, highlightsOf, hasPhotos, setAlbum, uploadHighlight, removeHighlight, moveHighlight} from '../state.js';

const watchEvery = 1500;
const signInPatience = 30 * 60 * 1000;
let watching = 0;

let dragging = null;

function draggable(tile, photo, inv, grid, redraw) {
  tile.draggable = true;
  tile.dataset.photo = photo.id;
  tile.addEventListener('dragstart', e => {
    dragging = tile;
    tile.classList.add('is-dragging');
    e.dataTransfer.effectAllowed = 'move';
    e.dataTransfer.setData('text/plain', photo.id);
  });
  tile.addEventListener('dragover', e => {
    if (!dragging || dragging.parentNode !== grid) {
      return;
    }
    e.preventDefault();
    if (dragging === tile) {
      return;
    }
    const box = tile.getBoundingClientRect();
    grid.insertBefore(dragging, e.clientX > box.left + box.width / 2 ? tile.nextSibling : tile);
  });
  tile.addEventListener('drop', e => e.preventDefault());
  tile.addEventListener('dragend', async () => {
    tile.classList.remove('is-dragging');
    dragging = null;
    const ids = [...grid.children].map(x => x.dataset.photo);
    if (ids.join() === highlightsOf(inv).map(p => p.id).join()) {
      return;
    }
    try {
      await moveHighlight(inv, photo.id, ids);
      redraw();
    } catch (err) {
      toast(err.message);
      redraw();
    }
  });
}

const tiltShares = [-1, 0.6, -0.4, 1, -0.8, 0.4, -0.6, 0.8];

function polaroid(inv, photo, i) {
  const b = el('button', 'polaroid');
  b.type = 'button';
  b.style.setProperty('--tilt-share', String(tiltShares[i % tiltShares.length]));
  b.setAttribute('aria-label', 'Open full size');
  const img = el('img');
  img.src = photo.thumb;
  img.alt = '';
  img.loading = 'lazy';
  b.append(img, el('span', 'polaroid-caption', inv.name));
  b.addEventListener('click', () => openPhotoLightbox(photo.image));
  return b;
}

function editableGrid(inv, redraw) {
  const grid = el('div', 'highlight-grid');
  highlightsOf(inv).forEach(photo => {
    const tile = el('div', 'highlight-tile' + (photo.ready ? '' : ' is-making'));
    if (photo.ready) {
      const img = el('img');
      img.src = photo.thumb;
      img.alt = '';
      img.loading = 'lazy';
      img.draggable = false;
      tile.append(img);
    } else {
      tile.append(el('span', 'highlight-making', 'Saving…'));
    }
    const remove = el('button', 'highlight-remove');
    remove.type = 'button';
    remove.title = 'Remove from the highlights';
    remove.setAttribute('aria-label', 'Remove from the highlights');
    remove.append(svg('close'));
    remove.addEventListener('click', async () => {
      try {
        await removeHighlight(inv, photo.id);
        redraw();
      } catch (err) {
        toast(err.message);
      }
    });
    tile.append(remove);
    draggable(tile, photo, inv, grid, redraw);
    grid.append(tile);
  });
  return grid;
}

function statusWords(s) {
  switch (s.state) {
    case 'picking':
      return 'Pick your highlights in the Google Photos window, then click Done there.';
    case 'copying':
      return `Copying ${s.copied} of ${s.picked} photos…`;
    case 'expired':
      return 'The Google Photos window closed before anything was picked.';
    case 'failed':
      return 'Copying from Google Photos failed: ' + s.error;
  }
  return 'Sign in to Google in the new window…';
}

function watchPick(inv, line, redraw, show) {
  const mine = ++watching;
  const giveUp = Date.now() + signInPatience;
  const tick = async () => {
    if (mine !== watching) {
      return;
    }
    let s;
    try {
      s = await api('POST', '/api/do/highlights-status', {group: inv.id});
    } catch (err) {
      line.textContent = err.message;
      return;
    }
    if (s.state === 'done') {
      line.textContent = s.picked ? `Added ${s.copied === 1 ? 'a photo' : s.copied + ' photos'} from Google Photos.` : 'Nothing was picked.';
      await loadHighlights(inv);
      if (line.isConnected) {
        redraw();
      } else {
        reload();
      }
      return;
    }
    if (s.state === '' && Date.now() > giveUp) {
      line.textContent = '';
      return;
    }
    line.textContent = statusWords(s);
    if (s.state === 'copying' && line.isConnected) {
      loadHighlights(inv).then(() => show());
    }
    if (s.state === 'expired' || s.state === 'failed') {
      return;
    }
    setTimeout(tick, watchEvery);
  };
  tick();
}

async function pickFromGoogle(inv, line, redraw, show) {
  const win = window.open('', 'google-photos', 'popup,width=1040,height=780');
  if (!win) {
    toast('Your browser blocked the Google Photos window. Allow pop-ups for this site and try again.');
    return;
  }
  win.document.title = 'Google Photos';
  win.document.body.textContent = 'Opening Google…';
  try {
    const {url} = await api('POST', '/api/do/highlights-sign-in', {group: inv.id});
    win.location.href = url;
  } catch (err) {
    win.close();
    toast(err.message);
    return;
  }
  line.textContent = statusWords({state: ''});
  watchPick(inv, line, redraw, show);
}

function uploadButton(inv, line, redraw) {
  const input = el('input');
  input.type = 'file';
  input.accept = 'image/*';
  input.multiple = true;
  input.hidden = true;
  input.addEventListener('change', async () => {
    const files = [...input.files];
    input.value = '';
    for (const [i, file] of files.entries()) {
      line.textContent = `Uploading ${i + 1} of ${files.length}…`;
      try {
        await uploadHighlight(inv, file);
      } catch (err) {
        line.textContent = `Couldn’t upload ${file.name}: ${err.message}`;
        return;
      }
      await loadHighlights(inv);
      redraw();
    }
    line.textContent = `Added ${files.length === 1 ? 'a photo' : files.length + ' photos'}.`;
  });
  const b = button('Upload photos', 'upload', 'button button-secondary', () => input.click());
  const holder = el('span');
  holder.append(b, input);
  return holder;
}

function albumForm(inv, redraw) {
  const form = el('form', 'album-form');
  const label = el('label', 'album-label', 'Album link');
  const input = el('input');
  input.type = 'url';
  input.placeholder = 'https://photos.app.goo.gl/…';
  input.value = inv.album;
  input.id = 'album-url';
  label.htmlFor = 'album-url';
  const save = button('Save', '', 'button button-small', null);
  save.type = 'submit';
  const row = el('div', 'album-input-row');
  row.append(input, save);
  form.append(label, row, el('p', 'album-help', 'In Google Photos, open the album, choose Share and then Create link, and paste the link here. Saving it adds a See album button on the Photos page.'));
  form.addEventListener('submit', async e => {
    e.preventDefault();
    const url = input.value.trim();
    if (url === inv.album) {
      return;
    }
    try {
      await setAlbum(inv, url);
      toast(url ? 'Album linked.' : 'Album link removed.');
      redraw();
    } catch (err) {
      toast(err.message);
    }
  });
  return form;
}

function hostTools(inv, line, redraw, show) {
  const tools = el('div', 'highlight-host');
  const pick = el('div', 'highlight-pick');
  pick.append(
    el('h3', 'highlight-host-title', 'Highlights'),
    el('p', 'album-help', 'Pick the best photos to show here. Google Photos opens on your own library: search for the album by name, tick the ones you want, then Done. For an album someone else shared with you, first add the photos you want to an album of your own in Google Photos. The site keeps its own copy, so they stay even if the album changes. Drag to reorder.'),
  );
  const buttons = el('div', 'highlight-buttons');
  buttons.append(button('Choose from Google Photos', 'image', 'button', () => pickFromGoogle(inv, line, redraw, show)), uploadButton(inv, line, redraw));
  pick.append(buttons, line);
  tools.append(pick, albumForm(inv, redraw));
  return tools;
}

function albumButton(inv) {
  const a = el('a', 'button button-small');
  a.href = inv.album;
  a.target = '_blank';
  a.rel = 'noopener';
  a.append(svg('image'), el('span', '', 'See album'));
  return a;
}

function photosView(inv) {
  const head = el('div', 'photos-head');
  head.append(el('h2', 'photos-title', inv.name));
  if (inv.album) {
    head.append(albumButton(inv));
  }
  const photos = highlightsOf(inv).filter(p => p.ready);
  if (!photos.length) {
    return [head, el('p', 'highlight-empty', 'No photos yet.')];
  }
  const wall = el('div', 'polaroids');
  wall.append(...photos.map((p, i) => polaroid(inv, p, i)));
  return [head, wall];
}

export function photosBody(inv, base, highlightsReady) {
  const body = el('div', 'photos-body');
  body.append(el('p', 'highlight-empty', 'Loading…'));
  highlightsReady.then(() => {
    if (!inv.host && !hasPhotos(inv) && body.isConnected) {
      location.replace(base);
      return;
    }
    body.replaceChildren(...photosView(inv));
  }, err => body.replaceChildren(el('p', 'save-status error', 'Couldn’t load the photos: ' + err.message)));
  return body;
}

export function openPhotosEditor(inv) {
  const wrap = el('div', 'photos-editor');
  const line = el('p', 'save-status highlight-status');
  const waiting = new Set();
  const redraw = () => {
    show();
    reload();
  };
  const show = () => {
    const photos = highlightsOf(inv);
    wrap.replaceChildren(
      hostTools(inv, line, redraw, show),
      photos.length ? editableGrid(inv, redraw) : el('p', 'highlight-empty', 'No highlights yet.'),
    );
    const making = photos.filter(p => !p.ready && !waiting.has(p.id));
    for (const p of making) {
      waiting.add(p.id);
    }
    if (making.length) {
      Promise.allSettled(making.map(p => pictureMade(p.id))).then(() => loadHighlights(inv)).then(() => {
        if (wrap.isConnected) {
          redraw();
        }
      });
    }
  };
  wrap.append(el('p', 'highlight-empty', 'Loading…'));
  popup('Edit photos', wrap, {wide: true});
  loadHighlights(inv).then(show, err => wrap.replaceChildren(el('p', 'save-status error', 'Couldn’t load the photos: ' + err.message)));
}
