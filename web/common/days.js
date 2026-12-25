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

export function today() {
  return formatDate(new Date());
}

export function addDays(day, n) {
  const date = parseDate(day);
  date.setDate(date.getDate() + n);
  return formatDate(date);
}

export function monthOf(day) {
  return day.slice(0, 7);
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
