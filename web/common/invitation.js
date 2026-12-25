import {queries, rowsOf} from '/rail.js';
import {write} from '/batch.js';
import {pictureRoot} from '/api.js';
import {sheetStamp, eventPassed} from '/stamp.js';
import {parseWhen, sameDay, timeRange, googleCalendarLink} from '/datecard.js';
import {el, svg, button, avatar} from '/elements.js';
import {popup} from '/modal.js';
import {notesInline} from '/hostnotes.js';
import {host} from '/guesthost.js';
import {answerButtons, answerWords, answerIcon} from '/inviteparts.js';
import {questionQueries, questionParts} from '/rsvpquestions.js';
import {personBlock, familyBlock, missingNote, missingAnswers, personDone, givenReplies} from '/questionfields.js';
import {whereWords} from '/envelope.js';
import {ticketsPanel} from '/tickets.js';
import {inviteHead} from '/sidebar.js';
import {appOrigin} from '/origins.js';
import {lookWords, lookFrom} from '/themes.js';

export const invitationColumns = '(columns name subtitle managed_by start end all_day location place description theme envelope seal liner design card_picture backdrop_picture hosted_by path slug status rsvp_style rsvp_yes rsvp_no rsvp_maybe maybe visible_to members_visible_to when_href album join eligible)';
export const mineOrHousehold = '(or (= person @viewer) (in person (household @viewer)))';
export const gatherInvitation = '(= kind "event") (not (blank theme))';

export async function invitationRow(key) {
  const lower = JSON.stringify(key.toLowerCase());
  const named = /^grp[0-9A-Za-z]{11}$/.test(key) ? `(= id ${JSON.stringify(key)})` : `(= slug ${lower})`;
  const a = await queries({
    group: `(from GROUP @g (where (= kind "event") ${named}) ${invitationColumns})`,
    alias: `(from ALIAS (where (= alias ${lower})) (columns target))`,
  });
  const found = rowsOf(a.group, 'GROUP')[0];
  if (found) {
    return found;
  }
  const alias = rowsOf(a.alias, 'ALIAS')[0];
  if (!alias) {
    return null;
  }
  const b = await queries({group: `(from GROUP @g (where (= kind "event") (= id ${JSON.stringify(alias.target)})) ${invitationColumns})`});
  return rowsOf(b.group, 'GROUP')[0] || null;
}

export function guestListShown(inv) {
  return inv.host || inv.listShown;
}

export function deckOf(inv, pages) {
  return [{id: '', title: inv.name, card: true}, ...pages];
}

export function cardWords(inv, details) {
  return {
    look: inv.look, name: inv.name, subtitle: inv.subtitle, cancelled: inv.status === 'cancelled', start: inv.start, end: inv.end, hours: hourWords(inv),
    location: inv.location, place: inv.place, description: inv.description, hosts: details.hosts, hostedBy: inv.hostedBy,
  };
}

function pictureOf(g, column) {
  return g[column] ? `${pictureRoot}${g.id}/${column}?c=${g[column]}` : '';
}

export function inviteOf(g, hosting) {
  return {
    id: g.id, name: g.name || 'Untitled invitation', subtitle: g.subtitle || '', start: g.start || '', end: g.end || '', allDay: g.all_day === 'Yes',
    location: g.location || '', place: g.place || '', description: g.description || '', theme: g.theme || '', hostedBy: g.hosted_by || '',
    look: lookFrom({theme: g.theme, envelope: g.envelope, seal: g.seal, liner: g.liner, design: g.design, cardPicture: pictureOf(g, 'card_picture'), backdrop: pictureOf(g, 'backdrop_picture')}),
    path: g.path || `/g/${g.id}`,
    passed: eventPassed(g.start, g.end),
    slug: g.slug || '', status: g.status || '', partyRSVP: g.rsvp_style === 'party', rsvpYes: g.rsvp_yes || '', rsvpNo: g.rsvp_no || '', rsvpMaybe: g.rsvp_maybe || '', maybe: g.maybe === 'Yes' && Boolean(g.rsvp_maybe),
    listShown: Boolean(g.members_visible_to), bringsGuests: g.join === 'others' && (!g.eligible || g.eligible === g.id), anyoneWithLink: Boolean(g.visible_to) && g.visible_to !== g.id, whenHref: g.when_href || '', album: g.album || '', host: hosting, managers: g.managed_by || '', hostNames: [], pageWords: '',
  };
}

export function lookThemes(inv) {
  return [inv.look.theme, inv.look.envelope, inv.look.seal, inv.look.liner];
}

export function asEvent(inv) {
  const day = inv.start.slice(0, 10);
  return {
    id: inv.id, title: inv.name, source: 'sheet', allDay: inv.allDay, location: inv.location, where: whereWords(inv), cancelled: inv.status === 'cancelled',
    start: inv.start, end: inv.end, dates: day ? [day] : [], path: inv.path, can: {edit: inv.host}, hostsAreGuests: true, answerWords: lookWords(inv.look),
  };
}

export function guestListWords(inv) {
  return lookWords(inv.look).coming;
}

function answerGroupsOf(inv) {
  return {yes: inv.rsvpYes, no: inv.rsvpNo, maybe: inv.maybe ? inv.rsvpMaybe : ''};
}

export async function answerAs(inv, word) {
  const groups = [inv.rsvpYes, inv.rsvpNo, inv.rsvpMaybe].filter(Boolean).map(g => JSON.stringify(g)).join(' ');
  const a = await queries({mine: `(from MEMBER (where (in group ${groups}) (= person @viewer)) (columns group))`});
  const batch = rowsOf(a.mine, 'MEMBER').map(m => ({delete: m.id}));
  const group = answerGroupsOf(inv)[word];
  if (group) {
    batch.push({insert: 'MEMBER', row: {group, person: host.me().id, member: 'yes', added_by: host.me().id}});
  }
  await write(batch);
}

export function askDetails(inv) {
  const id = JSON.stringify(inv.id);
  const answerGroups = `(or (in group (select GROUP.rsvp_yes (= id ${id}))) (in group (select GROUP.rsvp_no (= id ${id}))) (in group (select GROUP.rsvp_maybe (= id ${id}))))`;
  return queries({
    hosts: `(from PERSON (where (in id (select EFFECTIVE_MEMBER.person (in group (select GROUP.managed_by (= id ${id})))))) (order name_sort asc) (columns name_show))`,
    people: `(from PERSON (where (or (= id @viewer) (in id (household @viewer)))) (order name_sort asc) (columns name_show name_short child))`,
    photos: `(from PHOTO (where ready ${mineOrHousehold}) (order order asc) (columns person))`,
    invited: `(from PERSON (where (or (= id @viewer) (in id (household @viewer))) (in id (select EFFECTIVE_MEMBER.person (= group ${id})))) (columns name_short))`,
    answers: `(from MEMBER (where ${answerGroups} ${mineOrHousehold}) (columns group person))`,
    mine: `(from MEMBER (where (= group ${id}) (= person @viewer)) (columns opened))`,
    guests: `(from EFFECTIVE_MEMBER (where (= group ${id})) (columns person))`,
    tally: `(from MEMBER (where ${answerGroups}) (columns group))`,
    ...questionQueries(inv.id),
    students: `(from PERSON (where (or (= id @viewer) (in id (household @viewer))) (student id)) (columns name_show))`,
    repliers: `(from PERSON (where (in id (select ANSWER.person (in question (select QUESTION.id (= group ${id})))))) (columns name_show))`,
    families: `(from GROUP (where (in id (select ANSWER.family (in question (select QUESTION.id (= group ${id})))))) (columns name))`,
  });
}

export async function loadDetails(inv, asked = askDetails(inv)) {
  const a = await asked;
  const answers = {};
  for (const m of rowsOf(a.answers, 'MEMBER')) {
    answers[m.person] = {row: m.id, word: m.group === inv.rsvpYes ? 'yes' : m.group === inv.rsvpMaybe ? 'maybe' : 'no'};
  }
  const tally = rowsOf(a.tally, 'MEMBER');
  const students = new Set(a.students.result);
  const me = host.me();
  const invited = new Set(a.invited.result);
  const photos = {};
  for (const ph of rowsOf(a.photos, 'PHOTO')) {
    photos[ph.person] = photos[ph.person] || `${pictureRoot}${ph.id}/thumbnail`;
  }
  const family = rowsOf(a.people, 'PERSON').map(p => ({
    id: p.id, name: p.name_show, short: p.name_short || p.name_show, photoUrl: photos[p.id] || '', answer: answers[p.id] || null, going: Boolean(answers[p.id] && answers[p.id].word === 'yes'),
    kid: students.has(p.id) || p.child === 'Yes', invited: invited.has(p.id),
  }));
  const rank = p => (p.id === me.id ? 0 : p.kid ? 2 : 1);
  family.sort((x, y) => rank(x) - rank(y));
  return {
    ...questionParts(a),
    hosts: rowsOf(a.hosts, 'PERSON').map(p => p.name_show),
    invited: family.filter(p => p.invited),
    household: invited.size || inv.anyoneWithLink ? family : [],
    myRow: rowsOf(a.mine, 'MEMBER')[0] || null,
    counts: {guests: a.guests.result.length, yes: tally.filter(m => m.group === inv.rsvpYes).length, no: tally.filter(m => m.group === inv.rsvpNo).length},
    names: Object.fromEntries([...rowsOf(a.repliers, 'PERSON').map(p => [p.id, p.name_show]), ...rowsOf(a.families, 'GROUP').map(g => [g.id, g.name])]),
  };
}

export async function fetchPages(inv) {
  const a = await queries({pages: `(from INVITE_PAGE (where (= group ${JSON.stringify(inv.id)})) (order order asc) (columns order title body background picture))`});
  return rowsOf(a.pages, 'INVITE_PAGE').map(pageOf);
}

export async function noteOpened(inv, details) {
  if (details.myRow && details.myRow.opened) {
    return;
  }
  const me = host.me();
  if (!details.invited.some(p => p.id === me.id)) {
    return;
  }
  const at = sheetStamp();
  await write([details.myRow ? {set: details.myRow.id, cells: {opened: at}} : {insert: 'MEMBER', row: {group: inv.id, person: me.id, opened: at}}]);
}

const longDay = new Intl.DateTimeFormat('en-US', {weekday: 'long', month: 'long', day: 'numeric', year: 'numeric'});
const shortDay = new Intl.DateTimeFormat('en-US', {weekday: 'short', month: 'short', day: 'numeric', year: 'numeric'});
const clock = new Intl.DateTimeFormat('en-US', {hour: 'numeric', minute: '2-digit'});
const weekday = new Intl.DateTimeFormat('en-US', {weekday: 'short'});

export function dayWords(inv, short) {
  const from = parseWhen(inv.start);
  if (!from) {
    return 'Date to come';
  }
  const to = parseWhen(inv.end);
  const format = short ? shortDay : longDay;
  return to && to.date > from.date && !sameDay(from.date, to.date) ? `${format.format(from.date)} – ${format.format(to.date)}` : format.format(from.date);
}

export function hourWords(inv) {
  const from = parseWhen(inv.start);
  if (!from || !from.hasTime || inv.allDay) {
    return '';
  }
  const to = parseWhen(inv.end);
  if (to && to.date > from.date && !sameDay(from.date, to.date)) {
    const at = d => `${weekday.format(d)} ${clock.format(d)}`;
    return to.hasTime ? `${at(from.date)} – ${at(to.date)}` : at(from.date);
  }
  if (!to || !to.hasTime || to.date <= from.date) {
    return clock.format(from.date);
  }
  return timeRange(from.date, to.date);
}

function calendarLinkOf(inv, url) {
  return googleCalendarLink({title: inv.subtitle ? `${inv.name} (${inv.subtitle})` : inv.name, start: inv.start, end: inv.end, allDay: inv.allDay, location: whereWords(inv), details: [inv.subtitle, (inv.description || '').replace(/\[([^\]\n]+)\]\((https?:\/\/[^)\s]+)\)/g, '$1 ($2)'), url].filter(Boolean).join('\n\n')});
}

export function invitationHead(inv, href) {
  return inviteHead({
    href, name: inv.name, look: inv.look, start: inv.start, end: inv.end, hours: hourWords(inv), calendar: calendarLinkOf(inv, location.origin + href),
    place: inv.place, location: inv.location, hostedBy: inv.hostedBy, hosts: inv.hostNames,
  });
}

export function topbarLine(inv) {
  document.querySelector('.sidebar .brand').hidden = Boolean(inv);
  const bar = document.querySelector('#topbar');
  let line = bar.querySelector('.topbar-subtitle');
  if (!line) {
    line = el('div', 'topbar-subtitle');
    const menu = bar.querySelector('.topbar-menu');
    if (menu) {
      menu.after(line);
    } else {
      bar.prepend(line);
    }
  }
  line.hidden = !inv;
  if (!inv) {
    line.replaceChildren();
    return;
  }
  line.replaceChildren(el('span', 'topbar-title', inv.name));
  if (inv.subtitle) {
    line.append(el('span', 'topbar-subtitle-words', inv.subtitle));
  }
}

export function pageOf(row) {
  return {...row, background: row.background || '', pictureUrl: row.picture ? `${pictureRoot}${row.id}/picture?c=${row.picture}` : ''};
}

const reopened = new Set();

function nameOf(person) {
  return person.id === host.me().id ? `${person.name} (you)` : person.name;
}

function answerMark(inv, word) {
  const words = answerWords(asEvent(inv));
  const mark = el('span', 'reply-sent-said is-' + word);
  mark.title = words[word];
  mark.setAttribute('aria-label', words[word]);
  mark.append(svg(answerIcon(word)));
  return mark;
}

function answeredLine(inv, person, redraw) {
  const line = el('div', 'reply-locked-line');
  const change = button('Change', null, 'button button-secondary button-small reply-change', () => {
    reopened.add(person.id);
    redraw();
  });
  line.append(avatar(person, 'reply-sent-avatar'), el('span', 'reply-name', nameOf(person)), answerMark(inv, person.answer.word), change);
  return line;
}

function ticketLine(inv, ticket) {
  const line = el('div', 'reply-ticket-line');
  line.append(answerMark(inv, 'yes'), ticket);
  return line;
}

function answerRow(inv, person, redraw) {
  const row = el('div', 'reply-row');
  if (person.answer && !reopened.has(person.id)) {
    row.append(answeredLine(inv, person, redraw));
    return row;
  }
  const who = el('div', 'reply-who');
  who.append(avatar(person, 'reply-sent-avatar'), el('span', 'reply-name', nameOf(person)));
  row.append(who);
  const guest = {
    key: person.id, answer: person.answer ? person.answer.word : '', answerRow: person.answer ? person.answer.row : '', mine: true,
    answerGroups: answerGroupsOf(inv),
  };
  row.append(answerButtons(guest, asEvent(inv), () => {
    reopened.delete(person.id);
    return redraw();
  }, {small: false}));
  return row;
}

function repliesList(replies) {
  if (!replies.length) {
    return null;
  }
  const list = el('ul', 'reply-given');
  for (const r of replies) {
    const item = el('li');
    item.append(el('span', 'reply-given-q', r.text), el('span', 'reply-given-a', r.value));
    list.append(item);
  }
  return list;
}

function sentReplies(replies) {
  if (!replies.length) {
    return null;
  }
  const box = el('div', 'reply-sent-replies');
  const list = el('ul', 'reply-sent-answers');
  for (const r of replies) {
    const item = el('li');
    item.append(el('span', 'reply-sent-q', r.text), el('span', 'reply-sent-a', r.value));
    list.append(item);
  }
  box.append(svg('chat'), list);
  return box;
}

function lockedRow(inv, details, person, redraw) {
  const row = el('div', 'reply-row reply-locked');
  row.append(answeredLine(inv, person, redraw));
  const given = repliesList(givenReplies(details, person));
  if (given) {
    row.append(given);
  }
  return row;
}

export function partyRsvpLink(inv) {
  const link = el('a', 'button', 'RSVP on Gather');
  link.href = appOrigin('gather') + inv.path;
  return link;
}

export function rsvpPanel(inv, details, redraw, sales) {
  if (inv.partyRSVP) {
    return partyRsvpLink(inv);
  }
  const sent = inv.rsvpYes && inv.rsvpNo && details.household.every(p => p.answer) && !missingAnswers(details).length;
  const panel = withTickets(sent ? rsvpSent : rsvpForm, inv, details, redraw, undefined, sales);
  panel.id = 'rsvp';
  if (inv.rsvpYes && !inv.host) {
    panel.append(notesInline(asEvent(inv)));
  }
  return panel;
}

function withTickets(build, inv, details, redraw, changed, sales) {
  const tickets = ticketsPanel(inv, details, changed, sales);
  const slot = person => (person.answer && person.answer.word === 'yes' ? tickets.slot(person.id) : null);
  const panel = build(inv, details, redraw, slot, tickets.guests());
  panel.append(tickets.box);
  return panel;
}

function rsvpSent(inv, details, redraw, slot, guests) {
  const panel = el('section', 'side-card reply-panel reply-sent');
  const head = el('div', 'reply-sent-head');
  const mark = el('span', 'reply-sent-mark');
  mark.append(svg('check'));
  const title = el('div', 'reply-sent-title');
  const words = lookWords(inv.look);
  title.append(el('div', 'side-title', words.rsvpSent), el('div', 'reply-sent-note', words.rsvpSentNote));
  head.append(mark, title, button('Edit', 'edit', 'button button-secondary button-small', () => openRsvp(inv, details, redraw)));
  const list = el('ul', 'reply-sent-list');
  for (const person of details.household.filter(p => p.answer)) {
    const item = el('li', 'reply-sent-item');
    const line = el('div', 'reply-sent-line');
    line.append(avatar(person, 'reply-sent-avatar'), el('span', 'reply-name', nameOf(person)), answerMark(inv, person.answer.word));
    item.append(line);
    const ticket = slot(person);
    if (ticket) {
      item.append(ticket);
    }
    const given = sentReplies(givenReplies(details, person));
    if (given) {
      item.append(given);
    }
    list.append(item);
  }
  panel.append(head, list, guests);
  const familyGiven = details.family ? sentReplies(givenReplies(details, null)) : null;
  if (familyGiven) {
    const block = el('div', 'reply-sent-family');
    block.append(el('div', 'reply-name', `For ${details.family.name}`), familyGiven);
    panel.append(block);
  }
  return panel;
}

function openRsvp(inv, details, redraw) {
  const body = el('div', 'reply-popup');
  const form = latest => withTickets(rsvpForm, inv, latest, again, redraw);
  const again = async () => {
    body.replaceChildren(form(await loadDetails(inv)));
    redraw();
  };
  body.append(form(details));
  popup(lookWords(inv.look).rsvpTitle, body);
}

function rsvpForm(inv, details, redraw, slot, guests) {
  const panel = el('section', 'side-card reply-panel');
  const waiting = details.household.filter(p => !p.answer).length;
  const words = lookWords(inv.look);
  panel.append(el('div', 'side-title', waiting ? words.rsvpAsk : words.rsvpTitle));
  if (!inv.rsvpYes || !inv.rsvpNo) {
    panel.append(el('p', 'hint', 'This invitation takes answers once it goes out.'));
    return panel;
  }
  for (const person of details.household) {
    const ticket = reopened.has(person.id) ? null : slot(person);
    if (personDone(details, person) && !reopened.has(person.id)) {
      panel.append(lockedRow(inv, details, person, redraw));
      if (ticket) {
        panel.append(ticketLine(inv, ticket));
      }
      continue;
    }
    panel.append(answerRow(inv, person, redraw));
    if (ticket) {
      panel.append(ticketLine(inv, ticket));
    }
    const block = personBlock(details, person, redraw);
    if (block) {
      panel.append(block);
    }
  }
  panel.append(guests);
  for (const node of [familyBlock(details, redraw), missingNote(details)]) {
    if (node) {
      panel.append(node);
    }
  }
  return panel;
}
