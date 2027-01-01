import {loadModel, event, fetchEvent, today, state, eventDates, feedAt, openFeed, me, isParty, gradebands, dayLabel, weekdayLong} from './state.js';
import {parseDate} from '/days.js';
import {timeLine} from '/calendar.js';
import {setGuestHost} from '/guesthost.js';
import {uploadImage} from './imagecontrol.js';

setGuestHost({
  me,
  isParty,
  gradebands,
  dayLabel,
  uploadImage,
  classroomColors: () => state.model.colors,
  everyone: () => state.model.everyone,
  whenWords: e => {
    const first = eventDates(e)[0];
    const day = weekdayLong(first) + ', ' + parseDate(first).toLocaleDateString('en-US', {month: 'long', day: 'numeric'});
    return {day, when: e.allDay ? day : `${day}, ${timeLine(e)}`};
  },
});
import {initChrome} from './chrome.js';
import {clearSearch} from '/sitesearch.js';
import {showPage} from '/shell.js';
import {startApp, load, loadRow, showAddressOf, notFound} from '/router.js';
import {initModal} from '/modal.js';
import {homePage} from './pages/home.js';
import {eventPage} from './pages/event.js';
import {adminPage} from './pages/admin.js';
import {minePage} from './pages/mine.js';

function eventRoute(parts) {
  const id = parts.slice(1).join('/');
  return loadRow(id, {
    find: event,
    load: fetchEvent,
    settle: showAddressOf,
    show: e => {
      state.day = eventDates(e)[0];
      return eventPage(e);
    },
    missing: 'That event',
  });
}

const routes = {
  '': () => homePage(today()),
  c: parts => {
    const f = feedAt(parts[1]);
    if (!f) {
      return notFound('That calendar');
    }
    if (state.appliedCalendar !== location.pathname) {
      state.appliedCalendar = location.pathname;
      openFeed(f.key);
    }
    return homePage(today());
  },
  day: parts => parseDate(parts[1]) ? homePage(parts[1]) : notFound('That day'),
  g: eventRoute,
  mine: parts => minePage(parts[1] || ''),
  admin: () => adminPage(),
};

initChrome();
initModal(load);
startApp({
  model: loadModel,
  routes,
  missing: 'is not on the calendar.',
  prepare: () => {
    state.query = '';
    state.found = new Set();
    document.body.classList.remove('is-searching');
    clearSearch();
  },
  show: showPage,
});
