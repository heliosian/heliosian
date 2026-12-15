import {api} from '/api.js';
import {postFlyer} from '/images.js';
import {queries, rowsOf, write} from '/rail.js';
import {directory, listed, known, contactLine, emailOf, photoOf, wordsOf, gradeOf, isStudent, isParent, isStaff} from '/directory.js';
import {nameRulesWith, ruleOf, ruleRow} from '/listrules.js';
import {keptOff} from '/members.js';
import {keyBetween} from '/order.js';
import {host} from '/guesthost.js';
import {sheetStamp} from '/stamp.js';

const me = () => host.me();
const isParty = e => host.isParty(e);

const names = {groups: {}, people: {}};

nameRulesWith({group: id => names.groups[id] || null, person: id => names.people[id] || 'Someone'});

function onGuestList(id) {
  return `(or (in id (select MEMBER.person (= group ${id})))
              (in id (select EFFECTIVE_MEMBER.person (= group ${id})))
              (in id (select RECIPIENT.person (in message (select MESSAGE.id (= group ${id}) (in kind "invitation" "skip")))))
              (in id (select MEMBER.person (in group (select GROUP.rsvp_yes (= id ${id})))))
              (in id (select MEMBER.person (in group (select GROUP.rsvp_no (= id ${id})))))
              (in id (select MEMBER.person (in group (select GROUP.rsvp_maybe (= id ${id})))))
              (in id (select EFFECTIVE_MEMBER.person (in group (select GROUP.managed_by (= id ${id}))))))`;
}

function ageQuestions(id) {
  return `(from QUESTION (where (= group ${id}) (in asked "kids" "adults")) (columns asked))`;
}

export async function asksChild(e) {
  const a = await queries({ages: ageQuestions(JSON.stringify(e.id))});
  return rowsOf(a.ages, 'QUESTION').length > 0;
}

export async function fetchInvites(e) {
  const id = JSON.stringify(e.id);
  const [a, index] = await Promise.all([queries({
    group: `(from GROUP (where (= id ${id})) (columns kind name slug team_href managed_by visible_to members_visible_to join eligible guests_invited_by flyer auto_invite remind_days resend_days invite_subject invite_message invite_picture theme share_picture rsvp_style rsvp_yes rsvp_no rsvp_maybe maybe added_by status))`,
    inviters: `(from GROUP @g (where (= id ${id}) (invites_guests @g @viewer)) (columns id))`,
    runs: `(from GROUP @g (where (= id ${id}) (runs_list @g)) (columns kind))`,
    hostGroup: `(from GROUP (where (in id (select GROUP.managed_by (= id ${id})))) (columns visible_to))`,
    hosts: `(from MEMBER (where (in group (select GROUP.managed_by (= id ${id}))) (= member "yes")) (columns group person))`,
    members: `(from MEMBER (where (= group ${id})) (columns person member invited opened guest_of added_by added))`,
    paid: `(from PAYMENT (where (= group ${id}) (not (blank for))) (columns for))`,
    effective: `(from EFFECTIVE_MEMBER (where (= group ${id})) (columns person reasons))`,
    rules: `(from RULE (where (= group ${id})) (order order asc) (include target within))`,
    messages: `(from MESSAGE (where (= group ${id}) (in kind "invitation" "skip")) (columns kind from_person created))`,
    copies: `(from RECIPIENT (where (in message (select MESSAGE.id (= group ${id}) (in kind "invitation" "skip"))) (or (not (blank sent)) (blank failed))) (order created asc id asc) (columns message person sent failed detail created))`,
    answers: `(from MEMBER (where (or (in group (select GROUP.rsvp_yes (= id ${id}))) (in group (select GROUP.rsvp_no (= id ${id}))) (in group (select GROUP.rsvp_maybe (= id ${id}))))) (columns group person added added_by seats))`,
    people: `(from PERSON (where ${onGuestList(id)}) (columns name_show name_short source grade classroom slug child google_email))`,
    emails: `(from PERSON_EMAIL (where primary (in person (select PERSON.id ${onGuestList(id)}))) (columns person address))`,
    household: '(from PERSON (where (in id (household @viewer))) (columns name_show))',
    families: '(from GROUP (where (= kind "family")) (columns name slug who_href))',
    notify: '(from PERSON_SETTING (where (= person @viewer) (= app "when") (= key "notify_hosts")) (columns value))',
    ages: ageQuestions(id),
  }), directory()]);
  const g = rowsOf(a.group, 'GROUP')[0];
  const viewer = me().id;
  const host = a.runs.result.length > 0;
  const household = new Set([viewer, ...a.household.result]);
  const people = a.people.resources.PERSON || {};
  const emailOfId = Object.fromEntries(rowsOf(a.emails, 'PERSON_EMAIL').map(x => [x.person, x.address]));
  const dir = Object.fromEntries((await listed()).map(p => [p.id, p]));
  const memberOf = Object.fromEntries(rowsOf(a.members, 'MEMBER').map(m => [m.person, m]));
  const paid = new Set(rowsOf(a.paid, 'PAYMENT').map(p => p.for));
  const effective = new Map(rowsOf(a.effective, 'EFFECTIVE_MEMBER').map(x => [x.person, x]));
  const copies = {};
  for (const c of rowsOf(a.copies, 'RECIPIENT')) {
    copies[c.person] = c;
  }
  for (const [pid, c] of Object.entries(copies)) {
    const m = memberOf[pid];
    if (g.kind !== 'activity' && m && (c.created || '') < (m.added || '')) {
      delete copies[pid];
    }
  }
  const answers = {};
  for (const m of rowsOf(a.answers, 'MEMBER')) {
    answers[m.person] = {row: m.id, word: m.group === g.rsvp_yes ? 'yes' : m.group === g.rsvp_maybe ? 'maybe' : 'no', at: m.added, by: m.added_by, seats: Number(m.seats) || 1};
  }
  const rules = rowsOf(a.rules, 'RULE').map(r => ({...ruleOf(r), order: r.order}));
  for (const r of Object.values(a.rules.resources.GROUP || {})) {
    names.groups[r.id] = r;
  }
  const nameOf = pid => (people[pid] && people[pid].name_show) || (dir[pid] && dir[pid].name_show) || 'Someone';
  for (const pid of Object.keys(people)) {
    names.people[pid] = nameOf(pid);
  }
  const families = Object.fromEntries(rowsOf(a.families, 'GROUP').map(f => [f.id, f]));
  const familyOf = id => {
    const f = (index.families[id] || []).map(fid => families[fid]).find(Boolean);
    return f ? {key: f.slug || f.id, name: f.name, href: f.who_href, photo: photoOf({id: f.id})} : null;
  };
  const rowFor = pid => {
    const d = dir[pid];
    const p = people[pid] || d || {};
    const m = memberOf[pid];
    const family = familyOf(pid) || (m && m.guest_of ? familyOf(m.guest_of) : null);
    const copy = copies[pid];
    const answer = answers[pid];
    const excluded = keptOff(m, g.kind);
    const onList = !excluded && (effective.has(pid) || Boolean(copy));
    const outside = p.source === 'guest';
    const email = emailOfId[pid] || p.google_email || (d ? emailOf(d) : '');
    const reasons = (effective.get(pid) || {reasons: ''}).reasons.split(', ').filter(Boolean);
    const byRule = reasons.find(w => w.startsWith('rule'));
    return {
      key: pid, id: pid, email, name: nameOf(pid), photoUrl: d ? photoOf(d) : '',
      line: d ? contactLine(d) : outside ? 'Outside the directory' : '', words: d ? wordsOf(d) : 'Outside the directory', outside, child: p.child === 'Yes',
      isStudent: Boolean(d && isStudent(d)), isParent: Boolean(d && isParent(d)), isStaff: Boolean(d && isStaff(d)),
      grade: d && isStudent(d) ? gradeOf(d) : '', grades: d && isStudent(d) && gradeOf(d) ? [gradeOf(d)] : [], classrooms: [],
      answerGroups: {yes: g.rsvp_yes || '', no: g.rsvp_no || '', maybe: g.maybe === 'Yes' ? g.rsvp_maybe || '' : ''},
      answer: answer ? answer.word : '', seats: answer?.word === 'yes' ? (g.rsvp_style === 'party' ? answer.seats : 1) : 0, answerRow: answer ? answer.row : '', answeredAt: answer ? answer.at : '', answeredBy: answer && answer.by && answer.by !== pid ? nameOf(answer.by) : '',
      invited: onList, excluded: Boolean(excluded), sent: Boolean(copy), pending: onList && !copy, opened: m ? m.opened || '' : '',
      memberRow: m || null, byRule: Boolean(byRule), byHand: Boolean(m && (m.member === 'yes' || m.invited === 'yes')), via: byRule && !(m && (m.member === 'yes' || m.invited === 'yes')) ? 'group:' + byRule : '',
      volunteer: g.kind === 'activity' && Boolean(m && m.member === 'yes'),
      guestOf: m && m.guest_of ? m.guest_of : '', guestOfName: m && m.guest_of ? nameOf(m.guest_of) : '',
      household: family ? family.key : m && m.guest_of ? m.guest_of : pid, familyHref: family ? family.href : '', familyName: family ? family.name : '', familyPhoto: family ? family.photo : '',
      invitedBy: m && m.added_by && !host ? nameOf(m.added_by) : '', invitedAt: m ? m.added || '' : '',
      mine: host || household.has(pid) || Boolean(m && m.guest_of && household.has(m.guest_of)),
      ticket: isParty(e) && m && m.member === 'yes' ? (paid.has(pid) ? 'ticket' : 'free') : '',
      warning: copy && copy.failed ? 'bounced' : '', warningWords: copy && copy.failed ? `Mail to this address failed: ${copy.detail || 'it could not be delivered'}.` : '',
    };
  };
  const listed_ = [...new Set([...effective.keys(), ...Object.keys(copies), ...Object.keys(answers)])].map(rowFor).filter(r => !r.excluded);
  const hostRows = rowsOf(a.hosts, 'MEMBER');
  const hostGroup = rowsOf(a.hostGroup, 'GROUP')[0];
  const sent = rowsOf(a.messages, 'MESSAGE').some(m => m.kind === 'invitation');
  const mine = listed_.filter(r => (household.has(r.key) || (r.guestOf && household.has(r.guestOf))) && (r.invited || r.answer));
  const notifyRow = rowsOf(a.notify, 'PERSON_SETTING')[0] || null;
  const myRow = memberOf[viewer];
  const mayInvite = host || a.inviters.result.length > 0;
  return {
    id: e.id, answerWords: e.answerWords, group: g, host, sent, rules, mine, mayInvite, memberRows: Object.values(memberOf).filter(m => people[m.person]),
    list: host ? listed_ : listed_.filter(r => r.answer !== 'no'),
    coming: host ? listed_ : listed_.map(r => (r.answer === 'no' ? {...r, answer: ''} : r)),
    counts: {yes: listed_.reduce((total, r) => total + r.seats, 0), maybe: listed_.filter(r => r.answer === 'maybe').length, no: listed_.filter(r => r.answer === 'no').length},
    maybe: g.maybe === 'Yes',
    askChild: rowsOf(a.ages, 'QUESTION').length > 0,
    remindDays: g.remind_days || '', resendDays: g.resend_days || '',
    hosts: hostRows.map(h => ({...rowFor(h.person), memberRow: h})),
    managedBy: g.managed_by || '', hostsHidden: Boolean(hostGroup) && !hostGroup.visible_to,
    listPrivate: !g.members_visible_to, guests: g.kind === 'activity' ? Boolean(g.guests_invited_by) : g.join === 'others', autoInvite: g.auto_invite === 'Yes',
    notifyMe: Boolean(notifyRow && notifyRow.value.split(',').map(s => s.trim()).includes(e.id)), notifyRow,
    flyer: g.flyer ? `/api/blob/${e.id}/flyer` : '',
    party: isParty(e), linked: e.source === 'celebrate' || e.source === 'team',
    can: {opened: Boolean(effective.has(viewer) || copies[viewer]) && !(myRow && myRow.opened)},
    myRow: myRow || null,
    takenOff: host && g.kind !== 'activity' ? Object.values(memberOf).filter(m => m.member === 'excluded').map(m => ({...rowFor(m.person), memberRow: m})) : [],
  };
}

export async function noteOpened(e, view) {
  const at = sheetStamp();
  await write([view.myRow ? {set: view.myRow.id, cells: {opened: at}} : {insert: 'MEMBER', row: {group: e.id, person: me().id, opened: at}}]);
}

export async function answerFor(row, word) {
  const batch = row.answerRow ? [{delete: row.answerRow}] : [];
  const group = word ? row.answerGroups[word] : '';
  if (word && !group) {
    throw new Error('This guest list takes answers once its invitation goes out.');
  }
  if (group) {
    batch.push({insert: 'MEMBER', row: {group, person: row.key, member: 'yes', added_by: me().id, added: sheetStamp()}});
  }
  if (batch.length) {
    await write(batch);
  }
}

export function sendTo(e, people) {
  return api('POST', '/api/do/invite', {group: e.id, people});
}

export function sendAgain(e, people) {
  return api('POST', '/api/do/invite', {group: e.id, people, again: true});
}

export function sendPending(e) {
  return api('POST', '/api/do/invite', {group: e.id});
}

export function skip(e, people) {
  return api('POST', '/api/do/invite', {group: e.id, people, skip: true});
}

export async function addPeople(e, view, people) {
  const helios = [];
  const families = new Map();
  for (const p of people) {
    const d = p.email ? known(p.email) : null;
    if (d) {
      helios.push({person: d.id});
      continue;
    }
    const key = p.household || p.email || p.name;
    families.set(key, [...(families.get(key) || []), {name: p.name, email: p.email || '', child: Boolean(p.child)}]);
  }
  const send = !view.host;
  if (helios.length) {
    await api('POST', '/api/do/add-guests', {group: e.id, people: helios, send});
  }
  for (const family of families.values()) {
    await api('POST', '/api/do/add-guests', {group: e.id, people: family, family: family.length > 1, send});
  }
}

export function bringGuest(e, body) {
  const d = body.email ? known(body.email) : null;
  const guest = d ? {person: d.id} : {name: body.name, email: body.email || '', child: Boolean(body.child)};
  return api('POST', '/api/do/add-guests', {group: e.id, people: [guest], guest_of: body.of, answer: body.answer, send: Boolean(body.invite)});
}

export function changeGuestEmail(e, row, email) {
  return api('POST', '/api/do/change-guest-email', {group: e.id, person: row.key, email});
}

export function takeOff(e, row) {
  return api('POST', '/api/do/remove-guest', {group: e.id, person: row.key});
}

export function setPublicList(e, on) {
  return write([{set: e.id, cells: {members_visible_to: on ? host.everyone() : ''}}]);
}

export function setGuestsInvite(e, view, on) {
  const cells = view.group.kind === 'activity' ? {guests_invited_by: on ? e.id : ''} : on ? {join: 'others', eligible: e.id} : {join: '', eligible: ''};
  return write([{set: e.id, cells}]);
}

export function setAutoInvite(e, on) {
  return write([{set: e.id, cells: {auto_invite: on}}]);
}

export function setMaybe(e, on) {
  return write([{set: e.id, cells: {maybe: on}}]);
}

export async function setSlug(e, slug) {
  try {
    await write([{set: e.id, cells: {slug}}]);
  } catch (err) {
    if (err.message.includes('two rows have the slug')) {
      throw new Error(`${location.host}/g/${slug} is taken. Try another word.`);
    }
    throw err;
  }
}

export function setSharePicture(e, file) {
  const form = new FormData();
  form.append('group', e.id);
  form.append('picture', file, file.name || 'picture');
  return api('POST', '/api/do/share-picture', form);
}

export function clearSharePicture(e) {
  return write([{set: e.id, cells: {share_picture_original: ''}}]);
}

export function setDays(e, column, days) {
  return write([{set: e.id, cells: {[column]: days}}]);
}

export function setInviteEmail(e, cells) {
  return write([{set: e.id, cells}]);
}

export function setFlyer(e, image) {
  if (image) {
    return postFlyer(e.id, image);
  }
  return write([{set: e.id, cells: {flyer_original: ''}}]);
}

export async function setNotifyMe(e, view, on) {
  const now = view.notifyRow ? view.notifyRow.value.split(',').map(s => s.trim()).filter(Boolean) : [];
  const next = on ? [...new Set([...now, e.id])] : now.filter(x => x !== e.id);
  if (!view.notifyRow) {
    await write([{insert: 'PERSON_SETTING', row: {person: me().id, app: 'when', key: 'notify_hosts', value: next.join(', ')}}]);
    return;
  }
  await write([{set: view.notifyRow.id, cells: {value: next.join(', ')}}]);
}

export function addHost(e, view, person) {
  const batch = [{insert: 'MEMBER', row: {group: view.managedBy, person, member: 'yes', added_by: me().id, added: sheetStamp()}}];
  if (e.hostsAreGuests && !view.list.some(r => r.key === person)) {
    batch.push({insert: 'MEMBER', row: {group: e.id, person, member: 'yes', added_by: me().id, added: sheetStamp()}});
  }
  return write(batch);
}

export function removeHost(e, view, host) {
  return write([{delete: host.memberRow.id}]);
}

export function setHostsHidden(e, view, hidden) {
  return write([{set: view.managedBy, cells: {visible_to: hidden ? '' : view.managedBy}}]);
}

export async function saveRules(e, view, rules) {
  const batch = view.rules.map(r => ({delete: r.id}));
  let order = '';
  for (const r of rules) {
    order = keyBetween(order, null);
    batch.push({insert: 'RULE', row: ruleRow(e.id, r, order)});
  }
  if (batch.length) {
    await write(batch);
  }
}

export async function addRules(e, view, rules) {
  let last = view.rules.length ? view.rules[view.rules.length - 1].order || '' : '';
  const batch = [];
  for (const rule of rules) {
    last = keyBetween(last, null);
    batch.push({insert: 'RULE', row: ruleRow(e.id, rule, last)});
  }
  await write(batch);
}

export function putBack(rows) {
  return write(rows.map(r => ({set: r.memberRow.id, cells: {member: ''}})));
}

export function previewRules(e, view, rules) {
  const hand = view.memberRows.map(r => ({person: r.person, member: r.member, invited: r.invited}));
  return api('POST', '/api/do/draft-members', {list: e.id, rules: rules.map(r => ({exclude: r.exclude, target: r.target, replace_with: r.replace_with, within: r.within, person: r.person, search: r.search})), members: hand});
}

export function mailList(e, body) {
  return api('POST', '/api/do/guest-mail', {group: e.id, ...body});
}

export function cancelEvent(e, notify, note, subject) {
  return mailList(e, {kind: 'cancel', notify, text: note || '', subject: subject || ''});
}

export function sendUpdate(e) {
  return mailList(e, {kind: 'update'});
}

export function deleteEvent(e) {
  return write([{set: e.id, cells: {status: 'closed'}}]);
}
