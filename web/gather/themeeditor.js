import {el, button, svg, toast} from '/elements.js';
import {openModal} from '/modal.js';
import {field, text, textarea, select} from '/form.js';
import {queries, rowsOf} from '/rail.js';
import {api} from '/api.js';
import {addThemes, forgetThemes, refreshThemes, themed, sealMark, lookWords, lookTheme} from '/themes.js';
import {sealedEnvelope, inviteCard, miniEnvelope} from '/envelope.js';
import {state} from './state.js';

const preview = 'theme-editor-preview';

const sections = {
  fonts: 'Fonts', page: 'Page behind the card', sidebar: 'Sidebar and top bar', envelope: 'Envelope', seal: 'Seal',
  card: 'Card', text: 'Card lines', photos: 'Photo prints', words: 'Words',
};

const lines = {
  kicker: 'Line above the title', title: 'Title', day: 'Day', hours: 'Hours', place: 'Place', message: 'Message', hosts: 'Hosted by line', rule: 'Line under the title', frame: 'Inner frame',
};

const weights = ['100', '200', '300', '400', '500', '600', '700', '800', '900'];

const settings = {
  'fonts.display': ['Title font', 'stack', 'A CSS font stack, like Marcellus, Georgia, serif.'],
  'fonts.body': ['Text font', 'stack', 'A CSS font stack for everything but the title.'],
  'fonts.load': ['Google Fonts to load', 'list', 'One family per line, as Google’s css2 address writes it, like Nunito:wght@400;700. A font that isn’t loaded falls back to the next in its stack.'],
  'page.backdrop': ['Background', 'paint', 'A color, gradient or picture behind the envelope, the card and the invitation’s pages. End it with a #rrggbb color: the email and link preview use it.'],
  'page.ink': ['Writing', 'color', 'Words on the background.'],
  'page.muted': ['Quiet writing', 'color', 'Hints on the background, like the line under the envelope.'],
  'sidebar.background': ['Background', 'paint', 'The invitation’s sidebar and top bar.'],
  'sidebar.ink': ['Writing', 'color'],
  'sidebar.active': ['Highlight', 'css', 'Behind the page you’re on, and badges. Usually see-through, like rgba(255, 255, 255, 0.14).'],
  'envelope.body': ['Back', 'color'],
  'envelope.side': ['Sides', 'color', 'A step darker than the front.'],
  'envelope.front': ['Front pocket', 'color', 'The lightest of the four.'],
  'envelope.flap': ['Flap', 'color', 'The darkest of the four.'],
  'envelope.liner': ['Liner', 'paint', 'Inside the flap. Patterns and pictures look good here; end it with a #rrggbb color for the email.'],
  'envelope.radius': ['Corner rounding', 'css'],
  'seal.color': ['Color', 'color'],
  'seal.ink': ['Mark color', 'color'],
  'seal.shape': ['Shape', 'choice', 'A stamp has a dashed edge.', ['circle', 'square', 'stamp']],
  'seal.text': ['Mark', 'words', 'initial writes the first letter of the invitation’s title. Anything else is written as it is, like ✦.'],
  'seal.picture': ['Picture', 'paint', 'none, or a picture for the seal’s face with no color of its own. The email still draws the plain colored seal.'],
  'card.background': ['Paper', 'paint', 'End it with a #rrggbb color for the email.'],
  'card.ink': ['Writing', 'color'],
  'card.accent': ['Accent', 'color', 'The line under the title, the hosts and the guests’ buttons.'],
  'card.accentInk': ['Writing on the accent', 'color'],
  'card.radius': ['Corner rounding', 'css'],
  'card.padding': ['Padding', 'css', 'Top, sides and bottom. Raise the top or bottom when pictures sit there.'],
  'card.phonePadding': ['Padding on a phone', 'css', 'Used in place of Padding on screens 600 pixels wide or less.'],
  'card.align': ['Alignment', 'choice', '', ['center', 'left']],
  'card.details': ['Date and place', 'choice', 'Stacked puts the day, hours and place one under another; side-by-side puts them in two columns.', ['stacked', 'side-by-side']],
  'card.width': ['Width', 'css'],
  'card.minHeight': ['Least height', 'css'],
  'card.border': ['Border', 'css', 'A CSS border, like 2px solid #32c9bf, or none.'],
  'card.shadow': ['Shadow', 'css', 'A CSS box-shadow, or none.'],
  'card.art': ['Art', 'paint', 'Drawn over the paper and under the words: patterns, drawings and pictures. none for no art.'],
  'card.artMask': ['Art fade', 'long', 'A CSS mask to fade the art where the words go, or none.'],
  'card.artOpacity': ['Art strength', 'css', 'From 0 to 1.'],
  'card.frame.inset': ['Inset', 'css', 'How far in from the card’s edge.'],
  'card.frame.border': ['Border', 'css', 'none for no frame.'],
  'card.frame.shadow': ['Shadow', 'css'],
  'photos.frame': ['Paper', 'paint', 'The print around each photo.'],
  'photos.ink': ['Caption color', 'color'],
  'photos.font': ['Caption font', 'font'],
  'photos.size': ['Caption size', 'css', 'Phones draw it at three quarters.'],
  'photos.radius': ['Corner rounding', 'css'],
  'photos.padding': ['Padding', 'css', 'The bottom leaves room for the caption.'],
  'photos.shadow': ['Shadow', 'css'],
  'photos.tilt': ['Lean', 'css', 'How far the prints lean at most, like 2.5deg; 0deg lines them up.'],
  'words.coming': ['Guest list title', 'words', 'What guests see over the guest list.'],
  'words.yes': ['Yes', 'words', 'The RSVP buttons, the guest list and the hosts’ table.'],
  'words.maybe': ['Maybe', 'words'],
  'words.no': ['No', 'words'],
  'words.none': ['No answer yet', 'words'],
  'words.support': ['Add-ons heading', 'words', 'Over the add-ons in the RSVP box. Hosts can reword it per invitation in Edit Tickets.'],
  'words.supportNote': ['Add-ons note', 'words'],
  'words.sealHint': ['Under the sealed envelope', 'words'],
  'words.hostedBy': ['Before the hosts’ names', 'words', 'On the card, the sidebar, the link preview and the email.'],
  'words.cancelled': ['Cancelled banner', 'words', 'On the card of a cancelled invitation.'],
  'words.rsvpAsk': ['RSVP box, before answering', 'words'],
  'words.rsvpTitle': ['RSVP box, once answered', 'words'],
  'words.rsvpSent': ['RSVP box, all answered', 'words'],
  'words.rsvpSentNote': ['Under RSVP sent', 'words'],
  'words.emailOpen': ['Email: the open button', 'words'],
  'words.emailCalendar': ['Email: the calendar link', 'words'],
  'words.emailMap': ['Email: the map link', 'words'],
  'words.emailRsvpFor': ['Email: under the button', 'words', '{names} stands for the guests’ names.'],
  'words.emailFor': ['Email: at the foot', 'words', '{names} stands for the guests’ names.'],
};

const textProps = {
  words: ['Words', 'words'],
  format: ['Date format', 'words', '{weekday} (Saturday), {wkd} (Sat), {month} (March), {mon} (Mar), {day} (6), {year} (2027); anything else is written as it is.'],
  font: ['Font', 'font'],
  size: ['Size', 'css'],
  weight: ['Weight', 'choice', '', weights],
  style: ['Style', 'choice', '', ['normal', 'italic']],
  case: ['Case', 'choice', '', ['none', 'uppercase']],
  spacing: ['Letter spacing', 'css'],
  lineHeight: ['Line height', 'css'],
  color: ['Color', 'textcolor'],
  width: ['Width', 'css'],
  height: ['Thickness', 'css'],
};

function settingOf(path) {
  if (settings[path]) {
    return settings[path];
  }
  const parts = path.split('.');
  const key = parts.at(-1);
  if (parts[0] === 'text' && path === 'text.rule.style') {
    return ['Style', 'choice', '', ['solid', 'dashed', 'dotted', 'double', 'groove', 'ridge']];
  }
  if (parts[0] === 'text' && textProps[key]) {
    return textProps[key];
  }
  return [key, 'css'];
}

function partOf(path) {
  if (path.startsWith('words.email')) {
    return 'email';
  }
  if (path.startsWith('words.sealHint') || path.startsWith('envelope.') || path.startsWith('seal.')) {
    return 'envelope';
  }
  if (path.startsWith('words.')) {
    return 'words';
  }
  if (path.startsWith('sidebar.')) {
    return 'sidebar';
  }
  if (path.startsWith('photos.')) {
    return 'photos';
  }
  return 'card';
}

function isObject(v) {
  return v && typeof v === 'object' && !Array.isArray(v);
}

function leaves(obj, at = '') {
  return Object.entries(obj).flatMap(([k, v]) => (isObject(v) ? leaves(v, at + k + '.') : [at + k]));
}

function has(obj, path) {
  let at = obj;
  for (const part of path.split('.')) {
    if (!isObject(at) || !(part in at)) {
      return false;
    }
    at = at[part];
  }
  return true;
}

function get(obj, path) {
  return path.split('.').reduce((at, part) => (isObject(at) ? at[part] : undefined), obj);
}

function put(obj, path, value) {
  const parts = path.split('.');
  let at = obj;
  for (const part of parts.slice(0, -1)) {
    if (!isObject(at[part])) {
      at[part] = {};
    }
    at = at[part];
  }
  at[parts.at(-1)] = value;
}

function drop(obj, path) {
  const parts = path.split('.');
  const trail = [obj];
  for (const part of parts.slice(0, -1)) {
    const next = trail.at(-1)[part];
    if (!isObject(next)) {
      return;
    }
    trail.push(next);
  }
  delete trail.at(-1)[parts.at(-1)];
  for (let i = trail.length - 1; i > 0; i--) {
    if (Object.keys(trail[i]).length) {
      break;
    }
    delete trail[i - 1][parts[i - 1]];
  }
}

function same(a, b) {
  return JSON.stringify(a) === JSON.stringify(b);
}

function merged(base, over) {
  const out = {...base};
  for (const [key, value] of Object.entries(over)) {
    out[key] = isObject(value) && isObject(base[key]) ? merged(base[key], value) : value;
  }
  return out;
}

const cssURL = /url\(\s*(?:"([^"]*)"|'([^']*)'|([^"'()\s]*))\s*\)/g;

function resolved(v, address) {
  if (typeof v === 'string') {
    return v.replace(cssURL, (all, a, b, c) => {
      const url = address(a ?? b ?? c ?? '');
      return url ? `url("${url}")` : all;
    });
  }
  if (Array.isArray(v)) {
    return v.map(x => resolved(x, address));
  }
  if (isObject(v)) {
    return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, resolved(x, address)]));
  }
  return v;
}

function usedPictures(design) {
  const out = new Set();
  const visit = v => {
    if (typeof v === 'string') {
      for (const m of v.matchAll(cssURL)) {
        out.add(m[1] ?? m[2] ?? m[3] ?? '');
      }
    } else if (v && typeof v === 'object') {
      Object.values(v).forEach(visit);
    }
  };
  visit(design);
  return out;
}

function lastHex(value) {
  const all = String(value).match(/#[0-9a-fA-F]{6}\b/g);
  return all ? all.at(-1).toLowerCase() : '';
}

function pictureName(file, taken) {
  const dot = file.name.lastIndexOf('.');
  const ext = dot > 0 ? file.name.slice(dot).toLowerCase() : '';
  const stem = (dot > 0 ? file.name.slice(0, dot) : file.name).toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') || 'picture';
  let name = stem + ext;
  for (let n = 2; taken(name); n++) {
    name = `${stem}-${n}${ext}`;
  }
  return name;
}

function control(kind, options, value, onChange, pickPicture) {
  const box = el('div', `te-control te-${kind}`);
  const emit = v => onChange(v);
  if (kind === 'choice') {
    const list = options.includes(value) ? options : [...options, value];
    const input = select(list, value);
    input.addEventListener('change', () => emit(input.value));
    box.append(input);
    return {box, set: v => {
      if (![...input.options].some(o => o.value === v)) {
        input.append(new Option(v, v));
      }
      input.value = v;
    }};
  }
  if (kind === 'list') {
    const input = textarea((value || []).join('\n'), 2);
    input.addEventListener('input', () => emit(input.value.split('\n').map(s => s.trim()).filter(Boolean)));
    box.append(input);
    return {box, set: v => {
      input.value = (v || []).join('\n');
    }};
  }
  if (kind === 'font' || kind === 'textcolor') {
    const named = kind === 'font' ? [{value: 'display', label: 'Title font'}, {value: 'body', label: 'Text font'}, {value: '', label: 'Another font…'}] : [{value: 'ink', label: 'Card writing'}, {value: 'accent', label: 'Accent'}, {value: '', label: 'A color of its own…'}];
    const pick = select(named, '');
    const own = kind === 'font' ? text('', {placeholder: 'Caveat, cursive'}) : el('input', 'color-swatch');
    if (kind === 'textcolor') {
      own.type = 'color';
    }
    const set = v => {
      const known = named.some(n => n.value && n.value === v);
      pick.value = known ? v : '';
      own.hidden = known;
      if (!known) {
        own.value = kind === 'font' ? v : lastHex(v) || '#000000';
      }
    };
    pick.addEventListener('change', () => {
      own.hidden = Boolean(pick.value);
      emit(pick.value || own.value || (kind === 'font' ? 'inherit' : '#000000'));
    });
    own.addEventListener('input', () => emit(own.value));
    set(value);
    box.append(pick, own);
    return {box, set};
  }
  const input = kind === 'paint' || kind === 'long' ? textarea(value, kind === 'long' ? 3 : 2) : text(value);
  input.spellcheck = kind === 'words';
  input.addEventListener('input', () => emit(input.value));
  box.append(input);
  let picker = null;
  let chip = null;
  if (kind === 'color' || kind === 'paint') {
    picker = el('input', 'color-swatch');
    picker.type = 'color';
    picker.title = 'Pick a color';
    picker.addEventListener('input', () => {
      const old = lastHex(input.value);
      input.value = kind === 'color' || !old ? picker.value : input.value.replace(new RegExp(old + '(?![0-9a-fA-F])(?!.*' + old + ')', 'i'), picker.value);
      emit(input.value);
    });
    box.prepend(picker);
  }
  if (kind === 'paint') {
    chip = el('span', 'te-chip');
    const file = el('input');
    file.type = 'file';
    file.accept = 'image/png,image/jpeg,image/gif,image/webp';
    file.hidden = true;
    file.addEventListener('change', () => {
      if (file.files[0]) {
        input.value = pickPicture(file.files[0], input.value);
        file.value = '';
        emit(input.value);
      }
    });
    box.append(file, button('Use a picture', 'image', 'button button-secondary button-small', () => file.click()));
    box.prepend(chip);
  }
  const set = v => {
    input.value = v;
    if (picker) {
      picker.value = lastHex(v) || '#ffffff';
    }
  };
  set(value);
  return {box, set, paint: url => {
    if (chip) {
      chip.style.background = url;
    }
  }};
}

function scaledCard(words, phone) {
  const box = el('div', 'theme-card-preview te-card' + (phone ? ' is-phone' : ''));
  const card = inviteCard(words);
  box.append(card);
  new ResizeObserver(() => {
    if (!card.offsetWidth) {
      return;
    }
    const scale = box.clientWidth / card.offsetWidth;
    card.style.transform = `scale(${scale})`;
    box.style.height = `${card.offsetHeight * scale}px`;
  }).observe(box);
  return box;
}

function names(list) {
  return list.length < 2 ? list.join('') : `${list.slice(0, -1).join(', ')} and ${list.at(-1)}`;
}

function previewParts(t, sample) {
  const look = {theme: preview};
  const words = lookWords(look);
  const parts = {};
  const part = (key, label, ...nodes) => {
    const box = el('section', 'te-part');
    box.dataset.part = key;
    box.append(el('h3', 'te-part-label', label), ...nodes);
    parts[key] = box;
    return box;
  };
  const sealed = sealedEnvelope(look, sample.name, 'Sam Rivera and family', () => {});
  sealed.inert = true;
  const opened = miniEnvelope(look, sample.name);
  opened.classList.add('te-opened');
  part('envelope', 'Envelope, sealed and opened', sealed, opened);
  part('card', 'Card', scaledCard({...sample, look}), el('h3', 'te-part-label', 'On a phone'), scaledCard({...sample, look}, true));
  const rsvp = el('div', 'te-rsvp');
  const answer = el('div', 'te-rsvp-row');
  answer.append(el('span', 'te-rsvp-name', 'Sam'), ...[words.yes, words.maybe, words.no].map((w, i) => el('span', 'te-rsvp-button' + (i === 0 ? ' is-on' : ''), w)));
  const sent = el('div', 'te-rsvp-sent');
  sent.append(svg('check'), el('strong', '', words.rsvpSent), el('span', '', words.rsvpSentNote));
  const extra = el('div', 'te-rsvp-extra');
  extra.append(el('strong', '', words.support), el('span', '', words.supportNote));
  const list = el('div', 'te-rsvp-list');
  list.append(el('strong', '', words.coming), el('span', '', `${words.yes} · ${words.maybe} · ${words.no} · ${words.none}`));
  rsvp.append(el('div', 'te-rsvp-title', words.rsvpAsk), el('div', 'te-rsvp-title is-quiet', words.rsvpTitle), answer, sent, extra, list, el('div', 'card-cancelled', words.cancelled));
  part('words', 'RSVP box and guest list', rsvp);
  const mail = el('div', 'te-mail');
  mail.style.background = lastHex(t.page.backdrop);
  const paper = el('div', 'te-mail-paper');
  paper.style.background = lastHex(t.card.background);
  paper.style.color = lastHex(t.card.ink);
  const open = el('span', 'te-mail-open', words.emailOpen);
  open.style.background = lastHex(t.card.accent);
  open.style.color = lastHex(t.card.accentInk);
  const actions = el('div', 'te-mail-actions');
  actions.style.color = lastHex(t.card.accent);
  actions.append(el('span', '', words.emailCalendar), el('span', '', words.emailMap));
  const guests = names(['Sam', 'Alex Rivera']);
  paper.append(el('div', 'te-mail-kicker', t.text.kicker.words), el('div', 'te-mail-title', sample.name), el('div', 'te-mail-hosts', `${words.hostedBy} ${sample.hosts.join(', ')}`), actions, open, el('div', 'te-mail-for', words.emailRsvpFor.replaceAll('{names}', guests)));
  const foot = el('div', 'te-mail-foot', words.emailFor.replaceAll('{names}', guests));
  foot.style.color = lastHex(t.page.ink);
  mail.append(paper, foot);
  part('email', 'Invitation email', mail);
  const print = el('div', 'polaroid te-polaroid');
  print.append(el('div', 'te-photo'), el('span', 'polaroid-caption', sample.name));
  part('photos', 'Photo print', print);
  const side = el('div', 'te-side');
  side.style.background = t.sidebar.background;
  side.style.color = t.sidebar.ink;
  const tile = themed(el('span', 'nav-invite-tile'), look);
  tile.append(el('span', 'env-seal', sealMark(look, sample.name)));
  const head = el('div', 'te-side-head');
  head.append(tile, el('strong', '', sample.name));
  const item = (label, on) => {
    const row = el('div', 'te-side-item', label);
    if (on) {
      row.style.background = t.sidebar.active;
    }
    return row;
  };
  side.append(head, el('div', 'te-side-by', `${words.hostedBy} ${sample.hosts.join(', ')}`), item('Invitation', true), item(words.coming), item('Photos'));
  part('sidebar', 'Sidebar', side);
  return parts;
}

async function loadSource(id) {
  const [a, res] = await Promise.all([
    queries({
      theme: `(from THEME (where (= id "${id}")) (columns key name blurb design added_by))`,
      pictures: `(from THEME_PICTURE (where (= theme "${id}")) (columns name))`,
    }),
    fetch('/open/theme-standard'),
  ]);
  if (!res.ok) {
    throw new Error(`the theme standard: ${res.status}`);
  }
  const row = rowsOf(a.theme, 'THEME')[0];
  if (!row) {
    throw new Error('That theme is gone.');
  }
  return {row, design: JSON.parse(row.design || '{}'), pictures: rowsOf(a.pictures, 'THEME_PICTURE'), standard: await res.json()};
}

function saveMode(row, from) {
  if (from === 'manage') {
    return 'here';
  }
  return state.model.gatherAdmin ? 'ask' : 'copy';
}

const sampleWords = {
  name: 'Theo Turns Eight', start: '2026-12-12 14:00', hours: '2:00 – 4:00 PM', place: 'Rinconada Park', location: '777 Embarcadero Rd\nPalo Alto, CA 94301',
  description: 'Bounce house, pizza and cake. Wear something you can run around in!', hosts: ['Maya Lindqvist'], hostedBy: '',
};

export async function openThemeEditor(id, {from = 'manage', event = '', sample = {}, onSaved = () => {}} = {}) {
  let source;
  try {
    source = await loadSource(id);
  } catch (err) {
    toast(err.message);
    return;
  }
  const {row, design, pictures, standard} = source;
  const words = {...sampleWords, ...Object.fromEntries(Object.entries(sample).filter(([, v]) => v !== undefined && v !== ''))};
  if (!words.hosts.length) {
    words.hosts = sampleWords.hosts;
  }
  const work = structuredClone(design);
  const fresh = new Map();
  const address = name => {
    if (fresh.has(name)) {
      return fresh.get(name).url;
    }
    const pic = pictures.find(p => p.name === name);
    return pic ? `/open/theme-picture/${pic.id}` : '';
  };
  const mode = saveMode(row, from);
  let copying = mode === 'copy';
  const name = text(row.name, {required: true});
  const blurb = text(row.blurb || '', {placeholder: 'A line about it for the Theme picker'});
  const fields = new Map();
  let loaded = '';
  let painting = 0;
  const stage = el('div', 'te-stage');
  const repaint = () => {
    cancelAnimationFrame(painting);
    painting = requestAnimationFrame(() => {
      const whole = merged(standard, work);
      const format = whole.text.day.format;
      if (!format.includes('{year}')) {
        whole.text.day.format = format + ', {year}';
      }
      const t = {...resolved(whole, address), id: preview, key: row.key, name: name.value, addedBy: preview};
      const load = JSON.stringify(t.fonts.load);
      if (load === loaded) {
        t.fonts = {...t.fonts, load: []};
      }
      loaded = load;
      forgetThemes([preview]);
      addThemes([t]);
      themed(stage, {theme: preview});
      const parts = previewParts(lookTheme({theme: preview}), words);
      stage.replaceChildren(...Object.values(parts));
      for (const f of fields.values()) {
        f.control.paint?.(resolved(String(valueAt(f.path)), address));
      }
    });
  };
  const valueAt = path => (has(work, path) ? get(work, path) : get(standard, path));
  const statusOf = path => {
    if (!same(has(work, path) ? get(work, path) : undefined, has(design, path) ? get(design, path) : undefined)) {
      return 'changed';
    }
    return has(design, path) ? 'theme' : 'standard';
  };
  const badges = {theme: 'Set by theme', standard: 'Standard', changed: 'Changed'};
  let showing = 'all';
  const search = el('input', 'te-search');
  search.type = 'search';
  search.placeholder = 'Find a setting…';
  search.setAttribute('aria-label', 'Find a setting');
  const groups = new Map();
  const refresh = path => {
    const f = fields.get(path);
    const status = statusOf(path);
    f.row.dataset.status = status;
    f.badge.textContent = badges[status];
    f.reset.hidden = status !== 'changed';
    f.clear.hidden = !has(work, path);
    const std = get(standard, path);
    f.standard.textContent = status === 'standard' ? '' : `Standard: ${Array.isArray(std) ? std.join(', ') || 'none' : std}`;
    f.standard.title = f.standard.textContent;
  };
  const counts = () => {
    for (const g of groups.values()) {
      const tally = {theme: 0, changed: 0};
      for (const path of g.paths) {
        const s = statusOf(path);
        if (s in tally) {
          tally[s]++;
        }
      }
      g.count.textContent = [tally.theme && `${tally.theme} set by theme`, tally.changed && `${tally.changed} changed`].filter(Boolean).join(' · ');
    }
  };
  const filter = () => {
    const wanted = search.value.toLowerCase().split(/\s+/).filter(Boolean);
    for (const g of groups.values()) {
      let any = false;
      for (const path of g.paths) {
        const f = fields.get(path);
        const words = `${f.label} ${g.title} ${f.line || ''} ${path}`.toLowerCase();
        const shown = (showing === 'all' || statusOf(path) === showing) && wanted.every(w => words.includes(w));
        f.row.hidden = !shown;
        any ||= shown;
      }
      g.box.hidden = !any;
      if (wanted.length || showing !== 'all') {
        g.box.open = any;
      }
    }
  };
  const change = (path, value) => {
    if (same(value, get(standard, path)) && !has(design, path)) {
      drop(work, path);
    } else {
      put(work, path, value);
    }
    refresh(path);
    counts();
    repaint();
  };
  const pickPicture = (path, file, current) => {
    const taken = n => pictures.some(p => p.name === n) || fresh.has(n);
    const pic = pictureName(file, taken);
    fresh.set(pic, {file, url: URL.createObjectURL(file)});
    const layer = `url("${pic}") center / cover no-repeat`;
    if (path === 'seal.picture' || path === 'card.art') {
      return layer;
    }
    return `${layer}, ${lastHex(current) || '#ffffff'}`;
  };
  const list = el('div', 'te-sections');
  for (const section of Object.keys(standard)) {
    const box = el('details', 'te-section');
    box.open = section === 'page' || section === 'card';
    const summary = el('summary', 'te-section-head');
    const count = el('span', 'te-section-count');
    summary.append(el('span', 'te-section-name', sections[section] || section), count);
    box.append(summary);
    const g = {box, count, title: sections[section] || section, paths: []};
    groups.set(section, g);
    let lineHead = '';
    for (const path of leaves(standard[section], section + '.')) {
      const [label, kind, hint = '', options = []] = settingOf(path);
      const parts = path.split('.');
      const line = parts.length > 2 ? lines[parts[1]] || parts[1] : '';
      if (line && line !== lineHead) {
        box.append(el('h4', 'te-line', line));
        lineHead = line;
      }
      const ctl = control(kind, options, valueAt(path), v => change(path, v), (file, current) => pickPicture(path, file, current));
      const head = el('div', 'te-field-head');
      const badge = el('span', 'te-badge');
      head.append(el('span', 'te-field-label', label), badge);
      const reset = button('Reset', 'repeat', 'link-button', () => {
        if (has(design, path)) {
          put(work, path, structuredClone(get(design, path)));
        } else {
          drop(work, path);
        }
        ctl.set(valueAt(path));
        refresh(path);
        counts();
        repaint();
      });
      reset.title = 'Back to the saved value';
      const clear = button('Use standard', '', 'link-button', () => {
        drop(work, path);
        ctl.set(valueAt(path));
        refresh(path);
        counts();
        repaint();
      });
      clear.title = 'Leave it out of the theme, so the standard value applies';
      const tools = el('div', 'te-field-tools');
      const standardLine = el('span', 'te-standard');
      tools.append(standardLine, reset, clear);
      const fieldRow = el('div', 'te-field');
      fieldRow.dataset.path = path;
      fieldRow.append(head, ctl.box);
      if (hint) {
        fieldRow.append(el('small', 'te-hint', hint));
      }
      fieldRow.append(tools);
      fieldRow.addEventListener('focusin', () => stage.querySelector(`[data-part="${partOf(path)}"]`)?.scrollIntoView({block: 'nearest', behavior: 'smooth'}));
      box.append(fieldRow);
      g.paths.push(path);
      fields.set(path, {path, label, line, row: fieldRow, badge, reset, clear, standard: standardLine, control: ctl});
      refresh(path);
    }
    list.append(box);
  }
  counts();
  const chips = el('div', 'te-filters');
  for (const [key, label] of [['all', 'Every setting'], ['theme', 'Set by theme'], ['standard', 'Standard'], ['changed', 'Changed']]) {
    const chip = button(label, '', 'te-filter' + (key === 'all' ? ' is-on' : ''), () => {
      showing = key;
      for (const c of chips.children) {
        c.classList.toggle('is-on', c === chip);
      }
      filter();
    });
    chips.append(chip);
  }
  search.addEventListener('input', filter);
  const note = el('p', 'theme-hint te-note');
  note.textContent = {
    here: row.added_by ? `Saving changes ${row.name} for every invitation drawn in it.` : `Saving changes ${row.name} for everyone: every invitation drawn in it changes at once.`,
    copy: `Saving makes a copy of ${row.name} that’s yours alone, as if you’d uploaded it, and this invitation switches to it. ${row.name} stays as it is for everyone else.`,
    ask: `Save the original to change every invitation drawn in ${row.name}${row.added_by ? '' : ', whoever made it'}; or save a copy that’s yours alone, and only this invitation switches to it.`,
  }[mode];
  const legend = el('div', 'te-legend');
  for (const [status, words] of [['theme', 'the theme sets it'], ['standard', 'the theme leaves it out, so Gather’s standard applies'], ['changed', 'you changed it; not saved yet']]) {
    const item = el('span', 'te-legend-item');
    item.dataset.status = status;
    item.append(el('span', 'te-badge', badges[status]), el('span', '', words));
    legend.append(item);
  }
  const top = el('div', 'te-top');
  top.append(field('Name', name, '', true), field('Blurb', blurb, 'The line under its name in the Theme picker.'));
  const editor = el('div', 'te-fields');
  editor.append(note, top, legend, search, chips, list);
  const side = el('div', 'te-preview');
  side.append(stage);
  const layout = el('div', 'theme-editor');
  layout.append(editor, side);
  const save = async () => {
    const form = new FormData();
    form.append('theme', row.id);
    form.append('name', copying && name.value.trim() === row.name && !row.name.endsWith(' (my version)') ? `${row.name} (my version)` : name.value.trim());
    form.append('blurb', blurb.value.trim());
    form.append('design', JSON.stringify(work));
    if (copying) {
      form.append('copy', 'yes');
      if (event) {
        form.append('event', event);
      }
    }
    const named = usedPictures(work);
    for (const [pic, f] of fresh) {
      if (named.has(pic)) {
        form.append('file', f.file, pic);
      }
    }
    const {result} = await api('POST', '/api/do/theme-design', form);
    await refreshThemes([result[0]]);
    if (copying && !state.model.usable.includes(result[0])) {
      state.model.usable.push(result[0]);
    }
    return {id: result[0], copied: copying};
  };
  openModal(`Customize ${row.name}`, [layout], {
    wide: 'table',
    saveLabel: {here: 'Save', copy: 'Save as my copy', ask: 'Save the original'}[mode],
    alternate: mode === 'ask' ? {label: 'Save as my copy', onClick: ev => {
      copying = true;
      ev.target.closest('form').requestSubmit();
    }} : undefined,
    submit: async () => {
      try {
        return await save();
      } finally {
        copying = mode === 'copy';
      }
    },
    afterSave: saved => {
      toast(saved.copied ? 'Saved as your own copy.' : `Saved ${name.value.trim()}.`);
      forgetThemes([preview]);
      onSaved(saved.id, saved.copied);
    },
  });
  repaint();
}
