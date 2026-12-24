import {el, link, imageThumb} from '/elements.js';
import {searchInput} from '/shell.js';
import {parseWhen} from '/datecard.js';

const dayFormat = new Intl.DateTimeFormat('en-US', {month: 'short', day: 'numeric'});

export function resultDay(start) {
  const when = parseWhen(start);
  return when ? dayFormat.format(when.date) : 'All Year';
}

function menu() {
  return document.querySelector('#search-results');
}

function rows() {
  return [...menu().querySelectorAll('.search-row')];
}

export function closeResults() {
  const node = menu();
  node.hidden = true;
  node.replaceChildren();
}

export function resultRow(href, className, ...cells) {
  const row = link(href, 'search-row' + className);
  row.append(...cells);
  row.addEventListener('mousedown', e => e.preventDefault());
  row.addEventListener('click', closeResults);
  row.addEventListener('mouseenter', () => setActive(row));
  return row;
}

export function resultBody(title, line) {
  const body = el('span', 'search-row-body');
  body.append(el('span', 'search-row-title', title));
  if (line) {
    body.append(el('span', 'search-row-line', line));
  }
  return body;
}

export function openResults(found) {
  const node = menu();
  node.replaceChildren(...(found.length ? found : [el('div', 'search-empty', 'Nothing matches.')]));
  node.hidden = false;
}

function itemRow(item, className) {
  return resultRow(item.href, className, imageThumb(item.image, item.imageTitle || item.title, 'search-row-pic'), el('span', 'search-row-day', item.day), resultBody(item.title, item.line));
}

export function showResults(current, earlierLabel, earlier) {
  const found = current.map(item => itemRow(item, ''));
  if (earlier.length) {
    const divider = el('div', 'search-divider');
    divider.append(el('span', '', earlierLabel));
    found.push(divider, ...earlier.map(item => itemRow(item, ' is-earlier')));
  }
  openResults(found);
}

function setActive(row) {
  for (const other of rows()) {
    other.classList.toggle('is-active', other === row);
  }
  row.scrollIntoView({block: 'nearest'});
}

function onKey(e) {
  if (menu().hidden) {
    return;
  }
  const all = rows();
  const active = all.findIndex(row => row.classList.contains('is-active'));
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    if (!all.length) {
      return;
    }
    const step = e.key === 'ArrowDown' ? 1 : -1;
    setActive(all[(active + step + all.length) % all.length]);
  } else if (e.key === 'Enter') {
    if (active >= 0) {
      e.preventDefault();
      all[active].click();
    }
  } else if (e.key === 'Escape') {
    e.preventDefault();
    closeResults();
    searchInput().blur();
  }
}

export function initResults() {
  searchInput().addEventListener('keydown', onKey);
  searchInput().addEventListener('blur', closeResults);
}
