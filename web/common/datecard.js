import {el, svg} from '/elements.js';
import {addDays, schoolInstant, utcStamp} from '/days.js';

const sunArt = {
  morning: '<svg viewBox="0 0 40 24" aria-hidden="true"><g stroke="#f5b400" stroke-width="2.4" stroke-linecap="round"><path d="M20 3v4M8.5 7.5l2.8 2.8M31.5 7.5l-2.8 2.8M3 19h5M32 19h5"/></g><path d="M11 21a9 9 0 0 1 18 0z" fill="#f5b400"/></svg>',
  afternoon: '<svg viewBox="0 0 40 24" aria-hidden="true"><g stroke="#f5b400" stroke-width="2.2" stroke-linecap="round"><path d="M20 1.5v3M20 19.5v3M8.5 3.5l2.2 2.2M29.3 18.3l2.2 2.2M8.5 20.5l2.2-2.2M29.3 5.7l2.2-2.2M1.5 12h3M35.5 12h3"/></g><circle cx="20" cy="12" r="6.5" fill="#f5b400"/></svg>',
  evening: '<svg viewBox="0 0 40 24" aria-hidden="true"><path d="M10 15a10 10 0 0 1 20 0z" fill="#f28a1b"/><g stroke="#f28a1b" stroke-width="2.4" stroke-linecap="round"><path d="M6 18.5h28M11 22.5h18"/></g></svg>',
  night: '<svg viewBox="0 0 40 24" aria-hidden="true"><path d="M23 2.5a10 10 0 1 0 8.5 15.2A9 9 0 0 1 23 2.5z" fill="#8fa3c8"/><circle cx="9" cy="6" r="1.3" fill="#8fa3c8"/><circle cx="13" cy="15" r="1" fill="#8fa3c8"/></svg>',
};

const weekdayFormat = new Intl.DateTimeFormat('en-US', {weekday: 'short'});
const monthFormat = new Intl.DateTimeFormat('en-US', {month: 'short'});
const dayFormat = new Intl.DateTimeFormat('en-US', {weekday: 'short', month: 'short', day: 'numeric'});
const clockFormat = new Intl.DateTimeFormat('en-US', {hour: 'numeric', minute: '2-digit'});

export function parseWhen(s) {
  const m = /^(\d{4})-(\d{2})-(\d{2})(?: (\d{2}):(\d{2}))?$/.exec(s || '');
  if (!m) {
    return null;
  }
  return {date: new Date(+m[1], m[2] - 1, +m[3], m[4] ? +m[4] : 0, m[5] ? +m[5] : 0), hasTime: Boolean(m[4])};
}

export function timeOfDay(when) {
  if (!when || !when.hasTime) {
    return 'afternoon';
  }
  const h = when.date.getHours();
  return h < 12 ? 'morning' : h < 17 ? 'afternoon' : h < 21 ? 'evening' : 'night';
}

function timeRange(from, to) {
  const a = clockFormat.format(from);
  const b = clockFormat.format(to);
  const half = t => t.slice(-2);
  if (half(a) === half(b)) {
    return `${a.slice(0, -3)} – ${b}`;
  }
  return `${a} – ${b}`;
}

export function sameDay(a, b) {
  return a.toDateString() === b.toDateString();
}

export function hourWords({start, end, allDay = false}) {
  const from = parseWhen(start);
  if (!from || !from.hasTime || allDay) {
    return '';
  }
  const to = parseWhen(end);
  if (to && to.date > from.date && !sameDay(from.date, to.date)) {
    const at = d => `${weekdayFormat.format(d)} ${clockFormat.format(d)}`;
    return to.hasTime ? `${at(from.date)} – ${at(to.date)}` : at(from.date);
  }
  if (!to || !to.hasTime || to.date <= from.date) {
    return clockFormat.format(from.date);
  }
  return timeRange(from.date, to.date);
}

export function googleCalendarLink({title, start, end, allDay = false, location = '', details = ''}) {
  if (!parseWhen(start)) {
    return '';
  }
  const last = end > start ? end : '';
  let dates;
  if (allDay || !start.includes(' ')) {
    dates = [start.slice(0, 10), addDays((last || start).slice(0, 10), 1)].map(day => day.replaceAll('-', ''));
  } else {
    const from = schoolInstant(start);
    const until = !last ? from + 2 * 60 * 60 * 1000 : schoolInstant(last.includes(' ') ? last : `${addDays(last, 1)} 00:00`);
    dates = [utcStamp(from), utcStamp(until)];
  }
  const params = new URLSearchParams({action: 'TEMPLATE', text: title, dates: dates.join('/'), details, location});
  return 'https://calendar.google.com/calendar/render?' + params.toString();
}

function placeLines(location) {
  const comma = location.indexOf(',');
  if (location.length <= 40 || comma < 1 || comma > 40) {
    return [location];
  }
  return [location.slice(0, comma), location.slice(comma + 1).trim()];
}

export function dateCard({start, end, allDay = false, location = '', add = '', year = false}) {
  const from = parseWhen(start);
  if (!from) {
    return null;
  }
  const to = parseWhen(end) || from;
  const span = !sameDay(from.date, to.date);
  const timed = !allDay && from.hasTime;
  const card = el('div', 'hero-date' + (span ? ' is-span' : ''));
  const tile = (when, cls) => {
    const t = el('div', 'hero-tile ' + cls);
    t.append(el('span', 'hero-dow', weekdayFormat.format(when.date)), el('span', 'hero-mon', monthFormat.format(when.date)), el('span', 'hero-num', String(when.date.getDate())));
    if (year) {
      t.append(el('span', 'hero-year', String(when.date.getFullYear())));
    }
    const sun = el('span', 'hero-sun');
    sun.innerHTML = sunArt[timed ? timeOfDay(when) : 'afternoon'];
    t.append(sun);
    return t;
  };
  card.append(tile(from, 'is-start'));
  if (span) {
    card.append(el('span', 'hero-dash', '–'), tile(to, 'is-end'));
  }
  const lines = el('div', 'hero-lines');
  const line = (name, ...words) => {
    const row = el('div', 'hero-line');
    row.append(svg(name));
    const text = el('div', 'hero-line-text');
    for (const w of words) {
      text.append(el('div', '', w));
    }
    row.append(text);
    return row;
  };
  const withAdd = row => {
    if (add) {
      const button = el('a', 'hero-add');
      button.href = add;
      button.target = '_blank';
      button.rel = 'noopener';
      button.title = 'Add to Google Calendar';
      button.setAttribute('aria-label', 'Add to Google Calendar');
      button.append(svg('calendar-plus'));
      row.append(button);
    }
    return row;
  };
  if (span) {
    const at = (when, lead) => lead + dayFormat.format(when.date) + (timed && when.hasTime ? ` at ${clockFormat.format(when.date)}` : '');
    lines.append(withAdd(line('clock', at(from, ''), at(to, 'to '))));
    const days = Math.round((new Date(to.date.getFullYear(), to.date.getMonth(), to.date.getDate()) - new Date(from.date.getFullYear(), from.date.getMonth(), from.date.getDate())) / 86400000) + 1;
    lines.append(line('calendar', `${days} days`));
  } else {
    const hours = !timed ? 'All day' : to.hasTime && to.date > from.date ? timeRange(from.date, to.date) : clockFormat.format(from.date);
    lines.append(withAdd(line('clock', hours)));
    if (location) {
      lines.append(line('map', ...placeLines(location)));
    }
  }
  card.append(el('span', 'hero-sep'), lines);
  return card;
}
