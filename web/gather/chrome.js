import {el, link, svg, button, toast} from '/elements.js';
import {dropdown} from '/dropdown.js';
import {dragToReorder} from '/reorder.js';
import {initShell, appSymbol} from '/shell.js';
import {me, findInvite, pagesOf, movePage, hasPhotos, state} from './state.js';
import {invitationHead, topbarLine, guestListWords, guestListShown} from '/invitation.js';
import {openThemeManager} from './thememanager.js';
import {load, navigate} from '/router.js';
import {openPageEditor} from './pageeditor.js';
import {madeWith} from '/sidebar.js';

function navLink(href, label, icon, active) {
  const a = link(href, active ? 'is-active' : '');
  a.append(icon ? svg(icon) : appSymbol(), el('span', '', label));
  return a;
}

function draggablePage(a, page, inv) {
  a.classList.add('is-draggable');
  dragToReorder(a, page.id, async ids => {
    try {
      await movePage(inv, page.id, ids);
    } catch (err) {
      toast(err.message);
    }
    load();
  });
}

function hostPages(inv, base) {
  return [
    ['Manage list', 'groups', `${base}/manage`],
    ['Questions', 'list', `${base}/questions`],
    ['Notes from guests', 'chat', `${base}/notes`],
    ...(inv.money ? [['Money', 'ticket', `${base}/money`]] : []),
  ];
}

function hostMenu(key, inv, base) {
  const holder = el('div', 'tab-host');
  const menu = el('div', 'tab-host-menu');
  const item = (label, icon, run) => {
    const b = button(label, icon, 'tab-host-item', () => {
      menu.hidden = true;
      run();
    });
    menu.append(b);
  };
  const pages = hostPages(inv, base);
  for (const [label, icon, href] of pages) {
    item(label, icon, () => navigate(href));
  }
  item('Add a page', 'plus', () => openPageEditor(inv, null, key));
  const toggle = button('Host', 'gear', 'tab-button' + (pages.some(([, , href]) => href === location.pathname) ? ' is-active' : ''));
  dropdown(toggle, menu);
  holder.append(menu, toggle);
  return holder;
}

function phoneNav(nav, key, inv) {
  const base = `/g/${encodeURIComponent(key)}`;
  const path = location.pathname;
  const rsvp = navLink(base, 'RSVP', 'check', false);
  rsvp.addEventListener('click', ev => {
    ev.preventDefault();
    state.showRsvp = true;
    if (path === base && document.getElementById('rsvp')) {
      document.getElementById('rsvp').scrollIntoView({behavior: 'smooth', block: 'start'});
      return;
    }
    navigate(base);
  });
  nav.append(rsvp, navLink(base, 'Invitation', 'mail', path === base || path.startsWith(`${base}/p/`)));
  if (hasPhotos(inv)) {
    nav.append(navLink(`${base}/photos`, 'Photos', 'image', path === `${base}/photos`));
  }
  if (guestListShown(inv)) {
    nav.append(navLink(`${base}/guests`, guestListWords(inv), 'groups', path === `${base}/guests`));
  }
  if (inv.host) {
    nav.append(hostMenu(key, inv, base));
  }
}

function inviteNav(nav, key, inv) {
  const base = `/g/${encodeURIComponent(key)}`;
  const path = location.pathname;
  nav.append(navLink(base, 'Invitation', 'mail', path === base));
  const pages = el('div', 'nav-pages');
  for (const page of pagesOf(inv)) {
    const href = `${base}/p/${page.id}`;
    const a = navLink(href, page.title, 'doc', path === href);
    if (inv.host) {
      draggablePage(a, page, inv);
    }
    pages.append(a);
  }
  nav.append(pages);
  if (hasPhotos(inv)) {
    nav.append(navLink(`${base}/photos`, 'Photos', 'image', path === `${base}/photos`));
  }
  if (guestListShown(inv)) {
    nav.append(navLink(`${base}/guests`, guestListWords(inv), 'groups', path === `${base}/guests`));
  }
  if (inv.host) {
    nav.append(...hostPages(inv, base).map(([label, icon, href]) => navLink(href, label, icon, path === href)));
    nav.append(button('Add a page', 'plus', 'nav-add', () => openPageEditor(inv, null, key)));
  }
}

function fillNav(nav, sidebar) {
  const parts = location.pathname.split('/').filter(Boolean).map(decodeURIComponent);
  const inv = parts[0] === 'g' && parts[1] ? findInvite(parts[1]) : null;
  topbarLine(inv);
  if (inv) {
    if (!sidebar) {
      phoneNav(nav, parts[1], inv);
      return;
    }
    nav.append(invitationHead(inv, `/g/${encodeURIComponent(parts[1])}`));
    inviteNav(nav, parts[1], inv);
    nav.append(madeWith());
    return;
  }
  nav.append(navLink('/', 'Invitations', '', true));
  if (state.model.gatherAdmin) {
    const manage = navLink('/', 'Manage themes', 'doc', false);
    manage.addEventListener('click', ev => {
      ev.preventDefault();
      ev.stopPropagation();
      openThemeManager();
    });
    nav.append(manage);
  }
}

export function initChrome() {
  initShell({
    name: 'Helios Gather',
    me,
    search: {placeholder: 'Search invitations…', carry: () => navigate('/')},
    fillNav: nav => fillNav(nav, true),
    fillTabbar: nav => fillNav(nav, false),
  });
}
