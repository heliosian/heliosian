import {queries} from '/rail.js';
import {el, svg} from '/elements.js';
import {appOrigin} from '/origins.js';
import {noteError} from '/feedback.js';
import {birthdayWork} from '/birthdays.js';
import {waitingQuery} from '/waiting.js';

const alertOrder = ['late', 'rsvp', 'approvals', 'stale', 'privacy'];
const alerts = new Map();
let opened = '';

function setAlert(key, alert) {
  if (alert) {
    alerts.set(key, alert);
  } else {
    alerts.delete(key);
  }
  drawAlerts();
}

function drawAlerts() {
  const shown = alertOrder.filter(key => alerts.has(key));
  document.querySelector('.user-alerts').replaceChildren(...shown.map(key => alertRow(key, alerts.get(key))));
  const total = shown.reduce((sum, key) => sum + (Number(alerts.get(key).count) || 0), 0);
  const dot = document.querySelector('.user-count');
  dot.hidden = !shown.length;
  dot.textContent = total ? String(total) : '?';
}

function alertRow(key, alert) {
  const wrap = el('div', 'user-alert' + (alert.tone ? ' is-' + alert.tone : ''));
  const row = el('button', 'user-alert-head');
  row.type = 'button';
  row.setAttribute('aria-expanded', String(opened === key));
  const disc = el('span', 'user-alert-disc');
  disc.innerHTML = alert.icon;
  row.append(disc, el('span', 'user-alert-words', `${alert.count === '?' ? '' : alert.count + ' '}${alert.words}`), svg('chevron-down'));
  row.addEventListener('click', e => {
    e.stopPropagation();
    opened = opened === key ? '' : key;
    drawAlerts();
  });
  wrap.append(row);
  if (opened === key) {
    wrap.append(alertList(alert));
  }
  return wrap;
}

function alertList({items, button, href}) {
  const list = el('div', 'user-alert-list');
  for (const item of items) {
    const a = el('a', 'user-alert-item');
    a.href = item.href;
    if (item.icon) {
      const mark = el('span', 'user-alert-mark');
      mark.innerHTML = item.icon;
      a.append(mark);
    }
    const text = el('span', 'user-alert-text');
    text.append(el('span', 'user-alert-title', item.title), el('span', 'user-alert-note', item.note));
    a.append(text);
    list.append(a);
  }
  if (button) {
    const go = el('a', 'user-alert-all', button);
    go.href = href;
    list.append(go);
  }
  return list;
}

const alertIcons = {
  photo: '<svg viewBox="0 0 24 24"><path d="M4 8h3l2-3h6l2 3h3a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V9a1 1 0 0 1 1-1z"/><circle cx="12" cy="13.5" r="3.5"/></svg>',
  family: '<svg viewBox="0 0 24 24"><circle cx="9" cy="8" r="3.2"/><path d="M3 20c0-3.6 2.7-6 6-6s6 2.4 6 6"/><circle cx="17" cy="9.5" r="2.6"/><path d="M15.5 14.3c3 .1 5.5 2.3 5.5 5.7"/></svg>',
  facts: '<svg viewBox="0 0 24 24"><rect x="5" y="3" width="14" height="18" rx="2"/><path d="M9 8h6M9 12h6M9 16h4"/></svg>',
  address: '<svg viewBox="0 0 24 24"><path d="M12 22s7-7.6 7-12a7 7 0 1 0-14 0c0 4.4 7 12 7 12z"/><circle cx="12" cy="10" r="2.5"/></svg>',
  phone: '<svg viewBox="0 0 24 24"><path d="M22 16.9v3a2 2 0 0 1-2.2 2 19.8 19.8 0 0 1-8.6-3.1 19.5 19.5 0 0 1-6-6A19.8 19.8 0 0 1 2.1 4.2 2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.7c.1.9.4 1.8.7 2.7a2 2 0 0 1-.5 2.1L8 9.8a16 16 0 0 0 6 6l1.3-1.3a2 2 0 0 1 2.1-.4c.9.3 1.8.6 2.7.7a2 2 0 0 1 1.7 2z"/></svg>',
  team: '<svg viewBox="0 0 24 24"><circle cx="9" cy="8" r="3.2"/><path d="M3 20c0-3.6 2.7-6 6-6s6 2.4 6 6"/><path d="M16 5.2a3.2 3.2 0 0 1 0 5.6M18 14.4c2 .7 3 2.8 3 5.6"/></svg>',
  celebrate: '<svg viewBox="0 0 24 24"><path d="M3 9V7a1 1 0 0 1 1-1h16a1 1 0 0 1 1 1v2a2.5 2.5 0 0 0 0 5v2a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1v-2a2.5 2.5 0 0 0 0-5z"/><path d="M14 6v11" stroke-dasharray="2 2"/></svg>',
  when: '<svg viewBox="0 0 24 24"><rect x="3" y="5" width="18" height="16" rx="2"/><path d="M3 10h18M8 3v4M16 3v4"/></svg>',
};

function updateIcon(label) {
  if (/^family photo/i.test(label)) {
    return alertIcons.family;
  }
  return /About Me$/.test(label) ? alertIcons.facts : alertIcons.photo;
}

const bell = '<svg viewBox="0 0 24 24"><path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.94 1.94 0 0 0 3.4 0"/></svg>';
const triangle = '<svg viewBox="0 0 24 24"><path d="M10.29 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0Z"/><line x1="12" x2="12" y1="9" y2="13"/><line x1="12" x2="12.01" y1="17" y2="17"/></svg>';
const hourglass = '<svg viewBox="0 0 24 24"><path d="M6 3h12M6 21h12M7 3c0 5 5 6 5 9s-5 4-5 9M17 3c0 5-5 6-5 9s5 4 5 9"/></svg>';

export function renderAlerts({stale = [], privacy = [], broken = false} = {}) {
  const who = appOrigin('who');
  setAlert('stale', (broken || stale.length > 0) && {
    count: broken ? '?' : stale.length,
    words: broken ? 'Couldn’t check for things to update for the new year' : stale.length === 1 ? 'thing to update for the new year' : 'things to update for the new year',
    icon: bell,
    items: stale.map(label => ({title: label, note: 'Update it for the new year', href: who + '/my-family', icon: updateIcon(label)})),
    button: 'Open My Family in Helios Who?',
    href: who + '/my-family',
  });
  setAlert('privacy', privacy.length > 0 && {
    count: privacy.length,
    words: privacy.length === 1 ? 'privacy setting doesn’t match Veracross' : 'privacy settings don’t match Veracross',
    icon: triangle,
    tone: 'yellow',
    items: privacy.map(f => ({title: f === 'address' ? 'Address mismatch' : 'Phone number mismatch', note: 'Visible on Veracross, hidden in Helios Who?', href: who + '/my-privacy', icon: f === 'address' ? alertIcons.address : alertIcons.phone})),
    button: 'Review My Privacy in Helios Who?',
    href: who + '/my-privacy',
  });
}

function byStart(a, b) {
  if (!a.start !== !b.start) {
    return a.start ? -1 : 1;
  }
  return (a.start || '').localeCompare(b.start || '');
}

export function initAlerts() {
  Promise.all([queries({
    waiting: waitingQuery,
    events: '(from GROUP @g (where (= kind "event") (= status "pending") (admin_of "when")) (columns name start href))',
    activities: '(from GROUP @g (where (= kind "activity") (= status "pending") (runs_list @g)) (columns name start team_href))',
    parties: '(from GROUP @g (where (= kind "party") (= status "pending") (exists GROUP @u (= id @g.parent) (runs_list @u))) (columns name start celebrate_href))',
  }), birthdayWork()]).then(([data, work]) => {
    const groups = name => data[name].result.map(id => data[name].resources.GROUP[id]);
    const activities = groups('activities').map(g => ({app: 'team', title: g.name, start: g.start || '', href: g.team_href}));
    const parties = groups('parties').map(g => ({app: 'celebrate', title: g.name, start: g.start || '', href: g.celebrate_href}));
    const events = groups('events').map(g => ({app: 'when', title: g.name, start: g.start || '', href: g.href}));
    showRSVP(groups('waiting').map(g => ({title: g.name, start: g.start, allDay: g.all_day === 'Yes', href: g.when_href})));
    showApprovals([...activities, ...parties, ...events].sort(byStart));
    const late = work.items.filter(sv => sv.late).map(sv => ({
      name: sv.name,
      step: sv.late.step,
      due: sv.late.due,
      assignee: sv.assignee,
      path: sv.path,
    })).sort((a, b) => a.due.localeCompare(b.due));
    showLate(late, work.admin);
  }).catch(err => noteError('alerts: ' + err.message));
}

const rsvpDay = new Intl.DateTimeFormat('en-US', {weekday: 'short', month: 'short', day: 'numeric'});

function showRSVP(waiting) {
  setAlert('rsvp', waiting.length > 0 && {
    count: waiting.length,
    words: waiting.length === 1 ? 'invitation waits for your reply' : 'invitations wait for your reply',
    icon: alertIcons.when,
    items: waiting.map(r => {
      const day = new Date(r.start.slice(0, 10) + 'T12:00:00');
      const hours = r.allDay || r.start.length < 16 ? '' : ' · ' + new Date(r.start.replace(' ', 'T')).toLocaleTimeString('en-US', {hour: 'numeric', minute: '2-digit'});
      return {title: r.title, note: rsvpDay.format(day) + hours, href: r.href};
    }),
    button: 'Open RSVP in Helios When',
    href: appOrigin('when') + '/mine/rsvp',
  });
}

const approvalLists = {team: '/approvals', celebrate: '/hosting?show=approvals', when: '/admin'};
const approvalApps = {team: 'HCA-Team', celebrate: 'Helios Celebrate', when: 'Helios When'};

function showApprovals(waiting) {
  setAlert('approvals', waiting.length > 0 && {
    count: waiting.length,
    words: waiting.length === 1 ? 'thing waits for your approval' : 'things wait for your approval',
    icon: hourglass,
    tone: 'amber',
    items: waiting.map(a => ({title: a.title, note: approvalApps[a.app] + (a.start ? ' · ' + rsvpDay.format(new Date(a.start.slice(0, 10) + 'T12:00:00')) : ''), href: a.href, icon: alertIcons[a.app]})),
    button: waiting.length > 0 && `Open approvals in ${approvalApps[waiting[0].app]}`,
    href: waiting.length > 0 && appOrigin(waiting[0].app) + approvalLists[waiting[0].app],
  });
}

const lateCake = '<path d="M4 21V13a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v8"/><path d="M4 16c1.3 0 1.3 1 2.7 1s1.3-1 2.6-1 1.3 1 2.7 1 1.3-1 2.6-1 1.3 1 2.7 1 1.3-1 2.7-1"/><path d="M2 21h20M12 11V7"/><path d="M12 7c-1.1 0-2-.9-2-2 0-1.4 2-3 2-3s2 1.6 2 3c0 1.1-.9 2-2 2z"/>';
const lateSteps = {outreach: 'Outreach was due', info: 'Charity was due', newsletter: 'Newsletter went out'};

function showLate(late, admin) {
  const birthday = appOrigin('birthday');
  const day = new Intl.DateTimeFormat('en-US', {month: 'short', day: 'numeric'});
  setAlert('late', late.length > 0 && {
    count: late.length,
    words: late.length === 1 ? 'birthday step is late' : 'birthday steps are late',
    icon: '<svg viewBox="0 0 24 24">' + lateCake + '</svg>',
    items: late.map(l => {
      let note = `${lateSteps[l.step] || 'Due'} ${day.format(new Date(l.due + 'T12:00:00'))}`;
      if (admin && l.step !== 'newsletter') {
        note += ' · ' + (l.assignee || 'Unassigned');
      }
      return {title: l.name, note, href: birthday + l.path};
    }),
    button: admin ? 'Open Process in Staff Birthdays' : 'Open My Jobs in Staff Birthdays',
    href: birthday + (admin ? '/process' : '/jobs'),
  });
}
