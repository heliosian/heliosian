const school = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/Los_Angeles', hourCycle: 'h23',
  year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit',
});

export function sheetStamp(at = new Date()) {
  const p = Object.fromEntries(school.formatToParts(at).map(part => [part.type, part.value]));
  return `${p.year}-${p.month}-${p.day} ${p.hour}:${p.minute}:${p.second}`;
}

export function schoolInstant(moment) {
  const wall = Date.parse(moment.replace(' ', 'T') + 'Z');
  let at = wall;
  for (let i = 0; i < 2; i++) {
    at = wall - (Date.parse(sheetStamp(new Date(at)).replace(' ', 'T') + 'Z') - at);
  }
  return at;
}

export function utcStamp(at) {
  return new Date(at).toISOString().replace(/[-:]|\.\d{3}/g, '');
}

export function today() {
  return sheetStamp().slice(0, 10);
}

export function reached(moment) {
  return Boolean(moment) && moment <= sheetStamp();
}

export function eventPassed(start, end) {
  for (const last of [end, start]) {
    if (/^\d{4}-\d\d-\d\d \d\d:\d\d/.test(last || '')) {
      return sheetStamp() >= last.slice(0, 16) + ':00';
    }
    if (/^\d{4}-\d\d-\d\d$/.test(last || '')) {
      return today() > last;
    }
  }
  return false;
}

const two = n => String(n).padStart(2, '0');

export function parseDate(day) {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(day || '');
  return m ? new Date(+m[1], m[2] - 1, +m[3]) : null;
}

export function formatDate(date) {
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())}`;
}

export function formatMoment(date) {
  return `${formatDate(date)} ${two(date.getHours())}:${two(date.getMinutes())}`;
}

export function addDays(day, n) {
  const date = parseDate(day);
  date.setDate(date.getDate() + n);
  return formatDate(date);
}

export function monthOf(day) {
  return day.slice(0, 7);
}

export function schoolYear(day, later = 0) {
  const [year, month] = day.split('-').map(Number);
  const start = (month >= 7 ? year : year - 1) + later;
  return `${start} - ${start + 1}`;
}

export function lastOfMonth(month) {
  const first = parseDate(month + '-01');
  return formatDate(new Date(first.getFullYear(), first.getMonth() + 1, 0));
}

export function shiftMonth(month, n) {
  const first = parseDate(month + '-01');
  return monthOf(formatDate(new Date(first.getFullYear(), first.getMonth() + n, 1)));
}

const monthFormat = new Intl.DateTimeFormat('en-US', {month: 'long', year: 'numeric'});
const clockFormat = new Intl.DateTimeFormat('en-US', {hour: 'numeric', minute: '2-digit'});

export function monthLabel(month) {
  return monthFormat.format(parseDate(month + '-01'));
}

export function clock(time) {
  const [h, m] = time.split(':').map(Number);
  return clockFormat.format(new Date(2000, 0, 1, h, m));
}
