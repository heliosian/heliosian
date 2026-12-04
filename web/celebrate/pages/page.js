import {state, celebration} from '../state.js';
import {el, button} from '/elements.js';
import {setTitle} from '/shell.js';
import {render as markdown} from '/markdown.js';
import {openCelebrationPage} from '../edit.js';
import {themedPage, pageHeadMain} from '../chrome.js';
import {saleBox} from './addons.js';

const saleLine = /^> \[!(addon|ticket)\] \[[^\]]*\]\(([A-Za-z0-9]+)\)\s*$/;

function pageParts(body) {
  const parts = [{lines: [], ids: []}];
  for (const line of (body || '').replace(/\r/g, '').split('\n')) {
    const found = line.match(saleLine);
    let last = parts.at(-1);
    if (found) {
      last.ids.push({kind: found[1], id: found[2]});
      continue;
    }
    if (last.ids.length) {
      parts.push(last = {lines: [], ids: []});
    }
    last.lines.push(line);
  }
  return parts;
}

export function celebrationPage(page) {
  setTitle(page.title);
  const c = celebration(page.celebration);
  const out = themedPage('celebration-page');
  const head = el('div', 'page-head');
  head.append(pageHeadMain(page.title, c.title));
  if (state.model.runsCelebrations.has(c.id)) {
    head.append(button('Edit Page', 'edit', 'button button-secondary', () => openCelebrationPage(page, c.id)));
  }
  out.append(head);
  for (const part of pageParts(page.body)) {
    if (part.lines.join('').trim()) {
      const text = el('div', 'markdown');
      text.append(markdown(part.lines.join('\n')));
      out.append(text);
    }
    if (part.ids.length && c.inv) {
      out.append(saleBox(c.inv, part.ids));
    }
  }
  return out;
}
