import {state, years, yearKey, keeps, dateOf, onVidigami, onGoogle, opensOn, coverUrl, photosOf} from './state.js';
import {el, svg, button} from '/elements.js';
import {setTitle} from '/shell.js';
import {setSearch} from '/sitesearch.js';
import {tabStrip, tabParam} from '/tabs.js';
import {navigate} from '/router.js';
import {coverImage, coversAtOnce, showCovers} from './covers.js';
import {pixelsOf} from './sharp.js';
import {editAlbum} from './edit.js';
import {classOf} from './classes.js';
import {openFilter} from './filter.js';
import {modeSwitch} from './modes.js';

export function sourceLabel(icon, name) {
  const label = el('span', 'album-source');
  label.append(icon, name);
  return label;
}

const meant = 100;
const slots = new WeakMap();

function slotOf(a) {
  if (!slots.has(a)) {
    slots.set(a, tile(a));
  }
  return slots.get(a);
}

function readAhead(node, a) {
  const read = () => photosOf(a).catch(() => {});
  let hovering = 0;
  node.addEventListener('pointerenter', e => {
    if (e.pointerType === 'mouse') {
      hovering = setTimeout(read, meant);
    }
  });
  node.addEventListener('pointerleave', () => clearTimeout(hovering));
  node.addEventListener('pointerdown', read);
}

function tile(a) {
  const node = el('a', 'album-tile');
  if (a.fromVidigami) {
    node.href = a.path;
    node.dataset.link = '';
    node.title = a.name;
    readAhead(node, a);
  } else {
    node.href = a.url;
    node.target = '_blank';
    node.rel = 'noopener';
    node.title = `${a.name} - opens on ${opensOn(a)}`;
  }
  const cover = el('span', 'album-cover');
  cover.append(svg('image'));
  if (coverUrl(a, 0)) {
    cover.append(coverImage(box => coverUrl(a, pixelsOf(box))));
  }
  const line = el('span', 'album-line');
  line.append(el('span', '', dateOf(a)));
  if (onVidigami(a)) {
    line.append(sourceLabel(svg('sync'), 'Vidigami'));
  }
  if (onGoogle(a.url)) {
    const logo = el('img');
    logo.src = '/google.svg';
    logo.alt = '';
    line.append(sourceLabel(logo, 'Google'));
  }
  node.append(cover, el('span', 'album-name', a.name), line);
  const slot = el('div', 'album-slot');
  slot.append(node);
  if (keeps(a)) {
    const edit = button('', 'edit', 'album-edit', () => editAlbum(a));
    edit.setAttribute('aria-label', `Edit ${a.name}`);
    slot.append(edit);
  }
  return slot;
}

function section(title, list) {
  const wrap = el('section', 'album-section');
  const grid = el('div', 'album-grid');
  grid.append(...list.map(slotOf));
  wrap.append(...(title ? [el('h2', '', title)] : []), grid);
  return wrap;
}

function inOrder(a, b) {
  return b.year.localeCompare(a.year) || b.start.localeCompare(a.start) || a.name.localeCompare(b.name, 'en', {numeric: true});
}

function albumsHref({category, year, group}) {
  const chosen = new URLSearchParams({...(category ? {tab: category.key} : {}), ...(year ? {year: yearKey(year)} : {}), ...(group ? {class: group.key} : {})}).toString();
  return chosen ? '/explore?' + chosen : '/explore';
}

function matching({category, year, group}) {
  return state.albums.filter(a => (!category || a.category === category.id) && (!year || a.year === year) && (!group || a.classes.includes(group.key)));
}

function filterBar(chosen) {
  const {category, year, group} = chosen;
  const bar = el('div', 'album-bar');
  const items = [{key: '', label: 'All'}, ...state.categories.map(c => ({key: c.key, label: c.name}))];
  const strip = tabStrip(items, category ? category.key : '', items.length, key => navigate(albumsHref({...chosen, category: state.categories.find(c => c.key === key)})));
  const pick = button('Filter', 'filter', 'album-filter', () => openFilter({
    year,
    group,
    count: picked => matching({category, ...picked}).length,
    onPick: picked => navigate(albumsHref({category, ...picked})),
  }));
  pick.classList.toggle('is-set', Boolean(year || group));
  pick.setAttribute('aria-haspopup', 'dialog');
  bar.append(strip, pick);
  requestAnimationFrame(() => strip.querySelector('.active').scrollIntoView({block: 'nearest', inline: 'center'}));
  return bar;
}

function chosenChips(chosen) {
  const row = el('div', 'album-chips');
  const chip = (label, without) => {
    const node = button(label, 'close', 'album-chip', () => navigate(albumsHref({...chosen, ...without})));
    node.setAttribute('aria-label', `Remove ${label}`);
    return node;
  };
  row.append(
    ...(chosen.year ? [chip(chosen.year, {year: ''})] : []),
    ...(chosen.group ? [chip(chosen.group.name, {group: null})] : []),
  );
  return row;
}

export function albumsPage() {
  const category = state.categories.find(c => c.key === tabParam(''));
  const query = new URLSearchParams(location.search);
  const year = years().find(y => yearKey(y) === query.get('year')) || '';
  const group = classOf(query.get('class'));
  const chosen = {category, year, group};
  const title = [category && category.name, year, group && group.name].filter(Boolean).join(', ') || 'All albums';
  setTitle(title);
  coversAtOnce();
  const page = el('div', 'list-page');
  const bar = filterBar(chosen);
  const chips = chosenChips(chosen);
  if (state.categories.length) {
    bar.append(button('Add album', 'plus', 'button button-small album-add', () => editAlbum(null, category ? category.id : '', year)));
  }
  const list = matching(chosen);
  const body = el('div', 'album-body');
  const draw = words => {
    const wanted = words.split(/\s+/).filter(Boolean);
    const found = (wanted.length ? state.albums : list).filter(a => {
      const said = `${a.name} ${a.year} ${dateOf(a)}`.toLowerCase();
      return wanted.every(w => said.includes(w));
    });
    bar.classList.toggle('is-searching', wanted.length > 0);
    chips.hidden = wanted.length > 0 || !(year || group);
    if (!found.length) {
      const none = wanted.length ? 'No albums match that search.' : year || group ? 'No albums match this filter.' : 'No albums here yet.';
      body.replaceChildren(el('p', 'album-none', none));
      return;
    }
    body.replaceChildren(...[...Map.groupBy(found.toSorted(inOrder), a => a.year)].map(([at, albums]) => section(at === year && !wanted.length ? '' : at, albums)));
    showCovers();
  };
  page.append(el('h1', '', title), modeSwitch('explore'), bar, chips, body);
  draw('');
  setSearch('Search albums and everything else…', draw);
  return page;
}
