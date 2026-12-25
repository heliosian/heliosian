import {write, managersEdits} from '/batch.js';
import {postPhoto} from '/images.js';
import {keyBetween} from '/order.js';
import {builtinSearch} from '/calendar.js';
import {state, me, wordsFor, classroomNames, allCalendars, myHeliosian} from './state.js';

function feedEdit(f, cells) {
  if (f.id) {
    return {set: f.id, cells};
  }
  return {insert: 'SAVED_SEARCH', as: 'id', row: {person: me().id, name: f.name, emoji: f.emoji, order: f.order, default: f.locked, search: f.search, ...cells}};
}

export async function renameFeed(f, name, emoji) {
  await write([feedEdit(f, {name, emoji})]);
}

export async function refilterFeed(f, filters) {
  await write([feedEdit(f, {search: JSON.stringify(wordsFor(filters.classrooms, filters.tags))})]);
}

export async function addFeed(name, filters) {
  const {id} = await write([feedEdit({id: '', name, emoji: '', order: keyBetween(allCalendars().at(-1).order, undefined), locked: false, search: JSON.stringify(wordsFor(filters.classrooms, filters.tags))})]);
  return id;
}

export async function keepFeed(f) {
  await write([feedEdit(f)]);
}

export async function orderFeeds(feeds) {
  const batch = [];
  let last;
  for (const f of feeds) {
    last = keyBetween(last, undefined);
    batch.push(feedEdit(f, {order: last}));
  }
  await write(batch);
}

export async function forgetView() {
  await write([feedEdit(myHeliosian(), {search: builtinSearch})]);
}

function moreInformation(source) {
  if (!source) {
    return '';
  }
  return /^https?:\/\//i.test(source) ? `More information: [${source}](${source})` : `More information: ${source}`;
}

function audienceEdits(event, classrooms, audience) {
  const everyone = classrooms.length === classroomNames().length;
  const edits = [];
  let group = audience;
  if (!group) {
    edits.push({insert: 'GROUP', as: 'audience', row: {kind: 'group', parent: event, status: 'open', added_by: me().id, listed: false, visible_to: state.model.everyone, members_visible_to: state.model.everyone, posting: 'none', replying: 'none'}});
    edits.push({set: event, cells: {audience: '@audience'}});
    group = '@audience';
  }
  let order;
  if (everyone) {
    order = keyBetween(undefined, undefined);
    edits.push({insert: 'RULE', row: {group, order, target: state.model.everyone}});
    return edits;
  }
  for (const c of state.model.classrooms.filter(c => classrooms.includes(c.name))) {
    order = keyBetween(order, undefined);
    edits.push({insert: 'RULE', row: {group, order, target: c.id, replace_with: 'household'}});
  }
  return edits;
}

function eventCells(body) {
  return {
    name: body.title, start: body.start, end: body.end || body.start, all_day: !body.start.includes(' '),
    location: body.location, description: [body.description, moreInformation(body.source)].filter(Boolean).join('\n\n'),
  };
}

export async function addEvent(body) {
  const admin = state.model.admin;
  const live = admin || body.sharing !== 'Public';
  const row = {
    ...eventCells(body), kind: 'event', parent: body.category || state.model.misc, status: live ? 'open' : 'pending', added_by: me().id,
    listed: body.sharing === 'Public', visible_to: body.sharing === 'Invite Only' ? '' : state.model.everyone,
    members_visible_to: body.sharing === 'Invite Only' ? '' : state.model.everyone,
  };
  if (body.address) {
    row.slug = body.address;
  }
  const batch = [
    {insert: 'GROUP', as: 'event', row},
    ...managersEdits(me().id, {set: '@event', cells: {managed_by: '@managers'}}),
    {set: '@event', cells: {resend_days: '3'}},
  ];
  if (body.sharing === 'Invite Only') {
    batch.push({set: '@event', cells: {visible_to: '@event'}});
  }
  if (body.sharing === 'Public') {
    batch.push(...audienceEdits('@event', body.classrooms, ''));
  }
  const {event} = await write(batch);
  return {id: event};
}

export async function editEvent(e, body) {
  const cells = eventCells(body);
  if (!e.can.move) {
    for (const column of ['start', 'end', 'all_day', 'location']) {
      delete cells[column];
    }
  }
  if (body.category) {
    cells.parent = body.category;
  }
  if (body.address !== undefined) {
    cells.slug = body.address;
  }
  if (body.sharing !== e.sharing) {
    const open = body.sharing !== 'Invite Only';
    Object.assign(cells, {listed: body.sharing === 'Public', visible_to: open ? state.model.everyone : e.id, members_visible_to: open ? state.model.everyone : ''});
    if (body.sharing === 'Public' && !state.model.admin) {
      cells.status = 'pending';
    } else if (e.pending) {
      cells.status = 'open';
    }
  }
  const batch = [{set: e.id, cells}];
  if (body.classrooms) {
    batch.push(...e.audienceRules.map(id => ({delete: id})), ...audienceEdits(e.id, body.classrooms, e.groups.audience));
  }
  await write(batch);
}

export async function setStatus(e, status) {
  await write([{set: e.id, cells: {status}}]);
}

export async function moveEvent(e, start, end) {
  await write([{set: e.id, cells: {start, end: end || start, all_day: !start.includes(' ')}}]);
}

export async function setPicture(e, name) {
  if (name) {
    await postPhoto({group: e.id}, name);
  }
  if (e.photo) {
    await write([{delete: e.photo}]);
  }
}

export async function saveCategories(tags) {
  const batch = [];
  let order;
  for (const [i, t] of tags.entries()) {
    order = keyBetween(order, undefined);
    const cells = {name: t.name, description: t.description || '', default: Boolean(t.default), order};
    if (t.id) {
      batch.push({set: t.id, cells});
      continue;
    }
    batch.push({insert: 'GROUP', as: `category${i}`, row: {...cells, kind: 'category', slug: t.slug, status: 'open', listed: true, visible_to: state.model.everyone, members_visible_to: state.model.everyone, adding: 'approval'}});
  }
  for (const old of state.model.tags.filter(x => x.slug && !['going', 'waitlisted'].includes(x.id) && !tags.some(t => t.id === x.id))) {
    batch.push({delete: old.id});
  }
  const made = await write(batch);
  return tags.map((t, i) => t.id || made[`category${i}`]);
}
