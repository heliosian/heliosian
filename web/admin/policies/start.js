import {el} from '/elements.js';
import {chrome} from '/chrome.js';
import {policyList, clauseQuery, queryHref, actorOf, definitions, highlight} from '/policies.js';

chrome('policies');

const list = document.getElementById('list');
const filter = document.getElementById('filter');
const summary = document.getElementById('summary');

function link(href, className, text) {
  const a = el('a', className, text);
  a.href = href;
  return a;
}

function onColumns(c) {
  return c.kind === 'read columns' || c.kind === 'set';
}

function groupHeading(key, defined) {
  const h = el('h2');
  if (key === 'definitions') {
    h.append('definitions');
  } else if (key === 'everyone') {
    h.append('everyone', el('span', 'note', 'the row decides'));
  } else if (key === 'nobody') {
    h.append('nobody', el('span', 'note', 'the server alone'));
  } else if (key === 'consent') {
    h.append('consent', el('span', 'note', 'which rows show, before any rule'));
  } else {
    h.append(highlight(key, defined));
  }
  return h;
}

function card(c, index, defined) {
  const out = el('article', 'clause');
  out.id = `clause-${index}`;
  out.dataset.kind = c.kind;
  out.dataset.text = [actorOf(c), c.kind, c.table, c.column, ...(c.columns ?? []), c.name, c.comment, c.form].join(' ').toLowerCase();
  const head = el('div', 'clause-head');
  head.append(el('span', 'kind', c.kind === 'read columns' ? 'read' : c.kind));
  if (c.kind === 'define') {
    head.append(highlight(`(${[c.name, ...(c.params ?? [])].join(' ')})`));
  } else if (onColumns(c) || c.columns) {
    const columns = el('span', 'columns');
    for (const name of c.columns ?? [c.column]) {
      columns.append(el('span', 'column', name));
    }
    head.append(columns);
  }
  const q = clauseQuery(c);
  if (q) {
    head.append(link(queryHref(q), 'run', 'run ↗'));
  }
  out.append(head);
  if (c.comment) {
    out.append(el('p', 'comment', c.comment));
  }
  const body = el('pre', 'form');
  body.append(highlight(c.kind === 'define' ? c.condition : c.rest, defined));
  out.append(body);
  return out;
}

function part(name, cards) {
  const out = el('div', 'part');
  const list = el('div');
  list.append(...cards);
  out.append(el('div', 'part-name', name), list);
  return out;
}

function tableBlock(table, entries, defined) {
  const out = el('div', 'table-block');
  const h = el('h3');
  if (table === '*') {
    h.append('every table');
  } else if (table) {
    h.append(link(`/resources#${table}`, '', table));
  } else {
    h.append('every request');
  }
  out.append(h);
  const rows = entries.filter(([c]) => !onColumns(c));
  const columns = entries.filter(([c]) => onColumns(c));
  if (rows.length) {
    out.append(part('rows', rows.map(([c, i]) => card(c, i, defined))));
  }
  if (columns.length) {
    out.append(part('columns', columns.map(([c, i]) => card(c, i, defined))));
  }
  return out;
}

function apply() {
  const text = filter.value.trim().toLowerCase();
  const clauses = list.querySelectorAll('.clause');
  let shown = 0;
  for (const c of clauses) {
    c.hidden = Boolean(text) && !c.dataset.text.includes(text);
    shown += c.hidden ? 0 : 1;
  }
  for (const box of list.querySelectorAll('.part, .table-block, section')) {
    box.hidden = !box.querySelector('.clause:not([hidden])');
  }
  summary.textContent = text ? `${shown} of ${clauses.length} clauses` : `${clauses.length} clauses`;
}

function mark() {
  for (const at of list.querySelectorAll('.here')) {
    at.classList.remove('here');
  }
  if (!location.hash) {
    return;
  }
  const at = document.getElementById(location.hash.slice(1));
  at?.classList.add('here');
  at?.scrollIntoView({block: 'center'});
}

try {
  const clauses = await policyList();
  const defined = definitions(clauses);
  const groups = new Map();
  clauses.forEach((c, i) => {
    const key = actorOf(c);
    if (!groups.has(key)) {
      groups.set(key, []);
    }
    groups.get(key).push([c, i]);
  });
  const out = [];
  for (const [key, entries] of groups) {
    const section = el('section');
    section.append(groupHeading(key, defined));
    if (key === 'definitions') {
      section.append(...entries.map(([c, i]) => card(c, i, defined)));
      out.push(section);
      continue;
    }
    const tables = new Map();
    for (const entry of entries) {
      if (!tables.has(entry[0].table)) {
        tables.set(entry[0].table, []);
      }
      tables.get(entry[0].table).push(entry);
    }
    for (const [table, list] of tables) {
      section.append(tableBlock(table, list, defined));
    }
    out.push(section);
  }
  list.replaceChildren(...out);
  filter.addEventListener('input', apply);
  addEventListener('hashchange', mark);
  apply();
  mark();
} catch (err) {
  list.replaceChildren(el('p', 'error', err.message));
}
