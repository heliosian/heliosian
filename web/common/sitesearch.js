import {api, visitor} from '/api.js';
import {queries, rowsOf} from '/rail.js';
import {el, link, svg, imageThumb} from '/elements.js';
import {appOrigin, currentApp} from '/origins.js';
import {parseWhen} from '/datecard.js';
import {noteError} from '/feedback.js';
import {sites, siteMark, closeBarMenus} from '/sitebar.js';
import {loadWho, readWho, withWhoLines} from '/whosearch.js';

const fullPause = 200;
const hereRows = 6;
const otherRows = 4;
const quickLimits = {GROUP: 20, PERSON: 10, DOCUMENT: 5};
const fullLimits = {GROUP: 60, PERSON: 20, DOCUMENT: 15};
const documents = 'documents';

const dayFormat = new Intl.DateTimeFormat('en-US', {month: 'short', day: 'numeric'});

let here = null;
let name = '';
let placeholder = '';
let pageFilter = null;
let foundHere = new Set();
let keeping = false;
let path = '';
let run = 0;
let shownRun = 0;
let pause = 0;
let layers = {};
let expanded = new Set();
const details = new Map();

const panel = el('div', 'search-panel');
panel.hidden = true;
const box = el('label', 'search-box');
const input = el('input');
input.type = 'search';
input.id = 'search-input';
input.autocomplete = 'off';
input.spellcheck = false;
input.setAttribute('aria-label', 'Search');
box.append(svg('search'), input);
const results = el('div', 'search-results');
panel.append(box, results);
const button = el('button', 'topbar-search');
button.type = 'button';
button.setAttribute('aria-label', 'Search');
button.setAttribute('aria-expanded', 'false');
button.append(svg('search'));
const words = el('button', 'search-words');
words.type = 'button';
words.title = 'Clear the search';
words.hidden = true;

export function resultDay(start) {
  const when = parseWhen(start);
  return when ? dayFormat.format(when.date) : 'All Year';
}

function typed() {
  return input.value.trim();
}

function rows() {
  return [...results.querySelectorAll('.search-row')];
}

function setActive(row) {
  for (const other of rows()) {
    other.classList.toggle('is-active', other === row);
  }
}

function appAt(href) {
  const label = new URL(href, location.href).host;
  const app = ['home', ...sites().map(s => s.key)].find(key => new URL(appOrigin(key)).host === label);
  return app || documents;
}

function localHref(href) {
  const url = new URL(href, location.href);
  return url.origin === location.origin ? url.pathname + url.search + url.hash : href;
}

function serverHits(answer) {
  const people = answer.PERSON.map(r => ({...r, app: 'who', person: true}));
  const groups = answer.GROUP.filter(r => r.href).map(r => ({...r, app: appAt(r.href), group: true}));
  const refs = answer.DOCUMENT.map(r => r.refs[0]).filter(ref => ref.href).map(ref => ({id: ref.terminal, name: ref.name, href: ref.href, summary: ref.summary, app: appAt(ref.href)}));
  return [...people, ...groups, ...refs].map(r => ({...r, title: r.name, line: r.summary}));
}

async function readDetails(hits) {
  const fresh = hits.filter(h => (h.person || h.group) && !details.has(h.id));
  if (!fresh.length) {
    return;
  }
  const ids = list => list.map(h => JSON.stringify(h.id)).join(' ');
  const people = fresh.filter(h => h.person);
  const groups = fresh.filter(h => h.group);
  const photos = where => `(from PHOTO (where ready ${where}) (order order asc) (columns person group))`;
  const a = await queries({
    ...(people.length && {faces: photos(`(in person ${ids(people)})`)}),
    ...(groups.length && {
      photos: photos(`(in group ${ids(groups)})`),
      starts: `(from GROUP (where (in id ${ids(groups)}) (not (blank start))) (columns start))`,
    }),
  });
  for (const h of fresh) {
    details.set(h.id, {image: '', day: ''});
  }
  for (const photo of [a.faces, a.photos].filter(Boolean).flatMap(x => rowsOf(x, 'PHOTO')).reverse()) {
    details.get(photo.person || photo.group).image = `/api/blob/${photo.id}/thumbnail`;
  }
  for (const g of a.starts ? rowsOf(a.starts, 'GROUP') : []) {
    details.get(g.id).day = resultDay(g.start);
  }
}

async function readLinks(query) {
  const text = JSON.stringify(query);
  const a = await queries({links: `(from GROUP (where (in parent (select WIDGET.group)) (not (blank url)) (in visible_to (select EFFECTIVE_MEMBER.group (= person @viewer))) (or (contains name ${text}) (contains description ${text}))) (order order asc) (limit 20) (columns name description url))`});
  const apps = sites().filter(s => `${s.name} ${s.tagline}`.toLowerCase().includes(query.toLowerCase()))
    .map(s => ({id: 'site-' + s.key, app: 'home', title: s.name, line: s.tagline, href: appOrigin(s.key), image: siteMark(s.key)}));
  return [...apps, ...rowsOf(a.links, 'GROUP').map(l => ({id: l.id, app: 'home', title: l.name, line: l.description, href: l.url, outside: true}))];
}

function merged() {
  const seen = new Set();
  const groups = new Map();
  for (const hit of [...(layers.here || []), ...(layers.who || []), ...(layers.links || []), ...(layers.quick || []), ...(layers.full || [])]) {
    if (seen.has(hit.id)) {
      continue;
    }
    seen.add(hit.id);
    groups.set(hit.app, [...(groups.get(hit.app) || []), hit]);
  }
  const order = [currentApp(), ...sites().map(s => s.key), 'home', documents];
  return [...new Set(order)].filter(key => groups.has(key)).map(key => [key, groups.get(key)]);
}

function heading(key) {
  const head = el('div', 'search-group');
  const site = sites().find(s => s.key === key);
  if (key === documents) {
    head.append(svg('doc'), el('span', '', 'Email & documents'));
    return head;
  }
  const mark = el('img');
  mark.src = siteMark(key);
  mark.alt = '';
  head.append(mark, el('span', '', key === 'home' ? 'Sites & links' : site ? site.name : name));
  return head;
}

function resultRow(hit) {
  const more = details.get(hit.id) || {};
  const row = link(localHref(hit.href), 'search-row' + (hit.muted ? ' is-muted' : ''));
  if (hit.outside) {
    row.target = '_blank';
    row.rel = 'noopener';
  }
  const picture = hit.image || more.image;
  if (hit.app === documents) {
    const mark = el('span', 'search-row-mark');
    mark.append(svg('doc'));
    row.append(mark);
  } else {
    row.append(imageThumb(picture, hit.title, 'search-row-pic'));
  }
  const body = el('span', 'search-row-body');
  body.append(el('span', 'search-row-title', hit.title));
  if (hit.line) {
    body.append(el('span', 'search-row-line', hit.line));
  }
  row.append(body);
  const day = hit.day || more.day;
  if (day) {
    row.append(el('span', 'search-row-day', day));
  }
  row.addEventListener('mousemove', () => setActive(row));
  row.addEventListener('click', e => {
    if (!e.metaKey && !e.ctrlKey && !hit.outside) {
      closeSearch();
    }
  });
  return row;
}

function draw() {
  const query = typed();
  const at = rows().findIndex(row => row.classList.contains('is-active'));
  if (!query) {
    results.replaceChildren();
    return;
  }
  const groups = merged();
  const nodes = [];
  for (const [key, hits] of groups) {
    const cap = expanded.has(key) ? hits.length : key === currentApp() || key === 'who' ? hereRows : otherRows;
    nodes.push(heading(key), ...hits.slice(0, cap).map(resultRow));
    if (hits.length > cap) {
      const all = el('button', 'search-row search-more', `Show all ${hits.length}`);
      all.type = 'button';
      all.addEventListener('click', () => {
        expanded.add(key);
        draw();
      });
      nodes.push(all);
    }
  }
  const searching = !visitor && (!layers.full || layers.query !== query);
  if (!groups.length || layers.broken) {
    nodes.push(el('div', 'search-empty', layers.broken ? 'Some results couldn’t load. Try again.' : searching ? 'Searching…' : 'Nothing matches.'));
  }
  results.replaceChildren(...nodes);
  const all = rows();
  if (all.length) {
    setActive(all[Math.max(0, Math.min(at, all.length - 1))]);
  }
}

function arrive(mine, query, layer, hits) {
  if (mine < shownRun) {
    return;
  }
  if (mine > shownRun) {
    shownRun = mine;
    layers = {query};
  }
  layers[layer] = hits;
  if (layer === 'here') {
    foundHere = new Set(hits.map(h => h.id));
    refilter();
  }
  draw();
}

function ask(mine, query, layer, promise) {
  promise.then(hits => arrive(mine, query, layer, hits)).catch(err => {
    noteError(`search ${layer}: ${err.message}`);
    if (mine >= shownRun) {
      arrive(mine, query, layer, []);
      layers.broken = true;
      draw();
    }
  });
}

async function askServer(body) {
  const hits = await withWhoLines(serverHits(await api('POST', '/api/do/search', body)));
  await readDetails(hits);
  return hits;
}

function search() {
  const query = typed();
  const mine = ++run;
  clearTimeout(pause);
  expanded = new Set();
  if (!query) {
    shownRun = mine;
    layers = {};
    foundHere = new Set();
    if (pageFilter) {
      pageFilter('', foundHere);
    }
    draw();
    return;
  }
  draw();
  ask(mine, query, 'here', Promise.resolve(here ? here(query.toLowerCase()) : []).then(hits => hits.map(h => ({...h, app: currentApp()}))));
  if (visitor) {
    return;
  }
  ask(mine, query, 'who', readWho(query));
  ask(mine, query, 'links', readLinks(query));
  ask(mine, query, 'quick', askServer({words: query, limits: quickLimits, typing: true}));
  pause = setTimeout(() => ask(mine, query, 'full', askServer({words: query, limits: fullLimits})), fullPause);
}

export function openSearch() {
  closeBarMenus();
  panel.hidden = false;
  words.hidden = true;
  button.setAttribute('aria-expanded', 'true');
  input.focus();
  input.select();
  if (!visitor) {
    loadWho().catch(err => noteError(`search who: ${err.message}`));
  }
}

function closeSearch() {
  panel.hidden = true;
  button.setAttribute('aria-expanded', 'false');
  words.hidden = !pageFilter || !typed();
  words.replaceChildren(el('span', '', `“${typed()}”`), svg('close'));
}

function emptySearch() {
  input.value = '';
  search();
  closeSearch();
}

export function keepSearch() {
  keeping = true;
}

export function refilter() {
  if (!pageFilter) {
    return false;
  }
  pageFilter(typed().toLowerCase(), foundHere);
  return true;
}

// A page sets its filter while it is still being built, so words kept from before wait until it is shown.
function applyKept() {
  refilter();
  if (panel.hidden) {
    closeSearch();
  }
}

export function setSearch(words, filter) {
  pageFilter = filter;
  input.placeholder = words;
  if (typed()) {
    queueMicrotask(applyKept);
  }
}

export function clearSearch() {
  const stays = keeping || path === location.pathname;
  keeping = false;
  path = location.pathname;
  pageFilter = null;
  input.placeholder = placeholder;
  if (stays) {
    return;
  }
  input.value = '';
  search();
  closeSearch();
}

function onKey(e) {
  if (e.key === 'Escape') {
    e.preventDefault();
    e.stopPropagation();
    emptySearch();
    button.focus();
    return;
  }
  const all = rows();
  const active = all.findIndex(row => row.classList.contains('is-active'));
  if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && all.length) {
    e.preventDefault();
    const next = all[(active + (e.key === 'ArrowDown' ? 1 : -1) + all.length) % all.length];
    setActive(next);
    next.scrollIntoView({block: 'nearest'});
  } else if (e.key === 'Enter' && active >= 0) {
    e.preventDefault();
    all[active].click();
  }
}

export function initSearch(bar, config) {
  name = config.name;
  here = config.here;
  placeholder = config.placeholder;
  input.placeholder = placeholder;
  bar.append(words, button, panel);
  button.addEventListener('click', () => {
    if (panel.hidden) {
      openSearch();
    } else {
      closeSearch();
    }
  });
  words.addEventListener('click', emptySearch);
  input.addEventListener('input', search);
  panel.addEventListener('keydown', onKey);
  document.addEventListener('pointerdown', e => {
    if (!panel.hidden && !panel.contains(e.target) && !button.contains(e.target)) {
      closeSearch();
    }
  });
}
