import {model, emailOf, isStudent, isStaff, familyOf, kidsOf, gradeName} from './state.js';
import {personPhotoUrl, roleLabel, gradeChain} from './people.js';
import {gradeImage, classroomImage} from './pages/classrooms.js';
import {firstName} from '/directory.js';

function personSearchSubtitle(p) {
  if (isStudent(p)) {
    return gradeChain(p);
  }
  if (isStaff(p)) {
    return p.job_title || roleLabel(p);
  }
  const family = familyOf(p);
  const kids = family ? kidsOf(family) : [];
  if (kids.length) {
    const names = kids.map(k => firstName(k.name_show)).join(', ');
    const grades = [...new Set(kids.map(gradeName).filter(Boolean))].join(', ');
    return `Parent to ${names}${grades ? ` (${grades})` : ''}`;
  }
  return roleLabel(p);
}

export function searchHere(query) {
  const people = model.people.filter(p => p.name_show.toLowerCase().includes(query) || emailOf(p).toLowerCase().includes(query))
    .map(p => ({id: p.id, title: p.name_show, line: personSearchSubtitle(p), image: personPhotoUrl(p), href: p.path}));
  const grades = model.grades.filter(g => g.name.toLowerCase().includes(query)).map(g => ({id: g.id, title: g.name, line: 'Grade', image: gradeImage(g), href: g.path}));
  const classrooms = model.classrooms.filter(c => c.name.toLowerCase().includes(query)).map(c => ({id: c.id, title: c.name, line: 'Gradeband', image: classroomImage(c), href: c.path}));
  return [...grades, ...classrooms, ...people];
}
