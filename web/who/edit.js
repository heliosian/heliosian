import {el, svg, attempt, say, report} from '/elements.js';
import {load} from '/router.js';
import {pronunciationUrl} from './state.js';
import {today} from '/days.js';
import {write} from '/batch.js';
import {movedKey} from '/order.js';
import {pictureMade, upload, Unmade} from '/images.js';

function reporting(status, words, work) {
  return report(async () => {
    say(status, words);
    await work();
    await load();
  }, status);
}

export function saveCells(id, cells, status) {
  return reporting(status, 'Saving…', () => write([{set: id, cells}]));
}

export function namesFor(p, preferred) {
  const last = (p.name_sort || '').split(',')[0].trim();
  if (!preferred) {
    return {name_short_override: '', name_long_override: '', name_sort_override: ''};
  }
  return {name_short_override: preferred, name_long_override: last ? `${preferred} ${last}` : preferred, name_sort_override: last ? `${last}, ${preferred}` : preferred};
}

export function editPencil(title) {
  const pencil = el('button', 'edit-icon inline');
  pencil.title = title;
  pencil.append(svg('edit'));
  return pencil;
}

export function fieldEditor(anchor, pencil, opts) {
  const box = el('div', 'field-editor');
  const input = el('input');
  input.type = 'text';
  input.value = opts.current || '';
  if (opts.presets) {
    const presets = el('div', 'field-presets');
    for (const preset of opts.presets) {
      const btn = el('button', 'field-preset', preset.label);
      btn.type = 'button';
      btn.addEventListener('click', () => {
        input.value = preset.value;
        input.focus();
      });
      presets.append(btn);
    }
    box.append(presets);
  }
  box.append(input);
  const note = el('div', 'field-note', "This doesn’t affect the values shown in Veracross.");
  const buttons = el('div', 'about-buttons');
  const status = el('div', 'media-status about-status');
  const save = el('button', 'media-button primary', 'Save');
  const cancel = el('button', 'media-button', 'Cancel');
  buttons.append(save, cancel);
  if (opts.allowHide && opts.current) {
    const hide = el('button', 'media-button', 'Hide');
    buttons.append(hide);
    hide.addEventListener('click', () => attempt(hide, () => opts.submit('', status)));
  }
  box.append(note, buttons, status);
  cancel.addEventListener('click', () => {
    box.remove();
    anchor.hidden = false;
    pencil.hidden = false;
  });
  save.addEventListener('click', () => attempt(save, () => opts.submit(input.value.trim(), status)));
  anchor.hidden = true;
  pencil.hidden = true;
  anchor.after(box);
  input.focus();
}

function formOf(target, part, blob, name) {
  const form = new FormData();
  for (const [k, v] of Object.entries(target)) {
    form.append(k, v);
  }
  form.append(part, blob, name);
  return form;
}

export function uploadPhoto(target, file, status) {
  return reporting(status, 'Uploading…', async () => {
    await upload('photo', formOf(target, 'photo', file, file.name || 'photo'));
    if (target.person) {
      await write([{set: target.person, cells: {photo_updated: today()}}]);
    }
  });
}

export function movePhoto(photos, from, to, status) {
  return reporting(status, '', () => write([{set: photos[from].id, cells: {order: movedKey(photos.map(p => p.order), from, to)}}]));
}

export function removePhoto(photo, status) {
  return reporting(status, 'Removing…', () => write([{delete: photo.id}]));
}

export function cropPhoto(photo, box, status) {
  return reporting(status, 'Saving crop…', async () => {
    try {
      await write([{set: photo.id, cells: {crop_left: box.left, crop_top: box.top, crop_width: box.width, crop_height: box.height}}]);
      await pictureMade(photo.id);
    } catch (err) {
      await load();
      throw err;
    }
  });
}

function record(target, blob, name, status) {
  return reporting(status, 'Uploading…', async () => {
    try {
      await upload('pronunciation', formOf(target, 'recording', blob, name), 'pronunciation');
    } catch (err) {
      if (err instanceof Unmade) {
        await load();
      }
      throw err;
    }
  });
}

export function uploadIcon(iconName, title, accept, onFile) {
  const wrap = el('label', 'edit-icon');
  wrap.title = title;
  wrap.append(svg(iconName));
  const input = el('input');
  input.type = 'file';
  input.accept = accept;
  input.hidden = true;
  input.addEventListener('change', () => {
    if (input.files.length) {
      onFile(input.files[0]);
    }
  });
  wrap.append(input);
  return wrap;
}

function recordIcon(target, status, preview) {
  const button = el('button', 'edit-icon');
  button.title = 'Record pronunciation';
  button.append(svg('mic'));
  let recorder = null;
  button.addEventListener('click', async () => {
    if (recorder) {
      recorder.stop();
      return;
    }
    let stream;
    try {
      stream = await navigator.mediaDevices.getUserMedia({audio: true});
    } catch (err) {
      say(status, 'microphone unavailable: ' + err.message, true);
      return;
    }
    say(status, 'Recording… tap the microphone again to stop');
    const chunks = [];
    recorder = new MediaRecorder(stream);
    recorder.addEventListener('dataavailable', e => chunks.push(e.data));
    recorder.addEventListener('stop', () => {
      for (const track of stream.getTracks()) {
        track.stop();
      }
      const blob = new Blob(chunks, {type: recorder.mimeType || 'audio/webm'});
      recorder = null;
      button.classList.remove('recording');
      status.textContent = '';
      preview.replaceChildren();
      const audio = el('audio');
      audio.controls = true;
      audio.src = URL.createObjectURL(blob);
      const save = el('button', 'media-button primary', 'Save');
      save.addEventListener('click', () => attempt(save, () => record(target, blob, 'recording', status)));
      const discard = el('button', 'media-button', 'Discard');
      discard.addEventListener('click', () => preview.replaceChildren());
      preview.append(audio, save, discard);
    });
    recorder.start();
    button.classList.add('recording');
  });
  return button;
}

function deletePronunciationIcon(id, status) {
  const button = el('button', 'edit-icon');
  button.type = 'button';
  button.title = 'Delete pronunciation';
  button.append(svg('trash'));
  button.addEventListener('click', () => attempt(button, () => saveCells(id, {pronunciation_original: ''}, status)));
  return button;
}

export function pronounceEditor(kind, row) {
  const target = {[kind]: row.id};
  const box = el('div', 'pronounce-edit');
  const actions = el('div', 'pronounce-actions');
  const status = el('div', 'media-status');
  const preview = el('div', 'record-preview');
  actions.append(recordIcon(target, status, preview));
  actions.append(uploadIcon('upload', 'Upload an audio file', 'audio/*', file => record(target, file, file.name, status)));
  box.append(actions, status, preview);
  const label = el('div', 'pronounce-label', 'How do I pronounce this?');
  if (!row.pronunciation) {
    return [label, box];
  }
  actions.append(deletePronunciationIcon(row.id, status));
  const audio = el('audio', 'pronounce-player');
  audio.controls = true;
  audio.preload = 'metadata';
  audio.src = pronunciationUrl(row);
  return [label, audio, box];
}
