import {state, years, yearKey, isShared, coverUrl, saveAlbum, removeAlbum} from './state.js';
import {openModal} from '/modal.js';
import {field, text, select} from '/form.js';
import {el} from '/elements.js';
import {imageTools} from '/images.js';
import {schoolYear, today} from '/days.js';

const tools = imageTools();
const firstYear = 2015;

function yearChoices(now) {
  const all = [now, ...years()];
  for (let y = firstYear; y < Number(yearKey(now)); y++) {
    all.push(schoolYear(`${y}-09-01`));
  }
  return [...new Set(all)].sort().reverse();
}

export function editAlbum(a, category, chosenYear) {
  const now = schoolYear(today());
  const start = text(a ? a.start : '', {type: 'date'});
  const year = select(yearChoices(now).map(y => ({value: y, label: y})), (a ? a.year : chosenYear) || now);
  const under = select([{value: '', label: 'Choose a category'}, ...state.categories.map(c => ({value: c.id, label: c.name}))], a ? a.category : category || '');
  under.required = true;
  const name = text(a ? a.name : '', {required: true});
  const url = text(a ? a.url : '', {type: 'url', required: true, placeholder: 'https://photos.app.goo.gl/…'});
  const checkLink = () => url.setCustomValidity(state.admin || !url.value || isShared(url.value.trim()) ? '' : 'Paste a Google Photos link: in the album, choose Share, then Create link.');
  url.addEventListener('input', checkLink);
  const cover = tools.imagePicker(a ? a.cover : '', a && a.cover ? coverUrl(a, 320) : '', {label: 'Cover image (optional)', plain: true, most: 2048});
  cover.wrap.append(el('small', '', 'Leave blank to show the cover the album has in Google Photos, or a plain icon when it has none.'));
  const audiences = [
    {value: state.everyone, label: 'Everyone with Photos access'},
    {value: state.staff, label: 'Staff with Photos access'},
  ];
  if (a && !audiences.some(option => option.value === a.audience)) {
    audiences.unshift({value: a.audience, label: 'Current audience'});
  }
  const audience = select(audiences, a ? a.audience : state.everyone);
  openModal(a ? 'Edit album' : 'Add album', [
    field('Event / album name', name, '', true),
    field('Year', year),
    field('Event date (optional)', start, 'Shows with the album. Leave blank to show the year instead.'),
    field('Category', under, '', true),
    field('Album link', url, 'In Google Photos, open the album, choose Share, then Create link. Anyone with the link can open the album.', true),
    cover.wrap,
    ...(state.admin ? [field('Who can see it', audience)] : []),
  ], {
    submit: () => saveAlbum(a, {
      name: name.value.trim(), url: url.value.trim(), parent: under.value, start: start.value, timing: year.value,
      ...((!a || state.admin) && audience.value && audience.value !== a?.audience ? {visible_to: audience.value} : {}),
    }, cover.value()),
    onDelete: a ? () => removeAlbum(a) : undefined,
    deleteLabel: 'Remove album',
    confirmDelete: `Remove “${a ? a.name : ''}” from Helios Photos? The photos stay in Google Photos.`,
  });
}
