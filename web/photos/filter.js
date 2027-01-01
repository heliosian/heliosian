import {years, yearKey} from './state.js';
import {schools} from './classes.js';
import {el, button} from '/elements.js';
import {popup} from '/modal.js';

export function openFilter({year, group, count, onPick}) {
  const picked = {year, group};
  const choices = [];
  const covers = [];
  const choice = (label, hint, field, value, everything = false) => {
    const node = el('button', 'filter-choice');
    node.type = 'button';
    node.append(el('span', '', label), ...(hint ? [el('small', '', hint)] : []));
    node.addEventListener('click', () => {
      picked[field] = picked[field] === value ? null : value;
      draw();
    });
    choices.push({node, on: () => (picked[field] ? picked[field] === value : everything)});
    return node;
  };
  const branch = (className, group, head, ...inside) => {
    const node = el('div', 'filter-branch ' + className);
    const under = el('div', 'filter-under');
    under.append(...inside);
    node.append(head, under);
    covers.push({under, group});
    return node;
  };
  const school = s => branch(
    'filter-school',
    s,
    choice(`All of ${s.name}`, `${s.grades[0]}-${s.grades.at(-1)}`, 'group', s, true),
    row('', ...s.classes.map(c => choice(c.name, c.grades, 'group', c))),
  );
  const row = (className, ...nodes) => {
    const node = el('div', 'filter-choices ' + className);
    node.append(...nodes);
    return node;
  };
  const show = button('Show', '', 'button', () => {
    shut();
    onPick(picked);
  });
  const clear = button('Clear', '', 'button button-secondary', () => {
    Object.assign(picked, {year: '', group: null});
    draw();
  });
  const draw = () => {
    for (const {node, on} of choices) {
      node.setAttribute('aria-pressed', on());
    }
    for (const {under, group: over} of covers) {
      under.classList.toggle('is-covered', !picked.group || picked.group === over);
    }
    const found = count(picked);
    show.querySelector('span').textContent = found ? `Show ${found} ${found === 1 ? 'album' : 'albums'}` : 'No albums match';
    show.disabled = !found;
    clear.disabled = !picked.year && !picked.group;
  };
  const actions = el('div', 'modal-actions filter-actions');
  actions.append(clear, show);
  const body = el('div', 'filter-body');
  body.append(
    el('h3', '', 'School year'),
    row('filter-years', choice('All years', '', 'year', '', true), ...years().map(y => choice(`${yearKey(y)}-${y.slice(-2)}`, '', 'year', y))),
    el('h3', '', 'Class'),
    branch('filter-all', null, choice('All classes', 'Both schools, events, clubs', 'group', null, true), ...schools.map(school)),
    actions,
  );
  const {box, shut} = popup('Filter albums', body);
  box.parentNode.classList.add('filter-sheet');
  box.setAttribute('role', 'dialog');
  box.setAttribute('aria-label', 'Filter albums');
  draw();
}
