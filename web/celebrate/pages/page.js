import {state, celebration} from '../state.js';
import {el, button} from '/elements.js';
import {setTitle} from '/shell.js';
import {render as markdown} from '/markdown.js';
import {openCelebrationPage} from '../edit.js';
import {themedPage, pageHeadMain} from '../chrome.js';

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
  const text = el('div', 'markdown');
  text.append(markdown(page.body));
  out.append(text);
  return out;
}
