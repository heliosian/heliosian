import {state, descendants, mySignUp, rootOf, parentOf, revealed} from '../state.js';
import {parseWhen} from '/datecard.js';
import {el} from '/elements.js';
import {setTitle} from '/shell.js';
import {monthView} from '/monthgrid.js';
import {categoryClass} from '../cards.js';

const on = {month: ''};
let filter = '';

function shown(node) {
  return revealed(node);
}

function mine(node) {
  return Boolean(mySignUp(node));
}

function headingName(id) {
  const c = state.model.categories.find(c => c.id === id);
  return c ? c.title : '';
}

function entries() {
  const out = [];
  const add = (node, isChild) => {
    const start = parseWhen(node.start);
    if (!start || !shown(node)) {
      return;
    }
    const own = mine(node);
    if (isChild && !own) {
      const parent = parentOf(node);
      if (node.whenFrom || (parent && parent.start === node.start && parent.end === node.end)) {
        return;
      }
    }
    const root = rootOf(node);
    if (filter === 'mine' ? !own : (filter && headingName(root.category) !== filter)) {
      return;
    }
    const end = parseWhen(node.end);
    const last = end ? end.date : start.date;
    const day = new Date(start.date.getFullYear(), start.date.getMonth(), start.date.getDate());
    for (let i = 0; i < 31 && day <= last; i++) {
      out.push({key: day.toDateString(), title: node.title, href: node.path, isChild, mine: own, category: root.category || ''});
      day.setDate(day.getDate() + 1);
    }
  };
  for (const act of state.model.activities) {
    add(act, false);
    if (shown(act)) {
      for (const child of descendants(act)) {
        add(child, true);
      }
    }
  }
  return out;
}

function chipRow(onChange) {
  const row = el('div', 'chip-row calendar-chips');
  const paint = () => {
    row.replaceChildren();
    const add = (id, label, cls) => {
      const chip = el('button', 'chip ' + cls + (filter === id ? ' is-on' : ''));
      chip.type = 'button';
      chip.textContent = label;
      chip.addEventListener('click', () => {
        filter = filter === id ? '' : id;
        paint();
        onChange();
      });
      row.append(chip);
    };
    add('', 'All', 'chip-all');
    add('mine', '⭐ Mine', 'chip-mine');
    const present = new Set(state.model.activities.filter(a => parseWhen(a.start) && shown(a)).map(a => a.category || ''));
    const named = new Set();
    for (const c of state.model.categories) {
      if (present.has(c.id) && !named.has(c.title)) {
        named.add(c.title);
        add(c.title, c.title, categoryClass(c.id));
      }
    }
  };
  paint();
  return row;
}

function chips() {
  return entries().map(e => ({
    key: e.key,
    title: e.title,
    label: (e.mine ? '⭐ ' : '') + e.title,
    href: e.href,
    className: e.mine ? 'mine' : categoryClass(e.category) + (e.isChild ? ' role' : ''),
  }));
}

export function calendarPage() {
  setTitle('HCA Calendar');
  const page = el('div', 'list-page');
  page.append(el('h1', '', 'Calendar'));
  const head = el('div', 'calendar-head');
  const title = el('h2');
  const {nav, grid, redraw} = monthView(on, {title, items: chips});
  page.append(chipRow(redraw));
  head.append(title, nav);
  page.append(head, grid);
  return page;
}
