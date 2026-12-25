import {googleCalendarLink, parseWhen, sameDay} from '/datecard.js';
import {api, visitor, pictureRoot} from '/api.js';
import {queries, rowsOf} from '/rail.js';
import {availabilityOf, offSaleWords} from '/calendar.js';
import {directory, emailOf, photoOf, isStudent, isParent, isStaff, gradeOf, relativesOf} from '/directory.js';
import {chipsOf, withoutChips, plain} from '/markdown.js';
import {invitationColumns, gatherInvitation, inviteOf, lookThemes, pageOf, guestListWords, askDetails} from '/invitation.js';
import {loadSales} from '/tickets.js';
import {loadThemes, lookFrom} from '/themes.js';
import {gradebandsOf} from '/gradebands.js';

const linkedInvitation = `${gatherInvitation} (in id (select GROUP.invitation (= kind "celebration") (!= status "closed")))`;

export const state = {model: null, ahead: null, celebration: '', tab: 'upcoming', hostingTab: 'mine', category: '', showPast: true};

export function shownCelebration() {
  return state.celebration || state.model.latest;
}

export function shownInvitation() {
  const c = celebration(shownCelebration());
  return c ? c.inv : null;
}

export function shownLook() {
  const c = celebration(shownCelebration());
  return c ? c.siteLook : null;
}

export function familyShown(p) {
  return p.celebration === shownCelebration() && (state.showPast || p.availability !== 'past');
}

const byId = new Map();

function groupBy(rows, key) {
  const out = {};
  for (const row of rows) {
    (out[row[key]] = out[row[key]] || []).push(row);
  }
  return out;
}

function statusOf(g) {
  if (!g.visible_to) {
    return 'Hidden';
  }
  return g.status === 'pending' ? 'Pending' : 'Open';
}

export function summaryOf(description) {
  const first = withoutChips(description).split(/\n\s*\n/).map(s => s.trim()).find(s => s && !s.startsWith('>')) || '';
  return plain(first);
}

function linksOf(markdown) {
  return [...(markdown || '').matchAll(/\[([^\]]+)\]\((https?:\/\/[^)\s]+)\)/g)].map(m => ({text: m[1], url: m[2]}));
}

function sharePictureOf(g) {
  return {sharePicture: g.share_picture || '', sharePictureUrl: g.share_picture ? `${pictureRoot}${g.id}/share_picture?c=${g.share_picture}` : ''};
}

async function visitorAnswers(names) {
  const asked = window.visitorModel || fetch('/open/celebrate/model');
  window.visitorModel = null;
  const res = await asked;
  if (!res.ok) {
    throw new Error(await res.text());
  }
  const answer = await res.json();
  const out = {counts: answer.counts};
  for (const name of new Set([...names, ...Object.keys(answer.results)])) {
    out[name] = {result: answer.results[name] || [], resources: answer.resources};
  }
  return out;
}

function modelAnswers(named) {
  return visitor ? visitorAnswers(Object.keys(named)) : queries(named);
}

export function visitorView(inv) {
  return api('GET', `/open/invitation/${inv.id}`);
}

function askAhead(celebrations) {
  if (!['/', '/rsvp'].includes(location.pathname)) {
    return null;
  }
  const kept = location.pathname === '/rsvp' && celebrations.find(c => c.id === state.celebration);
  const inv = (kept || celebrations[0])?.inv;
  if (!inv) {
    return null;
  }
  if (visitor) {
    return {id: inv.id, view: inv.status === 'cancelled' ? undefined : visitorView(inv)};
  }
  const answers = inv.status !== 'cancelled' && !inv.passed && !inv.partyRSVP;
  return {id: inv.id, details: askDetails(inv), sales: answers ? loadSales(inv) : undefined};
}

export async function loadModel() {
  const [a, dir] = await Promise.all([modelAnswers({
    viewer: '(from PERSON (where (= id @viewer)))',
    household: '(from PERSON (where (in id (household @viewer))) (columns name_show))',
    admin: '(from APP (where (= key "celebrate") (admin_of "celebrate")) (columns key))',
    students: '(from GROUP (where (= id (slug "students"))) (columns slug))',
    adults: '(from GROUP (where (= id (slug "adults"))) (columns slug))',
    runs: '(from GROUP @g (where (in kind "party" "celebration" "category") (runs_list @g)) (columns kind))',
    runsCelebrations: '(from GROUP @g (where (= kind "celebration") (runs_celebration @g)) (columns kind))',
    celebrations: '(from GROUP (where (= kind "celebration") (!= status "closed")) (order start desc))',
    celebrationPages: '(from CELEBRATION_PAGE (order order asc))',
    categories: '(from GROUP (where (= kind "category") (in parent (select GROUP.id (= kind "celebration")))) (order order asc))',
    parties: '(from GROUP (where (= kind "party") (!= status "closed")) (order start asc))',
    tickets: '(from MEMBER (where (or (in group (select GROUP.id (= kind "party"))) (in group (select GROUP.waitlist (= kind "party"))))) (include person))',
    hosts: '(from MEMBER (where (in group (select GROUP.managed_by (= kind "party")))) (columns group person member))',
    yes: '(from MEMBER (where (in group (select GROUP.rsvp_yes (= kind "party")))) (columns group person))',
    no: '(from MEMBER (where (in group (select GROUP.rsvp_no (= kind "party")))) (columns group person))',
    payments: '(from PAYMENT (where (in group (select GROUP.id (in kind "party" "celebration")))) (include person for))',
    top: '(from GROUP (where (= kind "category") (= slug "celebrate")) (columns slug visible_to members_visible_to))',
    invitations: '(from MESSAGE (where (= kind "invitation") (in group (select GROUP.id (= kind "party")))) (columns group))',
    eligible: '(from EFFECTIVE_MEMBER (where (in group (select GROUP.eligible (= kind "party"))) (in person (household @viewer))) (columns group person))',
    photos: '(from PHOTO (where ready (in group (select GROUP.id (in kind "party" "celebration")))) (order order asc) (columns group))',
    families: '(from GROUP (where (= kind "family")) (columns name slug who_href))',
    guests: '(from PERSON (where (= source "guest")) (order name_sort asc) (columns name_show))',
    settings: '(from SETTING (where (= app "celebrate")))',
    everyone: '(from GROUP (where (= slug "everyone")) (columns name))',
    classrooms: '(from GROUP (where (= kind "classroom")) (order order asc) (columns name color parent))',
    gradebands: '(from GROUP (where (= kind "gradeband")) (columns name))',
    linked: `(from GROUP @g (where ${linkedInvitation}) ${invitationColumns})`,
    linkedHosted: `(from GROUP @g (where ${linkedInvitation} (runs_list @g)) (columns kind))`,
    linkedPages: `(from INVITE_PAGE (where (in group (select GROUP.id ${linkedInvitation}))) (order order asc) (columns group order title body background picture))`,
    linkedHosts: `(from EFFECTIVE_MEMBER (where (in group (select GROUP.managed_by ${linkedInvitation}))) (columns group person))`,
    highlights: `(from PHOTO (where ready (in highlight (select GROUP.id ${linkedInvitation}))) (order order asc) (columns highlight))`,
  }), directory()]);
  const viewer = visitor ? {id: '', name_show: ''} : rowsOf(a.viewer, 'PERSON')[0];
  const admin = a.admin.result.length > 0;
  const students = a.students.result[0] || '';
  const runs = new Set(a.runs.result);
  const runsCelebrations = new Set(a.runsCelebrations.result);
  const now = new Date();
  const people = {...(a.tickets.resources.PERSON || {}), ...(a.payments.resources.PERSON || {})};
  const nameOf = id => (dir.byId[id] && dir.byId[id].name_show) || (people[id] && people[id].name_show) || '';
  const emailOfId = id => (id ? emailOf({id}) : '');
  const settings = {};
  for (const s of rowsOf(a.settings, 'SETTING')) {
    settings[s.key] = s.value;
  }
  const picture = {};
  for (const ph of rowsOf(a.photos, 'PHOTO')) {
    picture[ph.group] = picture[ph.group] || ph.id;
  }
  const imageOf = id => (picture[id] ? `${pictureRoot}${picture[id]}/image` : '');
  const families = {};
  for (const f of rowsOf(a.families, 'GROUP')) {
    families[f.id] = f;
  }
  const household = new Set([viewer.id, ...a.household.result]);
  const viewerIsStudent = isStudent(viewer);

  const celebrations = rowsOf(a.celebrations, 'GROUP').map(c => ({
    id: c.id, code: c.slug || c.id, title: c.name, subtitle: c.subtitle || '', start: c.start || '', end: c.end || '',
    location: c.location || '', address: c.address || '', description: c.description || '', links: linksOf(c.description),
    image: picture[c.id] || '', imageUrl: imageOf(c.id), salesClosed: c.sales_closed === 'Yes', ...sharePictureOf(c), adding: c.adding || '', invitation: c.invitation || '', row: c,
  }));
  const ownPages = rowsOf(a.celebrationPages, 'CELEBRATION_PAGE');
  const allPages = [...ownPages, ...(visitor ? rowsOf(a.lockedPages, 'CELEBRATION_PAGE') : [])];
  for (const c of celebrations) {
    c.locked = new Set(allPages.filter(p => p.group === c.id && !p.title && !isMenuSlug(p.slug)).map(p => p.slug));
    c.pages = ownPages.filter(p => p.group === c.id && p.title && !isMenuSlug(p.slug)).map(p => ({id: p.id, celebration: c.id, slug: p.slug, title: p.title, body: p.body || '', ...placeOf(p.order), audience: p.audience || ''})).sort(byOrder);
    c.menuRows = new Map(allPages.filter(p => p.group === c.id && isMenuSlug(p.slug)).map(p => [p.slug, p]));
  }
  const linkedRows = rowsOf(a.linked, 'GROUP');
  const pageRows = rowsOf(a.linkedPages, 'INVITE_PAGE');
  const hostRows = rowsOf(a.linkedHosts, 'EFFECTIVE_MEMBER');
  const highlightRows = rowsOf(a.highlights, 'PHOTO');
  for (const c of celebrations) {
    const row = linkedRows.find(g => g.id === c.invitation);
    c.inv = row ? inviteOf(row, a.linkedHosted.result.includes(row.id)) : null;
    if (c.inv) {
      c.inv.allPages = pageRows.filter(p => p.group === c.inv.id).map(pageOf);
      c.inv.highlights = highlightRows.filter(p => p.highlight === c.inv.id).map(p => ({id: p.id, thumb: `${pictureRoot}${p.id}/thumbnail`, image: `${pictureRoot}${p.id}/image`}));
      c.inv.hostNames = hostRows.filter(m => m.group === c.inv.managers).map(m => nameOf(m.person)).filter(Boolean);
    }
    c.look = c.inv ? c.inv.look : null;
    c.siteLook = c.row.theme ? lookFrom({theme: c.row.theme}) : c.look;
  }
  state.ahead = askAhead(celebrations);
  await loadThemes([...celebrations.filter(c => c.inv).flatMap(c => lookThemes(c.inv)), ...celebrations.filter(c => c.siteLook).map(c => c.siteLook.theme)]);
  for (const c of celebrations.filter(x => x.inv)) {
    c.inv.pages = menuList(c).filter(item => item.entry && item.entry.invite && item.entry.shown).map(item => item.entry.invite);
  }
  const celebrationIds = new Set(celebrations.map(c => c.id));
  const closedSales = new Set(celebrations.filter(c => c.salesClosed).map(c => c.id));
  const categoryRows = rowsOf(a.categories, 'GROUP');
  const categoryIds = new Set(categoryRows.map(c => c.id));
  const categories = categoryRows.map(c => ({id: c.id, title: c.name, celebration: c.parent, order: c.order, row: c}));
  const categoryParent = Object.fromEntries(categoryRows.map(c => [c.id, c.parent]));
  const latestId = celebrations[0] ? celebrations[0].id : '';

  const members = groupBy(rowsOf(a.tickets, 'MEMBER'), 'group');
  const hostsOf = groupBy(rowsOf(a.hosts, 'MEMBER'), 'group');
  const said = {};
  for (const [answer, word] of [[a.yes, 'yes'], [a.no, 'no']]) {
    for (const m of rowsOf(answer, 'MEMBER')) {
      said[m.group + '/' + m.person] = word;
    }
  }
  const paymentsOf = groupBy(rowsOf(a.payments, 'PAYMENT'), 'group');
  const invited = new Set(rowsOf(a.invitations, 'MESSAGE').map(m => m.group));
  const eligibleHas = new Set(rowsOf(a.eligible, 'EFFECTIVE_MEMBER').map(e => e.group + '/' + e.person));

  const familyOf = id => {
    const f = (dir.families[id] || []).map(fid => families[fid]).find(Boolean);
    return f ? {key: f.slug || f.id, name: f.name, href: f.who_href, photo: photoOf({id: f.id})} : null;
  };
  const kindOf = d => (!d ? 'Guest' : isStudent(d) ? 'Student' : isStaff(d) ? 'Staff' : isParent(d) ? 'Parent' : 'Guest');
  const lineOf = (d, m) => {
    switch (kindOf(d)) {
      case 'Student':
        return gradeOf(d);
      case 'Staff':
        return d.job_title || 'Staff';
      case 'Parent': {
        const kids = relativesOf(d, 'children').map(k => (gradeOf(k) ? `${k.name_show} (${gradeOf(k)})` : k.name_show));
        return kids.length ? 'Parent to ' + kids.join(', ') : 'Parent';
      }
    }
    return m.guest_of && m.guest_of !== m.person ? 'Guest of ' + nameOf(m.guest_of) : 'Guest';
  };

  const parties = [];
  for (const g of rowsOf(a.parties, 'GROUP')) {
    const under = categoryIds.has(g.parent) ? categoryParent[g.parent] : g.parent;
    if (!celebrationIds.has(under)) {
      continue;
    }
    const tickets = (members[g.id] || []).filter(m => m.member === 'yes');
    const waits = (members[g.waitlist] || []).filter(m => m.member === 'yes');
    const payments = (paymentsOf[g.id] || []).filter(p => p.status !== 'cancelled');
    const paidFor = {};
    for (const p of payments) {
      if (p.for && (!paidFor[p.for] || p.added > paidFor[p.for].added)) {
        paidFor[p.for] = p;
      }
    }
    const hostRows = (hostsOf[g.managed_by] || []).filter(m => m.member === 'yes');
    const hostIds = hostRows.map(m => m.person);
    const edit = runs.has(g.id);
    const counts = visitor ? a.counts[g.id] : {tickets: tickets.length, waitlist: waits.length};
    const sold = counts.tickets;
    const capacity = Number(g.capacity) || 0;
    const availability = availabilityOf(g, sold, now);
    const pastCelebration = under !== latestId;
    const closedForGood = pastCelebration && availability === 'past';
    const isInvited = invited.has(g.id);
    const attendee = (m, status) => {
      const d = dir.byId[m.person] || null;
      const pay = status === 'Ticket' ? paidFor[m.person] : null;
      const family = familyOf(m.person) || (m.guest_of ? familyOf(m.guest_of) : null);
      const mine = household.has(m.person) || household.has(m.guest_of) || household.has(m.added_by) || Boolean(pay && household.has(pay.person));
      const sees = edit || admin || mine;
      const rsvp = said[g.rsvp_yes + '/' + m.person] || said[g.rsvp_no + '/' + m.person] || 'none';
      return {
        ticketId: m.id, person: m.person, email: emailOfId(m.person), name: nameOf(m.person) || (m.guest_of ? `Guest of ${nameOf(m.guest_of)}` : 'Guest'),
        photoUrl: d ? photoOf(d) : '', kind: kindOf(d), grade: d && isStudent(d) ? gradeOf(d) : '', line: lineOf(d, m),
        status, quantity: 1, added: m.added || '', mine, guestOf: m.guest_of || '', addedById: m.added_by || '',
        purchaser: sees && pay ? emailOfId(pay.person) : '', purchaserName: sees && pay ? nameOf(pay.person) : '',
        price: sees && pay ? Number(pay.amount) || 0 : 0, paid: sees && pay ? pay.status || 'owed' : '', note: sees ? m.note || '' : '', addedBy: sees && m.added_by ? nameOf(m.added_by) : '',
        rsvp: isInvited ? rsvp : '',
        household: family ? family.key : m.guest_of || m.person, familyHref: family ? family.href : '', familyName: family ? family.name : '', familyPhoto: family ? family.photo : '',
        can: {reassign: edit || mine, delete: edit || mine},
      };
    };
    const unnamed = m => !nameOf(m.person) && m.guest_of;
    const waiting = [];
    const byRequester = {};
    for (const m of [...waits].sort((x, y) => (x.added || '').localeCompare(y.added || ''))) {
      if (unnamed(m) && byRequester[m.guest_of]) {
        byRequester[m.guest_of].quantity++;
        byRequester[m.guest_of].extra.push({id: m.id, person: m.person});
        continue;
      }
      const w = {...attendee(m, 'Waitlist'), extra: []};
      byRequester[m.person] = w;
      waiting.push(w);
    }
    const chips = [...chipsOf(g.description), ...(g.restriction ? [g.restriction] : [])];
    const description = withoutChips(g.description);
    const p = {
      id: g.id, partyId: g.id, prettyId: g.slug || '', path: g.path,
      title: g.name, subtitle: g.subtitle || '', description, summary: summaryOf(g.description), chips, audience: chips.join(' · '),
      hosts: '', hostRows, hostPeople: hostIds.map(id => ({id, email: emailOfId(id), name: nameOf(id), photoUrl: dir.byId[id] ? photoOf(dir.byId[id]) : ''})),
      category: categoryIds.has(g.parent) ? g.parent : '', celebration: under,
      start: g.start || '', end: g.end || '', location: g.location || '', address: g.address || '',
      image: picture[g.id] || '', imageUrl: imageOf(g.id), flyer: g.flyer || '', flyerUrl: g.flyer ? `${pictureRoot}${g.id}/flyer?c=${g.flyer}` : '', ...sharePictureOf(g),
      price: Number(g.price) || 0, unit: g.unit || '', capacity, minimum: Number(g.minimum) || 0,
      ticketsOpen: g.join === 'direct', waitlist: Boolean(g.waitlist), waitlistGroup: g.waitlist || '',
      adults: g.eligible !== students, students: !g.eligible || g.eligible === students,
      parentAttendance: g.parent_attendance || '', parentTicket: g.parent_ticket_required === 'Yes',
      status: statusOf(g), availability, sold, waiting: counts.waitlist,
      owed: payments.filter(x => !x.status && household.has(x.person)).map(x => ({id: x.id, amount: Number(x.amount) || 0})),
      raised: payments.reduce((n, x) => n + (Number(x.amount) || 0), 0), remaining: capacity ? Math.max(0, capacity - sold) : 0,
      attendees: tickets.map(m => attendee(m, 'Ticket')), waitlisted: waiting,
      hosting: hostIds.includes(viewer.id), invited: isInvited,
      admits: [...household].filter(id => !g.eligible || eligibleHas.has(g.eligible + '/' + id)).map(emailOfId).filter(Boolean),
      salesClosed: closedSales.has(under), pastCelebration,
      can: {
        edit, status: runsCelebrations.has(under), add: edit && !closedForGood,
        buy: !viewerIsStudent && ((edit && !closedForGood) || (availability === 'available' && !closedSales.has(under))),
        'join-waitlist': !viewerIsStudent && availability === 'waitlist' && !closedSales.has(under),
      },
      row: g,
    };
    parties.push(p);
  }

  const person = id => {
    const d = dir.byId[id];
    return {id, email: emailOfId(id), name: nameOf(id), photoUrl: d ? photoOf(d) : '', isStudent: Boolean(d && isStudent(d)), isParent: Boolean(d && isParent(d)), isStaff: Boolean(d && isStaff(d))};
  };
  const others = a.household.result.filter(id => id !== viewer.id).map(person);
  const user = {...person(viewer.id), name: viewer.name_show, initial: (viewer.name_show || '?')[0].toUpperCase(),
    adults: others.filter(o => !o.isStudent), children: others.filter(o => o.isStudent)};
  const latest = celebrations[0] || null;
  applyModel({
    user,
    admin,
    roleGroups: {adults: a.adults.result[0] || '', students},
    curates: admin || runsCelebrations.size > 0,
    runsCelebrations,
    inviteCounts: a.counts || {},
    can: {host: admin || Boolean(latest && latest.adding === 'approval')},
    settings: {partiesIntro: settings['Parties Intro'] || '', ticketNote: settings['Ticket Note'] || ''},
    settingRows: rowsOf(a.settings, 'SETTING'),
    latest: latest ? latest.id : '',
    billable: [user, ...user.adults].filter(x => !x.isStudent && x.email).map(x => x.email),
    celebrations,
    categories,
    parties,
    guests: rowsOf(a.guests, 'PERSON').filter(g => g.name_show).map(g => ({id: g.id, name: g.name_show})),
    top: rowsOf(a.top, 'GROUP')[0] || null,
    everyone: (rowsOf(a.everyone, 'GROUP')[0] || {}).id || '',
    classrooms: rowsOf(a.classrooms, 'GROUP').map(c => ({id: c.id, name: c.name, color: c.color || '', gradeband: (rowsOf(a.gradebands, 'GROUP').find(b => b.id === c.parent) || {}).name || ''})),
    payments: rowsOf(a.payments, 'PAYMENT').map(x => ({...x, payerName: nameOf(x.person), payerEmail: emailOfId(x.person), forName: nameOf(x.for)})),
  });
}

function applyModel(model) {
  state.model = model;
  byId.clear();
  for (const p of model.parties) {
    byId.set(p.id, p);
  }
  if (!state.celebration || !model.celebrations.some(c => c.id === state.celebration)) {
    state.celebration = model.latest;
  }
}

export function me() {
  return state.model.user;
}

export function settings() {
  return state.model.settings;
}

export function party(id) {
  return byId.get(id) || null;
}

export function celebration(id) {
  return state.model.celebrations.find(c => c.id === id) || null;
}

export function celebrationByCode(code) {
  const want = (code || '').toLowerCase();
  return state.model.celebrations.find(c => c.code.toLowerCase() === want || c.id === code) || null;
}

export function currentCelebration() {
  return celebration(state.celebration);
}

export function category(id) {
  return state.model.categories.find(c => c.id === id) || null;
}

export function categoriesOf(celebrationId) {
  return state.model.categories.filter(c => c.celebration === celebrationId);
}

export function parties(id) {
  return state.model.parties.filter(p => p.celebration === (id || state.celebration));
}

export function partyPath(p) {
  return p.path;
}

export function highlightYears(c) {
  if (c.inv && c.inv.highlights.length) {
    return [c];
  }
  return state.model.celebrations.filter(x => x.inv && x.inv.highlights.length && x.start && x.start < c.start);
}

export function celebrationLabel(c) {
  return c.start ? `${c.title} (${c.start.slice(0, 4)})` : c.title;
}

function celebrationBase(c) {
  return c.id === state.model.latest ? '' : `/celebrations/${encodeURIComponent(c.code)}`;
}

export function celebrationPagePath(page) {
  return celebrationBase(celebration(page.celebration)) + '/' + page.slug;
}

const menuEntries = {
  _invitation: {label: () => 'Invitation'},
  _photos: {label: () => 'Photos', listed: true, audience: true},
  _guests: {label: c => (c.inv ? guestListWords(c.inv) : 'Who’s coming'), listed: true, audience: true, invitation: true},
  _manage: {label: () => 'Manage list', listed: true, invitation: true},
  _questions: {label: () => 'Questions', listed: true, invitation: true},
  _notes: {label: () => 'Notes from guests', listed: true, invitation: true},
  _money: {label: () => 'Money', listed: true},
  _donate: {label: () => 'Donate a Party', audience: true},
};

const invitePrefix = '_invite-';

export const buttonPrefix = '_button-';

function placeOf(stored) {
  const raw = stored || '';
  return {order: raw.replace(/^-/, ''), unlisted: raw.startsWith('-')};
}

function isMenuSlug(slug) {
  return (slug || '').startsWith('_');
}

function definitionOf(c, slug) {
  if (slug.startsWith(invitePrefix)) {
    const invite = c.inv.allPages.find(p => invitePrefix + p.id === slug);
    return {label: () => invite.title, listed: true, audience: true, invite};
  }
  if (slug.startsWith(buttonPrefix)) {
    return {label: () => c.menuRows.get(slug).title || '', audience: true, custom: true};
  }
  return menuEntries[slug];
}

export function menuRowShown(row) {
  return !row || (Boolean(row.title) && row.audience !== 'private');
}

export function menuEntry(c, slug) {
  const def = definitionOf(c, slug);
  const row = c.menuRows.get(slug);
  const own = row && row.title && row.title !== slug ? row.title : '';
  const standard = def.label(c);
  return {
    slug, row, own, standard, label: own || standard, shown: menuRowShown(row),
    audience: (row && row.audience) || '', hasAudience: Boolean(def.audience), ...placeOf(row && row.order),
    invite: def.invite || null, custom: Boolean(def.custom), href: (row && row.body) || '',
  };
}

function entryItem(c, slug) {
  const entry = menuEntry(c, slug);
  return {entry, order: entry.order, unlisted: entry.unlisted};
}

function byOrder(a, b) {
  return a.order < b.order ? -1 : a.order > b.order ? 1 : 0;
}

export function menuArranged(c) {
  return [...c.menuRows.keys()].some(slug => slug.startsWith(invitePrefix) || Boolean(menuEntries[slug] && menuEntries[slug].listed));
}

export function menuList(c) {
  const invited = (c.inv ? c.inv.allPages : []).map(p => entryItem(c, invitePrefix + p.id));
  const own = c.pages.map(page => ({page, order: page.order, unlisted: page.unlisted}));
  const standard = Object.keys(menuEntries)
    .filter(slug => menuEntries[slug].listed && (c.inv || !menuEntries[slug].invitation))
    .map(slug => entryItem(c, slug));
  if (!menuArranged(c)) {
    return [...invited, ...own, ...standard];
  }
  const placed = [...invited, ...own, ...standard].filter(item => item.order).sort(byOrder);
  invited.forEach((item, i) => {
    if (!item.order) {
      placed.splice(i ? placed.indexOf(invited[i - 1]) + 1 : 0, 0, item);
    }
  });
  return [...placed, ...standard.filter(item => !item.order)];
}

export function footList(c) {
  const slugs = ['_donate', ...[...c.menuRows.keys()].filter(slug => slug.startsWith(buttonPrefix))];
  return slugs.map(slug => entryItem(c, slug)).sort(byOrder);
}

export function celebrationPageOf(c, slug) {
  const want = (slug || '').toLowerCase();
  return (c && c.pages.find(p => p.slug === want)) || null;
}

export function pageOwner(slug) {
  const want = (slug || '').toLowerCase();
  return state.model.celebrations.find(c => celebrationPageOf(c, want) || c.locked.has(want)) || null;
}

export function celebrationPath(id) {
  return celebrationBase(celebration(id)) || '/';
}

export function partiesPath() {
  const c = celebration(shownCelebration());
  if (!c) {
    return '/';
  }
  return c.inv ? celebrationBase(c) + '/parties' : celebrationBase(c) || '/';
}

export function moneyPath() {
  return celebrationBase(celebration(shownCelebration())) + '/money';
}

export function guestsPath() {
  return celebrationBase(celebration(shownCelebration())) + '/guests';
}

export function managePath() {
  return celebrationBase(celebration(shownCelebration())) + '/manage';
}

export function questionsPath() {
  return celebrationBase(celebration(shownCelebration())) + '/questions';
}

export function photosPath() {
  return celebrationBase(celebration(shownCelebration())) + '/photos';
}

export function notesPath() {
  return celebrationBase(celebration(shownCelebration())) + '/notes';
}

export function gradebands() {
  return gradebandsOf(state.model.classrooms);
}

export function rsvpPath() {
  return celebrationBase(celebration(shownCelebration())) + '/rsvp';
}

export function invitationPageId() {
  return new URLSearchParams(location.search).get('page') || '';
}

export function invitationPath(pageId) {
  return celebrationPath(shownCelebration()) + (pageId ? '?page=' + encodeURIComponent(pageId) : '');
}

export function celebrationAt(path) {
  const parts = path.split('/').filter(Boolean).map(decodeURIComponent);
  if (parts[0] === 'celebrations') {
    const c = celebrationByCode(parts[1]);
    return c ? c.id : state.celebration;
  }
  if (parts[0] === 'g') {
    const p = partyAt(parts[1] || '');
    return p ? p.celebration : state.celebration;
  }
  if (!parts.length || ['parties', 'guests', 'manage', 'questions', 'notes', 'money', 'host'].includes(parts[0])) {
    return state.model.latest;
  }
  const owner = parts.length === 1 ? pageOwner(parts[0]) : null;
  if (owner) {
    return owner.id;
  }
  return state.celebration;
}
export function partyAt(segment) {
  const want = segment.toLowerCase();
  return state.model.parties.find(p => p.partyId === segment || p.prettyId === want) || null;
}

export async function fetchParty(segment) {
  if (visitor) {
    return null;
  }
  const answer = await api('QUERY', '/api/q', ['from', 'ALIAS', ['where', ['=', {n: 'alias'}, segment]], ['columns', 'target']]);
  for (const id of answer.result) {
    const p = party(answer.resources.ALIAS[id].target);
    if (p) {
      return p;
    }
  }
  return null;
}

export function household() {
  const user = me();
  return [user, ...user.adults, ...user.children];
}

export function familyMember(seg) {
  const want = (seg || '').toLowerCase();
  return household().find(p => p.email === want || p.email.split('@')[0] === want) || null;
}

export function myPath(person) {
  return `/my/${encodeURIComponent(person.email.split('@')[0])}`;
}

export function billable() {
  const people = [me(), ...me().adults];
  return state.model.billable.map(email => people.find(p => p.email === email));
}

export function admits(p, person) {
  return p.admits.includes(person.email);
}

export function inAudience(p, person) {
  return ((isParent(person) || isStaff(person)) && p.adults) || (isStudent(person) && p.students);
}

export function audienceWords(p) {
  const words = [];
  if (p.adults) {
    words.push('adults');
  }
  if (p.students) {
    words.push('students');
  }
  return words.join(' and ');
}

export function myTickets(p) {
  return [...p.attendees, ...p.waitlisted].filter(a => a.mine);
}

export function ticketFor(p, email) {
  return [...p.attendees, ...p.waitlisted].find(a => a.email === email) || null;
}

export function mayTake(p) {
  return p.availability === 'waitlist' ? p.can['join-waitlist'] : p.can.buy;
}

export function canHost() {
  return state.model.can.host;
}

export function pendingParties() {
  return state.model.parties.filter(p => p.status === 'Pending');
}

export function canApprove(p) {
  return p.can.status && p.status === 'Pending';
}

export function seesAllHosting() {
  return state.model.curates && parties(shownCelebration()).length > 0;
}

export function hostedParties() {
  return state.model.parties.filter(p => p.hosting && p.celebration === shownCelebration());
}

export function matches(p, query) {
  if (!query) {
    return true;
  }
  const filed = category(p.category);
  const hosts = p.hostPeople.map(h => h.name).join(' ');
  return `${p.title} ${p.subtitle || ''} ${p.summary || ''} ${hosts} ${p.audience || ''} ${filed ? filed.title : ''} ${p.location || ''}`.toLowerCase().includes(query);
}

const dayFormat = new Intl.DateTimeFormat('en-US', {weekday: 'short', month: 'short', day: 'numeric', year: 'numeric'});
const longDayFormat = new Intl.DateTimeFormat('en-US', {weekday: 'long', month: 'long', day: 'numeric', year: 'numeric'});
const timeFormat = new Intl.DateTimeFormat('en-US', {hour: 'numeric', minute: '2-digit'});

export function whenParts(p) {
  const start = parseWhen(p.start);
  if (!start) {
    return {};
  }
  const end = parseWhen(p.end);
  const out = {day: dayFormat.format(start.date), longDay: longDayFormat.format(start.date)};
  if (end && !sameDay(start.date, end.date)) {
    out.day = `${dayFormat.format(start.date)} - ${dayFormat.format(end.date)}`;
  }
  if (start.hasTime) {
    out.time = timeFormat.format(start.date);
    if (end && end.hasTime) {
      out.time += ` - ${timeFormat.format(end.date)}`;
    }
  }
  return out;
}

export function whenLine(p) {
  const w = whenParts(p);
  return [w.day, w.time].filter(Boolean).join(' · ');
}

export function money(n) {
  return Number.isInteger(n) ? `$${n}` : `$${n.toFixed(2)}`;
}

export function priceLine(p) {
  if (!p.price) {
    return 'Free';
  }
  if (!p.unit) {
    return money(p.price);
  }
  if (/^\d|\bper\b/i.test(p.unit)) {
    return `${money(p.price)} · ${p.unit}`;
  }
  return `${money(p.price)} per ${p.unit.toLowerCase()}`;
}

export function availabilityLabel(availability) {
  switch (availability) {
    case 'available':
      return 'Tickets available';
    case 'waitlist':
      return 'Waitlist';
    case 'sold-out':
      return 'Sold out';
    case 'past':
      return 'Past';
  }
  return offSaleWords;
}

export function partyCalendarLink(p) {
  return googleCalendarLink({title: p.title, start: p.start, end: p.end, details: [p.summary, location.origin + partyPath(p)].filter(Boolean).join('\n\n'), location: p.address || p.location || ''});
}

export function celebrationCalendarLink(c) {
  const title = c.subtitle ? `${c.title} · ${c.subtitle}` : c.title;
  return googleCalendarLink({title, start: c.start, end: c.end, details: [plain(c.description), location.origin].filter(Boolean).join('\n\n'), location: c.address || c.location || ''});
}

export function celebrationUpcoming(c) {
  const start = parseWhen(c.start);
  return Boolean(start) && start.date > new Date();
}
