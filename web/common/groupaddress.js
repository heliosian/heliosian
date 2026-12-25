import {queries, rowsOf} from '/rail.js';

export function addressed(address, shown) {
  const word = JSON.stringify(address);
  const held = /^grp[0-9A-Za-z]{11}$/.test(address) ? `(= id ${word})` : `(= slug ${word.toLowerCase()})`;
  return `${shown} (or (in id (select GROUP.id ${held})) (in id (select ALIAS.target (= alias ${word}) (not (exists GROUP ${held} ${shown})))))`;
}

export async function groupFormerlyAt(address) {
  const {found} = await queries({found: `(from GROUP (where (in id (select ALIAS.target (= alias ${JSON.stringify(address)})))) (columns slug))`});
  return found.result[0] || '';
}

export function roleGroup(slug) {
  return addressed(slug, '(= kind "group")');
}

export function roleQueries(whose = '') {
  const holders = slug => `(from EFFECTIVE_MEMBER (where (in group (select GROUP.id ${roleGroup(slug)})) ${whose}) (columns person))`;
  return {roleStudents: holders('students'), roleParents: holders('parents'), roleStaff: holders('staff')};
}

export function rolesOf(answers) {
  const people = answer => new Set(rowsOf(answer, 'EFFECTIVE_MEMBER').map(m => m.person));
  return {students: people(answers.roleStudents), parents: people(answers.roleParents), staff: people(answers.roleStaff)};
}
