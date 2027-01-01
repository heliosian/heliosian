import {queries, rowsOf} from '/rail.js';
import {appOrigin} from '/origins.js';
import {directory, emailOf, photoOf, gradeOf, isStudent, isStaff, isParent, relativesOf, firstName, forgetDirectory} from '/directory.js';

const nameList = new Intl.ListFormat('en-US', {style: 'long', type: 'conjunction'});

let asked = null;

function schoolGroups() {
  asked = asked || queries({
    groups: '(from GROUP (where (!= status "closed") (in kind "grade" "classroom")) (order order asc name asc) (columns kind name slug who_href))',
    photos: '(from PHOTO (where ready (in group (select GROUP.id (in kind "grade" "classroom")))) (order order asc) (columns group))',
  }).catch(err => {
    asked = null;
    throw err;
  });
  return asked;
}

function classLine(groups, p) {
  if (isStudent(p)) {
    const chain = [gradeOf(p), groups[p.classroom]?.name, groups[p.crew]?.name].filter(Boolean).join(' ▶ ');
    const parents = relativesOf(p, 'parents').map(o => firstName(o.name_show));
    return parents.length ? `${chain}. Parents: ${nameList.format(parents)}` : chain;
  }
  const role = isStaff(p) ? 'Staff' : 'Parent';
  const label = (p.pronouns ? `${role} (${p.pronouns})` : role).toUpperCase();
  if (isStaff(p)) {
    return p.job_title || label;
  }
  const kids = relativesOf(p, 'children');
  if (!kids.length) {
    return label;
  }
  const names = kids.map(k => firstName(k.name_show)).join(', ');
  const grades = [...new Set(kids.map(gradeOf).filter(Boolean))].join(', ');
  return `Parent to ${names}${grades ? ` (${grades})` : ''}`;
}

function gradeRank(g) {
  const code = g.slug.replace('grade-', '');
  return code === 'k' ? 0 : Number(code);
}

export function loadWho() {
  return Promise.all([directory(), schoolGroups()]);
}

export function forgetWho() {
  asked = null;
  forgetDirectory();
}

export async function withWhoLines(hits) {
  const [people] = await loadWho();
  return hits.map(h => h.person && people.byId[h.id] ? {...h, line: classLine(people.groups, people.byId[h.id])} : h);
}

export async function readWho(query) {
  const [people, school] = await loadWho();
  const text = query.toLowerCase();
  const matches = value => value.toLowerCase().includes(text);
  const groups = rowsOf(school.groups, 'GROUP');
  const pictures = new Map(rowsOf(school.photos, 'PHOTO').reverse().map(ph => [ph.group, `/api/blob/${ph.id}/thumbnail`]));
  const groupHit = (g, line, file) => ({id: g.id, app: 'who', title: g.name, line, image: pictures.get(g.id) || `${appOrigin('who')}/brand/classrooms/${file}.jpg`, href: g.who_href});
  return [
    ...groups.filter(g => g.kind === 'grade' && matches(g.name)).sort((a, b) => gradeRank(a) - gradeRank(b)).map(g => groupHit(g, 'Grade', g.slug)),
    ...groups.filter(g => g.kind === 'classroom' && matches(g.name)).map(g => groupHit(g, 'Gradeband', 'classroom-' + g.name.toLowerCase())),
    ...people.people.filter(p => matches(p.name_show) || matches(emailOf(p))).map(p => ({id: p.id, app: 'who', title: p.name_show, line: classLine(people.groups, p), image: photoOf(p), href: p.who_href})),
  ];
}
