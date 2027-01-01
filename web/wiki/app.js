import {loadModel, routeOf, pagePath, editPath, historyPath} from './state.js';
import {initChrome} from './chrome.js';
import {showPage} from '/shell.js';
import {clearSearch} from '/sitesearch.js';
import {startApp, load, notFound} from '/router.js';
import {initModal} from '/modal.js';
import {listPage, viewPage, editPage} from './pages.js';
import {historyPage, versionPage} from './history.js';

const routes = {
  '': () => listPage(),
  new: () => editPage(''),
  p: parts => {
    const route = routeOf(parts.slice(1));
    if (!route) {
      return notFound('That page');
    }
    const {p, view, version} = route;
    const here = {page: pagePath(p), edit: editPath(p), history: historyPath(p), version: historyPath(p, {id: version})}[view];
    if (location.pathname !== here) {
      history.replaceState(history.state, '', here + location.search + location.hash);
    }
    return {page: viewPage, edit: editPage, history: historyPage, version: id => versionPage(id, version)}[view](p.id);
  },
};

initChrome();
initModal(load);
startApp({
  model: loadModel,
  routes,
  missing: 'is not in the wiki.',
  prepare: clearSearch,
  show: showPage,
});
