import {parseWhen} from '/datecard.js';
import {parseDate, formatDate, addDays, clock} from '/days.js';
import {gradebandsOf} from '/gradebands.js';
import {queries, rowsOf} from '/rail.js';
import {api} from '/api.js';
import {render} from '/router.js';
import {loadCalendar, askAhead, askNow, loadBlocks, buildCalendar, builtinSearch, wordsFor as wordsOfCalendar, wordsCondition, matchingQuery, answerEvent, roomsOn} from '/calendar.js';

const MINE = 'mine';

const remembered = readFilters();
export const state = {model: null, filters: {classrooms: remembered.classrooms, tags: remembered.tags}, query: '', day: '', month: '', opened: remembered.opened, appliedCalendar: '', matching: new Set(), found: new Set()};

function readFilters() {
  const raw = JSON.parse(localStorage.getItem('calendar.filters') || '{}');
  return {classrooms: Array.isArray(raw.classrooms) || raw.classrooms === MINE ? raw.classrooms : null, tags: Array.isArray(raw.tags) ? raw.tags : null, opened: typeof raw.opened === 'string' ? raw.opened : ''};
}

function saveFilters() {
  localStorage.setItem('calendar.filters', JSON.stringify({...state.filters, opened: state.opened}));
}

const byId = new Map();
const byDate = new Map();

export async function loadModel() {
  const ask = askAhead();
  const raw = await loadCalendar({photo: '(from PHOTO (where (= person @viewer) ready) (order order asc) (columns person))'});
  const cal = buildCalendar(raw);
  const photo = rowsOf(raw.photo, 'PHOTO')[0];
  applyModel({
    user: {id: cal.me.id, email: cal.email, name: cal.me.name_show, initial: (cal.me.name_show || '?')[0].toUpperCase(), photoUrl: photo ? `/api/blob/${photo.id}/thumbnail` : '', classrooms: cal.mineRooms},
    today: formatDate(new Date()),
    classrooms: cal.classrooms,
    colors: Object.fromEntries(cal.classroomRows.map(c => [c.name, c.color || ''])),
    tags: cal.tags,
    dayTypes: cal.dayTypes,
    events: cal.events,
    names: cal.adders,
    admin: cal.admin,
    everyone: cal.everyone,
    misc: (cal.tags.find(t => t.slug === 'misc') || {}).id || '',
    calendar: cal,
  });
  await Promise.all([refreshMatches(ask), loadBlocks(cal, ask)]);
}

export function wordsFor(rooms, picked) {
  return wordsOfCalendar(state.model.calendar, rooms, picked);
}

export function searchWords() {
  return wordsFor(selectedClassrooms(), selectedTags());
}

let matchRun = 0;

async function refreshMatches(ask) {
  const run = ++matchRun;
  const condition = wordsCondition(searchWords());
  if (!condition) {
    state.matching = new Set();
    return;
  }
  const a = await ask({matching: matchingQuery(condition)});
  if (run === matchRun) {
    state.matching = new Set(a.matching.result);
  }
}

function rematch() {
  refreshMatches(askNow).then(render);
}

export async function findSearch(query) {
  if (!words(query).length) {
    return new Set();
  }
  const answer = await api('POST', '/api/do/search', {words: query, limits: {GROUP: 200, PERSON: 0, DOCUMENT: 0}});
  return new Set((answer.GROUP || []).map(h => h.id));
}

function applyModel(model) {
  state.model = model;
  byId.clear();
  byDate.clear();
  for (const e of model.events) {
    byId.set(e.id, e);
    if (e.address) {
      byId.set(e.address, e);
    }
    for (const date of eventDates(e)) {
      if (!byDate.has(date)) {
        byDate.set(date, []);
      }
      byDate.get(date).push(e);
    }
  }
  const names = classroomNames();
  if (Array.isArray(state.filters.classrooms)) {
    state.filters.classrooms = state.filters.classrooms.filter(c => names.includes(c));
  }
  const tags = tagIds();
  if (state.filters.tags) {
    state.filters.tags = state.filters.tags.filter(t => tags.includes(t));
  }
}

export function me() {
  return state.model.user;
}

export function event(id) {
  return byId.get(id) || null;
}

export async function fetchEvent(id) {
  const a = await queries({alias: `(from ALIAS (where (= alias ${JSON.stringify(id.toLowerCase())})) (columns target))`});
  const row = rowsOf(a.alias, 'ALIAS')[0];
  const e = row ? byId.get(row.target) : null;
  if (e) {
    byId.set(id, e);
  }
  return e || null;
}

export function defaultFeedName() {
  const first = (me().name || '').trim().split(/\s+/)[0];
  return unusedFeedName(first ? `${first}\u2019s Heliosian Calendar` : 'Heliosian Calendar');
}

export function unusedFeedName(name) {
  const taken = new Set(allCalendars().map(f => f.name.toLowerCase()));
  if (!taken.has(name.toLowerCase())) {
    return name;
  }
  for (let n = 2; ; n++) {
    if (!taken.has(`${name} ${n}`.toLowerCase())) {
      return `${name} ${n}`;
    }
  }
}

export function feedURL(path) {
  return location.origin + path;
}

export function webcalURL(path) {
  return `webcal://${location.host}${path}`;
}

export function allCalendars() {
  return state.model.calendar.calendars;
}

export function feedAt(key) {
  return allCalendars().find(f => f.key === key);
}

export function myHeliosian() {
  return allCalendars().find(f => f.locked);
}

function sameSet(a, b) {
  return a.length === b.length && a.every(x => b.includes(x));
}

export function showsFeed(f) {
  return sameSet(selectedClassrooms(), f.classrooms) && sameSet(selectedTags(), f.tags);
}

function openedFeed() {
  return feedAt(state.opened) || defaultFeed();
}

export function openFeed(key) {
  state.opened = key;
  state.filters = {classrooms: null, tags: null};
  saveFilters();
  rematch();
}

export function activeFeed() {
  if (showsFeed(openedFeed())) {
    return openedFeed();
  }
  const shown = allCalendars().find(showsFeed);
  if (shown) {
    state.opened = shown.key;
    saveFilters();
  }
  return openedFeed();
}

export function classroomNames() {
  return state.model.classrooms.map(c => c.name);
}

export function tagIds() {
  return state.model.tags.map(t => t.id);
}

export function tagName(id) {
  const tag = state.model.tags.find(t => t.id === id) || state.model.classrooms.find(c => c.id === id);
  return tag ? tag.name : '';
}

export function roleTag(role) {
  const tag = state.model.tags.find(t => t.role === role);
  return tag ? tag.id : '';
}

export function classroomIds() {
  return state.model.classrooms.map(c => c.id);
}

export function gradebands() {
  return gradebandsOf(state.model.classrooms);
}

export function myClassrooms() {
  return me().classrooms;
}

export function savedView() {
  return myHeliosian().search !== builtinSearch;
}

export function defaultFeed() {
  return allCalendars()[0];
}

export function selectedClassrooms() {
  if (state.filters.classrooms === MINE) {
    return myClassrooms().length ? myClassrooms() : classroomNames();
  }
  return state.filters.classrooms || openedFeed().classrooms;
}

export function setClassrooms(list) {
  state.filters.classrooms = list;
  saveFilters();
  rematch();
}

export function showMyClassrooms() {
  setClassrooms(MINE);
}

export function toggleClassroom(name) {
  const current = selectedClassrooms();
  setClassrooms(current.includes(name) ? current.filter(c => c !== name) : classroomNames().filter(c => c === name || current.includes(c)));
}

export function selectedTags() {
  return state.filters.tags || openedFeed().tags;
}

export function setTags(list) {
  state.filters.tags = list;
  saveFilters();
  rematch();
}

export function toggleTag(id) {
  const current = selectedTags();
  setTags(current.includes(id) ? current.filter(t => t !== id) : tagIds().filter(t => t === id || current.includes(t)));
}

export function categoryTags(e) {
  const rooms = classroomIds();
  return e.tags.filter(t => !rooms.includes(t));
}

export function eventVisible(e) {
  return state.matching.has(e.id);
}

export function hiddenMatches(tag) {
  if (!state.query) {
    return 0;
  }
  return state.model.events.filter(e => e.tags.includes(tag) && isMatch(e) && !eventVisible(e)).length;
}

export function hiddenClassroomMatches(classroom) {
  if (!state.query) {
    return 0;
  }
  return state.model.events.filter(e => e.classrooms.includes(classroom) && isMatch(e) && !eventVisible(e)).length;
}

function words(query) {
  return (query || '').toLowerCase().split(/\s+/).filter(Boolean);
}

export function dayTypeMatches(name, query) {
  const hay = name.toLowerCase();
  return words(query).every(w => hay.includes(w));
}

export function eventsOn(date) {
  return (byDate.get(date) || []).filter(eventVisible);
}

export function isMatch(e) {
  return Boolean(state.query) && state.found.has(e.id);
}

export function searchResults(query) {
  if (!words(query).length) {
    return [];
  }
  return state.model.events.filter(e => state.found.has(e.id)).sort((a, b) => a.start.localeCompare(b.start)).map(e => ({event: e, hidden: !eventVisible(e)}));
}

export function today() {
  return state.model.today;
}

export function weekStart(date) {
  return addDays(date, -parseDate(date).getDay());
}

export function eventDates(e) {
  return e.dates;
}

export function spansDays(e) {
  return Boolean(e.end) && e.end.slice(0, 10) !== e.start.slice(0, 10);
}

const dayFormat = new Intl.DateTimeFormat('en-US', {weekday: 'short', month: 'short', day: 'numeric'});
const longDayFormat = new Intl.DateTimeFormat('en-US', {weekday: 'long', month: 'long', day: 'numeric', year: 'numeric'});
const monthDayFormat = new Intl.DateTimeFormat('en-US', {month: 'short', day: 'numeric'});

export function dayLabel(date) {
  return dayFormat.format(parseDate(date));
}

export function longDayLabel(date) {
  return longDayFormat.format(parseDate(date));
}

export function weekdayLong(date) {
  return parseDate(date).toLocaleDateString('en-US', {weekday: 'long'});
}

export function weekdayShort(date) {
  return parseDate(date).toLocaleDateString('en-US', {weekday: 'short'});
}

export function timeRange(from, to) {
  const a = clock(from);
  const b = clock(to);
  if (a.slice(-2) === b.slice(-2)) {
    return `${a.slice(0, -3)}–${b}`;
  }
  return `${a}–${b}`;
}

export function whenLine(e) {
  if (e.allDay) {
    return daysLine(e);
  }
  if (spansDays(e)) {
    return timeLine(e);
  }
  return `${daysLine(e)} · ${timeLine(e)}`;
}

export function daysLine(e) {
  const start = parseWhen(e.start);
  if (spansDays(e)) {
    return `${monthDayFormat.format(start.date)} – ${monthDayFormat.format(parseWhen(e.end).date)}`;
  }
  return dayFormat.format(start.date);
}

export function timeColumn(e, date) {
  return timeLine(e, date).replace(/^\d:/, '\u2007$&');
}

export function startTime(e, date) {
  if (e.allDay) {
    return 'All day';
  }
  if (spansDays(e) && date !== e.start.slice(0, 10)) {
    return timeLine(e, date);
  }
  return clock(e.start.slice(11));
}

export function timeLine(e, date) {
  if (e.allDay) {
    return 'All day';
  }
  if (e.end === e.start) {
    return clock(e.start.slice(11));
  }
  if (spansDays(e)) {
    const first = e.start.slice(0, 10);
    const last = e.end.slice(0, 10);
    if (date === first) {
      return `From ${clock(e.start.slice(11))}`;
    }
    if (date === last) {
      return `Until ${clock(e.end.slice(11))}`;
    }
    if (date) {
      return 'All day';
    }
    const at = w => `${dayFormat.format(w.date)} ${clock(w.date.toTimeString().slice(0, 5))}`;
    return `${at(parseWhen(e.start))} – ${at(parseWhen(e.end))}`;
  }
  return timeRange(e.start.slice(11), e.end.slice(11));
}

export function plan(date, classrooms) {
  return roomsOn(state.model.calendar, date, classrooms || selectedClassrooms());
}

export function isSchoolDay(date) {
  return Boolean(state.model.calendar.dayMap[date]);
}

export function groupWords(group) {
  return group.classrooms.length === selectedClassrooms().length ? group.name : `${group.name} (${group.classrooms.length})`;
}

export function specials(date) {
  return plan(date).filter(g => g.type.role !== 'regular');
}

export function scheduleOn() {
  const schedule = roleTag('schedule');
  return !schedule || selectedTags().includes(schedule);
}

export function colorOf(classroom) {
  return state.model.colors[classroom] || '';
}

export function eventColors(e) {
  if (!e.classrooms.length || e.classrooms.length === classroomNames().length) {
    return [];
  }
  const out = [];
  for (const c of e.classrooms) {
    const color = colorOf(c);
    let entry = out.find(o => o.color === color);
    if (!entry) {
      entry = {color, classrooms: []};
      out.push(entry);
    }
    entry.classrooms.push(c);
  }
  return out;
}

export function eventTint(e) {
  const first = eventColors(e).find(c => c.color);
  if (first) {
    return first.color;
  }
  if (e.source === 'celebrate') {
    return '#d94a7c';
  }
  if (e.source === 'team') {
    return '#7b56c9';
  }
  return '#3b7dc4';
}

export function audienceWords(e) {
  if (!e.classrooms.length || e.classrooms.length === classroomNames().length) {
    return ['Everyone'];
  }
  const out = [];
  for (const gradeband of gradebands()) {
    const mine = gradeband.classrooms.filter(c => e.classrooms.includes(c.name));
    if (!mine.length) {
      continue;
    }
    if (mine.length === gradeband.classrooms.length && gradeband.classrooms.length > 1) {
      out.push(gradeband.name);
    } else {
      out.push(...mine.map(c => c.name));
    }
  }
  return out;
}

export function sourceWords(e) {
  switch (e.source) {
    case 'counseling':
      return 'From the High School Counseling Google Calendar';
    case 'google':
      return "From the school’s Google Calendar";
    case 'pdf':
      return "From the school’s year calendar (PDF)";
    case 'celebrate':
      return 'A Helios Celebrate party';
    case 'team':
      return 'An HCA-Team event';
  }
  return 'Added by the community';
}

export function linkedApp(e) {
  return e.source === 'celebrate' ? 'celebrate' : 'team';
}

export function answerOf(e) {
  return e.me.answer || '';
}

export function isHidden(e) {
  return answerOf(e) === 'hidden';
}

export function isGray(e) {
  const word = answerOf(e);
  return word === 'hidden' || word === 'no';
}

export async function answer(e, word) {
  await answerEvent(e, word, me().id);
  await loadModel();
  Object.assign(e, event(e.id) || {});
}

export function eventImage(e) {
  if (e.image) {
    return e.image;
  }
  for (const id of e.tags) {
    const tag = state.model.tags.find(t => t.id === id);
    if (tag && tag.imageUrl) {
      return tag.imageUrl;
    }
  }
  return '/brand/default-header.jpg';
}

export function isParty(e) {
  return e.source === 'celebrate';
}

export function myEvents() {
  const day = today();
  const upcoming = state.model.events.filter(e => eventDates(e)[eventDates(e).length - 1] >= day);
  const pending = e => e.pending && e.addedBy === me().id;
  return {
    hosted: upcoming.filter(e => e.hosted && !pending(e)),
    pending: upcoming.filter(pending),
    waiting: upcoming.filter(e => !e.hosted && e.invited && !answerOf(e)),
    going: upcoming.filter(e => !e.hosted && answerOf(e) === 'yes'),
  };
}
