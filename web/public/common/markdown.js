import {appOrigin} from '/origins.js';
import {el, svg} from '/elements.js';

const appHosts = /^https?:\/\/(who|team|hca|celebrate|birthday|calendar|cal|when|loop|ask|wiki|home|www)\.heliosian\.com(\/.*)?$/;
const apex = /^https?:\/\/heliosian\.com(\/.*)?$/;

export function localizeLink(href) {
  let m = href.match(appHosts);
  if (m) {
    const label = {hca: 'team', cal: 'when', calendar: 'when', www: 'home'}[m[1]] || m[1];
    const path = m[2] || '/';
    return appOrigin(label) + path;
  }
  m = href.match(apex);
  if (m) {
    return appOrigin('home') + (m[1] || '/');
  }
  return href;
}

export function stable(text) {
  text = text.replace(/\[([^[\]\n]*)(\](\([^)\s]*)?)?$/, '$1');
  let cut = text.length;
  const bolds = text.split('**').length - 1;
  if (bolds % 2 === 1) {
    cut = Math.min(cut, text.lastIndexOf('**'));
  }
  const singles = [...text.replace(/^\s*\*\s/gm, '  ').replace(/\*\*/g, '  ').matchAll(/\*/g)].map(m => m.index);
  if (singles.length % 2 === 1) {
    cut = Math.min(cut, singles[singles.length - 1]);
  }
  const ticks = text.split('`').length - 1;
  if (ticks % 2 === 1) {
    cut = Math.min(cut, text.lastIndexOf('`'));
  }
  const tail = text.slice(text.search(/\S+$/) >= 0 ? text.search(/\S+$/) : text.length);
  if (/^https?:\/\//.test(tail)) {
    cut = Math.min(cut, text.length - tail.length);
  }
  return text.slice(0, cut);
}

const inlinePattern = /(!\[[^\]]*\]\([^)\s]+\)|\*\*[^*]+\*\*|\*[^*\s](?:[^*]*[^*\s])?\*|`[^`]+`|\[[^\]]+\]\([^)\s]+\)|https?:\/\/[^\s<>)]+[^\s<>).,;:!?])/g;

const picturePath = /^\/api\/blob\/pho[0-9A-Za-z]{11}\/image$/;

function inline(node, text, cards) {
  let last = 0;
  for (const m of text.matchAll(inlinePattern)) {
    if (m.index > last) {
      node.append(text.slice(last, m.index));
    }
    const token = m[0];
    if (token.startsWith('![')) {
      const close = token.indexOf('](');
      const src = token.slice(close + 2, -1);
      const alt = token.slice(2, close);
      if (picturePath.test(src)) {
        const img = el('img', 'md-image');
        img.src = src;
        img.alt = alt;
        img.loading = 'lazy';
        node.append(img);
      } else {
        node.append(alt);
      }
    } else if (token.startsWith('**')) {
      const strong = el('strong');
      inline(strong, token.slice(2, -2), cards);
      node.append(strong);
    } else if (token.startsWith('*')) {
      const em = el('em');
      inline(em, token.slice(1, -1), cards);
      node.append(em);
    } else if (token.startsWith('`')) {
      node.append(el('code', '', token.slice(1, -1)));
    } else if (token.startsWith('[')) {
      const close = token.indexOf('](');
      node.append(anchor(token.slice(close + 2, -1), token.slice(1, close), cards));
    } else {
      node.append(anchor(token, token, cards));
    }
    last = m.index + token.length;
  }
  if (last < text.length) {
    node.append(text.slice(last));
  }
}

function anchor(href, label, cards) {
  if (!/^https?:\/\//.test(href)) {
    return document.createTextNode(label);
  }
  const a = el('a');
  a.href = localizeLink(href);
  a.rel = 'noopener';
  const card = cards[href];
  if (!card) {
    a.textContent = label;
    return a;
  }
  a.className = 'chip-link chip-' + card.kind;
  if (card.color) {
    a.classList.add('chip-tinted');
    a.style.setProperty('--chip-tint', card.color);
  }
  if (card.badge) {
    a.append(el('span', 'chip-badge', card.badge));
  } else if (card.kind === 'group') {
    a.append(groupIcon());
  } else if (card.image) {
    const img = el('img', 'chip-image');
    img.src = localizeLink(card.image);
    img.alt = '';
    a.append(img);
  } else {
    a.append(el('span', 'chip-image chip-initial', (label.trim()[0] || '•').toUpperCase()));
  }
  a.append(el('span', 'chip-label', label));
  return a;
}

function groupIcon() {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('class', 'chip-image chip-icon');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('fill', 'none');
  svg.setAttribute('stroke', 'currentColor');
  svg.setAttribute('stroke-width', '2');
  svg.setAttribute('stroke-linecap', 'round');
  svg.setAttribute('stroke-linejoin', 'round');
  const path = document.createElementNS(ns, 'path');
  path.setAttribute('d', 'M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75');
  svg.append(path);
  return svg;
}

const tableRule = /^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?\s*$/;

function tableStart(lines, i) {
  return lines[i].trim().startsWith('|') && i + 1 < lines.length && tableRule.test(lines[i + 1]);
}

function cells(line) {
  return line.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map(c => c.trim());
}

function table(lines, i, cards) {
  const wrap = el('div', 'table-wrap');
  const t = el('table');
  const head = el('tr');
  for (const c of cells(lines[i])) {
    const th = el('th');
    inline(th, c, cards);
    head.append(th);
  }
  const thead = el('thead');
  thead.append(head);
  const tbody = el('tbody');
  i += 2;
  while (i < lines.length && lines[i].trim().startsWith('|')) {
    const row = el('tr');
    for (const c of cells(lines[i])) {
      const td = el('td');
      inline(td, c, cards);
      row.append(td);
    }
    tbody.append(row);
    i++;
  }
  t.append(thead, tbody);
  wrap.append(t);
  return [wrap, i];
}

const calloutKinds = {
  note: {label: 'Note', icon: 'info'},
  tip: {label: 'Tip', icon: 'bulb'},
  important: {label: 'Important', icon: 'report'},
  warning: {label: 'Warning', icon: 'warn'},
  caution: {label: 'Caution', icon: 'stop'},
};

const calloutMarker = /^> \[!(note|tip|important|warning|caution)\]\s*(.*)$/i;

const leadingEmoji = /^(\p{Extended_Pictographic}(?:️|‍\p{Extended_Pictographic}|\p{Emoji_Modifier})*)\s*(.*)$/u;

function callout(lines, i, cards) {
  const [, marked, named] = lines[i].match(calloutMarker);
  const kind = marked.toLowerCase();
  const {label, icon} = calloutKinds[kind];
  const body = [];
  i++;
  while (i < lines.length && /^>( |$)/.test(lines[i])) {
    body.push(lines[i].replace(/^> ?/, ''));
    i++;
  }
  const box = el('div', 'callout callout-' + kind);
  const title = el('p', 'callout-title');
  const emoji = named.trim().match(leadingEmoji);
  if (emoji) {
    title.append(el('span', 'callout-emoji', emoji[1]));
    inline(title, emoji[2], cards);
  } else {
    title.append(svg(icon));
    inline(title, named.trim() || label, cards);
  }
  box.append(title, render(body.join('\n'), cards));
  return [box, i];
}

const chipMarker = /^> \[!chip\]\s*(.*)$/i;

const buttonMarker = /^> \[!button\]\s*\[([^\]]+)\]\(([^)\s]+)\)\s*$/i;

export const sitePath = /^\/([^/\\\s]\S*)?$/;

function siteButton(href) {
  if (!sitePath.test(href)) {
    return false;
  }
  try {
    return new URL(href, location.origin).origin === location.origin;
  } catch {
    return false;
  }
}

function buttons(lines, i) {
  const row = el('p', 'md-buttons');
  while (i < lines.length && buttonMarker.test(lines[i])) {
    const [, words, href] = lines[i].match(buttonMarker);
    i++;
    if (siteButton(href)) {
      const a = el('a', 'button md-button', words);
      a.href = href;
      a.setAttribute('data-link', '');
      row.append(a);
      continue;
    }
    if (/^https?:\/\//.test(href)) {
      const a = el('a', 'button md-button', words);
      a.href = localizeLink(href);
      a.rel = 'noopener';
      row.append(a);
      continue;
    }
    row.append(el('span', 'button md-button', words));
  }
  return [row, i];
}

export function chipsOf(text) {
  return (text || '').replace(/\r/g, '').split('\n').map(l => l.match(chipMarker)).filter(m => m && m[1].trim()).map(m => m[1].trim());
}

export function withoutChips(text) {
  return (text || '').replace(/\r/g, '').split('\n').filter(l => !chipMarker.test(l)).join('\n').trim();
}

export function plain(text) {
  return withoutChips(text)
    .replace(/\[!(note|tip|important|warning|caution|question|button)\]/gi, '')
    .replace(/!\[[^\]]*\]\([^)]*\)/g, '')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/[*_`#>]+/g, '')
    .replace(/^\s*[-+]\s+/gm, '')
    .replace(/\s+/g, ' ')
    .trim();
}

function chips(lines, i) {
  const row = el('p', 'md-chips');
  while (i < lines.length && chipMarker.test(lines[i])) {
    const words = lines[i].match(chipMarker)[1].trim();
    if (words) {
      row.append(el('span', 'md-chip', words));
    }
    i++;
  }
  return [row, i];
}

const questionMarker = /^> \[!question\]\s*(.*)$/i;

function question(lines, i, cards) {
  const asked = lines[i].match(questionMarker)[1];
  const body = [];
  i++;
  while (i < lines.length && /^>( |$)/.test(lines[i]) && !questionMarker.test(lines[i])) {
    body.push(lines[i].replace(/^> ?/, ''));
    i++;
  }
  const box = el('div', 'callout callout-question');
  const title = el('p', 'callout-title');
  title.append(svg('help'));
  inline(title, asked, cards);
  box.append(title, render(body.join('\n'), cards));
  return [box, i];
}

const listItem = /^(\s*)([-*]|\d+[.)])\s+(.*)$/;

function list(lines, i, cards) {
  const [, lead, mark] = lines[i].match(listItem);
  const ordered = /\d/.test(mark);
  const node = el(ordered ? 'ol' : 'ul');
  while (i < lines.length) {
    const m = lines[i].match(listItem);
    if (!m || m[1].length < lead.length) {
      break;
    }
    if (m[1].length > lead.length) {
      const [sub, next] = list(lines, i, cards);
      node.lastElementChild.append(sub);
      i = next;
      continue;
    }
    if (/\d/.test(m[2]) !== ordered) {
      break;
    }
    const item = el('li');
    let body = m[3];
    i++;
    while (i < lines.length && lines[i].trim() && !listItem.test(lines[i]) && /^\s+/.test(lines[i])) {
      body += ' ' + lines[i].trim();
      i++;
    }
    inline(item, body, cards);
    node.append(item);
  }
  return [node, i];
}

export function render(text, cards = {}) {
  const out = document.createDocumentFragment();
  const lines = text.replace(/\r/g, '').split('\n');
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) {
      i++;
      continue;
    }
    if (tableStart(lines, i)) {
      const [node, next] = table(lines, i, cards);
      out.append(node);
      i = next;
      continue;
    }
    if (line.startsWith('```')) {
      const code = [];
      i++;
      while (i < lines.length && !lines[i].startsWith('```')) {
        code.push(lines[i++]);
      }
      i++;
      out.append(el('pre', '', code.join('\n')));
      continue;
    }
    const heading = line.match(/^(#{1,6})\s+(.*)$/);
    if (heading) {
      const h = el(`h${Math.min(heading[1].length + 1, 6)}`);
      inline(h, heading[2], cards);
      out.append(h);
      i++;
      continue;
    }
    if (listItem.test(line)) {
      const [node, next] = list(lines, i, cards);
      out.append(node);
      i = next;
      continue;
    }
    if (questionMarker.test(line)) {
      const [node, next] = question(lines, i, cards);
      out.append(node);
      i = next;
      continue;
    }
    if (chipMarker.test(line)) {
      const [node, next] = chips(lines, i);
      out.append(node);
      i = next;
      continue;
    }
    if (buttonMarker.test(line)) {
      const [node, next] = buttons(lines, i);
      out.append(node);
      i = next;
      continue;
    }
    if (calloutMarker.test(line)) {
      const [node, next] = callout(lines, i, cards);
      out.append(node);
      i = next;
      continue;
    }
    if (line.startsWith('> ')) {
      const quote = el('blockquote');
      const body = [];
      while (i < lines.length && /^>( |$)/.test(lines[i])) {
        body.push(lines[i].replace(/^> ?/, ''));
        i++;
      }
      quote.append(render(body.join('\n'), cards));
      out.append(quote);
      continue;
    }
    const p = el('p');
    const body = [];
    while (i < lines.length && lines[i].trim() && !lines[i].startsWith('```') && !/^(#{1,6})\s/.test(lines[i]) && !/^\s*[-*]\s+/.test(lines[i]) && !/^\s*\d+[.)]\s+/.test(lines[i]) && !lines[i].startsWith('> ') && !tableStart(lines, i)) {
      body.push(lines[i]);
      i++;
    }
    body.forEach((l, index) => {
      if (index > 0) {
        p.append(el('br'));
      }
      inline(p, l, cards);
    });
    out.append(p);
  }
  return out;
}
