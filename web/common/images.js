import {openImageCrop} from '/crop.js';
import {popup} from '/modal.js';
import {api} from '/api.js';
import {write} from '/batch.js';
import {el, svg, lazyImage, say} from '/elements.js';

const held = new Map();

export const pickedPattern = /upload:\d+|stock:stk[0-9A-Za-z]{11}/g;

export function picked(name) {
  return name.startsWith('upload:') || name.startsWith('stock:');
}

function appendPicture(form, field, name) {
  if (name.startsWith('stock:')) {
    form.append('stock', name.slice('stock:'.length));
    return;
  }
  const {file} = held.get(name);
  form.append(field, file, file.name || 'picture');
}

export async function upload(action, form, column = 'image') {
  const {result} = await api('POST', `/api/do/${action}`, form);
  await pictureMade(result[0], column);
  return result[0];
}

export async function madeNow(table, id, column) {
  const {resources} = await api('QUERY', '/api/q', {queries: {row: `(from ${table} (where (= id ${JSON.stringify(id)})) (columns ${column}))`}});
  return resources[table][id][column] || '';
}

export async function madeUrlNow(table, id, column) {
  const content = await madeNow(table, id, column);
  return content ? `/api/blob/${id}/${column}?c=${content}` : '';
}

export async function postPhoto(of, name) {
  const form = new FormData();
  for (const [field, id] of Object.entries(of)) {
    form.append(field, id);
  }
  appendPicture(form, 'photo', name);
  return upload('photo', form);
}

export class Unmade extends Error {}

export function pictureMade(id, column = 'image') {
  return new Promise((resolve, reject) => {
    const events = new EventSource(`/api/blob/${id}/${column}`);
    events.onmessage = event => {
      events.close();
      const {error} = JSON.parse(event.data);
      if (error) {
        reject(new Unmade(error));
        return;
      }
      resolve();
    };
    events.onerror = () => {
      events.close();
      reject(new Unmade('Couldn’t finish saving that.'));
    };
  });
}

export async function postFlyer(group, name) {
  const form = new FormData();
  form.append('group', group);
  appendPicture(form, 'flyer', name);
  return upload('flyer', form, 'flyer');
}

export async function postSharePicture(group, name) {
  const form = new FormData();
  form.append('group', group);
  appendPicture(form, 'picture', name);
  return upload('share-picture', form, 'share_picture');
}

export async function setPicture(groupId, name, old) {
  await postPhoto({group: groupId}, name);
  if (old) {
    await write([{delete: old}]);
  }
}

async function shrunk(file, most) {
  const picture = await createImageBitmap(file).catch(() => null);
  if (!picture || Math.max(picture.width, picture.height) <= most) {
    return file;
  }
  const scale = most / Math.max(picture.width, picture.height);
  const canvas = el('canvas');
  canvas.width = Math.round(picture.width * scale);
  canvas.height = Math.round(picture.height * scale);
  canvas.getContext('2d').drawImage(picture, 0, 0, canvas.width, canvas.height);
  picture.close();
  return new Promise(done => canvas.toBlob(done, 'image/jpeg', 0.9));
}

export function imageTools() {
  async function uploadImage(file) {
    const name = `upload:${held.size + 1}`;
    const url = URL.createObjectURL(file);
    held.set(name, {file, url});
    return {name, url};
  }

  function urlOf(name) {
    if (name.startsWith('stock:')) {
      return `/api/images/thumb?id=${name.slice('stock:'.length)}`;
    }
    return held.get(name)?.url || name;
  }

  function openImageSearch(initial, onPicked) {
    const wrap = el('div', 'image-search');
    const bar = el('div', 'image-search-bar');
    const input = el('input');
    input.type = 'search';
    input.value = initial || '';
    input.placeholder = 'Search for a picture…';
    const go = el('button', 'button');
    go.type = 'button';
    go.append(svg('search'), el('span', '', 'Search'));
    go.addEventListener('click', () => run());
    bar.append(input, go);
    const status = el('div', 'image-search-status');
    const grid = el('div', 'image-search-grid');
    wrap.append(bar, status, grid);
    let busy = false;
    const pick = async (hit, tile) => {
      if (busy) {
        return;
      }
      busy = true;
      status.textContent = 'Importing…';
      tile.classList.add('is-picked');
      try {
        const {stock} = await api('POST', '/api/images/import', {id: hit.id});
        shut();
        await onPicked({name: `stock:${stock}`, url: hit.thumb});
      } catch (err) {
        say(status, err.message, true);
        tile.classList.remove('is-picked');
      }
      busy = false;
    };
    const run = async () => {
      const q = input.value.trim();
      if (!q || busy) {
        return;
      }
      busy = true;
      status.textContent = 'Searching…';
      grid.replaceChildren();
      try {
        const hits = await api('GET', `/api/images/search?q=${encodeURIComponent(q)}`);
        status.textContent = hits.length ? '' : 'Nothing found.';
        for (const hit of hits) {
          const tile = el('button', 'image-search-hit');
          tile.type = 'button';
          const img = lazyImage('', hit.thumb, hit.title);
          img.addEventListener('load', () => img.classList.add('is-loaded'));
          tile.append(img);
          tile.title = `${hit.title} - ${hit.width}×${hit.height}`;
          tile.addEventListener('click', () => pick(hit, tile));
          grid.append(tile);
        }
      } catch (err) {
        status.textContent = err.message;
      }
      busy = false;
    };
    input.addEventListener('keydown', e => {
      if (e.key === 'Enter') {
        e.preventDefault();
        run();
      }
    });
    const {shut} = popup('Find an image', wrap, {wide: true});
    input.focus();
    if (input.value) {
      run();
    }
  }

  function imagePicker(current, currentUrl, options = {}) {
    const dropzone = Boolean(options.dropzone);
    const plain = Boolean(options.plain);
    const wrap = el('div', 'field');
    wrap.append(el('span', '', options.label || 'Image'));
    if (options.hint) {
      wrap.append(el('small', 'field-lead', options.hint));
    }
    const row = el('div', dropzone ? 'image-drop' : 'image-row');
    const preview = el('img');
    preview.alt = '';
    const placeholder = el('div', 'image-placeholder');
    if (dropzone) {
      placeholder.append(svg('image'), el('strong', '', 'Drag and drop an image here'), el('small', '', 'or click to choose a file'));
    } else {
      placeholder.append(svg('image'), el('strong', '', 'No image'), el('small', '', 'JPEG, PNG, GIF or WebP'));
    }
    const choose = el('label', 'button button-secondary button-small', dropzone ? 'Choose image' : 'Choose');
    const file = el('input');
    file.type = 'file';
    file.accept = 'image/*';
    file.hidden = true;
    choose.append(file);
    const remove = el('button', 'link-button', 'Remove');
    remove.type = 'button';
    const crop = el('button', 'link-button', 'Crop');
    crop.type = 'button';
    let name = current || '';
    const changed = () => {
      if (options.onChange) {
        options.onChange(name);
      }
    };
    const show = url => {
      preview.hidden = !url;
      placeholder.hidden = Boolean(url);
      remove.hidden = !url;
      crop.hidden = !url || plain;
      if (url) {
        preview.src = url;
      }
    };
    show(currentUrl);
    const upload = async picked => {
      if (!picked) {
        return;
      }
      const made = await uploadImage(options.most ? await shrunk(picked, options.most) : picked);
      name = made.name;
      show(made.url);
      changed();
      file.value = '';
    };
    file.addEventListener('change', () => upload(file.files[0]));
    remove.addEventListener('click', () => {
      name = '';
      show('');
      changed();
    });
    crop.addEventListener('click', () => openImageCrop(preview.src, upload));
    const find = el('button', 'button button-secondary button-small image-find', 'Find an image');
    find.type = 'button';
    find.hidden = plain;
    find.addEventListener('click', e => {
      e.stopPropagation();
      openImageSearch(options.query ? options.query() : '', picked => {
        name = picked.name;
        show(picked.url);
        changed();
      });
    });
    if (dropzone) {
      row.addEventListener('click', e => {
        if (!e.target.closest('label, button')) {
          file.click();
        }
      });
      row.addEventListener('dragover', e => {
        e.preventDefault();
        row.classList.add('is-dragover');
      });
      row.addEventListener('dragleave', () => row.classList.remove('is-dragover'));
      row.addEventListener('drop', e => {
        e.preventDefault();
        row.classList.remove('is-dragover');
        upload(e.dataTransfer.files[0]);
      });
      const buttons = el('div', 'image-drop-buttons');
      buttons.append(choose, find);
      row.append(preview, placeholder, buttons, el('small', 'image-drop-note', 'JPEG, PNG, GIF or WebP, up to 30 MB'), crop, remove);
    } else {
      row.append(preview, placeholder, choose, find, crop, remove);
    }
    wrap.append(row);
    return {wrap, value: () => name, clear: () => {
      name = '';
      show('');
    }};
  }

  return {uploadImage, openImageSearch, imagePicker, urlOf};
}
