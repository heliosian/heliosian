import {loadModel, album} from './state.js';
import {initChrome} from './chrome.js';
import {showPage} from '/shell.js';
import {clearSearch} from '/sitesearch.js';
import {startApp, load, notFound} from '/router.js';
import {initModal} from '/modal.js';
import {el} from '/elements.js';
import {albumsPage} from './pages.js';
import {albumPage} from './album.js';
import {feedPage} from './timeline.js';
import {closeViewer} from './viewer.js';

function moved(path, page) {
  history.replaceState(history.state, '', path);
  return page();
}

function choosesAlbums() {
  const query = new URLSearchParams(location.search);
  return ['tab', 'year', 'class'].some(name => query.has(name));
}

const routes = {
  '': () => (choosesAlbums() ? moved('/explore' + location.search, albumsPage) : feedPage()),
  explore: albumsPage,
  feed: () => moved('/', feedPage),
  years: parts => moved(parts[1] ? '/explore?' + new URLSearchParams({year: parts[1]}) : '/explore', albumsPage),
  vidigami: parts => {
    const found = album(parts[1]);
    return found && found.fromVidigami ? albumPage(found, parts[2]) : notFound('That album');
  },
  g: parts => {
    const found = album(parts[1]);
    if (!found) {
      return notFound('That album');
    }
    location.replace(found.url);
    return el('p', 'album-none', `Opening ${found.name}…`);
  },
};

initChrome();
initModal(load);
startApp({
  model: loadModel,
  routes,
  missing: 'is not in Helios Photos.',
  prepare: () => {
    closeViewer();
    clearSearch();
  },
  show: showPage,
});
