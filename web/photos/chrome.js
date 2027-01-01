import {state, me, coverUrl, dateOf} from './state.js';
import {modes} from './modes.js';
import {el, svg, link} from '/elements.js';
import {initTopbar, syncViewportHeight} from '/shell.js';

const icons = {feed: 'image', explore: 'collage'};

function fillNav(nav) {
  for (const {key, label, path, active} of modes()) {
    const a = link(path, active ? 'is-active' : '');
    a.append(svg(icons[key]), el('span', '', label));
    nav.append(a);
  }
}

function searchHere(query) {
  return state.albums.filter(a => a.name.toLowerCase().includes(query)).map(a => ({id: a.id, title: a.name, line: dateOf(a), href: a.path, image: coverUrl(a, 256)}));
}

export function initChrome() {
  initTopbar({
    name: 'Helios Photos',
    me,
    menuButton: false,
    fillNav,
    fillTabbar: () => {},
    search: {placeholder: 'Search albums and everything else…', here: searchHere},
  });
  addEventListener('resize', syncViewportHeight);
}
