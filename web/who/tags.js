import {state, tags, lists, listAt, byId, tagKey, viewerId, tagPeople, tagManagers, groupPath, loadMembers} from './state.js';
import {loadLastTag, saveLastTag, loadTagUsage, recordTagUsage} from './storage.js';
import {el, svg, attempt, report} from '/elements.js';
import {photoOrInitials, personPhotoUrl} from './people.js';
import {clampFilterPanel} from '/rules.js';
import {groupApp, listDomain, q, rowsOf} from '/rail.js';
import {write, managersEdits} from '/batch.js';
import {createPersonPicker} from '/picker.js';
import {listed, firstName} from '/directory.js';
import {navigate, render as renderPage} from '/router.js';

export function tagKeys() {
  return Object.keys(tags).sort((a, b) => tags[a].name.localeCompare(tags[b].name));
}

export function tagOf(key) {
  return tags[key];
}

export function sharedTag(key) {
  return Boolean(tags[key]) && tagManagers(tags[key]).length > 1;
}

export function otherManagers(key) {
  return tags[key] ? tagManagers(tags[key]).filter(id => id !== viewerId()) : [];
}

export function tagLabel(key) {
  if (tags[key]) {
    return tags[key].name;
  }
  return listAt(key) ? listAt(key).name : key;
}

export function tagHref(key) {
  return groupPath(key);
}

const listIcons = {party: 'party', activity: 'activity', event: 'calendar', room: 'classrooms', group: 'people', admins: 'gear'};

export function listKeys() {
  return Object.keys(lists).sort((a, b) => lists[a].name.localeCompare(lists[b].name));
}

export function listOf(key) {
  return lists[key];
}

export function listIcon(key) {
  return listIcons[lists[key].kind];
}

export function listApp(key) {
  return groupApp(lists[key] && lists[key].kind);
}

export function members(key) {
  if (tags[key]) {
    return tagPeople(tags[key]);
  }
  return listAt(key) ? listAt(key).people || [] : [];
}

export function ensureMembers() {
  return loadMembers([...state.filterTags]);
}

export function selectedGuests() {
  if (state.filterTags.size !== 1 || state.filterGrades.size || state.filterClassrooms.size || state.filterRoles.size) {
    return [];
  }
  const list = listAt([...state.filterTags][0]);
  if (!list) {
    return [];
  }
  return list.guests.filter(g => g.name_show.toLowerCase().includes(state.q));
}

export function tagFacetOptions() {
  return [
    ...tagKeys().map(key => ({value: key, label: tags[key].name, icon: sharedTag(key) ? 'families' : undefined})),
    ...listKeys().map(key => ({value: key, label: lists[key].name, icon: listIcon(key)})),
  ];
}

let pageChanged = () => {};
let chromeChanged = () => {};

export function onTagsChange(fn) {
  pageChanged = fn;
}

export function onTagsChangeChrome(fn) {
  chromeChanged = fn;
}

function changed() {
  chromeChanged();
  pageChanged();
}

const usedAsEmailList = '(not (blank slug)) (exists RULE (= group @g)) (exists MESSAGE (= group @g) (= kind "post"))';

async function tagIfAny(t, conditions) {
  return rowsOf(await q(`(from GROUP @g (where (= id ${JSON.stringify(t.id)}) (or ${conditions})) (columns slug))`), 'GROUP')[0];
}

function closing(t) {
  const out = [{set: t.id, cells: {status: 'closed'}}];
  if (t.ownManagers) {
    out.push({set: t.managersGroup, cells: {status: 'closed'}});
  }
  return out;
}

async function deleteTag(key) {
  await write(closing(tags[key]));
  delete tags[key];
  changed();
}

async function renameTag(key, to) {
  await write([{set: tags[key].id, cells: {name: to}}]);
  tags[key].name = to;
  changed();
}

async function makeTag(name, people) {
  const me = viewerId();
  const ids = await write([
    ...managersEdits(me, {insert: 'GROUP', as: 'tag', row: {kind: 'group', name, status: 'open', listed: true, managed_by: '@managers', added_by: me}}),
    ...people.map(person => ({insert: 'MEMBER', as: person, row: {group: '@tag', person, member: 'yes'}})),
  ]);
  const memberRows = Object.fromEntries(people.map(person => [person, ids[person]]));
  const key = tagKey(ids.tag);
  const made = await q(`(from GROUP (where (= id ${JSON.stringify(ids.tag)})) (columns kind path loop_href))`);
  tags[key] = {id: ids.tag, name, group: rowsOf(made, 'GROUP')[0], memberRows, managerRows: {[me]: ids.maker}, managersGroup: ids.managers, ownManagers: true};
  return key;
}

async function copyTag(key, to) {
  const made = await makeTag(to, [...members(key)]);
  changed();
  return made;
}

function tagKeysByRecency() {
  const usage = loadTagUsage();
  return tagKeys().sort((a, b) => (usage[b] || 0) - (usage[a] || 0));
}

export function tagsOf(id) {
  return tagKeys().filter(key => tags[key].memberRows[id]);
}

function isTagged(id) {
  return tagsOf(id).length > 0;
}

async function setTag(id, key, on) {
  const t = tags[key];
  if (on) {
    saveLastTag(key);
    recordTagUsage(key);
  }
  if (on && !t.memberRows[id]) {
    const {tagged} = await write([{insert: 'MEMBER', as: 'tagged', row: {group: t.id, person: id, member: 'yes'}}]);
    t.memberRows[id] = tagged;
  } else if (!on && t.memberRows[id]) {
    const othersTagged = `(exists MEMBER (= group @g) (= member "yes") (!= person ${JSON.stringify(id)}))`;
    const closes = tagPeople(t).length === 1 && !await tagIfAny(t, `${usedAsEmailList} ${othersTagged}`);
    await write([{delete: t.memberRows[id]}, ...(closes ? closing(t) : [])]);
    delete t.memberRows[id];
    if (closes) {
      delete tags[key];
    }
  }
  changed();
}

async function addToNewTag(id, name) {
  const key = await makeTag(name, [id]);
  saveLastTag(key);
  recordTagUsage(key);
  changed();
  return key;
}

async function shareTag(key, manager, on) {
  const t = tags[key];
  if (on) {
    const {shared} = await write([{insert: 'MEMBER', as: 'shared', row: {group: t.managersGroup, person: manager, member: 'yes'}}]);
    t.managerRows[manager] = shared;
    return;
  }
  await write([{delete: t.managerRows[manager]}]);
  delete t.managerRows[manager];
}

async function leaveTag(key) {
  await write([{delete: tags[key].managerRows[viewerId()]}]);
  delete tags[key];
  changed();
}

export function manageControl(key, onManagersChange) {
  const name = tags[key].name;
  const wrap = el('div', 'filter-wrap');
  const button = el('button', 'filter-button facet-button tag-manage');
  button.type = 'button';
  button.append(svg('gear'), el('span', '', 'Manage'), svg('chevron-down'));

  const menu = el('div', 'filter-panel manage-menu');
  menu.hidden = true;
  const share = el('div', 'filter-panel share-panel');
  share.hidden = true;
  const open = panel => {
    menu.hidden = panel !== menu;
    share.hidden = panel !== share;
    button.classList.toggle('open', !!panel);
    if (panel) {
      clampFilterPanel(wrap, panel);
    }
  };
  button.addEventListener('click', () => {
    open(menu.hidden && share.hidden ? menu : null);
  });

  const item = (icon, label, title, onClick) => {
    const row = el('button', 'manage-item');
    row.type = 'button';
    row.title = title;
    row.append(svg(icon), el('span', '', label));
    row.addEventListener('click', () => attempt(row, onClick));
    menu.append(row);
    return row;
  };
  item('edit', 'Edit name', 'Give this tag a new name', async () => {
    open(null);
    const to = (prompt('New name for the tag', name) || '').trim().slice(0, 40);
    if (!to || to === name) {
      return;
    }
    await renameTag(key, to);
    renderPage();
  });
  item('copy', 'Duplicate', 'Make a new tag with the same people', async () => {
    open(null);
    const to = (prompt('Name for the copy', `${name} copy`) || '').trim().slice(0, 40);
    if (!to) {
      return;
    }
    navigate(tagHref(await copyTag(key, to)));
  });
  const shareItem = item('families', 'Share', 'Let others manage this tag with you', () => {
    open(share);
    picker.input.focus();
  });
  if (sharedTag(key)) {
    item('close', 'Leave', 'Stop managing this tag - the others keep it', async () => {
      open(null);
      if (!confirm(`Leave “${name}”? You’ll no longer see or manage it unless someone shares it with you again.`)) {
        return;
      }
      await leaveTag(key);
      navigate('/people');
    }).classList.add('manage-item-danger');
  }
  item('trash', 'Delete tag', 'Delete this tag - nobody is removed from the directory', async () => {
    open(null);
    const count = members(key).length;
    const who = count === 1 ? 'the one person' : `all ${count} people`;
    const list = await tagIfAny(tags[key], usedAsEmailList);
    const gone = list
      ? `It is also an email list on Helios Loop, which closes for everyone${list.slug ? `, and mail sent to ${list.slug}@${listDomain} will go nowhere` : ''}.`
      : `It comes off ${who} in it, for everyone who manages it.`;
    if (!confirm(`Delete the tag “${name}”? ${gone}`)) {
      return;
    }
    await deleteTag(key);
    navigate('/people');
  }).classList.add('manage-item-danger');

  const head = el('div', 'family-head');
  head.append(svg('families'));
  const text = el('div');
  text.append(el('div', 'family-title', 'Share this tag'),
    el('div', 'family-desc', 'Anyone you add can tag and untag people, rename, share and delete it, just as you can.'));
  head.append(text);
  share.append(head);

  const managers = el('div', 'share-managers');
  const searchBox = el('div', 'share-search');
  const picker = createPersonPicker(searchBox, {
    placeholder: 'Add someone by name',
    people: async () => (await listed()).filter(p => !tagManagers(tags[key]).includes(p.id)),
    onPick: (_, p) => report(() => manage(p.id, true)),
  });
  share.append(managers, searchBox);

  const manage = async (id, on) => {
    await shareTag(key, id, on);
    paintManagers();
    updateLabel();
    onManagersChange();
  };
  const updateLabel = () => {
    const n = otherManagers(key).length;
    shareItem.querySelector('span').textContent = n ? `Share (${n})` : 'Share';
  };
  const paintManagers = () => {
    managers.replaceChildren();
    for (const id of otherManagers(key)) {
      const p = byId[id];
      if (!p) {
        continue;
      }
      const row = el('div', 'share-manager');
      row.append(photoOrInitials(personPhotoUrl(p), p.name_show, 'share-avatar'), el('span', '', p.name_show));
      const remove = el('button', 'share-remove');
      remove.type = 'button';
      remove.title = `Stop ${firstName(p.name_show)} managing this tag`;
      remove.append(svg('close'));
      remove.addEventListener('click', () => attempt(remove, () => manage(id, false)));
      row.append(remove);
      managers.append(row);
    }
    managers.hidden = !managers.children.length;
  };
  paintManagers();
  updateLabel();
  wrap.append(button, menu, share);
  return wrap;
}

function tagMenu(id, onChange) {
  const menu = el('div', 'card-menu tag-menu');
  menu.hidden = true;
  menu.focusTag = key => {
    menu.querySelector(`.tag-option input[data-tag-key="${CSS.escape(key)}"]`)?.focus();
  };
  const render = () => {
    const typed = menu.querySelector('.tag-new input')?.value || '';
    menu.replaceChildren();
    for (const key of tagKeysByRecency()) {
      const row = el('label', 'tag-option');
      const box = el('input');
      box.type = 'checkbox';
      box.dataset.tagKey = key;
      box.checked = Boolean(tags[key].memberRows[id]);
      box.addEventListener('change', async () => {
        await report(() => setTag(id, key, box.checked));
        render();
        onChange();
        menu.focusTag(key);
      });
      const text = el('span', '', tags[key].name);
      if (sharedTag(key)) {
        text.append(el('small', 'tag-option-note', 'shared'));
      }
      row.append(text, box);
      menu.append(row);
    }
    const form = el('form', 'tag-new');
    const input = el('input');
    input.placeholder = 'New tag';
    input.maxLength = 40;
    input.value = typed;
    form.append(input);
    form.addEventListener('submit', async e => {
      e.preventDefault();
      const name = input.value.trim();
      if (!name) {
        return;
      }
      input.value = '';
      await report(() => addToNewTag(id, name));
      render();
      onChange();
    });
    menu.append(form);
  };
  // The menu sits inside the card's <a>; preventDefault on a checkbox would cancel
  // its own toggle, so only other targets are kept from following the link.
  menu.addEventListener('click', e => {
    e.stopPropagation();
    if (!e.target.closest('.tag-option')) {
      e.preventDefault();
    }
  });
  menu.addEventListener('keydown', e => {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') {
      return;
    }
    const boxes = [...menu.querySelectorAll('.tag-option input[type="checkbox"]')];
    const current = boxes.indexOf(document.activeElement);
    if (current === -1) {
      return;
    }
    e.preventDefault();
    const delta = e.key === 'ArrowDown' ? 1 : -1;
    boxes[(current + delta + boxes.length) % boxes.length].focus();
  });
  menu.refreshTags = render;
  return menu;
}

function mostRecentTag() {
  const existing = tagKeys();
  const last = loadLastTag();
  return existing.includes(last) ? last : existing[0];
}

export function tagControl(id, wrapClass, buttonClass, onChange) {
  const wrap = el('div', wrapClass);
  const button = el('button', buttonClass + (isTagged(id) ? ' active' : ''));
  button.title = 'Tags';
  button.append(svg('tag'));
  const menu = tagMenu(id, () => {
    button.classList.toggle('active', isTagged(id));
    onChange();
  });
  button.addEventListener('click', async e => {
    e.preventDefault();
    e.stopPropagation();
    const opening = menu.hidden;
    if (opening) {
      menu.refreshTags();
    }
    menu.hidden = !menu.hidden;
    if (!opening) {
      return;
    }
    if (isTagged(id)) {
      menu.querySelector('.tag-option input')?.focus();
      return;
    }
    let tag = mostRecentTag();
    await attempt(button, async () => {
      if (tag) {
        await setTag(id, tag, true);
      } else {
        tag = await addToNewTag(id, 'My List');
      }
    });
    menu.refreshTags();
    button.classList.toggle('active', isTagged(id));
    onChange();
    menu.focusTag(tag);
  });
  if (window.matchMedia('(hover: hover) and (pointer: fine)').matches) {
    let closeTimer = null;
    wrap.addEventListener('mouseenter', () => {
      clearTimeout(closeTimer);
      if (menu.hidden) {
        menu.refreshTags();
      }
      menu.hidden = false;
    });
    wrap.addEventListener('mouseleave', () => {
      closeTimer = setTimeout(() => {
        menu.hidden = true;
      }, 150);
    });
  }
  wrap.append(button, menu);
  return wrap;
}
