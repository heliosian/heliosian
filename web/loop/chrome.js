import {state, me} from './state.js';
import {el, svg, link} from '/elements.js';
import {initShell, appSymbol} from '/shell.js';
import {fillNav as drawRail} from '/rail.js';

const items = [
  {href: '/', icon: 'app', label: 'My Email Lists'},
];

function tabLink(item) {
  const a = link(item.href, location.pathname === item.href ? 'is-active' : '');
  a.append(item.icon === 'app' ? appSymbol() : svg(item.icon), el('span', '', item.label));
  return a;
}

function fillNav(nav) {
  drawRail(nav, {
    lists: state.model ? state.model.nav : {tags: [], lists: []},
    newList: true,
    redraw: fillNav,
  });
}

function fillTabbar(bar) {
  for (const item of items) {
    bar.append(tabLink(item));
  }
}

function searchHere(query) {
  return state.model.groups.filter(g => `${g.title} ${g.address || ''} ${g.description || ''}`.toLowerCase().includes(query)).map(g => ({id: g.id, title: g.title, line: g.address, href: g.path}));
}

export function initChrome() {
  initShell({
    name: 'Helios Loop',
    me,
    fillNav,
    fillTabbar,
    search: {placeholder: 'Search email lists and everything else…', here: searchHere},
  });
}
