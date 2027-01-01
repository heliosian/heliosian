import {el, say, attempt} from '/elements.js';

let current = null;
let reload = null;
const stack = [];
let layers = [];

const overlay = () => document.querySelector('#modal-overlay');
const form = () => document.querySelector('#modal');

document.addEventListener('keydown', e => {
  if (e.key === 'Escape' && layers.length) {
    e.stopImmediatePropagation();
    layers.at(-1).dismiss();
  }
}, true);

export function openLayer(node, {dismiss, outside = true} = {}) {
  const shut = () => {
    layers = layers.filter(l => l !== layer);
    node.remove();
  };
  const layer = {shut, dismiss: dismiss || shut};
  if (outside) {
    node.addEventListener('click', e => {
      if (e.target === node) {
        layer.dismiss();
      }
    });
  }
  layers.push(layer);
  document.body.append(node);
  return shut;
}

export function closeLayers() {
  for (const layer of layers) {
    layer.shut();
  }
  stack.length = 0;
  if (current) {
    closeModal();
  }
}

export function closeModal() {
  const below = stack.pop();
  if (below) {
    form().className = below.className;
    form().replaceChildren(...below.nodes);
    current = below.state;
    return;
  }
  overlay().hidden = true;
  form().replaceChildren();
  current = null;
}

function dismissable() {
  return !(current && current.required);
}

export function initModal(load) {
  reload = load;
  overlay().addEventListener('click', e => {
    if (e.target === overlay() && dismissable()) {
      closeModal();
    }
  });
  document.addEventListener('keydown', e => {
    if (e.key === 'Escape' && dismissable()) {
      closeModal();
    }
  });
  form().addEventListener('submit', e => {
    e.preventDefault();
    if (current && current.save) {
      current.save();
    }
  });
}

function actionButton(className, label, onClick) {
  const node = el('button', className, label);
  node.type = 'button';
  node.addEventListener('click', onClick);
  return node;
}

export function openModal(title, fields, options = {}) {
  const f = form();
  if (current && !options.replace) {
    stack.push({nodes: [...f.children], state: current, className: f.className});
  }
  f.replaceChildren();
  f.className = 'modal';
  f.classList.toggle('modal-wide', options.wide === true);
  f.classList.toggle('modal-table', options.wide === 'table');
  f.classList.toggle('modal-person', options.wide === 'person');
  const header = el('div', 'modal-header');
  header.append(el('h2', '', title));
  if (!options.required) {
    const close = actionButton('modal-close', '×', closeModal);
    close.setAttribute('aria-label', 'Close');
    header.append(close);
  }
  f.append(header, ...fields);
  const status = el('span', 'save-status');
  const opened = {required: options.required};
  const finish = async (words, work, reloaded, after) => {
    say(status, words);
    const saved = await work();
    if (current === opened) {
      closeModal();
    }
    if (!reloaded) {
      await reload();
    }
    if (after) {
      after(saved);
    }
  };
  const actions = el('div', 'modal-actions');
  if (options.actions === false) {
    actions.hidden = true;
  } else if (options.submit) {
    const save = el('button', 'button', options.saveLabel || 'Save');
    save.type = 'submit';
    opened.save = () => attempt(save, () => finish('Saving…', options.submit, options.reloads, options.afterSave), status);
    actions.append(save);
    if (options.alternate) {
      actions.append(actionButton('button button-secondary', options.alternate.label, options.alternate.onClick));
    }
    if (!options.hideCancel) {
      actions.append(actionButton('button button-secondary', 'Cancel', closeModal));
    }
  } else {
    actions.append(actionButton('button', 'Done', closeModal));
  }
  if (options.onDelete) {
    const remove = actionButton('danger-button', options.deleteLabel || 'Delete', () => {
      if (confirm(options.confirmDelete)) {
        attempt(remove, () => finish('Deleting…', options.onDelete, false, options.afterDelete), status);
      }
    });
    actions.append(remove);
  }
  actions.append(status);
  f.append(actions);
  current = opened;
  overlay().hidden = false;
  const first = f.querySelector('input:not([type=hidden]):not([type=file]):not([type=checkbox]), textarea, select');
  if (first && !(first.matches('select, [type=date], [type=time], [type=datetime-local]') && matchMedia('(pointer: coarse)').matches)) {
    first.focus();
  }
}

export function popup(title, node, {wide = false} = {}) {
  const layer = el('div', 'modal-overlay modal-sheet');
  const box = el('div', 'modal' + (wide === 'table' ? ' modal-table' : wide ? ' modal-wide' : ''));
  const header = el('div', 'modal-header');
  header.append(el('h2', '', title));
  const close = el('button', 'modal-close', '×');
  close.type = 'button';
  close.setAttribute('aria-label', 'Close');
  header.append(close);
  box.append(header, node);
  layer.append(box);
  const shut = openLayer(layer);
  close.addEventListener('click', shut);
  return {box, shut};
}
