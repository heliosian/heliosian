import {state, page, pagePath, historyPath, trail, mine, body, splitHeader, versionsOf, restore} from './state.js';
import {el, svg, link, button, toast} from '/elements.js';
import {setTitle} from '/shell.js';
import {navigate, load, notFound} from '/router.js';
import {render} from '/markdown.js';
import {segmented} from '/form.js';

const stampFormat = new Intl.DateTimeFormat('en-US', {month: 'short', day: 'numeric', year: 'numeric', hour: 'numeric', minute: '2-digit'});

function when(v) {
  const m = /^(\d{4})-(\d{2})-(\d{2}) (\d{2}):(\d{2})/.exec(v.at);
  return m ? stampFormat.format(new Date(+m[1], m[2] - 1, +m[3], +m[4], +m[5])) : '';
}

function savedBy(v) {
  if (!v.at) {
    return 'As it was before history was kept';
  }
  return `${when(v)} · ${v.by || 'Imported'}`;
}

function cardsOf(v) {
  return v.sides.map(s => `${s.name}\n${s.content}`).join('\n');
}

function sameAs(a, b) {
  return a.name === b.name && a.content === b.content && cardsOf(a) === cardsOf(b);
}

function changes(v, before, earlier) {
  if (!before) {
    return v.at ? ['Started'] : [];
  }
  const back = earlier.find(e => e !== before && sameAs(e, v));
  if (back) {
    return [`Back to Version ${back.number}`];
  }
  const out = [];
  if (v.name !== before.name) {
    out.push(`Renamed from “${before.name}”`);
  }
  if (v.address !== before.address && v.name === before.name) {
    out.push('Moved');
  }
  if (v.content !== before.content) {
    out.push('Text edited');
  }
  if (cardsOf(v) !== cardsOf(before)) {
    out.push('Side cards edited');
  }
  return out;
}

function crumbs(p, last) {
  const nav = el('nav', 'wiki-crumbs');
  nav.append(link('/', '', 'Wiki'));
  for (const a of [...trail(p), p]) {
    nav.append(el('span', 'wiki-crumb-sep', '›'), link(pagePath(a), '', a.name));
  }
  if (last) {
    nav.append(el('span', 'wiki-crumb-sep', '›'), last);
  }
  return nav;
}

function failed(box, err) {
  box.replaceChildren(el('p', 'panel-empty', err.message));
}

export function historyPage(id) {
  const p = page(id);
  if (!p) {
    return notFound('That page');
  }
  setTitle(`History of ${p.name}`);
  const out = el('div', 'wiki-page');
  const top = el('div', 'detail-top');
  const actions = el('div', 'detail-tools');
  const back = link(pagePath(p), 'button button-small button-secondary');
  back.append(svg('chevron-left'), el('span', '', 'Back to Page'));
  actions.append(back);
  top.append(crumbs(p, el('span', '', 'History')), actions);
  const list = el('div', 'wiki-versions');
  list.append(el('p', 'panel-empty', 'Loading…'));
  out.append(top, el('h1', 'detail-title', `History of ${p.name}`), list);
  versionsOf(p).then(versions => {
    if (!versions.length) {
      list.replaceChildren(el('p', 'panel-empty', 'No changes since history was kept.'));
      return;
    }
    list.replaceChildren(...versions.map((v, i) => {
      const row = link(historyPath(p, v), 'wiki-version');
      const head = el('span', 'wiki-version-head');
      head.append(el('span', 'wiki-version-number', `Version ${v.number}`));
      if (i === versions.length - 1) {
        head.append(el('span', 'card-chip wiki-version-current', 'Current'));
      }
      const what = changes(v, versions[i - 1], versions.slice(0, i));
      row.append(head, el('span', 'wiki-version-by', savedBy(v)));
      if (what.length) {
        row.append(el('span', 'wiki-version-what', what.join(' · ')));
      }
      return row;
    }).reverse());
  }).catch(err => failed(list, err));
  return out;
}

function lineDiff(a, b) {
  let start = 0;
  while (start < a.length && start < b.length && a[start] === b[start]) {
    start++;
  }
  let end = 0;
  while (end < a.length - start && end < b.length - start && a[a.length - 1 - end] === b[b.length - 1 - end]) {
    end++;
  }
  const x = a.slice(start, a.length - end);
  const y = b.slice(start, b.length - end);
  const lcs = Array.from({length: x.length + 1}, () => new Uint32Array(y.length + 1));
  for (let i = x.length - 1; i >= 0; i--) {
    for (let j = y.length - 1; j >= 0; j--) {
      lcs[i][j] = x[i] === y[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
    }
  }
  const out = a.slice(0, start).map(text => ({op: ' ', text}));
  let i = 0;
  let j = 0;
  while (i < x.length || j < y.length) {
    if (i < x.length && j < y.length && x[i] === y[j]) {
      out.push({op: ' ', text: x[i++]});
      j++;
    } else if (i < x.length && (j === y.length || lcs[i + 1][j] >= lcs[i][j + 1])) {
      out.push({op: '-', text: x[i++]});
    } else {
      out.push({op: '+', text: y[j++]});
    }
  }
  return out.concat(a.slice(a.length - end).map(text => ({op: ' ', text})));
}

const context = 2;

function diffBlock(title, before, after) {
  const lines = lineDiff(before ? before.split('\n') : [], after ? after.split('\n') : []);
  if (!lines.some(l => l.op !== ' ')) {
    return null;
  }
  const near = lines.map(() => false);
  lines.forEach((l, i) => {
    if (l.op !== ' ') {
      for (let k = Math.max(0, i - context); k <= Math.min(lines.length - 1, i + context); k++) {
        near[k] = true;
      }
    }
  });
  const box = el('section', 'wiki-diff');
  box.append(el('div', 'wiki-diff-title', title));
  const rows = el('div', 'wiki-diff-lines');
  for (let i = 0; i < lines.length;) {
    if (near[i]) {
      const l = lines[i++];
      const kind = l.op === '+' ? ' wiki-diff-add' : l.op === '-' ? ' wiki-diff-remove' : '';
      const row = el('div', `wiki-diff-line${kind}`);
      row.append(el('span', 'wiki-diff-mark', l.op === ' ' ? '' : l.op === '+' ? '+' : '−'), el('span', 'wiki-diff-text', l.text || ' '));
      rows.append(row);
      continue;
    }
    let n = 0;
    while (i < lines.length && !near[i]) {
      i++;
      n++;
    }
    rows.append(el('div', 'wiki-diff-gap', `${n} unchanged ${n === 1 ? 'line' : 'lines'}`));
  }
  box.append(rows);
  return box;
}

async function texts(v) {
  return Promise.all([body(v), ...v.sides.map(body)]);
}

async function diffView(v, before) {
  const [now, then] = await Promise.all([texts(v), before ? texts(before) : Promise.resolve([''])]);
  const cards = (version, bodies) => version ? version.sides.map((s, i) => `### ${s.name}\n${bodies[i + 1]}`).join('\n\n') : '';
  const blocks = [
    diffBlock('Title', before ? before.name : '', v.name),
    diffBlock('Address', before ? before.address : '', v.address),
    diffBlock('Text', then[0], now[0]),
    diffBlock('Side cards', cards(before, then), cards(v, now)),
  ].filter(Boolean);
  const out = el('div', 'wiki-diffs');
  out.append(...(blocks.length ? blocks : [el('p', 'panel-empty', 'No differences.')]));
  return out;
}

async function pageView(v) {
  const [md, ...sides] = await texts(v);
  const cols = el('div', 'detail-cols');
  const main = el('div', 'detail-main');
  const side = el('div', 'detail-side');
  const text = splitHeader(md).text;
  main.append(el('h1', 'detail-title', v.name), text.trim() ? render(text) : el('p', 'panel-empty', 'This version is empty.'));
  main.lastChild.classList.add('markdown');
  v.sides.forEach((card, i) => {
    const box = el('div', 'side-card');
    const words = el('div', 'markdown side-card-body');
    words.append(render(sides[i]));
    box.append(el('div', 'side-card-title', card.name), words);
    side.append(box);
  });
  cols.append(main, side);
  return cols;
}

export function versionPage(id, versionID) {
  const p = page(id);
  if (!p) {
    return notFound('That page');
  }
  setTitle(`History of ${p.name}`);
  const out = el('div', 'wiki-page');
  const shown = el('div');
  shown.append(el('p', 'panel-empty', 'Loading…'));
  out.append(shown);
  versionsOf(p).then(versions => {
    const at = versions.findIndex(v => v.id === versionID);
    if (at < 0) {
      shown.replaceChildren(el('p', 'panel-empty', 'That version is not in this page’s history.'));
      return;
    }
    const v = versions[at];
    const current = at === versions.length - 1;
    setTitle(`Version ${v.number} of ${p.name}`);
    const top = el('div', 'detail-top');
    const actions = el('div', 'detail-tools');
    const all = link(historyPath(p), 'button button-small button-secondary');
    all.append(svg('clock'), el('span', '', 'History'));
    actions.append(all);
    if (!current && (mine(p) || state.admin)) {
      actions.append(button('Restore', 'repeat', 'button button-small', async e => {
        const pressed = e.currentTarget;
        if (!confirm(`Restore Version ${v.number}? It is saved as a new version, so the page as it is now stays in its history.`)) {
          return;
        }
        pressed.disabled = true;
        try {
          await restore(p, v, await texts(v));
          await load();
          navigate(pagePath(page(p.id)));
          toast(`Restored Version ${v.number}`);
        } catch (err) {
          toast(err.message);
          pressed.disabled = false;
        }
      }));
    }
    top.append(crumbs(p, link(historyPath(p), '', 'History')), actions);
    const head = el('div', 'wiki-version-page-head');
    const title = el('h1', 'detail-title', `Version ${v.number}`);
    if (current) {
      title.append(el('span', 'card-chip wiki-version-current', 'Current'));
    }
    head.append(title, el('p', 'wiki-version-by', savedBy(v)));
    const bar = el('div', 'wiki-version-bar');
    const others = versions.filter(o => o !== v);
    let against = at > 0 ? versions[at - 1] : null;
    let mode = against ? 'changes' : 'page';
    const view = el('div');
    let drawn = 0;
    const draw = async () => {
      const ask = ++drawn;
      view.replaceChildren(el('p', 'panel-empty', 'Loading…'));
      try {
        const shown = mode === 'changes' ? await diffView(v, against) : await pageView(v);
        if (ask === drawn) {
          view.replaceChildren(shown);
        }
      } catch (err) {
        if (ask === drawn) {
          failed(view, err);
        }
      }
    };
    const compare = el('label', 'wiki-version-compare');
    const pick = el('select');
    for (const o of others) {
      const option = el('option', '', `Version ${o.number}${o === versions.at(-1) ? ' (current)' : ''}`);
      option.value = o.id;
      pick.append(option);
    }
    const none = el('option', '', 'Nothing (the whole version)');
    none.value = '';
    pick.append(none);
    pick.value = against ? against.id : '';
    pick.addEventListener('change', () => {
      against = versions.find(o => o.id === pick.value) || null;
      draw();
    });
    compare.append(el('span', '', 'Compared with'), pick);
    const tabs = segmented([{value: 'changes', label: 'Changes'}, {value: 'page', label: 'Page'}], mode, value => {
      mode = value;
      compare.hidden = mode !== 'changes';
      draw();
    });
    compare.hidden = mode !== 'changes';
    bar.append(tabs.wrap, compare);
    shown.replaceChildren(top, head, bar, view);
    draw();
  }).catch(err => failed(shown, err));
  return out;
}
