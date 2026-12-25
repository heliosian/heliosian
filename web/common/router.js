import {el} from '/elements.js';
import {setTitle} from '/shell.js';
import {closeLayers} from '/modal.js';

let app = null;

export function startApp(config) {
  app = config;
  document.addEventListener('click', e => {
    const a = e.target.closest('a[data-link]');
    if (!a || e.defaultPrevented || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) {
      return;
    }
    e.preventDefault();
    navigate(a.getAttribute('href'));
  });
  window.addEventListener('popstate', () => {
    closeLayers();
    draw(true);
    main().scrollTo(0, (history.state && history.state.scroll) || 0);
  });
  return load();
}

export async function load() {
  await app.model();
  waiting.clear();
  render();
}

function main() {
  return document.querySelector('#main');
}

function here() {
  return location.pathname + location.search;
}

export function trail() {
  return (history.state && history.state.trail) || [];
}

function trailTo(path) {
  const at = trail().indexOf(path);
  if (at >= 0) {
    return trail().slice(at + 1);
  }
  return [here(), ...trail()].slice(0, 3);
}

export function navigate(path) {
  const away = app.elsewhere ? app.elsewhere(path) : '';
  if (away) {
    location.assign(away);
    return;
  }
  closeLayers();
  history.replaceState({...history.state, scroll: main().scrollTop}, '');
  history.pushState({trail: trailTo(path)}, '', path);
  draw(true);
  main().scrollTo(0, 0);
}

function leave(to) {
  // Loading the address this page is already at keeps its earlier in-page history entries on the new page, so step off it first.
  history.replaceState(history.state, '', here() + '?');
  location.replace(to);
}

export function setPath(path) {
  history.pushState(null, '', path);
  render();
}

export function showAddressOf(row) {
  const path = row.path.split('?')[0];
  if (path !== location.pathname) {
    history.replaceState(history.state, '', path + location.search);
  }
}

const waiting = new Map();

export function loadRow(key, {find, load, settle, show, missing}) {
  const row = find(key);
  if (row) {
    if (settle) {
      settle(row);
    }
    return show(row);
  }
  if (!key || waiting.get(key) === 'miss') {
    return notFound(missing);
  }
  if (waiting.get(key) !== 'wait') {
    waiting.set(key, 'wait');
    const path = location.pathname;
    load(key).then(found => {
      if (location.pathname !== path) {
        waiting.delete(key);
        return;
      }
      if (found) {
        waiting.delete(key);
        if (settle) {
          settle(found);
        }
      } else {
        waiting.set(key, 'miss');
      }
      render();
    }, err => {
      waiting.delete(key);
      throw err;
    });
  }
  return el('div', 'list-page', 'Looking…');
}

export function notFound(what) {
  const target = app.redirect ? app.redirect(location.pathname) : '';
  if (target) {
    location.replace(target + (target.includes('?') ? '' : location.search));
    return el('div', 'list-page');
  }
  const page = el('div', 'list-page');
  page.append(el('h1', 'page-title', 'Not here'), el('p', 'row-text', `${what} ${app.missing}`));
  setTitle('Not here');
  return page;
}

function route() {
  const parts = location.pathname.split('/').filter(Boolean).map(decodeURIComponent);
  const handler = app.routes[parts[0] || ''] || app.fallback;
  return handler ? handler(parts) : notFound('That page');
}

export function render() {
  draw(false);
}

function draw(entered) {
  const away = app.elsewhere ? app.elsewhere(here()) : '';
  if (away) {
    leave(away);
    return;
  }
  app.prepare(entered);
  const node = route();
  document.body.classList.toggle('is-admin', location.pathname === '/admin');
  app.show(node);
}
