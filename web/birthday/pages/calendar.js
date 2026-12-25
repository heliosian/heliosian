import {state, staffPath, stageClass, stageName, stages} from '../state.js';
import {parseDate} from '/days.js';
import {el} from '/elements.js';
import {setTitle} from '/shell.js';
import {monthView} from '/monthgrid.js';

const on = {month: ''};
let showBy = 'birthday';

const kinds = [...stages.map(s => ({key: stageClass(s), label: stageName(s)})), {key: 'newsletter', label: 'Newsletter'}];
let shown = new Set();

function entries() {
  const out = [];
  for (const sv of state.model.staff) {
    const day = parseDate(showBy === 'ask' ? sv.requestBy : sv.birthdayThisYear);
    if (day) {
      out.push({key: day.toDateString(), title: sv.name, href: staffPath(sv), className: stageClass(sv.stage)});
    }
  }
  for (const {date} of state.model.newsletterDates) {
    const day = parseDate(date);
    out.push({key: day.toDateString(), title: 'Newsletter', href: '/newsletters', className: 'newsletter'});
  }
  return out;
}

export function showToggle(value, onPick) {
  const wrap = el('div', 'show-toggle');
  wrap.append(el('span', 'show-toggle-label', 'Show:'));
  const group = el('div', 'segmented');
  for (const [key, label] of [['ask', 'Ask by Date'], ['birthday', 'Actual Birthday']]) {
    const b = el('button', 'segment' + (value === key ? ' is-on' : ''), label);
    b.type = 'button';
    b.addEventListener('click', () => {
      for (const other of group.children) {
        other.classList.toggle('is-on', other === b);
      }
      onPick(key);
    });
    group.append(b);
  }
  wrap.append(group);
  return wrap;
}

export function calendarPage() {
  setTitle('Calendar');
  const page = el('div', 'list-page');
  const head = el('div', 'page-head');
  const main = el('div', 'page-head-main');
  const title = el('h1', 'page-title');
  main.append(title);
  const {nav, grid, redraw} = monthView(on, {title, items: () => entries().filter(e => !shown.size || shown.has(e.className))});
  head.append(main, nav);
  const legend = el('div', 'legend');
  const paint = () => {
    for (const chip of legend.children) {
      chip.classList.toggle('is-off', shown.size > 0 && !shown.has(chip.dataset.kind));
    }
  };
  for (const kind of kinds) {
    const chip = el('button', 'chip ' + kind.key, kind.label);
    chip.type = 'button';
    chip.dataset.kind = kind.key;
    chip.title = 'Show only these';
    chip.addEventListener('click', () => {
      if (shown.has(kind.key)) {
        shown.delete(kind.key);
      } else {
        shown.add(kind.key);
      }
      if (shown.size === kinds.length) {
        shown.clear();
      }
      paint();
      redraw();
    });
    legend.append(chip);
  }
  paint();
  const controls = el('div', 'calendar-controls');
  controls.append(legend, showToggle(showBy, key => {
    showBy = key;
    redraw();
  }));
  page.append(head, controls, grid);
  return page;
}
