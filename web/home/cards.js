import {state, isAdmin, holdsApps} from './state.js';
import {el, svg} from '/elements.js';
import {appOrigin} from '/origins.js';
import {answer as writeAnswer} from '/batch.js';
import {answerLabels, isAnswer, ownAnswers} from '/answers.js';
import {load} from '/router.js';

export function opensOutside(a) {
  a.target = '_blank';
  a.rel = 'noopener';
  return a;
}

function linksForMe(category) {
  return category.links.filter(link => link.forMe !== false);
}

export function shownTo(thing) {
  if (!thing.visibleTo) {
    return 'Hidden';
  }
  if (thing.visibleTo === state.model.everyone) {
    return 'Shown to everyone';
  }
  const g = state.model.audiences[thing.visibleTo];
  const rules = (thing.rules || []).length;
  const people = (state.model.audienceMembers[thing.visibleTo] || []).length;
  const counts = [rules ? `${rules} ${rules === 1 ? 'rule' : 'rules'}` : '', people ? `${people} ${people === 1 ? 'person' : 'people'}` : ''].filter(Boolean).join(', ');
  return `Shown to ${g ? g.name : 'a group'}` + (counts ? ` (${counts})` : '');
}

export function rsvpButtons(event) {
  const rsvp = el('div', 'event-rsvp');
  if (event.source === 'celebrate') {
    if (event.mine) {
      rsvp.append(el('div', 'event-said', event.call));
    } else {
      const live = event.availability === 'available';
      const add = el('a', 'button button-small' + (live ? '' : ' button-secondary'));
      add.href = event.link;
      add.append(svg('ticket'), el('span', '', event.call || 'See the party'));
      rsvp.append(add);
    }
    return rsvp;
  }
  if (event.passed) {
    return rsvp;
  }
  let changing = false;
  const render = () => {
    rsvp.replaceChildren();
    if (isAnswer(event.answer) && !changing) {
      const said = el('div', 'event-said');
      said.append(el('span', '', 'You said '), el('strong', '', answerLabels[event.answer]));
      const change = el('button', 'event-said-change');
      change.type = 'button';
      change.textContent = 'Change';
      change.addEventListener('click', () => {
        changing = true;
        render();
      });
      said.append(change);
      rsvp.append(said);
      return;
    }
    const choices = ownAnswers(event, (_, on) => 'button button-small' + (on ? '' : ' button-secondary'), async next => {
      await writeAnswer(event.id, state.model.user.id, next);
      load();
      event.answer = next;
      changing = false;
      render();
    });
    choices[0].title = 'Yes, and send me a calendar invite';
    rsvp.append(...choices);
  };
  render();
  return rsvp;
}

export function calendarMark(c) {
  return c.emoji ? el('span', 'category-calendar-emoji', c.emoji) : svg('calendar');
}

export function calendarMenu(list, current, chosen, onPick) {
  const menu = el('div', 'category-calendar-menu');
  for (const c of list) {
    const item = el('button', 'category-calendar-item' + (c.key === current.key ? ' is-on' : ''));
    item.type = 'button';
    item.append(calendarMark(c), el('span', '', c.name));
    const tail = el('span', 'category-calendar-tail');
    if (c.key === chosen.key) {
      tail.append(el('span', 'category-calendar-default', 'default'));
    }
    if (c.locked) {
      tail.append(el('span', 'category-calendar-lock', '\ud83d\udd12'));
    }
    if (tail.childElementCount) {
      item.append(tail);
    }
    item.addEventListener('click', () => {
      menu.hidden = true;
      onPick(c);
    });
    menu.append(item);
  }
  return menu;
}

function appsForMe() {
  return state.model.apps.filter(a => (a.forMe || isAdmin()));
}

export function categoryItems(category) {
  const said = words => category.descriptions ? words || '' : '';
  if (holdsApps(category)) {
    return appsForMe().map(app => ({
      href: appOrigin(app.key), image: `/brand/apps/${app.key}.png` + (app.mark ? `?v=${app.mark}` : ''), title: app.name, tip: app.tagline, line: said(app.tagline), mark: true,
    }));
  }
  return linksForMe(category).map(link => ({
    href: link.url, image: link.imageUrl || '', title: link.title, external: true, tip: link.description || '',
    line: [link.visible ? '' : 'Hidden', said(link.description)].filter(Boolean).join(' · '),
  }));
}
