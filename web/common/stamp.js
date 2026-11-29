const school = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/Los_Angeles', hourCycle: 'h23',
  year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit',
});

export function sheetStamp(at = new Date()) {
  const p = Object.fromEntries(school.formatToParts(at).map(part => [part.type, part.value]));
  return `${p.year}-${p.month}-${p.day} ${p.hour}:${p.minute}:${p.second}`;
}

export function eventPassed(start, end, at = new Date()) {
  const now = sheetStamp(at);
  for (const last of [end, start]) {
    if (/^\d{4}-\d\d-\d\d \d\d:\d\d/.test(last || '')) {
      return now >= last.slice(0, 16) + ':00';
    }
    if (/^\d{4}-\d\d-\d\d$/.test(last || '')) {
      return now.slice(0, 10) > last;
    }
  }
  return false;
}
