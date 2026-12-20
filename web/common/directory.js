import {queries, rowsOf, all} from '/rail.js';
import {visitor} from '/api.js';

let asked = null;
let index = null;

function emptyIndex() {
  return {people: [], byId: {}, byEmail: {}, email: {}, photo: {}, families: {}, members: {}, roles: {students: new Set(), parents: new Set(), staff: new Set()}, groups: {}, grades: {}};
}

async function load() {
  if (visitor) {
    index = emptyIndex();
    return index;
  }
  const {people, emails, photos, members, roles, groups} = await queries({
    people: '(from PERSON (where (in id (members (slug "everyone"))) (not hidden)) (order name_sort asc) (columns name_show grade classroom department job_title pronouns phone who_href))',
    emails: '(from PERSON_EMAIL (where primary) (columns person address))',
    photos: '(from PHOTO (where ready (or (not (blank person)) (in group (select GROUP.id (= kind "family"))))) (order order asc) (columns person group))',
    members: '(from MEMBER (where (= member "yes") (in group (select GROUP.id (= kind "family")))) (columns person group))',
    roles: '(from EFFECTIVE_MEMBER (where (in group (slug "students" "parents" "staff"))) (include group) (columns person group))',
    groups: '(from GROUP (where (in kind "grade" "classroom" "department")) (columns kind name slug))',
  });
  const out = emptyIndex();
  out.people = rowsOf(people, 'PERSON');
  for (const p of out.people) {
    out.byId[p.id] = p;
  }
  for (const e of all(emails, 'PERSON_EMAIL')) {
    out.email[e.person] = e.address;
    if (out.byId[e.person]) {
      out.byEmail[e.address] = out.byId[e.person];
    }
  }
  for (const ph of rowsOf(photos, 'PHOTO')) {
    const of = ph.person || ph.group;
    out.photo[of] = out.photo[of] || `/api/blob/${ph.id}/thumbnail`;
  }
  for (const m of all(members, 'MEMBER')) {
    (out.members[m.group] = out.members[m.group] || []).push(m.person);
    (out.families[m.person] = out.families[m.person] || []).push(m.group);
  }
  const slugs = {};
  for (const g of all(roles, 'GROUP')) {
    slugs[g.id] = g.slug;
  }
  for (const e of all(roles, 'EFFECTIVE_MEMBER')) {
    out.roles[slugs[e.group]].add(e.person);
  }
  for (const g of rowsOf(groups, 'GROUP')) {
    out.groups[g.id] = g;
  }
  for (const g of Object.values(out.groups)) {
    if (g.kind === 'grade') {
      out.grades[g.slug] = g.name;
    }
  }
  index = out;
  return out;
}

export function directory() {
  asked = asked || load().catch(err => {
    asked = null;
    throw err;
  });
  return asked;
}

export async function listed() {
  return (await directory()).people;
}

export async function personByEmail(email) {
  await directory();
  return known(email);
}

export function known(email) {
  return index.byEmail[email] || null;
}

export function emailOf(p) {
  return index.email[p.id] || '';
}

export function isStudent(p) {
  return index.roles.students.has(p.id);
}

export function isStaff(p) {
  return index.roles.staff.has(p.id);
}

export function isParent(p) {
  return index.roles.parents.has(p.id);
}

function familiesOf(p) {
  return index.families[p.id] || [];
}

export function photoOf(p) {
  return index.photo[p.id] || familiesOf(p).map(f => index.photo[f]).find(Boolean) || '';
}

export function gradeOf(p) {
  return p.grade ? index.grades['grade-' + p.grade.toLowerCase()] || '' : '';
}

function groupName(id) {
  return id && index.groups[id] ? index.groups[id].name : '';
}

export function placeOf(p) {
  if (isStudent(p)) {
    return [gradeOf(p), groupName(p.classroom)].filter(Boolean).join(' · ');
  }
  return [p.job_title, groupName(p.department)].filter(Boolean).join(' · ');
}

export function wordsOf(p) {
  if (isStaff(p)) {
    return p.job_title || 'Staff';
  }
  if (isStudent(p)) {
    return gradeOf(p) || 'Student';
  }
  return isParent(p) ? 'Parent' : '';
}

function household(p) {
  const out = new Map();
  for (const f of familiesOf(p)) {
    for (const id of index.members[f] || []) {
      if (id !== p.id && index.byId[id]) {
        out.set(id, index.byId[id]);
      }
    }
  }
  return [...out.values()];
}

export function relativesOf(p, relation) {
  const others = household(p);
  switch (relation) {
    case 'parents':
      return isStudent(p) ? others.filter(o => !isStudent(o)) : [];
    case 'children':
      return isStudent(p) ? [] : others.filter(isStudent);
    case 'partners':
      return isStudent(p) ? [] : others.filter(o => !isStudent(o));
    case 'siblings':
      return isStudent(p) ? others.filter(isStudent) : [];
  }
  return [];
}

export function firstName(name) {
  return (name || '').trim().split(/\s+/)[0];
}

export function roleTitle(p) {
  if (isStudent(p)) {
    return gradeOf(p) || 'Student';
  }
  return [isParent(p) ? 'Parent' : '', isStaff(p) ? 'Staff' : ''].filter(Boolean).join(', ');
}

const relationWords = {Parents: 'Parent', Children: 'Child', Siblings: 'Sibling'};

export const familyRelations = Object.keys(relationWords);

export function relationOf(relation, name) {
  return `${relationWords[relation]} of ${firstName(name)}`;
}

export function chosenRelatives(p, chosen) {
  return familyRelations.filter(r => chosen.has(r)).flatMap(r => relativesOf(p, r.toLowerCase()).filter(emailOf).map(person => ({person, relation: r})));
}

export function withFamily(rows, personOf, chosen, relativeRow) {
  const seen = new Set(rows.map(r => personOf(r).email).filter(Boolean));
  const out = [...rows];
  for (const r of rows) {
    const who = personOf(r);
    const info = known(who.email);
    if (!info) {
      continue;
    }
    for (const {person, relation} of chosenRelatives(info, chosen)) {
      if (!seen.has(emailOf(person))) {
        seen.add(emailOf(person));
        out.push(relativeRow(r, person, relationOf(relation, who.name || who.email)));
      }
    }
  }
  return out;
}

export function contactLine(p) {
  if (isStudent(p)) {
    return placeOf(p);
  }
  if (isParent(p)) {
    const kids = relativesOf(p, 'children').map(k => gradeOf(k) ? `${firstName(k.name_show)} (${gradeOf(k)})` : firstName(k.name_show));
    if (kids.length) {
      return 'Parent to ' + kids.join(', ');
    }
  }
  return wordsOf(p);
}
