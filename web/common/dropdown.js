import {el, svg, attempt} from '/elements.js';

let last = null;

document.addEventListener('click', e => {
  if (last && !last.menu.contains(e.target) && !last.toggle.contains(e.target)) {
    last.menu.hidden = true;
  }
}, true);

export function dropdown(toggle, menu) {
  menu.hidden = true;
  toggle.addEventListener('click', e => {
    e.stopPropagation();
    menu.hidden = !menu.hidden;
    last = {toggle, menu};
  });
  menu.addEventListener('click', e => e.stopPropagation());
}

export function menuButton(label, icon, items) {
  const toggle = el('button', 'button button-secondary button-small');
  toggle.type = 'button';
  toggle.append(svg(icon), el('span', '', label), svg('chevron-down'));
  return dropMenu(toggle, items);
}

export function dropMenu(toggle, items, below = false) {
  const holder = el('div', below ? 'rsvp-member-holder' : 'hero-image-menu-holder');
  toggle.setAttribute('aria-haspopup', 'menu');
  const menu = el('div', 'hero-image-menu' + (below ? ' rsvp-member-menu' : ''));
  for (const item of items) {
    const b = el('button', 'hero-image-menu-item' + (item.cls ? ' ' + item.cls : ''));
    b.type = 'button';
    if (item.word) {
      const said = el('span', 'invite-said is-' + item.word);
      const mark = el('span', 'invite-said-mark');
      mark.append(svg(item.icon));
      said.append(mark, el('span', '', item.words));
      b.append(said);
    } else if (item.note) {
      const words = el('span', 'hero-image-menu-words');
      words.append(el('span', '', item.words), el('span', 'hero-image-menu-note', item.note));
      b.append(item.mark || svg(item.icon), words);
    } else {
      b.append(svg(item.icon), el('span', '', item.words));
    }
    b.addEventListener('click', () => {
      menu.hidden = true;
      attempt(b, item.run);
    });
    menu.append(b);
  }
  dropdown(toggle, menu);
  holder.append(toggle, menu);
  return holder;
}
