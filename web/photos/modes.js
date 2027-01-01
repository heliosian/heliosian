import {el, link} from '/elements.js';

let explored = '/explore';

export function modes() {
  return [
    {key: 'feed', label: 'Feed', path: '/', active: location.pathname === '/'},
    {key: 'explore', label: 'Explore', path: explored, active: location.pathname === '/explore'},
  ];
}

export function modeSwitch(mode) {
  if (mode === 'explore') {
    explored = location.pathname + location.search;
  }
  const node = el('nav', 'mode-switch');
  node.setAttribute('aria-label', 'View');
  for (const {key, label, path} of modes()) {
    const choice = link(path, 'mode-choice', label);
    if (key === mode) {
      choice.setAttribute('aria-current', 'page');
    }
    node.append(choice);
  }
  return node;
}
