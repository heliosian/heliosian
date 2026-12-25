import {api} from '/api.js';
import {sheetStamp} from '/days.js';

export async function write(batch) {
  if (!batch.length) {
    return {};
  }
  const {result} = await api('POST', '/api/q', {batch});
  return Object.fromEntries(batch.flatMap((edit, i) => (edit.as ? [[edit.as, result[i]]] : [])));
}

export function answer(group, person, word) {
  return api('POST', '/api/do/answer', {group, person, answer: word});
}

export function noteOpened(group, person) {
  return write([{insert: 'MEMBER', row: {group, person, opened: sheetStamp()}}]);
}

export function guestEdits(as, {name, email}) {
  const edits = [{insert: 'PERSON', as, row: name ? {source: 'guest', name_long_override: name} : {source: 'guest'}}];
  if (email) {
    edits.push({insert: 'PERSON_EMAIL', row: {person: '@' + as, address: email, primary: true, source: 'guest'}});
  }
  return edits;
}

export function managersEdits(me, managed, managers = [me]) {
  return [
    {insert: 'GROUP', as: 'managers', row: {kind: 'group', status: 'open', added_by: me}},
    {set: '@managers', cells: {managed_by: '@managers'}},
    {insert: 'MEMBER', as: 'maker', row: {group: '@managers', person: me, member: 'yes'}},
    managed,
    ...managers.filter(person => person !== me).map(person => ({insert: 'MEMBER', row: {group: '@managers', person, member: 'yes'}})),
    ...(managers.includes(me) ? [] : [{delete: '@maker'}]),
  ];
}
