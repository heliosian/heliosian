import {loadModel, group, fetchGroup} from './state.js';
import {initChrome} from './chrome.js';
import {showPage} from '/shell.js';
import {clearSearch} from '/sitesearch.js';
import {startApp, load, loadRow, showAddressOf} from '/router.js';
import {initModal} from '/modal.js';
import {groupsPage} from './pages/groups.js';
import {groupPage, newGroupModal} from './pages/group.js';

const routes = {
  '': () => groupsPage(),
  new: () => {
    setTimeout(newGroupModal);
    return groupsPage();
  },
  g: parts => {
    const key = parts[1] || '';
    return loadRow(key, {
      find: group,
      load: fetchGroup,
      settle: showAddressOf,
      show: groupPage,
      missing: 'That email list',
    });
  },
};

initChrome();
initModal(load);
startApp({
  model: loadModel,
  routes,
  missing: 'is not in Helios Loop, or is not something you can see.',
  prepare: clearSearch,
  show: showPage,
});
