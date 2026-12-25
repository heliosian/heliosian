import {el, button, svg, toast, fileDrop, attempt, say, report} from '/elements.js';
import {openModal, closeLayers} from '/modal.js';
import {field, select, text, textarea, whenPickers} from '/form.js';
import {navigate} from '/router.js';
import {themes, lookTheme, themed, wrapped, sealMark, fontChoices, kickerWords, loadThemes} from '/themes.js';
import {writeWithAI, writeGuestWords} from '/aiwrite.js';
import {createInvite, editInvite, setDesignPicture, designPictureNow, clearDesignPicture, uploadTheme, removeTheme, me, state} from './state.js';
import {asEvent, dayWords} from '/invitation.js';
import {hourWords} from '/datecard.js';
import {offerUpdate, hostsRow} from '/invites.js';
import {menuButton} from '/dropdown.js';
import {fetchInvites as fetchGuestList, cancelEvent} from '/guestlist.js';
import {deleteInvitation} from '/guestpopups.js';
import {andList} from '/andlist.js';
import {heliosPlace, heliosAddressLines} from '/heliosaddress.js';
import {miniEnvelope, sealedEnvelope, scaledCard, whereWords} from '/envelope.js';
import {themeUpload} from '/themeupload.js';
import {openThemeEditor} from './themeeditor.js';
import {queries, rowsOf} from '/rail.js';

function sidePages(panels) {
  const wrap = el('div', 'editor-pages');
  const nav = el('nav', 'editor-pages-nav');
  const bodies = [];
  const links = [];
  let active = 0;
  const show = i => {
    active = i;
    links.forEach((link, j) => link.classList.toggle('is-active', j === i));
    bodies.forEach((body, j) => {
      body.hidden = j !== i;
    });
    panels[i].onShow?.();
  };
  panels.forEach((panel, i) => {
    const link = el('button', 'editor-pages-link' + (panel.sub ? ' is-sub' : ''));
    link.type = 'button';
    if (panel.icon) {
      link.append(svg(panel.icon));
    }
    link.append(el('span', '', panel.label));
    if (panel.onToggle) {
      const chevron = el('span', 'editor-pages-chevron');
      chevron.setAttribute('role', 'button');
      chevron.setAttribute('aria-label', `Show or hide ${panel.label}’s pages`);
      chevron.append(svg('chevron-down'));
      chevron.addEventListener('click', ev => {
        ev.stopPropagation();
        link.classList.toggle('is-open', panel.onToggle());
      });
      link.classList.add('is-open');
      link.append(chevron);
    }
    link.addEventListener('click', () => show(i));
    nav.append(link);
    links.push(link);
    const body = el('div', 'editor-pages-body');
    body.append(...panel.fields);
    body.addEventListener('invalid', () => {
      if (active !== i) {
        show(i);
      }
    }, true);
    bodies.push(body);
  });
  const main = el('div', 'editor-pages-main');
  main.append(...bodies);
  wrap.append(nav, main);
  show(0);
  return {wrap, show, reveal: (i, on) => {
    links[i].hidden = !on;
  }};
}

function plainTheme() {
  return themes().find(t => t.key === 'plain' && !t.addedBy);
}

function usableThemes() {
  const have = new Map();
  for (const t of themes()) {
    if (!t.addedBy || t.addedBy === me().id) {
      have.set(t.id, t);
    }
  }
  const out = [];
  for (const id of state.model.usable) {
    const t = have.get(id);
    if (!t) {
      continue;
    }
    out.push(t);
    have.delete(id);
  }
  for (const t of have.values()) {
    out.push(t);
  }
  return out;
}

function isPlain(id) {
  const plain = plainTheme();
  return Boolean(plain) && plain.id === id;
}

function defaultTheme() {
  const first = usableThemes().find(t => !isPlain(t.id)) || plainTheme();
  return first ? first.id : '';
}

function removableTheme(t) {
  return state.model.gatherAdmin && !t.addedBy && t.key !== 'plain';
}

function removeButton(t, onRemove) {
  const remove = el('span', 'theme-tile-remove');
  remove.setAttribute('role', 'button');
  remove.setAttribute('aria-label', `Delete ${t.name} for everyone`);
  remove.title = `Delete ${t.name} for everyone`;
  remove.append(svg('trash'));
  remove.addEventListener('click', ev => {
    ev.stopPropagation();
    if (confirm(deleteThemeWords(t))) {
      attempt(remove, async () => {
        await removeTheme(t.id);
        onRemove(t.id);
      });
    }
  });
  return remove;
}

export function deleteThemeWords(t) {
  return `Delete ${t.name}? No one will be able to pick it any more. Invitations already using it keep their look: whoever made each one gets a private copy of ${t.name}, as if they’d designed it themselves.`;
}

function previewButton(t, onPreview) {
  const preview = el('span', 'theme-tile-preview');
  preview.setAttribute('role', 'button');
  preview.setAttribute('aria-label', `Preview ${t.name}: its background, card, envelope, seal, fonts and colors`);
  preview.append(svg('eye'), el('span', '', 'Preview'));
  preview.addEventListener('click', ev => {
    ev.stopPropagation();
    onPreview(t);
  });
  return preview;
}

function picker(label, drawTile, onPick, blurbs = true, lead = [], onRemove = null, onPreview = null) {
  let chosen = '';
  const grid = el('div', 'theme-picker' + (blurbs ? '' : ' is-compact'));
  grid.setAttribute('role', 'radiogroup');
  grid.setAttribute('aria-label', label);
  const tiles = new Map();
  const mark = () => {
    for (const [id, tile] of tiles) {
      tile.classList.toggle('is-on', id === chosen);
      tile.setAttribute('aria-checked', String(id === chosen));
    }
  };
  const fill = () => {
    tiles.clear();
    grid.replaceChildren(...lead);
    for (const t of usableThemes().filter(x => !lead.length || !isPlain(x.id))) {
      const tile = el('button', 'theme-tile');
      tile.type = 'button';
      tile.setAttribute('role', 'radio');
      tile.append(drawTile(t), el('span', 'theme-name', t.name));
      if (blurbs) {
        tile.append(el('span', 'theme-blurb', t.addedBy ? 'Yours: ' + t.blurb : t.blurb));
      }
      if (onRemove && removableTheme(t)) {
        tile.append(removeButton(t, onRemove));
      }
      if (onPreview) {
        tile.append(previewButton(t, onPreview));
      }
      tile.addEventListener('click', () => onPick(t.id));
      grid.append(tile);
      tiles.set(t.id, tile);
    }
    mark();
  };
  fill();
  const wrap = el('div', 'field');
  wrap.append(el('span', '', label), grid);
  return {wrap, refresh: fill, set: id => {
    chosen = id;
    mark();
  }};
}

function themeScene(words) {
  const scene = themed(el('div', 'theme-scene'), words.look);
  const card = el('div', 'theme-scene-card');
  card.append(scaledCard(words));
  const sealed = miniEnvelope(words.look, words.name);
  const open = miniEnvelope(words.look, words.name);
  open.classList.add('is-open');
  const envelopes = el('div', 'theme-scene-envelopes');
  envelopes.append(sealed, open);
  scene.append(card, envelopes);
  return scene;
}

export function cardOnBackdrop(words) {
  const backdrop = themed(el('div', 'theme-tile-backdrop'), words.look);
  backdrop.append(scaledCard(words));
  return backdrop;
}

function specSection(label, ...nodes) {
  const section = el('div', 'theme-spec-section');
  section.append(el('span', 'theme-spec-label', label), ...nodes);
  return section;
}

function fontSample(role, stack) {
  const row = el('div', 'theme-spec-font');
  const sample = el('span', 'theme-spec-font-sample', 'Your invitation');
  sample.style.fontFamily = stack;
  row.append(el('span', 'theme-spec-font-role', role), sample, el('span', 'theme-spec-font-name', stack.split(',')[0].replaceAll('\'', '').trim()));
  return row;
}

function colorSwatch(name, value) {
  const swatch = el('div', 'theme-spec-color');
  const chip = el('span', 'theme-spec-chip');
  chip.style.background = value;
  chip.style.backgroundAttachment = 'scroll';
  swatch.append(chip, el('span', '', name));
  return swatch;
}

function themeSpec(t, words, onUse) {
  const look = {theme: t.id};
  const th = lookTheme(look);
  const seal = wrapped(el('span', 'theme-spec-seal', sealMark(look, words.name)), look);
  const fonts = el('div', 'theme-spec-fonts');
  fonts.append(fontSample('Title', th.fonts.display), fontSample('Text', th.fonts.body));
  const colors = el('div', 'theme-spec-colors');
  for (const [name, value] of [['Card', th.card.background], ['Writing', th.card.ink], ['Accent', th.card.accent], ['Background', th.page.backdrop], ['Envelope', th.envelope.body], ['Flap', th.envelope.flap], ['Liner', th.envelope.liner], ['Seal', th.seal.color]]) {
    colors.append(colorSwatch(name, value));
  }
  const details = el('div', 'theme-spec');
  details.append(specSection('Seal', seal), specSection('Fonts', fonts), specSection('Colors', colors));
  openModal(t.name, [el('p', 'theme-hint', t.blurb || ''), themeScene({...words, look}), details], {
    wide: true,
    saveLabel: 'Use this theme',
    submit: () => t.id,
    afterSave: onUse,
  });
}

function hostsField(inv, hostedBy) {
  const wrap = el('div', 'field editor-hosts');
  if (!inv) {
    wrap.append(el('span', '', 'Hosts'), el('small', '', 'You host it. Add co-hosts once it’s created.'));
    return wrap;
  }
  const e = asEvent(inv);
  const fill = () => fetchGuestList(e).then(view => {
    hostedBy.names(andList(view.hosts.map(h => h.name || h.email).filter(Boolean)));
    wrap.replaceChildren(hostsRow(e, view, fill));
  }, err => {
    wrap.replaceChildren(el('p', 'save-status error', 'Couldn’t load the hosts: ' + err.message));
  });
  fill();
  return wrap;
}

function sharingField(anyoneWithLink) {
  let open = anyoneWithLink;
  const wrap = el('div', 'field');
  const choices = el('div', 'sharing-choices');
  const choice = (label, note, value) => {
    const b = el('button', 'sharing-choice' + (open === value ? ' is-on' : ''));
    b.type = 'button';
    b.append(el('span', 'sharing-choice-title', label), el('span', 'sharing-choice-note', note));
    b.addEventListener('click', () => {
      open = value;
      for (const c of choices.children) {
        c.classList.toggle('is-on', c === b);
      }
    });
    return b;
  };
  choices.append(
    choice('Invite only', 'Only the people you invite. Nobody else but Helios When’s admins can open it, even with the link.', false),
    choice('Anyone with the link', 'The people you invite, and anyone you send the link to, who can pass it on.', true),
  );
  wrap.append(el('span', '', 'Who can see it'), choices);
  return {wrap, value: () => open};
}

function hostedByField(current) {
  const input = text(current, {placeholder: 'The host names'});
  let names = '';
  const wrap = field('Hosted by', input, 'What the card says after “Hosted by”. It starts as the hosts’ names; write anything in their place.');
  return {
    wrap,
    names: list => {
      if (!input.value || input.value === names) {
        input.value = list;
      }
      names = list;
      input.placeholder = list;
    },
    value: () => {
      const v = input.value.trim();
      return v === names ? '' : v;
    },
    words: () => input.value.trim() || names,
  };
}

function withLine(input, line) {
  const box = el('div');
  box.append(input, line);
  return box;
}

function summaryWithAI(summary, facts) {
  return withLine(summary, writeWithAI(summary, '/api/do/describe-event', facts));
}

export function firstHex(value) {
  const m = String(value).match(/#[0-9a-fA-F]{6}/);
  return m ? m[0].toLowerCase() : '#ffffff';
}

function colorField(label, path, changes, template, repaint) {
  const [section, key] = path.split('.');
  const input = el('input', 'color-swatch');
  input.type = 'color';
  const reset = button('Use the design’s', '', 'link-button', () => {
    delete changes[section][key];
    sync();
    repaint();
  });
  const sync = () => {
    const own = changes[section][key];
    input.value = own || firstHex(template()[section][key]);
    reset.hidden = !own;
  };
  input.addEventListener('input', () => {
    changes[section][key] = input.value;
    reset.hidden = false;
    repaint();
  });
  const row = el('div', 'color-row');
  row.append(input, reset);
  const wrap = field(label, row);
  return {wrap, sync};
}

function fontField(label, path, changes, repaint) {
  const [section, key] = path.split('.');
  const select = el('select');
  select.append(new Option('The design’s own', ''));
  for (const f of fontChoices()) {
    const option = new Option(f.name, f.stack);
    option.style.fontFamily = f.stack;
    select.append(option);
  }
  select.value = changes[section][key] || '';
  select.addEventListener('change', () => {
    if (select.value) {
      changes[section][key] = select.value;
    } else {
      delete changes[section][key];
    }
    repaint();
  });
  return field(label, select);
}

export function pictureInput(label, current, {upload, now, clear, changed}) {
  const wrap = el('div', 'field picture-field');
  const status = el('span', 'save-status');
  let url = current;
  const send = async picked => {
    if (!picked) {
      return;
    }
    await report(async () => {
      say(status, 'Uploading…');
      await upload(picked);
    }, status);
    url = await now();
    paint();
    changed(url);
  };
  fileDrop(wrap, send);
  const paint = () => {
    const row = el('div', 'picture-row');
    if (url) {
      const img = el('img', 'picture-thumb');
      img.src = url;
      img.alt = '';
      row.append(img, button('Remove', 'trash', 'link-button', async () => {
        say(status, 'Removing…');
        await clear();
        url = '';
        paint();
        changed(url);
      }, status));
    }
    const file = el('input');
    file.type = 'file';
    file.accept = 'image/*';
    file.hidden = true;
    file.addEventListener('change', () => send(file.files[0]));
    row.append(file, button(url ? 'Change picture' : 'Upload a picture', 'upload', 'button button-secondary', () => file.click()), el('span', 'picture-drop-hint', 'or drag one here'));
    wrap.replaceChildren(el('span', '', label), row, el('small', '', 'A photo or drawing. An animated GIF keeps moving.'), status);
  };
  paint();
  return wrap;
}

function pictureField(label, inv, part, pictures, repaint) {
  if (!inv) {
    const wrap = el('div', 'field picture-field');
    wrap.append(el('span', '', label), el('small', '', 'Create the invitation first, then add pictures here.'));
    return {wrap};
  }
  const wrap = pictureInput(label, pictures[part], {
    upload: file => setDesignPicture(inv, part, file), now: () => designPictureNow(inv, part), clear: () => clearDesignPicture(inv, part),
    changed: url => {
      pictures[part] = url;
      repaint();
    },
  });
  return {wrap};
}

function customizePage(inv, changes, pictures, template, lookNow, sample, repaintAll) {
  const preview = el('div', 'customize-preview');
  const repaint = () => {
    preview.replaceChildren(scaledCard({...sample(), look: lookNow()}));
    words.hidden = !pictures.card;
    repaintAll();
  };
  const words = el('label', 'check-row');
  const wordsBox = el('input');
  wordsBox.type = 'checkbox';
  wordsBox.checked = changes.card.words === false;
  wordsBox.addEventListener('change', () => {
    if (wordsBox.checked) {
      changes.card.words = false;
    } else {
      delete changes.card.words;
    }
    repaint();
  });
  words.append(wordsBox, el('span', '', 'My picture already has the words on it'));
  const colors = [
    colorField('Card', 'card.background', changes, template, repaint),
    colorField('Writing', 'card.ink', changes, template, repaint),
    colorField('Accent', 'card.accent', changes, template, repaint),
    colorField('Page behind the card', 'page.backdrop', changes, template, repaint),
  ];
  const card = pictureField('Card picture', inv, 'card', pictures, repaint);
  const backdrop = pictureField('Page background picture', inv, 'backdrop', pictures, repaint);
  const colorGrid = el('div', 'color-grid');
  colorGrid.append(...colors.slice(0, 3).map(c => c.wrap));
  const fonts = el('div', 'color-grid');
  fonts.append(fontField('Title font', 'fonts.display', changes, repaint), fontField('Text font', 'fonts.body', changes, repaint));
  return {
    preview,
    tabs: [
      {label: 'Card', fields: [card.wrap, words]},
      {label: 'Background', fields: [backdrop.wrap, colors[3].wrap]},
      {label: 'Colors', fields: [colorGrid]},
      {label: 'Fonts', fields: [fonts]},
    ],
    show: () => {
      for (const c of colors) {
        c.sync();
      }
      repaint();
    },
  };
}

function sealSwatch(t, name) {
  return wrapped(el('span', 'seal-swatch', sealMark({theme: t.id}, name)), {theme: t.id});
}

function linerSwatch(t) {
  return wrapped(el('span', 'liner-swatch'), {theme: t.id});
}

function cancelWithNotice(inv, sent) {
  const e = asEvent(inv);
  const subject = text(`${inv.name} is cancelled`, {required: true});
  const message = textarea(`We’re sorry: ${inv.name} on ${dayWords(inv)} is cancelled.`, 6);
  openModal('Cancel and notify guests', [
    el('p', 'theme-hint', `${sent} ${sent === 1 ? 'person' : 'people'} on the guest list ${sent === 1 ? 'has' : 'have'} been sent the invitation. This email goes to everyone who was sent it, even if they’ve since been taken off the list. It can take the event off their calendars, but some guests, such as a child whose parent said Yes for them, will have to remove it themselves. Its page stays, saying it was cancelled.`),
    field('Subject', subject, '', true),
    field('Message', withLine(message, writeGuestWords(message, inv.id, 'mail', () => 'A cancellation: ' + subject.value.trim())), 'The email’s words under the heading saying it’s cancelled.', true),
  ], {
    saveLabel: 'Cancel and send',
    submit: async () => {
      if (!message.value.trim()) {
        throw new Error('Write a message to go in the email.');
      }
      await cancelEvent(e, true, message.value.trim(), subject.value.trim());
      return '';
    },
    afterSave: () => {
      closeLayers();
      location.reload();
    },
  });
}

async function cancelQuietly(inv) {
  if (!confirm(`Cancel ${inv.name} without telling anyone? Its page stays, saying it was cancelled. The calendar invite guests were sent stays on their own calendars.`)) {
    return;
  }
  await cancelEvent(asEvent(inv), false);
  closeLayers();
  location.reload();
}

function endControls(inv) {
  const wrap = el('div', 'editor-end');
  const e = asEvent(inv);
  if (inv.status === 'cancelled') {
    wrap.append(button('Delete invitation', 'trash', 'link-button danger', () => deleteInvitation(e)));
    return wrap;
  }
  fetchGuestList(e).then(view => {
    if (!view.sent) {
      wrap.append(button('Delete invitation', 'trash', 'link-button danger', () => deleteInvitation(e)));
      return;
    }
    const sent = view.list.filter(r => r.invited && r.sent && r.email).length;
    wrap.append(menuButton('Cancel invitation', 'close', [
      {icon: 'mail', words: 'Cancel and notify guests…', run: () => cancelWithNotice(inv, sent)},
      {icon: 'close', words: 'Cancel without notifying', run: () => cancelQuietly(inv)},
    ]));
  }).catch(err => toast(err.message));
  return wrap;
}

let openSeq = 0;
let catalogLoad = null;

function loadCatalog() {
  if (!catalogLoad) {
    // This page's catalog. A theme deleted in another session stays until reload.
    catalogLoad = loadThemes(state.model.usable).finally(() => {
      catalogLoad = null;
    });
  }
  return catalogLoad;
}

export function discardEditorOpen() {
  openSeq++;
}

export async function openEditor(inv) {
  const seq = ++openSeq;
  try {
    await loadCatalog();
  } catch (err) {
    if (seq === openSeq) {
      toast(err.message);
    }
    return;
  }
  if (seq !== openSeq) {
    return;
  }
  if (!inv && !defaultTheme()) {
    toast('Gather has no themes yet, so there is nothing to draw an invitation in. A Gather admin needs to add one.');
    return;
  }
  const look = inv ? inv.look : {theme: '', envelope: '', seal: '', liner: '', design: {}};
  const chosen = {theme: look.theme || defaultTheme(), envelope: look.envelope, seal: look.seal, liner: look.liner};
  const changes = {card: {}, page: {}, fonts: {}, text: {}};
  for (const section of Object.keys(changes)) {
    Object.assign(changes[section], look.design?.[section] || {});
  }
  const pictures = {card: inv ? look.cardPicture : '', backdrop: inv ? look.backdrop : ''};
  const kicker = text(changes.text.kicker?.words || '', {maxLength: 100, placeholder: kickerWords({theme: chosen.theme})});
  kicker.addEventListener('input', () => {
    if (kicker.value.trim()) {
      changes.text.kicker = {words: kicker.value.trim()};
      return;
    }
    delete changes.text.kicker;
  });
  const name = text(inv ? inv.name : '', {required: true, placeholder: 'Maya’s 8th Birthday'});
  const subtitle = text(inv ? inv.subtitle : '', {placeholder: 'An afternoon of bouncing and cake'});
  const title = () => name.value.trim() || 'Your invitation';
  const designOf = () => Object.fromEntries(Object.entries(changes).filter(([, v]) => Object.keys(v).length));
  const lookNow = () => ({...chosen, design: designOf(), cardPicture: pictures.card, backdrop: pictures.backdrop});
  const template = () => lookTheme({theme: chosen.theme});
  const hostedBy = hostedByField(inv ? inv.hostedBy : '');
  const sharing = sharingField(Boolean(inv && inv.anyoneWithLink));
  const replyStyle = select([{label: 'Named guests', value: ''}, {label: 'Party size', value: 'party'}], inv?.partyRSVP ? 'party' : '');
  const replyField = field('RSVP style', replyStyle, 'Party size lets each guest sign in and RSVP with one headcount. Choose Anyone with the link under Who can see it.');
  const sample = () => ({start: inv ? inv.start : '2026-12-12 14:00', end: inv ? inv.end : '', hours: inv ? hourWords(inv) : '2:00 – 4:00 PM', location: '', description: '', hosts: [], hostedBy: ''});
  const fallback = {
    envelope: () => chosen.theme,
    seal: () => chosen.envelope || chosen.theme,
    liner: () => chosen.envelope || chosen.theme,
  };
  let envelopeStage = null;
  const pickers = {};
  const marks = () => {
    pickers.theme.set(chosen.theme);
    own.classList.toggle('is-on', isPlain(chosen.theme));
    for (const part of ['envelope', 'seal', 'liner']) {
      pickers[part].set(chosen[part] || fallback[part]());
    }
  };
  const repaintEnvelope = () => {
    const stage = sealedEnvelope(lookNow(), title(), 'How your guests will see it', () => {});
    stage.inert = true;
    envelopeStage.replaceChildren(stage);
  };
  const pickPart = part => key => {
    chosen[part] = key === fallback[part]() ? '' : key;
    marks();
    repaintEnvelope();
  };
  let themeChosen = Boolean(inv && look.theme);
  let switching = false;
  const own = el('button', 'theme-tile build-own');
  own.type = 'button';
  const ownArt = el('div', 'build-own-art');
  ownArt.append(svg('upload'), el('span', '', 'Your picture'));
  own.append(ownArt, el('span', 'theme-name', 'Create Your Own'), el('span', 'theme-blurb', 'Upload your own card and background, then pick colors and fonts'));
  const upload = el('button', 'theme-tile build-own');
  upload.type = 'button';
  const uploadArt = el('div', 'build-own-art');
  uploadArt.append(svg('doc'), el('span', '', 'A theme file'));
  upload.append(uploadArt, el('span', 'theme-name', 'Upload a theme'), el('span', 'theme-blurb', 'A whole design, made by hand or by ChatGPT with our theme kit.'));
  const pick = id => {
    chosen.theme = id;
    themeChosen = true;
    marks();
    paintTheme();
  };
  pickers.theme = picker('Theme', t => cardOnBackdrop({...sample(), look: {theme: t.id}, name: title()}), pick, true, plainTheme() ? [own, upload] : [upload], async id => {
    const touched = ['theme', 'envelope', 'seal', 'liner'].filter(part => chosen[part] === id);
    const saved = inv && touched.length ? rowsOf((await queries({g: `(from GROUP (where (= id "${inv.id}")) (columns theme envelope seal liner))`})).g, 'GROUP')[0] : null;
    if (saved) {
      await loadThemes(touched.map(part => saved[part]).filter(Boolean));
    }
    for (const part of touched) {
      chosen[part] = saved ? saved[part] || '' : part === 'theme' ? defaultTheme() : '';
    }
    if (touched.includes('theme') && !saved) {
      switching = false;
      themeArea.querySelector('.theme-back')?.remove();
    }
    for (const p of Object.values(pickers)) {
      p.refresh();
    }
    marks();
  }, t => themeSpec(t, {...sample(), name: title()}, pick));
  own.addEventListener('click', () => pick(plainTheme().id));
  upload.addEventListener('click', () => themeUpload(uploadTheme, id => {
    for (const p of Object.values(pickers)) {
      p.refresh();
    }
    pick(id);
  }));
  pickers.envelope = picker('Envelope', t => miniEnvelope({theme: t.id}, title()), pickPart('envelope'));
  pickers.seal = picker('Seal', t => sealSwatch(t, title()), pickPart('seal'), false);
  pickers.liner = picker('Liner', t => linerSwatch(t), pickPart('liner'), false);
  envelopeStage = el('div', 'editor-envelope');
  const customize = customizePage(inv, changes, pictures, template, lookNow, () => ({...sample(), name: title()}), () => {});
  const starts = whenPickers('Starts', inv ? inv.start : '', null, 'Clear');
  const ends = whenPickers('Ends', inv ? inv.end : '', null, 'Clear');
  const place = text(inv ? inv.place : '', {placeholder: heliosPlace});
  const location = textarea(inv ? inv.location : '', 2);
  location.placeholder = heliosAddressLines;
  const summary = textarea(inv ? inv.description : '', 4);
  summary.placeholder = 'A few words to your guests';
  const showEnds = Boolean(inv && inv.end && inv.end.slice(0, 10) !== inv.start.slice(0, 10));
  ends.wrap.hidden = !showEnds;
  const until = el('input');
  until.type = 'time';
  until.value = inv && !showEnds && inv.end.length > 10 && inv.end !== inv.start ? inv.end.slice(11, 16) : '';
  const untilWrap = el('div', 'field-when-block field-when-until');
  const untilHead = el('div', 'field-when-head');
  untilHead.append(el('span', 'field-when-label', 'Ends at'));
  untilWrap.append(untilHead, until);
  untilWrap.hidden = showEnds;
  const more = button('Ends on a different day', 'plus', 'link-button field-when-more', () => {
    ends.wrap.hidden = false;
    untilWrap.hidden = true;
    more.hidden = true;
    ends.focus();
  });
  more.hidden = showEnds;
  const body = () => {
    const start = starts.value();
    const end = !ends.wrap.hidden ? ends.value() : until.value && start ? `${start.slice(0, 10)} ${until.value}` : '';
    if (end && start && end < start) {
      throw new Error('The end is before the start.');
    }
    if (replyStyle.value === 'party' && !sharing.value()) {
      pages.show(1);
      throw new Error('Party-size RSVP needs Anyone with the link.');
    }
    return {
      partyRSVP: replyStyle.value === 'party', name: name.value.trim(), subtitle: subtitle.value.trim(), start, end, place: place.value.trim(), location: location.value.trim(), description: summary.value.trim(),
      theme: chosen.theme, envelope: chosen.envelope, seal: chosen.seal, liner: chosen.liner, design: designOf(), hostedBy: hostedBy.value(), anyoneWithLink: sharing.value(),
    };
  };
  let changed = [];
  const when = el('div', 'field-when');
  when.append(starts.wrap, untilWrap, ends.wrap, more);
  const themeArea = el('div', 'theme-area');
  const subs = customize.tabs.map(tab => {
    const slot = el('div', 'customize-slot');
    const grid = el('div', 'customize');
    const fields = el('div', 'editor-pages-body');
    fields.append(...tab.fields);
    grid.append(fields, slot);
    return {label: tab.label, sub: true, fields: [grid], onShow: () => {
      slot.append(customize.preview);
      customize.show();
    }};
  });
  subs.push({label: 'Envelope', sub: true, fields: [envelopeStage, pickers.envelope.wrap, pickers.seal.wrap, pickers.liner.wrap], onShow: repaintEnvelope});
  let pages = null;
  let subsOpen = true;
  const revealSubs = () => {
    subs.forEach((_, j) => pages.reveal(3 + j, themeChosen && subsOpen));
  };
  function paintTheme() {
    kicker.placeholder = kickerWords({theme: chosen.theme});
    revealSubs();
    if (!themeChosen) {
      themeArea.replaceChildren(pickers.theme.wrap);
      if (switching) {
        themeArea.prepend(button('Back', 'chevron-left', 'link-button theme-back', () => {
          switching = false;
          themeChosen = true;
          paintTheme();
        }));
      }
      return;
    }
    switching = false;
    const t = themes().find(x => x.id === chosen.theme);
    const head = el('div', 'theme-head');
    const words = el('div', 'theme-head-words');
    const switchTheme = button('', 'repeat', 'theme-head-switch', () => {
      themeChosen = false;
      switching = true;
      paintTheme();
    });
    switchTheme.setAttribute('aria-label', 'Switch theme');
    switchTheme.title = 'Switch theme';
    const named = el('span', 'theme-head-named');
    named.append(el('span', 'theme-head-name', isPlain(chosen.theme) ? 'Your own' : t.name), switchTheme);
    words.append(el('span', 'theme-head-label', 'Theme'), named);
    const tools = el('div', 'theme-head-tools');
    const customizeTheme = button('Customize theme', 'gear', 'button button-secondary', () => openThemeEditor(chosen.theme, {
      from: 'invitation',
      event: inv ? inv.id : '',
      sample: {...sample(), name: title(), place: place.value.trim(), location: location.value.trim(), description: summary.value.trim(), hosts: [hostedBy.words()].filter(Boolean)},
      onSaved: (id, copied) => {
        if (copied) {
          for (const part of ['envelope', 'seal', 'liner']) {
            if (chosen[part] === chosen.theme) {
              chosen[part] = id;
            }
          }
          chosen.theme = id;
        }
        for (const p of Object.values(pickers)) {
          p.refresh();
        }
        marks();
        paintTheme();
      },
    }));
    tools.append(customizeTheme);
    head.append(words, tools);
    const preview = themeScene({...sample(), look: lookNow(), name: title()});
    themeArea.replaceChildren(head, el('p', 'theme-hint', 'Change this invitation’s card, background, colors, fonts and envelope from the pages under Theme, or Customize theme to change any setting of the theme itself. To use a theme file, Switch theme and pick Upload a theme.'), preview);
  }
  pages = sidePages([
    {label: 'Details', icon: 'list', fields: [field('Above the title', kicker, 'The small line over the title on the card. Leave it blank for the theme’s own.'), field('Title', name, '', true), field('Subtitle', subtitle, 'A line under the title on the card. Leave it blank for none.'), when, field('Place', place, 'The name of the place, if it has one.'), field('Address', location, 'Where guests go. Maps and calendars use it.'), field('Summary', summaryWithAI(summary, () => {
      const when = {start: starts.value(), end: !ends.wrap.hidden ? ends.value() : until.value && starts.value() ? `${starts.value().slice(0, 10)} ${until.value}` : ''};
      return {
        title: name.value.trim(), subtitle: subtitle.value.trim(), when: when.start ? [dayWords(when), hourWords(when)].filter(Boolean).join(', ') : '',
        where: whereWords({place: place.value.trim(), location: location.value.trim()}), hosts: hostedBy.words(), kicker: kickerWords(lookNow()),
      };
    }))]},
    {label: 'Essentials', icon: 'groups', fields: [hostsField(inv, hostedBy), hostedBy.wrap, sharing.wrap, replyField]},
    {label: 'Theme', icon: 'doc', fields: [themeArea], onShow: paintTheme, onToggle: () => {
      subsOpen = !subsOpen;
      revealSubs();
      return subsOpen;
    }},
    ...subs,
  ]);
  revealSubs();
  marks();
  if (inv && inv.host) {
    pages.wrap.querySelector('.editor-pages-nav').append(endControls(inv));
  }
  openModal(inv ? 'Edit invitation' : 'New invitation', [pages.wrap], {
    wide: true,
    saveLabel: inv ? 'Save' : 'Create invitation',
    submit: async () => {
      const b = body();
      if (!inv) {
        return createInvite(b);
      }
      changed = [['title', b.name !== inv.name], ['start', b.start !== inv.start], ['end', (b.end || b.start) !== inv.end], ['location', b.location !== inv.location || b.place !== inv.place]].filter(([, c]) => c).map(([k]) => k);
      await editInvite(inv, b);
      return '';
    },
    afterSave: id => {
      if (!inv && id) {
        navigate(`/g/${id}${replyStyle.value === 'party' ? '/manage' : ''}`);
        return;
      }
      if (inv && changed.length) {
        offerUpdate(asEvent(inv), changed);
      }
    },
  });
}
