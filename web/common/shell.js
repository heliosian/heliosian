import {initSites} from '/sitebar.js';
import {initSearch, openSearch} from '/sitesearch.js';
import {appOrigin, currentApp} from '/origins.js';
import {initUserMenu, renderAvatars, renderProfileLink} from '/usermenu.js';
import {initAlerts, renderAlerts} from '/alerts.js';
import {initSpoof} from '/spoof.js';
import {noteError} from '/feedback.js';
import {el} from '/elements.js';
import {me} from '/data.js';
import {viewerAlerts} from '/staleness.js';
import {visitor} from '/api.js';

let app = null;
let adminOf = [];

const icon = d => `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="${d}"/></svg>`;
const menuIcon = icon('M4 7h16M4 12h16M4 17h16');
const closeIcon = icon('M6 6l12 12M18 6L6 18');

const accountMarkup = `<button type="button" class="user" id="user" aria-label="Account"><span class="user-face"><span class="user-avatar"></span><span class="user-count" hidden></span></span><span class="user-name"></span></button>`;

const userMenuMarkup = `<div class="user-alerts"></div>
<div class="user-menu-email"></div>
<a class="user-menu-profile">View Profile</a>
<a href="/admin" class="user-menu-admin" data-link hidden>Admin Tools</a>
<form method="post" action="/auth/logout"><button>Sign Out</button></form>`;

const phone = matchMedia('(max-width: 900px)');

export function signIn() {
  location.href = '/signin?next=' + encodeURIComponent(location.pathname + location.search);
}

function signInButton(className) {
  const b = el('button', className, 'Sign in');
  b.type = 'button';
  b.addEventListener('click', signIn);
  return b;
}

function buildTopbar() {
  const bar = document.querySelector('#topbar');
  if (app.menuButton !== false) {
    const menu = el('button', 'topbar-menu');
    menu.type = 'button';
    menu.id = 'menu-button';
    menu.setAttribute('aria-label', 'Menu');
    menu.innerHTML = menuIcon;
    bar.append(menu);
  }
  const brand = el('a', 'topbar-brand');
  brand.href = appOrigin('home');
  brand.setAttribute('aria-label', 'Heliosian');
  brand.innerHTML = `<img class="brand-day" src="/brand/heliosian-bar.png" alt=""><img class="brand-night" src="/brand/heliosian-bar-white.png" alt="">${icon('M6 9l6 6 6-6')}`;
  bar.append(brand);
  if (visitor) {
    bar.append(signInButton('button button-small topbar-signin'));
  }
  initSearch(bar, {name: app.name, ...(app.search || {placeholder: 'Search everything…'})});
  if (visitor) {
    return;
  }
  initSites(bar, brand);
  buildAccount(bar);
}

function buildAccount(bar) {
  const account = el('div', 'account');
  account.innerHTML = accountMarkup;
  const menu = el('div', 'user-menu');
  menu.id = 'user-menu';
  menu.hidden = true;
  menu.innerHTML = userMenuMarkup;
  document.body.append(menu);
  const admin = menu.querySelector('.user-menu-admin');
  for (const row of app.menuRows || []) {
    admin.before(row);
  }
  const place = () => {
    if (phone.matches) {
      bar.querySelector('.search-words').before(account);
    } else {
      document.querySelector('.sidebar').append(account);
    }
  };
  place();
  phone.addEventListener('change', place);
}

export function isEditableTarget(target) {
  return target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT' || target.isContentEditable;
}

export function onSlash(open) {
  document.addEventListener('keydown', e => {
    if (e.key === '/' && !e.metaKey && !e.ctrlKey && !e.altKey && !isEditableTarget(e.target)) {
      e.preventDefault();
      open();
    }
  });
}

export function appSymbol() {
  const mark = el('span', 'app-symbol');
  mark.setAttribute('aria-hidden', 'true');
  return mark;
}

export function setTitle(title) {
  document.querySelector('#mobile-title').textContent = title;
  document.title = title === app.name ? title : `${title} · ${app.name}`;
}

export function pageHead(title, actions) {
  const head = el('div', 'page-head');
  const main = el('div', 'page-head-main');
  main.append(el('h1', 'page-title', title));
  head.append(main);
  if (actions && actions.length) {
    const wrap = el('div', 'page-actions');
    wrap.append(...actions);
    head.append(wrap);
  }
  return head;
}

export function syncViewportHeight() {
  const standalone = window.matchMedia('(display-mode: standalone)').matches || navigator.standalone === true;
  const height = standalone ? screen.height : window.innerHeight;
  document.documentElement.style.setProperty('--vh100', height + 'px');
}

export function renderAccount() {
  if (visitor) {
    return;
  }
  const user = app.me();
  renderAvatars({photoUrl: user.photoUrl && user.photoUrl + '?thumb=1', initial: user.initial});
  document.querySelector('.user-name').textContent = user.name.split(' ')[0];
  if (app.alerts) {
    renderAlerts(app.alerts());
  }
  for (const line of document.querySelectorAll('.user-menu-email')) {
    line.textContent = user.email;
  }
  renderAdmin();
}

function adminHere() {
  return adminOf.includes(currentApp());
}

function renderAdmin() {
  for (const row of document.querySelectorAll('.user-menu-admin')) {
    row.hidden = !adminHere();
  }
}

function renderDrawer() {
  const drawer = document.querySelector('#drawer');
  drawer.replaceChildren();
  const head = el('div', 'drawer-head');
  const mark = el('img');
  mark.src = '/brand/logo-mark.png';
  mark.alt = '';
  const close = el('button', 'icon-button');
  close.type = 'button';
  close.setAttribute('aria-label', 'Close');
  close.innerHTML = closeIcon;
  close.addEventListener('click', closeDrawer);
  head.append(mark, el('span', '', app.name), close);
  const nav = el('nav', 'app-nav drawer-nav');
  app.fillNav(nav);
  if (visitor) {
    const out = el('div', 'drawer-user');
    out.append(signInButton('button button-secondary button-small'));
    drawer.append(head, nav, out);
    return;
  }
  const user = el('div', 'drawer-user');
  user.append(el('div', 'name', app.me().name), el('div', 'email', app.me().email));
  if (adminHere()) {
    const admin = el('a', 'drawer-admin', 'Admin Tools');
    admin.href = '/admin';
    admin.setAttribute('data-link', '');
    user.append(admin);
  }
  const form = el('form');
  form.method = 'post';
  form.action = '/auth/logout';
  form.append(el('button', 'button button-secondary button-small', 'Sign Out'));
  user.append(form);
  drawer.append(head, nav, user);
}

export function openDrawer() {
  renderDrawer();
  document.querySelector('#drawer-overlay').hidden = false;
}

export function closeDrawer() {
  document.querySelector('#drawer-overlay').hidden = true;
}

function closeMenus() {
  for (const menu of document.querySelectorAll('.user-menu')) {
    menu.hidden = true;
  }
  if (app.closeMenus) {
    app.closeMenus();
  }
}

export function renderChrome() {
  syncViewportHeight();
  renderAccount();
  const nav = document.querySelector('#nav');
  nav.replaceChildren();
  app.fillNav(nav);
  const bar = document.querySelector('#tabbar');
  bar.replaceChildren();
  app.fillTabbar(bar);
  if (app.afterRender) {
    app.afterRender();
  }
}

export function showPage(node) {
  const page = document.querySelector('#page');
  page.className = '';
  page.replaceChildren(node);
  renderChrome();
}

const heldSafeArea = {};

// iOS reports a zero safe area once an in-app browser closes over a home-screen app,
// so keep the largest inset seen in each orientation.
function holdSafeArea(probe) {
  const style = getComputedStyle(probe);
  const orientation = window.innerWidth > window.innerHeight ? 'landscape' : 'portrait';
  const held = heldSafeArea[orientation] || {top: 0, bottom: 0};
  held.top = Math.max(held.top, parseFloat(style.paddingTop));
  held.bottom = Math.max(held.bottom, parseFloat(style.paddingBottom));
  heldSafeArea[orientation] = held;
  document.documentElement.style.setProperty('--safe-top', held.top + 'px');
  document.documentElement.style.setProperty('--safe-bottom', held.bottom + 'px');
}

function initAccount() {
  const viewer = me();
  initAlerts();
  initUserMenu();
  initSpoof();
  viewer.then(m => {
    adminOf = m.adminOf;
    renderAdmin();
    renderProfileLink(m.profile);
  }).catch(err => noteError('/api/me: ' + err.message));
  if (!app.alerts) {
    viewerAlerts().catch(err => {
      noteError('alerts: ' + err.message);
      return {broken: true};
    }).then(renderAlerts);
  }
}

export function initTopbar(config) {
  app = config;
  const probe = el('div', 'safe-area-probe');
  document.body.append(probe);
  holdSafeArea(probe);
  window.addEventListener('resize', () => holdSafeArea(probe));
  buildTopbar();
  if (app.slash !== false) {
    onSlash(openSearch);
  }
  if (!visitor) {
    initAccount();
  }
  document.addEventListener('click', e => {
    if (app.keepOpen && e.target.closest(app.keepOpen)) {
      return;
    }
    closeMenus();
  });
  document.addEventListener('keydown', e => {
    if (e.key === 'Escape') {
      closeMenus();
    }
  });
}

export function initShell(config) {
  initTopbar(config);
  document.querySelector('#menu-button').addEventListener('click', openDrawer);
  document.querySelector('#drawer-overlay').addEventListener('click', e => {
    if (e.target === e.currentTarget) {
      closeDrawer();
    }
  });
  document.querySelector('#drawer').addEventListener('click', e => {
    if (e.target.closest('a')) {
      closeDrawer();
    }
  });
  document.addEventListener('keydown', e => {
    if (e.key === 'Escape') {
      closeDrawer();
    }
  });
  window.addEventListener('resize', syncViewportHeight);
  window.addEventListener('orientationchange', syncViewportHeight);
}
