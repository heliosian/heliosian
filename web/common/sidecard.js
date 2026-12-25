import {el, svg} from '/elements.js';

export function sideCard(className = '') {
  return el('div', 'side-card ' + className);
}

export function sideRow(icon, title, ...lines) {
  const row = el('div', 'side-row');
  const mark = el('div', 'side-icon');
  mark.append(svg(icon));
  const body = el('div', 'side-row-body');
  body.append(el('div', 'side-title', title), ...lines.filter(Boolean).map(line => typeof line === 'string' ? el('div', 'side-line', line) : line));
  row.append(mark, body);
  return row;
}
