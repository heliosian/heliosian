import {report} from '/elements.js';

let dragging = null;

function orderIn(list) {
  return [...list.querySelectorAll('[draggable=true]')].map(item => item.dataset.key);
}

export function dragToReorder(item, key, onMoved, {across = false} = {}) {
  let was = [];
  item.draggable = true;
  item.dataset.key = key;
  item.addEventListener('dragstart', e => {
    dragging = item;
    was = orderIn(item.parentNode);
    item.classList.add('is-dragging');
    e.dataTransfer.effectAllowed = 'move';
    e.dataTransfer.setData('text/plain', key);
  });
  item.addEventListener('dragover', e => {
    if (!dragging || dragging.parentNode !== item.parentNode) {
      return;
    }
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    if (dragging === item) {
      return;
    }
    const box = item.getBoundingClientRect();
    const past = across ? e.clientX > box.left + box.width / 2 : e.clientY > box.top + box.height / 2;
    item.parentNode.insertBefore(dragging, past ? item.nextSibling : item);
  });
  item.addEventListener('drop', e => e.preventDefault());
  item.addEventListener('dragend', () => {
    item.classList.remove('is-dragging');
    dragging = null;
    const keys = orderIn(item.parentNode);
    if (keys.join() !== was.join()) {
      report(() => onMoved(keys));
    }
  });
}
