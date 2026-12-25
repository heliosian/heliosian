import {state, isUnassigned, staffPath, newsletterPath, stageClass, stageName, mediumDate, shortDate, staffFor} from '../state.js';
import {parseDate} from '/days.js';
import {pageHead} from '/shell.js';
import {el, link, svg, thumb, button} from '/elements.js';
import {setTitle} from '/shell.js';
import {emptyPanel} from '../cards.js';
import {assignToMe} from '../edit.js';
import {showToggle} from './calendar.js';
import {monthView} from '/monthgrid.js';

const on = {month: ''};
let picked = '';
let showBy = 'ask';

const tints = ['orange', 'sky', 'green', 'yellow', 'red', 'teal'];

function tintOf(sv) {
  let n = 0;
  for (const ch of sv.email) {
    n = (n * 31 + ch.charCodeAt(0)) % 9973;
  }
  return 'face-' + tints[n % tints.length];
}

const leafMonth = new Intl.DateTimeFormat('en-US', {month: 'short'});
const leafWeekday = new Intl.DateTimeFormat('en-US', {weekday: 'short'});

function dateLeaf(date) {
  const leaf = el('div', 'date-leaf');
  const d = parseDate(date);
  leaf.append(el('div', 'date-leaf-month', d ? leafMonth.format(d) : '—'), el('div', 'date-leaf-day', d ? String(d.getDate()) : '?'), el('div', 'date-leaf-weekday', d ? leafWeekday.format(d) : ''));
  return leaf;
}

function unassigned() {
  return state.model.staff.filter(isUnassigned).sort((a, b) => (a.birthdayThisYear || '9').localeCompare(b.birthdayThisYear || '9'));
}

function pickedOne(rows) {
  return rows.find(sv => sv.email === picked) || rows[0] || null;
}

function row(sv, rerender) {
  const r = el('div', 'urow' + (sv.email === picked ? ' is-picked' : ''));
  r.append(thumb(sv, 'small ' + tintOf(sv)));
  const body = el('div', 'urow-body');
  const top = el('div', 'urow-top');
  top.append(el('span', 'label', sv.jobTitle || ''));
  const byAsk = showBy === 'ask';
  body.append(top, el('div', 'urow-name', sv.name), el('div', 'urow-text', byAsk ? `Birthday ${mediumDate(sv.birthdayThisYear)}` : `Ask by ${mediumDate(sv.requestBy)}`));
  r.append(body);
  const when = el('div', 'urow-when');
  const mark = svg(byAsk ? 'edit' : 'cake');
  mark.classList.add('day-mark');
  when.append(mark, dateLeaf(byAsk ? sv.requestBy : sv.birthdayThisYear));
  r.append(when);
  const open = link(staffPath(sv), 'urow-open');
  open.setAttribute('aria-label', `Open ${sv.name}`);
  open.append(svg('chevron-right'));
  open.addEventListener('click', e => e.stopPropagation());
  r.append(open);
  r.addEventListener('click', () => {
    picked = sv.email;
    rerender();
  });
  return r;
}

function list(rows, rerender) {
  if (!rows.length) {
    return emptyPanel('Everyone is assigned.');
  }
  const panel = el('div', 'urows');
  for (const sv of rows) {
    panel.append(row(sv, rerender));
    if (sv.email === picked) {
      panel.append(pickCard(sv));
    }
  }
  return panel;
}

function chips(rows, rerender) {
  const items = [];
  for (const {date} of state.model.newsletterDates) {
    const day = parseDate(date);
    if (!day) {
      continue;
    }
    const people = staffFor(date);
    items.push({key: day.toDateString(), title: 'Newsletter', href: newsletterPath(date), className: 'newsletter', card: {
      title: 'Newsletter',
      when: shortDate(date),
      empty: 'No birthdays in this issue',
      rows: people.map(sv => ({
        name: sv.name,
        sub: `Birthday ${shortDate(sv.birthdayThisYear)}`,
        note: sv.assignedTo ? (sv.assignedToName || sv.assignedTo).split(' ')[0] : 'Unassigned',
        warn: !sv.assignedTo,
      })),
    }});
  }
  for (const sv of rows) {
    const day = parseDate(showBy === 'ask' ? sv.requestBy : sv.birthdayThisYear);
    if (day) {
      items.push({key: day.toDateString(), title: sv.name, className: stageClass(sv.stage) + (sv.email === picked ? ' is-picked' : ''), onClick: () => {
        picked = sv.email;
        rerender();
      }});
    }
  }
  return items;
}

function pickCard(sv) {
  const card = el('div', 'pick-card');
  const facts = el('div', 'pick-facts');
  facts.append(el('span', 'status-pill ' + stageClass(sv.stage), stageName(sv.stage)));
  const when = el('div', 'pick-when');
  when.append(el('span', 'pick-date', mediumDate(sv.birthdayThisYear)), el('span', 'pick-ask', `Ask by ${mediumDate(sv.requestBy)}`));
  facts.append(when);
  card.append(facts);
  const actions = el('div', 'pick-actions');
  const profile = el('a', 'button button-secondary');
  profile.href = sv.profile;
  profile.target = '_blank';
  profile.rel = 'noopener';
  profile.append(svg('open'), el('span', '', 'Open Helios Who?'));
  actions.append(profile, button('Assign to Me', null, 'button', () => assignToMe(sv)));
  card.append(actions);
  return card;
}

export function unassignedPage() {
  setTitle('Unassigned');
  const page = el('div', 'list-page');
  const rows = unassigned();
  const head = pageHead('Unassigned');
  head.querySelector('.page-head-main').append(el('div', 'page-subtitle', rows.length ? `${rows.length} ${rows.length === 1 ? 'birthday has' : 'birthdays have'} nobody yet. Pick some up for yourself!` : 'Every birthday has someone.'));
  page.append(head);
  const columns = el('div', 'split');
  const left = el('div', 'split-list card-panel');
  const right = el('div', 'split-calendar');
  const calCard = el('div', 'card-panel');
  const calHead = el('div', 'split-calendar-head');
  const title = el('h2');
  const rerender = () => {
    left.replaceChildren(list(rows, rerender));
    redraw();
  };
  picked = (pickedOne(rows) || {}).email || '';
  const {nav, grid, redraw} = monthView(on, {title, items: () => chips(rows, rerender), className: 'compact picker'});
  calHead.append(title, nav);
  left.append(list(rows, rerender));
  calCard.append(calHead, showToggle(showBy, key => {
    showBy = key;
    rerender();
  }), grid);
  right.append(calCard);
  columns.append(left, right);
  page.append(columns);
  return page;
}
